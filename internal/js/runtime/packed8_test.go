//go:build amd64 || arm64

package runtime

// Canaries for value.ElemFmtDouble — the 8-byte payload-only elements format (substrate half).
// These tests create one directly (packInPlace, the inverse of
// unpack8) and then drive it through every VM-tier reader, writer, transition and the collector.
//
// The load-bearing case is the GC contract: a packed cell holds NO refs, so marking must not scan it
// (f64 bits read as refs would mark arbitrary addresses), and a 16-byte cell must still be scanned or
// live elements are dropped. TestPacked8GCContract exercises both directions with values that would
// be visibly wrong either way.

import (
	"math"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// packInPlace narrows a 16-byte all-number elements cell to the packed format, bottom-up (the
// inverse of unpack8: 8-byte slot i is written from 16-byte slot i, and i*8 <= i*16 so the source is
// never clobbered before it is read). Test-only — the production producer arrives with Stage B's
// lowered arm.
func packInPlace(t *testing.T, vm *VM, elemsRef uint32) {
	t.Helper()
	length := vm.readU32(elemsRef, value.ElemLengthOff)
	bits := make([]uint64, length)
	for i := uint32(0); i < length; i++ {
		s := vm.rawSlot(elemsRef, i)
		if s.Kind != value.KindNumber {
			t.Fatalf("packInPlace: slot %d is kind %d, not a plain number", i, s.Kind)
		}
		bits[i] = s.Payload
	}
	vm.setElemFmt(elemsRef, value.ElemFmtDouble)
	for i := uint32(0); i < length; i++ {
		vm.setElem8(elemsRef, i, bits[i])
	}
}

// newPackedVM builds a VM with `a` bound to a packed array of the given numbers, and returns the
// array's object ref and its elements ref.
func newPackedVM(t *testing.T, nums []float64) (*VM, uint32, uint32) {
	t.Helper()
	v := New(mem.New(1<<26, 1<<20))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	arr, err := v.newArray(uint32(len(nums)))
	if err != nil {
		t.Fatalf("newArray: %v", err)
	}
	elems := v.arrayElements(arr.Ref())
	for i, n := range nums {
		v.setElemAt(elems, uint32(i), value.Number(n))
	}
	packInPlace(t, v, elems)
	return v, arr.Ref(), elems
}

// NOTE: these assertions were written as v.packed8(), which tested ElemFmtDoubleBit and answered
// "8-byte stride?" and "f64 payload?" at once. ElemFmtInt32 separates those, so packed8 split into
// stride8 (addressing) and payloadIsDouble (domain). Every assertion here is about the packed
// DOUBLE format specifically — that payloads are f64, and that a non-number store unpacks — so they
// map to payloadIsDouble. A future int-format test wants stride8 for its addressing assertions.
func TestPacked8Readers(t *testing.T) {
	nums := []float64{1, 2, 3.5, -4, 0, math.Inf(1), 7, 8}
	v, _, elems := newPackedVM(t, nums)
	if !v.payloadIsDouble(elems) {
		t.Fatal("cell is not packed after packInPlace")
	}
	for i, want := range nums {
		if got := v.elemAt(elems, uint32(i)); got.Kind != value.KindNumber || math.Float64frombits(got.Payload) != want {
			t.Errorf("elemAt(%d) = {kind %d, %v}, want number %v", i, got.Kind, math.Float64frombits(got.Payload), want)
		}
		if got := v.rawSlot(elems, uint32(i)); got.Kind != value.KindNumber {
			t.Errorf("rawSlot(%d) kind = %d, want KindNumber", i, got.Kind)
		}
		if got := v.elemFlags(elems, uint32(i)); got != value.DefaultDataAttrs {
			t.Errorf("elemFlags(%d) = %#x, want DefaultDataAttrs", i, got)
		}
	}
	// Out of range still reads undefined, not slack bytes.
	if got := v.elemAt(elems, uint32(len(nums))+2); got.Kind != value.KindUndefined {
		t.Errorf("elemAt past cap = kind %d, want undefined", got.Kind)
	}
}

func TestPacked8NumberWriteStaysPacked(t *testing.T) {
	v, _, elems := newPackedVM(t, []float64{1, 2, 3, 4})
	v.setElemAt(elems, 2, value.Number(99))
	if !v.payloadIsDouble(elems) {
		t.Fatal("a plain-number store unpacked the cell")
	}
	if got := v.elemAt(elems, 2); math.Float64frombits(got.Payload) != 99 {
		t.Errorf("elemAt(2) = %v, want 99", math.Float64frombits(got.Payload))
	}
}

// TestPacked8UnpackOnNonNumber is the transition: a non-number store widens the cell IN PLACE,
// preserving every element, and leaves the 16-byte invariants intact — including that [length, cap)
// reads as a true hole, which the packed format does not maintain and a later length extension would
// otherwise hand out as an element.
func TestPacked8UnpackOnNonNumber(t *testing.T) {
	nums := []float64{10, 20, 30, 40, 50, 60, 70, 80}
	v, objRef, elems := newPackedVM(t, nums)
	// Grow capacity first so there IS slack to check afterwards.
	grown, err := v.growElements(objRef, elems, 16)
	if err != nil {
		t.Fatalf("growElements: %v", err)
	}
	elems = grown
	if !v.payloadIsDouble(elems) {
		t.Fatal("growth lost the packed format")
	}
	str, err := v.AllocString("x")
	if err != nil {
		t.Fatalf("AllocString: %v", err)
	}
	v.setElemAt(elems, 3, str)
	if v.payloadIsDouble(elems) {
		t.Fatal("a non-number store left the cell packed")
	}
	if v.elemFmt(elems) != value.ElemFmtHoley {
		t.Errorf("unpack left format %d, want ElemFmtHoley", v.elemFmt(elems))
	}
	for i, want := range nums {
		if i == 3 {
			if got := v.elemAt(elems, 3); got.Kind != value.KindString {
				t.Errorf("elemAt(3) kind = %d, want KindString", got.Kind)
			}
			continue
		}
		if got := v.elemAt(elems, uint32(i)); got.Kind != value.KindNumber || math.Float64frombits(got.Payload) != want {
			t.Errorf("after unpack elemAt(%d) = {kind %d, %v}, want number %v", i, got.Kind, math.Float64frombits(got.Payload), want)
		}
	}
	// The slack must be holes, or extending length over it would expose raw f64 bits.
	capn := v.readU32(elems, value.ElemCapOff)
	for i := uint32(len(nums)); i < capn; i++ {
		if s := v.rawSlot(elems, i); !s.IsMissing() {
			t.Errorf("slack slot %d is kind %d, want a hole after unpack", i, s.Kind)
		}
	}
}

// TestPacked8LengthExtensionWidens: `a.length = n` over packed slack must widen, because those slots
// hold raw f64 bits where the spec requires undefined.
func TestPacked8LengthExtensionWidens(t *testing.T) {
	v, objRef, elems := newPackedVM(t, []float64{1, 2, 3})
	grown, err := v.growElements(objRef, elems, 8)
	if err != nil {
		t.Fatalf("growElements: %v", err)
	}
	elems = grown
	v.setElem8(elems, 5, math.Float64bits(12345)) // dirty the slack so a leak would be visible
	v.growElemLength(elems, 7, false)
	if v.payloadIsDouble(elems) {
		t.Fatal("a multi-slot length extension left the cell packed")
	}
	for i := uint32(3); i < 7; i++ {
		if got := v.elemAt(elems, i); got.Kind != value.KindUndefined {
			t.Errorf("extended slot %d = {kind %d, %v}, want undefined", i, got.Kind, math.Float64frombits(got.Payload))
		}
	}
}

// TestPacked8AppendStaysPacked: the one-slot append of a number is the exempt case — it must NOT
// widen, or `a.push(n)` would lose the format on the first push.
func TestPacked8AppendStaysPacked(t *testing.T) {
	v, objRef, elems := newPackedVM(t, []float64{1, 2, 3})
	grown, err := v.growElements(objRef, elems, 8)
	if err != nil {
		t.Fatalf("growElements: %v", err)
	}
	elems = grown
	v.setElemAt(elems, 3, value.Number(4)) // the append writes the slot...
	v.growElemLength(elems, 4, true)       // ...then bumps length
	if !v.payloadIsDouble(elems) {
		t.Fatal("a one-slot number append unpacked the cell")
	}
	if got := v.elemAt(elems, 3); math.Float64frombits(got.Payload) != 4 {
		t.Errorf("appended elemAt(3) = %v, want 4", math.Float64frombits(got.Payload))
	}
}

// TestPacked8GCContract is the load-bearing one, both directions.
//
//   - a PACKED cell must not be scanned: its payloads are f64 bits chosen here to alias plausible
//     small heap refs, so a collector that scanned them would mark (and keep, or corrupt) arbitrary
//     cells. The array must survive collection with every value intact.
//   - a 16-BYTE cell must still be scanned: the same array, unpacked and holding a real object
//     reference, must keep that object alive across a collection.
func TestPacked8GCContract(t *testing.T) {
	// Payload bits that look like refs if misread: small integers in the low heap range.
	v, objRef, elems := newPackedVM(t, []float64{64, 128, 256, 512, 1024, 2048, 4096, 8192})
	// Keep the array reachable across collection through a real root (the global object).
	aKey, err := v.internPropKey("packedArr")
	if err != nil {
		t.Fatalf("internPropKey: %v", err)
	}
	if err := v.defineOwnProp(v.globalObj, aKey, value.NewObject(objRef), value.DefaultDataAttrs); err != nil {
		t.Fatalf("defineOwnProp: %v", err)
	}
	v.collect()
	if !v.payloadIsDouble(elems) {
		t.Fatal("collection changed the format")
	}
	for i, want := range []float64{64, 128, 256, 512, 1024, 2048, 4096, 8192} {
		if got := v.elemAt(elems, uint32(i)); got.Kind != value.KindNumber || math.Float64frombits(got.Payload) != want {
			t.Fatalf("after GC elemAt(%d) = {kind %d, %v}, want %v", i, got.Kind, math.Float64frombits(got.Payload), want)
		}
	}
	// Now unpack and store a real object; the collector must trace it.
	held, err := v.newObject()
	if err != nil {
		t.Fatalf("newObject: %v", err)
	}
	key, err := v.internPropKey("mark")
	if err != nil {
		t.Fatalf("internPropKey: %v", err)
	}
	if err := v.defineOwnProp(held.Ref(), key, value.Number(4242), value.DefaultDataAttrs); err != nil {
		t.Fatalf("defineOwnProp: %v", err)
	}
	v.setElemAt(elems, 2, held) // unpacks, then stores the ref
	if v.payloadIsDouble(elems) {
		t.Fatal("storing an object left the cell packed")
	}
	v.collect()
	got := v.elemAt(elems, 2)
	if got.Kind != value.KindObject {
		t.Fatalf("after GC elemAt(2) kind = %d, want KindObject", got.Kind)
	}
	pv, _, found := v.getOwnProp(got.Ref(), key)
	if !found || pv.Kind != value.KindNumber || math.Float64frombits(pv.Payload) != 4242 {
		t.Fatalf("the referenced object did not survive collection: found=%v value=%v", found, pv)
	}
}
