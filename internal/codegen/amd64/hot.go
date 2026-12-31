//go:build amd64

package amd64

import (
	"encoding/binary"
	"math"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// HotFPRegs is how many XMM registers tier-2 code allocates float64s to: XMM0-XMM12. XMM13 and
// XMM14 are its scratch, and XMM15 is left alone (Go's zero register).
const HotFPRegs = 13

// HotScratch and hotScratch2 are the scratch XMM registers.
const (
	HotScratch  = 14
	hotScratch2 = 13
)

// HotGPRegs is the general registers tier-2 code allocates int32s and booleans to, by number: RBX
// (callNative restores it) and R8-R13. RAX and RCX are its scratch; RDX, RSI and RDI hold the
// constant pool, the arena and the window, and R14 the goroutine.
var HotGPRegs = []int{3, 8, 9, 10, 11, 12, 13}

// HotMaxSlot bounds the window slots tier-2 code addresses: any a disp32 reaches.
const HotMaxSlot = math.MaxUint16

// HotMaxConst bounds the constant pool entries CopyConst reaches.
const HotMaxConst = math.MaxUint16

// A HotAsm assembles a tier-2 function's body (docs/74 §4). The frame is the baseline frame (window
// at RDI, arena at RSI, constant pool at RDX); Numbers live in XMM registers between safe points and
// in their window slots throughout. Branch sites and targets are offsets in the body; a target before
// it (the function's baseline code, which the body follows in the same page) is negative.
type HotAsm struct{ a asm }

// Len is the body's size so far.
func (h *HotAsm) Len() int { return len(h.a.buf) }

// Code is the body.
func (h *HotAsm) Code() []byte { return h.a.buf }

// Reset empties the body, keeping its buffer.
func (h *HotAsm) Reset() { h.a.buf = h.a.buf[:0] }

// Append appends code, a template, and returns its offset.
func (h *HotAsm) Append(code []byte) int {
	at := len(h.a.buf)
	h.a.buf = append(h.a.buf, code...)
	return at
}

// sse emits an SSE instruction: prefix (0 for none), 0F op, register-direct reg and rm.
func (h *HotAsm) sse(prefix, op byte, reg, rm int) {
	if prefix != 0 {
		h.a.emit(prefix)
	}
	if rex := byte(reg>>3)<<2 | byte(rm>>3); rex != 0 {
		h.a.emit(0x40 | rex)
	}
	h.a.emit(0x0F, op, 0xC0|byte(reg&7)<<3|byte(rm&7))
}

// sseMem emits an SSE instruction with a [rdi+disp32] operand.
func (h *HotAsm) sseMem(prefix, op byte, reg int, disp uint32) {
	h.a.emit(prefix)
	if reg >= 8 {
		h.a.emit(0x44)
	}
	h.a.emit(0x0F, op, 0x87|byte(reg&7)<<3)
	h.a.u32(disp)
}

// LoadNum loads the Number in window slot r into XMM x.
func (h *HotAsm) LoadNum(x int, r uint16) { h.sseMem(0xF2, 0x10, x, slot(r)+payloadOff) }

// A slot gets a Number, undefined, null or false whole, in one 16-byte store: the 16-byte read that
// may follow (a call's argument copy, a return value) cannot forward from two 8-byte stores.

// StoreNum stores XMM x into window slot r as a Number: its kind (Number is 0) and payload.
func (h *HotAsm) StoreNum(r uint16, x int) {
	h.number(hotScratch2, x)
	h.StoreVec(r, hotScratch2)
}

// number is XMM d = the Number of XMM x as a tagged value; d is not x.
func (h *HotAsm) number(d, x int) {
	h.sse(0, 0x57, d, d)    // xorps d, d: the kind
	h.sse(0x66, 0x14, d, x) // unpcklpd d, x
}

// GuardNum is a branch site taken when window slot r holds no Number.
func (h *HotAsm) GuardNum(r uint16) int {
	h.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+kind], 0
	h.a.u32(slot(r))
	h.a.emit(0)
	return h.a.jLongCond(0x85)
}

// hotArith is the second opcode byte of ADDSD, SUBSD, MULSD and DIVSD, by + - * /.
var hotArith = [4]byte{0x58, 0x5C, 0x59, 0x5E}

// Arith is XMM d = XMM x op XMM y, op 0..3 for + - * /.
func (h *HotAsm) Arith(op, d, x, y int) {
	switch {
	case d == x:
		h.sse(0xF2, hotArith[op], d, y)
	case d == y && (op == 0 || op == 2):
		h.sse(0xF2, hotArith[op], d, x)
	case d == y:
		h.Move(HotScratch, x)
		h.sse(0xF2, hotArith[op], HotScratch, y)
		h.Move(d, HotScratch)
	default:
		h.Move(d, x)
		h.sse(0xF2, hotArith[op], d, y)
	}
}

// Canon makes a NaN in XMM x the canonical NaN, the one a slot holds.
func (h *HotAsm) Canon(x int) {
	h.sse(0x66, 0x2E, x, x) // ucomisd x, x
	h.a.emit(0x7B, 15)      // jnp past the fix
	h.a.emit(0x48, 0xB8)    // mov rax, the canonical NaN
	h.a.u64(0x7ff8000000000000)
	h.movqFromRax(x)
}

// movqFromRax is movq XMM x, rax.
func (h *HotAsm) movqFromRax(x int) {
	h.a.emit(0x66, 0x48|byte(x>>3)<<2, 0x0F, 0x6E, 0xC0|byte(x&7)<<3)
}

// Move is XMM d = XMM s.
func (h *HotAsm) Move(d, s int) {
	if d != s {
		h.sse(0x66, 0x28, d, s) // movapd
	}
}

// Const loads the Number of bits into XMM x.
func (h *HotAsm) Const(x int, bits uint64) {
	if bits == 0 {
		h.sse(0, 0x57, x, x) // xorps
		return
	}
	h.a.emit(0x48, 0xB8) // mov rax, bits
	h.a.u64(bits)
	h.movqFromRax(x)
}

// CmpJump compares XMM x and XMM y for x < y, x <= y, x > y or x >= y by sel and returns a branch
// site taken when the comparison fails, NaN included.
func (h *HotAsm) CmpJump(sel, x, y int) int {
	if sel < 2 {
		h.sse(0x66, 0x2E, y, x) // ucomisd y, x: x < y is y above x
	} else {
		h.sse(0x66, 0x2E, x, y)
	}
	if sel%2 == 0 {
		return h.a.jLongCond(0x86) // jbe: not above
	}
	return h.a.jLongCond(0x82) // jb: not above or equal
}

