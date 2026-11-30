package vm

import (
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The parked-exit registry: while a baseline activation's exit is in flight on the VM, an arena
// entry records which frame is parked there, so the precise GC walk finds the frame and the native
// callers above it. Everything lives in the arena (a pinned TagExitStack cell); the only Go-side
// state is each pusher's saved top, pure call protocol on its own stack frame.
//
// Cell body: {top u32 @0 (byte offset of the next free entry, from body start; PoisonTop =
// overflowed/unusable → GC defers this cycle), cap u32 @4} + LIFO entries:
//
//	word0 u64 = frame | funcIdx<<32
//	word1 u64 = uint32(siteIdx) | nVals<<32
//	word2 u64 = sourcePC+1 (the bytecode instruction the exit belongs to; 0 = unknown), read only by
//	    a stack trace (errorstack.go)
//	nVals × {kind u64, payload u64}   values the exit carries, held by Go while it runs; a bare cell
//	    ref rides kind = rawRefKind (mark by cell tag), never a value.Kind.
//
// Pop restores the pusher's saved top, so unwinds that skip intermediate pops self-heal at the
// next outer pop; poison persists until the push that set it is popped.

const (
	ExitTopOff    = 0
	ExitCapOff    = 4
	ExitHdrSize   = 8
	ExitEntrySize = 24   // words 0-2; the carried values follow
	exitBodySize  = 4096 // fixed (~250 nested crossings): an overflow poisons instead of growing

	PoisonTop = 0xFFFFFFFF
)

func (n *Native) u32(off int) uint32 { return n.M.ReadU32(mem.Ref(n.ExitStack), off) }

func (n *Native) setU32(off int, v uint32) {
	n.M.Barrier(mem.Ref(n.ExitStack))
	n.M.WriteU32(mem.Ref(n.ExitStack), off, v)
}

// EnsureExitStack is the registry cell, made on first use; 0 when it cannot be allocated.
func (n *Native) EnsureExitStack() uint32 {
	if n.ExitStack != 0 {
		return n.ExitStack
	}
	cell, err := n.M.Alloc(value.TagExitStack, ExitHdrSize+exitBodySize)
	if err != nil {
		return 0
	}
	n.M.Pin(cell)
	n.ExitStack = uint32(cell)
	n.setU32(ExitTopOff, ExitHdrSize)
	n.setU32(ExitCapOff, ExitHdrSize+exitBodySize)
	return n.ExitStack
}

// PushExit records that frame, running function funcIdx, is parked at exit site siteIdx (-1:
// unmapped) of bytecode instruction sourcePC, carrying vals, and returns the top PopExit restores.
// An entry with no values adds no heap ref to the cell (a frame is a stack offset), so only a push
// that carries values takes the barrier.
func (n *Native) PushExit(frame uint32, funcIdx int, siteIdx int32, sourcePC int32, vals [][2]uint64) (saved uint32) {
	es := n.ExitStack
	if es == 0 {
		if es = n.EnsureExitStack(); es == 0 {
			return PoisonTop
		}
	}
	body := n.M.Bytes()[int(es)+mem.CellHeaderSize:][:ExitHdrSize+exitBodySize]
	topw := (*uint32)(unsafe.Pointer(&body[ExitTopOff]))
	top := *topw
	if top == PoisonTop {
		return PoisonTop
	}
	need := uint32(ExitEntrySize + 16*len(vals))
	if top+need > ExitHdrSize+exitBodySize {
		n.setU32(ExitTopOff, PoisonTop)
		return top // restoring this un-poisons once the failing pusher unwinds
	}
	base := int(top)
	e := (*[3]uint64)(unsafe.Pointer(&body[base:][:ExitEntrySize][0]))
	e[0] = uint64(frame) | uint64(uint32(funcIdx))<<32
	e[1] = uint64(uint32(siteIdx)) | uint64(len(vals))<<32
	e[2] = uint64(uint32(sourcePC + 1))
	if len(vals) == 0 {
		*topw = top + need
		return top
	}
	for i, v := range vals {
		n.M.WriteU64(mem.Ref(es), base+ExitEntrySize+16*i, v[0])
		n.M.WriteU64(mem.Ref(es), base+ExitEntrySize+16*i+8, v[1])
	}
	n.setU32(ExitTopOff, top+need)
	return top
}

// PushHandoffExit is PushExit of a handoff's entry, which names no site and carries no values: the
// driver's per-exit push, kept small (the general push's work is past its fit test).
func (n *Native) PushHandoffExit(frame uint32, funcIdx int, sourcePC int32) (saved uint32) {
	if es := n.ExitStack; es != 0 {
		body := n.M.Bytes()[int(es)+mem.CellHeaderSize:][:ExitHdrSize+exitBodySize]
		top := (*uint32)(unsafe.Pointer(&body[ExitTopOff]))
		if t := *top; t <= ExitHdrSize+exitBodySize-ExitEntrySize { // never PoisonTop
			e := (*[3]uint64)(unsafe.Pointer(&body[t:][:ExitEntrySize][0]))
			e[0] = uint64(frame) | uint64(uint32(funcIdx))<<32
			e[1] = uint64(^uint32(0))
			e[2] = uint64(uint32(sourcePC + 1))
			*top = t + ExitEntrySize
			return t
		}
	}
	return n.PushExit(frame, funcIdx, -1, sourcePC, nil)
}

// PopExit restores the top PushExit returned. Lowering the top only drops entries, so it takes no
// barrier.
func (n *Native) PopExit(saved uint32) {
	if n.ExitStack == 0 {
		return
	}
	n.M.WriteU32(mem.Ref(n.ExitStack), ExitTopOff, saved)
}
