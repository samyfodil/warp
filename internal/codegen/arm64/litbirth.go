//go:build arm64

package arm64

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A LitBirth is a planned object literal's birth (bytecode.LitPlan): the object cell is a copy of the
// site's image in its function's template cell, which the module's template directory names.
type LitBirth struct {
	Dir   uint32 // the constant of the module's template directory (bytecode.Artifact.LitTemplateConst)
	Fn    uint32 // the function's index in its module: its template cell is the directory's word Fn
	Off   uint32 // the site's image in the template cell's body (LitPlan.Off)
	N     uint32 // the image's bytes, a multiple of 8 (LitPlan.N)
	Total uint32 // the object cell's bytes (LitPlan.CellTotal)
	Keys  int    // the range's keys
	Cap   int    // the cell's direct capacity (LitPlan.Cap)
}

// LitBirth is the template of the planned OpNewObject of literal lb into slot a: a cell of the
// allocation buffer holding a copy of the site's image, its shape with it, the name words of the
// entries past the image zeroed, its prototype the realm's Object.prototype. A template cell not built
// yet or a full buffer hands off. False when the birth is past what it encodes.
func (b *TemplateBuf) LitBirth(a uint16, lb LitBirth) (Template, bool) {
	t := b.reset()
	return t.litBirth(a, lb)
}

func (t *tmpl) litBirth(a uint16, lb LitBirth) (Template, bool) {
	if lb.N%8 != 0 || lb.N > lb.Total || lb.Total > 0xFFF {
		return Template{}, false
	}
	var miss []int
	// X12: the site's image.
	t.ldrConstRef(12, lb.Dir)
	t.a.addX(12, 12, regArena)
	if w := mem.CellHeaderSize + 4*lb.Fn; w/4 <= 0xFFF {
		t.a.ldrW(12, 12, w)
	} else {
		t.a.movImm64(15, uint64(w))
		t.a.ldrRegW(12, 12, 15)
	}
	miss = append(miss, len(t.a.buf))
	t.a.emit32(0x34000000 | 12) // cbz w12: not built
	t.a.movImm64(15, uint64(mem.CellHeaderSize+lb.Off))
	t.a.addX(12, 12, 15)
	t.a.addX(12, 12, regArena)
	// X13: the birth's ref, X14 its address.
	rebump := len(t.a.buf)
	t.a.ldrX(13, regArena, uint32(mem.HdrHeapNext))
	t.a.emit32(0x91000000 | lb.Total<<10 | 13<<5 | 14) // add x14, x13, #Total
	t.a.ldrX(15, regArena, uint32(mem.HdrHeapLimit))
	t.a.emit32(0xEB0F01DF) // cmp x14, x15
	full := t.a.bCond(condHI)
	t.a.strX(14, regArena, uint32(mem.HdrHeapNext))
	t.a.addX(14, 13, regArena)
	// The copy, 32 bytes a pair through X16, rebased past an LDP's reach.
	t.a.emit32(0xAA0E03F0) // mov x16, x14
	base := uint32(0)
	o := uint32(0)
	for ; o+32 <= lb.N; o += 32 {
		if o-base > 992 {
			t.a.emit32(0x91000000 | (o-base)<<10 | 12<<5 | 12) // add x12, x12, #(o-base)
			t.a.emit32(0x91000000 | (o-base)<<10 | 16<<5 | 16) // add x16, x16, #(o-base)
			base = o
		}
		d := (o - base) / 16
		t.a.emit32(0xAD400000 | d<<15 | 1<<10 | 12<<5) // ldp q0, q1, [x12, #d]
		t.a.emit32(0xAD000000 | d<<15 | 1<<10 | 16<<5) // stp q0, q1, [x16, #d]
	}
	if o+16 <= lb.N {
		t.a.emit32(0x3DC00000 | (o-base)/16<<10 | 12<<5) // ldr q0, [x12, #d]
		t.a.emit32(0x3D800000 | (o-base)/16<<10 | 16<<5) // str q0, [x16, #d]
		o += 16
	}
	if o < lb.N {
		t.a.ldrX(15, 12, o-base)
		t.a.strX(15, 16, o-base)
	}
	if lb.Cap <= value.DirectProps {
		for i := lb.Keys; i < lb.Cap; i++ {
			if d := uint32(bytecode.LitEntryDisp(i)); d >= lb.N {
				t.a.strX(31, 14, d) // str xzr: the name and flags words
			}
		}
	}
	t.a.ldrW(15, regArena, uint32(mem.HdrObjectProto))
	t.strWAt(15, 14, mem.CellHeaderSize+value.ObjProtoOff)
	t.a.movz(15, value.KindObject, 0)
	t.strX(15, t.slot(a))
	t.strX(13, t.slot(a)+payloadOff)
	done := t.a.bUncond()
	// A full buffer moves on to its refill batch's next block and bumps again (jitcore labRefill),
	// X30 kept where the kernels keep it around their calls.
	t.a.patchBCond(full, len(t.a.buf))
	t.a.strX(30, regArena, uint32(mem.HdrLabSave))
	t.ldrAbs(16, regArena, mem.HdrLabCall)
	t.a.emit32(0xD63F0200) // blr x16
	t.a.ldrX(30, regArena, uint32(mem.HdrLabSave))
	t.a.patchBCond(t.a.bCond(condEQ), rebump)
	t.patchAll(miss)
	t.handoff()
	t.a.patchBUncond(done, len(t.a.buf))
	t.t.Code = t.a.buf
	return t.t, !t.a.far
}

