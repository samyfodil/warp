package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestEvalModuleReuseIsBoundedBySourceSet pins module reuse per distinct source: evalCache is a
// 128-entry LRU, so a working set past it recompiled to fresh artifact pointers and registered a
// new module each time. Expected: one module per distinct source.
//
// Modules are never freed, and evicting them would be unsound: registerModule hands each a block
// of flat function ids in append-only tables, and a function value's target IS a flat id.
func TestEvalModuleReuseIsBoundedBySourceSet(t *testing.T) {
	v := New(mem.New(64<<20, 1<<20))
	defer v.Close()
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	// A working set deliberately LARGER than the artifact cache, so every lookup after the first pass
	// misses and recompiles. Without reuse-by-key this grows by workingSet on every round.
	const workingSet = evalCacheMax * 2
	const rounds = 10
	for round := 0; round < rounds; round++ {
		for i := 0; i < workingSet; i++ {
			if _, err := v.EvalScript(fmt.Sprintf("%d+1", i)); err != nil {
				t.Fatalf("round %d, source %d: %v", round, i, err)
			}
		}
	}
	if got := len(v.modules); got > workingSet+2 { // +2: slack for the main unit and any harness unit
		t.Fatalf("%d modules after %d rounds over a %d-source working set — a recompiled source must "+
			"reuse its module, not register a new one (pre-fix this reached %d)",
			got, rounds, workingSet, workingSet*rounds)
	}
}

// A repeat of the SAME source must stay flat, and the values must stay correct: reuse returns an
// already-registered module, so a bug there would show up as a stale result rather than a leak.
func TestEvalModuleReuseKeepsResultsCorrect(t *testing.T) {
	v := New(mem.New(64<<20, 1<<20))
	defer v.Close()
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	// Cycle a working set past the cache twice, checking every answer both times.
	for round := 0; round < 2; round++ {
		for i := 0; i < evalCacheMax*2; i++ {
			res, err := v.EvalScript(fmt.Sprintf("%d+1", i))
			if err != nil {
				t.Fatalf("round %d source %d: %v", round, i, err)
			}
			if got, want := v.ToString(res), fmt.Sprint(i+1); got != want {
				t.Fatalf("round %d: eval(%q) = %s, want %s — a reused module returned another "+
					"source's result", round, fmt.Sprintf("%d+1", i), got, want)
			}
		}
	}
	// An eval that DEFINES a global and one that reads it must still agree after recompiles.
	if _, err := v.EvalScript("var reuseProbe = 41;"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < evalCacheMax*2; i++ { // flush the artifact cache
		if _, err := v.EvalScript(fmt.Sprintf("%d+2", i)); err != nil {
			t.Fatal(err)
		}
	}
	res, err := v.EvalScript("reuseProbe + 1")
	if err != nil {
		t.Fatal(err)
	}
	if got := v.ToString(res); got != "42" {
		t.Fatalf("reuseProbe + 1 = %s, want 42", got)
	}
}
