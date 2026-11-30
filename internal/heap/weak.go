package heap

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// FinRegWeakPass is a collector's weak step over a weak list of TagFinRegistry cells (head is the
// list's first cell), run after marking and before the sweep: it unlinks the cells that died, sets
// every record whose target is a dead reference to undefined, counting it pending, and clears dead
// unregister tokens. refOf says whether a value is a reference, and to which cell; live whether a
// cell survived the marking. It reports whether any record became pending. It allocates nothing and
// runs no program code.
func (h *Heap) FinRegWeakPass(head *uint32, live func(ref uint32) bool, refOf func(v value.Value) (uint32, bool)) bool {
	pending := false
	var prev uint32
	for c := *head; c != 0; {
		next := h.ReadU32(c, value.FRNextOff)
		if !live(c) {
			if prev == 0 {
				*head = next
			} else {
				h.WriteU32(prev, value.FRNextOff, next)
			}
			c = next
			continue
		}
		n := h.ReadU32(c, value.FRCountOff)
		for i := uint32(0); i < n; i++ {
			for _, off := range [2]int{value.FRTargetOff, value.FRTokenOff} {
				at := mem.Ref(c) + mem.CellHeaderSize + mem.Ref(FinRegRec(i)+off)
				v := value.FromPair(h.Mem.ReadSlot(at))
				if ref, ok := refOf(v); ok && !live(ref) {
					h.Mem.WriteSlot(at, value.Undefined.Pair())
					if off == value.FRTargetOff {
						h.WriteU32(c, value.FRPendingOff, h.ReadU32(c, value.FRPendingOff)+1)
						pending = true
					}
				}
			}
		}
		prev, c = c, next
	}
	return pending
}
