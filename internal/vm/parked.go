package vm

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// SentinelFunc is a call record's caller function for an activation Go entered: its return goes
// back to Go.
const SentinelFunc = 0xFFFFFFFF

// ParkedScan is every frame of a native activation parked at an exit, with the values the exits
// carry.
type ParkedScan struct {
	Frames  map[uint32]ParkedFrame
	Carried [][2]uint64
}

// A ParkedFrame is a parked baseline frame's layout: a window of MetaBase slots, every one a value
// at every exit (docs/71), then Metas metadata slots, the first the call record, the rest values.
type ParkedFrame struct {
	MetaBase uint32
	Metas    uint32
}

// ScanParked walks every parked frame; false when a parked exit's frames cannot be walked (the
// registry overflowed), and the collection waits.
func (n *Native) ScanParked() (ParkedScan, bool) {
	if !n.ParkedMapped() {
		return ParkedScan{}, false
	}
	ls := ParkedScan{Frames: map[uint32]ParkedFrame{}}
	ok := n.walkParked(n.ExitStack, func(f uint32) bool {
		_, seen := ls.Frames[f]
		return seen
	}, func(f uint32, pf ParkedFrame) { ls.Frames[f] = pf }, func(v [2]uint64) { ls.Carried = append(ls.Carried, v) })
	return ls, ok
}

// ParkedFrames calls f for each frame parked in registry es, reusing seen; false when one cannot be
// walked.
func (n *Native) ParkedFrames(es uint32, seen []uint32, f func(frame uint32, pf ParkedFrame)) ([]uint32, bool) {
	seen = seen[:0]
	ok := n.walkParked(es, func(fr uint32) bool {
		for _, x := range seen {
			if x == fr {
				return true
			}
		}
		return false
	}, func(fr uint32, pf ParkedFrame) {
		seen = append(seen, fr)
		f(fr, pf)
	}, func([2]uint64) {})
	return seen, ok
}

// walkParked visits each parked exit's frame and the native callers above it, through their call
// records, to the Go-entered root.
func (n *Native) walkParked(es uint32, seen func(uint32) bool, frame func(uint32, ParkedFrame), carried func([2]uint64)) bool {
	if es == 0 {
		return false
	}
	top := n.M.ReadU32(mem.Ref(es), ExitTopOff)
	if top == PoisonTop {
		return false // overflowed this deep: defer until it unwinds
	}
	for off := uint32(ExitHdrSize); off < top; {
		w0 := n.M.ReadU64(mem.Ref(es), int(off))
		w1 := n.M.ReadU64(mem.Ref(es), int(off)+8)
		fr, funcIdx := uint32(w0), uint32(w0>>32)
		nVals := int(w1 >> 32)
		off += uint32(ExitEntrySize + 16*nVals)
		base := int(off) - 16*nVals
		for i := 0; i < nVals; i++ {
			carried([2]uint64{n.M.ReadU64(mem.Ref(es), base+16*i), n.M.ReadU64(mem.Ref(es), base+16*i+8)})
		}
		f, fi := fr, int(funcIdx)
		for {
			if fi >= len(n.Fns) || n.Fns[fi] == nil {
				return false
			}
			if seen(f) {
				break // the chain is walked from another entry
			}
			fn := n.Fns[fi]
			frame(f, ParkedFrame{MetaBase: uint32(fn.NumRegs), Metas: uint32(fn.Metas)})
			recBase := mem.Ref(f) + mem.FrameHeaderSize + mem.Ref(fn.NumRegs)*mem.SlotSize
			rw0 := n.M.ReadUint64(recBase)
			callerFunc := uint32(rw0 >> 32)
			if rw0 == 0 || callerFunc == SentinelFunc {
				break // a Go-entered root (or a harness frame that never wrote a record)
			}
			f, fi = uint32(rw0), int(callerFunc)
		}
	}
	return true
}

// ParkedMapped reports whether the registry's parked frames can be walked.
func (n *Native) ParkedMapped() bool { return n.ParkedMappedAt(n.ExitStack) }

// ParkedMappedAt is ParkedMapped of registry es.
func (n *Native) ParkedMappedAt(es uint32) bool {
	return es != 0 && n.M.ReadU32(mem.Ref(es), ExitTopOff) != PoisonTop
}

// FrameHolds reports whether parked frame frame holds a value whose payload is ref.
func (n *Native) FrameHolds(frame mem.Ref, lf ParkedFrame, ref uint32) bool {
	payload := func(slot uint32) uint32 {
		return uint32(n.M.ReadUint64(frame + mem.FrameHeaderSize + mem.Ref(slot)*mem.SlotSize + 8))
	}
	for slot := uint32(0); slot < lf.MetaBase+lf.Metas; slot++ {
		if slot != lf.MetaBase && payload(slot) == ref {
			return true
		}
	}
	return false
}

// MarkFrame marks parked frame frame's values: its window and its metadata but the call record.
func (n *Native) MarkFrame(frame mem.Ref, lf ParkedFrame, mark func(value.Value)) {
	for slot := uint32(0); slot < lf.MetaBase+lf.Metas; slot++ {
		if slot != lf.MetaBase {
			mark(value.FromPair(n.M.ReadSlot(frame + mem.FrameHeaderSize + mem.Ref(slot)*mem.SlotSize)))
		}
	}
}
