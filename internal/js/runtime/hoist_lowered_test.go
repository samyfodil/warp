//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Tri-diff coverage for the compile-layer loop-invariant hoisting pass: every shape runs on
// bytecode, the visa emulator, and native, and all three must agree. The adversarial cases exercise
// the vF protocol's re-entry soundness: a mid-loop fallback event dirties the iteration, and the clone
// may only be re-entered after a clean original iteration recomputed every hoisted register.
func TestRunNativeHoistedLoops(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// The three bench shapes the pass targets, in miniature.
		{"index-write", "(function(){ var a = [0,0,0,0]; var f = function(){ return a; }; for (var i = 0; i < 40; i = i + 1) { a[i & 3] = i; } f(); return a[0] + a[1] + a[2] + a[3] })()", value.Number(37 + 38 + 39 + 36)},
		{"prop-write", "(function(){ var o = {x: 0}; var f = function(){ return o; }; for (var i = 0; i < 50; i = i + 1) { o.x = o.x + 2; } f(); return o.x })()", value.Number(100)},
		{"prop-read", "(function(){ var o = {x: 3, y: 4}; var f = function(){ return o; }; var s = 0; for (var i = 0; i < 30; i = i + 1) { s = s + o.x + o.y; } f(); return s })()", value.Number(210)},
		// Mid-loop ARRAY GROWTH: writing past the dense region takes the service, which
		// reallocates the elements cell — the hoisted elements pointer/len/cap go stale, the
		// dirty iteration keeps the clone out, and the next clean iteration re-hoists from the
		// NEW cell. Reads after the loop verify the post-growth writes landed.
		{"grow-mid-loop", "(function(){ var a = [0,0]; var f = function(){ return a; }; for (var i = 0; i < 20; i = i + 1) { if (i == 10) { a[7] = 70; } a[i & 1] = i; } f(); return a[0] + a[1] + a[7] })()", value.Number(18 + 19 + 70)},
		// Mid-loop SHAPE CHANGE through a call: delete+re-add moves the property's entry (and
		// tombstones the old slot); the call dirties that iteration, and later reads/writes must
		// resolve the NEW entry.
		{"reshape-mid-loop", "(function(){ var o = {x: 1, y: 0}; var g = function(){ delete o.x; o.z = 5; o.x = 100; }; var s = 0; for (var i = 0; i < 20; i = i + 1) { if (i == 10) { g(); } s = s + o.x; } return s })()", value.Number(10*1 + 10*100)},
		// Receiver REASSIGNMENT mid-loop: o's box is written inside the loop body, which kills
		// hoisting of o's box loads statically — the loop must still run right on all tiers.
		// Also the execution-parity regression pin: once the capture pre-pass unboxed p, the
		// `if (i==5) o = p` arm became service-free and its defs hoisted despite conditional execution; arm
		// avoidance is judged on WITHIN-ITERATION reach (retreating edges dropped).
		{"receiver-swap", "(function(){ var o = {x: 1}; var p = {x: 50}; var f = function(){ return o; }; var s = 0; for (var i = 0; i < 10; i = i + 1) { if (i == 5) { o = p; } s = s + o.x; } f(); return s })()", value.Number(5*1 + 5*50)},
		// Alternating receivers at ONE site: the probe's entry address depends on a per-iteration
		// receiver, so the address chain must NOT hoist (its stability analysis sees the merge).
		{"alternating-receivers", "(function(){ var o = {x: 1}; var p = {q: 0, x: 9}; var f = function(){ return o; }; var s = 0; for (var i = 0; i < 10; i = i + 1) { var r = (i & 1) ? p : o; s = s + r.x; } f(); return s })()", value.Number(5*1 + 5*9)},
		// A fractional index every third pass: the canonical-uint32 guard fails to the service,
		// dirtying those iterations; the integer passes keep using the clone.
		{"fractional-index", "(function(){ var a = [0,0,0,0]; var f = function(){ return a; }; for (var i = 0; i < 12; i = i + 1) { a[(i % 3 == 0) ? 0.5 : (i & 3)] = i; } f(); return a[1] + a[2] + a[3] })()", value.Number(5 + 10 + 11)},
		// Hoisted property machinery inside a lowered try region (inline handler push/pop stores
		// are frame-class, so they must not kill the hoist; the spills stay sound).
		{"hoist-in-try", "(function(){ var o = {x: 2}; var f = function(){ return o; }; var s = 0; for (var i = 0; i < 25; i = i + 1) { try { s = s + o.x; } catch (e) { s = -1; } } f(); return s })()", value.Number(50)},
		// An upvalue accumulator written every iteration (its box store must kill only ITS box's
		// loads — the receiver's box loads still hoist).
		{"upval-accum", "(function(){ var s = 0; var o = {x: 3}; var f = function(){ for (var i = 0; i < 20; i = i + 1) { s = s + o.x; } }; f(); return s })()", value.Number(60)},
		// Nested loops: only the innermost qualifying loop transforms in v1; the outer keeps the
		// original protocol. Both must agree everywhere.
		{"nested-loops", "(function(){ var a = [0,0,0]; var f = function(){ return a; }; var s = 0; for (var i = 0; i < 5; i = i + 1) { for (var j = 0; j < 6; j = j + 1) { a[j % 3] = a[j % 3] + 1; } s = s + a[0]; } f(); return s })()", value.Number(2 + 4 + 6 + 8 + 10)},
		// Loop condition false immediately: the dispatch/vF machinery must not run an iteration.
		{"zero-iterations", "(function(){ var a = [7]; var f = function(){ return a; }; for (var i = 0; i < 0; i = i + 1) { a[0] = 1; } f(); return a[0] })()", value.Number(7)},
		// One iteration: the clone is never entered (vF starts 0); pure original-path execution.
		{"one-iteration", "(function(){ var o = {x: 1}; var f = function(){ return o; }; for (var i = 0; i < 1; i = i + 1) { o.x = o.x + 41; } f(); return o.x })()", value.Number(42)},

		// loop-summarization canaries
		// The isolated target shape itself: o has NO own entries, so every read is an own-miss
		// that resolves via the proto probe. Baseline correctness for the shape the lever targets.
		{"proto-inherited-baseline", "(function(){ var proto = {p0: 5}; var o = Object.create(proto); var s = 0; for (var i = 0; i < 30; i = i + 1) { s = s + o.p0; } return s })()", value.Number(150)},
		// Receiver reassigned every iteration between two DIFFERENT-shape proto-inherited objects
		// with different p0 values — must NOT hoist a single value; must be per-iteration-correct.
		{"proto-receiver-alternating", "(function(){ var pa = {p0: 3}; var pb = {q: 0, p0: 9}; var a = Object.create(pa); var b = Object.create(pb); var s = 0; for (var i = 0; i < 10; i = i + 1) { var o = (i & 1) ? a : b; s = s + o.p0; } return s })()", value.Number(5*3 + 5*9)},
		// Own-prop GAINED mid-loop: o starts with zero own entries (pure proto read), then gains
		// an own p0 that shadows the inherited one — the result must change at the right iteration.
		{"proto-own-prop-gained-mid-loop", "(function(){ var proto = {p0: 1}; var o = Object.create(proto); var s = 0; for (var i = 0; i < 20; i = i + 1) { if (i == 10) { o.p0 = 999; } s = s + o.p0; } return s })()", value.Number(10*1 + 10*999)},
		// Prototype REASSIGNED mid-loop via Object.setPrototypeOf: the receiver's own shape never
		// changes (still zero own entries), only the [[Prototype]] link does — the cached proto
		// token must be re-validated live every read, never assumed stable across the swap.
		{"proto-reassigned-mid-loop", "(function(){ var p1 = {p0: 2}; var p2 = {p0: 77}; var o = Object.create(p1); var s = 0; for (var i = 0; i < 20; i = i + 1) { if (i == 10) { Object.setPrototypeOf(o, p2); } s = s + o.p0; } return s })()", value.Number(10*2 + 10*77)},
		// Slot MOVED via delete+re-add on the PROTOTYPE object itself (not the receiver): the
		// proto's own p0 entry is deleted and a new p0 is added (landing at a different slot
		// index), invalidating any cached {protoToken, protoIdx} pair by content, not identity.
		{"proto-slot-moved-delete-readd", "(function(){ var proto = {p0: 1, q0: 2}; var o = Object.create(proto); var s = 0; for (var i = 0; i < 20; i = i + 1) { if (i == 10) { delete proto.p0; proto.r0 = 3; proto.p0 = 555; } s = s + o.p0; } return s })()", value.Number(10*1 + 10*555)},
		// ---- multi-arm merge selection-invariance counterexample  ----
		// `s += (i&1 ? a : b).p0` with a,b plain INVARIANT object literals holding DIFFERENT p0.
		// Each arm's receiver (and thus its .p0) is loop-invariant, but the SELECTION between arms
		// flips every iteration on i&1 (a hot, unstable condition). The merged .p0 therefore varies
		// per iteration and must NOT collapse to a single hoisted value — Part C's multi-arm
		// stableUse must reject it because the discriminating branch condition is unstable
		// (hoistOKBlock → brifCondStable on i&1). A miscompile here would return a constant.
		{"merge-alternating-invariant-objects", "(function(){ var a = {p0: 4}; var b = {p0: 20}; var s = 0; for (var i = 0; i < 10; i = i + 1) { var o = (i & 1) ? a : b; s = s + o.p0; } return s })()", value.Number(5*4 + 5*20)},

		// RE-ENTRY RE-ARM: an outside entry reads the vF dispatch, so a RE-ENTRY of an inner loop resumes
		// the clone directly. The re-arm is licensed only when the INTERLUDE (what runs between an exit and
		// the next entry) executes no service/call, no store, and writes no register the clone trusts. Each
		// case puts one invalidation channel inside the loop or in the interlude; all tiers must agree.
		//
		// Baseline: clean interlude, re-arm ACTIVE. The inner loop is entered 25 times.
		{"rearm-clean-nested", "(function(){ var a = [1,2,3,4,5,6,7,8]; var s = 0; for (var k = 0; k < 25; k = k + 1) { for (var i = 0; i < a.length; i = i + 1) { s = s + a[i]; } } return s })()", value.Number(25 * 36)},
		// Growth INSIDE the inner loop while the re-arm is active: the store past the dense region
		// takes the service (an excluded block) → vF=0 → the clone is not re-entered until a clean
		// original iteration re-hoists from the NEW elements cell. This is the grow-mid-loop
		// canary moved under a re-entered loop, where a stale hoisted geometry would survive across
		// entries rather than only across iterations.
		{"rearm-grow-inside-inner", "(function(){ var a = [1,2,3,4]; var s = 0; for (var k = 0; k < 12; k = k + 1) { for (var i = 0; i < a.length; i = i + 1) { s = s + a[i]; if (k == 6 && i == 2) { a[a.length] = 5; } } } return s })()", value.Number(6*10 + 15 + 5*15)},
		// The receiver is REASSIGNED in the interlude (a register write, no service): `a` feeds every
		// hoisted load, so the re-arm must refuse and each entry must re-hoist from the current array.
		{"rearm-interlude-swaps-array", "(function(){ var A = [1,2,3,4,5,6,7,8]; var B = [10,20,30]; var a = A; var s = 0; for (var k = 0; k < 20; k = k + 1) { a = (k % 2) ? A : B; for (var i = 0; i < a.length; i = i + 1) { s = s + a[i]; } } return s })()", value.Number(10*36 + 10*60)},
		// The interlude MUTATES an element (an inline store) — the re-arm must refuse, and the sum
		// must track the changing element rather than a value hoisted on an earlier entry.
		{"rearm-interlude-stores-element", "(function(){ var a = [1,2,3,4,5,6,7,8]; var s = 0; for (var k = 0; k < 10; k = k + 1) { a[3] = k; for (var i = 0; i < a.length; i = i + 1) { s = s + a[i]; } } return s })()", value.Number(10*32 + (0 + 1 + 2 + 3 + 4 + 5 + 6 + 7 + 8 + 9))},
		// The interlude runs a SERVICE that changes the element's KIND (the dense/packed collapse's
		// KindNumber assumption) — refusal is what keeps the collapse from reading a string as f64.
		{"rearm-interlude-service-retypes", "(function(){ var a = [1,2,3,4,5,6,7,8]; var s = 0; for (var k = 0; k < 10; k = k + 1) { if (k == 5) { Object.defineProperty(a, '3', {value: 100}); } for (var i = 0; i < a.length; i = i + 1) { s = s + a[i]; } } return s })()", value.Number(5*36 + 5*132)},
		// The interlude SHRINKS the bound register the d3 seam gates on (`n`, not the array).
		{"rearm-interlude-shrinks-bound", "(function(){ var a = [1,2,3,4,5,6,7,8]; var n = a.length; var s = 0; for (var k = 0; k < 10; k = k + 1) { if (k == 4) { n = 3; } for (var i = 0; i < n; i = i + 1) { s = s + a[i]; } } return s })()", value.Number(4*36 + 6*6)},
		// The interlude reseeds the induction variable to a NON-ZERO value: the seam's "counter
		// canonical at entry" gate sees the interlude's value, not the previous entry's final one.
		{"rearm-interlude-reseeds-counter", "(function(){ var a = [1,2,3,4,5,6,7,8]; var s = 0; var i = 0; for (var k = 0; k < 12; k = k + 1) { i = k % 3; for (; i < a.length; i = i + 1) { s = s + a[i]; } } return s })()", value.Number(4*36 + 4*35 + 4*33)},
		// Three levels: the middle loop is the interlude of the innermost one.
		{"rearm-triple-nest", "(function(){ var a = [1,2,3,4]; var s = 0; for (var m = 0; m < 5; m = m + 1) { for (var k = 0; k < 7; k = k + 1) { for (var i = 0; i < a.length; i = i + 1) { s = s + a[i]; } } } return s })()", value.Number(5 * 7 * 10)},
		// Two sibling inner loops over two different arrays share one interlude; each must re-arm on
		// its own flag and its own hoisted geometry.
		{"rearm-sibling-inner-loops", "(function(){ var a = [1,2,3,4]; var b = [5,6,7,8,9]; var s = 0; for (var k = 0; k < 15; k = k + 1) { for (var i = 0; i < a.length; i = i + 1) { s = s + a[i]; } for (var j = 0; j < b.length; j = j + 1) { s = s + b[j]; } } return s })()", value.Number(15 * (10 + 35))},
		// An early `break` leaves the inner loop from the CLONE at a different point every entry —
		// the re-entry must not assume the previous exit's position.
		{"rearm-inner-break", "(function(){ var a = [1,2,3,4,5,6,7,8]; var s = 0; for (var k = 0; k < 20; k = k + 1) { for (var i = 0; i < a.length; i = i + 1) { if (i == 5 && k > 8) { break; } s = s + a[i]; } } return s })()", value.Number(9*36 + 11*15)},
		// Fresh FRAME per call: vF is a frame register, so each activation must start on the original
		// path; a re-arm reading a stale flag from a recycled frame slot would enter the clone with a
		// hoisted geometry pointing at the PREVIOUS activation's elements cell.
		{"rearm-fresh-frame-per-call", "(function(){ function f(v) { var a = [1,2,3,4]; a[0] = v; var s = 0; for (var k = 0; k < 8; k = k + 1) { for (var i = 0; i < a.length; i = i + 1) { s = s + a[i]; } } return s; } return f(1) + f(100) + f(2) + f(100) })()", value.Number(8*10 + 8*109 + 8*11 + 8*109)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			bc, nat := run(), run(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}
