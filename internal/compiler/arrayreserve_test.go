package compiler

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestArrayReserveSites pins which empty literals the reservation pass (arrayreserve.go) compiles to
// NEWARRAYRES: a `[]` bound to a name that the next loop in its statement list pushes onto, and
// nothing else. A wrong "no" costs the growths the pass exists to remove; a wrong "yes" costs one
// array's spare slots, so the negative rows are about keeping the reservation where it pays.
func TestArrayReserveSites(t *testing.T) {
	cases := []struct {
		name, src string
		want      int // NEWARRAYRES sites in the artifact
	}{
		{"push8_call", `(function(){ var s=0; for(var k=0;k<32;k=k+1){ var a=[]; for(var i=0;i<8;i=i+1){ a.push(i+1); } s=s+a[7]; } return s; })()`, 1},
		{"let_while", `function f(n){ let out=[]; let i=0; while(i<n){ out.push(i); i++; } return out; }`, 1},
		{"const_forof", `function f(xs){ const r=[]; for (const x of xs) { if (x > 1) r.push(x); } return r; }`, 1},
		{"assign_stmt", `function f(n){ var a; a=[]; for(var i=0;i<n;i++) a.push(i); return a; }`, 1},
		{"loop_after_other_stmts", `function f(n){ var a=[]; var m=n*2; for(var i=0;i<m;i++){ a.push(i); } return a; }`, 1},
		{"nested_loop", `function f(n){ var a=[]; for(var i=0;i<n;i++){ for(var j=0;j<n;j++) a.push(i*j); } return a; }`, 1},
		{"two_names", `function f(n){ var a=[], b=[]; for(var i=0;i<n;i++){ a.push(i); b.push(-i); } return [a,b]; }`, 2},
		{"iife_body", `(function(){ var a=[]; for(var i=0;i<0;i++) a.push(i); return a; })()`, 1},
		{"script_top_level", `var a=[]; for(var i=0;i<3;i++) a.push(i); a.length`, 1},
		{"switch_case", `function f(n,m){ switch(m){ case 1: var a=[]; for(var i=0;i<n;i++) a.push(i); return a; } }`, 1},
		{"push_multi_arg", `function f(n){ var a=[]; for(var i=0;i<n;i++) a.push(i, i); return a; }`, 1},

		{"no_loop", `function f(){ var a=[]; a.push(1); a.push(2); return a; }`, 0},
		{"loop_pushes_other", `function f(n){ var a=[], b=[1]; for(var i=0;i<n;i++) b.push(i); return a; }`, 0},
		{"first_loop_does_not_push", `function f(n){ var a=[]; for(var i=0;i<n;i++){} for(var i=0;i<n;i++) a.push(i); return a; }`, 0},
		{"push_in_closure", `function f(n){ var a=[]; for(var i=0;i<n;i++){ (function(){ a.push(i); })(); } return a; }`, 0},
		{"nonempty_literal", `function f(n){ var a=[0]; for(var i=0;i<n;i++) a.push(i); return a; }`, 0},
		{"computed_push", `function f(n){ var a=[]; for(var i=0;i<n;i++) a["push"](i); return a; }`, 0},
		{"zero_arg_push", `function f(n){ var a=[]; for(var i=0;i<n;i++) a.push(); return a; }`, 0},
		{"optional_push", `function f(n){ var a=[]; for(var i=0;i<n;i++) a?.push(i); return a; }`, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := strings.Count(disasmOf(t, tc.src), "NEWARRAYRES")
			if got != tc.want {
				t.Fatalf("NEWARRAYRES sites = %d, want %d\n%s", got, tc.want, disasmOf(t, tc.src))
			}
			// The ablation knob turns every site back into the plain literal.
			restore := SetArrayReserveForTest(false)
			defer restore()
			if n := strings.Count(disasmOf(t, tc.src), "NEWARRAYRES"); n != 0 {
				t.Fatalf("with the pass off, NEWARRAYRES sites = %d, want 0", n)
			}
		})
	}
}

func disasmOf(t *testing.T, src string) string {
	t.Helper()
	return bytecode.Disassemble(compileSrc(t, src))
}
