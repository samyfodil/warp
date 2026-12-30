//go:build arm64 || amd64

package runtime

import (
	"errors"
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

var panicTiers = []struct {
	name   string
	native bool
}{{"bytecode", false}, {"native", true}}

// panicVM is a VM that has run src, with these host functions: boom panics; outer calls its argument
// and recovers a panic out of it; keep holds its argument in kept.
type panicVM struct {
	*VM
	kept      []value.Value
	recovered int
}

func newPanicVM(t *testing.T, native bool, src string) *panicVM {
	t.Helper()
	opts := []Option{WithGenerational()}
	if native {
		opts = append(opts, WithNative())
	}
	p := &panicVM{VM: New(mem.New(1<<24, 1<<18), opts...)}
	if err := p.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := p.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	p.define(t, "boom", func(*VM, value.Value, []value.Value) (value.Value, error) { panic(errors.New("boom")) })
	p.define(t, "keep", func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		p.kept = append(p.kept, args[0])
		// A global roots it: Go holding the value does not.
		return value.Undefined, vm.DefineGlobal(fmt.Sprintf("kept%d", len(p.kept)), args[0])
	})
	p.define(t, "outer", func(vm *VM, _ value.Value, args []value.Value) (res value.Value, err error) {
		defer func() {
			if recover() != nil {
				p.recovered++
				res, err = value.Undefined, nil
			}
		}()
		return vm.Call(args[0], value.Undefined, nil)
	})
	p.mem.SetSweepPoison(true)
	return p
}

func (p *panicVM) define(t *testing.T, name string, fn HostFunc) {
	t.Helper()
	f, err := p.DefineHostFunc(fn)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.DefineGlobal(name, f); err != nil {
		t.Fatal(err)
	}
}

func (p *panicVM) run(t *testing.T) {
	t.Helper()
	r, err := p.Run()
	if err != nil {
		t.Fatal(err)
	}
	if got := p.ToString(r); got != "ok" {
		t.Fatal(got)
	}
}

// panicOnce panics the first time it is called while armed.
type panicOnce bool

func (a *panicOnce) fire() {
	if *a {
		*a = false
		panic(errors.New("hook"))
	}
}

// TestHookPanicRecovered: a Go hook the VM calls outside any host call panics, and outer, further up,
// recovers it. The hook's call counts as a host call, so outer's end unwinds what the frames between
// them left begun: a throw past outer reaches the try around it and the VM is left as a run with no
// panic leaves it.
func TestHookPanicRecovered(t *testing.T) {
	promiseHook := func(kind PromiseHookType) func(*panicVM, *panicOnce) {
		return func(p *panicVM, armed *panicOnce) {
			p.SetPromiseHook(func(k PromiseHookType, _, _ value.Value) {
				if k == kind {
					armed.fire()
				}
			})
		}
	}
	classCall := func(p *panicVM, armed *panicOnce) {
		p.SetClassCallHook(func(value.Value) error {
			armed.fire()
			return nil
		})
	}
	cases := []struct {
		name, path string
		hook       func(*panicVM, *panicOnce)
	}{
		{"classcall", `(class {})()`, classCall},
		{"classcall-go", `[1].map(class {})`, classCall},
		{"init", `(async () => 1)()`, promiseHook(PromiseHookInit)},
		{"init-await", `(async () => { await 0; })()`, promiseHook(PromiseHookInit)},
		{"init-builtin", `Promise.resolve(1)`, promiseHook(PromiseHookInit)},
		// The second promise an async function makes is its await's, with the frame parking.
		{"init-park", `(async () => { await 0; })()`, func(p *panicVM, armed *panicOnce) {
			made := 0
			p.SetPromiseHook(func(k PromiseHookType, _, _ value.Value) {
				if k == PromiseHookInit && bool(*armed) {
					if made++; made == 2 {
						armed.fire()
					}
				}
			})
		}},
		{"resolve", `(async () => 1)()`, promiseHook(PromiseHookResolve)},
		{"codegen", `eval(5)`, func(p *panicVM, armed *panicOnce) {
			p.SetModifyCodeGenHook(func(value.Value, bool) (CodeGenVerdict, error) {
				armed.fire()
				return CodeGenVerdict{Allowed: true}, nil
			})
		}},
		{"import", `import('x')`, func(p *panicVM, armed *panicOnce) {
			p.SetDynamicImportHook(func(int, string, bytecode.ImportAttrs) (value.Value, error) {
				armed.fire()
				return value.Undefined, nil
			})
		}},
		{"interrupt", `irq(); for (let i = 0; i < 1e9; i++) {}`, func(p *panicVM, armed *panicOnce) {
			p.define(t, "irq", func(*VM, value.Value, []value.Value) (value.Value, error) {
				p.RequestInterrupt(func() { armed.fire() })
				return value.Undefined, nil
			})
		}},
		// A context hook's JS panics out of its call: the context hooks must run again after.
		{"context", `(async () => 1)()`, func(p *panicVM, armed *panicOnce) {
			classCall(p, armed)
			p.SetPromiseHooks(p.kept[0], value.Undefined, value.Undefined, value.Undefined)
		}},
	}
	for _, tier := range panicTiers {
		for _, c := range cases {
			t.Run(tier.name+"/"+c.name, func(t *testing.T) {
				if c.name == "interrupt" && !tier.native {
					t.Skip("the interpreter runs interrupts only in a builtin's poll, inside its host call")
				}
				run := func(hook func(*panicVM, *panicOnce), path string) (*panicVM, string) {
					src := "var junk, hooked = 0;\n" +
						"keep(function () { hooked++; (class {})(); });\n" +
						"go(); var got = 'none';\n" +
						"try { outer(() => { try { " + path + "; } finally { junk = 1; } }); throw 'after'; } catch (e) { got = e; }\n" +
						"if (got !== 'after') throw new Error('got ' + got);\n" +
						"var seen = hooked; (async () => 1)(); if (seen && hooked === seen) throw new Error('context hooks off');\n" +
						hostPanicWork
					p := newPanicVM(t, tier.native, src)
					armed := panicOnce(false)
					p.define(t, "go", func(*VM, value.Value, []value.Value) (value.Value, error) {
						if hook != nil {
							hook(p, &armed)
							armed = true
						}
						return value.Undefined, nil
					})
					before := idleState(p.VM)
					p.run(t)
					return p, idleDiff(before, idleState(p.VM))
				}
				_, clean := run(nil, "0")
				p, left := run(c.hook, c.path)
				if p.recovered != 1 {
					t.Fatalf("outer recovered %d panics, want 1", p.recovered)
				}
				if left != clean {
					t.Fatalf("left%s, not%s", left, clean)
				}
			})
		}
	}
}

