package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// ctxFunc is one function of a hand-assembled context artifact: its registers and instructions.
type ctxFunc struct {
	regs        uint16
	usesContext bool
	code        [][4]uint16
}

// ctxArtifact assembles fns (fns[0] is <main>) over the given global names, constant i naming
// strs[i].
func ctxArtifact(strs []string, fns ...ctxFunc) *bytecode.Artifact {
	var e bytecode.Emitter
	art := &bytecode.Artifact{Strings: strs}
	for i := range strs {
		art.Constants = append(art.Constants, value.StringConst(uint32(i)))
	}
	for i, f := range fns {
		entry := len(e.Code())
		for _, in := range f.code {
			e.Emit(bytecode.Op(in[0]), in[1], in[2], in[3])
		}
		name := "<main>"
		if i > 0 {
			name = "f"
		}
		art.Funcs = append(art.Funcs, bytecode.FuncProto{Name: name, NumRegs: f.regs, Entry: uint32(entry),
			Length: uint32(len(e.Code()) - entry), Strict: true, NoPrototype: i > 0, UsesContext: f.usesContext})
	}
	art.Code = e.Code()
	return art
}

func ctxIns(o bytecode.Op, a, b, c uint16) [4]uint16 { return [4]uint16{uint16(o), a, b, c} }

// ctxTiers runs fn under the bytecode tier and the baseline tier, whose templates read contexts
// inline and hand the rest to the bytecode tier.
var ctxTiers = []struct {
	name string
	opts []Option
}{{"bytecode", nil}, {"native", []Option{WithNative()}}}

// ctxHandoffs counts the context ops baseline code hands to the bytecode tier until the returned
// check runs, which wants deadZone of them, each a GETCTX of the hole.
func ctxHandoffs(t *testing.T, deadZone int) func() {
	t.Helper()
	n := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { n[op]++ }
	return func() {
		ZZBaselineStepHook = nil
		if n[bytecode.OpGetCtx] != deadZone || n[bytecode.OpCtxParent]+n[bytecode.OpLoadClosureCtx]+
			n[bytecode.OpSetCtx]+n[bytecode.OpNewCtx]+n[bytecode.OpCopyCtx]+n[bytecode.OpMakeClosure] != 0 {
			t.Errorf("handoffs: GETCTX %d (want %d), CTXPARENT %d, LOADCLOSURECTX %d, SETCTX %d, NEWCTX %d, "+
				"COPYCTX %d, MAKECLOSURE %d (want 0)", n[bytecode.OpGetCtx], deadZone, n[bytecode.OpCtxParent],
				n[bytecode.OpLoadClosureCtx], n[bytecode.OpSetCtx], n[bytecode.OpNewCtx], n[bytecode.OpCopyCtx],
				n[bytecode.OpMakeClosure])
		}
	}
}

func ctxRun(t *testing.T, art *bytecode.Artifact, opts []Option) (*VM, value.Value) {
	t.Helper()
	vm := New(mem.New(1<<22, 1<<16), opts...)
	if err := vm.LoadByteCode(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatalf("builtins: %v", err)
	}
	res, err := vm.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return vm, res
}

func ctxGlobal(t *testing.T, vm *VM, name string) value.Value {
	t.Helper()
	v, err := vm.readGlobalResolved(name)
	if err != nil {
		t.Fatalf("global %s: %v", name, err)
	}
	return v
}

// ctxCall calls fn; a throw comes back as an error naming the thrown error's name and message.
func ctxCall(t *testing.T, vm *VM, fn value.Value) (value.Value, error) {
	t.Helper()
	v, err := vm.Call(fn, value.Undefined, nil)
	var thrown *ThrownError
	if errors.As(err, &thrown) && thrown.Value.IsObjectLike() {
		name, _ := vm.getMember(thrown.Value.Ref(), "name")
		msg, _ := vm.getMember(thrown.Value.Ref(), "message")
		return v, fmt.Errorf("%s: %s", vm.ToString(name), vm.ToString(msg))
	}
	return v, err
}

