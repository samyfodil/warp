//go:build amd64

// Package amd64 is the amd64 baseline backend (docs/71): the hand-written templates bytecode links
// from, the per-function return and interrupt stubs, the entry and back-edge checks, and the
// executable page and trampoline baseline code runs through.
package amd64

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

// InterruptExitFlag is the RAX code of an interrupt abort (docs/08 "Bounded execution"): a check found
// the arena's HdrInterrupt word nonzero. Nothing resumes, so the code carries no site index; the
// driver unwinds the whole run with an uncatchable error.
const InterruptExitFlag = 0x20000000

// YieldExitFlag tags a loop yield's RAX code: YieldExitFlag|j, j indexing the yield sites. A back
// edge found the goroutine's g.stackguard0 set to stackPreempt; the driver gives Go a safe point and
// re-enters at the site's resume offset.
const YieldExitFlag = 0x10000000

// ParkExitFlag tags the RAX code of a generator's or async function's park (OpYield's template):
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

// HandoffExit is a handoff's exit code, left in RAX: HandoffExitFlag, the instruction the bytecode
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

// A KernelRef is the rel32 at At of linked code, a jmp to hand kernel K.
type KernelRef struct {
	At int32
	K  jitcore.HandKernel
}

// KernelReach is how far a placement's rel32 reaches: SetNear's reach, less a margin.
const KernelReach = 1<<31 - 1<<24

