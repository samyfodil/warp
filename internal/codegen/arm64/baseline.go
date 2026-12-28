//go:build arm64

// Package arm64 is the arm64 baseline backend (docs/71): the hand-written templates bytecode links
// from, the per-function return and interrupt stubs, the entry and back-edge checks, and the
// executable page and trampoline baseline code runs through.
package arm64

import (
	"encoding/binary"
	"errors"
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Errors of the exec helpers.
var (
	// ErrUnsupported is returned when a page cannot be mapped.
	ErrUnsupported = errors.New("load: native code unsupported on this platform")
	// ErrEmptyCode is returned when there are no bytes to map.
	ErrEmptyCode = errors.New("load: no code to map")
	// ErrFar is returned when the code would be placed out of its kernel jumps' reach.
	ErrFar = errors.New("load: code out of its kernels' reach")
)

// InterruptExitFlag is the X0 code of an interrupt abort (docs/08 "Bounded execution"): a check found
// the arena's HdrInterrupt word nonzero. Nothing resumes, so the code carries no site index; the
// driver unwinds the whole run with an uncatchable error.
const InterruptExitFlag = 0x20000000

// YieldExitFlag tags a loop yield's X0 code: YieldExitFlag|j, j indexing the yield sites. A back edge
// found the goroutine's g.stackguard0 set to stackPreempt; the driver gives Go a safe point and
// re-enters at the site's resume offset.
const YieldExitFlag = 0x10000000

// ParkExitFlag tags the X0 code of a generator's or async function's park (OpYield's template):
// ParkExitFlag, or'ed with 1 for an await. The template left the resume point on the running generator
// and the operand in the arena's scratch words (mem.HdrScratch2 and 3); the activation is over.
const ParkExitFlag = jitcore.ParkExitFlag

// ParkExit is a park's exit code, an await's when await is set.
func ParkExit(await bool) uint64 {
	if await {
		return ParkExitFlag | 1
	}
	return ParkExitFlag
}

// stackPreempt is the runtime's g.stackguard0 value for "preempt this goroutine" (runtime/stack.go:
// uintptrMask & -1314), and gStackguard0 the field's offset in runtime.g, after g.stack.
const (
	stackPreempt = -1314
	gStackguard0 = 16
)

// What RequestInterrupt and PreemptRunner store through mem.HdrGPreempt is the value the poll tests.
func init() { mem.SetPreemptValue(^uintptr(-stackPreempt - 1)) }

// A slot is two words, its kind then its payload (mem.SlotSize).
const (
	slotSize   = 16
	payloadOff = 8
)

// The frame registers: the window, the arena, the constant pool.
const (
	regWindow = 0
	regArena  = 1
	regConsts = 2
)

// Condition codes.
const (
	condEQ byte = 0x0
	condNE byte = 0x1
	condHS byte = 0x2 // unsigned >=
	condHI byte = 0x8 // unsigned >
	condLS byte = 0x9 // unsigned <=
	condVS byte = 0x6 // unordered, after an FCMP
	condAL byte = 0xE // always
	condMI byte = 0x4 // negative: less than, after an FCMP
	condPL byte = 0x5 // not negative
	condGT byte = 0xC
	condGE byte = 0xA
)

// HandoffExit is a handoff's exit code, left in X0: HandoffExitFlag, the instruction the bytecode
// tier steps (bits 32-62) and the next instruction's code offset (bits 0-31), where the driver
// re-enters when the step falls through. The code names both, so an exit reads no table of its
// function's.
func HandoffExit(pc uint32, next int32) uint64 {
	return HandoffExitFlag | uint64(pc)<<32 | uint64(uint32(next))
}

const HandoffExitFlag = 1 << 63

// HandoffCallFlag marks a call instruction's (OpCall's) handoff exit code, for the driver to take the
// call its kernel leaves to Go without decoding the instruction.
const HandoffCallFlag = 1 << 62

// HandoffOwedFlag marks an owed exit's code (a Python template's, past its writes): the driver lets
// go of what the instruction owes and goes on at the next one, stepping nothing.
const HandoffOwedFlag = 1 << 61

// HandoffReturnFlag marks a return's exit code in a frame Go entered: the driver returns the frame's
// result to Go, stepping nothing.
const HandoffReturnFlag = 1 << 60

// A CompiledFn is a baseline function's machine code in an executable page, its yield sites' resume
// offsets and the frame it runs in.
type CompiledFn struct {
	page       []byte
	entry      *byte
	frameSlots uint32
	yields     []int
	callEntry  int // CallEntry's offset in the code, 0 if none
	siteEntry  int // SiteEntry's offset in the code, 0 if none
}

// A KernelRef is the B at At of linked code, to hand kernel K.
type KernelRef struct {
	At int32
	K  jitcore.HandKernel
}

// kernelText is where the kernels' code (jitcore.Text) starts: a chunk's copy of a kernel is as
// far past the copy's start (execmem.Carry).
var kernelText uintptr

// KernelReach is how far a placement's B reaches: SetNear's reach, less a margin.
const KernelReach = 1<<27 - 1<<22

// NewBaselineFn makes linked baseline code executable: a function that returns its value in window
// slot 0, with the given yield sites and frame size, and its kernel Bs set where it is placed. It
// fails with ErrFar placed past a B's reach of a kernel.
func NewBaselineFn(code []byte, kernels []KernelRef, yields []int, frameSlots uint32, callEntry int) (*CompiledFn, error) {
	page, entry, err := mapExec(code, func(at, carried uintptr) bool {
		for _, r := range kernels {
			k := jitcore.Addr(r.K)
			if carried != 0 {
				k += carried - kernelText
			}
			d := (int64(k) - int64(at+uintptr(r.At))) / 4
			if d < -1<<25 || d >= 1<<25 {
				return false
			}
			binary.LittleEndian.PutUint32(code[r.At:], 0x14000000|uint32(d)&0x3FFFFFF)
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	c := &CompiledFn{page: page, entry: entry, frameSlots: frameSlots, yields: yields, callEntry: callEntry}
	runtime.SetFinalizer(c, (*CompiledFn).Free)
	return c, nil
}

// YieldResume is the resume offset of yield site j.
func (c *CompiledFn) YieldResume(j int) int { return c.yields[j] }

// FrameSlots is the frame this code runs in: its window and its metadata.
func (c *CompiledFn) FrameSlots() uint32 { return c.frameSlots }

// EntryAddr is the code's absolute address, what the native function table holds.
func (c *CompiledFn) EntryAddr() uint64 { return uint64(uintptr(unsafe.Pointer(c.entry))) }

// HasCallEntry reports whether the code has a call entry (CallEntry).
func (c *CompiledFn) HasCallEntry() bool { return c.callEntry != 0 && c.entry != nil }

// CallEntryAddr is the absolute address of the code's call entry (CallEntry), 0 if it has none.
func (c *CompiledFn) CallEntryAddr() uint64 {
	if c.callEntry == 0 || c.entry == nil {
		return 0
	}
	return c.EntryAddr() + uint64(c.callEntry)
}

// SetSiteEntry records the offset of the code's site entry (SiteEntry), 0 for none.
func (c *CompiledFn) SetSiteEntry(off int) { c.siteEntry = off }

// SiteEntryAddr is the absolute address of the code's site entry (SiteEntry), 0 if it has none.
func (c *CompiledFn) SiteEntryAddr() uint64 {
	if c.siteEntry == 0 || c.entry == nil {
		return 0
	}
	return c.EntryAddr() + uint64(c.siteEntry)
}

// MappedBytes is the size of the mapped code; 0 after Free.
func (c *CompiledFn) MappedBytes() int { return len(c.page) }

// Code is the mapped code.
func (c *CompiledFn) Code() []byte { return c.page }

// Free unmaps the code. It is idempotent, and not safe to call concurrently with a RunAt of it.
func (c *CompiledFn) Free() {
	if c == nil || c.page == nil {
		return
	}
	munmap(c.page)
	c.page = nil
	c.entry = nil
}

// RunAt jumps into c's code at byte offset off and runs to a ret, returning the exit code X0 holds
// there: 0 when the function returned, a handoff's index plus one, a yield or an interrupt. The code
// reads the window through X0, the arena through X1 and the constant pool, at constsOff in the
// arena, through X2.
func RunAt(c *CompiledFn, off int, window, arena []byte, constsOff int) uint64 {
	return runAt(c, off, window, arena, constsOff, true)
}

// RunAtNoted is RunAt for a caller that recorded the goroutine itself (NoteGoroutine) once for the
// entries it makes, as the native driver does for each exit it resumes.
func RunAtNoted(c *CompiledFn, off int, window, arena []byte, constsOff int) uint64 {
	return runAt(c, off, window, arena, constsOff, false)
}

// Enter is RunAtNoted for a driver that keeps the pointers RunAt takes from its slices: it enters
// c's code at offset off with window, arena and consts as the code reads them, arena at least a
// header long.
func Enter(c *CompiledFn, off int, window *uint64, arena *byte, consts *uint64) uint64 {
	bits := callNative(&c.page[off], window, arena, consts)
	runtime.KeepAlive(c)
	return bits
}

// EnterHooked is Enter that runs h at the code's host call exits (HostHook).
func EnterHooked(c *CompiledFn, off int, window *uint64, arena *byte, consts *uint64, h *HostHook) uint64 {
	bits := callNativeHooked(&c.page[off], window, arena, consts, h)
	runtime.KeepAlive(c)
	return bits
}

// CallIn enters c's call entry from Go (callIn) with what h's In fields hold: c is the code of
// flat function h.InID, which has one (HasCallEntry). h runs at the code's host call exits.
func CallIn(c *CompiledFn, membase *byte, h *HostHook) uint64 {
	bits := callIn(membase, h)
	runtime.KeepAlive(c)
	return bits
}

// At is the address of c's code at offset off.
func (c *CompiledFn) At(off int) *byte { return &c.page[off] }

func runAt(c *CompiledFn, off int, window, arena []byte, constsOff int, note bool) uint64 {
	entry := (*byte)(unsafe.Pointer(&c.page[off]))
	var constsPtr *uint64
	if constsOff >= 0 && constsOff < len(arena) {
		constsPtr = (*uint64)(unsafe.Pointer(&arena[constsOff]))
	}
	// Every check reads the arena header's interrupt word, so code run without an arena gets a zeroed
	// header to read instead of address 0.
	if len(arena) < mem.HeaderSize {
		arena = make([]byte, mem.HeaderSize)
	}
	arenaPtr := &arena[0]
	// Record the goroutine for mem.RequestInterrupt before callNative reads the interrupt word: the
	// interrupter stores the word first and reads this after, so one of the two sees the other.
	if note {
		NoteGoroutine(arena)
	}
	bits := callNative(entry, (*uint64)(unsafe.Pointer(&window[0])), arenaPtr, constsPtr)
	runtime.KeepAlive(window)
	runtime.KeepAlive(arena)
	runtime.KeepAlive(c)
	return bits
}

// Goroutine is the running goroutine's g, which names it while it lives.
func Goroutine() uintptr { return uintptr(getg()) }

// NoteGoroutine records the running goroutine in arena's header for mem.RequestInterrupt, as every
// entry into code does first.
func NoteGoroutine(arena []byte) {
	hdr := (*unsafe.Pointer)(unsafe.Pointer(&arena[mem.HdrGPreempt]))
	if g := unsafe.Add(getg(), gStackguard0); atomic.LoadPointer(hdr) != g {
		atomic.StorePointer(hdr, g)
	}
}

// BaselineCheck is a baseline function's check at its entry or ahead of a back edge, and the words the
// linker patches in it: Intr the branch to the interrupt stub (PatchCbnz), Yield the chain that takes
// YieldExitFlag|k (PatchChain), -1 for none. The code resumes at len(Code). Count, in a check that
// counts (BaselineEntryCounting), is where its count starts, which a B to len(Code) skips; 0 for none.
type BaselineCheck struct {
	Code               []byte
	Intr, Yield, Count int
}

// BaselineEntry is a baseline function's entry check, a back edge's (BaselineBackEdge): a recursion
// with no loop runs through it, so it has to give Go the goroutine when Go asks for it, or a stop of
// the world waits on the recursion, and with it the deadline that would interrupt it.
func BaselineEntry() BaselineCheck { return BaselineBackEdge() }

// BaselineBackEdge is a baseline loop's check, ahead of a back edge: when Go asks the goroutine to
// stop (g.stackguard0 is stackPreempt, through X28), an interrupt exits to the interrupt stub and
// anything else yields.
func BaselineBackEdge() BaselineCheck {
	var a asm
	var c BaselineCheck
	a.ldrX(7, 28, gStackguard0)
	a.emit32(0x91000000 | -stackPreempt<<10 | 7<<5 | 7) // add x7, x7, #-stackPreempt
	running := len(a.buf)
	a.emit32(0xB5000000 | 7) // cbnz x7, past the check
	a.ldrW(7, regArena, mem.HdrInterrupt)
	c.Intr = len(a.buf)
	a.emit32(0x35000000 | 7) // cbnz w7, the interrupt stub
	c.Yield = len(a.buf)
	a.movImm64Full(0, YieldExitFlag)
	a.ret()
	binary.LittleEndian.PutUint32(a.buf[running:], 0xB5000000|uint32((len(a.buf)-running)/4)<<5|7)
	c.Code = a.buf
	return c
}

// BaselineEntryCounting is BaselineEntry that also counts the call, weight down, on the function's
// hotness counter (docs/74 §2.1): a u32 at byte counterDisp of the cell whose ref is the payload of the
// constant-pool slot at byte constDisp. The count going below zero yields, the driver's cue to tick
// the function.
func BaselineEntryCounting(constDisp, counterDisp, weight uint32) BaselineCheck {
	return counting(constDisp, counterDisp, weight)
}

// BaselineBackEdgeCounting is BaselineBackEdge that also counts the iteration on the function's
// hotness counter (BaselineEntryCounting): Go's stop request and the count going below zero both
// yield, past an interrupt.
func BaselineBackEdgeCounting(constDisp, counterDisp uint32) BaselineCheck {
	return counting(constDisp, counterDisp, 1)
}

// counting is the counting checks' code, weight down.
func counting(constDisp, counterDisp, weight uint32) BaselineCheck {
	var a asm
	var c BaselineCheck
	a.ldrX(7, 28, gStackguard0)
	a.emit32(0x91000000 | -stackPreempt<<10 | 7<<5 | 7) // add x7, x7, #-stackPreempt
	stop := len(a.buf)
	a.emit32(0xB4000000 | 7) // cbz x7, .slow
	c.Count = len(a.buf)
	a.countDown(constDisp, counterDisp, weight)
	past := a.bCond(condPL)
	a.patchCbz(stop, len(a.buf))
	a.ldrW(7, regArena, mem.HdrInterrupt) // .slow
	c.Intr = len(a.buf)
	a.emit32(0x35000000 | 7) // cbnz w7, the interrupt stub
	c.Yield = len(a.buf)
	a.movImm64Full(0, YieldExitFlag)
	a.ret()
	a.patchBCond(past, len(a.buf))
	c.Code = a.buf
	return c
}

// countDown takes weight, below 4096, off the hotness counter of BaselineEntryCounting, through X16,
// X17 and W7, leaving the flags of the result.
func (a *asm) countDown(constDisp, counterDisp, weight uint32) {
	if constDisp%4 == 0 && constDisp/4 <= 0xFFF {
		a.emit32(0xB9400000 | constDisp/4<<10 | regConsts<<5 | 16) // ldr w16, [x2, constDisp]
	} else {
		a.movImm64(16, uint64(constDisp))
		a.ldrRegW(16, regConsts, 16)
	}
	a.addX(16, regArena, 16)
	if counterDisp%4 == 0 && counterDisp/4 <= 0xFFF {
		a.ldrW(7, 16, counterDisp)
		a.emit32(0x71000000 | weight<<10 | 7<<5 | 7)         // subs w7, w7, #weight
		a.emit32(0xB9000000 | counterDisp/4<<10 | 16<<5 | 7) // str w7, [x16, counterDisp]
		return
	}
	a.movImm64(17, uint64(counterDisp))
	a.ldrRegW(7, 16, 17)
	a.emit32(0x71000000 | weight<<10 | 7<<5 | 7) // subs w7, w7, #weight
	a.emit32(0xB8206800 | 17<<16 | 16<<5 | 7)    // str w7, [x16, x17]
}

// BaselineStubs are a baseline function's return and interrupt stubs, for a function whose metadata
// starts at slot metaBase; their offsets in code.
//
// The return stub returns the value a return left in window slot 0: to the driver (exit code 0) when
// the frame's call record is the Go-entered sentinel's, else to the caller, popping the frame,
// switching the window and the constant pool to the caller's and jumping to its resume, where the
// value is in the caller's out slot (mem.OutSlot(0)). An async function's or a generator's whose
// sentinel's word1 names a kernel's charge frame ends the call or the resume at kernel end
// (jitcore.HandAsyncEnd, HandGenEnd; jitcore.NumHand for any other function).
func BaselineStubs(metaBase uint16, end jitcore.HandKernel) (code []byte, retStub, intrStub int) {
	var a asm
	return a.stubs(metaBase, end)
}

// stubs is BaselineStubs into a, which is empty.
func (a *asm) stubs(metaBase uint16, end jitcore.HandKernel) (code []byte, retStub, intrStub int) {
	recDisp := uint32(metaBase) * slotSize // record word0; word1 at +8
	retStub = len(a.buf)
	a.ldrXFar(3, regWindow, recDisp) // word0
	toExit := len(a.buf)
	a.emit32(0xB4000000 | 3)                 // cbz x3, .exit
	a.emit32(0xD340FC00 | 32<<16 | 3<<5 | 4) // lsr x4, x3, #32 (callerFunc)
	a.emit32(0x3100001F | 1<<10 | 4<<5)      // cmn w4, #1 (the Go-entry sentinel)
	direct := a.bCond(condNE)
	if end != jitcore.NumHand {
		a.ldrXFar(6, regWindow, recDisp+8) // word1: the charge frame, or 0
		plain := len(a.buf)
		a.emit32(0xB4000000 | 6) // cbz x6, .exit
		a.movz(regWindow, 0, 0)  // x0 = 0: a return
		a.handEnd(end)
		a.patchCbz(plain, len(a.buf))
	}
	a.patchCbz(toExit, len(a.buf))
	a.movz(regWindow, 0, 0) // .exit: x0 = 0
	a.ret()
	a.patchBCond(direct, len(a.buf))
	// .direct: load word1 before popping.
	a.ldrXFar(6, regWindow, recDisp+8)
	// Pop: SP = own frame ref, which HdrCurrent's low word names.
	a.ldrW(9, regArena, mem.HdrCurrent)
	a.strX(9, regArena, mem.HdrStackSP)
	a.strX(3, regArena, mem.HdrCurrent)                                 // word0 is frame|funcIdx<<32
	a.emit32(0x2A0003E0 | 3<<16 | 9)                                    // mov w9, w3 (callerFrame)
	a.emit32(0x8B000000 | 9<<16 | regArena<<5 | 9)                      // add x9, x1, x9
	a.emit32(0x91000000 | mem.FrameHeaderSize<<10 | 9<<5 | regWindow)   // add x0, x9, #frameHeaderSize
	a.ldrW(10, regArena, mem.HdrFnTable)                                // the table's body
	a.emit32(0x8B000000 | 4<<16 | mem.FnTabEntryShift<<10 | 10<<5 | 10) // add x10, x10, x4, lsl #shift
	a.emit32(0x8B000000 | 10<<16 | regArena<<5 | 10)                    // add x10, x1, x10: &table[callerFunc]
	a.realmBack()                                                       // a callee entered in another realm: the caller's back
	a.ldrW(regConsts, 10, mem.FnTabConstsOff)                           // the caller's constant pool
	a.emit32(0x8B000000 | regArena<<16 | regConsts<<5 | regConsts)      // add x2, x2, x1
	a.ldrX(11, 10, mem.FnTabAddrOff)                                    // the caller's entry
	a.emit32(0x2A0003E0 | 6<<16 | 6)                                    // mov w6, w6 (callerOff, dst cleared)
	a.emit32(0x8B000000 | 6<<16 | 11<<5 | 11)                           // add x11, x11, x6
	a.emit32(0xD61F0000 | 11<<5)                                        // br x11
	intrStub = len(a.buf)
	a.movImm64(0, InterruptExitFlag)
	a.ret()
	return a.buf, retStub, intrStub
}

// realmBack is the return stub's switch back to the caller's realm from a callee the call kernel
// entered in another realm (word1 in X6 has jitcore.RealmReturnBit): HandRealmBack, back to
// what follows.
func (a *asm) realmBack() {
	a.emit32(0x36000000 | 1<<31 | 31<<19 | 5<<5 | 6) // tbz x6, #63, .same
	a.ldrX(16, regArena, mem.HdrJitCore)
	a.ldrX(16, 16, uint32(8*jitcore.HandIndex(jitcore.HandRealmBack)))
	a.emit32(0x10000000 | 2<<5 | 17) // adr x17, .same
	a.emit32(0xD61F0000 | 16<<5)     // br x16
}

// handEnd branches to end, jitcore.HandAsyncEnd or HandGenEnd, the code in X0 and the record's word1
// in X6.
func (a *asm) handEnd(end jitcore.HandKernel) {
	a.ldrX(16, regArena, mem.HdrJitCore)
	a.ldrX(16, 16, uint32(8*jitcore.HandIndex(end)))
	a.emit32(0xD61F0000 | 16<<5) // br x16
}

// PatchCbnz points the CBZ or CBNZ at code[at:] to code[target:].
func PatchCbnz(code []byte, at, target int) {
	w := binary.LittleEndian.Uint32(code[at:])
	binary.LittleEndian.PutUint32(code[at:], w&^(0x7FFFF<<5)|uint32((target-at)/4)&0x7FFFF<<5)
}

// PatchChain sets the movz/movk chain at code[at:] to x.
func PatchChain(code []byte, at int, x uint64) {
	for h := range 4 {
		w := binary.LittleEndian.Uint32(code[at+4*h:])
		binary.LittleEndian.PutUint32(code[at+4*h:], w&^(0xFFFF<<5)|uint32(x>>(16*h)&0xFFFF)<<5)
	}
}

// asm accumulates encoded instructions. far is set when the code reaches past what an instruction
// encodes, a slot past tmplMaxSlot addressed inline or a branch patched past its offset's bits: such
// code is wrong, and a template that is far is refused (the linker hands the instruction off).
// rel is the branches the patch functions pointed within buf: the ones TemplateBuf.Cold finds
// crossing a template's cold part.
type asm struct {
	buf []byte
	rel []int
	far bool
}

// reach marks the code far unless the byte displacement d fits a branch's signed offset of bits bits,
// counted in instructions.
func (a *asm) reach(d, bits int) {
	if w := d / 4; w >= 1<<(bits-1) || w < -1<<(bits-1) {
		a.far = true
	}
}

func (a *asm) emit32(w uint32) { a.buf = binary.LittleEndian.AppendUint32(a.buf, w) }

func (a *asm) movz(xd byte, imm16 uint16, hw byte) {
	a.emit32(0xD2800000 | uint32(hw)<<21 | uint32(imm16)<<5 | uint32(xd))
}

func (a *asm) movk(xd byte, imm16 uint16, hw byte) {
	a.emit32(0xF2800000 | uint32(hw)<<21 | uint32(imm16)<<5 | uint32(xd))
}

// movImm64 loads imm into xd with the fewest MOVZ/MOVK: MOVZ for the first nonzero halfword (or a
// single MOVZ of zero), MOVK for the rest.
func (a *asm) movImm64(xd byte, imm uint64) {
	first := true
	for hw := byte(0); hw < 4; hw++ {
		h := uint16(imm >> (16 * hw))
		if h == 0 && !(first && hw == 3) {
			continue
		}
		if first {
			a.movz(xd, h, hw)
			first = false
		} else {
			a.movk(xd, h, hw)
		}
	}
}

// movImm64Full loads imm into xd with the four-word chain PatchChain rewrites.
// PatchSite writes off, a call's resume offset in the function's code, into the movz and movk of the
// record word1 the call's template loads at code[at:] (EdgeSite).
func PatchSite(code []byte, at int, off uint32) {
	for i, h := range [2]uint32{off & 0xFFFF, off >> 16} {
		w := binary.LittleEndian.Uint32(code[at+4*i:])
		binary.LittleEndian.PutUint32(code[at+4*i:], w&^(0xFFFF<<5)|h<<5)
	}
}

func (a *asm) movImm64Full(xd byte, imm uint64) {
	a.movz(xd, uint16(imm), 0)
	for hw := byte(1); hw < 4; hw++ {
		a.movk(xd, uint16(imm>>(16*hw)), hw)
	}
}

func (a *asm) ret() { a.emit32(0xD65F03C0) }

// bUncond emits a B to be patched (patchBUncond) and returns its offset.
func (a *asm) bUncond() int {
	at := len(a.buf)
	a.emit32(0x14000000)
	return at
}

func (a *asm) patchBUncond(at, target int) {
	a.rel = append(a.rel, at)
	a.reach(target-at, 26)
	binary.LittleEndian.PutUint32(a.buf[at:], 0x14000000|uint32((target-at)/4)&0x3FFFFFF)
}

// patchAdr points the ADR at at, forward, to target.
func (a *asm) patchAdr(at, target int) {
	a.rel = append(a.rel, at)
	a.reach(target-at, 19)
	off := uint32(target - at)
	w := binary.LittleEndian.Uint32(a.buf[at:])
	binary.LittleEndian.PutUint32(a.buf[at:], w|(off&3)<<29|(off>>2&0x7FFFF)<<5)
}

// bCond emits a B.cond to be patched (patchBCond) and returns its offset.
func (a *asm) bCond(cond byte) int {
	at := len(a.buf)
	a.emit32(0x54000000 | uint32(cond))
	return at
}

func (a *asm) patchBCond(at, target int) {
	a.rel = append(a.rel, at)
	a.reach(target-at, 19)
	w := binary.LittleEndian.Uint32(a.buf[at:])
	binary.LittleEndian.PutUint32(a.buf[at:], w&^(0x7FFFF<<5)|uint32((target-at)/4)&0x7FFFF<<5)
}

func (a *asm) patchCbz(at, target int) {
	a.rel = append(a.rel, at)
	a.reach(target-at, 19)
	PatchCbnz(a.buf, at, target)
}

// patchTbz points the TBZ or TBNZ at at to target.
func (a *asm) patchTbz(at, target int) {
	a.rel = append(a.rel, at)
	a.reach(target-at, 14)
	w := binary.LittleEndian.Uint32(a.buf[at:])
	binary.LittleEndian.PutUint32(a.buf[at:], w&^(0x3FFF<<5)|uint32((target-at)/4)&0x3FFF<<5)
}

func (a *asm) cmpXImm(xn byte, imm12 uint32) { a.emit32(0xF100001F | imm12<<10 | uint32(xn)<<5) }

func (a *asm) addX(xd, xn, xm byte) {
	a.emit32(0x8B000000 | uint32(xm)<<16 | uint32(xn)<<5 | uint32(xd))
}

func (a *asm) ldrRegW(wt, xn, xm byte) {
	a.emit32(0xB8606800 | uint32(xm)<<16 | uint32(xn)<<5 | uint32(wt))
}

// ldrX loads X t from [X n + d], d a multiple of 8 below 32 KiB.
func (a *asm) ldrX(xt, xn byte, d uint32) {
	a.emit32(0xF9400000 | d/8<<10 | uint32(xn)<<5 | uint32(xt))
}

// ldrXFar is ldrX for any d, through X12 when d is past the scaled offset.
func (a *asm) ldrXFar(xt, xn byte, d uint32) {
	if d/8 <= 0xFFF {
		a.ldrX(xt, xn, d)
		return
	}
	a.movImm64(12, uint64(d))
	a.emit32(0xF8606800 | 12<<16 | uint32(xn)<<5 | uint32(xt)) // ldr xt, [xn, x12]
}

// ldrW loads W t from [X n + d], d a multiple of 4 below 16 KiB.
func (a *asm) ldrW(wt, xn byte, d uint32) {
	a.emit32(0xB9400000 | d/4<<10 | uint32(xn)<<5 | uint32(wt))
}

// strX stores X t at [X n + d], d a multiple of 8 below 32 KiB.
func (a *asm) strX(xt, xn byte, d uint32) {
	a.emit32(0xF9000000 | d/8<<10 | uint32(xn)<<5 | uint32(xt))
}

// CallEntry is a JavaScript function's call entry, placed at offset at of its code: what the call
// kernel (jitcore's handCall) jumps to with the callee's frame of frameSlots pushed and its
// record's word1, this and its flat id ready, in place of writing the frame from the native table
// entry. X8 is the frame, X9 the call's operands, X3 the call's this slot, X6 the callee's table entry,
// X12 and X13 this, X14 the record's word1 and X5 the id. The entry writes the header and the
// parameters (undefined past the arguments), zeroes the other registers and any metadata slot past the
// record, this and the function, writes those three, and enters the code at its start. nil: a frame
// past the entry's immediates, which the kernel writes itself.
func (b *TemplateBuf) CallEntry(at int, params, numRegs uint16, frameSlots uint32) []byte {
	if params > 29 || numRegs > 255 {
		return nil
	}
	a := &b.reset().a
	a.frame(params, numRegs, frameSlots, true)
	a.enter(at)
	return a.buf
}

// SiteEntry is a JavaScript function's site entry, placed at offset at of its code: what a call site
// whose cache names the function (TemplateBuf.SetCallSite) jumps to, given at least params
// arguments, with X3 the call's this slot, X6 the function's table entry, X14 the record's word1 and
// X17 the site's miss path. It binds this as the call kernel does (a strict function's as it is, a
// sloppy one's undefined or null the global object, an object or a function as it is), pushes the
// frame of frameSlots, writes it as CallEntry does with no argument missing, and enters the code at
// its start, HdrCurrent naming flat function id. A sloppy this of another kind and a stack that
// cannot take the frame go to the miss path with nothing changed. nil: as CallEntry.
func (b *TemplateBuf) SiteEntry(at int, params, numRegs uint16, frameSlots, id uint32, strict bool) []byte {
	if params > 29 || numRegs > 255 {
		return nil
	}
	a := &b.reset().a
	var other, glob int
	if strict {
		a.emit32(0xA9400000 | 13<<10 | 3<<5 | 12) // ldp x12, x13, [x3]: this as it is
	} else {
		a.ldrX(12, 3, 0)
		a.cmpXImm(12, value.KindUndefined)
		other = a.bCond(condNE)
		glob = len(a.buf)
		a.movz(12, value.KindObject, 0)
		a.ldrX(13, regArena, mem.HdrGlobalThisPayload) // the global object
	}
	bound := len(a.buf)
	a.ldrX(8, regArena, mem.HdrStackSP) // the frame
	a.movImm64(7, uint64(mem.FrameHeaderSize+frameSlots*slotSize))
	a.addX(7, 8, 7)
	a.ldrX(11, regArena, mem.HdrStackLimit)
	a.emit32(0xEB00001F | 11<<16 | 7<<5) // cmp x7, x11
	bail := []int{a.bCond(condHI)}
	a.strX(7, regArena, mem.HdrStackSP)
	a.frame(params, numRegs, frameSlots, false)
	a.movImm64(5, uint64(id))
	a.enter(at)
	if !strict {
		a.patchBCond(other, len(a.buf))
		a.cmpXImm(12, value.KindNull)
		a.emit32(0x54000000 | uint32((glob-len(a.buf))/4)&0x7FFFF<<5 | uint32(condEQ)) // b.eq the global object
		a.emit32(0xD1000000 | value.KindObject<<10 | 12<<5 | 7)                        // sub x7, x12, #KindObject
		a.cmpXImm(7, value.KindFunction-value.KindObject)                              // an object or a function, adjacent kinds
		bail = append(bail, a.bCond(condHI))
		a.emit32(0xA9400000 | 13<<10 | 3<<5 | 12)                     // ldp x12, x13, [x3]
		a.emit32(0x14000000 | uint32((bound-len(a.buf))/4)&0x3FFFFFF) // b bound
	}
	for _, at := range bail {
		a.patchBCond(at, len(a.buf))
	}
	a.emit32(0xD61F0000 | 17<<5) // br x17: the miss path
	return a.buf
}

// frame writes a call entry's frame at X8 of the arena, X11 then its window: the header and the
// parameters from the call's arguments past this slot X3 (with argc, undefined past X9's argument
// count), zero in the other registers and any metadata slot past the record, this and the function,
// the record (the caller's HdrCurrent, X14), this (X12 and X13) and the function.
func (a *asm) frame(params, numRegs uint16, frameSlots uint32, argc bool) {
	ldp := func(t, t2, n byte, off uint32) {
		a.emit32(0xA9400000 | off/8<<15 | uint32(t2)<<10 | uint32(n)<<5 | uint32(t))
	}
	stp := func(t, t2, n byte, off uint32) {
		a.emit32(0xA9000000 | off/8<<15 | uint32(t2)<<10 | uint32(n)<<5 | uint32(t))
	}
	a.emit32(0x8B000000 | 8<<16 | regArena<<5 | 11)             // add x11, x1, x8: the frame
	a.emit32(0xB9000000 | 11<<5 | 8)                            // str w8, [x11]: the header's previous top
	a.emit32(0x52800000 | frameSlots<<5 | 7)                    // movz w7, the frame's slots
	a.emit32(0xB9000000 | 1<<10 | 11<<5 | 7)                    // str w7, [x11, #4]
	a.emit32(0x91000000 | mem.FrameHeaderSize<<10 | 11<<5 | 11) // add x11, x11, #frameHeaderSize: the window
	for i := range uint32(params) {
		ldp(7, 10, 3, 32+16*i) // ldp x7, x10, [x3, argument i]: x9, the operands, stays
		stp(7, 10, 11, 16*i)   // stp x7, x10, [x11, parameter i]
	}
	if argc && params > 0 {
		// Every parameter was copied, those past the arguments from the new frame's own slots, which
		// the stack check covers: undefined for them.
		a.emit32(0xD340FC00 | 32<<16 | 9<<5 | 15)         // lsr x15, x9, #32
		a.emit32(0x12003C00 | 15<<5 | 15)                 // and w15, w15, #0xFFFF: the arguments
		a.emit32(0x7100001F | uint32(params)<<10 | 15<<5) // cmp w15, params
		skip := a.bCond(condHS)
		a.emit32(0x8B000000 | 15<<16 | 4<<10 | 11<<5 | 16) // add x16, x11, x15, lsl #4
		a.movz(7, value.KindUndefined, 0)
		loop := len(a.buf)
		a.emit32(0xA8800000 | 2<<15 | 31<<10 | 16<<5 | 7)                   // stp x7, xzr, [x16], #16
		a.emit32(0x11000000 | 1<<10 | 15<<5 | 15)                           // add w15, w15, #1
		a.emit32(0x7100001F | uint32(params)<<10 | 15<<5)                   // cmp w15, params
		a.emit32(0x54000000 | uint32((loop-len(a.buf))/4)&0x7FFFF<<5 | 0x3) // b.lo the loop
		a.patchBCond(skip, len(a.buf))
	}
	if n := uint32(numRegs) - uint32(params); numRegs > params && (n > 16 || uint32(numRegs) > 32) {
		a.emit32(0x91000000 | 16*uint32(params)<<10 | 11<<5 | 15) // add x15, x11, the first
		a.emit32(0x52800000 | n<<5 | 16)                          // movz w16, the slots
		loop := len(a.buf)
		a.emit32(0xA8800000 | 2<<15 | 31<<10 | 15<<5 | 31)                // stp xzr, xzr, [x15], #16
		a.emit32(0x71000000 | 1<<10 | 16<<5 | 16)                         // subs w16, w16, #1
		a.emit32(0x54000000 | uint32((loop-len(a.buf))/4)&0x7FFFF<<5 | 1) // b.ne the loop
	} else {
		for s := uint32(params); s < uint32(numRegs); s++ {
			stp(31, 31, 11, 16*s) // stp xzr, xzr, [x11, slot]
		}
	}
	// The record (the caller's HdrCurrent, word1), this and the function; any metadata slot past them zeroed.
	a.emit32(0x91000000 | uint32(numRegs)*slotSize<<10 | 11<<5 | 10) // add x10, x11, meta
	a.ldrX(9, regArena, mem.HdrCurrent)
	stp(9, 14, 10, 0)   // stp x9, x14, [x10]
	stp(12, 13, 10, 16) // stp x12, x13, [x10, #16]
	ldp(9, 7, 3, 16)    // ldp x9, x7, [x3, #16]: the function
	stp(9, 7, 10, 32)   // stp x9, x7, [x10, #32]
	for s := uint32(3); s < frameSlots-uint32(numRegs); s++ {
		stp(31, 31, 10, 16*s) // stp xzr, xzr, [x10, slot]
	}
}

// enter enters a call entry's callee, X5 its flat id: HdrCurrent its frame and id, the window and the
// constant pool its own, at its code's start, at bytes before.
func (a *asm) enter(at int) {
	a.emit32(0xAA000000 | 5<<16 | 32<<10 | 8<<5 | 9) // orr x9, x8, x5, lsl #32
	a.strX(9, regArena, mem.HdrCurrent)
	a.emit32(0xAA0003E0 | 11<<16 | regWindow) // mov x0, x11
	a.ldrW(regConsts, 6, mem.FnTabConstsOff)
	a.emit32(0x8B000000 | regArena<<16 | regConsts<<5 | regConsts) // add x2, x2, x1
	a.emit32(0x14000000 | uint32(-(at+len(a.buf))/4)&0x3FFFFFF)    // b the code's start
}

// BranchTarget is where the B, B.cond, CBZ, CBNZ, TBZ, TBNZ or ADR at code[at:] goes.
func BranchTarget(code []byte, at int) int {
	w := binary.LittleEndian.Uint32(code[at:])
	switch {
	case w&0xFC000000 == 0x14000000:
		return at + int(int32(w<<6)>>6)*4
	case w&0xFF000010 == 0x54000000, w&0x7E000000 == 0x34000000:
		return at + int(int32(w<<8)>>13)*4
	case w&0x7E000000 == 0x36000000:
		return at + int(int32(w<<13)>>18)*4
	case w&0x9F000000 == 0x10000000:
		return at + (int(int32(w<<8)>>13)<<2 | int(w>>29&3))
	}
	panic("arm64: no branch to retarget")
}

// PatchBranch points the branch or ADR at code[at:] (BranchTarget) to code[target:], false when that
// is past its reach.
func PatchBranch(code []byte, at, target int) bool {
	w, d := binary.LittleEndian.Uint32(code[at:]), target-at
	var bits uint
	switch {
	case w&0xFC000000 == 0x14000000:
		bits = 26
	case w&0x7E000000 == 0x36000000:
		bits = 14
	case w&0x9F000000 == 0x10000000:
		if d >= 1<<20 || d < -1<<20 {
			return false
		}
		w = w&^(3<<29|0x7FFFF<<5) | uint32(d)&3<<29 | uint32(d>>2)&0x7FFFF<<5
		binary.LittleEndian.PutUint32(code[at:], w)
		return true
	default:
		bits = 19
	}
	if d >= 1<<(bits+1) || d < -1<<(bits+1) {
		return false
	}
	shift := uint32(5)
	if bits == 26 {
		shift = 0
	}
	mask := uint32(1)<<bits - 1
	binary.LittleEndian.PutUint32(code[at:], w&^(mask<<shift)|uint32(d/4)&mask<<shift)
	return true
}
