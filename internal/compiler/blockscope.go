package compiler

import (
	"slices"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// Block lexical scoping. A `let`/`const`/`class` inside a brace block is scoped to that block (TDZ before
// its declaration). collectDecls COUNTS each nested-block lexical into fc.lexReserve; reserveBlockLex
// sizes a slot region [blockLexBase, tempBase) above the function-scope locals; compileBlock hands each
// direct binding a fresh slot from it, TDZ-initializes it, and binds the name by save/restore over the
// function-flat locals/lexical/constNames maps. Slots are never reused across sibling blocks. Not
// covered: block scoping for switch-case / try-catch bodies (statement lists, not BlockStmt nodes).

// reserveBlockLex sizes the block-lexical slot region above the function-scope locals, after
// collectDecls has counted them into lexReserve. boxLocals records whether this function/script has a
// nested function (so compileBlock boxes its block lexicals, matching compileFunc's box-all decision).
func (fc *funcCompiler) reserveBlockLex(boxLocals bool) {
	fc.boxLocals = boxLocals
	fc.blockLexBase = fc.tempBase
	fc.lexCursor = fc.tempBase
	if int(fc.tempBase)+int(fc.lexReserve) >= maxOperand {
		fc.c.bail("too many locals")
	}
	fc.tempBase += fc.lexReserve
	fc.lexLimit = fc.tempBase // the region's true end, before any later sraAllocSlot raises tempBase
}

// lexDecl is one lexical binding a scope introduces: its name, whether it is const, and (for a
// block-level function declaration) the FuncDecl whose closure compileBlock creates into the slot at
// block entry. fn is nil for let/const/class/using.
type lexDecl struct {
	name    string
	isConst bool
	fn      *ast.FuncDecl
}

// blockLocalFunc reports whether a function declaration NESTED in a block is block-lexical (created at
// block entry, scoped to the block) rather than hoisted to the function scope. A function in STRICT
// code is always block-lexical; a generator/async function is block-lexical in any mode (never Annex-B
// hoisted). A sloppy PLAIN function declaration is block-lexical when it is a DIRECT child of a real
// block/switch-case statement list (directBlock) — Annex B B.3.2: it captures the block env AND gets a
// reached-position copy into a function-scope var (planAnnexB / compileStmt). In a synthetic
// single-statement position (`if (x) function f(){}`, an unbraced loop body — directBlock false) a sloppy
// plain declaration stays function-hoisted (Annex B B.3.3 synthetic-block semantics are not modeled).
func blockLocalFunc(strict, directBlock bool, n *ast.FuncDecl) bool {
	return strict || n.IsGenerator || n.IsAsync || directBlock
}

// openLexScope binds each declaration into a fresh block-scoped reserve slot, TDZ-initializing it (and
// boxing it — a fresh box — when the function boxes its locals, so a closure captures this scope's
// binding). It saves any outer binding of the same name and returns a restore func to call on scope
// exit. Shared by brace blocks (compileBlock) and C-style for-heads (per-iteration `let`).
func (fc *funcCompiler) openLexScope(decls []lexDecl) func() {
	if len(decls) == 0 {
		return func() {}
	}
	type savedBinding struct {
		name     string
		had      bool
		slot     uint16
		wasLex   bool
		wasConst bool
	}
	var restore []savedBinding
	var opened []uint16 // slots bound here — their tdzInit marks must not outlive this scope
	seen := map[string]bool{}
	funcs := map[string]bool{} // names a function declaration bound here
	for _, d := range decls {
		if d.name == "" {
			continue
		}
		if seen[d.name] && d.fn != nil && funcs[d.name] {
			// Annex B's repeated function declarations in a sloppy block (the parser lets only those
			// through): one binding, which each declaration initializes in turn, the last one winning.
			continue
		}
		if seen[d.name] {
			// Two lexical declarations of the same name in one scope — a genuine static-semantics
			// Early Error ("It is a Syntax Error if the BoundNames of LexicalDeclaration contains any
			// duplicate entries", 14.7.4.1 for a for-head, 14.2.1 for a block), NOT a coverage gap, so
			// it must reach the host as a throwable SyntaxError. The parser already catches the brace-block
			// shapes; only a for-head (`for (let i = 0, i = 1;;)`) reaches this line.
			fc.c.earlyError("redeclaration of %q", d.name)
		}
		seen[d.name] = true
		if d.fn != nil {
			funcs[d.name] = true
		}
		// An inlined body's let/const already has its slot (spliceBodyOpts, fc.inlineLex): the caller's
		// reserve was sized before the inline was planned. Nothing in an inlined body captures, so it is
		// never boxed.
		slot, inlined := fc.inlineLex[d.name]
		if !inlined {
			slot = fc.lexCursor
			if slot >= fc.tempBase {
				// The block-lexical reserve is sized by collectDecls; overrunning it would alias a live temp
				// (see the for-of fast-path/slow-desugar shared-slot rewind in compileStmt).
				fc.c.bail("block-lexical slot overflow at %q", d.name)
			}
			fc.lexCursor++
		}
		opened = append(opened, slot)
		old, had := fc.locals[d.name]
		restore = append(restore, savedBinding{d.name, had, old, fc.lexical[d.name], fc.constNames[d.name]})
		fc.locals[d.name] = slot
		if fc.lexical == nil {
			fc.lexical = map[string]bool{}
		}
		fc.lexical[d.name] = true
		if fc.constNames == nil {
			fc.constNames = map[string]bool{}
		}
		fc.constNames[d.name] = d.isConst
		if !inlined && fc.boxLocals && fc.nameBoxed(d.name) {
			fc.e.Emit(bytecode.OpLoadTDZ, slot, 0, 0)
			fc.captured[slot] = true
			fc.e.Emit(bytecode.OpBoxLocal, slot, 0, 0)
		} else {
			fc.emitLoadTDZ(slot)
		}
	}
	return func() {
		for _, slot := range opened {
			// Keeps a mark from outliving its binding; lexCursor normally only rises, so this is defensive.
			delete(fc.tdzInit, slot)
		}
		for i := len(restore) - 1; i >= 0; i-- {
			r := restore[i]
			if r.had {
				fc.locals[r.name] = r.slot
			} else {
				delete(fc.locals, r.name)
			}
			fc.lexical[r.name] = r.wasLex
			fc.constNames[r.name] = r.wasConst
		}
	}
}

// markLexInitialized records that name's lexical slot is definitely out of its dead zone at the
// current emit point, so later reads skip OpCheckTDZ. Called after a let/const declarator's
// initializer has stored — from there on, in straight-line emit order, the binding IS initialized.
//
// SOUNDNESS: the mark says "control reaching a later emit point has run the initializer". That
// holds wherever code is only reachable by FALLING FORWARD from here. The one construct that
// breaks it is switch: the CaseBlock is a single lexical scope whose case bodies are JUMP targets,
// so `case 2:` can reach a read of a `const` declared under `case 1:` without the initializer ever
// having run — that read must still throw, and compileStmt drops every mark at each case entry.
// A loop body re-emits its OpLoadTDZ inside the loop and re-runs the initializer every iteration,
// so the mark is correct per-iteration there. openLexScope's restore also drops the marks it made,
// keeping a mark from outliving its binding (see the note there).
//
// Only plain, uncaptured slots matter: a captured binding is boxed and read via OpGetBox, which
// carries its own dead-zone trap and never consults tdzInit.
func (fc *funcCompiler) markLexInitialized(name string) {
	if len(fc.withScopes) > 0 || !fc.lexical[name] {
		return
	}
	if slot, ok := fc.locals[name]; ok && !fc.captured[slot] {
		fc.tdzInit[slot] = true
	}
}

// A tdzLoad is the OpLoadTDZ at instruction at, putting plain lexical slot in its dead zone.
type tdzLoad struct {
	at   int
	slot uint16
}

// emitLoadTDZ puts plain lexical slot in its dead zone at its scope's entry, a load retractTDZLoads
// drops when nothing reads the hole.
func (fc *funcCompiler) emitLoadTDZ(slot uint16) {
	fc.tdzLoads = append(fc.tdzLoads, tdzLoad{fc.e.Emit(bytecode.OpLoadTDZ, slot, 0, 0), slot})
}

// inTDZ reports whether lexical slot may be in its dead zone at the current emit point, where an access
// is about to guard it; the slot then keeps the hole its scope entry loads.
func (fc *funcCompiler) inTDZ(slot uint16) bool {
	if fc.tdzInit[slot] {
		return false
	}
	if fc.tdzRead == nil {
		fc.tdzRead = map[uint16]bool{}
	}
	fc.tdzRead[slot] = true
	return true
}

// retractTDZLoads rewrites to OpNop each scope entry's OpLoadTDZ whose slot every access found
// initialized (markLexInitialized's straight-line proof) and no box took: the initializer writes the
// slot before anything reads it, so the hole is never seen (V8's hole-check elimination). OpNop keeps
// every jump target in place and links to no code.
func (fc *funcCompiler) retractTDZLoads() {
	if len(fc.tdzLoads) == 0 {
		return
	}
	code := fc.e.Code()
	var boxed map[uint16]bool
	for pc := 0; pc < len(code); pc += bytecode.InstrSize {
		op, a, b, _ := bytecode.DecodeAt(code, pc)
		switch op {
		case bytecode.OpBoxLocal:
			b = 1
		case bytecode.OpBoxLocals:
		default:
			continue
		}
		if boxed == nil {
			boxed = map[uint16]bool{}
		}
		for r := a; r < a+b; r++ {
			boxed[r] = true
		}
	}
	for _, l := range fc.tdzLoads {
		if fc.tdzRead[l.slot] || boxed[l.slot] {
			continue
		}
		if op, a, _, _ := bytecode.DecodeAt(code, l.at*bytecode.InstrSize); op == bytecode.OpLoadTDZ && a == l.slot {
			fc.e.PatchOp(l.at, bytecode.OpNop)
		}
	}
	fc.tdzLoads = nil
}

// compileBlock compiles a brace block as a lexical scope: bind its direct let/const/class declarations
// (before the body, so a function declaration or forward reference within sees them in TDZ), compile
// the body, then unbind them.
func (fc *funcCompiler) compileBlock(stmts []ast.Stmt) {
	if hasTopLevelUsing(stmts) {
		fc.compileUsingBlock(stmts) // wrap the block in a disposal scope (see using.go)
		return
	}
	decls := fc.blockLexDecls(stmts)
	restore := fc.openLexScope(decls)
	// The env is pushed BEFORE the block functions are created: an env-mode closure captures the lexEnv
	// live at its creation, so a block function born before the push would resolve its free names past
	// this block (finding a `with` object, or an outer binding of the same name) forever after.
	popEnv := fc.openBlockEnv(stmts, decls)
	fc.emitBlockFuncs(decls) // BlockDeclarationInstantiation: create block-local function closures at entry
	fc.compileStmtList(stmts)
	popEnv()
	restore()
}

// emitBlockFuncs creates the closures for a scope's block-local function declarations into their
// (already openLexScope-bound, TDZ-initialized) slots — the function-initialization step of
// BlockDeclarationInstantiation, run at scope ENTRY after EVERY name is bound, so mutual recursion and
// forward references between block functions resolve. Overwrites the slot's TDZ sentinel with the closure.
func (fc *funcCompiler) emitBlockFuncs(decls []lexDecl) {
	for _, d := range decls {
		if d.fn == nil {
			continue
		}
		n := d.fn
		// Same body compilation as a top-level hoisted declaration (env role, async/generator variant
		// selection, [[SourceText]]) — share it rather than keep a second copy of the switch in step.
		idx := fc.c.compileHoistedFuncBody(n)
		mark := fc.top
		r := fc.pushTemp()
		fc.emitMakeFunc(r, idx)
		if !fc.emitStoreVar(n.Name, r) { // the openLexScope-bound block-lexical slot (boxed → OpSetBox)
			fc.c.bail("block function %q not bound", n.Name)
		}
		fc.popTo(mark)
	}
}

// openBlockEnv, in an env-mode function, publishes a block's lexical bindings into a Declarative
// Environment Record pushed onto the lexEnv chain (OpPushBlockEnv). Returns a func that pops the env
// (OpPopBlockEnv) at scope exit.
//
// Anything that resolves a free name through the RUNTIME chain — a direct eval, and equally a nested
// function/arrow/class member, whose OpGetEnvName reroute walks the same chain — must find this block's
// let/const/class there or it resolves past them to an outer binding (or, inside a `with`, to the with
// object). So the gate is "governs a direct eval OR a nested function", matching the identical predicate
// the WithStmt case uses to decide whether to push its Object Environment Record at all. It stays
// confined to env-mode functions: outside them nothing walks the chain and the block pays nothing.
//
// The pop below covers the block's NORMAL exit. A stale record would SHADOW a live outer binding of the
// same name (wrong reads, lost writes, a spurious const TypeError), and each throwing iteration would
// leak one more, so every abrupt exit is covered elsewhere:
//
//	break / continue / labeled break — emitCrossedEnvs, a compile-time count off envBlockDepth.
//	throw / return / a finally reached by either — saveLexEnv/restoreLexEnv, a register parked at the
//	  handler push and reinstated at every landing pad (the depth is not knowable at compile time).
//	a break/continue that CROSSES a finally — it jumps into the finally's one shared body, whose entry
//	  pad restores off the same register (finRegion), and resumes its own crossing at that body's tail.
func (fc *funcCompiler) openBlockEnv(stmts []ast.Stmt, decls []lexDecl) func() {
	idx := fc.lexEnvShape(stmts, decls)
	if idx < 0 {
		return func() {}
	}
	return fc.pushLexEnv(idx)
}

// pushLexEnv emits the push for an already-built EnvShape and returns its matching pop. Split from
// openBlockEnv for the callers that must place the pop themselves (a switch's CaseBlock, whose breaks
// all land on it).
func (fc *funcCompiler) pushLexEnv(idx int) func() {
	fc.emitPushBlockEnv(idx)
	return func() {
		fc.envBlockDepth--
		fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0)
	}
}

