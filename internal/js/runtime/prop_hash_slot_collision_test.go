package runtime

import (
	"github.com/samyfodil/warp/internal/heap"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestPropHashSlotAndPropertyShareANameRef: an object may hold TWO live entries under one interned
// name ref (an internal slot (PropPrivate) and the ordinary property script creates by assigning the
// slot's name), and the property-name hash index must answer for BOTH.
//
// ownEntry steps over private entries, so both are reachable in the chain scan. In the index,
// phPut must take over a same-name bucket only when it is stale (phBucketLive: tombstoned or
// re-added elsewhere); otherwise the second install overwrites the first's bucket and
// objHashLookup, which stops at the first empty bucket, loses the overwritten one.
//
// White-box because no conforming script reaches the install order: the VM stamps its slots on
// freshly created objects.
func TestPropHashSlotAndPropertyShareANameRef(t *testing.T) {
	// liveBuckets counts the index's non-empty buckets, the discriminator for phPut's stale-slot recycling.
	liveBuckets := func(vm *VM, objRef uint32) int {
		hashRef := vm.heap.HashRef(objRef)
		if hashRef == 0 {
			return 0
		}
		n := 0
		for i := uint32(0); i < vm.readU32(hashRef, value.PHCapOff); i++ {
			if vm.readU32(hashRef, heap.PHBucketOff(i)+value.PHNameOff) != 0 {
				n++
			}
		}
		return n
	}

	// build makes an indexed object (past propHashThreshold) carrying an ordinary property and an
	// internal slot under ONE name ref, installed in the given order.
	build := func(t *testing.T, slotFirst bool) (*VM, uint32, uint32) {
		t.Helper()
		vm := New(mem.New(1<<20, 1<<16))
		ov, err := vm.newObject()
		if err != nil {
			t.Fatal(err)
		}
		obj := ov.Ref()
		for i := 0; i < 40; i++ { // past propHashThreshold: the object gains a hash index
			k, err := vm.internPropKey("k" + string(rune('a'+i%26)) + string(rune('0'+i/26)))
			if err != nil {
				t.Fatal(err)
			}
			if err := vm.setProp(obj, k, value.Number(float64(i))); err != nil {
				t.Fatal(err)
			}
		}
		if vm.heap.HashRef(obj) == 0 {
			t.Fatal("no hash index after 40 properties — the test no longer exercises objHashLookup")
		}
		key, err := vm.internPropKey("\x00Slot") // the shape of every VM slot name
		if err != nil {
			t.Fatal(err)
		}
		slot := func() {
			if err := vm.addPrivate(obj, key, value.Number(7)); err != nil {
				t.Fatal(err)
			}
		}
		pub := func() {
			if err := vm.setProp(obj, key, value.Number(42)); err != nil {
				t.Fatal(err)
			}
		}
		if slotFirst {
			slot()
			pub()
		} else {
			pub()
			slot()
		}
		return vm, obj, key
	}

	// check asserts the property and the slot are each reachable through their own lookup.
	check := func(t *testing.T, vm *VM, obj, key uint32, wantPub float64) {
		t.Helper()
		if v, ok := vm.getProp(obj, key); !ok || v != value.Number(wantPub) {
			t.Errorf("getProp = %v (found=%v), want %v — the ordinary property is unreachable", v, ok, wantPub)
		}
		if v, flags, ok := vm.getOwnProp(obj, key); !ok || v != value.Number(wantPub) || flags&value.PropPrivate != 0 {
			t.Errorf("getOwnProp = %v flags=%#x (found=%v), want %v as an ordinary property", v, flags, ok, wantPub)
		}
		if _, _, flags, ok := vm.ownEntry(obj, key); !ok || flags&value.PropPrivate != 0 {
			t.Errorf("ownEntry flags=%#x (found=%v), want the ordinary entry", flags, ok)
		}
		box, ok := vm.privateEntry(obj, key)
		if !ok {
			t.Fatal("privateEntry lost the internal slot")
		}
		if got := vm.readBox(box); got != value.Number(7) {
			t.Errorf("slot value = %v, want 7 — the ordinary property overwrote the slot", got)
		}
	}

	for _, order := range []struct {
		name      string
		slotFirst bool
	}{
		// The VM's own order: slot at construction, script assigns the name later.
		{"slot_then_property", true},
		// The reverse: a slot stamped onto an object that already carries the property.
		{"property_then_slot", false},
	} {
		t.Run(order.name, func(t *testing.T) {
			vm, obj, key := build(t, order.slotFirst)
			check(t, vm, obj, key, 42)

			// [[Delete]] removes the PROPERTY only; the slot is not a property and must survive.
			if !vm.deleteProp(obj, key) {
				t.Error("deleteProp = false, want true")
			}
			if _, ok := vm.getProp(obj, key); ok {
				t.Error("the property is still readable after delete")
			}
			if box, ok := vm.privateEntry(obj, key); !ok || vm.readBox(box) != value.Number(7) {
				t.Error("delete of the property took the internal slot with it")
			}

			// A re-add must recycle the tombstoned bucket rather than consume a new one, and both
			// lookups must resolve again.
			before := liveBuckets(vm, obj)
			for i := 0; i < 3; i++ { // few enough that no rehash intervenes (phInitCap 64, load < 3/4)
				if err := vm.setProp(obj, key, value.Number(42)); err != nil {
					t.Fatal(err)
				}
				check(t, vm, obj, key, 42)
				if !vm.deleteProp(obj, key) {
					t.Fatal("deleteProp in the recycle loop = false")
				}
			}
			if after := liveBuckets(vm, obj); after > before {
				t.Errorf("live buckets %d → %d over 3 delete/re-add cycles: phPut stopped recycling stale slots", before, after)
			}
		})
	}
}
