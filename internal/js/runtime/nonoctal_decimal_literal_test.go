package runtime

import "testing"

// TestNonOctalDecimalLiteralWithFractionOrExponent: Annex B.1.1 extends DecimalIntegerLiteral with
// NonOctalDecimalIntegerLiteral (`08`, `09`, `018` — a leading-zero run containing an 8 or a 9), and
// `DecimalLiteral :: DecimalIntegerLiteral . DecimalDigits_opt ExponentPart_opt` applies to it like any
// other DecimalIntegerLiteral. So in sloppy script code `08.5` is 8.5 and `09e2` is 900.
//
// scanNumericLiteral's leading-'0' branch falls through to the shared fraction/exponent code only when an
// 8 or 9 was seen. A true LegacyOctalIntegerLiteral keeps the `goto end`, because B.1.1 gives IT no
// fraction and no exponent: `0777.5` and `010.5` must stay SyntaxErrors (the legacy_octal_* rows).
//
// 12.9.3.1 makes BOTH LegacyOctalIntegerLiteral and NonOctalDecimalIntegerLiteral Syntax Errors in strict
// code; isLegacyOctalLiteral (internal/parser/parser.go) tests the leading DecimalIntegerLiteral (a '0'
// followed by a digit), not the whole raw literal.
//
// Ablate: restore the `goto end` in internal/parser/lexer.go — every nonoctal_* row fails; restore
// the all-digits loop in isLegacyOctalLiteral — the strict_nonoctal_* rows fail.
// Every row checked against node 23.11 and bun 1.3.13.
func TestNonOctalDecimalLiteralWithFractionOrExponent(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"nonoctal_frac", `String(08.5)`, "8.5"},
		{"nonoctal_exp", `String(09e2)`, "900"},
		{"nonoctal_exp8", `String(08e1)`, "80"},
		{"nonoctal_two_digit", `String(018.25)`, "18.25"},
		{"nonoctal_zero_frac", `String(09.0)`, "9"},
		{"nonoctal_neg_exp", `String(08e-1)`, "0.8"},
		{"nonoctal_trailing_dot", `String(08.)`, "8"},
		{"nonoctal_dot_exp", `String(09.e1)`, "90"},
		// A separator is forbidden inside the NonOctalDecimalIntegerLiteral but allowed in the
		// fraction, which is a plain DecimalDigits[+Sep].
		{"sep_in_fraction_ok",
			`var r; try { r = String(eval("08.5_0")) } catch (e) { r = "E:" + e.name } r`, "8.5"},
		{"sep_in_nonoctal_rejected",
			`var r; try { r = String(eval("08_1")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		// The whole-file symptom: one such literal must not take the entire script down.
		{"nonoctal_in_object", `var o = {a: 08.5}; String(o.a)`, "8.5"},
		{"nonoctal_as_arg", `function f(v) { return v * 2 } String(f(09.5))`, "19"},
		{"nonoctal_member", `String(08.5.toFixed(2))`, "8.50"},

		// ── NEGATIVE rows: what must NOT change ──────────────────────────────────────────
		// Integers with a leading zero were already right, in both flavours.
		{"nonoctal_int", `String(019)`, "19"},
		{"legacy_octal_int", `String(0777)`, "511"},
		// A LegacyOctalIntegerLiteral takes no fraction and no exponent.
		{"legacy_octal_frac_rejected",
			`var r; try { r = String(eval("0777.5")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"legacy_octal_exp_rejected",
			`var r; try { r = String(eval("0777e1")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"legacy_octal_10_frac_rejected",
			`var r; try { r = String(eval("010.5")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"bigint_leading_zero_rejected",
			`var r; try { r = String(eval("01n")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		// Strict mode forbids the Annex-B extension outright — including the new fraction/exponent forms.
		{"strict_nonoctal_frac_rejected",
			`var r; try { r = String(eval("'use strict'; 08.5")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"strict_nonoctal_exp_rejected",
			`var r; try { r = String(eval("'use strict'; 09e2")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"strict_nonoctal_int_rejected",
			`var r; try { r = String(eval("'use strict'; 08")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"class_body_is_strict",
			`var r; try { r = String(eval("class C { m() { return 08.5 } } 'no'")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		// ── REGRESSION rows: a legacy literal in PROPERTY-KEY position ───────────────────
		// The strict early error also covers PROPERTY-KEY position: staticKey canonicalises a numeric key to
		// its string form ("8.5"), dropping the raw spelling. ast.Property/ObjPatProp.KeyLegacyOctal carries
		// the spelling to the strict pass, and a class body — always strict — is rejected in the translation.
		// Ablate: drop the KeyLegacyOctal checks in internal/parser/validate.go and the legacyOctalKey
		// calls in internal/parser/parser.go — every strict_key_* row returns a value instead.
		{"strict_key_object_frac",
			`var r; try { r = String(eval("'use strict'; ({08.5: 'a'})['8.5']")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"strict_key_object_int",
			`var r; try { r = String(eval("'use strict'; ({08: 'a'})['8']")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"strict_key_object_legacy_octal",
			`var r; try { r = String(eval("'use strict'; ({017: 'a'})['15']")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"strict_key_binding_pattern",
			`var r; try { r = String(eval("'use strict'; var {08.5: q} = {'8.5':'z'}; q")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"strict_key_assignment_pattern",
			`var r; try { r = String(eval("'use strict'; var q; ({08.5: q} = {'8.5':'z'}); q")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"strict_key_computed",
			`var r; try { r = String(eval("'use strict'; ({[08.5]: 'a'})['8.5']")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		// A class body is strict without any directive, so its element NAMES are covered too.
		{"class_field_name_nonoctal",
			`var r; try { r = String(eval("class Q { 09e2 = 1 }; new Q()['900']")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"class_method_name_nonoctal",
			`var r; try { r = String(eval("class Q { 08(){ return 1 } }; new Q()['8']()")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"class_field_name_legacy_octal",
			`var r; try { r = String(eval("class Q { 017 = 1 }; new Q()['15']")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		// SLOPPY key position keeps the Annex-B meaning — the point of the lexer fix.
		{"sloppy_key_object_frac", `var o = {08.5: 'a'}; o['8.5']`, "a"},
		{"sloppy_key_binding_pattern", `var {08.5: q} = {'8.5': 'z'}; q`, "z"},
		// A non-legacy numeric key is legal in strict code, in every one of those positions.
		{"strict_key_plain_number_ok",
			`var r; try { r = String(eval("'use strict'; ({8.5: 'a'})['8.5']")) } catch (e) { r = "E:" + e.name } r`, "a"},
		{"strict_key_zero_ok",
			`var r; try { r = String(eval("'use strict'; ({0: 'a'})['0']")) } catch (e) { r = "E:" + e.name } r`, "a"},
		{"strict_key_decimal_zero_ok",
			`var r; try { r = String(eval("'use strict'; ({0.5: 'a'})['0.5']")) } catch (e) { r = "E:" + e.name } r`, "a"},
		{"class_field_name_plain_ok", `class Q { 0.5 = 3 }; String(new Q()['0.5'])`, "3"},
		{"class_field_name_bigint_ok", `class Q { 0n = 4 }; String(new Q()['0'])`, "4"},

		// ... but an ordinary leading-zero literal that is NOT a legacy form stays legal in strict code.
		{"strict_decimal_ok",
			`var r; try { r = String(eval("'use strict'; 0.5")) } catch (e) { r = "E:" + e.name } r`, "0.5"},
		{"strict_exp_ok",
			`var r; try { r = String(eval("'use strict'; 0e1")) } catch (e) { r = "E:" + e.name } r`, "0"},
		{"strict_hex_ok",
			`var r; try { r = String(eval("'use strict'; 0x10")) } catch (e) { r = "E:" + e.name } r`, "16"},
		{"strict_bigint_ok",
			`var r; try { r = String(eval("'use strict'; 0n")) } catch (e) { r = "E:" + e.name } r`, "0"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
