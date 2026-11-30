//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestNativeOverflowCatchKeepsCallersParked: a native call whose callee frame does not fit throws a
// RangeError from the frame push, and a try in the calling frame catches it in its baseline code. The
// native frames below it in the segment, its direct callers, are found by the collector only through
// the exit registry: an entry naming the catching frame, whose call record leads to them. Without one
// they are walked as bytecode frames, slot by slot, temporaries and stale values alike (the Next.js
// server's "index out of range" in Mark). The probe runs inside the catch and asks the registry scan
// whether the catching frame's native caller is attributed.
func TestNativeOverflowCatchKeepsCallersParked(t *testing.T) {
	const src = `function rec(n) { try { return rec(n + 1) } catch (e) { return probe(n) } } rec(0)`
	p := compileProgram(t, src)
	v := New(mem.New(1<<24, 1<<18), WithNative())
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	rec := -1
	for i, fn := range p.Funcs {
		if fn.Name == "rec" {
			rec = i
		}
	}
	probes := 0
	probe, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		probes++
		// Baseline code takes the catch itself and calls the probe from its own frame.
		cur := vm.mem.ReadUint64(mem.HdrCurrent)
		if int(uint32(cur>>32)) != rec {
			t.Errorf("the catch did not run in rec's baseline code")
			return value.Undefined, nil
		}
		h := mem.Ref(uint32(cur))
		caller, callerFunc, _, _ := vm.readNativeCallRecord(h, vm.nativeFn(rec).NumRegs)
		if callerFunc != rec {
			t.Errorf("the catching frame's caller is function %d, want rec's native frame (%d)", callerFunc, rec)
			return value.Undefined, nil
		}
		vm.flushHost() // as the collector does before it scans
		if ls, ok := vm.nat.ScanParked(); ok {
			if _, found := ls.Frames[uint32(caller)]; !found {
				t.Errorf("the native caller (frame %d) of the catching frame is walked as a bytecode frame", caller)
			}
		}
		return args[0], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	mustDefine(t, v, "probe", probe)
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsNumber() || got.Number() < 10 {
		t.Fatalf("rec(0) = %v, want the depth the stack held", got)
	}
	if probes != 1 {
		t.Fatalf("probe ran %d times, want once", probes)
	}
	if !v.baselineFn(rec) {
		t.Fatalf("rec has no baseline code")
	}
}
