//go:build amd64 || arm64

package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

// TestFSubDstBAlias pins the native codegen fix for a binSSEt dst==B aliasing bug: a non-commutative
// f64 op (SUBSD/DIVSD) whose destination is promoted to the SAME XMM register as operand B would load
// A into that register first, clobbering B before the op → A op A instead of A op B. It surfaced as an
// in-place `!x` (= 1.0 - x, x in the dst reg → 1.0 - 1.0 = 0) feeding a call, which the test262
// harness's `assert(cond === true)` then mis-read. Every case must agree bytecode==native.
func TestFSubDstBAlias(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"fsub_inplace", `function id(v){ return v } var a = 10; id(1 - a)`, -9},
		{"fdiv_inplace", `function id(v){ return v } var a = 4; id(8 / a)`, 2},
		{"fsub_loop", `(function(){ var a = 5, s = 0; for (var i = 0; i < 10; i = i + 1) { s = s + (1 - a); } return s })()`, -40},
		{"inplace_not_call", `function chk(v){ return v === true ? 1 : 0 } var a = 1, c = 2; chk(!(a === c))`, 1},
		{"fadd_control", `function id(v){ return v } var a = 3; id(a + 4)`, 7},
		{"fmul_control", `function id(v){ return v } var a = 3; id(a * 4)`, 12},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := parser.Parse("t.js", tc.src)
			if err != nil {
				t.Fatal(err)
			}
			art, err := compiler.Compile(prog)
			if err != nil {
				t.Fatal(err)
			}
			var got [2]float64
			for ti, native := range []bool{false, true} {
				v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
				if err := v.LoadProgram(art); err != nil {
					t.Fatal(err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatal(err)
				}
				r, err := v.Run()
				if err != nil {
					t.Fatalf("native=%v: %v", native, err)
				}
				got[ti] = r.Number()
			}
			if got[0] != got[1] || got[1] != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", got[0], got[1], tc.want)
			}
		})
	}
}
