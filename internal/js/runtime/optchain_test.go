package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestOptionalChaining exercises optional chaining (?.): member, computed, and call forms; the
// whole-chain short-circuit to undefined on a nullish base; the OptChainExpr boundary (a parenthesized
// sub-chain does not extend the short-circuit); `this` binding on an optional method call; and that a
// short-circuit skips argument evaluation.
func TestOptionalChaining(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"member present", `var a = {b: 5}; a?.b`, 5},
		{"member on undefined", `var a; a?.b === undefined ? 1 : 0`, 1},
		{"member on null", `var a = null; a?.b === undefined ? 1 : 0`, 1},
		{"chain short-circuits past rest", `var a; a?.b.c.d === undefined ? 1 : 0`, 1},
		{"nullish mid-chain", `var o = {a: null}; o.a?.b === undefined ? 1 : 0`, 1},
		{"computed present", `var a = {x: 7}; a?.["x"]`, 7},
		{"computed on undefined", `var a; a?.[0] === undefined ? 1 : 0`, 1},
		{"nested optional present", `var o = {a: {b: 2}}; o?.a?.b`, 2},
		{"deep short-circuit", `var o = {}; o?.a?.b?.c === undefined ? 1 : 0`, 1},
		{"method call present", `var o = {f: function(){ return 9; }}; o?.f()`, 9},
		{"method call on undefined", `var o; o?.f() === undefined ? 1 : 0`, 1},
		{"method short-circuit no throw", `var o = null; o?.f() === undefined ? 1 : 0`, 1},
		{"optional call present", `var f = function(){ return 3; }; f?.()`, 3},
		{"optional call on undefined", `var f; f?.() === undefined ? 1 : 0`, 1},
		{"this bound on optional method", `var o = { n: 4, f: function(){ return this.n; } }; o?.f()`, 4},
		{"boundary: (a?.b).c throws", `var a = null; var r = 0; try { (a?.b).c; } catch (e) { r = 1; } r`, 1},
		{"short-circuit skips args", `var o = null; var x = 0; o?.f(x = 5); x`, 0},
		{"args eval when not short", `var o = {f: function(){ return 1; }}; var x = 0; o?.f(x = 5); x`, 5},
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
