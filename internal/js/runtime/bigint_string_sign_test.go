package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// runBuiltinsStr drives parse → compile → run with the host builtins installed and returns the
// completion value as a string. runSrcStr cannot serve here: the rows below call BigInt(), which only
// exists once InstallBuiltins has run.
func runBuiltinsStr(t *testing.T, src string) string {
	t.Helper()
	v := loadVM(t, mem.New(1<<20, 1<<16), src)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run(%q): %v", src, err)
	}
	return v.ToString(got)
}

// StringToBigInt (7.1.14) parses StrNumericLiteral, whose integer form is
//
//	StrIntegerLiteral ::: SignedInteger | NonDecimalIntegerLiteral
//
// The sign belongs to SignedInteger, which is decimal digits only; NonDecimalIntegerLiteral (`0x`,
// `0o`, `0b`) has no sign slot at all. So a sign in front of a radix prefix makes the string invalid
// whichever sign it is.
//
// MECHANISM: parseBigIntString (bigint.go) must reject a radix prefix after a sign of EITHER kind (the guard tests `signed`, not `neg`), else `BigInt("+0x10")` is 16n and `16n == "+0x10"` is true.
//
// ABLATION: revert that guard and the plus-sign rows below return "16"/"3"/"15"/"true" instead of "SyntaxError"/"false".
//
// Every row was checked against node 23.11 and bun 1.3.13, which agree with each other.
func TestBigIntStringSignBeforeRadixPrefix(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		// A sign may not precede a radix prefix — neither sign, in any radix.
		{"plus hex", `var r; try { r = BigInt("+0x10").toString() } catch (e) { r = e.constructor.name } r`, "SyntaxError"},
		{"minus hex", `var r; try { r = BigInt("-0x10").toString() } catch (e) { r = e.constructor.name } r`, "SyntaxError"},
		{"plus hex uppercase X", `var r; try { r = BigInt("+0X10").toString() } catch (e) { r = e.constructor.name } r`, "SyntaxError"},
		{"plus binary", `var r; try { r = BigInt("+0b11").toString() } catch (e) { r = e.constructor.name } r`, "SyntaxError"},
		{"plus octal", `var r; try { r = BigInt("+0o17").toString() } catch (e) { r = e.constructor.name } r`, "SyntaxError"},
		// Leading/trailing whitespace is trimmed BEFORE the grammar is applied, so trimming must not
		// smuggle the sign past the check.
		{"padded plus hex", `var r; try { r = BigInt("  +0x10  ").toString() } catch (e) { r = e.constructor.name } r`, "SyntaxError"},
		// The same parse backs loose equality against a BigInt, where the bug was silent.
		{"loose equality plus hex", `String(16n == "+0x10")`, "false"},

		// NEGATIVE rows: everything the guard must keep accepting. A guard on "there is a prefix" or on
		// "there is a sign" alone would break these.
		{"unprefixed hex", `var r; try { r = BigInt("0x10").toString() } catch (e) { r = e.constructor.name } r`, "16"},
		{"unprefixed binary", `var r; try { r = BigInt("0b11").toString() } catch (e) { r = e.constructor.name } r`, "3"},
		{"unprefixed octal", `var r; try { r = BigInt("0o17").toString() } catch (e) { r = e.constructor.name } r`, "15"},
		{"plus decimal", `var r; try { r = BigInt("+10").toString() } catch (e) { r = e.constructor.name } r`, "10"},
		{"minus decimal", `var r; try { r = BigInt("-10").toString() } catch (e) { r = e.constructor.name } r`, "-10"},
		{"plus zero", `var r; try { r = BigInt("+0").toString() } catch (e) { r = e.constructor.name } r`, "0"},
		{"empty string is zero", `var r; try { r = BigInt("").toString() } catch (e) { r = e.constructor.name } r`, "0"},
		{"loose equality hex", `String(16n == "0x10")`, "true"},
		{"loose equality plus decimal", `String(16n == "+16")`, "true"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runBuiltinsStr(t, tc.src); got != tc.want {
				t.Errorf("run(%q) = %q, want %q", tc.src, got, tc.want)
			}
		})
	}
}
