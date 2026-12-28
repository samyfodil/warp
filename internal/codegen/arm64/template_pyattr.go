//go:build arm64

package arm64

import (
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// PyAttrTemplate is PyTemplate for attribute instruction pc whose cache entry (value.PyIC*) sits at
// arena offset site: the template answers what the entry answers the interpreter while its guards
// hold, and hands off before it changes anything when one fails; false for an op it does not cover.
// name is the interned key of a load's attribute name, 0 for none, with which a load the entry
// misses calls its receiver's class's __getattribute__ in machine code.
func (b *TemplateBuf) PyAttrTemplate(op bytecode.Op, x, y, z uint16, deaths []uint16, site, pc, name uint32) (Template, bool) {
	t := b.reset()
	t.deaths = deaths
	t.owe = true
	t.pyCalls, t.pyPC, t.pyName = op == bytecode.OpPyGetAttr && name != 0, pc, name
	switch op {
	case bytecode.OpPyGetAttr:
		t.pyGetAttr(x, y, site)
	case bytecode.OpPyLoadMethod:
		t.pyLoadMethod(x, y, site)
	case bytecode.OpPySuperMethod:
		t.pySuperMethod(x, y, site)
	case bytecode.OpPySetAttr:
		t.pySetAttr(x, z, site)
	default:
		t.deaths = nil
		return Template{}, false
	}
	t.deaths = nil
	if t.a.far {
		return Template{}, false
	}
	t.finish()
	return t.t, true
}

// pyAttrRecv loads slot b's kind into X8 and its payload into X11, the address of the payload's cell
// (an instance's) into X14 and the cache entry's at site into X9, and the entry's kind word, its kind
// and the flags in mask, into W12. A megamorphic site's entry, for an instance of a class, is the
// slot of the megamorphic cache's set for the site and the class (value.PyMegaSet) tagged with
// both (value.PyMegaTag), when one is; otherwise X9 keeps the site's, PyICMega. It uses X10, X13
// and X15.
func (t *tmpl) pyAttrRecv(b uint16, site, mask uint32) {
	t.ldrAbs(8, regWindow, t.slot(b))
	t.ldrAbs(11, regWindow, t.slot(b)+payloadOff)
	t.a.addX(14, regArena, 11)
	t.a.movImm64(9, uint64(site))
	t.a.addX(9, regArena, 9)
	t.a.ldrW(12, 9, value.PyICKindOff)
	var done []int
	t.a.emit32(0x12001D8D)                              // and w13, w12, the kind
	t.a.emit32(0x7100001F | value.PyICMega<<10 | 13<<5) // cmp w13, a megamorphic site
	done = append(done, t.a.bCond(condNE))
	t.a.cmpXImm(8, uint32(model.KObj))
	done = append(done, t.a.bCond(condNE))
	t.a.ldrX(10, 14, mem.CellHeaderSize+value.PyInstClassOff)
	t.a.cmpXImm(10, uint32(model.KClass))
	done = append(done, t.a.bCond(condNE))
	t.a.ldrW(10, 14, mem.CellHeaderSize+value.PyInstClassOff+payloadOff)
	t.a.movImm64(13, uint64(site))
	t.a.emit32(0xAA000000 | 13<<16 | 32<<10 | 10<<5 | 10) // orr x10, x10, x13, lsl 32: the class and the site
	t.a.emit32(0xAA0A03ED)                                // mov x13, x10: the slot's tag
	t.a.movImm64(15, value.PyMegaHash)
	t.a.emit32(0x9B007C00 | 15<<16 | 10<<5 | 10)                                                        // mul x10, x10, x15
	t.a.emit32(0xD340FC00 | (64-value.PyMegaSetBits)<<16 | 10<<5 | 10)                                  // lsr x10, x10, the slot's bits
	t.a.emit32(0xD3400000 | (64-value.PyMegaSetShift)<<16 | (63-value.PyMegaSetShift)<<10 | 10<<5 | 10) // lsl x10, x10, the slot's size
	t.a.ldrW(15, regArena, mem.HdrPyMegaIC)
	t.a.addX(10, 10, 15)
	t.a.addX(10, regArena, 10)
	var hits []int
	for way := range value.PyMegaWays {
		if way > 0 {
			t.a.emit32(0x91000000 | value.PyMegaSlotSize<<10 | 10<<5 | 10) // add x10, x10, the set's next slot
		}
		t.a.ldrX(15, 10, value.PyMegaTagOff)
		t.a.emit32(0xEB0D01FF) // cmp x15, x13
		if way < value.PyMegaWays-1 {
			hits = append(hits, t.a.bCond(condEQ))
		}
	}
	done = append(done, t.a.bCond(condNE))
	for _, at := range hits {
		t.a.patchBCond(at, len(t.a.buf))
	}
	t.a.emit32(0x91000000 | value.PyMegaEntryOff<<10 | 10<<5 | 9) // add x9, x10, the slot's entry
	t.a.ldrW(12, 9, value.PyICKindOff)
	for _, at := range done {
		t.a.patchBCond(at, len(t.a.buf))
	}
	t.a.movImm64(13, uint64(value.PyICKindMask|mask))
	t.a.emit32(0x0A000000 | 13<<16 | 12<<5 | 12) // and w12, w12, w13
}

// pyKindIs leaves a branch taken when W12, a kind word pyAttrRecv masked, is k. It uses X13.
func (t *tmpl) pyKindIs(k uint32) int {
	t.a.movImm64(13, uint64(k))
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	return t.a.bCond(condEQ)
}

// pyShadowGuard joins slow unless the class attribute the cache entry at X9 shadows (PyICShadow) is
// still an instance of the class it recorded, at that class's recorded version tag (py/runtime
// icDescHolds): whether the attribute became a data descriptor, which would come first, is its
// class's to say. It uses X10, X12 and X13.
func (t *tmpl) pyShadowGuard(s *pySlow) {
	t.a.ldrW(10, 9, value.PyICDescOff)
	t.a.addX(10, regArena, 10)
	t.a.ldrX(12, 10, mem.CellHeaderSize+value.PyInstClassOff)
	t.a.cmpXImm(12, uint32(model.KClass))
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrX(12, 10, mem.CellHeaderSize+value.PyInstClassOff+payloadOff)
	t.a.ldrW(13, 9, value.PyICDescClsOff)
	t.a.emit32(0xEB0D019F) // cmp x12, x13
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.addX(13, regArena, 13)
	t.a.ldrW(13, 13, mem.CellHeaderSize+value.PyClsVersionOff+payloadOff)
	t.a.ldrW(12, 9, value.PyICDescVerOff)
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	s.conds = append(s.conds, t.a.bCond(condNE))
}

// pyKindNot joins slow unless W12, a kind word pyAttrRecv masked, is k. It uses X13.
func (t *tmpl) pyKindNot(k uint32, s *pySlow) {
	t.a.movImm64(13, uint64(k))
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	s.conds = append(s.conds, t.a.bCond(condNE))
}

// pyShapeGuard joins slow unless the receiver, an instance whose cell's address is in X14, is of the
// shape the cache entry at X9 recorded in its shape word (at shapeOff, 0 for none) and its class, its
// prototype, still has the entry's version tag. It uses X12 and X13.
func (t *tmpl) pyShapeGuard(shapeOff uint32, s *pySlow) {
	t.a.ldrW(12, 9, shapeOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x34000000 | 12) // cbz w12: filled from an unshaped receiver
	t.a.ldrW(13, 14, mem.CellHeaderSize+value.ObjShapeOff)
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrW(13, 14, mem.CellHeaderSize+value.ObjProtoOff)
	t.a.addX(13, regArena, 13)
	t.a.ldrW(13, 13, mem.CellHeaderSize+value.PyClsVersionOff+payloadOff)
	t.a.ldrW(12, 9, value.PyICVersionOff)
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	s.conds = append(s.conds, t.a.bCond(condNE))
}

// pyPlainGuard joins slow unless the receiver, an instance whose cell's address is in X14, is an
// instance of the class the cache entry at X9 recorded (its owner word), without internal data,
// whose builtin base, if any, is not super's, and the class still has the entry's version tag
// (py/runtime plainInst). It uses X12 and X13.
func (t *tmpl) pyPlainGuard(s *pySlow) {
	t.pyClassGuard(s)
	t.a.ldrW(12, 14, mem.CellHeaderSize+value.ObjInternalOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x35000000 | 12) // cbnz w12: internal data
	t.a.ldrX(12, 14, mem.CellHeaderSize+value.PyInstBaseOff)
	t.a.cmpXImm(12, uint32(model.KSuper))
	s.conds = append(s.conds, t.a.bCond(condEQ))
}

// pyClassGuard joins slow unless the receiver, cell address X14 (an instance), is of the class the
// cache entry at X9 recorded (its owner word) and the class still has the entry's version tag. It
// uses X12 and X13.
func (t *tmpl) pyClassGuard(s *pySlow) {
	t.a.ldrX(12, 14, mem.CellHeaderSize+value.PyInstClassOff)
	t.a.cmpXImm(12, uint32(model.KClass))
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrW(13, 9, value.PyICOwnerOff)
	t.a.ldrX(12, 14, mem.CellHeaderSize+value.PyInstClassOff+payloadOff)
	t.a.emit32(0xEB0D019F) // cmp x12, x13
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.addX(13, regArena, 13)
	t.a.ldrW(13, 13, mem.CellHeaderSize+value.PyClsVersionOff+payloadOff)
	t.a.ldrW(12, 9, value.PyICVersionOff)
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	s.conds = append(s.conds, t.a.bCond(condNE))
}

// pyDirectEntry leaves in X12 the address of the value of the receiver's (cell address X14) entry at
// the index the cache entry at X9 recorded, an entry in the direct block still named by the entry's
// key and neither deleted nor private (py/runtime icEntryAt), or when private is set, private and not
// deleted; any other joins slow. It uses X10, X13 and X14.
func (t *tmpl) pyDirectEntry(s *pySlow, private bool) {
	t.a.ldrW(12, 9, value.PyICIndexOff)
	t.a.ldrW(13, 14, mem.CellHeaderSize+value.ObjCountOff)
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	s.conds = append(s.conds, t.a.bCond(condHS))
	t.a.emit32(0x8B000000 | 12<<16 | 1<<10 | 12<<5 | 12)                                                   // add x12, x12, x12, lsl #1
	t.a.emit32(0xD3400000 | 61<<16 | 60<<10 | 12<<5 | 12)                                                  // lsl x12, x12, #3: the entry's offset in the block
	t.a.emit32(0x91000000 | (mem.CellHeaderSize+value.ObjEntriesOff+value.PropEntrySize)<<10 | 12<<5 | 13) // add x13, x12, its end
	t.a.ldrW(10, 14, cellSizeOff)
	t.a.emit32(0xEB0A01BF) // cmp x13, x10
	s.conds = append(s.conds, t.a.bCond(condHI))
	t.a.addX(14, 14, 12)
	t.a.ldrW(13, 14, mem.CellHeaderSize+value.ObjEntriesOff+value.PropNameOff)
	t.a.ldrW(10, 9, value.PyICKeyOff)
	t.a.emit32(0x6B0A01BF) // cmp w13, w10
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrW(13, 14, mem.CellHeaderSize+value.ObjEntriesOff+value.PropFlagsOff)
	t.a.movImm64(10, value.PropDeleted|value.PropPrivate)
	if private {
		t.a.emit32(0x0A0A01AD) // and w13, w13, w10
		t.a.movImm64(10, value.PropPrivate)
		t.a.emit32(0x6B0A01BF) // cmp w13, w10
	} else {
		t.a.emit32(0x6A0A01BF) // tst w13, w10
	}
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.emit32(0x91000000 | (mem.CellHeaderSize+value.ObjEntriesOff+value.PropValueOff)<<10 | 14<<5 | 12) // add x12, x14, the value
}

// pyAttrBarrier joins slow when a store of slot c's value into the cell whose address is in X14 takes
// the write barrier in Go (pyStoreBarrier). It leaves the value's kind and payload in X13 and X15 and
// uses X7.
func (t *tmpl) pyAttrBarrier(c uint16, s *pySlow) {
	t.ldrAbs(13, regWindow, t.slot(c))
	t.ldrAbs(15, regWindow, t.slot(c)+payloadOff)
	t.pyStoreBarrier(14, 13, 15, 7, s)
}

// cellSizeOff is the offset of a cell's size word (mem.CellHeader.Size) from its ref.
const cellSizeOff = 4

// pyEntryValue leaves in X12 the address of the value the cache entry at X9 locates (PyICLocOff) in
// the receiver whose cell's address is in X14: in its direct block or its first extension cell; an
// entry past that joins slow. It uses X13 and X14.
func (t *tmpl) pyEntryValue(s *pySlow) {
	t.a.ldrW(12, 9, value.PyICLocOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x34000000 | 12) // cbz w12: past the first extension cell
	t.a.emit32(0x7201019F)      // tst w12, #PyICLocExt
	direct := t.a.bCond(condEQ)
	t.a.emit32(0x1200798C) // and w12, w12, #^PyICLocExt
	t.a.ldrW(13, 14, mem.CellHeaderSize+value.ObjNextOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x34000000 | 13) // cbz w13
	t.a.addX(14, regArena, 13)  // the first extension cell
	t.a.patchBCond(direct, len(t.a.buf))
	t.a.addX(12, 14, 12)
}

// pyNoOwnEntry joins slow unless the receiver, an unshaped instance whose cell's address is in X14,
// with no extension cell (so no hash index) and every entry in its direct block, has no visible entry
// named by the cache entry's (X9) key, as heap.OwnEntry scans for one. It uses X7, X10, X12, X13
// and X15.
func (t *tmpl) pyNoOwnEntry(s *pySlow) {
	t.a.ldrW(10, 14, mem.CellHeaderSize+value.ObjCountOff)
	t.a.emit32(0x8B000000 | 10<<16 | 1<<10 | 10<<5 | 12)                               // add x12, x10, x10, lsl #1
	t.a.emit32(0xD3400000 | 61<<16 | 60<<10 | 12<<5 | 12)                              // lsl x12, x12, #3
	t.a.emit32(0x91000000 | (mem.CellHeaderSize+value.ObjEntriesOff)<<10 | 12<<5 | 12) // add x12, x12, the entries' offset
	t.a.ldrW(13, 14, cellSizeOff)
	t.a.emit32(0xEB0D019F) // cmp x12, x13
	s.conds = append(s.conds, t.a.bCond(condHI))
	for _, off := range []uint32{value.ObjNextOff, value.ObjShapeOff} {
		t.a.ldrW(12, 14, mem.CellHeaderSize+off)
		s.cbs = append(s.cbs, len(t.a.buf))
		t.a.emit32(0x35000000 | 12) // cbnz w12
	}
	t.a.ldrW(7, 9, value.PyICKeyOff)
	t.a.movImm64(15, value.PropDeleted|value.PropPrivate)
	t.a.emit32(0xAA0E03EC) // mov x12, x14: the entry cursor
	loop := len(t.a.buf)
	done := len(t.a.buf)
	t.a.emit32(0x34000000 | 10) // cbz w10
	t.a.ldrW(13, 12, mem.CellHeaderSize+value.ObjEntriesOff+value.PropNameOff)
	t.a.emit32(0x6B0701BF) // cmp w13, w7
	other := t.a.bCond(condNE)
	t.a.ldrW(13, 12, mem.CellHeaderSize+value.ObjEntriesOff+value.PropFlagsOff)
	t.a.emit32(0x6A0F01BF) // tst w13, w15
	s.conds = append(s.conds, t.a.bCond(condEQ))
	t.a.patchBCond(other, len(t.a.buf))
	t.a.emit32(0x91000000 | value.PropEntrySize<<10 | 12<<5 | 12)    // add x12, x12, the entry size
	t.a.emit32(0x51000000 | 1<<10 | 10<<5 | 10)                      // sub w10, w10, #1
	t.a.emit32(0x14000000 | uint32((loop-len(t.a.buf))/4)&0x3FFFFFF) // b loop
	t.a.patchCbz(done, len(t.a.buf))
}

// pyMegaMethod is the method a megamorphic site's receiver (an instance whose cell's address is in X14,
// the cache entry at X9) finds in the method plan table (py/runtime attrplans.go): the class function of
// the entry for the receiver's shape, its class and the site's name, while the class has the entry's
// version tag; X13 and X15 take its kind and payload. An unshaped receiver or an unseen shape joins
// slow. It uses X7, X10, X12, X13 and X15.
func (t *tmpl) pyMegaMethod(s *pySlow) {
	t.a.ldrW(12, 14, mem.CellHeaderSize+value.ObjShapeOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x34000000 | 12) // cbz w12: an unshaped receiver
	t.a.ldrX(10, 14, mem.CellHeaderSize+value.PyInstClassOff)
	t.a.cmpXImm(10, uint32(model.KClass))
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrX(10, 14, mem.CellHeaderSize+value.PyInstClassOff+payloadOff)
	t.a.emit32(0xAA000000 | 12<<16 | 32<<10 | 10<<5 | 12) // orr x12, x10, x12, lsl 32: the key
	t.a.ldrW(7, 9, value.PyICKeyOff)
	t.a.addX(13, 12, 7)
	t.a.movImm64(15, jitcore.PyPlanHash)
	t.a.emit32(0x9B007C00 | 15<<16 | 13<<5 | 13)                                                                  // mul x13, x13, x15
	t.a.emit32(0xD340FC00 | (64-jitcore.PyPlanBits)<<16 | 13<<5 | 13)                                             // lsr x13, x13, 64-bits
	t.a.emit32(0xD3400000 | (64-jitcore.PyMethodPlanShift)<<16 | (63-jitcore.PyMethodPlanShift)<<10 | 13<<5 | 13) // lsl x13, x13, the entry's size
	t.a.ldrW(15, regArena, mem.HdrPyBuiltinKernels)
	t.a.addX(15, regArena, 15)
	t.a.emit32(0xD1000000 | 24<<10 | 15<<5 | 15) // sub x15, x15, 24
	t.a.ldrW(15, 15, 0)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x34000000 | 15) // cbz w15: no method plans
	t.a.addX(15, 15, 13)
	t.a.addX(15, regArena, 15)
	t.a.ldrX(7, 15, 0)
	t.a.emit32(0xEB07019F) // cmp x12, x7
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrW(7, 15, 8)
	t.a.ldrW(12, 9, value.PyICKeyOff)
	t.a.emit32(0x6B0C00FF) // cmp w7, w12
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.addX(10, regArena, 10)
	t.a.ldrW(10, 10, mem.CellHeaderSize+value.PyClsVersionOff+payloadOff)
	t.a.ldrW(7, 15, 12)
	t.a.emit32(0x6B0A00FF) // cmp w7, w10
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrX(13, 15, 16)
	t.a.ldrX(15, 15, 16+payloadOff)
}

