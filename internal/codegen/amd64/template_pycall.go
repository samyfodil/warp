//go:build amd64

package amd64

import (
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The registers of the call and return templates.
const (
	pcRAX = 0
	pcRCX = 1
	pcRDX = 2
	pcRBX = 3
	pcRSI = 6
	pcRDI = 7
	pcR8  = 8
	pcR9  = 9
	pcR10 = 10
	pcR11 = 11
	pcR12 = 12
	pcR13 = 13
)

// pcPrefixDisp is the displacement of a cell's prefix word, its reference count, from its offset: -8.
const pcPrefixDisp = ^uint32(mem.CellPrefixSize - 1)

// PyCallTemplate is the template of call instruction pc (OpPyCall, or OpPyCallMethod, whose slot b+1
// is self or unbound) of a function with nlocals locals, deaths what dies after it: a plain Python
// function the function table (mem.HdrFnTable) enters directly is called in machine code, its frame
// pushed with the arguments moved into it and its call record written (docs/75, the Python call
// record: mem.PyRec*). Its return comes back to the template's continuation (Template.Resume), which
// finishes the call as the interpreter's case does; every exit after it is the call's CALL-DONE, the
// call returned. False for operands it does not cover.
func (b *TemplateBuf) PyCallTemplate(op bytecode.Op, x, y, z uint16, pc uint32, nlocals uint16, deaths []uint16) (Template, bool) {
	if op != bytecode.OpPyCall && op != bytecode.OpPyCallMethod || z > 16 || op == bytecode.OpPyCallMethod && z == 0 {
		return Template{}, false
	}
	if x >= y && x <= y+z || x < nlocals && slices.Contains(deaths, x) {
		return Template{}, false
	}
	t := b.reset()
	t.deaths = deaths
	t.pyCall(op == bytecode.OpPyCallMethod, x, y, z, pc, nlocals)
	t.deaths = nil
	t.finish()
	return t.t, true
}

// PyCallKwTemplate is the template of keyword call instruction pc (OpPyCallKw x, y, z) whose cache
// entry is at arena offset site: a plain function of the code the entry holds (value.PyICCallKw),
// whose keywords name parameters past the positionals, is called as PyCallTemplate's call of the
// positionals, each keyword value moved to the parameter the entry maps it to, letting go of the
// names after.
func (b *TemplateBuf) PyCallKwTemplate(x, y, z uint16, pc uint32, nlocals uint16, deaths []uint16, site uint32) (Template, bool) {
	npos, nkw, method := z&0xFF, z>>8&0x7F, z&0x8000 != 0
	c := npos + nkw
	if c > 16 || nkw == 0 || nkw > value.PyCallKwMax || method && npos == 0 || x >= y && x <= y+c+nkw || x < nlocals && slices.Contains(deaths, x) {
		return Template{}, false
	}
	t := b.reset()
	t.deaths = nil
	for _, r := range deaths {
		if r <= y+c || r > y+c+nkw {
			t.deaths = append(t.deaths, r)
		}
	}
	t.pyHeld = t.pyHeld[:0]
	for r := y + c + 1; r <= y+c+nkw; r++ {
		t.pyHeld = append(t.pyHeld, r)
	}
	t.pySite, t.pyKw = site, nkw
	t.pyCallKw(method, x, y, c, pc, nlocals)
	t.deaths, t.pyHeld = nil, t.pyHeld[:0]
	t.finish()
	return t.t, true
}

// PyReturnTemplate is OpReturn of slot a in a function of numRegs registers: a frame the call template
// pushed (mem.HdrPyDepth above zero) lets go of its registers, slot a's reference moving to the out
// slot, pops and goes back to its caller's continuation; a frame Go entered returns to Go (returned),
// which takes the result and lets go of the registers as the interpreter's return does.
func (b *TemplateBuf) PyReturnTemplate(a, numRegs uint16, gen bool) (Template, bool) {
	if a >= numRegs {
		return Template{}, false
	}
	t := b.reset()
	t.pyReturn(a, numRegs, gen)
	t.finish()
	return t.t, true
}

// PyYieldTemplate is OpPyYield a, b, c, instruction pc of a function of numRegs registers. A frame Go
// entered (mem.HdrPyDepth zero) exits to Go's yield (returned), which suspends the generator; a plain
// generator's frame machine code resumed (jitcore's HandPyGenResume), where no handler is installed
// (park), parks: its registers back in the generator's parked window, the resume point and its code
// offset (value.GenNativeOff) on the generator, slot b's value counted one more in the out slot, and
// back to the resume's continuation. Anything else hands off.
func (b *TemplateBuf) PyYieldTemplate(a, v, c uint16, pc uint32, numRegs uint16, park bool) (Template, bool) {
	if a >= numRegs || v >= numRegs {
		return Template{}, false
	}
	t := b.reset()
	t.pcMem(false, []byte{0x83}, 7, pcRSI, mem.HdrPyDepth) // cmp dword [depth], 0
	t.a.emit(0)
	nested := t.a.jLongCond(0x85)
	t.returned()
	t.a.patchRel32At(nested, t.a.label())
	if park && c&bytecode.PyYieldWrapped == 0 {
		t.pyPark(a, v, pc, numRegs)
	}
	t.handoff()
	t.t.Code = t.a.buf
	return t.t, true
}

// pyPark is PyYieldTemplate's park of a frame machine code resumed; its checks join the handoff after
// it with nothing changed.
func (t *tmpl) pyPark(a, v uint16, pc uint32, numRegs uint16) {
	var slow []int
	t.pcMem(false, []byte{0x83}, 7, pcRDI, slot(numRegs)+mem.PyRecGenOff) // cmp dword [record gen], 0
	t.a.emit(0)
	slow = append(slow, t.a.jLongCond(0x84))
	t.pyLoadReg(pcRAX, slot(v))
	t.pyLoadReg(pcR8, slot(v)+payloadOff)
	t.pyIncRef(pcRAX, pcR8, pcR11, &slow)
	t.pyParkFrame(a, pc+1, value.GenSuspended, numRegs, pcRAX, pcR8, func() {
		// The next instruction's code offset, the low word of the exit code the linker patches in.
		t.a.emit(0x48, 0xB9) // mov rcx, the exit code
		t.t.Exits = append(t.t.Exits, len(t.a.buf))
		t.a.u64(0)
	})
	t.patchAll(slow)
}

// pyParkFrame parks the frame of numRegs registers machine code resumed (jitcore's HandPyGenResume)
// for the generator its record names: the registers moved back to its parked window, the resume
// point at, the yield's register a, no handlers, the code offset native leaves in ECX and state on
// the generator; the value of kind register k and payload register p, one reference, into the out
// slot; the frame popped back to the resume's continuation.
func (t *tmpl) pyParkFrame(a uint16, at, state uint32, numRegs uint16, k, p byte, native func()) {
	t.pcMem(false, []byte{0x8B}, pcR9, pcRDI, slot(numRegs)+mem.PyRecGenOff)                      // mov r9d, [record gen]
	t.pyArenaMem(false, []byte{0x8B}, pcR9, pcRSI, pcR9, mem.CellHeaderSize+value.ObjInternalOff) // its cell
	t.pyArenaMem(false, []byte{0x8B}, pcRBX, pcRSI, pcR9, mem.CellHeaderSize+value.GenFrameOff)   // mov ebx, its parked window
	for i := range numRegs {
		t.a.emit(0xF3, 0x0F, 0x6F, 0x87) // movdqu xmm0, [rdi+i]
		t.a.u32(slot(i))
		t.a.emit(0xF3)
		t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcRBX, mem.CellHeaderSize+slot(i)) // movdqu [window i], xmm0
	}
	cell := func(off uint32, x uint32) {
		t.pyArenaMem(false, []byte{0xC7}, 0, pcRSI, pcR9, mem.CellHeaderSize+off)
		t.a.u32(x)
	}
	cell(value.GenPcOff, at)
	cell(value.GenYieldOff, uint32(a))
	cell(value.GenHandlerSPOff, 0)
	cell(value.GenHandlersOff, 0)
	native()
	t.pyArenaMem(false, []byte{0x89}, pcRCX, pcRSI, pcR9, mem.CellHeaderSize+value.GenNativeOff)
	cell(value.GenStateOff, state)
	t.pyStoreReg(k, 0) // the out slot
	t.pyStoreReg(p, payloadOff)
	t.pyPop(numRegs)
}

// pcMem emits op of register r and the operand [base+disp32], 64 bits wide when w.
func (t *tmpl) pcMem(w bool, op []byte, r, base byte, disp uint32) {
	rex := 0x40 | r>>3<<2 | base>>3
	if w {
		rex |= 0x08
	}
	if rex != 0x40 {
		t.a.emit(rex)
	}
	t.a.emit(op...)
	t.a.emit(0x80 | r&7<<3 | base&7)
	if base&7 == 4 {
		t.a.emit(0x24)
	}
	t.a.u32(disp)
}

