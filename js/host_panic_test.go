package js

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// panicGet is an interceptor whose Get of "bad" panics with an error.
type panicGet struct{}

func (panicGet) Get(_, key Value) (Value, bool, error) {
	if key.String() == "bad" {
		panic(errors.New("boom"))
	}
	return Value{}, false, nil
}
func (panicGet) Set(_, _, _ Value, _, _ bool) (bool, error)    { return false, nil }
func (panicGet) Query(_, _ Value) (PropertyFlags, bool, error) { return 0, false, nil }
func (panicGet) Delete(_, _ Value) (bool, bool, error)         { return false, false, nil }
func (panicGet) Define(_, _, _ Value) (bool, error)            { return false, nil }
func (panicGet) Descriptor(_, _ Value) (Value, bool, error)    { return Value{}, false, nil }
func (panicGet) Keys(Value) ([]Value, error)                   { return nil, nil }

// callGet is an interceptor whose Get of "call" calls fn.
type callGet struct {
	panicGet
	fn *Value
}

func (c callGet) Get(_, key Value) (Value, bool, error) {
	if key.String() == "call" {
		_, err := c.fn.Call(Value{})
		return Value{}, err == nil, err
	}
	return Value{}, false, nil
}

// hostPanicWork churns past the memory limit from top-level code, which collects only at its usual
// points, then sorts objects whose array the comparator empties, under a replace callback: the
// sort's Go alone holds them while the comparator allocates and calls tick, a host function's body
// being a point the Runtime collects at.
const hostPanicWork = `
for (let r = 0; r < 64; r++) { let a = []; for (let k = 0; k < 10000; k++) a.push({ x: 'junk' + k }); }
var junk = [];
function work() {
	let bad = '';
	'a'.replace(/a/, () => {
		const arr = [];
		for (let i = 0; i < 300; i++) arr.push({ v: i, tag: 'item' });
		let first = true;
		arr.sort((a, b) => {
			if (first) { first = false; arr.length = 0; }
			for (let j = 0; j < 40; j++) junk.push({ j, s: 'x' + j, a: [j, j + 1] });
			if (junk.length > 20000) junk = [];
			tick();
			return a.v - b.v;
		});
		for (let i = 0; i < 300; i++) {
			const o = arr[i];
			if (!o || o.v !== i || o.tag !== 'item') { bad = 'arr[' + i + '] is ' + JSON.stringify(o); break; }
		}
		return '';
	});
	return bad;
}
var bad = '';
for (let i = 0; i < 20 && !bad; i++) bad = work();
bad || 'ok'`

// hostPanicRuntime is a Runtime with tick and outer, a lent host function that calls its argument
// and returns what the call returned as its error.
func hostPanicRuntime(t *testing.T, jit bool) *Runtime {
	opts := []Option{WithMemoryLimit(32 << 20)}
	if jit {
		opts = append(opts, WithJIT())
	}
	r := newRT(t, opts...)
	tick := must(t)(r.NewLentFunction("tick", func(FunctionCall) (Value, error) { return Value{}, nil }))
	outer := must(t)(r.NewLentFunction("outer", func(c FunctionCall) (Value, error) {
		_, err := c.Argument(0).Call(Value{})
		return Value{}, err
	}))
	if err := r.Set("tick", tick); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("outer", outer); err != nil {
		t.Fatal(err)
	}
	return r
}

// checkHostPanicWork runs hostPanicWork and checks the calls left nothing open.
func checkHostPanicWork(t *testing.T, r *Runtime, what string) {
	t.Helper()
	v, err := r.RunScript("work.js", hostPanicWork)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if got := v.String(); got != "ok" {
		t.Fatalf("%s: %s", what, got)
	}
	if r.depth != 0 || len(r.bodies) != 0 || len(r.args) != 0 {
		t.Fatalf("%s: calls left open: depth %d, bodies %d, args %d", what, r.depth, len(r.bodies), len(r.args))
	}
}

