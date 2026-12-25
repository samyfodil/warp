package compiler

// CONSTANT-TRIP LOOP UNROLL. The body is replicated with the constant substituted AT THE
// IDENTIFIER during each body compile, and no assignment to the counter is emitted: warp has no
// propagation that folds `i=0; a[i]` to `a[0]`, and assigning to `i` destroys the induction-variable
// recognition the dense-read hoist requires. The emitted read is indistinguishable from a
// source-level `a[0]`.
//
// Everything here is fail-closed: any shape not positively recognized compiles as an ordinary loop.

import (
	"math"

	"github.com/samyfodil/warp/internal/ast"
)

// unrollMaxTrips bounds code growth: the body is emitted once per trip.
const unrollMaxTrips = 8

// enableConstTripUnroll gates the transform. It duplicates bytecode (at most unrollMaxTrips copies of
// a body that contains no call, closure, handler or branch out), and buys the array's ELIMINATION:
// with every index a literal, SRA scalarizes it.
var enableConstTripUnroll = true

// zzUnrollNoCounter is a DIAGNOSTIC ONLY and is UNSOUND: it drops both the head's initialization
// and the loop's exit value for the counter. Never ship it on.
var zzUnrollNoCounter = false

// SetUnrollNoCounterForTest toggles the unsound diagnostic above.
func SetUnrollNoCounterForTest(v bool) (restore func()) {
	old := zzUnrollNoCounter
	zzUnrollNoCounter = v
	return func() { zzUnrollNoCounter = old }
}

// zzForOfDropSlow is a DIAGNOSTIC ONLY and UNSOUND: it makes for-of's iterator-protocol slow path
// unreachable. Never ship it on.
var zzForOfDropSlow = false

// zzForOfNoGuard is a DIAGNOSTIC ONLY and UNSOUND: it skips OpForOfFastGuard entirely, so a
// monkey-patched Array.prototype[Symbol.iterator] is ignored. Never ship it on.
var zzForOfNoGuard = false

// SetForOfNoGuardForTest toggles the unsound diagnostic above.
func SetForOfNoGuardForTest(v bool) (restore func()) {
	old := zzForOfNoGuard
	zzForOfNoGuard = v
	return func() { zzForOfNoGuard = old }
}

// SetForOfDropSlowForTest toggles the unsound diagnostic above.
func SetForOfDropSlowForTest(v bool) (restore func()) {
	old := zzForOfDropSlow
	zzForOfDropSlow = v
	return func() { zzForOfDropSlow = old }
}

// SetConstTripUnrollForTest is the A/B knob.
func SetConstTripUnrollForTest(v bool) (restore func()) {
	old := enableConstTripUnroll
	enableConstTripUnroll = v
	return func() { enableConstTripUnroll = old }
}

// unrollScan is the fail-closed body check: does the body contain anything that makes replicating it
// unsound, and is the counter ever anything but a plain read? It is a refusal LIST, so a node type
// whose identity is per-Parse-Node rather than per-evaluation has to be added here.
type unrollScan struct {
	name string
	bad  bool
	// indexed: the body reads some `x[<expr naming the counter>]`, which is what the literal
	// substitution exists for (SRA of the indexed aggregate). A body without one gains nothing.
	indexed bool
}

// enableUnrollNeedsIndex refuses the unroll unless the body indexes by the counter. The ablation knob.
var enableUnrollNeedsIndex = true

// SetUnrollNeedsIndexForTest toggles it.
func SetUnrollNeedsIndexForTest(v bool) (restore func()) {
	old := enableUnrollNeedsIndex
	enableUnrollNeedsIndex = v
	return func() { enableUnrollNeedsIndex = old }
}

// namesIdent reports whether e reads the identifier name anywhere.
func namesIdent(e ast.Expr, name string) bool {
	found := false
	identFinder{name: name, found: &found}.VisitNode(e)
	return found
}

type identFinder struct {
	name  string
	found *bool
}

func (f identFinder) VisitString(string) {}

func (f identFinder) VisitNode(child any) {
	if *f.found || child == nil {
		return
	}
	if id, ok := child.(*ast.Ident); ok && id.Name == f.name {
		*f.found = true
		return
	}
	if node, ok := child.(ast.Node); ok {
		node.WalkChildren(f)
	}
}

func (s *unrollScan) VisitString(string) {}