// Jump is an unconditional branch site.
func (h *HotAsm) Jump() int {
	h.a.emit(0xE9)
	h.a.u32(0)
	return len(h.a.buf) - 4
}

// Copy copies window slot from to window slot to.
func (h *HotAsm) Copy(to, from uint16) {
	if to == from {
		return
	}
	h.LoadVec(hotScratch2, from)
	h.StoreVec(to, hotScratch2)
}

// Entry is the body's entry check, and its branch site to the interrupt stub: when Go asks the
// goroutine to stop (g.stackguard0 is stackPreempt, through R14), an interrupt takes the site and
// anything else yields, exit 0, which resumes the baseline code past its own entry check (the
// baseline entry check's yield is its code's first).
func (h *HotAsm) Entry() int {
	h.a.emit(0x49, 0x81, 0x7E, gStackguard0) // cmp qword [r14+disp8], imm32
	h.a.u32(1<<32 + stackPreempt)
	running := h.a.jLongCond(0x85)
	at := h.Yield(0)
	h.a.patchRel32At(running, len(h.a.buf))
	return at
}

// Yield is the exit that gives Go the goroutine, yield exit k, unless an interrupt is set, which
// takes the returned branch site.
func (h *HotAsm) Yield(k int) int {
	h.a.emit(0x83, 0xBE) // cmp dword [rsi+HdrInterrupt], 0
	h.a.u32(uint32(mem.HdrInterrupt))
	h.a.emit(0x00)
	at := h.a.jLongCond(0x85)
	h.a.emit(0xB8) // mov eax, YieldExitFlag|k
	h.a.u32(YieldExitFlag | uint32(k))
	h.a.emit(0xC3) // ret
	return at
}

// BackEdge is a loop's check ahead of its back edge: a branch site, to a deopt, taken when
// Go asks the goroutine to stop (g.stackguard0 is stackPreempt, through R14).
func (h *HotAsm) BackEdge() int {
	h.a.emit(0x49, 0x81, 0x7E, gStackguard0) // cmp qword [r14+disp8], imm32
	h.a.u32(1<<32 + stackPreempt)
	return h.a.jLongCond(0x84)
}

// Patch points the branch site at to target; false when it cannot reach.
func (h *HotAsm) Patch(at, target int) bool {
	binary.LittleEndian.PutUint32(h.a.buf[at:], uint32(int32(target-(at+4))))
	return true
}

// PatchSite writes off, the code offset of a call template's resume, into its record word1 at body
// offset at (EdgeSite).
func (h *HotAsm) PatchSite(at int, off uint32) { PatchSite(h.a.buf, at, off) }

// PatchTemplateEdge points a template's edge at code offset at of the body to target.
func (h *HotAsm) PatchTemplateEdge(at, target int) bool { return h.Patch(at, target) }

// PatchHandoff sets the exit code of a template's handoff at body offset at.
func (h *HotAsm) PatchHandoff(at int, pc uint32, next int32, call bool) {
	x := HandoffExit(pc, next)
	if call {
		x |= HandoffCallFlag
	}
	PatchImm64(h.a.buf, at, x)
}

// rex emits a REX prefix for reg and rm when either is past 7 or w is set.
func (h *HotAsm) rex(w bool, reg, rm int) {
	x := byte(reg>>3)<<2 | byte(rm>>3)
	if w {
		x |= 8
	}
	if x != 0 {
		h.a.emit(0x40 | x)
	}
}

// alu emits a 32-bit ALU op with register operands: op r/m32(dst), r32(src).
func (h *HotAsm) alu(op byte, dst, src int) {
	h.rex(false, src, dst)
	h.a.emit(op, 0xC0|byte(src&7)<<3|byte(dst&7))
}

// MoveI is the general register d = s (32 bits, zero-extended).
func (h *HotAsm) MoveI(d, s int) {
	if d != s {
		h.alu(0x89, d, s)
	}
}

// ConstI is general register g = x (zero-extended).
func (h *HotAsm) ConstI(g int, x uint32) {
	h.rex(false, 0, g)
	h.a.emit(0xB8 | byte(g&7))
	h.a.u32(x)
}

// hotIntOps is ADD, SUB, AND, OR and XOR r/m32, r32 by HotIntOp.
var hotIntOps = [5]byte{0x01, 0x29, 0x21, 0x09, 0x31}

// The int32 operators of IntOp.
const (
	HotAdd = iota
	HotSub
	HotAnd
	HotOr
	HotXor
	HotMul
	HotShl
	HotSar
)

// IntOp is general register d = x op y (int32), and the branch sites taken when + - * overflow or *
// makes -0. The result goes through EAX, so d may be x or y.
func (h *HotAsm) IntOp(op, d, x, y int) []int {
	var fails []int
	h.MoveI(0, x)
	switch op {
	case HotAdd, HotSub, HotAnd, HotOr, HotXor:
		h.alu(hotIntOps[op], 0, y)
		if op <= HotSub {
			fails = append(fails, h.a.jLongCond(0x80)) // jo
		}
	case HotMul:
		h.rex(false, 0, y)
		h.a.emit(0x0F, 0xAF, 0xC0|byte(y&7)) // imul eax, y
		fails = append(fails, h.a.jLongCond(0x80))
		h.a.emit(0x85, 0xC0) // test eax, eax
		h.a.emit(0x75, 0)    // jnz past the -0 test
		skip := len(h.a.buf)
		h.MoveI(1, x)
		h.alu(0x09, 1, y)                          // or ecx, y: a negative operand makes the 0 a -0
		fails = append(fails, h.a.jLongCond(0x88)) // js
		h.a.buf[skip-1] = byte(len(h.a.buf) - skip)
	case HotShl, HotSar:
		h.MoveI(1, y)
		h.a.emit(0xD3, 0xE0|byte(op-HotShl)*0x18) // shl eax, cl (E0) or sar eax, cl (F8)
	}
	h.MoveI(d, 0)
	return fails
}

// hotIntDigit is the /digit of ADD, SUB, AND, OR and XOR r/m32, imm by HotIntOp.
var hotIntDigit = [5]byte{0, 5, 4, 1, 6}

