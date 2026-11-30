package compiler

// Scalar Replacement of Aggregates (SRA) -- the multi-field generalization of the
// length-only-string-local elision in lenlocal.go. V8's escape analysis never heap-allocates a local
// object/array literal that provably cannot escape: its fields become plain frame slots, `.key` reads/
// writes become register moves, and no object is ever built. We reproduce that WITHOUT dataflow: a
// per-function AST pre-pass marks a local `p` bound by a single `var/let/const p = <literal>` when the
// AST shape alone proves every reference to `p` is a recognized STATIC field access, then the compiler
// stores each field's initializer into a dedicated frame slot at the declaration (no OpNewObject /
// OpDefineProp / OpNewArray) and rewrites each field access to a plain register move.
//
// SOUNDNESS — the marking must NEVER be a false positive: if `p` is marked but any reference observes
// the object AS A VALUE (a bare `p`, `return p`, `f(p)`, `q = p`, `p === x`, `typeof p`, `p[k]` dynamic,
// `delete p.x`, `{...p}`, `for (k in p)`, `Object.keys(p)`, `JSON.stringify(p)`, a fresh-key write
// `p.z = w`, a non-own read `p.toString`, or a nested closure capturing `p`), that reference would see a
// register/undefined instead of a real object — a miscompile. The mark is gated by a COUNTING INVARIANT
// that is safe by construction rather than by enumerating every unsafe form (the lenlocal recipe):
//
//   - A structural sweep of the function's own code (never descending into a nested function/class), over
//     the generated visitor (internal/ast/walk_generated.go; see capture.go), counts EVERY string field equal
//     to each name (every resolving identifier is stored as a plain string field, so counting strings
//     over-approximates "references to this name"). Call it strCount.
//   - A typed recognizer over the same node set counts, per name, (a) one `var/let/const p = <cleanLiteral>`
//     declaration and (b) each recognized STATIC access — a read `p.key` / `p[<intLit>]` (MemberExpr,
//     Obj == Ident{p}, non-computed OR computed-with-integer-index, non-optional) or a write `p.key = v`
//     / `p[<intLit>] = v` (MemberAssignExpr, same shape). Each such access increments strCount AND
//     accCount in lockstep (the Obj Ident is counted once and NOT recursed into).
//   - p is marked iff it has EXACTLY ONE clean-literal declaration AND strCount[p] == 1 + accCount[p] —
//     i.e. every string occurrence of p is the declaration target or a recognized access Obj. ANY other
//     occurrence (a bare use, an alias, a call arg, a return, a typeof, a second binding, a dynamic index,
//     a compound `p.x += v` / `p.x++`, a member WRITE-TARGET pointer) inflates strCount past 1+accCount and
//     suppresses the mark. Over-counting only ever suppresses; a recognized-access node is precisely a
//     node the compiler rewrites, never an unrewritten value read.
//
// Additional gates (mirroring lenlocal): the name must NOT be in the capture set (nestedCaptureNames —
// a captured local is reachable from a nested closure); the function must not be env-mode (direct eval)
// and must contain no `with` / bare `eval(...)`; and — because SRA (unlike lenlocal, which is var-only)
// admits block-scoped let/const that can SHADOW another same-named binding — the name must not also be a
// parameter, the function's self-name, `arguments`, or a nested function/class declaration name (those
// bindings are invisible to the body string-sweep, so they are checked explicitly). Finally every
// recognized access must reference a key/index that is BORN in the literal (object: key in the initial
// key set; array: integer index < length, or `.length` read) — a fresh-key or non-own access bails —
// and the single declaration must DOMINATE every access (all accesses are strictly-later siblings of the
// declaration in its own statement list) so no access observes the pre-initialization TDZ / hoisted
// undefined.

import (
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
)

// ZZSRABailHook reports, per candidate name, which gate rejected it (or "SCALAR-REPLACED" on
// success). Probe seam, nil in production.
var ZZSRABailHook func(name, gate string)

// sraObject is the frame-slot layout of one scalar-replaced local.
type sraObject struct {
	isArray   bool
	fieldSlot map[string]uint16 // object: key → slot (one per literal key)
	idxSlot   []uint16          // array: index → slot (len == literal length)
	lenSlot   uint16            // array: slot holding the constant length (valid iff hasLen)
	hasLen    bool
}

// sraAccess is one recognized static field access of a candidate name.
type sraAccess struct {
	write    bool
	computed bool   // p[<intLit>] rather than p.key
	key      string // when !computed
	idx      int    // when computed
}

