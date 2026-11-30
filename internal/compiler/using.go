package compiler

import (
	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// Explicit resource management (`using` / `await using`). A using-scope (a block, a function/program
// body, or a for-head) owns a set of disposable resources that are disposed in REVERSE declaration order
// when the scope exits by ANY path (normal/throw/return/break/continue), with dispose errors chained into
// the scope's completion via SuppressedError. We lower this to a finally-style completion handler around
// the scope (reusing the kindReg/valReg model of compileTryFinally) plus statically-unrolled disposal —
// the resource count is known at compile time, so no heap dispose-stack is needed: each resource's
// captured value and its captured dispose method each ride a hidden reserve slot of their own, which is
// the whole DisposableResource record the spec keeps on a dispose stack.
//
// Two opcodes back this: OpDisposeMethod captures a resource's dispose method at its declaration (spec
// GetDisposeMethod — TypeError on a non-disposable value), and OpDisposeMerge folds a dispose error into
// the pending completion (SuppressedError when one is already pending). The dispose CALL and (for
// `await using`) its AWAIT are ordinary OpCall / OpYield.

// usingResource is one `using`/`await using` binding live in a scope: TWO hidden reserve slots — the
// captured [[ResourceValue]] (the dispose call's `this`) and the captured dispose method (undefined ⇒
// skip, which also covers a not-yet-reached resource) — plus whether disposal awaits.
//
// The value slot is the point, and the absent `name` field is why: a break/continue CROSSING the
// scope emits its copy of the disposal at the JUMP (emitCrossing), where the name may be shadowed by
// an inner `let`/`const`/`class`. CreateDisposableResource records [[ResourceValue]] AT THE
// DECLARATION and Dispose(V, hint, method) calls method.Call(V), so `this` is the value captured at
// `using` time and can never be a later lookup.
type usingResource struct {
	valueReg  uint16
	methodReg uint16
	async     bool
}

// usingSlot is the pair of hidden reserve slots one using binding owns, handed to compileUsingDecl
// through fc.usingSlots so the declaration writes the value and the method the scope will dispose.
type usingSlot struct{ value, method uint16 }

// allocHiddenLexSlot hands out one slot from the block-lexical reserve region for a compiler-internal
// binding (no name, so openLexScope cannot serve it). The bail is load-bearing: collectDecls sizes
// the region, and a region one slot short makes a hidden slot alias a live temp.
func (fc *funcCompiler) allocHiddenLexSlot(what string) uint16 {
	if fc.lexCursor >= fc.lexLimit {
		fc.c.bail("block-lexical slot overflow at %s", what)
	}
	s := fc.lexCursor
	fc.lexCursor++
	return s
}

// topLevelUsings returns the direct (non-nested) `using`/`await using` declarations of a statement list.
// A using inside a nested block belongs to that block's own scope, so it is not collected here.
func topLevelUsings(stmts []ast.Stmt) []*ast.UsingDecl {
	var out []*ast.UsingDecl
	for _, s := range stmts {
		if u, ok := s.(*ast.UsingDecl); ok {
			out = append(out, u)
		}
	}
	return out
}

// hasTopLevelUsing reports whether a statement list directly declares any using resource.
func hasTopLevelUsing(stmts []ast.Stmt) bool { return len(topLevelUsings(stmts)) > 0 }

// usingLexDecls returns the const-like lexical bindings the direct using declarations of a statement list
// introduce (block scoping + immutability + TDZ, exactly like const). Used to bind using names in scopes
// whose other lexicals are handled elsewhere (function/program bodies, where let/const are function-flat).
func usingLexDecls(stmts []ast.Stmt) []lexDecl {
	var decls []lexDecl
	for _, u := range topLevelUsings(stmts) {
		for _, b := range u.Bindings {
			if ip, ok := b.Target.(*ast.IdentPat); ok {
				decls = append(decls, lexDecl{name: ip.Name, isConst: true}) // using bindings are immutable (const-like)
			}
		}
	}
	return decls
}

// asyncDisposeFlag is the OpDisposeMethod C operand: 1 for `await using` (@@asyncDispose), 0 for `using`.
func asyncDisposeFlag(await bool) uint16 {
	if await {
		return 1
	}
	return 0
}

// allocUsingResources assigns each direct using binding its two hidden reserve slots (from the
// block-lexical cursor, which collectDecls has sized to include them: THREE slots per binding — the
// name, the value and the method), records the per-declaration slots in fc.usingSlots so compileStmt's
// UsingDecl case captures into the right pair, and returns the resource list in declaration order (the
// disposal walks it in reverse).
func (fc *funcCompiler) allocUsingResources(stmts []ast.Stmt) []usingResource {
	var res []usingResource
	for _, u := range topLevelUsings(stmts) {
		slots := make([]usingSlot, 0, len(u.Bindings))
		for _, b := range u.Bindings {
			ip, ok := b.Target.(*ast.IdentPat)
			if !ok {
				fc.c.bail("using declaration requires an identifier binding") // parser guarantees this
			}
			s := usingSlot{
				value:  fc.allocHiddenLexSlot("using " + ip.Name + " (value)"),
				method: fc.allocHiddenLexSlot("using " + ip.Name + " (method)"),
			}
			slots = append(slots, s)
			res = append(res, usingResource{valueReg: s.value, methodReg: s.method, async: u.Await})
		}
		if fc.usingSlots == nil {
			fc.usingSlots = map[*ast.UsingDecl][]usingSlot{}
		}
		fc.usingSlots[u] = slots
	}
	return res
}

// emitUsingScope wraps bodyFn in a finally-style disposal scope for the given resources: it initializes
// each hidden method slot to undefined (so a not-yet-reached resource is skipped), installs a finally
// handler that records an abrupt completion (in kindReg / kindReg+1), runs the body, then on every exit
// disposes the captured resources in reverse and re-raises the (possibly SuppressedError-wrapped)
// completion. Callers bind the using names (openLexScope) before calling, and allocate the resources via
// allocUsingResources.
func (fc *funcCompiler) emitUsingScope(resources []usingResource, bodyFn func()) {
	base := fc.top
	kindReg := fc.pushTemp() // completion kind (0 normal / 1 throw / 2 return)
	fc.pushTemp()            // completion value — kindReg+1 (the runtime writes R[reg+1])
	for _, r := range resources {
		fc.e.Emit(bytecode.OpLoadUndef, r.methodReg, 0, 0) // unreached/null resources dispose to nothing
		fc.e.Emit(bytecode.OpLoadUndef, r.valueReg, 0, 0)  // …and its `this` never holds a stale frame word
	}
	envReg := fc.saveLexEnv()                                   // Ldispose runs at the using scope's own depth
	pushFin := fc.e.Emit(bytecode.OpPushHandler, 0, kindReg, 1) // finally handler; A patched to Ldispose
	fc.handlerStack = append(fc.handlerStack, handlerEntry{dispose: true, resources: resources, kindReg: kindReg, envDepth: fc.envBlockDepth})
	bodyFn()
	fc.popTryHandler()                                                            // the disposal is not under itself
	fc.e.Emit(bytecode.OpPopHandler, 0, 0, 0)                                     // normal completion: pop the finally handler
	fc.e.Emit(bytecode.OpLoadConst, kindReg, fc.c.constIndex(value.Number(0)), 0) // completion kind = normal
	fc.e.PatchTarget(pushFin, fc.here())                                          // Ldispose — a throw/return unwind lands here
	fc.restoreLexEnv(envReg)                                                      // …from an unknown depth inside the body
	fc.emitDisposeSeq(resources, kindReg)
	fc.emitReraise(kindReg)
	fc.popTo(base)
}

// emitDisposeSeq disposes the scope's resources in reverse declaration order, folding any dispose error
// into the pending completion (kindReg / kindReg+1).
func (fc *funcCompiler) emitDisposeSeq(resources []usingResource, kindReg uint16) {
	for i := len(resources) - 1; i >= 0; i-- {
		fc.emitDisposeOne(resources[i], kindReg)
	}
}

// emitDisposeOne disposes a single resource under a catch that folds any thrown error into the
// completion (OpDisposeMerge). The method slot is undefined for a resource that was never reached (skip
// entirely), null for a reached `await using` whose value was null/undefined (no call, but an await still
// occurs — the spec's Await even when the method is undefined), or the captured method otherwise. Sync
// `using` only ever sees undefined (skip) or a method (call, no await).
func (fc *funcCompiler) emitDisposeOne(r usingResource, kindReg uint16) {
	mark := fc.top
	// Skip a resource that was never reached: its method slot still holds the initial undefined. (A
	// reached await-using with no method holds null, which must NOT skip — it still awaits.)
	und := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadUndef, und, 0, 0)
	isUnreached := fc.pushTemp()
	fc.e.Emit(bytecode.OpStrictEq, isUnreached, r.methodReg, und)
	jSkip := fc.e.Emit(bytecode.OpJumpIfTrue, 0, isUnreached, 0)
	errReg := fc.pushTemp()
	pushH := fc.e.Emit(bytecode.OpPushHandler, 0, errReg, 0) // catch → Lcatch (fold the error)
	result := fc.pushTemp()
	if r.async {
		// result = (method is callable) ? method.call(value) : undefined; then await result (always).
		fc.e.Emit(bytecode.OpLoadUndef, result, 0, 0)
		jNoCall := fc.e.Emit(bytecode.OpJumpIfFalse, 0, r.methodReg, 0) // null marker → no call
		fc.emitDisposeCall(r, result)
		fc.e.PatchTarget(jNoCall, fc.here())
		awaited := fc.pushTemp()
		fc.e.Emit(bytecode.OpYield, awaited, result, 1) // the implied Await of async disposal
	} else {
		fc.emitDisposeCall(r, result) // sync: method is always callable here
	}
	fc.e.Emit(bytecode.OpPopHandler, 0, 0, 0)
	jDone := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	fc.e.PatchTarget(pushH, fc.here()) // Lcatch: the dispose threw; errReg holds it
	fc.e.Emit(bytecode.OpDisposeMerge, kindReg, errReg, 0)
	fc.e.PatchTarget(jDone, fc.here())
	fc.e.PatchTarget(jSkip, fc.here())
	fc.popTo(mark)
}

