package js

import (
	"errors"
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// recoverGuard is a lent host function that calls its argument and recovers a panic out of it,
// counting it in recovered.
func recoverGuard(t *testing.T, r *Runtime, recovered *int) {
	t.Helper()
	guard := must(t)(r.NewLentFunction("guard", func(c FunctionCall) (_ Value, err error) {
		defer func() {
			if recover() != nil {
				*recovered++
			}
		}()
		_, err = c.Argument(0).Call(Value{})
		return Value{}, err
	}))
	if err := r.Set("guard", guard); err != nil {
		t.Fatal(err)
	}
}

// TestHookPanicOutsideHostCall: a Go hook the Runtime calls outside any host function (the class call
// callback, a promise hook at an async function's call, the code generation callback) panics, and a
// host function further up recovers it, though the frames between them had try handlers.
func TestHookPanicOutsideHostCall(t *testing.T) {
	for _, jit := range []bool{false, true} {
		for _, c := range []struct{ name, src string }{
			{"classcall", `class C {}; guard(() => { try { C(); } finally { } })`},
			{"async", `guard(() => { try { (async () => 1)(); } finally { } })`},
			{"codegen", `guard(() => { try { eval(5); } finally { } })`},
		} {
			t.Run(fmt.Sprintf("jit=%v/%s", jit, c.name), func(t *testing.T) {
				r := hostPanicRuntime(t, jit)
				armed := false
				fire := func() {
					if armed {
						armed = false
						panic(errors.New("hook"))
					}
				}
				switch c.name {
				case "classcall":
					r.SetClassCallCallback(func(Value) error { fire(); return nil })
				case "async":
					r.SetPromiseHook(func(PromiseHookType, Value, Value) { fire() })
				case "codegen":
					r.SetModifyCodeGenerationFromStringsCallback(func(_, _ Value, _ bool) (ModifyCodeGenerationFromStringsResult, error) {
						fire()
						return ModifyCodeGenerationFromStringsResult{CodegenAllowed: true}, nil
					})
				}
				recovered := 0
				recoverGuard(t, r, &recovered)
				armed = true
				v, err := r.RunScript("h.js", `var got = 'none'; try { `+c.src+`; throw new Error('after'); } catch (e) { got = 'caught ' + e.message; } got`)
				if recovered != 1 {
					t.Fatalf("guard recovered %d panics (err %v)", recovered, err)
				}
				if err != nil || v.String() != "caught after" {
					t.Fatalf("got %v, err %v", v, err)
				}
				checkHostPanicWork(t, r, c.name)
			})
		}
	}
}

// TestForOfCallbackRecoversPanic: a ForOf callback, from outside any host function, recovers a promise
// hook's panic out of the call it makes. The calls the panic unwound end as the callback returns, so
// the outermost call ends as usual and drains its jobs.
func TestForOfCallbackRecoversPanic(t *testing.T) {
	for _, jit := range []bool{false, true} {
		r := hostPanicRuntime(t, jit)
		armed := false
		r.SetPromiseHook(func(PromiseHookType, Value, Value) {
			if armed {
				armed = false
				panic(errors.New("hook"))
			}
		})
		fn := must(t)(r.RunScript("fn.js", `() => (function () { return Promise.resolve(1); }).call(null)`))
		list := must(t)(r.RunScript("list.js", `[1, 2]`))
		recovered := 0
		if err := r.ForOf(list, func(Value) error {
			defer func() {
				if recover() != nil {
					recovered++
				}
			}()
			armed = true
			_, err := fn.Call(Value{})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if recovered != 2 {
			t.Fatalf("jit %v: recovered %d panics", jit, recovered)
		}
		checkHostPanicWork(t, r, fmt.Sprintf("jit %v", jit))
		checkJobsDrain(t, r)
	}
}

func checkJobsDrain(t *testing.T, r *Runtime) {
	t.Helper()
	if _, err := r.RunScript("job.js", `var ran = 0; Promise.resolve().then(() => { ran++; });`); err != nil {
		t.Fatal(err)
	}
	if v := must(t)(r.RunScript("ran.js", `ran`)); v.String() != "1" {
		t.Fatalf("the outermost call drained no jobs: ran %v", v)
	}
}

// TestFastFunctionRecoversHookPanic: a fast function recovers a promise hook's panic out of the call
// it makes, then returns or panics itself. The call depth its end leaves is the one it found, so the
// outermost call still drains its jobs.
func TestFastFunctionRecoversHookPanic(t *testing.T) {
	for _, then := range []string{"returns", "panics"} {
		r := hostPanicRuntime(t, true)
		armed := false
		r.SetPromiseHook(func(PromiseHookType, Value, Value) {
			if armed {
				armed = false
				panic(errors.New("hook"))
			}
		})
		fn := must(t)(r.RunScript("fn.js", `() => Promise.resolve(1)`))
		thrown := must(t)(r.RunScript("thrown.js", `'fast'`)).Keep()
		recovered := 0
		body := func() {
			armed = true
			func() {
				defer func() {
					if recover() != nil {
						recovered++
					}
				}()
				fn.Call(Value{})
			}()
			if then == "panics" {
				panic(thrown) // a throw
			}
		}
		fast := must(t)(r.NewFastFunction("fast",
			func(FastCall) (Raw, bool) { body(); return Raw{v: value.Undefined, ok: true}, true },
			func(RawCall) (Raw, error) { body(); return Raw{v: value.Undefined, ok: true}, nil }))
		if err := r.Set("fast", fast); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RunScript("fast.js", `for (let i = 0; i < 50; i++) { try { fast(); } catch (e) {} }`); err != nil {
			t.Fatalf("%s: %v", then, err)
		}
		if recovered != 50 {
			t.Fatalf("%s: recovered %d panics", then, recovered)
		}
		checkHostPanicWork(t, r, then)
		checkJobsDrain(t, r)
	}
}

// panicForward is a ForwardingInterceptor whose Forward panics.
type panicForward struct{ panicGet }

func (panicForward) Forward(Value) Value { panic(errors.New("forward")) }

// TestForwardPanic: a panic out of an interceptor's Forward does not unwind the script that reads a
// global through it.
func TestForwardPanic(t *testing.T) {
	for _, jit := range []bool{false, true} {
		r := hostPanicRuntime(t, jit)
		ctx := must(t)(r.NewContext(panicForward{}))
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("jit %v: Forward's panic left RunScriptInContext: %v", jit, p)
				}
			}()
			v := must(t)(r.RunScriptInContext(ctx, "f.js", `var x = 1; let s = 0; for (let i = 0; i < 100; i++) s += x; s`, Value{}))
			if v.String() != "100" {
				t.Fatalf("jit %v: got %v", jit, v)
			}
		}()
		checkHostPanicWork(t, r, fmt.Sprintf("jit %v", jit))
	}
}