// emitPushBlockEnv is the ONE place an OpPushBlockEnv is emitted with its depth bookkeeping: the
// loop-head / CaseBlock / using-scope callers place their own pops, so they call this rather than
// pushLexEnv. It also records that this function moves its lexEnv (envPushed), which is what makes the
// speculative handler save/restore pairs real rather than retracted.
func (fc *funcCompiler) emitPushBlockEnv(idx int) {
	fc.e.Emit(bytecode.OpPushBlockEnv, uint16(idx), 0, 0)
	fc.envBlockDepth++ // a top-level eval compiled inside this block goes direct (sees these lexicals)
	fc.envPushed = true
}

// noEnvSave marks a handler in a frame that owns no lexEnv slot: nothing to save, nothing to restore.
const noEnvSave = uint16(0xFFFF)

// saveLexEnv reserves a frame register and parks the frame's live lexEnv in it, returning the register.
// Call it IMMEDIATELY BEFORE an OpPushHandler and hand the register to restoreLexEnv at every landing
// pad that handler can resume at.
//
// This is the throw half of the chain-balancing story. A break/continue is a compile-time jump, so
// emitCrossedEnvs knows how many records to pop; a throw leaves from whatever depth the expression sat
// at, and the handler record (written inline by native code) has no lexEnv field. A register is an
// ordinary frame slot, so the collector traces the parked Env and a generator/async suspension carries it.
//
// The register is reserved with pushTemp, so the CALLER must frame the whole try in a mark/popTo pair
// (every current caller already does, for its kindReg/valReg).
func (fc *funcCompiler) saveLexEnv() uint16 {
	if !fc.envMode() && !fc.topLevelEval {
		return noEnvSave // no lexEnv slot on this frame: nothing can ever be stale
	}
	r := fc.pushTemp()
	fc.envSaveSites = append(fc.envSaveSites, fc.e.Emit(bytecode.OpSaveLexEnv, r, 0, 0))
	return r
}

