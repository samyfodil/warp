package kernels

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
)

// The amd64 builtin kernel convention (jitcore/hand_amd64.s): SI the arena, DI the window, R8
// the operand region's displacement in it, CX the ops (the argument count in bits 32..47), R11 the
// return address with the handoff HandoffLen bytes before it. A kernel may use AX, BX, CX, R8-R10,
// R12 and R13; it keeps R8 (the region) and uses R13 as its scratch.
const (
	x86AX  = 0
	x86CX  = 1
	x86DX  = 2
	x86BX  = 3
	x86SI  = 6
	x86DI  = 7
	x86R8  = 8
	x86R9  = 9
	x86R10 = 10
	x86R11 = 11
	x86R12 = 12
	x86R13 = 13
	x86R14 = 14
	x86R15 = 15

	// amd64HandoffLen is jitcore.HandoffLen on amd64 (checked by a test there).
	amd64HandoffLen = 11
)

type amd64 struct {
	buf    []byte
	labels []int
	fix    []x86fix
	// extras is whether the kernel may use the extra registers, which then keep X4-X7 (extraXMM);
	// saved are those it uses, kept there from the entry to every way out.
	extras bool
	saved  []int
	// zf is the register whose zero test ZF holds while the code ends at zfEnd: an add, sub, and,
	// or or xor that wrote it was the last instruction.
	zf, zfEnd int
}

type x86fix struct{ at, label int } // a rel32 at at, relative to at+4

func (a *amd64) regs() []int  { return []int{x86AX, x86BX, x86CX, x86R9, x86R10, x86R12} }
func (a *amd64) scratch() int { return x86R13 }
func (a *amd64) temps() []int { return []int{x86R10, x86R12} }

// The spill slots are X0-X7, which the builtin kernels may use, X4-X7 keeping the extra registers
// when the kernel may use them, then the header's spill words (mem.HdrKernelSpill) but the last two,
// which keep AX and DX around a division.
func (a *amd64) slots() int {
	return a.xmmSlots() + mem.KernelSpillWords - 2
}

// divKeep is the displacement of the spill word that keeps AX around a division, DX's the next.
const divKeep = mem.HdrKernelSpill + 8*(mem.KernelSpillWords-2)

func (a *amd64) xmmSlots() int {
	if a.extras {
		return 4
	}
	return 8
}

// conv converts x to dst through the XMM register of slot f, which keep saves in the scratch
// register around it.
func (a *amd64) conv(op tier2.Op, dst, x, f int, keep bool) {
	if keep {
		a.fromXMM(x86R13, f)
	}
	if op == tier2.OpKI2F {
		a.emit(0xF2, rex(true, f, 0, x), 0x0F, 0x2A, 0xC0|byte(f&7)<<3|byte(x&7)) // cvtsi2sd xf, x
		a.fromXMM(dst, f)
	} else {
		a.toXMM(f, x)
		a.emit(0xF2, rex(true, dst, 0, f), 0x0F, 0x2C, 0xC0|byte(dst&7)<<3|byte(f&7)) // cvttsd2si dst, xf
	}
	if keep {
		a.toXMM(f, x86R13)
	}
}

func (a *amd64) floatSlots() int { return a.xmmSlots() }

var x86FOp = map[tier2.Op]byte{tier2.OpKFAdd: 0x58, tier2.OpKFMul: 0x59, tier2.OpKFSub: 0x5C, tier2.OpKFDiv: 0x5E}

// fop makes x op y in XMM register f.a, which it keeps in the scratch register around it; y is
// the memory operand, through the division's keep word.
func (a *amd64) fop(op tier2.Op, dst, x, y int, f fregs) {
	if f.keepA {
		a.fromXMM(x86R13, f.a)
	}
	a.toXMM(f.a, x)
	if op == tier2.OpKFSqrt {
		a.emit(0xF2, 0x0F, 0x51, 0xC0|byte(f.a&7)<<3|byte(f.a&7)) // sqrtsd xa, xa
	} else {
		a.mem(true, false, []byte{0x89}, y, x86SI, -1, divKeep) // mov [rsi+keep], y
		a.emit(0xF2)
		a.mem(false, false, []byte{0x0F, x86FOp[op]}, f.a, x86SI, -1, divKeep) // op xa, [rsi+keep]
	}
	a.fromXMM(dst, f.a)
	if f.keepA {
		a.toXMM(f.a, x86R13)
	}
}

