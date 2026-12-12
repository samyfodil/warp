package python

import (
	"errors"
	"fmt"
	"runtime"
	"testing"
)

// TestCallDirect calls Go functions from Go, which runs their bodies directly (callDirect), and
// checks each outcome against the same call made through Python: results immediate, made and
// passed through, None, a kept argument, a Go error, a Python exception, Values of another runtime,
// nesting, a panic, an interrupt, raw functions and CallAny's conversions.
func TestCallDirect(t *testing.T) {
	rt, err := New(WithMemoryLimit(64 << 20))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	other, err := New(WithMemoryLimit(16 << 20))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := rt.Exec("calldirect", "def via(f, *a):\n    return f(*a)\n"); err != nil {
		t.Fatal(err)
	}
	via, err := rt.Get("via")
	if err != nil {
		t.Fatal(err)
	}
	must := func(v Value, err error) Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	describe := func(v Value, err error) string {
		var e *Exception
		if errors.As(err, &e) {
			return "raise " + e.Type + ": " + e.Message
		}
		if err != nil {
			return "error " + err.Error()
		}
		return fmt.Sprintf("%s %v", must(v.GetAttr("__class__")).String(), v)
	}
	var kept Value
	foreign := must(other.ToValue("elsewhere"))
	valueError := func() error {
		_, err := rt.Eval("int('x')")
		return err
	}()
	fn := func(name string, f Func) Value {
		return must(rt.NewFunc(name, f))
	}
	add := fn("add", func(args []Value, _ map[string]Value) (Value, error) {
		x, err := args[0].Int64()
		if err != nil {
			return Value{}, err
		}
		y, err := args[1].Int64()
		if err != nil {
			return Value{}, err
		}
		return rt.Int(x + y)
	})
	inner := fn("inner", func(args []Value, _ map[string]Value) (Value, error) {
		return rt.ToValue(fmt.Sprintf("inner %d", len(args)))
	})
	cases := []struct {
		name string
		f    Value
		args []Value
	}{
		{"immediate", add, []Value{must(rt.Int(6)), must(rt.Int(7))}},
		{"big", add, []Value{must(rt.Int(1 << 61)), must(rt.Int(1 << 61))}},
		{"made", fn("made", func(args []Value, _ map[string]Value) (Value, error) {
			return rt.ToValue("made in Go")
		}), nil},
		{"passed", fn("passed", func(args []Value, _ map[string]Value) (Value, error) {
			return args[1], nil
		}), []Value{must(rt.Int(1)), must(rt.ToValue([]any{"a", 2}))}},
		{"none", fn("none", func(args []Value, _ map[string]Value) (Value, error) {
			return Value{}, nil
		}), nil},
		{"none arg", fn("noneArg", func(args []Value, _ map[string]Value) (Value, error) {
			return rt.ToValue(fmt.Sprint(len(args), args[0].IsNone(), args[0].rt == rt))
		}), []Value{{}}},
		{"kept", fn("kept", func(args []Value, _ map[string]Value) (Value, error) {
			kept = args[0]
			return Value{}, nil
		}), []Value{must(rt.ToValue("kept " + fmt.Sprint(42)))}},
		{"go error", fn("goError", func(args []Value, _ map[string]Value) (Value, error) {
			return must(rt.Int(3)), errors.New("went wrong")
		}), nil},
		{"exception", fn("exception", func(args []Value, _ map[string]Value) (Value, error) {
			return Value{}, valueError
		}), nil},
		{"nested", fn("nested", func(args []Value, _ map[string]Value) (Value, error) {
			v, err := inner.Call(args...)
			if err != nil {
				return Value{}, err
			}
			s, err := v.Str()
			if err != nil {
				return Value{}, err
			}
			return rt.ToValue("outer(" + s + ")")
		}), []Value{must(rt.Int(1)), must(rt.Int(2))}},
		{"raw int", must(rt.NewRawFunc("rawInt", func(c RawCall) (Raw, error) {
			n, err := c.Int64(c.Arg(0))
			if err != nil {
				return Raw{}, err
			}
			return c.Int(n << 40)
		})), []Value{must(rt.Int(1 << 20))}},
		{"raw str", must(rt.NewRawFunc("rawStr", func(c RawCall) (Raw, error) {
			s, err := c.Str(c.Arg(0))
			if err != nil {
				return Raw{}, err
			}
			return c.String(s + fmt.Sprint(c.Len(), c.Arg(1).IsNone()))
		})), []Value{must(rt.ToValue("raw ")), {}}},
		{"raw error", must(rt.NewRawFunc("rawError", func(c RawCall) (Raw, error) {
			return Raw{}, errors.New("raw went wrong")
		})), nil},
	}
	for _, c := range cases {
		got := describe(c.f.Call(c.args...))
		if c.name == "kept" {
			c.args[0] = Value{}
			runtime.GC()
			if err := rt.Exec("collect", "import gc\ngc.collect()\n"); err != nil {
				t.Fatal(err)
			}
			if s, err := kept.Str(); err != nil || s != "kept 42" {
				t.Errorf("kept argument %q %v", s, err)
			}
			c.args[0] = must(rt.ToValue("kept 42"))
		}
		want := describe(via.Call(append([]Value{c.f}, c.args...)...))
		if got != want {
			t.Errorf("%s: direct %q, through Python %q", c.name, got, want)
		}
	}

	// A Value of another runtime: as an argument, the call is refused before it runs; as the
	// result, the call's error is that, not a raise.
	echo := fn("echo", func(args []Value, _ map[string]Value) (Value, error) { return foreign, nil })
	if _, err := add.Call(foreign, foreign); err == nil || err.Error() != "python: a Value of another runtime" {
		t.Errorf("foreign argument: %v", err)
	}
	if _, err := echo.Call(); !errors.Is(err, errOtherRuntime) {
		t.Errorf("foreign result: %v", err)
	}

	// CallAny: immediates and Values go direct, a string as before.
	for _, args := range [][]any{{6, 7}, {must(rt.Int(6)), int64(7)}, {"6", 7}} {
		got := describe(add.CallAny(args...))
		want := describe(via.CallAny(append([]any{add}, args...)...))
		if got != want {
			t.Errorf("CallAny%v: direct %q, through Python %q", args, got, want)
		}
	}

	// A panic leaves the runtime usable; an interrupt stops the call before its body.
	boom := fn("boom", func(args []Value, _ map[string]Value) (Value, error) { panic("boom") })
	func() {
		defer func() {
			if p := recover(); p != "boom" {
				t.Errorf("panic %v", p)
			}
		}()
		boom.Call()
	}()
	if s := describe(add.Call(must(rt.Int(1)), must(rt.Int(2)))); s != "<class 'int'> 3" {
		t.Errorf("after the panic: %s", s)
	}
	ran := false
	body := fn("body", func(args []Value, _ map[string]Value) (Value, error) {
		ran = true
		return Value{}, nil
	})
	rt.Interrupt()
	if _, err := body.Call(); !errors.Is(err, ErrInterrupted) || ran {
		t.Errorf("interrupted call: %v, ran %v", err, ran)
	}
	if _, err := body.Call(); err != nil || !ran {
		t.Errorf("after the interrupt: %v, ran %v", err, ran)
	}
}
