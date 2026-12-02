//go:build amd64 || arm64

package runtime

import (
	"runtime"
	"sync/atomic"
	"testing"
)

// A native loop takes resumable yield exits while Go asks its goroutine to stop (docs/55), and its
// state survives them.
func TestNativeLoopYieldCount(t *testing.T) {
	// Nothing past SP lives across a yield (docs/66 §3, scratch): loop code keeps every register
	// homed today, and the poison keeps it that way if that changes.
	ZZPoisonOutArea = true
	defer func() { ZZPoisonOutArea = false }()
	var n atomic.Int64
	ZZYieldExitHook = func() { n.Add(1) }
	defer func() { ZZYieldExitHook = nil }()
	var stop atomic.Bool
	defer stop.Store(true)
	go func() {
		for !stop.Load() {
			runtime.GC()
		}
	}()
	const iters = 300000000
	ret, _ := runAccessorTier(t, `function f(n){ var s=0; for(var i=0;i<n;i=i+1){ s=(s+i)%1000003; } return s; }
for(var k=0;k<2000;k=k+1) f(100);
f(300000000)`, true)
	want := 0
	for i := 0; i < iters; i++ {
		want = (want + i) % 1000003
	}
	if got := ret.Number(); got != float64(want) {
		t.Fatalf("f = %v, want %v", got, want)
	}
	if n.Load() == 0 {
		t.Fatal("no yield exit while collections ran")
	}
}
