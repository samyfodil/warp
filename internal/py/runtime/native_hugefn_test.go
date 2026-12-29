package runtime

import (
	goruntime "runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestNativeHugeFunction: a generated function past maxNativeInstrs gets no baseline code, even with
// every function linked at its first run, and the linker keeps no buffer the size of a large
// function's code once it is linked. test_sys_settrace's 100,000-line function took over 2 GB
// otherwise.
func TestNativeHugeFunction(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	// run runs a program calling a function of lines appends, four instructions each, and returns its
	// statistics and the Go heap the runtime holds after it.
	run := func(lines int, native bool) (Stats, int64) {
		src := "def f(o):\n" + strings.Repeat("    o.append(0)\n", lines) + "o = []\nf(o)\nprint(len(o))\n"
		art, err := compiler.Compile(src, "t.py")
		if err != nil {
			t.Fatal(err)
		}
		var before, after goruntime.MemStats
		goruntime.GC()
		goruntime.ReadMemStats(&before)
		var out progOut
		r, err := New(art, Options{MaxStack: 1 << 20, Out: &out, Host: hostos.Real(), NoNative: !native, NativeEager: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(out.String()); got != strconv.Itoa(lines) {
			t.Fatalf("native=%v: printed %q, want %d", native, got, lines)
		}
		goruntime.GC()
		goruntime.ReadMemStats(&after)
		goruntime.KeepAlive(r)
		return r.Stats, int64(after.HeapAlloc) - int64(before.HeapAlloc)
	}

	small, _ := run(10, true)
	huge, _ := run(maxNativeInstrs/4+1, true)
	if small.Linked != huge.Linked+1 {
		t.Errorf("linked %d functions with a small f, %d with a huge one: want the huge one left out", small.Linked, huge.Linked)
	}

	// f's code is some 20 MB, and the buffer it is linked in as large.
	const lines = 4000
	_, interpreted := run(lines, false)
	_, native := run(lines, true)
	if more := native - interpreted; more > 8<<20 {
		t.Errorf("the runtime holds %d MB more Go heap with f linked than interpreted: the linker keeps its buffers", more>>20)
	}
}
