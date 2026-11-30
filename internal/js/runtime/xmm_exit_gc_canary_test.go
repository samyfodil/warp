//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestXMMFloatAccumAcrossExitGCStress is the hardening canary for the coalesce_chain compound lever
// (copy-sink + relaxed promotion gate, default ON). The lever promotes a loop's FLOAT accumulator
// into an XMM register even in service/call-bearing functions; when the loop body also takes a
// per-iteration EXIT (a property-getter call or an allocation service), the accumulator is live in
// XMM ACROSS that exit. The exit protocol must spill the live XMM value back to its window
// slot before every exit (so a collection sees a coherent frame and the resume reload restores it),
// and the exit ref maps must stay accurate for the live HEAP ref carried alongside the float.
//
// This collects at EVERY safe point (SetGCStress) while those parked-at-exit activations sit live,
// on all three tiers, and cross-checks the result. A wrong exit-map (from a retargeted def or a
// forwarded use — a GC UAF), a botched XMM spill/reload, or a mis-promotion under the relaxed gate
// shows as a wrong sum, a swept `keep` ref, or a cross-tier disagreement. DefaultRelower is wired so
// the relowered/OSR promoted-poll code path is eligible too. See the load-bearing GC-assumption
// comment at the relaxed-copy-gate site in internal/codegen/amd64/regalloc.go.
func TestXMMFloatAccumAcrossExitGCStress(t *testing.T) {
	// Each shape: a float accumulator (the lever's XMM-promotion target) summed across a loop whose
	// body allocates (garbage the stress collector must reclaim) and/or calls (a real exit), while a
	// heap object `keep` stays live across every iteration and is read into the sum — so a swept
	// `keep` corrupts the answer. Iteration count kept modest because collect-at-every-safepoint is
	// O(instrs) per step; promotion is a compile-time property, independent of the count.
	shapes := map[string]struct {
		src  string
		want float64
	}{
		// alloc exit: `tmp = [i]` is an allocation service every iteration; s accumulates
		// i + keep.tag across it. keep must survive every collection.
		"alloc_exit": {
			src: `(function(){ var keep = { tag: 7 }; var s = 0;
				for (var i = 0; i < 400; i = i + 1) { var tmp = [i]; s = s + tmp[0] + keep.tag; }
				return s; })()`,
			want: (399 * 400 / 2) + 7*400, // 79800 + 2800
		},
		// call exit: get() reads a property and allocates; the caller is parked at the call exit
		// with s live in XMM throughout, garbage churning inside the callee.
		"call_exit": {
			src: `(function(){ var o = { x: 3 };
				var get = function(p){ var junk = [p, p]; return p.x + junk.length; };
				var s = 0; for (var i = 0; i < 400; i = i + 1) { s = s + get(o); } return s; })()`,
			want: (3 + 2) * 400, // (o.x=3 + junk.length=2) per iter
		},
		// this-method exit: o.m() returns this.x; classic accessor-arm shape with a float
		// accumulator promoted across the method-call exit.
		"this_method": {
			src: `class C { constructor(x){ this.x = x } m(){ return this.x } }
				var o = new C(4);
				(function(){ var s = 0; for (var i = 0; i < 400; i = i + 1) { s = s + o.m(); } return s; })()`,
			want: 4 * 400,
		},
	}
	for name, sh := range shapes {
		p := compileProgram(t, sh.src)
		var want value.Value
		for i, opts := range [][]Option{nil, {WithNative()}} {
			m := mem.New(1<<22, 1<<16) // small arena: the churn MUST be collected to finish
			m.SetGCStress(true)        // collect at every safe point
			v := New(m, opts...)
			if err := v.LoadProgram(p); err != nil {
				t.Fatalf("%s: LoadProgram: %v", name, err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("%s: InstallBuiltins: %v", name, err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("%s tier %d: run: %v", name, i, err)
			}
			if i == 0 {
				want = got
				if !got.IsNumber() {
					t.Fatalf("%s: result kind = %d, want number", name, got.Kind)
				}
				if f := got.Number(); f != sh.want {
					t.Fatalf("%s: sum = %v, want %v (a swept ref or bad XMM spill/reload)", name, f, sh.want)
				}
			} else if got != want {
				t.Fatalf("%s tier %d: %v, want %v (cross-tier disagreement under GC stress)", name, i, got, want)
			}
		}
	}
}
