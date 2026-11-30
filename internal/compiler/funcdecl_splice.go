package compiler

import (
	"math"
	"slices"

	"github.com/samyfodil/warp/internal/ast"
)

// Function DECLARATIONS are invisible to the direct-call closure splice (splicelocal.go), which
// recognizes only a `var/let/const c = <FuncLit>` binding. That is an accident of the recognizer's
// shape, and it is expensive: the declaration form keeps its call, the var form splices it. V8 does
// not distinguish them.
//
// This pre-pass rewrites an eligible top-level `function f(){...}` into `var f = function(){...}`
// so the existing pass can consider it, and the caller RESTORES any declaration the pass did not
// then mark (restoreUnsplicedFuncDecls). That undo is what makes the rewrite safe to attempt
// broadly: when the splice fires there is no function object at all, so nothing about the
// declaration form is observable; when it does not, the original node is back untouched -- which
// matters because an anonymous FuncLit bound to a var is NOT identical to a declaration (f.name,
// and the hoisted initialization).
//
// Eligibility is decided here, before the pass runs, and is deliberately narrow:
//
//   - TOP LEVEL of the function body only. A block-level declaration has Annex-B B.3.2 semantics
//     (planAnnexB) that this rewrite would silently change.
//   - The name must not be MENTIONED anywhere in the statements BEFORE the declaration -- a deep
//     sweep that descends into nested functions, unlike splicelocal's own scanner (declSweep). A declaration is
//     initialized at scope entry, a `var` assignment at its statement, so an earlier read is
//     exactly the observable difference. An earlier call through a closure
//     (`var run = function(){ return f(); }; run(); function f(){}`) is why the sweep must descend.
//   - Exactly ONE declaration of the name in the whole body. Two declarations of the same name are
//     resolved by hoisting (the last wins from scope entry); as `var` assignments they would take
//     effect in statement order, which a read between them would see.
//   - No generator / async -- spliceableFuncLit refuses both anyway. A plain rest parameter is kept on
//     the FuncLit, which splices it (spliceArityOK, compileSplicedCall).
type funcDeclRewrite struct {
	idx  int           // index into the body's statement slice
	orig *ast.FuncDecl // the node to put back if the splice declines
	lit  *ast.FuncLit  // the synthesized literal, the key markSpliceLocals marks
}

func (c *compiler) rewriteFuncDeclsForSplice(body []ast.Stmt) ([]ast.Stmt, []funcDeclRewrite) {
	var at map[string]int // each eligible declaration's statement, by name
	for i, s := range body {
		if fd, ok := s.(*ast.FuncDecl); ok && fd.Name != "" && !fd.IsGenerator && !fd.IsAsync {
			if at == nil {
				at = map[string]int{}
			}
			at[fd.Name] = i
		}
	}
	if at == nil {
		return body, nil
	}
	sw := c.sweepDecls(body, at)
	var cand []int
	for i, s := range body {
		fd, ok := s.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if j, eligible := at[fd.Name]; eligible && j == i && sw.count(fd.Name) == 1 && !sw.mentionedBefore(fd.Name, i) &&
			!literalSpliceRefused(fd.Body) {
			cand = append(cand, i)
		}
	}
	if len(cand) == 0 {
		return body, nil
	}
	out := append([]ast.Stmt(nil), body...)
	rw := make([]funcDeclRewrite, 0, len(cand))
	for _, i := range cand {
		fd := body[i].(*ast.FuncDecl)
		lit := &ast.FuncLit{
			Params: fd.Params,
			Rest:   fd.Rest,
			Body:   fd.Body,
			Source: fd.Source,
		}
		out[i] = &ast.VarDecl{
			Kind:     "var",
			Bindings: []ast.Binding{{Target: &ast.IdentPat{Name: fd.Name}, Init: lit}},
		}
		rw = append(rw, funcDeclRewrite{idx: i, orig: fd, lit: lit})
	}
	return out, rw
}