// pyCall is PyCallTemplate's code, the call's checks first: any that fails hands the call off with
// nothing changed.
func (t *tmpl) pyCall(method bool, a, b, c uint16, pc uint32, nlocals uint16) {
	var slow []int
	temp := a >= nlocals
	if temp {
		// The interpreter unbinds a temporary destination before the call.
		t.pyLoadReg(pcRAX, slot(a))
		t.pyLoadReg(pcR8, slot(a)+payloadOff)
		t.pyAlive(pcRAX, pcR8, pcR11, 2, &slow)
	}
	t.a.emit(0x48, 0x81, 0xBF) // cmp qword [rdi+b kind], KindFunction
	t.a.u32(slot(b))
	t.a.u32(uint32(value.KindFunction))
	notFn := t.a.jLongCond(0x85)
	t.pcMem(false, []byte{0x8B}, pcR10, pcRDI, slot(b)+payloadOff) // mov r10d, the function object
	cont := t.pyEnter(method, false, a, b, c, pc, temp, &slow)
	// The continuation: the callee's result, one reference, is in the out slot. The other callees
	// are in the cold part.
	t.t.Resume = t.a.label()
	t.done = true
	t.a.patchRel32At(cont, t.t.Resume)
	t.pyCallDone(a, b, c, temp, true)
	t.coldFrom([]int{notFn})
	t.done = false
	var ctorCont int
	if !method {
		// A class with a construct plan (mem.PyCtor*) for its version tag: its __init__ called on an
		// instance made from the plan, the instance in slot b in the class's place.
		t.a.emit(0x48, 0x81, 0xBF) // cmp qword [rdi+b kind], KClass
		t.a.u32(slot(b))
		t.a.u32(uint32(model.KClass))
		notCls := t.a.jLongCond(0x85)
		t.pcMem(false, []byte{0x8B}, pcR10, pcRDI, slot(b)+payloadOff)                                           // mov r10d, the class
		t.pyArenaMem(false, []byte{0x8B}, pcRAX, pcRSI, pcR10, mem.CellHeaderSize+value.PyClsPlanOff+payloadOff) // mov eax, its plan
		t.a.emit(0x85, 0xC0)                                                                                     // test eax, eax
		slow = append(slow, t.a.jLongCond(0x84))
		t.pyArenaMem(false, []byte{0x8B}, pcR8, pcRSI, pcRAX, mem.PyCtorVersionOff)                                // mov r8d, its version tag
		t.pyArenaMem(false, []byte{0x3B}, pcR8, pcRSI, pcR10, mem.CellHeaderSize+value.PyClsVersionOff+payloadOff) // cmp r8d, the class's
		slow = append(slow, t.a.jLongCond(0x85))
		t.pyArenaMem(false, []byte{0x8B}, pcR10, pcRSI, pcRAX, mem.PyCtorInitOff) // mov r10d, its __init__
		t.a.emit(0x45, 0x85, 0xD2)                                                // test r10d, r10d: none, object()'s kernel's
		noInit := t.a.jLongCond(0x84)
		ctorCont = t.pyEnter(false, true, a, b, c, pc, temp, &slow)
		t.a.patchRel32At(notCls, t.a.label())
		t.a.patchRel32At(noInit, t.a.label())
	}
	hostCont, hostAt, boundJump, boundCont := -1, -1, -1, -1
	if !method {
		// A host function's call is made in place, R11 the jump to the continuation, past the
		// call's handoff (jitcore's handGoCall, through mem.HdrGoCall), with the callee's slot and
		// argument count in HdrScratch0. Where it is not, the call exits there with the host call
		// mark, and the jump's address and the constant pool's offset in HdrScratch1 and HdrScratch2
		// are for the trampoline's hook (load.HostHook) to make it, the arguments let go of and the
		// result in the out slot, and go on at the continuation.
		t.a.emit(0x48, 0x81, 0xBF) // cmp qword [rdi+b kind], KMeth
		t.a.u32(slot(b))
		t.a.u32(uint32(model.KMeth))
		notMeth := t.a.jLongCond(0x85)
		// A bound builtin's call runs the builtin's kernel on the method's self (pyBuiltinCall),
		// which sends a host function's back to hostAt.
		t.pcMem(false, []byte{0x8B}, pcR10, pcRDI, slot(b)+payloadOff)      // mov r10d, the method record
		t.pyArenaMem(true, []byte{0x81}, 7, pcRSI, pcR10, pyMethodField(0)) // cmp qword [its function's kind], KBuiltin
		t.a.u32(uint32(model.KBuiltin))
		host := t.a.jLongCond(0x85)
		t.pyArenaMem(true, []byte{0x8B}, pcRAX, pcRSI, pcR10, pyMethodField(0)+payloadOff) // mov rax, the builtin's id
		t.pcMem(true, []byte{0x8B}, pcR9, pcRSI, mem.HdrPyBuiltinKernels)                  // r9: the entries and their count
		t.a.emit(0x41, 0xBB, 1, 0, 0, 0)                                                   // mov r11d, 1: bound
		boundJump = t.pyJmp()
		t.a.patchRel32At(host, t.a.label())
		// A bound Python function's: self, then the arguments.
		t.pyArenaMem(true, []byte{0x81}, 7, pcRSI, pcR10, pyMethodField(0)) // cmp qword [its function's kind], KindFunction
		t.a.u32(uint32(value.KindFunction))
		host = t.a.jLongCond(0x85)
		t.pyArenaMem(false, []byte{0x8B}, pcR10, pcRSI, pcR10, pyMethodField(0)+payloadOff) // mov r10d, the function
		t.pyBound = true
		boundCont = t.pyEnter(false, false, a, b, c, pc, temp, &slow)
		t.pyBound = false
		t.a.patchRel32At(host, t.a.label())
		hostAt = t.a.label()
		t.pcMem(true, []byte{0xC7}, 0, pcRSI, mem.HdrScratch0) // mov qword [rsi+HdrScratch0], b|c<<16
		t.a.u32(uint32(b) | uint32(c)<<16)
		t.a.emit(0x49, 0x89, 0xD3) // mov r11, rdx
		t.a.emit(0x49, 0x29, 0xF3) // sub r11, rsi: the constant pool's offset
		t.pcMem(true, []byte{0x89}, pcR11, pcRSI, mem.HdrScratch2)
		t.a.emit(0x4C, 0x8D, 0x1D) // lea r11, [rip+the jump to the continuation]
		lea := t.a.label()
		t.a.u32(0)
		t.pcMem(true, []byte{0x89}, pcR11, pcRSI, mem.HdrScratch1)
		t.pcMem(false, []byte{0xFF}, 4, pcRSI, mem.HdrGoCall) // jmp qword [rsi+HdrGoCall]
		t.handoff()
		t.t.HostCalls = append(t.t.HostCalls, t.t.Exits[len(t.t.Exits)-1])
		t.a.patchRel32At(lea, t.a.label())
		t.a.emit(0xE9) // jmp rel32: the continuation
		hostCont = t.a.label()
		t.a.u32(0)
		t.a.patchRel32At(notMeth, t.a.label())
	}
	builtin := t.pyBuiltinCall(method, b, c, boundJump, hostAt, &slow)
	t.patchAll(slow)
	t.handoff()
	if hostCont >= 0 {
		t.a.patchRel32At(hostCont, t.t.Resume)
	}
	if boundCont >= 0 {
		t.a.patchRel32At(boundCont, t.t.Resume)
	}
	t.done = true

	t.a.patchRel32At(builtin, t.a.label())
	t.pyBuiltinTail(a, b, c)

	if !method {
		// A construct's continuation: __init__ returned None, the call's result is the instance,
		// moved from slot b to the out slot, and the call finishes with no callee to let go of;
		// anything else leaves the TypeError to Go.
		t.a.patchRel32At(ctorCont, t.a.label())
		t.pcMem(true, []byte{0x8B}, pcRCX, pcRSI, mem.HdrStackSP)
		t.pyArenaMem(true, []byte{0x83}, 7, pcRSI, pcRCX, mem.FrameHeaderSize) // cmp qword [out kind], KNone
		t.a.emit(byte(model.KNone))
		notNone := t.a.jLongCond(0x85)
		t.a.emit(0xF3, 0x0F, 0x6F, 0x87) // movdqu xmm0, [rdi+b]
		t.a.u32(slot(b))
		t.a.emit(0xF3)
		t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcRCX, mem.FrameHeaderSize) // movdqu [out slot], xmm0
		t.a.emit(0x0F, 0x57, 0xC9)                                                    // xorps xmm1, xmm1
		t.a.emit(0xF3, 0x0F, 0x7F, 0x8F)                                              // movdqu [rdi+b], xmm1
		t.a.u32(slot(b))
		t.pyCallDone(a, b, c, temp, false)
		t.a.patchRel32At(notNone, t.a.label())
		t.handoff()
	}
}

// pyCallKw is PyCallKwTemplate's code: pyCall's of a function, c arguments, pyEnter checking the
// cache entry (pyKwGuard).
func (t *tmpl) pyCallKw(method bool, a, b, c uint16, pc uint32, nlocals uint16) {
	var slow []int
	temp := a >= nlocals
	if temp {
		t.pyLoadReg(pcRAX, slot(a))
		t.pyLoadReg(pcR8, slot(a)+payloadOff)
		t.pyAlive(pcRAX, pcR8, pcR11, 2, &slow)
	}
	t.a.emit(0x48, 0x81, 0xBF) // cmp qword [rdi+b kind], KindFunction
	t.a.u32(slot(b))
	t.a.u32(uint32(value.KindFunction))
	slow = append(slow, t.a.jLongCond(0x85))
	t.pcMem(false, []byte{0x8B}, pcR10, pcRDI, slot(b)+payloadOff) // mov r10d, the function object
	cont := t.pyEnter(method, false, a, b, c, pc, temp, &slow)
	t.patchAll(slow)
	t.handoff()
	t.t.Resume = t.a.label()
	t.done = true
	t.a.patchRel32At(cont, t.t.Resume)
	t.pyCallDone(a, b, c, temp, true)
}

// pyKwGuard checks, for a keyword call, that the callee's code (R8) is the cache entry's at pySite,
// its kind PyICCallKw and its version the binding of a method call's self: 1 bound, 2 unbound.
func (t *tmpl) pyKwGuard(method bool, b uint16, slow *[]int) {
	t.a.emit(0x49, 0xBB) // mov r11, the entry
	t.a.u64(uint64(t.pySite))
	t.pyArenaMem(false, []byte{0x3B}, pcR8, pcRSI, pcR11, value.PyICOwnerOff) // cmp r8d, [entry owner]
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x0F, 0xB6}, pcR12, pcRSI, pcR11, value.PyICKindOff) // movzx r12d, byte [entry kind]
	t.a.emit(0x41, 0x83, 0xFC, value.PyICCallKw)                                    // cmp r12d, PyICCallKw
	*slow = append(*slow, t.a.jLongCond(0x85))
	if method {
		t.a.emit(0x45, 0x31, 0xE4) // xor r12d, r12d
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+b+1 kind], 0
		t.a.u32(slot(b + 1))
		t.a.emit(0)
		t.a.emit(0x41, 0x0F, 0x94, 0xC4)                                             // sete r12b
		t.a.emit(0x41, 0xFF, 0xC4)                                                   // inc r12d
		t.pyArenaMem(false, []byte{0x3B}, pcR12, pcRSI, pcR11, value.PyICVersionOff) // cmp r12d, [entry version]
	} else {
		t.pyArenaMem(false, []byte{0x83}, 7, pcRSI, pcR11, value.PyICVersionOff) // cmp dword [entry version], 1
		t.a.emit(1)
	}
	*slow = append(*slow, t.a.jLongCond(0x85))
}