// emitDisposeCall calls a resource's captured dispose method with this = the resource's captured VALUE
// (no args), leaving the result in dst. Call layout: R[callBase]=this, R[callBase+1]=method.
//
// Both operands are hidden reserve slots read with a plain OpMov — no name is resolved here, which is
// what makes the sequence correct at the two very different places it is emitted from: the using scope's
// own Ldispose, and a break/continue's crossing copy at an arbitrary jump site (see usingResource).
func (fc *funcCompiler) emitDisposeCall(r usingResource, dst uint16) {
	mark := fc.top
	callBase := fc.pushTemp()
	fnSlot := fc.pushTemp() // must be callBase+1
	fc.e.Emit(bytecode.OpMov, callBase, r.valueReg, 0)
	fc.e.Emit(bytecode.OpMov, fnSlot, r.methodReg, 0)
	fc.e.Emit(bytecode.OpCall, dst, callBase, 0)
	// keep dst (allocated by the caller, below mark); release only the call scratch
	fc.popTo(mark)
}

// compileUsingBlock compiles a brace block that directly declares using resources: bind the block's
// lexicals (let/const/class + using names), then run the body inside a disposal scope.
func (fc *funcCompiler) compileUsingBlock(stmts []ast.Stmt) {
	decls := fc.blockLexDecls(stmts)
	restore := fc.openLexScope(decls)
	// Publish them on the runtime chain exactly as compileBlock does, before emitBlockFuncs, so a block
	// function born here captures the block's own lexEnv.
	popEnv := fc.openBlockEnv(stmts, decls)
	fc.emitBlockFuncs(decls) // create block-local function closures at entry (else a block fn stays TDZ)
	resources := fc.allocUsingResources(stmts)
	fc.emitUsingScope(resources, func() {
		fc.markArrayReserves(stmts)
		for _, st := range stmts {
			fc.compileStmt(st)
		}
	})
	popEnv()
	restore()
}

