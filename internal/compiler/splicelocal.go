package compiler

// Direct-call closure splice -- the AST-tier counterpart of V8's inline-then-escape-analyze on a monomorphic
// local closure. A local `c` bound by a single `var/let/const c = <FuncLit>` whose EVERY reference is either
// the declaration or a DIRECT call `c(args)` cannot escape by construction: no bare use, no `return c`, no
// `g(c)`, no `c.name`, no reassignment can observe the function value. Such a `c` is never given a closure at
// all -- no OpMakeClosure, no upvalue boxes, no call frame. Each `c(args)` instead compiles the FuncLit's
// BODY INLINE in the enclosing function (compileSplicedCall): the arguments go into fresh temp slots, the
// parameters bind to them, and the body's free variables resolve to the enclosing frame's own slots
// naturally. Because the mark runs before the capture pre-pass and the marked FuncLit subtree is then hidden
// from it, a captured enclosing local used ONLY by the spliced closure never gets boxed either.
// `for (...) { const f = x => x + n; s += f(i) }` becomes `s += i + n`.
//
// SOUNDNESS -- the marking must NEVER be a false positive. It is gated by the same COUNTING INVARIANT the
// lenlocal / sralocal pre-passes use, safe by construction rather than by enumerating unsafe forms:
//
//   - A structural sweep of the function's own code (never descending into a nested function/class), over the
//     generated visitor (internal/ast/walk_generated.go; see capture.go), counts EVERY string field equal to
//     each name (strCount), an over-approximation of references to that name.
//   - A typed recognizer over the same nodes counts, per name, one `var/let/const c = <FuncLit>` declaration
//     and each recognized DIRECT CALL `c(args)` (CallExpr, Callee == Ident{c}, non-optional, no spread arg).
//     A recognized call increments strCount AND callCount in lockstep (the callee Ident is counted once and
//     NOT recursed into); its arguments are still walked.
//   - c is marked iff it has EXACTLY ONE FuncLit declaration AND strCount[c] == 1 + callCount[c]. ANY other
//     occurrence (a bare use, an alias, a call argument, a `return c`, a `c.name`, an optional call, a spread
//     call, a reassignment, a second binding) inflates strCount past 1+callCount and suppresses the mark.
//
// Additional gates: the function must be NON-SCRIPT (parent != nil) -- at script scope a var is a global, not
// a register, so "free vars are enclosing slots" fails; it must not be env-mode (direct eval) and must
// contain no `with` / bare `eval(...)`; the name must NOT be in the capture set (nestedCaptureNames); the name
// must not also be a parameter / self-name / nested-decl name (shadow risk, invisible to the string sweep);
// the single declaration must DOMINATE every call (all calls are strictly-later siblings of the declaration in
// its own statement list) so no call observes the pre-init TDZ / hoisted undefined; every call's arity must
// EXACTLY match the FuncLit's parameter count (the FuncLit is always spliced, never compiled, so there is no
// closure to fall back to); and the FuncLit must be SPLICEABLE (see spliceableFuncLit): a plain
// non-generator/async, unnamed function with simple parameters and a body built from expression statements,
// `return` (any position, any count), `if`, blocks, `var` declarations anywhere, and `for`/`while`/`do-while`
// loops, using no this/arguments/super/new.target and no nested function, class, or non-`var`/destructuring
// declaration -- EXCEPT a single leading `var c = <FuncLit>` decl that is itself a sound splice candidate
// (see spliceNestedClosures).
//
// Returns: compileSplicedCall allocates a shared RESULT SLOT (pre-initialized to undefined, so a path that
// falls off the end yields undefined) and sets funcCompiler.spliceRet before compiling the body via the
// general statement compiler; every `return` reached while spliceRet is set (compiler.go's `*ast.ReturnStmt`
// case) compiles to `Mov resultSlot, e; Jump join` instead of OpReturn -- it must never return from the
// ENCLOSING function. All the jumps are patched to the join point after the body.
//
// Nested splice: a candidate `mk` may itself be a real function only because its body declares a nested
// closure `c`. spliceNestedClosures recognizes the single such `c`, re-runs mk's own counting invariant to
// prove c cannot escape anywhere in mk's own code, and uses nestedCaptureNames over mk's body to catch a
// self/recursive reference or any capture from a deeper nested closure. c is then validated as its own
// splice candidate (capped by maxSpliceNestDepth). When mk splices, compileSplicedCall registers c into
// fc.spliceLocals / fc.spliceFuncs for the duration of mk's body compile, so every `c(args)` in it
// dispatches to a nested compileSplicedCall. More than one nested FuncLit decl, or one that fails ANY gate,
// is an unconditional bail (mk stays a real closure) -- never a partial splice.
//
// The invariant "a marked FuncLit is ALWAYS spliced, never compiled" fails loud: compileFuncLit panics if
// reached for a marked FuncLit (a mark/splice disagreement is a compiler bug, not a silent miss). Because
// the body compiles in the caller's own namespace there is no cloned upvalue alias key.
//
// IIFE splice: a directly-invoked FuncLit `(function(){...})()` reuses the same machinery with a simpler
// soundness argument: its callee is created and called at one syntactic site and is never bound to a name, so
// it cannot escape. Marking needs only spliceableFuncLit, a non-optional no-spread call, and an exact arity
// match. fc.spliceIIFEs (keyed by the callee *ast.FuncLit) is the IIFE counterpart of fc.spliceLocals.
//
// Loops and vars: compileSplicedCall performs a full-body var hoist: every `var`-kind IdentPat declaration
// anywhere in the body (spliceAllVarDecls: recurses through if-arms, blocks and loop bodies/for-heads, never
// across a nested-function boundary) gets its own fresh temp slot, pre-initialized to undefined and bound
// BEFORE any statement compiles, exactly like a parameter. Each `var x = e;` is then an ordinary assignment
// into the already-bound slot, and a var declared in a loop body persists as ONE slot across iterations
// (`var` is function-scoped).
//
// break/continue: the parser rejects "Illegal break statement" and an undefined label as early errors, so any
// break or continue surviving parse already binds to a loop/switch within that same body. spliceStmtOK never
// accepts a SwitchStmt or LabeledStmt, so the only legal targets in an accepted body are its own
// for/while/do-while loops, which compile inline with their ordinary pushLoop/popLoop. spliceStmtOK also
// requires an unlabeled break/continue.
//
// VAR-ONLY: `let`/`const` (spliceVarDeclOK rejects any Kind != "var") and destructuring targets bail: a
// block-scoped, TDZ'd, potentially per-iteration binding does not fit the "one fresh register, bound once
// before the body compiles" model, so the closure stays real.
//
// Dead uses: a statement `sink = c;` whose target is a WRITE-ONLY local (sraSinkSet: every occurrence of sink
// is a `var` declaration or the target of a plain assignment statement, so nothing reads it) counts toward
// the invariant as a dead use of c: strCount[c] == 1 + callCount[c] + deadUses[c]. The store is dropped
// (compileSinkAssign, which also emits no read of a spliced name), so it can observe nothing. The sink set
// is computed with the pre-splice capture set, a superset of what markSRALocals later uses, and the sinks a
// mark relied on are merged into sinkLocals unconditionally. Every dead use must be dominated by the
// declaration like a call: before it, a let/const read throws and a var read is undefined, and a dropped
// read is neither.

import (
	"slices"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
)

// spliceInfo describes one marked splice-local: its FuncLit, its (simple) parameter names, and any
// splice-local declared inside ITS OWN body (a single `var c = <FuncLit>` prologue decl that is itself a
// splice candidate — see spliceNestedClosures). nested is nil/empty for a body with no nested splice.
type spliceInfo struct {
	fn     *ast.FuncLit
	params []string
	nested map[string]*spliceInfo
	// iifes are the immediately-invoked FuncLits in fn's own body that are themselves spliceable: they
	// splice where they stand when fn's body is inlined (compileSplicedCall registers them), instead of
	// being a nested function that makes fn unspliceable.
	iifes map[*ast.FuncLit]*spliceInfo
	// name is the function's name when fn carries none: a declaration's, a binding's (NamedEvaluation).
	// A stack trace shows the spliced body's frame by it (inlineRun).
	name string
	// proto is 1 + the FuncProto index of the compiled function whose body this is, when it is spliced
	// away from where it stands (a closure of another function, an inlined callee); 0 otherwise.
	proto int
}

// frameName is the name a stack trace shows the spliced function's frame by.
func (si *spliceInfo) frameName() string {
	if si.fn.Name != "" {
		return si.fn.Name
	}
	return si.name
}

// spliceUnit makes the unit the spliced body compiles in (bytecode.FuncProto.UnitUp): the function's
// own, when the compiler compiled it too, else one of its own, which Artifact.SpliceUnits records
// once a function compiles inside it (compiler.unitUp).
func (fc *funcCompiler) spliceUnit(si *spliceInfo) {
	c := fc.c
	if si.proto > 0 {
		c.unitLink, c.unitSplice = int32(si.proto), nil
		return
	}
	c.unitSplice = &splicedUnit{si: si, up: c.unitLink, outer: c.unitSplice}
}

// splicedUnit is a spliced body's unit, not yet recorded (link 0): up is the unit around it, unless
// that is another such, outer.
type splicedUnit struct {
	si    *spliceInfo
	up    int32
	outer *splicedUnit
	link  int32
}

// unitUp is the unit the code compiling now is in, recording the spliced bodies' units it is in.
func (c *compiler) unitUp() int32 {
	if c.unitSplice != nil {
		c.unitLink, c.unitSplice = c.spliceLink(c.unitSplice), nil
	}
	return c.unitLink
}

func (c *compiler) spliceLink(u *splicedUnit) int32 {
	if u.link == 0 {
		up := u.up
		if u.outer != nil {
			up = c.spliceLink(u.outer)
		}
		at := int32(-1)
		if off, ok := ast.TextOffset(c.art.Source, u.si.fn.Source); ok {
			at = int32(off)
		}
		c.art.SpliceUnits = append(c.art.SpliceUnits, bytecode.SpliceUnit{Name: u.si.frameName(), At: at, Up: up})
		u.link = -int32(len(c.art.SpliceUnits))
	}
	return u.link
}

// spliceReturn is the active return-redirect context for a spliced body currently being compiled:
// every `return` reached by compileStmt while this is set writes into slot and jumps to the join point
// patched at the end of compileSplicedCall, instead of emitting OpReturn. See funcCompiler.spliceRet.
type spliceReturn struct {
	slot  uint16
	jumps []int
	// sra, set by a factory-replaced declaration (factorysra.go), sends the return of sra.lit to the
	// declaration's field slots instead of building the literal into slot.
	sra *spliceSRA
	// ctx, set by the general inliner (inline.go), is the join point as a break target: a `return`
	// inside a try of the inlined body crosses that try's handlers to it (emitAbruptJump).
	ctx *loopCtx
}

