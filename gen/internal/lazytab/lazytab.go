// Package lazytab rewrites a generated table file so its maps are built on first use: Go builds a
// package-level map literal when the program starts, whether it is ever read or not.
package lazytab

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"slices"
	"sort"
	"strconv"
)

// Rewrite turns each top-level `var name = map[K]V{...}` of src into
// `var name = sync.OnceValue(func() map[K]V { return map[K]V{...} })` and formats the result;
// readers call name() for the map. A map[string]*T named in perKey, a table of per-locale data,
// instead becomes `var name = cldrTable[T]{keys: []string{...}, build: func(tag string) *T { switch
// tag { ... } }}`, whose entries are built one key at a time and whose keys are listed sorted;
// readers call name.get(key).
func Rewrite(src []byte, perKey ...string) ([]byte, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	type edit struct {
		at, end int
		text    string
	}
	keyed := map[string]bool{}
	for _, n := range perKey {
		keyed[n] = true
	}
	off := func(p token.Pos) int { return fset.Position(p).Offset }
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
			if name := vs.Names[0].Name; keyed[name] {
				delete(keyed, name)
				star, ok := lit.Type.(*ast.MapType).Value.(*ast.StarExpr)
				if !ok {
					return nil, fmt.Errorf("lazytab: %s is not a map of pointers", name)
				}
				elem := string(src[off(star.X.Pos()):off(star.X.End())])
				var keys []string
				for _, e := range lit.Elts {
					kv := e.(*ast.KeyValueExpr)
					k, err := strconv.Unquote(string(src[off(kv.Key.Pos()):off(kv.Key.End())]))
					if err != nil {
						return nil, fmt.Errorf("lazytab: %s has a key that is not a string literal", name)
					}
					keys = append(keys, k)
				}
				slices.Sort(keys)
				var b bytes.Buffer
				fmt.Fprintf(&b, "cldrTable[%s]{keys: []string{", elem)
				for i, k := range keys {
					if i%12 == 0 {
						b.WriteString("\n\t")
					} else {
						b.WriteString(" ")
					}
					b.WriteString(strconv.Quote(k) + ",")
				}
				fmt.Fprintf(&b, "\n}, build: func(tag string) *%s {\n\tswitch tag {\n", elem)
				for _, e := range lit.Elts {
					kv := e.(*ast.KeyValueExpr)
					fmt.Fprintf(&b, "\tcase %s:\n\t\treturn &%s%s\n", src[off(kv.Key.Pos()):off(kv.Key.End())], elem, src[off(kv.Value.Pos()):off(kv.Value.End())])
				}
				b.WriteString("\t}\n\treturn nil\n}}")
				edits = append(edits, edit{off(lit.Pos()), off(lit.End()), b.String()})
				continue
			}
			typ := string(src[off(lit.Type.Pos()):off(lit.Type.End())])
			edits = append(edits, edit{off(lit.Pos()), off(lit.Pos()), "sync.OnceValue(func() " + typ + " { return "},
				edit{off(lit.End()), off(lit.End()), " })"})
		}
	}
	for name := range keyed {
		return nil, fmt.Errorf("lazytab: no table %s", name)
	}
	if len(edits) == 0 {
		return format.Source(src)
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].at < edits[j].at })
	var out bytes.Buffer
	pos := 0
	needSync := false
	for _, e := range edits {
		out.Write(src[pos:e.at])
		out.WriteString(e.text)
		pos = e.end
		needSync = needSync || e.at == e.end
	}
	out.Write(src[pos:])
	res := out.Bytes()
	if !needSync {
		return format.Source(res)
	}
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
