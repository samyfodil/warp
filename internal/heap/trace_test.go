package heap

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func TestChildrenEnumeratesWithoutMarking(t *testing.T) {
	m := mem.New(1<<20, 1<<12)
	h := &Heap{Mem: m}
	tr := &Tracer{H: h}
	proto, err := h.NewObject(value.ObjEntriesOff+8*value.PropEntrySize, 0)
	if err != nil {
		t.Fatal(err)
	}
	obj, err := h.NewObject(value.ObjEntriesOff+8*value.PropEntrySize, proto)
	if err != nil {
		t.Fatal(err)
	}
	other, err := h.NewObject(value.ObjEntriesOff+8*value.PropEntrySize, 0)
	if err != nil {
		t.Fatal(err)
	}
	key, err := h.InternPropKey("x")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.AppendProp(obj, key, value.NewObject(other), 0); err != nil {
		t.Fatal(err)
	}
	elems, err := h.NewElements(2, 2, value.ElemFmtHoley)
	if err != nil {
		t.Fatal(err)
	}
	h.WriteCellValue(elems, value.ElemSlotsOff, value.NewObject(other))
	h.WriteCellValue(elems, value.ElemSlotsOff+value.ElemSlotSize, value.Number(3))
	h.WriteU32(obj, value.ObjInternalOff, elems)

	got := map[uint32]int{}
	tr.Children(value.NewObject(obj), func(v value.Value) {
		if v.IsObjectLike() {
			got[v.Ref()]++
		}
	})
	if got[other] != 2 || got[proto] != 1 || len(got) != 2 {
		t.Fatalf("children %v: want other (%d) twice, from the entry and the element, and the prototype (%d) once", got, other, proto)
	}
	for _, r := range []uint32{obj, proto, other, elems} {
		if m.IsMarked(r) {
			t.Fatalf("cell %d is marked after Children", r)
		}
	}

	tr.MarkReachable(value.NewObject(obj))
	for _, r := range []uint32{obj, proto, other, elems} {
		if !m.IsMarked(r) {
			t.Fatalf("cell %d unmarked after MarkReachable: Children left the tracer enumerating", r)
		}
	}
}

func TestObjectChildrenMatchesChildren(t *testing.T) {
	m := mem.New(1<<20, 1<<12)
	h := &Heap{Mem: m}
	tr := &Tracer{H: h}
	newObj := func(proto uint32) uint32 {
		o, err := h.NewObject(value.ObjBodySize, proto)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	proto := newObj(0)
	leaf := newObj(0)
	withEntries := func(o uint32, n int) uint32 {
		for i := range n {
			key, err := h.InternPropKey(string(rune('a' + i)))
			if err != nil {
				t.Fatal(err)
			}
			v := value.Number(float64(i))
			if i%3 == 0 {
				v = value.NewObject(leaf)
			}
			if err := h.AppendProp(o, key, v, 0); err != nil {
				t.Fatal(err)
			}
		}
		return o
	}
	elems, err := h.NewElements(3, 2, value.ElemFmtHoley)
	if err != nil {
		t.Fatal(err)
	}
	h.WriteCellValue(elems, value.ElemSlotsOff, value.NewObject(leaf))
	h.WriteCellValue(elems, value.ElemSlotsOff+value.ElemSlotSize, value.Number(3))
	withElems := withEntries(newObj(proto), 2)
	h.SetInternal(withElems, elems)
	backing := withEntries(newObj(0), 3)
	withDict := newObj(proto)
	h.SetInternal(withDict, backing)
	for name, o := range map[string]uint32{
		"empty":     newObj(0),
		"proto":     newObj(proto),
		"direct":    withEntries(newObj(proto), 5),
		"extension": withEntries(newObj(proto), 23),
		"indexed":   withEntries(newObj(0), 40),
		"elements":  withElems,
		"dict":      withDict,
	} {
		var want, got []value.Value
		tr.Children(value.NewObject(o), func(v value.Value) { want = append(want, v) })
		tr.ObjectChildren(o, func(v value.Value) { got = append(got, v) })
		if len(got) != len(want) {
			t.Fatalf("%s: %d children, want %d", name, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: child %d = %v, want %v", name, i, got[i], want[i])
			}
		}
	}
}