// restoreLexEnv puts the chain back to what saveLexEnv parked in r. Emit it as the FIRST instruction of
// a landing pad — a catch entry, a finally entry (reached by a throw, by returnThroughFinally, and by
// normal fall-through alike), a for-of Lclose. On the fall-through path it is a no-op by construction
// (the block that just completed balanced its own pushes), so one pad serves every entry edge.
func (fc *funcCompiler) restoreLexEnv(r uint16) {
	if r == noEnvSave {
		return
	}
	fc.envSaveSites = append(fc.envSaveSites, fc.e.Emit(bytecode.OpRestoreLexEnv, r, 0, 0))
}

// dropUnusedEnvSaves retracts every speculative save/restore when the function never moved its lexEnv.
// A handler's save must be emitted BEFORE its try body is compiled, so the compiler cannot yet know
// whether the body will push. Rewriting to OpNop rather than deleting keeps every jump target and handler
// PC in place, and OpNop lowers to nothing, so such a frame keeps its lowerability. A surviving pair only
// exists in a function that also emitted OpPushBlockEnv or OpPushWithEnv, neither of which lowers.
func (fc *funcCompiler) dropUnusedEnvSaves() {
	if !fc.envPushed {
		for _, i := range fc.envSaveSites {
			fc.e.PatchOp(i, bytecode.OpNop)
		}
	}
	fc.envSaveSites = nil
}

