package js

import (
	"context"
	"runtime"
	"testing"
	"time"
)

// settle runs the Go collector until cleanups (which release pins) have had a chance to run.
func settle() {
	for i := 0; i < 3; i++ {
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
}

func heapAlloc() uint64 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.HeapAlloc
}

// Creating and closing Runtimes -- native, timed, running compiled Programs -- leaves no goroutine
// (deadline timers, context hooks) and no Go heap behind.
func TestRuntimeChurnDoesNotLeak(t *testing.T) {
	p, err := Compile("churn.js", `function f(n){ let s = 0; for (let i = 0; i < n; i++) s += i; return s } f(1000)`)
	if err != nil {
		t.Fatal(err)
	}
	churn := func(n int) {
		for i := 0; i < n; i++ {
			r, err := New(WithTimeout(time.Second), WithMemoryLimit(8<<20))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.RunProgram(p); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			if _, err := r.RunScriptContext(ctx, "c.js", `[1,2,3].map(x => x * 2).join()`); err != nil {
				t.Fatal(err)
			}
			cancel()
			r.Close()
		}
	}
	churn(20) // warm the per-type caches and the Program's lowering
	settle()
	g0, h0 := runtime.NumGoroutine(), heapAlloc()
	churn(200)
	settle()
	g1, h1 := runtime.NumGoroutine(), heapAlloc()
	t.Logf("goroutines %d -> %d, Go heap %d KB -> %d KB", g0, g1, h0>>10, h1>>10)
	if g1 > g0+2 {
		t.Errorf("goroutines grew %d -> %d over 200 Runtimes", g0, g1)
	}
	if h1 > h0+16<<20 {
		t.Errorf("Go heap grew %d KB -> %d KB over 200 Runtimes", h0>>10, h1>>10)
	}
}

// Results Go drops free their cells before the arena fills, though they are few and the loop makes
// little Go garbage: each holds a large share of the arena.
func TestDroppedLargeResultsAreFreed(t *testing.T) {
	r := newRT(t, WithMemoryLimit(64<<20))
	mk, err := r.RunString(`(() => new Uint8Array(6 << 20))`)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 100 {
		if _, err := r.Call(mk, Value{}); err != nil {
			t.Fatalf("call %d: %v (arena %d MB)", i, err, r.MemoryUsed()>>20)
		}
	}
}

// One long-lived Runtime converting Go data, running timed and interrupted calls, fits in a small
// arena and leaks no goroutine or Go heap. The arena is the sharp edge: a Value Go dropped holds its
// cells until the Go collector runs its cleanup, and this loop makes little Go garbage, so without
// maybeCollect's Go-GC fallback the pinned garbage filled a 4 MB arena long before then.
func TestLongLivedRuntimeIsBounded(t *testing.T) {
	r, err := New(WithMemoryLimit(4 << 20))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	type rec struct {
		Name string            `js:"name"`
		Vals []float64         `js:"vals"`
		Meta map[string]string `js:"meta"`
	}
	sum, err := r.RunString(`(o => o.vals.reduce((a, b) => a + b, 0) + o.name.length)`)
	if err != nil {
		t.Fatal(err)
	}
	round := func(n int) {
		for i := 0; i < n; i++ {
			v := must(t)(r.ToValue(rec{Name: "item", Vals: []float64{1, 2, 3, float64(i)}, Meta: map[string]string{"k": "v"}}))
			if _, err := CallAs[float64](r, sum, v); err != nil {
				t.Fatalf("round %d: %v", i, err)
			}
			if _, err := ExportAs[rec](r, v); err != nil {
				t.Fatalf("round %d: %v", i, err)
			}
			if i%5000 == 0 {
				r.SetTimeout(10 * time.Millisecond)
				if _, err := r.RunString(`for(;;){}`); err == nil {
					t.Fatal("the timeout did not fire")
				}
				r.SetTimeout(0)
			}
		}
	}
	round(10000)
	settle()
	g0, h0 := runtime.NumGoroutine(), heapAlloc()
	round(100000)
	settle()
	g1, h1 := runtime.NumGoroutine(), heapAlloc()
	t.Logf("goroutines %d -> %d, Go heap %d KB -> %d KB, arena now %d KB", g0, g1, h0>>10, h1>>10, r.MemoryUsed()>>10)
	if g1 > g0+2 {
		t.Errorf("goroutines grew %d -> %d", g0, g1)
	}
	if h1 > h0+16<<20 {
		t.Errorf("Go heap grew %d KB -> %d KB", h0>>10, h1>>10)
	}
}
