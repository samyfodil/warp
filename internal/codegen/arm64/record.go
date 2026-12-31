//go:build arm64

package arm64

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A Site is where a recording template (docs/74 §2.2) keeps what its instruction saw. IC, for a
// GETPROP or SETPROP, is the base of the site's own inline cache entry, which its kernel takes (the
// entry's fields past a cell header from there).
// Callee, for a CALL, is the ref of the site's u32 callee word (CalleeMegamorphic past one callee).
// Kinds, for an instruction of two operands B and C, is the ref of two u32 kind masks (KindNotInt32).
// Recv, for a GETPROP, is the ref of a u32 word of what its receivers were (RecvPlain, RecvOther);
// for a GETINDEX or SETINDEX, RecvDense and RecvOther.
type Site struct{ IC, Callee, Kinds, Recv uint32 }

// The bits of a GETPROP site's receiver word (Site.Recv): it read a plain object (an object cell with
// no internal cell), or something else.
const (
	RecvPlain = 1 << iota
	RecvOther
	RecvDense
)

// RecordEvery is how often a call or kind site records: one run in RecordEvery, the first included,
// counted down in the u32 past what it records (Site.Callee+4, Site.Kinds+8). What a site records only
// grows, and a warm function's site runs thousands of times before its compile.
const RecordEvery = 8

// KindNotInt32 is the bit of a kind mask (Site.Kinds) for a Number operand that is not an int32: bit
// k is an operand of value.Kind k.
const KindNotInt32 = 1 << 31

// CalleeMegamorphic is a callee word whose site called more than one function, or one with no flat id.
const CalleeMegamorphic = 0xFFFFFFFF

// SiteTemplate is Template for instruction op recording at site s.
func (b *TemplateBuf) SiteTemplate(op bytecode.Op, x, y, z, w, numRegs uint16, u jitcore.Unit, s Site) (Template, bool) {
	t := b.reset()
	t.site = s
	defer func() { t.site = Site{} }()
	if s.Kinds != 0 {
		t.recordKinds(y, z, s.Kinds)
	}
	if s.Recv != 0 {
		switch op {
		case bytecode.OpGetIndex:
			t.recordElem(y, s.Recv)
		case bytecode.OpSetIndex:
			t.recordElem(x, s.Recv)
		default:
			t.recordRecv(y, s.Recv)
		}
	}
	return t.emit(op, x, y, z, w, numRegs, u)
}

// siteIC is the base of a property instruction's own inline cache entry: the recording site's, else
// its site table's (TemplateBuf.SetIC); 0 for none.
func (t *tmpl) siteIC() uint32 {
	if t.site.IC != 0 {
		return t.site.IC
	}
	return t.ic
}

// icRef loads X r with the base of the inline cache entry of a property instruction of name const
// name: its own (siteIC), else the name's in the module's per-name cell in constant nameIC.
func (t *tmpl) icRef(r byte, nameIC uint32, name uint16) {
	if e := t.siteIC(); e != 0 {
		t.a.movImm64(r, uint64(e))
		return
	}
	t.ldrConstRef(r, nameIC)
	switch off := uint32(name) * value.ICEntrySize; {
	case off == 0:
	case off <= 0xFFF:
		t.a.emit32(0x91000000 | off<<10 | uint32(r)<<5 | uint32(r)) // add xr, xr, #off
	default:
		t.a.movImm64(14, uint64(off))
		t.a.addX(r, r, 14)
	}
}

// recordCallee notes in the u32 callee word at ref fb the flat function the call at base calls,
// plus one: kept while the site calls that one, CalleeMegamorphic once it calls another or a function
// with no flat id; once in RecordEvery runs, counted down at fb+4.
func (t *tmpl) recordCallee(base uint16, fb uint32) {
	t.a.movImm64(11, uint64(fb))
	t.a.addX(11, 11, regArena)
	t.a.ldrW(12, 11, 4)
	t.a.emit32(0x71000400 | 12<<5 | 12) // subs w12, w12, #1
	t.a.emit32(0xB9000400 | 11<<5 | 12) // str w12, [x11, #4]
	rec := t.a.bCond(condMI)            // record, in the cold part
	back := len(t.a.buf)
	t.outOfLine(pySlow{conds: []int{rec}}, func() { t.recordCalleeCold(base, fb, back) })
}

func (t *tmpl) recordCalleeCold(base uint16, fb uint32, back int) {
	t.a.movz(12, RecordEvery-1, 0)
	t.a.emit32(0xB9000400 | 11<<5 | 12) // str w12, [x11, #4]
	t.ldrAbs(9, regWindow, t.slot(base+1))
	t.a.movz(10, 0, 0)
	t.a.cmpXImm(9, value.KindFunction)
	other := t.a.bCond(condNE)
	t.ldrWAt(10, regWindow, t.slot(base+1)+payloadOff)
	t.a.addX(10, 10, regArena)
	t.a.ldrW(10, 10, mem.CellHeaderSize+value.ObjFlagsOff)
	t.a.emit32(0x53000000 | value.ObjFuncIDShift<<16 | 31<<10 | 10<<5 | 10) // lsr w10, w10, #FuncIDShift
	t.a.patchBCond(other, len(t.a.buf))
	t.a.ldrW(12, 11, 0)
	t.a.emit32(0x7100015F) // cmp w10, #0
	mega := t.a.bCond(condEQ)
	t.a.emit32(0x6B0A019F) // cmp w12, w10
	done := t.a.bCond(condEQ)
	first := len(t.a.buf)
	t.a.emit32(0x34000000 | 12) // cbz w12, .store
	t.a.patchBCond(mega, len(t.a.buf))
	t.a.emit32(0x1280000A) // movn w10, #0: CalleeMegamorphic
	t.a.patchCbz(first, len(t.a.buf))
	t.a.emit32(0xB9000000 | 11<<5 | 10) // .store: str w10, [x11]
	t.a.patchBCond(done, len(t.a.buf))
	t.jmpTo(back)
}

