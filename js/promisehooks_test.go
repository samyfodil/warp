package js

import (
	"strconv"
	"strings"
	"testing"
)

// SetPromiseHook's hook gets every promise event as V8 orders it with the context's hooks: init
// with the parent, and before and after around a reaction, after the context's hook of it
// (RunAllPromiseHooks); resolve as the promise is resolved, so before the context's resolve of a
// fulfillment, which runs as the promise settles. On its own it keeps the promise kernels off as the
// context's hooks do, so hot code reports each promise.
//
// Ablate: drop the isolate hook's call in runPromiseHook (every case fails); run settledHooks'
// isolate hook after the context's for a fulfillment (order fails); leave promiseHooksOn false for
// it (alone fails on native).
func TestSetPromiseHook(t *testing.T) {
	names := map[PromiseHookType]string{PromiseHookInit: "init", PromiseHookResolve: "resolve", PromiseHookBefore: "before", PromiseHookAfter: "after"}
	const src = `function run() { return Promise.resolve(1).then((v) => v); }`
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name+"/alone", func(t *testing.T) {
			r := newRT(t, tier.opts...)
			if _, err := r.RunString(src + `; for (let i = 0; i < 300; i++) run();`); err != nil {
				t.Fatal(err)
			}
			count := map[PromiseHookType]int{}
			r.SetPromiseHook(func(kind PromiseHookType, p, parent Value) {
				if p.IsPromise() {
					count[kind]++
				}
			})
			if _, err := r.RunString(`for (let i = 0; i < 300; i++) run();`); err != nil {
				t.Fatal(err)
			}
			want := map[PromiseHookType]int{PromiseHookInit: 600, PromiseHookResolve: 600, PromiseHookBefore: 300, PromiseHookAfter: 300}
			for kind, n := range want {
				if count[kind] != n {
					t.Errorf("%s: %d events, want %d", names[kind], count[kind], n)
				}
			}
			r.SetPromiseHook(nil)
			count = map[PromiseHookType]int{}
			if _, err := r.RunString(`run();`); err != nil {
				t.Fatal(err)
			}
			if len(count) != 0 {
				t.Errorf("hook removed: %v", count)
			}
		})
		t.Run(tier.name+"/order", func(t *testing.T) {
			r := newRT(t, tier.opts...)
			var log []string
			var hooks [4]Value
			for i, name := range []string{"init", "before", "after", "resolve"} {
				fn, err := r.NewFunction("", func(FunctionCall) (Value, error) {
					log = append(log, "ctx "+name)
					return Value{}, nil
				})
				if err != nil {
					t.Fatal(err)
				}
				hooks[i] = fn
			}
			if err := r.SetPromiseHooks(hooks[0], hooks[1], hooks[2], hooks[3]); err != nil {
				t.Fatal(err)
			}
			r.SetPromiseHook(func(kind PromiseHookType, p, parent Value) {
				log = append(log, names[kind]+" "+strconv.FormatBool(p.IsPromise())+" "+strconv.FormatBool(parent.IsPromise()))
			})
			if _, err := r.RunString(src + `; run();`); err != nil {
				t.Fatal(err)
			}
			const want = "ctx init, init true false, resolve true false, ctx resolve, ctx init, init true true, " +
				"ctx before, before true false, resolve true false, ctx resolve, ctx after, after true false"
			if got := strings.Join(log, ", "); got != want {
				t.Errorf("events:\n got %s\nwant %s", got, want)
			}
		})
	}
}

