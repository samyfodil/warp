//go:build arm64 || amd64

package runtime

import "testing"

// TestLoopTestRotated: a loop whose back edge runs its test (baseline.loopTest) gives what the
// bytecode tier gives: each relational op, NaN and an operand turning NaN mid-loop, a non-Number
// operand (the JUMP handed off, the test's valueOf run once per test at its own instruction), a
// break and a continue, a nested loop, and a loop never entered. Each runs in a function, which the
// baseline tier links.
func TestLoopTestRotated(t *testing.T) {
	for _, src := range []string{
		`function f() { var s = 0; for (let i = 0; i < 1000; i++) s += i; return s; } f()`,
		`function f() { var s = 0; for (let i = 0; i <= 1000; i++) s += i; return s; } f()`,
		`function f() { var s = 0; for (let i = 1000; i > 0; i--) s += i; return s; } f()`,
		`function f() { var s = 0; for (let i = 1000; i >= 0; i -= 3) s += i; return s; } f()`,
		`function f() { var s = 0, n = 50; for (let i = 0; i < n; i++) { s += i; if (i === 20) n = NaN; } return s + "," + n; } f()`,
		`function f() { var s = 0; for (let i = 0; i < NaN; i++) s++; for (let i = NaN; i >= 0; i--) s++; return s; } f()`,
		`function f() { var calls = 0, n = { valueOf() { calls++; return 30; } }, s = 0; for (let i = 0; i < n; i++) s += i; return s + "," + calls; } f()`,
		`function f() { var s = 0, n = 40; for (let i = 0; i < n; i++) { if (i === 5) n = "12"; s += i; } return s; } f()`,
		`function f() { var s = 0; for (let i = 0; i < 100; i++) { if (i % 3 === 0) continue; if (i === 77) break; s += i; } return s; } f()`,
		`function f() { var s = 0; for (let i = 0; i < 30; i++) for (let j = i; j <= 40; j++) s += j - i; return s; } f()`,
		`function f() { var s = 0; for (let i = 5; i < 5; i++) s++; return s; } f()`,
		`function f() { var s = 0, i = 0; while (i < 2.5) { s += i; i += 0.5; } return s; } f()`,
		`function f() { var s = 0n; for (let i = 0n; i < 20n; i++) s += i; return String(s); } f()`,
		`function f() { var s = ""; for (let c = "a"; c < "aaaa"; c += "a") s += c.length; return s; } f()`,
	} {
		want := evalStrTier(t, src)
		if got := evalStrTier(t, src, WithNative()); got != want {
			t.Errorf("%s\nnative %q, bytecode %q", src, got, want)
		}
	}
}
