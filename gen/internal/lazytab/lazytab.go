// Package lazytab rewrites a generated table file so its maps are built on first use: Go builds a
// package-level map literal when the program starts, whether it is ever read or not.
package lazytab

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"sort"
)

// Rewrite turns each top-level `var name = map[K]V{...}` of src into
// `var name = sync.OnceValue(func() map[K]V { return map[K]V{...} })` and formats the result;
// readers call name() for the map.
func Rewrite(src []byte) ([]byte, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	type edit struct {
		at   int
		text string
	}
	var edits []edit
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, s := range gd.Specs {
			vs := s.(*ast.ValueSpec)
			if len(vs.Values) != 1 {
				continue
			}
			lit, ok := vs.Values[0].(*ast.CompositeLit)
			if !ok {
				continue
			}
			if _, ok := lit.Type.(*ast.MapType); !ok {
				continue
			}
			typ := string(src[fset.Position(lit.Type.Pos()).Offset:fset.Position(lit.Type.End()).Offset])
			edits = append(edits, edit{fset.Position(lit.Pos()).Offset, "sync.OnceValue(func() " + typ + " { return "},
				edit{fset.Position(lit.End()).Offset, " })"})
		}
	}
	if len(edits) == 0 {
		return format.Source(src)
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].at < edits[j].at })
	var out bytes.Buffer
	pos := 0
	for _, e := range edits {
		out.Write(src[pos:e.at])
		out.WriteString(e.text)
		pos = e.at
	}
	out.Write(src[pos:])
	res := out.Bytes()
	for _, im := range f.Imports {
		if im.Path.Value == `"sync"` {
			return format.Source(res)
		}
	}
	// A second import declaration is valid Go: this one goes right after the package clause.
	pkgEnd := fset.Position(f.Name.End()).Offset
	res = append(append(append([]byte{}, res[:pkgEnd]...), []byte("\n\nimport \"sync\"\n")...), res[pkgEnd:]...)
	return format.Source(res)
}
