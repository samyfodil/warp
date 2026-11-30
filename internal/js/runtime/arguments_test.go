package runtime

// Tests for the `arguments` object (materialized as an array of the actual call args, only for
// functions that reference it).

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestRunArguments(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"arguments.length (declared params)", `function f(a, b) { return arguments.length; } f(1, 2, 3)`, 3},
		{"arguments.length (no params)", `function f() { return arguments.length; } f(10, 20)`, 2},
		{"arguments.length zero", `function f() { return arguments.length; } f()`, 0},
		{"indexed access", `function f() { return arguments[0] + arguments[2]; } f(5, 99, 7)`, 12},
		{"extra args beyond params", `function sum() { var s = 0; for (var i = 0; i < arguments.length; i++) { s += arguments[i]; } return s; } sum(1, 2, 3, 4)`, 10},
		{"params still bound alongside arguments", `function f(a) { return a + arguments[1]; } f(3, 4)`, 7},
		{"a param named arguments shadows the object", `function f(arguments) { return arguments; } f(42)`, 42},
		{"arguments via host->JS call (apply)", `function f() { return arguments.length; } f.apply(null, [1, 2, 3, 4])`, 4},
		{"arguments unused costs nothing (control)", `function f(a, b) { return a + b; } f(1, 2)`, 3},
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