// pyEnter is a call's way into the Python function whose object is in r10: its checks, any that fails
// joining slow with nothing changed, then the frame pushed, the arguments moved into it and the callee
// entered. A construct (ctor) calls a class's __init__ with self the instance pyNewInstance makes, its
// arguments after self, and needs a callee with no free variables; a special method's call
// (pySpecial), which copies its arguments, each counted one more, the function its record's and its
// closure's register. It returns the offset of the continuation's address in the call record, for the
// caller to patch.
func (t *tmpl) pyEnter(method, ctor bool, a, b, c uint16, pc uint32, temp bool, slow *[]int) int {
	special := len(t.pySpecial) != 0
	bound := t.pyBound
	kw := t.pyKw
	t.pyArenaMem(false, []byte{0x8B}, pcRAX, pcRSI, pcR10, mem.CellHeaderSize+value.ObjInternalOff) // mov eax, its cell
	t.pyArenaMem(false, []byte{0x8B}, pcR8, pcRSI, pcRAX, mem.CellHeaderSize+value.FuncTargetOff)   // mov r8d, fi
	if t.pySite != 0 && !special {
		t.pyKwGuard(method, b, slow)
	}
	t.pcMem(false, []byte{0x3B}, pcR8, pcRSI, mem.HdrFnTable+4) // cmp r8d, the table's count
	*slow = append(*slow, t.a.jLongCond(0x83))
	t.a.emit(0x4D, 0x89, 0xC1)                                             // mov r9, r8
	t.a.emit(0x49, 0xC1, 0xE1, mem.FnTabEntryShift)                        // shl r9, FnTabEntryShift
	t.pcMem(false, []byte{0x8B}, pcRCX, pcRSI, mem.HdrFnTable)             // mov ecx, the table's body
	t.a.emit(0x49, 0x01, 0xC9)                                             // add r9, rcx: the entry
	t.pyArenaMem(true, []byte{0x8B}, pcRCX, pcRSI, pcR9, mem.FnTabAddrOff) // mov rcx, its code
	t.a.emit(0x48, 0x85, 0xC9)                                             // test rcx, rcx
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.pyArenaMem(false, []byte{0x8B}, pcRBX, pcRSI, pcR9, mem.FnTabFlagsOff) // mov ebx, its flags
	t.a.emit(0xF7, 0xC3)                                                     // test ebx, NoDirect
	t.a.u32(mem.FnTabFlagNoDirect)
	// A plain call enters a callee whose *args alone keeps it from direct calls (pyVarArgs).
	varargs := !ctor && !bound && !special && kw == 0 && !t.pyGoEntry
	noDirect := t.a.jLongCond(0x85)
	if !varargs {
		*slow = append(*slow, noDirect)
	}
	if ctor {
		t.a.emit(0xF7, 0xC3) // test ebx, a closure's register
		t.a.u32(0xFFFF << mem.FnTabPyClosureShift)
		*slow = append(*slow, t.a.jLongCond(0x85))
	}
	// n arguments bind the parameters, or the first of them when the linked defaults have the rest.
	params := func(n uint16) {
		t.pyArenaMem(false, []byte{0x8B}, pcR13, pcRSI, pcR9, mem.FnTabParamsOff) // mov r13d, [entry params]
		t.a.emit(0x41, 0x81, 0xED)                                                // sub r13d, n: the parameters left
		t.a.u32(uint32(n))
		*slow = append(*slow, t.a.jLongCond(0x82))
		t.pyArenaMem(false, []byte{0x3B}, pcR13, pcRSI, pcR9, mem.PyTabKwOnlyOff) // cmp r13d, [entry keyword-only]: none bound by position
		*slow = append(*slow, t.a.jLongCond(0x82))
		if kw != 0 {
			return
		}
		t.a.emit(0x45, 0x85, 0xED) // test r13d, r13d
		all := t.a.jLongCond(0x84)
		t.pyArenaMem(false, []byte{0x3B}, pcR13, pcRSI, pcR9, mem.PyTabDefaultsNOff) // cmp r13d, [entry defaults]
		*slow = append(*slow, t.a.jLongCond(0x87))
		t.a.patchRel32At(all, t.a.label())
	}
	if method {
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+b+1 kind], 0: no self
		t.a.u32(slot(b + 1))
		t.a.emit(0)
		self := t.a.jLongCond(0x85)
		params(c - 1 - kw)
		done := t.pyJmp()
		t.a.patchRel32At(self, t.a.label())
		params(c - kw)
		t.a.patchRel32At(done, t.a.label())
	} else if ctor || bound {
		params(c + 1)
	} else {
		params(c - kw)
	}
	if kw != 0 {
		// The parameters from the entry's first not named on take their linked defaults.
		t.a.emit(0x49, 0xBB) // mov r11, the entry
		t.a.u64(uint64(t.pySite))
		t.pyArenaMem(false, []byte{0x8B}, pcR13, pcRSI, pcR9, mem.FnTabParamsOff) // mov r13d, [entry params]
		t.pyArenaMem(false, []byte{0x2B}, pcR13, pcRSI, pcR11, value.PyICAuxOff)  // sub r13d, [cache entry first unnamed]
		*slow = append(*slow, t.a.jLongCond(0x82))
		t.pyArenaMem(false, []byte{0x3B}, pcR13, pcRSI, pcR9, mem.PyTabDefaultsNOff) // cmp r13d, [entry defaults]
		*slow = append(*slow, t.a.jLongCond(0x87))
	}
	dicts := t.a.label()
	t.a.emit(0xF7, 0xC3) // test ebx, PyDicts
	t.a.u32(mem.FnTabFlagPyDicts)
	nodict := t.a.jLongCond(0x84)
	t.pyArenaMem(false, []byte{0x8B}, pcR11, pcRSI, pcR9, mem.PyTabGlobalsOff)                  // mov r11d, the globals linked for
	t.pyArenaMem(false, []byte{0x3B}, pcR11, pcRSI, pcRAX, mem.CellHeaderSize+value.FuncEnvOff) // cmp r11d, the function's
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x83}, 7, pcRSI, pcRAX, mem.CellHeaderSize+value.FuncBuiltinsOff) // cmp dword [its builtins], 0
	t.a.emit(0)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.a.patchRel32At(nodict, t.a.label())
	t.pcMem(false, []byte{0x8B}, pcR11, pcRSI, mem.HdrPyDepth)   // mov r11d, the depth
	t.pcMem(false, []byte{0x3B}, pcR11, pcRSI, mem.HdrPyDepth+4) // cmp r11d, its limit
	*slow = append(*slow, t.a.jLongCond(0x83))
	t.pcMem(true, []byte{0x8B}, pcR12, pcRSI, mem.HdrStackSP)                // mov r12, sp: the callee's frame
	t.pyArenaMem(false, []byte{0x8B}, pcR13, pcRSI, pcR9, mem.FnTabFrameOff) // mov r13d, its size
	t.a.emit(0x4D, 0x01, 0xE5)                                               // add r13, r12
	t.pcMem(true, []byte{0x3B}, pcR13, pcRSI, mem.HdrStackLimit)             // cmp r13, the limit
	*slow = append(*slow, t.a.jLongCond(0x87))
	if ctor {
		t.pyNewInstance(b, slow)
	}
	pack := -1
	if varargs {
		t.a.emit(0xF6, 0xC7, mem.FnTabFlagPyVarArgs>>8) // test bh, PyVarArgs
		pack = t.a.jLongCond(0x85)
	}

	// No way back from here: the frame, as mem.PushFrameNoZero writes it.
	pushed := t.a.label()
	t.pcMem(true, []byte{0x89}, pcR13, pcRSI, mem.HdrStackSP)                  // mov [sp], r13
	t.pyArenaMem(false, []byte{0x89}, pcR12, pcRSI, pcR12, 0)                  // mov [frame], r12d: prevSP
	t.pyArenaMem(false, []byte{0x8B}, pcR13, pcRSI, pcR9, mem.PyTabSlotsOff)   // mov r13d, the frame's slots
	t.pyArenaMem(false, []byte{0x89}, pcR13, pcRSI, pcR12, 4)                  // mov [frame+4], r13d: numSlots
	t.pyArenaMem(false, []byte{0x8B}, pcR13, pcRSI, pcR9, mem.FnTabMetaOff)    // mov r13d, the record's displacement
	t.pyArenaMem(true, []byte{0x8D}, pcR13, pcR12, pcR13, mem.FrameHeaderSize) // lea r13, [r12+r13+8]: the record
	t.pcMem(true, []byte{0x8B}, pcR11, pcRSI, mem.HdrCurrent)                  // mov r11, the caller's HdrCurrent
	t.pyArenaMem(true, []byte{0x89}, pcR11, pcRSI, pcR13, mem.PyRecCallerOff)
	t.a.emit(0x4C, 0x8D, 0x1D) // lea r11, [rip+continuation]
	cont := t.a.label()
	t.a.u32(0)
	t.pyArenaMem(true, []byte{0x89}, pcR11, pcRSI, pcR13, mem.PyRecResumeOff)
	t.pyArenaMem(false, []byte{0xC7}, 0, pcRSI, pcR13, mem.PyRecPCOff) // mov dword [record pc], pc
	t.a.u32(pc)
	t.a.emit(0x49, 0x89, 0xD3) // mov r11, rdx
	t.a.emit(0x49, 0x29, 0xF3) // sub r11, rsi: the caller's constants
	t.pyArenaMem(false, []byte{0x89}, pcR11, pcRSI, pcR13, mem.PyRecConstsOff)
	if ctor {
		t.pcMem(false, []byte{0x8B}, pcR11, pcRDI, slot(b)+payloadOff)                                             // mov r11d, the instance
		t.pyArenaMem(false, []byte{0x8B}, pcR11, pcRSI, pcR11, mem.CellHeaderSize+value.PyInstClassOff+payloadOff) // its class
		t.pyArenaMem(false, []byte{0x8B}, pcR11, pcRSI, pcR11, mem.CellHeaderSize+value.PyClsPlanOff+payloadOff)   // its plan
		t.pyArenaMem(false, []byte{0x8B}, pcR11, pcRSI, pcR11, mem.PyCtorInitOff)                                  // its __init__
		t.pyArenaMem(true, []byte{0x89}, pcR11, pcRSI, pcR13, mem.PyRecFuncOff)                                    // mov [record func], r11
	} else if special || bound {
		t.pyArenaMem(true, []byte{0x89}, pcR10, pcRSI, pcR13, mem.PyRecFuncOff) // mov [record func], r10
	} else {
		t.pyArenaMem(true, []byte{0xC7}, 0, pcRSI, pcR13, mem.PyRecFuncOff) // mov qword [record func], 0
		t.a.u32(0)
	}
	t.a.emit(0x4D, 0x89, 0xC3)                                // mov r11, r8
	t.a.emit(0x49, 0xC1, 0xE3, 32)                            // shl r11, 32
	t.a.emit(0x4D, 0x09, 0xE3)                                // or r11, r12
	t.pcMem(true, []byte{0x89}, pcR11, pcRSI, mem.HdrCurrent) // HdrCurrent = frame | fi<<32
	t.pcMem(false, []byte{0x83}, 0, pcRSI, mem.HdrPyDepth)    // add dword [depth], 1
	t.a.emit(1)
	if temp {
		t.pyLoadReg(pcRAX, slot(a))
		t.pyLoadReg(pcR10, slot(a)+payloadOff)
		t.pyDecRef(pcRAX, pcR10, pcR8)
		t.storeImm(slot(a), 0)
		t.storeImm(slot(a)+payloadOff, 0)
	}
	t.a.emit(0x0F, 0x57, 0xC9) // xorps xmm1, xmm1
	varMove := -1
	if varargs {
		t.a.emit(0xF6, 0xC7, mem.FnTabFlagPyVarArgs>>8) // test bh, PyVarArgs
		varMove = t.a.jLongCond(0x85)
	}
	move := func(first, n, at uint16) {
		for i := range n {
			t.a.emit(0xF3, 0x0F, 0x6F, 0x87) // movdqu xmm0, [rdi+argument]
			t.a.u32(slot(first + i))
			t.a.emit(0xF3)
			t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcR12, mem.FrameHeaderSize+slot(at+i)) // movdqu [callee slot at+i], xmm0
			t.a.emit(0xF3, 0x0F, 0x7F, 0x8F)                                                         // movdqu [rdi+argument], xmm1
			t.a.u32(slot(first + i))
		}
		t.a.emit(0x41, 0xBB) // mov r11d, the bytes moved
		t.a.u32(slot(at + n))
	}
	if ctor {
		// self: the instance, whose reference slot b keeps too.
		t.a.emit(0xF3, 0x0F, 0x6F, 0x87) // movdqu xmm0, [rdi+b]
		t.a.u32(slot(b))
		t.a.emit(0xF3)
		t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcR12, mem.FrameHeaderSize) // movdqu [callee slot 0], xmm0
		move(b+1, c, 1)
	} else if bound {
		// self: the method's, counted one more (the method keeps it alive).
		var never []int
		t.pcMem(false, []byte{0x8B}, pcR10, pcRDI, slot(b)+payloadOff)                    // mov r10d, the method record
		t.pyArenaMem(true, []byte{0x8B}, pcRAX, pcRSI, pcR10, pyMethodField(1))           // mov rax, its self's kind
		t.pyArenaMem(true, []byte{0x8B}, pcR8, pcRSI, pcR10, pyMethodField(1)+payloadOff) // mov r8, its payload
		t.pyIncRef(pcRAX, pcR8, pcR13, &never)
		t.patchAll(never)
		t.pyArenaMem(true, []byte{0x89}, pcRAX, pcRSI, pcR12, mem.FrameHeaderSize)           // mov [callee slot 0], rax
		t.pyArenaMem(true, []byte{0x89}, pcR8, pcRSI, pcR12, mem.FrameHeaderSize+payloadOff) // mov [callee slot 0+8], r8
		move(b+1, c, 1)
	} else if special {
		var never []int // pySpecialCall found none dead
		for i, s := range t.pySpecial {
			t.pyLoadReg(pcRAX, slot(s))
			t.pyLoadReg(pcR8, slot(s)+payloadOff)
			t.pyIncRef(pcRAX, pcR8, pcR13, &never)
			t.a.emit(0xF3, 0x0F, 0x6F, 0x87) // movdqu xmm0, [rdi+argument]
			t.a.u32(slot(s))
			t.a.emit(0xF3)
			t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcR12, mem.FrameHeaderSize+slot(uint16(i))) // movdqu [callee slot i], xmm0
		}
		n := uint16(len(t.pySpecial))
		if t.pySpecialName != 0 {
			// The name: an interned str, counted one more.
			t.a.emit(0xB8) // mov eax, KindString
			t.a.u32(uint32(value.KindString))
			t.a.emit(0x41, 0xB8) // mov r8d, the key
			t.a.u32(t.pySpecialName)
			t.pyIncRef(pcRAX, pcR8, pcR13, &never)
			t.pyArenaMem(true, []byte{0x89}, pcRAX, pcRSI, pcR12, mem.FrameHeaderSize+slot(n))           // mov [callee slot n], rax
			t.pyArenaMem(true, []byte{0x89}, pcR8, pcRSI, pcR12, mem.FrameHeaderSize+slot(n)+payloadOff) // mov [callee slot n+8], r8
			n++
		}
		t.patchAll(never)
		t.a.emit(0x41, 0xBB) // mov r11d, the bytes copied
		t.a.u32(slot(n))
	} else if method {
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+b+1 kind], 0
		t.a.u32(slot(b + 1))
		t.a.emit(0)
		self := t.a.jLongCond(0x85)
		t.a.emit(0xF3, 0x0F, 0x7F, 0x8F) // movdqu [rdi+b+1], xmm1
		t.a.u32(slot(b + 1))
		move(b+2, c-1-kw, 0)
		done := t.pyJmp()
		t.a.patchRel32At(self, t.a.label())
		move(b+1, c-kw, 0)
		t.a.patchRel32At(done, t.a.label())
	} else {
		move(b+1, c-kw, 0)
	}
	if kw != 0 {
		t.a.emit(0x49, 0xBB) // mov r11, the cache entry
		t.a.u64(uint64(t.pySite))
		t.pyArenaMem(false, []byte{0x8B}, pcR11, pcRSI, pcR11, value.PyICAuxOff) // mov r11d, its first unnamed parameter
		t.a.emit(0x41, 0xC1, 0xE3, 0x04)                                         // shl r11d, 4: the bytes not to fill
	}
	// The parameters past the arguments: the last of the linked defaults, immortal or uncounted.
	t.pyArenaMem(false, []byte{0x8B}, pcRAX, pcRSI, pcR9, mem.FnTabParamsOff) // mov eax, [entry params]
	t.a.emit(0xC1, 0xE0, 0x04)                                                // shl eax, 4
	t.a.emit(0x44, 0x29, 0xD8)                                                // sub eax, r11d: the bytes to fill
	nofill := t.a.jLongCond(0x84)
	t.pyArenaMem(false, []byte{0x8B}, pcR13, pcRSI, pcR9, mem.PyTabDefaultsNOff) // mov r13d, [entry defaults]
	t.a.emit(0x41, 0xC1, 0xE5, 0x04)                                             // shl r13d, 4
	t.a.emit(0x41, 0x29, 0xC5)                                                   // sub r13d, eax
	t.pyArenaMem(false, []byte{0x03}, pcR13, pcRSI, pcR9, mem.PyTabDefaultsOff)  // add r13d, [entry values]
	fill := t.a.label()
	t.a.emit(0xF3)
	t.pyArenaMem(false, []byte{0x0F, 0x6F}, 0, pcRSI, pcR13, 0)                // movdqu xmm0, [rsi+r13]
	t.pyArenaMem(true, []byte{0x8D}, pcR10, pcR12, pcR11, mem.FrameHeaderSize) // lea r10, [r12+r11+8]
	t.a.emit(0xF3)
	t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcR10, 0) // movdqu [rsi+r10], xmm0
	t.a.emit(0x49, 0x83, 0xC5, 16)                              // add r13, 16
	t.a.emit(0x49, 0x83, 0xC3, 16)                              // add r11, 16
	t.a.emit(0x83, 0xE8, 16)                                    // sub eax, 16
	t.a.emit(0x75, byte(int8(fill-(t.a.label()+2))))            // jnz fill
	t.a.patchRel32At(nofill, t.a.label())
	moved := t.a.label()
	if kw != 0 {
		// Each keyword's value: to the parameter the cache entry names.
		t.a.emit(0x49, 0xBB) // mov r11, the cache entry
		t.a.u64(uint64(t.pySite))
		for i := range kw {
			from := slot(b + c - kw + 1 + i)
			t.pyArenaMem(false, []byte{0x0F, 0xB6}, pcRAX, pcRSI, pcR11, value.PyICKeyOff+uint32(i)) // movzx eax, byte [its parameter]
			t.a.emit(0xC1, 0xE0, 0x04)                                                               // shl eax, 4
			t.pyArenaMem(true, []byte{0x8D}, pcR10, pcR12, pcRAX, mem.FrameHeaderSize)               // lea r10, [r12+rax+8]
			t.a.emit(0xF3, 0x0F, 0x6F, 0x87)                                                         // movdqu xmm0, [rdi+value]
			t.a.u32(from)
			t.a.emit(0xF3)
			t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcR10, 0) // movdqu [rsi+r10], xmm0
			t.a.emit(0xF3, 0x0F, 0x7F, 0x8F)                            // movdqu [rdi+value], xmm1
			t.a.u32(from)
		}
	}
	// The callee's entry (PyCallEntry) unbinds its other registers.
	// A closure's running function: its upvalues (a class's __init__ has none).
	t.a.emit(0x89, 0xD8)     // mov eax, ebx
	t.a.emit(0xC1, 0xE8, 16) // shr eax, 16
	noclos := t.a.jLongCond(0x84)
	t.a.emit(0xFF, 0xC8)                                                       // dec eax
	t.a.emit(0xC1, 0xE0, 4)                                                    // shl eax, 4
	t.pyArenaMem(true, []byte{0x8D}, pcRAX, pcR12, pcRAX, mem.FrameHeaderSize) // lea rax, [r12+rax+8]
	if special || bound {
		// A special method's function is its record's.
		t.pyArenaMem(false, []byte{0x8B}, pcR10, pcRSI, pcR9, mem.FnTabMetaOff)    // mov r10d, the record's displacement
		t.pyArenaMem(true, []byte{0x8D}, pcR10, pcR12, pcR10, mem.FrameHeaderSize) // lea r10, [r12+r10+8]: the record
		t.pyArenaMem(false, []byte{0x8B}, pcR10, pcRSI, pcR10, mem.PyRecFuncOff)   // mov r10d, [record func]
		t.pyArenaMem(true, []byte{0xC7}, 0, pcRSI, pcRAX, 0)                       // mov qword [rsi+rax], KindFunction
		t.a.u32(uint32(value.KindFunction))
		t.pyArenaMem(true, []byte{0x89}, pcR10, pcRSI, pcRAX, payloadOff) // mov [rsi+rax+8], r10
	} else {
		t.a.emit(0xF3, 0x0F, 0x6F, 0x87) // movdqu xmm0, [rdi+b]
		t.a.u32(slot(b))
		t.a.emit(0xF3)
		t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcRAX, 0) // movdqu [rsi+rax], xmm0
		t.pyLoadReg(pcR10, slot(b)+payloadOff)
	}
	t.pyArenaMem(true, []byte{0x8B}, pcR11, pcRSI, pcR10, pcPrefixDisp)
	t.pyRegImm(8, pcR11, pyRCImmortal)
	immortal := t.a.jLongCond(0x85)
	t.pyRegImm(0, pcR11, pyRCOne)
	t.pyArenaMem(true, []byte{0x89}, pcR11, pcRSI, pcR10, pcPrefixDisp)
	t.a.patchRel32At(noclos, t.a.label())
	t.a.patchRel32At(immortal, t.a.label())
	t.pyArenaMem(true, []byte{0x8D}, pcRDI, pcRSI, pcR12, mem.FrameHeaderSize) // lea rdi, the callee's window
	t.pyArenaMem(false, []byte{0x8B}, pcRDX, pcRSI, pcR9, mem.FnTabConstsOff)  // mov edx, its constants
	t.a.emit(0x48, 0x01, 0xF2)                                                 // add rdx, rsi
	t.a.emit(0xFF, 0xE1)                                                       // jmp rcx
	if varargs {
		t.pyVarArgs(method, b, c, noDirect, dicts, pack, pushed, varMove, moved, slow)
	}
	return cont
}

