package python

import (
	"bytes"
	"errors"
	"math/big"
	"reflect"
	goruntime "runtime"
	"strings"
	"testing"
	"time"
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