// compileBody compiles a statement list that forms a using-capable scope but whose non-using lexicals are
// handled elsewhere — a function or program body, or a try/catch/finally block (each a Block per spec). It
// wraps the list in a disposal scope when it directly declares using resources (binding only the using
// names here; the other top-level let/const are function-flat locals). With no using, it is the plain
// statement loop, so using-free callers are unaffected.
func (fc *funcCompiler) compileBody(stmts []ast.Stmt) {
	if !hasTopLevelUsing(stmts) {
		fc.compileStmtList(stmts)
		return
	}
	restore := fc.openLexScope(usingLexDecls(stmts))
	resources := fc.allocUsingResources(stmts)
	fc.emitUsingScope(resources, func() {
		fc.markArrayReserves(stmts)
		unreachable := false
		for _, st := range stmts {
			if unreachable && skippableStmt(st) {
				continue
			}
			fc.compileStmt(st)
			unreachable = unreachable || endsBlock(st)
		}
	})
	restore()
}

// compileExprDiscard emits x for its side effects only, with the temp stack left as it was found.
//
// `i++` / `++i` / `i--` on a plain local is special-cased: the general path's `temp = i` copy makes
// the scratch temp look loop-VARIANT to the LICM detector, which then refuses to hoist anything else
// sharing the temp (the dense-read guard collapse declines). Incrementing in place emits no copy.
// The discarded result is what makes it legal.
func (fc *funcCompiler) compileExprDiscard(x ast.Expr) {
	if u, ok := x.(*ast.UpdateExpr); ok && fc.inPlaceUpdate(u) {
		return
	}
	if a, ok := x.(*ast.AssignExpr); ok && fc.sinkLocals[a.Name] && a.CompoundRead == nil && len(fc.withScopes) == 0 {
		fc.compileSinkAssign(a)
		return
	}
	mark := fc.top
	switch a := x.(type) {
	case *ast.AssignExpr:
		fc.compileAssign(a, true)
	case *ast.MemberAssignExpr:
		fc.compileMemberAssign(a, true)
	case *ast.SeqExpr:
		for _, sub := range a.Exprs {
			fc.compileExprDiscard(sub)
		}
	default:
		fc.compileExpr(x)
	}
	fc.popTo(mark)
}

