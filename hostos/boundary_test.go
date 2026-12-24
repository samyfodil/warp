package hostos_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// boundaryPkgs are the packages that reach the system, by import path.
var boundaryPkgs = map[string]bool{
	"os": true, "syscall": true, "golang.org/x/sys/unix": true, "golang.org/x/sys/windows": true,
	"golang.org/x/sys/windows/registry": true, "net": true, "os/exec": true, "os/signal": true, "os/user": true,
	"crypto/rand": true,
}

// boundaryPure are the members of those packages that make no system call: conversions, constants
// built by functions, error helpers, byte-level codecs, and crypto/rand's Int, which reads only the
// reader it is given.
var boundaryPure = map[string]bool{
	"rand.Int":      true,
	"syscall.Errno": true, "syscall.Signal": true, "os.FileMode": true,
	"os.IsExist": true, "os.IsNotExist": true, "os.IsPermission": true, "os.IsTimeout": true, "os.NewSyscallError": true,
	"unix.CmsgSpace": true, "unix.CmsgLen": true, "unix.ByteSliceToString": true, "unix.BytePtrFromString": true,
	"unix.NsecToTimeval": true, "unix.NsecToTimespec": true, "unix.Mkdev": true, "unix.Major": true, "unix.Minor": true,
	"unix.SignalNum": true, "unix.SignalName": true, "unix.ErrnoName": true,
	"syscall.UTF16PtrFromString": true, "syscall.UTF16ToString": true, "syscall.StringToUTF16": true,
	"windows.UTF16PtrFromString": true, "windows.UTF16ToString": true, "windows.Errno": true,
	"net.IPv4": true, "net.IPv4Mask": true, "net.ParseIP": true, "net.IP": true, "net.CIDRMask": true,
	"net.ParseCIDR": true, "net.SplitHostPort": true, "net.JoinHostPort": true, "net.IPMask": true, "net.ParseMAC": true,
}

// boundarySkip are the trees outside the rule: the boundary itself, commands (and every package
// main, a generator's among them), scripts, the packages
// that only tests use, and the engine's own memory (the arena's reservation and the executable code
// mappings), which no program can name. Any directory named gen or testdata is skipped too.
var boundarySkip = []string{"hostos", "cmd", "scripts", "internal/test262", "nodejs/internal/nodetest", "internal/mem",
	"internal/execmem", "internal/codegen/amd64/exec_unix.go", "internal/codegen/amd64/exec_windows.go",
	"internal/codegen/arm64/exec_unix.go", "internal/codegen/arm64/exec_windows.go"}

// boundaryData are members that are data, not calls: the standard streams the embedder's process
// owns, the error values, and names.
func boundaryData(name string) bool {
	switch name {
	case "Stdin", "Stdout", "Stderr", "DevNull", "PathSeparator", "PathListSeparator":
		return true
	}
	return strings.HasPrefix(name, "Mode") || strings.HasPrefix(name, "Sizeof") || strings.HasPrefix(name, "Err")
}

// TestHostBoundary holds library code to docs/57's rule: a call into a package that reaches the
// system, or such a function passed as a value, happens only in hostos. It parses the Go sources of
// both modules; a test binary shipped without them has nothing to scan.
func TestHostBoundary(t *testing.T) {
	root := ".."
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Skip("no Go sources beside the test binary")
	}
	var found []string
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && rel != "." || strings.HasPrefix(d.Name(), "wt-") ||
				d.Name() == "gen" || d.Name() == "testdata" {
				return filepath.SkipDir
			}
			for _, s := range boundarySkip {
				if rel == s {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		for _, s := range boundarySkip {
			if rel == s {
				return nil
			}
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		if f.Name.Name == "main" {
			return nil
		}
		names := map[string]string{} // local name -> short package name
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			if !boundaryPkgs[p] {
				continue
			}
			short := p[strings.LastIndex(p, "/")+1:]
			local := short
			if im.Name != nil {
				local = im.Name.Name
			}
			names[local] = short
		}
		if len(names) == 0 {
			return nil
		}
		ref := func(e ast.Expr) (string, bool) {
			sel, ok := e.(*ast.SelectorExpr)
			if !ok {
				return "", false
			}
			x, ok := sel.X.(*ast.Ident)
			if !ok || names[x.Name] == "" {
				return "", false
			}
			return names[x.Name] + "." + sel.Sel.Name, true
		}
		report := func(n ast.Node, what string) {
			if !boundaryPure[what] {
				found = append(found, fset.Position(n.Pos()).String()+": "+what)
			}
		}
		// A function value: a CamelCase member in a value position (types never are values; the
		// constants are upper case).
		value := func(e ast.Expr) {
			if what, ok := ref(e); ok {
				name := what[strings.IndexByte(what, '.')+1:]
				if len(name) > 1 && unicode.IsUpper(rune(name[0])) && unicode.IsLower(rune(name[1])) && !boundaryData(name) {
					report(e, what)
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if id, ok := n.Fun.(*ast.Ident); ok && (id.Name == "new" || id.Name == "make") {
					return true
				}
				if what, ok := ref(n.Fun); ok {
					report(n, what)
				}
				for _, a := range n.Args {
					value(a)
				}
			case *ast.AssignStmt:
				for _, e := range n.Rhs {
					value(e)
				}
			case *ast.ReturnStmt:
				for _, e := range n.Results {
					value(e)
				}
			case *ast.KeyValueExpr:
				value(n.Value)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(found)
	for _, f := range found {
		t.Error(f)
	}
}