// recordKinds ors the kinds of slots b and c into the u32 masks at ref fb and fb+4 (Site.Kinds), once
// in RecordEvery runs, counted down at fb+8.
func (t *tmpl) recordKinds(b, c uint16, fb uint32) {
	t.a.movImm64(14, uint64(fb))
	t.a.addX(14, 14, regArena)
	t.a.ldrW(15, 14, 8)
	t.a.emit32(0x71000400 | 15<<5 | 15) // subs w15, w15, #1
	t.a.emit32(0xB9000800 | 14<<5 | 15) // str w15, [x14, #8]
	rec := t.a.bCond(condMI)            // record, in the cold part
	back := len(t.a.buf)
	t.outOfLine(pySlow{conds: []int{rec}}, func() { t.recordKindsCold(b, c, fb, back) })
}

func (t *tmpl) recordKindsCold(b, c uint16, fb uint32, back int) {
	t.a.movz(15, RecordEvery-1, 0)
	t.a.emit32(0xB9000800 | 14<<5 | 15) // str w15, [x14, #8]
	for i, r := range [2]uint16{b, c} {
		t.ldrAbs(9, regWindow, t.slot(r))
		t.a.movz(11, 1, 0)
		t.a.emit32(0x1AC02000 | 9<<16 | 11<<5 | 12) // lslv w12, w11, w9
		number := len(t.a.buf)
		t.a.emit32(0xB5000000 | 9) // cbnz x9, .mask: not a Number (KindNumber is 0)
		t.ldrAbs(10, regWindow, t.slot(r)+payloadOff)
		t.a.emit32(0x9E670000 | 10<<5)     // fmov d0, x10
		t.a.emit32(0x1E780000 | 13)        // fcvtzs w13, d0
		t.a.emit32(0x1E620000 | 13<<5 | 1) // scvtf d1, w13
		t.a.emit32(0x1E602000 | 1<<16)     // fcmp d0, d1
		integral := t.a.bCond(condEQ)
		t.a.emit32(0x32010000 | 12<<5 | 12) // orr w12, w12, #KindNotInt32
		t.a.patchCbz(number, len(t.a.buf))
		t.a.patchBCond(integral, len(t.a.buf))
		t.a.ldrW(15, 14, uint32(4*i))                       // .mask
		t.a.emit32(0x2A000000 | 12<<16 | 15<<5 | 15)        // orr w15, w15, w12
		t.a.emit32(0xB9000000 | uint32(i)<<10 | 14<<5 | 15) // str w15, [x14, 4*i]
	}
	t.jmpTo(back)
}

// recordRecv ors into the u32 word at ref fb what the receiver in slot b is (Site.Recv).
func (t *tmpl) recordRecv(b uint16, fb uint32) {
	t.ldrAbs(9, regWindow, t.slot(b))
	t.a.movz(12, RecvOther, 0)
	t.a.cmpXImm(9, value.KindObject)
	other := t.a.bCond(condNE)
	t.ldrWAt(10, regWindow, t.slot(b)+payloadOff)
	t.a.addX(10, 10, regArena)
	t.a.ldrW(11, 10, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.cmpXImm(11, 0)
	exotic := t.a.bCond(condNE)
	t.a.movz(12, RecvPlain, 0)
	t.a.patchBCond(other, len(t.a.buf))
	t.a.patchBCond(exotic, len(t.a.buf))
	t.a.movImm64(14, uint64(fb))
	t.a.addX(14, 14, regArena)
	t.a.ldrW(15, 14, 0)
	t.a.emit32(0x2A000000 | 12<<16 | 15<<5 | 15) // orr w15, w15, w12
	t.a.emit32(0xB9000000 | 14<<5 | 15)          // str w15, [x14]
}

// recordElem ors into the u32 word at ref fb whether the receiver in slot b of an element access is
// a dense array (RecvDense) or not.
func (t *tmpl) recordElem(b uint16, fb uint32) {
	t.ldrAbs(9, regWindow, t.slot(b))
	t.a.movz(12, RecvOther, 0)
	t.a.cmpXImm(9, value.KindObject)
	other := t.a.bCond(condNE)
	t.ldrWAt(10, regWindow, t.slot(b)+payloadOff)
	t.a.addX(10, 10, regArena)
	t.a.ldrW(11, 10, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.cmpXImm(11, 0)
	plain := t.a.bCond(condEQ)
	t.a.addX(11, 11, regArena)
	t.a.emit32(0x39400000 | 11<<5 | 13) // ldrb w13, [x11]: the internal cell's tag
	t.a.cmpXImm(13, uint32(value.TagElements))
	exotic := t.a.bCond(condNE)
	t.a.movz(12, RecvDense, 0)
	for _, j := range []int{other, plain, exotic} {
		t.a.patchBCond(j, len(t.a.buf))
	}
	t.a.movImm64(14, uint64(fb))
	t.a.addX(14, 14, regArena)
	t.a.ldrW(15, 14, 0)
	t.a.emit32(0x2A000000 | 12<<16 | 15<<5 | 15) // orr w15, w15, w12
	t.a.emit32(0xB9000000 | 14<<5 | 15)          // str w15, [x14]
}
