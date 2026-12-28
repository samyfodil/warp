//go:build arm64

package arm64

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// pyMove is a Python function's OpMov (pool false: from slot b) or OpLoadConst (pool true: from
// constant pool slot b): slot a takes the value counted one reference more and lets go of the old one,
// as the interpreter's set does; a source that dies after the move lets go of its reference after it,
// so the value's count ends where it was. A dead value (which the interpreter revives) hands off, an
// old value whose count would reach zero is left to Go at an owed exit, and a dying a is only cleared
// (pyClear). A def's constant, whose function each run makes, has no template (LinkPy). A constant
// past the scaled offset is read through its address.
func (t *tmpl) pyMove(a, b uint16, pool bool) bool {
	if slices.Contains(t.deaths, a) {
		return t.pyClear(a)
	}
	moved := !pool && slices.Contains(t.deaths, b)
	if !pool && a == b {
		return false
	}
	var s pySlow
	base, d := byte(regWindow), uint32(b)*16
	if pool {
		base = regConsts
		t.pyDeathsCheck(&s)
	} else {
		d = t.slot(b)
		t.pyDeathsCheck(&s, b)
	}
	if pool && d+payloadOff > 0xFFF*8 {
		t.a.movImm64(14, uint64(d))
		t.a.addX(14, regConsts, 14)
		base, d = 14, 0
	}
	t.ldrAbs(13, base, d)
	t.ldrAbs(15, base, d+payloadOff)
	t.ldrAbs(9, regWindow, t.slot(a))
	t.ldrAbs(11, regWindow, t.slot(a)+payloadOff)
	t.pyIncRef(13, 15, &s)
	t.strX(13, t.slot(a))
	t.strX(15, t.slot(a)+payloadOff)
	// An old value this write would leave at zero goes to Go, which lets go of it and then of the
	// deaths, as the interpreter's slot write and loop do.
	var last pySlow
	t.pyAliveDecRef(9, 11, 2, &last)
	// The moved source is unbound with its reference let go of: pyRelease may still leave the deaths
	// to Go at an owed exit, which would let go of it again.
	if moved {
		t.pyDecRef(13, 15)
		t.strX(31, t.slot(b))
		t.strX(31, t.slot(b)+payloadOff)
	}
	t.pyRelease()
	t.edge(EdgeToNext)
	t.pyLand(&last)
	t.pyOwedOld()
	var then func()
	if moved {
		then = func() {
			t.ldrAbs(13, regWindow, t.slot(b))
			t.ldrAbs(15, regWindow, t.slot(b)+payloadOff)
			t.pyDecRef(13, 15)
			t.strX(31, t.slot(b))
			t.strX(31, t.slot(b)+payloadOff)
		}
	}
	t.pyDropOwed(then)
	t.owed()
	t.pyHandoff(&s)
	return true
}

// pyClear is a move into slot a that dies at its instruction, as a deleted name's: the value would be
// counted one more and one fewer again, so the slot is only emptied, letting go of its old value as
// the write does and then of the other deaths.
func (t *tmpl) pyClear(a uint16) bool {
	deaths := t.deaths
	t.pyRest = t.pyRest[:0]
	for _, r := range deaths {
		if r != a {
			t.pyRest = append(t.pyRest, r)
		}
	}
	t.deaths = t.pyRest
	defer func() { t.deaths = deaths }()
	var s pySlow
	t.pyDeathsCheck(&s)
	t.ldrAbs(9, regWindow, t.slot(a))
	t.ldrAbs(11, regWindow, t.slot(a)+payloadOff)
	t.strX(31, t.slot(a))
	t.strX(31, t.slot(a)+payloadOff)
	var last pySlow
	t.pyAliveDecRef(9, 11, 2, &last)
	t.pyRelease()
	t.edge(EdgeToNext)
	t.pyLand(&last)
	t.pyOwedOld()
	t.pyDropOwed(nil)
	t.owed()
	if !s.empty() {
		t.pyHandoff(&s)
	}
	return true
}

// PyProgGlobalTemplate is OpPyGetGlobal into slot x of a program global, the name's slot of the
// program's globals at arena offset at: its value, counted one reference more, goes over slot x's old
// value as the slot write does. For a name the program has not bound, the PyICBuiltin entry at arena
// offset site (0 for none) of builtins bi answers as py/runtime globalFast does; any other hands off.
func (b *TemplateBuf) PyProgGlobalTemplate(x uint16, deaths []uint16, at, site, bi uint32) (Template, bool) {
	if slices.Contains(deaths, x) {
		return Template{}, false
	}
	t := b.reset()
	t.deaths = deaths
	t.owe = true
	var s pySlow
	t.pyDeathsCheck(&s)
	t.a.movImm64(9, uint64(at))
	t.a.addX(9, regArena, 9)
	t.a.ldrX(13, 9, 0)
	t.a.ldrX(15, 9, payloadOff)
	if site == 0 || bi == 0 {
		s.cbs = append(s.cbs, len(t.a.buf))
		t.a.emit32(0xB4000000 | 13)                                    // cbz x13: unbound
		t.a.emit32(0xF100001F | uint32(value.KindMissing)<<10 | 13<<5) // cmp x13, KindMissing: a hole, the program's unbound
		s.conds = append(s.conds, t.a.bCond(condEQ))
	} else {
		unbound := len(t.a.buf)
		t.a.emit32(0xB4000000 | 13)                                    // cbz x13: unbound
		t.a.emit32(0xF100001F | uint32(value.KindMissing)<<10 | 13<<5) // cmp x13, KindMissing: a hole, the program's unbound
		bound := t.a.bCond(condNE)
		t.a.patchCbz(unbound, len(t.a.buf))
		t.a.movImm64(9, uint64(site))
		t.a.addX(9, regArena, 9)
		t.a.ldrW(12, 9, value.PyICOwnerOff)
		s.cbs = append(s.cbs, len(t.a.buf))
		t.a.emit32(0x35000000 | 12) // cbnz w12: not the program's entry
		t.a.ldrW(12, 9, value.PyICKindOff)
		t.a.emit32(0x12001D8C) // and w12, w12, #0xff: the kind
		t.pyKindNot(value.PyICBuiltin, &s)
		t.a.ldrW(12, 9, value.PyICAuxOff)
		t.a.movImm64(13, uint64(bi))
		t.a.emit32(0x6B0D019F) // cmp w12, w13
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.a.addX(13, regArena, 13) // bi's cell
		t.a.ldrW(11, 9, value.PyICTableOff)
		t.a.ldrW(13, 13, mem.CellHeaderSize+value.ObjInternalOff)
		t.a.emit32(0x6B0D017F) // cmp w11, w13
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.pyTableValue(&s)
		t.a.patchBCond(bound, len(t.a.buf))
	}
	t.ldrAbs(9, regWindow, t.slot(x))
	t.ldrAbs(11, regWindow, t.slot(x)+payloadOff)
	t.pyDecRefCheck(9, 11, &s)
	t.pyIncRef(13, 15, &s)
	t.strX(13, t.slot(x))
	t.strX(15, t.slot(x)+payloadOff)
	t.pyDecRef(9, 11)
	t.pyRelease()
	t.edge(EdgeToNext)
	t.pyHandoff(&s)
	t.deaths = nil
	if t.a.far {
		return Template{}, false
	}
	t.t.Code = t.a.buf
	return t.t, true
}
