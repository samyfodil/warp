package parser

import (
	"errors"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/ast"
)

func TestParseModuleImportForms(t *testing.T) {
	cases := []struct {
		src       string
		default_  string
		namespace string
		named     int
		source    string
	}{
		{`import "m.js";`, "", "", 0, "m.js"},
		{`import d from "m.js";`, "d", "", 0, "m.js"},
		{`import * as ns from "m.js";`, "", "ns", 0, "m.js"},
		{`import { a, b as c } from "m.js";`, "", "", 2, "m.js"},
		{`import d, { a } from "m.js";`, "d", "", 1, "m.js"},
		{`import d, * as ns from "m.js";`, "d", "ns", 0, "m.js"},
		{`import {} from "m.js";`, "", "", 0, "m.js"},
	}
	for _, c := range cases {
		prog, err := ParseModule("t.js", c.src)
		if err != nil {
			t.Errorf("ParseModule(%q): %v", c.src, err)
			continue
		}
		id, ok := prog.Body[0].(*ast.ImportDecl)
		if !ok {
			t.Errorf("%q: got %T, want *ast.ImportDecl", c.src, prog.Body[0])
			continue
		}
		if id.Default != c.default_ || id.Namespace != c.namespace || len(id.Named) != c.named || id.Source != c.source {
			t.Errorf("%q: got %+v", c.src, id)
		}
	}
}

func TestParseModuleExportForms(t *testing.T) {
	mustExport := func(src string) *ast.ExportDecl {
		prog, err := ParseModule("t.js", src)
		if err != nil {
			t.Fatalf("ParseModule(%q): %v", src, err)
		}
		ed, ok := prog.Body[0].(*ast.ExportDecl)
		if !ok {
			t.Fatalf("%q: got %T, want *ast.ExportDecl", src, prog.Body[0])
		}
		return ed
	}
	if ed := mustExport(`export const x = 1, y = 2;`); ed.Decl == nil || ed.IsDefault {
		t.Error("export const: want a non-default Decl")
	}
	if ed := mustExport(`export function f() {}`); ed.Decl == nil {
		t.Error("export function: want Decl")
	}
	if ed := mustExport(`export class C {}`); ed.Decl == nil {
		t.Error("export class: want Decl")
	}
	if ed := mustExport(`export default function g() {}`); !ed.IsDefault || ed.Decl == nil {
		t.Error("export default function: want default Decl")
	}
	if ed := mustExport(`export default function () {}`); !ed.IsDefault {
		t.Error("anonymous export default function: want default")
	}
	if ed := mustExport(`export default class {}`); !ed.IsDefault {
		t.Error("anonymous export default class: want default")
	}
	if ed := mustExport(`export default 1 + 2;`); !ed.IsDefault || ed.Default == nil {
		t.Error("export default expr: want Default expr")
	}
	{
		prog, err := ParseModule("t.js", `var a, b; export { a, b as c };`)
		if err != nil {
			t.Fatalf("export named: %v", err)
		}
		ed, ok := prog.Body[1].(*ast.ExportDecl)
		if !ok || len(ed.Named) != 2 || ed.Source != "" {
			t.Errorf("export named: got %T %+v", prog.Body[1], prog.Body[1])
		}
	}
	if ed := mustExport(`export { a } from "m.js";`); len(ed.Named) != 1 || ed.Source != "m.js" {
		t.Errorf("re-export named: got %+v", ed)
	}
	if ed := mustExport(`export * from "m.js";`); !ed.Star || ed.StarAs != "" || ed.Source != "m.js" {
		t.Errorf("export *: got %+v", ed)
	}
	if ed := mustExport(`export * as ns from "m.js";`); !ed.Star || ed.StarAs != "ns" {
		t.Errorf("export * as ns: got %+v", ed)
	}
	// anonymous default function/class get the synthetic "*default*" local name
	if ed := mustExport(`export default function () {}`); ed.Decl != nil {
		if fd, ok := ed.Decl.(*ast.FuncDecl); !ok || fd.Name != "*default*" {
			t.Errorf("anonymous default function local name: %+v", ed.Decl)
		}
	}
}

func TestParseModuleDynamicImportAndMeta(t *testing.T) {
	for _, src := range []string{
		`var p = import("m.js");`,
		`import("m.js").then(x => x);`,
		`var m = import.meta;`,
		`var u = import.meta.url;`,
	} {
		if _, err := ParseModule("t.js", src); err != nil {
			t.Errorf("ParseModule(%q): %v", src, err)
		}
	}
	// Dynamic import and import.meta also parse in a script (Parse, not ParseModule).
	if _, err := Parse("t.js", `import("m.js");`); err != nil {
		t.Errorf("script dynamic import: %v", err)
	}
}

