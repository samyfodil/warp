package python

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// panicModes are the ways a runtime runs a program: interpreted, hot functions in machine code and
// every function in machine code, each with and without the accelerator modules.
func panicModes() map[string][]Option {
	modes := map[string][]Option{}
	for name, set := range map[string]Option{
		"bytecode": func(c *config) { c.opts.NoNative = true },
		"native":   func(*config) {},
		"eager":    func(c *config) { c.opts.NativeEager = true },
	} {
		modes[name] = []Option{set}
		modes[name+"/noaccel"] = []Option{set, WithoutAccelerators()}
	}
	return modes
}

// panicRT is a runtime with boom, a Go function that panics, and guard and rawguard, a NewFunc and
// a NewRawFunc function that call their argument and recover a panic out of the call.
func panicRT(t *testing.T, opts ...Option) *Runtime {
	rt, _ := newRT(t, opts...)
	boom, err := rt.NewFunc("boom", func([]Value, map[string]Value) (Value, error) { panic(errors.New("boom")) })
	if err != nil {
		t.Fatal(err)
	}
	guard, err := rt.NewFunc("guard", func(args []Value, _ map[string]Value) (res Value, err error) {
		defer func() {
			if p := recover(); p != nil {
				res, err = Value{}, nil
			}
		}()
		return args[0].Call()
	})
	if err != nil {
		t.Fatal(err)
	}
	rawguard, err := rt.NewRawFunc("rawguard", func(c RawCall) (res Raw, err error) {
		defer func() {
			if p := recover(); p != nil {
				res, err = Raw{}, nil
			}
		}()
		_, err = c.Lend(c.Arg(0)).Call()
		return Raw{}, err
	})
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]Value{"boom": boom, "guard": guard, "rawguard": rawguard} {
		if err := rt.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := rt.Exec("defs.py", `
import sys
def deep(n, *a):
    if n == 0:
        boom([n])
    try:
        deep(n - 1, *a)
    finally:
        pass
def count(n):
    return 0 if n == 0 else 1 + count(n - 1)
def gen():
    boom()
    yield 1
def where():
    return sys._getframe(1).f_code.co_name
`); err != nil {
		t.Fatal(err)
	}
	return rt
}

func checkAfter(t *testing.T, rt *Runtime, what string) {
	t.Helper()
	if err := rt.Exec("check.py", `
r = count(900)
assert r == 900, r
def f():
    return where()
w = f()
assert w == 'f', 'caller frame is ' + w
`); err != nil {
		t.Errorf("%s: %v", what, err)
	}
	if len(rt.args) != 0 {
		t.Errorf("%s: %d arguments left", what, len(rt.args))
	}
}

// recovered runs f, recovering a panic out of it as an embedder may, and reports whether one came.
func recovered(f func()) (panicked bool) {
	defer func() { panicked = recover() != nil }()
	f()
	return false
}

// TestPanicLeavesOutermostCallPy: a Go function's panic leaves the facade call to the embedder's
// recover, ten times, each through 150 Python frames.
func TestPanicLeavesOutermostCallPy(t *testing.T) {
	for mode, opts := range panicModes() {
		rt := panicRT(t, opts...)
		deep, err := rt.Eval("deep")
		if err != nil {
			t.Fatal(err)
		}
		n, err := rt.Int(150)
		if err != nil {
			t.Fatal(err)
		}
		guard, _ := rt.Eval("guard")
		boom, _ := rt.Eval("boom")
		for i := range 10 {
			for what, call := range map[string]func(){
				"Exec":    func() { rt.Exec("p.py", "deep(150)") },
				"Call":    func() { deep.Call(n) },
				"CallAny": func() { deep.CallAny(150, "x", []int{1}) },
				// Go calling Go functions, no Python around them.
				"direct": func() { boom.Call(deep) },
				"nested": func() { guard.Call(boom) },
			} {
				if got := recovered(call); got != (what != "nested") {
					t.Fatalf("%s %s %d: panicked %v", mode, what, i, got)
				}
				if len(rt.args) != 0 {
					t.Fatalf("%s %s %d: %d arguments left", mode, what, i, len(rt.args))
				}
			}
		}
		checkAfter(t, rt, mode)
	}
}

// TestPanicThroughGeneratorPy: a generator's body panics out of next() to the embedder; the generator
// then is as one whose body raised: finished.
func TestPanicThroughGeneratorPy(t *testing.T) {
	for mode, opts := range panicModes() {
		rt := panicRT(t, opts...)
		if err := rt.Exec("g.py", "it = gen()"); err != nil {
			t.Fatal(err)
		}
		recovered(func() { rt.Exec("g.py", "next(it)") })
		if err := rt.Exec("g2.py", "assert next(it, 'done') == 'done'"); err != nil {
			t.Errorf("%s: generator after panic: %v", mode, err)
		}
		// Under guard: a Go function recovers it.
		if err := rt.Exec("g3.py", `
it2 = gen()
guard(lambda: next(it2))
assert next(it2, 'done') == 'done'
`); err != nil {
			t.Errorf("%s: generator after a recovered panic: %v", mode, err)
		}
	}
}

