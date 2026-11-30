package compiler

import "github.com/samyfodil/warp/internal/ast"

// prewrittenVars returns the function-scope var slots in [from, fc.blockLexBase) that the body's
// statements write before anything can read them, so the prologue need not set them to undefined: a
// fresh frame's window holds no reference, and the first read follows the write.
//
// A candidate is a plain var no nested function or class mentions (caps, taken before any closure
// splice, so a spliced body's reads count) and no top-level function declaration names (hoisted
// before the body runs). Only this function's own code then reads it, so the top-level statements are
// taken in order: a `var x = e` declarator, an `x = e` statement (or a comma list of them) and a for
// statement's `var` head write x after e, which retires every candidate e mentions (e may read it
// unwritten); every other statement retires the candidates it mentions. A candidate written while
// still unretired needs no undefined. Top-level statements run in order and none is jumped back to.
// Nested functions and classes are not walked (caps holds their names), so each node of the body is
// walked once, by its innermost function.
func (fc *funcCompiler) prewrittenVars(body []ast.Stmt, caps *captureSet, from uint16, lexSlot []bool) map[uint16]bool {
	if caps == nil {
		return nil
	}
	hoisted := map[string]bool{}
	for _, s := range body {
		if fd, ok := s.(*ast.FuncDecl); ok {
			hoisted[fd.Name] = true
		}
	}
	m := &pendingMention{pending: map[string]bool{}}
	for name, slot := range fc.locals {
		if slot >= from && slot < fc.blockLexBase && !lexSlot[slot] && !hoisted[name] && !caps.has(name) {
			m.pending[name] = true
		}
	}
	if len(m.pending) == 0 {
		return nil
	}
	var written map[uint16]bool
	write := func(name string, rhs ast.Expr) {
		m.retire(rhs)
		if m.pending[name] {
			delete(m.pending, name)
			if written == nil {
				written = map[uint16]bool{}
			}
			written[fc.locals[name]] = true
		}
	}
	assigns := func(x ast.Expr) []*ast.AssignExpr {
		if as, ok := x.(*ast.AssignExpr); ok && as.Name != "" && as.CompoundRead == nil {
			return []*ast.AssignExpr{as}
		}
		seq, ok := x.(*ast.SeqExpr)
		if !ok {
			return nil
		}
		out := make([]*ast.AssignExpr, 0, len(seq.Exprs))
		for _, e := range seq.Exprs {
			as, ok := e.(*ast.AssignExpr)
			if !ok || as.Name == "" || as.CompoundRead != nil {
				return nil
			}
			out = append(out, as)
		}
		return out
	}
	for _, s := range body {
		if len(m.pending) == 0 {
			break
		}
		switch st := s.(type) {
		case *ast.VarDecl:
			if st.Kind == "var" && simpleBindings(st.Bindings) {
				for _, b := range st.Bindings {
					if b.Init != nil {
						write(b.Target.(*ast.IdentPat).Name, b.Init)
					}
				}
				continue
			}
		case *ast.ExprStmt:
			if as := assigns(st.X); as != nil {
				for _, a := range as {
					write(a.Name, a.Value)
				}
				continue
			}
		case *ast.ForStmt:
			// The head's var declarators run once, before the test, the update and the body.
			if vd, ok := st.Init.(*ast.VarDecl); ok && vd.Kind == "var" && simpleBindings(vd.Bindings) {
				for _, b := range vd.Bindings {
					if b.Init != nil {
						write(b.Target.(*ast.IdentPat).Name, b.Init)
					}
				}
				m.retire(st.Test)
				m.retire(st.Update)
				m.retire(st.Body)
				continue
			}
		}
		m.retire(s)
	}
	return written
}

// simpleBindings reports whether every binding of a declaration is a plain name.
func simpleBindings(bs []ast.Binding) bool {
	for _, b := range bs {
		if _, ok := b.Target.(*ast.IdentPat); !ok {
			return false
		}
	}
	return true
}

// A pendingMention retires the pending names a subtree mentions: every string field counts, property
// keys and literals included, so it never finds less than a real read. Nested functions and classes
// are skipped (their names are in the capture set); a function declaration's own name counts.
type pendingMention struct {
	pending map[string]bool
}

func (m *pendingMention) retire(n any) {
	if n != nil {
		m.VisitNode(n)
	}
}

func (m *pendingMention) VisitNode(n any) {
	switch t := n.(type) {
	case nil, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		return
	case *ast.FuncDecl:
		delete(m.pending, t.Name)
		return
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(m)
	}
}

func (m *pendingMention) VisitString(s string) {
	delete(m.pending, s)
}