// TestCallbackRecoversPanic: a Go callback the VM calls in a loop of its own (ForOf, ForIn,
// RunCallbacks), a job error handler
// or a promise hook recovers a panic out of the JS it called, and returns. The VM goes
// on running JS after it, so what the panic left is unwound as the callback returns.
func TestCallbackRecoversPanic(t *testing.T) {
	const src = `var junk;
keep(function () { (function () { return boom.call(null); }).call(null); });
keep(function () { (function* () { try { boom.call(null); } finally { junk = 1; } })().next(); });
keep(function () { JSON.stringify({ a: 1 }, (k, v) => k ? boom() : v); });
keep([1, 2]); keep({ a: 1, b: 2 });
var q = []; keep(q); q.push(() => 1, undefined, undefined, () => 2, undefined, undefined);
keep(function () { return Promise.resolve(1); });
keep(function () { throw 1; });
'ok'`
	for _, tier := range panicTiers {
		for panicker, name := range []string{"builtins", "generator", "json"} {
			for _, loop := range []string{"forof", "forin", "enter", "exit", "joberror", "hook"} {
				t.Run(tier.name+"/"+loop+"/"+name, func(t *testing.T) {
					p := newPanicVM(t, tier.native, src)
					p.run(t)
					fn, arr, obj, queue, resolve := p.kept[panicker], p.kept[3], p.kept[4], p.kept[5], p.kept[6]
					before := idleState(p.VM)
					var during, after []string
					call := func() {
						defer func() {
							if recover() != nil {
								p.recovered++
							}
						}()
						p.Call(fn, value.Undefined, nil)
					}
					// Each call of back but the first follows one that recovered.
					back := func() {
						during = append(during, callbackDiff(before, p.VM))
						call()
					}
					var err error
					switch loop {
					case "forof":
						err = p.ForOf(arr, func(value.Value) error { back(); return nil })
					case "forin":
						err = p.ForIn(obj, func(value.Value) error { back(); return nil })
					case "enter":
						err = p.RunCallbacksObserved(queue, nil, func(int) error { back(); return nil }, nil)
					case "exit":
						err = p.RunCallbacksObserved(queue, nil, nil, func(int, bool) error { back(); return nil })
					case "joberror":
						p.SetJobErrorHandler(func(value.Value) error { back(); return nil })
						for range 2 {
							if err = p.QueueJob(p.kept[7]); err != nil {
								t.Fatal(err)
							}
						}
						err = p.RunJobs()
					case "hook":
						p.SetPromiseHook(func(k PromiseHookType, _, _ value.Value) {
							if k == PromiseHookInit && len(during) == len(after) {
								back()
							}
						})
						for range 2 {
							_, err = p.Call(resolve, value.Undefined, nil)
							after = append(after, callbackDiff(before, p.VM))
						}
						p.SetPromiseHook(nil)
					}
					if err != nil {
						t.Fatal(err)
					}
					if p.recovered != 2 || len(during) != 2 {
						t.Fatalf("recovered %d panics in %d calls, want 2", p.recovered, len(during))
					}
					if loop == "hook" {
						if after[0] != "" || after[1] != "" {
							t.Fatalf("the hook's calls left%s, then%s", after[0], after[1])
						}
					} else if during[0] != during[1] {
						t.Fatalf("the second call began with%s, the first with%s", during[1], during[0])
					}
					if left := callbackDiff(before, p.VM); left != "" {
						t.Fatal("left" + left)
					}
				})
			}
		}
	}
}

