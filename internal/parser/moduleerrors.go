package parser

import (
	"github.com/samyfodil/warp/internal/ast"
)

// checkModuleEarlyErrors enforces the static (early-error) semantics specific to module code,
// over the top-level statements, as V8 reports them:
//
//   - at the top level of a module function declarations are lexical, so the LexicallyDeclaredNames
//     (let/const/class/function, import locals, an `export default` expression's .default) must be
//     unique and not among the VarDeclaredNames; checkScope, which runs first, finds the rest;
//   - an import may not bind `eval` or `arguments` (module code is strict);
//   - export names must be unique, and a local named export (`export { x }` with no `from`) must name
//     a top-level binding: V8 checks both once the module is read, so they come after the others.
func checkModuleEarlyErrors(body []ast.Stmt) error {
	declared := map[string]bool{} // the names local named exports must resolve to
	vars := map[string]decl{}
	lex := map[string]bool{}
	var lexOrder []decl
	var first error
	noteLex := func(d decl) {
		declared[d.name] = true
		if lex[d.name] {
			first = earlier(first, d.redeclared())
			return
		}
		lex[d.name] = true
		lexOrder = append(lexOrder, d)
	}
	noteLexName := func(name string, pos ast.Pos) { noteLex(nameDecl(name, pos)) }
	noteVar := func(name string, pos ast.Pos) {
		declared[name] = true
		addVar(vars, nameDecl(name, pos))
	}
	noteImport := func(d decl, local ast.Pos) {
		if d.name == "eval" || d.name == "arguments" {
			first = earlier(first, strictBindErr(d.name, local))
		}
		noteLex(d)
	}
	noteDecl := func(s ast.Stmt) {
		switch n := s.(type) {
		case *ast.VarDecl:
			for _, b := range n.Bindings {
				if n.Kind == "var" {
					walkPatternNames(b.Target, noteVar)
				} else {
					walkPatternNames(b.Target, noteLexName)
				}
			}
		case *ast.FuncDecl:
			noteLex(funcDecl(n))
		case *ast.ClassDecl:
			noteLex(classDecl(n))
		}
	}
	for _, s := range body {
		switch n := s.(type) {
		case *ast.VarDecl, *ast.FuncDecl, *ast.ClassDecl:
			noteDecl(n)
		case *ast.ImportDecl:
			// V8 places a default or namespace import from the import keyword through the name.
			if n.Default != "" {
				noteImport(decl{name: n.Default, pos: n.Pos, last: n.DefaultPos}, n.DefaultPos)
			}
			if n.Namespace != "" {
				noteImport(decl{name: n.Namespace, pos: n.Pos, last: n.NamespacePos}, n.NamespacePos)
			}
			for _, sp := range n.Named {
				noteImport(nameDecl(sp.Local, sp.LocalPos), sp.LocalPos)
			}
		case *ast.ExportDecl:
			switch {
			case n.Decl != nil:
				noteDecl(n.Decl)
			case n.Default != nil:
				noteLex(decl{name: ".default", pos: n.Pos, end: n.End})
			}
		}
	}
	for _, d := range lexOrder {
		if v, ok := vars[d.name]; ok {
			first = earlier(first, later(d, v).redeclared())
		}
	}
	if first != nil {
		return first
	}

	exported := map[string]bool{}
	var dup error
	addExport := func(name string, at decl) {
		if exported[name] {
			if dup == nil {
				dup = &earlyError{msg: "Duplicate export of '" + name + "'", pos: at.pos, last: at.last, end: at.end}
			}
			return
		}
		exported[name] = true
	}
	var undefined error
	for _, s := range body {
		ed, ok := s.(*ast.ExportDecl)
		if !ok {
			continue
		}
		switch {
		case ed.IsDefault:
			addExport("default", decl{pos: ed.Pos}) // the default keyword
		case ed.Star && ed.StarAs != "":
			addExport(ed.StarAs, decl{pos: ed.Pos, end: ed.End})
		case ed.Star: // `export * from` adds no fixed name
		case ed.Decl != nil:
			for _, name := range declaredNames(ed.Decl) {
				addExport(name, decl{pos: ed.Pos, end: ed.End})
			}
		default: // export { ... } [from ...]
			for _, sp := range ed.Named {
				at := decl{pos: sp.Pos, end: sp.End}
				addExport(sp.Exported, at)
				if ed.Source == "" && !declared[sp.Local] && undefined == nil {
					undefined = &earlyError{msg: "Export '" + sp.Local + "' is not defined in module", pos: at.pos, end: at.end}
				}
			}
		}
	}
	if dup != nil {
		return dup
	}
	return undefined
}

// declaredNames returns the names bound by a top-level declaration (var/let/const/function/class).
func declaredNames(d ast.Stmt) []string {
	switch n := d.(type) {
	case *ast.VarDecl:
		var names []string
		for _, b := range n.Bindings {
			walkPatternNames(b.Target, func(name string, _ ast.Pos) { names = append(names, name) })
		}
		return names
	case *ast.FuncDecl:
		return []string{n.Name}
	case *ast.ClassDecl:
		return []string{n.Name}
	}
	return nil
}
