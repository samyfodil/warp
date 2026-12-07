package compiler

// Precise closure capture: box only locals whose NAME a nested subtree could possibly resolve, an
// over-approximation collected here and consumed by compileFunc's prologue boxing and compileBlock's
// block-lexical boxing.
//
// SOUNDNESS RULE (the one that matters): the collected set must be a SUPERSET of every name
// resolveVar will later resolve from a nested function to an enclosing binding. Two design
// choices make under-collection impossible by construction rather than by audit:
//
//   - traversal is over a GENERATED, COMPILE-TIME-CHECKED visitor (internal/ast/walk_generated.go,
//     produced by internal/ast/gen from internal/ast/ast.go): every exported struct type in
//     package ast — both the sealed Node/Stmt/Expr/Pat node types and the plain helper structs
//     reachable from them — gets a WalkChildren method that visits every field, so a new or
//     exotic AST node type, or a forgotten field on an EXISTING type, fails to compile or fails
//     internal/ast/genwalk_test.go rather than silently under-walking;
//   - collection takes EVERY STRING FIELD inside a nested subtree, not just *ast.Ident nodes —
//     the AST stores resolving identifiers as plain strings in several places (UpdateExpr.Name
//     for `i++`, ForOfStmt/ForInStmt head names, shorthand patterns), and enumerating "which
//     string fields resolve" is exactly the audit this design refuses. The extra keys swept up
//     (operators, property names, labels, literals, source text) are harmless: a local that
//     happens to share a name merely stays boxed — the old box-all behavior for that one slot.
//
// Over-collection costs a box; under-collection is a miscompile (resolveVar panics on it).
// Synthetic bindings (NUL-prefixed: \x00this, \x00newtarget, …) are NEVER filtered — nested
// code resolves them through dedicated AST nodes (ThisExpr, super), not collectable names; see
// funcCompiler.nameCaptured.

import (
	"slices"

	"github.com/samyfodil/warp/internal/ast"
)

// A captureIndex numbers every nested function and class of a program in pre-order, so each one's
// subtree is a range of numbers, and lists for each string the ones whose own code holds it: a
// function's capture set is then a query over the ranges of its nested subtrees, and no subtree is
// walked again for each function that encloses it.
type captureIndex struct {
	ids      map[string][]int32 // ascending, after build
	decls    map[string][]int32 // the function declarations, ascending, by name
	span     map[any]idRange
	stringed []bool // whether a numbered node's own code holds any string
	next     int32
	funcs    int32  // the functions, class constructors and class methods, each compiled to a function
	cur      int32  // the node whose own code is being walked, -1 at the program's top level
	suppress string // a declaration's own name, until its first occurrence (captureSet)
}

// An idRange is the numbers [lo, hi): one nested function or class and those inside it.
type idRange struct{ lo, hi int32 }

func newCaptureIndex(p *ast.Program) *captureIndex {
	x := &captureIndex{ids: map[string][]int32{}, decls: map[string][]int32{}, span: map[any]idRange{}, cur: -1}
	for _, s := range p.Body {
		x.VisitNode(s)
	}
	for k, v := range x.ids {
		slices.Sort(v)
		x.ids[k] = slices.Compact(v)
	}
	return x
}

func (x *captureIndex) VisitNode(n any) {
	if n == nil {
		return
	}
	switch n := n.(type) {
	case *ast.FuncDecl, *ast.FuncLit:
		x.funcs++
		x.number(n)
		return
	case *ast.ClassDecl:
		x.funcs += 1 + int32(len(n.Class.Methods))
		x.number(n)
		return
	case *ast.ClassExpr:
		x.funcs += 1 + int32(len(n.Methods))
		x.number(n)
		return
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(x)
	}
}

func (x *captureIndex) number(n any) {
	id := x.next
	x.next++
	x.stringed = append(x.stringed, false)
	cur, suppress := x.cur, x.suppress
	x.cur, x.suppress = id, ""
	if fd, ok := n.(*ast.FuncDecl); ok {
		x.suppress = fd.Name
		if fd.Name != "" {
			x.decls[fd.Name] = append(x.decls[fd.Name], id)
		}
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(x)
	}
	x.span[n] = idRange{id, x.next}
	x.cur, x.suppress = cur, suppress
}

