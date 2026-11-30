package heap

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestMarkPushInlines checks that the compiler inlines MarkPush: every tracer pays for its call at
// every edge, and kind rules must not cost a tracer without them (the JS runtime's) that call.
func TestMarkPushInlines(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go toolchain")
	}
	out, err := exec.Command(gobin, "build", "-gcflags=-m", "-o", os.DevNull, ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "can inline (*Tracer).MarkPush") {
		t.Fatal("MarkPush is not inlinable")
	}
}

// BenchmarkJSMark marks a JS-shaped graph (no Other, no rules): an array of n objects, each with
// three number properties and one object property.
func BenchmarkJSMark(b *testing.B) {
	const n = 100000
	m := mem.New(1<<28, 1<<12)
	h := &Heap{Mem: m}
	tr := &Tracer{H: h}
	keys := make([]uint32, 4)
	for i := range keys {
		k, err := h.InternPropKey(string(rune('a' + i)))
		if err != nil {
			b.Fatal(err)
		}
		keys[i] = k
	}
	elems, err := h.NewElements(n, n, value.ElemFmtHoley)
	if err != nil {
		b.Fatal(err)
	}
	prev := uint32(0)
	for i := range n {
		o, err := h.NewObject(value.ObjEntriesOff+8*value.PropEntrySize, 0)
		if err != nil {
			b.Fatal(err)
		}
		for j := range 3 {
			if err := h.AppendProp(o, keys[j], value.Number(float64(i+j)), 0); err != nil {
				b.Fatal(err)
			}
		}
		if prev != 0 {
			if err := h.AppendProp(o, keys[3], value.NewObject(prev), 0); err != nil {
				b.Fatal(err)
			}
		}
		h.WriteCellValue(elems, value.ElemSlotsOff+i*value.ElemSlotSize, value.NewObject(o))
		prev = o
	}
	root, err := h.NewObject(value.ObjBodySize, 0)
	if err != nil {
		b.Fatal(err)
	}
	h.WriteU32(root, value.ObjInternalOff, elems)
	b.ResetTimer()
	for range b.N {
		tr.MarkReachable(value.NewObject(root))
		m.ClearMarks()
	}
}