// IntOpTo is IntOp computed in d itself: d may be x but for *, and y but for - and *. When + or -
// overflows into a d that was an operand, IntUndo makes it that operand again.
func (h *HotAsm) IntOpTo(op, d, x, y int) []int {
	switch op {
	case HotShl, HotSar:
		h.MoveI(1, y)
		h.MoveI(d, x)
		h.rex(false, 0, d)
		h.a.emit(0xD3, 0xC0|byte(4+3*(op-HotShl))<<3|byte(d&7)) // shl d, cl or sar d, cl
		return nil
	case HotMul:
		h.MoveI(d, x)
		h.rex(false, d, y)
		h.a.emit(0x0F, 0xAF, 0xC0|byte(d&7)<<3|byte(y&7)) // imul d, y
		fails := []int{h.a.jLongCond(0x80)}
		h.alu(0x85, d, d) // test d, d
		h.a.emit(0x75, 0) // jnz past the -0 test
		skip := len(h.a.buf)
		h.MoveI(1, x)
		h.alu(0x09, 1, y) // or ecx, y: a negative operand makes the 0 a -0
		fails = append(fails, h.a.jLongCond(0x88))
		h.a.buf[skip-1] = byte(len(h.a.buf) - skip)
		return fails
	}
	if d == y && d != x {
		x, y = y, x
	}
	h.MoveI(d, x)
	h.alu(hotIntOps[op], d, y)
	if op <= HotSub {
		return []int{h.a.jLongCond(0x80)} // jo
	}
	return nil
}

// IntUndo is general register d = d - y after an IntOpTo + overflowed into it, d + y after a -.
func (h *HotAsm) IntUndo(op, d, y int) {
	if op == HotAdd {
		h.alu(0x29, d, y)
		return
	}
	h.alu(0x01, d, y)
}

// IntImm reports whether IntOpImm has operator op with constant k.
func (h *HotAsm) IntImm(op int, k int32) bool { return op != HotMul }

// IntOpImm is IntOpTo with the constant k for y.
func (h *HotAsm) IntOpImm(op, d, x int, k int32) []int {
	h.MoveI(d, x)
	if op == HotShl || op == HotSar {
		h.rex(false, 0, d)
		h.a.emit(0xC1, 0xC0|byte(4+3*(op-HotShl))<<3|byte(d&7), byte(k&31)) // shl d, k or sar d, k
		return nil
	}
	h.aluImm(hotIntDigit[op], d, k)
	if op <= HotSub {
		return []int{h.a.jLongCond(0x80)}
	}
	return nil
}

// IntUndoImm is IntUndo of an IntOpImm.
func (h *HotAsm) IntUndoImm(op, d int, k int32) {
	if op == HotAdd {
		h.aluImm(5, d, k)
		return
	}
	h.aluImm(0, d, k)
}

// aluImm is the 32-bit ALU op /digit of general register d and k.
func (h *HotAsm) aluImm(digit byte, d int, k int32) {
	h.rex(false, 0, d)
	if k == int32(int8(k)) {
		h.a.emit(0x83, 0xC0|digit<<3|byte(d&7), byte(k))
		return
	}
	h.a.emit(0x81, 0xC0|digit<<3|byte(d&7))
	h.a.u32(uint32(k))
}

// ModI32 is general register d = x % y (int32, the sign of x), and the branch sites taken when y is 0
// (NaN) or the result is -0 (x negative, y dividing it). RDX, the constant pool, waits in XMM13 across
// the IDIV; a y of -1 takes no IDIV (MinInt32 / -1 traps).
func (h *HotAsm) ModI32(d, x, y int) []int {
	h.alu(0x85, y, y) // test y, y
	fails := []int{h.a.jLongCond(0x84)}
	h.rex(false, 0, y)
	h.a.emit(0x83, 0xF8|byte(y&7), 0xFF) // cmp y, -1
	h.a.emit(0x75, 4)                    // jne the division
	h.a.emit(0x31, 0xC9)                 // xor ecx, ecx
	h.a.emit(0xEB, 0)                    // jmp the sign test
	skip := len(h.a.buf)
	h.MoveI(0, x)
	h.a.emit(0x66, 0x4C, 0x0F, 0x6E, 0xEA) // movq xmm13, rdx
	h.a.emit(0x99)                         // cdq
	h.rex(false, 0, y)
	h.a.emit(0xF7, 0xF8|byte(y&7))         // idiv y
	h.a.emit(0x89, 0xD1)                   // mov ecx, edx
	h.a.emit(0x66, 0x4C, 0x0F, 0x7E, 0xEA) // movq rdx, xmm13
	h.a.buf[skip-1] = byte(len(h.a.buf) - skip)
	h.a.emit(0x85, 0xC9) // test ecx, ecx
	h.a.emit(0x75, 0)    // jnz past the -0 test
	nz := len(h.a.buf)
	h.alu(0x85, x, x) // test x, x
	fails = append(fails, h.a.jLongCond(0x88))
	h.a.buf[nz-1] = byte(len(h.a.buf) - nz)
	h.MoveI(d, 1)
	return fails
}

// NegI is d = -x, and the branch sites taken for -0 (x is 0) and an overflow (x is MinInt32).
func (h *HotAsm) NegI(d, x int) []int {
	h.MoveI(0, x)
	h.a.emit(0xF7, 0xD8) // neg eax
	fails := []int{h.a.jLongCond(0x80)}
	h.a.emit(0x85, 0xC0) // test eax, eax
	fails = append(fails, h.a.jLongCond(0x84))
	h.MoveI(d, 0)
	return fails
}

// NotI is d = ^x.
func (h *HotAsm) NotI(d, x int) {
	h.MoveI(d, x)
	h.rex(false, 0, d)
	h.a.emit(0xF7, 0xD0|byte(d&7))
}

// I32ToF64 is XMM x = float64(general register g).
func (h *HotAsm) I32ToF64(x, g int) {
	h.sse(0, 0x57, x, x) // xorps: no dependence on x's old value
	h.a.emit(0xF2)
	h.rex(false, x, g)
	h.a.emit(0x0F, 0x2A, 0xC0|byte(x&7)<<3|byte(g&7))
}

// f64ToI32Trunc is g = int32 truncation of XMM x (0x80000000 when out of range).
func (h *HotAsm) f64ToI32Trunc(g, x int) {
	h.a.emit(0xF2)
	h.rex(false, g, x)
	h.a.emit(0x0F, 0x2C, 0xC0|byte(g&7)<<3|byte(x&7))
}

// F64CheckI32 is general register g = XMM x as an int32, and the branch site taken when x is not
// one: not integral, out of range, NaN or -0, which the round trip through the int32 does not give
// back bit for bit. g is written before the branch.
func (h *HotAsm) F64CheckI32(g, x int) []int {
	h.f64ToI32Trunc(g, x)
	h.I32ToF64(hotScratch2, g)
	h.sse(0x66, 0x76, hotScratch2, x)      // pcmpeqd xmm13, x
	h.a.emit(0x66, 0x4C, 0x0F, 0x7E, 0xE9) // movq rcx, xmm13
	h.a.emit(0x48, 0xFF, 0xC1)             // inc rcx: 0 when the low quadwords matched
	return []int{h.a.jLongCond(0x85)}
}

