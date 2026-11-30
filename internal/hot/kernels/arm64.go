package kernels

import (
	"encoding/binary"
	"fmt"
	"math/bits"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
)

// The arm64 builtin kernel convention (jitcore/hand_arm64.s): R1 the arena, R0 the window, R3 the
// operand region's address, R9 the ops (the argument count in bits 32..47), R17 the return address
// with the handoff 4 bytes past it. A kernel may use R3-R15 and F0-F7; it keeps R3 (the region) and uses R14
// and R15 as its scratch registers.
const (
	a64Arena = 1
	a64Reg   = 3
	a64Ops   = 9
	a64S1    = 14
	a64S2    = 15
	a64Ret   = 17
	a64ZR    = 31
)

type arm64 struct {
	buf    []byte
	labels []int
	fix    []a64fix
	// s1base is the register whose arena address S1 holds (S1 = arena + it), -1 for none: loads
	// and stores at other displacements from the same base reuse it. A label, or any instruction
	// whose bits 0-4 name S1 or that register, forgets it.
	s1base int
}

type a64fix struct {
	at, label int
	cond      bool // B.cond (imm19 at bit 5), else B (imm26)
}

func (a *arm64) regs() []int  { return []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13} }
func (a *arm64) scratch() int { return a64S1 }
func (a *arm64) temps() []int { return []int{12, 13} }

// The spill slots are F0-F7, then the header's spill words (mem.HdrKernelSpill): template
// code keeps no value in a register across an instruction and Go saves no floating-point register
// across a call into machine code.
func (a *arm64) slots() int {
	return a64FPSlots + mem.KernelSpillWords - 1
}

// a64FMAKeep is the last spill word's scaled offset in the arena: fma keeps f.a there.
const a64FMAKeep = (mem.HdrKernelSpill + 8*(mem.KernelSpillWords-1)) / 8

const a64FPSlots = 8

// fromSlot loads dst from a slot: an FP register or a spill word.
func (a *arm64) fromSlot(dst, slot int) {
	if slot < a64FPSlots {
		a.w(0x9E660000 | r(slot)<<5 | r(dst)) // fmov dst, dslot
		return
	}
	a.w(ldst(true, 8) | a64SpillWord(slot)<<10 | r(a64Arena)<<5 | r(dst)) // ldr dst, [arena, #word]
}

// toSlot stores src to a slot.
func (a *arm64) toSlot(slot, src int) {
	if slot < a64FPSlots {
		a.w(0x9E670000 | r(src)<<5 | r(slot)) // fmov dslot, src
		return
	}
	a.w(ldst(false, 8) | a64SpillWord(slot)<<10 | r(a64Arena)<<5 | r(src)) // str src, [arena, #word]
}

// a64SpillWord is spill slot slot's word's scaled offset in the arena.
func a64SpillWord(slot int) uint32 { return uint32((mem.HdrKernelSpill + 8*(slot-a64FPSlots)) / 8) }

// conv converts x to dst through the FP register of slot f, which keep saves in S2 around it.
func (a *arm64) conv(op tier2.Op, dst, x, f int, keep bool) {
	if keep {
		a.w(0x9E660000 | r(f)<<5 | r(a64S2)) // fmov s2, df
	}
	if op == tier2.OpKI2F {
		a.w(0x9E620000 | r(x)<<5 | r(f))   // scvtf df, x
		a.w(0x9E660000 | r(f)<<5 | r(dst)) // fmov dst, df
	} else {
		a.w(0x9E670000 | r(x)<<5 | r(f))   // fmov df, x
		a.w(0x9E780000 | r(f)<<5 | r(dst)) // fcvtzs dst, df
	}
	if keep {
		a.w(0x9E670000 | r(a64S2)<<5 | r(f)) // fmov df, s2
	}
}

func (a *arm64) floatSlots() int { return a64FPSlots }

var a64FOp = map[tier2.Op]uint32{tier2.OpKFMul: 0x1E600800, tier2.OpKFDiv: 0x1E601800, tier2.OpKFAdd: 0x1E602800, tier2.OpKFSub: 0x1E603800}

// fload puts x in FP register f.a and y in f.b, keeping theirs in S2 and S1 (fdone restores them).
func (a *arm64) fload(x, y int, two bool, f fregs) {
	if f.keepA {
		a.w(0x9E660000 | r(f.a)<<5 | r(a64S2)) // fmov s2, da
	}
	if two && f.keepB {
		a.w(0x9E660000 | r(f.b)<<5 | r(a64S1)) // fmov s1, db
	}
	a.w(0x9E670000 | r(x)<<5 | r(f.a)) // fmov da, x
	if two {
		a.w(0x9E670000 | r(y)<<5 | r(f.b)) // fmov db, y
	}
}

