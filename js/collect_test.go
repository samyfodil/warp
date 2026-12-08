package js

import (
	"runtime"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// Code a forwarding builtin calls (Reflect.apply and construct, Function.prototype.call and apply,
// and the bound forms node's primordials make of them) collects like code JS calls directly: each
// allocates ten times the memory limit in garbage.
func TestForwardedCallsCollect(t *testing.T) {
	for _, call := range []string{
		`Reflect.apply(churn, null, [])`,
		`Reflect.construct(function () { churn(); }, [])`,
		`churn.call(null)`,
		`churn.apply(null, [])`,
		`Function.prototype.call.bind(Function.prototype.call)(churn, null)`,
		`Reflect.apply(Reflect.apply, null, [churn, null, []])`,
	} {
		for _, opts := range [][]Option{{WithMemoryLimit(8 << 20), WithGenerational(false), WithIncrementalMarking(false)}, {WithMemoryLimit(8 << 20)}} {
			r := newRT(t, opts...)
			src := `function churn() {
				let keep = [];
				for (let i = 0; i < 800000; i++) {
					keep.push({ i, s: "x" + i });
					if (keep.length === 10000) keep = [];
				}
			}
			` + call + `; "ok"`
			v, err := r.RunString(src)
			if err != nil {
				t.Fatalf("%s: %v", call, err)
			}
			if v.String() != "ok" {
				t.Fatalf("%s: %v", call, v)
			}
		}
	}
}

// Under WithGenerational, an array that outlives collections, so is old, keeps what is stored into it
// after them: each round puts a fresh object at every slot amid garbage, ten times the memory limit
// in all. The young budget is well under the limit, so most collections are minor ones: an 8 MB heap
// has no room for the default budget, and collects in full every time.
//
// Ablate: skip the remembered cells outside the sealed prefix in markRemembered — a minor collection
// frees the objects only the array holds, and the sum is wrong or the run faults.
func TestGenerationalKeepsStores(t *testing.T) {
	defer mem.SetYoungBudgetForTest(256 << 10)()
	r := newRT(t, WithMemoryLimit(8<<20), WithGenerational(true))
	v, err := r.RunString(`
		const table = [];
		for (let i = 0; i < 1000; i++) table.push({ v: 0, s: "" });
		for (let round = 1; round <= 20; round++) {
			for (let i = 0; i < 1000; i++) table[i] = { v: round * i, s: "r" + round };
			let junk = [];
			for (let j = 0; j < 40000; j++) {
				junk.push({ j, s: "x" + j });
				if (junk.length === 1000) junk = [];
			}
		}
		let sum = 0;
		for (const o of table) sum += o.v + o.s.length;
		sum`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "9993000" {
		t.Fatalf("sum = %s, want 9993000", got)
	}
}

// With incremental marking, a host making objects from Go steps the mark and the lazy sweep, and
// with over half the arena live it runs the Go collector only after a collection that finished: a
// step leaves the arena holding what its collection has yet to free. And the arena does not run
// out: the lazy sweeps pace the next collection from what each left live.
//
// Ablate: drop the Collecting check from collectPressured — a Go collection runs at every step; or
// both of mem's lazy sweep pacing rules (sweepLazy's lowering of the trigger, endLazySweep's
// liveAfter; each has a test of its own) — the arena runs out of memory.
func TestIncrementalStepsForceNoGoCollection(t *testing.T) {
	for _, gen := range []bool{false, true} {
		r := newRT(t, WithMemoryLimit(32<<20), WithGenerational(gen), WithIncrementalMarking(true))
		if _, err := r.RunString(`var kept = []`); err != nil {
			t.Fatal(err)
		}
		for r.MemoryUsed() < r.memCap*3/5 {
			if _, err := r.RunString(`for (let i = 0; i < 10000; i++) kept.push({ i, s: "x" + kept.length })`); err != nil {
				t.Fatalf("gen %v: %v", gen, err)
			}
		}
		collections := 0
		r.OnGC(func(start bool) {
			if start {
				collections++
			}
		})
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		forced := ms.NumForcedGC
		for range 400 {
			if err := r.HandleScope(func() error {
				for range 1000 {
					if _, err := r.NewObject(); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				t.Fatalf("gen %v: %v", gen, err)
			}
		}
		runtime.ReadMemStats(&ms)
		forced = ms.NumForcedGC - forced
		t.Logf("gen %v: %d collections, %d forced Go collections", gen, collections, forced)
		if collections == 0 {
			t.Fatalf("gen %v: no collection ran", gen)
		}
		if forced > uint32(3*collections+3) {
			t.Fatalf("gen %v: %d forced Go collections for %d collections", gen, forced, collections)
		}
	}
}

// JS a Go host function calls back into collects, as does a microtask checkpoint run from one (node's
// runMicrotasks): the host function's own hold on collection is lifted while the JS it called runs.
func TestHostCallbacksCollect(t *testing.T) {
	const churn = `function churn() {
		let keep = [];
		for (let i = 0; i < 800000; i++) {
			keep.push({ i, s: "x" + i });
			if (keep.length === 10000) keep = [];
		}
	}`
	for _, opts := range [][]Option{{WithMemoryLimit(8 << 20), WithGenerational(false), WithIncrementalMarking(false)}, {WithMemoryLimit(8 << 20)}} {
		r := newRT(t, opts...)
		callBack, err := r.NewFunction("callBack", func(call FunctionCall) (Value, error) {
			return r.Call(call.Argument(0), Value{})
		})
		if err != nil {
			t.Fatal(err)
		}
		checkpoint, err := r.NewFunction("checkpoint", func(call FunctionCall) (Value, error) {
			return Value{}, r.PerformMicrotaskCheckpoint()
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Set("callBack", callBack); err != nil {
			t.Fatal(err)
		}
		if err := r.Set("checkpoint", checkpoint); err != nil {
			t.Fatal(err)
		}
		v, err := r.RunString(churn + `
			callBack(churn);
			callBack(() => callBack(churn));
			let done = false;
			Promise.resolve().then(churn).then(() => { done = true; });
			checkpoint();
			done ? "ok" : "jobs did not run"`)
		if err != nil {
			t.Fatal(err)
		}
		if v.String() != "ok" {
			t.Fatal(v.String())
		}
	}
}

// A script, a program or a script from an origin a host function runs collects as JS it calls does: each
// churns ten times the memory limit in garbage from inside a host function.
func TestScriptsRunFromHostFunctionsCollect(t *testing.T) {
	const churn = `function churn() {
		let keep = [];
		for (let i = 0; i < 800000; i++) {
			keep.push({ i, s: "x" + i });
			if (keep.length === 10000) keep = [];
		}
	}`
	prog, err := Compile("churn.js", "churn(); 'program'")
	if err != nil {
		t.Fatal(err)
	}
	runs := map[string]func(r *Runtime) (Value, error){
		"RunString":  func(r *Runtime) (Value, error) { return r.RunString("churn(); 'script'") },
		"RunProgram": func(r *Runtime) (Value, error) { return r.RunProgram(prog) },
		"RunScriptFrom": func(r *Runtime) (Value, error) {
			return r.RunScriptFrom(Value{}, "churn(); 'from'", ScriptOrigin{Name: "from.js"})
		},
	}
	for name, run := range runs {
		r := newRT(t, WithMemoryLimit(8<<20))
		host, err := r.NewFunction("host", func(FunctionCall) (Value, error) { return run(r) })
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Set("host", host); err != nil {
			t.Fatal(err)
		}
		v, err := r.RunString(churn + "; host()")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if v.String() == "" {
			t.Fatalf("%s: no result", name)
		}
	}
}

// The values a React or ThenBound reaction is bound to live while it waits, however much is
// collected meanwhile: one object (held by the reaction itself) and several values (an array).
func TestBoundReactionsKeepTheirValues(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	var got []string
	rec := must(t)(r.NewFunction("rec", func(call FunctionCall) (Value, error) {
		for _, a := range call.Arguments[:len(call.Arguments)-1] {
			s := a.String()
			if a.IsObject() {
				s = must(t)(a.Get("tag")).String()
			}
			got = append(got, s)
		}
		return Value{}, nil
	}))
	mk := func(tag string) Value {
		return must(t)(r.RunString(`({ tag: "` + tag + `", pad: new Array(64).fill("` + tag + `") })`))
	}
	p := must(t)(r.NewPendingPromise())
	if err := r.React(p, rec, Value{}, mk("one")); err != nil {
		t.Fatal(err)
	}
	if err := r.React(p, rec, Value{}, mk("a"), must(t)(r.ToValue(2))); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ThenBound(p, rec, Value{}, mk("then")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`{ let keep = []; for (let i = 0; i < 400000; i++) { keep.push({ i, s: "x" + i }); if (keep.length === 5000) keep = []; } }`); err != nil {
		t.Fatal(err)
	}
	if err := r.ResolvePromise(p, must(t)(r.ToValue("v"))); err != nil {
		t.Fatal(err)
	}
	if err := r.PerformMicrotaskCheckpoint(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "one,a,2,then" {
		t.Fatalf("bound values %v", got)
	}
}

// A microtask checkpoint a host function runs from machine code drains the jobs in machine code, and
// the code that called the host function goes on in its own activation: the call it makes next
// returns to it (node's processTimers calls runNextTicks, which runs the reactions, then
// listOnTimeout).
func TestCheckpointFromCodeKeepsCaller(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"bytecode", []Option{WithInterpreterOnly()}}, {"native", nil}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			checkpoint := must(t)(r.NewFunction("checkpoint", func(FunctionCall) (Value, error) {
				return Value{}, r.PerformMicrotaskCheckpoint()
			}))
			if err := r.Set("checkpoint", checkpoint); err != nil {
				t.Fatal(err)
			}
			v, err := r.RunString(`
				let ran = 0;
				function after() { ran += 1; }
				function next(i) { return i * 2; }
				function run() {
					let sum = 0;
					for (let i = 0; i < 3; i++) {
						Promise.resolve().then(after);
						checkpoint();
						sum += next(i);
					}
					return sum + " " + ran;
				}
				run()`)
			if err != nil {
				t.Fatal(err)
			}
			if v.String() != "6 3" {
				t.Fatalf("got %q, want %q", v.String(), "6 3")
			}
		})
	}
}