// pyLoadMethod is OpPyLoadMethod from the entries methodFast takes: a PyICTypeMethod entry, a builtin
// type's method for a receiver of the entry's kind, a shaped PyICInstValue entry, an instance's own
// attribute (no self, as a module's), and a PyICClassValue entry of a class attribute
// that is a function or a builtin method (PyICSelfMethod), for a receiver with no entry of its own under the name: filled from a shaped
// instance, a receiver of a shape known to have none (the entry's index word) whose class still has
// the entry's version tag; filled from an unshaped one, a plain unshaped instance of the entry's class
// at its version tag whose direct entries have none (pyNoOwnEntry). Each
// gives the method and the receiver as self, no bound method. Slots a and a+1 take the method and the
// receiver, each counted one more; they must hold uncounted values, as the interpreter's slot writes
// let go of a counted one, except a+1 when it is the receiver's slot b, which keeps its value and count,
// or for a module's attribute lets go of the module and takes KUnbound.
func (t *tmpl) pyLoadMethod(a, b uint16, site uint32) {
	if slices.Contains(t.deaths, a) || slices.Contains(t.deaths, a+1) {
		t.handoff()
		return
	}
	self := b != a+1
	var s pySlow
	t.pyDeathsCheck(&s, a, a+1)
	t.pyAttrRecv(b, site, value.PyICShaped|value.PyICShadow)
	typeMethod := t.pyKindIs(value.PyICTypeMethod)
	module := t.pyKindIs(value.PyICModule)
	t.a.cmpXImm(8, uint32(model.KObj))
	s.conds = append(s.conds, t.a.bCond(condNE))
	inst := t.pyKindIs(value.PyICInstValue | value.PyICShaped)
	mega := t.pyKindIs(value.PyICMega)
	plain := t.pyKindIs(value.PyICClassValue)
	t.pyKindNot(value.PyICClassValue|value.PyICShaped, &s)
	// A shaped class's function runs inline; the entry's other kinds, in the cold part, come back to
	// classValue (the class entry at X9), found (X13 the value's kind), loaded (X13 and X15 the value,
	// X8 and X11 the receiver) or released (the slots written), their misses to handoff.
	var handoff, classValue, found, loaded, released, tail int
	cold := func(sites []int, emit func(*pySlow)) {
		t.outOfLine(pySlow{conds: sites}, func() {
			var s pySlow
			emit(&s)
			t.patchTo(&s, handoff)
		})
	}
	t.pyShapeGuard(value.PyICIndexOff, &s)
	classValue = len(t.a.buf)
	t.a.ldrW(12, 9, value.PyICAuxOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x35000000 | 12) // cbnz w12: a class attribute that is an instance, a descriptor maybe
	t.a.ldrX(13, 9, value.PyICValueOff)
	t.a.cmpXImm(13, uint32(value.KindFunction))
	builtin := t.a.bCond(condNE)
	found = len(t.a.buf)
	t.a.ldrX(15, 9, value.PyICValueOff+payloadOff)
	loaded = len(t.a.buf)
	t.ldrAbs(10, regWindow, t.slot(a))
	t.pyUncounted(&s)
	if self {
		t.ldrAbs(10, regWindow, t.slot(a+1))
		t.pyUncounted(&s)
	}
	t.pyIncRefCheck(13, 15, &s)
	if self {
		t.pyIncRefCheck(8, 11, &s)
	}
	// Every check before the first write.
	t.pyIncRefShared(&s)
	t.strX(13, t.slot(a))
	t.strX(15, t.slot(a)+payloadOff)
	if self {
		t.pyIncRef(8, 11, &s)
		t.strX(8, t.slot(a+1))
		t.strX(11, t.slot(a+1)+payloadOff)
	}
	released = len(t.a.buf)
	t.pyRelease()
	t.edge(EdgeToNext)
	t.pyColdFrom(&s)
	handoff = len(t.a.buf)
	t.handoff()

	cold([]int{plain}, func(s *pySlow) {
		t.pyPlainGuard(s)
		t.pyNoOwnEntry(s)
		t.jmpTo(classValue)
	})
	cold([]int{builtin}, func(s *pySlow) {
		t.a.cmpXImm(13, uint32(model.KBuiltin))
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.a.ldrW(12, 9, value.PyICKindOff)
		t.a.emit32(0x7204019F) // tst w12, #PyICSelfMethod: a builtin method
		s.conds = append(s.conds, t.a.bCond(condEQ))
		t.jmpTo(found)
	})
	cold([]int{mega}, func(s *pySlow) {
		t.pyMegaMethod(s)
		t.jmpTo(loaded)
	})
	cold([]int{typeMethod}, func(s *pySlow) {
		t.a.ldrW(12, 9, value.PyICOwnerOff)
		t.a.emit32(0xEB0C011F) // cmp x8, x12: the receiver's kind
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.a.ldrX(13, 9, value.PyICValueOff)
		t.jmpTo(found)
	})
	// A module's attribute or an instance's own (the value its shaped entry locates, unbound:
	// loadMethod's): no self, slot a+1 takes KUnbound.
	cold([]int{module}, func(s *pySlow) {
		t.pyModuleValue(s)
		tail = len(t.a.buf)
		if self {
			t.a.movImm64(8, 0)
			t.a.movImm64(11, 0)
			t.jmpTo(loaded)
			return
		}
		// The receiver in slot a+1: the slot lets go of it.
		t.ldrAbs(11, regWindow, t.slot(a+1)+payloadOff)
		t.ldrAbs(10, regWindow, t.slot(a))
		t.pyUncounted(s)
		t.pyIncRefCheck(13, 15, s)
		t.pyDecRefCheck(8, 11, s)
		t.pyIncRef(13, 15, s)
		t.strX(13, t.slot(a))
		t.strX(15, t.slot(a)+payloadOff)
		t.pyDecRef(8, 11)
		t.a.movImm64(10, 0)
		t.strX(10, t.slot(a+1))
		t.strX(10, t.slot(a+1)+payloadOff)
		t.jmpTo(released)
	})
	cold([]int{inst}, func(s *pySlow) {
		t.pyShapeGuard(value.PyICAuxOff, s)
		t.pyEntryValue(s)
		t.a.ldrX(13, 12, 0)
		t.a.ldrX(15, 12, payloadOff)
		t.jmpTo(tail)
	})
}