func (a *arm64) fdone(two bool, f fregs) {
	if f.keepA {
		a.w(0x9E670000 | r(a64S2)<<5 | r(f.a)) // fmov da, s2
	}
	if two && f.keepB {
		a.w(0x9E670000 | r(a64S1)<<5 | r(f.b)) // fmov db, s1
	}
}

func (a *arm64) fop(op tier2.Op, dst, x, y int, f fregs) {
	two := op != tier2.OpKFSqrt
	a.fload(x, y, two, f)
	if two {
		a.w(a64FOp[op] | r(f.b)<<16 | r(f.a)<<5 | r(f.a)) // op da, da, db
	} else {
		a.w(0x1E61C000 | r(f.a)<<5 | r(f.a)) // fsqrt da, da
	}
	a.w(0x9E660000 | r(f.a)<<5 | r(dst)) // fmov dst, da
	a.fdone(two, f)
}

// fma is fmadd with z in f.c: it keeps f.c in S2 and, once z (which may be in S1) is in f.c, f.b
// in S1, and f.a in a spill word.
func (a *arm64) fma(dst, x, y, z int, f fregs) {
	if f.keepC {
		a.w(0x9E660000 | r(f.c)<<5 | r(a64S2)) // fmov s2, dc
	}
	a.w(0x9E670000 | r(z)<<5 | r(f.c)) // fmov dc, z
	if f.keepB {
		a.w(0x9E660000 | r(f.b)<<5 | r(a64S1)) // fmov s1, db
	}
	if f.keepA {
		a.w(0xFD000000 | a64FMAKeep<<10 | r(a64Arena)<<5 | r(f.a)) // str da, [arena, #keep]
	}
	a.w(0x9E670000 | r(x)<<5 | r(f.a))                             // fmov da, x
	a.w(0x9E670000 | r(y)<<5 | r(f.b))                             // fmov db, y
	a.w(0x1F400000 | r(f.b)<<16 | r(f.c)<<10 | r(f.a)<<5 | r(f.a)) // fmadd da, da, db, dc
	a.w(0x9E660000 | r(f.a)<<5 | r(dst))                           // fmov dst, da
	if f.keepA {
		a.w(0xFD400000 | a64FMAKeep<<10 | r(a64Arena)<<5 | r(f.a)) // ldr da, [arena, #keep]
	}
	if f.keepB {
		a.w(0x9E670000 | r(a64S1)<<5 | r(f.b)) // fmov db, s1
	}
	if f.keepC {
		a.w(0x9E670000 | r(a64S2)<<5 | r(f.c)) // fmov dc, s2
	}
}

// a64FCC are the conditions after fcmp: unordered sets C and V, so MI, LS and EQ fail on it.
var a64FCC = map[tier2.Op]uint32{
	tier2.OpKFEq: 0, tier2.OpKFNe: 1, tier2.OpKFLt: 4, tier2.OpKFNlt: 5, tier2.OpKFNle: 8, tier2.OpKFLe: 9,
}

func (a *arm64) fbranch(op tier2.Op, x, y int, f fregs, l int) {
	a.fload(x, y, true, f)
	a.w(0x1E602000 | r(f.b)<<16 | r(f.a)<<5) // fcmp da, db
	a.fdone(true, f)
	a.fix = append(a.fix, a64fix{len(a.buf), l, true})
	a.w(0x54000000 | a64FCC[op])
}

func (a *arm64) extra() []int   { return nil }
func (a *arm64) useExtra([]int) {}
func (a *arm64) prologue()      {}

func (a *arm64) w(x uint32) {
	if d := int(x & 31); d == a64S1 || d == a.s1base {
		a.s1base = -1
	}
	a.buf = binary.LittleEndian.AppendUint32(a.buf, x)
}

func (a *arm64) label() int {
	a.labels = append(a.labels, -1)
	return len(a.labels) - 1
}

func (a *arm64) bind(l int) {
	a.labels[l] = len(a.buf)
	a.s1base = -1
}

func (a *arm64) code() ([]byte, error) {
	for _, f := range a.fix {
		to := a.labels[f.label]
		if to < 0 {
			return nil, fmt.Errorf("arm64: label %d never bound", f.label)
		}
		off := (to - f.at) / 4
		x := binary.LittleEndian.Uint32(a.buf[f.at:])
		if f.cond {
			if off < -(1<<18) || off >= 1<<18 {
				return nil, fmt.Errorf("arm64: branch out of range")
			}
			x |= uint32(off&(1<<19-1)) << 5
		} else {
			x |= uint32(off & (1<<26 - 1))
		}
		binary.LittleEndian.PutUint32(a.buf[f.at:], x)
	}
	return a.buf, nil
}