// LitStore is the template of a planned literal's OpDefineProp of a value not in its image, range key
// i of the literal in slot a, name const name, the value in slot c: the value written in entry i's
// place, the image having put the key there, when the entry is the name's and the value needs no
// barrier (no reference, or a young or remembered literal, as mem.Barrier). Anything else is
// handDefineProp's. False when the store is past what it encodes.
func (b *TemplateBuf) LitStore(a, name, c uint16, i int) (Template, bool) {
	t := b.reset()
	return t.litStore(a, name, c, i)
}

func (t *tmpl) litStore(a, name, c uint16, i int) (Template, bool) {
	d := uint32(bytecode.LitEntryDisp(i))
	if d+value.PropValueOff > 0xFFF {
		return Template{}, false
	}
	var miss, tbz []int
	t.ldrWAt(10, regWindow, t.slot(a)+payloadOff)
	t.a.addX(11, 10, regArena)
	if i >= value.DirectProps {
		t.a.ldrW(12, 11, mem.CellHeaderSize+value.ObjCountOff)
		t.a.emit32(0x7100001F | uint32(i)<<10 | 12<<5) // cmp w12, #i
		miss = append(miss, t.a.bCond(condLS))
	}
	t.a.ldrW(12, 11, d)
	t.ldrConstRef(13, uint32(name))
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	miss = append(miss, t.a.bCond(condNE))
	t.a.emit32(0x91000000 | (d+value.PropValueOff)<<10 | 11<<5 | 14) // add x14, x11, #value: the entry's value
	tbz = append(tbz, t.barrier(c))
	t.ldrAbs(16, regWindow, t.slot(c)+payloadOff)
	t.a.emit32(0xA9000000 | 16<<10 | 14<<5 | 9) // stp x9, x16, [x14]
	done := t.a.bUncond()
	t.patchAll(miss)
	for _, at := range tbz {
		t.a.patchTbz(at, len(t.a.buf))
	}
	t.call(jitcore.HandDefineProp, jitcore.Ops(a, name, c, 0))
	t.a.patchBUncond(done, len(t.a.buf))
	t.t.Code = t.a.buf
	return t.t, !t.a.far
}

// barrier loads slot c's kind into X9 and goes on when its value may be written into the object cell
// whose ref is W10 and address X11: no reference, or a young or remembered cell (mem.Barrier). It
// returns the TBZ taken otherwise.
func (t *tmpl) barrier(c uint16) int {
	t.ldrAbs(9, regWindow, t.slot(c))
	t.a.cmpXImm(9, value.KindNull)
	young := t.a.bCond(condHI)
	t.a.cmpXImm(9, value.KindString)
	plain := t.a.bCond(condNE)
	t.a.patchBCond(young, len(t.a.buf))
	t.a.emit32(0x39400000 | 1<<10 | 11<<5 | 15) // ldrb w15, [x11, #1]: the GC flags
	t.a.emit32(0x36000000 | 2<<5 | 15)          // tbz w15, #0 (old), past the next: a young cell
	tbz := len(t.a.buf)
	t.a.emit32(0x36000000 | 2<<19 | 15) // tbz w15, #2 (remembered)
	t.a.patchBCond(plain, len(t.a.buf))
	return tbz
}
