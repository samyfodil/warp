package runtime

// Tests for parameter defaults and destructured parameters: function f(a, b = 5), function f([a, b]),
// function f({x, y}), and the combinations. Array-pattern parameters are array-only (a non-array
// argument throws a TypeError). Rest parameters live in rest_test.go.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestRunParams(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Default parameters.
		{"default applied", `function f(a, b = 5) { return a + b; } f(1)`, 6},
		{"default skipped", `function f(a, b = 5) { return a + b; } f(1, 2)`, 3},
		{"default undefined arg applies", `function f(a = 9) { return a; } f(undefined)`, 9},
		{"default references earlier param", `function f(a, b = a * 2) { return b; } f(3)`, 6},
		{"default is an expression", `function f(a = 2 + 3) { return a; } f()`, 5},

		// Destructured array parameters (array-only).
		{"array param", `function f([a, b]) { return a * 10 + b; } f([1, 2])`, 12},
		{"array param elision", `function f([, b]) { return b; } f([1, 2])`, 2},
		{"array param default", `function f([a, b = 9]) { return a + b; } f([1])`, 10},
		{"array param whole default", `function f([a, b] = [1, 2]) { return a + b; } f()`, 3},

		// Destructured object parameters.
		{"object param", `function f({x, y}) { return x + y; } f({x: 1, y: 2})`, 3},
		{"object param rename", `function f({n: v}) { return v; } f({n: 7})`, 7},
		{"object param default", `function f({a = 4}) { return a; } f({})`, 4},
		{"nested object-of-array param", `function f({p: [a]}) { return a; } f({p: [42]})`, 42},

		// Mixed: simple + destructured + default.
		{"mixed params", `function f(a, [b, c], d = 4) { return a + b + c + d; } f(1, [2, 3])`, 10},
		{"two destructured params", `function f([a], {b}) { return a + b; } f([5], {b: 6})`, 11},

		// Arrow functions share the path.
		{"arrow destructured param", `var f = ([a, b]) => a + b; f([3, 4])`, 7},
		{"arrow default param", `var f = (a = 10) => a; f()`, 10},

		// Array-pattern parameter requires an array argument.
		{"non-array argument throws", `function f([a]) { return a; } var r = 0; try { f(5); } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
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