// CheckI32 is general register g = window slot r as an int32, and the branch sites taken when the
// slot holds no Number or one that is not an int32 (F64CheckI32 on the slot's payload).
func (h *HotAsm) CheckI32(g int, r uint16) []int {
	kind := h.GuardNum(r)
	h.LoadI32(g, r)
	h.I32ToF64(HotScratch, g)
	h.a.emit(0x66, 0x4C, 0x0F, 0x7E, 0xF1) // movq rcx, xmm14
	h.a.emit(0x48, 0x39, 0x8F)             // cmp [rdi+payload], rcx
	h.a.u32(slot(r) + payloadOff)
	return []int{h.a.jLongCond(0x85), kind}
}

// CheckBool is general register g = window slot r's Boolean, and a branch site taken when the slot
// holds another kind.
func (h *HotAsm) CheckBool(g int, r uint16) int {
	h.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+kind], KindBool
	h.a.u32(slot(r))
	h.a.emit(1)
	fail := h.a.jLongCond(0x85)
	h.LoadBool(g, r)
	return fail
}

// LoadBool is general register g = window slot r's payload, a Boolean's 0 or 1.
func (h *HotAsm) LoadBool(g int, r uint16) {
	h.rex(false, g, 0)
	h.a.emit(0x8B, 0x87|byte(g&7)<<3) // mov g32, [rdi+payload]
	h.a.u32(slot(r) + payloadOff)
}

// LoadI32 is general register g = the int32 window slot r holds as a Number.
func (h *HotAsm) LoadI32(g int, r uint16) {
	h.a.emit(0xF2)
	h.rex(false, g, 0)
	h.a.emit(0x0F, 0x2C, 0x87|byte(g&7)<<3) // cvttsd2si g32, [rdi+payload]
	h.a.u32(slot(r) + payloadOff)
}

// StoreI32 stores general register g into window slot r as a Number.
func (h *HotAsm) StoreI32(r uint16, g int) {
	h.I32ToF64(HotScratch, g)
	h.a.emit(0x66, 0x41, 0x0F, 0x73, 0xFE, 8) // pslldq xmm14, 8: the kind Number below
	h.StoreVec(r, HotScratch)
}

// StoreBool stores general register g (0 or 1) into window slot r as a Boolean.
func (h *HotAsm) StoreBool(r uint16, g int) {
	h.a.emit(0x48, 0xC7, 0x87) // mov qword [rdi+kind], KindBool
	h.a.u32(slot(r))
	h.a.u32(1)
	h.rex(true, g, 0)
	h.a.emit(0x89, 0x87|byte(g&7)<<3) // mov [rdi+payload], g64 (zero-extended)
	h.a.u32(slot(r) + payloadOff)
}

// StoreTagged stores the tagged value kind, payload into window slot r.
func (h *HotAsm) StoreTagged(r uint16, kind, payload uint64) {
	switch {
	case payload == 0:
		if kind == 0 {
			h.sse(0, 0x57, hotScratch2, hotScratch2) // xorps xmm13, xmm13
		} else {
			h.a.emit(0xB8) // mov eax, kind
			h.a.u32(uint32(kind))
			h.a.emit(0x66, 0x44, 0x0F, 0x6E, 0xE8) // movd xmm13, eax
		}
	case kind == 0:
		h.a.emit(0x48, 0xB8) // mov rax, payload
		h.a.u64(payload)
		h.movqFromRax(hotScratch2)
		h.a.emit(0x66, 0x41, 0x0F, 0x73, 0xFD, 8) // pslldq xmm13, 8
	default:
		for i, w := range [2]uint64{kind, payload} {
			h.a.emit(0x48, 0xB8) // mov rax, w
			h.a.u64(w)
			h.a.emit(0x48, 0x89, 0x87) // mov [rdi+word], rax
			h.a.u32(slot(r) + uint32(8*i))
		}
		return
	}
	h.StoreVec(r, hotScratch2)
}

// hotIntCond is the condition codes of < <= > >= == != on signed int32s, and hotF64Cond on float64s
// compared with ucomisd x, y (above/below), NaN making all but != false.
var hotIntCond = [6]byte{0xC, 0xE, 0xF, 0xD, 0x4, 0x5}

// CmpI is a compare of general registers x and y; Branch and SetCond read it by sel 0..5 for
// < <= > >= == !=.
func (h *HotAsm) CmpI(x, y int) { h.alu(0x39, x, y) }

// BranchI is a branch site taken when the CmpI before it fails for sel.
func (h *HotAsm) BranchI(sel int) int { return h.a.jLongCond(0x80 | hotIntCond[sel] ^ 1) }

// SetI is general register d = the CmpI before it holds for sel (0 or 1).
func (h *HotAsm) SetI(sel, d int) {
	h.a.emit(0x0F, 0x90|hotIntCond[sel], 0xC0) // setcc al
	h.a.emit(0x0F, 0xB6, 0xC0)                 // movzx eax, al
	h.MoveI(d, 0)
}

// CmpF compares XMM x and y for sel 0..5 (< <= > >= == !=) and returns branch sites taken when the
// comparison fails (NaN: < <= > >= == fail, != holds).
func (h *HotAsm) CmpF(sel, x, y int) []int {
	switch sel {
	case 0, 1:
		return []int{h.CmpJump(sel, x, y)}
	case 2, 3:
		return []int{h.CmpJump(sel, x, y)}
	}
	h.sse(0x66, 0x2E, x, y) // ucomisd x, y
	if sel == 4 {
		return []int{h.a.jLongCond(0x85), h.a.jLongCond(0x8A)} // jne, jp: not equal or NaN
	}
	// !=: fails when equal and ordered.
	h.a.emit(0x7A, 6) // jp past the branch: NaN, != holds
	return []int{h.a.jLongCond(0x84)}
}

// BranchIHolds is a branch site taken when the CmpI before it holds for sel.
func (h *HotAsm) BranchIHolds(sel int) int { return h.a.jLongCond(0x80 | hotIntCond[sel]) }

// TestBoolSet is a branch site taken when general register g is not 0.
func (h *HotAsm) TestBoolSet(g int) int {
	h.rex(false, g, g)
	h.a.emit(0x85, 0xC0|byte(g&7)<<3|byte(g&7)) // test g, g
	return h.a.jLongCond(0x85)
}

// TestBool is a branch site taken when general register g is 0.
func (h *HotAsm) TestBool(g int) int {
	h.rex(false, g, g)
	h.a.emit(0x85, 0xC0|byte(g&7)<<3|byte(g&7)) // test g, g
	return h.a.jLongCond(0x84)
}

// XorBool is d = x ^ 1.
func (h *HotAsm) XorBool(d, x int) {
	h.MoveI(d, x)
	h.rex(false, 0, d)
	h.a.emit(0x83, 0xF0|byte(d&7), 1) // xor d32, 1
}