// pyVarArgs is pyEnter's way for a callee whose entry has FnTabFlagPyVarArgs (its NoDirect jump at
// noDirect), out of line: more arguments than its parameters, the checks from dicts on, the tuple of
// the arguments past the parameters made in the jitcore (HandPyPackArgs, at pack) in the slot of the
// first of them, then from pushed the frame, and at varMove the parameters and the tuple moved into
// it, going on at moved with no defaults to fill.
func (t *tmpl) pyVarArgs(method bool, b, c uint16, noDirect, dicts, pack, pushed, varMove, moved int, slow *[]int) {
	// first: rdi+r10 the first argument, r12d how many (without self, one fewer from slot b+2).
	first := func() {
		t.a.emit(0x41, 0xBA) // mov r10d, the first argument's offset
		t.a.u32(slot(b + 1))
		t.a.emit(0x41, 0xBC) // mov r12d, the arguments
		t.a.u32(uint32(c))
		if method {
			t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+b+1 kind], 0: no self
			t.a.u32(slot(b + 1))
			t.a.emit(0)
			self := t.a.jLongCond(0x85)
			t.a.emit(0x41, 0x83, 0xC2, 16) // add r10d, 16
			t.a.emit(0x41, 0xFF, 0xCC)     // dec r12d
			t.a.patchRel32At(self, t.a.label())
		}
	}
	t.a.patchRel32At(noDirect, t.a.label())
	t.a.emit(0xF6, 0xC7, mem.FnTabFlagPyVarArgs>>8) // test bh, PyVarArgs
	*slow = append(*slow, t.a.jLongCond(0x84))
	first()
	t.pyArenaMem(false, []byte{0x3B}, pcR12, pcRSI, pcR9, mem.FnTabParamsOff) // cmp r12d, [entry params]
	*slow = append(*slow, t.a.jLongCond(0x86))
	t.a.patchRel32At(t.pyJmp(), dicts)

	t.a.patchRel32At(pack, t.a.label())
	first()
	t.a.emit(0x48, 0x8B, 0x86) // mov rax, [rsi+HdrJitCore]
	t.a.u32(uint32(mem.HdrJitCore))
	t.a.emit(0x48, 0x8B, 0x80) // mov rax, [rax+8*index]
	t.a.u32(uint32(8 * jitcore.HandIndex(jitcore.HandPyPackArgs)))
	t.a.emit(0x4C, 0x8D, 0x1D) // lea r11, [rip+packed]
	packed := t.a.label()
	t.a.u32(0)
	t.a.emit(0xFF, 0xE0) // jmp rax
	// The kernel's handoff, its HandoffLen bytes: the call's.
	*slow = append(*slow, t.pyJmp())
	for range jitcore.HandoffLen - 5 {
		t.a.emit(0xCC)
	}
	t.a.patchRel32At(packed, t.a.label())
	t.pyReloadEntry()
	t.a.patchRel32At(t.pyJmp(), pushed)

	// The parameters and the tuple after them.
	t.a.patchRel32At(varMove, t.a.label())
	t.a.emit(0x4C, 0x8D, 0x97) // lea r10, [rdi+b+1]
	t.a.u32(slot(b + 1))
	if method {
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+b+1 kind], 0: no self
		t.a.u32(slot(b + 1))
		t.a.emit(0)
		self := t.a.jLongCond(0x85)
		t.a.emit(0xF3, 0x41, 0x0F, 0x7F, 0x0A) // movdqu [r10], xmm1
		t.a.emit(0x49, 0x83, 0xC2, 16)         // add r10, 16
		t.a.patchRel32At(self, t.a.label())
	}
	t.pyArenaMem(true, []byte{0x8D}, pcR13, pcRSI, pcR12, mem.FrameHeaderSize) // lea r13, the callee's window
	t.pyArenaMem(false, []byte{0x8B}, pcRAX, pcRSI, pcR9, mem.FnTabParamsOff)  // mov eax, [entry params]
	t.a.emit(0xFF, 0xC0)                                                       // inc eax
	t.a.emit(0xC1, 0xE0, 0x04)                                                 // shl eax, 4: the bytes to move
	t.a.emit(0x45, 0x31, 0xDB)                                                 // xor r11d, r11d
	loop := t.a.label()
	t.a.emit(0xF3, 0x43, 0x0F, 0x6F, 0x04, 0x1A)       // movdqu xmm0, [r10+r11]
	t.a.emit(0xF3, 0x43, 0x0F, 0x7F, 0x44, 0x1D, 0x00) // movdqu [r13+r11], xmm0
	t.a.emit(0xF3, 0x43, 0x0F, 0x7F, 0x0C, 0x1A)       // movdqu [r10+r11], xmm1
	t.a.emit(0x49, 0x83, 0xC3, 16)                     // add r11, 16
	t.a.emit(0x41, 0x39, 0xC3)                         // cmp r11d, eax
	t.a.emit(0x72, byte(int8(loop-(t.a.label()+2))))   // jb loop
	t.a.patchRel32At(t.pyJmp(), moved)
}

