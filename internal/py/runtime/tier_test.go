package runtime

import (
	"bytes"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// nativeProgram exercises what the baseline tier's islands meet: forward jumps around branches, loops
// whose back edges hand off, handlers, a raise caught in a caller, generators resumed mid-function,
// a closure, and reference counts a slot write changes (docs/75).
const nativeProgram = `import sys
def f(n):
    s = 0
    for i in range(n):
        if i % 3 == 0:
            s += i
        elif i % 3 == 1:
            s -= 1
        else:
            pass
    return s
print(f(1000))
def g(n):
    for i in range(n):
        try:
            if i == 2:
                raise ValueError(i)
            yield i
        except ValueError as e:
            yield -e.args[0]
        finally:
            pass
print(list(g(5)))
def h(x):
    return 1 / x if x else h(x + 1) + 1 / x
try:
    h(0)
except ZeroDivisionError as e:
    print("caught", e, e.__traceback__.tb_next.tb_lineno)
def adder(k):
    def add(v):
        return v + k if k else v
    return add
print(adder(3)(4), adder(0)(4))
o = object()
before = sys.getrefcount(o)
def keep(x, n):
    l = []
    for _ in range(n):
        if x is not None:
            l.append(x)
    return len(l)
print(keep(o, 10), sys.getrefcount(o) - before)
class D:
    def __del__(self):
        print("del")
def drop():
    d = D()
    if d:
        d = None
    print("after")
drop()
def overwrite():
    d = D()
    d = 1
    print("after overwrite", d)
overwrite()
def moves(o, n):
    a = o
    b = a
    t = (1, "s", 2.5, None)
    for _ in range(n):
        c = b
        b = a
        a = c
        t = (1, "s", 2.5, None)
    return sys.getrefcount(o), t
base = sys.getrefcount(o)
n, t = moves(o, 7)
print(n - base, sys.getrefcount(o) - base, t)
def spin(n):
    i = 0
    while i < n:
        i += 1
    return i
print(spin(100000))
`

// TestNativeMatchesInterpreter runs nativeProgram on the interpreter and on the baseline tier, with
// every function linked at its first run and with only hot ones, and checks the outputs match and the
// tier ran code.
func TestNativeMatchesInterpreter(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	run := func(native bool) (string, Stats) {
		art, err := compiler.Compile(nativeProgram, "t.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{MaxStack: 1 << 20, Out: &out, Host: hostos.Real(), NoNative: !native})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("native=%v: %v\n%s", native, err, out.String())
		}
		return out.String(), r.Stats
	}
	defer SetNoNativeForTest(false)()
	want, _ := run(false)
	// Every function linked at its first run, and only hot ones, some mid-run at a loop's back edge.
	for _, threshold := range []uint32{0, 64} {
		restore := SetNativeThresholdForTest(threshold)
		got, st := run(true)
		restore()
		if got != want {
			t.Errorf("threshold %d: native output:\n%s\ninterpreter output:\n%s", threshold, got, want)
		}
		if st.NativeRuns == 0 {
			t.Errorf("threshold %d: the baseline tier ran no code", threshold)
		}
	}
}

// TestNativeLoopYieldsGIL: a thread that wakes while the main thread runs a loop in machine code gets
// the GIL before the loop ends, as at the interpreter's back edges: the back-edge check yields to Go,
// and the driver hands the back edge to the interpreter, whose switch point lets the thread run.
func TestNativeLoopYieldsGIL(t *testing.T) {
	defer SetNoNativeForTest(false)()
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	// spin's answer is read with no call after the loop: a call is a switch point of its own.
	const src = `import threading, time
ran = []
def spin(n):
    i = 0
    s = 0
    while i < n:
        s += i
        i += 1
    return 1 if ran else 0
spin(100)
def worker():
    time.sleep(0.05)
    ran.append(1)
t = threading.Thread(target=worker)
t.start()
seen = spin(10**8)
t.join()
print(seen)
`
	art, err := compiler.Compile(src, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := New(art, Options{MaxStack: 1 << 20, Out: &out, Host: hostos.Real()})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "1" {
		t.Errorf("the thread ran during the native loop: %s, want 1", got)
	}
}
