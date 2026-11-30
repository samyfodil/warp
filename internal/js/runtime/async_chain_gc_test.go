package runtime

// The fire-and-forget async chain vs the collector: regression test for the reachability roots (liveReacts / livePromCells
// in vm.go, gc.go, promise.go, and the deep source/derived marking in markReaction, object.go).
//
// Shape: p.then(async () => { await ...; await ...; }).then(tail) with nothing in userland holding the intermediate
// promises. Every link past the first hop is reachable only through reaction records, and two links live only in Go
// locals for a whole JS segment (the reaction runReaction popped; makeAsync's result promise during the first segment).
// Any unmarked link and a collection while pending silently drops the tail: the program completes minus the reactions.
//
// Ablations: remove the liveReacts append in runReaction, the livePromCells append in makeAsync, or revert
// markReaction's markPromiseCell calls to bare mem.Mark.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestAsyncChainTailSurvivesGCStress collects at every safe point while the chain is pending and asserts every segment
// ran, in order ("a", "x"/"y", and "!", the tail .then, the first thing to vanish when a link goes unmarked).
func TestAsyncChainTailSurvivesGCStress(t *testing.T) {
	src := `
		var hits = "";
		function later(v, ms) {
			return new Promise(function (resolve) {
				var p = Promise.resolve();
				var end = Date.now() + ms;
				(function check() {
					if (Date.now() < end) { p.then(check); } else { resolve(v); }
				})();
			});
		}
		Promise.resolve(1).then(async function (n) {
			hits += "a";
			hits += await later("x", 15);
			hits += await later("y", 15);
		}).then(function () { hits += "!"; }, function (e) { hits += "E"; });
		"main-done"`
	m := mem.New(1<<22, 1<<16)
	v := loadVM(t, m, src)
	defer v.Close()
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	m.SetGCStress(true)
	_, err := v.Run()
	m.SetGCStress(false)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	got, gerr := v.GetProperty(v.GlobalThis(), "hits")
	if gerr != nil {
		t.Fatalf("read hits: %v", gerr)
	}
	if s := v.ToString(got); s != "axy!" {
		t.Fatalf("hits = %q, want \"axy!\" — a missing tail means a pending-chain link went unmarked", s)
	}
}