// SetBool is general register d = 1 when none of the branch sites fails was taken, else 0: the
// sites are patched here.
func (h *HotAsm) SetBool(d int, fails []int) {
	h.ConstI(d, 1)
	h.a.emit(0xEB, 0) // jmp past
	at := len(h.a.buf)
	for _, f := range fails {
		h.Patch(f, len(h.a.buf))
	}
	h.ConstI(d, 0)
	h.a.buf[at-1] = byte(len(h.a.buf) - at)
}

// KindIn is general register g = whether window slot r's kind is in mask (bit k for kind k).
func (h *HotAsm) KindIn(g int, r uint16, mask uint64) {
	h.a.emit(0x48, 0x8B, 0x8F) // mov rcx, [rdi+kind]
	h.a.u32(slot(r))
	if value.UndetectableMatters(mask) {
		at := h.objectKind()
		h.a.emit(0x8B, 0x87) // mov eax, [rdi+payload]
		h.a.u32(slot(r) + payloadOff)
		h.markedKind(at)
	}
	h.a.emit(0x48, 0xB8) // mov rax, mask
	h.a.u64(mask)
	h.a.emit(0x48, 0x0F, 0xA3, 0xC8) // bt rax, rcx
	h.a.emit(0x0F, 0x92, 0xC0)       // setc al
	h.a.emit(0x0F, 0xB6, 0xC0)       // movzx eax, al
	h.MoveI(g, 0)
}

// CopyConst copies constant pool entry k to window slot to.
func (h *HotAsm) CopyConst(to, k uint16) {
	h.a.emit(0xF3, 0x44, 0x0F, 0x6F, 0xAA) // movdqu xmm13, [rdx+k]
	h.a.u32(slot(k))
	h.StoreVec(to, hotScratch2)
}

// Tagged values live in XMM registers whole: the kind in the low quadword, the payload in the high.

// LoadVec loads window slot r, a tagged value, into XMM x.
func (h *HotAsm) LoadVec(x int, r uint16) { h.sseMem(0xF3, 0x6F, x, slot(r)) }

// StoreVec stores XMM x, a tagged value, into window slot r.
func (h *HotAsm) StoreVec(r uint16, x int) { h.sseMem(0xF3, 0x7F, x, slot(r)) }

// LoadBox loads the value of the box whose ref general register g holds into XMM x.
func (h *HotAsm) LoadBox(x, g int) {
	h.a.emit(0xF3)
	if rex := byte(x>>3)<<2 | byte(g>>3)<<1; rex != 0 {
		h.a.emit(0x40 | rex)
	}
	h.a.emit(0x0F, 0x6F, 0x84|byte(x&7)<<3, byte(g&7)<<3|6) // movdqu x, [rsi+g+body]
	h.a.u32(uint32(mem.CellHeaderSize))
}

// UpvalBox is general register g = the ref of upvalue b's box of the closure in window slot fn.
func (h *HotAsm) UpvalBox(g int, fn, b uint16) {
	h.a.emit(0x8B, 0x87) // mov eax, [rdi+fn payload]
	h.a.u32(slot(fn) + payloadOff)
	h.upvalOf(g, b)
}

// upvalOf is general register g = the ref of upvalue b's box of the closure whose ref RAX holds.
func (h *HotAsm) upvalOf(g int, b uint16) {
	for _, off := range []uint32{uint32(mem.CellHeaderSize) + value.ObjInternalOff, uint32(mem.CellHeaderSize) + value.FuncUpvalsOff,
		uint32(mem.CellHeaderSize) + 4*uint32(b)} {
		h.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+off]
		h.a.u32(off)
	}
	h.MoveI(g, 0)
}

// StoreBoxRef stores general register g, a box's ref, into window slot r as the box value.
func (h *HotAsm) StoreBoxRef(r uint16, g int) {
	h.a.emit(0x48, 0xC7, 0x87) // mov qword [rdi+kind], KindBox
	h.a.u32(slot(r))
	h.a.u32(value.KindBox)
	h.rex(true, g, 0)
	h.a.emit(0x89, 0x87|byte(g&7)<<3) // mov [rdi+payload], g64
	h.a.u32(slot(r) + payloadOff)
}

// vecKind is RAX = XMM x's kind.
func (h *HotAsm) vecKind(x int) {
	h.a.emit(0x66, 0x48|byte(x>>3)<<2, 0x0F, 0x7E, 0xC0|byte(x&7)<<3) // movq rax, x
}

// vecPayload is XMM d's low quadword = XMM x's payload.
func (h *HotAsm) vecPayload(d, x int) {
	h.a.emit(0x66)
	if rex := byte(d>>3)<<2 | byte(x>>3); rex != 0 {
		h.a.emit(0x40 | rex)
	}
	h.a.emit(0x0F, 0x70, 0xC0|byte(d&7)<<3|byte(x&7), 0x4E) // pshufd d, x, swap the quadwords
}

// CheckInit is a branch site taken when XMM x holds the dead zone's sentinel (KindMissing).
func (h *HotAsm) CheckInit(x int) int {
	h.vecKind(x)
	h.a.emit(0x48, 0x83, 0xF8, value.KindMissing) // cmp rax, KindMissing
	return h.a.jLongCond(0x84)
}

// CheckF64Vec is XMM d = the Number XMM x holds, and a branch site taken when it holds another kind.
func (h *HotAsm) CheckF64Vec(d, x int) int {
	h.vecKind(x)
	h.a.emit(0x48, 0x85, 0xC0) // test rax, rax
	site := h.a.jLongCond(0x85)
	h.vecPayload(d, x)
	return site
}

// CheckI32Vec is general register g = the int32 XMM x holds, and the branch sites taken when it holds
// another kind or a Number that is not an int32.
func (h *HotAsm) CheckI32Vec(g, x int) []int {
	h.vecKind(x)
	h.a.emit(0x48, 0x85, 0xC0) // test rax, rax
	kind := h.a.jLongCond(0x85)
	h.vecPayload(HotScratch, x)
	return append(h.F64CheckI32(g, HotScratch), kind)
}

// CheckBoolVec is general register g = the Boolean XMM x holds, and a branch site taken when it holds
// another kind.
func (h *HotAsm) CheckBoolVec(g, x int) int {
	h.vecKind(x)
	h.a.emit(0x48, 0x83, 0xF8, value.KindBool) // cmp rax, KindBool
	site := h.a.jLongCond(0x85)
	h.vecPayload(HotScratch, x)
	h.a.emit(0x66, 0x4C|byte(g>>3), 0x0F, 0x7E, 0xF0|byte(g&7)) // movq g, xmm14
	return site
}