// lexEnvShape is openBlockEnv's shape half, split out so a loop head can reuse it: the EnvShape index
// that aliases each of decls' (already openLexScope-bound) slots by name, or -1 when no env is needed —
// not an eval-participating function, no lexicals to publish, or nothing in the governed statements that
// resolves through the runtime chain. Emits nothing; the caller places the push/pop.
//
// The gate is STRUCTURAL (does this scope govern a direct eval, or any nested function at all) and not
// narrowed by NAME: in env mode names resolve dynamically and nestedCaptureNames' set cannot be trusted
// to be complete, so a miss would be a silent wrong-scope read.
func (fc *funcCompiler) lexEnvShape(stmts []ast.Stmt, decls []lexDecl) int {
	if (!fc.envMode() && !fc.topLevelEval) || len(decls) == 0 {
		return -1
	}
	if !scopeHasDirectEval(stmts, nil) && !hasNestedFunction(stmts) {
		return -1 // nothing here resolves through the runtime chain at all
	}
	return fc.envShapeForDecls(decls)
}

// envShapeForDecls builds the Declarative EnvShape aliasing each of decls' already-bound slots by name,
// or -1 when none of them is bound. Emits nothing. Callers that own their gate (compileClass's class-name
// binding, which is not a statement list) use it directly.
func (fc *funcCompiler) envShapeForDecls(decls []lexDecl) int {
	sh := bytecode.EnvShape{Kind: uint8(value.EnvDeclarative)}
	for _, d := range decls {
		slot, ok := fc.locals[d.name] // openLexScope assigned the block-lexical slot
		if !ok {
			continue
		}
		sh.Names = append(sh.Names, uint32(fc.c.stringIndex(d.name)))
		var attr uint8
		if !d.isConst {
			attr = bytecode.EnvAttrMutable
		}
		sh.Attrs = append(sh.Attrs, attr)
		sh.Regs = append(sh.Regs, slot)
	}
	if len(sh.Names) == 0 {
		return -1
	}
	idx := fc.c.addEnvShape(sh)
	if idx > maxOperand {
		fc.c.bail("too many env shapes")
	}
	return int(idx)
}

// loopHeadEnv publishes a LOOP HEAD's lexical bindings — `for (let i…;;)`, `for (let x of/in …)` — to a
// direct eval in the loop body. Same gate as openBlockEnv, but pushed and popped once PER ITERATION:
// emitPerIterationCopy / emitFreshIterationBoxes give each binding a fresh box every step, and
// opPushBlockEnv aliases whichever box it finds at push time, so one hoisted env would serve iteration 0's boxes.
//
// Returns -1 when no env is needed. Otherwise the caller emits the push after the loop test and the pop
// at BOTH mid-iteration exits it owns — the continue target and a break landing pad. A `break label` to
// an OUTER loop still skips the inner pops, as does an unwinding throw (openBlockEnv's exposure).
func (fc *funcCompiler) loopHeadEnv(body ast.Stmt, decls []lexDecl) int {
	if body == nil {
		return -1
	}
	return fc.lexEnvShape([]ast.Stmt{body}, decls)
}