func r(n int) uint32 { return uint32(n) }

func (a *arm64) mov(dst, src int) {
	if dst != src {
		a.w(0xAA0003E0 | r(src)<<16 | r(dst)) // orr dst, xzr, src
	}
}

func (a *arm64) movConst(dst int, c uint64) {
	ones := 0
	zeros := 0
	for hw := 0; hw < 4; hw++ {
		switch uint16(c >> (16 * hw)) {
		case 0xFFFF:
			ones++
		case 0:
			zeros++
		}
	}
	if ones > zeros {
		first := true
		for hw := 0; hw < 4; hw++ {
			h := uint16(c >> (16 * hw))
			if h == 0xFFFF {
				continue
			}
			if first {
				a.w(0x92800000 | uint32(hw)<<21 | uint32(^h)<<5 | r(dst)) // movn
				first = false
			} else {
				a.w(0xF2800000 | uint32(hw)<<21 | uint32(h)<<5 | r(dst)) // movk
			}
		}
		if first {
			a.w(0x92800000 | r(dst)) // movn dst, #0: all ones
		}
		return
	}
	first := true
	for hw := 0; hw < 4; hw++ {
		h := uint16(c >> (16 * hw))
		if h == 0 {
			continue
		}
		if first {
			a.w(0xD2800000 | uint32(hw)<<21 | uint32(h)<<5 | r(dst)) // movz
			first = false
		} else {
			a.w(0xF2800000 | uint32(hw)<<21 | uint32(h)<<5 | r(dst)) // movk
		}
	}
	if first {
		a.w(0xD2800000 | r(dst))
	}
}

// reg is x in a register: its own, the zero register for 0, else s made from the constant.
func (a *arm64) reg(x operand, s int) int {
	if !x.konst {
		return x.reg
	}
	if x.c == 0 {
		return a64ZR
	}
	a.movConst(s, x.c)
	return s
}

func (a *arm64) argc(dst int) {
	a.w(0xD3400000 | 32<<16 | 47<<10 | r(a64Ops)<<5 | r(dst)) // ubfx dst, r9, #32, #16
}

// ldst is the unsigned-offset load or store op of width, its offset scaled by width.
func ldst(load bool, width int) uint32 {
	if load {
		return map[int]uint32{1: 0x39400000, 2: 0x79400000, 4: 0xB9400000, 8: 0xF9400000}[width]
	}
	return map[int]uint32{1: 0x39000000, 2: 0x79000000, 4: 0xB9000000, 8: 0xF9000000}[width]
}

func (a *arm64) argPair(dst int, pair int64, payload bool) {
	off := pair * 16
	if payload {
		off += 8
	}
	a.w(ldst(true, 8) | uint32(off/8)<<10 | r(a64Reg)<<5 | r(dst))
}

// argAt is [R3 + 16*i + 32 (+8)], the address made in S1.
func (a *arm64) argAt(dst, i int, payload bool) {
	off := uint32(32)
	if payload {
		off += 8
	}
	a.w(0x8B000000 | r(i)<<16 | 4<<10 | r(a64Reg)<<5 | r(a64S1)) // add s1, x3, i, lsl #4
	a.w(ldst(true, 8) | off/8<<10 | r(a64S1)<<5 | r(dst))        // ldr dst, [s1, #off]
}

func scaledOK(off int64, width int) bool {
	return off >= 0 && off%int64(width) == 0 && off/int64(width) < 4096
}

// addr leaves the arena address base+disp in a base register and an offset the width's unsigned
// form encodes, using only S1.
func (a *arm64) addr(base operand, disp int32, width int) (rn int, off int64) {
	if base.konst {
		v := int64(base.c) + int64(disp)
		if scaledOK(v, width) {
			return a64Arena, v
		}
		a.movConst(a64S1, uint64(v))
		a.w(0x8B000000 | r(a64Arena)<<16 | r(a64S1)<<5 | r(a64S1)) // add s1, s1, arena
		return a64S1, 0
	}
	if scaledOK(int64(disp), width) {
		if a.s1base != base.reg {
			a.w(0x8B000000 | r(base.reg)<<16 | r(a64Arena)<<5 | r(a64S1)) // add s1, arena, base
			a.s1base = base.reg
		}
		return a64S1, int64(disp)
	}
	a.movConst(a64S1, uint64(int64(disp)))
	a.w(0x8B000000 | r(base.reg)<<16 | r(a64S1)<<5 | r(a64S1)) // add s1, s1, base
	a.w(0x8B000000 | r(a64Arena)<<16 | r(a64S1)<<5 | r(a64S1)) // add s1, s1, arena
	return a64S1, 0
}