// KindInVec is general register g = whether XMM x's kind is in mask.
func (h *HotAsm) KindInVec(g, x int, mask uint64) {
	h.a.emit(0x66, 0x48|byte(x>>3)<<2, 0x0F, 0x7E, 0xC1|byte(x&7)<<3) // movq rcx, x
	if value.UndetectableMatters(mask) {
		at := h.objectKind()
		h.vecPayload(HotScratch, x)
		h.a.emit(0x66, 0x4C, 0x0F, 0x7E, 0xF0) // movq rax, xmm14
		h.markedKind(at)
	}
	h.a.emit(0x48, 0xB8) // mov rax, mask
	h.a.u64(mask)
	h.a.emit(0x48, 0x0F, 0xA3, 0xC8) // bt rax, rcx
	h.a.emit(0x0F, 0x92, 0xC0)       // setc al
	h.a.emit(0x0F, 0xB6, 0xC0)       // movzx eax, al
	h.MoveI(g, 0)
}

// objectKind begins a test of the kind in RCX for an object or a function, returning the site of
// its branch past.
func (h *HotAsm) objectKind() int {
	h.a.emit(0x48, 0x8D, 0x41, byte(0x100-value.KindObject))        // lea rax, [rcx-KindObject]
	h.a.emit(0x48, 0x83, 0xF8, value.KindFunction-value.KindObject) // cmp rax, function less object
	h.a.emit(0x77, 0)                                               // ja past
	return len(h.a.buf)
}

// markedKind ends objectKind's test: the object whose ref EAX holds puts value.KindBitUndetectable
// in RCX when it is undetectable (docs/81).
func (h *HotAsm) markedKind(at int) {
	h.a.emit(0xF6, 0x44, 0x06, value.ObjUndetectableByteOff, value.ObjUndetectableAux) // test byte [rsi+rax+mark], mark
	h.a.emit(0x74, 5)                                                                  // jz past
	h.a.emit(0xB9)                                                                     // mov ecx, KindBitUndetectable
	h.a.u32(value.KindBitUndetectable)
	h.a.buf[at-1] = byte(len(h.a.buf) - at)
}

// StoreBoxNum stores a value that holds no ref (no barrier) into the box whose ref general register
// g holds: kind, and the payload in XMM x (fp) or general register x.
func (h *HotAsm) StoreBoxNum(g int, kind uint32, x int, fp bool) {
	h.MoveI(0, g)
	if fp {
		h.number(hotScratch2, x)                     // the kind is Number
		h.a.emit(0xF3, 0x44, 0x0F, 0x7F, 0xAC, 0x06) // movdqu [rsi+rax+body], xmm13
		h.a.u32(uint32(mem.CellHeaderSize))
		return
	}
	h.a.emit(0x48, 0xC7, 0x84, 0x06) // mov qword [rsi+rax+body], kind
	h.a.u32(uint32(mem.CellHeaderSize))
	h.a.u32(kind)
	h.rex(true, x, 0)
	h.a.emit(0x89, 0x84|byte(x&7)<<3, 0x06) // mov [rsi+rax+body+8], x
	h.a.u32(uint32(mem.CellHeaderSize) + payloadOff)
}

// Truthy is general register g = ToBoolean of window slot r for the kinds it decides inline, as
// HandTruthy does (a Boolean, undefined, null, an object, a function, a symbol, a string by its
// length, a Number), and a branch site taken for any other kind.
func (h *HotAsm) Truthy(g int, r uint16) int {
	h.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+kind]
	h.a.u32(slot(r))
	is := func(kind byte) int {
		h.a.emit(0x48, 0x83, 0xF8, kind) // cmp rax, kind
		return h.a.jLongCond(0x84)       // je
	}
	boolean := is(value.KindBool)
	no := []int{is(value.KindUndefined), is(value.KindNull)}
	object := []int{is(value.KindObject), is(value.KindFunction)}
	yes := []int{is(value.KindSymbol)}
	str := is(value.KindString)
	h.a.emit(0x48, 0x85, 0xC0) // test rax, rax: a Number
	fail := h.a.jLongCond(0x85)
	h.LoadNum(HotScratch, r)
	h.sse(0, 0x57, hotScratch2, hotScratch2)                  // xorps
	h.sse(0x66, 0x2E, HotScratch, hotScratch2)                // ucomisd: ±0 and NaN are false
	no = append(no, h.a.jLongCond(0x8A), h.a.jLongCond(0x84)) // jp, je
	yes = append(yes, h.Jump())
	for _, s := range object {
		h.Patch(s, h.Len())
	}
	h.a.emit(0x8B, 0x87) // mov eax, [rdi+payload]
	h.a.u32(slot(r) + payloadOff)
	yes, no = h.markTruthy(yes, no)
	h.Patch(str, h.Len())
	h.a.emit(0x8B, 0x87) // mov eax, [rdi+payload]
	h.a.u32(slot(r) + payloadOff)
	h.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+body]: the string's length
	h.a.u32(uint32(mem.CellHeaderSize))
	h.a.emit(0x85, 0xC0) // test eax, eax
	no = append(no, h.a.jLongCond(0x84))
	yes = append(yes, h.Jump())
	h.Patch(boolean, h.Len())
	h.LoadBool(g, r)
	done := []int{h.Jump()}
	for _, s := range yes {
		h.Patch(s, h.Len())
	}
	h.ConstI(g, 1)
	done = append(done, h.Jump())
	for _, s := range no {
		h.Patch(s, h.Len())
	}
	h.ConstI(g, 0)
	for _, s := range done {
		h.Patch(s, h.Len())
	}
	return fail
}

// markTruthy adds to yes and no the branches for the object or function whose ref EAX holds: no
// when it is undetectable (docs/81).
func (h *HotAsm) markTruthy(yes, no []int) ([]int, []int) {
	h.a.emit(0xF6, 0x44, 0x06, value.ObjUndetectableByteOff, value.ObjUndetectableAux) // test byte [rsi+rax+mark], mark
	return append(yes, h.a.jLongCond(0x84)), append(no, h.Jump())
}

// SlotIs is the branch sites taken when window slot r does not hold exactly kind and payload.
func (h *HotAsm) SlotIs(r uint16, kind, payload uint64) []int {
	var fails []int
	for i, w := range [2]uint64{kind, payload} {
		h.a.emit(0x48, 0xB8) // mov rax, w
		h.a.u64(w)
		h.a.emit(0x48, 0x39, 0x87) // cmp [rdi+slot word], rax
		h.a.u32(slot(r) + uint32(8*i))
		fails = append(fails, h.a.jLongCond(0x85))
	}
	return fails
}