// pySuperMethod is OpPySuperMethod from a PyICSuperMethod entry (py/runtime superHit): slot b the
// builtin super (the entry's key its type id), b+1 an instance of the entry's class at its version tag,
// b+2 the entry's __class__; slots a and a+1, which must hold uncounted values, take the entry's
// function and the instance, each counted one more.
func (t *tmpl) pySuperMethod(a, b uint16, site uint32) {
	if slices.Contains(t.deaths, a) || slices.Contains(t.deaths, a+1) {
		t.handoff()
		return
	}
	var s pySlow
	t.pyDeathsCheck(&s, a, a+1)
	t.pyAttrRecv(b+1, site, 0)
	t.pyKindNot(value.PyICSuperMethod, &s)
	t.a.cmpXImm(8, uint32(model.KObj))
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.pyClassGuard(&s)
	for _, g := range []struct {
		reg  uint16
		kind uint64
		word uint32
	}{{b, model.KType, value.PyICKeyOff}, {b + 2, model.KClass, value.PyICAuxOff}} {
		t.ldrAbs(10, regWindow, t.slot(g.reg))
		t.a.cmpXImm(10, uint32(g.kind))
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.ldrAbs(10, regWindow, t.slot(g.reg)+payloadOff)
		t.a.ldrW(12, 9, g.word)
		t.a.emit32(0xEB0C015F) // cmp x10, x12
		s.conds = append(s.conds, t.a.bCond(condNE))
	}
	t.a.ldrX(13, 9, value.PyICValueOff)
	t.a.ldrX(15, 9, value.PyICValueOff+payloadOff)
	t.ldrAbs(10, regWindow, t.slot(a))
	t.pyUncounted(&s)
	t.ldrAbs(10, regWindow, t.slot(a+1))
	t.pyUncounted(&s)
	t.pyIncRefCheck(13, 15, &s)
	t.pyIncRefCheck(8, 11, &s)
	// Every check before the first write.
	t.pyIncRefShared(&s)
	t.strX(13, t.slot(a))
	t.strX(15, t.slot(a)+payloadOff)
	t.pyIncRef(8, 11, &s)
	t.strX(8, t.slot(a+1))
	t.strX(11, t.slot(a+1)+payloadOff)
	t.pyRelease()
	t.edge(EdgeToNext)
	t.pyHandoff(&s)
}

