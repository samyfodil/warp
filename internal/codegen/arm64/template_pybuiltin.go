//go:build arm64

package arm64

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// pyBuiltinCall is the call template's arm for a builtin callee (model.KBuiltin), or a builtin type
// (model.KType) called, whose entry in the builtin kernel table (mem.HdrPyBuiltinKernels) names a
// kernel and the call's argument count, as amd64's: the kernel runs on an operand region past the
// out slot laid out as a JavaScript call's (docs/69), X3 its address and X9 the argument count from
// bit 32. A kernel that declines returns to the handoff past its return: the call handed off with
// nothing changed. One that answers leaves its answer in the out slot, which is counted one
// reference more (a dead object hands off as a decline does) and the entry's count of answered
// calls one more. Any other callee goes on to fn, the jump it returns with that, the jump to the
// rest of the call (pyBuiltinTail), and typed, where a class's call whose plan has no __init__ comes
// in with X16 the table's word and X11 object's type id: object's entry, whose kernel makes its
// instance. A bound method of the host functions' builtin (mem.PyBKHost) goes to hostAt.
func (t *tmpl) pyBuiltinCall(method bool, b, c uint16, hostAt int, s *pySlow) (fn, tail, typed, entry int) {
	if !method {
		t.a.movImm64(3, 0) // not bound
	}
	sb := t.slot(b)
	t.ldrAbs(9, regWindow, sb)
	t.ldrAbs(11, regWindow, sb+payloadOff) // x11: the builtin's id
	t.ldrAbs(16, regArena, mem.HdrPyBuiltinKernels)
	t.a.cmpXImm(9, uint32(model.KBuiltin))
	builtin := t.a.bCond(condEQ)
	t.a.cmpXImm(9, uint32(model.KType))
	fn = t.a.bCond(condNE)
	typed = len(t.a.buf)
	t.a.emit32(0x2A1003F1)                       // mov w17, w16
	t.a.addX(17, regArena, 17)                   // add x17, x1, x17
	t.a.emit32(0xB85F8000 | 17<<5 | 17)          // ldur w17, [x17, #-8]: the builtins' count
	t.a.emit32(0x8B000000 | 17<<16 | 11<<5 | 11) // add x11, x11, x17: the type's entry
	t.a.patchBCond(builtin, len(t.a.buf))
	entry = len(t.a.buf)
	t.a.emit32(0xD340FC00 | 32<<16 | 16<<5 | 17) // lsr x17, x16, #32: the entries
	t.a.emit32(0xEB00001F | 17<<16 | 11<<5)      // cmp x11, x17
	s.conds = append(s.conds, t.a.bCond(condHS))
	t.a.emit32(0x2A0003E0 | 16<<16 | 16)                // mov w16, w16
	t.a.addX(16, regArena, 16)                          // add x16, x1, x16
	t.a.emit32(0x8B000000 | 11<<16 | 3<<10 | 16<<5 | 4) // add x4, x16, x11, lsl #3: the entry
	t.ldrWAt(12, 4, 0)
	if hostAt >= 0 {
		at := len(t.a.buf)
		t.a.emit32(0x37000000 | 25<<19 | 12) // tbnz w12, #25: mem.PyBKHost
		t.a.patchTbz(at, hostAt)
	}
	t.a.emit32(0x12003C00 | 12<<5 | 13) // and w13, w12, #0xffff: the kernel
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x34000000 | 13) // cbz w13

	// X14: the first argument's address, X15 the arguments.
	t.a.movImm64(14, uint64(t.slot(b+1)))
	t.a.movImm64(15, uint64(c))
	if method {
		t.ldrAbs(9, regWindow, t.slot(b+1))
		bound := len(t.a.buf)
		t.a.emit32(0xB5000000 | 9) // cbnz x9: self
		t.a.movImm64(14, uint64(t.slot(b+2)))
		t.a.movImm64(15, uint64(c-1))
		t.a.patchCbz(bound, len(t.a.buf))
	}
	t.a.addX(14, regWindow, 14)
	var boundRecv []int
	if !method {
		// Bound: self is the receiver when the entry takes one, else the first argument (X3 2).
		plain := len(t.a.buf)
		t.a.emit32(0xB4000000 | 3) // cbz x3: not bound
		withRecv := len(t.a.buf)
		t.a.emit32(0x37000000 | 24<<19 | 12) // tbnz w12, #24: a receiver
		t.a.emit32(0x91000400 | 15<<5 | 15)  // add x15, x15, #1
		t.a.movImm64(3, 2)
		t.a.emit32(0x6F00E400) // movi v0.2d, #0: unbound
		boundRecv = append(boundRecv, t.a.bUncond())
		t.a.patchTbz(withRecv, len(t.a.buf))
		t.pyMethodFieldQ(b, 1, 10)
		boundRecv = append(boundRecv, t.a.bUncond())
		t.a.patchCbz(plain, len(t.a.buf))
	}
	norecv := len(t.a.buf)
	t.a.emit32(0x36000000 | 24<<19 | 12) // tbz w12, #24: no receiver
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0xB4000000 | 15)         // cbz x15
	t.a.emit32(0x3CC10400 | 14<<5)      // ldr q0, [x14], #16
	t.a.emit32(0xD1000400 | 15<<5 | 15) // sub x15, x15, #1
	recv := t.a.bUncond()
	t.a.patchTbz(norecv, len(t.a.buf))
	t.a.emit32(0x6F00E400) // movi v0.2d, #0: unbound
	t.a.patchBUncond(recv, len(t.a.buf))
	for _, j := range boundRecv {
		t.a.patchBUncond(j, len(t.a.buf))
	}
	t.a.emit32(0x53105C00 | 12<<5 | 10) // ubfx w10, w12, #16, #8: the count the kernel takes
	t.a.cmpXImm(10, mem.PyBKAnyArgc)
	anyc := t.a.bCond(condEQ)
	t.a.emit32(0xEB00001F | 15<<16 | 10<<5) // cmp x10, x15
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.patchBCond(anyc, len(t.a.buf))

	// X16: the operand region, past the out slot; it must end within the stack.
	t.ldrAbs(16, regArena, mem.HdrStackSP)
	t.a.emit32(0x91000000 | (mem.FrameHeaderSize+32)<<10 | 16<<5 | 16) // add x16, x16, #past the out slot and the entry
	t.a.emit32(0x8B000000 | 15<<16 | 4<<10 | 16<<5 | 17)               // add x17, x16, x15, lsl #4
	t.a.emit32(0x91000000 | 32<<10 | 17<<5 | 17)                       // add x17, x17, #32
	t.ldrAbs(10, regArena, mem.HdrStackLimit)
	t.a.emit32(0xEB00001F | 10<<16 | 17<<5) // cmp x17, x10
	s.conds = append(s.conds, t.a.bCond(condHI))
	t.a.addX(16, regArena, 16)
	t.a.emit32(0xF81F0000 | 16<<5 | 4)                // stur x4, [x16, #-16]: the entry
	t.a.emit32(0x3D800000 | 16<<5)                    // str q0, [x16]: the receiver
	t.a.emit32(0x3DC00000 | sb/16<<10 | regWindow<<5) // ldr q0, [x0, b]
	if !method {
		plain := len(t.a.buf)
		t.a.emit32(0xB4000000 | 3) // cbz x3: not bound
		t.pyMethodFieldQ(b, 0, 10)
		t.a.patchCbz(plain, len(t.a.buf))
	}
	t.a.emit32(0x3D800000 | 1<<10 | 16<<5)       // str q0, [x16, #16]: the callee
	t.a.emit32(0x91000000 | 32<<10 | 16<<5 | 17) // add x17, x16, #32
	t.a.emit32(0xAA0F03EA)                       // mov x10, x15
	if !method {
		t.a.cmpXImm(3, 2) // self the first argument
		notFirst := t.a.bCond(condNE)
		t.pyMethodFieldQ(b, 1, 7)
		t.a.emit32(0x3C810400 | 17<<5)      // str q0, [x17], #16
		t.a.emit32(0xD1000400 | 10<<5 | 10) // sub x10, x10, #1
		t.a.patchBCond(notFirst, len(t.a.buf))
	}
	loop := len(t.a.buf)
	done := len(t.a.buf)
	t.a.emit32(0xB4000000 | 10)         // cbz x10
	t.a.emit32(0x3CC10400 | 14<<5)      // ldr q0, [x14], #16
	t.a.emit32(0x3C810400 | 17<<5)      // str q0, [x17], #16
	t.a.emit32(0xD1000400 | 10<<5 | 10) // sub x10, x10, #1
	t.a.patchBUncond(t.a.bUncond(), loop)
	t.a.patchCbz(done, len(t.a.buf))
	t.a.emit32(0xAA1003E3) // mov x3, x16
	t.a.emit32(0xD3607DE9) // lsl x9, x15, #32
	t.ldrAbs(16, regArena, mem.HdrJitCore)
	t.a.emit32(0x51000400 | 13<<5 | 13)          // sub w13, w13, #1
	t.a.emit32(0xF8607800 | 13<<16 | 16<<5 | 16) // ldr x16, [x16, x13, lsl #3]: the kernel
	t.a.emit32(0x10000000 | 2<<5 | 17)           // adr x17, the B two instructions on
	t.a.emit32(0xD61F0000 | 16<<5)               // br x16
	answered := t.a.bUncond()
	t.handoff()
	t.a.patchBUncond(answered, len(t.a.buf))

	// The answer, X7 its kind and X8 its payload.
	t.ldrAbs(9, regArena, mem.HdrStackSP)
	t.a.addX(9, regArena, 9)
	t.ldrAbs(7, 9, mem.FrameHeaderSize)
	t.ldrAbs(8, 9, mem.FrameHeaderSize+payloadOff)
	t.a.cmpXImm(7, value.KindMissing)
	s.conds = append(s.conds, t.a.bCond(condEQ))
	t.pyIncRef(7, 8, s)
	t.ldrAbs(16, 9, mem.FrameHeaderSize+16) // x16: the entry
	t.ldrWAt(10, 16, mem.PyBKHitsOff)
	t.a.emit32(0x11000400 | 10<<5 | 10) // add w10, w10, #1
	t.strWAt(10, 16, mem.PyBKHitsOff)
	return fn, t.a.bUncond(), typed, entry
}

