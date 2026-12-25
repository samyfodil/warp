package parser

import (
	"strings"
	"testing"
)

// TestModuleExportNameWellFormedUnicode pins the early error the arbitrary-module-namespace-names
// grammar attaches to a ModuleExportName written as a StringLiteral: 16.2.3.1 (Exports) and 16.2.2.1
// (Imports), Static Semantics: Early Errors — "ModuleExportName : StringLiteral — It is a Syntax
// Error if IsStringWellFormedUnicode(StringValue of StringLiteral) is false."
//
// An export name is carried into the AST as a Go string and unistring turns a lone surrogate into U+FFFD,
// so wellFormed runs the well-formedness test on code units before that conversion. The corpus
// negative:parse files cannot witness this: they call $DONOTEVALUATE() and any throw is credited.
func TestModuleExportNameWellFormedUnicode(t *testing.T) {
	for _, tc := range []struct {
		name    string
		src     string
		wantErr bool
	}{
		// ── ill-formed: a lone surrogate in a ModuleExportName ──────────────────
		{"ill_export_as_lead_surrogate", `var x = 1; export { x as "\uD800" };`, true},
		{"ill_export_as_trail_surrogate", `var x = 1; export { x as "\uDC00" };`, true},
		{"ill_export_local_from", `export { "\uD83C" } from "m.js";`, true},
		{"ill_export_local_as_from", `export { "\uD83C" as ok } from "m.js";`, true},
		{"ill_export_star_as", `export * as "\uD83D" from "m.js";`, true},
		{"ill_import_specifier", `import { "\uD800" as lone } from "m.js";`, true},
		{"ill_lead_then_bmp", `var x = 1; export { x as "\uD800a" };`, true},
		{"ill_lead_at_end", `var x = 1; export { x as "a\uD83D" };`, true},
		{"ill_trail_before_lead", `var x = 1; export { x as "\uDE00\uD83D" };`, true},

		// ── NEGATIVE rows: well-formed names that must keep parsing ─────────────
		{"ok_plain_identifier", `var x = 1; export { x };`, false},
		{"ok_string_with_space", `var x = 1; export { x as "a b" };`, false},
		{"ok_string_reexport", `export { "a b" as x } from "m.js";`, false},
		{"ok_surrogate_pair_escape", `var x = 1; export { x as "\uD83D\uDE00" };`, false},
		{"ok_code_point_escape", `var x = 1; export { x as "\u{1F600}" };`, false},
		{"ok_astral_literal", `var x = 1; export { x as "😀" };`, false},
		{"ok_empty_name", `var x = 1; export { x as "" };`, false},
		{"ok_private_use", `var x = 1; export { x as "\uE000" };`, false},
		{"ok_noncharacter", `var x = 1; export { x as "\uFFFF" };`, false},
		{"ok_star_as_identifier", `export * as ns from "m.js";`, false},
		{"ok_star_as_string", `export * as "a b" from "m.js";`, false},
		{"ok_import_string_name", `import { "a b" as y } from "m.js";`, false},
		{"ok_import_default_ns", `import d, * as ns from "m.js";`, false},
		// A lone surrogate in an ordinary string literal is legal and must still round-trip its code unit.
		{"ok_lone_surrogate_in_expression", `var s = "\uD800";`, false},
		{"ok_lone_surrogate_module_specifier", `import "\uD800";`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseModule("t.js", tc.src)
			switch {
			case tc.wantErr && err == nil:
				t.Fatalf("ParseModule(%q): want a SyntaxError, parsed fine", tc.src)
			case tc.wantErr && !strings.Contains(err.Error(), "Invalid module export name: contains unpaired surrogate"):
				t.Fatalf("ParseModule(%q): want the unpaired-surrogate error, got %v", tc.src, err)
			case !tc.wantErr && err != nil:
				t.Fatalf("ParseModule(%q): %v", tc.src, err)
			}
		})
	}
}