// markSRALocals runs the scalar-replacement pre-pass over this function's body and populates
// fc.sraLocals, allocating one frame slot per field of each marked object/array (undefined-initialized
// in the entry prologue). Called from compileFunc AFTER capture boxing (so fc.capturedNames is final)
// and after markLenOnlyLocals, with fc.top == fc.tempBase. paramNames are the BoundNames of the formals.
func (fc *funcCompiler) markSRALocals(body []ast.Stmt, paramNames []string) {
	// Env-mode (direct eval) boxes every local and resolves names at runtime — nothing qualifies.
	if fc.envMode() {
		if ZZSRABailHook != nil {
			ZZSRABailHook("", "env-mode")
		}
		return
	}
	factories := fc.sraFactories()
	sc := newSRAScanner(nil)
	sc.factories = factories
	for _, s := range body {
		sc.node(s)
	}
	// A `with` (can rebind the name to a with-object property) or a direct `eval(...)` (can observe it
	// by name) disables the whole pass conservatively.
	if sc.sawWith || sc.sawEval {
		if ZZSRABailHook != nil {
			ZZSRABailHook("", "with-or-eval")
		}
		return
	}
	// Names bound elsewhere than by our literal declaration — invisible to the body string-sweep — would
	// let a same-named SHADOW access route to the wrong binding. Exclude them up front.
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
	// Write-only locals: their stores are dropped (compileSinkAssign) whether or not anything below is
	// scalar-replaced; when there are any, scan again so a dead use `sink = p;` does not disqualify p.
	// Only in function code: a script's completion value would observe the assignment's value.
	if fc.cptnReg < 0 {
		fc.sinkLocals = sraSinkSet(sc, func(name string) bool {
			_, local := fc.locals[name]
			return local && !blocked[name] && !fc.nameCaptured(name) && !fc.spliceBodyNames[name]
		})
	}
	if len(fc.sinkLocals) > 0 {
		sc = newSRAScanner(fc.sinkLocals)
		sc.factories = factories
		for _, s := range body {
			sc.node(s)
		}
		if ZZSRABailHook != nil {
			for _, n := range slices.Sorted(maps.Keys(fc.sinkLocals)) {
				ZZSRABailHook(n, "WRITE-ONLY")
			}
		}
	}

	if ZZSRABailHook != nil {
		for n := range sc.literal {
			ZZSRABailHook(n, fmt.Sprintf("candidate str=%d acc=%d decl=%d", sc.strCount[n], sc.accCount[n], sc.litDeclCnt[n]))
		}
		if len(sc.literal) == 0 {
			ZZSRABailHook("", "NO-CANDIDATES")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(sc.literal)) { // sorted: slots are allocated in this order
		init := sc.literal[name]
		if blocked[name] || name == "" {
			if ZZSRABailHook != nil {
				ZZSRABailHook(name, "blocked")
			}
			continue
		}
		// A name referenced inside a spliced closure body is accessed in ways this own-code scan never saw
		// (the body is inlined later) — it may be read as a value or via a fresh key there. Never fold it.
		if fc.spliceBodyNames[name] {
			if ZZSRABailHook != nil {
				ZZSRABailHook(name, "splice-body")
			}
			continue
		}
		if sc.litDeclCnt[name] != 1 {
			if ZZSRABailHook != nil {
				ZZSRABailHook(name, "multi-decl")
			}
			continue // more than one clean-literal declaration for the name
		}
		// The counting invariant: every string occurrence is the single declaration target or a
		// recognized access Obj. Any other reference inflates strCount and disqualifies the name.
		if sc.strCount[name] != 1+sc.accCount[name] {
			if ZZSRABailHook != nil {
				ZZSRABailHook(name, "string-count")
			}
			continue
		}
		// A captured name is reachable from a nested closure / arguments / an env-resolved eval — escape.
		if fc.nameCaptured(name) {
			if ZZSRABailHook != nil {
				ZZSRABailHook(name, "captured")
			}
			continue
		}
		// Every recognized access must reference a key/index born in the literal.
		layout, ok := fc.sraLayout(init, sc.accesses[name])
		if !ok {
			if ZZSRABailHook != nil {
				ZZSRABailHook(name, "layout")
			}
			continue
		}
		// The declaration must dominate every access (no access observes the pre-init TDZ / hoisted
		// undefined): all accesses are strictly-later siblings of the declaration in its own stmt list.
		if !sraDeclDominatesAccesses(body, name, sc.accCount[name], sc.sinks, sc.factoryCall) {
			if ZZSRABailHook != nil {
				ZZSRABailHook(name, "dominance")
			}
			continue
		}
		// Allocate the frame slots (undefined-initialized in the prologue) and record the layout.
		if ZZSRABailHook != nil {
			ZZSRABailHook(name, "SCALAR-REPLACED")
		}
		fc.sraBind(name, layout)
	}
	fc.markSRAForOfEntries(sc, blocked)
	fc.markSRANewArrays(body, sc, blocked)
}

// sraForOfEntry is a Map for-of head binding scalar-replaced on the loop's fast path: the entry
// [key, value] is never built there, its `e[0]` / `e[1]` reads load the two slots.
type sraForOfEntry struct {
	loop   *ast.ForOfStmt
	layout *sraObject
}

// markSRAForOfEntries marks a `for (var|let|const e of m)` head for scalar replacement of the Map entry
// the fast path would build (CreateArrayFromList([key, value]) per iteration, the allocation that makes
// a Map loop GC-bound). The layout is NOT active function-wide: the compiler installs it in sraLocals
// only while compiling the loop's Map FAST-path body, and the slow iterator-protocol path compiles the
// same body against a real `e` — there the value comes from a user-visible next(), where reading
// `v[0]` / `v[1]` eagerly would not be the same program.
//
// The gates are markSRALocals' counting invariant with the head as the declaration: e has exactly one
// such head and no other declaration, every other string occurrence is a recognized READ `e[0]` /
// `e[1]` (no write, no `.length`, no other key), all of those lie inside that loop's body (so the
// slots never stand in for `e` anywhere the fast path did not just fill them), e is not blocked,
// spliced or captured. Whether the loop takes the Map fast path at all is only known when it compiles
// (the Map hint follows compiled writes), so a head whose loop compiles otherwise just leaves its two
// slots unused.
func (fc *funcCompiler) markSRAForOfEntries(sc *sraScanner, blocked map[string]bool) {
	for _, name := range slices.Sorted(maps.Keys(sc.forOfHead)) {
		heads := sc.forOfHead[name]
		if len(heads) != 1 || sc.litDeclCnt[name] != 0 || blocked[name] || fc.spliceBodyNames[name] ||
			sc.accCount[name] == 0 || sc.strCount[name] != 1+sc.accCount[name] || fc.nameCaptured(name) {
			continue
		}
		ok := true
		for _, a := range sc.accesses[name] {
			if a.write || !a.computed || a.idx < 0 || a.idx > 1 {
				ok = false
				break
			}
		}
		loop := heads[0]
		if !ok || loop.Await {
			continue
		}
		in := &sraScanner{strCount: map[string]int{}, accCount: map[string]int{}, accesses: map[string][]sraAccess{},
			litDeclCnt: map[string]int{}, literal: map[string]ast.Expr{}, other: map[string]bool{}}
		in.node(loop.Body)
		if in.accCount[name] != sc.accCount[name] {
			continue // a read outside the loop body
		}
		layout := &sraObject{isArray: true, idxSlot: make([]uint16, 2)}
		fc.sraBind(name, layout)
		delete(fc.sraLocals, name) // installed only around the fast-path body
		if fc.sraForOfEntries == nil {
			fc.sraForOfEntries = map[string]*sraForOfEntry{}
		}
		fc.sraForOfEntries[name] = &sraForOfEntry{loop: loop, layout: layout}
		if ZZSRABailHook != nil {
			ZZSRABailHook(name, "SCALAR-REPLACED-FOROF-ENTRY")
		}
	}
}

// sraLayout validates the recorded accesses against the literal's initial key/index set and, on success,
// returns a slot-less layout describing which fields exist (slots are assigned by sraBind). It fails
// (ok == false) when any access references a key/index NOT born in the literal.
func (fc *funcCompiler) sraLayout(init ast.Expr, accesses []sraAccess) (*sraObject, bool) {
	return sraLayoutCheck(init, accesses)
}

// sraLayoutCheck is sraLayout's body, which reads nothing off the funcCompiler. It is free-standing
// so sraWouldFold — the IIFE-splice predicate, which has no funcCompiler — can ask the SAME question
// the real pass will ask. See the call there for why that matters.
func sraLayoutCheck(init ast.Expr, accesses []sraAccess) (*sraObject, bool) {
	switch lit := init.(type) {
	case *ast.ObjectLit:
		keys := map[string]bool{}
		for _, p := range lit.Props {
			keys[p.Key] = true // clean props only (guaranteed by cleanSRALiteral) — Key is the static name
		}
		for _, a := range accesses {
			if a.computed || !keys[a.key] {
				return nil, false // objects support only static own-key access (a computed index or fresh/non-own key bails)
			}
		}
		layout := &sraObject{fieldSlot: map[string]uint16{}}
		for k := range keys {
			layout.fieldSlot[k] = 0 // slot filled by sraBind
		}
		return layout, true
	case *ast.ArrayLit:
		n := len(lit.Elems)
		layout := &sraObject{isArray: true, idxSlot: make([]uint16, n)}
		for _, a := range accesses {
			if a.computed {
				if a.idx < 0 || a.idx >= n {
					return nil, false // an out-of-range constant index is a fresh (hole) slot
				}
				continue
			}
			if a.key == "length" && !a.write {
				layout.hasLen = true // a `.length` read
				continue
			}
			return nil, false // a named array property or a `.length` write bails
		}
		return layout, true
	}
	return nil, false
}

// sraBind assigns a fresh frame slot to every field of a validated layout (each undefined-initialized in
// the entry prologue so an intervening GC never scans an uninitialized register), then records it.
func (fc *funcCompiler) sraBind(name string, layout *sraObject) {
	if layout.isArray {
		for i := range layout.idxSlot {
			layout.idxSlot[i] = fc.sraAllocSlot()
		}
		if layout.hasLen {
			layout.lenSlot = fc.sraAllocSlot()
		}
	} else {
		// Sorted: a map's order is random, and it decides which field gets which slot -- the same source
		// compiled to different bytecode from run to run.
		for _, k := range slices.Sorted(maps.Keys(layout.fieldSlot)) {
			layout.fieldSlot[k] = fc.sraAllocSlot()
		}
	}
	if fc.sraLocals == nil {
		fc.sraLocals = map[string]*sraObject{}
	}
	fc.sraLocals[name] = layout
}

// sraAllocSlot reserves one persistent frame slot above the current register window (raising tempBase so
// per-statement temp resets never reclaim it) and emits its undefined initialization.
func (fc *funcCompiler) sraAllocSlot() uint16 {
	if int(fc.tempBase) >= maxOperand {
		fc.c.bail("too many locals (SRA)")
	}
	slot := fc.tempBase
	fc.tempBase++
	fc.top = fc.tempBase
	if fc.tempBase > fc.maxReg {
		fc.maxReg = fc.tempBase
	}
	fc.e.Emit(bytecode.OpLoadUndef, slot, 0, 0)
	return slot
}

// compileSRADecl compiles a scalar-replaced declaration `p = <literal>`: each field's initializer runs
// in source order (preserving evaluation order and side effects) into its field slot, and NOTHING is
// emitted for the object itself. A factory call `p = mk(args)` (factorysra.go) runs the spliced body
// with its returned literal's values going to the same slots.
func (fc *funcCompiler) compileSRADecl(name string, init ast.Expr) {
	sr := fc.sraLocals[name]
	if call, ok := init.(*ast.CallExpr); ok {
		fc.compileSRAFactoryDecl(sr, call)
		return
	}
	fc.compileSRAFields(sr, init)
}

// trySRADestructure folds `const {x, y} = {x: A, y: B}` — a destructuring declaration whose initializer
// is a clean object literal and whose pattern is simple (plain-identifier leaves, no computed keys, no
// defaults, no rest) with every pattern key born in the literal — into direct leaf bindings x := A,
// y := B, so the object is never built. It compiles EVERY literal value in source order (preserving
// evaluation order + side effects), binds each pattern leaf on the LAST occurrence of its key (duplicate
// keys: last wins, all values run), and drops the value of an unbound / superseded key. Named Evaluation
// uses the literal's PROPERTY KEY (matching the object-literal semantics), not the leaf name. Returns
// false (leaving the normal path) for any shape it does not handle. b is one VarDecl binding.
func (fc *funcCompiler) trySRADestructure(b *ast.Binding) bool {
	if len(fc.withScopes) != 0 {
		return false
	}
	pat, ok := b.Target.(*ast.ObjectPat)
	if !ok || pat.Rest != "" || pat.RestPat != nil {
		return false
	}
	lit, ok := b.Init.(*ast.ObjectLit)
	if !ok {
		return false
	}
	if _, clean := cleanSRALiteral(lit); !clean {
		return false
	}
	keys := map[string]bool{}
	for i := range lit.Props {
		keys[lit.Props[i].Key] = true
	}
	bind := map[string]string{} // literal property key → pattern leaf name
	for i := range pat.Props {
		pp := &pat.Props[i]
		if pp.Computed || pp.Default != nil {
			return false
		}
		ip, ok := pp.Value.(*ast.IdentPat)
		if !ok {
			return false // a nested pattern leaf is not folded
		}
		if !keys[pp.Key] {
			return false // a pattern key absent from the literal binds undefined — let the normal path handle it
		}
		bind[pp.Key] = ip.Name
	}
	lastIdx := map[string]int{}
	for i := range lit.Props {
		lastIdx[lit.Props[i].Key] = i
	}
	for i := range lit.Props {
		p := &lit.Props[i]
		mark := fc.top
		if leaf, bound := bind[p.Key]; bound && lastIdx[p.Key] == i {
			rv := fc.compileNamedExpr(p.Value, p.Key) // Named Evaluation uses the property key
			fc.storeLeaf(leaf, rv, true)              // declaration binding (matches bindPattern's leaf)
		} else {
			fc.compileExpr(p.Value) // an unbound / superseded key: still evaluate its side effects
		}
		fc.popTo(mark)
	}
	return true
}

// sraReadSlot resolves a `p.key` / `p[<intLit>]` / `p.length` READ of a marked local to its field slot.
// Every access that reaches here was validated by the pre-pass, so a miss is a compiler bug.
func (sr *sraObject) sraReadSlot(m *ast.MemberExpr, constIdent map[string]float64) (uint16, bool) {
	if m.Optional {
		return 0, false
	}
	if m.Computed {
		if idx, ok := intIndex(m.KeyExpr); ok && sr.isArray && idx < len(sr.idxSlot) {
			return sr.idxSlot[idx], true
		}
		// `a[i]` inside a constant-trip unroll: the counter denotes a literal for THIS copy, and the
		// scan admitted the array on exactly that basis (sraScanner.unrollRange). Resolving it here is
		// what makes the two halves agree — if this returned false the array would already be gone.
		if id, ok := m.KeyExpr.(*ast.Ident); ok && sr.isArray {
			if v, isConst := constIdent[id.Name]; isConst {
				if idx := int(v); float64(idx) == v && idx >= 0 && idx < len(sr.idxSlot) {
					return sr.idxSlot[idx], true
				}
			}
		}
		return 0, false
	}
	if sr.isArray {
		if m.Key == "length" && sr.hasLen {
			return sr.lenSlot, true
		}
		return 0, false
	}
	slot, ok := sr.fieldSlot[m.Key]
	return slot, ok
}

// sraWriteSlot resolves a `p.key = v` / `p[<intLit>] = v` WRITE of a marked local to its field slot.
func (sr *sraObject) sraWriteSlot(m *ast.MemberAssignExpr, constIdent map[string]float64) (uint16, bool) {
	if m.Computed {
		if idx, ok := intIndex(m.KeyExpr); ok && sr.isArray && idx < len(sr.idxSlot) {
			return sr.idxSlot[idx], true
		}
		// `a[i] = v` inside a constant-trip unroll, the mirror of sraReadSlot's arm: the counter
		// denotes a literal for THIS copy, and the scan admitted the array on exactly that basis
		// (sraScanner.unrollRangeWrite). If this returned false the array would already be gone.
		if id, ok := m.KeyExpr.(*ast.Ident); ok && sr.isArray {
			if v, isConst := constIdent[id.Name]; isConst {
				if idx := int(v); float64(idx) == v && idx >= 0 && idx < len(sr.idxSlot) {
					return sr.idxSlot[idx], true
				}
			}
		}
		return 0, false
	}
	if sr.isArray {
		return 0, false // a `.length` / named write is never marked
	}
	slot, ok := sr.fieldSlot[m.Key]
	return slot, ok
}

// sraScanner walks a single function's own statements/expressions (never crossing into a nested
// function/class body) accumulating the counts the marking invariant needs.
type sraScanner struct {
	strCount   map[string]int          // every string field == name, over own code (over-approx of references)
	accCount   map[string]int          // recognized static-access sites
	accesses   map[string][]sraAccess  // the recognized accesses (for key-set validation)
	litDeclCnt map[string]int          // `var/let/const name = <cleanLiteral>` declaration sites
	literal    map[string]ast.Expr     // name → the clean object/array literal (last wins; >1 disqualifies)
	arrDeclCnt map[string]int          // `var name = new X(n)` declaration sites (sranewarray.go)
	arrLen     map[string]int          // name → n of that declaration
	arrDecl    map[string]*ast.VarDecl // name → that declaration
	other      map[string]bool         // names bound by a nested function/class DECLARATION (extra bindings)
	sawWith    bool
	sawEval    bool
	// unrollIdx binds a constant-trip loop counter to its [lo,hi) range while the scan is INSIDE
	// that loop's body. `a[i]` there is not one access at an unknown index — it is hi-lo accesses at
	// known ones, which is what lets SRA scalarize an array a constant-trip loop walks. Bound during
	// the walk rather than collected up front, because a global name map would also admit an `a[i]`
	// OUTSIDE the loop, and that one has no constant to resolve to at compile time — the array would
	// be gone and the read would have nowhere to go. Empty unless enableConstTripUnroll.
	unrollIdx map[string][2]int
	// forOfHead records every `for (var|let|const name of …)` whose binding is a simple name — the
	// candidate declarations of a Map for-of entry (markSRAForOfEntries).
	forOfHead map[string][]*ast.ForOfStmt
	// varDecl counts `var name` declaration targets, plainAssign counts `name = v;` expression
	// statements (no compound read): the two shapes a write-only local may take (sraSinkSet).
	// declared records every simple declaration target of any kind (sraPureFillStmt's local reads).
	varDecl     map[string]int
	plainAssign map[string]int
	declared    map[string]bool
	// factories maps each spliced factory of this function to its returned literal (factorysra.go);
	// factoryCall records, per declared name, the factory call that declares it.
	factories   map[string]ast.Expr
	factoryCall map[string]*ast.CallExpr
	// sinks are the write-only locals of this body (sraSinkSet), set before the second scan: there an
	// assignment `sink = p;` is a DEAD use of p — the compiler drops the store, so it neither reads p
	// as a value nor lets it escape — and counts as one of p's recognized accesses.
	sinks map[string]bool
}

// enableSRASinks gates write-only-local elimination (sraSinkSet). Off, `keep = o;` is an ordinary
// store and an escape of o.
var enableSRASinks = true

// SetSRASinksForTest is the ablation knob for write-only-local elimination.
func SetSRASinksForTest(v bool) (restore func()) {
	old := enableSRASinks
	enableSRASinks = v
	return func() { enableSRASinks = old }
}

// sraSinkSet returns the WRITE-ONLY locals of a scanned body: names whose every string occurrence in
// the function's own code is a `var name` declaration target or the target of a plain assignment
// statement `name = v;` (an ExprStmt whose expression is the AssignExpr itself, so its value is
// discarded, and no compound read). Nothing ever reads such a variable, so a store to it is dead:
// the compiler evaluates v for its side effects and drops the write (compileSinkAssign), and the
// value assigned does not escape through it. That is what lets `var o = {...}; keep = o;` stay
// scalar-replaced, exactly as V8's escape analysis treats a store to a dead local.
//
// The counting invariant is markSRALocals': strCount over-approximates references (a property key,
// label or catch parameter with the same spelling inflates it and only suppresses), so equality with
// the recognized shapes proves there is no read, no typeof/delete, no closure use, no `for (name in
// …)` head and no let/const binding of the same name. The caller excludes what the string sweep
// cannot see: blocked names (parameters, the self name, `arguments`, nested declarations), captured
// names (a nested closure may read it), spliced bodies, and env-mode / with / eval bodies, and it
// requires the name to be a local slot of this function (a script-level var is a global property).
func sraSinkSet(sc *sraScanner, ok func(name string) bool) map[string]bool {
	if !enableSRASinks || sc.sawWith || sc.sawEval {
		return nil
	}
	var out map[string]bool
	for name, d := range sc.varDecl {
		a := sc.plainAssign[name]
		if name == "" || d < 1 || a < 1 || sc.strCount[name] != d+a || sc.other[name] || !ok(name) {
			continue
		}
		if out == nil {
			out = map[string]bool{}
		}
		out[name] = true
	}
	return out
}

// newSRAScanner returns an empty scanner; sinks (may be nil) are the write-only locals of the body.
func newSRAScanner(sinks map[string]bool) *sraScanner {
	return &sraScanner{
		strCount:    map[string]int{},
		accCount:    map[string]int{},
		accesses:    map[string][]sraAccess{},
		litDeclCnt:  map[string]int{},
		literal:     map[string]ast.Expr{},
		other:       map[string]bool{},
		arrDeclCnt:  map[string]int{},
		arrLen:      map[string]int{},
		arrDecl:     map[string]*ast.VarDecl{},
		varDecl:     map[string]int{},
		plainAssign: map[string]int{},
		declared:    map[string]bool{},
		factoryCall: map[string]*ast.CallExpr{},
		sinks:       sinks,
	}
}

// expr walks an expression, recognizing a static field read (`p.key` / `p[i]`) or write (`p.key = v`)
// and a direct `eval(...)` call before falling back to the generic generated-walker fallback (node).
func (sc *sraScanner) expr(e ast.Expr) {
	if e == nil {
		return
	}
	switch n := e.(type) {
	case *ast.AssignExpr:
		if sc.sinks[n.Name] {
			// `sink = v;`: the store is dropped (compileSinkAssign). A bare identifier value is a dead use
			// — one string occurrence AND one recognized access, so it does not disqualify v. Anything
			// else is still evaluated, so walk it as usual.
			sc.strCount[n.Name]++
			if id, ok := n.Value.(*ast.Ident); ok {
				sc.strCount[id.Name]++
				sc.accCount[id.Name]++
				return
			}
			sc.expr(n.Value)
			return
		}
	case *ast.MemberExpr:
		if id, ok := n.Obj.(*ast.Ident); ok {
			if lo, hi, ok := sc.unrollRange(n); ok {
				// `a[i]` inside a constant-trip loop: one access per trip, at each constant index.
				// The Obj is counted once per access for the same reason a literal-index read is.
				for k := lo; k < hi; k++ {
					sc.strCount[id.Name]++
					sc.accCount[id.Name]++
					sc.accesses[id.Name] = append(sc.accesses[id.Name], sraAccess{computed: true, idx: k})
				}
				return
			}
			if a, ok := recognizeRead(n); ok {
				// A recognized read: count the Obj Ident once (strCount) AND as an access (accCount),
				// then STOP — do not recurse into the Ident (double count) or the constant key.
				sc.strCount[id.Name]++
				sc.accCount[id.Name]++
				sc.accesses[id.Name] = append(sc.accesses[id.Name], a)
				return
			}
		}
	case *ast.MemberAssignExpr:
		if id, ok := n.Obj.(*ast.Ident); ok {
			if lo, hi, ok := sc.unrollRangeWrite(n); ok {
				// `a[i] = v` inside a constant-trip loop: one write per trip, at each constant index
				// -- the mirror of the read arm above (see unrollRangeWrite).
				for k := lo; k < hi; k++ {
					sc.strCount[id.Name]++
					sc.accCount[id.Name]++
					sc.accesses[id.Name] = append(sc.accesses[id.Name], sraAccess{write: true, computed: true, idx: k})
				}
				sc.expr(n.Value) // the RHS still counts (its names may be candidates)
				return
			}
			if a, ok := recognizeWrite(n); ok {
				sc.strCount[id.Name]++
				sc.accCount[id.Name]++
				sc.accesses[id.Name] = append(sc.accesses[id.Name], a)
				sc.expr(n.Value) // the RHS still counts (its names may be candidates)
				return
			}
		}
	case *ast.UnaryExpr:
		if n.Op == "delete" {
			// A `delete p.key` target is NOT a plain read — SRA cannot delete a scalar field. Route the
			// operand through node (the generic walker), which counts the DIRECT delete-target member's
			// base as a plain occurrence (inflating the invariant → never marked) while still recognizing
			// any deeper read (`delete p.a.b` reads p.a, then deletes .b on that value).
			sc.node(n.X)
			return
		}
	case *ast.CallExpr:
		if id, ok := n.Callee.(*ast.Ident); ok {
			if id.Name == "eval" {
				sc.sawEval = true
			}
			break // a plain-identifier callee: fall through to the generic walk (counts the args)
		}
		if m, ok := n.Callee.(*ast.MemberExpr); ok {
			// A method call `p.f(...)` / `p[k](...)` binds the base as `this` (the object escapes into the
			// method) — the callee member is NOT a foldable read. Count its base as a plain occurrence
			// (inflate), then walk the key and arguments. `new p.f()` is a NewExpr (not CallExpr), where the
			// receiver is a fresh object, so p.f there stays a foldable read.
			sc.receiverMemberBase(m)
			for _, a := range n.Args {
				sc.expr(a)
			}
			return
		}
	case *ast.TaggedTemplateExpr:
		if m, ok := n.Tag.(*ast.MemberExpr); ok {
			// A tagged template `p.f`…`` calls p.f with `this` = p — the base escapes, exactly like a
			// method call.
			sc.receiverMemberBase(m)
			for _, e := range n.Exprs {
				sc.expr(e)
			}
			return
		}
	}
	sc.node(e)
}

// receiverMemberBase counts the base of a method-call / tagged-template receiver member: a DIRECT
// `Ident.key(...)` base escapes as `this`, so it is counted as a plain occurrence (inflating the
// invariant → never marked); a deeper base (`p.a.b(...)`) still recognizes the inner `p.a` read (its
// value, a real object, is the receiver). The key of a computed receiver is walked normally.
func (sc *sraScanner) receiverMemberBase(m *ast.MemberExpr) {
	if _, isIdent := m.Obj.(*ast.Ident); isIdent {
		sc.node(m.Obj) // the base identifier is a `this` receiver — a plain occurrence, not an access
	} else {
		sc.expr(m.Obj) // a deeper base: recognize its inner read
	}
	if m.Computed {
		sc.expr(m.KeyExpr)
	}
}

// node dispatches an arbitrary AST node through the generic generated-walker fallback, stopping at
// nested function/class boundaries (recording a declaration's name as an extra binding) and handling
// declarations — and (see the INVESTIGATION note on VisitNode below) member write-targets — specially.
func (sc *sraScanner) node(n any) {
	if n == nil {
		return
	}
	switch t := n.(type) {
	case *ast.FuncDecl:
		sc.other[t.Name] = true // a function declaration binds its name in THIS scope — a shadow risk
		return
	case *ast.ClassDecl:
		sc.other[t.Name] = true // a class declaration likewise binds a lexical name
		return
	case *ast.FuncLit, *ast.ClassExpr:
		return // a function/class EXPRESSION's own name is self-scoped — no enclosing binding
	case *ast.ForStmt:
		// A loop the unroll will take: its counter denotes each constant in [lo,hi) inside the body,
		// so bind it for the body walk only. The head's own clauses are walked WITHOUT the binding —
		// `i < 8` there is the loop's test, not an array index.
		if name, lo, hi, ok := unrollTakes(t); ok {
			if sc.unrollIdx == nil {
				sc.unrollIdx = map[string][2]int{}
			}
			prev, had := sc.unrollIdx[name]
			sc.unrollIdx[name] = [2]int{int(lo), int(hi)}
			sc.node(t.Init)
			sc.node(t.Body)
			if had {
				sc.unrollIdx[name] = prev
			} else {
				delete(sc.unrollIdx, name)
			}
			return
		}
	case *ast.ForOfStmt:
		if t.Pat == nil && t.Name != "" && (t.Kind == "var" || t.Kind == "let" || t.Kind == "const") {
			if sc.forOfHead == nil {
				sc.forOfHead = map[string][]*ast.ForOfStmt{}
			}
			sc.forOfHead[t.Name] = append(sc.forOfHead[t.Name], t)
		}
		// fall through to the generic walk: the head name counts once (the invariant's "1")
	case *ast.ExprStmt:
		if a, ok := t.X.(*ast.AssignExpr); ok && a.CompoundRead == nil && sc.plainAssign != nil {
			sc.plainAssign[a.Name]++ // a candidate write of a write-only local; the walk below counts it too
		}
	case *ast.WithStmt:
		sc.sawWith = true
		// Still recurse (its name occurrences count) — sawWith already disables the whole pass.
	case *ast.UpdateExpr:
		// Op/Name are ordinary string fields (UpdateExpr.WalkChildren's v.VisitString calls) — counted
		// directly since this case bypasses WalkChildren entirely. Target/PrivTarget are WRITE targets
		// (`p.x++`), never a read — see the INVESTIGATION note on VisitNode, below, for why THOSE must
		// intercept here rather than let the generic WalkChildren/VisitNode dispatch handle them.
		sc.strCount[t.Op]++
		sc.strCount[t.Name]++
		if t.Target != nil {
			sc.node(t.Target)
		}
		if t.PrivTarget != nil {
			sc.node(t.PrivTarget)
		}
		return
	case *ast.MemberPat:
		// The member leaf of an assignment-destructuring element (`[p.x] = y`) is likewise a WRITE
		// target, never a read — same reasoning as UpdateExpr.Target, immediately above.
		if t.Member != nil {
			sc.node(t.Member)
		}
		return
	case *ast.VarDecl:
		for i := range t.Bindings {
			b := &t.Bindings[i]
			if ip, isIdent := b.Target.(*ast.IdentPat); isIdent {
				sc.strCount[ip.Name]++ // the declaration target occurrence (the "1" in the invariant)
				if sc.declared != nil {
					sc.declared[ip.Name] = true
					if t.Kind == "var" {
						sc.varDecl[ip.Name]++
					}
				}
				if b.Init == nil {
					continue
				}
				if n, ok := newArrayLenInit(b.Init); ok && sc.arrLen != nil {
					sc.arrDeclCnt[ip.Name]++
					sc.arrLen[ip.Name] = n
					sc.arrDecl[ip.Name] = t
					sc.expr(b.Init)
					continue
				}
				if call, lit, ok := sc.factoryInit(b.Init); ok {
					// `name = mk(args)` with mk a spliced factory: a declaration of the literal mk
					// returns. The call itself is walked as usual (the callee name and the arguments).
					sc.litDeclCnt[ip.Name]++
					sc.literal[ip.Name] = lit
					sc.factoryCall[ip.Name] = call
					sc.expr(b.Init)
					continue
				}
				if lit, ok := cleanSRALiteral(b.Init); ok {
					sc.litDeclCnt[ip.Name]++
					sc.literal[ip.Name] = b.Init
					// Walk only the literal's VALUE expressions (its keys are property names, not name
					// references); a self-reference in a value counts and disqualifies via the invariant.
					sc.literalValues(lit)
				} else {
					sc.expr(b.Init) // a non-literal initializer: a second such target inflates strCount → suppressed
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

// literalValues walks the value sub-expressions of a clean literal (skipping property keys / holes).
func (sc *sraScanner) literalValues(lit ast.Expr) {
	switch l := lit.(type) {
	case *ast.ObjectLit:
		for _, p := range l.Props {
			sc.expr(p.Value)
		}
	case *ast.ArrayLit:
		for _, el := range l.Elems {
			sc.expr(el)
		}
	}
}

// VisitNode implements ast.Visitor: an Expr-typed child dispatches through expr (so the read/write
// recognizers fire at every depth); anything else falls back to node.
//
// UpdateExpr.Target and MemberPat.Member are both concrete *ast.MemberExpr fields and WRITE targets
// (`p.x++`, `[p.x] = y`), but expr() recognizes *ast.MemberExpr as a read. The generated WalkChildren
// dispatches every child through VisitNode, which cannot tell which field a MemberExpr arrived through;
// taken for reads, `p` would satisfy the counting invariant despite being WRITTEN and SRA would replace a
// mutated field with a stale copy (ast.go's UpdateExpr doc says the same). So node, not VisitNode,
// intercepts *ast.UpdateExpr and *ast.MemberPat before the generic dispatch and routes Target/Member
// through node, never expr. ClassDecl.Class is never reached (node returns on *ast.ClassDecl, recording
// the name in `other`); AssignExpr.CompoundRead and UpdateExpr.PrivTarget match neither recognizer.
func (sc *sraScanner) VisitNode(child any) {
	if ex, ok := child.(ast.Expr); ok {
		sc.expr(ex)
		return
	}
	sc.node(child)
}

// VisitString implements ast.Visitor: every string field is a name occurrence, exactly as the pre-port
// reflect walker's `case reflect.String` counted every string field it reached.
func (sc *sraScanner) VisitString(s string) {
	sc.strCount[s]++
}

// recognizeRead reports whether m is a static field READ shape `Ident.key` (non-computed) or
// `Ident[<intLit>]` (computed integer index), non-optional. The caller has checked m.Obj is *ast.Ident.
func recognizeRead(m *ast.MemberExpr) (sraAccess, bool) {
	if m.Optional {
		return sraAccess{}, false
	}
	if m.Computed {
		if idx, ok := intIndex(m.KeyExpr); ok {
			return sraAccess{computed: true, idx: idx}, true
		}
		return sraAccess{}, false
	}
	return sraAccess{key: m.Key}, true
}

// recognizeWrite reports whether m is a static field WRITE shape `Ident.key = v` / `Ident[<intLit>] = v`.
// A DefineField (class-field) member assignment is excluded. The caller has checked m.Obj is *ast.Ident.
func recognizeWrite(m *ast.MemberAssignExpr) (sraAccess, bool) {
	if m.Define {
		return sraAccess{}, false
	}
	if m.Computed {
		if idx, ok := intIndex(m.KeyExpr); ok {
			return sraAccess{write: true, computed: true, idx: idx}, true
		}
		return sraAccess{}, false
	}
	return sraAccess{write: true, key: m.Key}, true
}

// unrollRange reports the [lo,hi) index range a computed member read spans when its key is a
// constant-trip loop counter currently in scope. Fail-closed everywhere else.
func (sc *sraScanner) unrollRange(m *ast.MemberExpr) (int, int, bool) {
	if len(sc.unrollIdx) == 0 || m.Optional || !m.Computed {
		return 0, 0, false
	}
	id, ok := m.KeyExpr.(*ast.Ident)
	if !ok {
		return 0, 0, false
	}
	r, ok := sc.unrollIdx[id.Name]
	if !ok {
		return 0, 0, false
	}
	return r[0], r[1], true
}

// unrollRangeWrite is unrollRange for a WRITE. `a[i] = v` inside a constant-trip loop is hi-lo writes at
// known indices, exactly as `a[i]` is hi-lo reads. The write arm must be recognized too: a constant-trip
// loop that FILLS a literal array (`var a=[0,0,0,0,0,0,0,0]; for (var j=0;j<8;j=j+1) a[j]=j+1;`) would
// otherwise miss the marking invariant by one occurrence and deny SRA for the whole array. Fail-closed
// everywhere else, and `Define` is refused for the same reason recognizeWrite refuses it.
func (sc *sraScanner) unrollRangeWrite(m *ast.MemberAssignExpr) (int, int, bool) {
	if len(sc.unrollIdx) == 0 || m.Define || !m.Computed {
		return 0, 0, false
	}
	id, ok := m.KeyExpr.(*ast.Ident)
	if !ok {
		return 0, 0, false
	}
	r, ok := sc.unrollIdx[id.Name]
	if !ok {
		return 0, 0, false
	}
	return r[0], r[1], true
}

// intIndex reports whether e is a non-negative integer NumberLit and returns its value.
func intIndex(e ast.Expr) (int, bool) {
	nl, ok := e.(*ast.NumberLit)
	if !ok {
		return 0, false
	}
	v := nl.Value
	if v < 0 || v != math.Trunc(v) || math.IsInf(v, 0) || v > float64(maxOperand) {
		return 0, false
	}
	return int(v), true
}

// cleanSRALiteral reports whether e is an object literal of PLAIN DATA properties only, or an array
// literal of plain elements (no holes / spread) — the only default arms compileSRADecl reproduces.
func cleanSRALiteral(e ast.Expr) (ast.Expr, bool) {
	switch lit := e.(type) {
	case *ast.ObjectLit:
		for i := range lit.Props {
			if !cleanDataProp(&lit.Props[i]) {
				return nil, false
			}
		}
		return lit, true
	case *ast.ArrayLit:
		for _, el := range lit.Elems {
			if el == nil { // an elision hole — not supported in v1
				return nil, false
			}
			if _, ok := el.(*ast.SpreadExpr); ok {
				return nil, false
			}
		}
		return lit, true
	}
	return nil, false
}

// cleanDataProp reports whether p is the default plain-data object-literal arm (compiler.go's `default`
// case): a non-computed, non-spread, non-__proto__ data property that is not an accessor and not a
// concise method (a method needs [[HomeObject]] / super wiring SRA does not reproduce).
func cleanDataProp(p *ast.Property) bool {
	if p.Computed || p.Spread || p.ProtoSetter || p.Kind != "" || p.Key == "__proto__" || p.Value == nil {
		return false
	}
	if fn, ok := p.Value.(*ast.FuncLit); ok && fn.IsMethod {
		return false
	}
	return true
}

// sraDeclDominatesAccesses reports whether the single `name = <literal>` declaration dominates every
// recognized access: all totalAcc accesses lie under a strictly-later sibling of the declaration within
// the declaration's own []Stmt slice (JS enters every statement list only at index 0, so reaching a
// later sibling implies the declaration already ran). Returns false if the declaration is not a direct
// element of any statement slice — a conservative rejection. Reuses lenlocal's collectStmtSlices.
func sraDeclDominatesAccesses(body []ast.Stmt, name string, totalAcc int, sinks map[string]bool, factoryCall map[string]*ast.CallExpr) bool {
	for _, L := range collectStmtSlices(body) {
		for k := range L {
			if !isSRADeclStmt(L[k], name, factoryCall[name]) {
				continue
			}
			later := 0
			for j := k + 1; j < len(L); j++ {
				later += countSRAAccessesSinks(L[j], name, sinks)
			}
			return later == totalAcc
		}
	}
	return false
}

// isSRADeclStmt reports whether s is a `var/let/const name = <cleanLiteral>` declaration, or the one
// whose initializer is factory, the factory call that declares name (nil when it has none).
// litDeclCnt==1 (checked by the caller) guarantees there is exactly one such statement in the body.
func isSRADeclStmt(s ast.Stmt, name string, factory *ast.CallExpr) bool {
	vd, ok := s.(*ast.VarDecl)
	if !ok {
		return false
	}
	for i := range vd.Bindings {
		b := &vd.Bindings[i]
		if ip, isIdent := b.Target.(*ast.IdentPat); isIdent && ip.Name == name && b.Init != nil {
			if factory != nil && b.Init == ast.Expr(factory) {
				return true
			}
			if _, clean := cleanSRALiteral(b.Init); clean {
				return true
			}
			if _, isArr := newArrayLenInit(b.Init); isArr {
				return true
			}
		}
	}
	return false
}

// unrollRangeWrite mirrors sraScanner.unrollRangeWrite for the independent counter.
func (c *sraAccessCounter) unrollRangeWrite(m *ast.MemberAssignExpr) (int, int, bool) {
	if len(c.unrollIdx) == 0 || m.Define || !m.Computed {
		return 0, 0, false
	}
	id, ok := m.KeyExpr.(*ast.Ident)
	if !ok {
		return 0, 0, false
	}
	r, ok := c.unrollIdx[id.Name]
	if !ok {
		return 0, 0, false
	}
	return r[0], r[1], true
}

// unrollRange mirrors sraScanner.unrollRange for the independent counter.
func (c *sraAccessCounter) unrollRange(m *ast.MemberExpr) (int, int, bool) {
	if len(c.unrollIdx) == 0 || m.Optional || !m.Computed {
		return 0, 0, false
	}
	id, ok := m.KeyExpr.(*ast.Ident)
	if !ok {
		return 0, 0, false
	}
	r, ok := c.unrollIdx[id.Name]
	if !ok {
		return 0, 0, false
	}
	return r[0], r[1], true
}

// countSRAAccesses counts recognized static-access sites of name in node's subtree (not crossing a
// nested function/class), mirroring the scanner exactly: a read MemberExpr / a write MemberAssignExpr
// REACHED VIA VisitNode (i.e. arrived through an ast.Expr-shaped field, per sraScanner.VisitNode's
// INVESTIGATION note) whose Obj is Ident{name}. A member reached through node directly — a write target
// (UpdateExpr.Target/PrivTarget, MemberPat.Member, intercepted in node below) — is never counted,
// matching the scanner.
func countSRAAccesses(n any, name string) int {
	return countSRAAccessesSinks(n, name, nil)
}

// countSRAAccessesSinks is countSRAAccesses that also counts a dead use `sink = name;` (sraSinkSet),
// mirroring the scanner's sink arm.
func countSRAAccessesSinks(n any, name string, sinks map[string]bool) int {
	c := &sraAccessCounter{name: name, sinks: sinks}
	c.node(n)
	return c.total
}

// sraAccessCounter implements ast.Visitor for countSRAAccesses: `total` accumulates the recognized
// static-access count over one call to node/countSRAAccesses.
type sraAccessCounter struct {
	name  string
	total int
	// unrollIdx mirrors sraScanner's, and MUST: sraDeclDominatesAccesses compares this counter's
	// total against the scanner's, so a shape one of them counts as 1 and the other as hi-lo makes
	// the two disagree and admission silently fail.
	unrollIdx map[string][2]int
	sinks     map[string]bool // the scanner's write-only locals (its sink arm), mirrored
}

// node dispatches an arbitrary AST node through the generic generated-walker fallback, stopping at
// nested function/class boundaries and intercepting the same write-target shapes sraScanner.node does
// (UpdateExpr.Target/PrivTarget, MemberPat.Member) so they are never offered to VisitNode's recognizer.
func (c *sraAccessCounter) node(n any) {
	if n == nil {
		return
	}
	switch t := n.(type) {
	case *ast.ForStmt:
		// Same lexical binding as sraScanner.node, for the same reason: the counts must agree.
		if enableConstTripUnroll {
			if name, lo, hi, ok := unrollHead(t); ok {
				scan := &unrollScan{name: name}
				scan.VisitNode(t.Body)
				if !scan.bad {
					if c.unrollIdx == nil {
						c.unrollIdx = map[string][2]int{}
					}
					prev, had := c.unrollIdx[name]
					c.unrollIdx[name] = [2]int{int(lo), int(hi)}
					c.node(t.Init)
					c.node(t.Body)
					if had {
						c.unrollIdx[name] = prev
					} else {
						delete(c.unrollIdx, name)
					}
					return
				}
			}
		}
	case *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		return
	case *ast.UpdateExpr:
		if t.Target != nil {
			c.node(t.Target)
		}
		if t.PrivTarget != nil {
			c.node(t.PrivTarget)
		}
		return
	case *ast.MemberPat:
		if t.Member != nil {
			c.node(t.Member)
		}
		return
	}
	w, ok := n.(walkable)
	if !ok {
		// Every type WalkChildren is ever called on implements walkable — see capture.go's identical note.
		return
	}
	w.WalkChildren(c)
}

// VisitNode implements ast.Visitor: a child that is itself a recognized read/write counts (a read stops
// there — "do not recurse into the Obj Ident", matching the scanner; a write also walks its RHS value
// via node, NOT VisitNode — see the comment below for why that specific choice reproduces the pre-port
// reflect walker's under-count quirk exactly rather than "fixing" it, the same discipline
// countSpliceCalls's doc comment in splicelocal.go documents for an analogous quirk there). Anything
// else falls back to node.
func (c *sraAccessCounter) VisitNode(child any) {
	if a, ok := child.(*ast.AssignExpr); ok && c.sinks[a.Name] {
		if id, ok := a.Value.(*ast.Ident); ok {
			if id.Name == c.name {
				c.total++ // a dead use through a write-only local (the scanner's sink arm)
			}
			return
		}
		c.VisitNode(a.Value)
		return
	}
	if m, ok := child.(*ast.MemberExpr); ok {
		if id, ok := m.Obj.(*ast.Ident); ok && id.Name == c.name {
			if lo, hi, ok := c.unrollRange(m); ok {
				c.total += hi - lo
				return
			}
			if _, ok := recognizeRead(m); ok {
				c.total++ // a recognized read; do not recurse into the Obj Ident
				return
			}
		}
		c.node(child)
		return
	}
	if ma, ok := child.(*ast.MemberAssignExpr); ok {
		if id, ok := ma.Obj.(*ast.Ident); ok && id.Name == c.name {
			// Mirrors sraScanner's write arm (this counter MUST agree with it, see the struct doc).
			if lo, hi, ok := c.unrollRangeWrite(ma); ok {
				c.total += hi - lo
				c.node(ma.Value)
				return
			}
			if _, ok := recognizeWrite(ma); ok {
				c.total++
				// PRESERVED PRE-EXISTING QUIRK (mirrors countSpliceCalls's documented one in
				// splicelocal.go): the pre-port reflect walker's write-match arm recursed into ma.Value
				// via the top-level WRAPPER (`countSRAAccesses(ma.Value, name)`), not the Val function
				// directly — and reflect.ValueOf on a bare `any` argument always yields the concrete
				// dynamic type's Kind, never Interface, so that recursion lands in the generic Struct
				// case, not the Interface case that does the "is this itself a match" check. Net effect:
				// a write whose RHS is itself a recognized read of the SAME name (e.g. `p.x = p.y`) only
				// counts the outer write, not `p.y`'s own read — the read's children are still walked
				// correctly, only its own identity-as-a-match is missed. This under-counts
				// sraDeclDominatesAccesses's `later` sum, which only ever makes that dominance check
				// FAIL where it should have passed — conservative, never unsound. c.node (not
				// c.VisitNode) reproduces the exact same asymmetry: it does not re-check whether
				// ma.Value is itself a match, only walks its children.
				c.node(ma.Value)
				return
			}
		}
		c.node(child)
		return
	}
	c.node(child)
}

func (c *sraAccessCounter) VisitString(string) {}

// sraWouldFold reports whether body declares a local that scalar replacement would fold — the
// counting invariant of markSRALocals, run over a body that is not (yet) this function's own code.
//
// Why it exists: a top-level IIFE is SPLICED (splicelocal.go), which takes its body off compileFunc
// entirely, and markSRALocals is only wired into compileFunc. So `(function(){ var o={x:1}; ... s+=o.x;
// ... })()` would never get scalar replacement while the SAME code in a named function does, and the
// property read that SRA makes free would stay a real load.
//
// This predicate cannot miscompile: its only use is to DECLINE a splice, and declining is always
// semantically safe -- the IIFE then compiles as an ordinary function, where markSRALocals re-checks
// every gate (capture, env-mode, dominance, layout). An approximate answer costs at worst a lost splice.
// enableSRASpliceRefusal gates the refusal; a knob so the A/B can run both arms in ONE process.
var enableSRASpliceRefusal = true

// SetSRASpliceRefusalForTest toggles it.
func SetSRASpliceRefusalForTest(v bool) (restore func()) {
	old := enableSRASpliceRefusal
	enableSRASpliceRefusal = v
	return func() { enableSRASpliceRefusal = old }
}

func sraWouldFold(body []ast.Stmt) bool {
	if !enableSRASpliceRefusal {
		return false
	}
	return sraWouldFoldBody(body)
}

// sraWouldFoldBody is sraWouldFold without its knob: literalSpliceRefused asks it for every splice.
func sraWouldFoldBody(body []ast.Stmt) bool {
	factories := syntacticFactories(body)
	sc := newSRAScanner(nil)
	sc.factories = factories
	for _, s := range body {
		sc.node(s)
	}
	if sc.sawWith || sc.sawEval {
		return false
	}
	// The write-only locals the pass would find, with the gates visible here (a declared, unshadowed
	// name); the pass re-checks capture and locality. An over-approximation only declines a splice.
	if sinks := sraSinkSet(sc, func(name string) bool { return name != "arguments" }); len(sinks) > 0 {
		sc = newSRAScanner(sinks)
		sc.factories = factories
		for _, s := range body {
			sc.node(s)
		}
	}
	for name := range sc.literal {
		if name == "" || sc.other[name] {
			continue
		}
		if sc.litDeclCnt[name] != 1 || sc.strCount[name] != 1+sc.accCount[name] {
			continue
		}
		if sc.accCount[name] == 0 {
			continue // nothing to fold: the literal is declared and never statically accessed
		}
		if !sraDeclDominatesAccesses(body, name, sc.accCount[name], sc.sinks, sc.factoryCall) {
			continue
		}
		// Layout gate: declining a splice is safe but not free. `var a=[]; for (var j=0;j<8;j=j+1){ a[j]=j+1; }`
		// balances the counting invariant, yet markSRALocals bails at `layout` (cleanSRALiteral admits an empty
		// ArrayLit, whose index set is empty, so every write is out of range), so declining there would lose the
		// splice and still get no SRA. Ask the layout question here too, so the prediction matches the pass.
		if _, ok := sraLayoutCheck(sc.literal[name], sc.accesses[name]); !ok {
			continue
		}
		return true
	}
	return sraNewArrayWouldFold(body, sc)
}

// enableMapEntryDestructure gates bindMapEntryPattern (the ablation knob: off, a destructuring Map
// for-of head builds its [key, value] array and destructures it as before).
var enableMapEntryDestructure = true

// SetMapEntryDestructureForTest is the ablation knob for bindMapEntryPattern.
func SetMapEntryDestructureForTest(v bool) (restore func()) {
	old := enableMapEntryDestructure
	enableMapEntryDestructure = v
	return func() { enableMapEntryDestructure = old }
}

// bindMapEntryPattern binds a `[k, v, …]` head (arrayPatFastOK, at least two elements) of a Map for-of
// fast path from the MAPENTRYKV pair in kv, kv+1 without building the entry array. Destructuring a
// fresh [key, value] runs the array iteration protocol, so the guard that licenses bindArrayPatFast
// (OpForOfFastGuard: pristine Array protocol, no reachable iterator `return`) is asked of dummy, an
// empty array made at loop entry: for a fresh array it gives the same answer. Then element 0 is the
// key, 1 the value, and any further element undefined with the iterator done. With exactly two
// elements the iterator is left undone and IteratorClose is owed, but nothing runs between the guard
// and here, so its `return` lookup finds nothing — the close is a no-op and is not emitted. If the guard
// fails, the array is built and destructured by the ordinary path.
func (fc *funcCompiler) bindMapEntryPattern(p *ast.ArrayPat, kv, dummy uint16, kind string) {
	mark := fc.top
	g := fc.pushTemp()
	fc.e.Emit(bytecode.OpForOfFastGuard, g, dummy, 0)
	jSlow := fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0)
	fc.popTo(mark)
	for i, el := range p.Elems {
		if el.Pat == nil {
			continue
		}
		src := kv + uint16(min(i, 1))
		if i > 1 {
			src = fc.pushTemp()
			fc.e.Emit(bytecode.OpLoadUndef, src, 0, 0)
		}
		fc.bindPatternForOfHead(el.Pat, src, kind)
		fc.popTo(mark)
	}
	jOver := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	fc.e.PatchTarget(jSlow, fc.here())
	fc.e.Emit(bytecode.OpNewArray, kv, kv, 2)
	fc.bindPatternForOfHead(p, kv, kind)
	fc.popTo(mark)
	fc.e.PatchTarget(jOver, fc.here())
}