// fma is vfmadd213sd with z the memory operand, through the division's keep word, which it stores
// first to free the scratch register for f.a; f.b is kept in the next word.
func (a *amd64) fma(dst, x, y, z int, f fregs) {
	a.mem(true, false, []byte{0x89}, z, x86SI, -1, divKeep) // mov [rsi+keep], z
	if f.keepA {
		a.fromXMM(x86R13, f.a)
	}
	if f.keepB {
		a.emit(0x66)
		a.mem(false, false, []byte{0x0F, 0xD6}, f.b, x86SI, -1, divKeep+8) // movq [rsi+keep+8], xb
	}
	a.toXMM(f.a, x)
	a.toXMM(f.b, y)
	a.emit(0xC4, 0xE2, 0x81|byte(^f.b&15)<<3, 0xA9, 0x80|byte(f.a&7)<<3|x86SI) // vfmadd213sd xa, xb, [rsi+keep]
	a.u32(uint32(divKeep))
	a.fromXMM(dst, f.a)
	if f.keepA {
		a.toXMM(f.a, x86R13)
	}
	if f.keepB {
		a.emit(0xF3)
		a.mem(false, false, []byte{0x0F, 0x7E}, f.b, x86SI, -1, divKeep+8) // movq xb, [rsi+keep+8]
	}
}

// fbranch compares with ucomisd, which sets CF for below, ZF for equal and ZF, PF and CF for
// unordered: an order compare tests y above (or at) x, which unordered never is.
func (a *amd64) fbranch(op tier2.Op, x, y int, f fregs, l int) {
	if op != tier2.OpKFEq && op != tier2.OpKFNe {
		x, y = y, x
	}
	if f.keepA {
		a.fromXMM(x86R13, f.a)
	}
	a.toXMM(f.a, x)
	a.mem(true, false, []byte{0x89}, y, x86SI, -1, divKeep) // mov [rsi+keep], y
	a.emit(0x66)
	a.mem(false, false, []byte{0x0F, 0x2E}, f.a, x86SI, -1, divKeep) // ucomisd xa, [rsi+keep]
	if f.keepA {
		a.toXMM(f.a, x86R13)
	}
	jcc := func(cc byte) {
		a.emit(0x0F, cc)
		a.fix = append(a.fix, x86fix{len(a.buf), l})
		a.u32(0)
	}
	switch op {
	case tier2.OpKFEq:
		a.emit(0x7A, 0x06) // jp past the je
		jcc(0x84)
	case tier2.OpKFNe:
		jcc(0x8A) // jp
		jcc(0x85)
	case tier2.OpKFLt:
		jcc(0x87) // ja
	case tier2.OpKFNlt:
		jcc(0x86) // jbe
	case tier2.OpKFLe:
		jcc(0x83) // jae
	default:
		jcc(0x82) // jb
	}
}

// The extra registers are the ones the kernel ABI has the caller keep (docs/76): DX, the return
// address in R11, R14 and R15, each kept in its XMM register while the kernel runs.
func (a *amd64) extra() []int { return []int{x86DX, x86R11, x86R14, x86R15} }

var extraXMM = map[int]int{x86DX: 6, x86R11: 7, x86R14: 5, x86R15: 4}

func (a *amd64) useExtra(used []int) { a.extras, a.saved = true, used }

func (a *amd64) prologue() {
	for _, r := range a.saved {
		a.toXMM(extraXMM[r], r)
	}
}

// restore puts the extra registers the kernel used back before it leaves.
func (a *amd64) restore() {
	for _, r := range a.saved {
		a.fromXMM(r, extraXMM[r])
	}
}

// fromSlot loads dst from a slot: an XMM register or a spill word.
func (a *amd64) fromSlot(dst, slot int) {
	if slot < a.xmmSlots() {
		a.fromXMM(dst, slot)
		return
	}
	a.mem(true, false, []byte{0x8B}, dst, x86SI, -1, a.spillDisp(slot)) // mov dst, [rsi+word]
}