func (s *unrollScan) VisitNode(child any) {
	if s.bad || child == nil {
		return
	}
	// A read, a write or a compound write of `x[<counter>]`.
	var key ast.Expr
	switch m := child.(type) {
	case *ast.MemberExpr:
		if m.Computed {
			key = m.KeyExpr
		}
	case *ast.MemberAssignExpr:
		if m.Computed {
			key = m.KeyExpr
		}
	case *ast.CompoundMemberAssign:
		if m.Computed {
			key = m.KeyExpr
		}
	}
	if key != nil && namesIdent(key, s.name) {
		s.indexed = true
	}
	switch n := child.(type) {
	// ── the counter must be READ-ONLY ──
	case *ast.AssignExpr:
		if n.Name == s.name {
			s.bad = true
		}
	case *ast.UpdateExpr:
		// `i++` / `--i` anywhere in the body (the head's own update is not walked). An identifier
		// target rides Name; Target/PrivTarget are member forms and cannot name the counter.
		if n.Name == s.name {
			s.bad = true
		}
	case *ast.VarDecl:
		// A re-declaration shadowing the counter changes what the identifier means. This MUST hook
		// the DECLARATION node: ast.Binding is a plain struct, not a Node, and walk_generated.go
		// walks `n.Bindings[i].WalkChildren(v)` DIRECTLY, so VisitNode is never handed a *ast.Binding.
		// Both tiers run the unrolled artifact, so the bytecode-vs-native corpus diff cannot see this.
		for i := range n.Bindings {
			pat, ok := n.Bindings[i].Target.(*ast.IdentPat)
			if !ok {
				s.bad = true // a destructuring target can bind the counter in a form this scan does not decode
				break
			}
			if pat.Name == s.name {
				s.bad = true
				break
			}
		}
	case *ast.UsingDecl:
		// Block-scoped like const, and emitUsingScope emits the OpPushHandler/dispose machinery that
		// *ast.TryStmt is refused for below; `await using` also suspends without an *ast.AwaitExpr.
		s.bad = true

	// ── things that make DUPLICATING the body unsound ──
	// A closure capturing the counter must see a per-iteration binding, and substituting a
	// constant into a captured `let` is a different program.
	case *ast.FuncLit, *ast.ClassExpr, *ast.ClassDecl, *ast.FuncDecl:
		s.bad = true
	// break/continue resolve to a loop context this transform removes.
	case *ast.BreakStmt, *ast.ContinueStmt, *ast.LabeledStmt:
		s.bad = true
	// A handler's clone is the recorded 20x cliff, and duplicating one duplicates its state.
	case *ast.TryStmt, *ast.ThrowStmt:
		s.bad = true
	// `with` resolves names dynamically, so the counter's identity is not static.
	case *ast.WithStmt:
		s.bad = true
	// Suspension inside a replicated body is not something this reasons about.
	case *ast.YieldExpr, *ast.AwaitExpr:
		s.bad = true
	// A tagged template's object is cached per PARSE NODE (GetTemplateObject), so every evaluation
	// of one site hands the tag the same frozen object. Replicating the body mints a template site
	// per copy, and the tag then sees a different object each trip — observable, and wrong.
	case *ast.TaggedTemplateExpr:
		s.bad = true
	// A direct eval can read or write the counter by name.
	case *ast.CallExpr:
		if id, ok := n.Callee.(*ast.Ident); ok && id.Name == "eval" {
			s.bad = true
		}
	}
	if s.bad {
		return
	}
	if node, ok := child.(ast.Node); ok {
		node.WalkChildren(s)
	}
}

