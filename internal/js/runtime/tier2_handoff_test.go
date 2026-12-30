//go:build amd64 || arm64

package runtime

import (
	"maps"
	"testing"

	"github.com/samyfodil/warp/internal/hot"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Tier-2 code pastes the templates baseline code links, so it hands the same instructions to Go. The
// collector is held off: a full allocation buffer hands off whichever instruction allocates, and how
// often follows from when collections run, not from the tier. A new body's sites miss their caches
// once, hence the handful of handoffs allowed either way.
//
// Ablate: have emitter.generic paste HandoffTemplate for NEWARRAY; tier 2 counts its handoffs.
func TestHotTierHandoffs(t *testing.T) {
	const src = `(function(){
		class P { constructor(x) { this.x = x; } }
		class Q extends P { constructor(y) { super(y); this.y = y; } }
		const f = [function(n) {
			let t = 0;
			for (let i = 0; i < n; i++) {
				const a = [i, i + 1];
				a.push(i);
				for (const x of a) t += x;
				const s = "s" + i, o = { a, s };
				t += new P(i).x + new Q(i).y + o.s.length + (o.a[0] in a ? 1 : 0) + Math.max(i, 2);
			}
			return t;
		}][0];
		let t = 0; for (let k = 0; k < 20; k++) t += f(200); return t; })()`
	defer mem.SetPacedLimitForTest(false)()
	p := compileProgram(t, "String("+src+")")
	run := func(tiered bool) (string, map[string]int, Tier2Stats) {
		if tiered {
			defer SetTier2ForTest("b", 2)()
			defer SetTier2HotForTest(40)()
			defer hot.SetSpeculateForTest(0)()
		}
		v := New(mem.New(1<<28, 1<<19), WithNative(), WithHandoffCensus())
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		v.HoldCollection()
		got, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		s, err := v.toStringErr(value.Value(got))
		if err != nil {
			t.Fatal(err)
		}
		st, _ := v.Tier2Stats()
		return s, maps.Clone(v.HandoffCensus()), st
	}
	want, base, _ := run(false)
	got, tiered, st := run(true)
	if got != want {
		t.Fatalf("tier 2 = %q, baseline = %q", got, want)
	}
	if st.Installed == 0 {
		t.Fatalf("no tier-2 code: %+v", st)
	}
	all := maps.Clone(base)
	maps.Copy(all, tiered)
	for op := range all {
		if d := tiered[op] - base[op]; d < -2 || d > 2 {
			t.Errorf("%s: %d handoffs under tier 2, %d in baseline", op, tiered[op], base[op])
		}
	}
}