// toSlot stores src to a slot.
func (a *amd64) toSlot(slot, src int) {
	if slot < a.xmmSlots() {
		a.toXMM(slot, src)
		return
	}
	a.mem(true, false, []byte{0x89}, src, x86SI, -1, a.spillDisp(slot)) // mov [rsi+word], src
}

func (a *amd64) spillDisp(slot int) int32 {
	return int32(mem.HdrKernelSpill + 8*(slot-a.xmmSlots()))
}

func (a *amd64) fromXMM(dst, x int) {
	a.emit(0x66, rex(true, x, 0, dst), 0x0F, 0x7E, 0xC0|byte(x&7)<<3|byte(dst&7)) // movq dst, xmm
}

func (a *amd64) toXMM(x, src int) {
	a.emit(0x66, rex(true, x, 0, src), 0x0F, 0x6E, 0xC0|byte(x&7)<<3|byte(src&7)) // movq xmm, src
}

func (a *amd64) emit(b ...byte) { a.buf = append(a.buf, b...) }

func (a *amd64) u32(v uint32) { a.buf = binary.LittleEndian.AppendUint32(a.buf, v) }

func (a *amd64) label() int {
	a.labels = append(a.labels, -1)
	return len(a.labels) - 1
}

func (a *amd64) bind(l int) {
	a.labels[l] = len(a.buf)
	a.zfEnd = -1
}

func (a *amd64) code() ([]byte, error) {
	for _, f := range a.fix {
		to := a.labels[f.label]
		if to < 0 {
			return nil, fmt.Errorf("amd64: label %d never bound", f.label)
		}
		binary.LittleEndian.PutUint32(a.buf[f.at:], uint32(int32(to-(f.at+4))))
	}
	return a.buf, nil
}

func rex(w bool, reg, index, base int) byte {
	r := byte(0x40)
	if w {
		r |= 8
	}
	return r | byte(reg>>3&1)<<2 | byte(index>>3&1)<<1 | byte(base>>3&1)
}

// mem emits op with ModRM reg (a register or an opcode extension) and the operand
// [base + index + disp32] (index -1: none). force asks for a REX prefix even when it would be 0x40
// (byte registers SPL..DIL).
func (a *amd64) mem(w, force bool, op []byte, reg, base, index int, disp int32) {
	ix := 0
	if index >= 0 {
		ix = index
	}
	if r := rex(w, reg, ix, base); r != 0x40 || force {
		a.emit(r)
	}
	a.emit(op...)
	if index < 0 {
		a.emit(0x80 | byte(reg&7)<<3 | byte(base&7))
		if base&7 == 4 {
			a.emit(0x24)
		}
	} else {
		a.emit(0x84|byte(reg&7)<<3, byte(index&7)<<3|byte(base&7))
	}
	a.u32(uint32(disp))
}

// rr emits a 64-bit op with ModRM (reg, rm) both registers.
func (a *amd64) rr(op []byte, reg, rm int) {
	a.emit(rex(true, reg, 0, rm))
	a.emit(op...)
	a.emit(0xC0 | byte(reg&7)<<3 | byte(rm&7))
}

func (a *amd64) mov(dst, src int) {
	if dst != src {
		a.rr([]byte{0x89}, src, dst)
	}
}

func (a *amd64) movConst(dst int, c uint64) {
	switch {
	case c <= math.MaxUint32:
		if dst >= 8 {
			a.emit(0x41)
		}
		a.emit(0xB8 | byte(dst&7))
		a.u32(uint32(c))
	case int64(c) >= math.MinInt32 && int64(c) < 0:
		a.emit(rex(true, 0, 0, dst), 0xC7, 0xC0|byte(dst&7))
		a.u32(uint32(c))
	default:
		a.emit(rex(true, 0, 0, dst), 0xB8|byte(dst&7))
		a.buf = binary.LittleEndian.AppendUint64(a.buf, c)
	}
}

func fitsI32(c uint64) bool { return int64(c) >= math.MinInt32 && int64(c) <= math.MaxInt32 }

func (a *amd64) argc(dst int) {
	a.mov(dst, x86CX)
	a.emit(rex(true, 0, 0, dst), 0xC1, 0xE8|byte(dst&7), 32) // shr dst, 32
	if dst >= 8 {
		a.emit(0x41)
	}
	a.emit(0x81, 0xE0|byte(dst&7)) // and dst32, 0xFFFF
	a.u32(0xFFFF)
}