// pyReloadEntry loads again what the frame's push reads of the callee (r8 its index) once a kernel
// used the registers: r12 the stack pointer, r9 the entry, rcx its code and r13 past the frame.
func (t *tmpl) pyReloadEntry() {
	t.pcMem(true, []byte{0x8B}, pcR12, pcRSI, mem.HdrStackSP)              // mov r12, sp
	t.pcMem(false, []byte{0x8B}, pcR9, pcRSI, mem.HdrFnTable)              // mov r9d, the table's body
	t.a.emit(0x4C, 0x89, 0xC1)                                             // mov rcx, r8
	t.a.emit(0x48, 0xC1, 0xE1, mem.FnTabEntryShift)                        // shl rcx, FnTabEntryShift
	t.a.emit(0x49, 0x01, 0xC9)                                             // add r9, rcx: the entry
	t.pyArenaMem(true, []byte{0x8B}, pcRCX, pcRSI, pcR9, mem.FnTabAddrOff) // mov rcx, its code
	t.pyArenaMem(false, []byte{0x8B}, pcR13, pcRSI, pcR9, mem.FnTabFrameOff)
	t.a.emit(0x4D, 0x01, 0xE5) // add r13, r12
}

// pyNewInstance makes the instance of the class in slot b from its construct plan, in the jitcore
// (HandPyNewInstance), or joins slow with nothing changed; the instance takes slot b, the class's
// reference passing to it. The kernel uses rax, rcx, r9, r12 and r13, which it leaves for the frame's
// push as the checks before it left them: r9 the callee's entry, rcx its code, r12 the stack pointer
// and r13 past the frame.
func (t *tmpl) pyNewInstance(b uint16, slow *[]int) {
	t.pcMem(false, []byte{0x8B}, pcR10, pcRDI, slot(b)+payloadOff)                                           // mov r10d, the class
	t.pyArenaMem(false, []byte{0x8B}, pcR10, pcRSI, pcR10, mem.CellHeaderSize+value.PyClsPlanOff+payloadOff) // mov r10d, its plan
	t.a.emit(0x48, 0x8B, 0x86)                                                                               // mov rax, [rsi+HdrJitCore]
	t.a.u32(uint32(mem.HdrJitCore))
	t.a.emit(0x48, 0x8B, 0x80) // mov rax, [rax+8*index]
	t.a.u32(uint32(8 * jitcore.HandIndex(jitcore.HandPyNewInstance)))
	t.a.emit(0x4C, 0x8D, 0x1D) // lea r11, [rip+made]
	made := t.a.label()
	t.a.u32(0)
	t.a.emit(0xFF, 0xE0) // jmp rax
	t.handoff()
	t.a.patchRel32At(made, t.a.label())
	t.a.emit(0x48, 0xC7, 0x87) // mov qword [rdi+b kind], KObj
	t.a.u32(slot(b))
	t.a.u32(uint32(model.KObj))
	t.pcMem(true, []byte{0x89}, pcR10, pcRDI, slot(b)+payloadOff)          // mov [rdi+b payload], r10
	t.pcMem(true, []byte{0x8B}, pcR12, pcRSI, mem.HdrStackSP)              // mov r12, sp
	t.pcMem(false, []byte{0x8B}, pcR9, pcRSI, mem.HdrFnTable)              // mov r9d, the table's body
	t.a.emit(0x4C, 0x89, 0xC1)                                             // mov rcx, r8
	t.a.emit(0x48, 0xC1, 0xE1, mem.FnTabEntryShift)                        // shl rcx, FnTabEntryShift
	t.a.emit(0x49, 0x01, 0xC9)                                             // add r9, rcx: the entry
	t.pyArenaMem(true, []byte{0x8B}, pcRCX, pcRSI, pcR9, mem.FnTabAddrOff) // mov rcx, its code
	t.pyArenaMem(false, []byte{0x8B}, pcR13, pcRSI, pcR9, mem.FnTabFrameOff)
	t.a.emit(0x4D, 0x01, 0xE5) // add r13, r12
}

