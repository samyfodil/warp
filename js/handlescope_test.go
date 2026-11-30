package js

import (
	"errors"
	"strconv"
	"testing"
)

func livePins(r *Runtime) int { return r.nextSlot - len(r.freeSlots) }

// The Values a HandleScope makes are its locals: no pin, released when it returns. Keep and an
// EscapableHandleScope's result outlive it; a local used after it panics.
func TestHandleScopeLocals(t *testing.T) {
	ZZStrictLocals = true
	defer func() { ZZStrictLocals = false }()
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	before := livePins(r)
	var escaped, kept Value
	if err := r.HandleScope(func() error {
		for i := range 1000 {
			v, err := r.ToValue("s" + strconv.Itoa(i))
			if err != nil {
				return err
			}
			escaped = v
		}
		kept = escaped.Keep()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if n := livePins(r) - before; n != 1 {
		t.Errorf("%d pins after a scope that kept one Value of 1,000", n)
	}
	if got := kept.String(); got != "s999" {
		t.Errorf("kept = %q", got)
	}
	func() {
		defer func() {
			if p := recover(); !errors.Is(asError(p), errLocalEscaped) {
				t.Errorf("a local used after its scope: %v", p)
			}
		}()
		t.Errorf("a local read %q after its scope", escaped.String())
	}()
	out, err := r.EscapableHandleScope(func() (Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return Value{}, err
		}
		return o, o.Set("x", "y")
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := must(t)(out.Get("x")).String(); got != "y" {
		t.Errorf("escaped result's x = %q", got)
	}
}

func asError(p any) error {
	if err, ok := p.(error); ok {
		return err
	}
	return nil
}

// An exception thrown in a HandleScope keeps its value past it, and JS a top-level scope calls
// collects as JS called from Go does: the scope is no host call whose hold calling JS would lift.
func TestHandleScopeCallsJS(t *testing.T) {
	r, err := New(WithMemoryLimit(16 << 20))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	churn := must(t)(r.RunString(`(n => { let a; for (let i = 0; i < n; i++) a = [i, {i}]; if (n < 0) throw new Error("boom " + n); return a.length })`))
	collections := 0
	r.OnGC(func(start bool) {
		if start {
			collections++
		}
	})
	for range 3 {
		if err := r.HandleScope(func() error {
			_, err := r.Call(churn, Value{}, must(t)(r.ToValue(300000)))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if collections == 0 {
		t.Error("no collection while JS a scope called allocated 3 x 300,000 arrays in a 16 MB arena")
	}
	err = r.HandleScope(func() error {
		_, err := r.Call(churn, Value{}, must(t)(r.ToValue(-1)))
		return err
	})
	var ex *Exception
	if !errors.As(err, &ex) {
		t.Fatalf("err = %v, want an *Exception", err)
	}
	if got := must(t)(ex.Value().Get("message")).String(); got != "boom -1" {
		t.Errorf("message = %q", got)
	}
	if _, err := r.RunString(`[1, 2, 3].map(x => x * 2).join()`); err != nil {
		t.Fatal(err)
	}
}

// A pinned host function's arguments are pinned whatever calls it, a microtask job a handle scope
// drains included, so one it keeps outlives the scope: the DNS resolver's request objects did not.
func TestPinnedArgumentsOutliveAScope(t *testing.T) {
	ZZStrictLocals = true
	defer func() { ZZStrictLocals = false }()
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var kept Value
	keep, err := r.NewFunction("keep", func(call FunctionCall) (Value, error) {
		kept = call.Argument(0)
		return Value{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("keep", keep); err != nil {
		t.Fatal(err)
	}
	queue := must(t)(r.RunString(`(() => { Promise.resolve().then(() => keep({x: "kept"})) })`))
	if err := r.HandleScope(func() error {
		if _, err := r.Call(queue, Value{}); err != nil {
			return err
		}
		return r.RunJobs()
	}); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(kept.Get("x")).String(); got != "kept" {
		t.Errorf("kept.x = %q", got)
	}
}