func (a *amd64) argPair(dst int, pair int64, payload bool) {
	disp := int32(pair * 16)
	if payload {
		disp += 8
	}
	a.mem(true, false, []byte{0x8B}, dst, x86DI, x86R8, disp)
}

// argAt is [DI + R8 + 32 + 16*i (+8)], the address's index made in R13.
func (a *amd64) argAt(dst, i int, payload bool) {
	disp := int32(32)
	if payload {
		disp += 8
	}
	a.emit(rex(true, i, 0, x86R13), 0x89, 0xC0|byte(i&7)<<3|byte(x86R13&7))         // mov r13, i
	a.emit(rex(true, 0, 0, x86R13), 0xC1, 0xE0|byte(x86R13&7), 4)                   // shl r13, 4
	a.emit(rex(true, x86R8, 0, x86R13), 0x01, 0xC0|byte(x86R8&7)<<3|byte(x86R13&7)) // add r13, r8
	a.mem(true, false, []byte{0x8B}, dst, x86DI, x86R13, disp)                      // mov dst, [rdi+r13+disp]
}

// addr is the arena operand of base+disp: [SI + base + disp], or [SI + base+disp] for a constant base.
func addr(base operand, disp int32) (index int, d int32, ok bool) {
	if base.konst {
		v := int64(base.c) + int64(disp)
		if v < math.MinInt32 || v > math.MaxInt32 {
			return 0, 0, false
		}
		return -1, int32(v), true
	}
	return base.reg, disp, true
}

func (a *amd64) load(width, dst int, base operand, disp int32) {
	ix, d, ok := addr(base, disp)
	if !ok {
		a.movConst(x86R13, base.c+uint64(int64(disp)))
		ix, d = x86R13, 0
	}
	switch width {
	case 1:
		a.mem(false, false, []byte{0x0F, 0xB6}, dst, x86SI, ix, d)
	case 2:
		a.mem(false, false, []byte{0x0F, 0xB7}, dst, x86SI, ix, d)
	case 4:
		a.mem(false, false, []byte{0x8B}, dst, x86SI, ix, d)
	default:
		a.mem(true, false, []byte{0x8B}, dst, x86SI, ix, d)
	}
}

func (a *amd64) store(width int, base operand, disp int32, x operand) {
	ix, d, ok := addr(base, disp)
	if !ok {
		if x.konst {
			// Both constant: the address in R13 and the value through a 32-bit-or-less immediate.
			a.movConst(x86R13, base.c+uint64(int64(disp)))
		} else {
			a.movConst(x86R13, base.c+uint64(int64(disp)))
		}
		ix, d = x86R13, 0
	}
	if x.konst {
		switch {
		case width == 1:
			a.mem(false, false, []byte{0xC6}, 0, x86SI, ix, d)
			a.emit(byte(x.c))
			return
		case width == 4:
			a.mem(false, false, []byte{0xC7}, 0, x86SI, ix, d)
			a.u32(uint32(x.c))
			return
		case fitsI32(x.c):
			a.mem(true, false, []byte{0xC7}, 0, x86SI, ix, d)
			a.u32(uint32(x.c))
			return
		}
		// A 64-bit constant: two 32-bit halves.
		a.mem(false, false, []byte{0xC7}, 0, x86SI, ix, d)
		a.u32(uint32(x.c))
		a.mem(false, false, []byte{0xC7}, 0, x86SI, ix, d+4)
		a.u32(uint32(x.c >> 32))
		return
	}
	switch width {
	case 1:
		a.mem(false, true, []byte{0x88}, x.reg, x86SI, ix, d)
	case 4:
		a.mem(false, false, []byte{0x89}, x.reg, x86SI, ix, d)
	default:
		a.mem(true, false, []byte{0x89}, x.reg, x86SI, ix, d)
	}
}

// x86ALU is an op's register form (op r/m64, r64) and its 81 /digit immediate form.
var x86ALU = map[tier2.Op]struct{ rr, digit byte }{
	tier2.OpKAdd: {0x01, 0}, tier2.OpKOr: {0x09, 1}, tier2.OpKAnd: {0x21, 4}, tier2.OpKSub: {0x29, 5},
	tier2.OpKXor: {0x31, 6},
}

