package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	shared "github.com/samyfodil/warp/internal/vm"

	"github.com/samyfodil/warp/internal/core"
	"github.com/samyfodil/warp/internal/value"
)

// Precise GC under native activations: a frame parked at an exit is walked over its window and
// metadata, but its call record (scanParkedExits decides whether every native activation is
// attributable; if not, collect() defers).

// markLoweredFrame marks what frame, parked at an exit, holds.
func (vm *VM) markLoweredFrame(frame mem.Ref, lf shared.ParkedFrame) {
	vm.nat.MarkFrame(frame, lf, vm.markReachable)
}

// markCellRef marks a BARE cell ref (an ExitMap.Refs entry, or a RawRefKind carried value) by
// the cell's own tag — the map records that the payload is a ref, not which value kind rides it
// (rtBox refs have none). A string marks through markStringCell (see below); boxes mark + push
// their contents; objects and functions take the full object walk; anything else (upvals,
// internal cells) goes through the same internal-cell dispatch the remembered-set re-trace uses.
func (vm *VM) markCellRef(ref uint32) {
	if ref == 0 {
		return
	}
	switch vm.mem.Cell(mem.Ref(ref)).Tag {
	case value.TagString, value.TagConsString:
		// Only a FLAT TagString is a leaf. A rope's root is TagConsString and carries two child refs, so
		// marking just the root would leave its leaves to be swept and reused. markStringCell walks either
		// shape iteratively.
		vm.markStringCell(ref)
	case value.TagValueBox:
		vm.tracer.Mark(mem.Ref(ref))
		vm.markPush(vm.readBox(ref))
	case value.TagObject:
		vm.markReachable(value.NewObject(ref))
	default:
		vm.tracer.Mark(mem.Ref(ref))
		vm.markInternalCell(ref)
	}
	vm.markReachable(value.Undefined) // drain anything the arms pushed
}

// markCarried marks the parked-exit entries' carried values: an emulator activation's (resolved from
// its Go register file at push time — see PushLoweredExit) and a native exit's operands.
func (vm *VM) markCarried(vals [][2]uint64) {
	for _, v := range vals {
		if v[0] == core.RawRefKind {
			vm.markCellRef(uint32(v[1]))
		} else {
			vm.markReachable(value.Value{Kind: v[0], Payload: v[1]})
		}
	}
}