// TestContextClosures: closures share one context chain; a slot holding the hole throws until a
// closure initializes it, and a write through one closure is seen by another one hop below. The
// chain lives only through the closures, so a collection with sweep poisoning on must keep it.
func TestContextClosures(t *testing.T) {
	art := ctxArtifact([]string{"f", "g", "h"},
		ctxFunc{regs: 6, code: [][4]uint16{
			ctxIns(bytecode.OpLoadUndef, 0, 0, 0),
			ctxIns(bytecode.OpNewCtx, 1, 0, 2), // outer: [7, hole]
			ctxIns(bytecode.OpLoadSmallInt, 2, 7, 0),
			ctxIns(bytecode.OpSetCtx, 1, 2, 0),
			ctxIns(bytecode.OpLoadTDZ, 3, 0, 0),
			ctxIns(bytecode.OpSetCtx, 1, 3, 1),
			ctxIns(bytecode.OpNewCtx, 4, 1, 1), // inner: [5], parent outer
			ctxIns(bytecode.OpLoadSmallInt, 2, 5, 0),
			ctxIns(bytecode.OpSetCtx, 4, 2, 0),
			ctxIns(bytecode.OpMakeClosure, 5, 1, 5), // f over inner
			ctxIns(bytecode.OpSetGlobal, 0, 5, 0),
			ctxIns(bytecode.OpMakeClosure, 2, 2, 5), // g over inner
			ctxIns(bytecode.OpSetGlobal, 1, 2, 0),
			ctxIns(bytecode.OpMakeClosure, 3, 3, 2), // h over outer
			ctxIns(bytecode.OpSetGlobal, 2, 3, 0),
			ctxIns(bytecode.OpReturn, 5, 0, 0),
		}},
		// f: inner[0] + outer[0]
		ctxFunc{regs: 4, usesContext: true, code: [][4]uint16{
			ctxIns(bytecode.OpLoadClosureCtx, 0, 0, 0),
			ctxIns(bytecode.OpCtxParent, 1, 0, 0),
			ctxIns(bytecode.OpGetCtx, 2, 0, 0),
			ctxIns(bytecode.OpGetCtx, 3, 1, 0),
			ctxIns(bytecode.OpAdd, 2, 2, 3),
			ctxIns(bytecode.OpReturn, 2, 0, 0),
		}},
		// g: outer[1], one hop up
		ctxFunc{regs: 3, usesContext: true, code: [][4]uint16{
			ctxIns(bytecode.OpLoadClosureCtx, 0, 0, 0),
			ctxIns(bytecode.OpCtxParent, 1, 0, 0),
			ctxIns(bytecode.OpGetCtx, 2, 1, 1),
			ctxIns(bytecode.OpReturn, 2, 0, 0),
		}},
		// h: outer[1] = 11
		ctxFunc{regs: 2, usesContext: true, code: [][4]uint16{
			ctxIns(bytecode.OpLoadClosureCtx, 0, 0, 0),
			ctxIns(bytecode.OpLoadSmallInt, 1, 11, 0),
			ctxIns(bytecode.OpSetCtx, 0, 1, 1),
			ctxIns(bytecode.OpReturn, 1, 0, 0),
		}},
	)
	for _, tier := range ctxTiers {
		t.Run(tier.name, func(t *testing.T) {
			deadZone := 0
			if tier.opts != nil {
				deadZone = 1 // g() before h()
			}
			defer ctxHandoffs(t, deadZone)()
			vm, _ := ctxRun(t, art, tier.opts)
			vm.mem.SetSweepPoison(true)
			vm.collect()
			f, g, h := ctxGlobal(t, vm, "f"), ctxGlobal(t, vm, "g"), ctxGlobal(t, vm, "h")
			if v, err := ctxCall(t, vm, f); err != nil || v.Number() != 12 {
				t.Fatalf("f() = %v, %v; want 12", v, err)
			}
			if _, err := ctxCall(t, vm, g); err == nil || !strings.HasPrefix(err.Error(), "ReferenceError: ") ||
				!strings.Contains(err.Error(), "before initialization") {
				t.Fatalf("g() before h(): err = %v, want a dead-zone ReferenceError", err)
			}
			if v, err := ctxCall(t, vm, h); err != nil || v.Number() != 11 {
				t.Fatalf("h() = %v, %v; want 11", v, err)
			}
			vm.collect()
			if v, err := ctxCall(t, vm, g); err != nil || v.Number() != 11 {
				t.Fatalf("g() after h() = %v, %v; want 11", v, err)
			}
		})
	}
}