// restoreUnsplicedFuncDecls puts back every rewritten declaration the splice pass did not mark.
// Reports whether any rewrite SURVIVED (i.e. at least one declaration is genuinely being spliced).
func restoreUnsplicedFuncDecls(body []ast.Stmt, rw []funcDeclRewrite, marked map[*ast.FuncLit]bool) bool {
	kept := false
	for _, r := range rw {
		if marked[r.lit] {
			kept = true
			continue
		}
		body[r.idx] = r.orig
	}
	return kept
}

// A declSweep is what the rewrite asks of a body about its candidate names, nested functions and
// classes included: how many function declarations of a name its subtree holds (a same-named
// declaration in a nested scope does not conflict, but counting it only makes the rewrite refuse
// more often, the safe direction), and whether a statement before the declaration mentions the name
// as ANY string, descending into nested functions and classes. Over-approximate on purpose -- it
// decides only whether to attempt a rewrite, and a false positive costs nothing but the attempt.
//
// One walk of the body's own code answers it: nested subtrees the capture index numbered are ranges
// of it, and any other is walked. Numbered in pre-order, a statement's nested subtrees come before a
// later statement's in a body as parsed, so the ones before a statement are the numbers below its
// first; a body the compiler reordered is answered range by range.
type declSweep struct {
	idx    *captureIndex
	at     map[string]int
	stmt   int
	nested []stmtRange // the numbered nested subtrees, in walk order
	ranges []idRange   // the same, merged
	// ordered is whether nested ascends; firstID is then, by statement, the number of the first
	// nested subtree in it or a later statement.
	ordered bool
	firstID []int32
	// counts and early are what walked code holds: declarations of a name, and the first statement
	// that mentions it.
	counts map[string]int
	early  map[string]int
}

// A stmtRange is a numbered nested subtree and the statement it is in.
type stmtRange struct {
	r    idRange
	stmt int
}

func (c *compiler) sweepDecls(body []ast.Stmt, at map[string]int) *declSweep {
	if c.captureIdx == nil {
		c.captureIdx = newCaptureIndex(&ast.Program{})
	}
	sw := &declSweep{idx: c.captureIdx, at: at, ordered: true, firstID: make([]int32, len(body)+1),
		counts: map[string]int{}, early: map[string]int{}}
	for i, s := range body {
		sw.stmt = i
		sw.firstID[i] = -1
		sw.VisitNode(s)
	}
	next := int32(math.MaxInt32)
	for i := len(body); i >= 0; i-- {
		if i == len(body) || sw.firstID[i] < 0 {
			sw.firstID[i] = next
		}
		next = sw.firstID[i]
	}
	rs := make([]idRange, len(sw.nested))
	for i, n := range sw.nested {
		rs[i] = n.r
	}
	if !sw.ordered {
		slices.SortFunc(rs, func(a, b idRange) int { return int(a.lo - b.lo) })
	}
	for _, r := range rs {
		if k := len(sw.ranges); k > 0 && sw.ranges[k-1].hi == r.lo {
			sw.ranges[k-1].hi = r.hi
		} else {
			sw.ranges = append(sw.ranges, r)
		}
	}
	return sw
}

func (sw *declSweep) VisitNode(n any) {
	if n == nil {
		return
	}
	switch n.(type) {
	case *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		if r, ok := sw.idx.span[n]; ok {
			if sw.firstID[sw.stmt] < 0 {
				sw.firstID[sw.stmt] = r.lo
			}
			if k := len(sw.nested); k > 0 && sw.nested[k-1].r.hi > r.lo {
				sw.ordered = false
			}
			sw.nested = append(sw.nested, stmtRange{r, sw.stmt})
			return
		}
		if fd, ok := n.(*ast.FuncDecl); ok && fd.Name != "" {
			sw.counts[fd.Name]++
		}
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(sw)
	}
}

func (sw *declSweep) VisitString(s string) {
	if _, ok := sw.at[s]; ok {
		if e, seen := sw.early[s]; !seen || sw.stmt < e {
			sw.early[s] = sw.stmt
		}
	}
}

// count is the function declarations of name in the body's subtree.
func (sw *declSweep) count(name string) int {
	n := sw.counts[name]
	ids := sw.idx.decls[name]
	for _, r := range sw.ranges {
		lo, _ := slices.BinarySearch(ids, r.lo)
		hi, _ := slices.BinarySearch(ids, r.hi)
		n += hi - lo
	}
	return n
}

