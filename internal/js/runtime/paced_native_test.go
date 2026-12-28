//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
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

// TestPacedNativeAllocOff is the ablation: with pacing off the same loop collects far less often.
func TestPacedNativeAllocOff(t *testing.T) {
	const budget = 1 << 20
	defer mem.SetYoungBudgetForTest(budget)()
	defer mem.SetPacedLimitForTest(false)()
	if sweeps, paced := pacedSweeps(t), uint64(pacedAlloc/budget); sweeps >= paced*9/10 {
		t.Fatalf("pacing off still collected %d times (paced would be ~%d): the paced test proves nothing", sweeps, paced)
	}
}
