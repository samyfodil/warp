package heap

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// NewProbeTable allocates an empty probe table of size entries (a power of two), every entry free.
func (h *Heap) NewProbeTable(size uint32) (uint32, error) {
	ref, err := h.Mem.Alloc(value.TagProbeTable, value.PTEntriesOff+size*value.PTEntrySize)
	if err != nil {
		return 0, err
	}
	t := uint32(ref)
	h.Mem.WriteU32(ref, value.PTMaskOff, size-1)
	for i := range size {
		h.Mem.WriteSlot(mem.Ref(t)+mem.CellHeaderSize+mem.Ref(probeOff(i)+value.PTKeyOff), value.Hole.Pair())
	}
	return t, nil
}

func probeOff(i uint32) int { return value.PTEntriesOff + int(i)*value.PTEntrySize }

func (h *Heap) ProbeHash(t, i uint32) uint64 { return h.Mem.ReadU64(mem.Ref(t), probeOff(i)) }
func (h *Heap) ProbeKey(t, i uint32) value.Value {
	return h.ReadCellValue(t, probeOff(i)+value.PTKeyOff)
}

// SetProbeEntry writes entry i of a probe table.
func (h *Heap) SetProbeEntry(t, i uint32, key value.Value, hash uint64) {
	h.Mem.WriteU64(mem.Ref(t), probeOff(i), hash)
	h.WriteCellValue(t, probeOff(i)+value.PTKeyOff, key)
}