// NegF is XMM d = -XMM x (the sign bit flipped: -0 and NaN included).
func (h *HotAsm) NegF(d, x int) {
	h.a.emit(0x48, 0xB8) // mov rax, the sign bit
	h.a.u64(1 << 63)
	h.movqFromRax(HotScratch)
	h.Move(d, x)
	h.sse(0x66, 0x57, d, HotScratch) // xorpd d, xmm14
}

// ShrU is XMM d = the uint32 general register x >>> (general register y & 31), as a float64.
func (h *HotAsm) ShrU(d, x, y int) {
	h.MoveI(0, x)
	h.MoveI(1, y)
	h.a.emit(0xD3, 0xE8)                                              // shr eax, cl
	h.sse(0, 0x57, d, d)                                              // xorps
	h.a.emit(0xF2, 0x48|byte(d>>3)<<2, 0x0F, 0x2A, 0xC0|byte(d&7)<<3) // cvtsi2sd d, rax: the high word is clear
}

// CountDeopt adds by (below 128) to the uint32 at arena offset at, deoptimizations counted; once it
// is limit or more, it sets the uint32 at arena offset flag to 1 and asks for a yield exit at the
// next back edge (g.stackguard0 set to stackPreempt, as Go's preemption sets it), where the runtime
// reads flag. past is the branch site taken below limit, for the code that follows to patch.
func (h *HotAsm) CountDeopt(at, by, limit, flag uint32) (past int) {
	h.a.emit(0x83, 0x86) // add dword [rsi+at], by
	h.a.u32(at)
	h.a.emit(byte(by))
	h.a.emit(0x81, 0xBE) // cmp dword [rsi+at], limit
	h.a.u32(at)
	h.a.u32(limit)
	past = h.a.jLongCond(0x82) // jb
	h.a.emit(0xC7, 0x86)       // mov dword [rsi+flag], 1
	h.a.u32(flag)
	h.a.u32(1)
	h.a.emit(0x49, 0xC7, 0x46, gStackguard0) // mov qword [r14+stackguard0], stackPreempt
	h.a.u32(stackPreempt & 0xFFFFFFFF)
	return past
}

// Stress takes one off the uint32 at arena offset at; at zero it sets it to every again and takes
// the branch site returned (baseline.Tier2Request.Stress).
func (h *HotAsm) Stress(at, every uint32) (site int) {
	h.a.emit(0x83, 0xAE) // sub dword [rsi+at], 1
	h.a.u32(at)
	h.a.emit(1)
	past := h.a.jLongCond(0x85) // jne
	h.a.emit(0xC7, 0x86)        // mov dword [rsi+at], every
	h.a.u32(at)
	h.a.u32(every)
	site = h.Jump()
	h.a.patchRel32At(past, len(h.a.buf))
	return site
}

// SetCounter sets the function's hotness counter (the u32 at counterDisp in the cell the constant
// pool's word at constDisp names, as the counting checks find it) to v: math.MaxInt32 parks it, as
// far from running out as it goes; 0 has its next check run out.
func (h *HotAsm) SetCounter(constDisp, counterDisp, v uint32) {
	h.a.emit(0x8B, 0x82) // mov eax, [rdx+constDisp]
	h.a.u32(constDisp)
	h.a.emit(0xC7, 0x84, 0x06) // mov dword [rsi+rax+counterDisp], v
	h.a.u32(counterDisp)
	h.a.u32(v)
}

// A HotOperand is a tagged operand: window slot At, constant pool entry At (Pool), the constant
// Word (Imm: kind, payload), or the tagged value XMM register Reg holds (Vec).
type HotOperand struct {
	Pool, Imm, Vec bool
	At             uint16
	Word           [2]uint64
	Reg            int
}

// load puts operand o's word w (0 kind, 1 payload) in RAX (0) or RCX (1).
func (h *HotAsm) load(r byte, o HotOperand, w int) {
	switch {
	case o.Vec:
		x := o.Reg
		if w == 1 {
			h.vecPayload(hotScratch2, x)
			x = hotScratch2
		}
		h.a.emit(0x66, 0x48|byte(x>>3)<<2|r>>3, 0x0F, 0x7E, 0xC0|byte(x&7)<<3|r&7) // movq r, x
	case o.Imm:
		h.a.emit(0x48, 0xB8|r) // mov r, imm64
		h.a.u64(o.Word[w])
	case o.Pool:
		h.a.emit(0x48, 0x8B, 0x82|r<<3) // mov r, [rdx+entry word]
		h.a.u32(slot(o.At) + uint32(8*w))
	default:
		h.a.emit(0x48, 0x8B, 0x87|r<<3) // mov r, [rdi+slot word]
		h.a.u32(slot(o.At) + uint32(8*w))
	}
}

