package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Regression: newAnonBoundFnLen set FuncFlagNotCtorMarked at FuncFlagsOff of its 24-byte TagBound cell, which is the
// next cell's header. Each 24-byte hole below is followed by a pinned sentinel, so every TagBound lands in front of one.
func TestAnonBoundFnWritesOnlyItsOwnCells(t *testing.T) {
	defer mem.SetLABRefillForTest(false)()
	v := loadVM(t, mem.New(8<<20, 1<<16), "")
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	size := mem.CellTotal(value.BoundBodySize)
	holes := make([]mem.Ref, 1024)
	sentinels := make([]mem.Ref, len(holes))
	for i := range holes {
		ref, err := v.mem.AllocCells([]uint8{value.TagValueBox, value.TagElements}, []uint32{size, size})
		if err != nil {
			t.Fatal(err)
		}
		holes[i], sentinels[i] = ref, ref+size
		clear(v.mem.Body(sentinels[i]))
		v.mem.Pin(sentinels[i])
	}
	for _, h := range holes {
		v.mem.Free(h)
	}
	before := make([]mem.CellHeader, len(sentinels))
	for i, s := range sentinels {
		before[i] = *v.mem.Cell(s)
	}
	if _, err := v.EvalScript(`for (let i = 0; i < 16; i++) new Promise(() => {});`); err != nil {
		t.Fatal(err)
	}
	bound := 0
	for i, h := range holes {
		if v.mem.Cell(h).Tag == value.TagBound {
			bound++
		}
		got := *v.mem.Cell(sentinels[i])
		if !boundsHold() {
			got.GCFlags = before[i].GCFlags // the collector's own
		}
		if got != before[i] {
			t.Errorf("the cell after hole %d: header %+v, was %+v", i, got, before[i])
		}
	}
	if bound == 0 {
		t.Fatal("no TagBound cell landed in a hole, so nothing was checked")
	}
}