// pyReturn is PyReturnTemplate's code. In a frame Go entered (HdrPyDepth 0) it exits to Go
// (returned); in any other, every register but a is let go of in order, as CPython clears a frame's
// locals. A tuple's, list's, dict's, iterator's or view's last reference lets it die in the jitcore
// (PyDrop); any other last
// reference, or a tuple the kernel leaves, empties the registers let go of before it and hands the
// return off, Go's return letting go of the rest.
func (t *tmpl) pyReturn(a, numRegs uint16, gen bool) {
	t.pcMem(false, []byte{0x83}, 7, pcRSI, mem.HdrPyDepth) // cmp dword [depth], 0
	t.a.emit(0)
	goFrame := t.a.jLongCond(0x84)
	var plain []int
	if gen {
		// A generator's frame machine code resumed (its record names the generator) returning None
		// ends the resume; any other return is Go's.
		t.pcMem(false, []byte{0x83}, 7, pcRDI, slot(numRegs)+mem.PyRecGenOff) // cmp dword [record gen], 0
		t.a.emit(0)
		plain = append(plain, t.a.jLongCond(0x84))
		t.a.emit(0x48, 0x81, 0xBF) // cmp qword [rdi+a kind], KNone
		t.a.u32(slot(a))
		t.a.u32(uint32(model.KNone))
		plain = append(plain, t.a.jLongCond(0x85))
	}
	if numRegs > 1 {
		release := func(idx byte) []int {
			var skip []int
			if idx >= 8 {
				t.a.emit(0x41)
			}
			t.a.emit(0x81, 0xF8|idx&7) // cmp idx32, slot a: the result's
			t.a.u32(slot(a))
			skip = append(skip, t.a.jLongCond(0x84))
			t.pyArenaMem(true, []byte{0x8B}, pcRAX, pcRDI, idx, 0)
			t.pyArenaMem(true, []byte{0x8B}, pcR8, pcRDI, idx, payloadOff)
			t.pyCounted(pcRAX, pcR8, &skip)
			t.pyArenaMem(true, []byte{0x8B}, pcR11, pcRSI, pcR8, pcPrefixDisp)
			t.pyRegImm(8, pcR11, pyRCImmortal)
			skip = append(skip, t.a.jLongCond(0x85))
			t.pyRegImm(7, pcR11, 2*pyRCOne)
			last := []int{t.a.jLongCond(0x82)} // jb: the last reference
			t.pyRegImm(5, pcR11, pyRCOne)
			t.pyArenaMem(true, []byte{0x89}, pcR11, pcRSI, pcR8, pcPrefixDisp)
			t.patchAll(skip)
			return last
		}
		// Up to pyReturnUnroll registers are let go of in straight code, each last reference with
		// RCX at its register; past it, in a loop. In the cold part, the loop goes on past one that
		// died in the kernel.
		unrolled := numRegs <= pyReturnUnroll
		type stub struct {
			at int
			r  uint16
		}
		var stubs []stub
		if unrolled {
			for r := range numRegs {
				if r != a {
					stubs = append(stubs, stub{t.pyReleaseSlot(r), r})
				}
			}
		}
		var last []int
		next := 0
		loop := func() {
			at := t.a.label()
			last = append(last, release(pcRCX)...)
			next = t.a.label()
			t.a.emit(0x83, 0xC1, 16) // add ecx, 16
			t.a.emit(0x81, 0xF9)     // cmp ecx, the registers' bytes
			t.a.u32(slot(numRegs))
			t.a.emit(0x0F, 0x82) // jb loop
			t.a.u32(uint32(int32(at - (t.a.label() + 4))))
		}
		if !unrolled {
			t.a.emit(0x31, 0xC9) // xor ecx, ecx
			loop()
		}
		released := t.a.label()
		t.outOfLine(nil, func() {
			for _, s := range stubs {
				t.a.patchRel32At(s.at, t.a.label())
				t.a.emit(0xB9) // mov ecx, the register's place
				t.a.u32(slot(s.r))
				last = append(last, t.pyJmp())
			}
			if unrolled {
				loop()
				t.a.patchRel32At(t.pyJmp(), released)
			}

			// The last reference of kind RAX, payload R8, in the register at RCX.
			t.patchAll(last)
			var drops []int
			for _, kind := range pyDropKinds {
				t.a.emit(0x48, 0x3D) // cmp rax, kind
				t.a.u32(uint32(kind))
				drops = append(drops, t.a.jLongCond(0x84))
			}
			clear := []int{t.pyJmp()}
			t.patchAll(drops)
			t.pcMem(true, []byte{0x8B}, pcR10, pcRSI, mem.HdrStackSP) // mov r10, sp
			t.a.emit(0x49, 0x83, 0xC2, byte(mem.FrameHeaderSize+32))  // add r10, past the out slot and the entry
			t.a.emit(0x4D, 0x8D, 0x5A, 48)                            // lea r11, [r10+48]: the region's end
			t.pcMem(true, []byte{0x3B}, pcR11, pcRSI, mem.HdrStackLimit)
			clear = append(clear, t.a.jLongCond(0x87))
			t.pcMem(true, []byte{0x89}, pcRCX, pcRSI, mem.HdrScratch2) // the register's place, kept
			t.a.emit(0x0F, 0x57, 0xC0)                                 // xorps xmm0, xmm0
			for _, at := range []uint32{0, 16} {
				t.a.emit(0xF3)
				t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcR10, at) // the receiver and the callee unbound
			}
			t.pyArenaMem(true, []byte{0x89}, pcRAX, pcRSI, pcR10, 32)
			t.pyArenaMem(true, []byte{0x89}, pcR8, pcRSI, pcR10, 40)
			t.pyArenaMem(true, []byte{0x8D}, pcR8, pcRSI, pcR10, 0) // lea r8, [rsi+r10]
			t.a.emit(0x49, 0x29, 0xF8)                              // sub r8, rdi: the region's offset from the window
			t.a.emit(0x48, 0xB9)                                    // mov rcx, one argument
			t.a.u64(1 << 32)
			t.pcMem(true, []byte{0x8B}, pcRAX, pcRSI, mem.HdrJitCore)
			t.pcMem(true, []byte{0x8B}, pcRAX, pcRAX, uint32(jitcore.GenPyDrop)*8) // mov rax, the kernel
			t.a.emit(0x4C, 0x8D, 0x1D)                                             // lea r11, [rip+died]
			died := t.a.label()
			t.a.u32(0)
			t.a.emit(0xFF, 0xE0) // jmp rax
			// A decline comes back HandoffLen bytes before died.
			left := t.pyJmp()
			t.a.emit(0x0F, 0x1F, 0x44, 0x00, 0x00, 0x90) // six bytes of no-op
			t.a.patchRel32At(died, t.a.label())
			t.pcMem(true, []byte{0x8B}, pcRCX, pcRSI, mem.HdrScratch2)
			t.a.patchRel32At(t.pyJmp(), next)
			t.a.patchRel32At(left, t.a.label())
			t.pcMem(true, []byte{0x8B}, pcRCX, pcRSI, mem.HdrScratch2)

			// The registers below the one at RCX, but slot a, were let go of: they are emptied for Go's
			// return, which lets go of the rest.
			t.patchAll(clear)
			t.a.emit(0x0F, 0x57, 0xC0) // xorps xmm0, xmm0
			t.a.emit(0x45, 0x31, 0xE4) // xor r12d, r12d
			cloop := t.a.label()
			t.a.emit(0x49, 0x39, 0xCC) // cmp r12, rcx
			plain := t.a.jLongCond(0x83)
			t.a.emit(0x41, 0x81, 0xFC) // cmp r12d, slot a
			t.a.u32(slot(a))
			keep := t.a.jLongCond(0x84)
			t.a.emit(0xF3)
			t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRDI, pcR12, 0) // movdqu [rdi+r12], xmm0
			t.a.patchRel32At(keep, t.a.label())
			t.a.emit(0x49, 0x83, 0xC4, 16) // add r12, 16
			t.a.emit(0xE9)                 // jmp cloop
			t.a.u32(uint32(int32(cloop - (t.a.label() + 4))))
			t.patchAll([]int{plain})
			t.handoff()
		})
	}
	switch {
	case gen:
		// The generator is done: the out slot unbound says so to the resume's continuation, slot a's
		// None needing no release.
		t.storeImm(0, 0)
		t.storeImm(payloadOff, 0)
		t.pcMem(false, []byte{0x8B}, pcR10, pcRDI, slot(numRegs)+mem.PyRecGenOff)
		t.pyArenaMem(false, []byte{0x8B}, pcR10, pcRSI, pcR10, mem.CellHeaderSize+value.ObjInternalOff)
		t.pyArenaMem(false, []byte{0xC7}, 0, pcRSI, pcR10, mem.CellHeaderSize+value.GenStateOff) // mov dword [cell state], GenCompleted
		t.a.u32(value.GenCompleted)
	case a != 0:
		// Two words, as the slot was written: a 16-byte load of them would wait for both stores.
		t.pyLoadReg(pcRAX, slot(a))
		t.pyLoadReg(pcR8, slot(a)+payloadOff)
		t.pyStoreReg(pcRAX, 0) // the out slot
		t.pyStoreReg(pcR8, payloadOff)
	}
	t.pyPop(numRegs)
	if len(plain) > 0 {
		t.patchAll(plain)
		t.handoff()
	}
	t.patchAll([]int{goFrame})
	t.returned()
	if len(t.later) > 0 {
		t.coldTail()
	}
}