// TestContextCopy: a copy (a per-iteration binding) has its own slots and the original's parent.
func TestContextCopy(t *testing.T) {
	art := ctxArtifact([]string{"a", "b"},
		ctxFunc{regs: 6, code: [][4]uint16{
			ctxIns(bytecode.OpLoadUndef, 0, 0, 0),
			ctxIns(bytecode.OpNewCtx, 0, 0, 1), // parent: [9]
			ctxIns(bytecode.OpLoadSmallInt, 2, 9, 0),
			ctxIns(bytecode.OpSetCtx, 0, 2, 0),
			ctxIns(bytecode.OpNewCtx, 1, 0, 1), // ctx: [1]
			ctxIns(bytecode.OpLoadSmallInt, 2, 1, 0),
			ctxIns(bytecode.OpSetCtx, 1, 2, 0),
			ctxIns(bytecode.OpMakeClosure, 3, 1, 2), // a over ctx
			ctxIns(bytecode.OpCopyCtx, 4, 1, 0),
			ctxIns(bytecode.OpLoadSmallInt, 2, 2, 0),
			ctxIns(bytecode.OpSetCtx, 4, 2, 0),
			ctxIns(bytecode.OpMakeClosure, 5, 1, 5), // b over the copy
			ctxIns(bytecode.OpSetGlobal, 0, 3, 0),
			ctxIns(bytecode.OpSetGlobal, 1, 5, 0),
			ctxIns(bytecode.OpReturn, 3, 0, 0),
		}},
		// ctx[0]*100 + parent[0]
		ctxFunc{regs: 4, usesContext: true, code: [][4]uint16{
			ctxIns(bytecode.OpLoadClosureCtx, 0, 0, 0),
			ctxIns(bytecode.OpCtxParent, 1, 0, 0),
			ctxIns(bytecode.OpGetCtx, 2, 0, 0),
			ctxIns(bytecode.OpLoadSmallInt, 3, 100, 0),
			ctxIns(bytecode.OpMul, 2, 2, 3),
			ctxIns(bytecode.OpGetCtx, 3, 1, 0),
			ctxIns(bytecode.OpAdd, 2, 2, 3),
			ctxIns(bytecode.OpReturn, 2, 0, 0),
		}},
	)
	for _, tier := range ctxTiers {
		t.Run(tier.name, func(t *testing.T) {
			defer ctxHandoffs(t, 0)()
			vm, _ := ctxRun(t, art, tier.opts)
			vm.mem.SetSweepPoison(true)
			vm.collect()
			for name, want := range map[string]float64{"a": 109, "b": 209} {
				if v, err := ctxCall(t, vm, ctxGlobal(t, vm, name)); err != nil || v.Number() != want {
					t.Fatalf("%s() = %v, %v; want %v", name, v, err, want)
				}
			}
		})
	}
}

