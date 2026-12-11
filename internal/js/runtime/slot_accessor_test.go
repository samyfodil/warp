//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// runSlotProgram is runGlobalProgram with slot(v, load) on the global object: an array of the getter
// and setter NewSlotAccessor makes of v, lazily loaded by load when it is a function.
func runSlotProgram(t *testing.T, p *bytecode.Artifact, native, stress bool) string {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	slot, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		get, set, err := vm.NewSlotAccessor(arg(args, 0), arg(args, 1))
		if err != nil {
			return value.Undefined, err
		}
		return vm.NewArrayFromValues([]value.Value{get, set})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("slot", slot); err != nil {
		t.Fatal(err)
	}
	v.mem.SetGCStress(stress)
	defer v.mem.SetGCStress(false)
	r, err := v.Run()
	if err != nil {
		return "THROW: " + err.Error()
	}
	return v.ToString(value.Value(r))
}

// TestSlotAccessors: NewSlotAccessor's getter answers where a global or property read calls it, or a
// call does, with no handoff, and its setter, called or run by a global assignment, replaces the
// value the next read answers, objects stored and read under the collector at every safe point
// included. A lazy value is loaded by the first read that finds it empty, kept unless nullish, and
// never loaded once set. The native tier gives what the bytecode tier gives.
func TestSlotAccessors(t *testing.T) {
	for _, c := range []struct {
		name, src string
		op        bytecode.Op
		handoffs  int
	}{
		{"global", `var p = slot(1); Object.defineProperty(globalThis, "g", {configurable: true, get: p[0], set: p[1]});
			function f() { return g; } var r = 0; for (var i = 0; i < 50; i++) { p[1](i); r += f(); } r`, bytecode.OpGetGlobal, 5},
		{"global assignment", `var p = slot(1); Object.defineProperty(globalThis, "g", {configurable: true, get: p[0], set: p[1]});
			function f() { return g; } var r = 0; for (var i = 0; i < 50; i++) { g = i; r += f(); } r`, bytecode.OpGetGlobal, 5},
		{"property", `var p = slot(0); var o = {}; Object.defineProperty(o, "x", {get: p[0], set: p[1]});
			function f(o) { return o.x; } var r = 0; for (var i = 0; i < 50; i++) { o.x = i; r += f(o); } r`, bytecode.OpGetProp, 0},
		{"calls", `var p = slot(0); var get = p[0], set = p[1]; var r = 0;
			for (var i = 0; i < 50; i++) { r += set(i) === undefined ? get() : 1000; } r`, bytecode.OpCall, 2},
		{"no argument", `var p = slot(5); var r = []; for (var i = 0; i < 10; i++) { r.push(p[0]()); p[1](); } r.join()`, bytecode.OpCall, 2},
		{"receiver", `var p = slot("v"); var r = []; for (var i = 0; i < 10; i++) r.push(p[0].call(i), Reflect.apply(p[0], null, [])); r.join()`, bytecode.OpGetProp, 0},
		{"objects", `var p = slot(null); var o = {}; Object.defineProperty(o, "x", {get: p[0]}); var keep = [];
			function f(o) { return o.x; } var r = 0;
			for (var i = 0; i < 200; i++) { var v = {k: i, s: "s" + i}; p[1](v); if (i % 7 == 0) keep.push(v); r += f(o).k + f(o).s.length; }
			r + ":" + keep.length + ":" + (f(o).k === 199)`, bytecode.OpGetProp, 0},
		{"lazy", `var n = 0; var p = slot(undefined, function () { n++; return {k: 3}; });
			Object.defineProperty(globalThis, "g", {configurable: true, get: p[0], set: p[1]});
			function f() { return g.k; } var r = 0; for (var i = 0; i < 50; i++) r += f(); r + ":" + n`, bytecode.OpGetGlobal, 6},
		{"lazy nullish", `var n = 0; var p = slot(undefined, function () { n++; return n < 5 ? undefined : n; }); var r = [];
			for (var i = 0; i < 10; i++) r.push(p[0]()); r.join() + ":" + n`, bytecode.OpGetProp, 0},
		{"lazy set first", `var n = 0; var p = slot(undefined, function () { n++; return 1; }); p[1](undefined); var r = [];
			for (var i = 0; i < 10; i++) { r.push(p[0]()); if (i == 5) p[1](i); } r.join() + ":" + n`, bytecode.OpGetProp, 0},
		{"lazy throws", `var n = 0; var p = slot(undefined, function () { if (++n < 3) throw new Error("x" + n); return n; }); var r = [];
			for (var i = 0; i < 6; i++) { try { r.push(p[0]()); } catch (e) { r.push(e.message); } } r.join()`, bytecode.OpGetProp, 0},
		{"two accessors", `var a = slot(1), b = slot(2); var o = {}; Object.defineProperty(o, "a", {get: a[0]});
			Object.defineProperty(o, "b", {get: b[0]}); var r = 0;
			for (var i = 0; i < 20; i++) { a[1](i); r += o.a * 100 + o.b; } r`, bytecode.OpGetProp, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runSlotProgram(t, p, false, false)
			for _, stress := range []bool{false, true} {
				n := 0
				ZZBaselineStepHook = func(op bytecode.Op) {
					if op == c.op {
						n++
					}
				}
				got := runSlotProgram(t, p, true, stress)
				ZZBaselineStepHook = nil
				if got != want {
					t.Fatalf("stress %v: native %q, bytecode %q", stress, got, want)
				}
				if n > c.handoffs {
					t.Fatalf("stress %v: %d %s handoffs, want at most %d", stress, n, c.op, c.handoffs)
				}
			}
			t.Logf("%s", want)
		})
	}
}

