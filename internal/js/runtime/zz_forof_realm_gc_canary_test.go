//go:build amd64 || arm64

package runtime

// TestForOfRealmGCStaleIntrinsicCanary: creating and discarding a secondary realm (CreateRealm, the
// substrate under ShadowRealm / $262.createRealm) plus a GC cycle must not leave the for-of fast step
// with a stale cached intrinsic ref; a for-of over a fresh dense array must still return 15 on every
// tier. The churned form is used so a failure is a clean t.Fatalf rather than an out-of-bounds panic in
// mem.Cell; run recovers from a panic defensively. Subpart (1) asserts that arrayIterNextFn and module
// 0's for-of cell keep their identity across CreateRealm, and the EvalInRealm case runs the loop inside
// the secondary realm (bytecode/emulator only).
import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// forOfCellSlot reads slot `id` (value.ForOf*ID) out of module 0's live IntrinsicForOfTableConst
// cell -- the table the native lowered for-of fast step's guard compares against at runtime.
func forOfCellSlot(v *VM, id int) uint32 {
	if len(v.modules) == 0 || v.modules[0].art == nil {
		return 0
	}
	idx := v.modules[0].art.IntrinsicForOfTableConst()
	if uint32(idx) >= v.modules[0].numConsts {
		return 0
	}
	slot := v.mainConstBodyRef() + mem.Ref(idx)*mem.SlotSize
	cellRef := value.FromPair(v.mem.ReadSlot(slot)).Ref()
	if cellRef == 0 {
		return 0
	}
	return v.mem.ReadU32(mem.Ref(cellRef), id*4)
}

// runRecovered calls v.Run(), converting a panic (the OOB-access shape this hazard can also take,
// see the file doc) into a returned error instead of crashing the test binary, so this canary always
// fails as a clean, isolated test failure.
func runRecovered(v *VM) (got value.Value, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("PANIC during Run(): %v", r)
		}
	}()
	return v.Run()
}

func TestForOfRealmGCStaleIntrinsicCanary(t *testing.T) {
	// arrayIterNextFn, the for-of table and every other identity table are realm fields, CreateRealm's
	// install does not republish into module 0, and the realm snapshots are GC roots; the corruption
	// assertions below are inverted to pin that.
	src := `(function(){ var a=[1,2,3,4,5]; var s=0; for (var x of a) { s += x; } return s; })()`
	want := value.Number(15)
	p := compileProgram(t, src)

	type tierResult struct {
		corrupted bool // vm.arrayIterNextFn changed identity after CreateRealm
		cellStale bool // module 0's IntrinsicForOfTableConst slot0 changed too
		got       value.Value
	}

	run := func(t *testing.T, opts ...Option) tierResult {
		t.Helper()
		v := New(mem.New(1<<24, 1<<18), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}

		mainNext := v.arrayIterNextFn
		if mainNext == 0 {
			t.Fatalf("arrayIterNextFn was never captured for the main realm")
		}
		if got := forOfCellSlot(v, value.ForOfNextFnID); got != mainNext {
			t.Fatalf("baseline: module 0's IntrinsicForOfTableConst slot0=%d, want the main realm's arrayIterNextFn=%d", got, mainNext)
		}

		// Create a secondary realm (as new ShadowRealm / $262.createRealm do) and discard its global.
		secondaryGlobal, err := v.CreateRealm()
		if err != nil {
			t.Fatalf("CreateRealm: %v", err)
		}
		if !secondaryGlobal.IsObjectLike() {
			t.Fatalf("CreateRealm did not return an object global")
		}

		staleNext := v.arrayIterNextFn
		corrupted := staleNext != mainNext
		cellStale := forOfCellSlot(v, value.ForOfNextFnID) != mainNext

		// Force a real GC cycle, then churn allocations in the (now current-again) main realm across
		// several more sweeps, trying to get the allocator to reclaim/reuse the discarded realm.
		v.collect()
		for i := 0; i < 200; i++ {
			if _, err := v.EvalScript(`({a:1,b:2,c:[1,2,3],d:"garbage"})`); err != nil {
				t.Fatalf("churn eval #%d: %v", i, err)
			}
			if i%20 == 19 {
				v.collect()
			}
		}
		v.collect()

		got, err := runRecovered(v)
		if err != nil {
			if te, ok := err.(*ThrownError); ok && te.Value.IsObjectLike() {
				if nk, kerr := v.internPropKey("message"); kerr == nil {
					if msgV, found := v.getProp(te.Value.Ref(), nk); found && msgV.IsString() {
						t.Fatalf("Run threw: %s (value=%v) -- want 15, no exception", v.mem.ReadString(msgV.Ref()), te.Value)
					}
				}
			}
			t.Fatalf("Run: %v", err)
		}
		return tierResult{corrupted: corrupted, cellStale: cellStale, got: got}
	}

	tiers := []struct {
		name string
		opts []Option
	}{
		{"bytecode", nil},
		{"native", []Option{WithNative()}},
	}
	results := make(map[string]value.Value, len(tiers))
	for _, tc := range tiers {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			r := run(t, tc.opts...)
			results[tc.name] = r.got

			if r.corrupted {
				t.Errorf("CreateRealm changed vm.arrayIterNextFn: the caller's realm now sees the new realm's %%ArrayIteratorPrototype%%.next")
			}
			if r.cellStale {
				t.Errorf("CreateRealm repatched module 0's IntrinsicForOfTableConst cell with the new realm's refs")
			}

			if r.got != want {
				t.Fatalf("for-of over a dense array in the CALLER's realm, after the guard-table corruption above: got %v, want %v -- this is exactly the miscompile the corruption was feared to cause", r.got, want)
			}
		})
	}
	if len(results) == 2 && results["bytecode"] != results["native"] {
		t.Errorf("tier disagreement: bytecode=%v native=%v", results["bytecode"], results["native"])
	}

	// Mirror image: the same source as script code inside the secondary realm via EvalInRealm. Native is
	// skipped: eval'd code never lowers to native (see mainConstBodyRef's doc comment).
	for _, tc := range []struct {
		name string
		opts []Option
	}{
		{"bytecode", nil},
	} {
		tc := tc
		t.Run("inside-secondary-realm/"+tc.name, func(t *testing.T) {
			v := New(mem.New(1<<24, 1<<18), tc.opts...)
			if err := v.LoadProgram(p); err != nil {
				t.Fatalf("LoadProgram: %v", err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			secondaryGlobal, err := v.CreateRealm()
			if err != nil {
				t.Fatalf("CreateRealm: %v", err)
			}
			got, err := v.EvalInRealm(secondaryGlobal.Ref(), src)
			if err != nil {
				t.Fatalf("EvalInRealm: %v", err)
			}
			if got != want {
				t.Fatalf("for-of run INSIDE the secondary realm: got %v, want %v", got, want)
			}
		})
	}
}
