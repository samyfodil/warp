package runtime

import (
	"math/rand/v2"
	"runtime"
	"strconv"
	"sync/atomic"
	"testing"
)

// A loop yield in a function with handlers keeps a register only a handler reads. Go runs at the
// yield and may take any FP or SIMD register (its arm64 ChaCha8 refill loads V30 and V31), so the
// resume reloads every promoted register, as an exit in such a function does; otherwise the next
// exit's spill of the whole register file writes the clobbered value over `only`'s slot, which the
// inner catch then reads.
//
// Ablate: give the yield stubs YieldLive's set alone when the prog has handlers; on arm64 `only`
// comes back as garbage (it is promoted to D31 here).
func TestNativeLoopYieldKeepsHandlerOnlyRegister(t *testing.T) {
	var yields atomic.Int64
	ZZYieldExitHook = func() {
		yields.Add(1)
		for range 256 {
			rand.Uint64()
		}
	}
	defer func() { ZZYieldExitHook = nil }()
	var stop atomic.Bool
	defer stop.Store(true)
	go func() {
		for !stop.Load() {
			runtime.GC()
		}
	}()
	const n = 3000000
	src := `
function mt(x) { if (x) throw new Error("m" + x); return 0; }
function g(n) {
  var s = 0, only = {v: "only"}, r = "";
  try { for (var i = 0; i < n; i++) { var t = "s" + i; s += t.length; } mt(1); }
  catch (e) { r = e.message; try { mt(2); } catch (e2) { r += ":" + only.v + ":" + e2.message; } }
  return r + ":" + s;
}
g(` + strconv.Itoa(n) + `)`
	s := 0
	for i := range n {
		s += 1 + len(strconv.Itoa(i))
	}
	want := "m1:only:m2:" + strconv.Itoa(s)
	for rep := range 20 {
		if got := evalWithStress(t, src, false, WithNative()); got != want {
			t.Fatalf("rep %d: got %q, want %q", rep, got, want)
		}
	}
	if yields.Load() == 0 {
		t.Fatal("no yield exit while collections ran")
	}
}