// pyGetAttr is OpPyGetAttr from the hits attrHit takes: a PyICInstValue entry, one that shadows a
// class attribute while that attribute's class says it is no data descriptor (pyShadowGuard), filled
// from a shaped instance, for a receiver of the entry's shape whose class, its
// prototype, still has the entry's version tag and an entry in the direct block or the first extension
// cell; or filled from an unshaped instance, for a plain instance of the entry's class at its version
// tag whose direct entry at the entry's index still has the name (attrFast). Or a PyICClassValue entry
// whose class attribute is a plain uncounted value (pyClassConstKinds), which binds to nothing, for a
// receiver with no entry of its own under the name, as the method template finds one. Or a
// PyICDataDesc entry of a slot member, read from the instance's slot values (pyMemberValue). The value,
// counted one more, goes over slot a's old value as the slot write does. An entry of another kind
// calls the receiver's __getattribute__ when its class's plan names one (pySpecialCall). It uses X7
// to X15.
func (t *tmpl) pyGetAttr(a, b uint16, site uint32) {
	if slices.Contains(t.deaths, a) {
		t.handoff()
		return
	}
	var s pySlow
	t.pyDeathsCheck(&s, a)
	t.pyAttrRecv(b, site, value.PyICShaped|value.PyICShadow)
	module := t.pyKindIs(value.PyICModule)
	t.a.cmpXImm(8, uint32(model.KObj))
	s.conds = append(s.conds, t.a.bCond(condNE))
	plain := t.pyKindIs(value.PyICInstValue)
	plainShadow := t.pyKindIs(value.PyICInstValue | value.PyICShadow)
	shapedShadow := t.pyKindIs(value.PyICInstValue | value.PyICShaped | value.PyICShadow)
	classPlain := t.pyKindIs(value.PyICClassValue)
	classShaped := t.pyKindIs(value.PyICClassValue | value.PyICShaped)
	member := t.pyKindIs(value.PyICDataDesc)
	t.a.movImm64(13, uint64(value.PyICInstValue|value.PyICShaped))
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	miss := t.a.bCond(condNE)
	// A shaped instance's value runs inline; the entry's other kinds, in the cold part, come back to
	// found (the entry's value at X12) or done (the value in X13 and X15), their misses to handoff.
	var handoff, found, done, direct, class int
	cold := func(sites []int, emit func(*pySlow)) {
		t.outOfLine(pySlow{conds: sites}, func() {
			var s pySlow
			emit(&s)
			t.patchTo(&s, handoff)
		})
	}
	t.pyShapeGuard(value.PyICAuxOff, &s)
	entry := len(t.a.buf)
	t.pyEntryValue(&s)
	found = len(t.a.buf)
	t.a.ldrX(13, 12, 0)
	t.a.ldrX(15, 12, payloadOff)
	done = len(t.a.buf)
	t.pyWriteCounted(a, &s)
	handoff = t.cold // pyWriteCounted's handoff starts the cold part
	cold([]int{shapedShadow}, func(s *pySlow) {
		t.pyShapeGuard(value.PyICAuxOff, s)
		t.pyShadowGuard(s)
		t.jmpTo(entry)
	})
	cold([]int{plain}, func(s *pySlow) {
		t.pyPlainGuard(s)
		direct = len(t.a.buf)
		t.pyDirectEntry(s, false)
		t.jmpTo(found)
	})
	cold([]int{plainShadow}, func(s *pySlow) {
		t.pyPlainGuard(s)
		t.pyShadowGuard(s)
		t.jmpTo(direct)
	})
	cold([]int{classPlain}, func(s *pySlow) {
		t.pyPlainGuard(s)
		t.pyNoOwnEntry(s)
		class = len(t.a.buf)
		t.a.ldrW(12, 9, value.PyICAuxOff)
		s.cbs = append(s.cbs, len(t.a.buf))
		t.a.emit32(0x35000000 | 12) // cbnz w12: a class attribute that is an instance
		t.a.ldrX(13, 9, value.PyICValueOff)
		t.a.ldrX(15, 9, value.PyICValueOff+payloadOff)
		t.a.cmpXImm(13, 63)
		s.conds = append(s.conds, t.a.bCond(condHI))
		t.a.movImm64(12, pyClassConstKinds)
		t.a.emit32(0x9AC02400 | 13<<16 | 12<<5 | 12) // lsr x12, x12, x13
		t.a.emit32(0xF240019F)                       // tst x12, #1
		s.conds = append(s.conds, t.a.bCond(condEQ))
		t.jmpTo(done)
	})
	cold([]int{classShaped}, func(s *pySlow) {
		t.pyShapeGuard(value.PyICIndexOff, s)
		t.jmpTo(class)
	})
	cold([]int{member}, func(s *pySlow) {
		t.pyPlainGuard(s)
		t.pyMemberValue(s)
		t.jmpTo(done)
	})
	cold([]int{module}, func(s *pySlow) {
		t.pyModuleValue(s)
		t.jmpTo(done)
	})
	t.a.patchBCond(miss, len(t.a.buf))
	if !t.pyCalls {
		t.handoff()
		return
	}
	// An entry of no kind the template reads: an instance whose class's plan names a Python
	// __getattribute__ calls it with the name (getAttr's), the result going over slot a as the slot
	// write does; py/runtime's getattrFallback takes an AttributeError to __getattr__.
	t.a.emit32(0xAA0803E9) // mov x9, x8: the receiver's kind
	var x pyCallExits
	t.pySpecialName = t.pyName
	t.pySpecialCall(mem.PyCtorGetAttrOff, &x, b)
	t.pySpecialName = 0
	t.pyCallResume(&x)
	t.ldrAbs(9, regWindow, t.slot(a))
	t.ldrAbs(11, regWindow, t.slot(a)+payloadOff)
	t.ldrAbs(10, regArena, mem.HdrStackSP)
	t.a.addX(10, regArena, 10)
	t.ldrAbs(14, 10, mem.FrameHeaderSize)
	t.ldrAbs(13, 10, mem.FrameHeaderSize+payloadOff)
	t.pyWriteOver(a)
}