// markSpliceLocals runs the direct-call-closure-splice pre-pass over this function's body and populates
// fc.spliceLocals (name → info) and fc.spliceFuncs (the marked FuncLit set, so the caller can hide those
// subtrees from the capture pre-pass). It returns the marked FuncLit set. capNames is the FULL capture set
// from nestedCaptureNames (before hiding any splice subtree) — used to reject a name that escapes into any
// nested closure. Runs BEFORE the capture set is finalized (needs only AST + capNames).
func (fc *funcCompiler) markSpliceLocals(body []ast.Stmt, paramNames []string, capNames *captureSet) map[*ast.FuncLit]bool {
	// Env-mode (direct eval) resolves names at runtime, invisibly to static marking — nothing qualifies
	// (applies to BOTH the named-local and the IIFE path).
	if fc.envMode() {
		return nil
	}
	// The script-scope (fc.parent == nil) bail gates ONLY the named-local loop below. A script-scope
	// `var c = <FuncLit>` binding is a global that eval / another script / a global-object read could observe
	// or reassign, which the counting invariant cannot see, so a NAMED splice-local at script scope is
	// escape-unsound. An IIFE callee is never bound to a name, so the IIFE loop runs at ANY scope (its own
	// vars hoist to <main>-frame register slots while its free vars resolve to globals).
	sc := newSpliceScanner()
	defer sc.free()
	for _, s := range body {
		sc.node(s)
	}
	// A `with` (rebinds names to a with-object property) or a direct `eval(...)` (observes a name) disables
	// the whole pass conservatively.
	if sc.sawWith || sc.sawEval {
		return nil
	}
	// Names bound elsewhere than by our FuncLit declaration — invisible to the body string sweep — would let
	// a same-named SHADOW route the splice to the wrong binding. Exclude them up front.
	blocked := map[string]bool{"arguments": true}
	if fc.selfName != "" {
		blocked[fc.selfName] = true
	}
	for _, pn := range paramNames {
		blocked[pn] = true
	}
	for name := range sc.other {
		blocked[name] = true
	}

	var marked map[*ast.FuncLit]bool
	sites := newSpliceSites(body)
	// The write-only locals of this body (spliceSinkSet), computed the first time a candidate has an
	// occurrence the counting invariant cannot place: a statement `sink = c;` stores c into a local nothing
	// ever reads, so it neither reads c as a value nor lets it escape — a DEAD use (the store is dropped,
	// compileSinkAssign). deadUses(c) is the number of such statements naming c as the whole value.
	var sinks map[string]bool
	sinksDone := false
	deadUses := func(name string) (int, []string) {
		if !sinksDone {
			sinksDone = true
			sinks = fc.spliceSinkSet(body, blocked, capNames)
		}
		n := 0
		var used []string
		for s := range sinks {
			if k := sc.identAssign[[2]string{s, name}]; k > 0 {
				n += k
				used = append(used, s)
			}
		}
		return n, used
	}
	// Named splice-locals: ONLY at nested (non-script) scope — see the parent==nil note at the top of this
	// function. At script scope `c` is a global binding the counting invariant cannot fully account for.
	for name, fn := range sc.funcLit {
		if fc.parent == nil {
			break // script scope: named-local splice is escape-unsound (c is a global); IIFE loop still runs
		}
		if blocked[name] || name == "" {
			continue
		}
		if sc.declCnt[name] != 1 {
			continue // more than one FuncLit declaration for the name (or mixed with a non-FuncLit binding)
		}
		// The counting invariant: every string occurrence is the single declaration target, a recognized
		// direct-call callee, or the whole value of a store to a write-only local (a dead use). Any other
		// reference inflates strCount and disqualifies the name.
		var usedSinks []string
		dead := 0
		if sc.strCount[name] != 1+sc.callCount[name] {
			dead, usedSinks = deadUses(name)
			if dead == 0 || sc.strCount[name] != 1+sc.callCount[name]+dead {
				continue
			}
		}
		// A captured name escapes into another nested closure (or is a self-reference from its own body) —
		// the closure value is observed as a value there.
		if capNames != nil && capNames.has(name) {
			continue
		}
		params, nested, iifes, ok := spliceableFuncLit(fc, fn, 0)
		if !ok {
			continue
		}
		// Every call must exactly match the parameter count (a marked FuncLit is always spliced — there is
		// no closure to fall back to for a mismatched call).
		arityOK := true
		for _, call := range sc.calls[name] {
			if !spliceArityOK(fn, params, len(call.Args)) {
				arityOK = false
				break
			}
		}
		if !arityOK {
			continue
		}
		// The declaration must dominate every call (no call observes the pre-init TDZ / hoisted undefined):
		// all calls are strictly-later siblings of the declaration within its own statement list.
		if !spliceDeclDominatesCalls(sites, name, sc.callCount[name]) {
			continue
		}
		if dead > 0 && !spliceDeclDominatesDeadUses(sites, name, sinks, dead) {
			continue
		}
		if !spliceCallsSeeSameBindings(sites, name, fn, params) {
			continue
		}
		if fc.spliceLocals == nil {
			fc.spliceLocals = map[string]*spliceInfo{}
			fc.spliceFuncs = map[*ast.FuncLit]bool{}
			marked = map[*ast.FuncLit]bool{}
		}
		fc.spliceLocals[name] = &spliceInfo{fn: fn, params: params, nested: nested, iifes: iifes, name: name}
		fc.spliceFuncs[fn] = true
		marked[fn] = true
		for _, s := range usedSinks {
			if fc.spliceSinks == nil {
				fc.spliceSinks = map[string]bool{}
			}
			fc.spliceSinks[s] = true
		}
	}
	// IIFE splice: a directly-invoked FuncLit cannot escape by construction (created and called at one
	// syntactic site, never bound to a name), so it needs no counting invariant and no dominance check; only
	// spliceability (spliceableFuncLit) and an exact-arity, non-optional, no-spread call site gate it (the
	// scanner already filtered the optional/spread cases out of sc.iifes). The parent==nil gate does not apply:
	// an unnamed callee has no global binding for the counting invariant to miss. At script scope the IIFE's
	// own hoisted vars become <main>-frame register slots and its free vars resolve to globals.
	for _, call := range sc.iifes {
		fn := call.Callee.(*ast.FuncLit)
		params, nested, iifes, ok := spliceableFuncLit(fc, fn, 0)
		if !ok {
			continue
		}
		if !spliceArityOK(fn, params, len(call.Args)) {
			continue // arity must fit — the FuncLit is always spliced, no closure fallback
		}
		// Do not splice a body scalar replacement would fold. Splicing takes the body off compileFunc, and
		// markSRALocals is only wired there, so splicing an IIFE that declares a foldable local object literal
		// trades an object that would never have been allocated for one that is. Declining is always safe: the
		// IIFE compiles as an ordinary function, where markSRALocals re-checks every gate.
		if sraWouldFold(fn.Body) {
			continue
		}
		if fc.spliceLocals == nil {
			fc.spliceLocals = map[string]*spliceInfo{}
			fc.spliceFuncs = map[*ast.FuncLit]bool{}
			marked = map[*ast.FuncLit]bool{}
		}
		if fc.spliceIIFEs == nil {
			fc.spliceIIFEs = map[*ast.FuncLit]*spliceInfo{}
		}
		fc.spliceIIFEs[fn] = &spliceInfo{fn: fn, params: params, nested: nested, iifes: iifes}
		fc.spliceFuncs[fn] = true // hidden from the capture pre-pass; compileFuncLit panics if ever reached (it won't — intercepted at the call site)
		marked[fn] = true         // so nestedCaptureNamesSkip hides it AND collectSpliceBodyNames picks up its body names
	}
	// Collect the names referenced inside every marked body (their accesses become own-code after inlining,
	// so the later own-code pre-passes must exclude them — see spliceBodyNames).
	if len(marked) > 0 {
		fc.spliceBodyNames = map[string]bool{}
		for fn := range marked {
			collectSpliceBodyNames(fn.Body, fc.spliceBodyNames)
		}
	}
	return marked
}

// enableSpliceCallerGuard gates spliceableFuncLit's refusal of a sloppy body that makes a real call
// (Function.prototype.caller would see the enclosing function). Off reproduces the unguarded splice.
var enableSpliceCallerGuard = true

// SetSpliceCallerGuardForTest is the ablation knob for that refusal.
func SetSpliceCallerGuardForTest(v bool) (restore func()) {
	old := enableSpliceCallerGuard
	enableSpliceCallerGuard = v
	return func() { enableSpliceCallerGuard = old }
}

// spliceBodyHasRealCall is bodyHasCall (closuresplice.go) minus the calls the splice itself inlines: a
// direct call of a nested splice-local name, and a nested IIFE. Their arguments are still searched.
func spliceBodyHasRealCall(body []ast.Stmt, nested map[string]*spliceInfo, iifes map[*ast.FuncLit]*spliceInfo) bool {
	v := &realCallFinder{nested: nested, iifes: iifes}
	for _, st := range body {
		v.VisitNode(st)
	}
	return v.found
}

type realCallFinder struct {
	nested map[string]*spliceInfo
	iifes  map[*ast.FuncLit]*spliceInfo
	found  bool
}

func (v *realCallFinder) VisitString(string) {}

func (v *realCallFinder) VisitNode(n any) {
	if n == nil || v.found {
		return
	}
	switch t := n.(type) {
	case *ast.CallExpr:
		spliced := false
		switch c := t.Callee.(type) {
		case *ast.Ident:
			spliced = v.nested[c.Name] != nil
		case *ast.FuncLit:
			spliced = v.iifes[c] != nil
		}
		if !spliced {
			v.found = true
			return
		}
		for _, a := range t.Args {
			v.VisitNode(a)
		}
		return
	case *ast.NewExpr, *ast.TaggedTemplateExpr, *ast.SuperCallExpr:
		v.found = true
		return
	case *ast.FuncLit, *ast.FuncDecl, *ast.ClassExpr, *ast.ClassDecl:
		return
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(v)
	}
}

// enableSpliceSinks gates the dead-use rule of markSpliceLocals: `sink = c;` into a write-only local
// does not stop c from being spliced. Off, such a store is an escape of c, as before.
var enableSpliceSinks = true

// SetSpliceSinksForTest is the ablation knob for the splice dead-use rule.
func SetSpliceSinksForTest(v bool) (restore func()) {
	old := enableSpliceSinks
	enableSpliceSinks = v
	return func() { enableSpliceSinks = old }
}