// TestContextBornInClosure: a closure allocates a context under its own and writes it (the NEWCTX
// and SETCTX kernels on the baseline tier), and a closure over the new context reads its slots, its
// undefined fill and its parent's slot after a collection with sweep poisoning on.
func TestContextBornInClosure(t *testing.T) {
	art := ctxArtifact([]string{"k", "m"},
		ctxFunc{regs: 4, code: [][4]uint16{
			ctxIns(bytecode.OpLoadUndef, 0, 0, 0),
			ctxIns(bytecode.OpNewCtx, 1, 0, 1), // [1]
			ctxIns(bytecode.OpLoadSmallInt, 2, 1, 0),
			ctxIns(bytecode.OpSetCtx, 1, 2, 0),
			ctxIns(bytecode.OpMakeClosure, 3, 1, 2), // k over it
			ctxIns(bytecode.OpSetGlobal, 0, 3, 0),
			ctxIns(bytecode.OpReturn, 3, 0, 0),
		}},
		// k: m over a new [undefined, undefined, 4] under k's context
		ctxFunc{regs: 4, usesContext: true, code: [][4]uint16{
			ctxIns(bytecode.OpLoadClosureCtx, 0, 0, 0),
			ctxIns(bytecode.OpNewCtx, 1, 0, 3),
			ctxIns(bytecode.OpLoadSmallInt, 2, 4, 0),
			ctxIns(bytecode.OpSetCtx, 1, 2, 2),
			ctxIns(bytecode.OpMakeClosure, 3, 2, 2),
			ctxIns(bytecode.OpSetGlobal, 1, 3, 0),
			ctxIns(bytecode.OpReturn, 3, 0, 0),
		}},
		// m: slot 2 * 100 + parent slot 0 * 10 + (slot 0 === undefined)
		ctxFunc{regs: 5, usesContext: true, code: [][4]uint16{
			ctxIns(bytecode.OpLoadClosureCtx, 0, 0, 0),
			ctxIns(bytecode.OpGetCtx, 1, 0, 2),
			ctxIns(bytecode.OpLoadSmallInt, 2, 100, 0),
			ctxIns(bytecode.OpMul, 1, 1, 2),
			ctxIns(bytecode.OpCtxParent, 3, 0, 0),
			ctxIns(bytecode.OpGetCtx, 4, 3, 0),
			ctxIns(bytecode.OpLoadSmallInt, 2, 10, 0),
			ctxIns(bytecode.OpMul, 4, 4, 2),
			ctxIns(bytecode.OpAdd, 1, 1, 4),
			ctxIns(bytecode.OpGetCtx, 4, 0, 0),
			ctxIns(bytecode.OpLoadUndef, 2, 0, 0),
			ctxIns(bytecode.OpStrictEq, 4, 4, 2),
			ctxIns(bytecode.OpAdd, 1, 1, 4),
			ctxIns(bytecode.OpReturn, 1, 0, 0),
		}},
	)
	for _, tier := range ctxTiers {
		t.Run(tier.name, func(t *testing.T) {
			defer ctxHandoffs(t, 0)()
			vm, _ := ctxRun(t, art, tier.opts)
			if _, err := ctxCall(t, vm, ctxGlobal(t, vm, "k")); err != nil {
				t.Fatalf("k(): %v", err)
			}
			vm.mem.SetSweepPoison(true)
			vm.collect()
			if v, err := ctxCall(t, vm, ctxGlobal(t, vm, "m")); err != nil || v.Number() != 411 {
				t.Fatalf("m() = %v, %v; want 411", v, err)
			}
		})
	}
}

// TestContextHighRegisters: contexts and a box in registers past 1024, and a closure whose
// function slot is past them, read their own cells and not the cells 1024 registers below, which
// hold other values.
func TestContextHighRegisters(t *testing.T) {
	art := ctxArtifact([]string{"f"},
		ctxFunc{regs: 1100, code: [][4]uint16{
			ctxIns(bytecode.OpLoadUndef, 0, 0, 0),
			ctxIns(bytecode.OpNewCtx, 6, 0, 1), // [9]
			ctxIns(bytecode.OpLoadSmallInt, 2, 9, 0),
			ctxIns(bytecode.OpSetCtx, 6, 2, 0),
			ctxIns(bytecode.OpNewCtx, 7, 6, 1), // [8] under [9]
			ctxIns(bytecode.OpLoadSmallInt, 2, 8, 0),
			ctxIns(bytecode.OpSetCtx, 7, 2, 0),
			ctxIns(bytecode.OpNewCtx, 1030, 0, 1), // [5]
			ctxIns(bytecode.OpLoadSmallInt, 2, 5, 0),
			ctxIns(bytecode.OpSetCtx, 1030, 2, 0),
			ctxIns(bytecode.OpNewCtx, 1031, 1030, 1), // [6] under [5]
			ctxIns(bytecode.OpLoadSmallInt, 2, 6, 0),
			ctxIns(bytecode.OpSetCtx, 1031, 2, 0),
			ctxIns(bytecode.OpLoadSmallInt, 8, 3, 0),
			ctxIns(bytecode.OpBoxLocal, 8, 0, 0),
			ctxIns(bytecode.OpLoadSmallInt, 1032, 4, 0),
			ctxIns(bytecode.OpBoxLocal, 1032, 0, 0),
			ctxIns(bytecode.OpGetCtx, 3, 1030, 0),
			ctxIns(bytecode.OpCtxParent, 4, 1031, 0),
			ctxIns(bytecode.OpGetCtx, 4, 4, 0),
			ctxIns(bytecode.OpGetBox, 5, 1032, 0),
			ctxIns(bytecode.OpLoadSmallInt, 2, 100, 0),
			ctxIns(bytecode.OpMul, 3, 3, 2),
			ctxIns(bytecode.OpLoadSmallInt, 2, 10, 0),
			ctxIns(bytecode.OpMul, 4, 4, 2),
			ctxIns(bytecode.OpAdd, 3, 3, 4),
			ctxIns(bytecode.OpAdd, 3, 3, 5),
			ctxIns(bytecode.OpMakeClosure, 2, 1, 1032), // f over [6]
			ctxIns(bytecode.OpSetGlobal, 0, 2, 0),
			ctxIns(bytecode.OpReturn, 3, 0, 0),
		}},
		// f: its function slot is register 1102; register 78 holds g over [99].
		ctxFunc{regs: 1100, usesContext: true, code: [][4]uint16{
			ctxIns(bytecode.OpLoadUndef, 80, 0, 0),
			ctxIns(bytecode.OpNewCtx, 79, 80, 1),
			ctxIns(bytecode.OpLoadSmallInt, 1, 99, 0),
			ctxIns(bytecode.OpSetCtx, 79, 1, 0),
			ctxIns(bytecode.OpMakeClosure, 78, 2, 80),
			ctxIns(bytecode.OpLoadClosureCtx, 0, 0, 0),
			ctxIns(bytecode.OpGetCtx, 1, 0, 0),
			ctxIns(bytecode.OpReturn, 1, 0, 0),
		}},
		ctxFunc{regs: 1, usesContext: true, code: [][4]uint16{
			ctxIns(bytecode.OpReturn, 0, 0, 0),
		}},
	)
	for _, tier := range ctxTiers {
		t.Run(tier.name, func(t *testing.T) {
			vm, res := ctxRun(t, art, tier.opts)
			if res.Number() != 554 {
				t.Fatalf("main = %v; want 554", res)
			}
			if v, err := ctxCall(t, vm, ctxGlobal(t, vm, "f")); err != nil || v.Number() != 6 {
				t.Fatalf("f() = %v, %v; want 6", v, err)
			}
		})
	}
}

