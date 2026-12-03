package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// megaSites is the megamorphic cache (value.PyMegaSlot) as a cache cell, made and published in
// mem.HdrPyMegaIC at the first site that becomes megamorphic; nil when it cannot be made.
func (r *Runtime) megaSites() *icSites {
	if r.mega.cell != 0 {
		return &r.mega
	}
	cell, err := r.m.Alloc(value.TagInlineCache, value.PyMegaSlots*value.PyMegaSlotSize)
	if err != nil {
		return nil
	}
	r.m.Pin(cell)
	r.mega.cell = cell
	r.m.WriteUint32(mem.HdrPyMegaIC, uint32(cell+mem.CellHeaderSize))
	return &r.mega
}

// megaRoute is the entry a lookup at site entry e of receiver obj reads and fills: e itself, unless
// the site is megamorphic and obj an instance of a class, then a slot of the megamorphic cache's set
// for the site and the class: the one tagged with both, else an empty one, else the first, the others moving one
// way down and the last's leaving, cleared for them.
func (r *Runtime) megaRoute(s *icSites, e int, obj Value) (*icSites, int) {
	if e < 0 || r.icWord(s, e, value.PyICKindOff)&value.PyICKindMask != value.PyICMega || obj.Kind != model.KObj {
		return s, e
	}
	cls := r.instClass(mem.Ref(obj.Payload))
	m := r.megaSites()
	if cls.Kind != model.KClass || m == nil {
		return s, e
	}
	site := uint32(s.cell) + mem.CellHeaderSize + uint32(e)
	set := int(value.PyMegaSet(site, uint32(cls.Payload)))
	tag := value.PyMegaTag(site, uint32(cls.Payload))
	end := set + value.PyMegaWays*value.PyMegaSlotSize
	empty := -1
	for slot := set; slot < end; slot += value.PyMegaSlotSize {
		switch r.m.ReadU64(m.cell, slot+value.PyMegaTagOff) {
		case tag:
			return m, slot + value.PyMegaEntryOff
		case 0:
			if empty < 0 {
				empty = slot
			}
		}
	}
	body := r.m.Body(m.cell)
	slot := empty
	if slot < 0 {
		slot = set
		copy(body[set+value.PyMegaSlotSize:end], body[set:end-value.PyMegaSlotSize])
	}
	clear(body[slot : slot+value.PyMegaSlotSize])
	r.m.WriteU64(m.cell, slot+value.PyMegaTagOff, tag)
	return m, slot + value.PyMegaEntryOff
}

// megaForget clears the megamorphic cache's slots of the sites of cache cell, which is let go of:
// a later cell at its address has other sites.
func (r *Runtime) megaForget(cell mem.Ref) {
	if r.mega.cell == 0 {
		return
	}
	lo, hi := uint32(cell)+mem.CellHeaderSize, uint32(cell)+r.m.Cell(cell).Size
	body := r.m.Body(r.mega.cell)
	for slot := 0; slot < len(body); slot += value.PyMegaSlotSize {
		if t := r.m.ReadU32(r.mega.cell, slot+value.PyMegaSiteOff); t >= lo && t < hi {
			clear(body[slot : slot+value.PyMegaSlotSize])
		}
	}
}
