package js

import (
	"errors"
	"strings"
	"testing"
)

// A call from Go, inside a host call, of a scoped or lent host function runs its body there
// (callDirect): the body gets the receiver and the arguments as given, undefined as the runtime's
// own; its throw comes back as an *Exception, as through the engine; a Go recursion through such
// calls ends in a RangeError; and each call runs its own function's body, a function made on a host
// entry a collected one left included.
//
// Ablate: drop both resets of hostBody (newHostID's reuse of an entry, releaseHostID) — a pinned
// function made on a reused entry runs the collected scoped function's body.
func TestCallDirect(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	gcs := 0
	r.OnGC(func(start bool) {
		if start {
			gcs++
		}
	})
	o := must(t)(r.RunString(`({})`))
	echo := must(t)(r.NewScopedFunction("echo", func(c FunctionCall) (Value, error) {
		if c.This.Runtime() != r || !c.This.IsUndefined() || c.Argument(1).Runtime() != r || !c.Argument(1).IsUndefined() {
			return Value{}, r.ThrowTypeError("echo got this %v and argument %v", c.This, c.Argument(1))
		}
		return c.Argument(0), nil
	}))
	thrower := must(t)(r.NewLentFunction("thrower", func(FunctionCall) (Value, error) {
		return Value{}, r.ThrowTypeError("bad %d", 7)
	}))
	var rec Value
	depth := 0
	rec = must(t)(r.NewScopedFunction("rec", func(FunctionCall) (Value, error) {
		depth++
		return rec.Call(Value{})
	}))
	run := must(t)(r.NewScopedFunction("run", func(FunctionCall) (Value, error) {
		x, err := echo.Call(Value{}, o, Value{})
		if err != nil || !x.StrictEquals(o) {
			t.Errorf("echo: %v, %v", x, err)
		}
		_, err = thrower.Call(o)
		var ex *Exception
		if !errors.As(err, &ex) || !strings.Contains(ex.Error(), "TypeError: bad 7") {
			t.Errorf("thrower: %v", err)
		}
		_, err = rec.Call(Value{})
		if !errors.As(err, &ex) || !strings.Contains(ex.Error(), "RangeError") || depth < 2 {
			t.Errorf("rec at depth %d: %v", depth, err)
		}
		return Value{}, nil
	}))
	if _, err := run.Call(Value{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("run", run); err != nil {
		t.Fatal(err)
	}
	must(t)(r.RunString(`run()`))

	mk := must(t)(r.NewScopedFunction("make", func(c FunctionCall) (Value, error) {
		k, err := c.Argument(0).ToInteger()
		if err != nil {
			return Value{}, err
		}
		body := func(FunctionCall) (Value, error) { return r.ToValue(k) }
		if k%2 == 0 {
			return r.NewScopedFunction("f", body)
		}
		return r.NewFunction("f", body)
	}))
	call := must(t)(r.NewScopedFunction("call", func(c FunctionCall) (Value, error) {
		return c.Argument(0).Call(Value{})
	}))
	if err := r.Set("make", mk); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("call", call); err != nil {
		t.Fatal(err)
	}
	before := gcs
	bad := must(t)(r.RunString(`var bad = 0; for (var i = 0; i < 60000; i++) if (call(make(i)) !== i) bad++; bad`))
	if n, err := bad.ToInteger(); err != nil || n != 0 {
		t.Fatalf("%v calls ran another function's body (%v)", bad, err)
	}
	if gcs == before {
		t.Fatal("no collection ran, so no host entry was reused")
	}
}

// Go calling a function from inside a scoped host call that JS calls in a loop, 8 calls per host
// call: a scoped host function and a lent one (callDirect), and a JS function.
func BenchmarkCallFromHost(b *testing.B) {
	r, err := New()
	if err != nil {
		b.Fatal(err)
	}
	defer r.Close()
	o := must(b)(r.RunString(`({})`))
	run := func(b *testing.B, f Value) {
		touch := must(b)(r.NewScopedFunction("touch", func(c FunctionCall) (Value, error) {
			for range 8 {
				if _, err := f.Call(c.Argument(0)); err != nil {
					return Value{}, err
				}
			}
			return Value{}, nil
		}))
		loop := must(b)(r.RunString(`(function (touch, o, n) { for (let i = 0; i < n; i++) touch(o); })`))
		n := must(b)(r.ToValue(1000))
		for b.Loop() {
			if _, err := loop.Call(Value{}, touch, o, n); err != nil {
				b.Fatal(err)
			}
		}
	}
	nop := func(FunctionCall) (Value, error) { return Value{}, nil }
	b.Run("scoped", func(b *testing.B) { run(b, must(b)(r.NewScopedFunction("h", nop))) })
	b.Run("lent", func(b *testing.B) { run(b, must(b)(r.NewLentFunction("h", nop))) })
	b.Run("js", func(b *testing.B) { run(b, must(b)(r.RunString(`(function h() {})`))) })
}