func (x *captureIndex) VisitString(s string) {
	if x.suppress != "" && s == x.suppress {
		x.suppress = ""
		return
	}
	if x.cur < 0 {
		return
	}
	x.stringed[x.cur] = true
	if ids := x.ids[s]; len(ids) == 0 || ids[len(ids)-1] != x.cur {
		x.ids[s] = append(ids, x.cur)
	}
}

// inRange reports whether ids, ascending, holds a number of r.
func inRange(ids []int32, r idRange) bool {
	i, _ := slices.BinarySearch(ids, r.lo)
	return i < len(ids) && ids[i] < r.hi
}

// mentions reports whether any string field of numbered node n's subtree equals s, a declaration's
// own name included.
func (x *captureIndex) mentions(r idRange, s string) bool {
	return inRange(x.ids[s], r) || inRange(x.decls[s], r)
}

// A captureSet is the strings a function's nested functions and classes hold: the ranges of the
// numbered ones (captureIndex), and the strings of any the index did not number (one the compiler
// built after the parse), collected by walking them.
type captureSet struct {
	idx    *captureIndex
	ranges []idRange
	extra  map[string]bool
}

// has reports whether a nested subtree holds the string name.
func (s *captureSet) has(name string) bool {
	if s.extra[name] {
		return true
	}
	ids := s.idx.ids[name]
	for _, r := range s.ranges {
		if inRange(ids, r) {
			return true
		}
	}
	return false
}

// empty reports whether no nested subtree holds any string.
func (s *captureSet) empty() bool {
	if len(s.extra) > 0 {
		return false
	}
	for _, r := range s.ranges {
		if slices.Contains(s.idx.stringed[r.lo:r.hi], true) {
			return false
		}
	}
	return true
}

func (s *captureSet) addRange(r idRange) {
	if n := len(s.ranges); n > 0 && s.ranges[n-1].hi == r.lo {
		s.ranges[n-1].hi = r.hi
		return
	}
	s.ranges = append(s.ranges, r)
}

// nestedCaptureNames walks a function's parameters AND body and returns whether any nested
// function/class exists (the boxLocals trigger, replacing hasNestedFunction) and the
// over-approximated set of enclosing-binding names those nested subtrees could resolve.
// Parameters matter: a closure in a parameter default (`(q = () => arguments, arguments) =>`)
// captures parameter bindings the body never mentions.
func (c *compiler) nestedCaptureNames(params []ast.Param, body []ast.Stmt) (found bool, names *captureSet) {
	return c.nestedCaptureNamesSkip(params, body, nil)
}

// nestedCaptureNamesSkip is nestedCaptureNames with a set of FuncLits to hide entirely — the direct-call-
// closure-splice pass marks those (splicelocal.go); each is inlined at its call sites rather than made
// into a real closure, so it captures nothing, and hiding its subtree lets a local used ONLY by it stay
// unboxed. skip holds only a function's TOP-LEVEL marked FuncLits, so hiding one entry removes no OTHER
// capture (a nested splice-local inside it is hidden with the entry). skip may be nil.
func (c *compiler) nestedCaptureNamesSkip(params []ast.Param, body []ast.Stmt, skip map[*ast.FuncLit]bool) (found bool, names *captureSet) {
	if c.captureIdx == nil {
		c.captureIdx = newCaptureIndex(&ast.Program{})
	}
	cc := &captureCollector{set: &captureSet{idx: c.captureIdx, extra: map[string]bool{}}, skip: skip}
	for i := range params {
		cc.VisitNode(&params[i])
	}
	for _, s := range body {
		cc.VisitNode(s)
	}
	return cc.found, cc.set
}

// captureCollector walks a function's own code to its outermost nested functions and classes, and
// takes each one's strings into its set.
type captureCollector struct {
	found bool
	set   *captureSet
	skip  map[*ast.FuncLit]bool // marked splice FuncLits to hide entirely (nil = hide none)
}

