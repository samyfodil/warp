package compiler

import (
	"sort"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
)

// The CLOSURE SPLICE: a direct call `f(args)` of a local whose value is, at run time, a closure of a
// known FuncProto compiles that function's body in place of the call, behind an identity guard.
//
//	f = FuncIs(f, L) ? <L's body, its upvalues read through f's own upvalue boxes> : f(args)
//
// It is the one splice that works for a function that is NOT pure of its defining activation --
// closure_counter's `function mk(){ var c = 0; return function(){ c = c + 1; return c; }; } var f =
// mk(); ... f()`, where the callee's whole job is to update a captured variable. The direct-call
// splice (splicelocal.go) cannot touch it (f is a call's result, not a literal), and namedSpliceable
// refuses a body that reads a local of some activation, because only THAT activation's closure
// behaves like the body.
//
// SOUNDNESS. The guard is OpFuncIs on the callee value already read for the call: every closure of
// FuncProto L runs L's code, and the only thing that distinguishes two of them is their upvalue
// boxes. So the spliced body reaches each free variable through the CALLEE's own upvalue array
// (OpClosureUpvalBox, the box the real call's OpGetUpval/OpSetUpval would have dereferenced), and a
// free name L resolved as a GLOBAL must resolve as a global here too (fc.resolvesGlobal), with L's
// scope chain free of `with` and direct eval, so that both resolve to the same binding. The body is
// spliceable (no this / arguments / new.target / super / nested function), so the receiver and the
// argument count are unobservable; missing parameters are undefined and extra arguments, still
// evaluated, are dropped -- exactly a call's binding. L's strictness must equal the caller's (the
// body's global writes and the like compile under the caller's mode). An upvalue whose binding is
// lexical, const or an immutable self-name is refused: the box reads of the real call check the dead
// zone in the VM and the const-ness at compile time, and neither is modeled here.
//
// THE BOX ACCESSES ARE UNKEYED. The lowering keys a boxed local's accesses by its register
// (boxKeyLocal), on the premise that distinct locals hold distinct boxes; a box loaded from a
// closure can be the same cell as one of the caller's own boxed locals, or as another splice's, so
// these OpGetBox/OpSetBox carry C=1 and lower with memory-class key 0, which aliases every box.
//
// The BET -- which FuncProto to guard for -- is a static guess that costs only a failing guard when
// wrong: a declared function of this function, a `var f = <FuncLit>`, or `var f = mk(...)` where mk
// is a declared function whose body returns a function literal.
var enableClosureSplice = true

// SetClosureSpliceForTest is the ablation knob (ZZ_KNOB=closuresplice).
func SetClosureSpliceForTest(v bool) (restore func()) {
	old := enableClosureSplice
	enableClosureSplice = v
	return func() { enableClosureSplice = old }
}

// closureInfo is what the closure splice needs to know about a compiled FuncProto: its upvalues by
// name, and whether splicing its body elsewhere is sound at all.
type closureInfo struct {
	upIndex map[string]uint16 // upvalue name -> index in the closure's upvalue array
	plain   bool              // no `with` / direct-eval scope anywhere on its scope chain
	badUp   bool              // some upvalue is a lexical, const or immutable-self binding
	lexUp   map[string]bool   // those upvalues, by name
	strict  bool
}

// recordClosureInfo is called at the end of compileFunc for FuncProto idx.
func (c *compiler) recordClosureInfo(idx int, fc *funcCompiler) {
	info := &closureInfo{upIndex: make(map[string]uint16, len(fc.upvals)), plain: true, strict: fc.strict}
	for i, u := range fc.upvals {
		info.upIndex[u.name] = uint16(i)
		if p := fc.parent; p != nil && (p.bindingIsLexical(u.name) || p.isConstBinding(u.name) || p.resolvesToImmutableSelf(u.name)) {
			info.badUp = true
			if info.lexUp == nil {
				info.lexUp = map[string]bool{}
			}
			info.lexUp[u.name] = true
		}
	}
	for p := fc; p != nil; p = p.parent {
		if len(p.withScopes) > 0 || p.envRole != bytecode.EnvNone {
			info.plain = false
		}
	}
	if c.closureInfos == nil {
		c.closureInfos = map[int]*closureInfo{}
	}
	c.closureInfos[idx] = info
}