// TestInterceptorPanicThroughCall: an interceptor's Get panics with an error, reached through
// Function.prototype.call inside a lent host function. The panic ends the interceptor's call as one
// out of a host function's body ends that call, with the error fromPanic makes, which the host
// function returns, and a read from top-level code fails the script with it. Left to unwind the
// engine's frames, it skipped Function.prototype.call's and the host function's lifts of their holds
// on collection: collection then stopped at its usual points, and ran under the sort, whose Go alone
// holds the array's objects. An interceptor that calls JS whose panic it recovers ends its call the
// same way.
func TestInterceptorPanicThroughCall(t *testing.T) {
	for _, jit := range []bool{false, true} {
		r := hostPanicRuntime(t, jit)
		o := must(t)(r.NewInterceptedObject(panicGet{}, nil, Value{}))
		if err := r.Set("o", o); err != nil {
			t.Fatal(err)
		}
		_, err := r.RunScript("panic.js", `outer(() => (function () { return o.bad; }).call(null))`)
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("jit %v: the interceptor's panic: %v", jit, err)
		}
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("jit %v: the interceptor's panic left RunScript: %v", jit, p)
				}
			}()
			if _, err := r.RunScript("top.js", `o.bad`); err == nil || !strings.Contains(err.Error(), "boom") {
				t.Fatalf("jit %v: the interceptor's panic at the top level: %v", jit, err)
			}
		}()
		checkHostPanicWork(t, r, fmt.Sprintf("jit %v", jit))

		// The interceptor's call ends putting back what a panic out of the JS it calls left: a promise
		// hook's, through Function.prototype.call.
		armed := true
		r.SetPromiseHook(func(PromiseHookType, Value, Value) {
			if armed {
				armed = false
				panic(errors.New("hook"))
			}
		})
		fn := must(t)(r.RunScript("fn.js", `() => (function () { return Promise.resolve(1); }).call(null)`))
		o2 := must(t)(r.NewInterceptedObject(callGet{fn: &fn}, nil, Value{}))
		if err := r.Set("o2", o2); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RunScript("call.js", `o2.call`); err == nil || !strings.Contains(err.Error(), "hook") {
			t.Fatalf("jit %v: the hook's panic: %v", jit, err)
		}
		r.SetPromiseHook(nil)
		checkHostPanicWork(t, r, fmt.Sprintf("jit %v, after the hook", jit))
	}
}

// TestPanicAboveOutermostCall: a promise hook panics, under a builtin's callback (map) and a builtin
// (Promise.resolve), and no host function is there to recover it: it leaves RunScript to the
// embedder's recover. The call puts back what it found, so the next one collects as usual.
func TestPanicAboveOutermostCall(t *testing.T) {
	for _, jit := range []bool{false, true} {
		r := hostPanicRuntime(t, jit)
		boom := errors.New("hook")
		armed := true
		r.SetPromiseHook(func(PromiseHookType, Value, Value) {
			if armed {
				panic(boom)
			}
		})
		var p any
		func() {
			defer func() { p = recover() }()
			r.RunScript("hook.js", `[1, 2].map((x) => Promise.resolve(x))`)
		}()
		if p != boom {
			t.Fatalf("jit %v: recovered %v, want the hook's panic", jit, p)
		}
		armed = false
		checkHostPanicWork(t, r, fmt.Sprintf("jit %v", jit))
	}
}

// TestHostBodyRecoversPanicThroughCall: a lent host function's own body recovers a promise hook's
// panic out of the call it makes, through Function.prototype.call, and returns, called by the VM or
// from another one's body (a direct call). The host function's call puts back what the frames the
// panic unwound left raised, the facade's call depth among them.
func TestHostBodyRecoversPanicThroughCall(t *testing.T) {
	for _, jit := range []bool{false, true} {
		for _, src := range []string{
			`guard(() => (function () { return Promise.resolve(1); }).call(null))`,
			`direct(() => (function () { return Promise.resolve(1); }).call(null))`,
		} {
			r := hostPanicRuntime(t, jit)
			armed := true
			r.SetPromiseHook(func(PromiseHookType, Value, Value) {
				if armed {
					armed = false
					panic(errors.New("hook"))
				}
			})
			recovered := false
			guard := must(t)(r.NewLentFunction("guard", func(c FunctionCall) (_ Value, err error) {
				defer func() {
					if recover() != nil {
						recovered = true
					}
				}()
				_, err = c.Argument(0).Call(Value{})
				return Value{}, err
			}))
			direct := must(t)(r.NewLentFunction("direct", func(c FunctionCall) (Value, error) {
				return guard.Call(Value{}, c.Argument(0))
			}))
			if err := r.Set("guard", guard); err != nil {
				t.Fatal(err)
			}
			if err := r.Set("direct", direct); err != nil {
				t.Fatal(err)
			}
			if _, err := r.RunScript("guard.js", src); err != nil {
				t.Fatalf("jit %v, %s: %v", jit, src, err)
			}
			if !recovered {
				t.Fatalf("jit %v, %s: the hook's panic never reached guard's body", jit, src)
			}
			checkHostPanicWork(t, r, fmt.Sprintf("jit %v, %s", jit, src))
		}
	}
}