// spliceSinkSet returns the write-only locals of body for the splice's dead-use rule: sraSinkSet's
// definition (every occurrence is a `var` declaration target or the target of a plain assignment
// statement, so nothing reads the variable), with markSRALocals' exclusions taken from what is known
// BEFORE the capture set is final. capNames is the full pre-splice capture set, a superset of both the
// final one and spliceBodyNames, so every name returned here also passes markSRALocals' own test; the
// marks that rely on one record it in fc.spliceSinks, which compileFunc merges into sinkLocals so the
// stores are dropped regardless. Function code only: a script's completion value would observe the
// assignment's value.
func (fc *funcCompiler) spliceSinkSet(body []ast.Stmt, blocked map[string]bool, capNames *captureSet) map[string]bool {
	if !enableSpliceSinks || capNames == nil || fc.cptnReg >= 0 {
		return nil
	}
	ssc := newSRAScanner(nil)
	for _, s := range body {
		ssc.node(s)
	}
	return sraSinkSet(ssc, func(name string) bool {
		_, local := fc.locals[name]
		return local && !blocked[name] && !capNames.has(name)
	})
}

// collectSpliceBodyNames adds every string field in the spliced bodies' subtrees to names (an over-
// approximation of the names those inlined bodies reference), reusing the capture collector's shape:
// an unconditional structural sweep with NO boundary logic — it deliberately recurses through every
// nested function/class too (mirrors capture.go's whole-subtree-hide, not its boundary-stopping): it builds
// the over-approximated name set for an already-marked spliced body, which may itself contain a nested
// splice-local closure).
func collectSpliceBodyNames(body []ast.Stmt, names map[string]bool) {
	c := &spliceStringCollector{names: names}
	for _, s := range body {
		if w, ok := any(s).(walkable); ok {
			w.WalkChildren(c)
		}
	}
}

// spliceStringCollector implements ast.Visitor for collectSpliceBodyNames: VisitNode recurses
// unconditionally via the child's own WalkChildren (generated, see internal/ast/walk_generated.go),
// VisitString records every string field — no type-switch, no boundary anywhere.
type spliceStringCollector struct {
	names map[string]bool
}

func (c *spliceStringCollector) VisitNode(child any) {
	if w, ok := child.(walkable); ok {
		w.WalkChildren(c)
	}
}

func (c *spliceStringCollector) VisitString(s string) {
	c.names[s] = true
}

// spliceableFuncLit reports whether fn can be inlined at each call site and returns its parameter names and
// any nested splice-local declared in its own body. It admits a plain, unnamed, non-generator / non-async
// function or arrow with SIMPLE parameters (no default / rest / destructuring, no duplicates) whose body is
// built from expression statements, `return`, `if`, blocks, `var` declarations anywhere, and
// `for`/`while`/`do-while` loops (see spliceBodyOK), using no this / arguments / super / new.target and no
// nested function, class, or non-`var`/destructuring declaration -- EXCEPT a single leading
// `var c = <FuncLit>` decl that is itself a splice candidate (see spliceNestedClosures). depth is fn's own
// nesting level, capped by maxSpliceNestDepth to bound recursion / code growth.
func spliceableFuncLit(fc *funcCompiler, fn *ast.FuncLit, depth int) ([]string, map[string]*spliceInfo, map[*ast.FuncLit]*spliceInfo, bool) {
	if fn.IsGenerator || fn.IsAsync || fn.IsMethod || fn.Name != "" {
		return nil, nil, nil, false
	}
	params := make([]string, 0, len(fn.Params))
	seen := map[string]bool{}
	for _, p := range fn.Params {
		if p.Pat != nil || p.Default != nil || p.Rest || p.Name == "" || seen[p.Name] {
			return nil, nil, nil, false
		}
		seen[p.Name] = true
		params = append(params, p.Name)
	}
	if fn.Rest != "" { // a plain `...rest`: a fresh array of the extra arguments, bound like a parameter
		if seen[fn.Rest] {
			return nil, nil, nil, false
		}
		seen[fn.Rest] = true
	}
	// Is there a single accepted nested-splice closure in fn's own body? Must run BEFORE spliceBodyOK,
	// which needs to know which (if any) single prologue FuncLit decl to allow through.
	nested, ok := fc.spliceNestedClosures(fn, depth)
	if !ok {
		return nil, nil, nil, false
	}
	iifes, ok := fc.spliceNestedIIFEs(fn.Body, depth)
	if !ok {
		return nil, nil, nil, false
	}
	if !spliceBodyOK(fn.Body, nested, iifes) {
		return nil, nil, nil, false
	}
	// A SLOPPY function's activation is observable through the legacy Function.prototype.caller
	// accessor: a sloppy function the body calls can read its .caller and must find this function,
	// where the spliced body would make it find the enclosing one (or null at script scope). So a
	// sloppy body that makes a real call refuses, as the guarded splice does (closuresplice.go). A
	// call of a nested splice-local or a nested IIFE is not a real call -- it is spliced too, and its
	// own body passes this same test one level down. (The FuncLit's strictness is the enclosing
	// function's: a directive prologue is refused by spliceBodyOK. Implicit calls -- a getter, a
	// valueOf -- are not refused, exactly as in the guarded splice.)
	if enableSpliceCallerGuard && !fc.strict && spliceBodyHasRealCall(fn.Body, nested, iifes) {
		return nil, nil, nil, false
	}
	// A var-decl name must not collide with a parameter name (the two bindings would alias the same slot) and
	// must not repeat another var-decl name anywhere else in the body (bail rather than model which
	// declaration "wins": an if/else that both declare `var t` share ONE binding in real JS).
	// spliceAllVarDecls already excludes the accepted nested-closure decl by name, so this loop doubles as
	// the ordinary param-collision check.
	for _, d := range spliceAllVarDecls(fn.Body, nested) {
		if seen[d.name] {
			return nil, nil, nil, false
		}
		seen[d.name] = true
	}
	return params, nested, iifes, true
}

// spliceBodyOK reports whether body is a spliceable body: a sequence of statements built from expression
// statements, empty statements, `return` (any position, any number; its control flow is redirected, not
// restricted, see funcCompiler.spliceRet), `if`, blocks, `var` declarations, and `for`/`while`/`do-while`
// loops, all recursively (spliceStmtOK), containing no forbidden node anywhere in its subtree (nested
// function/class, any this/arguments/super/new.target/yield/await, a `with`, a `let`/`const`, or a
// destructuring var target), and NO directive prologue: a directive-position string literal (e.g.
// `"use strict"`) would change the FuncLit's strictness relative to the enclosing function, so any bare
// string-literal statement bails.
//
// A `var` declaration is valid anywhere spliceStmtOK reaches (top level, an if-arm, a nested block, a loop
// body, or a ForStmt's own head). spliceStmtOK checks shape and spliceHasForbidden checks forbidden content,
// each walking the whole body.
//
// nested is the caller's spliceNestedClosures result: at most one name -> spliceInfo, naming the SINGLE
// `var c = <FuncLit>` decl (always in fn's LEADING run) that a separate counting-invariant pass already
// proved is itself a sound splice candidate. Both spliceStmtOK and spliceHasForbidden thread `nested` down
// (via spliceVarDeclOK) so THAT one decl's FuncLit init is accepted; any other FuncLit-valued var bails.
func spliceBodyOK(body []ast.Stmt, nested map[string]*spliceInfo, iifes map[*ast.FuncLit]*spliceInfo) bool {
	for _, s := range body {
		if !spliceStmtOK(s, nested) {
			return false // any disallowed statement shape (loop-kind other than for/while/do-while, switch,
			// try, labeled, with, using, let/const, destructuring var, …) anywhere in the subtree
		}
	}
	for _, s := range body {
		if spliceHasForbiddenIIFE(s, nested, iifes) {
			return false // a nested function/class, this/arguments/super/new.target/yield/await, `with`, …
		}
	}
	return true
}

// spliceStmtOK reports whether s has a spliceable STRUCTURAL shape, recursively: an expression statement
// (not a bare string-literal directive), an empty statement, a `return` (any position, any nesting), an `if`
// (both arms re-checked), a block, a `var` declaration (shape-gated by spliceVarDeclOK, which threads
// nested through so the single accepted nested-splice-closure init is allowed), an unlabeled
// `break`/`continue` (sound because the parser guarantees any break/continue surviving parse targets a
// loop/switch WITHIN this same body, and switch/labeled statements are never an accepted shape), or a
// `for` / `while` / `do-while` loop -- a for-loop's Init must be nil, a `var`-kind VarDecl, or a plain
// ExprStmt (Test/Update are expressions, walked for forbidden content); the loop body is re-checked
// recursively. Anything else -- `for-in`/`for-of`, switch, try, labeled statement, with, using, a labeled
// break/continue, or a non-var declaration -- bails, independent of spliceHasForbidden's own rejection
// of the same shapes.
func spliceStmtOK(s ast.Stmt, nested map[string]*spliceInfo) bool {
	switch st := s.(type) {
	case *ast.ExprStmt:
		if _, ok := st.X.(*ast.StringLit); ok {
			return false // a directive (`"use strict"`, …) or bare string statement — strictness hazard
		}
		return true
	case *ast.EmptyStmt:
		return true
	case *ast.ReturnStmt:
		return true
	case *ast.BreakStmt:
		return st.Label == "" // a labeled break could only legally target a LabeledStmt, never an accepted shape
	case *ast.ContinueStmt:
		return st.Label == ""
	case *ast.VarDecl:
		return spliceVarDeclOK(st, nested)
	case *ast.IfStmt:
		if !spliceStmtOK(st.Then, nested) {
			return false
		}
		if st.Else != nil && !spliceStmtOK(st.Else, nested) {
			return false
		}
		return true
	case *ast.BlockStmt:
		for _, bs := range st.Body {
			if !spliceStmtOK(bs, nested) {
				return false
			}
		}
		return true
	case *ast.ForStmt:
		switch init := st.Init.(type) {
		case nil:
			// no head declaration
		case *ast.VarDecl:
			if !spliceVarDeclOK(init, nested) {
				return false
			}
		case *ast.ExprStmt:
			// a plain assignment/expression head — nothing structural beyond the generic forbidden walk
		default:
			return false // e.g. a `using` head — never spliceable
		}
		return spliceStmtOK(st.Body, nested)
	case *ast.WhileStmt:
		return spliceStmtOK(st.Body, nested)
	case *ast.DoWhileStmt:
		return spliceStmtOK(st.Body, nested)
	default:
		return false // for-in, for-of, switch, try, labeled, with, using, function/class decl, …
	}
}

