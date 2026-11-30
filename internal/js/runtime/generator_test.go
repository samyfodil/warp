package runtime

// Tests for sync generators (function*, yield, .next/.return/.throw) — the heap-frame suspend/resume
// model (no goroutine). yield*, for-of over a generator, and async are deferred.

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestRunGenerators(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"yield sequence", `function* g() { yield 1; yield 2; yield 3; } var it = g(); it.next().value + it.next().value * 10 + it.next().value * 100`, 321},
		{"return value when done", `function* g() { yield 1; return 42; } var it = g(); it.next(); it.next().value`, 42},
		{"resume value", `function* g() { var x = yield 1; yield x + 10; } var it = g(); it.next(); it.next(5).value`, 15},
		{"yield in a loop", `function* g(n) { for (var i = 0; i < n; i++) yield i; } var it = g(3); var s = 0; s += it.next().value; s += it.next().value; s += it.next().value; s`, 3},
		{"generator method", `class C { *g() { yield 7; yield 8; } } var it = new C().g(); it.next().value + it.next().value`, 15},
		{"generator params", `function* g(a, b) { yield a; yield b; } var it = g(3, 4); it.next().value * 10 + it.next().value`, 34},
		{"two independent generators", `function* g() { yield 1; yield 2; } var a = g(), b = g(); a.next(); b.next().value + a.next().value`, 3},
		{"yield-as-expression accumulation", `function* g() { var t = 0; t += yield 1; t += yield 2; return t; } var it = g(); it.next(); it.next(10); it.next(20).value`, 30},
		{"calls inside generator body", `function helper(x) { return x * 2; } function* g() { yield helper(5); yield helper(6); } var it = g(); it.next().value + it.next().value`, 22},
		{"yield with no argument", `function* g() { var x = yield; return x; } var it = g(); it.next(); it.next(7).value`, 7},
		{"this in a generator method", `class C { constructor() { this.v = 9; } *g() { yield this.v; } } new C().g().next().value`, 9},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantNumber(t, tc.src, runClass(t, tc.src), tc.want)
		})
	}
}

func TestRunGeneratorsBooleans(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"done transitions", `function* g() { yield 1; } var it = g(); var a = it.next().done; var b = it.next().done; !a && b`, true},
		{"typeof generator function", `function* g() {} typeof g === "function"`, true},
		{"generator object has next", `function* g() {} typeof g().next === "function"`, true},
		{"return completes", `function* g() { yield 1; yield 2; } var it = g(); it.next(); var r = it.return(99); r.done && r.value === 99`, true},
		{"throw propagates", `function* g() { yield 1; } var it = g(); it.next(); var c = false; try { it.throw(new Error("x")); } catch (e) { c = true; } c`, true},
		{"not a constructor", `function* g() {} var t = false; try { new g(); } catch (e) { t = e instanceof TypeError; } t`, true},
		{"stays done after exhaustion", `function* g() { yield 1; } var it = g(); it.next(); it.next(); it.next().done`, true},
		{"early return is done", `function* g() { yield 1; return; yield 2; } var it = g(); it.next(); var r = it.next(); r.done && r.value === undefined`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, want := runClass(t, tc.src), value.Bool(tc.want)
			if got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}
