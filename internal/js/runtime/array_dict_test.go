package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestArrayDictPrimitives exercises the sparse-array dictionary in isolation.
func TestArrayDictPrimitives(t *testing.T) {
	v := New(mem.New(8<<20, 1<<16))
	d, err := v.newArrayDict(1000)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.readU32(d, value.ADLengthOff); got != 1000 {
		t.Fatalf("length = %d, want 1000", got)
	}

	// Insert enough entries to force at least one rehash (adInitCap=8, grows at 3/4 load).
	want := map[uint32]float64{}
	for _, idx := range []uint32{5, 999, 42, 7, 100, 3, 250, 888, 1, 77, 500, 12} {
		val := float64(idx) * 2
		if d, err = v.dictSet(d, idx, value.Number(val), value.DefaultDataAttrs); err != nil {
			t.Fatal(err)
		}
		want[idx] = val
	}
	if used := v.readU32(d, value.ADUsedOff); int(used) != len(want) {
		t.Fatalf("used = %d, want %d", used, len(want))
	}

	// get + has each present key; absent keys report not-found.
	for idx, val := range want {
		gv, _, found := v.dictGet(d, idx)
		if !found || gv.Number() != val {
			t.Fatalf("get %d = (%v, found=%v), want %v", idx, gv, found, val)
		}
		if !v.dictHas(d, idx) {
			t.Fatalf("has %d = false", idx)
		}
	}
	if v.dictHas(d, 4242) {
		t.Fatalf("has(absent) = true")
	}

	// Update an existing key (no new entry).
	if d, err = v.dictSet(d, 42, value.Number(-1), value.DefaultDataAttrs); err != nil {
		t.Fatal(err)
	}
	if gv, _, _ := v.dictGet(d, 42); gv.Number() != -1 {
		t.Fatalf("update 42 = %v, want -1", gv)
	}
	if used := v.readU32(d, value.ADUsedOff); int(used) != len(want) {
		t.Fatalf("used after update = %d, want %d", used, len(want))
	}

	// Delete a key.
	if !v.dictDelete(d, 999) || v.dictHas(d, 999) {
		t.Fatalf("delete 999 failed")
	}
	if v.dictDelete(d, 999) {
		t.Fatalf("delete(absent) = true")
	}
	delete(want, 999)

	// Sorted keys are ascending and cover exactly the live set.
	keys := v.dictSortedKeys(d)
	if len(keys) != len(want) {
		t.Fatalf("sortedKeys len = %d, want %d", len(keys), len(want))
	}
	for i := 1; i < len(keys); i++ {
		if keys[i-1] >= keys[i] {
			t.Fatalf("keys not ascending: %v", keys)
		}
	}
	for _, k := range keys {
		if _, ok := want[k]; !ok {
			t.Fatalf("unexpected key %d", k)
		}
	}
}