// closurePlan is one call site's splice.
type closurePlan struct {
	si  *spliceInfo
	idx uint16 // the FuncProto the guard tests for
	ups []closureUp
}

type closureUp struct {
	name string
	idx  uint16
}

// closureSpliceable returns the plan for a direct call of the local `name`, or nil.
func (fc *funcCompiler) closureSpliceable(name string) *closurePlan {
	if !enableClosureSplice || fc.closureSpliceDepth > 0 || fc.parent == nil ||
		len(fc.withScopes) > 0 || fc.envRole != bytecode.EnvNone {
		return nil
	}
	if _, ok := fc.locals[name]; !ok {
		return nil
	}
	// Only a call inside a LOOP (fc.loops also holds switch contexts; any enclosing iteration matters):
	// splicing trades the call for caller code size, which buys nothing for a call that runs once and hides
	// the callee's own lowering.
	inLoop := false
	for _, l := range fc.loops {
		if l.isLoop {
			inLoop = true
		}
	}
	if !inLoop {
		return nil
	}
	fl, idx, ok := fc.closureBet(name)
	if !ok || idx > maxOperand { // OpFuncIs names the FuncProto by an operand
		return nil
	}
	info := fc.c.closureInfos[idx]
	if info == nil || !info.plain || info.strict != fc.strict || fl.Rest != "" {
		return nil
	}
	if info.badUp {
		// A lexical / const / immutable-self upvalue is admitted when the body only READS it: the
		// splice reads it with OpGetBox, which checks the dead zone exactly as the real call's
		// OpGetUpval does (same KindMissing test, same ReferenceError). A WRITE is still refused —
		// OpSetBox checks no dead zone where OpSetUpval does, and a const's write is a compile-time
		// TypeError in the callee that the box store would not raise.
		if !enableLexUpSplice {
			return nil
		}
		for name := range info.lexUp {
			if !zzLexUpSkipReadCheck && !bodyOnlyReads(fl.Body, name) {
				return nil
			}
		}
	}
	params, nested, iifes, ok := spliceableFuncLit(fc, fl, 0)
	if !ok || len(nested) > 0 || len(iifes) > 0 {
		return nil
	}
	// A body whose literal is scalar-replaced as a callee (sralocal.go), or a regexp literal the
	// canaries pin, keeps its call: spliced, the literal would be allocated again --
	// funcdecl_splice.go's literalSpliceRefused, the same trade refused the same way.
	if literalSpliceRefused(fl.Body) {
		return nil
	}
	own := map[string]bool{}
	for _, p := range params {
		own[p] = true
	}
	for _, v := range spliceAllVarDecls(fl.Body, nil) {
		own[v.name] = true
	}
	names := map[string]bool{}
	collectSpliceBodyNames(fl.Body, names)
	// A SLOPPY function's activation is observable through the legacy Function.prototype.caller and
	// .arguments accessors (Annex-style, sloppy only): `var probe = function(){ return probe.caller }`
	// answers the calling function only while probe is really on the stack, and a sloppy function the
	// body calls can read ITS caller and find the enclosing function instead of this one. So a body
	// that mentions either name refuses, and a sloppy body refuses any call at all -- then no function
	// runs during the spliced activation that could ask. (A strict function has neither accessor.)
	if names["caller"] || names["arguments"] || (!fc.strict && bodyHasCall(fl.Body)) {
		return nil
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	var ups []closureUp
	for _, n := range sorted {
		if own[n] {
			continue
		}
		if k, ok := info.upIndex[n]; ok {
			ups = append(ups, closureUp{n, k})
			continue
		}
		if !fc.resolvesGlobal(n) {
			return nil // L resolved it as a global; here it would hit a local
		}
	}
	return &closurePlan{si: &spliceInfo{fn: fl, params: params, name: name, proto: idx + 1}, idx: uint16(idx), ups: ups}
}

// closureBet guesses the function the local `name` holds at a call: a function declared at this
// function's top level under that name, else the first `name = <e>` / `var name = <e>` in this
// function's own code whose e is a function literal or a call of a declared function that returns one.
func (fc *funcCompiler) closureBet(name string) (*ast.FuncLit, int, bool) {
	if d := fc.declFuncs[name]; d != nil {
		if slot, ok := fc.locals[name]; ok && slot == d.slot {
			// IsGenerator / IsAsync carried so spliceableFuncLit refuses them: a yield-less generator's
			// body would otherwise splice as a plain call, running it eagerly where the real call only
			// builds the generator object (TestDrivenSuspendableRootedAtEveryNestLevel's ctl_plain_gen).
			return &ast.FuncLit{Params: d.decl.Params, Rest: d.decl.Rest, Body: d.decl.Body,
				IsGenerator: d.decl.IsGenerator, IsAsync: d.decl.IsAsync}, d.idx, true
		}
	}
	if fc.closureBets == nil {
		// One scan for every name: a scan per name called would walk a module-sized body once for
		// each of its thousands of names.
		s := &betScanner{inits: map[string][]ast.Expr{}}
		for _, st := range fc.body {
			s.VisitNode(st)
		}
		fc.closureBets = s.inits
	}
	for _, e := range fc.closureBets[name] {
		switch x := e.(type) {
		case *ast.FuncLit:
			if idx, ok := fc.c.litProto[x]; ok {
				return x, idx, true
			}
		case *ast.CallExpr:
			id, ok := x.Callee.(*ast.Ident)
			if !ok {
				continue
			}
			d := fc.declFuncs[id.Name]
			if d == nil {
				continue
			}
			for _, st := range d.decl.Body {
				if r, ok := st.(*ast.ReturnStmt); ok {
					if lit, ok := r.Value.(*ast.FuncLit); ok {
						if idx, ok := fc.c.litProto[lit]; ok {
							return lit, idx, true
						}
					}
				}
			}
		}
	}
	return nil, 0, false
}

// betScanner collects the right-hand sides assigned to each name in a function's own code, in
// order (never descending into a nested function or class: a name there is a different binding or a
// capture).
type betScanner struct {
	inits map[string][]ast.Expr
}

func (b *betScanner) VisitString(string) {}

func (b *betScanner) VisitNode(n any) {
	switch x := n.(type) {
	case nil:
		return
	case *ast.FuncLit, *ast.FuncDecl, *ast.ClassExpr, *ast.ClassDecl:
		return
	case *ast.VarDecl:
		for _, bd := range x.Bindings {
			if ip, ok := bd.Target.(*ast.IdentPat); ok && bd.Init != nil {
				b.inits[ip.Name] = append(b.inits[ip.Name], bd.Init)
			}
		}
	case *ast.AssignExpr:
		if x.Name != "" && x.Value != nil {
			b.inits[x.Name] = append(b.inits[x.Name], x.Value)
		}
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(b)
	}
}

// compileClosureSplicedCall compiles `f(args)` under plan p: the ordinary call frame [this, fn,
// args...] at base, then the guard, then either the body or the call. The result lands in base.
func (fc *funcCompiler) compileClosureSplicedCall(n *ast.CallExpr, p *closurePlan) uint16 {
	base := fc.top
	this := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadUndef, this, 0, 0)
	if fc.compileExpr(n.Callee) != base+1 {
		fc.c.bail("closure splice: callee register mismatch")
	}
	for _, a := range n.Args {
		fc.compileExpr(a) // base+2 ...
	}
	if len(n.Args) > maxOperand {
		fc.c.bail("too many call arguments")
	}
	nargs := len(n.Args)
	argEnd := fc.top
	t := fc.guardTempAbove(len(p.si.params)-nargs, len(p.ups))
	fc.e.Emit(bytecode.OpFuncIs, t, base+1, p.idx)
	jCall := fc.e.Emit(bytecode.OpJumpIfFalse, 0, t, 0)
	fc.popTo(argEnd)
	for i := nargs; i < len(p.si.params); i++ {
		fc.e.Emit(bytecode.OpLoadUndef, fc.pushTemp(), 0, 0) // base+2+i: a missing parameter
	}
	extras := make([]spliceExtra, 0, len(p.ups))
	for _, u := range p.ups {
		bx := fc.pushTemp()
		fc.e.Emit(bytecode.OpClosureUpvalBox, bx, base+1, u.idx)
		extras = append(extras, spliceExtra{name: u.name, box: bx})
	}
	fc.e.Emit(bytecode.OpLoadUndef, base, 0, 0) // the result slot (this is dead on this path)
	fc.closureSpliceDepth++
	fc.spliceBodyWith(p.si, base, base+2, len(p.si.params), extras)
	fc.closureSpliceDepth--
	fc.popTo(base + 1)
	jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	fc.e.PatchTarget(jCall, fc.here())
	fc.e.Emit(bytecode.OpCall, base, base, uint16(nargs))
	fc.e.PatchTarget(jEnd, fc.here())
	fc.popTo(base + 1)
	return base
}

