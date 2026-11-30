package compiler

// Length-only string-local elision (the .length-elision family, extending the (`…`).length /
// (a+b).length / String(x).length folds to a NAMED single-use local). V8's escape analysis elides the
// string in `var s = String(i); n += s.length` — s never escapes, so the string it would hold is never
// built; only its length is observed. We reproduce that WITHOUT dataflow: a per-function AST pre-pass
// marks a local `s` as "length-only" when the AST shape alone proves s can only ever be read as
// `s.length`, then the compiler stores the LENGTH into s at the declaration (compileLengthOf — reusing
// the existing helpers, so the producer's side effects still run in source order and no string is
// built) and rewrites each `s.length` read to a plain load of s.
//
// SOUNDNESS — the marking must NEVER be a false positive: if s is marked but any reference reads s as a
// value (a stray `s`, `typeof s`, `s + ""`, `s[0]`, `s = …`, passing s to a call, aliasing `var t = s`),
// that reference would observe the length NUMBER instead of the string — a miscompile. The mark is
// therefore gated by a COUNTING INVARIANT that is safe by construction rather than by enumerating every
// unsafe form:
//
//   - A structural sweep of the function's own code (never descending into a nested function/class: an
//     uncaptured local is unreachable from nested subtrees), over the generated visitor
//     (internal/ast/walk_generated.go; see capture.go), counts every string field equal to each name
//     (every resolving identifier is stored as a plain string field, so this over-approximates
//     "references to this name"). Call it strCount.
//   - A typed recognizer over the same own-code node set counts, per name, (a) simple foldable
//     `var name = P` declaration sites and (b) `name.length` read sites (a MemberExpr whose Obj is
//     Ident{name}, Key=="length", non-computed, non-optional).
//   - name is marked iff it has EXACTLY ONE foldable `var name = P` decl AND
//     strCount[name] == 1 + lengthReads[name] — i.e. every string occurrence of name is accounted for
//     as the single declaration target or a `.length` read. ANY other occurrence (a second decl, a
//     shadow, a plain use, an assignment, an index, a typeof, a call argument, an alias) inflates
//     strCount past 1+lengthReads and the name is NOT marked. Over-counting only ever suppresses a
//     fold; it can never permit an unsafe one, because a `.length`-read node (the only thing counted as
//     a length read) is precisely a node the compiler rewrites — never an unrewritten value read.
//
// Additional gates: the local must be an UNBOXED slot (!fc.captured — a captured local is reachable
// from a nested closure / arguments / an env-resolved eval, so an escape is possible); env-mode
// (direct eval anywhere in scope) forces box-all so every local is captured and nothing is marked; and
// as a belt-and-suspenders explicit guard, any `with` statement or bare `eval(...)` call in the
// function's own code disables the fold entirely (a `with` can rebind the name to a with-object
// property; a direct eval can observe it by name).

import (
	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
)