// An await is V8's Await as the hooks see it, which node's async_hooks report. The async function's
// promise is made in its frame. An operand that is no promise of %Promise% is wrapped in a promise
// deriving from the async function's, made in its frame at the await, and a promise of another
// constructor resolves the wrapper through a PromiseResolveThenableJob: the job runs before and
// after for the wrapper and calls then, whose promise derives from none, and the wrapper's resolve
// runs only as it settles. A throwaway promise deriving from the awaited one is made at the await
// too; the job resuming the frame runs before and after for it and resolves it, after the step
// resolves the async function's promise.
//
// Ablate: make the wrapper of parkAwait from no parent (operand and subclass fail); make no
// throwaway (every case fails); hook the await job with the async function's promise (every case
// fails); drop newAsyncPromise's pushAsyncFrame (every case fails on its frames); run the context's
// resolve hook in resolvedHook, or leave the capability's promise out of hookedPromise (subclass
// fails).
func TestPromiseHookAwait(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"operand", `async function a() { await null; return 1; } a();`,
			"init p0 - [a outer] | init p1 p0 [a outer] | resolve p1 [a outer] | init p2 p1 [a outer] | end | " +
				"before p2 | resolve p0 [a] | resolve p2 [] | after p2"},
		{"promise", `async function a() { await p; } const p = Promise.resolve(1); a();`,
			"init p0 - [outer] | resolve p0 [outer] | init p1 - [a outer] | init p2 p0 [a outer] | end | " +
				"before p2 | resolve p1 [a] | resolve p2 [] | after p2"},
		{"subclass", `class P extends Promise {} async function a() { await p; } const p = P.resolve(1); a();`,
			"init p0 - [outer] | resolve p0 [outer] | init p1 - [a outer] | init p2 p1 [a outer] | init p3 p2 [a outer] | end | " +
				"before p2 | init p4 - [] | after p2 | before p4 | resolve p2 [] | resolve p4 [] | after p4 | " +
				"before p3 | resolve p1 [a] | resolve p3 [] | after p3"},
		{"throw", `async function a() { await null; throw 1; } a().catch(() => {});`,
			"init p0 - [a outer] | init p1 p0 [a outer] | resolve p1 [a outer] | init p2 p1 [a outer] | init p3 p0 [outer] | end | " +
				"before p2 | resolve p0 [a] | resolve p2 [] | after p2 | before p3 | resolve p3 [] | after p3"},
		{"sync", `async function a() { return 1; } a();`,
			"init p0 - [a outer] | resolve p0 [a outer] | end"},
	}
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		for _, c := range cases {
			t.Run(tier.name+"/"+c.name, func(t *testing.T) {
				r := newRT(t, tier.opts...)
				var log []string
				ids := map[Value]string{}
				name := func(p Value) string {
					for k, n := range ids {
						if k.StrictEquals(p) {
							return n
						}
					}
					return "-"
				}
				hook := func(kind string) Value {
					fn, err := r.NewFunction("", func(call FunctionCall) (Value, error) {
						p := call.Argument(0)
						var frames []string
						for _, f := range r.CurrentStack(10) {
							if f.FunctionName == "a" || f.FunctionName == "outer" {
								frames = append(frames, f.FunctionName)
							}
						}
						stack := " [" + strings.Join(frames, " ") + "]"
						switch kind {
						case "init":
							n := "p" + strconv.Itoa(len(ids))
							ids[p.Keep()] = n
							log = append(log, "init "+n+" "+name(call.Argument(1))+stack)
						case "resolve":
							log = append(log, "resolve "+name(p)+stack)
						default:
							log = append(log, kind+" "+name(p))
						}
						return Value{}, nil
					})
					if err != nil {
						t.Fatal(err)
					}
					return fn
				}
				if err := r.SetPromiseHooks(hook("init"), hook("before"), hook("after"), hook("resolve")); err != nil {
					t.Fatal(err)
				}
				end, err := r.NewFunction("end", func(FunctionCall) (Value, error) {
					log = append(log, "end")
					return Value{}, nil
				})
				if err != nil {
					t.Fatal(err)
				}
				g, err := r.GlobalObject()
				if err != nil {
					t.Fatal(err)
				}
				if err := g.Set("end", end); err != nil {
					t.Fatal(err)
				}
				if _, err := r.RunString(`function outer() { ` + c.src + ` } outer(); end();`); err != nil {
					t.Fatal(err)
				}
				if got := strings.Join(log, " | "); got != c.want {
					t.Errorf("events:\n got %s\nwant %s", got, c.want)
				}
			})
		}
	}
}

// The init promise hook runs for the promise new Promise makes, as V8's PromiseConstructor runs it:
// before the executor, with no parent, for a subclass's construct too, and on machine code, where
// the hooks keep the constructor's kernel off.
//
// Ablate: drop the init hook in hostPromiseCtor.
func TestPromiseHookInitNewPromise(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			init, err := r.RunString(`var seen = []; (p, parent) => { seen.push('init ' + (p instanceof Promise) + ' ' + parent); }`)
			if err != nil {
				t.Fatal(err)
			}
			if err := r.SetPromiseHooks(init, Value{}, Value{}, Value{}); err != nil {
				t.Fatal(err)
			}
			v, err := r.RunString(`
class Sub extends Promise {}
function make() { return new Promise((res) => res(1)); }
for (let i = 0; i < 300; i++) make();
const hot = seen.length;
seen.length = 0;
new Promise((res) => { seen.push('executor'); res(1); });
new Sub(() => seen.push('sub executor'));
hot + ' | ' + seen.join(' | ')`)
			if err != nil {
				t.Fatal(err)
			}
			const want = "300 | init true undefined | executor | init true undefined | sub executor"
			if got := v.String(); got != want {
				t.Errorf("init hooks:\n got %s\nwant %s", got, want)
			}
		})
	}
}
