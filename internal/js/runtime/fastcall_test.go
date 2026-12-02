//go:build arm64 || amd64

package runtime

import (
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

// hostHookEntry names the trampoline whose host hook (runHostHook) the running host call came
// through, "" for none (the native driver's loop made it).
func hostHookEntry() string {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	hooked := false
	for {
		f, more := frames.Next()
		fn := strings.Split(f.Function[strings.LastIndexByte(f.Function, '/')+1:], ".")[1]
		if fn == "runHostHook" {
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
			entry = hostHookEntry()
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
		// in the entry it came in by.
		for _, armed = range []bool{false, true} {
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
				via = entry + "'s host hook"
			}
			t.Errorf("the host call past the arena's move came through %s, want callIn's host hook", via)
		}
	}
}
