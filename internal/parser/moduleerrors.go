package parser

import (
	"fmt"

	"github.com/samyfodil/warp/internal/ast"
)

// checkModuleEarlyErrors enforces the static (early-error) semantics specific to module code,
// over the top-level statements:
//
//   - export names must be unique (no duplicate `export`s of the same name);
//   - a local named export (`export { x }` with no `from`) must name a top-level binding;
//   - an import may not bind `eval` or `arguments` (module code is strict).
//
// These are SyntaxErrors the lenient grammar accepts.
func checkModuleEarlyErrors(body []ast.Stmt) error {
	exported := map[string]bool{}
	addExport := func(name string) error {
		if exported[name] {
			return fmt.Errorf("SyntaxError: duplicate export name '%s'", name)
		}
		exported[name] = true
		return nil
	}

	// Top-level declared names: var/let/const/function/class bindings plus import locals. Local
	// named exports must resolve to one of these.
	declared := map[string]bool{}
	noteDeclared := func(d ast.Stmt) {
		for _, n := range declaredNames(d) {
			declared[n] = true
		}
	}
	// At a module's top level, function declarations are lexically scoped. So the module
	// LexicallyDeclaredNames (let/const/class/function + import locals) must be unique and must
	// not also appear among the VarDeclaredNames (`var`). In a script, function declarations are
	// var-scoped and freely redeclarable, so checkScope is laxer — these are module-only errors.
	varNames := map[string]bool{}
	lexNames := map[string]bool{}
	noteLex := func(name string) error {
		if lexNames[name] {
			return fmt.Errorf("SyntaxError: Identifier %q has already been declared", name)
		}
		lexNames[name] = true
		return nil
	}
	for _, s := range body {
		switch n := s.(type) {
		case *ast.VarDecl:
			noteDeclared(n)
			for _, nm := range declaredNames(n) {
				if n.Kind == "var" {
					varNames[nm] = true
				} else if err := noteLex(nm); err != nil {
					return err
				}
			}
		case *ast.FuncDecl:
			declared[n.Name] = true
			if err := noteLex(n.Name); err != nil {
				return err
			}
		case *ast.ClassDecl:
			declared[n.Name] = true
			if err := noteLex(n.Name); err != nil {
				return err
			}
		case *ast.ImportDecl:
			if n.Default != "" {
				declared[n.Default] = true
				if err := badStrictImport(n.Default); err != nil {
					return err
				}
				if err := noteLex(n.Default); err != nil {
					return err
				}
			}
			if n.Namespace != "" {
				declared[n.Namespace] = true
				if err := badStrictImport(n.Namespace); err != nil {
					return err
				}
				if err := noteLex(n.Namespace); err != nil {
					return err
				}
			}
			for _, sp := range n.Named {
				declared[sp.Local] = true
				if err := badStrictImport(sp.Local); err != nil {
					return err
				}
				if err := noteLex(sp.Local); err != nil {
					return err
				}
			}
		case *ast.ExportDecl:
			if n.Decl != nil {
				noteDeclared(n.Decl)
				switch d := n.Decl.(type) {
				case *ast.VarDecl:
					for _, nm := range declaredNames(d) {
						if d.Kind == "var" {
							varNames[nm] = true
						} else if err := noteLex(nm); err != nil {
							return err
						}
					}
				case *ast.FuncDecl:
					if err := noteLex(d.Name); err != nil {
						return err
					}
				case *ast.ClassDecl:
					if err := noteLex(d.Name); err != nil {
						return err
					}
				}
			}
		}
	}
	for nm := range lexNames {
		if varNames[nm] {
			return fmt.Errorf("SyntaxError: Identifier %q has already been declared", nm)
		}
	}

	// Second pass: register export names (detecting duplicates) and validate local exports.
	var localExportNames []string // local export specifiers whose source binding must exist
	for _, s := range body {
		ed, ok := s.(*ast.ExportDecl)
		if !ok {
			continue
		}
		switch {
		case ed.IsDefault:
			if err := addExport("default"); err != nil {
				return err
			}
		case ed.Star && ed.StarAs != "":
			if err := addExport(ed.StarAs); err != nil {
				return err
			}
		case ed.Star: // `export * from` adds no fixed name
		case ed.Decl != nil:
			for _, name := range declaredNames(ed.Decl) {
				if err := addExport(name); err != nil {
					return err
				}
			}
		default: // export { ... } [from ...]
			for _, sp := range ed.Named {
				if err := addExport(sp.Exported); err != nil {
					return err
				}
				if ed.Source == "" { // a local export: its local name must be declared
					localExportNames = append(localExportNames, sp.Local)
				}
			}
		}
	}
	for _, name := range localExportNames {
		if !declared[name] {
			return fmt.Errorf("SyntaxError: export '%s' is not defined in module", name)
		}
	}
	return nil
}

// badStrictImport rejects an import that binds eval or arguments (illegal in strict code).
func badStrictImport(local string) error {
	if local == "eval" || local == "arguments" {
		return fmt.Errorf("SyntaxError: cannot bind '%s' in an import", local)
	}
	return nil
}

// declaredNames returns the names bound by a top-level declaration (var/let/const/function/class).
func declaredNames(d ast.Stmt) []string {
	switch n := d.(type) {
	case *ast.VarDecl:
		var names []string
		for _, b := range n.Bindings {
			walkPatternNames(b.Target, func(name string) { names = append(names, name) })
		}
		return names
	case *ast.FuncDecl:
		return []string{n.Name}
	case *ast.ClassDecl:
		return []string{n.Name}
	}
	return nil
}