// spliceVarDeclOK is the STRUCTURAL shape gate spliceStmtOK/spliceHasForbidden apply to a `*ast.VarDecl`
// reachable anywhere in a spliceable body: Kind must be "var" (`let`/`const` are block-scoped/TDZ'd, not
// a hoistable plain register); every binding's target must be a plain `*ast.IdentPat` (no single leaf
// name to hoist otherwise); a binding's `Init`, if present, must not be a `*ast.ClassExpr` -- a bare
// `var x;` (nil Init) is fine, it hoists to undefined; and an `Init` that IS a `*ast.FuncLit` is accepted
// ONLY when it is exactly the single nested-splice closure `nested` already proved sound for that name
// (same FuncLit pointer; nested is populated exclusively from fn's LEADING run by spliceNestedClosures).
func spliceVarDeclOK(vd *ast.VarDecl, nested map[string]*spliceInfo) bool {
	if vd.Kind != "var" {
		return false
	}
	for bi := range vd.Bindings {
		b := &vd.Bindings[bi]
		ip, isIdent := b.Target.(*ast.IdentPat)
		if !isIdent {
			return false
		}
		if b.Init == nil {
			continue
		}
		switch init := b.Init.(type) {
		case *ast.ClassExpr:
			return false
		case *ast.FuncLit:
			if nested[ip.Name] == nil || nested[ip.Name].fn != init {
				return false // would reintroduce a nested closure hidden from the capture pre-pass
			}
		}
	}
	return true
}

// spliceBodyDecl is one `var <name> = <init>;` binding (init may be nil for a bare `var name;`), in source
// order.
type spliceBodyDecl struct {
	name string
	init ast.Expr
}

// spliceAllVarDecls returns EVERY `var`-kind IdentPat declaration reachable in body -- recursively through
// if-arms, blocks, and for/while/do-while bodies (and a ForStmt's own `var` head) -- in source order,
// EXCLUDING any name that is a nested-splice-local (nested[name] != nil: never a real variable; see
// compileSplicedCall). Both the param-collision check (spliceableFuncLit) and the hoist pass
// (compileSplicedCall) need every declared name. Precondition: spliceBodyOK(body, nested) has verified the
// shape; a destructuring target (already rejected by spliceVarDeclOK) is skipped defensively.
func spliceAllVarDecls(body []ast.Stmt, nested map[string]*spliceInfo) []spliceBodyDecl {
	var decls []spliceBodyDecl
	spliceCollectVarDecls(body, nested, &decls)
	return decls
}

func spliceCollectVarDecls(body []ast.Stmt, nested map[string]*spliceInfo, out *[]spliceBodyDecl) {
	for _, s := range body {
		spliceCollectVarDeclsStmt(s, nested, out)
	}
}

// spliceCollectVarDeclsStmt recurses through exactly the same statement shapes spliceStmtOK accepts (if/
// block/for/while/do-while), collecting every `var` binding it finds. It never crosses a nested-function
// boundary; a binding whose Init is the accepted nested-splice FuncLit is still collected BY NAME and the
// caller filters it out via nested[name] != nil.
func spliceCollectVarDeclsStmt(s ast.Stmt, nested map[string]*spliceInfo, out *[]spliceBodyDecl) {
	switch st := s.(type) {
	case *ast.VarDecl:
		if st.Kind != "var" {
			break // a let/const is scoped, not hoisted: only the general inliner admits one (inlineLexicals)
		}
		for i := range st.Bindings {
			b := &st.Bindings[i]
			ip, isIdent := b.Target.(*ast.IdentPat)
			if !isIdent {
				continue
			}
			if nested[ip.Name] != nil {
				continue // nested-splice-local: not a real variable, no slot
			}
			*out = append(*out, spliceBodyDecl{name: ip.Name, init: b.Init})
		}
	case *ast.IfStmt:
		spliceCollectVarDeclsStmt(st.Then, nested, out)
		if st.Else != nil {
			spliceCollectVarDeclsStmt(st.Else, nested, out)
		}
	case *ast.BlockStmt:
		spliceCollectVarDecls(st.Body, nested, out)
	case *ast.ForStmt:
		if vd, ok := st.Init.(*ast.VarDecl); ok {
			spliceCollectVarDeclsStmt(vd, nested, out)
		}
		spliceCollectVarDeclsStmt(st.Body, nested, out)
	case *ast.WhileStmt:
		spliceCollectVarDeclsStmt(st.Body, nested, out)
	case *ast.DoWhileStmt:
		spliceCollectVarDeclsStmt(st.Body, nested, out)
	}
}

// spliceNestedIIFEs finds the immediately-invoked FuncLits in body's own code (not inside another nested
// function) and validates each as a splice of its own, one level deeper: non-optional, no spread, exact
// arity, spliceable, and no literal scalar replacement would have folded. It reports ok=false if any is
// not -- that FuncLit would then be a real nested function, which already makes body unspliceable -- so a
// caller never has to tell the two apart.
func (fc *funcCompiler) spliceNestedIIFEs(body []ast.Stmt, depth int) (map[*ast.FuncLit]*spliceInfo, bool) {
	var calls []*ast.CallExpr
	f := &iifeFinder{calls: &calls}
	for _, s := range body {
		f.VisitNode(s)
	}
	if len(calls) == 0 {
		return nil, true
	}
	if depth+1 >= maxSpliceNestDepth {
		return nil, false
	}
	out := map[*ast.FuncLit]*spliceInfo{}
	for _, c := range calls {
		fl := c.Callee.(*ast.FuncLit)
		if c.Optional || hasSpreadArg(c.Args) || sraWouldFold(fl.Body) {
			return nil, false
		}
		params, nested, iifes, ok := spliceableFuncLit(fc, fl, depth+1)
		if !ok || !spliceArityOK(fl, params, len(c.Args)) {
			return nil, false
		}
		out[fl] = &spliceInfo{fn: fl, params: params, nested: nested, iifes: iifes}
	}
	return out, true
}

// iifeFinder collects `(function(){...})(args)` calls, stopping at every other function or class body
// (an IIFE's own body is its own spliceNestedIIFEs's business), but walking an IIFE's arguments.
type iifeFinder struct{ calls *[]*ast.CallExpr }

func (f *iifeFinder) VisitString(string) {}
func (f *iifeFinder) VisitNode(n any) {
	switch t := n.(type) {
	case *ast.CallExpr:
		if _, ok := t.Callee.(*ast.FuncLit); ok {
			*f.calls = append(*f.calls, t)
			for _, a := range t.Args {
				f.VisitNode(a)
			}
			return
		}
	case *ast.FuncLit, *ast.FuncDecl, *ast.ClassDecl, *ast.ClassExpr:
		return
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(f)
	}
}

// spliceArityOK reports whether a call passing nargs arguments can splice fn: exactly its parameters, or
// at least them when a `...rest` takes the remainder (none at all is an empty rest array).
func spliceArityOK(fn *ast.FuncLit, params []string, nargs int) bool {
	if fn.Rest != "" {
		return nargs >= len(params)
	}
	return nargs == len(params)
}

// maxSpliceNestDepth bounds how many levels deep a chain of nested splice-locals (mk -> c -> d -> ...) may
// recurse. Each level re-validates its own body from scratch, so an unbounded chain would cost unbounded
// compile time / inlined code size for a pathological input.
const maxSpliceNestDepth = 4

// spliceLeadingFuncLitDecls returns, in source order, every binding in body's LEADING run of statements
// (the same "decls-first" prologue spliceBodyOK recognizes: consecutive `var`-kind VarDecl statements from
// index 0) whose target is a plain `*ast.IdentPat` and whose Init is a `*ast.FuncLit` — i.e. every candidate
// nested-splice-closure declaration. This is intentionally permissive/independent of spliceBodyOK (which
// needs THIS result — via spliceNestedClosures — to decide whether a FuncLit prologue init is acceptable):
// a body with some other prologue-shape defect (a destructuring target, a `let`, …) may still show up here;
// spliceBodyOK re-validates the full shape independently and rejects it regardless of what this reports.
func spliceLeadingFuncLitDecls(body []ast.Stmt) []spliceBodyDecl {
	var decls []spliceBodyDecl
	for _, s := range body {
		vd, ok := s.(*ast.VarDecl)
		if !ok || vd.Kind != "var" {
			break
		}
		for bi := range vd.Bindings {
			b := &vd.Bindings[bi]
			ip, isIdent := b.Target.(*ast.IdentPat)
			if !isIdent || b.Init == nil {
				continue
			}
			if _, isFn := b.Init.(*ast.FuncLit); isFn {
				decls = append(decls, spliceBodyDecl{name: ip.Name, init: b.Init})
			}
		}
	}
	return decls
}