// inPlaceUpdate emits `i++` as a single in-place OpInc and reports true, or reports false if the
// target is anything other than a plain, definitely-initialized, assignable local register. Every
// condition here mirrors one branch that emitLoadVar/emitStoreVar would otherwise have taken.
func (fc *funcCompiler) inPlaceUpdate(n *ast.UpdateExpr) bool {
	if n.Target != nil || n.PrivTarget != nil || len(fc.withScopes) > 0 || fc.isConstBinding(n.Name) ||
		fc.resolvesToImmutableSelf(n.Name) {
		return false
	}
	if fc.paramTDZ[n.Name] { // parameter-scope TDZ: the read must throw a ReferenceError
		return false
	}
	ref := fc.resolveVar(n.Name)
	if ref.kind != varLocal {
		return false
	}
	if fc.lexical[n.Name] && fc.inTDZ(ref.idx) { // a let/const read here may be in the dead zone
		return false
	}
	var incC uint16 // OpInc direction: 0 = ++, 1 = --
	if n.Op == "--" {
		incC = 1
	}
	fc.e.Emit(bytecode.OpInc, ref.idx, ref.idx, incC) // i = ToNumeric(i) ± 1, typed
	return true
}

// compileForStmtCore emits a C-style `for (init; test; update) body` loop. init runs once; test (absent
// = always true) gates each iteration; update runs after the body (the continue target). For a `using`
// head (n.Init is a UsingDecl) the caller has already bound the names and opened the disposal scope, so
// forHeadDecls returns nothing and compileStmt(n.Init) captures the resources once.
func (fc *funcCompiler) compileForStmtCore(n *ast.ForStmt) {
	// A small constant trip count over a read-only counter is replicated; see unroll.go.
	if fc.tryUnrollConstTrip(n) {
		return
	}
	base := fc.top
	// A `for (let …; …)` head is a lexical scope around the loop (it doesn't leak out), and each
	// iteration gets a fresh binding so a closure made in one iteration keeps that iteration's value.
	headDecls := forHeadDecls(n.Init)
	closeHead := fc.openLexScope(headDecls) // TDZ-initializes (and boxes) each head slot
	// The head's `let`/`const` must be on the runtime env chain for EVERY clause that can resolve a
	// free name dynamically — the init, the test and the update, not just the body (forHeadEnv). All
	// four run inside the head's environment: ForStatement step 7 evaluates the LexicalDeclaration with
	// loopEnv as the running LexicalEnvironment, and ForBodyEvaluation step 3 runs test / stmt /
	// increment inside the current per-iteration environment.
	envIdx := fc.forHeadEnv(n, headDecls)
	if envIdx >= 0 {
		// loopEnv (ForStatement step 2): the record the INIT runs in, so a closure or a direct eval
		// there resolves the head's own bindings — in their DEAD ZONE until the declaration
		// initializes them (`for (let a = (function(){ return b })(), b = 2; …)` is a ReferenceError,
		// which is only reachable because the TDZ boxes openLexScope just emitted are what this
		// aliases). It is also the record a closure made in the init KEEPS: the rebind below leaves it
		// behind rather than mutating it.
		fc.emitPushBlockEnv(envIdx)
	}
	if n.Init != nil {
		fc.compileStmt(n.Init) // VarDecl / ExprStmt / UsingDecl (capture); leaves the temp stack balanced
	}
	// The head's own let/const bindings are definitely-initialized from here on: the init above bound
	// them, and each per-iteration copy re-binds before the update runs. Same argument (and the same
	// slot-keyed machinery) as the for-in/for-of loop var, so the test/body/update skip the redundant
	// OpCheckTDZ — and `for (let i = 0; …; i++)` becomes eligible for the in-place update below.
	for _, d := range headDecls {
		defer fc.markLoopVarInitialized(d.name, nil, "let")()
	}
	fc.resetCptn() // V starts undefined AFTER the init (an init expression is not the loop's completion)
	perIter := fc.perIterationSlots(n.Init)
	// ForBodyEvaluation step 2 runs CreatePerIterationEnvironment ONCE before the first test, so the
	// head's own environment — the one a closure created IN the init captured — is left behind and never
	// written again. `for (let x = 'a', _ = () => x; (x = 'b', …); …)` must keep _() === 'a'. Without
	// this copy the init closure shares the first iteration's binding and sees 'b'.
	fc.emitPerIterationCopy(perIter)
	if envIdx >= 0 {
		fc.rebindLexEnv(envIdx) // …and the env-chain half of that same step
	}
	loopBase := fc.top
	header := fc.here()
	// From here the head env is LIVE across the whole iteration, so every exit edge leaves from
	// inside it and pops: the continue target, the break pad and the test-failed edge.
	var jExit []int
	if n.Test != nil {
		jExit = fc.emitBranchUnless(n.Test, loopBase) // fused compare-and-branch for a relational test
	}

	lc := fc.pushLoop(true) // envDepth is already PAST the push, so a break/continue pops nothing itself
	fc.compileStmt(n.Body)
	fc.popLoop()

	cont := fc.here() // continue lands at the per-iteration rebind + update
	fc.emitPerIterationCopy(perIter)
	if envIdx >= 0 {
		// CreatePerIterationEnvironment again (ForBodyEvaluation step 3.e), BEFORE the increment: the
		// increment runs in the NEW iteration's environment, so a closure made in the update sees the
		// value the increment is about to write, not the finished iteration's.
		fc.rebindLexEnv(envIdx)
	}
	if n.Update != nil {
		fc.compileExprDiscard(n.Update)
	}
	fc.e.EmitJump(bytecode.OpJump, header, 0, 0) // back-edge to the test
	if envIdx >= 0 {
		fc.envBlockDepth-- // everything below is an exit pad: the head env dies there
	}

	// One pad for both mid-iteration exits (break, and the test-failed edge, which is evaluated with
	// the record live). It follows the back-edge, so only those jumps reach it.
	pad := -1
	if envIdx >= 0 && (len(jExit) > 0 || len(lc.breaks) > 0) {
		pad = fc.here()
		fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0)
	}
	end := fc.here()
	exit := end
	if pad >= 0 {
		exit = pad
	}
	fc.patchTargets(jExit, exit)
	for _, j := range lc.breaks {
		fc.e.PatchTarget(j, exit)
	}
	for _, j := range lc.continues {
		fc.e.PatchTarget(j, cont)
	}
	closeHead() // pop the for-head lexical scope
	fc.popTo(base)
}

