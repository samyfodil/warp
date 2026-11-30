package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// TestHostPanicLeavesNoBookkeeping: a host builtin panics out of a baseline host call and a host
// function above it recovers, as the js wrappers do. The enclosing call's step must drop what the
// inner one pushed (deopt frames, stack segments, host-call depth): a leaked deopt frame caps a reused
// frame's GC walk, and a leaked depth stops collection for good.
func TestHostPanicLeavesNoBookkeeping(t *testing.T) {
	ast, err := parser.Parse("t.js", `globalThis.inner = function () { boom(1); }; globalThis.run = function (n) { var r = 0; for (var i = 0; i < n; i++) { outer(inner); r++; } return r; };`)
	if err != nil {
		t.Fatal(err)
	}
	p, err := compiler.Compile(ast)
	if err != nil {
		t.Fatal(err)
	}
	v := New(mem.New(1<<26, 1<<18), WithNative())
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	arm := false
	boom, err := v.DefineHostFunc(func(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
		if arm {
			panic("boom")
		}
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("boom", boom); err != nil {
		t.Fatal(err)
	}
	outer, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (res value.Value, err error) {
		cb := args[0]
		defer func() {
			if p := recover(); p != nil {
				res, err = value.Undefined, nil
			}
		}()
		return vm.Call(cb, value.Undefined, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("outer", outer); err != nil {
		t.Fatal(err)
	}
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(10)}); err != nil {
			t.Fatal(err)
		}
	}
	d0, s0, h0, sp0 := len(v.deoptFrames), len(v.stackSegs), v.hostCallDepth, v.mem.ReadUint64(mem.HdrStackSP)
	af0 := v.activeFrame
	for range 3 {
		arm = true
		v.Call(run, value.Undefined, []value.Value{value.Number(10)})
		arm = false
	}
	if d, s, h, sp := len(v.deoptFrames)-d0, len(v.stackSegs)-s0, v.hostCallDepth-h0, v.mem.ReadUint64(mem.HdrStackSP); d != 0 || s != 0 || h != 0 || sp != sp0 || v.activeFrame != af0 {
		t.Fatalf("after 3 recovered panics: deoptFrames %+d, stackSegs %+d, hostCallDepth %+d, HdrStackSP %d -> %d, activeFrame %d -> %d",
			d, s, h, sp0, sp, af0, v.activeFrame)
	}
	if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(10)}); err != nil {
		t.Fatal(err)
	}
}
