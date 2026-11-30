package require

import (
	"unicode/utf16"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser"
)

// Request is one module request in a file's source: Import for a static import, a re-export or an
// import() (resolved as an ES module request), else a require().
type Request struct {
	Spec   string
	Import bool
}

// Requests are the module requests of a file's source that a build can follow (docs/61): the
// sources of its static imports and re-exports (module only), and every import() and require()
// whose argument is a string literal. dynamic counts the import() and require() calls whose argument
// is not one, which only an explicit include can cover.
func Requests(name, src string, module bool) (reqs []Request, dynamic int, err error) {
	var prog *ast.Program
	if module {
		prog, err = parser.ParseModule(name, src)
	} else {
		prog, err = parser.ParseWrapped(name, src, CJSParams, 0)
	}
	if err != nil {
		return nil, 0, err
	}
	w := &requestWalker{seen: map[Request]bool{}}
	for _, s := range prog.Body {
		w.VisitNode(s)
	}
	return w.reqs, w.dynamic, nil
}

type requestWalker struct {
	reqs    []Request
	seen    map[Request]bool
	dynamic int
}

func (w *requestWalker) add(spec string, imp bool) {
	q := Request{spec, imp}
	if spec != "" && !w.seen[q] {
		w.seen[q] = true
		w.reqs = append(w.reqs, q)
	}
}

func literal(e ast.Expr) (string, bool) {
	if s, ok := e.(*ast.StringLit); ok {
		return string(utf16.Decode(s.Value)), true
	}
	return "", false
}

func (w *requestWalker) VisitString(string) {}

func (w *requestWalker) VisitNode(child any) {
	switch n := child.(type) {
	case *ast.ImportDecl:
		w.add(n.Source, true)
	case *ast.ExportDecl:
		w.add(n.Source, true)
	case *ast.ImportCall:
		if s, ok := literal(n.Arg); ok {
			w.add(s, true)
		} else {
			w.dynamic++
		}
	case *ast.CallExpr:
		if id, ok := n.Callee.(*ast.Ident); ok && id.Name == "require" && len(n.Args) == 1 {
			if s, ok := literal(n.Args[0]); ok {
				w.add(s, false)
			} else {
				w.dynamic++
			}
		}
	}
	if node, ok := child.(ast.Node); ok {
		node.WalkChildren(w)
	}
}
