package compiler

import "github.com/samyfodil/warp/internal/ast"

// Capture by value. A captured local lives in a box so that the defining function and
// every closure share one binding: a write on either side is seen by the other. A let/const binding
// that nothing writes after the closures capturing it are created needs no sharing -- each closure
// can hold its own box, filled with the binding's value when the closure is born. The binding then
// stays a plain register in the defining function: no box at its declaration, no per-iteration box
// copy for a loop-head `let`, no OpGetBox/OpSetBox on its reads and on the loop's own update. That is
// `for (let i = 0; i < n; i++) fns.push(() => i)`: per-iteration bindings, each closure seeing its
// iteration's value, and an `i` the loop increments in a register.
//
// A name x of this function qualifies when the closure's snapshot provably equals every later value
// of the binding it captured:
//
//  1. x is declared exactly once in the function's whole subtree (nested functions included, so no
//     shadowing binding exists), as a plain `let`/`const` name -- in a statement list (the function
//     body, a block, a try/catch/finally body; never a switch case, where a case can be entered past
//     the declaration), in a C-style for head, or in a for-in/for-of head.
//  2. Nothing assigns x except a C-style for head's update clause, which writes the NEXT iteration's
//     binding (CreatePerIterationEnvironment runs before the increment). The test is a count: every
//     string occurrence of x in the subtree must be the declaration, an *ast.Ident read, or such an
//     update write. Any other occurrence -- an assignment, a destructuring target, a parameter or
//     property of the same name, a label -- inflates the count and refuses x, as in splicelocal's
//     counting invariant: over-counting only ever refuses.
//  3. Every nested function whose subtree mentions x is a function or arrow literal that runs after
//     x is initialized: inside a strictly later statement of the declaring list, or inside the loop
//     BODY for a head binding (never its init, test or update). A function declaration is hoisted
//     (created before the declaration runs) and a class is not admitted, so either refuses x. A
//     marked splice literal is not a closure (its body is inlined) and is not counted.
//  4. No `with` and no direct `eval` anywhere in the subtree (either can name x dynamically).
//
// The caller has already excluded env-mode functions (capturedNames == nil). A by-value name stays in
// capturedNames -- it IS captured, and every pass that excludes captured names (sralocal, lenlocal,
// the splice) must keep excluding it -- but it is not boxed (nameBoxed).

// enableValueCapture gates the by-value capture; off, every captured binding is boxed.
var enableValueCapture = true

// SetValueCaptureForTest is the ablation knob for the by-value capture.
func SetValueCaptureForTest(v bool) (restore func()) {
	old := enableValueCapture
	enableValueCapture = v
	return func() { enableValueCapture = old }
}

// zzValueCaptureUnchecked admits every singly-declared captured let/const name, skipping the write
// count and the closure-position test -- a TEST-ONLY ablation (SetValueCaptureUncheckedForTest) that
// shows each refusal row of the tests would be miscompiled without its check.
var zzValueCaptureUnchecked = false

// SetValueCaptureUncheckedForTest is the ablation knob for the by-value admission checks.
func SetValueCaptureUncheckedForTest(v bool) (restore func()) {
	old := zzValueCaptureUnchecked
	zzValueCaptureUnchecked = v
	return func() { zzValueCaptureUnchecked = old }
}

// nameBoxed reports whether a captured binding is boxed: captured, and not captured by value.
func (fc *funcCompiler) nameBoxed(name string) bool {
	return fc.nameCaptured(name) && !fc.byValue[name]
}

// vcDecl is where a by-value candidate is declared.
type vcDecl struct {
	list   []ast.Stmt // the declaring statement list (list decl), else nil
	idx    int        // the declaration's index in list
	forS   *ast.ForStmt
	loopOf ast.Stmt // a for-in / for-of statement whose head declares the name
	count  int      // declarations of the name found in the function's own statement lists
}

