package runtime

// Tests for the REST feature: rest parameters (function / arrow / class ctor+method / pattern rest /
// with defaults) and rest elements in destructuring (array `[a, ...r]` and object `{a, ...r}`).

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestRunRest(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"rest count", `function f(...r) { return r.length; } f(1, 2, 3)`, 3},
		{"rest sum via for-of", `function f(...r) { var s = 0; for (var x of r) s += x; return s; } f(1, 2, 3, 4)`, 10},
		{"rest after fixed params", `function f(a, b, ...r) { return a + b + r.length; } f(1, 2, 3, 4, 5)`, 6},
		{"rest with one extra", `function f(a, ...r) { return r.length; } f(1)`, 0},
		{"rest with no args", `function f(...r) { return r.length; } f()`, 0},
		{"rest element access", `function f(...r) { return r[0] + r[2]; } f(10, 20, 30)`, 40},
		{"arrow rest", `var f = (...r) => r.length; f(1, 2)`, 2},
		{"rest in class ctor", `class C { constructor(...r) { this.n = r.length; } } new C(1, 2, 3).n`, 3},
		{"rest in class method", `class C { m(...r) { return r.length; } } new C().m(1, 2, 3, 4)`, 4},
		{"pattern rest param", `function f(...[a, b]) { return a + b; } f(3, 4)`, 7},
		{"rest after default, no args", `function f(a = 5, ...r) { return a + r.length; } f()`, 5},
		{"rest after default, with args", `function f(a = 5, ...r) { return a + r.length; } f(1, 2, 3)`, 3},

		{"array rest decl", `var [a, ...r] = [1, 2, 3, 4]; a * 10 + r.length`, 13},
		{"array rest empty tail", `var [a, b, ...r] = [1, 2]; r.length`, 0},
		{"array rest after hole", `var [, ...r] = [1, 2, 3]; r[0] + r[1]`, 5},
		{"array nested rest pattern", `var [a, ...[b, c]] = [1, 2, 3]; a * 100 + b * 10 + c`, 123},
		{"array rest in for-of", `var s = 0; for (var [a, ...r] of [[1, 2, 3], [4, 5]]) { s += a + r.length; } s`, 8},
		{"array rest assignment form", `var a, r; [a, ...r] = [9, 8, 7]; a * 10 + r.length`, 92},

		{"object rest decl", `var {a, ...r} = {a: 1, b: 2, c: 3}; a * 100 + r.b * 10 + r.c`, 123},
		{"object rest excludes listed", `var {a, ...r} = {a: 1, b: 2}; r.b`, 2},
		{"object rest all", `var {...r} = {x: 5, y: 6}; r.x + r.y`, 11},
		{"object rest keys count", `var {a, ...r} = {a: 1, b: 2, c: 3}; Object.keys(r).length`, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantNumber(t, tc.src, runClass(t, tc.src), tc.want)
		})
	}
}

func TestRunRestBooleans(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"rest param is an array", `function f(...r) { return Array.isArray(r); } f(1)`, true},
		{"array rest is an array", `var [a, ...r] = [1, 2, 3]; Array.isArray(r)`, true},
		{"object rest excludes key", `var {a, ...r} = {a: 1, b: 2}; r.a === undefined`, true},
		{"object rest keeps key", `var {a, ...r} = {a: 1, b: 2}; r.b === 2`, true},
		{"object rest is plain object", `var {...r} = {a: 1}; Array.isArray(r)`, false},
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