// markLenOnlyLocals runs the length-only-string-local pre-pass over this function's body and populates
// fc.lenOnlyLocals. Called from compileFunc AFTER capture boxing (so fc.captured is final) and after
// fc.locals is populated (name→slot). body is the function's statement list.
func (fc *funcCompiler) markLenOnlyLocals(body []ast.Stmt) {
	// Env-mode (direct eval / with owner) boxes every local, so no local is ever !captured and nothing
	// would qualify — skip the scan entirely.
	if fc.envMode() {
		return
	}

	sc := &lenLocalScanner{
		strCount:    map[string]int{},
		lengthReads: map[string]int{},
		declInit:    map[string]ast.Expr{},
		declCount:   map[string]int{},
	}
	for _, s := range body {
		sc.node(s)
	}
	// A `with` or a direct `eval(...)` in the function's own code lets arbitrary code observe/rebind s
	// by name — disable the whole fold conservatively.
	if sc.sawWith || sc.sawEval {
		return
	}

	for name, init := range sc.declInit {
		if sc.declCount[name] != 1 {
			continue // more than one foldable var-decl site for the name → not a single static binding
		}
		// A name read inside a spliced closure body is accessed as a full value (not just `.length`) in code
		// this own-code scan never saw (the body is inlined later) — never fold it to its length.
		if fc.spliceBodyNames[name] {
			continue
		}
		// The counting invariant: every string occurrence of name is the single decl target or a
		// `.length` read. Any other reference inflates strCount and disqualifies the name.
		if sc.strCount[name] != 1+sc.lengthReads[name] {
			continue
		}
		// The name must resolve to an UNBOXED function-scope local slot of THIS function.
		slot, ok := fc.locals[name]
		if !ok || fc.captured[slot] || fc.byValue[name] {
			continue
		}
		// The initializer must be a foldable string producer whose length we can compute.
		if !fc.foldableLengthProducer(init) {
			continue
		}
		// DOMINANCE: the single `var name = P` declaration must run before every `name.length` read on
		// every path (else a read could observe the hoisted `undefined` / a same-named param instead of
		// P — folded that yields the raw value, unfolded a string; a divergence). Every []Stmt slice in
		// the AST is only ever ENTERED at index 0 (function/block/loop-body/switch-case/try entry), so
		// reaching sibling j>k implies the decl at index k already ran: a read is dominated iff it lies
		// under a strictly-later sibling of the decl in the decl's own statement slice. Requiring ALL
		// reads to sit there (laterReads == total) also rejects a read inside P itself (a pre-init read).
		if !declDominatesReads(body, name, sc.lengthReads[name]) {
			continue
		}
		if fc.lenOnlyLocals == nil {
			fc.lenOnlyLocals = map[string]bool{}
		}
		fc.lenOnlyLocals[name] = true
	}
}

// foldableLengthProducer reports whether P is a string producer whose length compileLengthOf can compute
// without materializing the string: a template literal, a `String(x)` call on the free-global String
// (the same guard compileStrCallLength uses), a `+` BinaryExpr, or a string literal.
func (fc *funcCompiler) foldableLengthProducer(p ast.Expr) bool {
	switch e := p.(type) {
	case *ast.UnaryExpr:
		return e.Op == ast.TemplateConcatOp
	case *ast.BinaryExpr:
		return e.Op == "+"
	case *ast.StringLit:
		return true
	case *ast.CallExpr:
		// String ( value ) step 1: with no argument the result is the EMPTY String, not
		// ToString(undefined) — so a zero-arg `String()` is not this fold's shape at all.
		if e.Optional || len(e.Args) != 1 {
			return false
		}
		id, ok := e.Callee.(*ast.Ident)
		if !ok || id.Name != "String" {
			return false
		}
		if fc.envRole == bytecode.EnvResolved || fc.resolveVar("String").kind != varGlobal {
			return false // shadowed / env-resolved String — not the free-global intrinsic binding
		}
		if _, spread := e.Args[0].(*ast.SpreadExpr); spread {
			return false // a spread arg falls off the String(x).length fast path
		}
		return true
	}
	return false
}

// compileLengthOf compiles the LENGTH of a foldable string producer P into a fresh temp (top==r+1),
// running P's sub-expression side effects in source order but NEVER building the string — dispatching to
// the existing .length-elision helpers. The caller guarantees P is a shape foldableLengthProducer
// accepted (matching the mark).
func (fc *funcCompiler) compileLengthOf(p ast.Expr) uint16 {
	switch e := p.(type) {
	case *ast.UnaryExpr: // template literal `…${x}…`
		return fc.compileTemplateLength(e.X)
	case *ast.BinaryExpr: // a + b
		return fc.compileAddStrLength(e)
	case *ast.StringLit: // a string literal — its length is a compile-time constant (no side effects)
		r := fc.pushTemp()
		fc.emitLoadNumber(r, float64(len(e.Value)))
		return r
	case *ast.CallExpr: // String(x) — one non-spread argument (foldableLengthProducer rejects the rest)
		return fc.compileStrCallLength(e.Args[0])
	}
	// Unreachable: the caller only calls this for a marked binding whose init passed
	// foldableLengthProducer. Fail loudly rather than silently miscompile.
	fc.c.bail("compileLengthOf: non-foldable producer")
	return 0
}

