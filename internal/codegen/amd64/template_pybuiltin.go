//go:build amd64

package amd64

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// pyBuiltinCall is the call template's arm for a builtin callee (model.KBuiltin), a builtin type
// (model.KType) called, or a class (model.KClass), which takes object's entry (its instance made by
// object()'s kernel), whose entry in the builtin kernel table (mem.HdrPyBuiltinKernels) names a
// kernel and the call's argument count: the kernel runs on an operand region past the out slot,
// laid out as a JavaScript call's (docs/69): the receiver (the builtin's first argument when the
// entry says so, else unbound), the callee, then the arguments, CX their count from bit 32 and R8
// the region's offset from the window. A kernel that declines returns to the handoff before its
// return address: the call handed off with nothing changed. One that answers leaves its answer in
// the out slot, which is counted one reference more (a dead object hands off as a decline does) and
// the entry's count of answered calls one more. It returns the jump to the rest of the call
// (pyBuiltinTail). A bound method of the host functions' builtin (mem.PyBKHost) goes to hostAt.
func (t *tmpl) pyBuiltinCall(method bool, b, c uint16, boundJump, hostAt int, slow *[]int) int {
	if boundJump >= 0 {
		t.a.emit(0x45, 0x31, 0xDB) // xor r11d, r11d: not bound
	}
	t.pyLoadReg(pcRAX, slot(b)+payloadOff)                            // rax: the builtin's id
	t.pcMem(true, []byte{0x8B}, pcR9, pcRSI, mem.HdrPyBuiltinKernels) // r9: the entries and their count
	t.a.emit(0x48, 0x81, 0xBF)                                        // cmp qword [rdi+b kind], KBuiltin
	t.a.u32(slot(b))
	t.a.u32(uint32(model.KBuiltin))
	builtin := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x81, 0xBF) // cmp qword [rdi+b kind], KClass
	t.a.u32(slot(b))
	t.a.u32(uint32(model.KClass))
	notCls := t.a.jLongCond(0x85)
	t.a.emit(0x31, 0xC0) // xor eax, eax: object's type id, whose kernel makes a class's instance
	typed := t.pyJmp()
	t.a.patchRel32At(notCls, t.a.label())
	t.a.emit(0x48, 0x81, 0xBF) // cmp qword [rdi+b kind], KType
	t.a.u32(slot(b))
	t.a.u32(uint32(model.KType))
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.a.patchRel32At(typed, t.a.label())
	t.a.emit(0x45, 0x89, 0xCA)                                         // mov r10d, r9d
	t.pyArenaMem(false, []byte{0x8B}, pcR10, pcRSI, pcR10, 0xFFFFFFF8) // mov r10d, the builtins' count
	t.a.emit(0x4C, 0x01, 0xD0)                                         // add rax, r10: the type's entry
	t.a.patchRel32At(builtin, t.a.label())
	if boundJump >= 0 {
		t.a.patchRel32At(boundJump, t.a.label())
	}
	t.a.emit(0x4D, 0x89, 0xCA)     // mov r10, r9
	t.a.emit(0x49, 0xC1, 0xEA, 32) // shr r10, 32
	t.a.emit(0x4C, 0x39, 0xD0)     // cmp rax, r10
	*slow = append(*slow, t.a.jLongCond(0x83))
	t.a.emit(0x45, 0x89, 0xC9)                               // mov r9d, r9d
	t.a.emit(0x4D, 0x8D, 0x04, 0xC1)                         // lea r8, [r9+rax*8]: the entry
	t.pyArenaMem(false, []byte{0x8B}, pcRBX, pcRSI, pcR8, 0) // mov ebx, its kernel word
	if hostAt >= 0 {
		t.a.emit(0x0F, 0xBA, 0xE3, 25)                // bt ebx, mem.PyBKHost's bit
		t.a.patchRel32At(t.a.jLongCond(0x82), hostAt) // jc
	}
	t.a.emit(0xF7, 0xC3) // test ebx, the kernel
	t.a.u32(mem.PyBKKernelMask)
	*slow = append(*slow, t.a.jLongCond(0x84))

	// R12: the first argument's offset in the window, R13 the arguments.
	t.a.emit(0x41, 0xBC) // mov r12d, b+1
	t.a.u32(slot(b + 1))
	t.a.emit(0x41, 0xBD) // mov r13d, c
	t.a.u32(uint32(c))
	if method {
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+b+1 kind], 0: no self
		t.a.u32(slot(b + 1))
		t.a.emit(0)
		bound := t.a.jLongCond(0x85)
		t.a.emit(0x41, 0xBC) // mov r12d, b+2
		t.a.u32(slot(b + 2))
		t.a.emit(0x41, 0xBD) // mov r13d, c-1
		t.a.u32(uint32(c - 1))
		t.a.patchRel32At(bound, t.a.label())
	}
	var boundRecv []int
	if boundJump >= 0 {
		// Bound: self is the receiver when the entry takes one, else the first argument (R11D 2).
		t.a.emit(0x45, 0x85, 0xDB) // test r11d, r11d
		plain := t.a.jLongCond(0x84)
		t.a.emit(0x0F, 0xBA, 0xE3, 24) // bt ebx, the receiver bit
		withRecv := t.a.jLongCond(0x82)
		t.a.emit(0x49, 0xFF, 0xC5)       // inc r13
		t.a.emit(0x41, 0xBB, 2, 0, 0, 0) // mov r11d, 2
		t.a.emit(0x0F, 0x57, 0xC0)       // xorps xmm0, xmm0: unbound
		first := t.pyJmp()
		t.a.patchRel32At(withRecv, t.a.label())
		t.pcMem(false, []byte{0x8B}, pcR10, pcRDI, slot(b)+payloadOff) // mov r10d, the method record
		t.a.emit(0xF3)
		t.pyArenaMem(false, []byte{0x0F, 0x6F}, 0, pcRSI, pcR10, pyMethodField(1)) // movdqu xmm0, its self
		boundRecv = append(boundRecv, first, t.pyJmp())
		t.a.patchRel32At(plain, t.a.label())
	}
	t.a.emit(0x0F, 0xBA, 0xE3, 24) // bt ebx, the receiver bit
	norecv := t.a.jLongCond(0x83)
	t.a.emit(0x4D, 0x85, 0xED) // test r13, r13
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.a.emit(0xF3)
	t.pyArenaMem(false, []byte{0x0F, 0x6F}, 0, pcRDI, pcR12, 0) // movdqu xmm0, [rdi+r12]
	t.a.emit(0x49, 0x83, 0xC4, 16)                              // add r12, 16
	t.a.emit(0x49, 0xFF, 0xCD)                                  // dec r13
	recv := t.pyJmp()
	t.a.patchRel32At(norecv, t.a.label())
	t.a.emit(0x0F, 0x57, 0xC0) // xorps xmm0, xmm0: unbound
	t.a.patchRel32At(recv, t.a.label())
	t.patchAll(boundRecv)
	t.a.emit(0x89, 0xD8)       // mov eax, ebx
	t.a.emit(0xC1, 0xE8, 16)   // shr eax, 16
	t.a.emit(0x0F, 0xB6, 0xC0) // movzx eax, al: the count the kernel takes
	t.a.emit(0x3D)             // cmp eax, any count
	t.a.u32(mem.PyBKAnyArgc)
	t.a.emit(0x74, 0) // je past the check
	anyc := t.a.label()
	t.a.emit(0x4C, 0x39, 0xE8) // cmp rax, r13
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.a.buf[anyc-1] = byte(t.a.label() - anyc)

	// R9: the operand region, past the out slot and the entry's word; it must end within the stack.
	t.pcMem(true, []byte{0x8B}, pcR9, pcRSI, mem.HdrStackSP)     // mov r9, sp
	t.a.emit(0x49, 0x83, 0xC1, byte(mem.FrameHeaderSize+32))     // add r9, past the out slot and the entry
	t.a.emit(0x4D, 0x89, 0xEA)                                   // mov r10, r13
	t.a.emit(0x49, 0xC1, 0xE2, 4)                                // shl r10, 4
	t.a.emit(0x4F, 0x8D, 0x54, 0x11, 32)                         // lea r10, [r9+r10+32]
	t.pcMem(true, []byte{0x3B}, pcR10, pcRSI, mem.HdrStackLimit) // cmp r10, the limit
	*slow = append(*slow, t.a.jLongCond(0x87))
	t.pyArenaMem(true, []byte{0x89}, pcR8, pcRSI, pcR9, 0xFFFFFFF0) // mov [rsi+r9-16], r8: the entry
	t.a.emit(0xF3)
	t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcR9, 0) // movdqu [rsi+r9], xmm0: the receiver
	t.a.emit(0xF3, 0x0F, 0x6F, 0x87)                           // movdqu xmm0, [rdi+b]
	t.a.u32(slot(b))
	if boundJump >= 0 {
		t.a.emit(0x45, 0x85, 0xDB) // test r11d, r11d
		plain := t.a.jLongCond(0x84)
		t.pcMem(false, []byte{0x8B}, pcR10, pcRDI, slot(b)+payloadOff) // mov r10d, the method record
		t.a.emit(0xF3)
		t.pyArenaMem(false, []byte{0x0F, 0x6F}, 0, pcRSI, pcR10, pyMethodField(0)) // movdqu xmm0, its function
		t.a.patchRel32At(plain, t.a.label())
	}
	t.a.emit(0xF3)
	t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcR9, 16) // movdqu [rsi+r9+16], xmm0: the callee
	t.a.emit(0x4D, 0x8D, 0x51, 32)                              // lea r10, [r9+32]
	t.a.emit(0x4C, 0x89, 0xE9)                                  // mov rcx, r13
	if boundJump >= 0 {
		t.a.emit(0x41, 0x83, 0xFB, 2) // cmp r11d, 2: self the first argument
		notFirst := t.a.jLongCond(0x85)
		t.pcMem(false, []byte{0x8B}, pcRAX, pcRDI, slot(b)+payloadOff) // mov eax, the method record
		t.a.emit(0xF3)
		t.pyArenaMem(false, []byte{0x0F, 0x6F}, 0, pcRSI, pcRAX, pyMethodField(1)) // movdqu xmm0, its self
		t.a.emit(0xF3)
		t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcR10, 0) // movdqu [rsi+r10], xmm0
		t.a.emit(0x49, 0x83, 0xC2, 16)                              // add r10, 16
		t.a.emit(0x48, 0xFF, 0xC9)                                  // dec rcx
		t.a.patchRel32At(notFirst, t.a.label())
	}
	loop := t.a.label()
	t.a.emit(0x48, 0x85, 0xC9) // test rcx, rcx
	t.a.emit(0x74, 0)          // jz past
	past := t.a.label()
	t.a.emit(0xF3)
	t.pyArenaMem(false, []byte{0x0F, 0x6F}, 0, pcRDI, pcR12, 0) // movdqu xmm0, [rdi+r12]
	t.a.emit(0xF3)
	t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcR10, 0) // movdqu [rsi+r10], xmm0
	t.a.emit(0x49, 0x83, 0xC4, 16)                              // add r12, 16
	t.a.emit(0x49, 0x83, 0xC2, 16)                              // add r10, 16
	t.a.emit(0x48, 0xFF, 0xC9)                                  // dec rcx
	t.a.emit(0xEB, byte(int8(loop-(t.a.label()+2))))            // jmp loop
	t.a.buf[past-1] = byte(t.a.label() - past)
	t.pyArenaMem(true, []byte{0x8D}, pcR8, pcRSI, pcR9, 0) // lea r8, [rsi+r9]
	t.a.emit(0x49, 0x29, 0xF8)                             // sub r8, rdi
	t.a.emit(0x4C, 0x89, 0xE9)                             // mov rcx, r13
	t.a.emit(0x48, 0xC1, 0xE1, 32)                         // shl rcx, 32
	t.a.emit(0x0F, 0xB7, 0xDB)                             // movzx ebx, bx
	t.pcMem(true, []byte{0x8B}, pcRAX, pcRSI, mem.HdrJitCore)
	t.a.emit(0x48, 0x8B, 0x44, 0xD8, 0xF8) // mov rax, [rax+rbx*8-8]: the kernel
	t.a.emit(0x4C, 0x8D, 0x1D)             // lea r11, [rip+answered]
	answered := t.a.label()
	t.a.u32(0)
	t.a.emit(0xFF, 0xE0) // jmp rax
	t.handoff()
	t.a.patchRel32At(answered, t.a.label())

	// The answer, R12 its kind and R13 its payload.
	t.pcMem(true, []byte{0x8B}, pcRCX, pcRSI, mem.HdrStackSP)
	t.pyArenaMem(true, []byte{0x8B}, pcR12, pcRSI, pcRCX, mem.FrameHeaderSize)
	t.pyArenaMem(true, []byte{0x8B}, pcR13, pcRSI, pcRCX, mem.FrameHeaderSize+payloadOff)
	t.a.emit(0x49, 0x83, 0xFC, byte(value.KindMissing)) // cmp r12, KindMissing
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.pyIncRef(pcR12, pcR13, pcR11, slow)
	t.pcMem(true, []byte{0x8B}, pcRCX, pcRSI, mem.HdrStackSP)
	t.pyArenaMem(true, []byte{0x8B}, pcR9, pcRSI, pcRCX, mem.FrameHeaderSize+16) // mov r9, the entry
	t.pyArenaMem(false, []byte{0x83}, 0, pcRSI, pcR9, mem.PyBKHitsOff)           // add dword [entry hits], 1
	t.a.emit(1)
	return t.pyJmp()
}

