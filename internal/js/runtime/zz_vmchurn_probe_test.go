package runtime

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/mem"
)

// A host that creates a VM per request — and a fuzz worker, which runs thousands of inputs in ONE
// process — both depend on a closed VM releasing everything it took. Anything retained
// process-globally shows up here as unbounded growth across iterations.
func TestZZVMChurnDoesNotLeak(t *testing.T) {
	run := func(src string, native bool) {
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		v := New(mem.New(8<<20, 128<<10), opts...)
		defer v.Close()
		if err := v.InstallBuiltins(); err != nil {
			return
		}
		v.SetDeadline(time.Now().Add(20 * time.Millisecond))
		v.EvalScript(src)
	}
	srcs := []string{
		`var o={}; for(var i=0;i<40;){ o["k"+i]=i }`, // the shape both fuzz workers died on
		`var a=[]; for(;;){ a.push({x:1}) }`,
		`class C { #x=1; get x(){return this.#x} } new C().x`,
		`/(a+)+b/.test("aaaaaaaaaaaaaaaaaaaaaaac")`,
		`function f(n){ return n<2?n:f(n-1)+f(n-2) } f(18)`,
	}
	var ms runtime.MemStats
	sample := func() uint64 {
		runtime.GC()
		runtime.ReadMemStats(&ms)
		return ms.HeapAlloc
	}
	for i := 0; i < 200; i++ { // warm up: first-use caches settle
		run(srcs[i%len(srcs)], i%2 == 0)
	}
	base := sample()
	const n = 2000
	for i := 0; i < n; i++ {
		run(srcs[i%len(srcs)], i%2 == 0)
	}
	after := sample()
	grew := float64(after) - float64(base)
	t.Logf("%d VM create/run/Close cycles: heap %.1f MiB -> %.1f MiB (%+.1f MiB, %+.0f B/cycle)",
		n, float64(base)/(1<<20), float64(after)/(1<<20), grew/(1<<20), grew/float64(n))
	if grew > 64<<20 {
		t.Errorf("heap grew %.1f MiB over %d cycles — a closed VM is retaining state process-globally",
			grew/(1<<20), n)
	}
}

// The same question for the fuzz target's exact shape: does the PROCESS keep growing when the only
// thing varying is the source text? (Distinct sources are the eval case; here they are distinct
// PROGRAMS, which register no eval module.)
func TestZZDistinctProgramChurn(t *testing.T) {
	var ms runtime.MemStats
	sample := func() uint64 {
		runtime.GC()
		runtime.ReadMemStats(&ms)
		return ms.HeapAlloc
	}
	one := func(i int) {
		v := New(mem.New(4<<20, 64<<10))
		defer v.Close()
		if err := v.InstallBuiltins(); err != nil {
			return
		}
		v.SetDeadline(time.Now().Add(10 * time.Millisecond))
		v.EvalScript(fmt.Sprintf(`var o%d={}; o%d.k%d = %d; o%d.k%d`, i, i, i, i, i, i))
	}
	for i := 0; i < 200; i++ {
		one(i)
	}
	base := sample()
	const n = 3000
	for i := 0; i < n; i++ {
		one(1000 + i)
	}
	after := sample()
	grew := float64(after) - float64(base)
	t.Logf("%d DISTINCT-source VM cycles: heap %.1f MiB -> %.1f MiB (%+.1f MiB, %+.0f B/cycle)",
		n, float64(base)/(1<<20), float64(after)/(1<<20), grew/(1<<20), grew/float64(n))
	if grew > 64<<20 {
		t.Errorf("heap grew %.1f MiB over %d cycles", grew/(1<<20), n)
	}
}