// spliceNestedClosures recognizes the ONE nested splice-local closure fn's own body may declare -- the
// `mk = function(i){ var c = function(x){...}; return c(i); }` shape, letting mk itself splice by
// inlining c wherever mk's body calls it. Returns (nil, true) when fn.Body has no `var _ = <FuncLit>`
// prologue decl at all (the common case). Returns (nil, false) -- a BAIL, never a false accept -- when:
// more than one such prologue decl exists (a sibling closure could reference the first one; nothing short
// of a full nested-capture analysis rules that out); the recursion depth cap is reached; or the single
// candidate fails ANY gate below.
//
// SOUNDNESS: with EXACTLY ONE nested FuncLit `c` in fn's body and no other nested function/class anywhere
// in it (spliceBodyOK / spliceHasForbidden enforce that independently once this returns), nothing but c
// ITSELF could capture c — a sibling closure that might alias/leak it cannot exist. So the counting
// invariant markSpliceLocals uses for a top-level name is COMPLETE when run over fn's own body here: every
// string occurrence of c in fn's OWN code (never descending into c's body — a separate scope) is either the
// declaration or a recognized direct call, and nestedCaptureNames(fn.Params, fn.Body) — which DOES descend
// into c's body, since c is a nested subtree from fn's point of view — catches both a self/recursive
// reference from inside c's own body and any (impossible, by the one-FuncLit premise, but checked anyway)
// capture from a deeper nested closure.
func (fc *funcCompiler) spliceNestedClosures(fn *ast.FuncLit, depth int) (map[string]*spliceInfo, bool) {
	leading := spliceLeadingFuncLitDecls(fn.Body)
	if len(leading) == 0 {
		return nil, true
	}
	if len(leading) > 1 {
		return nil, false // sibling-capture hazard
	}
	if depth >= maxSpliceNestDepth {
		return nil, false // recursion-depth cap
	}
	name := leading[0].name
	cFn, _ := leading[0].init.(*ast.FuncLit)

	// A fresh scanner over fn's OWN body only (mirrors markSpliceLocals exactly, one level down): counts
	// every string occurrence of name (strCount), every recognized direct call `name(args)` (callCount,
	// calls), the single FuncLit declaration (declCnt, funcLit), and any other nested-function/class-bound
	// name (other) — plus the sawWith/sawEval whole-pass bail.
	sc := newSpliceScanner()
	defer sc.free()
	for _, s := range fn.Body {
		sc.node(s)
	}
	if sc.sawWith || sc.sawEval {
		return nil, false
	}
	// Exactly the top-level blocked set, one level down: "arguments", any param of fn (spliceableFuncLit's
	// own top gate already guarantees fn.Name == "", so no self-name to add here), and any name bound by a
	// nested function/class DECLARATION inside fn's body.
	blocked := map[string]bool{"arguments": true}
	for _, p := range fn.Params {
		if p.Name != "" {
			blocked[p.Name] = true
		}
	}
	for n := range sc.other {
		blocked[n] = true
	}
	if blocked[name] {
		return nil, false
	}
	if sc.declCnt[name] != 1 {
		return nil, false // shouldn't happen (spliceLeadingFuncLitDecls found exactly one) — defensive
	}
	// The counting invariant: every string occurrence of name in fn's own code is the declaration or a
	// recognized direct-call callee.
	if sc.strCount[name] != 1+sc.callCount[name] {
		return nil, false
	}
	// Escapes into c's OWN body (a self/recursive reference) or — defensively — any other nested subtree of
	// fn: nestedCaptureNames descends into every nested FuncLit/ClassExpr, so it sees a reference to `name`
	// occurring inside c's body even though the scanner above never walked there.
	_, capNamesFn := fc.c.nestedCaptureNames(fn.Params, fn.Body)
	if capNamesFn.has(name) {
		return nil, false
	}
	// c must itself be a sound splice candidate — recursively, one nesting level deeper (bounding growth via
	// maxSpliceNestDepth above). c's own nested closures (if any) come back in cNested.
	cParams, cNested, cIIFEs, ok := spliceableFuncLit(fc, cFn, depth+1)
	if !ok {
		return nil, false
	}
	// Every call must exactly match c's parameter count (c, once accepted, is ALWAYS spliced — there is no
	// closure to fall back to for a mismatched call).
	for _, call := range sc.calls[name] {
		if !spliceArityOK(cFn, cParams, len(call.Args)) {
			return nil, false
		}
	}
	// The declaration must dominate every call, exactly as at the top level.
	if !spliceDeclDominatesCalls(newSpliceSites(fn.Body), name, sc.callCount[name]) {
		return nil, false
	}
	return map[string]*spliceInfo{name: {fn: cFn, params: cParams, nested: cNested, iifes: cIIFEs}}, true
}

// spliceHasForbidden reports whether n's subtree contains a node that cannot be safely spliced into the
// enclosing frame: a nested function/class (would capture unboxed enclosing locals after the subtree is
// hidden from the capture pre-pass), a non-`var` or destructuring declaration (`*ast.FuncDecl`/
// `*ast.ClassDecl`/`*ast.UsingDecl` unconditionally; a `*ast.VarDecl` only when spliceVarDeclOK's shape gate
// rejects it), a dynamic-`this` / arguments / super / new.target reference (splicing would rebind them to
// the enclosing function's), a yield/await (cannot appear, rejected defensively), or a `with`. nested is
// threaded through as in spliceStmtOK/spliceVarDeclOK, so the single accepted nested-splice-closure
// `var c = <FuncLit>` init is recognized and NOT walked into (spliceNestedClosures validates it).
//
// A `*ast.VarDecl` is special-cased: spliceVarDeclOK's shape gate decides accept/reject, and for an
// accepted decl each binding's Init is recursed into for forbidden content, SKIPPING a FuncLit init (a
// separate scope validated elsewhere). The walk finds a forbidden node hidden arbitrarily deep inside an
// `if`/block/loop, independent of spliceStmtOK's own structural rejection. The identifier "arguments" is
// rejected as a plain string (a property named `arguments` is over-rejected, a harmless missed
// optimization).
//
// spliceForbiddenFound is a private sentinel panicked to abort a spliceForbiddenScanner walk the
// instant a forbidden node/string is found (an early exit the generated visitor cannot otherwise give).
type spliceForbiddenFound struct{}

// spliceHasForbidden needs a real early exit: the generated WalkChildren dispatcher is a void-returning
// call sequence with no way to abort mid-walk through the Visitor interface, and a flag checked only
// after the walk makes a forbidden construct FIRST in a huge BlockStmt cost O(n) instead of O(1) -- a
// compile-time DoS surface. So node/VisitString panic(spliceForbiddenFound{}) the instant something
// forbidden is found, spliceHasForbidden recovers ONLY that sentinel type (anything else re-panics),
// and the panic unwinds the remaining WalkChildren frames. The returned bool is the same as a flag-based
// walk's.
func spliceHasForbidden(n any, nested map[string]*spliceInfo) bool {
	return spliceHasForbiddenIIFE(n, nested, nil)
}

// spliceHasForbiddenIIFE is spliceHasForbidden that also accepts each immediately-invoked FuncLit in
// iifes -- already validated as spliceable (spliceNestedIIFEs) -- walking the call's arguments but not
// the callee's body.
func spliceHasForbiddenIIFE(n any, nested map[string]*spliceInfo, iifes map[*ast.FuncLit]*spliceInfo) (result bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(spliceForbiddenFound); ok {
				result = true
				return
			}
			panic(r) // not our sentinel — a real bug, must not be swallowed
		}
	}()
	sc := &spliceForbiddenScanner{nested: nested, iifes: iifes}
	sc.node(n)
	return false
}

// spliceForbiddenScanner implements ast.Visitor for spliceHasForbidden.
type spliceForbiddenScanner struct {
	nested map[string]*spliceInfo
	iifes  map[*ast.FuncLit]*spliceInfo
}

func (sc *spliceForbiddenScanner) node(n any) {
	if n == nil {
		return
	}
	// A DIRECT eval call — a CallExpr whose callee is the bare identifier `eval` — makes name resolution
	// dynamic over the CALLEE FUNCTION's scope (direct-eval semantics: the function owning the eval is
	// env-mode, its locals boxed + published to an Environment Record the eval resolves through). Splicing
	// that body into the enclosing frame would relocate the eval to a scope that never became env-mode, so a
	// name the eval resolves (a hoisted var, a param) would no longer be reachable — a miscompile, not a
	// missed optimization. The markSpliceLocals scanner's sawEval only sees the ENCLOSING function's own
	// code (it never descends into the candidate's body), so this per-body walk is where an eval INSIDE the
	// spliced body is caught. Conservative: any `eval(args)` call bails, even a shadowed local `eval`.
	if c, ok := n.(*ast.CallExpr); ok {
		if id, ok := c.Callee.(*ast.Ident); ok && id.Name == "eval" {
			panic(spliceForbiddenFound{})
		}
		if fl, ok := c.Callee.(*ast.FuncLit); ok && sc.iifes[fl] != nil {
			for _, a := range c.Args {
				sc.node(a) // the callee's body was validated on its own (spliceNestedIIFEs)
			}
			return
		}
	}
	switch t := n.(type) {
	case *ast.FuncLit, *ast.FuncDecl, *ast.ClassDecl, *ast.ClassExpr,
		*ast.UsingDecl,
		*ast.ThisExpr, *ast.NewTargetExpr,
		*ast.SuperCallExpr, *ast.SuperMemberExpr, *ast.SuperMemberAssign,
		*ast.SuperMemberCompound, *ast.SuperMemberUpdate,
		*ast.YieldExpr, *ast.AwaitExpr, *ast.WithStmt:
		panic(spliceForbiddenFound{})
	case *ast.VarDecl:
		if !spliceVarDeclOK(t, sc.nested) {
			panic(spliceForbiddenFound{})
		}
		for bi := range t.Bindings {
			b := &t.Bindings[bi]
			if _, isFuncLit := b.Init.(*ast.FuncLit); isFuncLit {
				continue // the accepted nested-splice closure: validated separately, not walked here
			}
			sc.node(b.Init)
		}
		return
	}
	w, ok := n.(walkable)
	if !ok {
		// Every type WalkChildren is ever called on implements walkable — see capture.go's identical note.
		return
	}
	w.WalkChildren(sc)
}

// VisitNode implements ast.Visitor: recurse into a child node via the same boundary/special-case
// dispatch as node, above.
func (sc *spliceForbiddenScanner) VisitNode(child any) {
	sc.node(child)
}

// VisitString implements ast.Visitor: the identifier "arguments" is rejected as a plain string.
func (sc *spliceForbiddenScanner) VisitString(s string) {
	if s == "arguments" {
		panic(spliceForbiddenFound{})
	}
}

// spliceScanner walks a single function's own statements/expressions (never crossing into a nested
// function/class body) accumulating the counts the marking invariant needs.
type spliceScanner struct {
	strCount  map[string]int             // every string field == name, over own code (over-approx of references)
	callCount map[string]int             // recognized direct-call sites
	calls     map[string][]*ast.CallExpr // the recognized calls (for arity validation)
	declCnt   map[string]int             // `var/let/const name = <FuncLit>` declaration sites
	funcLit   map[string]*ast.FuncLit    // name → the FuncLit initializer (last wins; >1 disqualifies via declCnt)
	other     map[string]bool            // names bound by a nested function/class DECLARATION (extra bindings)
	// identAssign counts the plain assignment statements `a = b;` whose value is a bare identifier, keyed
	// {a, b}: when a is write-only, each is a dead use of b (markSpliceLocals' deadUses).
	identAssign map[[2]string]int
	sawWith     bool
	sawEval     bool
	// iifes collects every directly-invoked-FuncLit call site `(function(){...})()` seen during the walk, a
	// candidate for the IIFE splice. An IIFE callee is never bound to a name, so it needs no counting
	// invariant / dominance proof. markSpliceLocals re-validates each with spliceableFuncLit + an exact-arity
	// check before marking it.
	iifes []*ast.CallExpr
}