// walkable is satisfied by every concrete type the generated walker covers: the ~73 sealed
// ast.Node/ast.Pat node types AND the plain helper structs (ast.Param, ast.Binding, ...) that
// only ever appear embedded in a node's fields. See internal/ast/walk_generated.go.
type walkable interface {
	WalkChildren(v ast.Visitor)
}

func (c *captureCollector) VisitNode(n any) {
	if n == nil {
		return
	}
	switch t := n.(type) {
	case *ast.FuncLit:
		if c.skip[t] {
			return // a marked splice FuncLit: inlined at its call sites, captures nothing — hide its subtree
		}
	case *ast.FuncDecl, *ast.ClassDecl, *ast.ClassExpr:
	default:
		if w, ok := n.(walkable); ok {
			w.WalkChildren(c)
		}
		return
	}
	// A class body is all potentially-capturing code (methods, field initializers, static blocks);
	// its outer-scope fragments (computed keys, heritage) are over-collected — harmless. Class
	// declarations also bind their own explicitly-boxed synthetics, which nameCaptured never filters.
	c.found = true
	c.set.take(n)
}

// Own code's strings are not captures.
func (c *captureCollector) VisitString(string) {}

// take adds nested function or class n's strings to s: every string field of its subtree but a
// function declaration's own name.
//
// A function DECLARATION's own name is a binding in the ENCLOSING scope, not a reference from inside
// the nested subtree, but it is a string field OF the FuncDecl node, so collecting it would box the
// binding (a FuncLit's Name is "", so the expression form is not boxed). The box turns the callee's def
// into a GETBOX, which inline.go's staticCandidate cannot see through, so the site never gets a
// speculation target. Exactly ONE occurrence is dropped, the Name field the walker visits first: a
// genuine self-reference (recursion) or a same-named parameter contributes a SECOND occurrence, so the
// name stays captured and stays boxed. Completeness is untouched -- WalkChildren still walks every
// field, so a new field on FuncDecl cannot silently go uncollected.
func (s *captureSet) take(n any) {
	if r, ok := s.idx.span[n]; ok {
		s.addRange(r)
		return
	}
	w := &captureWalk{set: s}
	if fd, ok := n.(*ast.FuncDecl); ok {
		w.suppress = fd.Name
	}
	if wk, ok := n.(walkable); ok {
		wk.WalkChildren(w)
	}
}

// captureWalk collects the strings of a nested subtree the index did not number.
type captureWalk struct {
	set      *captureSet
	suppress string
}

func (w *captureWalk) VisitNode(n any) {
	if n == nil {
		return
	}
	switch n.(type) {
	case *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		w.set.take(n)
		return
	}
	if wk, ok := n.(walkable); ok {
		wk.WalkChildren(w)
	}
}

func (w *captureWalk) VisitString(s string) {
	if w.suppress != "" && s == w.suppress {
		w.suppress = ""
		return
	}
	w.set.extra[s] = true
}

// hasNestedFunction reports whether a body contains any nested function/class — anything that
// could capture enclosing locals.
func hasNestedFunction(body []ast.Stmt) bool {
	f := &nestedFnFinder{}
	for _, s := range body {
		if f.VisitNode(s); f.found {
			return true
		}
	}
	return false
}

type nestedFnFinder struct{ found bool }

func (f *nestedFnFinder) VisitNode(n any) {
	if n == nil || f.found {
		return
	}
	switch n.(type) {
	case *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		f.found = true
		return
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(f)
	}
}

func (f *nestedFnFinder) VisitString(string) {}

// nameCaptured reports whether a binding name must be boxed under this function's capture set.
// A nil set means box-all (env-mode: direct eval resolves names at runtime, invisibly to
// static collection). Synthetic NUL-prefixed bindings (this/newtarget/ctorfunc/private keys)
// always box: nested code reaches them through dedicated node types, not collectable names.
func (fc *funcCompiler) nameCaptured(name string) bool {
	return fc.capturedNames == nil || name == "" || name[0] == 0 || fc.capturedNames.has(name)
}
