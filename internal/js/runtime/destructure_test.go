package runtime

// Tests for destructuring: variable-declaration patterns (const {a}=o, const [x]=arr) and
// assignment patterns ([a,b]=v, ({x}=v)), with defaults and nesting. Array patterns are array-only
// (a non-array source throws a TypeError); object/array rest and parameter destructuring are
// deferred.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestRunDestructure(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Object pattern in a declaration.
		{"object basic", `var {a, b} = {a: 1, b: 2}; a + b`, 3},
		{"object rename", `var {a: x, b: y} = {a: 4, b: 5}; x * 10 + y`, 45},
		{"object missing is undefined", `var {a, z} = {a: 1}; z === undefined ? a : 0`, 1},
		{"object default applies", `var {a = 7} = {}; a`, 7},
		{"object default skipped when present", `var {a = 7} = {a: 3}; a`, 3},
		{"object computed key", `var k = "x"; var {[k]: v} = {x: 9}; v`, 9},
		{"object nested", `var {p: {q}} = {p: {q: 42}}; q`, 42},

		// Array pattern in a declaration.
		{"array basic", `var [a, b] = [1, 2]; a * 10 + b`, 12},
		{"array elision", `var [, b, , d] = [1, 2, 3, 4]; b * 10 + d`, 24},
		{"array default applies", `var [a, b = 5] = [1]; a + b`, 6},
		{"array default skipped", `var [a = 9] = [3]; a`, 3},
		{"array nested", `var [[a], [b]] = [[1], [2]]; a * 10 + b`, 12},
		{"array past end undefined", `var [a, b] = [7]; b === undefined ? a : 0`, 7},
		{"array from a call", `function f() { return [3, 4]; } var [a, b] = f(); a + b`, 7},
		{"mixed object of arrays", `var {xs: [first]} = {xs: [10, 20]}; first`, 10},

		// Assignment destructuring (existing bindings).
		{"assign array", `var a, b; [a, b] = [8, 9]; a * 10 + b`, 89},
		{"assign object", `var x, y; ({x, y} = {x: 1, y: 2}); x * 10 + y`, 12},
		{"assign yields rhs", `var a, b; var r = ([a, b] = [1, 2]); r.length`, 2},
		{"assign swaps", `var a = 1, b = 2; [a, b] = [b, a]; a * 10 + b`, 21},
		{"assign to member", `var o = {}; [o.x, o.y] = [4, 5]; o.x * 10 + o.y`, 45},
		{"assign to existing global", `g1 = 0; g2 = 0; [g1, g2] = [6, 7]; g1 * 10 + g2`, 67},

		// Array-only: non-array sources throw a TypeError (general iterables deferred).
		{"array destructure of number throws", `var r = 0; try { var [a] = 5; } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
		{"object destructure of null throws", `var r = 0; try { var {a} = null; } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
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
