//go:build arm64

package arm64

import (
	"encoding/binary"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A HotSite is what a tier-2 relink knows of an instruction's site from its feedback (docs/74 §3).
// For a property read or write: the direct-block entry a plain receiver held the name in, and, for a
// read, the prototype a plain receiver lacking it inherited it from, with its direct-block entry there.
type HotSite struct {
	// Own is 1 + the receiver's direct-block entry, 0 for none.
	Own uint32
	// Own2 is a second such entry, 0 for none.
	Own2 uint32
	// Proto is the prototype's ref, 0 for none, and ProtoIdx the name's entry in its direct block;
	// Proto2 and ProtoIdx2 a second prototype's.
	Proto, ProtoIdx, Proto2, ProtoIdx2 uint32
	// For a call: Callee is 1 + the flat function it called, 0 for none, a JavaScript function a call
	// enters directly with none of the arguments register's forms, and CallEntry its frame; Self is
	// the caller's flat function.
	Callee    uint32
	CallEntry HotCallee
	Self      uint32
}

// A HotCallee is a callee's frame as its native table entry gives it (mem.FnTab*): the frame's bytes,
// its metadata's displacement in the window, its parameters, the window bytes a call zeroes, and
// whether it is strict.
type HotCallee struct {
	Frame, Meta, Params, Zero uint32
	Strict                    bool
}

// hotEntries is a direct block's first entry's offset in an object cell.
const hotEntries = mem.CellHeaderSize + value.ObjEntriesOff

// Hot is op's template specialized to site s, in b's buffers: every guard of it falls off its end,
// into the instruction's baseline template, which the linker places right after it. False for an op
// or a site it does not specialize.
func (b *TemplateBuf) Hot(op bytecode.Op, x, y, z uint16, s HotSite) (Template, bool) {
	t := b.reset()
	switch {
	case op == bytecode.OpGetProp && (s.Own != 0 || s.Proto != 0) && s.Own <= value.DirectProps && s.Own2 <= value.DirectProps &&
		s.ProtoIdx < value.DirectProps && s.ProtoIdx2 < value.DirectProps:
		t.hotGetProp(x, y, z, s)
	case op == bytecode.OpSetProp && s.Own != 0 && s.Own <= value.DirectProps:
		t.hotSetProp(x, y, z, s)
	case op == bytecode.OpCall && s.Callee != 0:
		t.hotCall(x, y, z, s)
	default:
		return Template{}, false
	}
	t.t.Code = t.a.buf
	return t.t, !t.far
}

// hotGetProp reads name const c of the plain object in slot b into slot a: from the receiver's entry
// s.Own or s.Own2 names, else, the receiver's names summary proving the key is not its own, from
// prototype s.Proto's entry s.ProtoIdx or s.Proto2's s.ProtoIdx2, each entry checked by name and as a
// plain data property. Anything else falls past.
func (t *tmpl) hotGetProp(a, b, c uint16, s HotSite) {
	var slow []int
	t.ldrAbs(9, regWindow, t.slot(b))
	t.a.cmpXImm(9, value.KindObject)
	slow = append(slow, t.a.bCond(condNE))
	t.ldrWAt(10, regWindow, t.slot(b)+payloadOff)
	t.a.addX(10, 10, regArena)
	t.a.ldrW(11, 10, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.cmpXImm(11, 0)
	slow = append(slow, t.a.bCond(condNE))
	t.ldrConstRef(16, uint32(c)) // the key
	// The receiver's own entries the site saw, then the prototypes'.
	for _, own := range []uint32{s.Own, s.Own2} {
		if own == 0 {
			continue
		}
		e := hotEntries + (own-1)*value.PropEntrySize
		t.hotInCell(10, e, &slow)
		t.a.ldrW(14, 10, e+value.PropNameOff)
		t.a.emit32(0x6B1001DF) // cmp w14, w16
		miss := t.a.bCond(condNE)
		t.hotDataEntry(a, 10, e, &slow)
		t.a.patchBCond(miss, len(t.a.buf))
	}
	if s.Proto != 0 {
		// The receiver's names summary, taken at its count, lacks the key's bit: not its own.
		t.a.ldrW(11, 10, mem.CellHeaderSize+value.ObjCountOff)
		t.a.cmpXImm(11, value.ObjNamesMax)
		slow = append(slow, t.a.bCond(condHS))
		t.a.ldrW(12, 10, mem.CellHeaderSize+value.ObjFlagsOff)
		t.a.emit32(0x53000000 | value.ObjNamesShift<<16 | (value.ObjNamesShift+value.ObjNamesStampBits-1)<<10 | 12<<5 | 13) // ubfx w13, w12: the stamp
		t.a.emit32(0x6B0B01BF)                                                                                              // cmp w13, w11
		slow = append(slow, t.a.bCond(condNE))
		// The key's bit (value.ObjNamesBit) and the namespace flag.
		t.a.emit32(0x53000000 | 3<<16 | 6<<10 | 16<<5 | 13)               // ubfx w13, w16, #3, #4
		t.a.emit32(0x11000000 | value.ObjNamesBitsShift<<10 | 13<<5 | 13) // add w13, w13, #ObjNamesBitsShift
		t.a.emit32(0x1AC02400 | 13<<16 | 12<<5 | 14)                      // lsr w14, w12, w13
		t.a.emit32(0x720001DF)                                            // tst w14, #1
		slow = append(slow, t.a.bCond(condNE))
		t.a.movImm64(13, uint64(value.ObjModuleNamespace))
		t.a.emit32(0x6A0D019F) // tst w12, w13
		slow = append(slow, t.a.bCond(condNE))
		t.a.ldrW(13, 10, mem.CellHeaderSize+value.ObjProtoOff)
		for _, arm := range [][2]uint32{{s.Proto, s.ProtoIdx}, {s.Proto2, s.ProtoIdx2}} {
			if arm[0] == 0 {
				continue
			}
			t.a.movImm64(14, uint64(arm[0]))
			t.a.emit32(0x6B0E01BF) // cmp w13, w14
			miss := t.a.bCond(condNE)
			t.a.addX(17, 13, regArena)
			t.a.ldrW(14, 17, mem.CellHeaderSize+value.ObjFlagsOff)
			t.a.movImm64(15, uint64(value.ObjModuleNamespace))
			t.a.emit32(0x6A0F01DF) // tst w14, w15
			slow = append(slow, t.a.bCond(condNE))
			t.a.ldrW(14, 17, mem.CellHeaderSize+value.ObjInternalOff)
			t.a.cmpXImm(14, 0)
			slow = append(slow, t.a.bCond(condNE))
			e := hotEntries + arm[1]*value.PropEntrySize
			t.hotInCell(17, e, &slow)
			t.a.ldrW(14, 17, e+value.PropNameOff)
			t.a.emit32(0x6B1001DF) // cmp w14, w16
			slow = append(slow, t.a.bCond(condNE))
			t.hotDataEntry(a, 17, e, &slow)
			t.a.patchBCond(miss, len(t.a.buf))
		}
	}
	t.patchAll(slow)
}

// hotInCell branches to slow unless the object cell at X n holds the entry at offset e: an object's
// direct capacity is its cell's, and a smaller cell's entries past it are another cell's bytes.
func (t *tmpl) hotInCell(n byte, e uint32, slow *[]int) {
	t.a.ldrW(15, n, 4) // the cell's size
	t.a.cmpXImm(15, e)
	*slow = append(*slow, t.a.bCond(condLS))
}

// hotDataEntry copies the value of the entry at [X n + e] to slot a and goes on to the next
// instruction when it is a plain data property: no accessor, private name or deleted entry, no shared
// slot and no hole; else it branches to slow.
func (t *tmpl) hotDataEntry(a uint16, n byte, e uint32, slow *[]int) {
	t.a.ldrW(14, n, e+value.PropFlagsOff)
	t.a.movz(15, value.PropAccessor|value.PropPrivate|value.PropDeleted, 0)
	t.a.emit32(0x6A0F01DF) // tst w14, w15
	*slow = append(*slow, t.a.bCond(condNE))
	t.a.ldrX(14, n, e+value.PropValueOff)
	for _, k := range []uint32{value.KindBox, value.KindMissing} {
		t.a.cmpXImm(14, k)
		*slow = append(*slow, t.a.bCond(condEQ))
	}
	t.a.emit32(0x3CC00000 | (e+value.PropValueOff)<<12 | uint32(n)<<5) // ldur q0, [xn, value]
	t.a.emit32(0x3D800000 | t.slot(a)/16<<10 | regWindow<<5)           // str q0, [x0, a]
	t.edge(EdgeToNext)
}

// hotSetProp writes slot c to name const b of the plain object in slot a when the receiver's entry
// s.Own names holds it as a writable data property in place, the collector's barrier needing nothing:
// a value that is no reference, or a young or remembered receiver. Anything else falls past.
func (t *tmpl) hotSetProp(a, b, c uint16, s HotSite) {
	var slow []int
	e := hotEntries + (s.Own-1)*value.PropEntrySize
	t.ldrAbs(9, regWindow, t.slot(a))
	t.a.cmpXImm(9, value.KindObject)
	slow = append(slow, t.a.bCond(condNE))
	t.ldrWAt(10, regWindow, t.slot(a)+payloadOff)
	t.a.addX(11, 10, regArena)
	t.a.ldrW(12, 11, mem.CellHeaderSize+value.ObjFlagsOff)
	t.a.movImm64(13, uint64(value.ObjModuleNamespace|value.ObjWatched))
	t.a.emit32(0x6A0D019F) // tst w12, w13
	slow = append(slow, t.a.bCond(condNE))
	t.a.ldrW(12, 11, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.cmpXImm(12, 0)
	slow = append(slow, t.a.bCond(condNE))
	t.hotInCell(11, e, &slow)
	t.a.ldrW(12, 11, e+value.PropNameOff)
	t.ldrConstRef(13, uint32(b)) // the key
	t.a.emit32(0x6B0D019F)       // cmp w12, w13
	slow = append(slow, t.a.bCond(condNE))
	t.a.ldrW(12, 11, e+value.PropFlagsOff)
	t.a.movImm64(13, uint64(value.PropAccessor|value.PropDeleted|value.PropWritable))
	t.a.emit32(0x0A0D018C) // and w12, w12, w13
	t.a.cmpXImm(12, value.PropWritable)
	slow = append(slow, t.a.bCond(condNE))
	t.a.ldrX(12, 11, e+value.PropValueOff)
	t.a.cmpXImm(12, value.KindBox)
	slow = append(slow, t.a.bCond(condEQ))
	// The barrier: a reference goes only into a young or remembered cell (mem.Barrier).
	t.ldrAbs(12, regWindow, t.slot(c))
	t.a.cmpXImm(12, value.KindNull)
	ref := t.a.bCond(condHI)
	t.a.cmpXImm(12, value.KindString)
	plain := t.a.bCond(condNE)
	t.a.patchBCond(ref, len(t.a.buf))
	t.a.ldrW(13, regArena, mem.HdrSweepMirror)
	t.a.cmpXImm(13, 0)
	slow = append(slow, t.a.bCond(condEQ))
	t.a.addX(13, 13, regArena)
	t.a.ldrW(13, 13, mem.CellHeaderSize+8) // the tenure boundary
	t.a.emit32(0x6B0D015F)                 // cmp w10, w13
	young := t.a.bCond(condHS)
	t.a.emit32(0x3940056D) // ldrb w13, [x11, #1]: the cell's collector flags
	t.a.movz(14, uint16(mem.FlagRemembered), 0)
	t.a.emit32(0x6A0E01BF) // tst w13, w14
	slow = append(slow, t.a.bCond(condEQ))
	t.a.patchBCond(plain, len(t.a.buf))
	t.a.patchBCond(young, len(t.a.buf))
	// Two words, as the slot was written: a 16-byte load of two 8-byte stores would not forward.
	t.ldrAbs(13, regWindow, t.slot(c))
	t.ldrAbs(14, regWindow, t.slot(c)+payloadOff)
	t.a.emit32(0xA9000000 | (e+value.PropValueOff)/8<<15 | 14<<10 | 11<<5 | 13) // stp x13, x14, [x11, value]
	t.edge(EdgeToNext)
	t.patchAll(slow)
}

// hotCall calls the function in slot base+1 with this in slot base and the argc slots after it, its
// result into slot dst, when it is s.Callee, as the call kernel does (handCall) with the callee's frame
// known: the function's id checked, its native table entry's code, flags and realm too (a direct call
// of the running realm, with none of the arguments register's forms), a sloppy callee's undefined or
// null this the global object, the frame pushed, the arguments and the missing ones' undefined copied,
// the window zeroed, the call record, this and the function written, and the callee entered at its code.
// Its return stub comes back to the copy of the out slot. A primitive this of a sloppy callee, any
// other callee and a stack that cannot take the frame fall past.
func (t *tmpl) hotCall(dst, base, argc uint16, s HotSite) {
	var slow []int
	e := s.CallEntry
	fnSlot := t.slot(base + 1)
	t.ldrAbs(9, regWindow, fnSlot)
	t.a.cmpXImm(9, value.KindFunction)
	slow = append(slow, t.a.bCond(condNE))
	t.ldrWAt(4, regWindow, fnSlot+payloadOff)
	t.a.addX(4, 4, regArena)
	t.a.ldrW(5, 4, mem.CellHeaderSize+value.ObjFlagsOff)
	t.a.emit32(0x53007C00 | value.ObjFuncIDShift<<16 | 5<<5 | 5) // lsr w5, w5, #ObjFuncIDShift
	t.a.movImm64(6, uint64(s.Callee))
	t.a.emit32(0x6B0600BF) // cmp w5, w6
	slow = append(slow, t.a.bCond(condNE))
	// X15: the callee's table entry, X6 the table.
	t.a.ldrW(6, regArena, mem.HdrFnTable)
	t.a.addX(6, 6, regArena)
	t.a.movImm64(15, uint64(s.Callee-1)<<mem.FnTabEntryShift)
	t.a.addX(15, 15, 6)
	t.a.ldrX(9, 15, mem.FnTabAddrOff)
	t.a.cmpXImm(9, 0)
	slow = append(slow, t.a.bCond(condEQ))
	t.a.ldrW(9, 15, mem.FnTabFlagsOff)
	t.a.movImm64(10, mem.FnTabFlagNoDirect|mem.FnTabFlagPy|mem.FnTabFlagArgc|mem.FnTabFlagRest)
	t.a.emit32(0x6A0A013F) // tst w9, w10
	slow = append(slow, t.a.bCond(condNE))
	t.a.emit32(0x53000000 | mem.FnTabRealmShift<<16 | (mem.FnTabRealmShift+7)<<10 | 9<<5 | 9) // ubfx w9, w9: the realm
	t.a.emit32(0x39400000 | mem.HdrRealmID<<10 | regArena<<5 | 10)                            // ldrb w10, [x1, realm]
	t.a.emit32(0x6B0A013F)                                                                    // cmp w9, w10
	slow = append(slow, t.a.bCond(condNE))
	// This, in X12 and X13.
	t.ldrAbs(12, regWindow, t.slot(base))
	t.ldrAbs(13, regWindow, t.slot(base)+payloadOff)
	if !e.Strict {
		var raw []int
		for _, k := range []uint32{value.KindObject, value.KindFunction} {
			t.a.cmpXImm(12, k)
			raw = append(raw, t.a.bCond(condEQ))
		}
		t.a.cmpXImm(12, value.KindUndefined)
		global := t.a.bCond(condEQ)
		t.a.cmpXImm(12, value.KindNull)
		slow = append(slow, t.a.bCond(condNE))
		t.a.patchBCond(global, len(t.a.buf))
		t.a.movz(12, value.KindObject, 0)
		t.ldrAbs(13, regArena, mem.HdrGlobalThisPayload)
		t.patchAll(raw)
	}
	// The frame past the top one, as mem.PushFrame writes it: X8 the old top, X11 the callee's window.
	t.ldrAbs(8, regArena, mem.HdrStackSP)
	t.a.movImm64(7, uint64(e.Frame))
	t.a.addX(7, 7, 8)
	t.ldrAbs(11, regArena, mem.HdrStackLimit)
	t.a.emit32(0xEB0B00FF) // cmp x7, x11
	slow = append(slow, t.a.bCond(condHI))
	t.strAt(7, regArena, mem.HdrStackSP)
	t.a.addX(11, 8, regArena)
	t.strWAt(8, 11, 0)
	t.a.movImm64(7, uint64((e.Frame-mem.FrameHeaderSize)/16))
	t.strWAt(7, 11, 4)
	t.a.emit32(0x91000000 | mem.FrameHeaderSize<<10 | 11<<5 | 11) // add x11, x11, #frameHeaderSize
	n := min(uint32(argc), e.Params)
	for i := range n {
		t.ldrAbs(9, regWindow, t.slot(base+2+uint16(i)))
		t.ldrAbs(10, regWindow, t.slot(base+2+uint16(i))+payloadOff)
		t.strAt(9, 11, 16*i)
		t.strAt(10, 11, 16*i+payloadOff)
	}
	if n < e.Params {
		t.a.movz(9, value.KindUndefined, 0)
		for i := n; i < e.Params; i++ {
			t.strAt(9, 11, 16*i)
			t.strAt(31, 11, 16*i+payloadOff)
		}
	}
	if e.Zero > 16*e.Params {
		// stp xzr, xzr, [x7], #16 over the window past the parameters.
		t.a.movImm64(7, uint64(16*e.Params))
		t.a.addX(7, 7, 11)
		t.a.movImm64(10, uint64((e.Zero-16*e.Params)/16))
		loop := len(t.a.buf)
		t.a.emit32(0xA8800000 | 2<<15 | 31<<10 | 7<<5 | 31)
		t.a.emit32(0xF1000400 | 10<<5 | 10) // subs x10, x10, #1
		t.a.patchBCond(t.a.bCond(condNE), loop)
	}
	// The record: the caller's frame and function, the resume's offset in the caller's code and dst;
	// then this and the function.
	t.a.emit32(0xCB000000 | regArena<<16 | regWindow<<5 | 9) // sub x9, x0, x1
	t.a.emit32(0xD1000000 | mem.FrameHeaderSize<<10 | 9<<5 | 9)
	t.a.movImm64(10, uint64(s.Self)<<32)
	t.a.emit32(0xAA0A0129) // orr x9, x9, x10
	t.a.ldrW(6, regArena, mem.HdrFnTable)
	t.a.addX(6, 6, regArena)
	t.a.movImm64(7, uint64(s.Self)<<mem.FnTabEntryShift)
	t.a.addX(7, 7, 6)
	t.a.ldrX(7, 7, mem.FnTabAddrOff)
	resume := len(t.a.buf)
	t.a.emit32(0x10000000 | 17) // adr x17, the resume
	t.a.emit32(0xCB07022E)      // sub x14, x17, x7
	t.a.movImm64(10, uint64(dst)<<32)
	t.a.emit32(0xAA0A01CE) // orr x14, x14, x10
	t.strAt(9, 11, e.Meta)
	t.strAt(14, 11, e.Meta+8)
	t.strAt(12, 11, e.Meta+16)
	t.strAt(13, 11, e.Meta+24)
	t.ldrAbs(9, regWindow, fnSlot)
	t.ldrAbs(10, regWindow, fnSlot+payloadOff)
	t.strAt(9, 11, e.Meta+32)
	t.strAt(10, 11, e.Meta+40)
	// Enter: HdrCurrent the callee's frame and function, the window and the constant pool its own.
	t.a.movImm64(9, uint64(s.Callee-1)<<32)
	t.a.emit32(0xAA090109) // orr x9, x8, x9
	t.strAt(9, regArena, mem.HdrCurrent)
	t.a.ldrW(regConsts, 15, mem.FnTabConstsOff)
	t.a.addX(regConsts, regConsts, regArena)
	t.a.emit32(0xAA0B03E0) // mov x0, x11
	t.a.ldrX(9, 15, mem.FnTabAddrOff)
	t.a.emit32(0xD61F0120) // br x9
	at := len(t.a.buf) - resume
	binary.LittleEndian.PutUint32(t.a.buf[resume:], binary.LittleEndian.Uint32(t.a.buf[resume:])|uint32(at&3)<<29|uint32(at>>2)<<5)
	t.outSlotTo(dst)
	t.edge(EdgeToNext)
	t.patchAll(slow)
}