// guardTempAbove returns a temporary for a splice's FuncIs verdict that lies ABOVE the slots the
// splice is about to fill -- the missing parameters (when missing > 0) and one box register per
// captured upvalue -- so the guard's boolean and a box ref never share a register: two definitions of
// one register in the loop would stop the lowering's loop clone (compile/hoist.go) treating the box ref
// as loop-invariant. The caller pops back to its argument end after the branch; the reserved slots
// are then pushed again, at the same positions, as they fill.
func (fc *funcCompiler) guardTempAbove(missing, boxes int) uint16 {
	if missing < 0 {
		missing = 0
	}
	for i := 0; i < missing+boxes; i++ {
		fc.pushTemp()
	}
	return fc.pushTemp()
}

// enableLexUpSplice admits a closure whose lexical/const upvalues the body only reads. The ablation
// knob.
var enableLexUpSplice = true

// SetLexUpSpliceForTest toggles enableLexUpSplice.
func SetLexUpSpliceForTest(v bool) (restore func()) {
	old := enableLexUpSplice
	enableLexUpSplice = v
	return func() { enableLexUpSplice = old }
}

// zzLexUpSkipReadCheck admits a lexical upvalue the body writes, for the ablation test.
var zzLexUpSkipReadCheck bool

// SetLexUpSkipReadCheckForTest toggles zzLexUpSkipReadCheck.
func SetLexUpSkipReadCheckForTest(v bool) (restore func()) {
	old := zzLexUpSkipReadCheck
	zzLexUpSkipReadCheck = v
	return func() { zzLexUpSkipReadCheck = old }
}

