package runtime

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestPosixSigsAgree checks each posix function registered with literal arguments against
// CPython's parser for it (cpythonSigs): posixFn's and pidCall's counts against its positional
// range, posixKw's names against its parameters. A registration that disagrees runs only the
// calls CPython's check and its own both let through.
func TestPosixSigsAgree(t *testing.T) {
	// It parses this package's Go sources: a test binary shipped to a box without the tree (the a1
	// gate's) has nothing to scan.
	if _, err := os.Stat("posix.go"); err != nil {
		t.Skip("no Go sources beside the test binary")
	}
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	seen := 0
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) < 2 {
				return true
			}
			fn, ok := call.Fun.(*ast.Ident)
			if !ok || fn.Name != "posixFn" && fn.Name != "posixKw" && fn.Name != "pidCall" {
				return true
			}
			name, ok := strLit(call.Args[0])
			if !ok {
				return true
			}
			s, ok := cpythonSigs["posix."+name]
			if !ok {
				return true
			}
			seen++
			at := fset.Position(call.Pos())
			switch fn.Name {
			case "posixFn", "pidCall":
				lo, ok1 := intLit(call.Args[1])
				hi, ok2 := lo, ok1
				if fn.Name == "posixFn" {
					hi, ok2 = intLit(call.Args[2])
				}
				if ok1 && ok2 && (lo != s.minpos || hi != s.maxpos || s.minkw != 0) {
					t.Errorf("%s: %s takes %d to %d arguments; CPython's %d to %d (%d keyword-only required)", at, name, lo, hi, s.minpos, s.maxpos, s.minkw)
				}
			case "posixKw":
				lit, ok := call.Args[1].(*ast.CompositeLit)
				if !ok {
					return true
				}
				var names []string
				for _, e := range lit.Elts {
					if v, ok := strLit(e); ok {
						names = append(names, v)
					}
				}
				if len(names) != s.posonly+len(s.keywords) || !slices.Equal(names[s.posonly:], s.keywords) {
					t.Errorf("%s: %s names %v; CPython's parameters are %d positional-only and %v", at, name, names, s.posonly, s.keywords)
				}
			}
			return true
		})
	}
	if seen < 50 {
		t.Fatalf("found %d posix registrations; the Go sources are not where the test runs?", seen)
	}
}

func strLit(e ast.Expr) (string, bool) {
	b, ok := e.(*ast.BasicLit)
	if !ok || b.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(b.Value)
	return s, err == nil
}

func intLit(e ast.Expr) (int, bool) {
	b, ok := e.(*ast.BasicLit)
	if !ok || b.Kind != token.INT {
		return 0, false
	}
	n, err := strconv.Atoi(b.Value)
	return n, err == nil
}