// pyMemberSlot leaves in X10 the slot member's slot of a PyICDataDesc cache entry at X9 (its aux the
// member's index plus one) less the elements' header and slots offset, in the slot values of the
// receiver (cell address X14), whose cell address it leaves in X14; an entry of another descriptor
// or slot values at another entry or too short join slow. It uses X12 and X13.
func (t *tmpl) pyMemberSlot(s *pySlow) {
	t.a.ldrW(12, 9, value.PyICAuxOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x34000000 | 12) // cbz w12: another descriptor
	t.pyDirectEntry(s, true)
	t.a.ldrW(10, 12, payloadOff) // the slot values
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x34000000 | 10) // cbz w10
	t.a.addX(10, regArena, 10)
	t.a.ldrW(12, 9, value.PyICAuxOff)
	t.a.emit32(0x51000000 | 1<<10 | 12<<5 | 12) // sub w12, w12, #1: the member's index
	t.a.ldrW(13, 10, mem.CellHeaderSize+value.ElemLengthOff)
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	s.conds = append(s.conds, t.a.bCond(condHS))
	t.a.emit32(0xAA0A03EE)                               // mov x14, x10
	t.a.emit32(0x8B000000 | 12<<16 | 4<<10 | 10<<5 | 10) // add x10, x10, x12, lsl #4
}