// unrollHead recognizes `for (var i = <start>; i < <limit>; i = i + 1)` and its `i++` spelling,
// returning the counter name and the trip bounds. Fail-closed: anything else returns ok=false.
func unrollHead(n *ast.ForStmt) (name string, start, limit float64, ok bool) {
	// INIT: exactly one binding of a plain name to a non-negative integer literal.
	// `var` only. A `let`/`const` head is a per-iteration lexical scope with its own env and TDZ
	// boxes, and skipping compileForStmtCore skips all of that; `var` is function-scoped and hoisted,
	// so the head's declaration is the only thing that has to run.
	vd, isVar := n.Init.(*ast.VarDecl)
	if !isVar || vd.Kind != "var" || len(vd.Bindings) != 1 {
		return "", 0, 0, false
	}
	p, isIdent := vd.Bindings[0].Target.(*ast.IdentPat)
	if !isIdent || vd.Bindings[0].Init == nil {
		return "", 0, 0, false
	}
	lit, isNum := vd.Bindings[0].Init.(*ast.NumberLit)
	if !isNum || lit.Octal.Kind != ast.NoOctal || lit.Value != math.Trunc(lit.Value) || lit.Value < 0 {
		return "", 0, 0, false
	}
	name, start = p.Name, lit.Value

	// TEST: `i < <integer literal>`.
	bin, isBin := n.Test.(*ast.BinaryExpr)
	if !isBin || bin.Op != "<" {
		return "", 0, 0, false
	}
	lhs, lok := bin.Left.(*ast.Ident)
	rhs, rok := bin.Right.(*ast.NumberLit)
	if !lok || !rok || lhs.Name != name || rhs.Octal.Kind != ast.NoOctal ||
		rhs.Value != math.Trunc(rhs.Value) || rhs.Value <= start {
		return "", 0, 0, false
	}
	limit = rhs.Value
	if limit-start > unrollMaxTrips {
		return "", 0, 0, false
	}

	// UPDATE: `i = i + 1` or `i++` / `++i`.
	switch u := n.Update.(type) {
	case *ast.UpdateExpr:
		if u.Name != name || u.Op != "++" || u.Target != nil || u.PrivTarget != nil {
			return "", 0, 0, false
		}
	case *ast.AssignExpr:
		if u.Name != name || u.CompoundRead != nil {
			return "", 0, 0, false
		}
		add, aok := u.Value.(*ast.BinaryExpr)
		if !aok || add.Op != "+" {
			return "", 0, 0, false
		}
		l, lok2 := add.Left.(*ast.Ident)
		r, rok2 := add.Right.(*ast.NumberLit)
		if !lok2 || !rok2 || l.Name != name || r.Value != 1 {
			return "", 0, 0, false
		}
	default:
		return "", 0, 0, false
	}
	return name, start, limit, true
}

// unrollTakes is THE decision whether tryUnrollConstTrip unrolls n, with the counter and its bounds.
// The SRA planners (sralocal.go, sranewarray.go) scalar-replace an aggregate on the promise that the
// loop's counter becomes a literal at every index, and bail the whole compile if it does not, so they
// must ask this and nothing else.
func unrollTakes(n *ast.ForStmt) (name string, start, limit float64, ok bool) {
	if !enableConstTripUnroll || n.Body == nil || n.Test == nil || n.Update == nil {
		return "", 0, 0, false
	}
	name, start, limit, ok = unrollHead(n)
	if !ok {
		return "", 0, 0, false
	}
	sc := &unrollScan{name: name}
	sc.VisitNode(n.Body)
	if sc.bad || (enableUnrollNeedsIndex && !sc.indexed) {
		return "", 0, 0, false
	}
	return name, start, limit, true
}

// tryUnrollConstTrip emits the body once per trip with the counter substituted as a constant, and
// reports whether it did. The counter is NOT declared and NOT assigned: with the loop gone nothing
// can observe it, because unrollScan refused any body that writes it, captures it, or resolves
// names dynamically — and a `var` counter that escapes the loop is handled by the caller, which
// still runs the head's declaration.
func (fc *funcCompiler) tryUnrollConstTrip(n *ast.ForStmt) bool {
	name, start, limit, ok := unrollTakes(n)
	if !ok {
		return false
	}
	// The head's `var i = start` still runs; the loop would have left the counter at `limit`, so that
	// is assigned once at the end rather than per trip.
	// Taking compileForStmtCore's early return means taking its stack discipline: every copy must
	// leave the temp stack where it found it, or the drift aliases a live local.
	base := fc.top
	defer func() { fc.popTo(base) }()

	if fc.constIdent == nil {
		fc.constIdent = map[string]float64{}
	}
	prev, had := fc.constIdent[name]
	defer func() {
		if had {
			fc.constIdent[name] = prev
		} else {
			delete(fc.constIdent, name)
		}
	}()

	if !zzUnrollNoCounter {
		fc.compileStmt(n.Init)
	}

	// Rewind the lexical cursor between copies. Each body compile consumes block-lexical slots out of
	// a reserve collectDecls counted ONCE, so N copies would run the cursor past tempBase and alias a
	// live temp (the same defect the for-of fast path documents). The copies are alternatives, so
	// they compile into the SAME slots.
	lexMark := fc.lexCursor
	for k := start; k < limit; k++ {
		fc.lexCursor = lexMark
		fc.constIdent[name] = k
		fc.compileStmt(n.Body)
		fc.popTo(base)
	}
	fc.lexCursor = lexMark

	// The loop would have left the counter at its limit. Emit that once, outside the replicated
	// bodies and with the substitution cleared, so it is a real store to the counter's slot.
	delete(fc.constIdent, name)
	if had {
		fc.constIdent[name] = prev
	}
	if !zzUnrollNoCounter {
		fc.compileStmt(&ast.ExprStmt{X: &ast.AssignExpr{Name: name, Value: &ast.NumberLit{Value: limit}}})
	}
	return true
}