// StrictEq is general register g = a === b for what it decides inline, as HandStrictEq does (kinds
// that differ, Numbers, the identity kinds by payload, strings by ref and two flat interned strings
// with different refs), and the branch sites taken for the rest (other strings, BigInts, kinds past
// PlainKinds).
func (h *HotAsm) StrictEq(g int, a, b HotOperand, identity, plain uint64) []int {
	var fails, yes, no []int
	h.load(0, a, 0)
	h.load(1, b, 0)
	h.a.emit(0x48, 0x39, 0xC8) // cmp rax, rcx
	diff := h.a.jLongCond(0x85)
	h.a.emit(0x48, 0x85, 0xC0) // test rax, rax: Numbers
	num := h.a.jLongCond(0x84)
	h.a.emit(0x48, 0x83, 0xF8, value.KindString) // cmp rax, KindString
	str := h.a.jLongCond(0x84)
	h.a.emit(0x48, 0x83, 0xF8, 63) // cmp rax, 63
	fails = append(fails, h.a.jLongCond(0x87))
	h.a.emit(0x48, 0xB9) // mov rcx, identity
	h.a.u64(identity)
	h.a.emit(0x48, 0x0F, 0xA3, 0xC1) // bt rcx, rax
	fails = append(fails, h.a.jLongCond(0x83))
	h.load(0, a, 1)
	h.load(1, b, 1)
	h.a.emit(0x48, 0x39, 0xC8) // cmp rax, rcx
	yes = append(yes, h.a.jLongCond(0x84))
	no = append(no, h.Jump())
	h.Patch(num, h.Len())
	h.load(0, a, 1)
	h.movqFromRax(HotScratch)
	h.load(0, b, 1)
	h.movqFromRax(hotScratch2)
	h.sse(0x66, 0x2E, HotScratch, hotScratch2)                // ucomisd
	no = append(no, h.a.jLongCond(0x85), h.a.jLongCond(0x8A)) // jne, jp: unequal or NaN
	yes = append(yes, h.Jump())
	h.Patch(str, h.Len())
	h.load(0, a, 1)
	h.load(1, b, 1)
	h.a.emit(0x39, 0xC8) // cmp eax, ecx: one cell
	yes = append(yes, h.a.jLongCond(0x84))
	for _, sib := range []byte{0x06, 0x0E} { // [rsi+rax], [rsi+rcx]
		h.a.emit(0x80, 0x3C, sib, value.TagConsString) // cmp byte [rsi+ref], TagConsString
		fails = append(fails, h.a.jLongCond(0x84))
		h.a.emit(0x66, 0xF7, 0x44, sib, 2) // test word [rsi+ref+aux], StrInterned
		h.a.emit(byte(value.StrInterned), byte(value.StrInterned>>8))
		fails = append(fails, h.a.jLongCond(0x84))
	}
	no = append(no, h.Jump()) // two interned strings, two cells: two names
	h.Patch(diff, h.Len())
	h.a.emit(0x48, 0x83, 0xF8, 63) // cmp rax, 63
	fails = append(fails, h.a.jLongCond(0x87))
	h.a.emit(0x48, 0x83, 0xF9, 63) // cmp rcx, 63
	fails = append(fails, h.a.jLongCond(0x87))
	h.a.emit(0x66, 0x4C, 0x0F, 0x6E, 0xF1) // movq xmm14, rcx: b's kind
	h.a.emit(0x48, 0xB9)                   // mov rcx, plain
	h.a.u64(plain)
	h.a.emit(0x48, 0x0F, 0xA3, 0xC1) // bt rcx, rax
	fails = append(fails, h.a.jLongCond(0x83))
	h.a.emit(0x66, 0x4C, 0x0F, 0x7E, 0xF0) // movq rax, xmm14
	h.a.emit(0x48, 0x0F, 0xA3, 0xC1)       // bt rcx, rax
	fails = append(fails, h.a.jLongCond(0x83))
	no = append(no, h.Jump())
	for _, s := range yes {
		h.Patch(s, h.Len())
	}
	h.ConstI(g, 1)
	done := h.Jump()
	for _, s := range no {
		h.Patch(s, h.Len())
	}
	h.ConstI(g, 0)
	h.Patch(done, h.Len())
	return fails
}

// StrictEqConst is general register g = a === c for the constant c of kind and payload bits, a
// Number not a NaN, undefined, null or a Boolean.
func (h *HotAsm) StrictEqConst(g int, a HotOperand, kind, bits uint64) {
	ne := h.StrictNeConst(a, kind, bits)
	h.ConstI(g, 1)
	done := h.Jump()
	for _, s := range ne {
		h.Patch(s, h.Len())
	}
	h.ConstI(g, 0)
	h.Patch(done, h.Len())
}

// StrictNeConst is the branch sites taken when a !== c, for c as StrictEqConst takes it: a is of
// another kind, or its payload has other bits (either zero for a Number zero).
func (h *HotAsm) StrictNeConst(a HotOperand, kind, bits uint64) []int {
	if kind != value.KindNumber && !a.Vec && !a.Imm && !a.Pool {
		var fails []int
		for i, w := range [2]uint64{kind, bits} {
			h.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+word], imm8
			h.a.u32(slot(a.At) + uint32(8*i))
			h.a.emit(byte(w))
			fails = append(fails, h.a.jLongCond(0x85))
		}
		return fails
	}
	h.load(0, a, 0)
	h.a.emit(0x48, 0x83, 0xF8, byte(kind)) // cmp rax, kind
	other := h.a.jLongCond(0x85)
	h.load(0, a, 1)
	switch {
	case kind == value.KindNumber && bits&^(1<<63) == 0:
		h.a.emit(0x48, 0xD1, 0xE0) // shl rax, 1
	case kind == value.KindNumber:
		h.a.emit(0x48, 0xB9) // mov rcx, bits
		h.a.u64(bits)
		h.a.emit(0x48, 0x39, 0xC8) // cmp rax, rcx
	default:
		h.a.emit(0x48, 0x83, 0xF8, byte(bits)) // cmp rax, bits
	}
	return []int{other, h.a.jLongCond(0x85)}
}

// StoreBoxVec stores XMM x, a tagged value, into the box whose ref general register g holds, with
// the collector's barrier as STOREBOX has it: a value holding a ref goes into an old box only when
// the box is already remembered; the branch sites are taken otherwise (Go remembers it).
func (h *HotAsm) StoreBoxVec(g, x int) []int {
	h.MoveI(0, g)
	h.a.emit(0x66, 0x48|byte(x>>3)<<2, 0x0F, 0x7E, 0xC1|byte(x&7)<<3) // movq rcx, x: the kind
	h.a.emit(0x48, 0x83, 0xF9, value.KindNull)                        // cmp rcx, KindNull
	ref := h.a.jLongCond(0x87)                                        // ja: a ref
	h.a.emit(0x48, 0x83, 0xF9, value.KindString)                      // cmp rcx, KindString
	str := h.a.jLongCond(0x84)
	plain := h.Jump()
	h.Patch(ref, h.Len())
	h.Patch(str, h.Len())
	h.a.emit(0xF6, 0x44, 0x06, 1, mem.FlagOld) // test byte [rsi+rax+gcflags], FlagOld: a young box
	young := h.a.jLongCond(0x84)
	h.a.emit(0xF6, 0x44, 0x06, 1, mem.FlagRemembered) // test byte [rsi+rax+gcflags], FlagRemembered
	fails := []int{h.a.jLongCond(0x84)}
	h.Patch(plain, h.Len())
	h.Patch(young, h.Len())
	h.a.emit(0xF3)
	if x >= 8 {
		h.a.emit(0x44)
	}
	h.a.emit(0x0F, 0x7F, 0x84|byte(x&7)<<3, 0x06) // movdqu [rsi+rax+body], x
	h.a.u32(uint32(mem.CellHeaderSize))
	return fails
}

// StoreBoxImm stores the constant kind, payload, which holds no ref (no barrier), into the box whose
// ref general register g holds.
func (h *HotAsm) StoreBoxImm(g int, kind uint32, payload uint64) {
	h.MoveI(0, g)
	h.a.emit(0x48, 0xC7, 0x84, 0x06) // mov qword [rsi+rax+body], kind
	h.a.u32(uint32(mem.CellHeaderSize))
	h.a.u32(kind)
	h.a.emit(0x48, 0xB9) // mov rcx, payload
	h.a.u64(payload)
	h.a.emit(0x48, 0x89, 0x8C, 0x06) // mov [rsi+rax+body+8], rcx
	h.a.u32(uint32(mem.CellHeaderSize) + payloadOff)
}