// mentionedBefore reports whether a statement before statement i mentions name.
func (sw *declSweep) mentionedBefore(name string, i int) bool {
	if e, ok := sw.early[name]; ok && e < i {
		return true
	}
	if !sw.ordered {
		for _, n := range sw.nested {
			if n.stmt < i && sw.idx.mentions(n.r, name) {
				return true
			}
		}
		return false
	}
	end := sw.firstID[i]
	for _, r := range sw.ranges {
		if r.lo >= end {
			break
		}
		if sw.idx.mentions(idRange{r.lo, min(r.hi, end)}, name) {
			return true
		}
	}
	return false
}

// bodyHasReplaceableLiteral reports whether the body builds an object, array or regexp literal.
//
// Splicing is not free: it trades the call away for the per-callee optimizations the callee form
// enables, and scalar replacement (sralocal.go) is the one that matters. `function mk(i){ var o =
// {v:i, w:2}; return o.v + o.w; }` has its object deleted by SRA as a callee; spliced into the
// caller's loop it is allocated again (the sra_canary_test.go canaries pin this). A regexp literal is on
// the list for the same reason: its callee is the unit the native-entry canary
// (TestRegExpLiteralActuallyRunsNative) is written against.
//
// literalSpliceRefused narrows the refusal to exactly that trade.
func bodyHasReplaceableLiteral(body []ast.Stmt) bool {
	v := &replaceableLiteralFinder{}
	for _, s := range body {
		v.VisitNode(s)
		if v.found {
			return true
		}
	}
	return v.found
}

// enableLiteralSplice narrows the splices' literal refusal (literalSpliceRefused). Off, any object,
// array or regexp literal in a body keeps its call.
var enableLiteralSplice = true

// SetLiteralSpliceForTest is the ablation knob for literalSpliceRefused.
func SetLiteralSpliceForTest(v bool) (restore func()) {
	old := enableLiteralSplice
	enableLiteralSplice = v
	return func() { enableLiteralSplice = old }
}

// literalSpliceRefused reports whether a body's literals make splicing it a loss. A literal SRA
// would delete in the callee (sraWouldFoldBody: a local bound to it and only read and written
// statically) is allocated again once spliced, and a regexp literal stays where its canary pins it.
// Any other literal is built by the callee either way -- returned (a factory: `return {x:a, y:b}`),
// stored or passed on -- so splicing only removes the call, and a returned one can then be
// scalar-replaced in the caller (factorysra.go).
//
// POLICY: a body with an object or array literal AND a loop keeps its call. Its loop amortizes the
// call, while every spliced copy of a literal site inside a loop costs the caller frame slots of
// its own (the lowering does not share a loop's temporaries), and a function past the 64 KiB native
// frame runs on the bytecode tier. A straight-line factory costs about what its call did.
func literalSpliceRefused(body []ast.Stmt) bool {
	if !enableLiteralSplice {
		return bodyHasReplaceableLiteral(body)
	}
	v := &replaceableLiteralFinder{regexpOnly: true}
	for _, s := range body {
		v.VisitNode(s)
	}
	return v.found || (v.literal && v.loop) || sraWouldFoldBody(body)
}

// replaceableLiteralFinder finds a regexp literal, or with regexpOnly unset any literal; it also
// records whether it walked past an object or array literal and a loop.
type replaceableLiteralFinder struct{ found, regexpOnly, literal, loop bool }

func (r *replaceableLiteralFinder) VisitString(string) {}

func (r *replaceableLiteralFinder) VisitNode(n any) {
	if n == nil || r.found {
		return
	}
	switch n.(type) {
	case *ast.RegExpLit:
		r.found = true
		return
	case *ast.ObjectLit, *ast.ArrayLit:
		r.literal = true
		if !r.regexpOnly {
			r.found = true
			return
		}
	case *ast.ForStmt, *ast.WhileStmt, *ast.DoWhileStmt, *ast.ForInStmt, *ast.ForOfStmt:
		r.loop = true
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(r)
	}
}
