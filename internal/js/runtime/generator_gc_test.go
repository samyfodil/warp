package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestGeneratorHandlerStacksAreCollected: a generator or async function's own try-handler stack
// lives as long as the generator does. Completed and abandoned ones leave none behind after a
// collection, and a suspended one keeps its handlers across collections, including a stack that grew
// while a collection ran under it: it still catches after a resume.
//
// Ablate: pin in leaveGenHandlers instead of unpinning — every stack survives; drop the Mark in
// markGeneratorFrame — the suspended generators' stacks are swept and reused, and the probe's throw
// never finds its catch (it hangs).
func TestGeneratorHandlerStacksAreCollected(t *testing.T) {
	v := finRegVM(t, finRegChurn+`
		function* g(n) { try { yield n; } catch (e) { yield "caught " + e; } }
		async function f(n) { try { await null; return n; } catch (e) { return -1; } }
		function* deep() {
			try { try { try { try { try { try { try { try { try {
				churn();
				yield 1;
			} finally {} } finally {} } finally {} } finally {} } finally {} } finally {} } finally {} } finally {} } catch (e) { yield "deep " + e; }
		}
		var kept = g(0); kept.next();
		var keptDeep = deep(); keptDeep.next();
		for (var i = 0; i < 2000; i++) {
			var it = g(i); it.next(); it.next();
			var dropped = g(i); dropped.next();
			f(i);
		}
		dropped = it = null;
		churn();
	`)
	forceCollect(v)
	stacks := 0
	v.mem.Walk(func(_ mem.Ref, h *mem.CellHeader) bool {
		if h.Tag == value.TagHandlers {
			stacks++
		}
		return true
	})
	if stacks > 3+maxSpareHandlers {
		t.Errorf("%d handler stacks survive a collection, want the VM's, the two suspended generators' and the spares", stacks)
	}
	if got := finRegProbe(t, v, `churn(), kept.throw("x").value + ", " + keptDeep.throw("y").value`); got != "caught x, deep y" {
		t.Errorf("suspended generators' handlers after collections: got %q", got)
	}
}

// TestGeneratorBodiesCollect: a generator body driven by next() (directly, by for-of or by a spread),
// and an async generator's driven by its next(), collects as any JS does: each makes far more garbage
// than the arena holds, and the generator survives it.
//
// Ablate: drop the hostLifted++ in stepSync (or in asyncGenRequest) — the body runs out of memory. Drop
// stepSync's holdRoots and TestCallsGapTiers' spreads of a generator fail under GC stress on the native
// tier, whose spread holds the generator only in Go.
func TestGeneratorBodiesCollect(t *testing.T) {
	for name, src := range map[string]string{
		"next":      `function* g() { churn(); churn(); yield 1; } var it = g(); it.next();`,
		"for-of":    `function* g() { yield 1; churn(); churn(); yield 2; } for (var x of g()) {}`,
		"spread":    `function* g() { yield 1; churn(); churn(); yield 2; } if ([...g()].join() !== "1,2") throw new Error("spread");`,
		"async gen": `async function* g() { yield 1; churn(); churn(); yield 2; } (async () => { for await (var x of g()) {} })();`,
	} {
		t.Run(name, func(t *testing.T) {
			finRegVM(t, finRegChurn+src)
		})
	}
}