// forHeadEnv is loopHeadEnv for a C-style `for`, gated on ALL FOUR clauses that can resolve a free name
// through the runtime chain — the init, the test, the update and the body — not just the body.
//
// Every clause runs with the head's environment as the running LexicalEnvironment, so a nested function
// or direct eval in any of them (init, test, update, body) must find the head's `let`/`const` there.
//
// A clause is wrapped in a synthetic ExprStmt because both halves of lexEnvShape's predicate accept a
// statement list and do not care about statement-ness.
func (fc *funcCompiler) forHeadEnv(n *ast.ForStmt, decls []lexDecl) int {
	if n == nil {
		return -1
	}
	var stmts []ast.Stmt
	if n.Body != nil {
		stmts = append(stmts, n.Body)
	}
	if n.Init != nil {
		stmts = append(stmts, n.Init)
	}
	if n.Test != nil {
		stmts = append(stmts, &ast.ExprStmt{X: n.Test})
	}
	if n.Update != nil {
		stmts = append(stmts, &ast.ExprStmt{X: n.Update})
	}
	return fc.lexEnvShape(stmts, decls)
}

// forHeadSourceEnv gates the env a for-in/for-of HEAD needs while its iterable expression evaluates.
// ForIn/OfHeadEvaluation puts the head's BoundNames in a fresh UNINITIALIZED declarative environment, so
// `for (let x of (function(){ return [typeof x] })())` is a ReferenceError off x's dead zone. The record
// is discarded when the head is done (each iteration's record is a sibling), which a push/pop around the
// expression gives; a closure created in the expression keeps a binding that stays in its dead zone.
func (fc *funcCompiler) forHeadSourceEnv(src ast.Expr, decls []lexDecl) int {
	if src == nil {
		return -1
	}
	return fc.lexEnvShape([]ast.Stmt{&ast.ExprStmt{X: src}}, decls)
}

// rebindLexEnv replaces the innermost block Environment Record with a FRESH record of the same shape:
// the spec's CreatePerIterationEnvironment, a SIBLING of the outgoing record (same [[OuterEnv]]). One
// record out, one in, so the chain depth and envBlockDepth are unchanged.
//
// It must run AFTER the per-iteration re-boxing, because opPushBlockEnv aliases whichever box each slot
// holds AT PUSH TIME.
//
// A `const` head is a deliberate over-approximation (ForStatement step 9 keeps a single record for it):
// the bindings are immutable and record identity is unobservable, and a second gate would have to agree
// with perIterationSlots.
func (fc *funcCompiler) rebindLexEnv(idx int) {
	fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0)
	fc.e.Emit(bytecode.OpPushBlockEnv, uint16(idx), 0, 0)
}

// blockLexDecls returns the lexical bindings a block introduces directly: its top-level let/const (and
// their destructuring leaves), class declarations, and block-LOCAL function declarations (strict, or any
// generator/async — see blockLocalFunc). `var` and sloppy plain function declarations are function-scoped
// (handled by collectDecls/hoistFuncDecls), so they are skipped. A method (not a free function) so it can
// read the current strictness, which decides whether a plain function declaration is block-lexical.
func (fc *funcCompiler) blockLexDecls(stmts []ast.Stmt) []lexDecl {
	var decls []lexDecl
	for _, st := range stmts {
		switch n := st.(type) {
		case *ast.VarDecl:
			if n.Kind == "var" {
				continue
			}
			isConst := n.Kind == "const"
			for _, b := range n.Bindings {
				for _, name := range patLeafNames(b.Target) {
					decls = append(decls, lexDecl{name: name, isConst: isConst})
				}
			}
		case *ast.ClassDecl:
			decls = append(decls, lexDecl{name: n.Name})
		case *ast.FuncDecl:
			if blockLocalFunc(fc.c.strict, true, n) { // a blockLexDecls list is always a direct block/case body
				decls = append(decls, lexDecl{name: n.Name, fn: n})
			}
		case *ast.UsingDecl:
			// `using`/`await using` bindings are block-scoped and immutable (const-like).
			for _, b := range n.Bindings {
				if ip, ok := b.Target.(*ast.IdentPat); ok {
					decls = append(decls, lexDecl{name: ip.Name, isConst: true})
				}
			}
		}
	}
	return decls
}

// lexNamesNonFn returns the names a statement list lexically declares that are NOT block functions:
// let/const (and their destructuring leaves), class names, and using names. These are the names whose
// presence in an ENCLOSING scope suppresses an Annex-B B.3.2 var for a block-level function (a same-named
// block function in the same block is a SyntaxError the parser already rejects, so it never appears here).
func lexNamesNonFn(stmts []ast.Stmt) map[string]bool {
	m := map[string]bool{}
	for _, st := range stmts {
		switch n := st.(type) {
		case *ast.VarDecl:
			if n.Kind == "let" || n.Kind == "const" {
				for _, b := range n.Bindings {
					for _, name := range patLeafNames(b.Target) {
						m[name] = true
					}
				}
			}
		case *ast.ClassDecl:
			m[n.Name] = true
		case *ast.UsingDecl:
			for _, b := range n.Bindings {
				if ip, ok := b.Target.(*ast.IdentPat); ok {
					m[ip.Name] = true
				}
			}
		}
	}
	return m
}

