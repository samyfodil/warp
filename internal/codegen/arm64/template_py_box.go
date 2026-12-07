//go:build arm64

package arm64

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// PyGetBoxTemplate is OpGetBox into slot a of the value box slot b holds: the box's value, counted one
// reference more, goes over slot a's old value as the slot write does. An unbound box value, a dead
// one, an old value whose count would reach zero and a death of a hand off.
func (b *TemplateBuf) PyGetBoxTemplate(a, box uint16, deaths []uint16) (Template, bool) {
	if slices.Contains(deaths, a) {
		return Template{}, false
	}
	t := b.reset()
	t.deaths = deaths
	t.owe = true
	var s pySlow
	t.pyDeathsCheck(&s)
	t.ldrAbs(9, regWindow, t.slot(box)+payloadOff)
	t.pyBoxWrite(a, &s)
	return t.pyBoxDone()
}

// PyGetUpvalTemplate is OpGetUpval into slot a of upvalue idx of the closure in slot fn: the box the
// function's upvalue array names, read as PyGetBoxTemplate reads one.
func (b *TemplateBuf) PyGetUpvalTemplate(a, fn uint16, idx int, deaths []uint16) (Template, bool) {
	if slices.Contains(deaths, a) || mem.CellHeaderSize+4*idx > 0x3FFC {
		return Template{}, false
	}
	t := b.reset()
	t.deaths = deaths
	t.owe = true
	var s pySlow
	t.pyDeathsCheck(&s)
	t.ldrAbs(9, regWindow, t.slot(fn)+payloadOff)
	t.a.addX(9, regArena, 9)
	t.a.ldrW(9, 9, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.addX(9, regArena, 9)
	t.a.ldrW(9, 9, mem.CellHeaderSize+value.FuncUpvalsOff)
	t.a.addX(9, regArena, 9)
	t.a.ldrW(9, 9, uint32(mem.CellHeaderSize+4*idx))
	t.pyBoxWrite(a, &s)
	return t.pyBoxDone()
}

// pyBoxWrite writes into slot a the value of the box cell whose ref is X9, counted as pyWriteCounted
// counts it; an unbound value joins slow.
func (t *tmpl) pyBoxWrite(a uint16, s *pySlow) {
	t.a.addX(9, regArena, 9)
	t.a.ldrX(13, 9, mem.CellHeaderSize)
	t.a.ldrX(15, 9, mem.CellHeaderSize+payloadOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0xB4000000 | 13) // cbz x13: unbound
	t.pyWriteCounted(a, s)
}

func (t *tmpl) pyBoxDone() (Template, bool) {
	t.deaths = nil
	if t.far {
		return Template{}, false
	}
	t.t.Code = t.a.buf
	return t.t, true
}

// pySetBox is a Python function's OpSetBox: box slot a's value takes slot b's, counted one reference
// more (a dying slot b then lets go of its own as any death does), and lets go of the old one, as boxSet does through
// heap.WriteBox. A dead value and an old box (which takes heap.WriteBox's barrier) hand off; an old
// value whose count would reach zero is freed in jitcore's PyDrop or left to Go.
func (t *tmpl) pySetBox(a, b uint16) {
	var s pySlow
	t.pyDeathsCheck(&s)
	t.ldrAbs(10, regWindow, t.slot(a))
	t.a.cmpXImm(10, value.KindBox)
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrW(9, regWindow, t.slot(a)+payloadOff)
	t.a.addX(16, 9, regArena)
	t.a.emit32(0x3940060A) // ldrb w10, [x16, #1]: the box's collector flags
	t.a.emit32(0x7200015F) // tst w10, #FlagOld: Go stores into an old box through the barrier
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.ldrAbs(13, regWindow, t.slot(b))
	t.ldrAbs(15, regWindow, t.slot(b)+payloadOff)
	t.pyIncRef(13, 15, &s)
	t.a.ldrX(7, 16, mem.CellHeaderSize)
	t.a.ldrX(8, 16, mem.CellHeaderSize+payloadOff)
	t.a.strX(13, 16, mem.CellHeaderSize)
	t.a.strX(15, 16, mem.CellHeaderSize+payloadOff)
	var last pySlow
	t.pyAliveDecRef(7, 8, 2, &last)
	t.pyRelease()
	t.edge(EdgeToNext)
	t.pyLand(&last)
	t.a.strX(7, regArena, mem.HdrPyOwed)
	t.a.strX(8, regArena, mem.HdrPyOwed+payloadOff)
	t.pyDropOwed(nil)
	t.owed()
	t.pyHandoff(&s)
}