// TestTenuredContextSlotWrites: contexts tenured with the builtins and written afterwards, one by the
// VM's store and one by SETCTX, hold young strings only the remembered set keeps: collections at every
// allocation with sweep poisoning on must keep both.
func TestTenuredContextSlotWrites(t *testing.T) {
	art := ctxArtifact([]string{"c", "x", "y"},
		ctxFunc{regs: 5, code: [][4]uint16{
			ctxIns(bytecode.OpGetGlobal, 0, 0, 0),
			ctxIns(bytecode.OpLoadConst, 1, 1, 0),
			ctxIns(bytecode.OpLoadConst, 2, 2, 0),
			ctxIns(bytecode.OpAdd, 3, 1, 2), // "xy", young
			ctxIns(bytecode.OpSetCtx, 0, 3, 0),
			ctxIns(bytecode.OpLoadUndef, 3, 0, 0),
			ctxIns(bytecode.OpAdd, 4, 2, 1), // allocations: collections under stress
			ctxIns(bytecode.OpAdd, 4, 4, 1),
			ctxIns(bytecode.OpGetCtx, 3, 0, 0),
			ctxIns(bytecode.OpReturn, 3, 0, 0),
		}})
	for _, tier := range ctxTiers {
		t.Run(tier.name, func(t *testing.T) {
			vm := New(mem.New(1<<22, 1<<16), tier.opts...)
			if err := vm.LoadByteCode(art); err != nil {
				t.Fatal(err)
			}
			var ctx [2]uint32
			for i := range ctx {
				c, err := vm.heap.AllocContext(0, 1)
				if err != nil {
					t.Fatal(err)
				}
				ctx[i] = c
				vm.PushHostLocal(value.NewContext(c))
			}
			if err := vm.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			if !vm.mem.IsTenured(mem.Ref(ctx[0])) || !vm.mem.IsTenured(mem.Ref(ctx[1])) {
				t.Fatal("the contexts were not tenured with the builtins")
			}
			s, err := vm.AllocString("young")
			if err != nil {
				t.Fatal(err)
			}
			vm.heap.WriteContextSlot(ctx[0], 0, s)
			if err := vm.DefineGlobal("c", value.NewContext(ctx[1])); err != nil {
				t.Fatal(err)
			}
			vm.mem.SetSweepPoison(true)
			vm.mem.SetGCStress(true)
			res, err := vm.Run()
			vm.mem.SetGCStress(false)
			if err != nil {
				t.Fatal(err)
			}
			vm.collect()
			if got := vm.ToString(res); got != "xy" {
				t.Errorf("SETCTX's string reads %q", got)
			}
			if got := vm.ToString(vm.heap.ReadContextSlot(ctx[0], 0)); got != "young" {
				t.Errorf("the VM store's string reads %q", got)
			}
		})
	}
}