// planAnnexB computes the Annex-B B.3.2 var bindings for the function/script body: each sloppy-mode
// block-level (direct block / switch-case / try-block) plain function declaration whose name does NOT
// collide with a formal parameter or with a lexical binding (let/const/class/using) in any ENCLOSING scope
// gets a function-scope var. That var is allocated (a local slot, or a global at script scope) and recorded
// in fc.annexBTargets, and compileStmt copies the block-local closure into it when the declaration is
// reached. Strict code has no Annex-B (the early return). Must run AFTER collectDecls (so a name already
// var-bound dedups) and BEFORE reserveBlockLex (the slot comes from the function-scope region).
func (c *compiler) planAnnexB(fc *funcCompiler, body []ast.Stmt, funcsGlobal bool) {
	if c.strict {
		return
	}
	if fc.annexBTargets == nil {
		fc.annexBTargets = map[*ast.FuncDecl]annexBTarget{}
	}
	base := map[string]bool{}            // names an Annex-B var must NOT collide with (params + enclosing lexicals)
	for _, name := range fc.paramNames { // B.3.2.1: the BoundNames of the formals — destructured leaves and the rest name included
		base[name] = true
	}
	if fc.selfName != "" {
		base[fc.selfName] = true // a named function expression's own binding is immutable — don't shadow it
	}
	for name := range lexNamesNonFn(body) {
		base[name] = true
	}
	var eligible []*ast.FuncDecl
	// denied holds declarations a scope-specific Early Error rules out even though the enclosing-lexical
	// set does not — currently only a function declared DIRECTLY in a catch Block under the catch
	// parameter's name (see the TryStmt case in walk).
	denied := map[*ast.FuncDecl]bool{}
	// mark records the direct sloppy-plain block functions of a block/case body whose name is free of the
	// enclosing lexical set `encl`.
	mark := func(stmts []ast.Stmt, encl map[string]bool) {
		for _, st := range stmts {
			fn, ok := st.(*ast.FuncDecl)
			if !ok || fn.IsGenerator || fn.IsAsync || encl[fn.Name] || denied[fn] {
				continue
			}
			if _, seen := fc.annexBTargets[fn]; !seen {
				fc.annexBTargets[fn] = annexBTarget{} // placeholder; the target slot/global is filled below
				eligible = append(eligible, fn)
			}
		}
	}
	// walk descends the statement tree, marking direct block functions and accumulating enclosing lexical
	// names. `encl` is the union of lexical names of all ancestor scopes (NOT this scope's own — a name
	// declared in the same block as the function can only be the function itself, already excluded).
	var walk func(stmts []ast.Stmt, encl map[string]bool, isBlock bool)
	union := func(a, b map[string]bool) map[string]bool {
		out := make(map[string]bool, len(a)+len(b))
		for k := range a {
			out[k] = true
		}
		for k := range b {
			out[k] = true
		}
		return out
	}
	walk = func(stmts []ast.Stmt, encl map[string]bool, isBlock bool) {
		if isBlock {
			mark(stmts, encl)
		}
		inner := encl
		if isBlock {
			inner = union(encl, lexNamesNonFn(stmts))
		}
		for _, st := range stmts {
			switch n := st.(type) {
			case *ast.BlockStmt:
				walk(n.Body, inner, true)
			case *ast.IfStmt:
				walk([]ast.Stmt{n.Then}, inner, false)
				if n.Else != nil {
					walk([]ast.Stmt{n.Else}, inner, false)
				}
			case *ast.TryStmt:
				walk(n.Body, inner, true)
				if n.HasCatch {
					// B.3.2 requires that replacing the FunctionDeclaration with a VariableStatement bind no Early Errors;
					// 14.15.1 lets the catch parameter's BoundNames collide with neither the Block's LexicallyDeclaredNames
					// nor VarDeclaredNames. B.3.4 exempts a SIMPLE `catch (e)`, so only the DESTRUCTURING form suppresses
					// the Annex-B var for a function nested deeper in the catch Block.
					ce := inner
					if n.CatchPat != nil {
						cp := map[string]bool{}
						for _, nm := range patLeafNames(n.CatchPat) {
							cp[nm] = true
						}
						ce = union(inner, cp)
					} else if n.CatchParam != "" {
						// The FIRST rule survives B.3.4 unchanged: a function declared DIRECTLY in the
						// catch Block is one of its LexicallyDeclaredNames, so `catch (e) { function e(){} }`
						// is an Early Error whatever B.3.4 says about vars — never Annex-B eligible.
						for _, st := range n.CatchBody {
							if fn, ok := st.(*ast.FuncDecl); ok && fn.Name == n.CatchParam {
								denied[fn] = true
							}
						}
					}
					walk(n.CatchBody, ce, true)
				}
				walk(n.Finally, inner, true)
			case *ast.SwitchStmt:
				var all []ast.Stmt
				for _, cs := range n.Cases {
					all = append(all, cs.Body...)
				}
				walk(all, inner, true)
			case *ast.ForStmt:
				fe := inner
				if n.Init != nil {
					fe = union(inner, lexNamesNonFn([]ast.Stmt{n.Init}))
				}
				walk([]ast.Stmt{n.Body}, fe, false)
			case *ast.ForInStmt:
				walk([]ast.Stmt{n.Body}, union(inner, headNameSet(n.Name, n.Pat, n.Kind)), false)
			case *ast.ForOfStmt:
				walk([]ast.Stmt{n.Body}, union(inner, headNameSet(n.Name, n.Pat, n.Kind)), false)
			case *ast.WhileStmt:
				walk([]ast.Stmt{n.Body}, inner, false)
			case *ast.DoWhileStmt:
				walk([]ast.Stmt{n.Body}, inner, false)
			case *ast.LabeledStmt:
				walk([]ast.Stmt{n.Body}, inner, false)
			case *ast.WithStmt:
				walk([]ast.Stmt{n.Body}, inner, false)
			}
		}
	}
	walk(body, base, false) // the function/program top is not a block (its direct functions are var-scoped)
	for _, fn := range eligible {
		switch {
		case c.evalEnv && funcsGlobal: // the eval unit's <main>; a function nested in it takes the slot path
			// B.3.2.3: a direct eval's block function gets its var in the CALLER's variable environment,
			// which the VM creates from this list (create-if-absent — an existing caller binding of the
			// same name, e.g. a formal parameter, is reused, never reset to undefined).
			//
			// A name the eval ALSO var-declares stays on this list: step 7.a skips only the CREATE for it, while
			// 7.b (the reached-position copy) runs regardless and is gated at runtime on membership of this list.
			// `eval("if (1) function f(){} after = f; var f = 123")` must see the function in `after`.
			if !slices.Contains(fc.annexBEvalNames, fn.Name) {
				fc.annexBEvalNames = append(fc.annexBEvalNames, fn.Name)
			}
			fc.annexBTargets[fn] = annexBTarget{varEnv: true}
		case funcsGlobal:
			fc.addGlobalVar(fn.Name)
			fc.annexBTargets[fn] = annexBTarget{global: true}
		default:
			c.declareName(fn.Name, fc, false) // dedups against an existing var/param/function slot
			fc.annexBTargets[fn] = annexBTarget{slot: fc.locals[fn.Name]}
		}
	}
}