// pyMemberValue loads into X13 and X15 the slot member's value a PyICDataDesc cache entry at X9
// locates (its aux the member's index plus one) in the slot values of the receiver, cell address X14,
// a plain instance of the entry's class (py/runtime memberGet); an entry of another descriptor, slot
// values at another entry or too short, or a member with no value joins slow. It uses X10, X12 to
// X14.
func (t *tmpl) pyMemberValue(s *pySlow) {
	t.pyMemberSlot(s)
	t.a.ldrX(13, 10, mem.CellHeaderSize+value.ElemSlotsOff)
	t.a.ldrX(15, 10, mem.CellHeaderSize+value.ElemSlotsOff+payloadOff)
	t.a.cmpXImm(13, uint32(value.KindMissing))
	s.conds = append(s.conds, t.a.bCond(condEQ))
}

// pyClassConstKinds are the kinds of a class attribute an instance's attribute load gives as it is:
// uncounted values that are no descriptor and bind to nothing (bindAttr).
const pyClassConstKinds = model.UncountedKinds &^ (1<<model.KUnbound | 1<<value.KindMissing)

// pySetAttr is OpPySetAttr from a PyICInstStore entry (setAttrAt): one filled from a shaped instance,
// for a receiver of the entry's shape whose class still has the entry's version tag and an entry in
// the direct block or the first extension cell; or one filled from an unshaped instance, for a plain
// instance of the entry's class at its version tag whose direct entry at the entry's index still has
// the name (storeFast). The entry takes slot c's value, counted one more, and lets go of its old one,
// as the store's WriteCellValue does; an old value whose count would reach zero hands off. A shaped
// entry's receiver of the shape before the entry's append gets the entry appended (pyAppendEntry).
func (t *tmpl) pySetAttr(a, c uint16, site uint32) {
	var s pySlow
	t.pyDeathsCheckKept(&s, c)
	t.pyAttrRecv(a, site, value.PyICShaped)
	t.a.cmpXImm(8, uint32(model.KObj))
	s.conds = append(s.conds, t.a.bCond(condNE))
	plain := t.pyKindIs(value.PyICInstStore)
	member := t.pyKindIs(value.PyICDataDesc)
	t.pyKindNot(value.PyICInstStore|value.PyICShaped, &s)
	t.a.ldrW(12, 9, value.PyICAuxOff)
	t.a.ldrW(13, 14, mem.CellHeaderSize+value.ObjShapeOff)
	t.a.emit32(0x6B0D019F)        // cmp w12, w13
	appended := t.a.bCond(condNE) // of another shape, the shape before the append maybe
	// A shaped instance's store to an entry it has runs inline; a plain instance's and an append, in
	// the cold part, come back to found (the entry's value at X12) or stored, their misses to handoff.
	var handoff, found, stored int
	cold := func(sites []int, emit func(*pySlow)) {
		t.outOfLine(pySlow{conds: sites}, func() {
			var s pySlow
			emit(&s)
			t.patchTo(&s, handoff)
		})
	}
	t.pyShapeGuard(value.PyICAuxOff, &s)
	t.pyEntryValue(&s)
	t.pyAttrBarrier(c, &s)
	found = len(t.a.buf)
	t.a.emit32(0xAA0C03EE) // mov x14, x12: the entry's value
	t.a.ldrX(9, 14, 0)
	t.a.ldrX(11, 14, payloadOff)
	t.ldrAbs(13, regWindow, t.slot(c))
	t.ldrAbs(15, regWindow, t.slot(c)+payloadOff)
	t.pySwapCounts(9, 11, &s, func() {
		t.a.strX(13, 14, 0)
		t.a.strX(15, 14, payloadOff)
	})
	stored = len(t.a.buf)
	t.pyRelease()
	t.edge(EdgeToNext)
	t.pyColdFrom(&s)
	handoff = len(t.a.buf)
	t.handoff()
	cold([]int{plain}, func(s *pySlow) {
		t.pyPlainGuard(s)
		t.pyAttrBarrier(c, s)
		t.pyDirectEntry(s, false)
		t.jmpTo(found)
	})
	cold([]int{member}, func(s *pySlow) {
		// A slot member's: its slot in the slot values, the cell the barrier sees.
		t.pyPlainGuard(s)
		t.pyMemberSlot(s)
		t.pyAttrBarrier(c, s)
		t.a.emit32(0x91000000 | (mem.CellHeaderSize+value.ElemSlotsOff)<<10 | 10<<5 | 12) // add x12, x10, the slots
		t.jmpTo(found)
	})
	cold([]int{appended}, func(s *pySlow) {
		t.pyShapeGuard(value.PyICPrevOff, s)
		var ext []int
		t.pyAppendEntry(a, c, s, &ext)
		t.jmpTo(stored)
		for _, at := range ext {
			t.a.patchCbz(at, len(t.a.buf))
		}
		t.a.movz(10, uint16(model.KInt), 0)
		t.a.emit32(0xCB000000 | uint32(regArena)<<16 | 9<<5 | 11) // sub x11, x9, arena: the entry
		t.pyKernelCall(jitcore.GenPyAttrAppend, s, [][2]byte{{10, 11}}, []uint16{a, c}, t.handoff)
		t.jmpTo(stored)
	})
}

