//go:build amd64 || arm64

package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

// TestFuncPropIC pins the function-object getprop IC: a property read off a KindFunction receiver
// takes the funcBlk own-data fast path and must read identically on bytecode and native. Bound
// functions (a different cell size) fall to svcBlk; a polymorphic site exercises the cross-kind
// stale-hit-is-a-clean-miss guard. Every lowered function must be native-emittable.
func TestFuncPropIC(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Array.isArray / Number.isInteger: the fold's method resolution — the intrinsic lives in an
		// EXT slot of the constructor function (length/name/prototype fill the 3 direct slots), so the
		// ext-slot fast probe is the warm path.
		{"isarray_true", `(function(){ var a=[1]; var s=0; for(var i=0;i<50;i=i+1){ s=s+(Array.isArray(a)?1:0); } return s })()`, 50},
		{"isarray_false_obj", `(function(){ var a={}; var s=0; for(var i=0;i<50;i=i+1){ s=s+(Array.isArray(a)?1:0); } return s })()`, 0},
		{"isarray_false_num", `(function(){ var s=0; for(var i=0;i<50;i=i+1){ s=s+(Array.isArray(5)?1:0); } return s })()`, 0},
		{"isinteger_true", `(function(){ var s=0; for(var i=0;i<50;i=i+1){ s=s+(Number.isInteger(5)?1:0); } return s })()`, 50},
		{"isinteger_false", `(function(){ var s=0; for(var i=0;i<50;i=i+1){ s=s+(Number.isInteger(5.5)?1:0); } return s })()`, 0},
		// fn.length (1 for one param) and fn.name ("g") — DIRECT-slot data properties on an ordinary
		// function cell, read in a loop.
		{"fn_length", `(function(){ var g=function(x){return x}; var s=0; for(var i=0;i<50;i=i+1){ s=s+g.length; } return s })()`, 50},
		{"fn_name", `(function(){ var g=function(x){return x}; var s=0; for(var i=0;i<50;i=i+1){ s=s+(g.name==="g"?1:0); } return s })()`, 50},
		// Bound function: a DIFFERENT cell size, so funcGate rejects it → svcBlk (SvcGetMemberIC) still
		// computes the correct .length. g has 2 params, bind(null) removes 0 → b.length == 2.
		{"bound_length", `(function(){ var g=function(x,y){return x}; var b=g.bind(null); var s=0; for(var i=0;i<50;i=i+1){ s=s+b.length; } return s })()`, 100},
		// Polymorphic site: a plain object then a function through the same per-site IC cell; the
		// receiver/name guards keep every cross-kind cached hit a clean miss.
		{"polymorphic_obj_then_fn", `function read(o){ return o.p }
			(function(){ var obj={p:10}; var fn=function(){}; fn.p=100; var s=0; for(var i=0;i<50;i=i+1){ s=s+read(obj)+read(fn); } return s })()`, 5500},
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
				if native && !v.lastRanNative {
					t.Fatalf("entry fell back to bytecode — the funcBlk path is not being tested native")
				}
				got[ti] = r.Number()
			}
			if got[0] != got[1] || got[1] != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", got[0], got[1], tc.want)
			}
		})
	}
}
