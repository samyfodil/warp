//go:build amd64 || arm64

package runtime

// Tests for the LOWERED tier's proto-slot IC on the per-site cell: a warm native VM re-reads `o.m`
// through one lowered site while Go mutates the object graph between Runs, the staleness/shadowing
// hazards the live guards must catch. The receiver and prototype are built from Go (so the entry
// stays lowerable), and every Run asserts it executed native.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func TestRunNativeProtoIC(t *testing.T) {
	// The program reads o.m twice through typeof + the value (both direct-block IC sites for the
	// same name); -1 marks "not a number" (absent or accessor-undefined).
	p := compileProgram(t, `typeof o.m === "number" ? (o.m - 0) : -1`)
	v := New(mem.New(1<<24, 1<<18), WithNative())
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	keyRef, err := v.internPropKey("m")
	if err != nil {
		t.Fatalf("intern: %v", err)
	}
	proto, err := v.newObject()
	if err != nil {
		t.Fatalf("newObject: %v", err)
	}
	if err := v.setProp(proto.Ref(), keyRef, value.Number(7)); err != nil {
		t.Fatalf("setProp proto.m: %v", err)
	}
	obj, err := v.newObject()
	if err != nil {
		t.Fatalf("newObject: %v", err)
	}
	v.writeU32(obj.Ref(), value.ObjProtoOff, proto.Ref())
	if err := v.DefineGlobal("o", obj); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	mustRun := func(step string, want float64) {
		t.Helper()
		got, err := v.Run()
		if err != nil {
			t.Fatalf("%s: run: %v", step, err)
		}
		if !v.lastRanNative {
			t.Fatalf("%s: entry fell back to bytecode — the lowered probe is not being tested", step)
		}
		if !got.IsNumber() || got.Number() != want {
			t.Fatalf("%s: got %v, want %v", step, got, want)
		}
	}

	mustRun("cold (service resolves + recaches)", 7)
	mustRun("warm proto hit", 7)

	// In-place proto value write: the cached slot's storage carries the new value.
	if err := v.setProp(proto.Ref(), keyRef, value.Number(8)); err != nil {
		t.Fatalf("setProp: %v", err)
	}
	mustRun("proto redefine in place", 8)

	// Own DATA shadow: the own scan wins before the proto probe fires.
	if err := v.setProp(obj.Ref(), keyRef, value.Number(9)); err != nil {
		t.Fatalf("setProp own: %v", err)
	}
	mustRun("own data shadows", 9)
	if !v.deleteProp(obj.Ref(), keyRef) {
		t.Fatalf("deleteProp own: failed")
	}
	mustRun("own shadow removed", 8)

	// THE adversarial case: an own ACCESSOR named m (getter-less → undefined) while the proto
	// words are warm — the probe must be suppressed (scan reports found-not-data), the getter
	// path must run. An unsuppressed probe would wrongly return the cached proto's 8.
	if err := v.defineAccessor(obj.Ref(), keyRef, value.Undefined, value.Undefined, value.PropConfigurable); err != nil {
		t.Fatalf("defineAccessor own: %v", err)
	}
	mustRun("own accessor suppresses proto probe", -1)
	if !v.deleteProp(obj.Ref(), keyRef) {
		t.Fatalf("deleteProp own accessor: failed")
	}
	mustRun("own accessor removed", 8)

	// Proto entry converted to an accessor at the same slot: the live flags recheck rejects it.
	if err := v.defineAccessor(proto.Ref(), keyRef, value.Undefined, value.Undefined, value.PropConfigurable); err != nil {
		t.Fatalf("defineAccessor proto: %v", err)
	}
	mustRun("proto accessor rejected by flags recheck", -1)

	// Back to data (an accessor→data redefine stores INLINE, not boxed — emitLoadEntryValue and
	// the recache handle both storage forms).
	if err := v.defineOwnProp(proto.Ref(), keyRef, value.Number(5), value.PropWritable|value.PropConfigurable); err != nil {
		t.Fatalf("defineOwnProp proto: %v", err)
	}
	mustRun("proto back to data (inline storage)", 5)

	// Proto SWAP: the identity token mismatches, the service resolves + recaches on the new proto.
	proto2, err := v.newObject()
	if err != nil {
		t.Fatalf("newObject: %v", err)
	}
	if err := v.setProp(proto2.Ref(), keyRef, value.Number(3)); err != nil {
		t.Fatalf("setProp proto2: %v", err)
	}
	v.writeU32(obj.Ref(), value.ObjProtoOff, proto2.Ref())
	mustRun("proto swap", 3)
	mustRun("proto swap warm", 3)

	// delete the proto's m (small-object shift renumbers/zeroes): clean miss, chain continues.
	if !v.deleteProp(proto2.Ref(), keyRef) {
		t.Fatalf("deleteProp proto2: failed")
	}
	mustRun("proto method deleted", -1)

	// Receiver grows past DirectProps (extension chain): the count gate keeps the probe off, and
	// the own property in the extension chain must win over anything cached.
	v.writeU32(obj.Ref(), value.ObjProtoOff, proto.Ref()) // proto.m = 5 (data)
	mustRun("back on proto1", 5)
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} { // fill the direct block
		kr, _ := v.internPropKey(n)
		if err := v.setProp(obj.Ref(), kr, value.Number(1)); err != nil {
			t.Fatalf("fill %s: %v", n, err)
		}
	}
	if err := v.setProp(obj.Ref(), keyRef, value.Number(2)); err != nil { // 9th: extension chain
		t.Fatalf("setProp ext m: %v", err)
	}
	mustRun("extension-chain own wins (count gate)", 2)
}
