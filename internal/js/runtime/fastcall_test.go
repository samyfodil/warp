//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// stackFrames recurses through n frames of 1 KiB each.
func stackFrames(n int) int {
	var pad [1024]byte
	pad[n%len(pad)] = byte(n)
	if n == 0 {
		return int(pad[0])
	}
	return stackFrames(n-1) + int(pad[n%len(pad)])
}

// hostHookEntry names the trampoline whose code made the running host call, in place (handGoCall)
// or through its host hook (runHostHook), "" for none (the native driver's loop made it).
func hostHookEntry() string {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	hooked := false
	for {
		f, more := frames.Next()
		fn := strings.Split(f.Function[strings.LastIndexByte(f.Function, '/')+1:], ".")[1]
		if fn == "runHostHook" || fn == "handGoCall" {
			hooked = true
		} else if hooked {
			return fn
		}
		if !more {
			return ""
		}
	}
}

// A fast variant's call back into the VM sees the call's site as a host call's does: a stack taken
// there names the caller where it made the call (the site handGoCall reads from the exit's code,
// jitcore.HandoffCode).
func TestFastHostCallStack(t *testing.T) {
	src := `function inner() { return new Error("x").stack }
function outer() {
	let s = "";
	for (let i = 0; i < 3; i++) s = probe(inner);
	return s
}`
	var stacks [2]string
	for i, native := range []bool{false, true} {
		v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
		if err := v.LoadProgram(compileProgram(t, src)); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		fast := 0
		probe, err := v.DefineFastHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			return vm.Call(args[0], value.Undefined, nil)
		}, func(_ value.Value, args []value.Value) (value.Value, bool) {
			fast++
			s, err := v.Call(args[0], value.Undefined, nil)
			if err != nil {
				t.Error(err)
				return value.Value{}, false
			}
			return s, true
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal("probe", probe); err != nil {
			t.Fatal(err)
		}
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
		outer, err := v.getMember(v.GlobalThis().Ref(), "outer")
		if err != nil {
			t.Fatal(err)
		}
		got, err := v.Call(value.Value(outer), value.Undefined, nil)
		if err != nil {
			t.Fatalf("native %v: %v", native, err)
		}
		stacks[i] = v.ToString(got)
		if native && fast == 0 {
			t.Error("machine code made no call in place")
		}
	}
	if stacks[0] != stacks[1] || !strings.Contains(stacks[0], "at outer (test.js:4:") {
		t.Errorf("bytecode tier:\n%s\nmachine code:\n%s", stacks[0], stacks[1])
	}
}

