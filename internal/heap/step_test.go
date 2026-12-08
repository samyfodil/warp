package heap

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// An incremental mark (docs/83): the start only schedules, steps scan within their budget and leave
// what they marked old to the barrier, a scheduled cell freed before its scan is skipped, and the
// final pause finds what was stored into a scanned cell through the remembered set.
func TestStepMarksIncrementally(t *testing.T) {
	m := mem.New(1<<24, 1<<12)
	h := &Heap{Mem: m}
	tr := &Tracer{H: h}
	key, err := h.InternPropKey("k")
	if err != nil {
		t.Fatal(err)
	}
	obj := func() uint32 {
		o, err := h.NewObject(value.ObjEntriesOff+4*value.PropEntrySize, 0)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	link := func(from, to uint32) {
		if err := h.AppendProp(from, key, value.NewObject(to), 0); err != nil {
			t.Fatal(err)
		}
	}
	root, a, b, gone, late := obj(), obj(), obj(), obj(), obj()
	link(root, a)
	link(a, b)
	link(a, gone)
	marked := func(o uint32) bool { return m.IsMarked(mem.Ref(o)) }

	m.BeginMarking()
	tr.SetStepping(true)
	tr.MarkReachable(value.NewObject(root))
	tr.EndStep()
	if !marked(root) || marked(a) {
		t.Fatal("the start traced past the root")
	}
	if m.Cell(mem.Ref(root)).GCFlags&mem.FlagOld == 0 {
		t.Fatal("a cell marked while stepping is not old to the barrier")
	}
	tr.Step(1)
	tr.EndStep()
	if !marked(a) || marked(b) {
		t.Fatal("a one-byte step scanned more than one cell")
	}
	// The program stores into the scanned root and frees a cell the next step would scan.
	link(root, late)
	if len(m.Remembered()) == 0 {
		t.Fatal("a store into a scanned cell was not remembered")
	}
	tr.Step(1)
	tr.EndStep()
	if !marked(b) && !marked(gone) {
		t.Fatal("the step scanned nothing")
	}
	h.WriteU32(a, value.ObjCountOff, 0)
	m.Free(mem.Ref(gone))
	for !tr.Step(1 << 20) {
	}
	tr.EndStep()
	if marked(late) {
		t.Fatal("a cell stored into a scanned one was marked before the final pause")
	}

	tr.SetStepping(false)
	m.BeginCollection()
	for _, r := range m.Remembered() {
		if m.IsMarked(r) {
			tr.MarkObjectBody(uint32(r))
		}
	}
	tr.Finish()
	for _, o := range []uint32{root, a, b, late} {
		if !marked(o) {
			t.Fatalf("live object %d is unmarked after the final pause", o)
		}
	}
	if marked(gone) {
		t.Fatal("a freed cell is marked")
	}
	m.Sweep()
	if m.Marking() {
		t.Fatal("the sweep did not end the mark")
	}
}

// A step counts the cells a scan marks whole, an object's extension blocks here, against its budget,
// not only the scanned cell: a budget of the object cell's bytes stops after it.
//
// Ablate: Step counts only the scanned cells' bytes (drop t.makeOld() from it): the step scans y too.
func TestStepCountsCellsMarkedWhole(t *testing.T) {
	m := mem.New(1<<24, 1<<12)
	h := &Heap{Mem: m}
	tr := &Tracer{H: h}
	obj := func() uint32 {
		o, err := h.NewObject(value.ObjEntriesOff+4*value.PropEntrySize, 0)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	link := func(from uint32, name string, v value.Value) {
		key, err := h.InternPropKey(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.AppendProp(from, key, v, 0); err != nil {
			t.Fatal(err)
		}
	}
	root, x, y, z := obj(), obj(), obj(), obj()
	link(root, "x", value.NewObject(x))
	link(x, "y", value.NewObject(y))
	for i := range 300 {
		link(x, fmt.Sprintf("p%d", i), value.Smi(int32(i)))
	}
	link(y, "z", value.NewObject(z))

	m.BeginMarking()
	tr.SetStepping(true)
	tr.MarkReachable(value.NewObject(root))
	tr.EndStep()
	tr.Step(1)
	if !m.IsMarked(mem.Ref(x)) {
		t.Fatal("the first step did not scan the root")
	}
	tr.Step(uintptr(m.Cell(mem.Ref(x)).Size) + 1)
	tr.EndStep()
	if !m.IsMarked(mem.Ref(y)) {
		t.Fatal("the step did not scan x")
	}
	if m.IsMarked(mem.Ref(z)) {
		t.Fatal("a step of x's cell's bytes scanned y too: x's extension blocks were not counted")
	}
}
