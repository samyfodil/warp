package python

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"reflect"
	goruntime "runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"weak"

	pyrt "github.com/samyfodil/warp/internal/py/runtime"
)

func newRT(t *testing.T, opts ...Option) (*Runtime, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	rt, err := New(append([]Option{WithStdio(nil, &out, &out), WithMemoryLimit(64 << 20)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := rt.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return rt, &out
}

// A memory cap past the 4 GiB a 32-bit ref reaches is refused: cells there took truncated refs.
func TestNewRejectsCapPastRefs(t *testing.T) {
	if rt, err := New(WithMemoryLimit(5 << 30)); err == nil {
		rt.Close()
		t.Fatal("New(WithMemoryLimit(5 GiB)) succeeded")
	}
}

func TestExecEvalGetSet(t *testing.T) {
	rt, out := newRT(t)
	if err := rt.Exec("setup", "import json\nx = json.dumps({'a': [1, 2]})\nprint('hi', __name__)"); err != nil {
		t.Fatal(err)
	}
	x, err := rt.Get("x")
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := x.Export(); s != `{"a": [1, 2]}` {
		t.Errorf("x = %v", s)
	}
	if err := rt.Set("data", map[string]any{"k": []any{1, "two", 3.5, nil, true, []byte("b")}}); err != nil {
		t.Fatal(err)
	}
	v, err := rt.Eval("(data['k'][1].upper(), 2**100, len(data['k']))")
	if err != nil {
		t.Fatal(err)
	}
	got, err := v.Export()
	if err != nil {
		t.Fatal(err)
	}
	want := []any{"TWO", new(big.Int).Lsh(big.NewInt(1), 100), int64(6)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Export = %#v, want %#v", got, want)
	}
	if err := rt.Exec("flush", "import sys\nsys.stdout.flush()"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "hi __main__") {
		t.Errorf("stdout %q", out.String())
	}
}

func TestExceptions(t *testing.T) {
	rt, _ := newRT(t)
	err := rt.Exec("boom.py", "def f():\n    raise ValueError('bad thing')\nf()\n")
	var e *Exception
	if !errors.As(err, &e) {
		t.Fatalf("err = %v (%T)", err, err)
	}
	if e.Type != "ValueError" || e.Message != "bad thing" || !strings.Contains(e.Traceback, `File "boom.py", line 2, in f`) {
		t.Errorf("exception %+v", e)
	}
	if args, _ := e.Value.GetAttr("args"); args.String() != "('bad thing',)" {
		t.Errorf("args %v", args)
	}
	var x *Exit
	if err := rt.Exec("exit", "raise SystemExit(3)"); !errors.As(err, &x) || x.Code != 3 {
		t.Errorf("SystemExit: %v", err)
	}
}

func TestGoFunctions(t *testing.T) {
	rt, _ := newRT(t)
	add, err := rt.NewFunc("add", func(args []Value, kw map[string]Value) (Value, error) {
		a, err := args[0].Int64()
		if err != nil {
			return Value{}, err
		}
		b := int64(1)
		if v, ok := kw["by"]; ok {
			if b, err = v.Int64(); err != nil {
				return Value{}, err
			}
		}
		return rt.ToValue(a + b)
	})
	if err != nil {
		t.Fatal(err)
	}
	fail, err := rt.NewFunc("fail", func([]Value, map[string]Value) (Value, error) {
		return Value{}, errors.New("go says no")
	})
	if err != nil {
		t.Fatal(err)
	}
	reraise, err := rt.NewFunc("reraise", func(args []Value, _ map[string]Value) (Value, error) {
		_, err := args[0].Call()
		return Value{}, err
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]Value{"add": add, "fail": fail, "reraise": reraise} {
		if err := rt.Set(name, f); err != nil {
			t.Fatal(err)
		}
	}
	src := `import types
r = [add(1), add(1, by=41), type(add) is type(len), isinstance(add, types.BuiltinFunctionType), repr(add), add.__name__, add.__self__, add.__module__]
try:
    fail()
except RuntimeError as e:
    r.append(str(e))
def boom():
    raise KeyError('k')
try:
    reraise(boom)
except KeyError as e:
    r.append(repr(e))
`
	if err := rt.Exec("calls", src); err != nil {
		t.Fatal(err)
	}
	r, _ := rt.Get("r")
	got, err := r.Export()
	if err != nil {
		t.Fatal(err)
	}
	want := []any{int64(2), int64(42), true, true, "<built-in function add>", "add", nil, nil, "go says no", "KeyError('k')"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v\nwant %#v", got, want)
	}
}

func TestModules(t *testing.T) {
	var rt *Runtime
	rt, _ = newRT(t, WithModule("hosty", func(m *Module) error {
		if err := m.Set("VERSION", "1.2"); err != nil {
			return err
		}
		if err := m.Set("f", Func(func([]Value, map[string]Value) (Value, error) { return Value{}, nil })); !errors.Is(err, errGoFunc) {
			return fmt.Errorf("Set of a Func = %v, want errGoFunc", err)
		}
		return m.Func("greet", func(args []Value, _ map[string]Value) (Value, error) {
			s, err := args[0].Str()
			if err != nil {
				return Value{}, err
			}
			return rt.ToValue("hello " + s)
		})
	}), WithModule("broken", func(*Module) error { return errors.New("cannot init") }))
	src := `import sys, hosty
r = [hosty.greet('go'), hosty.VERSION, hosty.greet.__self__ is hosty, hosty.greet.__module__, repr(hosty.greet), 'hosty' in sys.builtin_module_names, hosty.__spec__.origin]
try:
    import broken
except RuntimeError as e:
    r.append(str(e))
r.append('broken' in sys.modules)
`
	if err := rt.Exec("mods", src); err != nil {
		t.Fatal(err)
	}
	r, _ := rt.Get("r")
	got, _ := r.Export()
	want := []any{"hello go", "1.2", true, "hosty", "<built-in function greet>", true, "built-in", "cannot init", false}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v\nwant %#v", got, want)
	}
}

// TestValuesSurviveCollections holds values from Go across collections that free everything else,
// and checks that the pins of values Go dropped are released.
func TestValuesSurviveCollections(t *testing.T) {
	rt, _ := newRT(t)
	held, err := rt.Eval("[str(i) * 10 for i in range(1000)]")
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := rt.Exec("churn", "import gc\nfor i in range(20000):\n    x = [i] * 50\ngc.collect()"); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := held.Len(); err != nil || n != 1000 {
		t.Fatalf("held list: %d %v", n, err)
	}
	if s, _ := held.GetItem(999); s.String() != strings.Repeat("999", 10) {
		t.Errorf("held[999] = %v", s)
	}
	for range 200 {
		if _, err := rt.Eval("object()"); err != nil {
			t.Fatal(err)
		}
	}
	goruntime.GC()
	time.Sleep(10 * time.Millisecond)
	if _, err := rt.Eval("0"); err != nil {
		t.Fatal(err)
	}
	if free := len(rt.r.PinsFree()); free < 150 {
		t.Errorf("only %d pins released of 200 values dropped", free)
	}
}

// TestThreadsRunBetweenCalls starts a Python thread and checks it makes progress while Go holds no
// call into the runtime.
func TestThreadsRunBetweenCalls(t *testing.T) {
	rt, _ := newRT(t)
	if err := rt.Exec("t", "import threading, time\nn = 0\nstop = False\ndef work():\n    global n\n    while not stop:\n        n += 1\n        time.sleep(0.001)\nth = threading.Thread(target=work)\nth.start()"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	n, err := rt.Eval("n")
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := n.Int64(); c < 5 {
		t.Errorf("the thread ran %d times in 100ms between calls", c)
	}
	if err := rt.Exec("t", "stop = True\nth.join()"); err != nil {
		t.Fatal(err)
	}
}

// TestCallsFromGoroutines: calls from several goroutines take turns, each waiting for the one
// running, while a Go function the program calls, from a call or from one of its threads, calls
// back into the runtime as part of it.
func TestCallsFromGoroutines(t *testing.T) {
	rt, _ := newRT(t)
	back, err := rt.NewFunc("back", func(args []Value, _ map[string]Value) (Value, error) {
		k, err := args[0].Int64()
		if err != nil {
			return Value{}, err
		}
		scale, err := rt.Get("scale")
		if err != nil {
			return Value{}, err
		}
		s, err := scale.Int64()
		if err != nil {
			return Value{}, err
		}
		return rt.ToValue(k * s)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Set("back", back); err != nil {
		t.Fatal(err)
	}
	src := `import threading
scale = 3
done = False
def f(n):
    s = []
    for i in range(n):
        s.append(back(i))
    return sum(s)
def spin():
    while not done:
        back(1)
th = threading.Thread(target=spin)
th.start()
`
	if err := rt.Exec("conc", src); err != nil {
		t.Fatal(err)
	}
	f, err := rt.Get("f")
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 4)
	for range 4 {
		go func() {
			for range 100 {
				v, err := f.CallAny(50)
				if err != nil {
					errs <- err
					return
				}
				if n, err := v.Int64(); err != nil || n != 3*1225 {
					errs <- fmt.Errorf("f(50) = %v, %v; want %d", v, err, 3*1225)
					return
				}
			}
			errs <- nil
		}()
	}
	for range 4 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if err := rt.Exec("conc", "done = True\nth.join()"); err != nil {
		t.Fatal(err)
	}
}

func TestInterrupt(t *testing.T) {
	rt, _ := newRT(t)
	go func() {
		time.Sleep(50 * time.Millisecond)
		rt.Interrupt()
	}()
	if err := rt.Exec("loop", "while True:\n    pass"); !errors.Is(err, ErrInterrupted) {
		t.Fatalf("the loop ended with %v", err)
	}
	if v, err := rt.Eval("1 + 1"); err != nil {
		t.Fatalf("after the interrupt: %v", err)
	} else if n, _ := v.Int64(); n != 2 {
		t.Errorf("1 + 1 = %d", n)
	}
}

// TestIntsPastSmall converts Go integers beyond the small ints' 62 bits: each is the Python int of
// its value, not a small int's payload.
func TestIntsPastSmall(t *testing.T) {
	rt, _ := newRT(t)
	for _, c := range []struct {
		x    any
		text string
	}{
		{int64(1 << 62), "4611686018427387904"},
		{int64(-1<<62 - 1), "-4611686018427387905"},
		{int64(math.MaxInt64), "9223372036854775807"},
		{int64(math.MinInt64), "-9223372036854775808"},
		{int(1 << 62), "4611686018427387904"},
		{uint64(math.MaxUint64), "18446744073709551615"},
		{uint64(1 << 62), "4611686018427387904"},
	} {
		if err := rt.Set("x", c.x); err != nil {
			t.Fatal(err)
		}
		ok, err := rt.Eval("type(x) is int and x == " + c.text + " and str(x + 0) == '" + c.text + "'")
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := ok.Bool(); !b {
			t.Errorf("%T %v: not the int %s in Python", c.x, c.x, c.text)
		}
		n, _ := new(big.Int).SetString(c.text, 10)
		for _, op := range []struct {
			src  string
			want *big.Int
		}{
			{"x + x", new(big.Int).Add(n, n)},
			{"x - (-x)", new(big.Int).Add(n, n)},
			{"x * 3", new(big.Int).Mul(n, big.NewInt(3))},
			{"-x - 1", new(big.Int).Sub(new(big.Int).Neg(n), big.NewInt(1))},
		} {
			got, err := rt.Eval("str(" + op.src + ")")
			if err != nil {
				t.Fatal(err)
			}
			if s, _ := got.Str(); s != op.want.String() {
				t.Errorf("%T %v: %s = %s, want %s", c.x, c.x, op.src, s, op.want)
			}
		}
		v, err := rt.ToValue(c.x)
		if err != nil {
			t.Fatal(err)
		}
		if b, err := v.BigInt(); err != nil || b.String() != c.text {
			t.Errorf("%T %v: BigInt %v %v", c.x, c.x, b, err)
		}
	}
}

// TestImmediateAccessors checks Bool, Int64 and Float64 of values all in their two words against
// what Python makes of the same values.
func TestImmediateAccessors(t *testing.T) {
	rt, _ := newRT(t)
	for _, src := range []string{"None", "True", "False", "0", "-7", "1 << 61", "0.0", "-0.0", "2.5", "float('nan')", "float('inf')"} {
		v, err := rt.Eval(src)
		if err != nil {
			t.Fatal(err)
		}
		truth, err := rt.Eval("bool(" + src + ")")
		if err != nil {
			t.Fatal(err)
		}
		want, _ := truth.Bool()
		if got, err := v.Bool(); err != nil || got != want {
			t.Errorf("Bool(%s) = %v %v, want %v", src, got, err, want)
		}
		if src == "None" {
			continue
		}
		f, err := rt.Eval("float(" + src + ")")
		if err != nil {
			t.Fatal(err)
		}
		wantF := math.Float64frombits(f.v.Payload)
		if got, err := v.Float64(); err != nil || math.Float64bits(got) != math.Float64bits(wantF) {
			t.Errorf("Float64(%s) = %v %v, want %v", src, got, err, wantF)
		}
		isInt, _ := rt.Eval("isinstance(" + src + ", int)")
		if b, _ := isInt.Bool(); b {
			i, _ := rt.Eval("str(int(" + src + "))")
			if got, err := v.Int64(); err != nil || strconv.FormatInt(got, 10) != i.String() {
				t.Errorf("Int64(%s) = %v %v, want %s", src, got, err, i)
			}
		} else if _, err := v.Int64(); err == nil {
			t.Errorf("Int64(%s): no error", src)
		}
	}
}

// TestExecGlobalsCached runs code compiled by Exec, whose global loads cache the __main__ names the
// program never names, hot enough for its machine code: a global rebound, a builtin shadowed and
// unshadowed, and a global deleted each read anew.
func TestExecGlobalsCached(t *testing.T) {
	rt, _ := newRT(t)
	src := `def f():
    return g
def h():
    return len('ab')
out = []
g = 1
out.append(sum(f() for _ in range(300)))
g = 2
out.append(sum(f() for _ in range(300)))
out.append(sum(h() for _ in range(300)))
len = lambda s: 7
out.append(sum(h() for _ in range(300)))
del len
out.append(sum(h() for _ in range(300)))
`
	if err := rt.Exec("globals", src); err != nil {
		t.Fatal(err)
	}
	if err := rt.Set("g", 5); err != nil {
		t.Fatal(err)
	}
	if err := rt.Exec("more", "out.append(sum(f() for _ in range(300)))\ndel g\ntry:\n    f()\nexcept NameError as e:\n    out.append(str(e))\n"); err != nil {
		t.Fatal(err)
	}
	out, _ := rt.Get("out")
	got, err := out.Export()
	if err != nil {
		t.Fatal(err)
	}
	want := []any{int64(300), int64(600), int64(600), int64(2100), int64(600), int64(1500), "name 'g' is not defined"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v\nwant %#v", got, want)
	}
}

// TestHostFuncSlotsReused makes Go functions whose predecessors the program and Go dropped, so their
// slots are reused, while some stay held: each call reaches its own function.
func TestHostFuncSlotsReused(t *testing.T) {
	rt, _ := newRT(t)
	var kept []Value
	for i := range 60 {
		f, err := rt.NewFunc(fmt.Sprintf("f%d", i), func([]Value, map[string]Value) (Value, error) { return rt.ToValue(i) })
		if err != nil {
			t.Fatal(err)
		}
		if err := rt.Set("cur", f); err != nil {
			t.Fatal(err)
		}
		if v, err := rt.Eval("cur()"); err != nil || v.v.Payload != uint64(i) {
			t.Fatalf("f%d: %v %v", i, v, err)
		}
		if i%10 == 0 {
			kept = append(kept, f)
		}
		if i%5 == 4 {
			goruntime.GC()
			if err := rt.Exec("gc", "import gc\ngc.collect()"); err != nil {
				t.Fatal(err)
			}
		}
	}
	for k, f := range kept {
		if v, err := f.Call(); err != nil || v.v.Payload != uint64(k*10) {
			t.Errorf("kept f%d: %v %v", k*10, v, err)
		}
	}
}

// TestBoundMethodsFromGo calls bound methods from Go: a builtin's and a Python function's.
func TestBoundMethodsFromGo(t *testing.T) {
	rt, _ := newRT(t)
	l, err := rt.Eval("[]")
	if err != nil {
		t.Fatal(err)
	}
	app, err := l.GetAttr("append")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if _, err := app.CallAny(i); err != nil {
			t.Fatal(err)
		}
	}
	if err := rt.Exec("cls", "class C:\n    def m(self, a, b):\n        return a * 10 + b\n"); err != nil {
		t.Fatal(err)
	}
	m, err := rt.Eval("C().m")
	if err != nil {
		t.Fatal(err)
	}
	v, err := m.CallAny(4, 2)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := l.Len(); n != 3 || v.v.Payload != 42 {
		t.Errorf("len %d, m(4, 2) = %v", n, v)
	}
}

// TestHostCallsInHotLoops calls Go functions from loops hot enough for machine code, which makes
// their calls and goes on past them without the interpreter where it can: errors caught in the
// loop, counted arguments and results, Go functions calling back into Python (which calls Go in
// turn) and collecting, and
// threads calling while the GIL switches between them. The arguments and results the Go functions
// held die once Go lets go of them: no reference is left over.
func TestHostCallsInHotLoops(t *testing.T) {
	rt, out := newRT(t)
	mk := func(name string, fn Func) {
		f, err := rt.NewFunc(name, fn)
		if err != nil {
			t.Fatal(err)
		}
		if err := rt.Set(name, f); err != nil {
			t.Fatal(err)
		}
	}
	ints := func(args []Value) (int64, int64, error) {
		x, err := args[0].Int64()
		if err != nil {
			return 0, 0, err
		}
		y, err := args[1].Int64()
		return x, y, err
	}
	mk("hadd", func(args []Value, _ map[string]Value) (Value, error) {
		x, y, err := ints(args)
		if err != nil {
			return Value{}, err
		}
		if x%7 == 3 {
			return Value{}, fmt.Errorf("bad %d", x)
		}
		return rt.ToValue(x + y)
	})
	mk("hsum", func(args []Value, _ map[string]Value) (Value, error) {
		x, y, err := ints(args)
		if err != nil {
			return Value{}, err
		}
		return rt.ToValue(x + y)
	})
	mk("hpair", func(args []Value, _ map[string]Value) (Value, error) {
		n, err := args[0].Len()
		if err != nil {
			return Value{}, err
		}
		return rt.ToValue([]int{n, n})
	})
	mk("hcall", func(args []Value, _ map[string]Value) (Value, error) {
		return args[0].Call(args[1:]...)
	})
	mk("hgc", func(args []Value, _ map[string]Value) (Value, error) {
		if n, _ := args[1].Int64(); n%50 == 0 {
			gc, err := rt.Import("gc")
			if err != nil {
				return Value{}, err
			}
			if _, err := gc.CallMethod("collect"); err != nil {
				return Value{}, err
			}
		}
		return args[0], nil
	})
	src := `
import sys, threading

def errors(n):
    s = caught = 0
    for i in range(n):
        try:
            s += hadd(i, 1)
        except RuntimeError as e:
            assert str(e) == "bad %d" % i, str(e)
            caught += 1
    assert caught == sum(1 for i in range(n) if i % 7 == 3), caught
    assert s == sum(i + 1 for i in range(n) if i % 7 != 3), s

T = list(range(3))
BASE = sys.getrefcount(T)

def counted(n):
    total = 0
    for i in range(n):
        u = hpair(T)
        assert u == [3, 3], u
        total += u[0]
    assert total == 3 * n, total

class D:
    log = []
    def __init__(self, i):
        self.i = i
    def __del__(self):
        D.log.append(self.i)

def deaths(n):
    for i in range(n):
        assert hcall(D, i).i == i
    x = None
    for i in range(n):
        x = hcall(D, i)
        assert x.i == i
    del x

def sq(x):
    return x * x

def back(n):
    s = 0
    for i in range(n):
        s += hcall(sq, i)
    assert s == sum(i * i for i in range(n)), s

def viahost(x):
    return hsum(x, 1)

def nested(n):
    for i in range(5000):
        viahost(i)
    s = 0
    for i in range(n):
        s += hcall(viahost, i)
    return s

def collect(n):
    kept = []
    for i in range(n):
        kept.append(hgc([i, str(i)], i))
    assert kept == [[i, str(i)] for i in range(n)]

def worker(out, k, n):
    s = 0
    for i in range(n):
        s = hsum(s, i)
    out[k] = s

def threads(n):
    sys.setswitchinterval(1e-6)
    out = [0] * 4
    ts = [threading.Thread(target=worker, args=(out, k, n)) for k in range(3)]
    for t in ts:
        t.start()
    worker(out, 3, n)
    for t in ts:
        t.join()
    sys.setswitchinterval(0.005)
    assert out == [n * (n - 1) // 2] * 4, out

for f in (errors, counted, deaths, back, nested, collect, threads):
    f(700)
    f(700)
assert nested(700) == sum(i + 1 for i in range(700))
DONE = True
`
	if err := rt.Exec("hot", src); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if v, err := rt.Eval("DONE"); err != nil || v.String() != "True" {
		t.Fatalf("DONE = %v %v", v, err)
	}
	// Go drops the Values its functions were given and made, and the runtime unpins them on entry.
	settled := "sys.getrefcount(T) == BASE and len(D.log) == 2 * 2 * 700"
	for range 200 {
		goruntime.GC()
		time.Sleep(time.Millisecond)
		if v, err := rt.Eval(settled); err != nil {
			t.Fatal(err)
		} else if b, _ := v.Bool(); b {
			return
		}
	}
	v, _ := rt.Eval("(sys.getrefcount(T), BASE, len(D.log))")
	t.Fatalf("(refcount, base, deaths) = %v, want the base and %d deaths", v, 2*2*700)
}

// TestCallHot calls Python functions from Go often enough for their machine code, which the
// calls enter: results, an exception raised every few calls, one caught inside, and recursion; and
// calls the code declines (a function of any number of arguments, a wrong count), which Python
// makes.
func TestCallHot(t *testing.T) {
	rt, out := newRT(t)
	if err := rt.Exec("cv", `
def add(a, b):
    return a + b

def picky(i):
    if i % 5 == 0:
        raise ValueError(i)
    return i * 2

def careful(i):
    try:
        return 10 // (i % 3)
    except ZeroDivisionError:
        return -1

def fib(n):
    return n if n < 2 else fib(n - 1) + fib(n - 2)

def fresh(i):
    return [i] * 3

def star(*a):
    return len(a)
`); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	get := func(name string) Value {
		v, err := rt.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	add, picky, careful, fib, fresh, star := get("add"), get("picky"), get("careful"), get("fib"), get("fresh"), get("star")
	s, _ := rt.ToValue("ab")
	for i := range 1000 {
		x, _ := rt.ToValue(i)
		if v, err := add.Call(x, x); err != nil || v.String() != strconv.Itoa(2*i) {
			t.Fatalf("add(%d, %d) = %v %v", i, i, v, err)
		}
		if v, err := add.Call(s, s); err != nil || v.String() != "abab" {
			t.Fatalf("add('ab', 'ab') = %v %v", v, err)
		}
		v, err := picky.Call(x)
		var e *Exception
		if i%5 == 0 {
			if !errors.As(err, &e) || e.Type != "ValueError" || e.Message != strconv.Itoa(i) {
				t.Fatalf("picky(%d) = %v %v, want ValueError", i, v, err)
			}
		} else if err != nil || v.String() != strconv.Itoa(2*i) {
			t.Fatalf("picky(%d) = %v %v", i, v, err)
		}
		want := "-1"
		if i%3 != 0 {
			want = strconv.Itoa(10 / (i % 3))
		}
		if v, err := careful.Call(x); err != nil || v.String() != want {
			t.Fatalf("careful(%d) = %v %v, want %s", i, v, err, want)
		}
		if v, err := fresh.Call(x); err != nil {
			t.Fatal(err)
		} else if n, err := v.Len(); err != nil || n != 3 {
			t.Fatalf("fresh(%d) has %d items %v", i, n, err)
		}
		if v, err := star.Call(x, s, x); err != nil || v.String() != "3" {
			t.Fatalf("star(%d, 'ab', %d) = %v %v", i, i, v, err)
		}
		if v, err := add.Call(x); !errors.As(err, &e) || e.Type != "TypeError" {
			t.Fatalf("add(%d) = %v %v, want TypeError", i, v, err)
		}
	}
	n, _ := rt.ToValue(15)
	for range 100 {
		if v, err := fib.Call(n); err != nil || v.String() != "610" {
			t.Fatalf("fib(15) = %v %v", v, err)
		}
	}
}

// TestCallAnyConverts passes Go data to Python, which shows what each became: plain data, Values
// within slices, arrays and maps, named types; a Go function, which only NewFunc converts; a map
// key Go cannot look up; and Values and ints passed, set and converted with no allocation, the
// anys that hold them left on the caller's stack.
func TestCallAnyConverts(t *testing.T) {
	rt, out := newRT(t)
	if err := rt.Exec("ca", "def show(*a, **k):\n    return repr(a) + repr(sorted(k.items()))\n\ndef add(a, b):\n    return a + b\n"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	show, err := rt.Get("show")
	if err != nil {
		t.Fatal(err)
	}
	add, err := rt.Get("add")
	if err != nil {
		t.Fatal(err)
	}
	type myInt int
	type myStr string
	x, _ := rt.ToValue("v")
	for _, c := range []struct {
		args []any
		want string
	}{
		{[]any{nil, true, 7, int64(1) << 62, uint64(math.MaxUint64), uint(300), 2.5, float32(0.5), "s", []byte("b"), big.NewInt(-3)},
			"(None, True, 7, 4611686018427387904, 18446744073709551615, 300, 2.5, 0.5, 's', b'b', -3)[]"},
		{[]any{x, []any{x, 1, nil, []int{1, 2}}, [2]string{"p", "q"}, [1]any{x}, myInt(4), myStr("m"), []myInt{5}},
			"('v', ['v', 1, None, [1, 2]], ['p', 'q'], ['v'], 4, 'm', [5])[]"},
		{[]any{map[string]any{"k": x}, map[float64][]Value{1.5: {x, x}}, map[string]map[string]int{"o": {"i": 1}}, [1]map[string]int{{"a": 1}}},
			"({'k': 'v'}, {1.5: ['v', 'v']}, {'o': {'i': 1}}, [{'a': 1}])[]"},
	} {
		if v, err := show.CallAny(c.args...); err != nil || v.String() != c.want {
			t.Errorf("show%v = %v %v, want %s", c.args, v, err, c.want)
		}
	}
	if v, err := show.CallKw([]any{1}, map[string]any{"b": []any{x}, "a": 2}); err != nil || v.String() != "(1,)[('a', 2), ('b', ['v'])]" {
		t.Errorf("show(1, b=['v'], a=2) = %v %v", v, err)
	}
	f := Func(func([]Value, map[string]Value) (Value, error) { return rt.ToValue(1) })
	ns, err := rt.Eval("type('NS', (), {})()")
	if err != nil {
		t.Fatal(err)
	}
	d, err := rt.Eval("{}")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []any{f, func(args []Value, kwargs map[string]Value) (Value, error) { return Value{}, nil }, []any{f}, map[string]Func{"f": f}} {
		if v, err := show.CallAny(a); !errors.Is(err, errGoFunc) {
			t.Errorf("show(%T) = %v %v, want errGoFunc", a, v, err)
		}
		if v, err := rt.ToValue(a); !errors.Is(err, errGoFunc) {
			t.Errorf("ToValue(%T) = %v %v, want errGoFunc", a, v, err)
		}
		if err := rt.Set("g", a); !errors.Is(err, errGoFunc) {
			t.Errorf("Set(g, %T) = %v, want errGoFunc", a, err)
		}
		if err := ns.SetAttr("g", a); !errors.Is(err, errGoFunc) {
			t.Errorf("SetAttr(g, %T) = %v, want errGoFunc", a, err)
		}
		if err := d.SetItem("g", a); !errors.Is(err, errGoFunc) {
			t.Errorf("SetItem(g, %T) = %v, want errGoFunc", a, err)
		}
	}
	fv, err := rt.NewFunc("f", f)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := show.CallAny(fv); err != nil || !strings.Contains(v.String(), "built-in function") {
		t.Errorf("show(NewFunc(f)) = %v %v", v, err)
	}
	k := 1000
	if n := testing.AllocsPerRun(100, func() {
		k++
		if v, err := rt.ToValue(k); err != nil || v.v != pyrt.Int(int64(k)) {
			t.Fatalf("ToValue(%d) = %v %v", k, v, err)
		}
		if err := rt.Set("g", k); err != nil {
			t.Fatal(err)
		}
		if err := ns.SetAttr("g", k); err != nil {
			t.Fatal(err)
		}
		if err := d.SetItem("g", k); err != nil {
			t.Fatal(err)
		}
	}); n != 0 {
		t.Errorf("ToValue, Set, SetAttr and SetItem of an int past 255 allocate %v times", n)
	}
	if v, err := show.CallAny(map[float64]int{math.NaN(): 1}); err == nil || !strings.Contains(err.Error(), "NaN") {
		t.Errorf("show({NaN: 1}) = %v %v, want an error", v, err)
	}
	six, _ := rt.ToValue(6)
	// add's code links in the warm-up run, not in the runs counted.
	defer pyrt.SetNativeThresholdForTest(0)()
	if n := testing.AllocsPerRun(100, func() {
		if v, err := add.CallAny(six, six); err != nil || v.v != pyrt.Int(12) {
			t.Fatalf("add(6, 6) = %v %v", v, err)
		}
		if v, err := add.CallAny(1000, 2000); err != nil || v.v != pyrt.Int(3000) {
			t.Fatalf("add(1000, 2000) = %v %v", v, err)
		}
	}); n != 0 {
		t.Errorf("CallAny allocates %v times", n)
	}
}

// A Runtime whose own state holds one of its Values (a module function's closure here) is
// collected once closed and dropped: a pending Value's cleanup must not keep the Runtime alive.
func TestValueDoesNotKeepRuntime(t *testing.T) {
	gone := func() weak.Pointer[Runtime] {
		var held Value
		rt, err := New(WithStdio(nil, io.Discard, io.Discard), WithMemoryLimit(64<<20), WithModule("selfheld", func(m *Module) error {
			held = m.Value()
			return m.Func("get", func([]Value, map[string]Value) (Value, error) { return held, nil })
		}))
		if err != nil {
			t.Fatal(err)
		}
		if err := rt.Exec("<test>", "import selfheld\nselfheld.get()"); err != nil {
			t.Fatal(err)
		}
		if err := rt.Close(); err != nil {
			t.Fatal(err)
		}
		return weak.Make(rt)
	}()
	for i := 0; i < 5 && gone.Value() != nil; i++ {
		goruntime.GC()
	}
	if gone.Value() != nil {
		t.Fatal("a closed Runtime holding its own Value was never collected")
	}
}