// opRR is dst = dst op src.
func (a *amd64) opRR(op tier2.Op, dst, src int) {
	if op == tier2.OpKMul32 {
		if r := rex(false, dst, 0, src); r != 0x40 {
			a.emit(r)
		}
		a.emit(0x0F, 0xAF, 0xC0|byte(dst&7)<<3|byte(src&7)) // imul dst32, src32
		return
	}
	if op == tier2.OpKMul {
		a.rr([]byte{0x0F, 0xAF}, dst, src)
		return
	}
	a.rr([]byte{x86ALU[op].rr}, src, dst)
}

// opRI is dst = dst op c.
func (a *amd64) opRI(op tier2.Op, dst int, c uint64) {
	if op == tier2.OpKMul32 {
		if r := rex(false, dst, 0, dst); r != 0x40 {
			a.emit(r)
		}
		a.emit(0x69, 0xC0|byte(dst&7)<<3|byte(dst&7)) // imul dst32, dst32, imm32
		a.u32(uint32(c))
		return
	}
	if !fitsI32(c) {
		a.movConst(x86R13, c)
		a.opRR(op, dst, x86R13)
		return
	}
	if op == tier2.OpKMul {
		a.rr([]byte{0x69}, dst, dst)
		a.u32(uint32(c))
		return
	}
	a.emit(rex(true, 0, 0, dst), 0x81, 0xC0|x86ALU[op].digit<<3|byte(dst&7))
	a.u32(uint32(c))
}

func (a *amd64) alu(op tier2.Op, dst int, x, y operand) {
	if op == tier2.OpKDivU || op == tier2.OpKRemU {
		a.div(op, dst, x, y)
		return
	}
	if x.konst && commutes(op) {
		x, y = y, x
	}
	switch {
	case x.konst:
		a.movConst(x86R13, x.c)
		if y.konst {
			a.opRI(op, x86R13, y.c)
		} else {
			a.opRR(op, x86R13, y.reg)
		}
		a.mov(dst, x86R13)
	case y.konst:
		a.mov(dst, x.reg)
		a.opRI(op, dst, y.c)
		a.setsZF(op, dst)
	case dst == x.reg:
		a.opRR(op, dst, y.reg)
		a.setsZF(op, dst)
	case dst == y.reg && commutes(op):
		a.opRR(op, dst, x.reg)
		a.setsZF(op, dst)
	case dst == y.reg:
		a.mov(x86R13, x.reg)
		a.opRR(op, x86R13, y.reg)
		a.mov(dst, x86R13)
	default:
		a.mov(dst, x.reg)
		a.opRR(op, dst, y.reg)
		a.setsZF(op, dst)
	}
}

// div is dst = x / y or x % y unsigned: div takes RDX:RAX and leaves the quotient in RAX, the
// remainder in RDX, which are kept around it; the divisor goes in the scratch register first, so an
// operand in RAX or RDX is read before either is written.
func (a *amd64) div(op tier2.Op, dst int, x, y operand) {
	a.mem(true, false, []byte{0x89}, x86AX, x86SI, -1, divKeep)   // mov [rsi+keep], rax
	a.mem(true, false, []byte{0x89}, x86DX, x86SI, -1, divKeep+8) // mov [rsi+keep+8], rdx
	if y.konst {
		a.movConst(x86R13, y.c)
	} else {
		a.mov(x86R13, y.reg)
	}
	if x.konst {
		a.movConst(x86AX, x.c)
	} else {
		a.mov(x86AX, x.reg)
	}
	a.emit(0x31, 0xD2)                                         // xor edx, edx
	a.emit(rex(true, 0, 0, x86R13), 0xF7, 0xF0|byte(x86R13&7)) // div r13
	if op == tier2.OpKDivU {
		a.mov(x86R13, x86AX)
	} else {
		a.mov(x86R13, x86DX)
	}
	a.mem(true, false, []byte{0x8B}, x86AX, x86SI, -1, divKeep)   // mov rax, [rsi+keep]
	a.mem(true, false, []byte{0x8B}, x86DX, x86SI, -1, divKeep+8) // mov rdx, [rsi+keep+8]
	a.mov(dst, x86R13)
}

