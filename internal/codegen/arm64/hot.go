//go:build arm64

package arm64

import (
	"encoding/binary"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// HotFPRegs is how many D registers tier-2 code allocates Numbers to: D0-D29. D30 and D31 are its
// scratch.
const HotFPRegs = 30

// HotScratch is the scratch D register; D31 (Q31) is the second.
const HotScratch = 30

// HotGPRegs is the general registers tier-2 code allocates int32s and booleans to: X3-X8 and
// X10-X15. X9, X16 and X17 are its scratch; X0-X2 hold the window, the arena and the constant pool.
var HotGPRegs = []int{3, 4, 5, 6, 7, 8, 10, 11, 12, 13, 14, 15}

// HotMaxSlot bounds the window slots tier-2 code addresses: a payload a scaled 12-bit offset reaches.
const HotMaxSlot = (8*0xFFF - payloadOff) / slotSize

// A HotAsm assembles a tier-2 function's body (docs/74 §4). The frame is the baseline frame (window
// at X0, arena at X1, constant pool at X2); Numbers live in D registers between safe points and in
// their window slots throughout. Branch sites and targets are offsets in the body; a target before it
// (the function's baseline code, which the body follows in the same page) is negative.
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

func hotSlot(r uint16) uint32 { return uint32(r) * slotSize }

// LoadNum loads the Number in window slot r into D x.
func (h *HotAsm) LoadNum(x int, r uint16) {
	h.a.emit32(0xFD400000 | (hotSlot(r)+payloadOff)/8<<10 | uint32(regWindow)<<5 | uint32(x))
}

// StoreNum stores D x into window slot r as a Number: its kind (Number is 0) and payload.
func (h *HotAsm) StoreNum(r uint16, x int) {
	h.a.emit32(0xF9000000 | hotSlot(r)/8<<10 | uint32(regWindow)<<5 | 31) // str xzr, [x0, kind]
	h.a.emit32(0xFD000000 | (hotSlot(r)+payloadOff)/8<<10 | uint32(regWindow)<<5 | uint32(x))
}

// GuardNum is a branch site taken when window slot r holds no Number.
func (h *HotAsm) GuardNum(r uint16) int {
	h.a.ldrX(9, regWindow, hotSlot(r))
	at := len(h.a.buf)
	h.a.emit32(0xB5000000 | 9) // cbnz x9
	return at
}

// hotArith is FADD, FSUB, FMUL and FDIV (double), by + - * /.
var hotArith = [4]uint32{0x1E602800, 0x1E603800, 0x1E600800, 0x1E601800}

// Arith is D d = D x op D y, op 0..3 for + - * /.
func (h *HotAsm) Arith(op, d, x, y int) {
	h.a.emit32(hotArith[op] | uint32(y)<<16 | uint32(x)<<5 | uint32(d))
}

// Canon makes a NaN in D x the canonical NaN, the one a slot holds.
func (h *HotAsm) Canon(x int) {
	h.a.emit32(0x1E602000 | uint32(x)<<16 | uint32(x)<<5) // fcmp dx, dx
	h.a.emit32(0x54000000 | 3<<5 | 7)                     // b.vc past the fix
	h.a.emit32(0xD2E00000 | 0x7ff8<<5 | 9)                // movz x9, #0x7ff8, lsl #48
	h.a.emit32(0x9E670000 | 9<<5 | uint32(x))             // fmov dx, x9
}

// Move is Q d = Q s: a float64 or a whole tagged value.
func (h *HotAsm) Move(d, s int) {
	if d != s {
		h.a.emit32(0x4EA01C00 | uint32(s)<<16 | uint32(s)<<5 | uint32(d)) // mov vd.16b, vs.16b
	}
}

// Const loads the Number of bits into D x.
func (h *HotAsm) Const(x int, bits uint64) {
	if bits == 0 {
		h.a.emit32(0x9E670000 | 31<<5 | uint32(x)) // fmov dx, xzr
		return
	}
	h.a.movImm64(9, bits)
	h.a.emit32(0x9E670000 | 9<<5 | uint32(x)) // fmov dx, x9
}

// hotCmpFail is the condition under which x < y, x <= y, x > y or x >= y fails after FCMP x, y, NaN
// (unordered) included: PL, HI, LE and LT.
var hotCmpFail = [4]uint32{5, 8, 13, 11}

// CmpJump compares D x and D y for x < y, x <= y, x > y or x >= y by sel and returns a branch site
// taken when the comparison fails, NaN included.
func (h *HotAsm) CmpJump(sel, x, y int) int {
	h.a.emit32(0x1E602000 | uint32(y)<<16 | uint32(x)<<5) // fcmp dx, dy
	at := len(h.a.buf)
	h.a.emit32(0x54000000 | hotCmpFail[sel])
	return at
}

// Jump is an unconditional branch site.
func (h *HotAsm) Jump() int { return h.a.bUncond() }

// Copy copies window slot from to window slot to.
func (h *HotAsm) Copy(to, from uint16) {
	if to == from {
		return
	}
	h.a.emit32(0x3DC00000 | hotSlot(from)/16<<10 | uint32(regWindow)<<5 | 31) // ldr q31, [x0, from]
	h.a.emit32(0x3D800000 | hotSlot(to)/16<<10 | uint32(regWindow)<<5 | 31)   // str q31, [x0, to]
}

// Entry is the body's entry check, and its branch site to the interrupt stub: when Go asks the
// goroutine to stop (g.stackguard0 is stackPreempt, through X28), an interrupt takes the site and
// anything else yields, exit 0, which resumes the baseline code past its own entry check (the
// baseline entry check's yield is its code's first).
func (h *HotAsm) Entry() int {
	h.a.ldrX(9, 28, gStackguard0)
	h.a.emit32(0x91000000 | -stackPreempt<<10 | 9<<5 | 9) // add x9, x9, #-stackPreempt
	running := len(h.a.buf)
	h.a.emit32(0xB5000000 | 9) // cbnz x9, past the check
	at := h.Yield(0)
	binary.LittleEndian.PutUint32(h.a.buf[running:], 0xB5000000|uint32((len(h.a.buf)-running)/4)<<5|9)
	return at
}

// Yield is the exit that gives Go the goroutine, yield exit k, unless an interrupt is set, which
// takes the returned branch site.
func (h *HotAsm) Yield(k int) int {
	h.a.ldrW(9, regArena, mem.HdrInterrupt)
	at := len(h.a.buf)
	h.a.emit32(0x35000000 | 9) // cbnz w9
	h.a.movImm64Full(0, YieldExitFlag|uint64(k))
	h.a.ret()
	return at
}

// BackEdge is a loop's check ahead of its back edge: a branch site, to a deopt, taken when
// Go asks the goroutine to stop (g.stackguard0 is stackPreempt, through X28).
func (h *HotAsm) BackEdge() int {
	h.a.ldrX(9, 28, gStackguard0)
	h.a.emit32(0x91000000 | -stackPreempt<<10 | 9<<5 | 9) // add x9, x9, #-stackPreempt
	at := len(h.a.buf)
	h.a.emit32(0xB4000000 | 9) // cbz x9
	return at
}

// Patch points the branch site at (a B, B.cond, CBZ or CBNZ) to target; false when it cannot reach.
func (h *HotAsm) Patch(at, target int) bool {
	d := (target - at) / 4
	w := binary.LittleEndian.Uint32(h.a.buf[at:])
	if w&0xFC000000 == 0x14000000 {
		if d < -1<<25 || d >= 1<<25 {
			return false
		}
		binary.LittleEndian.PutUint32(h.a.buf[at:], 0x14000000|uint32(d)&0x3FFFFFF)
		return true
	}
	if d < -1<<18 || d >= 1<<18 {
		return false
	}
	binary.LittleEndian.PutUint32(h.a.buf[at:], w&^(0x7FFFF<<5)|uint32(d)&0x7FFFF<<5)
	return true
}

// PatchSite writes off, the code offset of a call template's resume, into its record word1 at body
// offset at (EdgeSite).
func (h *HotAsm) PatchSite(at int, off uint32) { PatchSite(h.a.buf, at, off) }

// PatchTemplateEdge points a template's edge, a B, at body offset at to target.
func (h *HotAsm) PatchTemplateEdge(at, target int) bool { return h.Patch(at, target) }

// PatchHandoff sets the exit code of a template's handoff at body offset at.
func (h *HotAsm) PatchHandoff(at int, pc uint32, next int32, call bool) {
	x := HandoffExit(pc, next)
	if call {
		x |= HandoffCallFlag
	}
	PatchChain(h.a.buf, at, x)
}

// MoveI is the general register d = s (32 bits, zero-extended).
func (h *HotAsm) MoveI(d, s int) {
	if d != s {
		h.a.emit32(0x2A0003E0 | uint32(s)<<16 | uint32(d)) // mov wd, ws
	}
}

// ConstI is general register g = x (zero-extended).
func (h *HotAsm) ConstI(g int, x uint32) {
	h.a.emit32(0x52800000 | (x&0xFFFF)<<5 | uint32(g)) // movz wg, lo
	if x>>16 != 0 {
		h.a.emit32(0x72A00000 | (x>>16)<<5 | uint32(g)) // movk wg, hi, lsl 16
	}
}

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

// hotIntOps is ADDS, SUBS, AND, ORR, EOR (W) by operator, and the shifts LSLV and ASRV.
var hotIntOps = [8]uint32{0x2B000000, 0x6B000000, 0x0A000000, 0x2A000000, 0x4A000000, 0, 0x1AC02000, 0x1AC02800}

// bcond is a B.cond site.
func (h *HotAsm) bcond(cond uint32) int {
	at := len(h.a.buf)
	h.a.emit32(0x54000000 | cond)
	return at
}

// IntOp is general register d = x op y (int32), and the branch sites taken when + - * overflow or *
// makes -0. The result goes through W9, so d may be x or y.
func (h *HotAsm) IntOp(op, d, x, y int) []int {
	var fails []int
	if op == HotMul {
		h.a.emit32(0x9B207C00 | uint32(y)<<16 | uint32(x)<<5 | 9)  // smull x9, wx, wy
		h.a.emit32(0xEB20C000 | 9<<16 | 9<<5 | 31)                 // cmp x9, w9, sxtw
		fails = append(fails, h.bcond(1))                          // b.ne: past int32
		h.a.emit32(0x35000000 | 4<<5 | 9)                          // cbnz w9, past the -0 test
		h.a.emit32(0x2A000000 | uint32(y)<<16 | uint32(x)<<5 | 16) // orr w16, wx, wy
		h.a.emit32(0x7100001F | 16<<5)                             // cmp w16, #0
		fails = append(fails, h.bcond(11))                         // b.lt: a negative operand makes the 0 a -0
	} else {
		h.a.emit32(hotIntOps[op] | uint32(y)<<16 | uint32(x)<<5 | 9)
		if op <= HotSub {
			fails = append(fails, h.bcond(6)) // b.vs
		}
	}
	h.MoveI(d, 9)
	return fails
}

// IntOpTo is IntOp computed in d itself: d may be x but for *, and y but for - and *. When + or -
// overflows into a d that was an operand, IntUndo makes it that operand again.
func (h *HotAsm) IntOpTo(op, d, x, y int) []int {
	if op == HotMul {
		return h.IntOp(op, d, x, y)
	}
	h.a.emit32(hotIntOps[op] | uint32(y)<<16 | uint32(x)<<5 | uint32(d))
	if op <= HotSub {
		return []int{h.bcond(6)} // b.vs
	}
	return nil
}

// IntUndo is general register d = d - y after an IntOpTo + overflowed into it, d + y after a -.
func (h *HotAsm) IntUndo(op, d, y int) {
	if op == HotAdd {
		h.a.emit32(0x4B000000 | uint32(y)<<16 | uint32(d)<<5 | uint32(d)) // sub wd, wd, wy
		return
	}
	h.a.emit32(0x0B000000 | uint32(y)<<16 | uint32(d)<<5 | uint32(d)) // add wd, wd, wy
}

// IntImm reports whether IntOpImm has operator op with constant k: + and - of up to 12 bits, the
// shifts.
func (h *HotAsm) IntImm(op int, k int32) bool {
	switch op {
	case HotAdd, HotSub:
		return k > -4096 && k < 4096
	case HotShl, HotSar:
		return true
	}
	return false
}

// IntOpImm is IntOpTo with the constant k for y (IntImm).
func (h *HotAsm) IntOpImm(op, d, x int, k int32) []int {
	switch op {
	case HotShl:
		s := uint32(k & 31)
		h.a.emit32(0x53000000 | (-s&31)<<16 | (31-s)<<10 | uint32(x)<<5 | uint32(d)) // lsl wd, wx, #s
		return nil
	case HotSar:
		h.a.emit32(0x13000000 | uint32(k&31)<<16 | 31<<10 | uint32(x)<<5 | uint32(d)) // asr wd, wx, #s
		return nil
	}
	if op == HotSub {
		k = -k
	}
	if k >= 0 {
		h.a.emit32(0x31000000 | uint32(k)<<10 | uint32(x)<<5 | uint32(d)) // adds wd, wx, #k
	} else {
		h.a.emit32(0x71000000 | uint32(-k)<<10 | uint32(x)<<5 | uint32(d)) // subs wd, wx, #-k
	}
	return []int{h.bcond(6)}
}

// IntUndoImm is IntUndo of an IntOpImm.
func (h *HotAsm) IntUndoImm(op, d int, k int32) {
	if op == HotSub {
		k = -k
	}
	if k >= 0 {
		h.a.emit32(0x51000000 | uint32(k)<<10 | uint32(d)<<5 | uint32(d)) // sub wd, wd, #k
	} else {
		h.a.emit32(0x11000000 | uint32(-k)<<10 | uint32(d)<<5 | uint32(d)) // add wd, wd, #-k
	}
}

// ModI32 is general register d = x % y (int32, the sign of x), and the branch sites taken when y is 0
// (NaN) or the result is -0 (x negative, y dividing it). SDIV neither traps on 0 nor on MinInt32 / -1.
func (h *HotAsm) ModI32(d, x, y int) []int {
	fails := []int{len(h.a.buf)}
	h.a.emit32(0x34000000 | uint32(y))                                // cbz wy
	h.a.emit32(0x1AC00C00 | uint32(y)<<16 | uint32(x)<<5 | 9)         // sdiv w9, wx, wy
	h.a.emit32(0x1B008000 | uint32(y)<<16 | uint32(x)<<10 | 9<<5 | 9) // msub w9, w9, wy, wx
	h.a.emit32(0x35000000 | 3<<5 | 9)                                 // cbnz w9, past the -0 test
	h.a.emit32(0x7100001F | uint32(x)<<5)                             // cmp wx, #0
	fails = append(fails, h.bcond(11))                                // b.lt: -0
	h.MoveI(d, 9)
	return fails
}

// NegI is d = -x, and the branch sites taken for -0 (x is 0) and an overflow (x is MinInt32).
func (h *HotAsm) NegI(d, x int) []int {
	h.a.emit32(0x6B0003E0 | uint32(x)<<16 | 9) // negs w9, wx
	fails := []int{h.bcond(6)}
	fails = append(fails, len(h.a.buf))
	h.a.emit32(0x34000000 | 9) // cbz w9
	h.MoveI(d, 9)
	return fails
}

// NotI is d = ^x.
func (h *HotAsm) NotI(d, x int) { h.a.emit32(0x2A2003E0 | uint32(x)<<16 | uint32(d)) }

// I32ToF64 is D x = float64(general register g).
func (h *HotAsm) I32ToF64(x, g int) { h.a.emit32(0x1E620000 | uint32(g)<<5 | uint32(x)) }

// F64CheckI32 is general register g = D x as an int32, and the branch site taken when x is not one:
// not integral, out of range, NaN or -0, which the round trip through the int32 does not give back bit
// for bit. g is written before the branch.
func (h *HotAsm) F64CheckI32(g, x int) []int {
	h.a.emit32(0x1E780000 | uint32(x)<<5 | uint32(g)) // fcvtzs wg, dx
	h.a.emit32(0x1E620000 | uint32(g)<<5 | 31)        // scvtf d31, wg
	h.a.emit32(0x9E660000 | 31<<5 | 16)               // fmov x16, d31
	h.a.emit32(0x9E660000 | uint32(x)<<5 | 17)        // fmov x17, dx
	h.a.emit32(0xEB00001F | 17<<16 | 16<<5)           // cmp x16, x17
	return []int{h.bcond(1)}                          // b.ne
}

// CheckI32 is general register g = window slot r as an int32, and the branch sites taken when the
// slot holds no Number or one that is not an int32.
func (h *HotAsm) CheckI32(g int, r uint16) []int {
	kind := h.GuardNum(r)
	h.LoadNum(HotScratch, r)
	return append(h.F64CheckI32(g, HotScratch), kind)
}

// CheckBool is general register g = window slot r's Boolean, and a branch site taken when the slot
// holds another kind.
func (h *HotAsm) CheckBool(g int, r uint16) int {
	h.a.ldrX(9, regWindow, hotSlot(r))
	h.a.emit32(0xF100041F | 9<<5) // cmp x9, #KindBool
	fail := h.bcond(1)
	h.LoadBool(g, r)
	return fail
}

// LoadBool is general register g = window slot r's payload, a Boolean's 0 or 1.
func (h *HotAsm) LoadBool(g int, r uint16) { h.a.ldrX(byte(g), regWindow, hotSlot(r)+payloadOff) }

// LoadI32 is general register g = the int32 window slot r holds as a Number.
func (h *HotAsm) LoadI32(g int, r uint16) {
	h.LoadNum(31, r)
	h.a.emit32(0x1E780000 | 31<<5 | uint32(g)) // fcvtzs wg, d31
}

// StoreI32 stores general register g into window slot r as a Number.
func (h *HotAsm) StoreI32(r uint16, g int) {
	h.I32ToF64(HotScratch, g)
	h.StoreNum(r, HotScratch)
}

// StoreBool stores general register g (0 or 1) into window slot r as a Boolean.
func (h *HotAsm) StoreBool(r uint16, g int) {
	h.a.movz(16, 1, 0)
	h.a.strX(16, regWindow, hotSlot(r))
	h.a.strX(byte(g), regWindow, hotSlot(r)+payloadOff)
}

// StoreTagged stores the tagged value kind, payload into window slot r.
func (h *HotAsm) StoreTagged(r uint16, kind, payload uint64) {
	for i, w := range [2]uint64{kind, payload} {
		x := byte(31) // xzr
		if w != 0 {
			h.a.movImm64(9, w)
			x = 9
		}
		h.a.strX(x, regWindow, hotSlot(r)+uint32(8*i))
	}
}

// hotIntCond is the condition of < <= > >= == != on signed int32s: LT, LE, GT, GE, EQ, NE.
var hotIntCond = [6]uint32{11, 13, 12, 10, 0, 1}

// CmpI is a compare of general registers x and y, which BranchI and SetI read.
func (h *HotAsm) CmpI(x, y int) { h.a.emit32(0x6B00001F | uint32(y)<<16 | uint32(x)<<5) }

// BranchI is a branch site taken when the CmpI before it fails for sel (< <= > >= == != by 0..5).
func (h *HotAsm) BranchI(sel int) int { return h.bcond(hotIntCond[sel] ^ 1) }

// SetI is general register d = the CmpI before it holds for sel (0 or 1).
func (h *HotAsm) SetI(sel, d int) {
	h.a.emit32(0x1A9F07E0 | (hotIntCond[sel]^1)<<12 | uint32(d)) // cset wd, cond
}

// CmpF compares D x and y for sel 0..5 (< <= > >= == !=) and returns the branch sites taken when the
// comparison fails (NaN: < <= > >= == fail, != holds).
func (h *HotAsm) CmpF(sel, x, y int) []int {
	if sel < 4 {
		return []int{h.CmpJump(sel, x, y)}
	}
	h.a.emit32(0x1E602000 | uint32(y)<<16 | uint32(x)<<5) // fcmp dx, dy
	if sel == 4 {
		return []int{h.bcond(1)} // b.ne: unordered too
	}
	return []int{h.bcond(0)} // b.eq: equal and ordered
}

// BranchIHolds is a branch site taken when the CmpI before it holds for sel.
func (h *HotAsm) BranchIHolds(sel int) int { return h.bcond(hotIntCond[sel]) }

// TestBoolSet is a branch site taken when general register g is not 0.
func (h *HotAsm) TestBoolSet(g int) int {
	at := len(h.a.buf)
	h.a.emit32(0x35000000 | uint32(g)) // cbnz wg
	return at
}

// TestBool is a branch site taken when general register g is 0.
func (h *HotAsm) TestBool(g int) int {
	at := len(h.a.buf)
	h.a.emit32(0x34000000 | uint32(g)) // cbz wg
	return at
}

// XorBool is d = x ^ 1.
func (h *HotAsm) XorBool(d, x int) { h.a.emit32(0x52000000 | uint32(x)<<5 | uint32(d)) }

// SetBool is general register d = 1 when none of the branch sites fails was taken, else 0: the
// sites are patched here.
func (h *HotAsm) SetBool(d int, fails []int) {
	h.ConstI(d, 1)
	h.a.emit32(0x14000000 | 2) // b past
	for _, f := range fails {
		h.Patch(f, len(h.a.buf))
	}
	h.ConstI(d, 0)
}

// KindIn is general register g = whether window slot r's kind is in mask (bit k for kind k).
func (h *HotAsm) KindIn(g int, r uint16, mask uint64) {
	h.a.ldrX(9, regWindow, hotSlot(r))
	if value.UndetectableMatters(mask) {
		past := h.objectKind()
		h.a.ldrX(16, regWindow, hotSlot(r)+payloadOff)
		h.markedKind(past)
	}
	h.a.movImm64(16, mask)
	h.a.emit32(0x9AC02400 | 9<<16 | 16<<5 | 16) // lsrv x16, x16, x9
	h.a.emit32(0x12000000 | 16<<5 | uint32(g))  // and wg, w16, #1
}

// HotMaxConst bounds the constant pool entries CopyConst reaches: a scaled 12-bit offset.
const HotMaxConst = 0xFFF

// CopyConst copies constant pool entry k to window slot to.
func (h *HotAsm) CopyConst(to, k uint16) {
	h.a.emit32(0x3DC00000 | hotSlot(k)/16<<10 | 2<<5 | 31)                  // ldr q31, [x2, k]
	h.a.emit32(0x3D800000 | hotSlot(to)/16<<10 | uint32(regWindow)<<5 | 31) // str q31, [x0, to]
}

// Tagged values live in Q registers whole: the kind in the low doubleword, the payload in the high.

// LoadVec loads window slot r, a tagged value, into Q x.
func (h *HotAsm) LoadVec(x int, r uint16) {
	h.a.emit32(0x3DC00000 | hotSlot(r)/16<<10 | uint32(regWindow)<<5 | uint32(x)) // ldr qx, [x0, r]
}

// StoreVec stores Q x, a tagged value, into window slot r.
func (h *HotAsm) StoreVec(r uint16, x int) {
	h.a.emit32(0x3D800000 | hotSlot(r)/16<<10 | uint32(regWindow)<<5 | uint32(x)) // str qx, [x0, r]
}

// arenaAddr is X9 = the arena address of the ref in W g.
func (h *HotAsm) arenaAddr(g int) {
	h.a.emit32(0x8B204000 | uint32(g)<<16 | uint32(regArena)<<5 | 9) // add x9, x1, wg, uxtw
}

// LoadBox loads the value of the box whose ref general register g holds into Q x.
func (h *HotAsm) LoadBox(x, g int) {
	h.arenaAddr(g)
	h.a.emit32(0x3CC00000 | uint32(mem.CellHeaderSize)<<12 | 9<<5 | uint32(x)) // ldur qx, [x9, body]
}

// UpvalBox is general register g = the ref of upvalue b's box of the closure in window slot fn.
func (h *HotAsm) UpvalBox(g int, fn, b uint16) {
	h.a.ldrX(9, regWindow, hotSlot(fn)+payloadOff)
	h.upvalOf(g, b)
}

// upvalOf is general register g = the ref of upvalue b's box of the closure whose ref W9 holds.
func (h *HotAsm) upvalOf(g int, b uint16) {
	for i, off := range []uint32{uint32(mem.CellHeaderSize) + value.ObjInternalOff, uint32(mem.CellHeaderSize) + value.FuncUpvalsOff,
		uint32(mem.CellHeaderSize) + 4*uint32(b)} {
		h.arenaAddr(9)
		t := byte(9)
		if i == 2 {
			t = byte(g)
		}
		h.a.ldrW(t, 9, off)
	}
}

// StoreBoxRef stores general register g, a box's ref, into window slot r as the box value.
func (h *HotAsm) StoreBoxRef(r uint16, g int) {
	h.a.movz(9, value.KindBox, 0)
	h.a.strX(9, regWindow, hotSlot(r))
	h.a.strX(byte(g), regWindow, hotSlot(r)+payloadOff)
}

// vecKind is X9 = Q x's kind.
func (h *HotAsm) vecKind(x int) { h.a.emit32(0x9E660000 | uint32(x)<<5 | 9) } // fmov x9, dx

// CheckInit is a branch site taken when Q x holds the dead zone's sentinel (KindMissing).
func (h *HotAsm) CheckInit(x int) int {
	h.vecKind(x)
	h.a.emit32(0xF100001F | value.KindMissing<<10 | 9<<5) // cmp x9, #KindMissing
	return h.bcond(0)
}

// CheckF64Vec is D d = the Number Q x holds, and a branch site taken when it holds another kind.
func (h *HotAsm) CheckF64Vec(d, x int) int {
	h.vecKind(x)
	at := len(h.a.buf)
	h.a.emit32(0xB5000000 | 9)                        // cbnz x9
	h.a.emit32(0x5E180400 | uint32(x)<<5 | uint32(d)) // mov dd, vx.d[1]
	return at
}

// CheckI32Vec is general register g = the int32 Q x holds, and the branch sites taken when it holds
// another kind or a Number that is not an int32.
func (h *HotAsm) CheckI32Vec(g, x int) []int {
	kind := h.CheckF64Vec(HotScratch, x)
	return append(h.F64CheckI32(g, HotScratch), kind)
}

// CheckBoolVec is general register g = the Boolean Q x holds, and a branch site taken when it holds
// another kind.
func (h *HotAsm) CheckBoolVec(g, x int) int {
	h.vecKind(x)
	h.a.emit32(0xF100041F | 9<<5) // cmp x9, #KindBool
	site := h.bcond(1)
	h.a.emit32(0x4E183C00 | uint32(x)<<5 | uint32(g)) // umov xg, vx.d[1]
	return site
}

// KindInVec is general register g = whether Q x's kind is in mask.
func (h *HotAsm) KindInVec(g, x int, mask uint64) {
	h.vecKind(x)
	if value.UndetectableMatters(mask) {
		past := h.objectKind()
		h.a.emit32(0x4E183C00 | uint32(x)<<5 | 16) // umov x16, vx.d[1]
		h.markedKind(past)
	}
	h.a.movImm64(16, mask)
	h.a.emit32(0x9AC02400 | 9<<16 | 16<<5 | 16) // lsrv x16, x16, x9
	h.a.emit32(0x12000000 | 16<<5 | uint32(g))  // and wg, w16, #1
}

// objectKind begins a test of the kind in X9 for an object or a function, returning the site of its
// branch past.
func (h *HotAsm) objectKind() int {
	h.a.emit32(0xD1000000 | value.KindObject<<10 | 9<<5 | 16) // sub x16, x9, #KindObject
	h.a.cmpXImm(16, value.KindFunction-value.KindObject)
	return h.bcond(8) // b.hi
}

// markTest sets Z clear when the object or function whose ref X16 holds is undetectable (docs/81).
func (h *HotAsm) markTest() {
	h.a.emit32(0x8B204000 | 16<<16 | uint32(regArena)<<5 | 16)             // add x16, x1, w16, uxtw
	h.a.emit32(0x39400000 | value.ObjUndetectableByteOff<<10 | 16<<5 | 16) // ldrb w16, [x16, #mark byte]
	h.a.emit32(0x7200001F | 16<<5)                                         // tst w16, #ObjUndetectableAux
}

// markedKind ends objectKind's test: the object whose ref X16 holds puts value.KindBitUndetectable
// in X9 when it is undetectable.
func (h *HotAsm) markedKind(past int) {
	h.markTest()
	unmarked := h.bcond(0) // b.eq
	h.a.movz(9, value.KindBitUndetectable, 0)
	h.Patch(past, h.Len())
	h.Patch(unmarked, h.Len())
}

// markTruthy adds to yes and no the branches for the object or function whose ref X16 holds: no
// when it is undetectable.
func (h *HotAsm) markTruthy(yes, no []int) ([]int, []int) {
	h.markTest()
	return append(yes, h.bcond(0)), append(no, h.Jump())
}

// StoreBoxNum stores a value that holds no ref (no barrier) into the box whose ref general register
// g holds: kind, and the payload in D x (fp) or general register x.
func (h *HotAsm) StoreBoxNum(g int, kind uint32, x int, fp bool) {
	h.arenaAddr(g)
	h.a.movz(16, uint16(kind), 0)
	h.a.strX(16, 9, uint32(mem.CellHeaderSize))
	if fp {
		h.a.emit32(0xFD000000 | (uint32(mem.CellHeaderSize)+payloadOff)/8<<10 | 9<<5 | uint32(x)) // str dx, [x9, payload]
	} else {
		h.a.strX(byte(x), 9, uint32(mem.CellHeaderSize)+payloadOff)
	}
}

// Truthy is general register g = ToBoolean of window slot r for the kinds it decides inline, as
// HandTruthy does (a Boolean, undefined, null, an object, a function, a symbol, a string by its
// length, a Number), and a branch site taken for any other kind.
func (h *HotAsm) Truthy(g int, r uint16) int {
	h.a.ldrX(9, regWindow, hotSlot(r))
	is := func(kind uint32) int {
		h.a.emit32(0xF100001F | kind<<10 | 9<<5) // cmp x9, #kind
		return h.bcond(0)                        // b.eq
	}
	boolean := is(value.KindBool)
	no := []int{is(value.KindUndefined), is(value.KindNull)}
	object := []int{is(value.KindObject), is(value.KindFunction)}
	yes := []int{is(value.KindSymbol)}
	str := is(value.KindString)
	fail := len(h.a.buf)
	h.a.emit32(0xB5000000 | 9) // cbnz x9: not a Number
	h.LoadNum(HotScratch, r)
	h.a.emit32(0x1E602008 | HotScratch<<5)  // fcmp d30, #0.0: ±0 and NaN are false
	no = append(no, h.bcond(0), h.bcond(6)) // b.eq, b.vs
	yes = append(yes, h.Jump())
	for _, s := range object {
		h.Patch(s, h.Len())
	}
	h.a.ldrX(16, regWindow, hotSlot(r)+payloadOff)
	yes, no = h.markTruthy(yes, no)
	h.Patch(str, h.Len())
	h.a.ldrX(16, regWindow, hotSlot(r)+payloadOff)
	h.arenaAddr(16)
	h.a.ldrW(9, 9, uint32(mem.CellHeaderSize)) // the string's length
	no = append(no, len(h.a.buf))
	h.a.emit32(0x34000000 | 9) // cbz w9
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

// SlotIs is the branch sites taken when window slot r does not hold exactly kind and payload.
func (h *HotAsm) SlotIs(r uint16, kind, payload uint64) []int {
	var fails []int
	for i, w := range [2]uint64{kind, payload} {
		h.a.ldrX(9, regWindow, hotSlot(r)+uint32(8*i))
		h.a.movImm64(16, w)
		h.a.emit32(0xEB00001F | 16<<16 | 9<<5) // cmp x9, x16
		fails = append(fails, h.bcond(1))
	}
	return fails
}

// NegF is D d = -D x (the sign bit flipped: -0 and NaN included).
func (h *HotAsm) NegF(d, x int) { h.a.emit32(0x1E614000 | uint32(x)<<5 | uint32(d)) } // fneg dd, dx

// ShrU is D d = the uint32 general register x >>> (general register y & 31), as a float64.
func (h *HotAsm) ShrU(d, x, y int) {
	h.a.emit32(0x1AC02400 | uint32(y)<<16 | uint32(x)<<5 | 9) // lsrv w9, wx, wy
	h.a.emit32(0x1E630000 | 9<<5 | uint32(d))                 // ucvtf dd, w9
}

// CountDeopt adds by (below 128) to the uint32 at arena offset at, deoptimizations counted; once it
// is limit or more, it sets the uint32 at arena offset flag to 1 and asks for a yield exit at the
// next back edge (g.stackguard0 set to stackPreempt, as Go's preemption sets it), where the runtime
// reads flag. past is the branch site taken below limit, for the code that follows to patch.
func (h *HotAsm) CountDeopt(at, by, limit, flag uint32) (past int) {
	h.a.movImm64(17, uint64(at))
	h.a.emit32(0xB8606800 | 17<<16 | regArena<<5 | 16) // ldr w16, [x1, x17]
	h.a.emit32(0x11000000 | by<<10 | 16<<5 | 16)       // add w16, w16, #by
	h.a.emit32(0xB8206800 | 17<<16 | regArena<<5 | 16) // str w16, [x1, x17]
	h.a.movImm64(17, uint64(limit))
	h.a.emit32(0x6B11001F | 16<<5) // cmp w16, w17
	past = h.bcond(3)              // b.lo
	h.a.movImm64(17, uint64(flag))
	h.a.emit32(0x52800030)                                   // movz w16, #1
	h.a.emit32(0xB8206800 | 17<<16 | regArena<<5 | 16)       // str w16, [x1, x17]
	h.a.emit32(0x92800000 | (-stackPreempt-1)<<5 | 16)       // movn x16, #-stackPreempt-1: x16 = stackPreempt
	h.a.emit32(0xF9000000 | gStackguard0/8<<10 | 28<<5 | 16) // str x16, [x28, #stackguard0]
	return past
}

// Stress takes one off the uint32 at arena offset at; at zero it sets it to every again and takes
// the branch site returned (baseline.Tier2Request.Stress).
func (h *HotAsm) Stress(at, every uint32) (site int) {
	h.a.movImm64(17, uint64(at))
	h.a.emit32(0xB8606800 | 17<<16 | regArena<<5 | 16) // ldr w16, [x1, x17]
	h.a.emit32(0x71000400 | 16<<5 | 16)                // subs w16, w16, #1
	h.a.emit32(0xB8206800 | 17<<16 | regArena<<5 | 16) // str w16, [x1, x17]
	past := h.bcond(1)                                 // b.ne
	h.a.movImm64(16, uint64(every))
	h.a.emit32(0xB8206800 | 17<<16 | regArena<<5 | 16) // str w16, [x1, x17]
	site = h.Jump()
	h.Patch(past, len(h.a.buf))
	return site
}

// SetCounter sets the function's hotness counter (the u32 at counterDisp in the cell the constant
// pool's word at constDisp names, as the counting checks find it) to v: math.MaxInt32 parks it, as
// far from running out as it goes; 0 has its next check run out.
func (h *HotAsm) SetCounter(constDisp, counterDisp, v uint32) {
	h.a.movImm64(16, uint64(constDisp))
	h.a.ldrRegW(9, 2, 16) // ldr w9, [x2, x16]
	h.arenaAddr(9)
	h.a.movImm64(16, uint64(counterDisp))
	h.a.addX(9, 9, 16)
	h.a.movImm64(16, uint64(v))
	h.a.emit32(0xB9000000 | 9<<5 | 16) // str w16, [x9]
}

// A HotOperand is a tagged operand: window slot At, constant pool entry At (Pool), the constant
// Word (Imm: kind, payload), or the tagged value Q register Reg holds (Vec).
type HotOperand struct {
	Pool, Imm, Vec bool
	At             uint16
	Word           [2]uint64
	Reg            int
}

// load puts operand o's word w (0 kind, 1 payload) in X r.
func (h *HotAsm) load(r byte, o HotOperand, w int) {
	switch {
	case o.Vec && w == 0:
		h.a.emit32(0x9E660000 | uint32(o.Reg)<<5 | uint32(r)) // fmov xr, dreg
	case o.Vec:
		h.a.emit32(0x4E183C00 | uint32(o.Reg)<<5 | uint32(r)) // umov xr, vreg.d[1]
	case o.Imm:
		h.a.movImm64(r, o.Word[w])
	case o.Pool:
		if d := hotSlot(o.At) + uint32(8*w); d/8 <= 0xFFF {
			h.a.ldrX(r, 2, d)
		} else {
			h.a.movImm64(17, uint64(d))
			h.a.emit32(0xF8606800 | 17<<16 | 2<<5 | uint32(r)) // ldr xr, [x2, x17]
		}
	default:
		h.a.ldrX(r, regWindow, hotSlot(o.At)+uint32(8*w))
	}
}

// StrictEq is general register g = a === b for what it decides inline, as HandStrictEq does (kinds
// that differ, Numbers, the identity kinds by payload, strings by ref and two flat interned strings
// with different refs), and the branch sites taken for the rest (other strings, BigInts, kinds past
// PlainKinds).
func (h *HotAsm) StrictEq(g int, a, b HotOperand, identity, plain uint64) []int {
	var fails, yes, no []int
	cbr := func(op uint32) int { // a CBZ/CBNZ site
		at := len(h.a.buf)
		h.a.emit32(op)
		return at
	}
	h.load(9, a, 0)
	h.load(16, b, 0)
	h.a.emit32(0xEB00001F | 16<<16 | 9<<5) // cmp x9, x16
	diff := h.bcond(1)
	num := cbr(0xB4000000 | 9) // cbz x9: Numbers
	h.a.emit32(0xF100001F | value.KindString<<10 | 9<<5)
	str := h.bcond(0)
	h.a.emit32(0xF100001F | 63<<10 | 9<<5) // cmp x9, #63
	fails = append(fails, h.bcond(8))      // b.hi
	h.a.movImm64(17, identity)
	h.a.emit32(0x9AC02400 | 9<<16 | 17<<5 | 17) // lsrv x17, x17, x9
	h.a.emit32(0xF240001F | 17<<5)              // tst x17, #1
	fails = append(fails, h.bcond(0))
	h.load(9, a, 1)
	h.load(16, b, 1)
	h.a.emit32(0xEB00001F | 16<<16 | 9<<5) // cmp x9, x16
	yes = append(yes, h.bcond(0))
	no = append(no, h.Jump())
	h.Patch(num, h.Len())
	h.load(9, a, 1)
	h.a.emit32(0x9E670000 | 9<<5 | 30) // fmov d30, x9
	h.load(9, b, 1)
	h.a.emit32(0x9E670000 | 9<<5 | 31)      // fmov d31, x9
	h.a.emit32(0x1E602000 | 31<<16 | 30<<5) // fcmp d30, d31
	yes = append(yes, h.bcond(0))           // b.eq: ordered and equal
	no = append(no, h.Jump())
	h.Patch(str, h.Len())
	h.load(9, a, 1)
	h.load(16, b, 1)
	h.a.emit32(0x6B00001F | 16<<16 | 9<<5) // cmp w9, w16: one cell
	yes = append(yes, h.bcond(0))
	h.a.emit32(0x8B204000 | 9<<16 | uint32(regArena)<<5 | 9)   // add x9, x1, w9, uxtw
	h.a.emit32(0x8B204000 | 16<<16 | uint32(regArena)<<5 | 16) // add x16, x1, w16, uxtw
	for _, r := range []uint32{9, 16} {
		h.a.emit32(0x39400000 | r<<5 | 17)                               // ldrb w17, [xr]: the tag
		h.a.emit32(0x7100001F | uint32(value.TagConsString)<<10 | 17<<5) // cmp w17, #TagConsString
		fails = append(fails, h.bcond(0))
		h.a.emit32(0x79400000 | 1<<10 | r<<5 | 17)   // ldrh w17, [xr, #2]: the string's aux
		h.a.emit32(0x72000000 | 29<<16 | 17<<5 | 31) // tst w17, #StrInterned (1<<3)
		fails = append(fails, h.bcond(0))
	}
	no = append(no, h.Jump()) // two interned strings, two cells: two names
	h.Patch(diff, h.Len())
	h.a.emit32(0xF100001F | 63<<10 | 9<<5) // cmp x9, #63
	fails = append(fails, h.bcond(8))
	h.a.emit32(0xF100001F | 63<<10 | 16<<5) // cmp x16, #63
	fails = append(fails, h.bcond(8))
	h.a.movImm64(17, plain)
	h.a.emit32(0x9AC02400 | 9<<16 | 17<<5 | 9) // lsrv x9, x17, x9
	h.a.emit32(0xF240001F | 9<<5)              // tst x9, #1
	fails = append(fails, h.bcond(0))
	h.a.emit32(0x9AC02400 | 16<<16 | 17<<5 | 16) // lsrv x16, x17, x16
	h.a.emit32(0xF240001F | 16<<5)               // tst x16, #1
	fails = append(fails, h.bcond(0))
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
	h.load(9, a, 0)
	var other int
	if kind == value.KindNumber {
		other = len(h.a.buf)
		h.a.emit32(0xB5000000 | 9) // cbnz x9: not a Number
	} else {
		h.a.emit32(0xF100001F | uint32(kind)<<10 | 9<<5) // cmp x9, #kind
		other = h.bcond(1)
	}
	h.load(9, a, 1)
	switch {
	case kind == value.KindNumber && bits&^(1<<63) == 0:
		h.a.emit32(0xEB0003FF | 9<<16 | 1<<10) // cmp xzr, x9, lsl #1
	case kind == value.KindNumber:
		h.a.movImm64(17, bits)
		h.a.emit32(0xEB00001F | 17<<16 | 9<<5) // cmp x9, x17
	default:
		h.a.emit32(0xF100001F | uint32(bits)<<10 | 9<<5) // cmp x9, #bits
	}
	return []int{other, h.bcond(1)}
}

// StoreBoxVec stores Q x, a tagged value, into the box whose ref general register g holds, with the
// collector's barrier as STOREBOX has it: a value holding a ref goes into an old box only when the
// box is already remembered; the branch sites are taken otherwise (Go remembers it).
func (h *HotAsm) StoreBoxVec(g, x int) []int {
	h.MoveI(9, g)
	h.a.emit32(0x9E660000 | uint32(x)<<5 | 16)            // fmov x16, dx: the kind
	h.a.emit32(0xF100001F | value.KindNull<<10 | 16<<5)   // cmp x16, #KindNull
	ref := h.bcond(8)                                     // b.hi: a ref
	h.a.emit32(0xF100001F | value.KindString<<10 | 16<<5) // cmp x16, #KindString
	str := h.bcond(0)
	plain := h.Jump()
	h.Patch(ref, h.Len())
	h.Patch(str, h.Len())
	h.a.emit32(0x8B204000 | 9<<16 | uint32(regArena)<<5 | 17) // add x17, x1, w9, uxtw
	h.a.emit32(0x39400000 | 1<<10 | 17<<5 | 17)               // ldrb w17, [x17, #1]: the GC flags
	h.a.emit32(0x72000000 | 17<<5 | 31)                       // tst w17, #FlagOld (1<<0)
	young := h.bcond(0)                                       // b.eq: a young box
	h.a.emit32(0x72000000 | 30<<16 | 17<<5 | 31)              // tst w17, #FlagRemembered (1<<2)
	fails := []int{h.bcond(0)}
	h.Patch(plain, h.Len())
	h.Patch(young, h.Len())
	h.a.emit32(0x8B204000 | 9<<16 | uint32(regArena)<<5 | 17)                   // add x17, x1, w9, uxtw
	h.a.emit32(0x3C800000 | uint32(mem.CellHeaderSize)<<12 | 17<<5 | uint32(x)) // stur qx, [x17, body]
	return fails
}

// StoreBoxImm stores the constant kind, payload, which holds no ref (no barrier), into the box whose
// ref general register g holds.
func (h *HotAsm) StoreBoxImm(g int, kind uint32, payload uint64) {
	h.arenaAddr(g)
	h.a.movImm64(16, uint64(kind))
	h.a.strX(16, 9, uint32(mem.CellHeaderSize))
	h.a.movImm64(16, payload)
	h.a.strX(16, 9, uint32(mem.CellHeaderSize)+payloadOff)
}
