package runtime

import (
	"errors"
	"testing"
	"time"

	"strconv"

	"github.com/samyfodil/warp/internal/mem"
)

// TestArenaCapPacingIsNotQuadratic: reaching the arena cap must not be O(cap^2). HeapPressure is polled at every
// bytecode instruction; with a fixed watermark, once the live set passed cap-cap/4 and nothing was reclaimable, every
// instruction ran a full futile mark-sweep. The bound is far above the paced time and far below the quadratic one.
// Ablation: delete the pacing block at the end of mem.Sweep.
func TestArenaCapPacingIsNotQuadratic(t *testing.T) {
	v := New(mem.New(8<<20, 128<<10))
	defer v.Close()
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := v.EvalScript(`var a=[]; for(;;){ a.push({x:1,y:2}); }`)
	el := time.Since(start)

	if !errors.Is(err, mem.ErrOutOfMemory) {
		t.Fatalf("want a clean ErrOutOfMemory, got %v", err)
	}
	if el > 10*time.Second {
		t.Fatalf("took %v to reach the cap on an 8 MiB arena — the GC pacing regressed to a fixed "+
			"watermark, which is quadratic in the cap", el)
	}
	t.Logf("reached ErrOutOfMemory in %v", el)
}

// TestArenaChurnUnderPressureDoesNotOOM: the back-off keys on futility, not on live size. Nothing collects and
// retries when Alloc fails, so a workload holding a large live set while churning garbage must keep collecting on the
// original watermark; its sweeps reclaim and must not back off. The live set is most of the arena.
func TestArenaChurnUnderPressureDoesNotOOM(t *testing.T) {
	v := New(mem.New(8<<20, 128<<10))
	defer v.Close()
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	res, err := v.EvalScript(`
		var live = [];
		for (var i = 0; i < 20000; i++) { live.push({a:i, b:i+1}); }
		var sink = 0;
		for (var j = 0; j < 400000; j++) { var tmp = {p:j, q:[j, j+1]}; sink += tmp.p; }
		sink`)
	if err != nil {
		t.Fatalf("a churning workload with a large live set must not OOM: %v", err)
	}
	if got := v.ToString(res); got != "79999800000" {
		t.Fatalf("sink = %s, want 79999800000", got)
	}
}

// TestUnindexableObjectFailsFastInsteadOfScanning: the intern table and an object's property table keep an O(1) hash
// index; discarding it on allocation failure and scanning linearly made the approach to the cap quadratic. A required
// index (past propHashThreshold / ihInitCap) that cannot be allocated is a clean ErrOutOfMemory instead.
// Ablation: restore either fallback scan.
func TestUnindexableObjectFailsFastInsteadOfScanning(t *testing.T) {
	v := New(mem.New(8<<20, 128<<10))
	defer v.Close()
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := v.EvalScript(`var o={}; for(var i=0;;i++){ o["k"+i]=i; }`)
	el := time.Since(start)

	if !errors.Is(err, mem.ErrOutOfMemory) {
		t.Fatalf("want a clean ErrOutOfMemory, got %v", err)
	}
	if el > 10*time.Second {
		t.Fatalf("took %v to reach the cap — an object or intern table that cannot be indexed fell "+
			"back to a linear scan instead of failing", el)
	}
	t.Logf("reached ErrOutOfMemory in %v", el)
}

// The fail-fast must not fire while memory is healthy: objects far past propHashThreshold keep their indexes.
func TestLargeObjectsAndInternPopulationAreUnaffected(t *testing.T) {
	v := New(mem.New(128<<20, 1<<20))
	defer v.Close()
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	res, err := v.EvalScript(`
		var o = {}, n = 20000;
		for (var i = 0; i < n; i++) { o["k" + i] = i; }   // >> propHashThreshold, >> ihInitCap
		var sum = 0;
		for (var j = 0; j < n; j++) { sum += o["k" + j]; }
		sum === n * (n - 1) / 2 && Object.keys(o).length === n`)
	if err != nil {
		t.Fatalf("a healthy arena must index normally: %v", err)
	}
	if got := v.ToString(res); got != "true" {
		t.Fatalf("large-object round trip = %s, want true", got)
	}
}

// TestEvalUnitTableGrowthIsNotQuadratic: installNativeTable sized the native fn table to exactly len(vm.nat.Progs), so N
// registered units (every eval of a fresh source) allocated 16*N^2 bytes, and best-fit could never reuse a retired
// table. Ablation: size the cell to n and drop the n <= nativeTabCap fast path.
func TestEvalUnitTableGrowthIsNotQuadratic(t *testing.T) {

	const n = 2000
	m := mem.New(8<<20, 128<<10)
	v := New(m)
	defer v.Close()
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		// Distinct sources: the by-source module cache must miss so each eval registers a new unit.
		if _, err := v.EvalScript("var zz" + strconv.Itoa(i) + " = " + strconv.Itoa(i) + ";"); err != nil {
			t.Fatalf("eval #%d of %d: %v", i, n, err)
		}
	}
	// Retention is linear (~3.3 KB per unit, most of it the units' 64-byte inline cache entries); the
	// bound is far below the quadratic.
	if used := m.Used(); used > 7<<20 {
		t.Fatalf("%d eval units retain %d bytes — the fn table is being exact-sized again", n, used)
	} else {
		t.Logf("%d eval units, arena used %d bytes (%.0f B/unit)", n, used, float64(used)/n)
	}
}