// pyPop pops the frame of numRegs registers a call template or a generator's resume pushed and goes
// back to its caller's continuation, which its record names.
func (t *tmpl) pyPop(numRegs uint16) {
	rec := slot(numRegs)
	t.a.emit(0x49, 0x89, 0xFB)                                // mov r11, rdi
	t.a.emit(0x49, 0x29, 0xF3)                                // sub r11, rsi
	t.a.emit(0x49, 0x83, 0xEB, mem.FrameHeaderSize)           // sub r11, 8: the frame
	t.pcMem(true, []byte{0x89}, pcR11, pcRSI, mem.HdrStackSP) // popped
	t.pyLoadReg(pcRAX, rec+mem.PyRecCallerOff)
	t.pyLoadReg(pcR10, rec+mem.PyRecResumeOff)
	t.pcMem(false, []byte{0x8B}, pcRDX, pcRDI, rec+mem.PyRecConstsOff)
	t.pcMem(true, []byte{0x89}, pcRAX, pcRSI, mem.HdrCurrent)
	t.pcMem(false, []byte{0x83}, 5, pcRSI, mem.HdrPyDepth) // sub dword [depth], 1
	t.a.emit(1)
	t.a.emit(0x89, 0xC0)                                                       // mov eax, eax: the caller's frame
	t.pyArenaMem(true, []byte{0x8D}, pcRDI, pcRSI, pcRAX, mem.FrameHeaderSize) // lea rdi, its window
	t.a.emit(0x48, 0x01, 0xF2)                                                 // add rdx, rsi
	t.a.emit(0x41, 0xFF, 0xE2)                                                 // jmp r10
}

// PyGoEntryDone and PyGoEntryDeclined are the exits of a Go entry's code (PyGoEntry): the callee
// returned, its result one reference in the out slot; the call declined, nothing changed.
const (
	PyGoEntryDone     = 0x40000000
	PyGoEntryDeclined = 0x40000001
)

// PyGoEntryMax is the most positional arguments a Go entry passes.
const PyGoEntryMax = 6

// PyGoEntry is Go's way into a Python function's code, with n positional arguments: the window in
// RDI is the stack's top past its frame header, where Go wrote the function in slot 1 and the
// arguments from slot 2. The code pushes the frame as mem.PushFrameNoZero does, names it Go's in
// HdrCurrent, empties slot 0 and counts each argument one reference more, a dead one (which only
// Go's incRef revives) declining first. A call template's way in (pyEnter) then pushes the callee's
// frame, the arguments moved into it, and enters it; its return comes back here and the code exits
// PyGoEntryDone. A check that fails exits PyGoEntryDeclined, with the frame pushed when HdrStackSP
// is past it.
func (b *TemplateBuf) PyGoEntry(n uint16) []byte {
	t := b.reset()
	var slow []int
	for i := range n {
		t.pyLoadReg(pcRAX, slot(2+i))
		t.pyLoadReg(pcR8, slot(2+i)+payloadOff)
		t.pyIncRefCheck(pcRAX, pcR8, pcR11, &slow)
	}
	t.a.emit(0x49, 0x89, 0xFB)                      // mov r11, rdi
	t.a.emit(0x49, 0x29, 0xF3)                      // sub r11, rsi
	t.a.emit(0x49, 0x83, 0xEB, mem.FrameHeaderSize) // sub r11, 8: the frame
	t.a.emit(0x44, 0x89, 0x5F, 0xF8)                // mov [rdi-8], r11d: prevSP
	t.a.emit(0xC7, 0x47, 0xFC)                      // mov dword [rdi-4], 2+n: numSlots
	t.a.u32(uint32(2 + n))
	t.a.emit(0x4D, 0x8D, 0xA3) // lea r12, [r11+the frame's size]
	t.a.u32(mem.FrameHeaderSize + uint32(2+n)*slotSize)
	t.pcMem(true, []byte{0x89}, pcR12, pcRSI, mem.HdrStackSP)
	t.a.emit(0x49, 0xBC) // mov r12, Go's caller sentinel
	t.a.u64(0xFFFFFFFF << 32)
	t.a.emit(0x4D, 0x09, 0xDC) // or r12, r11
	t.pcMem(true, []byte{0x89}, pcR12, pcRSI, mem.HdrCurrent)
	t.a.emit(0x0F, 0x57, 0xC0)       // xorps xmm0, xmm0
	t.a.emit(0xF3, 0x0F, 0x7F, 0x07) // movdqu [rdi], xmm0
	for i := range n {
		t.pyLoadReg(pcRAX, slot(2+i))
		t.pyLoadReg(pcR8, slot(2+i)+payloadOff)
		t.pyIncRefLive(pcRAX, pcR8, pcR11)
	}
	t.pcMem(false, []byte{0x8B}, pcR10, pcRDI, slot(1)+payloadOff) // mov r10d, the function object
	t.pyGoEntry = true
	cont := t.pyEnter(false, false, 0, 1, n, 0, false, &slow)
	t.pyGoEntry = false
	if len(t.t.Exits) != 0 {
		panic("amd64: a Go entry's way in exits")
	}
	t.patchAll(slow)
	t.a.emit(0xB8) // mov eax, PyGoEntryDeclined
	t.a.u32(PyGoEntryDeclined)
	t.a.emit(0xC3) // ret
	t.a.patchRel32At(cont, t.a.label())
	t.a.emit(0xB8) // mov eax, PyGoEntryDone
	t.a.u32(PyGoEntryDone)
	t.a.emit(0xC3) // ret
	return t.a.buf
}

// PyGoGenEntry is Go's way into a generator's step in machine code: the window in RDI is the stack's
// top past its frame header, where Go wrote the generator in slot 1. The code pushes the frame as
// PyGoEntry does and resumes the generator (jitcore's HandPyGenResume), its yield or return coming
// back here to exit PyGoEntryDone, the step's value in the out slot (unbound: the generator returned
// None). A resume the kernel declines exits PyGoEntryDeclined with the frame pushed.
func (b *TemplateBuf) PyGoGenEntry() []byte {
	t := b.reset()
	t.a.emit(0x49, 0x89, 0xFB)                      // mov r11, rdi
	t.a.emit(0x49, 0x29, 0xF3)                      // sub r11, rsi
	t.a.emit(0x49, 0x83, 0xEB, mem.FrameHeaderSize) // sub r11, 8: the frame
	t.a.emit(0x44, 0x89, 0x5F, 0xF8)                // mov [rdi-8], r11d: prevSP
	t.a.emit(0xC7, 0x47, 0xFC)                      // mov dword [rdi-4], 2: numSlots
	t.a.u32(2)
	t.a.emit(0x4D, 0x8D, 0xA3) // lea r12, [r11+the frame's size]
	t.a.u32(mem.FrameHeaderSize + 2*slotSize)
	t.pcMem(true, []byte{0x89}, pcR12, pcRSI, mem.HdrStackSP)
	t.a.emit(0x49, 0xBC) // mov r12, Go's caller sentinel
	t.a.u64(0xFFFFFFFF << 32)
	t.a.emit(0x4D, 0x09, 0xDC) // or r12, r11
	t.pcMem(true, []byte{0x89}, pcR12, pcRSI, mem.HdrCurrent)
	t.a.emit(0x0F, 0x57, 0xC0)       // xorps xmm0, xmm0
	t.a.emit(0xF3, 0x0F, 0x7F, 0x07) // movdqu [rdi], xmm0
	t.pyLoadReg(pcR13, slot(1)+payloadOff)
	t.a.emit(0x45, 0x31, 0xD2) // xor r10d, r10d: no instruction of Go's
	t.pcMem(true, []byte{0x8B}, pcRAX, pcRSI, mem.HdrJitCore)
	t.pcMem(true, []byte{0x8B}, pcRAX, pcRAX, uint32(jitcore.HandPyGenResume)*8) // mov rax, the kernel
	t.a.emit(0x4C, 0x8D, 0x1D)                                                   // lea r11, [rip+continuation]
	cont := t.a.label()
	t.a.u32(0)
	t.a.emit(0xFF, 0xE0) // jmp rax
	t.a.emit(0x48, 0xB8) // mov rax, PyGoEntryDeclined: a handoff's size, where a decline comes back
	t.a.u64(PyGoEntryDeclined)
	t.a.emit(0xC3) // ret
	t.a.patchRel32At(cont, t.a.label())
	t.a.emit(0xB8) // mov eax, PyGoEntryDone
	t.a.u32(PyGoEntryDone)
	t.a.emit(0xC3) // ret
	return t.a.buf
}