// TestParseSourcePhaseImport covers `import.source(...)` and the `import source x from "m"`
// declaration, including the contextual-keyword ambiguity: `source` is itself a legal ImportedBinding,
// so `import source from "m"` is a plain DEFAULT import of a binding named `source`, and only a
// declaration with a further binding after it is source-phase.
func TestParseSourcePhaseImport(t *testing.T) {
	// import.source() is an expression, legal in script code as well as module code (unlike import.meta).
	for _, src := range []string{
		`import.source('m.js');`,
		`import.source('m.js', {});`,
		`import.source('m.js').catch(e => e);`,
		`var f = () => import.source('m.js');`,
	} {
		if _, err := ParseModule("t.js", src); err != nil {
			t.Errorf("ParseModule(%q): %v", src, err)
		}
		if _, err := Parse("t.js", src); err != nil {
			t.Errorf("Parse(%q): %v", src, err)
		}
	}
	// Bare `import.source` (no call) has no production.
	if _, err := ParseModule("t.js", `var s = import.source;`); err == nil {
		t.Errorf("ParseModule(`var s = import.source;`): want a SyntaxError, got none")
	}
	for _, tc := range []struct {
		src   string
		local string
		phase ast.ImportPhase
	}{
		{`import source x from "m.js";`, "x", ast.PhaseSource},
		{`import source source from "m.js";`, "source", ast.PhaseSource},
		{`import source from from "m.js";`, "from", ast.PhaseSource},
		{"import\n\n source\n\n y from 'm.js';", "y", ast.PhaseSource},
		{`import source from "m.js";`, "source", ast.PhaseEvaluation},        // a DEFAULT import named `source`
		{`import from from "m.js";`, "from", ast.PhaseEvaluation},            // a DEFAULT import named `from`
		{`import source, { x } from "m.js";`, "source", ast.PhaseEvaluation}, // default `source` + named imports
		{`import source, * as ns from "m.js";`, "source", ast.PhaseEvaluation},
	} {
		prog, err := ParseModule("t.js", tc.src)
		if err != nil {
			t.Errorf("ParseModule(%q): %v", tc.src, err)
			continue
		}
		decl, ok := prog.Body[0].(*ast.ImportDecl)
		if !ok {
			t.Errorf("ParseModule(%q): body[0] is %T, want *ast.ImportDecl", tc.src, prog.Body[0])
			continue
		}
		if decl.Phase != tc.phase || decl.Default != tc.local {
			t.Errorf("ParseModule(%q): Phase=%v Default=%q, want %v %q",
				tc.src, decl.Phase, decl.Default, tc.phase, tc.local)
		}
	}
}