// lenLocalScanner walks a single function's own statements/expressions (never crossing into a nested
// function/class body) accumulating the counts the marking invariant needs.
type lenLocalScanner struct {
	strCount    map[string]int      // every string field == name, over own code (the over-approx of references)
	lengthReads map[string]int      // `name.length` read sites
	declInit    map[string]ast.Expr // name → the initializer of a simple `var name = P` binding (last wins)
	declCount   map[string]int      // number of simple `var name = P` binding sites
	sawWith     bool                // a `with` statement in own code
	sawEval     bool                // a bare `eval(...)` call in own code
}

// expr walks an expression, recognizing the two special shapes (a `name.length` read and a direct
// `eval(...)` call) before falling back to the generic walker.
func (sc *lenLocalScanner) expr(e ast.Expr) {
	if e == nil {
		return
	}
	switch n := e.(type) {
	case *ast.MemberExpr:
		if !n.Computed && !n.Optional && n.Key == "length" {
			if id, ok := n.Obj.(*ast.Ident); ok {
				// A `name.length` read: count it as a length read AND as one string occurrence of name
				// (the Obj Ident). Do NOT recurse into the Ident again (that would double-count it); the
				// Key string "length" is irrelevant to any candidate. This keeps strCount and lengthReads
				// in lockstep for the read site.
				sc.strCount[id.Name]++
				sc.lengthReads[id.Name]++
				return
			}
		}
	case *ast.CallExpr:
		if id, ok := n.Callee.(*ast.Ident); ok && id.Name == "eval" {
			sc.sawEval = true
		}
	}
	sc.node(e)
}

// node dispatches an arbitrary AST node through the generic generated-walker fallback, stopping at
// nested function/class boundaries and at the `with` boundary — and (see the INVESTIGATION note on
// VisitNode, below) intercepting a member write-target before the generic dispatch can reach it.
func (sc *lenLocalScanner) node(n any) {
	if n == nil {
		return
	}
	switch t := n.(type) {
	case *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		// A nested function/class body is a scope boundary: an uncaptured local of this function is
		// unreachable from it (and any name it DOES reference into this scope was swept into
		// capturedNames → the slot is boxed → excluded by the !captured gate). Do not descend.
		return
	case *ast.WithStmt:
		sc.sawWith = true
		// Still recurse into the Obj (evaluated in this scope) and Body so their name occurrences count
		// toward strCount — though sawWith already disables the whole fold.
	case *ast.UpdateExpr:
		// Op/Name are ordinary string fields (UpdateExpr.WalkChildren's v.VisitString calls) — counted
		// directly since this case bypasses WalkChildren entirely. Target/PrivTarget are WRITE targets
		// (`s.length++`) — never a read; see the INVESTIGATION note on VisitNode, below, for why THOSE
		// must intercept here rather than let the generic WalkChildren/VisitNode dispatch reach them.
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
		// The member leaf of an assignment-destructuring element (`[s.length] = …`) is likewise a
		// WRITE target, never a read — same reasoning as UpdateExpr.Target, immediately above.
		if t.Member != nil {
			sc.node(t.Member)
		}
		return
	case *ast.VarDecl:
		// A `var` declaration at ANY depth: record each simple `var name = P` as a candidate decl. A hoisted
		// var is a single static binding site re-executed per iteration, so a loop-body `var s = P` still
		// qualifies. let/const are not folded (TDZ).
		if t.Kind == "var" {
			for i := range t.Bindings {
				b := &t.Bindings[i]
				if ip, isIdent := b.Target.(*ast.IdentPat); isIdent && b.Init != nil {
					sc.declCount[ip.Name]++
					sc.declInit[ip.Name] = b.Init
					sc.strCount[ip.Name]++ // the IdentPat.Name declaration target (the "1" in the invariant)
					sc.expr(b.Init)        // the initializer's own names count (e.g. a self-reference in P)
					continue
				}
				sc.node(b.Target) // destructuring / no-init binding — walk generically so its names count
				sc.expr(b.Init)
			}
			return
		}
	}
	w, ok := n.(walkable)
	if !ok {
		// Every type WalkChildren is ever called on implements walkable — see capture.go's identical note.
		return
	}
	w.WalkChildren(sc)
}