// pyBuiltinTail is the rest of a call a builtin's kernel answered, its answer one counted reference in
// the out slot: the callee's and the arguments' registers let go of and unbound, the destination's
// old value let go of and the answer moved there, then the deaths, as the interpreter's case does.
// Each reference is let go of only while its object stays counted at least once; one that would
// reach zero gives back the ones let go of before it and leaves the rest to Go, the call done
// (finishCall).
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
		var none []int
		t.pyLoadLet(r)
		t.pyCounted(pcR12, pcR13, &none)
		t.pyMem(0x8B, pcR11, pcR13, -mem.CellPrefixSize)
		t.pyRegImm(8, pcR11, pyRCImmortal)
		none = append(none, t.a.jLongCond(0x85))
		t.pyRegImm(7, pcR11, 2*pyRCOne)
		undo[i] = t.a.jLongCond(0x82) // jb
		t.pyRegImm(5, pcR11, pyRCOne)
		t.pyMem(0x89, pcR11, pcR13, -mem.CellPrefixSize)
		t.patchAll(none)
	}
	t.a.emit(0x0F, 0x57, 0xC9) // xorps xmm1, xmm1
	for i := range c + 1 {
		t.a.emit(0xF3, 0x0F, 0x7F, 0x8F) // movdqu [rdi+b+i], xmm1
		t.a.u32(slot(b + i))
	}
	if !aDies {
		t.outSlotTo(a)
	}
	for _, r := range t.deaths {
		t.a.emit(0xF3, 0x0F, 0x7F, 0x8F) // movdqu [rdi+r], xmm1
		t.a.u32(slot(r))
	}
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	for i := len(lets) - 1; i >= 0; i-- {
		t.a.patchRel32At(undo[i], t.a.label())
		if i == 0 {
			break
		}
		var none []int
		t.pyLoadLet(lets[i-1])
		t.pyCounted(pcR12, pcR13, &none)
		t.pyMem(0x8B, pcR11, pcR13, -mem.CellPrefixSize)
		t.pyRegImm(8, pcR11, pyRCImmortal)
		none = append(none, t.a.jLongCond(0x85))
		t.pyRegImm(0, pcR11, pyRCOne)
		t.pyMem(0x89, pcR11, pcR13, -mem.CellPrefixSize)
		t.patchAll(none)
	}
	t.handoff()
}

// pyLetResult stands in the list of references a builtin call lets go of for the answer itself, in
// the out slot, of a call whose destination dies.
const pyLetResult = 0xFFFF

// pyLoadLet loads the value a builtin call lets go of into R12 and R13: slot r's, or the answer's.
func (t *tmpl) pyLoadLet(r uint16) {
	if r != pyLetResult {
		t.pyLoadReg(pcR12, slot(r))
		t.pyLoadReg(pcR13, slot(r)+payloadOff)
		return
	}
	t.pcMem(true, []byte{0x8B}, pcRCX, pcRSI, mem.HdrStackSP)
	t.pyArenaMem(true, []byte{0x8B}, pcR12, pcRSI, pcRCX, mem.FrameHeaderSize)
	t.pyArenaMem(true, []byte{0x8B}, pcR13, pcRSI, pcRCX, mem.FrameHeaderSize+payloadOff)
}

// pyMethodField is the offset in a bound method's record (model.RecMethod) of field i's kind: 0 the
// function, 1 its self.
func pyMethodField(i uint32) uint32 {
	return mem.CellHeaderSize + value.ElemSlotsOff + (i+1)*mem.SlotSize
}
