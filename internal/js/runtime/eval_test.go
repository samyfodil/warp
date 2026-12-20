package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
)

// TestEval exercises indirect eval end to end: completion value, global-scope sharing both ways,
// non-string passthrough, host builtins reachable from eval'd code, escaping closures / cross-unit
// calls (the linker payoff), and SyntaxError on a bad parse.
func TestEval(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"completion value", `eval("1+2")`, 3},
		{"statements completion", `eval("var a=10; a*2")`, 20},
		{"reads caller global", `var g = 7; eval("g + 1")`, 8},
		{"writes caller global", `eval("var y = 5"); y * 2`, 10},
		{"non-string passthrough", `eval(42)`, 42},
		{"no-arg is undefined", `eval() === undefined ? 1 : 0`, 1},
		{"host builtin from eval", `eval("Math.max(3, 7)")`, 7},
		{"nested eval", `eval("eval('6 * 7')")`, 42},
		{"escaping closure", `var f = eval("(function(){ return 42; })"); f()`, 42},
		{"eval calls caller function", `function dbl(n){ return n*2; } eval("dbl(21)")`, 42},
		{"caller calls eval-made fn", `var inc = eval("(function(n){ return n + 1; })"); inc(inc(40))`, 42},
		{"syntax error is catchable", `var r = 0; try { eval("("); } catch (e) { if (e instanceof SyntaxError) { r = 1; } } r`, 1},
		{"repeated eval same source", `eval("3+4"); eval("3+4"); eval("3+4")`, 7},
		{"throw propagates to caller catch", `var r = 0; try { eval("throw 42;"); } catch (e) { r = e; } r`, 42},
		{"generator defined in eval", `eval("function* g(){ yield 7; } g().next().value")`, 7},
		{"closure captures across eval", `var mk = eval("(function(x){ return function(){ return x; }; })"); mk(9)()`, 9},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}

// TestEvalModuleMemo checks that evaluating the same source twice in one VM builds its module once:
// the second eval reuses the registered module rather than registering a second. modules[0] is the
// main program, so one distinct eval source means exactly two modules.
func TestEvalModuleMemo(t *testing.T) {
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, `eval("100"); eval("100"); eval("100")`)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(v.moduleByArt) != 1 {
		t.Fatalf("moduleByArt has %d entries, want 1 (one distinct eval source)", len(v.moduleByArt))
	}
	if len(v.modules) != 2 {
		t.Fatalf("modules has %d entries, want 2 (main + one eval unit)", len(v.modules))
	}
}

// TestEvalCacheEviction verifies the fixed-size cache evicts the fewest-hit entry when full. It
// swaps in a private cache so it can't disturb (or be disturbed by) other tests sharing the global.
func TestEvalCacheEviction(t *testing.T) {
	evalCacheMu.Lock()
	saved := evalCache
	evalCache = make(map[evalCacheKey]*evalCacheEntry, evalCacheMax)
	evalCacheMu.Unlock()
	defer func() {
		evalCacheMu.Lock()
		evalCache = saved
		evalCacheMu.Unlock()
	}()

	dummy := func() *evalCacheEntry { return &evalCacheEntry{art: &bytecode.Artifact{}} }
	k := func(s string) evalCacheKey { return evalCacheKey{src: s} }
	// Fill the cache to capacity; give "keep" extra hits so it is not the eviction victim.
	for i := 0; i < evalCacheMax; i++ {
		evalCachePut(k("a"+itoa(uint32(i))), dummy())
	}
	for i := 0; i < 5; i++ {
		evalCacheGet(k("a0")) // bump a0's hit count
	}
	// One more insertion must evict (a low-hit entry), keeping size at the cap and a0 alive.
	evalCachePut(k("zzz-overflow"), dummy())
	evalCacheMu.Lock()
	size := len(evalCache)
	_, a0Alive := evalCache[k("a0")]
	_, overflowIn := evalCache[k("zzz-overflow")]
	evalCacheMu.Unlock()
	if size != evalCacheMax {
		t.Fatalf("cache size %d, want %d after overflow", size, evalCacheMax)
	}
	if !a0Alive {
		t.Error("a0 (most-hit) was evicted; eviction should drop the fewest-hit entry")
	}
	if !overflowIn {
		t.Error("freshly inserted entry missing after eviction")
	}
}

// TestCompileScriptArtifactCached: compiling a script's source again under the same name reuses the
// unit (V8's compilation cache, which node's new vm.Script(sameSource) hits), a unit runs in each VM
// it is handed to, and another name compiles its own.
//
// Ablate: CompileScriptArtifact without the evalCacheGet lookup -- the second compile is a new unit.
func TestCompileScriptArtifactCached(t *testing.T) {
	src := "Uint8Array.name + ':' + (typeof zzCompileCachedProbe)"
	a, err := CompileScriptArtifact("evalmachine.<anonymous>", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := CompileScriptArtifact("evalmachine.<anonymous>", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("the same source and name compiled a second unit")
	}
	if c, err := CompileScriptArtifact("other.js", src, 0); err != nil || c == a {
		t.Fatalf("another name shared the unit (%v)", err)
	}
	// The features a parse is without are the cache's too: using parses with them and not without.
	using := "{ using x = null; }"
	if _, err := CompileScriptArtifact("u.js", using, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := CompileScriptArtifact("u.js", using, FeatureExplicitResourceManagement); err == nil {
		t.Fatal("using compiled without explicit resource management")
	}
	for i, key := range []any{"k1", "k2"} {
		vm := New(mem.New(1<<22, 1<<16))
		if err := vm.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		got, err := vm.RunArtifact("evalmachine.<anonymous>", b, key)
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		if s := vm.ToString(got); s != "Uint8Array:undefined" {
			t.Fatalf("run %d = %q", i, s)
		}
	}
	if _, err := CompileScriptArtifact("x.js", "let = ;", 0); err == nil {
		t.Fatal("a syntax error compiled")
	}
}
