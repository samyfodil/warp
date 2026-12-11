package compiler

import (
	"cmp"
	"slices"
	"strings"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// Closure support (flat-closure / upvalue model). resolveVar walks the enclosing-function chain and,
// when a name resolves to an outer function's local, records an upvalue (and marks the outer local
// captured so it is boxed; capture.go decides which locals are boxed). emitLoadVar/emitStoreVar route
// every read/write to the right form: a plain register, a boxed local (OpGetBox/OpSetBox), an upvalue
// (OpGetUpval/OpSetUpval), or a global.

type varKind uint8

const (
	varLocal  varKind = iota // a plain register slot
	varBoxed                 // a captured local: the register holds a KindBox
	varUpval                 // a free variable: this closure's upvalue index
	varGlobal                // resolves to the global object
)

type varRef struct {
	kind varKind
	idx  uint16 // register slot (local/boxed) or upvalue index (upval)
}

// resolveVar resolves name to a local, a boxed local, an upvalue (capturing through the enclosing
// chain on the way), or a global.
func (fc *funcCompiler) resolveVar(name string) varRef {
	if slot, ok := fc.locals[name]; ok {
		if fc.captured[slot] {
			return varRef{varBoxed, slot}
		}
		return varRef{varLocal, slot}
	}
	if i, ok := fc.upvalIndex[name]; ok {
		return varRef{varUpval, i}
	}
	if fc.parent == nil {
		return varRef{varGlobal, 0}
	}
	pref := fc.parent.resolveVar(name)
	switch pref.kind {
	case varLocal:
		if fc.parent.inParamEntry {
			// A closure inside a PARAMETER default/pattern capturing a parameter: boxing is deferred until after
			// parameter entry, so the binding is not a box yet and cannot become one here. Spec-correct sharing
			// needs param-scope boxing or a parameter environment; the raw slot is aliased rather than rejecting
			// the code.
			return varRef{varUpval, fc.addUpval(name, true, pref.idx)}
		}
		if fc.parent.byValue[name] {
			// A by-value capture (valuecapture.go): the parent's slot holds the value, which the
			// closure's birth copies into a box of its own.
			return varRef{varUpval, fc.addUpvalByValue(name, pref.idx)}
		}
		// A nested function is capturing an enclosing BODY local the capture pre-pass did not
		// box — impossible if nestedCaptureNames is the superset it promises to be (every
		// resolvable reference is a string field in the nested subtree). A silent fall-through
		// would alias a plain register as a box: miscompile. Fail loudly instead.
		panic("compiler: captured local " + name + " was not boxed by the capture pre-pass")
	case varBoxed:
		return varRef{varUpval, fc.addUpval(name, true, pref.idx)}
	case varUpval:
		return varRef{varUpval, fc.addUpval(name, false, pref.idx)}
	default:
		return varRef{varGlobal, 0}
	}
}

// declaresBinding reports whether name is a (non-deletable) declared variable binding visible here — a
// local/boxed local, an already-captured upvalue, or an enclosing function's local/upvalue — as opposed
// to a free / global name. Read-only: unlike resolveVar it walks the parent chain WITHOUT capturing an
// upvalue (a `delete x` of an enclosing binding must not force a capture). Script-level var/function/
// lexical names are globals (not in any function's locals), so they read as free here and a runtime
// [[Delete]] correctly returns false for them (they are non-configurable global bindings).
func (fc *funcCompiler) declaresBinding(name string) bool {
	for p := fc; p != nil; p = p.parent {
		if _, ok := p.locals[name]; ok {
			return true
		}
		if _, ok := p.upvalIndex[name]; ok {
			return true
		}
	}
	return false
}

// emitDeleteIdent emits `delete name` for an identifier not resolved on a compile-time `with` object, and
// writes the boolean result into dst. In an EnvResolved function the binding is resolved through the env
// chain (OpDeleteName). Otherwise a declared local binding is not deletable (constant false), while a free
// / global name gets a runtime [[Delete]] at the global environment (OpDeleteGlobal).
func (fc *funcCompiler) emitDeleteIdent(dst uint16, name string) {
	switch {
	case fc.envRole == bytecode.EnvResolved:
		fc.e.Emit(bytecode.OpDeleteName, dst, fc.c.propNameConst(name), 0)
	case fc.declaresBinding(name):
		fc.loadConst(dst, value.False)
	default:
		fc.e.Emit(bytecode.OpDeleteGlobal, dst, fc.c.propNameConst(name), 0)
	}
}

// addUpval records (deduped) that this function captures `name` and returns its upvalue index.
func (fc *funcCompiler) addUpval(name string, fromParentLocal bool, index uint16) uint16 {
	if i, ok := fc.upvalIndex[name]; ok {
		return i
	}
	i := uint16(len(fc.upvals))
	fc.upvals = append(fc.upvals, upvalEntry{name: name, fromParentLocal: fromParentLocal, index: index})
	if fc.upvalIndex == nil {
		fc.upvalIndex = map[string]uint16{}
	}
	fc.upvalIndex[name] = i
	return i
}

// addUpvalByValue is addUpval for a by-value capture of the parent's local slot index.
func (fc *funcCompiler) addUpvalByValue(name string, index uint16) uint16 {
	i := fc.addUpval(name, true, index)
	fc.upvals[i].byValue = true
	return i
}

// emitLoadVar reads variable `name` into register dst.
// isEnvNameCallee reports whether a bare-identifier callee resolves as a FREE NAME through the env
// chain (matching emitLoadVar's OpGetEnvName decision: an upvalue or a global in an EnvResolved unit),
// as opposed to a same-scope local/boxed binding or a parameter still in its TDZ. Only a free-name
// callee needs OpGetEnvNameForCall's with-object `this` binding. Caller checks envRole==EnvResolved.
func (fc *funcCompiler) isEnvNameCallee(name string) bool {
	if fc.paramTDZ[name] {
		return false // parameter-scope TDZ — let emitLoadVar throw
	}
	ref := fc.resolveVar(name)
	return ref.kind == varUpval || ref.kind == varGlobal
}

// emitParamTDZThrow emits the parameter dead-zone ReferenceError for `name`: load the TDZ sentinel into
// a scratch register and check it, so the throw fires only if this parameter initializer is actually
// reached (a default runs only when its argument was undefined). Used by both the read paths
// (9.1.1.1.6 GetBindingValue step 2) and the write path (9.1.1.1.5 SetMutableBinding step 4); callers
// on the read path pass their own destination register so the sentinel lands where the value would.
func (fc *funcCompiler) emitParamTDZThrow(dst uint16, name string) {
	fc.e.Emit(bytecode.OpLoadTDZ, dst, 0, 0)
	fc.e.Emit(bytecode.OpCheckTDZ, dst, fc.c.propNameConst(name), 0)
}

// noteHole names the binding the instruction just emitted reads or writes, for the ReferenceError it
// throws on finding it in its dead zone (FuncRare.HoleNames). Called where V8 checks for the hole: on a
// let, const or class binding of an enclosing function, or of this one not proven initialized here.
func (fc *funcCompiler) noteHole(name string) {
	if cap(fc.holes) == 0 {
		fc.holes = fc.c.rows()
	}
	fc.holes = append(fc.holes, bytecode.PosEntry{IP: uint32(fc.e.Len() - 1), Pos: uint32(fc.c.propNameConst(name))})
}

// holeAt reports whether the instruction at ip can throw for a binding in its dead zone (noteHole).
func (fc *funcCompiler) holeAt(ip int) bool {
	_, found := slices.BinarySearchFunc(fc.holes, uint32(ip), func(e bytecode.PosEntry, ip uint32) int { return cmp.Compare(e.IP, ip) })
	return found
}

// boxHole is noteHole for a read of boxed local name in slot.
func (fc *funcCompiler) boxHole(name string, slot uint16) {
	if fc.lexical[name] && !fc.tdzInit[slot] {
		fc.noteHole(name)
	}
}

// upvalHole is noteHole for a read or write of upvalue name.
func (fc *funcCompiler) upvalHole(name string) {
	if fc.bindingIsLexical(name) {
		fc.noteHole(name)
	}
}

func (fc *funcCompiler) emitLoadVar(dst uint16, name string) {
	if fc.paramTDZ[name] {
		// parameter-scope TDZ: an initializer references a parameter binding that isn't initialized yet
		// (itself, a later one, or a sibling leaf of its own pattern) → ReferenceError.
		fc.emitParamTDZThrow(dst, name)
		return
	}
	ref := fc.resolveVar(name)
	// In an EnvResolved function, an UPVALUE (an enclosing function's binding) is rerouted through the
	// env chain too, not just a free/global name: an eval can introduce a `var` into this function's var
	// env that SHADOWS the outer binding, and OpGetEnvName checks the local env (incl. that shadow) before
	// walking out. A same-scope local/boxed binding can't be shadowed (an eval `var` there writes the
	// published box), so it stays fast.
	if fc.envRole == bytecode.EnvResolved && (ref.kind == varUpval || ref.kind == varGlobal) {
		fc.e.Emit(bytecode.OpGetEnvName, dst, fc.c.propNameConst(name), 0)
		return
	}
	switch ref.kind {
	case varLocal:
		fc.e.Emit(bytecode.OpMov, dst, ref.idx, 0)
		if fc.lexical[name] && fc.inTDZ(ref.idx) { // a let/const read may be in the dead zone — guard it, unless the slot is proven definitely-initialized here (boxed/upval/global paths throw in the VM)
			fc.e.Emit(bytecode.OpCheckTDZ, dst, fc.c.propNameConst(name), 0)
		}
	case varBoxed:
		fc.e.Emit(bytecode.OpGetBox, dst, ref.idx, fc.boxAliasC(ref.idx)|fc.boxSure(name, ref.idx)<<1)
		fc.boxHole(name, ref.idx)
	case varUpval:
		fc.e.Emit(bytecode.OpGetUpval, dst, ref.idx, fc.upvalSure(name))
		fc.upvalHole(name)
	default:
		// A script-level let/const/class read goes to the global lexical record (OpGetGlobalLex);
		// everything else to the global object (OpGetGlobal).
		op := bytecode.OpGetGlobal
		if fc.isGlobalLexical(name) {
			op = bytecode.OpGetGlobalLex
		}
		fc.e.Emit(op, dst, fc.c.propNameConst(name), 0)
	}
}

// emitLoadVarTypeof reads name as a `typeof name` operand: identical to emitLoadVar except an
// UNRESOLVABLE global yields undefined instead of throwing a ReferenceError (typeof of an undeclared
// name is "undefined"). Bindings in a TDZ — params, locals, global lexicals — still throw, as typeof
// does not exempt the temporal dead zone. resolveVar is consulted once (so upvalue capture is unchanged).
func (fc *funcCompiler) emitLoadVarTypeof(dst uint16, name string) {
	if fc.paramTDZ[name] {
		fc.emitParamTDZThrow(dst, name)
		return
	}
	ref := fc.resolveVar(name)
	if fc.envRole == bytecode.EnvResolved && (ref.kind == varUpval || ref.kind == varGlobal) {
		fc.e.Emit(bytecode.OpGetEnvName, dst, fc.c.propNameConst(name), 1) // C=1: typeof — unresolvable → undefined
		return
	}
	switch ref.kind {
	case varLocal:
		fc.e.Emit(bytecode.OpMov, dst, ref.idx, 0)
		if fc.lexical[name] && fc.inTDZ(ref.idx) {
			fc.e.Emit(bytecode.OpCheckTDZ, dst, fc.c.propNameConst(name), 0)
		}
	case varBoxed:
		fc.e.Emit(bytecode.OpGetBox, dst, ref.idx, fc.boxAliasC(ref.idx)|fc.boxSure(name, ref.idx)<<1)
		fc.boxHole(name, ref.idx)
	case varUpval:
		fc.e.Emit(bytecode.OpGetUpval, dst, ref.idx, fc.upvalSure(name))
		fc.upvalHole(name)
	default:
		if fc.isGlobalLexical(name) {
			fc.e.Emit(bytecode.OpGetGlobalLex, dst, fc.c.propNameConst(name), 0) // a TDZ lexical still throws
		} else {
			fc.e.Emit(bytecode.OpGetGlobal, dst, fc.c.propNameConst(name), 1) // C=1: unresolvable → undefined
		}
	}
}

// isGlobalLexical reports whether name is a script-level lexical binding (let/const/class) — held in
// the global lexical environment record, not on the global object. The lexical names live on the
// SCRIPT-scope funcCompiler (globalLexical covers let, const AND class), so walk to the root: a nested
// function reading an outer global lexical must route to the lexical record too. resolveVar has already
// ruled out a local/upvalue by the time this is consulted, so no shadowing check is needed here.
func (fc *funcCompiler) isGlobalLexical(name string) bool {
	root := fc
	for root.parent != nil {
		root = root.parent
	}
	return root.globalLexical.has(name)
}

// emitGlobalStore writes register src to the global binding `name`, routing a script-level lexical to
// the global lexical record (OpSetGlobalLex) and everything else (var/function/builtin/implicit) to the
// global object (OpSetGlobal). mode is the C operand: for OpSetGlobal 0=define, 1=assign, 2=var-create-
// if-absent; for OpSetGlobalLex 0=define(let/sentinel), 1=assign, 2=const-define(non-writable). A const
// global-lexical DEFINE (mode 0) is promoted to mode 2 so the binding is non-writable — the single
// decision point, so no store site can forget the lexical/object split or the const flag.
func (fc *funcCompiler) emitGlobalStore(name string, src, mode uint16) {
	// In an EnvResolved function (incl. an eval'd unit's <main>) a store that would target the global
	// instead resolves through the env chain — writing an eval-introduced name in the scope that owns
	// it, else falling back to the global. The binding-define modes don't apply: an eval var/function is
	// created in its var-env by EvalDeclarationInstantiation, so the store is always a plain assignment.
	if fc.envRole == bytecode.EnvResolved {
		fc.e.Emit(bytecode.OpSetEnvName, fc.c.propNameConst(name), src, 0)
		return
	}
	op := bytecode.OpSetGlobal
	if fc.isGlobalLexical(name) {
		op = bytecode.OpSetGlobalLex
		if mode == 0 && fc.isConstBinding(name) {
			mode = 2 // const define → non-writable lexical binding
		}
	}
	fc.e.Emit(op, fc.c.propNameConst(name), src, mode)
}

// resolvesToImmutableSelf reports whether name resolves to a named function expression's own-name
// binding (in this function or an enclosing one) — an IMMUTABLE binding. The nearest function that binds
// name decides: it is the self-binding only if that function's selfName is name AND it resolves to the
// self slot (a param / body-var of the same name clears selfName; a nested-block let/const/class shadows
// it into a different slot — both ordinary mutable bindings). Read-only (no upvalue capture).
func (fc *funcCompiler) resolvesToImmutableSelf(name string) bool {
	if name == "" {
		return false
	}
	for p := fc; p != nil; p = p.parent {
		if slot, ok := p.locals[name]; ok {
			return name == p.selfName && slot == p.selfReg
		}
	}
	return false
}

// emitStoreVarLast is emitStoreVar for a value nothing reads after the store (a declaration's
// initializer, an assignment statement): a plain local takes it straight from the instruction that
// produced it when retargetLast can make that instruction write the local.
func (fc *funcCompiler) emitStoreVarLast(name string, src uint16) bool {
	if !fc.resolvesToImmutableSelf(name) && !fc.paramTDZ[name] {
		if ref := fc.resolveVar(name); ref.kind == varLocal && fc.retargetLast(ref.idx, src) {
			return true
		}
	}
	return fc.emitStoreVar(name, src)
}

// emitStoreVar writes register src into variable `name`. Returns true if the name was a binding
// (local/boxed/upval) — a global write is left to the caller (it carries the strict-checked C flag).
func (fc *funcCompiler) emitStoreVar(name string, src uint16) bool {
	if fc.resolvesToImmutableSelf(name) {
		// A named function expression's own name is an immutable binding: a sloppy assignment is silently
		// ignored, a strict one is a TypeError. The RHS in src is already evaluated by the caller, and the
		// assignment expression's value is that RHS (src) unchanged — so just suppress the write / throw.
		if fc.strict {
			fc.e.Emit(bytecode.OpThrowTypeError, fc.c.propNameConst("Assignment to constant variable."), 0, 0)
		}
		return true
	}
	if fc.paramTDZ[name] {
		// 9.1.1.1.5 SetMutableBinding step 4: writing a binding that has not been initialized yet throws
		// a ReferenceError — the dead zone is not a read-only rule, and it is not exempted by sloppy mode.
		// `function (a = (a = 5)) {}` is the plain case; a write from a later parameter's default to an
		// earlier-uninitialized one (`function (a = (b = 5), b) {}`) is the same. src already holds the
		// assignment's value and nothing after the throw runs, so the write itself is simply dropped.
		// Reported true: the caller must not fall through to the global store — the name IS a binding.
		t := fc.pushTemp()
		fc.emitParamTDZThrow(t, name)
		fc.popTo(t)
		return true
	}
	ref := fc.resolveVar(name)
	// In an EnvResolved function an upvalue write also routes through the env chain (an eval may have
	// introduced a shadowing `var` in this function's var env) — mirroring the read reroute. A free name
	// returns false so the caller emits the global store (unless it too is EnvResolved → OpSetEnvName via
	// emitGlobalStore). A same-scope local/boxed binding can't be shadowed, so it writes directly.
	if fc.envRole == bytecode.EnvResolved && ref.kind == varUpval {
		fc.e.Emit(bytecode.OpSetEnvName, fc.c.propNameConst(name), src, 0)
		return true
	}
	switch ref.kind {
	case varLocal:
		if ref.idx != src {
			fc.e.Emit(bytecode.OpMov, ref.idx, src, 0)
		}
	case varBoxed:
		fc.e.Emit(bytecode.OpSetBox, ref.idx, src, fc.boxAliasC(ref.idx))
	case varUpval:
		fc.e.Emit(bytecode.OpSetUpval, ref.idx, src, fc.upvalSure(name))
		fc.upvalHole(name)
	default:
		return false
	}
	return true
}

// emitWriteTDZCheck guards an ASSIGNMENT to `name` (SetMutableBinding, 9.1.1.1.5 step 2): a let, const
// or class binding still in its dead zone throws a ReferenceError before anything is written, sloppy or
// strict, and before a const's own TypeError. It is the read path's check (emitLoadVar), so a write pays
// what a read pays; a declaration's initialization must not call it -- that is what ends the dead zone.
func (fc *funcCompiler) emitWriteTDZCheck(name string) {
	if fc.paramTDZ[name] {
		return // emitStoreVar throws the parameter dead zone itself
	}
	ref := fc.resolveVar(name)
	if fc.envRole == bytecode.EnvResolved && (ref.kind == varUpval || ref.kind == varGlobal) {
		return // OpSetEnvName / the global store check the dead zone in the VM
	}
	switch ref.kind {
	case varLocal:
		if fc.lexical[name] && fc.inTDZ(ref.idx) {
			fc.e.Emit(bytecode.OpCheckTDZ, ref.idx, fc.c.propNameConst(name), 0)
		}
	case varBoxed, varUpval:
		if fc.bindingIsLexical(name) {
			t := fc.pushTemp()
			fc.emitLoadVar(t, name) // OpGetBox / OpGetUpval throw on the dead-zone sentinel
			fc.popTo(t)
		}
	}
}

// bindingIsLexical reports whether the nearest function scope binding `name` declares it let/const/class.
func (fc *funcCompiler) bindingIsLexical(name string) bool {
	for p := fc; p != nil; p = p.parent {
		if _, ok := p.locals[name]; ok {
			return p.lexical[name]
		}
	}
	return false
}

// envRoutedStore reports whether a write to `name` would resolve through the Environment Record chain
// (OpSetEnvName) rather than hitting a fixed slot. That is the only case whose target can change while
// the right-hand side runs — a direct eval in the RHS can introduce a nearer `var` — so it is exactly
// the case that needs the reference captured up front. A same-scope local/boxed binding is a fixed
// slot; an immutable self-binding or a const never writes at all.
func (fc *funcCompiler) envRoutedStore(name string) bool {
	if fc.envRole != bytecode.EnvResolved || len(fc.withScopes) > 0 { // `with` resolve-once is withAssign's job
		return false
	}
	if fc.isConstBinding(name) || fc.resolvesToImmutableSelf(name) {
		return false
	}
	kind := fc.resolveVar(name).kind
	return kind == varUpval || kind == varGlobal
}

// captureEnvRef creates the assignment target's Reference Record BEFORE the right-hand side is
// evaluated (OpGetEnvRef), returning the register holding it. Per spec PutValue writes through the
// reference created up front, so `x op= (eval("var x = 2"), 4)` must still write the OUTER x even
// though the eval bound a nearer one. Pair with storeEnvRef. Callers gate on envRoutedStore.
func (fc *funcCompiler) captureEnvRef(name string) uint16 {
	r := fc.pushTemp()
	fc.e.Emit(bytecode.OpGetEnvRef, r, fc.c.propNameConst(name), 0)
	return r
}

// storeEnvRef is PutValue through a reference captured by captureEnvRef.
func (fc *funcCompiler) storeEnvRef(refReg uint16, name string, src uint16) {
	fc.e.Emit(bytecode.OpSetEnvRef, refReg, src, fc.c.propNameConst(name))
}

// envMode reports whether this function participates in the direct-eval Environment Record chain.
func (fc *funcCompiler) envMode() bool { return fc.envRole != bytecode.EnvNone }

// directEvalOK reports whether a bare `eval(...)` compiled in THIS scope may emit OpDirectEval — i.e.
// whether the frame's lexEnv/varEnv slots hold the Environment Record chain PerformEval (19.2.1.1
// steps 6-14) has to run the eval code against. Three admitting shapes:
//
//   - EnvResolved: the eval's own var-env owner subtree (any function that owns an eval, and every
//     function inside a direct-eval unit) — the general case.
//   - a TopLevelEval script <main>, but only when the eval is STRICT (it inherits the program's
//     strictness through the GlobalEnv frame slots) or sits inside a program-scope block/with env
//     (envBlockDepth > 0, so it must resolve that scope's lexicals). A bare SLOPPY top-level eval in a
//     script stays an ordinary call: a script's top-level vars ARE globals, so indirect eval is
//     observationally identical there and the fast path is kept.
//   - a MODULE <main>, unconditionally. That last equivalence is exactly what does NOT hold for a
//     module: its top level is a Module Environment Record, not the global object, so an indirect eval
//     sees none of `import`/`let`/`var`/`function` declared there — and, because module code is always
//     strict (11.2.2), demoting the call would also drop strictCaller (19.2.1.1 step 12) and start
//     accepting `with`, legacy octal and undeclared assignment inside the eval.
func (fc *funcCompiler) directEvalOK() bool {
	return fc.envRole == bytecode.EnvResolved || fc.moduleMain ||
		(fc.topLevelEval && (fc.strict || fc.envBlockDepth > 0))
}

// addEnvShape appends an EnvShape to the artifact and returns its index. The first call reserves index 0
// as the empty no-shape sentinel (FuncProto.EnvShapeIdx defaults to 0 for EnvNone functions, which never
// read it), so real shapes start at index 1.
func (c *compiler) addEnvShape(sh bytecode.EnvShape) uint32 {
	if len(c.art.EnvShapes) == 0 {
		c.art.EnvShapes = append(c.art.EnvShapes, bytecode.EnvShape{})
	}
	idx := uint32(len(c.art.EnvShapes))
	c.art.EnvShapes = append(c.art.EnvShapes, sh)
	return idx
}

// buildEnvAndPublish builds this env-mode function's EnvShape from its function-scope bindings (the
// boxed locals below blockLexBase), records it, and emits OpEnvPublish to alias each binding's box into
// the activation env at entry. Returns the shape index. The shape Kind is always EnvFunction — both
// ordinary functions and arrows own a variable environment a sloppy eval var hoists into. Slot order is
// deterministic (map iteration is not), so OpEnvPublish's slot↔reg mapping is stable.
func (fc *funcCompiler) buildEnvAndPublish(splitBodyLex bool) uint32 {
	bindings := fc.funcScopeBindings()
	if !splitBodyLex {
		sh := fc.shapeFromBindings(bindings)
		fc.e.Emit(bytecode.OpEnvPublish, 0, 0, 0)
		return fc.c.addEnvShape(sh)
	}
	// Split the body's let/const into a distinct LEXICAL Environment Record (inner, declarative) from the
	// VariableEnvironment (the function env, holding var/hoisted-fn/self/params), so a direct eval's `var`
	// conflicts with a body `let` (EvalDeclarationInstantiation's lexEnv→varEnv-exclusive walk). The
	// named-fn self-binding stays var-ish (keeps EnvAttrFnName). `class` is a plain local (not
	// fc.lexical), so it stays var-ish.
	var varish, lexical []envBinding
	for _, b := range bindings {
		if fc.lexical[b.name] && b.name != fc.selfName {
			lexical = append(lexical, b)
		} else {
			varish = append(varish, b)
		}
	}
	varShape := fc.shapeFromBindings(varish)
	fc.e.Emit(bytecode.OpEnvPublish, 0, 0, 0) // var-ish → the function env (FuncProto.EnvShapeIdx = varShape)
	if len(lexical) > 0 {
		lexSh := fc.shapeFromBindings(lexical)
		lexSh.Kind = uint8(value.EnvDeclarative) // a declarative lexEnv — var hoist (nearestFunctionEnv) skips it
		idx := fc.c.addEnvShape(lexSh)
		if idx > maxOperand {
			fc.c.bail("too many env shapes")
		}
		fc.e.Emit(bytecode.OpEnterLexEnv, uint16(idx), 0, 0)
	}
	return fc.c.addEnvShape(varShape)
}

// buildEvalLexEnvAndPublish builds the eval <main>'s lexical Environment Record from its eval-scoped
// top-level let/const/class (the boxed function-scope locals) as a DECLARATIVE env — so a sloppy `var`
// hoists PAST it into the caller's variable environment rather than into it (nearestFunctionEnv skips a
// declarative env) — and emits OpEnvPublish to alias each binding's box into it at entry. The eval's
// lexEnv (a fresh declarative env per invocation, allocated by the VM) is what a nested function in the
// eval resolves these names through, and a typeof-before-init reads the box's TDZ sentinel. The caller
// boxes the locals first (so the aliased box is shared) and sets fc.envShapeIdx to the returned index.
func (fc *funcCompiler) buildEvalLexEnvAndPublish() uint32 {
	sh := fc.shapeFromBindings(fc.funcScopeBindings())
	sh.Kind = uint8(value.EnvDeclarative)
	fc.e.Emit(bytecode.OpEnvPublish, 0, 0, 0)
	return fc.c.addEnvShape(sh)
}

// envBinding is one publishable function-scope binding: its name and the register holding its box.
type envBinding struct {
	name string
	slot uint16
}

// funcScopeBindings returns this function's publishable function-scope bindings (the boxed locals below
// blockLexBase), in deterministic slot order. Synthetic \x00-prefixed bindings (thisBinding) are excluded
// — they can't be named by eval source and are resolved by dedicated ops, not the env walk.
func (fc *funcCompiler) funcScopeBindings() []envBinding {
	var bs []envBinding
	for name, slot := range fc.locals {
		if slot >= fc.blockLexBase || (len(name) > 0 && name[0] == 0) {
			continue
		}
		bs = append(bs, envBinding{name, slot})
	}
	slices.SortFunc(bs, func(a, b envBinding) int { return int(a.slot) - int(b.slot) })
	return bs
}

// shapeFromBindings builds an EnvFunction shape (a var environment a sloppy eval var hoists into; an arrow
// owns one too) aliasing each binding's box. The named-fn self-binding gets EnvAttrFnName (published so a
// reference resolves it, sloppy write ignored); a const gets no Mutable attr.
func (fc *funcCompiler) shapeFromBindings(bs []envBinding) bytecode.EnvShape {
	sh := bytecode.EnvShape{Kind: uint8(value.EnvFunction)}
	for _, b := range bs {
		sh.Names = append(sh.Names, uint32(fc.c.stringIndex(b.name)))
		var attr uint8
		switch {
		case b.name == fc.selfName:
			attr = bytecode.EnvAttrFnName
		case !fc.constNames[b.name]:
			attr = bytecode.EnvAttrMutable
		}
		sh.Attrs = append(sh.Attrs, attr)
		sh.Regs = append(sh.Regs, b.slot)
	}
	return sh
}

// buildSplitEnvAndPublish is buildEnvAndPublish for a split-parameter function (FDI bodyVarEnv): it
// publishes the PARAMETER-scope bindings into the function env (OpEnvPublish, which reads EnvShapeIdx =
// the param shape returned here) and the body's own var/function declarations into a fresh body var env
// (OpEnterBodyEnv). So a body `var x` is a binding distinct from a same-named one bound in the function
// env by a parameter-default eval — or captured by a nested arrow in a parameter default. Returns
// (envShapeIdx = param shape, bodyVarShapeIdx = body-var shape, or 0 when the body declares no vars).
func (fc *funcCompiler) buildSplitEnvAndPublish(paramScopeNames map[string]bool) (uint32, uint32) {
	var params, bodyVars []envBinding
	for _, b := range fc.funcScopeBindings() {
		if fc.argShadow != nil && b.name == "arguments" {
			// The same two-bindings-one-name split as below, for the `arguments` object versus a body
			// `let/const arguments` (FDI: the object is created in the parameter scope, the declaration is a
			// body binding). funcScopeBindings reports the body slot, so the object's comes from argShadow.
			params = append(params, envBinding{b.name, fc.argShadow.paramSlot})
			bodyVars = append(bodyVars, b)
			continue
		}
		if sh, ok := fc.bodyVarShadow[b.name]; ok {
			// FDI step 28.d: this name is bound TWICE — the parameter binding stays in the function env, the
			// body's distinct `var` binding goes in the body var env. funcScopeBindings reports the BODY slot
			// (compileFunc switched fc.locals over once the parameter entry code was emitted), so the
			// parameter's own box has to come from the shadow record.
			params = append(params, envBinding{b.name, sh.paramSlot})
			bodyVars = append(bodyVars, b)
			continue
		}
		if paramScopeNames[b.name] {
			params = append(params, b)
		} else {
			bodyVars = append(bodyVars, b)
		}
	}
	slices.SortFunc(params, func(a, b envBinding) int { return int(a.slot) - int(b.slot) }) // a shadow's param slot is appended out of slot order
	envShapeIdx := fc.c.addEnvShape(fc.shapeFromBindings(params))
	fc.e.Emit(bytecode.OpEnvPublish, 0, 0, 0) // params → the function env (lexEnv = the function env after OpExitParamScope)
	bodyVarShapeIdx := uint32(0)
	if len(bodyVars) > 0 {
		bodyVarShapeIdx = fc.c.addEnvShape(fc.shapeFromBindings(bodyVars))
		if bodyVarShapeIdx > maxOperand {
			fc.c.bail("too many env shapes")
		}
		fc.e.Emit(bytecode.OpEnterBodyEnv, uint16(bodyVarShapeIdx), 0, 0)
	}
	return envShapeIdx, bodyVarShapeIdx
}

// enterParamEnv builds the EnvShape for a split-parameter-environment function's parameter Environment
// Record — the parameter BoundNames plus the `arguments` binding when an arguments object is created (a
// non-arrow function whose parameters don't already include `arguments`) — and emits the OpEnterLexEnv
// that allocates it and makes it the lexEnv for the parameter entry code. Declarative, so the var-env
// walk (nearestFunctionEnv) skips past it to the function env: a sloppy `eval("var x=1")` in a default
// still hoists into the function env, which is where FDI's varEnv points while the formals are bound.
//
// Each slot ALIASES its binding's box, exactly as OpPushBlockEnv/OpEnterBodyEnv do: a direct eval also
// RESOLVES through this env (`function f(a, b = eval("a")) { return typeof b }`), so a register-0 slot
// would read the wrong binding. Emitting the env HERE (not empty at frame entry) is what makes the
// aliasing possible: the parameter slots only become boxes in the prologue just above, and a box
// installed before the prologue's hoist-init would be overwritten.
//
// Must be called after the parameter bindings are pre-boxed and before any parameter entry code.
func (fc *funcCompiler) enterParamEnv(paramNames []string) {
	names := append([]string{}, paramNames...)
	// A non-arrow without a param named `arguments` materializes an arguments object in the param env (so
	// a param-default eval declaring `var arguments` collides → SyntaxError). An ARROW has no arguments
	// object, so its param env binds only the parameters — the eval's `var arguments` then hoists freely.
	if !fc.isArrow && !slices.Contains(paramNames, "arguments") {
		names = append(names, "arguments")
	}
	sh := bytecode.EnvShape{Kind: uint8(value.EnvDeclarative)}
	for _, n := range names {
		reg, ok := fc.locals[n]
		if !ok {
			// No register for the name. Unreachable as the callers stand (every BoundName has a slot, and a
			// non-arrow env-mode function always materializes `arguments`), but the name still has to appear
			// in the shape for the conflict walk, so mark it register-less rather than alias slot 0 — which
			// is parameter 0's box, i.e. silently the wrong binding.
			reg = bytecode.ArgUnmapped
		}
		sh.Names = append(sh.Names, uint32(fc.c.stringIndex(n)))
		sh.Attrs = append(sh.Attrs, bytecode.EnvAttrMutable)
		sh.Regs = append(sh.Regs, reg)
	}
	idx := fc.c.addEnvShape(sh)
	if idx > maxOperand {
		fc.c.bail("too many env shapes")
	}
	fc.e.Emit(bytecode.OpEnterLexEnv, uint16(idx), 0, 0)
}

// emitMakeFunc materializes the function value for FuncProto idx: a closure (OpMakeClosure, which also
// captures its upvalue boxes from the building frame) when it has free variables — OR when the building
// function is env-mode / a top-level-eval <main>, so even a no-upvalue function literal captures the
// defining LexEnv (FuncEnvOff) for a direct eval / a with body's name resolution to resolve through.
// Otherwise a plain OpMakeFunc.
func (fc *funcCompiler) emitMakeFunc(dst uint16, idx int) {
	if len(fc.c.funcs[idx].upvals) > 0 || fc.envMode() || fc.topLevelEval {
		fc.e.EmitFunc(bytecode.OpMakeClosure, dst, idx, 0)
	} else {
		fc.e.EmitFunc(bytecode.OpMakeFunc, dst, idx, 0)
	}
}

// bodyContainsArrow reports whether a function body contains an arrow function reachable WITHOUT
// crossing a non-arrow function (or class) boundary — i.e. an arrow whose lexical `this` is this
// function's `this`. Such a function exposes its `this` as a synthetic boxed local (thisBinding) the
// arrow captures. Conservative/incomplete is safe: a missed arrow just keeps the old (own-`this`)
// behavior for it, no regression.
func bodyContainsArrow(body []ast.Stmt) bool {
	for _, s := range body {
		if stmtHasArrow(s) {
			return true
		}
	}
	return false
}

func stmtHasArrow(s ast.Stmt) bool {
	switch n := s.(type) {
	case *ast.ExprStmt:
		return exprHasArrow(n.X)
	case *ast.VarDecl:
		for _, b := range n.Bindings {
			if b.Init != nil && exprHasArrow(b.Init) {
				return true
			}
		}
	case *ast.ReturnStmt:
		return n.Value != nil && exprHasArrow(n.Value)
	case *ast.ThrowStmt:
		return exprHasArrow(n.Value)
	case *ast.BlockStmt:
		return bodyContainsArrow(n.Body)
	case *ast.IfStmt:
		return exprHasArrow(n.Cond) || stmtHasArrow(n.Then) || (n.Else != nil && stmtHasArrow(n.Else))
	case *ast.ForStmt:
		return (n.Init != nil && stmtHasArrow(n.Init)) || (n.Test != nil && exprHasArrow(n.Test)) ||
			(n.Update != nil && exprHasArrow(n.Update)) || stmtHasArrow(n.Body)
	case *ast.ForInStmt:
		return exprHasArrow(n.Source) || stmtHasArrow(n.Body)
	case *ast.ForOfStmt:
		return exprHasArrow(n.Source) || stmtHasArrow(n.Body)
	case *ast.WhileStmt:
		return exprHasArrow(n.Cond) || stmtHasArrow(n.Body)
	case *ast.DoWhileStmt:
		return exprHasArrow(n.Cond) || stmtHasArrow(n.Body)
	case *ast.LabeledStmt:
		return stmtHasArrow(n.Body)
	case *ast.WithStmt:
		return exprHasArrow(n.Obj) || stmtHasArrow(n.Body)
	case *ast.SwitchStmt:
		if exprHasArrow(n.Disc) {
			return true
		}
		for _, cs := range n.Cases {
			if (cs.Test != nil && exprHasArrow(cs.Test)) || bodyContainsArrow(cs.Body) {
				return true
			}
		}
	case *ast.TryStmt:
		return bodyContainsArrow(n.Body) || bodyContainsArrow(n.CatchBody) || bodyContainsArrow(n.Finally)
	}
	return false
}

func exprHasArrow(e ast.Expr) bool {
	switch n := e.(type) {
	case *ast.FuncLit:
		// An arrow here is captured; a non-arrow function is its own `this` boundary (don't descend).
		return n.IsArrow
	case *ast.ClassExpr:
		return false // a class body has its own `this` (methods/fields) — a boundary
	case *ast.BinaryExpr:
		return exprHasArrow(n.Left) || exprHasArrow(n.Right)
	case *ast.AssignExpr:
		return exprHasArrow(n.Value)
	case *ast.DestructureAssign:
		return exprHasArrow(n.Value)
	case *ast.CompoundMemberAssign:
		return exprHasArrow(n.Obj) || (n.Computed && exprHasArrow(n.KeyExpr)) || exprHasArrow(n.Value)
	case *ast.MemberAssignExpr:
		return exprHasArrow(n.Obj) || (n.Computed && exprHasArrow(n.KeyExpr)) || exprHasArrow(n.Value)
	case *ast.CallExpr:
		return exprHasArrow(n.Callee) || anyExprHasArrow(n.Args)
	case *ast.NewExpr:
		return exprHasArrow(n.Callee) || anyExprHasArrow(n.Args)
	case *ast.SeqExpr:
		return anyExprHasArrow(n.Exprs)
	case *ast.SpreadExpr:
		return exprHasArrow(n.X)
	case *ast.UnaryExpr:
		return exprHasArrow(n.X)
	case *ast.UpdateExpr:
		return (n.Target != nil && exprHasArrow(n.Target)) || (n.PrivTarget != nil && exprHasArrow(n.PrivTarget))
	case *ast.MemberExpr:
		return exprHasArrow(n.Obj) || (n.Computed && exprHasArrow(n.KeyExpr))
	case *ast.PrivateMemberExpr:
		return exprHasArrow(n.Obj)
	case *ast.PrivateInExpr:
		return exprHasArrow(n.Obj)
	case *ast.PrivateMemberAssign:
		return exprHasArrow(n.Obj) || exprHasArrow(n.Value)
	case *ast.PrivateFieldInit: // a private instance field's initializer, prepended to the constructor
		return exprHasArrow(n.Value)
	case *ast.OptChainExpr:
		return exprHasArrow(n.Expr)
	case *ast.ImportCall:
		return exprHasArrow(n.Arg) || (n.Options != nil && exprHasArrow(n.Options))
	case *ast.SuperMemberExpr:
		return n.Computed && exprHasArrow(n.KeyExpr)
	case *ast.SuperMemberAssign:
		return (n.Computed && exprHasArrow(n.KeyExpr)) || exprHasArrow(n.Value)
	case *ast.SuperMemberCompound:
		return (n.Computed && exprHasArrow(n.KeyExpr)) || exprHasArrow(n.Value)
	case *ast.SuperMemberUpdate:
		return n.Computed && exprHasArrow(n.KeyExpr)
	case *ast.SuperCallExpr:
		return anyExprHasArrow(n.Args)
	case *ast.CondExpr:
		return exprHasArrow(n.Cond) || exprHasArrow(n.Then) || exprHasArrow(n.Else)
	case *ast.AwaitExpr:
		return exprHasArrow(n.Arg)
	case *ast.YieldExpr:
		return n.Arg != nil && exprHasArrow(n.Arg)
	case *ast.TaggedTemplateExpr:
		return exprHasArrow(n.Tag) || anyExprHasArrow(n.Exprs)
	case *ast.ObjectLit:
		for _, p := range n.Props {
			if (p.Computed && exprHasArrow(p.KeyExpr)) || (p.Value != nil && exprHasArrow(p.Value)) {
				return true
			}
		}
	case *ast.ArrayLit:
		return anyExprHasArrow(n.Elems)
	}
	return false
}

func anyExprHasArrow(es []ast.Expr) bool {
	for _, e := range es {
		if e != nil && exprHasArrow(e) {
			return true
		}
	}
	return false
}

// paramsContainArrow is bodyContainsArrow for the PARAMETER LIST: it reports whether any parameter
// initializer (a default, or a default nested inside a destructuring pattern) holds an arrow whose
// lexical `this` / new.target is this function's. Such an arrow is built while the parameter entry
// code runs, so the synthetic thisBinding / newTargetBinding must be reserved for it even when the
// BODY contains no arrow (`function f(a, b = () => this.v)`).
func paramsContainArrow(params []ast.Param, restPat ast.Pat) bool {
	for _, p := range params {
		if exprHasArrow(p.Default) || patHasArrow(p.Pat) {
			return true
		}
	}
	return patHasArrow(restPat)
}

// patHasArrow reports whether a binding pattern's DEFAULTS (and computed keys) hold such an arrow.
// The leaves themselves are names, so only the initializer expressions can.
func patHasArrow(p ast.Pat) bool {
	switch n := p.(type) {
	case *ast.ArrayPat:
		for _, el := range n.Elems {
			if exprHasArrow(el.Default) || patHasArrow(el.Pat) {
				return true
			}
		}
		return patHasArrow(n.RestPat)
	case *ast.ObjectPat:
		for _, prop := range n.Props {
			if (prop.Computed && exprHasArrow(prop.KeyExpr)) || exprHasArrow(prop.Default) || patHasArrow(prop.Value) {
				return true
			}
		}
		return patHasArrow(n.RestPat)
	}
	return false
}

// keepUpvals makes a closure's reserved first instruction OpLoadUpvals of a fresh register when its
// upvalue reads and writes weigh enough to repay that load (a site inside a loop counts four), so
// machine code reads each box through the register instead of walking the function object and its
// cell. One pass finds the loops by their back edges, one weighs the sites.
func (fc *funcCompiler) keepUpvals() {
	if !fc.upvalsSlot || len(fc.upvals) == 0 {
		return
	}
	code := fc.e.Code()
	if op, _, _, _ := bytecode.DecodeAt(code, 0); op != bytecode.OpNop {
		return
	}
	n := len(code) / bytecode.InstrSize
	loops := make([]int32, n+1)
	for pc := range n {
		if op, _, _, _ := bytecode.DecodeAt(code, pc*bytecode.InstrSize); op.HasTarget() {
			if t := bytecode.TargetAt(code, pc*bytecode.InstrSize) / bytecode.InstrSize; t <= pc {
				loops[t]++
				loops[pc+1]--
			}
		}
	}
	weight, depth := 0, int32(0)
	for pc := range n {
		depth += loops[pc]
		if op, _, _, _ := bytecode.DecodeAt(code, pc*bytecode.InstrSize); op == bytecode.OpGetUpval || op == bytecode.OpSetUpval {
			if depth > 0 {
				weight += 4
			} else {
				weight++
			}
		}
	}
	if weight < 3 {
		return
	}
	fc.e.Patch(0, bytecode.OpLoadUpvals, fc.maxReg, 0, 0)
	fc.maxReg++
}

// upvalSure is OpGetUpval's and OpSetUpval's C for upvalue name of fc: 1 when it is a var, function or
// parameter of an enclosing function (not a program, not an eval's), whose box never holds the dead
// zone's hole, so machine code reads and writes it without that check; else 0.
func (fc *funcCompiler) upvalSure(name string) uint16 {
	if name == "arguments" || strings.HasPrefix(name, "\x00") || fc.envMode() {
		return 0
	}
	for p := fc.parent; p != nil; p = p.parent {
		if _, ok := p.locals[name]; ok {
			if p.parent != nil && !p.lexical[name] && !p.envMode() && len(p.withScopes) == 0 {
				return 1
			}
			return 0
		}
	}
	return 0
}

// boxSure is 1 when name, boxed in register slot of fc, is a var, function or parameter of fc (not a
// program, not an eval's, no closure splice's alias): its box never holds the dead zone's hole, so
// OpGetBox's C bit 1 lets machine code read it without that check; else 0.
func (fc *funcCompiler) boxSure(name string, slot uint16) uint16 {
	if fc.parent == nil || fc.lexical[name] || fc.aliasBoxes[slot] || fc.envMode() || len(fc.withScopes) > 0 ||
		name == "arguments" || strings.HasPrefix(name, "\x00") {
		return 0
	}
	return 1
}