// callbackDiff is idleDiff without the handler stack's cell, which the first try allocates and which a
// body's own stands in for when there was none.
func callbackDiff(before []idleField, v *VM) string {
	now := idleState(v)
	for i, f := range now {
		if f.name == "handlerStackSet" {
			now[i].n = before[i].n
		}
	}
	return idleDiff(before, now)
}

// TestUnwindEntry: a panic leaves the outermost call, from a Go promise hook under a builtin with no
// JS entered since its host call began, or from a context hook's JS. UnwindEntry puts the VM back,
// the pending host call among what it drops, so later calls find it idle.
func TestUnwindEntry(t *testing.T) {
	const src = `var f = function () { return [1, 2].map((x) => Promise.resolve(x)); }; keep(f);
keep(function () { boom(); });
keep(function () { return [{ toString() { return boom(); } }].join(); });
keep(function () { (async () => { boom(); })(); });
keep(function () { (function* () { boom.call(null); })().next(); });
for (let i = 0; i < 50; i++) f(); 'ok'`
	for _, tier := range panicTiers {
		for _, how := range []string{"gohook", "contexthook", "join", "async", "generator"} {
			t.Run(tier.name+"/"+how, func(t *testing.T) {
				p := newPanicVM(t, tier.native, src)
				p.run(t)
				f, before := p.kept[0], idleState(p.VM)
				call, armed := f, panicOnce(true)
				switch how {
				case "gohook":
					p.SetPromiseHook(func(PromiseHookType, value.Value, value.Value) { armed.fire() })
				case "contexthook":
					p.SetPromiseHooks(p.kept[1], value.Undefined, value.Undefined, value.Undefined)
				case "join":
					call = p.kept[2]
				case "async":
					call = p.kept[3]
				case "generator":
					call = p.kept[4]
				}
				e := p.MarkEntry()
				var panicked any
				func() {
					defer func() {
						if panicked = recover(); panicked != nil {
							p.UnwindEntry(e)
						}
					}()
					p.Call(call, value.Undefined, nil)
				}()
				if panicked == nil {
					t.Fatal("no panic")
				}
				if left := idleDiff(before, idleState(p.VM)); left != "" {
					t.Fatal("UnwindEntry left" + left)
				}
				if p.pendHost.set || p.inPromiseHook || p.fast.live {
					t.Fatalf("UnwindEntry left pendHost %v, inPromiseHook %v, fast %v", p.pendHost.set, p.inPromiseHook, p.fast.live)
				}
				p.SetPromiseHook(nil)
				p.SetPromiseHooks(value.Undefined, value.Undefined, value.Undefined, value.Undefined)
				for i := range 50 {
					if _, err := p.Call(f, value.Undefined, nil); err != nil {
						t.Fatalf("call %d: %v", i, err)
					}
				}
				if left := idleDiff(before, idleState(p.VM)); left != "" {
					t.Fatal("after 50 more calls, left" + left)
				}
			})
		}
	}
}

