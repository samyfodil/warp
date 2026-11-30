package compiler

import (
	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
)

// Capacity reservation for an empty array literal that a loop is about to push onto.
//
//	var a = [];
//	for (...) { a.push(x); }
//
// An empty literal is born with no element capacity, so the pushes grow its elements cell
// 0 -> 4 -> 8 -> ...: a fresh cell, a copy of the live slots and a hole fill at each step. When the
// literal is the initializer of a name (`var|let|const name = []`, or the statement `name = []`) and
// the next loop in the same statement list calls `name.push(...)` inside a loop, the literal is
// compiled to OpNewArrayRes, which births the cell with bytecode.MaxArrayReserve spare slots instead
// (vm.newArrayReserve, compile.lowerNewArray). The first pushes then land in capacity that is already
// there.
//
// Nothing about this is a proof, and nothing needs one: capacity is invisible to JS (`length`, the
// elements and every observable step are those of `[]`), so a misprediction costs at most the spare
// slots of one array, which the runtime also declines near the memory cap. The pass looks only at
// the statement list the literal sits in and at the first statement after it that holds a loop, so it
// is linear in the list, and it never looks into a nested function or class.
var enableArrayReserve = true

// SetArrayReserveForTest is the ablation knob for the empty-literal capacity reservation.
func SetArrayReserveForTest(v bool) (restore func()) {
	old := enableArrayReserve
	enableArrayReserve = v
	return func() { enableArrayReserve = old }
}

// markArrayReserves records, for one statement list, every empty literal `[]` bound to a name whose
// next loop-holding statement pushes onto that name (fc.arrayReserve, read when the literal compiles).
func (fc *funcCompiler) markArrayReserves(stmts []ast.Stmt) {
	if !enableArrayReserve {
		return
	}
	next := -1 // index of the first statement after the current one that holds a loop
	var pushed map[string]bool
	for k, st := range stmts {
		births := emptyArrayBirths(st)
		if len(births) == 0 {
			continue
		}
		if next <= k {
			next = -1
			for j := k + 1; j < len(stmts); j++ {
				if names, hasLoop := loopPushes(stmts[j]); hasLoop {
					next, pushed = j, names
					break
				}
			}
			if next < 0 {
				return // no loop after this statement, so none after any later one either
			}
		}
		for _, b := range births {
			if pushed[b.name] {
				if fc.arrayReserve == nil {
					fc.arrayReserve = map[*ast.ArrayLit]uint16{}
				}
				fc.arrayReserve[b.lit] = bytecode.MaxArrayReserve
			}
		}
	}
}

// arrayBirth is one empty literal bound to a name by its statement.
type arrayBirth struct {
	name string
	lit  *ast.ArrayLit
}

// emptyArrayBirths returns the `name = []` bindings a statement makes: the plain-name declarators of a
// var/let/const declaration whose initializer is an empty literal, or a plain assignment statement of
// one.
func emptyArrayBirths(st ast.Stmt) []arrayBirth {
	empty := func(e ast.Expr) *ast.ArrayLit {
		if lit, ok := e.(*ast.ArrayLit); ok && len(lit.Elems) == 0 {
			return lit
		}
		return nil
	}
	var out []arrayBirth
	switch s := st.(type) {
	case *ast.VarDecl:
		for _, b := range s.Bindings {
			if p, ok := b.Target.(*ast.IdentPat); ok {
				if lit := empty(b.Init); lit != nil {
					out = append(out, arrayBirth{p.Name, lit})
				}
			}
		}
	case *ast.ExprStmt:
		if as, ok := s.X.(*ast.AssignExpr); ok && as.Name != "" && as.CompoundRead == nil {
			if lit := empty(as.Value); lit != nil {
				out = append(out, arrayBirth{as.Name, lit})
			}
		}
	}
	return out
}

// loopPushes walks one statement (not into a nested function or class) and reports whether it holds
// a loop, and the names `name.push(...)` is called on inside one.
func loopPushes(st ast.Stmt) (map[string]bool, bool) {
	w := &pushLoopWalker{}
	w.VisitNode(st)
	return w.names, w.sawLoop
}

type pushLoopWalker struct {
	depth   int // loops entered on the current path
	sawLoop bool
	names   map[string]bool
}

func (w *pushLoopWalker) VisitString(string) {}

func (w *pushLoopWalker) VisitNode(child any) {
	if child == nil {
		return
	}
	switch n := child.(type) {
	case *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		return // another function's loops and pushes
	case *ast.ForStmt, *ast.WhileStmt, *ast.DoWhileStmt, *ast.ForOfStmt, *ast.ForInStmt:
		w.sawLoop = true
		w.depth++
		n.(walkable).WalkChildren(w)
		w.depth--
		return
	case *ast.CallExpr:
		if m, ok := n.Callee.(*ast.MemberExpr); ok && w.depth > 0 && !n.Optional && len(n.Args) > 0 &&
			!m.Computed && !m.Optional && m.Key == "push" {
			if id, ok := m.Obj.(*ast.Ident); ok {
				if w.names == nil {
					w.names = map[string]bool{}
				}
				w.names[id.Name] = true
			}
		}
	}
	if n, ok := child.(walkable); ok {
		n.WalkChildren(w)
	}
}
