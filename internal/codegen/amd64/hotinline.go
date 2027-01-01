//go:build amd64

package amd64

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// DeoptExitFlag is the exit code of a guard failing inside an inlined body, ORed with the index of
// the frames Go is to push (baseline.Deopt). It is a yield exit's code with bit 27 set.
const DeoptExitFlag = YieldExitFlag | 1<<27

// funcIDIs is the branch sites taken when the function object whose ref RAX holds does not run the
// code of flat function id want-1.
func (h *HotAsm) funcIDIs(want uint32) int {
	h.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+flags]
	h.a.u32(uint32(mem.CellHeaderSize) + value.ObjFlagsOff)
	h.a.emit(0xC1, 0xE8, value.ObjFuncIDShift) // shr eax
	h.a.emit(0x3D)                             // cmp eax, want
	h.a.u32(want)
	return h.a.jLongCond(0x85)
}

// CheckCallee is the branch sites taken when window slot r does not hold a function of flat id
// want-1.
func (h *HotAsm) CheckCallee(r uint16, want uint32) []int {
	h.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+kind], KindFunction
	h.a.u32(slot(r))
	h.a.emit(value.KindFunction)
	kind := h.a.jLongCond(0x85)
	h.a.emit(0x8B, 0x87) // mov eax, [rdi+payload]
	h.a.u32(slot(r) + payloadOff)
	return []int{kind, h.funcIDIs(want)}
}

// vecRef is RAX = the ref in XMM x's payload.
func (h *HotAsm) vecRef(x int) {
	h.vecPayload(HotScratch, x)
	h.a.emit(0x66, 0x4C, 0x0F, 0x7E, 0xF0) // movq rax, xmm14
	h.a.emit(0x89, 0xC0)                   // mov eax, eax
}

// CheckCalleeVec is CheckCallee of the tagged value XMM x holds.
func (h *HotAsm) CheckCalleeVec(x int, want uint32) []int {
	h.vecKind(x)
	h.a.emit(0x48, 0x83, 0xF8, value.KindFunction) // cmp rax, KindFunction
	kind := h.a.jLongCond(0x85)
	h.vecRef(x)
	return []int{kind, h.funcIDIs(want)}
}

// UpvalBoxVec is UpvalBox of the closure XMM x holds.
func (h *HotAsm) UpvalBoxVec(g, x int, b uint16) {
	h.vecRef(x)
	h.upvalOf(g, b)
}

// Frame points the window at the frame whose window starts off bytes past the stack top, one a
// deoptimization is about to push; Current points it back at the running activation's.
func (h *HotAsm) Frame(off uint32) {
	h.a.emit(0x48, 0x8B, 0xBE) // mov rdi, [rsi+stack top]
	h.a.u32(mem.HdrStackSP)
	h.a.emit(0x48, 0x8D, 0xBC, 0x3E) // lea rdi, [rsi+rdi+off]
	h.a.u32(off)
}

// Current points the window at the running activation's frame (HdrCurrent).
func (h *HotAsm) Current() {
	h.a.emit(0x8B, 0xBE) // mov edi, [rsi+current]
	h.a.u32(mem.HdrCurrent)
	h.a.emit(0x48, 0x8D, 0x7C, 0x3E, mem.FrameHeaderSize) // lea rdi, [rsi+rdi+header]
}

// FrameFits is the branch site taken when n bytes of frames past the stack top pass the stack limit.
func (h *HotAsm) FrameFits(n uint32) int {
	h.a.emit(0x48, 0x8B, 0x86) // mov rax, [rsi+stack top]
	h.a.u32(mem.HdrStackSP)
	h.a.emit(0x48, 0x05) // add rax, n
	h.a.u32(n)
	h.a.emit(0x48, 0x3B, 0x86) // cmp rax, [rsi+stack limit]
	h.a.u32(mem.HdrStackLimit)
	return h.a.jLongCond(0x87)
}

// Header writes the header of the frame the window points at (Frame), of slots slots, as
// mem.PushFrame writes it.
func (h *HotAsm) Header(slots uint32) {
	h.a.emit(0x48, 0x89, 0xF8)                              // mov rax, rdi
	h.a.emit(0x48, 0x29, 0xF0)                              // sub rax, rsi
	h.a.emit(0x83, 0xE8, mem.FrameHeaderSize)               // sub eax, header
	h.a.emit(0x89, 0x47, byte(0x100-mem.FrameHeaderSize))   // mov [rdi-8], eax
	h.a.emit(0xC7, 0x47, byte(0x100-mem.FrameHeaderSize+4)) // mov dword [rdi-4], slots
	h.a.u32(slots)
}

