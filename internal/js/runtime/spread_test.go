package runtime

// Tests for array spread: array-literal element spread ([...a]) and call-argument spread (f(...a)).

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func TestRunSpread(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Array-literal spread.
		{"spread whole array", `var a = [1, 2, 3]; var b = [...a]; b.length`, 3},
		{"spread preserves values", `var a = [1, 2, 3]; var b = [...a]; b[0] + b[1] + b[2]`, 6},
		{"spread in the middle", `var a = [2, 3]; var b = [1, ...a, 4]; b.length`, 4},
		{"spread middle order", `var a = [2, 3]; var b = [1, ...a, 4]; b[0]*1000 + b[1]*100 + b[2]*10 + b[3]`, 1234},
		{"two spreads", `var a = [1, 2]; var c = [3, 4]; var b = [...a, ...c]; b.length`, 4},
		{"spread empty array", `var a = []; var b = [0, ...a, 9]; b.length`, 2},
		{"spread of a literal", `var b = [...[5, 6, 7]]; b[2]`, 7},
		{"is a real copy", `var a = [1, 2]; var b = [...a]; b[0] = 99; a[0]`, 1},

		// Call-argument spread.
		{"call spread basic", `function sum() { var s = 0; for (var i = 0; i < arguments.length; i++) { s += arguments[i]; } return s; } var a = [1, 2, 3]; sum(...a)`, 6},
		{"call spread with leading args", `function f(a, b, c) { return a * 100 + b * 10 + c; } var r = [2, 3]; f(1, ...r)`, 123},
		{"call spread arg count", `function n() { return arguments.length; } var a = [1, 2, 3, 4]; n(0, ...a)`, 5},
		{"call two spreads", `function f(a, b, c, d) { return a + b + c + d; } var x = [1, 2]; var y = [3, 4]; f(...x, ...y)`, 10},
		{"method call spread keeps this", `var o = {base: 10, add: function (a, b) { return this.base + a + b; }}; var args = [2, 3]; o.add(...args)`, 15},
		{"call spread empty", `function f() { return arguments.length; } var a = []; f(...a)`, 0},
		{"call spread then trailing", `function f(a, b, c) { return a * 100 + b * 10 + c; } var m = [1, 2]; f(...m, 3)`, 123},

		// Non-array spread is a TypeError (general iterables await the iterator protocol).
		{"spread non-array throws", `var r = 0; try { var b = [...5]; } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
		{"call spread non-array throws", `function f() {} var r = 0; try { f(...3); } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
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

// TestObjectSpreadCopyDataProperties checks object spread / rest performs CopyDataProperties: an
// accessor source property is read (its getter invoked once) and stored as a DATA property on the
// target — not copied as an accessor.
func TestObjectSpreadGetters(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"spread invokes getter once", `var n=0; var o={...{get g(){n++; return 7;}}}; n===1 && o.g===7`, true},
		{"spread yields data property", `var o={...{get g(){return 7;}}}; Object.getOwnPropertyDescriptor(o,"g").value===7`, true},
		{"rest invokes getter once", `var n=0; var {...r}={get v(){n++; return 2;}}; n===1 && r.v===2`, true},
		{"rest yields data property", `var {...r}={get v(){return 2;}}; var d=Object.getOwnPropertyDescriptor(r,"v"); d.value===2 && d.writable && d.enumerable && d.configurable`, true},
		{"spread skips non-enumerable", `var s={}; Object.defineProperty(s,"h",{value:1,enumerable:false}); var o={...s}; !o.hasOwnProperty("h")`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := runClass(t, tc.src), value.Bool(tc.want); got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}