// A fast variant machine code calls in place (jitcore's handGoCall) runs on the goroutine's stack
// under the call kernel's frame, and may move the stack and the arena (one with no reservation moves
// when it grows): the run past it gives what the bytecode tier gives, the later calls still answered
// in place and a plain host call still made through the host hook of the entry the run came in by
// (callIn), not past a return to the driver.
func TestFastHostCallMovesStackAndArena(t *testing.T) {
	src := `const keep = [];
		function churn() { const a = []; for (let i = 0; i < 2000; i++) a.push({ i, s: "x" + i }); keep.push(a); return a.length }
		function run(n) {
			let s = 0;
			for (let i = 0; i < n; i++) s = add(s, i);
			s = add(s, move(churn));
			s = add(s, plain(s));
			for (let i = 0; i < n; i++) s = add(s, i);
			return s
		}`
	for _, native := range []bool{false, true} {
		v := New(mem.NewUnreserved(1<<28, 1<<18), boolOpt(native)...)
		if err := v.LoadProgram(compileProgram(t, src)); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		var fastAdds, slowAdds, fastMoves, plains int
		var armed, arenaMoved, stackMoved bool
		var entry string
		var yields, yieldsBefore int
		ZZYieldExitHook = func() { yields++ }
		defer func() { ZZYieldExitHook = nil }()
		add, err := v.DefineFastHostFunc(func(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
			slowAdds++
			return value.Number(args[0].Number() + args[1].Number()), nil
		}, func(_ value.Value, args []value.Value) (value.Value, bool) {
			if len(args) != 2 || !args[0].IsNumber() || !args[1].IsNumber() {
				return value.Value{}, false
			}
			fastAdds++
			return value.Number(args[0].Number() + args[1].Number()), true
		})
		if err != nil {
			t.Fatal(err)
		}
		move, err := v.DefineFastHostFunc(func(*VM, value.Value, []value.Value) (value.Value, error) {
			return value.Number(1), nil
		}, func(_ value.Value, args []value.Value) (value.Value, bool) {
			fastMoves++
			if !armed {
				return value.Number(1), true
			}
			churn := args[0] // args lie in the arena, which the calls below move
			base := unsafe.SliceData(v.mem.Bytes())
			for i := 0; i < 400 && unsafe.SliceData(v.mem.Bytes()) == base; i++ {
				if _, err := v.Call(churn, value.Undefined, nil); err != nil {
					t.Error(err)
					return value.Value{}, false
				}
			}
			arenaMoved = unsafe.SliceData(v.mem.Bytes()) != base
			var probe byte
			at := uintptr(unsafe.Pointer(&probe))
			for n := 1024; n <= 1<<16 && uintptr(unsafe.Pointer(&probe)) == at; n *= 2 {
				stackFrames(n)
			}
			stackMoved = uintptr(unsafe.Pointer(&probe)) != at
			return value.Number(1), true
		})
		if err != nil {
			t.Fatal(err)
		}
		plain, err := v.DefineHostFunc(func(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
			plains++
			entry, yieldsBefore = hostHookEntry(), yields
			return value.Number(10), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for name, f := range map[string]value.Value{"add": add, "move": move, "plain": plain} {
			if err := v.DefineGlobal(name, f); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
		run, err := v.getMember(v.GlobalThis().Ref(), "run")
		if err != nil {
			t.Fatal(err)
		}
		// The first run fills the code's caches, taking the exits that does; the second, armed, runs
		// in the entry it came in by, unless a back edge finds Go asking the goroutine to stop: that
		// loop yield gives Go its safe point and the driver resumes the run (docs/55).
		for _, armed = range []bool{false, true} {
			yields = 0
			got, err := v.Call(value.Value(run), value.Undefined, []value.Value{value.Number(100)})
			if err != nil {
				t.Fatalf("native %v: %v", native, err)
			}
			wantNumber(t, src, got, 9911)
		}
		if plains != 2 {
			t.Errorf("native %v: plain called %d times", native, plains)
		}
		if !native {
			if fastAdds != 0 || fastMoves != 0 || slowAdds != 404 {
				t.Errorf("bytecode tier: %d fast adds, %d fast moves, %d slow adds", fastAdds, fastMoves, slowAdds)
			}
			continue
		}
		if fastAdds != 404 || fastMoves != 2 || slowAdds != 0 {
			t.Errorf("machine code: %d fast adds, %d fast moves, %d slow adds", fastAdds, fastMoves, slowAdds)
		}
		if !arenaMoved || !stackMoved {
			t.Fatalf("the fast call moved the arena %v, the stack %v: the test exercises neither move", arenaMoved, stackMoved)
		}
		if entry != "callIn" {
			via := "the driver's loop"
			if entry != "" {
				via = entry + "'s code"
			}
			if yieldsBefore > 0 {
				t.Logf("the host call past the arena's move came through %s after %d loop yields: the driver resumed the run", via, yieldsBefore)
			} else {
				t.Errorf("the host call past the arena's move came through %s, want callIn's code", via)
			}
		}
	}
}

// onGoStack reports whether a function named name is on the goroutine's stack.
func onGoStack(name string) bool {
	pcs := make([]uintptr, 128)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	for {
		f, more := frames.Next()
		if strings.HasSuffix(f.Function, "."+name) {
			return true
		}
		if !more {
			return false
		}
	}
}

// A panic out of a fast variant, past a call it made back into the VM that made fast calls of its
// own, is caught at the native entry the call was made under: the call throws what SetFastPanic makes
// of the panic, a handler of the caller catches it, and the host call bookkeeping the call back made
// (makeHost) is undone, as the variant's return would have undone it. Under an entry that catches none
// (a job drain's, or one from Go whose callee was not seen to make such calls) the call catches its own
// and its exit throws it: the same throw, and a reaction rejects with it.
func TestFastHostCallPanic(t *testing.T) {
	src := `function inner() { let s = 0; for (let i = 0; i < 50; i++) s = add(s, 1); return s }
function run() {
	const before = probe();
	let caught = "";
	for (let i = 0; i < 3; i++) { try { add(-1, inner) } catch (e) { caught += e } }
	return [before === probe(), caught, add(2, 3)].join("|")
}
var drained = "";
function viaJobs() {
	let p = Promise.resolve(0);
	for (let i = 0; i < 3; i++) p = p.then(() => add(-1, inner)).catch(e => { drained += e });
	return p
}`
	var got [2]string
	for i, native := range []bool{false, true} {
		v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
		if err := v.LoadProgram(compileProgram(t, src)); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		var panics, underDrain, ownCatch, entryCatch int
		v.SetFastPanic(func(p any) error {
			panics++
			s, err := v.AllocString(p.(string))
			if err != nil {
				return err
			}
			return &ThrownError{Value: s}
		})
		callBack := func(args []value.Value) (value.Value, error) {
			n, err := v.Call(args[1], value.Undefined, nil)
			if err != nil {
				return value.Value{}, err
			}
			return n, nil
		}
		add, err := v.DefineFastHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			if args[0].Number() != -1 {
				return value.Number(args[0].Number() + args[1].Number()), nil
			}
			n, err := callBack(args)
			if err != nil {
				return value.Value{}, err
			}
			s, err := vm.AllocString("no " + vm.ToString(n))
			if err != nil {
				return value.Value{}, err
			}
			return value.Value{}, &ThrownError{Value: s}
		}, func(_ value.Value, args []value.Value) (value.Value, bool) {
			if args[0].Number() != -1 {
				return value.Number(args[0].Number() + args[1].Number()), true
			}
			switch {
			case onGoStack("DrainJobs"):
				underDrain++
			case onGoStack("fastGuarded"):
				ownCatch++
			case onGoStack("callIn") && onGoStack("enterCaught") && !onGoStack("driveNativeExits"):
				entryCatch++
			}
			n, err := callBack(args)
			if err != nil {
				t.Error(err)
				return value.Value{}, false
			}
			panic("no " + v.ToString(n))
		})
		if err != nil {
			t.Fatal(err)
		}
		probe, err := v.DefineHostFunc(func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
			return vm.AllocString(fmt.Sprint(len(vm.hostSaves), len(vm.stackSegs), len(vm.deoptFrames), vm.exitDepth(), vm.hostCallDepth))
		})
		if err != nil {
			t.Fatal(err)
		}
		for name, f := range map[string]value.Value{"add": add, "probe": probe} {
			if err := v.DefineGlobal(name, f); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
		run, err := v.getMember(v.GlobalThis().Ref(), "run")
		if err != nil {
			t.Fatal(err)
		}
		// An entry from Go catches none until its calls arm the function's later ones; each gives the same.
		var res value.Value
		for k := range 3 {
			r, err := v.Call(value.Value(run), value.Undefined, nil)
			if err != nil {
				t.Fatalf("native %v: %v", native, err)
			}
			if k > 0 && v.ToString(r) != v.ToString(res) {
				t.Errorf("native %v: entry %d gave %s, the first %s", native, k, v.ToString(r), v.ToString(res))
			}
			res = r
		}
		if target, nf := v.callInFn(value.Value(run)); native && (nf == nil || int(target) >= len(v.fastArm) || !v.fastArm[target]) {
			t.Errorf("run's entries from Go not armed")
		}
		viaJobs, err := v.getMember(v.GlobalThis().Ref(), "viaJobs")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := v.Call(value.Value(viaJobs), value.Undefined, nil); err != nil {
			t.Fatalf("native %v: %v", native, err)
		}
		if err := v.RunJobs(); err != nil {
			t.Fatalf("native %v: %v", native, err)
		}
		drained, err := v.getMember(v.GlobalThis().Ref(), "drained")
		if err != nil {
			t.Fatal(err)
		}
		got[i] = v.ToString(res) + "|" + v.ToString(value.Value(drained))
		if native && (panics != 12 || underDrain == 0 || ownCatch == 0 || entryCatch == 0) {
			t.Errorf("%d panics thrown: %d under a job drain, %d each call's own catch, %d an entry's from Go", panics, underDrain, ownCatch, entryCatch)
		}
	}
	if want := "true|no 50no 50no 50|5|no 50no 50no 50"; got[0] != want || got[1] != want {
		t.Errorf("bytecode tier: %s\nmachine code: %s\nwant %s", got[0], got[1], want)
	}
}