// TestCallbackQueueNative: a host function with HandQueueCallback queues on a callback queue in
// machine code what its Go function (QueueCallback) queues, under the collector at every safe point
// too (the queue tenured and young callbacks stored into it), and RunCallbacks makes the calls in
// order under their continuation data.
func TestCallbackQueueNative(t *testing.T) {
	src := `var log = []; function mk(i) { var o = {k: i}; return function () { log.push(o.k + ":" + getData()); }; }
		function f() { for (var i = 0; i < 300; i++) { setData(i % 4 ? "d" + i : undefined); tick(mk(i)); } setData(undefined); }
		f(); drain(Q); f(); drain(Q); log.length + "|" + log.slice(0, 5).join() + "|" + log.slice(-3).join()`
	p := compileProgram(t, src)
	run := func(native, stress bool) (string, int) {
		v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		q, err := v.NewCallbackQueue()
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		tick, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			calls++
			data := vm.readU32(vm.hostCell, value.FuncFastDataOff)
			return value.Undefined, vm.QueueCallback(vm.elemAt(vm.arrayElements(data), 1), arg(args, 0), value.Undefined)
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := v.SetHostKernel(tick, jitcore.HandQueueCallback, []value.Value{value.Undefined, q}); err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal("Q", q); err != nil {
			t.Fatal(err)
		}
		drain, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			return value.Undefined, vm.RunCallbacks(arg(args, 0), nil)
		})
		if err != nil {
			t.Fatal(err)
		}
		get, err := v.NewContinuationFunction(false)
		if err != nil {
			t.Fatal(err)
		}
		set, err := v.NewContinuationFunction(true)
		if err != nil {
			t.Fatal(err)
		}
		for name, f := range map[string]value.Value{"tick": tick, "drain": drain, "getData": get, "setData": set} {
			if err := v.DefineGlobal(name, f); err != nil {
				t.Fatal(err)
			}
		}
		v.mem.SetGCStress(stress)
		defer v.mem.SetGCStress(false)
		r, err := v.Run()
		if err != nil {
			return "THROW: " + err.Error(), calls
		}
		return v.ToString(value.Value(r)), calls
	}
	want, _ := run(false, false)
	if want != "600|0:undefined,1:d1,2:d2,3:d3,4:undefined|297:d297,298:d298,299:d299" {
		t.Fatalf("bytecode: %s", want)
	}
	for _, stress := range []bool{false, true} {
		got, calls := run(true, stress)
		if got != want {
			t.Fatalf("stress %v: native %q, bytecode %q", stress, got, want)
		}
		t.Logf("stress %v: the Go function ran %d of 600 times", stress, calls)
		if !stress && calls > 30 {
			t.Fatalf("the Go function ran %d of 600 times", calls)
		}
	}
}