// NewPyGoEntry is the code of the Go entries (PyGoEntry), the one of n arguments at offs[n], and the
// generator's step (PyGoGenEntry) at offs[PyGoEntryMax+1].
func NewPyGoEntry() (c *CompiledFn, offs []int, err error) {
	var b TemplateBuf
	var code []byte
	offs = make([]int, PyGoEntryMax+2)
	for n := range PyGoEntryMax + 1 {
		offs[n] = len(code)
		code = append(code, b.PyGoEntry(uint16(n))...)
	}
	offs[PyGoEntryMax+1] = len(code)
	code = append(code, b.PyGoGenEntry()...)
	c, err = NewBaselineFn(code, nil, nil, 0, 0)
	return c, offs, err
}

// pyEntryUnroll is the most registers a Python function's call entry unbinds in straight code.
const pyEntryUnroll = 32

// PyCallEntry is a Python function's call entry (mem.FnTabAddrOff), placed before its first
// instruction: a call template enters it with the callee's window in RDI holding the parameters (the
// arguments and linked defaults) and the closure's register (closure, -1 for none). It unbinds the
// registers from params to numRegs but the closure's, as a pushed frame's are, and falls into the
// first instruction. It uses RAX, RCX, XMM0 and XMM1.
func (b *TemplateBuf) PyCallEntry(params, numRegs uint16, closure int) []byte {
	t := b.reset()
	if params >= numRegs {
		return t.a.buf
	}
	t.a.emit(0x0F, 0x57, 0xC0) // xorps xmm0, xmm0
	if numRegs-params <= pyEntryUnroll {
		for r := params; r < numRegs; r++ {
			if int(r) != closure {
				t.a.emit(0xF3, 0x0F, 0x7F, 0x87) // movdqu [rdi+r], xmm0
				t.a.u32(slot(r))
			}
		}
		return t.a.buf
	}
	kept := closure >= int(params) && closure < int(numRegs)
	if kept {
		t.a.emit(0xF3, 0x0F, 0x6F, 0x8F) // movdqu xmm1, [rdi+closure]
		t.a.u32(slot(uint16(closure)))
	}
	t.a.emit(0x48, 0x8D, 0x87) // lea rax, [rdi+params]
	t.a.u32(slot(params))
	t.a.emit(0x48, 0x8D, 0x8F) // lea rcx, [rdi+numRegs]
	t.a.u32(slot(numRegs))
	zero := t.a.label()
	t.a.emit(0xF3, 0x0F, 0x7F, 0x00)                 // movdqu [rax], xmm0
	t.a.emit(0x48, 0x83, 0xC0, 16)                   // add rax, 16
	t.a.emit(0x48, 0x39, 0xC8)                       // cmp rax, rcx
	t.a.emit(0x72, byte(int8(zero-(t.a.label()+2)))) // jb zero
	if kept {
		t.a.emit(0xF3, 0x0F, 0x7F, 0x8F) // movdqu [rdi+closure], xmm1
		t.a.u32(slot(uint16(closure)))
	}
	return t.a.buf
}

// pyReturnUnroll is the most registers a return lets go of in straight code.
const pyReturnUnroll = 3

// pyReleaseSlot counts the value in register r one reference fewer, unless it is the last, whose jump
// it returns with the value's kind in RAX and payload in R8. It uses R11.
func (t *tmpl) pyReleaseSlot(r uint16) int {
	var skip []int
	t.pyLoadReg(pcRAX, slot(r))
	t.pyArenaMem(false, []byte{0xF6}, 0, pcRSI, pcRAX, mem.HdrPyCounted) // test byte [rsi+rax+table], KindCounted
	t.a.emit(model.KindCounted)
	t.a.emit(0x74, 0) // jz past
	skip = append(skip, t.a.label())
	t.pyLoadReg(pcR8, slot(r)+payloadOff)
	t.a.emit(0x4D, 0x85, 0xC0) // test r8, r8
	t.a.emit(0x74, 0)          // jz past
	skip = append(skip, t.a.label())
	t.pyArenaMem(true, []byte{0x8B}, pcR11, pcRSI, pcR8, pcPrefixDisp)
	t.pyRegImm(8, pcR11, pyRCImmortal)
	t.a.emit(0x75, 0) // jnz past
	skip = append(skip, t.a.label())
	t.pyRegImm(7, pcR11, 2*pyRCOne)
	last := t.a.jLongCond(0x82) // jb: the last reference
	t.pyRegImm(5, pcR11, pyRCOne)
	t.pyArenaMem(true, []byte{0x89}, pcR11, pcRSI, pcR8, pcPrefixDisp)
	for _, at := range skip {
		t.a.buf[at-1] = byte(t.a.label() - at)
	}
	return last
}

// pyCallDone finishes a call whose callee's result, one reference, is in the out slot: the callee in
// slot b let go of (withB; a construct's slot b is already empty), the result moved into slot a,
// whose old value is let go of, and the call's deaths, each release checked to leave its object
// alive (any that would not exits, the call's CALL-DONE).
func (t *tmpl) pyCallDone(a, b, c uint16, temp, withB bool) {
	t.pyLoose = t.pyLoose[:0]
	for _, r := range t.deaths {
		if (r < b || r > b+c) && r != a {
			t.pyLoose = append(t.pyLoose, r)
		}
	}
	aDies := slices.Contains(t.deaths, a)
	var done []int
	var rel []uint16
	if withB {
		rel = append(rel, b)
	}
	if !temp {
		rel = append(rel, a)
	}
	rel = append(rel, t.pyLoose...)
	// The other deaths are let go of after the callee and slot a's old value, so they are checked
	// first, through those releases too.
	for i := len(rel) - len(t.pyLoose); i < len(rel); i++ {
		t.pyLoadReg(pcRAX, slot(rel[i]))
		t.pyLoadReg(pcR8, slot(rel[i])+payloadOff)
		others := append(append([]uint16(nil), rel[:i]...), rel[i+1:]...)
		t.pyAliveAmong(pcRAX, pcR8, pcR11, others, &done)
	}
	if aDies {
		t.pcMem(true, []byte{0x8B}, pcRCX, pcRSI, mem.HdrStackSP)
		t.pyArenaMem(true, []byte{0x8B}, pcRAX, pcRSI, pcRCX, mem.FrameHeaderSize)
		t.pyArenaMem(true, []byte{0x8B}, pcR8, pcRSI, pcRCX, mem.FrameHeaderSize+payloadOff)
		t.pyAlive(pcRAX, pcR8, pcR11, 2, &done)
		// A counted result that is a register's object too would need the count of both.
		near := t.pyLoose
		if withB {
			near = append([]uint16{b}, near...)
		}
		for _, r := range near {
			t.pcMem(true, []byte{0x3B}, pcR8, pcRDI, slot(r)+payloadOff) // cmp r8, the register's payload
			done = append(done, t.a.jLongCond(0x84))
		}
		t.pyLoose = append(t.pyLoose, a)
	}
	// The callee and slot a's old value are each counted one fewer as they are checked to stay
	// alive; slot a's failing gives the callee its reference back before it joins done.
	var undo []int
	if withB {
		t.pyLoadReg(pcRAX, slot(b))
		t.pyLoadReg(pcR8, slot(b)+payloadOff)
		t.pyAliveDecRef(pcRAX, pcR8, pcR11, 2, &done)
	}
	if !temp {
		t.pyLoadReg(pcRAX, slot(a))
		t.pyLoadReg(pcR8, slot(a)+payloadOff)
		if withB {
			t.pyAliveDecRef(pcRAX, pcR8, pcR11, 2, &undo)
		} else {
			t.pyAliveDecRef(pcRAX, pcR8, pcR11, 2, &done)
		}
	}
	if withB {
		t.storeImm(slot(b), 0)
		t.storeImm(slot(b)+payloadOff, 0)
	}
	for _, r := range t.pyHeld {
		t.pyLoadReg(pcRAX, slot(r))
		t.pyLoadReg(pcR8, slot(r)+payloadOff)
		t.pyDecRef(pcRAX, pcR8, pcR11)
		t.storeImm(slot(r), 0)
		t.storeImm(slot(r)+payloadOff, 0)
	}
	t.outSlotTo(a)
	defer t.pyCallDeaths(a, b, c)()
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.outOfLine(nil, func() {
		if len(undo) != 0 {
			t.patchAll(undo)
			t.pyLoadReg(pcRAX, slot(b))
			t.pyLoadReg(pcR8, slot(b)+payloadOff)
			var never []int // the callee is alive: slot b still holds it
			t.pyIncRef(pcRAX, pcR8, pcR11, &never)
			t.patchAll(never)
		}
		t.patchAll(done)
		t.handoff()
	})
}

// pyCallDeaths leaves in t.deaths, until the func it returns puts them back, the deaths a call's
// continuation still unbinds: slots b to b+c are empty by then, the callee unbound and the arguments
// moved into its frame (or let go of by the host call), but for a, which the result was moved into.
func (t *tmpl) pyCallDeaths(a, b, c uint16) func() {
	deaths := t.deaths
	t.pyRest = t.pyRest[:0]
	for _, r := range deaths {
		if r < b || r > b+c || r == a {
			t.pyRest = append(t.pyRest, r)
		}
	}
	t.deaths = t.pyRest
	return func() { t.deaths = deaths }
}