// NewBaselineFn makes linked baseline code executable: a function that returns its value in window
// slot 0, with the given yield sites and frame size, and its kernel jmps set where it is placed. It
// fails with ErrFar placed past a rel32's reach of a kernel.
func NewBaselineFn(code []byte, kernels []KernelRef, yields []int, frameSlots uint32, callEntry int) (*CompiledFn, error) {
	page, entry, err := mapExec(code, func(at, _ uintptr) bool {
		for _, r := range kernels {
			d := int64(jitcore.Addr(r.K)) - int64(at+uintptr(r.At)+4)
			if d != int64(int32(d)) {
				return false
			}
			binary.LittleEndian.PutUint32(code[r.At:], uint32(int32(d)))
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

// RunAt jumps into c's code at byte offset off and runs to a ret, returning the exit code RAX holds
// there: 0 when the function returned, a handoff's index plus one, a yield or an interrupt. The code
// reads the window through RDI, the arena through RSI and the constant pool, at constsOff in the
// arena, through RDX.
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
// linker patches in it: Intr the rel32 of the jump to the interrupt stub (PatchRel32), Yield the exit
// code YieldExitFlag|k (PatchImm32), -1 for none. The code resumes at len(Code). Count, in a check
// that counts (BaselineEntryCounting), is where its count starts, which a JMP to len(Code) skips; 0 for
// none.
type BaselineCheck struct {
	Code               []byte
	Intr, Yield, Count int
}

// BaselineEntry is a baseline function's entry check, a back edge's (BaselineBackEdge): a recursion
// with no loop runs through it, so it has to give Go the goroutine when Go asks for it, or a stop of
// the world waits on the recursion, and with it the deadline that would interrupt it.
func BaselineEntry() BaselineCheck { return BaselineBackEdge() }

// BaselineBackEdge is a baseline loop's check, ahead of a back edge: when Go asks the goroutine to
// stop (g.stackguard0 is stackPreempt, through R14), an interrupt exits to the interrupt stub and
// anything else yields.
func BaselineBackEdge() BaselineCheck {
	var a asm
	var c BaselineCheck
	a.emit(0x49, 0x81, 0x7E, gStackguard0) // cmp qword [r14+disp8], imm32
	a.u32(1<<32 + stackPreempt)            // sign-extended to 64 bits
	running := a.jLongCond(0x85)           // jne past the check
	a.emit(0x83, 0xBE)                     // cmp dword [rsi+HdrInterrupt], 0
	a.u32(uint32(mem.HdrInterrupt))
	a.emit(0x00)
	c.Intr = a.jLongCond(0x85) // jne the interrupt stub
	a.emit(0xB8)               // mov eax, YieldExitFlag|k
	c.Yield = len(a.buf)
	a.u32(YieldExitFlag)
	a.emit(0xC3) // ret
	a.patchRel32At(running, len(a.buf))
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
	a.emit(0x49, 0x81, 0x7E, gStackguard0) // cmp qword [r14+disp8], imm32
	a.u32(1<<32 + stackPreempt)            // sign-extended to 64 bits
	stop := a.jLongCond(0x84)              // je .slow
	c.Count = len(a.buf)
	a.countDown(constDisp, counterDisp, weight)
	past := a.jLongCond(0x89) // jns past the check
	a.patchRel32At(stop, len(a.buf))
	a.emit(0x83, 0xBE) // .slow: cmp dword [rsi+HdrInterrupt], 0
	a.u32(uint32(mem.HdrInterrupt))
	a.emit(0x00)
	c.Intr = a.jLongCond(0x85) // jne the interrupt stub
	a.emit(0xB8)               // mov eax, YieldExitFlag|k
	c.Yield = len(a.buf)
	a.u32(YieldExitFlag)
	a.emit(0xC3) // ret
	a.patchRel32At(past, len(a.buf))
	c.Code = a.buf
	return c
}

// countDown takes weight, below 128, off the hotness counter of BaselineEntryCounting, through EAX,
// leaving the flags of the result.
func (a *asm) countDown(constDisp, counterDisp, weight uint32) {
	a.emit(0x8B, 0x82) // mov eax, [rdx+constDisp]
	a.disp(constDisp)
	a.emit(0x83, 0xAC, 0x06) // sub dword [rsi+rax+counterDisp], weight
	a.dispSIB(counterDisp)
	a.emit(byte(weight))
}

// BaselineStubs are a baseline function's return and interrupt stubs, for a function whose metadata
// starts at slot metaBase; their offsets in code.
//
// The return stub returns the value a return left in window slot 0: to the driver (exit code 0) when
// the frame's call record is the Go-entered sentinel's, else to the caller, popping the frame,
// switching the window and the constant pool to the caller's and jumping to its resume, where the
// value is in the caller's out slot (mem.OutSlot(0)). An async function's (async) whose sentinel's
// word1 names the call kernel's charge frame ends the call there (jitcore.HandAsyncEnd).
func BaselineStubs(metaBase uint16, async bool) (code []byte, retStub, intrStub int) {
	var a asm
	return a.stubs(metaBase, async)
}

// stubs is BaselineStubs into a, which is empty.
func (a *asm) stubs(metaBase uint16, async bool) (code []byte, retStub, intrStub int) {
	recDisp := uint32(metaBase) * slotSize // record word0; word1 at +8
	retStub = a.label()
	a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+recDisp] (record word0)
	a.u32(recDisp)
	a.emit(0x48, 0x89, 0xC1)       // mov rcx, rax
	a.emit(0x48, 0xC1, 0xE9, 0x20) // shr rcx, 32              (callerFunc)
	a.emit(0x48, 0x85, 0xC0)       // test rax, rax
	toExit := a.label()
	a.emit(0x74, 0)          // jz .exit
	a.emit(0x83, 0xF9, 0xFF) // cmp ecx, -1              (the Go-entry sentinel)
	direct := a.label()
	a.emit(0x75, 0) // jne .direct
	if async {
		a.emit(0x4C, 0x8B, 0x97) // mov r10, [rdi+recDisp+8] (word1: the charge frame, or 0)
		a.u32(recDisp + 8)
		a.emit(0x4D, 0x85, 0xD2) // test r10, r10
		plain := a.label()
		a.emit(0x74, 0)    // jz .exit
		a.emit(0x31, 0xC0) // xor eax, eax: a return
		a.asyncEnd()
		a.patchRel8(plain, a.label())
	}
	a.patchRel8(toExit, a.label())
	a.emit(0x31, 0xC0) // xor eax, eax             .exit:
	a.emit(0xC3)       // ret
	a.patchRel8(direct, a.label())
	// .direct: rax = word0, rcx = callerFunc. Load word1 before popping.
	a.emit(0x4C, 0x8B, 0x97) // mov r10, [rdi+recDisp+8]      (word1 = callerOff|dst<<32)
	a.u32(recDisp + 8)
	// Pop the own frame: SP = own frame ref, which HdrCurrent's low word names.
	a.emit(0x44, 0x8B, 0x5E, mem.HdrCurrent)            // mov r11d, [rsi+HdrCurrent]
	a.emit(0x4C, 0x89, 0x5C, 0x26, mem.HdrStackSP)      // mov [rsi+HdrStackSP], r11
	a.emit(0x48, 0x89, 0x44, 0x26, mem.HdrCurrent)      // mov [rsi+HdrCurrent], rax (word0 is frame|funcIdx<<32)
	a.emit(0x41, 0x89, 0xC3)                            // mov r11d, eax             (callerFrame)
	a.emit(0x4A, 0x8D, 0x7C, 0x1E, mem.FrameHeaderSize) // lea rdi, [rsi+r11+frameHeaderSize] (caller window)
	// Resume the caller: entry = table[callerFunc] + callerOff, and RDX = the caller's constant pool.
	a.emit(0x8B, 0x44, 0x26, mem.HdrFnTable)      // mov eax, [rsi+HdrFnTable]  (table body offset)
	a.emit(0x48, 0xC1, 0xE1, mem.FnTabEntryShift) // shl rcx, FnTabEntryShift
	a.emit(0x48, 0x01, 0xC8)                      // add rax, rcx               (rax = &table[callerFunc], arena-relative)
	a.realmBack()                                 // a callee entered in another realm: the caller's back
	a.emit(0x8B, 0x54, 0x06, mem.FnTabConstsOff)  // mov edx, [rsi+rax+FnTabConstsOff]
	a.emit(0x48, 0x01, 0xF2)                      // add rdx, rsi               (arena-relative → absolute)
	a.emit(0x48, 0x8B, 0x04, 0x06)                // mov rax, [rsi+rax]         (the caller's entry address)
	a.emit(0x45, 0x89, 0xD2)                      // mov r10d, r10d             (callerOff, dst cleared)
	a.emit(0x4C, 0x01, 0xD0)                      // add rax, r10
	a.emit(0xFF, 0xE0)                            // jmp rax
	intrStub = a.label()
	a.emit(0xB8) // mov eax, InterruptExitFlag
	a.u32(InterruptExitFlag)
	a.emit(0xC3) // ret
	return a.buf, retStub, intrStub
}

// realmBack is the return stub's switch back to the caller's realm from a callee the call kernel
// entered in another realm (word1 in R10 has jitcore.RealmReturnBit): HandRealmBack, back to
// what follows.
func (a *asm) realmBack() {
	a.emit(0x49, 0x0F, 0xBA, 0xE2, 0x3F) // bt r10, 63
	a.emit(0x73, 21)                     // jnc .same
	a.emit(0x4C, 0x8D, 0x1D)             // lea r11, [rip+.same]
	a.u32(14)
	a.emit(0x4C, 0x8B, 0x8E) // mov r9, [rsi+HdrJitCore]
	a.u32(uint32(mem.HdrJitCore))
	a.emit(0x41, 0xFF, 0xA1) // jmp [r9+8*HandRealmBack]
	a.u32(uint32(8 * jitcore.HandIndex(jitcore.HandRealmBack)))
}

// asyncEnd jumps to jitcore.HandAsyncEnd, the code in EAX and the record's word1 in R10.
func (a *asm) asyncEnd() {
	a.emit(0x4C, 0x8B, 0x8E) // mov r9, [rsi+HdrJitCore]
	a.u32(uint32(mem.HdrJitCore))
	a.emit(0x41, 0xFF, 0xA1) // jmp [r9+8*HandAsyncEnd]
	a.u32(uint32(8 * jitcore.HandIndex(jitcore.HandAsyncEnd)))
}

// patchRel8 points the short jump at offset at to offset target.
func (a *asm) patchRel8(at, target int) { a.buf[at+1] = byte(target - (at + 2)) }

// PatchRel32 points the rel32 at code[at:] to code[target:].
func PatchRel32(code []byte, at, target int) {
	binary.LittleEndian.PutUint32(code[at:], uint32(int32(target-(at+4))))
}

// PatchSite writes off, a call's resume offset in the function's code, into the record word1 the
// call's template loads at code[at:] (EdgeSite).
func PatchSite(code []byte, at int, off uint32) { binary.LittleEndian.PutUint32(code[at:], off) }

// PatchImm32 sets the 32-bit field at code[at:] to x.
func PatchImm32(code []byte, at int, x uint32) { binary.LittleEndian.PutUint32(code[at:], x) }

// PatchImm64 sets the 64-bit field at code[at:] to x.
func PatchImm64(code []byte, at int, x uint64) { binary.LittleEndian.PutUint64(code[at:], x) }

// asm accumulates encoded instructions.
type asm struct{ buf []byte }

func (a *asm) emit(b ...byte) { a.buf = append(a.buf, b...) }

func (a *asm) u32(v uint32) { a.buf = binary.LittleEndian.AppendUint32(a.buf, v) }

func (a *asm) u64(v uint64) { a.buf = binary.LittleEndian.AppendUint64(a.buf, v) }

// disp emits the displacement d of the ModRM byte just emitted, one that addresses [base+disp32]
// (mod 10): one byte (mod 01) when d fits in a signed byte.
func (a *asm) disp(d uint32) { a.dispOf(len(a.buf)-1, d) }

// dispSIB is disp for a ModRM byte and the SIB byte after it.
func (a *asm) dispSIB(d uint32) { a.dispOf(len(a.buf)-2, d) }

func (a *asm) dispOf(modrm int, d uint32) {
	if a.buf[modrm]>>6 != 2 {
		panic("amd64: a displacement for a ModRM byte without a 32-bit one")
	}
	if v := int32(d); v >= -128 && v < 128 {
		a.buf[modrm] ^= 0xC0 // mod 10 to mod 01
		a.emit(byte(v))
		return
	}
	a.u32(d)
}

// load16 loads the 16-byte value at a memory operand into an XMM register as two 8-byte loads (movq,
// movhps): rm is the ModRM byte (mod 10) and its SIB byte if any, rex a REX prefix or 0. Values are
// stored as an 8-byte kind and an 8-byte payload, and a 16-byte load cannot forward from two stores
// still in the store buffer; each 8-byte half can.
func (a *asm) load16(rex byte, disp uint32, rm ...byte) {
	a.emit(0xF3)
	a.sse(rex, 0x7E, disp, rm)
	a.sse(rex, 0x16, disp+8, rm)
}

// store16 stores an XMM register's 16 bytes as two 8-byte stores (movq, movhps), so a later 8-byte
// load of either half forwards from its own store; operands as in load16.
func (a *asm) store16(rex byte, disp uint32, rm ...byte) {
	a.emit(0x66)
	a.sse(rex, 0xD6, disp, rm)
	a.sse(rex, 0x17, disp+8, rm)
}

func (a *asm) sse(rex, op byte, disp uint32, rm []byte) {
	if rex != 0 {
		a.emit(rex)
	}
	a.emit(0x0F, op)
	a.emit(rm...)
	a.dispOf(len(a.buf)-len(rm), disp)
}

// rexR is the REX prefix that extends the ModRM reg field to register r, or 0.
func rexR(r int) byte {
	if r >= 8 {
		return 0x44
	}
	return 0
}

func (a *asm) label() int { return len(a.buf) }

// jLongCond emits a Jcc rel32 (0F cc) and returns its rel32's offset.
func (a *asm) jLongCond(cc byte) int {
	a.emit(0x0F, cc)
	a.u32(0)
	return len(a.buf) - 4
}

// patchRel32At points the rel32 at offset at to offset target.
func (a *asm) patchRel32At(at, target int) {
	binary.LittleEndian.PutUint32(a.buf[at:], uint32(int32(target-(at+4))))
}

// CallEntry is a JavaScript function's call entry, placed at offset at of its code: what the call
// kernel (jitcore's handCall) jumps to with the callee's frame of frameSlots pushed and its
// record's word1, this and its flat id ready, in place of writing the frame from the native table
// entry. RAX is the frame, RCX the call's operands, R8 the call's this slot in the caller's window, R9
// the callee's table entry, X2 this, HdrScratch3 the record's word1 and HdrScratch0 the id. The entry
// writes the header and the parameters (undefined past the arguments), zeroes the other registers and
// any metadata slot past the record, this and the function, writes those three, and enters the code at
// its start. nil: more parameters than the entry copies.
func (b *TemplateBuf) CallEntry(at int, params, numRegs uint16, frameSlots uint32) []byte {
	if params > 29 {
		return nil
	}
	a := &b.reset().a
	meta := uint32(numRegs) * slotSize
	a.frame(params, numRegs, frameSlots, true)
	a.emit(0x4C, 0x8B, 0x9E) // mov r11, [rsi+HdrScratch3]: the record's word1
	a.u32(mem.HdrScratch3)
	a.emit(0x4D, 0x89, 0x9A) // mov [r10+meta+8], r11
	a.disp(meta + 8)
	a.emit(0x4C, 0x8B, 0x9E) // mov r11, [rsi+HdrScratch0]
	a.u32(mem.HdrScratch0)
	a.emit(0x49, 0xC1, 0xE3, 0x20) // shl r11, 32
	a.enter(at)
	return a.buf
}

// SiteEntry is a JavaScript function's site entry, placed at offset at of its code: what a call site
// whose cache names the function (TemplateBuf.SetCallSite) jumps to, given at least params
// arguments, with R8 the call's this slot in the caller's window, R9 the function's table entry, R10
// the record's word1 and R11 the site's miss path. It binds this as the call kernel does (a strict
// function's as it is, a sloppy one's undefined or null the global object, an object or a function as
// it is), pushes the frame of frameSlots, writes it as CallEntry does with no argument missing, and
// enters the code at its start, HdrCurrent naming flat function id. A sloppy this of another kind and
// a stack that cannot take the frame go to the miss path with nothing changed. nil: more parameters
// than the entry copies.
func (b *TemplateBuf) SiteEntry(at int, params, numRegs uint16, frameSlots, id uint32, strict bool) []byte {
	if params > 29 {
		return nil
	}
	a := &b.reset().a
	meta := uint32(numRegs) * slotSize
	var other, glob int
	if strict {
		a.load16(0x42, 0, 0x94, 0x07) // movups xmm2, [rdi+r8]: this as it is
	} else {
		a.emit(0x4A, 0x83, 0x3C, 0x07, value.KindUndefined) // cmp qword [rdi+r8], KindUndefined
		other = a.jLongCond(0x85)
		glob = a.label()
		a.emit(0xB8) // mov eax, KindObject
		a.u32(value.KindObject)
		a.emit(0x66, 0x48, 0x0F, 0x6E, 0xD0)               // movq xmm2, rax
		a.emit(0x0F, 0x16, 0x56, mem.HdrGlobalThisPayload) // movhps xmm2, [rsi+HdrGlobalThisPayload]
	}
	bound := a.label()
	a.emit(0x48, 0x8B, 0x46, mem.HdrStackSP) // mov rax, [rsi+HdrStackSP]: the frame
	a.emit(0x48, 0x8D, 0x88)                 // lea rcx, [rax+the frame's bytes]
	a.u32(mem.FrameHeaderSize + frameSlots*slotSize)
	a.emit(0x48, 0x3B, 0x4E, mem.HdrStackLimit) // cmp rcx, [rsi+HdrStackLimit]
	bail := []int{a.jLongCond(0x87)}
	a.emit(0x48, 0x89, 0x4E, mem.HdrStackSP) // mov [rsi+HdrStackSP], rcx
	a.emit(0x4C, 0x89, 0x94, sibRAX)         // mov [rsi+rax+the record's word1], r10
	a.u32(mem.FrameHeaderSize + meta + 8)
	a.frame(params, numRegs, frameSlots, false)
	a.emit(0x49, 0xBB) // mov r11, the id<<32
	a.u64(uint64(id) << 32)
	a.enter(at)
	if !strict {
		a.patchRel32At(other, a.label())
		a.emit(0x4A, 0x8B, 0x04, 0x07)           // mov rax, [rdi+r8]: this's kind
		a.emit(0x48, 0x83, 0xF8, value.KindNull) // cmp rax, KindNull
		a.emit(0x0F, 0x84)                       // je the global object
		a.u32(uint32(int32(glob - (a.label() + 4))))
		a.emit(0x48, 0x83, 0xE8, value.KindObject)                    // sub rax, KindObject
		a.emit(0x48, 0x83, 0xF8, value.KindFunction-value.KindObject) // cmp rax: an object or a function, adjacent kinds
		bail = append(bail, a.jLongCond(0x87))
		a.load16(0x42, 0, 0x94, 0x07) // movups xmm2, [rdi+r8]
		a.emit(0xE9)                  // jmp bound
		a.u32(uint32(int32(bound - (a.label() + 4))))
	}
	for _, at := range bail {
		a.patchRel32At(at, a.label())
	}
	a.emit(0x41, 0xFF, 0xE3) // jmp r11: the miss path
	return a.buf
}

// frame writes a call entry's frame at RAX, R10 then its window: the header and the parameters from
// the call's arguments past this slot R8 of window RDI (with argc, undefined past RCX's argument
// count), zero in the other registers and any metadata slot past the record, this and the function,
// the record's word0 (the caller's HdrCurrent), this (X2) and the function.
func (a *asm) frame(params, numRegs uint16, frameSlots uint32, argc bool) {
	meta := uint32(numRegs) * slotSize
	a.emit(0x89, 0x04, sibRAX)       // mov [rsi+rax], eax: the header's previous top
	a.emit(0xC7, 0x44, sibRAX, 0x04) // mov dword [rsi+rax+4], the frame's slots
	a.u32(frameSlots)
	a.emit(0x4C, 0x8D, 0x54, sibRAX, mem.FrameHeaderSize) // lea r10, [rsi+rax+frameHeaderSize]
	for i := range uint32(params) {
		a.load16(0x42, 32+16*i, 0x84, 0x07)
		a.store16(0x41, 16*i, 0x82)
	}
	if argc && params > 0 {
		// Every parameter was copied, those past the arguments from the new frame's own slots, which
		// the stack check covers: undefined for them.
		a.emit(0x48, 0xC1, 0xE9, 0x20)       // shr rcx, 32
		a.emit(0x81, 0xE1, 0xFF, 0xFF, 0, 0) // and ecx, 0xFFFF: the arguments
		a.emit(0x83, 0xF9, byte(params))     // cmp ecx, params
		a.emit(0x73, 0)                      // jae past the undefined
		skip := a.label()
		a.emit(0x48, 0xC1, 0xE1, 0x04) // shl rcx, 4
		loop := a.label()
		a.emit(0x49, 0xC7, 0x04, 0x0A) // mov qword [r10+rcx], KindUndefined
		a.u32(value.KindUndefined)
		a.emit(0x49, 0xC7, 0x44, 0x0A, 0x08, 0, 0, 0, 0) // mov qword [r10+rcx+8], 0
		a.emit(0x48, 0x83, 0xC1, 0x10)                   // add rcx, 16
		a.emit(0x48, 0x81, 0xF9)                         // cmp rcx, 16*params
		a.u32(16 * uint32(params))
		a.emit(0x72, byte(int8(loop-(a.label()+2)))) // jb the loop
		a.buf[skip-1] = byte(a.label() - skip)
	}
	var zero []uint32
	for s := uint32(params); s < uint32(numRegs); s++ {
		zero = append(zero, s)
	}
	for s := uint32(numRegs) + 3; s < frameSlots; s++ {
		zero = append(zero, s)
	}
	if len(zero) > 0 {
		a.emit(0x0F, 0x57, 0xC0) // xorps xmm0, xmm0
	}
	if len(zero) > 16 && len(zero) == int(numRegs)-int(params) {
		a.emit(0x4D, 0x8D, 0x9A) // lea r11, [r10+the first]
		a.disp(16 * zero[0])
		a.emit(0xB9) // mov ecx, the slots
		a.u32(uint32(len(zero)))
		loop := a.label()
		a.store16(0x41, 0, 0x83)                     // movups [r11], xmm0
		a.emit(0x49, 0x83, 0xC3, 0x10)               // add r11, 16
		a.emit(0xFF, 0xC9)                           // dec ecx
		a.emit(0x75, byte(int8(loop-(a.label()+2)))) // jnz the loop
	} else {
		for _, s := range zero {
			a.store16(0x41, 16*s, 0x82)
		}
	}
	a.emit(0x4C, 0x8B, 0x5E, mem.HdrCurrent) // mov r11, [rsi+HdrCurrent]: the record's word0
	a.emit(0x4D, 0x89, 0x9A)                 // mov [r10+meta], r11
	a.disp(meta)
	a.store16(0x41, meta+16, 0x92)
	a.load16(0x42, 16, 0x84, 0x07) // movups xmm0, [rdi+r8+16]: the function
	a.store16(0x41, meta+32, 0x82)
}

// enter enters a call entry's callee, R11 its flat id<<32: HdrCurrent its frame and id, the window
// and the constant pool its own, at its code's start, at bytes before.
func (a *asm) enter(at int) {
	a.emit(0x49, 0x09, 0xC3)                     // or r11, rax
	a.emit(0x4C, 0x89, 0x5E, mem.HdrCurrent)     // mov [rsi+HdrCurrent], r11
	a.emit(0x4C, 0x89, 0xD7)                     // mov rdi, r10
	a.emit(0x41, 0x8B, 0x51, mem.FnTabConstsOff) // mov edx, [r9+consts]
	a.emit(0x48, 0x01, 0xF2)                     // add rdx, rsi
	a.emit(0xE9)                                 // jmp the code's start
	a.u32(uint32(int32(-(at + len(a.buf) + 4))))
}