// setsZF notes that op, just made on dst, left ZF its zero test; a multiply leaves it undefined.
func (a *amd64) setsZF(op tier2.Op, dst int) {
	if op != tier2.OpKMul && op != tier2.OpKMul32 {
		a.zf, a.zfEnd = dst, len(a.buf)
	}
}

func (a *amd64) shift(op tier2.Op, dst, x int, n uint8) {
	a.mov(dst, x)
	digit := map[tier2.Op]byte{tier2.OpKShl: 4, tier2.OpKShrU: 5, tier2.OpKSar: 7}[op]
	a.emit(rex(true, 0, 0, dst), 0xC1, 0xC0|digit<<3|byte(dst&7), n)
}

func (a *amd64) cheap(c uint64) bool { return fitsI32(c) }

func (a *amd64) zext32(dst, x int) {
	if r := rex(false, x, 0, dst); r != 0x40 {
		a.emit(r)
	}
	a.emit(0x89, 0xC0|byte(x&7)<<3|byte(dst&7)) // mov dst32, x32
}

func (a *amd64) not(dst, x int) {
	a.mov(dst, x)
	a.emit(rex(true, 0, 0, dst), 0xF7, 0xD0|byte(dst&7))
}

var x86CC = map[tier2.Op]byte{
	tier2.OpKEq: 0x84, tier2.OpKNe: 0x85, tier2.OpKLtU: 0x82, tier2.OpKLeU: 0x86, tier2.OpKGtU: 0x87,
	tier2.OpKGeU: 0x83, tier2.OpKLt: 0x8C, tier2.OpKLe: 0x8E, tier2.OpKGt: 0x8F, tier2.OpKGe: 0x8D,
}

func (a *amd64) branch(op tier2.Op, x, y operand, l int) {
	if x.konst {
		x, y, op = y, x, swapped(op)
	}
	switch {
	case y.konst && y.c == 0 && (op == tier2.OpKEq || op == tier2.OpKNe) && x.reg == a.zf && len(a.buf) == a.zfEnd:
	case y.konst:
		if fitsI32(y.c) {
			a.emit(rex(true, 0, 0, x.reg), 0x81, 0xF8|byte(x.reg&7))
			a.u32(uint32(y.c))
		} else {
			a.movConst(x86R13, y.c)
			a.rr([]byte{0x39}, x86R13, x.reg)
		}
	default:
		a.rr([]byte{0x39}, y.reg, x.reg) // cmp x, y
	}
	a.emit(0x0F, x86CC[op])
	a.fix = append(a.fix, x86fix{len(a.buf), l})
	a.u32(0)
}

func (a *amd64) jump(l int) {
	a.emit(0xE9)
	a.fix = append(a.fix, x86fix{len(a.buf), l})
	a.u32(0)
}

// answer writes the pair to out slot 0 (arena + [arena+HdrStackSP] + FrameHeaderSize) and returns.
func (a *amd64) answer(kind, payload operand) {
	a.mem(true, false, []byte{0x8B}, x86R13, x86SI, -1, mem.HdrStackSP)          // mov r13, [rsi+HdrStackSP]
	a.mem(true, false, []byte{0x8D}, x86R13, x86SI, x86R13, mem.FrameHeaderSize) // lea r13, [rsi+r13+FrameHeader]
	for i, x := range []operand{kind, payload} {
		d := int32(8 * i)
		switch {
		case !x.konst:
			a.mem(true, false, []byte{0x89}, x.reg, x86R13, -1, d)
		case fitsI32(x.c):
			a.mem(true, false, []byte{0xC7}, 0, x86R13, -1, d)
			a.u32(uint32(x.c))
		default:
			a.mem(false, false, []byte{0xC7}, 0, x86R13, -1, d)
			a.u32(uint32(x.c))
			a.mem(false, false, []byte{0xC7}, 0, x86R13, -1, d+4)
			a.u32(uint32(x.c >> 32))
		}
	}
	a.restore()
	a.emit(0x41, 0xFF, 0xE3) // jmp r11
}

func (a *amd64) decline() {
	a.restore()
	a.emit(0x49, 0x83, 0xEB, amd64HandoffLen) // sub r11, HandoffLen
	a.emit(0x41, 0xFF, 0xE3)                  // jmp r11
}
