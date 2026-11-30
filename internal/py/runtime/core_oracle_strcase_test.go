//go:build (amd64 || arm64) && coreoracle

package runtime

import "testing"

func init() {
	coreSelves["str"] = []string{"''", "'a'", "'abc'", "'ABC'", "'Abc Def'", "'abc def'", "'_x1'", "'1x'", "' \\t\\n'", "'\\x7f'", "'a\\x00b'",
		"'-42'", "'+'", "'\\u00e9'", "'\\u00c9\\u00e9'", "'\\u00df'", "'\\u01c5\\u01c6'", "'\\u0663\\u0664'", "'\\u00b2\\u00bd'",
		"'\\u2167'", "'\\u3000\\u00a0\\u2028'", "'\\u200b'", "'\\ud800'", "'a\\ud800'", "'\\U0001d7ce'", "'\\U00010000'",
		"'\\U0001f600'", "'\\u0130'", "'\\u03a3\\u03c3\\u03c2'", "'\\u00c9cole'", "'\\u4e2d\\u6587'", "'caf\\u00e9_1'", "'1\\u00e9'",
		"'\\u0301'", "'Ab\\u0301c'", "'x' * 70000", "'\\u00e9' * 70000", "('a' * 300 + '\\u00e9')", "('\\u00e9' * 100 + '!')",
		"'\\u0345\\u03a3'", "'a\\u03a3'", "'a\\u03a3b'", "'a.\\u03a3.b'", "'\\u1e9e\\ufb03\\u0149'", "'\\u1f80\\u1fb3\\u1fbc'", "'\\u01c6\\u01c5'",
		"'hello wORLD-foo_bar 3d4'", "'\\U00010400\\U00010428'", "'\\u0131\\u0130i'", "'\\ud800\\u03a3'", "'\\u017f\\u00b5'", "'o\\u0307\\u03a3'"}
	coreHolderArgs["str"] = []string{"1", "5", "-3", "-2**63", "'a'", "None", "_OracleIndex()"}
	coreHolderCalls["str"] = []string{"7, 'x'", "6, '\\u00e9'", "9, '\\U0001f600'", "8, '\\ud800'", "2**62, 'x'", "2**63, 'x'", "5, 'ab'", "5, ''", "5, 1",
		"5, type('S', (str,), {})('x')", "5, _OracleIndex()", "True, 'a'", "_OracleBadIndex(), 'a'", "3.5, 'a'", "7, 'x', 1", "10, '0'", "-1, 'x'", "0, 'x'", "-2**63, 'x'", "-2**63 + 1, 'x'", "-2**70, 'x'", "2**63 - 1, 'x'",
		"4, type('S', (str,), {})('-')"}
}

// TestCoreStrCaseTable runs the case mappings' machine code on single characters of every plane, and
// on each after a cased letter (capitalize and title lower it there), and wants the Go case
// operations' answer for each.
func TestCoreStrCaseTable(t *testing.T) {
	r, _ := kernelRuntime(t)
	maps := []struct {
		name string
		fn   func(*Runtime, []Value) (Value, error)
		want func(string) string
	}{
		{"lower", strLowerFn, strLower}, {"upper", strUpperFn, strUpper}, {"casefold", strCasefoldFn, strCasefold},
		{"swapcase", strSwapcaseFn, strSwapcase}, {"capitalize", strCapitalizeFn, strCapitalize}, {"title", strTitleFn, strTitle},
	}
	step := func(c rune) rune {
		if c < 0x20000 || c >= 0xe0000 && c < 0xe0200 {
			return 1
		}
		return 11
	}
	for c := rune(0); c < 0x110000; c += step(c) {
		for _, text := range []string{runesString([]rune{c}), runesString([]rune{'A', c})} {
			base := len(r.roots)
			s, err := r.newStr(text)
			if err != nil {
				t.Fatal(err)
			}
			r.hold(s)
			for _, m := range maps {
				got, err := m.fn(r, []Value{s})
				if err != nil {
					t.Fatalf("%s(%+q): %v", m.name, text, err)
				}
				if g, _ := r.strValue(got); g != m.want(text) {
					t.Fatalf("%s(%+q) = %+q, want %+q", m.name, text, g, m.want(text))
				}
			}
			r.dropRoots(base)
		}
	}
}
