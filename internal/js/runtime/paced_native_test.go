//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// pacedSrc is 800000 eight-key literals, one 232-byte cell each (~180 MiB), born in ONE native loop, so
// every collection the tests count is the loop's own. Its body takes no handoff, which collects under
// pressure whatever the pacing: no element store, and no key past the direct block.
const pacedSrc = `(function(){ var keep={v:0}; var s=0; for(var i=0;i<800000;i=i+1){ var o={a:1,b:2,c:3,d:4,e:5,f:6,g:7,z:i}; keep.v=o; s=s+o.z; } return s; })()`

const pacedAlloc = 800000 * 232

// pacedSweeps builds a native-tier VM for pacedSrc, warms it, and counts the collections of one Run.
// The heap controller's factor is pinned at its least: measured from the collector's and the
// mutator's speeds (about 3.2 here), it gives the ~500 KB a VM holds after its bootstrap (the
// megamorphic cache's 64 KiB and the builtins' shapes in it) more room than the young budget, a
// collection every 1.12 MiB, and the count would follow the machine's timing, not the pacing.
func pacedSweeps(t *testing.T) uint64 {
	t.Helper()
	defer mem.SetGrowingFactorForTest(1.1)()
	p := compileProgram(t, pacedSrc)
	v := New(mem.New(1<<28, 1<<20), WithNative())
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
	}
	g0 := v.mem.SweepGen()
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	return v.mem.SweepGen() - g0
}

// TestPacedNativeAllocCollects: a native loop that allocates inline collects at the young budget's
// pace, not when it has walked the whole reclaimed buffer. With no pacing its collections come only
// when the inline bump reaches a buffer's end, a count that follows where the buffers happen to end
// (54 or 101 at this budget as the heap's base moves by 512 bytes); paced, one per budget, within
// a tenth.
func TestPacedNativeAllocCollects(t *testing.T) {
	const budget = 1 << 20
	defer mem.SetYoungBudgetForTest(budget)()
	sweeps, want := pacedSweeps(t), uint64(pacedAlloc/budget)
	t.Logf("%d sweeps for ~%d budgets of allocation", sweeps, want)
	if sweeps < want*9/10 {
		t.Fatalf("%d sweeps, want about %d: the native loop is not collecting at the young budget's pace", sweeps, want)
	}
}

// TestPacedNativeTriggerHolds: between two collections a native loop whose Go instructions and kernels
// allocate past the trigger (an array's cell and its elements, a push that grows them, an iterator)
// allocates no more than about a young budget.
//
// Ablate: see TestPacedLimitHoldsPastTheTrigger; each lets the loop run on to the buffer's end.
func TestPacedNativeTriggerHolds(t *testing.T) {
	const src = `(function(){ var s=0; for(var i=0;i<100000;i=i+1){ var a=[i,i]; a.push(i,i,i); var v=a.values(); var o={a:1,b:2,c:3,d:4,e:5,f:6,g:7,z:i}; s=s+a.length+v.next().value+o.z; } return s; })()`
	const budget = 1 << 20
	defer mem.SetYoungBudgetForTest(budget)()
	defer mem.SetGrowingFactorForTest(1.1)()
	for _, gen := range []bool{false, true} {
		p := compileProgram(t, src)
		m := mem.New(1<<28, 1<<20)
		m.SetGenerational(gen)
		v := New(m, WithNative())
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		var after, most uintptr
		var n int
		v.SetGCObserver(func(start bool, typ GCType) {
			switch {
			case typ == GCIncrementalMarking:
				// An incremental mark's start, not a collection.
			case !start:
				// Used counts a dead cell until a lazy sweep reaches it.
				v.mem.FinishSweep()
				after = v.mem.Used()
			case n > 0:
				most = max(most, v.mem.Used()-after)
				fallthrough
			default:
				n++
			}
		})
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
		if n < 10 {
			t.Fatalf("generational %v: %d collections: the loop proves nothing", gen, n)
		}
		if most > budget+budget/4 {
			t.Errorf("generational %v: %d KB allocated between two of %d collections, budget %d KB", gen, most>>10, n, budget>>10)
		}
	}
}

// TestPacedNativeDeferred: inside a host call, where no collection can run, the first miss past the
// trigger lifts the pacing: the loop goes on allocating inline.
//
// Ablate: drop DeferPacing from collectAtExit, and every allocation past the trigger is a handoff.
func TestPacedNativeDeferred(t *testing.T) {
	const src = `apply(function(){ var keep={v:0}; var s=0; for(var i=0;i<100000;i=i+1){ var o={a:1,b:2,c:3,d:4,e:5,f:6,g:7,z:i}; keep.v=o; s=s+o.z; } return s; })`
	defer mem.SetYoungBudgetForTest(1 << 20)()
	defer mem.SetGrowingFactorForTest(1.1)()
	p := compileProgram(t, "String("+src+")")
	v := New(mem.New(1<<28, 1<<20), WithNative(), WithHandoffCensus())
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	apply, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		return vm.Call(args[0], value.Undefined, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("apply", apply); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	s, err := v.toStringErr(value.Value(got))
	if err != nil || s != "4999950000" {
		t.Fatalf("got %q, %v", s, err)
	}
	total := 0
	for _, n := range v.HandoffCensus() {
		total += n
	}
	if total > 200 {
		t.Fatalf("%d handoffs: %v", total, v.HandoffCensus())
	}
}

// TestPacedNativeAllocOff is the ablation: with pacing off the same loop collects far less often.
func TestPacedNativeAllocOff(t *testing.T) {
	const budget = 1 << 20
	defer mem.SetYoungBudgetForTest(budget)()
	defer mem.SetPacedLimitForTest(false)()
	if sweeps, paced := pacedSweeps(t), uint64(pacedAlloc/budget); sweeps >= paced*9/10 {
		t.Fatalf("pacing off still collected %d times (paced would be ~%d): the paced test proves nothing", sweeps, paced)
	}
}