// pyEntryFlags are the flags of an instance's entry a store appends (py/runtime dictEntryFlags).
const pyEntryFlags = value.PropWritable | value.PropEnumerable | value.PropConfigurable

// pyAppendEntry appends the cache entry's (X9) name to the receiver in slot a, cell address X14, of
// the shape before the entry's append (pyShapeGuard of PyICPrevOff), with slot c's value counted one
// more, and gives the receiver the entry's shape, as heap.AppendShaped does: for a new entry at the
// location the entry recorded (PyICLocOff, which the shape fixes) in the direct block or an extension
// cell the instance has, with no property index and too few entries to build one; past the first
// extension cell or in one to come takes ext (CBZs), X9 the entry, before any write. Any other, or a
// box, joins slow. It uses X7, X10 to X15.
func (t *tmpl) pyAppendEntry(a, c uint16, s *pySlow, ext *[]int) {
	t.a.ldrW(7, 14, mem.CellHeaderSize+value.ObjCountOff)
	t.a.cmpXImm(7, heap.PropHashThreshold-1)
	s.conds = append(s.conds, t.a.bCond(condHS))
	t.a.ldrW(10, 14, mem.CellHeaderSize+value.ObjNextOff)
	none := len(t.a.buf)
	t.a.emit32(0x34000000 | 10) // cbz w10: no extension cell
	t.a.addX(10, regArena, 10)
	t.a.ldrW(12, 10, mem.CellHeaderSize+value.ExtHashOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x35000000 | 12) // cbnz w12: a property index
	t.a.patchCbz(none, len(t.a.buf))
	t.a.ldrW(12, 9, value.PyICLocOff)
	*ext = append(*ext, len(t.a.buf))
	t.a.emit32(0x34000000 | 12) // cbz w12: past the first extension cell
	t.a.emit32(0x7201019F)      // tst w12, #PyICLocExt
	direct := t.a.bCond(condEQ)
	*ext = append(*ext, len(t.a.buf))
	t.a.emit32(0xB4000000 | 10) // cbz x10: the extension cell to come
	t.a.patchBCond(direct, len(t.a.buf))
	t.pyAttrBarrier(c, s)
	noExt := len(t.a.buf)
	t.a.emit32(0xB4000000 | 10) // cbz x10: no extension cell
	t.pyStoreBarrier(10, 13, 15, 7, s)
	t.a.patchCbz(noExt, len(t.a.buf))
	t.a.cmpXImm(13, uint32(value.KindBox))
	s.conds = append(s.conds, t.a.bCond(condEQ))
	t.pyIncRef(13, 15, s)
	// Every check before the first write: pyEntryValue's hold now.
	t.pyEntryValue(s)
	t.ldrAbs(13, regWindow, t.slot(c))
	t.a.emit32(0xD1000000 | (value.PropValueOff-value.PropNameOff)<<10 | 12<<5 | 10) // sub x10, x12, the value's offset in the entry
	t.a.ldrW(11, 9, value.PyICKeyOff)
	t.strWAt(11, 10, value.PropNameOff)
	t.a.movImm64(11, pyEntryFlags)
	t.strWAt(11, 10, value.PropFlagsOff)
	t.a.strX(13, 12, 0)
	t.a.strX(15, 12, payloadOff)
	t.ldrAbs(11, regWindow, t.slot(a)+payloadOff)
	t.a.addX(14, regArena, 11)
	t.a.ldrW(7, 14, mem.CellHeaderSize+value.ObjCountOff)
	t.a.emit32(0x11000000 | 1<<10 | 7<<5 | 7) // add w7, w7, #1
	t.strWAt(7, 14, mem.CellHeaderSize+value.ObjCountOff)
	t.a.ldrW(10, 9, value.PyICAuxOff)
	t.strWAt(10, 14, mem.CellHeaderSize+value.ObjShapeOff)
}

// PyGlobalTemplate is OpPyGetGlobal into slot x for a frame whose globals are dict g and whose
// builtins are dict bi (the driver enters the code only for such frames), its cache entry at arena
// offset site and the watched-dict epoch's mirror at arena offset epoch: the template answers the hits
// globalFast takes and hands off before it changes anything on any other.
func (b *TemplateBuf) PyGlobalTemplate(x uint16, deaths []uint16, site, g, bi, epoch uint32) (Template, bool) {
	t := b.reset()
	t.deaths = deaths
	t.owe = true
	t.pyGetGlobal(x, site, g, bi, epoch)
	t.deaths = nil
	if t.a.far {
		return Template{}, false
	}
	t.finish()
	return t.t, true
}

