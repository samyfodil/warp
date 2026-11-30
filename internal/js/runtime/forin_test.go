package runtime

// Tests for the for-in statement (the engine's first loop) and its break/continue.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestRunForIn(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"counts own keys", `var o = {a: 1, b: 2, c: 3}; var n = 0; for (var k in o) { n++; } n`, 3},
		{"sums own values", `var o = {a: 1, b: 2, c: 3}; var s = 0; for (var k in o) { s += o[k]; } s`, 6},
		{"bare binding (no var)", `var o = {x: 1, y: 2}; var k; var c = 0; for (k in o) { c++; } c`, 2},
		{"empty object", `var c = 0; for (var k in {}) { c++; } c`, 0},

		// Inherited enumerable properties are visited; built-in prototype methods are not (they
		// are non-enumerable), so a plain literal yields only its own keys.
		{"inherited enumerable visited", `function A() {} A.prototype.p = 9; var a = new A(); a.own = 1; var c = 0; for (var k in a) { c++; } c`, 2},
		{"builtin proto methods not enumerated", `var c = 0; for (var k in {a: 1}) { c++; } c`, 1},

		// Non-enumerable own properties are skipped; a non-enumerable own property shadows an
		// inherited enumerable one of the same name.
		{"non-enumerable own skipped", `var o = {a: 1}; Object.defineProperty(o, "h", {value: 2, enumerable: false}); var c = 0; for (var k in o) { c++; } c`, 1},
		{"non-enumerable own shadows inherited", `function A() {} A.prototype.x = 1; var a = new A(); Object.defineProperty(a, "x", {value: 2, enumerable: false}); var c = 0; for (var k in a) { c++; } c`, 0},

		// for-in over a nullish or primitive source iterates nothing (and must not throw).
		{"null source", `var c = 0; for (var k in null) { c++; } c`, 0},
		{"undefined source", `var c = 0; for (var k in undefined) { c++; } c`, 0},
		{"number source", `var c = 0; for (var k in 5) { c++; } c`, 0},

		// Array indices enumerate as "0".."n-1".
		{"array indices", `var a = [10, 20, 30]; var c = 0; for (var i in a) { c++; } c`, 3},

		// break / continue.
		{"break", `var o = {a: 1, b: 2, c: 3}; var n = 0; for (var k in o) { n++; if (n === 2) break; } n`, 2},
		{"continue", `var o = {a: 1, b: 2, c: 3}; var seen = 0; for (var k in o) { if (k === "b") continue; seen++; } seen`, 2},
	}
	runNumberCases(t, cases)
}

func TestRunForStmt(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"counting loop", `var s = 0; for (var i = 0; i < 5; i++) { s += i; } s`, 10},
		{"break", `var s = 0; for (var i = 0; i < 10; i++) { if (i === 3) break; s += i; } s`, 3},
		{"continue", `var s = 0; for (var i = 0; i < 5; i++) { if (i === 2) continue; s += i; } s`, 8},
		{"empty header (for(;;)) with break", `var i = 0; for (;;) { i++; if (i === 5) break; } i`, 5},
		{"nested", `var s = 0; for (var i = 0; i < 3; i++) { for (var j = 0; j < 3; j++) { s++; } } s`, 9},
		{"empty body", `var i; for (i = 0; i < 4; i++) {} i`, 4},
		{"condition false initially", `var s = 0; for (var i = 0; i < 0; i++) { s++; } s`, 0},
		{"no update, manual step", `var s = 0; for (var i = 0; i < 4;) { s += i; i = i + 1; } s`, 6},
	}
	runNumberCases(t, cases)
}

// runNumberCases runs each src under the full builtins+harness and asserts its numeric result.
func runNumberCases(t *testing.T, cases []struct {
	name string
	src  string
	want float64
}) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}