// TestParseDeferPhaseImport covers `import.defer(...)` and the `import defer * as ns from "m"`
// declaration. `defer` is a contextual keyword and a legal ImportedBinding, but the deferred form
// admits only a NameSpaceImport, so a following `*` decides between the two readings outright — and
// every other spelling after `defer` must be a SyntaxError.
func TestParseDeferPhaseImport(t *testing.T) {
	// import.defer() is an expression, legal in script code as well as module code (like import.source).
	for _, src := range []string{
		`import.defer('m.js');`,
		`import.defer('m.js', {});`,
		`import.defer('m.js').then(ns => ns);`,
		`var f = () => import.defer('m.js');`,
	} {
		if _, err := ParseModule("t.js", src); err != nil {
			t.Errorf("ParseModule(%q): %v", src, err)
		}
		if _, err := Parse("t.js", src); err != nil {
			t.Errorf("Parse(%q): %v", src, err)
		}
	}
	// Bare `import.defer` (no call) has no production, and ImportCall is a CallExpression.
	for _, src := range []string{
		`var s = import.defer;`,
		`new import.defer('m.js');`,
		`import.defer();`,
		`import.defer(...['m.js']);`,
	} {
		if _, err := ParseModule("t.js", src); err == nil {
			t.Errorf("ParseModule(%q): want a SyntaxError, got none", src)
		}
	}
	for _, tc := range []struct {
		src   string
		ns    string
		local string
		phase ast.ImportPhase
	}{
		{`import defer * as ns from "m.js";`, "ns", "", ast.PhaseDefer},
		{`import defer * as defer from "m.js";`, "defer", "", ast.PhaseDefer},
		{"import\n\n defer\n\n * as ns from 'm.js';", "ns", "", ast.PhaseDefer},
		{`import defer from "m.js";`, "", "defer", ast.PhaseEvaluation},        // a DEFAULT import named `defer`
		{`import defer, { x } from "m.js";`, "", "defer", ast.PhaseEvaluation}, // default `defer` + named imports
		{`import defer, * as ns from "m.js";`, "ns", "defer", ast.PhaseEvaluation},
	} {
		prog, err := ParseModule("t.js", tc.src)
		if err != nil {
			t.Errorf("ParseModule(%q): %v", tc.src, err)
			continue
		}
		decl, ok := prog.Body[0].(*ast.ImportDecl)
		if !ok {
			t.Errorf("ParseModule(%q): body[0] is %T, want *ast.ImportDecl", tc.src, prog.Body[0])
			continue
		}
		if decl.Phase != tc.phase || decl.Namespace != tc.ns || decl.Default != tc.local {
			t.Errorf("ParseModule(%q): Phase=%v Namespace=%q Default=%q, want %v %q %q",
				tc.src, decl.Phase, decl.Namespace, decl.Default, tc.phase, tc.ns, tc.local)
		}
	}
	// `defer` only introduces the defer phase before a NameSpaceImport; everything else is a
	// SyntaxError, because `defer` then reads as an ImportedDefaultBinding the FromClause rejects.
	for _, src := range []string{
		`import defer x from "m.js";`,
		`import defer x, * as ns from "m.js";`,
		`import defer { default as x } from "m.js";`,
		`import defer as ns from "m.js";`,
		`import x, defer * as ns from "m.js";`,
		`export defer * as ns from "m.js";`,
	} {
		if _, err := ParseModule("t.js", src); err == nil {
			t.Errorf("ParseModule(%q): want a SyntaxError, got none", src)
		}
	}
}

// A missing or escaped `from` or `as` is V8's ExpectContextualKeyword's error, as node 23 reports
// it: the token in its place as an unexpected one, or the keyword's escapes, over its token.
func TestParseModuleContextualKeywords(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`import x y from "m.js";`, "Line 1:10 Unexpected identifier 'y'"},
		{`import * x from "m.js";`, "Line 1:10 Unexpected identifier 'x'"},
		{`import x \u0066rom "m.js";`, "Line 1:10 'from' must not contain escaped characters"},
		{`import * \u0061s x from "m.js";`, "Line 1:10 'as' must not contain escaped characters"},
	} {
		_, err := ParseModule("t.js", c.src)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("ParseModule(%q): %v, want %s", c.src, err, c.want)
		}
	}
}

func TestParseModuleEarlyErrors(t *testing.T) {
	bad := []string{
		`export { x }; export { x };`,                               // duplicate export name
		`export default 1; export default 2;`,                       // duplicate default
		`export { undeclared };`,                                    // local export of an undeclared name
		`var x; export { x as eval }; import { eval } from "m.js";`, // import binds eval
		`import { arguments } from "m.js";`,                         // import binds arguments
		`do export default null; while (false);`,                    // export not at top level
		`{ import x from "m.js"; }`,                                 // import not at top level
		`if (true) export {};`,                                      // export nested in if
		`function x(){} function x(){}`,                             // duplicate top-level function in a module
		`function x(){} async function* x(){}`,
	}
	for _, src := range bad {
		_, err := ParseModule("t.js", src)
		if err == nil {
			t.Errorf("ParseModule(%q): expected a SyntaxError, got none", src)
			continue
		}
		if errors.Is(err, ErrUnsupported) {
			t.Errorf("ParseModule(%q): want SyntaxError, got ErrUnsupported", src)
		}
	}
}

func TestParseModuleImportExportOnlyInModule(t *testing.T) {
	// import/export declarations are a syntax error in a script (non-module) parse.
	for _, src := range []string{`import x from "m.js";`, `export const a = 1;`, `export default 1;`} {
		if _, err := Parse("t.js", src); err == nil {
			t.Errorf("Parse(%q) as a script should be a SyntaxError", src)
		}
	}
}

func TestParseModuleStringSpecifierNames(t *testing.T) {
	// ModuleExportName allows string literals as imported/exported names.
	if _, err := ParseModule("t.js", `var x = 1; export { x as "a b" };`); err != nil {
		t.Errorf("string export name: %v", err)
	}
	if _, err := ParseModule("t.js", `export { "a b" as x } from "m.js";`); err != nil {
		t.Errorf("string re-export name: %v", err)
	}
}