// pyGetGlobal is OpPyGetGlobal from a PyICGlobal entry of globals g, which still reads through the
// entry's table, or a PyICBuiltin entry of g at the watched-dict epoch (g watched) whose builtins bi
// still read through the entry's table; the table's entry at the entry's index must still have the
// entry's key (icTableValue). Its value, counted one more, goes over slot a's old value as the slot
// write does. It uses X7 to X15.
func (t *tmpl) pyGetGlobal(a uint16, site, g, bi, epoch uint32) {
	if slices.Contains(t.deaths, a) {
		t.handoff()
		return
	}
	var s pySlow
	t.pyDeathsCheck(&s, a)
	t.a.movImm64(9, uint64(site))
	t.a.addX(9, regArena, 9)
	t.a.ldrW(12, 9, value.PyICOwnerOff)
	t.a.movImm64(13, uint64(g))
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.addX(14, regArena, 13) // g's cell
	t.a.ldrW(12, 9, value.PyICKindOff)
	t.a.emit32(0x12001D8C) // and w12, w12, #0xff: the kind
	builtin := t.pyKindIs(value.PyICBuiltin)
	t.pyKindNot(value.PyICGlobal, &s)
	t.a.ldrW(11, 9, value.PyICAuxOff)
	t.a.ldrW(13, 14, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.emit32(0x6B0D017F) // cmp w11, w13
	s.conds = append(s.conds, t.a.bCond(condNE))
	// A builtin's entry, in the cold part, comes back to table; its misses go to pyWriteCounted's
	// handoff, where the cold part starts.
	table := len(t.a.buf)
	t.outOfLine(pySlow{conds: []int{builtin}}, func() {
		var s pySlow
		t.a.movImm64(13, uint64(epoch))
		t.a.addX(13, regArena, 13)
		t.a.ldrW(13, 13, 0)
		t.a.ldrW(12, 9, value.PyICVersionOff)
		t.a.emit32(0x6B0D019F) // cmp w12, w13
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.a.ldrW(13, 14, mem.CellHeaderSize+value.ObjFlagsOff)
		t.a.movImm64(12, value.ObjAppendProto)
		t.a.emit32(0x6A0C01BF) // tst w13, w12: g watched
		s.conds = append(s.conds, t.a.bCond(condEQ))
		t.a.ldrW(12, 9, value.PyICAuxOff)
		t.a.movImm64(13, uint64(bi))
		t.a.emit32(0x6B0D019F) // cmp w12, w13
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.a.addX(13, regArena, 13) // bi's cell
		t.a.ldrW(11, 9, value.PyICTableOff)
		t.a.ldrW(13, 13, mem.CellHeaderSize+value.ObjInternalOff)
		t.a.emit32(0x6B0D017F) // cmp w11, w13
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.jmpTo(table)
		t.patchTo(&s, t.cold)
	})
	t.pyTableValue(&s)
	t.pyWriteCounted(a, &s)
}

// pyModuleValue loads into X13 and X15 the value a PyICModule cache entry at X9 locates for the
// receiver, kind X8, payload X11 and cell address X14: the entry's module at the entry's entry count,
// whose dict still reads through the entry's table (py/runtime moduleHit); any other joins slow. It
// uses X11 to X14.
func (t *tmpl) pyModuleValue(s *pySlow) {
	t.a.cmpXImm(8, uint32(model.KModule))
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrW(12, 9, value.PyICOwnerOff)
	t.a.emit32(0xEB0C017F) // cmp x11, x12: the entry's module
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrW(12, 14, mem.CellHeaderSize+value.ObjCountOff)
	t.a.ldrW(13, 9, value.PyICVersionOff)
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrX(12, 14, mem.CellHeaderSize+value.PyModDictOff)
	t.a.cmpXImm(12, uint32(model.KDict))
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrW(12, 14, mem.CellHeaderSize+value.PyModDictOff+payloadOff)
	t.a.addX(12, regArena, 12)
	t.a.ldrW(11, 12, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.ldrW(12, 9, value.PyICAuxOff)
	t.a.emit32(0x6B0C017F) // cmp w11, w12
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.pyTableValue(s)
}

// pyTableValue loads into X13 and X15 the value of the entry of the hash table whose ref is in W11 at
// the index the cache entry at X9 recorded, an entry below the table's used count whose key is still
// the cache entry's key, a str (py/runtime icTableValue); any other joins slow. It uses X12 and X14.
func (t *tmpl) pyTableValue(s *pySlow) {
	t.a.addX(14, regArena, 11)
	t.a.ldrW(12, 9, value.PyICIndexOff)
	t.a.ldrW(13, 14, mem.CellHeaderSize+value.HTUsedOff)
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	s.conds = append(s.conds, t.a.bCond(condHS))
	t.a.ldrW(13, 14, mem.CellHeaderSize+value.HTStrideOff)
	t.a.emit32(0x1B0D7D8C) // mul w12, w12, w13
	t.a.ldrW(13, 14, mem.CellHeaderSize+value.HTBucketCntOff)
	t.a.emit32(0x0B0D0BED)                                           // add w13, wzr, w13, lsl #2
	t.a.emit32(0x11000000 | (value.HTHeaderSize+7)<<10 | 13<<5 | 13) // add w13, w13, #the header+7
	t.a.emit32(0x121D71AD)                                           // and w13, w13, #-8: the data's base (heap.HtDataBase)
	t.a.emit32(0x0B0D018C)                                           // add w12, w12, w13
	t.a.addX(14, 14, 12)                                             // the entry's address, less the cell header
	t.a.ldrX(13, 14, mem.CellHeaderSize)
	t.a.cmpXImm(13, value.KindString)
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrW(12, 9, value.PyICKeyOff)
	t.a.ldrW(13, 14, mem.CellHeaderSize+payloadOff)
	t.a.emit32(0x6B0D019F) // cmp w12, w13
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrX(13, 14, mem.CellHeaderSize+2*payloadOff)
	t.a.ldrX(15, 14, mem.CellHeaderSize+3*payloadOff)
}
