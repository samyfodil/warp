package runtime

// Tests for Function.prototype.bind — the in-mem bound-function exotic (TagBound).

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestRunBind(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"binds this", `function f() { return this.v; } var o = {v: 7}; var g = f.bind(o); g()`, 7},
		{"binds leading args", `function add(a, b) { return a + b; } var add5 = add.bind(null, 5); add5(3)`, 8},
		{"binds all args", `function add(a, b) { return a + b; } var f = add.bind(null, 2, 4); f()`, 6},
		{"bound this + args", `function f(a) { return this.base + a; } var g = f.bind({base: 100}, 5); g()`, 105},
		{"args order", `function f(a, b, c) { return a * 100 + b * 10 + c; } var g = f.bind(null, 1); g(2, 3)`, 123},

		// The uncurried-method pattern propertyHelper.js relies on:
		// Function.prototype.call.bind(method) → a function that calls method with this = its 1st arg.
		{"uncurried method (call.bind)", `var hop = Function.prototype.call.bind(Object.prototype.hasOwnProperty); var o = {x: 1}; hop(o, "x") ? 1 : 0`, 1},
		{"uncurried join", `var join = Function.prototype.call.bind(Array.prototype.join); join([1, 2, 3], "-") === "1-2-3" ? 1 : 0`, 1},

		// A bound host function works too (and re-entrant via vm.Call).
		{"bind a host method", `var slice = Array.prototype.slice; var s = slice.bind([10, 20, 30], 1); s().length`, 2},

		{"typeof bound", `typeof (function () {}).bind(null) === "function" ? 1 : 0`, 1},
	}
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