// ldstReg is the register-offset load or store op of width: [arena, base].
func ldstReg(load bool, width int) uint32 {
	if load {
		return map[int]uint32{1: 0x38606800, 2: 0x78606800, 4: 0xB8606800, 8: 0xF8606800}[width]
	}
	return map[int]uint32{1: 0x38206800, 2: 0x78206800, 4: 0xB8206800, 8: 0xF8206800}[width]
}

func (a *arm64) load(width, dst int, base operand, disp int32) {
	if !base.konst && disp == 0 {
		a.w(ldstReg(true, width) | r(base.reg)<<16 | r(a64Arena)<<5 | r(dst))
		return
	}
	rn, off := a.addr(base, disp, width)
	a.w(ldst(true, width) | uint32(off/int64(width))<<10 | r(rn)<<5 | r(dst))
}

func (a *arm64) store(width int, base operand, disp int32, x operand) {
	xr := a.reg(x, a64S2)
	if !base.konst && disp == 0 {
		a.w(ldstReg(false, width) | r(base.reg)<<16 | r(a64Arena)<<5 | r(xr))
		return
	}
	rn, off := a.addr(base, disp, width)
	a.w(ldst(false, width) | uint32(off/int64(width))<<10 | r(rn)<<5 | r(xr))
}

var a64ALU = map[tier2.Op]uint32{
	tier2.OpKAdd: 0x8B000000, tier2.OpKSub: 0xCB000000, tier2.OpKAnd: 0x8A000000, tier2.OpKOr: 0xAA000000,
	tier2.OpKXor: 0xCA000000, tier2.OpKMul: 0x9B007C00, tier2.OpKMul32: 0x1B007C00,
}

func (a *arm64) alu(op tier2.Op, dst int, x, y operand) {
	if x.konst && commutes(op) {
		x, y = y, x
	}
	if !x.konst && y.konst && (op == tier2.OpKAdd || op == tier2.OpKSub) {
		c := int64(y.c)
		if op == tier2.OpKSub {
			c = -c
		}
		switch {
		case c >= 0 && c < 4096:
			a.w(0x91000000 | uint32(c)<<10 | r(x.reg)<<5 | r(dst)) // add dst, x, #c
			return
		case c < 0 && c > -4096:
			a.w(0xD1000000 | uint32(-c)<<10 | r(x.reg)<<5 | r(dst)) // sub dst, x, #-c
			return
		}
	}
	if base, ok := a64Logic[op]; ok && !x.konst && y.konst {
		if imm, ok := bitmaskImm(y.c); ok {
			a.w(base | imm<<10 | r(x.reg)<<5 | r(dst)) // and/orr/eor dst, x, #c
			return
		}
	}
	xr := a.reg(x, a64S1)
	yr := a.reg(y, a64S2)
	switch op {
	case tier2.OpKDivU:
		a.w(0x9AC00800 | r(yr)<<16 | r(xr)<<5 | r(dst)) // udiv dst, x, y
	case tier2.OpKRemU:
		q := dst
		if q == xr || q == yr {
			q = a64S1
			if xr == a64S1 || yr == a64S1 {
				q = a64S2
			}
		}
		a.w(0x9AC00800 | r(yr)<<16 | r(xr)<<5 | r(q))              // udiv q, x, y
		a.w(0x9B008000 | r(yr)<<16 | r(xr)<<10 | r(q)<<5 | r(dst)) // msub dst, q, y, x
	default:
		a.w(a64ALU[op] | r(yr)<<16 | r(xr)<<5 | r(dst))
	}
}

// a64Logic is the immediate form of the logical ops, the bitmask (N:immr:imms) at bit 10.
var a64Logic = map[tier2.Op]uint32{tier2.OpKAnd: 0x92000000, tier2.OpKOr: 0xB2000000, tier2.OpKXor: 0xD2000000}

