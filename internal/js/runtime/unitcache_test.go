package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/unitcache"
)

// mapUnitCache is a UnitCache in memory that counts what it is asked.
type mapUnitCache struct {
	units      map[unitcache.Key][]byte
	gets, puts int
}

func (c *mapUnitCache) Get(k unitcache.Key) []byte { c.gets++; return c.units[k] }
func (c *mapUnitCache) Put(k unitcache.Key, d []byte) {
	c.puts++
	c.units[k] = append([]byte(nil), d...)
}

// TestUnitCache: a named script compiled by one VM is read back by the next instead of compiled,
// and runs the same; eval code is never stored; a damaged unit is refused and compiled again.
func TestUnitCache(t *testing.T) {
	evalCacheMu.Lock()
	saved := evalCache
	evalCacheMu.Unlock()
	fresh := func() {
		evalCacheMu.Lock()
		evalCache = make(map[evalCacheKey]*evalCacheEntry, evalCacheMax)
		evalCacheMu.Unlock()
	}
	defer func() {
		evalCacheMu.Lock()
		evalCache = saved
		evalCacheMu.Unlock()
	}()
	c := &mapUnitCache{units: map[unitcache.Key][]byte{}}
	const src = `function f(n) { return n < 2 ? n : f(n - 1) + f(n - 2) } eval("f(10)") + new Error("x").stack.split("\n")[1].trim()`
	run := func() string {
		t.Helper()
		fresh()
		v := New(mem.New(64<<20, 1<<20))
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		v.SetUnitCache(c)
		res, err := v.EvalScriptNamed("unit.js", src)
		if err != nil {
			t.Fatal(err)
		}
		return v.toString(res)
	}
	first := run()
	if c.puts != 1 || len(c.units) != 1 {
		t.Fatalf("after the first run: %d puts, %d units (want 1, 1: eval code is not stored)", c.puts, len(c.units))
	}
	second := run()
	if second != first || c.puts != 1 {
		t.Fatalf("read back: %q (want %q), %d puts", second, first, c.puts)
	}
	for k, d := range c.units {
		d[len(d)/2] ^= 0xFF
		c.units[k] = d
	}
	third := run()
	if third != first || c.puts != 2 {
		t.Fatalf("damaged unit: %q (want %q), %d puts (want a recompile and a new put)", third, first, c.puts)
	}
}