// headNameSet returns the lexical names a for-in/for-of `let`/`const` head declares (empty for var/bare).
func headNameSet(name string, pat ast.Pat, kind string) map[string]bool {
	m := map[string]bool{}
	for _, d := range forInOfHeadLexDecls(name, pat, kind) {
		m[d.name] = true
	}
	return m
}

// emitLoadSlot / emitStoreSlot move a value to/from a SPECIFIC function-scope slot, respecting whether it
// is boxed (a captured local). Used for the Annex-B copy, where the destination outer var is shadowed in
// fc.locals by the block-local binding so the name-based emitStoreVar would target the wrong slot.
func (fc *funcCompiler) emitLoadSlot(dst, slot uint16) {
	if fc.captured[slot] {
		fc.e.Emit(bytecode.OpGetBox, dst, slot, 0)
	} else {
		fc.e.Emit(bytecode.OpMov, dst, slot, 0)
	}
}

func (fc *funcCompiler) emitStoreSlot(slot, src uint16) {
	if fc.captured[slot] {
		fc.e.Emit(bytecode.OpSetBox, slot, src, 0)
	} else {
		fc.e.Emit(bytecode.OpMov, slot, src, 0)
	}
}

// forHeadDecls returns the lexical bindings a C-style for-head declares, or nil for a `var` head / no
// declaration. These are scoped to the loop and given a fresh per-iteration binding (emitPerIterationCopy).
func forHeadDecls(init ast.Stmt) []lexDecl {
	vd, ok := init.(*ast.VarDecl)
	if !ok || vd.Kind == "var" {
		return nil
	}
	isConst := vd.Kind == "const"
	var decls []lexDecl
	for _, b := range vd.Bindings {
		for _, name := range patLeafNames(b.Target) {
			decls = append(decls, lexDecl{name: name, isConst: isConst})
		}
	}
	return decls
}

// perIterationSlots returns the boxed register slots a C-style for-head `let`/`const` declares — the
// per-iteration bindings that must be copied into a fresh box each iteration so a closure created in one
// iteration keeps that iteration's value (`for (let i…) fns[i] = () => i` gives 0,1,2…). Empty unless
// the bindings are boxed: without a nested function to capture them, fresh-vs-shared is unobservable.
func (fc *funcCompiler) perIterationSlots(init ast.Stmt) []uint16 {
	vd, ok := init.(*ast.VarDecl)
	if !ok || vd.Kind == "var" {
		return nil
	}
	var slots []uint16
	for _, b := range vd.Bindings {
		for _, name := range patLeafNames(b.Target) {
			if slot, ok := fc.locals[name]; ok && fc.captured[slot] {
				slots = append(slots, slot)
			}
		}
	}
	return slots
}

// loopVarPerIterSlots returns the captured boxed slots a for-in/for-of `let`/`const`/`using` loop
// target declares — re-boxed into a fresh binding each iteration (ForIn/OfBodyEvaluation step 6.e's
// `iterationEnv`, one NewDeclarativeEnvironment per iteration) so
// `for (let x of [1,2,3]) fns.push(() => x)` captures 1,2,3 not 3,3,3. A `using` head is a
// lexicalBinding ForDeclaration and takes the same branch. Empty for a var/bare head, or when nothing
// captures the binding (fresh-vs-shared is then unobservable).
func (fc *funcCompiler) loopVarPerIterSlots(name string, pat ast.Pat, kind string) []uint16 {
	if kind == "" || kind == "var" {
		return nil
	}
	var names []string
	if pat != nil {
		names = patLeafNames(pat)
	} else if name != "" {
		names = []string{name}
	}
	var slots []uint16
	for _, nm := range names {
		if slot, ok := fc.locals[nm]; ok && fc.captured[slot] {
			slots = append(slots, slot)
		}
	}
	return slots
}

