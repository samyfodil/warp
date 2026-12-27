//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/unitcache"
)

// TestTier2Profile: a function of a cached unit that went hot in one run is recorded in the unit's
// profile record at Close, and the next run's VM starts its counter at the tick (one call from warm);
// a run without the second tier writes nothing.
//
// Ablate: make profiledCounter return false; the second run's counter starts at warm.
func TestTier2Profile(t *testing.T) {
	evalCacheMu.Lock()
	saved := evalCache
	evalCacheMu.Unlock()
	defer func() {
		evalCacheMu.Lock()
		evalCache = saved
		evalCacheMu.Unlock()
	}()
	defer SetTier2ThresholdsForTest(4, 16)()
	c := &mapUnitCache{units: map[unitcache.Key][]byte{}}
	const src = `(function () { function hot(n) { let s = 0; for (let i = 0; i < n; i++) s += i; return s } let t = 0; for (let i = 0; i < 20000; i++) t += hot(10); return t })()`
	run := func(opts ...Option) (*VM, func()) {
		t.Helper()
		evalCacheMu.Lock()
		evalCache = make(map[evalCacheKey]*evalCacheEntry, evalCacheMax)
		evalCacheMu.Unlock()
		v := New(mem.New(64<<20, 1<<20), opts...)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		v.SetUnitCache(c)
		res, err := v.EvalScriptNamed("prof.js", src)
		if err != nil {
			t.Fatal(err)
		}
		if got := v.toString(res); got != "900000" {
			t.Fatalf("result %q", got)
		}
		return v, v.Close
	}
	record := func() []byte {
		for _, d := range c.units {
			if len(d) > 3 && string(d[:3]) == "wpr" {
				return d[4:]
			}
		}
		return nil
	}
	v1, done1 := run(WithNative(), WithTier2("relink"))
	st, _ := v1.Tier2Stats()
	done1()
	rec := record()
	if rec == nil {
		t.Fatalf("no profile record after a run whose function went hot: tier 2 %+v", st)
	}
	puts := c.puts
	_, done2 := run(WithNative())
	done2()
	if c.puts != puts {
		t.Fatal("a run without the second tier wrote")
	}
	v, done := run(WithNative(), WithTier2("relink"))
	defer done()
	started, named := 0, 0
	for art := range v.profiled {
		for i := range art.Funcs {
			if i < len(rec) && rec[i]&3 == profHot {
				named++
				if c, ok := v.profiledCounter(art, i); ok && c == 0 {
					started++
				}
			}
		}
	}
	if named == 0 || started != named {
		t.Fatalf("record %v: %d of the %d functions it names hot start at the tick", rec, started, named)
	}
}