// bodyOnlyReads reports whether every occurrence of the string `name` anywhere in body is an
// identifier READ (an *ast.Ident). Any other occurrence — an assignment or update target, a
// destructuring leaf, a for-in/of head, but also a property key or a string literal that merely
// spells the name — answers false: an over-approximation of "written", in the safe direction. The
// generated walker visits every string field of every node, so nothing is missed.
func bodyOnlyReads(body []ast.Stmt, name string) bool {
	v := &readOnlyScanner{name: name}
	for _, st := range body {
		v.VisitNode(st)
	}
	return v.other == 0
}

type readOnlyScanner struct {
	name  string
	other int
}

func (v *readOnlyScanner) VisitString(s string) {
	if s == v.name {
		v.other++
	}
}

func (v *readOnlyScanner) VisitNode(n any) {
	if id, ok := n.(*ast.Ident); ok && id.Name == v.name {
		return // a read
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(v)
	}
}

// spliceExtra binds a free name of a spliced body to a register holding the box it lives in.
type spliceExtra struct {
	name string
	box  uint16
}

// boxAliasC is OpGetBox/OpSetBox's C operand for box register slot: 1 when the box may alias
// another box register (a closure splice's), so the lowering keys its accesses as unknown.
func (fc *funcCompiler) boxAliasC(slot uint16) uint16 {
	if fc.aliasBoxes[slot] {
		return 1
	}
	return 0
}

// bodyHasCall reports whether body contains a call of any kind -- a call, a `new`, a tagged template,
// super() -- outside a nested function (the splice admits none anyway).
func bodyHasCall(body []ast.Stmt) bool {
	v := &callFinder{}
	for _, st := range body {
		v.VisitNode(st)
	}
	return v.found
}

type callFinder struct{ found bool }

func (v *callFinder) VisitString(string) {}

func (v *callFinder) VisitNode(n any) {
	if n == nil || v.found {
		return
	}
	switch n.(type) {
	case *ast.CallExpr, *ast.NewExpr, *ast.TaggedTemplateExpr, *ast.SuperCallExpr:
		v.found = true
		return
	case *ast.FuncLit, *ast.FuncDecl, *ast.ClassExpr, *ast.ClassDecl:
		return
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(v)
	}
}