// TestHostRecoversPanicPy: guard and rawguard recover the panic out of 150 Python frames, ten times,
// and return to the Python that called them.
func TestHostRecoversPanicPy(t *testing.T) {
	for mode, opts := range panicModes() {
		rt := panicRT(t, opts...)
		if err := rt.Exec("h.py", `
def caller(g):
    g(lambda: deep(150))
    return where()
for g in (guard, rawguard):
    w = caller(g)
    assert w == 'caller', 'after guard, the caller frame is ' + w
    for i in range(10):
        g(lambda: deep(150, "x", [i]))
        g(boom)
`); err != nil {
			t.Errorf("%s: %v", mode, err)
		}
		checkAfter(t, rt, fmt.Sprintf("guard, %s", mode))
	}
}

// TestPanicGeneratorDeallocPy: a generator whose body a recovered panic unwound, its registers in
// the stack window the panic left, dies after the window was reused by other frames.
func TestPanicGeneratorDeallocPy(t *testing.T) {
	rt := panicRT(t)
	if err := rt.Exec("gd.py", `
import gc
class Box:
    def __init__(self, v): self.v = v
def gen2():
    a = [Box(i) for i in range(50)]
    b = {'k': Box(7)}
    boom()
    yield a, b
def reuse(n):
    xs = [Box(n), Box(n + 1), [Box(n)] * 3]
    return xs if n == 0 else reuse(n - 1)
keep = []
for i in range(30):
    it = gen2()
    guard(lambda: next(it))
    keep.append(reuse(20))
    del it
    gc.collect()
for xs in keep:
    assert xs[0].v == 0 and xs[1].v == 1 and xs[2][0].v == 0, (xs[0].v, xs[1].v)
`); err != nil {
		t.Errorf("%v", err)
	}
}

// TestPanicThroughClose: a panic out of the shutdown leaves the runtime's lock free.
func TestPanicThroughClose(t *testing.T) {
	rt, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Set("boom", mustFunc(t, rt, func([]Value, map[string]Value) (Value, error) { panic("boom") })); err != nil {
		t.Fatal(err)
	}
	// An exception out of an atexit callback is printed, a panic is not caught.
	if err := rt.Exec("a.py", "import atexit\natexit.register(boom)"); err != nil {
		t.Fatal(err)
	}
	if !recovered(func() { rt.Close() }) {
		t.Fatal("Close: no panic")
	}
	// Another goroutine's call takes the lock, which the panic must have left free.
	done := make(chan error)
	go func() { done <- rt.Exec("b.py", "1") }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the runtime is still locked")
	}
}

func mustFunc(t *testing.T, rt *Runtime, fn Func) Value {
	f, err := rt.NewFunc("f", fn)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// panicWriter panics on a write while armed.
type panicWriter struct{ armed bool }

func (w *panicWriter) Write(p []byte) (int, error) {
	if w.armed {
		panic("write")
	}
	return len(p), nil
}

// TestHostRecoversWriterPanicPy: the panic guard recovers comes from no Go function under it, the
// program's standard output, so only the frames left tell.
func TestHostRecoversWriterPanicPy(t *testing.T) {
	w := &panicWriter{}
	rt := panicRT(t, WithStdio(nil, w, w))
	arm, err := rt.NewFunc("arm", func([]Value, map[string]Value) (Value, error) {
		w.armed = !w.armed
		return Value{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Set("arm", arm); err != nil {
		t.Fatal(err)
	}
	if err := rt.Exec("w.py", `
def speak():
    print("x" * 100000, flush=True)
def caller():
    arm()
    guard(speak)
    arm()
    return where()
w = caller()
assert w == 'caller', 'after guard, the caller frame is ' + w
`); err != nil {
		t.Error(err)
	}
}

// TestDirectCallRecoversPanicPy: a Go function calls another directly, which recovers a panic, and
// goes on into Python before it returns.
func TestDirectCallRecoversPanicPy(t *testing.T) {
	rt := panicRT(t)
	outer, err := rt.NewFunc("outer", func(args []Value, _ map[string]Value) (Value, error) {
		guard, err := rt.Get("guard")
		if err != nil {
			return Value{}, err
		}
		if _, err := guard.Call(args[0]); err != nil {
			return Value{}, err
		}
		where, err := rt.Get("where")
		if err != nil {
			return Value{}, err
		}
		return where.Call()
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Set("outer", outer); err != nil {
		t.Fatal(err)
	}
	if err := rt.Exec("d.py", `
def caller():
    return outer(lambda: deep(150))
w = caller()
assert w == 'caller', 'after guard, the caller frame is ' + w
`); err != nil {
		t.Error(err)
	}
}
