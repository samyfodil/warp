//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A host function machine code calls in place (GoCall) makes its host activation (the frame mark, the
// function cell HostData reads) only once something reads it, and puts back what it replaced after:
// whichever way the call ended, a probe after it finds the activation of its own call and nothing the
// call left. The calls are made from a loop, and each shape (an activation read without a flush, a
// flush by a call back into JS, a throw after one) is one a lazy call ends differently.
func TestLazyHostActivation(t *testing.T) {
	src := `function noop() { return 1 }
function run(n) {
	let s = 0;
	probe();
	for (let i = 0; i < n; i++) {
		s += plain(i);
		s += awake(Math.max);
		s += flushed(noop);
		s += nested(noop);
		try { thrown(noop) } catch (e) { s += 1 }
		s += recovers(boom);
		s += recovers(noop);
		probe();
	}
	return s
}`
	type sample struct {
		mark, used   uintptr
		saves, depth int
	}
	for _, native := range []bool{false, true} {
		v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
		if err := v.LoadProgram(compileProgram(t, src)); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		obj := func() value.Value {
			o, err := v.NewObject()
			if err != nil {
				t.Fatal(err)
			}
			return o
		}
		define := func(name string, fn HostFunc, data value.Value) {
			proto, err := v.DefineHostFunc(fn)
			if err != nil {
				t.Fatal(err)
			}
			if data.Kind != value.KindUndefined {
				if proto, err = v.NewHostInstance(proto, data); err != nil {
					t.Fatal(err)
				}
			}
			if err := v.DefineGlobal(name, proto); err != nil {
				t.Fatal(err)
			}
		}
		dataPlain, dataOuter, dataInner := obj(), obj(), obj()
		var wrong []string
		wantData := func(what string, want value.Value) {
			if got := v.HostData(); got != want {
				wrong = append(wrong, what)
			}
		}
		var samples []sample
		define("plain", func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			wantData("plain", dataPlain)
			return args[0], nil
		}, dataPlain)
		define("awake", func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			wantData("awake before", dataOuter)
			if _, err := vm.Call(args[0], value.Undefined, []value.Value{value.Number(1), value.Number(2)}); err != nil {
				return value.Undefined, err
			}
			wantData("awake after", dataOuter)
			return value.Number(1), nil
		}, dataOuter)
		define("flushed", func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			wantData("flushed before", dataOuter)
			r, err := vm.Call(args[0], value.Undefined, nil)
			wantData("flushed after", dataOuter)
			return r, err
		}, dataOuter)
		inner, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			wantData("inner", dataInner)
			return vm.Call(args[0], value.Undefined, nil)
		})
		if err != nil {
			t.Fatal(err)
		}
		if inner, err = v.NewHostInstance(inner, dataInner); err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal("innerFn", inner); err != nil {
			t.Fatal(err)
		}
		define("nested", func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			wantData("nested before", dataOuter)
			r, err := vm.Call(inner, value.Undefined, args)
			wantData("nested after", dataOuter)
			return r, err
		}, dataOuter)
		define("thrown", func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			if _, err := vm.Call(args[0], value.Undefined, nil); err != nil {
				return value.Undefined, err
			}
			s, err := vm.AllocString("x")
			if err != nil {
				return value.Undefined, err
			}
			return value.Undefined, &ThrownError{Value: s}
		}, value.Undefined)
		define("boom", func(*VM, value.Value, []value.Value) (value.Value, error) { panic("boom") }, value.Undefined)
		define("recovers", func(vm *VM, _ value.Value, args []value.Value) (res value.Value, err error) {
			defer func() {
				if recover() != nil {
					res, err = value.Number(1), nil
				}
			}()
			if _, err := vm.Call(args[0], value.Undefined, nil); err != nil {
				return value.Undefined, err
			}
			return value.Number(1), nil
		}, value.Undefined)
		define("probe", func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
			samples = append(samples, sample{vm.hostFrameMark, vm.mem.StackUsed(), len(vm.hostSaves), vm.hostCallDepth})
			return value.Undefined, nil
		}, value.Undefined)
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
		run, err := v.getMember(v.GlobalThis().Ref(), "run")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := v.Call(value.Value(run), value.Undefined, []value.Value{value.Number(20)}); err != nil {
			t.Fatalf("native %v: %v", native, err)
		}
		if len(wrong) > 0 {
			t.Errorf("native %v: HostData was another function's at %v", native, wrong[:min(len(wrong), 8)])
		}
		if len(samples) != 21 {
			t.Fatalf("native %v: probe ran %d times, want 21", native, len(samples))
		}
		for i, s := range samples {
			if want := (sample{samples[0].mark, samples[0].used, 0, 1}); s != want {
				t.Errorf("native %v: probe %d found frame mark %d, stack %d, %d host saves, host depth %d; want %d, %d, 0, 1", native, i, s.mark, s.used, s.saves, s.depth, want.mark, want.used)
				break
			}
		}
		if v.hostFrameMark != 0 || v.hostCallDepth != 0 || len(v.hostSaves) != 0 || v.pendHost.set {
			t.Errorf("native %v: after the run: frame mark %d, host depth %d, %d host saves, pending %v", native, v.hostFrameMark, v.hostCallDepth, len(v.hostSaves), v.pendHost.set)
		}
	}
}

// A host function machine code calls in place calls back into JS that makes the first second realm and
// throws out of one of its functions: the call bracketed no realm (there was one when it began), and
// the throw unwinds past the return that would have popped the switch. The dispatch the call made
// drops the switch at its end, before the host call returns (goCallFlushed's release finds nothing
// left), so what runs after the call builds its literals from its own realm's intrinsics.
func TestLazyHostCallRestoresRealm(t *testing.T) {
	src := `function enter() { thrower()() }
function run(n) {
	const AP = Array.prototype, OP = Object.prototype;
	let same = 0;
	for (let i = 0; i < n; i++) {
		swallow(enter);
		if (Object.getPrototypeOf([]) === AP && Object.getPrototypeOf({}) === OP) same++;
	}
	return same
}`
	for _, native := range []bool{false, true} {
		v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
		if err := v.LoadProgram(compileProgram(t, src)); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		define := func(name string, fn HostFunc) {
			f, err := v.DefineHostFunc(fn)
			if err != nil {
				t.Fatal(err)
			}
			if err := v.DefineGlobal(name, f); err != nil {
				t.Fatal(err)
			}
		}
		define("thrower", func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
			g, err := vm.CreateRealm()
			if err != nil {
				return value.Undefined, err
			}
			return vm.EvalInRealm(g.Ref(), "(function () { throw new Error('from the other realm') })")
		})
		define("swallow", func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			if _, err := vm.Call(args[0], value.Undefined, nil); err == nil {
				return value.Undefined, &ThrownError{Value: value.Number(0)}
			}
			return value.Number(1), nil
		})
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
		global := v.globalObj
		run, err := v.getMember(v.GlobalThis().Ref(), "run")
		if err != nil {
			t.Fatal(err)
		}
		got, err := v.Call(value.Value(run), value.Undefined, []value.Value{value.Number(3)})
		if err != nil {
			t.Fatalf("native %v: %v", native, err)
		}
		if !got.IsNumber() || got.Number() != 3 {
			t.Errorf("native %v: literals came from the caller's realm after %v of 3 calls", native, got)
		}
		if v.globalObj != global || len(v.realmSaves) != 0 {
			t.Errorf("native %v: after the run the global is %d (was %d), %d realm saves left", native, v.globalObj, global, len(v.realmSaves))
		}
	}
}