// Record writes the call record in window slot r: its caller the running activation (HdrCurrent),
// which resumes at code offset resume with the value in slot dst.
func (h *HotAsm) Record(r uint16, resume uint32, dst uint16) {
	h.a.emit(0x48, 0x8B, 0x86) // mov rax, [rsi+current]
	h.a.u32(mem.HdrCurrent)
	h.a.emit(0x48, 0x89, 0x87) // mov [rdi+slot], rax
	h.a.u32(slot(r))
	h.resumeWord(r, resume, dst)
}

// RecordOf is Record with the caller the frame whose window starts off bytes past the stack top,
// of flat function fn.
func (h *HotAsm) RecordOf(r uint16, off, fn, resume uint32, dst uint16) {
	h.a.emit(0x8B, 0x86) // mov eax, [rsi+stack top]
	h.a.u32(mem.HdrStackSP)
	h.a.emit(0x05) // add eax, the frame
	h.a.u32(off - mem.FrameHeaderSize)
	h.a.emit(0x89, 0x87) // mov [rdi+slot], eax
	h.a.u32(slot(r))
	h.a.emit(0xC7, 0x87) // mov dword [rdi+slot+4], fn
	h.a.u32(slot(r) + 4)
	h.a.u32(fn)
	h.resumeWord(r, resume, dst)
}

func (h *HotAsm) resumeWord(r uint16, resume uint32, dst uint16) {
	h.a.emit(0x48, 0xB8) // mov rax, resume|dst<<32
	h.a.u64(uint64(resume) | uint64(dst)<<32)
	h.a.emit(0x48, 0x89, 0x87) // mov [rdi+slot+8], rax
	h.a.u32(slot(r) + payloadOff)
}

// StoreGlobalThis stores the global object into window slot r.
func (h *HotAsm) StoreGlobalThis(r uint16) {
	h.a.emit(0x48, 0x8B, 0x86) // mov rax, [rsi+the global object]
	h.a.u32(mem.HdrGlobalThisPayload)
	h.a.emit(0x48, 0x89, 0x87) // mov [rdi+slot payload], rax
	h.a.u32(slot(r) + payloadOff)
	h.a.emit(0x48, 0xC7, 0x87) // mov qword [rdi+slot kind], KindObject
	h.a.u32(slot(r))
	h.a.u32(value.KindObject)
}

// Enter pushes the frames written past the stack top, total bytes of them, and makes the one whose
// window is off bytes past it the running activation, of the function running now, with the window
// at it.
func (h *HotAsm) Enter(off, total uint32) {
	h.a.emit(0x8B, 0x86) // mov eax, [rsi+stack top]
	h.a.u32(mem.HdrStackSP)
	h.a.emit(0x05) // add eax, the frame
	h.a.u32(off - mem.FrameHeaderSize)
	h.a.emit(0x89, 0x86) // mov [rsi+current], eax: the function stays
	h.a.u32(mem.HdrCurrent)
	h.a.emit(0x48, 0x81, 0x86) // add qword [rsi+stack top], total
	h.a.u32(mem.HdrStackSP)
	h.a.u32(total)
	h.Current()
}

// Leave pops the total bytes of frames Enter pushed and makes the caller recorded in slot r of the
// first, whose window is off bytes past the stack top once popped, the running activation again.
func (h *HotAsm) Leave(total, off uint32, r uint16) {
	h.a.emit(0x48, 0x81, 0xAE) // sub qword [rsi+stack top], total
	h.a.u32(mem.HdrStackSP)
	h.a.u32(total)
	h.Frame(off)
	h.a.emit(0x8B, 0x87) // mov eax, [rdi+the record's caller frame]
	h.a.u32(slot(r))
	h.a.emit(0x89, 0x86) // mov [rsi+current], eax
	h.a.u32(mem.HdrCurrent)
	h.Current()
}

// ConstVec loads the tagged value of kind and payload into XMM x.
func (h *HotAsm) ConstVec(x int, kind, payload uint64) {
	h.a.emit(0x48, 0xB8) // mov rax, kind
	h.a.u64(kind)
	h.movqFromRax(x)
	h.a.emit(0x48, 0xB8) // mov rax, payload
	h.a.u64(payload)
	h.movqFromRax(hotScratch2)
	h.sse(0x66, 0x6C, x, hotScratch2) // punpcklqdq x, xmm13
}

// LoadConstVec loads constant pool entry k, a tagged value, into XMM x.
func (h *HotAsm) LoadConstVec(x int, k uint16) {
	h.a.emit(0xF3)
	if x >= 8 {
		h.a.emit(0x44)
	}
	h.a.emit(0x0F, 0x6F, 0x82|byte(x&7)<<3) // movdqu x, [rdx+k]
	h.a.u32(slot(k))
}

// DeoptExit is the exit that has Go push deoptimization id's frames.
func (h *HotAsm) DeoptExit(id int) {
	h.a.emit(0xB8) // mov eax, DeoptExitFlag|id
	h.a.u32(DeoptExitFlag | uint32(id))
	h.a.emit(0xC3) // ret
}