// compileUsingDecl emits a `using x = e` / `await using x = e` binding: evaluate the initializer, bind the
// (immutable, block-scoped) name, then capture its dispose method into the scope-assigned hidden slot
// (OpDisposeMethod throws a TypeError here if the value is non-nullish but not disposable). The enclosing
// using-scope (allocUsingResources) must have assigned this declaration's method slots in fc.usingSlots.
func (fc *funcCompiler) compileUsingDecl(n *ast.UsingDecl) {
	slots, ok := fc.usingSlots[n]
	if !ok {
		fc.c.bail("using declaration outside a using-scope") // unreachable: every using-scope allocates first
	}
	for i, b := range n.Bindings {
		ip := b.Target.(*ast.IdentPat) // parser guarantees a simple identifier with an initializer
		mark := fc.top
		rv := fc.compileNamedExpr(b.Init, ip.Name)
		fc.storeLeaf(ip.Name, rv, true) // initialize the binding before capturing the method (spec order)
		// [[ResourceValue]]: the dispose call's `this`, captured HERE and never re-derived. rv is a temp
		// that popTo(mark) releases two lines below, and the binding it was stored into can be shadowed
		// at a crossing jump — so the value needs a persistent home of its own.
		fc.e.Emit(bytecode.OpMov, slots[i].value, rv, 0)
		fc.e.Emit(bytecode.OpDisposeMethod, slots[i].method, rv, asyncDisposeFlag(n.Await))
		fc.popTo(mark)
	}
}

// compileSinkAssign compiles `name = v;` for a write-only local (sraSinkSet): nothing reads name, so
// the store is dead and only v's evaluation remains. A bare identifier value has no side effect to
// keep -- its decl dominates (a scalar-replaced local, whose object was never built, must not be read
// as a value here; nor a spliced closure, which was never built) or, for any other name, a read that
// could throw is still emitted.
func (fc *funcCompiler) compileSinkAssign(a *ast.AssignExpr) {
	if id, ok := a.Value.(*ast.Ident); ok && (fc.sraLocals[id.Name] != nil || fc.spliceLocals[id.Name] != nil) {
		return
	}
	hint := a.Name
	if a.LHSParen {
		hint = "" // `(x) = function(){}` is not a NamedEvaluation (see compileExpr's AssignExpr arm)
	}
	mark := fc.top
	fc.compileNamedExpr(a.Value, hint)
	fc.popTo(mark)
}