// expr walks an expression, recognizing a direct call `c(args)` and a direct `eval(...)` before falling
// back to the generic generated-walker fallback (node, below).
func (sc *spliceScanner) expr(e ast.Expr) {
	if e == nil {
		return
	}
	if n, ok := e.(*ast.CallExpr); ok {
		if id, ok := n.Callee.(*ast.Ident); ok {
			if id.Name == "eval" {
				sc.sawEval = true
			}
			if !n.Optional && !hasSpreadArg(n.Args) {
				// A recognized direct call: count the callee Ident once (strCount) AND as a call (callCount),
				// then walk only the ARGUMENTS — do NOT recurse into the callee Ident (double count).
				sc.strCount[id.Name]++
				sc.callCount[id.Name]++
				sc.calls[id.Name] = append(sc.calls[id.Name], n)
				for _, a := range n.Args {
					sc.expr(a)
				}
				return
			}
		}
		// An IIFE candidate: the callee is a FuncLit, invoked directly at this one syntactic site. Record it
		// (markSpliceLocals re-validates spliceability + arity) only when the call itself is non-optional and
		// spread-free — an optional/spread call is never a recognized direct call, exactly as for a named
		// splice-local. Either way, the callee is a nested scope: walk only the ARGUMENTS and stop (never
		// descend into its body — same rule sc.node applies to any other *ast.FuncLit).
		if _, ok := n.Callee.(*ast.FuncLit); ok {
			if !n.Optional && !hasSpreadArg(n.Args) {
				sc.iifes = append(sc.iifes, n)
			}
			for _, a := range n.Args {
				sc.expr(a)
			}
			return
		}
	}
	sc.node(e)
}

func hasSpreadArg(args []ast.Expr) bool {
	for _, a := range args {
		if _, ok := a.(*ast.SpreadExpr); ok {
			return true
		}
	}
	return false
}

// node dispatches an arbitrary AST node through the generic generated-walker fallback, stopping at nested
// function/class boundaries (recording a declaration's name as an extra binding) and handling declarations
// specially.
func (sc *spliceScanner) node(n any) {
	if n == nil {
		return
	}
	switch t := n.(type) {
	case *ast.FuncDecl:
		sc.other[t.Name] = true // a function declaration binds its name in THIS scope — a shadow risk
		return
	case *ast.ClassDecl:
		sc.other[t.Name] = true
		return
	case *ast.FuncLit, *ast.ClassExpr:
		return // a nested function/class expression's body is a separate scope — not walked
	case *ast.WithStmt:
		sc.sawWith = true
		// Still recurse (name occurrences count) — sawWith already disables the whole pass.
	case *ast.ExprStmt:
		// `a = b;` with a bare-identifier value: recorded for the dead-use rule, then walked as usual (both
		// names still count in strCount).
		if a, ok := t.X.(*ast.AssignExpr); ok && a.CompoundRead == nil {
			if id, ok := a.Value.(*ast.Ident); ok {
				if sc.identAssign == nil {
					sc.identAssign = map[[2]string]int{}
				}
				sc.identAssign[[2]string{a.Name, id.Name}]++
			}
		}
	case *ast.VarDecl:
		for i := range t.Bindings {
			b := &t.Bindings[i]
			if ip, isIdent := b.Target.(*ast.IdentPat); isIdent {
				sc.strCount[ip.Name]++ // the declaration target occurrence (the "1" in the invariant)
				if b.Init == nil {
					continue
				}
				if fn, ok := b.Init.(*ast.FuncLit); ok {
					sc.declCnt[ip.Name]++
					sc.funcLit[ip.Name] = fn
					// Do NOT walk the FuncLit body (a nested scope): a free variable it captures must not
					// count as a same-scope occurrence, and its own params/locals are self-scoped.
				} else {
					sc.expr(b.Init) // a non-FuncLit initializer (mixing disqualifies via declCnt / invariant)
				}
				continue
			}
			sc.node(b.Target) // destructuring pattern — its leaf names count
			sc.expr(b.Init)
		}
		return
	}
	w, ok := n.(walkable)
	if !ok {
		// Every type WalkChildren is ever called on implements walkable — see capture.go's identical note.
		return
	}
	w.WalkChildren(sc)
}

// VisitNode implements ast.Visitor: an Expr-typed child dispatches through expr (so the direct-call / IIFE
// recognizer fires at every depth); anything else falls back to node.
//
// The five concrete (non-interface) pointer-typed fields reachable from a Node/Pat in internal/ast/ast.go
// (AssignExpr.CompoundRead, UpdateExpr.Target, UpdateExpr.PrivTarget, ClassDecl.Class, MemberPat.Member)
// are each pinned to one fixed type that is never *ast.CallExpr or *ast.FuncLit, so reaching sc.node
// directly or via sc.expr behaves identically, and trying the `ast.Expr` assertion uniformly for every
// child is exactly behavior-preserving.
func (sc *spliceScanner) VisitNode(child any) {
	if ex, ok := child.(ast.Expr); ok {
		sc.expr(ex)
		return
	}
	sc.node(child)
}

// VisitString implements ast.Visitor: every string field is a name occurrence (strCount).
func (sc *spliceScanner) VisitString(s string) {
	sc.strCount[s]++
}

// spliceDeclDominatesCalls reports whether the single `name = <FuncLit>` declaration dominates every
// recognized call: all totalCalls calls lie under a strictly-later sibling of the declaration within the
// declaration's own []Stmt slice (JS enters every statement list only at index 0, so reaching a later
// sibling implies the declaration already ran). Returns false if the declaration is not a direct element
// of any statement slice — a conservative rejection. Reuses lenlocal's collectStmtSlices.
func spliceDeclDominatesCalls(sites *spliceSites, name string, totalCalls int) bool {
	L, later, ok := sites.laterCallers(name)
	if !ok {
		return false
	}
	n := 0
	for _, j := range later {
		n += countSpliceCalls(L[j], name)
	}
	return n == totalCalls
}

// spliceCallsSeeSameBindings reports whether every call to splice-local `name` sees the callee's free
// names bound exactly as its declaration does. A spliced body compiles AT the call and resolves its free
// names there, so a call inside a block, catch clause or for-head that declares one of them would hand the
// body the INNER binding -- `var t = 'o'; var f = function(){ return t }; { let t = 'i'; f() }` read 'i'.
// Only a later sibling that is not itself a declaration can open such a scope: one that is declares into
// the declaration's own scope, which both sites see.
func spliceCallsSeeSameBindings(sites *spliceSites, name string, fn *ast.FuncLit, params []string) bool {
	L, later, ok := sites.laterCallers(name)
	if !ok {
		return false
	}
	free := map[string]bool{}
	collectSpliceBodyNames(fn.Body, free) // over-approximate: every string in the body
	for _, p := range params {
		delete(free, p) // bound fresh at every call
	}
	for _, j := range later {
		s := L[j]
		switch s.(type) {
		case *ast.VarDecl, *ast.UsingDecl, *ast.ClassDecl, *ast.FuncDecl:
			continue
		}
		if countSpliceCalls(s, name) == 0 {
			continue
		}
		inner := innerLexNames{names: map[string]bool{}}
		inner.node(s)
		for n := range inner.names {
			if free[n] {
				return false
			}
		}
	}
	return true
}

// innerLexNames collects every name a subtree binds in a scope of its own -- let/const/using/class and
// block-level function declarations, catch parameters, lexical for-in/for-of heads -- without entering a
// nested function or class, which a spliced body's free names never resolve into.
type innerLexNames struct{ names map[string]bool }

func (c *innerLexNames) VisitString(string) {}
func (c *innerLexNames) VisitNode(n any)    { c.node(n) }
func (c *innerLexNames) add(pat ast.Pat, name string) {
	if name != "" {
		c.names[name] = true
	}
	for _, n := range patLeafNames(pat) {
		c.names[n] = true
	}
}
func (c *innerLexNames) node(n any) {
	switch n := n.(type) {
	case *ast.FuncLit, *ast.ClassExpr:
		return
	case *ast.FuncDecl:
		c.add(nil, n.Name)
		return
	case *ast.ClassDecl:
		c.add(nil, n.Name)
		return
	case *ast.VarDecl:
		if n.Kind != "var" {
			for _, b := range n.Bindings {
				c.add(b.Target, "")
			}
		}
	case *ast.UsingDecl:
		for _, b := range n.Bindings {
			c.add(b.Target, "")
		}
	case *ast.TryStmt:
		c.add(n.CatchPat, n.CatchParam)
	case *ast.ForOfStmt:
		if n.Kind != "" && n.Kind != "var" {
			c.add(n.Pat, n.Name)
		}
	case *ast.ForInStmt:
		if n.Kind != "" && n.Kind != "var" {
			c.add(n.Pat, n.Name)
		}
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(c)
	}
}

// spliceSites indexes a body for the splice-local checks, once for all its candidates: the statement
// lists collectStmtSlices finds, the `var/let/const name = <FuncLit>` declaration of each name in them
// (the first, in that order; declCnt==1, checked by the caller, makes it the only one), and, per list,
// the statements whose own code calls each name. A candidate's check then visits only the statements
// that may call it, not the whole body.
type spliceSites struct {
	body    []ast.Stmt
	slices  [][]ast.Stmt
	decl    map[string]spliceDeclPos
	callers map[int]map[string][]int
}

type spliceDeclPos struct{ slice, idx int }

func newSpliceSites(body []ast.Stmt) *spliceSites { return &spliceSites{body: body} }

// declOf returns the statement list holding name's declaration and the declaration's index in it.
func (s *spliceSites) declOf(name string) ([]ast.Stmt, int, bool) {
	if s.decl == nil {
		s.slices = collectStmtSlices(s.body)
		s.decl = map[string]spliceDeclPos{}
		for i, L := range s.slices {
			for k, st := range L {
				vd, ok := st.(*ast.VarDecl)
				if !ok {
					continue
				}
				for _, b := range vd.Bindings {
					ip, isIdent := b.Target.(*ast.IdentPat)
					if _, isFn := b.Init.(*ast.FuncLit); !isIdent || !isFn {
						continue
					}
					if _, seen := s.decl[ip.Name]; !seen {
						s.decl[ip.Name] = spliceDeclPos{i, k}
					}
				}
			}
		}
	}
	at, ok := s.decl[name]
	if !ok {
		return nil, 0, false
	}
	return s.slices[at.slice], at.idx, true
}

// laterCallers returns the statement list holding name's declaration and the indices, ascending, of
// the statements after the declaration whose own code holds a call of name: every statement for which
// countSpliceCalls can be other than zero.
func (s *spliceSites) laterCallers(name string) ([]ast.Stmt, []int, bool) {
	L, k, ok := s.declOf(name)
	if !ok {
		return nil, nil, false
	}
	at := s.decl[name].slice
	idx, ok := s.callers[at]
	if !ok {
		idx = map[string][]int{}
		for j, st := range L {
			c := calleeNames{names: map[string]bool{}}
			c.node(st)
			for n := range c.names {
				idx[n] = append(idx[n], j)
			}
		}
		if s.callers == nil {
			s.callers = map[int]map[string][]int{}
		}
		s.callers[at] = idx
	}
	js := idx[name]
	first, _ := slices.BinarySearch(js, k+1)
	return L, js[first:], true
}

// calleeNames collects the names called by a plain identifier in one function's own code (never inside
// a nested function or class).
type calleeNames struct{ names map[string]bool }