// markLoopVarInitialized marks the for-in/for-of let/const loop-var binding slot(s) as definitely
// initialized for the loop body: the header re-runs storeLeaf/bindPattern every iteration BEFORE the
// body, so a body read can never observe the dead zone and its OpCheckTDZ is redundant. Keyed by SLOT, so
// a body block that shadows the name with its own let/const (a fresh, higher lexCursor slot) keeps its TDZ
// guard. Returns a restore that clears the marks at loop exit. A var/bare head declares no lexical slot;
// a boxed loop var reads via OpGetBox, which carries its own TDZ trap.
func (fc *funcCompiler) markLoopVarInitialized(name string, pat ast.Pat, kind string) func() {
	if kind != "let" && kind != "const" {
		return func() {}
	}
	var names []string
	if pat != nil {
		names = patLeafNames(pat)
	} else if name != "" {
		names = []string{name}
	}
	var marked []uint16
	for _, nm := range names {
		if slot, ok := fc.locals[nm]; ok && !fc.tdzInit[slot] {
			fc.tdzInit[slot] = true
			marked = append(marked, slot)
		}
	}
	return func() {
		for _, slot := range marked {
			delete(fc.tdzInit, slot)
		}
	}
}

// forInOfHeadLexDecls returns the lexical bindings a for-in/for-of `let`/`const`/`using` head
// declares — bound (TDZ-initialized) by openLexScope so they are loop-scoped (not leaking out) and in
// scope, in their dead zone, while the iterable expression evaluates. nil for a var/bare head.
//
// `using` (and `await using`) is a lexicalBinding ForDeclaration like any other: ForIn/OfHeadEvaluation
// puts its BoundNames in a fresh declarative environment, uninitialized, BEFORE evaluating the
// AssignmentExpression — so `for (using x of [x])` is a ReferenceError, exactly as `for (let x of [x])`
// is. Its binding is immutable after initialization, like a const.
func forInOfHeadLexDecls(name string, pat ast.Pat, kind string) []lexDecl {
	if kind != "let" && kind != "const" && kind != "using" && kind != "await using" {
		return nil
	}
	isConst := kind == "const" || kind == "using" || kind == "await using"
	var decls []lexDecl
	if pat != nil {
		for _, nm := range patLeafNames(pat) {
			decls = append(decls, lexDecl{name: nm, isConst: isConst})
		}
	} else if name != "" {
		decls = append(decls, lexDecl{name: name, isConst: isConst})
	}
	return decls
}

// emitFreshIterationBoxes gives each captured loop binding a fresh TDZ box at the top of a for-in/for-of
// iteration (CreatePerIterationEnvironment), so a closure made in one iteration keeps that iteration's
// binding. Unlike emitPerIterationCopy it does NOT carry the prior value forward — the head environment's
// binding is always uninitialized; the loop's storeLeaf/bindPattern initializes the fresh box from
// the iteration value next.
func (fc *funcCompiler) emitFreshIterationBoxes(slots []uint16) {
	for _, slot := range slots {
		fc.e.Emit(bytecode.OpLoadTDZ, slot, 0, 0)
		fc.e.Emit(bytecode.OpBoxLocal, slot, 0, 0)
	}
}

// emitPerIterationCopy implements the spec's CreatePerIterationEnvironment for a C-style for loop: give
// each per-iteration binding a fresh box holding its current value. Read the value out of the current
// box, then re-box the slot. Called once after the head init and again after each body (the continue
// target), before the increment.
func (fc *funcCompiler) emitPerIterationCopy(slots []uint16) {
	if len(slots) == 0 {
		return
	}
	mark := fc.top
	tmp := fc.pushTemp()
	for _, slot := range slots {
		fc.e.Emit(bytecode.OpGetBox, tmp, slot, 0) // value out of the current box
		fc.e.Emit(bytecode.OpMov, slot, tmp, 0)    // slot holds the plain value
		fc.e.Emit(bytecode.OpBoxLocal, slot, 0, 0) // fresh box holding it
	}
	fc.popTo(mark)
}

// patLeafNames returns the binding names a let/const target declares: the single name of an IdentPat,
// or every IdentPat leaf (plus rest names) of a destructuring pattern. Mirrors collectPatNames's walk,
// so collectDecls's reserve count and compileBlock's slot allocation stay exactly in step.
func patLeafNames(pat ast.Pat) []string {
	switch p := pat.(type) {
	case *ast.IdentPat:
		return []string{p.Name}
	case *ast.ObjectPat:
		var names []string
		for _, prop := range p.Props {
			names = append(names, patLeafNames(prop.Value)...)
		}
		if p.Rest != "" {
			names = append(names, p.Rest)
		}
		return names
	case *ast.ArrayPat:
		var names []string
		for _, el := range p.Elems {
			if el.Pat != nil {
				names = append(names, patLeafNames(el.Pat)...)
			}
		}
		if p.Rest != "" {
			names = append(names, p.Rest)
		}
		if p.RestPat != nil {
			names = append(names, patLeafNames(p.RestPat)...)
		}
		return names
	}
	return nil
}