// TestPanicRestoresRealm: the calls a panic unwinds switched realms, in the loop, for a host callee, a
// generator's resume or a Go call into another realm. The host call that recovers it ends in the realm
// it began in, with no switch left saved.
func TestPanicRestoresRealm(t *testing.T) {
	const src = `var junk;
var gen = function* () { yield; boom(); };
var made = () => { const g = gen(); g.next(); return g; };
keep(made);
'ok'`
	// Each path runs in the main realm; guard is a host function of the other realm (swapped) or of the
	// main one, and recovers the panic out of its argument.
	paths := []struct{ name, src string }{
		{"loop", `guard(() => other.fn())`},
		{"host", `guard(() => other.host())`},
		{"generator", `const g = made(); guard(() => g.next())`},
		{"swapped-generator", `const g = made(); other.guard(() => g.next())`},
		{"swapped-loop", `const g = made(); other.guard(() => other.fn())`},
		{"eval", `guard(() => evalOther())`},
		{"classcall", `guard(() => new other.C()); guard(() => other.C())`},
	}
	for _, tier := range panicTiers {
		for _, path := range paths {
			t.Run(tier.name+"/"+path.name, func(t *testing.T) {
				p := newPanicVM(t, tier.native, src+";\nkeep(() => { "+path.src+"; return Object.getPrototypeOf([]) === Array.prototype && new Error() instanceof Error; });'ok'")
				p.run(t)
				other, err := p.CreateRealm()
				if err != nil {
					t.Fatal(err)
				}
				guard := func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
					defer func() {
						if recover() != nil {
							p.recovered++
						}
					}()
					return vm.Call(args[0], value.Undefined, nil)
				}
				p.define(t, "guard", guard)
				boomFn, err := p.GetProperty(p.GlobalThis(), "boom")
				if err != nil {
					t.Fatal(err)
				}
				var exports value.Value
				if _, err := p.InRealm(other.Ref(), func() (err error) {
					p.define(t, "guard", guard)
					p.define(t, "host", func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
						return vm.Call(boomFn, value.Undefined, nil)
					})
					p.define(t, "boom", func(*VM, value.Value, []value.Value) (value.Value, error) { panic(errors.New("boom")) })
					exports, err = p.EvalScript(`({ fn: function () { boom(); }, host, guard, C: class { constructor() { boom(); } } })`)
					return err
				}); err != nil {
					t.Fatal(err)
				}
				if err := p.DefineGlobal("other", exports); err != nil {
					t.Fatal(err)
				}
				p.SetClassCallHook(func(value.Value) error { panic(errors.New("hook")) })
				p.define(t, "evalOther", func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
					var res value.Value
					_, err := vm.InRealm(other.Ref(), func() (err error) {
						res, err = vm.EvalScript(`boom()`)
						return err
					})
					return res, err
				})
				check := p.kept[len(p.kept)-1]
				before, global, held := idleState(p.VM), p.globalObj, len(p.heldRealms)
				res, err := p.Call(check, value.Undefined, nil)
				if err != nil {
					t.Fatal(err)
				}
				if p.recovered == 0 {
					t.Fatal("guard recovered nothing")
				}
				if res != value.True {
					t.Fatal("the caller's code runs in another realm")
				}
				if p.globalObj != global || len(p.heldRealms) != held {
					t.Fatalf("realm %d (not %d), %d held (not %d)", p.globalObj, global, len(p.heldRealms), held)
				}
				if left := idleDiff(before, idleState(p.VM)); left != "" {
					t.Fatal("left" + left)
				}
			})
		}
	}
}

// TestFastVariantRecoversPanic: a fast variant recovers a panic that left its own lift of its hold, or
// a Go hook's it ran before any entry into JS; its call ends with the hold as it found it.
func TestFastVariantRecoversPanic(t *testing.T) {
	const src = `var junk;
keep(function () { inner(); boom(); });
keep((n) => { for (let i = 0; i < n; i++) fast(); });
'ok'`
	for _, how := range []string{"lifted", "unflushed"} {
		t.Run(how, func(t *testing.T) {
			p := newPanicVM(t, true, src)
			recoverIt := func() {
				if recover() != nil {
					p.recovered++
				}
			}
			armed := panicOnce(false)
			variant := func() {
				defer recoverIt()
				if how == "lifted" {
					p.LeaveHostCall()
					p.Call(p.kept[0], value.Undefined, nil)
					p.ReenterHostCall()
				} else {
					armed = true
					p.newPromise()
				}
			}
			f, err := p.DefineFastHostFunc(func(*VM, value.Value, []value.Value) (value.Value, error) {
				variant()
				return value.Undefined, nil
			}, func(value.Value, []value.Value) (value.Value, bool) {
				variant()
				return value.Undefined, true
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := p.DefineGlobal("fast", f); err != nil {
				t.Fatal(err)
			}
			// A variant's call under the recovering one's replaces its record.
			inner, err := p.DefineFastHostFunc(func(*VM, value.Value, []value.Value) (value.Value, error) {
				return value.Undefined, nil
			}, func(value.Value, []value.Value) (value.Value, bool) { return value.Undefined, true })
			if err != nil {
				t.Fatal(err)
			}
			if err := p.DefineGlobal("inner", inner); err != nil {
				t.Fatal(err)
			}
			p.run(t)
			if how == "unflushed" {
				p.SetPromiseHook(func(PromiseHookType, value.Value, value.Value) { armed.fire() })
			}
			before := idleState(p.VM)
			if _, err := p.Call(p.kept[1], value.Undefined, []value.Value{value.Number(100)}); err != nil {
				t.Fatal(err)
			}
			if p.recovered != 100 {
				t.Fatalf("recovered %d panics, want 100", p.recovered)
			}
			if left := idleDiff(before, idleState(p.VM)); left != "" {
				t.Fatal("left" + left)
			}
		})
	}
}
