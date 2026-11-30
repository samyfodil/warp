package js

import (
	"context"
	"errors"
	"os"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// Endless loops of each kind the loop check has to cover. spin is the tight counted loop; svc takes
// a service exit every iteration; cold has a service only on an arm the hot path never takes; host
// calls a Go function every iteration; nested runs a bounded inner loop, which has no check of its own,
// inside the endless one.
var yieldShapes = []struct{ name, warm, run string }{
	{"tight", spin, `f(-1)`},
	{"svc", `function f(n){ var o = {}, s = 0; for (var i = 0; i < n || n < 0; i = i + 1) { o["k" + (i & 7)] = i; s = s + 1; } return s; }
for (var k = 0; k < 2000; k = k + 1) f(20);
`, `f(-1)`},
	{"cold", `function f(n){ var s = 0, t = ""; for (var i = 0; i < n || n < 0; i = i + 1) { s = s + i; if (i === -5) t = t + i; } return s; }
for (var k = 0; k < 2000; k = k + 1) f(100);
`, `f(-1)`},
	{"host", `function f(n){ var s = 0; for (var i = 0; i < n || n < 0; i = i + 1) { s = add(s, 1); } return s; }
for (var k = 0; k < 2000; k = k + 1) f(20);
`, `f(-1)`},
	{"nested", `function f(n){ var s = 0; for (var j = 0; j < n || n < 0; j = j + 1) { for (var i = 0; i < 8; i = i + 1) { s = s + i; } } return s; }
for (var k = 0; k < 2000; k = k + 1) f(20);
`, `f(-1)`},
}

func yieldRuntime(t testing.TB, opts ...Option) *Runtime {
	r, err := New(opts...)
	if err != nil {
		t.Fatal(err)
	}
	r.Set("add", Fn2(func(a, b int) int { return a + b }))
	return r
}

// A native loop must yield to Go (docs/55): while another goroutine forces collections, a
// stop-the-world would otherwise wait on the loop forever and the deadline that ends it could never
// fire. The test's own watchdog is a goroutine too, so a regression hangs the process: run it under an
// external timeout. ZZ_LOOPYIELD_SHAPE=<name> runs one shape.
func TestNativeLoopYieldsToGC(t *testing.T) {
	var stop atomic.Bool
	defer stop.Store(true)
	go func() {
		for !stop.Load() {
			runtime.GC()
		}
	}()
	only := os.Getenv("ZZ_LOOPYIELD_SHAPE")
	for _, sh := range yieldShapes {
		if only != "" && sh.name != only {
			continue
		}
		for i := range 20 {
			r := yieldRuntime(t)
			if _, err := r.RunString(sh.warm); err != nil {
				t.Fatalf("%s: warm: %v", sh.name, err)
			}
			r.SetTimeout(50 * time.Millisecond)
			t0 := time.Now()
			if _, err := r.RunString(sh.run); !errors.Is(err, ErrTimeout) {
				t.Fatalf("%s round %d: timeout: err = %v", sh.name, i, err)
			}
			if el := time.Since(t0); el > 5*time.Second {
				t.Errorf("%s round %d: stopped after %v", sh.name, i, el)
			}
			r.Close()
			r = yieldRuntime(t)
			if _, err := r.RunString(sh.warm); err != nil {
				t.Fatalf("%s: warm: %v", sh.name, err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(50*time.Millisecond, cancel)
			_, err := r.RunScriptContext(ctx, "c.js", sh.run)
			if !errors.Is(err, ErrInterrupted) || !errors.Is(err, context.Canceled) {
				t.Fatalf("%s round %d: cancel: err = %v", sh.name, i, err)
			}
			r.Close()
		}
	}
}

// The cost per iteration of each shape's loop.
func BenchmarkLoopYieldShapes(b *testing.B) {
	for _, sh := range yieldShapes {
		b.Run(sh.name, func(b *testing.B) {
			r := yieldRuntime(b)
			defer r.Close()
			if _, err := r.RunString(sh.warm); err != nil {
				b.Fatal(err)
			}
			f, _ := r.Get("f")
			n := must(b)(r.ToValue(10000))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := r.Call(f, Value{}, n); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