// bitmaskImm encodes c as a logical immediate, N:immr:imms (13 bits): a rotated run of ones repeated
// in elements of 2, 4, ..., 64 bits. All zeros and all ones have no encoding.
func bitmaskImm(c uint64) (uint32, bool) {
	if c == 0 || c == ^uint64(0) {
		return 0, false
	}
	size := uint(64)
	for size > 2 {
		h := size / 2
		mask := uint64(1)<<h - 1
		if c&mask != c>>h&mask {
			break
		}
		size = h
	}
	mask := ^uint64(0) >> (64 - size)
	e := c & mask
	// Rotate e right until its ones are a run at the bottom: rot is how far.
	ones := bits.OnesCount64(e)
	run := uint64(1)<<ones - 1
	for rot := uint(0); rot < size; rot++ {
		v := (e>>rot | e<<(size-rot)) & mask
		if v == run {
			immr := (size - rot) % size
			imms := (^(size*2 - 1) & 0x3F) | uint(ones-1)
			n := uint32(0)
			if size == 64 {
				n = 1
			}
			return n<<12 | uint32(immr)<<6 | uint32(imms&0x3F), true
		}
	}
	return 0, false
}

func (a *arm64) shift(op tier2.Op, dst, x int, n uint8) {
	s := uint32(n & 63)
	switch op {
	case tier2.OpKShl:
		a.w(0xD3400000 | ((64-s)&63)<<16 | (63-s)<<10 | r(x)<<5 | r(dst)) // lsl
	case tier2.OpKShrU:
		a.w(0xD3400000 | s<<16 | 63<<10 | r(x)<<5 | r(dst)) // lsr
	default:
		a.w(0x93400000 | s<<16 | 63<<10 | r(x)<<5 | r(dst)) // asr
	}
}

func (a *arm64) cheap(c uint64) bool { return c < 4096 || -c < 4096 }

func (a *arm64) zext32(dst, x int) { a.w(0x2A0003E0 | r(x)<<16 | r(dst)) } // mov wdst, wx

func (a *arm64) not(dst, x int) {
	a.w(0xAA2003E0 | r(x)<<16 | r(dst)) // orn dst, xzr, x
}

var a64CC = map[tier2.Op]uint32{
	tier2.OpKEq: 0, tier2.OpKNe: 1, tier2.OpKGeU: 2, tier2.OpKLtU: 3, tier2.OpKGtU: 8, tier2.OpKLeU: 9,
	tier2.OpKGe: 10, tier2.OpKLt: 11, tier2.OpKGt: 12, tier2.OpKLe: 13,
}

func (a *arm64) branch(op tier2.Op, x, y operand, l int) {
	if x.konst {
		x, y, op = y, x, swapped(op)
	}
	if y.konst && y.c == 0 && (op == tier2.OpKEq || op == tier2.OpKNe) {
		a.fix = append(a.fix, a64fix{len(a.buf), l, true})
		if op == tier2.OpKEq {
			a.w(0xB4000000 | r(x.reg)) // cbz
		} else {
			a.w(0xB5000000 | r(x.reg)) // cbnz
		}
		return
	}
	c := int64(y.c)
	switch {
	case y.konst && c >= 0 && c < 4096:
		a.w(0xF100001F | uint32(c)<<10 | r(x.reg)<<5) // cmp x, #c
	case y.konst && c < 0 && c > -4096:
		a.w(0xB100001F | uint32(-c)<<10 | r(x.reg)<<5) // cmn x, #-c
	default:
		yr := a.reg(y, a64S2)
		a.w(0xEB00001F | r(yr)<<16 | r(x.reg)<<5) // cmp x, y
	}
	a.fix = append(a.fix, a64fix{len(a.buf), l, true})
	a.w(0x54000000 | a64CC[op])
}

func (a *arm64) jump(l int) {
	a.fix = append(a.fix, a64fix{len(a.buf), l, false})
	a.w(0x14000000)
}

// answer writes the pair to out slot 0 (arena + [arena+HdrStackSP] + FrameHeaderSize) and returns.
func (a *arm64) answer(kind, payload operand) {
	a.w(ldst(true, 8) | uint32(mem.HdrStackSP/8)<<10 | r(a64Arena)<<5 | r(a64S1)) // ldr s1, [arena, #HdrStackSP]
	a.w(0x8B000000 | r(a64Arena)<<16 | r(a64S1)<<5 | r(a64S1))                    // add s1, s1, arena
	a.w(0x91000000 | uint32(mem.FrameHeaderSize)<<10 | r(a64S1)<<5 | r(a64S1))    // add s1, s1, #FrameHeader
	a.w(ldst(false, 8) | r(a64S1)<<5 | r(a.reg(kind, a64S2)))
	a.w(ldst(false, 8) | 1<<10 | r(a64S1)<<5 | r(a.reg(payload, a64S2)))
	a.w(0xD61F0000 | r(a64Ret)<<5) // br x17
}

func (a *arm64) decline() {
	a.w(0x91000000 | 4<<10 | r(a64Ret)<<5 | r(a64Ret)) // add x17, x17, #4
	a.w(0xD61F0000 | r(a64Ret)<<5)                     // br x17
}
