//go:build amd64 || arm64

package runtime

// GC-stress canary for the guard diet: the dense element payload load (a[i] / for-of a[idx]) runs
// before the per-element KindMissing/ElemDesc kind guards (lower_object.go lowerGetIndex,
// lower_forof.go lowerForOfDenseStep). On a guard miss (hole, deleted slot, ElemDesc/getter slot) the
// loaded slotPayload holds garbage and the read routes to SvcGetIndex / SvcIterNextCached, a
// GC-observable exit. Soundness rests on slotPayload being dead on that miss edge, so it is absent from
// the exit ref map and never scanned as a ref.
//
// This test forces a collection at every safe point (SetGCStress) while those service activations are
// live, on all three tiers, with a live `keep` ref and per-iteration churn. The non-stressed run is the
// oracle; every stressed tier must match it.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func TestGuardDietMissPathGCStress(t *testing.T) {
	shapes := map[string]string{
		// DENSE READ a[i] (collapse fires: counted loop, invariant bound == length). The array is
		// mostly plain numbers (hit path), with holes (KindMissing miss), a DELETED slot that held a
		// REF (KindMissing miss whose payload bytes may be a stale object pointer — the strongest
		// garbage-slotPayload case), and an ElemDesc getter (KindElemDesc miss that also ALLOCATES
		// inside the service). keep.tag is read every iteration; a swept keep corrupts the sum.
		"dense_read_holes_getter": `(function(){
			var keep = { tag: 5 };
			var dead = { ref: 123 };
			var a = [];
			for (var j = 0; j < 256; j = j + 1) { a[j] = j; }
			a[100] = dead;         // a ref in a dense slot
			delete a[100];         // now a hole; the slot's payload bytes may still be the dead ptr
			dead = null;           // drop the only other reference to that object
			delete a[150];         // a plain deleted hole
			Object.defineProperty(a, '200', {
				get: function(){ var junk = [keep, keep, keep]; return junk.length + keep.tag; },
				configurable: true });
			var s = 0;
			for (var i = 0; i < 256; i = i + 1) {
				var churn = [i, i];                 // per-iter garbage the stress collector reclaims
				var v = a[i];
				s = s + (v === undefined ? 1000 : v) + keep.tag + (churn.length - 2);
			}
			return s;
		})()`,
		// FOR-OF over a dense array with holes and an ElemDesc getter: lowerForOfDenseStep's
		// KindMissing/ElemDesc guard-miss routes to SvcIterNextCached. Same garbage-slotPayload
		// hazard, exercised through the for-of step. Body allocates churn every iteration.
		"forof_holes_getter": `(function(){
			var keep = { tag: 9 };
			var a = [];
			for (var j = 0; j < 128; j = j + 1) { a[j] = j; }
			delete a[40];
			delete a[80];
			Object.defineProperty(a, '60', {
				get: function(){ var junk = [keep, keep]; return junk.length + keep.tag; },
				configurable: true });
			var s = 0;
			for (var x of a) {
				var churn = [x];
				var v = (x === undefined ? 1 : x);
				s = s + v + keep.tag + (churn.length - 1);
			}
			return s;
		})()`,
	}
	for name, src := range shapes {
		t.Run(name, func(t *testing.T) {
			p := compileProgram(t, src)

			runOnce := func(stress bool, opts ...Option) (value.Value, error) {
				m := mem.New(1<<22, 1<<16) // small arena: churn MUST be collected to finish
				if stress {
					m.SetGCStress(true) // collect at every safe point
				}
				vm := New(m, opts...)
				if err := vm.LoadProgram(p); err != nil {
					return value.Value{}, err
				}
				if err := vm.InstallBuiltins(); err != nil {
					return value.Value{}, err
				}
				return vm.Run()
			}

			// Oracle: native, no GC stress.
			ref, err := runOnce(false, WithNative())
			if err != nil {
				t.Fatalf("%s: oracle (native, no-stress) run: %v", name, err)
			}
			if !ref.IsNumber() {
				t.Fatalf("%s: oracle result kind = %d, want number", name, ref.Kind)
			}
			for i, opts := range [][]Option{nil, {WithNative()}} {
				got, err := runOnce(true, opts...)
				if err != nil {
					t.Fatalf("%s tier %d (GC stress): run: %v (a followed garbage slotPayload?)", name, i, err)
				}
				if got != ref {
					t.Fatalf("%s tier %d (GC stress): %v, want %v (miss-path slotPayload scanned as a ref?)",
						name, i, got, ref)
				}
			}
		})
	}
}