func (c *calleeNames) node(n any) {
	switch t := n.(type) {
	case nil, *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		return
	case *ast.CallExpr:
		if id, ok := t.Callee.(*ast.Ident); ok {
			c.names[id.Name] = true
		}
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(c)
	}
}

func (c *calleeNames) VisitNode(n any)    { c.node(n) }
func (c *calleeNames) VisitString(string) {}

// spliceDeclDominatesDeadUses is spliceDeclDominatesCalls for the dead uses `sink = name;` (sink in
// sinks): all total of them must lie under strictly-later siblings of the declaration. compileSinkAssign
// emits no read for them, which is only right once the declaration has run — before it, a let/const
// read throws (TDZ) and a var read is the hoisted undefined, neither of which the spliced name has.
func spliceDeclDominatesDeadUses(sites *spliceSites, name string, sinks map[string]bool, total int) bool {
	L, k, ok := sites.declOf(name)
	if !ok {
		return false
	}
	c := &spliceDeadUseCounter{name: name, sinks: sinks}
	for j := k + 1; j < len(L); j++ {
		c.node(L[j])
	}
	return c.total == total
}

// spliceDeadUseCounter counts the statements `sink = name;` in one function's own code (never inside a
// nested function or class).
type spliceDeadUseCounter struct {
	name  string
	sinks map[string]bool
	total int
}

func (c *spliceDeadUseCounter) node(n any) {
	if n == nil {
		return
	}
	switch t := n.(type) {
	case *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		return
	case *ast.ExprStmt:
		if a, ok := t.X.(*ast.AssignExpr); ok && a.CompoundRead == nil && c.sinks[a.Name] {
			if id, ok := a.Value.(*ast.Ident); ok && id.Name == c.name {
				c.total++
			}
		}
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(c)
	}
}

func (c *spliceDeadUseCounter) VisitNode(child any) { c.node(child) }
func (c *spliceDeadUseCounter) VisitString(string)  {}

// countSpliceCalls counts recognized direct-call sites of name in node's subtree (not crossing a nested
// function/class), mirroring the scanner: a CallExpr in an ast.Expr-typed position whose Callee is
// Ident{name}, non-optional, no spread arg.
//
// Quirk: `c(c(1))` -- a call passed a call to the SAME name as a direct argument -- counts only the OUTER
// `c(...)`, not the inner `c(1)` (the match branch recurses into args via `c.node(a)`, not
// `c.VisitNode(a)`); the inner call's own children are still walked. This under-counts
// spliceDeclDominatesCalls's `later` sum, which only makes that dominance check FAIL where it should have
// passed: a conservative miss (keeps a real closure), never an unsound accept.
func countSpliceCalls(n any, name string) int {
	c := &spliceCallCounter{name: name}
	c.node(n)
	return c.total
}

// spliceCallCounter implements ast.Visitor for countSpliceCalls: `total` accumulates the recognized
// direct-call count over one call to node/countSpliceCalls.
type spliceCallCounter struct {
	name  string
	total int
}

func (c *spliceCallCounter) node(n any) {
	if n == nil {
		return
	}
	switch n.(type) {
	case *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		return
	}
	w, ok := n.(walkable)
	if !ok {
		// Every type WalkChildren is ever called on implements walkable — see capture.go's identical note.
		return
	}
	w.WalkChildren(c)
}

// VisitNode implements ast.Visitor: a child that is itself a recognized direct call (Callee ==
// Ident{name}, non-optional, no spread arg) counts once and recurses into its OWN arguments via node
// (not VisitNode); see countSpliceCalls's doc comment for why. Anything else falls back to node.
func (c *spliceCallCounter) VisitNode(child any) {
	if ce, ok := child.(*ast.CallExpr); ok {
		if id, ok := ce.Callee.(*ast.Ident); ok && id.Name == c.name && !ce.Optional && !hasSpreadArg(ce.Args) {
			c.total++ // the recognized call; do not recurse into the callee Ident
			for _, a := range ce.Args {
				c.node(a)
			}
			return
		}
	}
	c.node(child)
}

func (c *spliceCallCounter) VisitString(string) {}

// compileSplicedCall compiles a direct call `c(args)` of a marked splice-local by inlining the FuncLit's
// body in this function. The shared RESULT SLOT is reserved first, at `base` (the register compileExpr's
// caller expects the value in); arguments are evaluated left-to-right into consecutive fresh temp slots
// above it; each parameter is bound to its argument's slot for the duration of the body (shadowing any
// enclosing binding of the same name, restored after); EVERY `var` declared anywhere in the body is then
// hoisted into its OWN fresh slot, bound BEFORE any statement compiles. Every statement in the body runs
// in source order through the general statement compiler, with funcCompiler.spliceRet set so every `return`
// redirects to `Mov resultSlot, e; Jump join`; the jumps are patched to the join point once the body
// finishes. A path that falls off the end leaves the pre-initialized undefined in the result slot. The
// splice then collapses to the ordinary call convention (result in base, top == base+1), which every
// consecutive-register WINDOW builder (call/new/super args, array elements, template substitutions)
// requires. That n.Args fits the params (spliceArityOK) is guaranteed by the mark pass.
func (fc *funcCompiler) compileSplicedCall(n *ast.CallExpr, si *spliceInfo) uint16 {
	if !spliceArityOK(si.fn, si.params, len(n.Args)) {
		panic("compiler: spliced call arity mismatch — a marked FuncLit must match every call site")
	}
	// The shared result slot is allocated FIRST, at the call's base register, pre-initialized to undefined so a
	// path that falls off the end (or a bare `return;`) yields undefined. Everything else (argument slots,
	// hoisted `var` slots, body temps) stacks ABOVE it and is released by the popTo at the bottom, so the
	// inlined call consumes exactly one temp slot, as a real OpCall does. (Allocating it last, above the
	// arguments, made `h(g(n))` read g's argument register instead of its result: every window builder names
	// its window by the base register and never looks at what compileExpr returned.)
	resultSlot := fc.pushTemp() // == the call's base register
	fc.e.Emit(bytecode.OpLoadUndef, resultSlot, 0, 0)
	// Evaluate the arguments into consecutive slots argBase+i (each compileExpr leaves one live temp on top).
	argBase := fc.top
	for _, arg := range n.Args {
		fc.compileExpr(arg)
	}
	fc.spliceBody(si, resultSlot, argBase, len(n.Args))
	// Release the argument / hoisted-var / body temps, all dead now: the result is already in `base`, so the
	// call collapses to top == base+1 with NO trailing OpMov. Copying result back into base at the END would
	// write a register that was a live operand of the op that produced result, and the native regalloc would
	// coalesce the two, aliasing an op's dst with its source (`MUL r5,r4,r5` -> `MUL X,X,X`). base is a
	// dedicated result slot that is never an argument.
	fc.popTo(resultSlot + 1)
	return resultSlot
}

// spliceBody compiles si's body in place: its parameters bound to the nargs consecutive registers from
// argBase, every `return` writing resultSlot and jumping past the body. compileSplicedCall evaluates a
// call's arguments into those registers; the inlined Array.prototype loops (arraymethod.go) fill them
// with the element, the index and the array. The caller releases the temps.
func (fc *funcCompiler) spliceBody(si *spliceInfo, resultSlot, argBase uint16, nargs int) {
	fc.spliceBodyWith(si, resultSlot, argBase, nargs, nil)
}

// spliceBodyWith is spliceBody plus EXTRA bindings: each names a free variable of the body and the
// register holding the box it lives in (the closure splice's upvalues), bound as a CAPTURED local of
// this function for the length of the body -- so its reads and writes are OpGetBox/OpSetBox, marked
// unkeyed (fc.aliasBoxes) -- and unbound after.
func (fc *funcCompiler) spliceBodyWith(si *spliceInfo, resultSlot, argBase uint16, nargs int, extras []spliceExtra) {
	fc.spliceBodyOpts(si, resultSlot, argBase, nargs, extras, nil)
}

// spliceOpts are the general inliner's additions to a splice (inline.go): the register the body's
// `this` reads, the FuncProto each extra (upvalue) binding is known to hold, the call's argument
// count, and -- by being non-nil -- that the body's returns may cross handlers of its own, so they go
// to a join point that is a break target, and that the call frame [this, fn, args...] stays below
// argBase while the body runs (a Framed run).
type spliceOpts struct {
	thisReg *uint16
	bets    map[string]int32
	lex     []string // the body's let/const names (inline.go's inlineLexicals)
	argc    int
}

