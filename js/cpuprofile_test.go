package js

import (
	"io"
	"runtime/pprof"
	"testing"
	"time"
)

// TestCPUProfileInAsyncBodies runs async functions' bodies, entered from machine code with no
// return address on the stack, under Go's CPU profiler, whose signal lands in them and in the
// kernels they call: its unwinder must stop at the call rather than find it its own caller.
func TestCPUProfileInAsyncBodies(t *testing.T) {
	if !NativeSupported() {
		t.Skip("no machine code on this platform")
	}
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := pprof.StartCPUProfile(io.Discard); err != nil {
		t.Skip("a CPU profile is already running:", err)
	}
	defer pprof.StopCPUProfile()
	if _, err := r.RunScript("async.js", `
const o = {a: 1, b: 2, get c() { return this.a; }};
async function f(o) { let s = 0; for (let i = 0; i < 2000; i++) s += o.a + o.b + o.c; return s; }
let n = 0;
function run() { for (let k = 0; k < 2000; k++) f(o).then(v => { n += v; }); }
`); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
		if _, err := r.RunScript("run.js", "run()"); err != nil {
			t.Fatal(err)
		}
	}
}