// VisitNode implements ast.Visitor: an Expr-typed child dispatches through expr (so the `name.length` /
// `eval(...)` recognizers fire at every depth); anything else falls back to node.
//
// UpdateExpr.Target and MemberPat.Member are concrete *ast.MemberExpr fields and WRITE targets
// (`s.length++`, `[s.length] = …`). The generated WalkChildren dispatches every child through VisitNode,
// which cannot tell which field a MemberExpr arrived through and would take them for `name.length`
// reads, so the fold would store a stale length (ast.go's UpdateExpr doc says the same). node, not
// VisitNode, therefore intercepts *ast.UpdateExpr and *ast.MemberPat before the generic dispatch and
// routes Target/Member through node, never expr. ClassDecl.Class is never reached (node returns on
// *ast.ClassDecl); AssignExpr.CompoundRead and UpdateExpr.PrivTarget match no recognizer.
func (sc *lenLocalScanner) VisitNode(child any) {
	if ex, ok := child.(ast.Expr); ok {
		sc.expr(ex)
		return
	}
	sc.node(child)
}

// VisitString implements ast.Visitor: every string field is a name occurrence.
func (sc *lenLocalScanner) VisitString(s string) {
	sc.strCount[s]++
}

// declDominatesReads reports whether the single `var name = P` declaration dominates every
// `name.length` read: all totalReads reads must lie under a strictly-later sibling of the declaration
// within the declaration's own []Stmt slice (see the caller for the soundness argument). Returns false
// if the declaration is not a direct element of any []Stmt slice (e.g. a lone conditional-body decl) —
// a conservative rejection.
func declDominatesReads(body []ast.Stmt, name string, totalReads int) bool {
	for _, L := range collectStmtSlices(body) {
		for k := range L {
			if !isSimpleVarDecl(L[k], name) {
				continue
			}
			later := 0
			for j := k + 1; j < len(L); j++ {
				later += countLengthReads(L[j], name)
			}
			return later == totalReads
		}
	}
	return false
}

// isSimpleVarDecl reports whether s is a `var name = P` declaration with a simple Ident target and an
// initializer. declCount==1 (checked by the caller) guarantees there is exactly one such statement in
// the whole body, so the first match is THE declaration.
func isSimpleVarDecl(s ast.Stmt, name string) bool {
	vd, ok := s.(*ast.VarDecl)
	if !ok || vd.Kind != "var" {
		return false
	}
	for i := range vd.Bindings {
		b := &vd.Bindings[i]
		if ip, isIdent := b.Target.(*ast.IdentPat); isIdent && ip.Name == name && b.Init != nil {
			return true
		}
	}
	return false
}