// spliceBodyOpts is spliceBodyWith with the inliner's options (nil for every other splice).
func (fc *funcCompiler) spliceBodyOpts(si *spliceInfo, resultSlot, argBase uint16, nargs int, extras []spliceExtra, opts *spliceOpts) {
	// bindings tracks every name this splice temporarily rebinds (params and every hoisted var decl) so
	// restore() can put back whatever the enclosing scope had (a same-named local slot and/or a lexical-TDZ
	// flag). A fresh temp slot is never captured/lexical, so the body reads each binding as a plain register.
	//
	// Every NAME-keyed fact the enclosing scope holds about a same-named binding must be shielded, not
	// just its slot: emitStoreVar consults fc.constNames by name, so a spliced parameter `a` under an
	// enclosing `const a` compiled `a = a + 1` as the const-assignment TypeError on every tier
	// (`const a = 1; var g = function(a){ a = a + 1; return a }; g(5)` threw where node returns 6).
	// paramTDZ is the same class of fact (a parameter-default dead zone of the enclosing function).
	// So are a constant-trip unroll's constant (constIdent), a length-only string (lenOnlyLocals), a
	// scalar-replaced object (sraLocals), a splice-local closure (spliceLocals) and a Map hint
	// (mapHint): each describes the CALLER's binding, and a read of the body's own `x` must not compile
	// as a read of the caller's -- `for(var i=0;i<4;i++){ s=s+a.reduce(f,0) }` with f(i, x) read the
	// unrolled constant for f's parameter i. inlineBound records the name as the body's, with the
	// FuncProto an upvalue binding is known to hold (inline.go's nested bets; -1 for none).
	type saved struct {
		name       string
		hadLocal   bool
		local      uint16
		lexical    bool
		isConst    bool
		paramTDZ   bool
		constIdent float64
		hadConstID bool
		lenOnly    bool
		sra        *sraObject
		splice     *spliceInfo
		mapHint    bool
		bound      int32
		hadBound   bool
	}
	var bindings []saved
	bind := func(name string, slot uint16, bet int32) {
		s := saved{name: name}
		s.local, s.hadLocal = fc.locals[name]
		s.lexical = fc.lexical[name]
		s.isConst = fc.constNames[name]
		s.paramTDZ = fc.paramTDZ[name]
		s.constIdent, s.hadConstID = fc.constIdent[name]
		s.lenOnly = fc.lenOnlyLocals[name]
		s.sra = fc.sraLocals[name]
		s.splice = fc.spliceLocals[name]
		s.mapHint = fc.mapHint[name]
		s.bound, s.hadBound = fc.inlineBound[name]
		bindings = append(bindings, s)
		fc.locals[name] = slot
		if s.lexical {
			delete(fc.lexical, name) // the binding is not in a dead zone — suppress the enclosing TDZ guard
		}
		if s.isConst {
			delete(fc.constNames, name) // a parameter or a hoisted var is assignable
		}
		if s.paramTDZ {
			delete(fc.paramTDZ, name)
		}
		if s.hadConstID {
			delete(fc.constIdent, name)
		}
		if s.lenOnly {
			delete(fc.lenOnlyLocals, name)
		}
		if s.sra != nil {
			delete(fc.sraLocals, name)
		}
		if s.splice != nil {
			delete(fc.spliceLocals, name)
		}
		if s.mapHint {
			delete(fc.mapHint, name)
		}
		if fc.inlineBound == nil {
			fc.inlineBound = map[string]int32{}
		}
		fc.inlineBound[name] = bet
	}
	for i, name := range si.params {
		bind(name, argBase+uint16(i), -1)
	}
	for _, x := range extras {
		bet := int32(-1)
		if opts != nil {
			if b, ok := opts.bets[x.name]; ok {
				bet = b
			}
		}
		bind(x.name, x.box, bet)
		fc.captured[x.box] = true
		if fc.aliasBoxes == nil {
			fc.aliasBoxes = map[uint16]bool{}
		}
		fc.aliasBoxes[x.box] = true
	}
	defer func() {
		for _, x := range extras {
			delete(fc.captured, x.box)
			delete(fc.aliasBoxes, x.box)
		}
	}()
	if si.fn.Rest != "" {
		// `...rest`: a fresh array of the arguments past the parameters. They already sit contiguously
		// from argBase+len(params), so it is ONE count-form NEWARRAY, which lowers to an inline bump and
		// plain stores -- not an empty array and an OpAppendElem service exit per argument.
		restSlot := fc.pushTemp()
		fc.e.Emit(bytecode.OpNewArray, restSlot, argBase+uint16(len(si.params)), uint16(nargs-len(si.params)))
		bind(si.fn.Rest, restSlot, -1)
	}
	restore := func() {
		// In REVERSE: a name bound twice (a parameter and a same-named var) must end on what the
		// enclosing scope had, not on the first binding's temp.
		for i := len(bindings) - 1; i >= 0; i-- {
			s := bindings[i]
			if s.hadLocal {
				fc.locals[s.name] = s.local
			} else {
				delete(fc.locals, s.name)
			}
			if s.lexical {
				fc.lexical[s.name] = true
			}
			if s.isConst {
				fc.constNames[s.name] = true
			}
			if s.paramTDZ {
				fc.paramTDZ[s.name] = true
			}
			if s.hadConstID {
				fc.constIdent[s.name] = s.constIdent
			}
			if s.lenOnly {
				fc.lenOnlyLocals[s.name] = true
			}
			if s.sra != nil {
				fc.sraLocals[s.name] = s.sra
			}
			if s.splice != nil {
				fc.spliceLocals[s.name] = s.splice
			}
			if s.mapHint {
				fc.mapHint[s.name] = true
			} else if fc.mapHint[s.name] {
				delete(fc.mapHint, s.name) // the body's own `x = new Map()` described the body's x
			}
			if s.hadBound {
				fc.inlineBound[s.name] = s.bound
			} else {
				delete(fc.inlineBound, s.name)
			}
		}
	}
	// Register si's nested splice-locals (a single `var c = <FuncLit>` prologue decl inside si.fn's own body
	// that spliceNestedClosures already proved sound) BEFORE compiling the body, so every `c(args)` reached
	// below dispatches through the *ast.CallExpr splice intercept (a NESTED compileSplicedCall) instead of a
	// real call, and compileFuncLit panics if c is ever reached as a real function. Saved/restored around the
	// whole body compile.
	// The body's own spliceable IIFEs splice where they stand, like the nested splice-locals above them.
	prevIIFE := map[*ast.FuncLit]*spliceInfo{}
	prevIIFEFunc := map[*ast.FuncLit]bool{}
	if len(si.iifes) > 0 {
		if fc.spliceIIFEs == nil {
			fc.spliceIIFEs = map[*ast.FuncLit]*spliceInfo{}
		}
		if fc.spliceFuncs == nil {
			fc.spliceFuncs = map[*ast.FuncLit]bool{}
		}
		for fl, info := range si.iifes {
			prevIIFE[fl], prevIIFEFunc[fl] = fc.spliceIIFEs[fl], fc.spliceFuncs[fl]
			fc.spliceIIFEs[fl], fc.spliceFuncs[fl] = info, true
		}
	}
	var prevSpliceLocal map[string]*spliceInfo
	var prevSpliceFunc map[*ast.FuncLit]bool
	if len(si.nested) > 0 {
		// A splice whose caller registered no splice-local of its own -- the inlined forEach/reduce/map
		// loop splicing a callback literal with a `var g = function(){...}` prologue -- reaches here
		// with the maps still nil.
		if fc.spliceLocals == nil {
			fc.spliceLocals = map[string]*spliceInfo{}
		}
		if fc.spliceFuncs == nil {
			fc.spliceFuncs = map[*ast.FuncLit]bool{}
		}
		prevSpliceLocal = make(map[string]*spliceInfo, len(si.nested))
		prevSpliceFunc = make(map[*ast.FuncLit]bool, len(si.nested))
		for name, info := range si.nested {
			prevSpliceLocal[name] = fc.spliceLocals[name]
			prevSpliceFunc[info.fn] = fc.spliceFuncs[info.fn]
			fc.spliceLocals[name] = info
			fc.spliceFuncs[info.fn] = true
		}
	}
	// Hoist EVERY `var` in the whole body (spliceAllVarDecls; a nested-splice-local name gets NO slot: it is
	// not a real variable, every reference to it is a spliced call) BEFORE compiling any statement: give each
	// declared name its own fresh slot, pre-initialized to undefined, and bind() it, like a parameter. A
	// `var x = e;` statement is then an ordinary assignment through compileStmt's `*ast.VarDecl` case into the
	// bound slot; a bare `var x;` no-ops. A FORWARD reference (`var a = b; var b = 1;`) still reads b's hoisted
	// `undefined`, and a `var` declared inside a loop body gets exactly ONE slot reused across iterations.
	for _, d := range spliceAllVarDecls(si.fn.Body, si.nested) {
		slot := fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadUndef, slot, 0, 0)
		bind(d.name, slot, -1)
	}
	// The inliner's let/const bindings: one slot each for the whole body, bound (shielding the
	// caller's facts about the name, as for a var) but NOT initialized here — openLexScope finds the
	// slot in fc.inlineLex and TDZ-initializes it at each entry of the declaring scope, the body's own
	// top-level scope included (opened below).
	prevLex := fc.inlineLex
	closeTop := func() {}
	if opts != nil && len(opts.lex) > 0 {
		fc.inlineLex = make(map[string]uint16, len(opts.lex))
		for _, name := range opts.lex {
			slot := fc.pushTemp()
			bind(name, slot, -1)
			fc.inlineLex[name] = slot
		}
		closeTop = fc.openLexScope(fc.blockLexDecls(si.fn.Body))
	}
	// Redirect every `return` reached while compiling body to the result slot + a join jump, instead of
	// OpReturn (which would return from THIS enclosing function). Save/restore the previous context so a
	// spliced body that itself calls another splice-local (a nested compileSplicedCall) resolves that
	// nested call's returns against the nested call's OWN result slot, not this one.
	savedRet := fc.spliceRet
	fc.spliceRet = &spliceReturn{slot: resultSlot, sra: fc.spliceSRANext}
	fc.spliceSRANext = nil
	savedThis, savedCptn := fc.spliceThis, fc.cptnReg
	if opts != nil {
		// The join point is a break target, so a return inside a try of the body leaves that try's
		// handlers on its way out. It is never a target of the body's own break/continue: it is not on
		// fc.loops and has neither a label nor unlabeledTarget.
		fc.spliceRet.ctx = &loopCtx{handlerDepth: len(fc.handlerStack), envDepth: fc.envBlockDepth}
		fc.spliceThis = opts.thisReg
	}
	// A function body's statements have no completion value, so the spliced ones must not write the
	// caller's: at script scope that is the SCRIPT's (`if ((function(){ 7; })()) {}` completed with 7
	// where node completes with undefined).
	fc.cptnReg = -1
	// Compile EVERY statement of the body, in source order, through the general statement compiler: if/block
	// control flow, `var` assignments (into the hoisted slots) and for/while/do-while loops (with their ordinary
	// pushLoop/popLoop break/continue handling) compile as in un-spliced code, because compileStmt leaves the
	// temp stack balanced after every statement.
	fc.markArrayReserves(si.fn.Body)
	savedUnit, savedSplice := fc.c.unitLink, fc.c.unitSplice
	fc.spliceUnit(si)
	run := bytecode.InlineRun{Pos: fc.callPos, Method: bytecode.NoArrayMethod, Spliced: true, Callee: si.frameName(),
		Proto: uint32(si.proto), StartPos: uint32(si.fn.StartPos)}
	if opts != nil {
		run.Framed, run.Base, run.Argc = true, argBase-2, uint16(opts.argc)
	}
	fc.recordInlineRun(run, func() {
		for _, s := range si.fn.Body {
			mark := fc.top
			fc.compileStmt(s)
			fc.popTo(mark)
		}
	})
	fc.c.unitLink, fc.c.unitSplice = savedUnit, savedSplice
	closeTop()
	fc.inlineLex = prevLex
	for _, j := range fc.spliceRet.jumps {
		fc.e.PatchTarget(j, fc.here())
	}
	if ctx := fc.spliceRet.ctx; ctx != nil {
		for _, j := range ctx.breaks {
			fc.e.PatchTarget(j, fc.here())
		}
	}
	fc.spliceThis, fc.cptnReg = savedThis, savedCptn
	fc.spliceRet = savedRet
	restore()
	for name, info := range si.nested { // restore whatever the enclosing scope had for each nested name
		fc.spliceLocals[name] = prevSpliceLocal[name]
		fc.spliceFuncs[info.fn] = prevSpliceFunc[info.fn]
	}
	for fl := range si.iifes {
		fc.spliceIIFEs[fl], fc.spliceFuncs[fl] = prevIIFE[fl], prevIIFEFunc[fl]
	}
}