// valueCaptureNames returns the names of capNames this function may capture by value (see above).
func (fc *funcCompiler) valueCaptureNames(body []ast.Stmt, capNames *captureSet, marked map[*ast.FuncLit]bool) map[string]bool {
	if !enableValueCapture || capNames.empty() || len(fc.withScopes) > 0 {
		return nil
	}
	decls := map[string]*vcDecl{}
	vcFindDecls(body, decls)
	cand := map[string]bool{}
	for name, d := range decls {
		if capNames.has(name) && d.count == 1 && name != "" && name[0] != 0 {
			cand[name] = true
		}
	}
	if len(cand) == 0 {
		return nil
	}
	// The counting pass over the whole subtree: strings, Ident reads, allowed update writes.
	cc := &vcCounter{cand: cand, decls: decls, str: map[string]int{}, ident: map[string]int{}, upd: map[string]int{}}
	for _, s := range body {
		cc.VisitNode(s)
	}
	if cc.sawWith || cc.sawEval {
		return nil
	}
	out := map[string]bool{}
	mc := &vcMentionCache{idx: fc.c.captureIdx, cand: cand, sets: map[any]map[string]bool{}}
	for name := range cand {
		if zzValueCaptureUnchecked {
			out[name] = true
			continue
		}
		if cc.str[name] != 1+cc.ident[name]+cc.upd[name] {
			continue
		}
		d := decls[name]
		// Every nested function mentioning the name lies in the region that runs after the
		// declaration, and is a function literal.
		total := vcClosures(body, name, marked, mc)
		if total.bad > 0 {
			continue
		}
		var in vcClosureCount
		switch {
		case d.forS != nil:
			in = vcClosures([]ast.Stmt{d.forS.Body}, name, marked, mc)
		case d.loopOf != nil:
			switch l := d.loopOf.(type) {
			case *ast.ForOfStmt:
				in = vcClosures([]ast.Stmt{l.Body}, name, marked, mc)
			case *ast.ForInStmt:
				in = vcClosures([]ast.Stmt{l.Body}, name, marked, mc)
			}
		default:
			in = vcClosures(d.list[d.idx+1:], name, marked, mc)
		}
		if in.lits != total.lits || total.lits == 0 {
			continue
		}
		out[name] = true
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// vcFindDecls records, for every let/const name declared in this function's own statement lists
// and loop heads, where it is declared and how many times. A switch case's statements are walked
// for nested statement lists but declare nothing admissible: their declarations count as a second
// site, which refuses the name.
func vcFindDecls(list []ast.Stmt, decls map[string]*vcDecl) {
	for i, s := range list {
		if vd, ok := s.(*ast.VarDecl); ok && vd.Kind != "var" {
			for _, b := range vd.Bindings {
				if ip, ok := b.Target.(*ast.IdentPat); ok {
					d := decls[ip.Name]
					if d == nil {
						d = &vcDecl{}
						decls[ip.Name] = d
					}
					d.count++
					d.list, d.idx = list, i
				} else {
					vcRefusePat(b.Target, decls)
				}
			}
			continue
		}
		vcFindDeclsStmt(s, decls)
	}
}

func vcFindDeclsStmt(s ast.Stmt, decls map[string]*vcDecl) {
	switch t := s.(type) {
	case *ast.BlockStmt:
		vcFindDecls(t.Body, decls)
	case *ast.IfStmt:
		vcFindDeclsStmt(t.Then, decls)
		if t.Else != nil {
			vcFindDeclsStmt(t.Else, decls)
		}
	case *ast.WhileStmt:
		vcFindDeclsStmt(t.Body, decls)
	case *ast.DoWhileStmt:
		vcFindDeclsStmt(t.Body, decls)
	case *ast.LabeledStmt:
		vcFindDeclsStmt(t.Body, decls)
	case *ast.TryStmt:
		vcFindDecls(t.Body, decls)
		vcFindDecls(t.CatchBody, decls)
		vcFindDecls(t.Finally, decls)
	case *ast.ForStmt:
		if vd, ok := t.Init.(*ast.VarDecl); ok && vd.Kind != "var" {
			for _, b := range vd.Bindings {
				if ip, ok := b.Target.(*ast.IdentPat); ok {
					d := decls[ip.Name]
					if d == nil {
						d = &vcDecl{}
						decls[ip.Name] = d
					}
					d.count++
					d.forS = t
				} else {
					vcRefusePat(b.Target, decls)
				}
			}
		}
		vcFindDeclsStmt(t.Body, decls)
	case *ast.ForOfStmt:
		vcLoopHead(t, t.Kind, t.Name, t.Pat, decls)
		vcFindDeclsStmt(t.Body, decls)
	case *ast.ForInStmt:
		vcLoopHead(t, t.Kind, t.Name, t.Pat, decls)
		vcFindDeclsStmt(t.Body, decls)
	case *ast.SwitchStmt:
		for _, c := range t.Cases {
			for _, cs := range c.Body {
				if vd, ok := cs.(*ast.VarDecl); ok && vd.Kind != "var" {
					for _, b := range vd.Bindings {
						vcRefusePat(b.Target, decls)
					}
					continue
				}
				vcFindDeclsStmt(cs, decls)
			}
		}
	case *ast.WithStmt:
		vcFindDeclsStmt(t.Body, decls)
	}
}

func vcLoopHead(loop ast.Stmt, kind, name string, pat ast.Pat, decls map[string]*vcDecl) {
	if kind != "let" && kind != "const" {
		return
	}
	if pat != nil || name == "" {
		if pat != nil {
			vcRefusePat(pat, decls)
		}
		return
	}
	d := decls[name]
	if d == nil {
		d = &vcDecl{}
		decls[name] = d
	}
	d.count++
	d.loopOf = loop
}

// vcRefusePat makes every leaf of a destructuring declaration count twice, so it never qualifies.
func vcRefusePat(p ast.Pat, decls map[string]*vcDecl) {
	for _, n := range patLeafNames(p) {
		d := decls[n]
		if d == nil {
			d = &vcDecl{}
			decls[n] = d
		}
		d.count += 2
	}
}

// vcCounter counts, over the whole subtree, every string equal to a candidate, every *ast.Ident read
// of one, and every write to a head binding inside its own for statement's update clause.
type vcCounter struct {
	cand    map[string]bool
	decls   map[string]*vcDecl
	str     map[string]int
	ident   map[string]int
	upd     map[string]int
	inUpd   []*ast.ForStmt // the for statements whose update clause is being walked
	sawWith bool
	sawEval bool
}

func (c *vcCounter) VisitString(s string) {
	if c.cand[s] {
		c.str[s]++
	}
}

func (c *vcCounter) VisitNode(n any) {
	if n == nil {
		return
	}
	switch t := n.(type) {
	case *ast.WithStmt:
		c.sawWith = true
	case *ast.CallExpr:
		if id, ok := t.Callee.(*ast.Ident); ok && id.Name == "eval" {
			c.sawEval = true
		}
	case *ast.Ident:
		if c.cand[t.Name] {
			c.ident[t.Name]++
		}
	case *ast.AssignExpr:
		c.updWrite(t.Name)
	case *ast.UpdateExpr:
		c.updWrite(t.Name)
	case *ast.ForStmt:
		if t.Init != nil {
			c.VisitNode(t.Init)
		}
		if t.Test != nil {
			c.VisitNode(t.Test)
		}
		if t.Update != nil {
			c.inUpd = append(c.inUpd, t)
			c.VisitNode(t.Update)
			c.inUpd = c.inUpd[:len(c.inUpd)-1]
		}
		c.VisitNode(t.Body)
		return
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(c)
	}
}

// updWrite counts a write of name as allowed when it sits in the update clause of the for statement
// whose head declares name. (The write's own string is counted by VisitString either way.)
func (c *vcCounter) updWrite(name string) {
	if !c.cand[name] {
		return
	}
	d := c.decls[name]
	if d == nil || d.forS == nil {
		return
	}
	for _, f := range c.inUpd {
		if f == d.forS {
			c.upd[name]++
			return
		}
	}
}

// vcClosureCount counts the outermost nested functions of a region that mention a name: lits are
// admissible function literals, bad are function declarations and classes.
type vcClosureCount struct{ lits, bad int }

func vcClosures(region []ast.Stmt, name string, marked map[*ast.FuncLit]bool, mc *vcMentionCache) vcClosureCount {
	f := &vcClosureFinder{name: name, marked: marked, mc: mc}
	for _, s := range region {
		f.VisitNode(s)
	}
	return f.n
}

type vcClosureFinder struct {
	name   string
	marked map[*ast.FuncLit]bool
	mc     *vcMentionCache
	n      vcClosureCount
}

func (f *vcClosureFinder) VisitString(string) {}

func (f *vcClosureFinder) VisitNode(n any) {
	if n == nil {
		return
	}
	switch t := n.(type) {
	case *ast.FuncLit:
		if f.marked[t] {
			break // a splice literal is inlined, not a closure: walk into it as own code
		}
		if f.mc.mentions(t, f.name) {
			f.n.lits++
		}
		return
	case *ast.FuncDecl, *ast.ClassDecl, *ast.ClassExpr:
		if f.mc.mentions(t, f.name) {
			f.n.bad++
		}
		return
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(f)
	}
}

// A vcMentionCache answers whether a nested function's subtree mentions a candidate name: from the
// program's capture index when it numbered the function, else from one walk of it.
type vcMentionCache struct {
	idx  *captureIndex
	cand map[string]bool
	sets map[any]map[string]bool
}

// mentions reports whether any string field of n's subtree equals candidate name.
func (c *vcMentionCache) mentions(n any, name string) bool {
	if r, ok := c.idx.span[n]; ok {
		return c.idx.mentions(r, name)
	}
	set, ok := c.sets[n]
	if !ok {
		m := &vcMention{cand: c.cand, found: map[string]bool{}}
		m.VisitNode(n)
		set = m.found
		c.sets[n] = set
	}
	return set[name]
}

type vcMention struct {
	cand  map[string]bool
	found map[string]bool
}

func (m *vcMention) VisitString(s string) {
	if m.cand[s] {
		m.found[s] = true
	}
}

func (m *vcMention) VisitNode(n any) {
	if n == nil {
		return
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(m)
	}
}