// collectStmtSlices returns every []ast.Stmt slice reachable in body without crossing a nested
// function/class boundary — the sequential statement lists (function/block/loop-body/switch-case/try
// bodies) that JS only ever enters at index 0.
//
// Unlike the other passes on the generated visitor, this one cannot use VisitNode/VisitString alone:
// WalkChildren hands over each []Stmt slice's elements one at a time, never the slice header.
// stmtSliceCollector.node therefore recognizes by type every node kind owning a reachable []ast.Stmt
// (BlockStmt.Body, each SwitchStmt case's Body, TryStmt's Body/CatchBody/Finally), appends those fields
// directly, and still calls WalkChildren to recurse. The other []ast.Stmt fields (FuncDecl.Body,
// FuncLit.Body, ClassMethod.Body, ClassField.Block, Program.Body) sit behind the boundary this walk stops
// at, or above where it is invoked.
func collectStmtSlices(body []ast.Stmt) [][]ast.Stmt {
	c := &stmtSliceCollector{out: [][]ast.Stmt{body}}
	for _, s := range body {
		c.node(s)
	}
	return c.out
}

// stmtSliceCollector implements ast.Visitor for collectStmtSlices: see that function's doc comment for
// why it recognizes []ast.Stmt-bearing node types by TYPE rather than discovering them structurally.
type stmtSliceCollector struct {
	out [][]ast.Stmt
}

func (c *stmtSliceCollector) node(n any) {
	if n == nil {
		return
	}
	switch t := n.(type) {
	case *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		return // nested scope — not this function's statement lists
	case *ast.BlockStmt:
		c.out = append(c.out, t.Body)
	case *ast.SwitchStmt:
		for i := range t.Cases {
			c.out = append(c.out, t.Cases[i].Body)
		}
	case *ast.TryStmt:
		c.out = append(c.out, t.Body)
		c.out = append(c.out, t.CatchBody)
		c.out = append(c.out, t.Finally)
	}
	w, ok := n.(walkable)
	if !ok {
		// Every type WalkChildren is ever called on implements walkable — see capture.go's identical note.
		return
	}
	w.WalkChildren(c)
}

func (c *stmtSliceCollector) VisitNode(child any) { c.node(child) }
func (c *stmtSliceCollector) VisitString(string)  {}

// countLengthReads counts read-position `name.length` accesses in node's subtree (not crossing a nested
// function/class). A read is a MemberExpr reached via VisitNode (i.e. arrived through an ast.Expr-shaped
// field — see lenLocalScanner.VisitNode's INVESTIGATION note) whose Obj is Ident{name}, Key=="length",
// non-computed, non-optional. A member reached through node directly — a WRITE target
// (UpdateExpr.Target/PrivTarget, MemberPat.Member, intercepted in node below) — is NOT counted, matching
// the scanner, so a `name.length++` never counts as a read.
func countLengthReads(n any, name string) int {
	c := &lengthReadCounter{name: name}
	c.node(n)
	return c.total
}

// lengthReadCounter implements ast.Visitor for countLengthReads: `total` accumulates the recognized
// length-read count over one call to node/countLengthReads.
type lengthReadCounter struct {
	name  string
	total int
}

// node dispatches an arbitrary AST node through the generic generated-walker fallback, stopping at
// nested function/class boundaries and intercepting the same write-target shapes lenLocalScanner.node
// does (UpdateExpr.Target/PrivTarget, MemberPat.Member) so they are never offered to VisitNode's
// recognizer.
func (c *lengthReadCounter) node(n any) {
	if n == nil {
		return
	}
	switch t := n.(type) {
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

// VisitNode implements ast.Visitor: a child that is itself a recognized read-position `name.length`
// counts once and does NOT recurse into the Obj Ident (matching the scanner); anything else falls back
// to node.
func (c *lengthReadCounter) VisitNode(child any) {
	if m, ok := child.(*ast.MemberExpr); ok && isLengthRead(m, c.name) {
		c.total++
		return
	}
	c.node(child)
}

func (c *lengthReadCounter) VisitString(string) {}

func isLengthRead(m *ast.MemberExpr, name string) bool {
	if m.Computed || m.Optional || m.Key != "length" {
		return false
	}
	id, ok := m.Obj.(*ast.Ident)
	return ok && id.Name == name
}
