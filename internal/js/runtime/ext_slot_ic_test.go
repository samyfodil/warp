//go:build amd64 || arm64

package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

// TestExtSlotIC pins the ext-slot property-read IC: a property past the 8th direct slot
// (in an extension block) must read identically on bytecode and native, and its cache guards
// (same-receiver, sweepGen, name) must keep every mutation case correct. Each case runs both tiers
// and requires bytecode == native == want.
func TestExtSlotIC(t *testing.T) {
	// A 12-property object literal: a..h fill the 8 direct slots, i9/j/k/l live in the ext chain.
	obj := `var o = {a:1,b:2,c:3,d:4,e:5,f:6,g:7,h:8,i9:9,j:10,k:11,l:12};`
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// direct slot (control) and ext slots, read in a loop so the IC warms and the fast probe runs.
		{"direct_slot", obj + `(function(){ var s=0; for(var i=0;i<50;i=i+1){ s=s+o.a; } return s })()`, 50},
		{"ext_first", obj + `(function(){ var s=0; for(var i=0;i<50;i=i+1){ s=s+o.i9; } return s })()`, 450},
		{"ext_mid", obj + `(function(){ var s=0; for(var i=0;i<50;i=i+1){ s=s+o.k; } return s })()`, 550},
		{"ext_last", obj + `(function(){ var s=0; for(var i=0;i<50;i=i+1){ s=s+o.l; } return s })()`, 600},
		// warm the ext cache on k, then DELETE j (shifts k down a slot): the name guard must catch the
		// moved slot and re-resolve to the right value (still 11).
		{"delete_shift", obj + `(function(){ var s=0; for(var i=0;i<20;i=i+1){ s=s+o.k; } delete o.j; for(var i=0;i<20;i=i+1){ s=s+o.k; } return s })()`, 20*11 + 20*11},
		// Math.PI / Math.floor: the real-world driver — Math has ~48 props so these are ext slots.
		{"math_pi", `(function(){ var s=0; for(var i=0;i<50;i=i+1){ s=s+Math.PI; } return s })()`, 50 * 3.141592653589793},
		{"math_floor", `(function(){ var s=0; for(var i=0;i<50;i=i+1){ s=s+Math.floor(i*1.5); } return s })()`, func() float64 {
			var s float64
			for i := 0; i < 50; i++ {
				s += float64(int(float64(i) * 1.5))
			}
			return s
		}()},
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

// TestExtSlotICCrossObject pins the same-receiver guard: one read SITE that sees two different
// objects (each with an ext-slot `p`) must return each one's own value, never the other's cached
// one. Distinct values at the same ext slot make a wrong-object hit visible.
func TestExtSlotICCrossObject(t *testing.T) {
	src := `function read(x){ return x.p }
		var big1 = {a:1,b:2,c:3,d:4,e:5,f:6,g:7,h:8,p:100};
		var big2 = {a:1,b:2,c:3,d:4,e:5,f:6,g:7,h:8,p:200};
		(function(){
			var s = 0;
			for (var i = 0; i < 30; i = i + 1) {
				s = s + read(big1);   // warms the site's ext cache with big1
				s = s + read(big2);   // must NOT return big1.p
			}
			return s;
		})()`
	// each iteration adds 100 + 200 = 300, over 30 iterations.
	want := float64(30 * 300)
	prog, err := parser.Parse("t.js", src)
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
	if got[0] != got[1] || got[1] != want {
		t.Fatalf("bytecode=%v native=%v, want %v", got[0], got[1], want)
	}
}