// pyLetResult stands in the list of references a builtin call lets go of for the answer itself, in
// the out slot, of a call whose destination dies.
const pyLetResult = 0xFFFF

// pyBuiltinTail is the rest of a call a builtin's kernel answered, as amd64's: the callee's and the
// arguments' registers let go of and unbound, the destination's old value let go of and the answer
// moved there, then the deaths. Each reference is let go of only while its object stays counted at
// least once; one that would reach zero gives back the ones let go of before it and leaves the rest
// to Go, the call done (finishCall).
func (t *tmpl) pyBuiltinTail(a, b, c uint16) {
	lets := make([]uint16, 0, int(c)+2+len(t.deaths))
	for i := range c + 1 {
		lets = append(lets, b+i)
	}
	lets = append(lets, a)
	aDies := slices.Contains(t.deaths, a)
	for _, r := range t.deaths {
		if (r < b || r > b+c) && r != a {
			lets = append(lets, r)
		}
	}
	if aDies {
		lets = append(lets, pyLetResult)
	}
	undo := make([]int, len(lets))
	for i, r := range lets {
		var none pySlow
		if r == pyLetResult {
			t.ldrAbs(9, regArena, mem.HdrStackSP)
			t.a.addX(9, regArena, 9)
			t.ldrAbs(7, 9, mem.FrameHeaderSize)
			t.ldrAbs(8, 9, mem.FrameHeaderSize+payloadOff)
		} else {
			t.ldrAbs(7, regWindow, t.slot(r))
			t.ldrAbs(8, regWindow, t.slot(r)+payloadOff)
		}
		t.pyCounted(7, 8, &none)
		t.pyCountWord(8)
		t.a.emit32(0xF278019F) // tst x12, #pyRCImmortal
		none.conds = append(none.conds, t.a.bCond(condNE))
		t.a.emit32(0xF140001F | 2*pyRCOne>>12<<10 | 12<<5) // cmp x12, #2*pyRCOne
		undo[i] = t.a.bCond(condLO)
		t.a.emit32(0xD1400000 | pyRCOne>>12<<10 | 12<<5 | 12) // sub x12, x12, #pyRCOne
		t.a.emit32(0xF8206800 | 10<<16 | regArena<<5 | 12)    // str x12, [x1, x10]
		t.pyLand(&none)
	}
	for i := range c + 1 {
		t.strX(31, t.slot(b+i))
		t.strX(31, t.slot(b+i)+payloadOff)
	}
	t.ldrAbs(9, regArena, mem.HdrStackSP)
	t.a.addX(9, regArena, 9)
	t.a.emit32(0x3CC00000 | uint32(mem.FrameHeaderSize)<<12 | 9<<5) // ldur q0, [x9, frameHeaderSize]
	if !aDies {
		t.a.emit32(0x3D800000 | t.slot(a)/16<<10 | regWindow<<5) // str q0, [x0, a]
	}
	for _, r := range t.deaths {
		t.strX(31, t.slot(r))
		t.strX(31, t.slot(r)+payloadOff)
	}
	t.edge(EdgeToNext)
	for i := len(lets) - 1; i >= 0; i-- {
		t.a.patchBCond(undo[i], len(t.a.buf))
		if i == 0 {
			break
		}
		r := lets[i-1]
		if r == pyLetResult {
			t.ldrAbs(9, regArena, mem.HdrStackSP)
			t.a.addX(9, regArena, 9)
			t.ldrAbs(7, 9, mem.FrameHeaderSize)
			t.ldrAbs(8, 9, mem.FrameHeaderSize+payloadOff)
		} else {
			t.ldrAbs(7, regWindow, t.slot(r))
			t.ldrAbs(8, regWindow, t.slot(r)+payloadOff)
		}
		t.pyIncRefLive(7, 8)
	}
	t.handoff()
}

// pyMethodFieldQ loads into Q0 field i of the bound method record (model.RecMethod) in slot b: 0 its
// function, 1 its self. It uses register r.
func (t *tmpl) pyMethodFieldQ(b uint16, i uint32, r byte) {
	t.ldrWAt(r, regWindow, t.slot(b)+payloadOff)
	t.a.addX(r, regArena, r)
	t.a.emit32(0x3CC00000 | pyMethodField(i)<<12 | uint32(r)<<5) // ldur q0, [r, #field i]| pyMethodField(i)<<12 | 10<<5) // ldur q0, [x10, #field i]
}

// pyMethodField is the offset in a bound method's record of field i's kind.
func pyMethodField(i uint32) uint32 {
	return mem.CellHeaderSize + value.ElemSlotsOff + (i+1)*mem.SlotSize
}
