//go:build arm64

package arm64

import (
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// PyCallTemplate is the template of instruction pc, OpPyCall or OpPyCallMethod x, y, z of a Python
// function whose first nlocals registers are its locals, deaths the temporaries the interpreter
// releases after it: a call of a plain Python function with code of its own pushes the callee's frame
// and enters its code, whose return comes back to the template's continuation (docs/75). False past
// 16 arguments, for slots past what it encodes, for a destination among the call's registers and for a
// local one among its deaths. A temporary destination may die: its result is let go of too.
func (b *TemplateBuf) PyCallTemplate(op bytecode.Op, x, y, z uint16, pc uint32, nlocals uint16, deaths []uint16) (Template, bool) {
	if op != bytecode.OpPyCall && op != bytecode.OpPyCallMethod || z > 16 || op == bytecode.OpPyCallMethod && z == 0 ||
		x >= y && x <= y+z || x < nlocals && slices.Contains(deaths, x) {
		return Template{}, false
	}
	t := b.reset()
	t.deaths = deaths
	t.pyCall(op == bytecode.OpPyCallMethod, x, y, z, pc, nlocals)
	t.deaths = nil
	if t.a.far {
		return Template{}, false
	}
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
	if t.a.far {
		return Template{}, false
	}
	t.finish()
	return t.t, true
}

// PyReturnTemplate is OpReturn a's template in a Python function of numRegs registers: a frame the
// call template pushed lets go of its registers, but for a, whose reference goes to the caller in the
// out slot, pops itself and jumps to the caller's continuation; a frame Go entered returns to Go
// (returned), which takes the result and lets go of the registers as the interpreter's return does.
func (b *TemplateBuf) PyReturnTemplate(a, numRegs uint16, gen bool) (Template, bool) {
	if a >= numRegs {
		return Template{}, false
	}
	t := b.reset()
	t.pyReturn(a, numRegs, gen)
	if t.a.far {
		return Template{}, false
	}
	t.finish()
	return t.t, true
}

// PyYieldTemplate is amd64's: OpPyYield a, b, c, instruction pc of a function of numRegs registers. A
// frame Go entered exits to Go's yield (returned); a plain generator's frame machine code resumed,
// where no handler is installed (park), parks (pyPark). Anything else hands off.
func (b *TemplateBuf) PyYieldTemplate(a, v, c uint16, pc uint32, numRegs uint16, park bool) (Template, bool) {
	if a >= numRegs || v >= numRegs {
		return Template{}, false
	}
	t := b.reset()
	t.ldrWAt(9, regArena, mem.HdrPyDepth)
	nested := len(t.a.buf)
	t.a.emit32(0x35000000 | 9) // cbnz w9: a frame machine code pushed
	t.returned()
	t.a.patchCbz(nested, len(t.a.buf))
	if park && c&bytecode.PyYieldWrapped == 0 {
		t.pyPark(a, v, pc, numRegs)
	}
	t.handoff()
	if t.a.far {
		return Template{}, false
	}
	t.t.Code = t.a.buf
	return t.t, true
}

// pyPark is PyYieldTemplate's park of a frame machine code resumed: slot b's value counted one more
// for the out slot, then pyParkFrame. Its checks join the handoff after it with nothing changed.
func (t *tmpl) pyPark(a, v uint16, pc uint32, numRegs uint16) {
	var s pySlow
	t.ldrWAt(9, regWindow, uint32(numRegs)*16+mem.PyRecGenOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x34000000 | 9) // cbz w9: no generator's frame
	t.ldrAbs(9, regWindow, t.slot(v))
	t.ldrAbs(11, regWindow, t.slot(v)+payloadOff)
	t.pyIncRef(9, 11, &s)
	t.pyParkFrame(a, pc+1, value.GenSuspended, numRegs, 9, 11, func() {
		// The next instruction's code offset, the low word of the exit code the linker patches in.
		t.t.Exits = append(t.t.Exits, len(t.a.buf))
		t.a.movImm64Full(15, 0)
	})
	t.pyLand(&s)
}

// pyParkFrame is amd64's: the frame of numRegs registers machine code resumed parked for the
// generator its record names, the code offset native leaves in W15, the value of kind X k and payload
// X p, one reference, into the out slot, and the frame popped back to the resume's continuation. It
// uses X10 and X13 to X15.
func (t *tmpl) pyParkFrame(a uint16, at, state uint32, numRegs uint16, k, p byte, native func()) {
	meta := uint32(numRegs) * 16
	t.ldrWAt(13, regWindow, meta+mem.PyRecGenOff)
	t.a.addX(13, regArena, 13)
	t.ldrWAt(13, 13, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.addX(13, regArena, 13) // the generator's cell
	t.ldrWAt(14, 13, mem.CellHeaderSize+value.GenFrameOff)
	t.a.addX(14, regArena, 14)
	t.a.emit32(0x91000000 | mem.CellHeaderSize<<10 | 14<<5 | 14) // add x14, x14, #CellHeaderSize: its parked registers
	for i := range numRegs {
		t.a.emit32(0x3DC00000 | t.slot(i)/16<<10 | uint32(regWindow)<<5) // ldr q0, [x0, i]
		t.a.emit32(0x3D800000 | t.slot(i)/16<<10 | 14<<5)                // str q0, [x14, i]
	}
	cell := func(off, x uint32) {
		r := byte(31) // wzr
		if x != 0 {
			r = 10
			t.a.movImm64(10, uint64(x))
		}
		t.strWAt(r, 13, mem.CellHeaderSize+off)
	}
	cell(value.GenPcOff, at)
	cell(value.GenYieldOff, uint32(a))
	cell(value.GenHandlerSPOff, 0)
	cell(value.GenHandlersOff, 0)
	native()
	t.strWAt(15, 13, mem.CellHeaderSize+value.GenNativeOff)
	cell(value.GenStateOff, state)
	t.a.emit32(0xA9000000 | uint32(p)<<10 | regWindow<<5 | uint32(k)) // stp k, p, [x0]: the out slot
	t.pyPop(regWindow, meta)
}

// pyCallExits is a call template's branches to its handoff (its TBZs and TBNZs apart) and its ADRs
// of the continuation. The interrupt and Go's preemption are the back-edge check's, which the linker
// puts before a call (pyBackEdge).
type pyCallExits struct {
	slow       pySlow
	tbs        []int
	continueAt []int
	// hostB is the B to the continuation a host function's call made in place goes on at.
	hostB  []int
	ctorAt []int
	// noInit is a construct's CBZ of a plan with no __init__.
	noInit int
}

// pyCall is PyCallTemplate's code. A method call (method) whose self slot y+1 is unbound passes the
// arguments after it: each way of binding has its own copy of the call, which checks everything a
// direct call needs before it changes anything (any miss hands the call off), pushes the frame as
// pushFrame lays it out, moves the arguments' references into it (the caller's slots emptied, as
// callFuncFrom does), unbinds the callee's other registers, gives a closure the running function,
// writes the call record (mem.PyRec*) and enters the callee's code. Its return comes back to the
// continuation (Template.Resume), which finishes the call as vm.go's OpPyCall does.
func (t *tmpl) pyCall(method bool, a, b, c uint16, pc uint32, nlocals uint16) {
	var x pyCallExits
	// A builtin's call and a class's construct are in the cold part.
	t.ldrAbs(9, regWindow, t.slot(b))
	t.a.cmpXImm(9, uint32(model.KBuiltin))
	toBuiltin := []int{t.a.bCond(condEQ)}
	t.a.cmpXImm(9, uint32(model.KType))
	toBuiltin = append(toBuiltin, t.a.bCond(condEQ))
	fnAt, tailAt, ctorAt, typed, entry, boundB, hostAt := len(t.a.buf), 0, 0, 0, 0, -1, -1
	t.outOfLine(pySlow{conds: toBuiltin}, func() {
		var s pySlow
		var fn, tail int
		fn, tail, typed, entry = t.pyBuiltinCall(method, b, c, hostAt, &s)
		t.a.patchBCond(fn, fnAt)
		t.a.patchBUncond(tail, tailAt)
		if boundB >= 0 {
			t.a.patchBUncond(boundB, entry)
		}
		t.pyHandoff(&s)
	})
	if !method {
		// A host function's call (x9 the callee's kind) is made in place, X17 the B to the
		// continuation, the call's handoff past it (jitcore's handGoCall, through mem.HdrGoCall),
		// with the callee's slot and argument count in HdrScratch0. Where it is not, the call exits
		// there with the host call mark, and the B's address and the constant pool's offset in
		// HdrScratch1 and HdrScratch2 are for the trampoline's hook (load.HostHook) to make it, the
		// arguments let go of and the result in the out slot, and go on at the continuation.
		t.a.cmpXImm(9, uint32(model.KMeth))
		notMeth := t.a.bCond(condNE)
		// A bound builtin's call runs the builtin's kernel on the method's self (pyBuiltinCall),
		// which sends a host function's back to hostAt.
		t.ldrWAt(10, regWindow, t.slot(b)+payloadOff)
		t.a.addX(10, regArena, 10)
		t.ldrAbs(17, 10, pyMethodField(0))
		t.a.cmpXImm(17, uint32(model.KBuiltin))
		host := t.a.bCond(condNE)
		t.ldrAbs(11, 10, pyMethodField(0)+payloadOff) // x11: the builtin's id
		t.ldrAbs(16, regArena, mem.HdrPyBuiltinKernels)
		t.a.movImm64(3, 1) // bound
		boundB = t.a.bUncond()
		t.a.patchBCond(host, len(t.a.buf))
		// A bound Python function's: self, then the arguments.
		t.a.cmpXImm(17, value.KindFunction)
		host = t.a.bCond(condNE)
		t.pyBound = true
		t.pyCallWith(a, b, b+1, c, pc, nlocals, &x, false)
		t.pyBound = false
		t.a.patchBCond(host, len(t.a.buf))
		hostAt = len(t.a.buf)
		t.a.movImm64(17, uint64(b)|uint64(c)<<16)
		t.a.emit32(0xF9000000 | uint32(mem.HdrScratch0)/8<<10 | regArena<<5 | 17) // str x17, [x1, HdrScratch0]
		t.a.emit32(0xCB000000 | regArena<<16 | regConsts<<5 | 17)                 // sub x17, x2, x1: the constant pool's offset
		t.a.emit32(0xF9000000 | uint32(mem.HdrScratch2)/8<<10 | regArena<<5 | 17) // str x17, [x1, HdrScratch2]
		adr := len(t.a.buf)
		t.a.emit32(0x10000000 | 17)                                               // adr x17, the B to the continuation
		t.a.emit32(0xF9000000 | uint32(mem.HdrScratch1)/8<<10 | regArena<<5 | 17) // str x17, [x1, HdrScratch1]
		t.ldrAbs(16, regArena, mem.HdrGoCall)
		t.a.emit32(0xD61F0000 | 16<<5) // br x16
		t.a.patchAdr(adr, len(t.a.buf))
		x.hostB = append(x.hostB, t.a.bUncond())
		t.handoff()
		t.t.HostCalls = append(t.t.HostCalls, t.t.Exits[len(t.t.Exits)-1])
		t.a.patchBCond(notMeth, len(t.a.buf))
		// A class with a construct plan (mem.PyCtor*) for its version tag: its __init__ called on an
		// instance made from the plan, the instance in slot b in the class's place; a plan with no
		// __init__ takes object's kernel entry.
		t.ldrAbs(9, regWindow, t.slot(b))
		t.a.cmpXImm(9, uint32(model.KClass))
		t.outOfLine(pySlow{conds: []int{t.a.bCond(condEQ)}}, func() {
			var y pyCallExits
			t.pyCallWith(a, b, b+1, c, pc, nlocals, &y, true)
			t.a.patchCbz(y.noInit, len(t.a.buf))
			t.ldrAbs(16, regArena, mem.HdrPyBuiltinKernels)
			t.a.movImm64(11, 0)
			t.a.movImm64(3, 0) // not bound
			t.a.patchBUncond(t.a.bUncond(), typed)
			for _, at := range y.tbs {
				t.a.patchTbz(at, len(t.a.buf))
			}
			t.pyHandoff(&y.slow)
			for _, at := range y.continueAt {
				t.a.patchAdr(at, t.t.Resume)
			}
			for _, at := range y.ctorAt {
				t.a.patchAdr(at, ctorAt)
			}
		})
	}
	if method {
		t.ldrAbs(9, regWindow, t.slot(b+1))
		noSelf := len(t.a.buf)
		t.a.emit32(0xB4000000 | 9) // cbz x9: no self
		t.pyCallWith(a, b, b+1, c, pc, nlocals, &x, false)
		t.a.patchCbz(noSelf, len(t.a.buf))
		t.pyCallWith(a, b, b+2, c-1, pc, nlocals, &x, false)
	} else {
		t.pyCallWith(a, b, b+1, c, pc, nlocals, &x, false)
	}
	t.pyCallResume(&x)
	t.pyCallReturned(a, b, c, nlocals, true)
	tailAt = len(t.a.buf)
	t.pyBuiltinTail(a, b, c)
	if method {
		return
	}
	// A construct's continuation: __init__ returned None, the call's result is the instance, moved
	// from slot b to the out slot, and the call finishes with no callee to let go of; anything else
	// leaves the TypeError to Go.
	ctorAt = len(t.a.buf)
	sb := t.slot(b)
	t.ldrAbs(9, regArena, mem.HdrStackSP)
	t.a.addX(9, regArena, 9)
	t.ldrAbs(10, 9, mem.FrameHeaderSize)
	t.a.cmpXImm(10, uint32(model.KNone))
	notNone := t.a.bCond(condNE)
	t.a.emit32(0x3DC00000 | sb/16<<10 | regWindow<<5)               // ldr q0, [x0, b]
	t.a.emit32(0x3C800000 | uint32(mem.FrameHeaderSize)<<12 | 9<<5) // stur q0, [x9, frameHeaderSize]: the out slot
	t.strX(31, sb)
	t.strX(31, sb+payloadOff)
	t.pyCallReturned(a, b, c, nlocals, false)
	t.a.patchBCond(notNone, len(t.a.buf))
	t.handoff()
}

// pyCallResume hands off a call's misses and puts its continuation (Template.Resume) here, where
// the ADRs of x point.
func (t *tmpl) pyCallResume(x *pyCallExits) {
	for _, at := range x.tbs {
		t.a.patchTbz(at, len(t.a.buf))
	}
	t.pyHandoff(&x.slow)
	t.t.Resume = len(t.a.buf)
	t.done = true
	for _, at := range x.continueAt {
		t.a.patchAdr(at, t.t.Resume)
	}
	for _, at := range x.hostB {
		t.a.patchBUncond(at, t.t.Resume)
	}
}

// pyCallKw is PyCallKwTemplate's code: pyCall's of a function, c arguments of which the last t.pyKw
// are the keyword values pyCallWith moves to their parameters, each way checking the cache entry
// (pyKwGuard).
func (t *tmpl) pyCallKw(method bool, a, b, c uint16, pc uint32, nlocals uint16) {
	var x pyCallExits
	pos := c - t.pyKw
	if method {
		t.ldrAbs(9, regWindow, t.slot(b+1))
		noSelf := len(t.a.buf)
		t.a.emit32(0xB4000000 | 9) // cbz x9: no self
		t.pyCallWith(a, b, b+1, pos, pc, nlocals, &x, false)
		t.a.patchCbz(noSelf, len(t.a.buf))
		t.pyCallWith(a, b, b+2, pos-1, pc, nlocals, &x, false)
	} else {
		t.pyCallWith(a, b, b+1, pos, pc, nlocals, &x, false)
	}
	t.pyCallResume(&x)
	t.pyCallReturned(a, b, c, nlocals, true)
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
// X0 is the stack's top past its frame header, where Go wrote the function in slot 1 and the
// arguments from slot 2. The code pushes the frame as mem.PushFrameNoZero does, names it Go's in
// HdrCurrent, empties slot 0 and counts each argument one reference more, a dead one (which only
// Go's incRef revives) declining first. A call template's way in (pyCallWith) then pushes the
// callee's frame, the arguments moved into it, and enters it; its return comes back here and the
// code exits PyGoEntryDone. A check that fails exits PyGoEntryDeclined, with the frame pushed when
// HdrStackSP is past it.
func (b *TemplateBuf) PyGoEntry(n uint16) []byte {
	t := b.reset()
	var x pyCallExits
	for i := range n {
		t.ldrAbs(9, regWindow, t.slot(2+i))
		t.ldrAbs(11, regWindow, t.slot(2+i)+payloadOff)
		t.pyIncRefCheck(9, 11, &x.slow)
	}
	t.a.emit32(0xCB000000 | regArena<<16 | regWindow<<5 | 17)                            // sub x17, x0, x1
	t.a.emit32(0xD1000000 | mem.FrameHeaderSize<<10 | 17<<5 | 17)                        // sub x17, x17, #8: the frame
	t.a.emit32(0xB8000000 | 0x1F8<<12 | regWindow<<5 | 17)                               // stur w17, [x0, #-8]: prevSP
	t.a.movz(16, 2+n, 0)                                                                 // movz w16, #2+n
	t.a.emit32(0xB8000000 | 0x1FC<<12 | regWindow<<5 | 16)                               // stur w16, [x0, #-4]: numSlots
	t.a.emit32(0x91000000 | (mem.FrameHeaderSize+uint32(2+n)*slotSize)<<10 | 17<<5 | 16) // add x16, x17, #the frame's size
	t.a.strX(16, regArena, mem.HdrStackSP)
	t.a.movImm64(16, 0xFFFFFFFF<<32)             // Go's caller sentinel
	t.a.emit32(0xAA000000 | 17<<16 | 16<<5 | 16) // orr x16, x16, x17
	t.a.strX(16, regArena, mem.HdrCurrent)
	t.a.emit32(0xA9000000 | 31<<10 | regWindow<<5 | 31) // stp xzr, xzr, [x0]
	for i := range n {
		t.ldrAbs(9, regWindow, t.slot(2+i))
		t.ldrAbs(11, regWindow, t.slot(2+i)+payloadOff)
		t.pyIncRefLive(9, 11)
	}
	t.pyGoEntry = true
	t.pyCallWith(0, 1, 2, n, 0, 1, &x, false)
	t.pyGoEntry = false
	if len(t.t.Exits) != 0 {
		panic("arm64: a Go entry's way in exits")
	}
	for _, at := range x.tbs {
		t.a.patchTbz(at, len(t.a.buf))
	}
	t.pyLand(&x.slow)
	t.a.movImm64(0, PyGoEntryDeclined)
	t.a.emit32(0xD65F03C0) // ret
	for _, at := range x.continueAt {
		t.a.patchAdr(at, len(t.a.buf))
	}
	t.a.movImm64(0, PyGoEntryDone)
	t.a.emit32(0xD65F03C0) // ret
	return t.a.buf
}

// PyGoGenEntry is amd64's: Go's way into a generator's step in machine code, the generator in slot 1
// of the window in X0. It exits PyGoEntryDone once the step yielded or returned, its value in the out
// slot (unbound: None returned), or PyGoEntryDeclined with the frame pushed.
func (b *TemplateBuf) PyGoGenEntry() []byte {
	t := b.reset()
	t.a.emit32(0xCB000000 | regArena<<16 | regWindow<<5 | 17)                  // sub x17, x0, x1
	t.a.emit32(0xD1000000 | mem.FrameHeaderSize<<10 | 17<<5 | 17)              // sub x17, x17, #8: the frame
	t.a.emit32(0xB8000000 | 0x1F8<<12 | regWindow<<5 | 17)                     // stur w17, [x0, #-8]: prevSP
	t.a.movz(16, 2, 0)                                                         // movz w16, #2
	t.a.emit32(0xB8000000 | 0x1FC<<12 | regWindow<<5 | 16)                     // stur w16, [x0, #-4]: numSlots
	t.a.emit32(0x91000000 | (mem.FrameHeaderSize+2*slotSize)<<10 | 17<<5 | 16) // add x16, x17, #the frame's size
	t.a.strX(16, regArena, mem.HdrStackSP)
	t.a.movImm64(16, 0xFFFFFFFF<<32)             // Go's caller sentinel
	t.a.emit32(0xAA000000 | 17<<16 | 16<<5 | 16) // orr x16, x16, x17
	t.a.strX(16, regArena, mem.HdrCurrent)
	t.a.emit32(0xA9000000 | 31<<10 | regWindow<<5 | 31) // stp xzr, xzr, [x0]
	t.ldrAbs(4, regWindow, t.slot(1)+payloadOff)
	t.a.movImm64(6, 0) // no instruction of Go's
	t.ldrAbs(16, regArena, mem.HdrJitCore)
	t.ldrAbs(16, 16, uint32(8*jitcore.HandIndex(jitcore.HandPyGenResume)))
	t.a.emit32(0x10000000 | 2<<5 | 17) // adr x17, the B two instructions on
	t.a.emit32(0xD61F0000 | 16<<5)     // br x16
	cont := t.a.bUncond()
	t.a.movImm64(0, PyGoEntryDeclined) // a decline comes back 4 bytes past the return address
	t.a.emit32(0xD65F03C0)             // ret
	t.a.patchBUncond(cont, len(t.a.buf))
	t.a.movImm64(0, PyGoEntryDone)
	t.a.emit32(0xD65F03C0) // ret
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
// instruction: a call template enters it with the callee's window in X0 holding the parameters (the
// arguments and linked defaults) and the closure's register (closure, -1 for none). It unbinds the
// registers from params to numRegs but the closure's, as a pushed frame's are, and falls into the
// first instruction. It uses X9 to X13.
func (b *TemplateBuf) PyCallEntry(params, numRegs uint16, closure int) []byte {
	t := b.reset()
	if params >= numRegs {
		return t.a.buf
	}
	t.a.movImm64(9, uint64(params)*16)
	t.a.addX(9, regWindow, 9)
	if numRegs-params <= pyEntryUnroll {
		for r := params; r < numRegs; r++ {
			if int(r) == closure {
				t.a.emit32(0x91000000 | 16<<10 | 9<<5 | 9) // add x9, x9, #16
			} else {
				t.a.emit32(0xA8800000 | 2<<15 | 31<<10 | 9<<5 | 31) // stp xzr, xzr, [x9], #16
			}
		}
		return t.a.buf
	}
	kept := closure >= int(params) && closure < int(numRegs)
	if kept {
		t.a.movImm64(11, uint64(closure)*16)
		t.a.addX(11, regWindow, 11)
		t.a.emit32(0xA9400000 | 13<<10 | 11<<5 | 12) // ldp x12, x13, [x11]
	}
	t.a.movImm64(10, uint64(numRegs)*16)
	t.a.addX(10, regWindow, 10)
	zero := len(t.a.buf)
	t.a.emit32(0xA8800000 | 2<<15 | 31<<10 | 9<<5 | 31) // stp xzr, xzr, [x9], #16
	t.a.emit32(0xEB00001F | 10<<16 | 9<<5)              // cmp x9, x10
	t.a.patchBCond(t.a.bCond(condLO), zero)
	if kept {
		t.a.emit32(0xA9000000 | 13<<10 | 11<<5 | 12) // stp x12, x13, [x11]
	}
	return t.a.buf
}

// pyReturnUnroll is the most registers a return lets go of in straight code.
const pyReturnUnroll = 3

// pyReleaseSlot counts the value in register r one reference fewer, unless it is the last, whose
// B.LO it returns with the value's kind in X9 and payload in X11. It uses X10 and X12.
func (t *tmpl) pyReleaseSlot(r uint16) int {
	var skip pySlow
	t.a.emit32(0xA9400000 | t.slot(r)/8<<15 | 11<<10 | regWindow<<5 | 9) // ldp x9, x11, [x0, #the register]
	t.pyKindBits(9, 10)
	skip.tbs = append(skip.tbs, len(t.a.buf))
	t.a.emit32(0x36000000 | 10) // tbz w10, #0 (KindCounted)
	skip.cbs = append(skip.cbs, len(t.a.buf))
	t.a.emit32(0xB4000000 | 11) // cbz x11
	t.pyCountWord(11)
	skip.tbs = append(skip.tbs, len(t.a.buf))
	t.a.emit32(0x37000000 | 8<<19 | 12)                        // tbnz w12, #8 (pyRCImmortal)
	t.a.emit32(0xF140001F | uint32(2*pyRCOne)>>12<<10 | 12<<5) // cmp x12, #2*pyRCOne
	last := t.a.bCond(condLO)
	t.a.emit32(0xD1400000 | pyRCOne>>12<<10 | 12<<5 | 12) // sub x12, x12, #pyRCOne
	t.a.emit32(0xF8206800 | 10<<16 | regArena<<5 | 12)    // str x12, [x1, x10]
	t.pyLand(&skip)
	return last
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

// pyKwGuard checks, for a keyword call whose positionals start ver slots past the callee, that the
// callee's code (X3) is the cache entry's at pySite, its kind PyICCallKw and its version ver.
func (t *tmpl) pyKwGuard(ver uint32, s *pySlow) {
	t.a.movImm64(9, uint64(t.pySite))
	t.a.addX(9, regArena, 9)
	t.ldrWAt(10, 9, value.PyICOwnerOff)
	t.a.emit32(0x6B00001F | 3<<16 | 10<<5) // cmp w10, w3
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.emit32(0x39400000 | uint32(value.PyICKindOff)<<10 | 9<<5 | 10) // ldrb w10, [x9, kind]
	t.a.cmpXImm(10, value.PyICCallKw)
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.ldrWAt(10, 9, value.PyICVersionOff)
	t.a.cmpXImm(10, ver)
	s.conds = append(s.conds, t.a.bCond(condNE))
}

// pyCallWith is one way of a call: the callee in slot b, the n arguments from slot first. A construct
// (ctor) calls the __init__ of the class in slot b from its plan, with self the instance
// pyNewInstance makes and the arguments after it, and needs a callee with no free variables.
//
// Registers: X3 the callee's flat index, X4 its function table entry, X5 the entry's flags, X6 the
// stack pointer (the callee's frame), X7 the stack pointer past it, X8 the callee's window, X13 its
// code, X15 its function cell.
func (t *tmpl) pyCallWith(a, b, first, n uint16, pc uint32, nlocals uint16, x *pyCallExits, ctor bool) {
	s := &x.slow
	sb := t.slot(b)
	special := len(t.pySpecial) != 0
	moved := n
	bound := t.pyBound
	kw := t.pyKw
	if bound {
		moved++
	}
	if ctor {
		moved++
		t.ldrWAt(14, regWindow, sb+payloadOff)
		t.a.addX(14, regArena, 14)
		t.ldrWAt(16, 14, mem.CellHeaderSize+value.PyClsPlanOff+payloadOff)
		s.cbs = append(s.cbs, len(t.a.buf))
		t.a.emit32(0x34000000 | 16) // cbz w16: no plan
		t.a.addX(16, regArena, 16)
		t.ldrWAt(17, 16, mem.PyCtorVersionOff)
		t.ldrWAt(9, 14, mem.CellHeaderSize+value.PyClsVersionOff+payloadOff)
		t.a.emit32(0x6B00001F | 9<<16 | 17<<5) // cmp w17, w9: the class's version tag
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.ldrWAt(14, 16, mem.PyCtorInitOff)
		x.noInit = len(t.a.buf)
		t.a.emit32(0x34000000 | 14) // cbz w14: no __init__
	} else if bound {
		t.ldrWAt(14, 10, pyMethodField(0)+payloadOff)
	} else if special {
		// pySpecialCall left the method in w14.
	} else {
		t.ldrAbs(9, regWindow, sb)
		t.a.cmpXImm(9, value.KindFunction)
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.ldrWAt(14, regWindow, sb+payloadOff)
	}
	t.a.addX(14, regArena, 14)
	t.ldrWAt(14, 14, mem.CellHeaderSize+value.ObjInternalOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x34000000 | 14) // cbz w14: no function cell
	t.a.addX(15, regArena, 14)
	t.ldrWAt(3, 15, mem.CellHeaderSize+value.FuncTargetOff)
	if t.pySite != 0 && !special {
		t.pyKwGuard(uint32(first-b), s)
	}
	t.ldrAbs(16, regArena, mem.HdrFnTable)
	t.a.emit32(0xD340FC00 | 32<<16 | 16<<5 | 17) // lsr x17, x16, #32: the table's count
	t.a.emit32(0xEB00001F | 17<<16 | 3<<5)       // cmp x3, x17
	s.conds = append(s.conds, t.a.bCond(condHS))
	t.a.emit32(0x2A0003E0 | 16<<16 | 16)                                 // mov w16, w16: the table's body
	t.a.addX(16, regArena, 16)                                           // add x16, x1, x16
	t.a.emit32(0x8B000000 | 3<<16 | mem.FnTabEntryShift<<10 | 16<<5 | 4) // add x4, x16, x3, lsl #shift
	t.ldrAbs(13, 4, mem.FnTabAddrOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0xB4000000 | 13) // cbz x13: no code
	t.ldrWAt(5, 4, mem.FnTabFlagsOff)
	// A plain call enters a callee whose *args alone keeps it from direct calls (pyVarArgs).
	varargs := !ctor && !bound && !special && kw == 0 && !t.pyGoEntry
	noDirect := len(t.a.buf)
	if !varargs {
		x.tbs = append(x.tbs, noDirect)
	}
	t.a.emit32(0x37000000 | 2<<19 | 5) // tbnz w5, #2 (FnTabFlagNoDirect)
	// The n arguments bind the parameters, or the first of them when the linked defaults have the rest.
	t.ldrWAt(16, 4, mem.FnTabParamsOff)
	t.a.emit32(0x71000000 | uint32(moved)<<10 | 16<<5 | 16) // subs w16, w16, #moved: the parameters left
	s.conds = append(s.conds, t.a.bCond(condLO))
	t.ldrWAt(17, 4, mem.PyTabKwOnlyOff)
	t.a.emit32(0x6B00001F | 17<<16 | 16<<5) // cmp w16, w17: no keyword-only parameter bound by position
	s.conds = append(s.conds, t.a.bCond(condLO))
	if kw != 0 {
		// The parameters from the cache entry's first not named on take their linked defaults.
		t.a.movImm64(9, uint64(t.pySite))
		t.a.addX(9, regArena, 9)
		t.ldrWAt(17, 9, value.PyICAuxOff)
		t.ldrWAt(16, 4, mem.FnTabParamsOff)
		t.a.emit32(0x6B000000 | 17<<16 | 16<<5 | 16) // subs w16, w16, w17
		s.conds = append(s.conds, t.a.bCond(condLO))
	}
	all := len(t.a.buf)
	t.a.emit32(0x34000000 | 16) // cbz w16
	t.ldrWAt(17, 4, mem.PyTabDefaultsNOff)
	t.a.emit32(0x6B00001F | 17<<16 | 16<<5) // cmp w16, w17
	s.conds = append(s.conds, t.a.bCond(condHI))
	t.a.patchCbz(all, len(t.a.buf))
	// A callee linked for globals and builtins: the function's own must be the same, builtins the
	// builtins module's.
	dicts := len(t.a.buf)
	t.a.emit32(0x36000000 | 6<<19 | 5) // tbz w5, #6 (FnTabFlagPyDicts)
	t.ldrWAt(16, 15, mem.CellHeaderSize+value.FuncEnvOff)
	t.ldrWAt(17, 4, mem.PyTabGlobalsOff)
	t.a.emit32(0x6B00001F | 17<<16 | 16<<5) // cmp w16, w17
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.ldrWAt(16, 15, mem.CellHeaderSize+value.FuncBuiltinsOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x35000000 | 16) // cbnz w16
	t.a.patchTbz(dicts, len(t.a.buf))
	// The depth the recursion limit allows, the stack's room for the frame.
	t.a.emit32(0x29400000 | mem.HdrPyDepth/4<<15 | 17<<10 | regArena<<5 | 16) // ldp w16, w17, [x1, #depth]: the depth, its limit
	t.a.emit32(0x6B00001F | 17<<16 | 16<<5)                                   // cmp w16, w17
	s.conds = append(s.conds, t.a.bCond(condHS))
	t.ldrAbs(6, regArena, mem.HdrStackSP)
	t.ldrWAt(7, 4, mem.FnTabFrameOff)
	t.a.addX(7, 6, 7)
	t.ldrAbs(16, regArena, mem.HdrStackLimit)
	t.a.emit32(0xEB00001F | 16<<16 | 7<<5) // cmp x7, x16
	s.conds = append(s.conds, t.a.bCond(condHI))
	// A closure's callee holds the running function, one reference more: it must not be a dead one.
	t.a.emit32(0x53007C00 | 16<<16 | 5<<5 | 17) // lsr w17, w5, #16
	if ctor {
		s.cbs = append(s.cbs, len(t.a.buf))
		t.a.emit32(0x35000000 | 17) // cbnz w17
	}
	noClosure := len(t.a.buf)
	t.a.emit32(0x34000000 | 17) // cbz w17
	t.ldrAbs(9, regWindow, sb)
	t.ldrAbs(11, regWindow, sb+payloadOff)
	var none pySlow
	t.pyCounted(9, 11, &none)
	t.pyCountWord(11)
	x.tbs = append(x.tbs, len(t.a.buf))
	t.a.emit32(0x37000000 | 9<<19 | 12) // tbnz w12, #9 (pyRCDead)
	t.pyLand(&none)
	t.a.patchCbz(noClosure, len(t.a.buf))
	// A temporary destination's old value, which the interpreter lets go of before the call, must
	// stay alive.
	sa := t.slot(a)
	temp := a >= nlocals && !special
	if temp {
		t.ldrAbs(9, regWindow, sa)
		t.ldrAbs(11, regWindow, sa+payloadOff)
		t.pyAlive(9, 11, 2, s)
	}
	if ctor {
		t.pyNewInstance(b)
	}
	pack := len(t.a.buf)
	if varargs {
		t.a.emit32(0x37000000 | 8<<19 | 5) // tbnz w5, #8 (FnTabFlagPyVarArgs)
	}

	// No way back from here.
	pushed := len(t.a.buf)
	if temp {
		t.ldrAbs(9, regWindow, sa)
		t.ldrAbs(11, regWindow, sa+payloadOff)
		t.pyDecRef(9, 11)
		t.strX(31, sa)
		t.strX(31, sa+payloadOff)
	}
	// The frame, as mem.PushFrameNoZero writes it: its previous stack pointer and its slot count.
	t.strAt(7, regArena, mem.HdrStackSP)
	t.a.addX(8, regArena, 6)
	t.ldrWAt(16, 4, mem.PyTabSlotsOff)
	t.a.emit32(0xAA000000 | 16<<16 | 32<<10 | 6<<5 | 16) // orr x16, x6, x16, lsl #32
	t.strAt(16, 8, 0)
	t.a.emit32(0x91000000 | mem.FrameHeaderSize<<10 | 8<<5 | 8) // add x8, x8, #frameHeaderSize
	varMove := len(t.a.buf)
	if varargs {
		t.a.emit32(0x37000000 | 8<<19 | 5) // tbnz w5, #8 (FnTabFlagPyVarArgs)
	}
	// The arguments' references move, after self, the instance slot b keeps too.
	at := uint32(0)
	if ctor {
		t.a.emit32(0x3DC00000 | sb/16<<10 | regWindow<<5) // ldr q0, [x0, b]
		t.a.emit32(0x3D800000 | 8<<5)                     // str q0, [x8]
		at = 1
	}
	if bound {
		t.pyMethodRec(9, sb)
		t.ldrAbs(11, 9, pyMethodField(1)+payloadOff)
		t.ldrAbs(9, 9, pyMethodField(1))
		t.pyIncRefLive(9, 11)
		t.a.emit32(0xA9000000 | 11<<10 | 8<<5 | 9) // stp x9, x11, [x8]: self
		at = 1
	}
	for i := range uint32(n) {
		if special {
			// A special method's arguments are copied, each counted one more (pySpecialCall found
			// none dead), then its name, an interned str.
			if int(i) < len(t.pySpecial) {
				from := t.slot(t.pySpecial[i])
				t.ldrAbs(9, regWindow, from)
				t.ldrAbs(11, regWindow, from+payloadOff)
			} else {
				t.a.movImm64(9, value.KindString)
				t.a.movImm64(11, uint64(t.pySpecialName))
			}
			t.pyIncRefLive(9, 11)
			t.a.emit32(0xA9000000 | 11<<10 | i<<16 | 8<<5 | 9) // stp x9, x11, [x8, 16i]
			continue
		}
		from := t.slot(first + uint16(i))
		t.a.emit32(0x3DC00000 | from/16<<10 | regWindow<<5) // ldr q0, [x0, from]
		t.a.emit32(0x3D800000 | (at+i)<<10 | 8<<5)          // str q0, [x8, 16(at+i)]
		t.strX(31, from)
		t.strX(31, from+payloadOff)
	}
	// The parameters past the arguments: the last of the linked defaults, immortal or uncounted.
	t.ldrWAt(16, 4, mem.FnTabParamsOff)
	var nofill int
	if kw != 0 {
		t.a.movImm64(9, uint64(t.pySite))
		t.a.addX(9, regArena, 9)
		t.ldrWAt(10, 9, value.PyICAuxOff)
		t.a.emit32(0x6B000000 | 10<<16 | 16<<5 | 16) // subs w16, w16, w10: from the first unnamed
		nofill = t.a.bCond(condEQ)
		t.a.emit32(0x8B000000 | 10<<16 | 4<<10 | 8<<5 | 9) // add x9, x8, x10, lsl #4
	} else {
		t.a.emit32(0x71000000 | uint32(moved)<<10 | 16<<5 | 16) // subs w16, w16, #moved
		nofill = t.a.bCond(condEQ)
		t.a.movImm64(9, uint64(moved)*16)
		t.a.addX(9, 8, 9)
	}
	t.ldrWAt(14, 4, mem.PyTabDefaultsNOff)
	t.a.emit32(0x4B000000 | 16<<16 | 14<<5 | 14) // sub w14, w14, w16: the first to copy
	t.ldrWAt(12, 4, mem.PyTabDefaultsOff)
	t.a.addX(12, regArena, 12)
	t.a.emit32(0x8B000000 | 14<<16 | 4<<10 | 12<<5 | 12) // add x12, x12, x14, lsl #4
	fill := len(t.a.buf)
	t.a.emit32(0x3CC10400 | 12<<5)      // ldr q0, [x12], #16
	t.a.emit32(0x3C810400 | 9<<5)       // str q0, [x9], #16
	t.a.emit32(0x71000400 | 16<<5 | 16) // subs w16, w16, #1
	t.a.patchBCond(t.a.bCond(condNE), fill)
	t.a.patchBCond(nofill, len(t.a.buf))
	filled := len(t.a.buf)
	if kw != 0 {
		// Each keyword's value: to the parameter the cache entry names.
		t.a.movImm64(9, uint64(t.pySite))
		t.a.addX(9, regArena, 9)
		for i := range uint32(kw) {
			from := t.slot(first + n + uint16(i))
			t.a.emit32(0x39400000 | (uint32(value.PyICKeyOff)+i)<<10 | 9<<5 | 10) // ldrb w10, [x9, its parameter]
			t.a.emit32(0x8B000000 | 10<<16 | 4<<10 | 8<<5 | 11)                   // add x11, x8, x10, lsl #4
			t.a.emit32(0x3DC00000 | from/16<<10 | regWindow<<5)                   // ldr q0, [x0, from]
			t.a.emit32(0x3D800000 | 11<<5)                                        // str q0, [x11]
			t.strX(31, from)
			t.strX(31, from+payloadOff)
		}
	}
	// The callee's entry (PyCallEntry) unbinds its other registers.
	// A closure's register: the running function, counted once more; a special method's is its
	// class's plan's.
	if !ctor {
		noClosure = len(t.a.buf)
		t.a.emit32(0x34000000 | 17)                         // cbz w17
		t.a.emit32(0x51000400 | 17<<5 | 17)                 // sub w17, w17, #1
		t.a.emit32(0x8B000000 | 17<<16 | 4<<10 | 8<<5 | 17) // add x17, x8, x17, lsl #4
		if bound {
			t.pyMethodRec(11, sb)
			t.ldrWAt(11, 11, pyMethodField(0)+payloadOff)
			t.a.movImm64(9, value.KindFunction)
		} else if special {
			t.pySpecialFunc(11, sb)
			t.a.movImm64(9, value.KindFunction)
		} else {
			t.ldrAbs(9, regWindow, sb)
			t.ldrAbs(11, regWindow, sb+payloadOff)
		}
		t.a.emit32(0xA9000000 | 11<<10 | 17<<5 | 9) // stp x9, x11, [x17]
		t.pyIncRefLive(9, 11)
		t.a.patchCbz(noClosure, len(t.a.buf))
	}
	// The record: the caller's HdrCurrent, the continuation, the call's pc and the caller's pool.
	t.ldrWAt(10, 4, mem.FnTabMetaOff)
	t.a.addX(10, 8, 10)
	t.ldrAbs(9, regArena, mem.HdrCurrent)
	t.strAt(9, 10, mem.PyRecCallerOff)
	if ctor {
		x.ctorAt = append(x.ctorAt, len(t.a.buf))
	} else {
		x.continueAt = append(x.continueAt, len(t.a.buf))
	}
	t.a.emit32(0x10000000 | 9) // adr x9, the continuation
	t.strAt(9, 10, mem.PyRecResumeOff)
	t.a.movImm64(9, uint64(pc))
	t.a.emit32(0xCB000000 | regArena<<16 | regConsts<<5 | 11) // sub x11, x2, x1
	t.a.emit32(0xAA000000 | 11<<16 | 32<<10 | 9<<5 | 9)       // orr x9, x9, x11, lsl #32
	t.strAt(9, 10, mem.PyRecPCOff)
	if ctor {
		// The __init__ the frame runs, from the instance's class's plan.
		t.ldrWAt(9, regWindow, sb+payloadOff)
		t.a.addX(9, regArena, 9)
		t.ldrWAt(9, 9, mem.CellHeaderSize+value.PyInstClassOff+payloadOff)
		t.a.addX(9, regArena, 9)
		t.ldrWAt(9, 9, mem.CellHeaderSize+value.PyClsPlanOff+payloadOff)
		t.a.addX(9, regArena, 9)
		t.ldrWAt(9, 9, mem.PyCtorInitOff)
		t.strAt(9, 10, mem.PyRecFuncOff)
	} else if bound {
		t.pyMethodRec(9, sb)
		t.ldrWAt(9, 9, pyMethodField(0)+payloadOff)
		t.strAt(9, 10, mem.PyRecFuncOff)
	} else if special {
		// The method the frame runs, from the instance's class's plan.
		t.pySpecialFunc(9, sb)
		t.strAt(9, 10, mem.PyRecFuncOff)
	} else {
		t.strAt(31, 10, mem.PyRecFuncOff)
	}
	// Enter: HdrCurrent and the depth the callee's, the window and the constant pool its own.
	t.a.emit32(0xAA000000 | 3<<16 | 32<<10 | 6<<5 | 9) // orr x9, x6, x3, lsl #32
	t.strAt(9, regArena, mem.HdrCurrent)
	t.ldrWAt(9, regArena, mem.HdrPyDepth)
	t.a.emit32(0x11000400 | 9<<5 | 9) // add w9, w9, #1
	t.strWAt(9, regArena, mem.HdrPyDepth)
	t.a.emit32(0xAA0803E0) // mov x0, x8
	t.ldrWAt(regConsts, 4, mem.FnTabConstsOff)
	t.a.addX(regConsts, regArena, regConsts)
	t.a.emit32(0xD61F0000 | 13<<5) // br x13
	if varargs {
		t.pyVarArgs(first, n, noDirect, dicts, pack, pushed, varMove, filled, x)
	}
}

// pyVarArgs is pyCallWith's way for a callee whose entry has FnTabFlagPyVarArgs (its NoDirect TBNZ
// at noDirect), out of line: more than its parameters of the n arguments from slot first, the checks
// from dicts on, the tuple of the arguments past the parameters made in the jitcore
// (HandPyPackArgs, at pack) in the slot of the first of them, then from pushed the frame, and at
// varMove the parameters and the tuple moved into it, going on at moved with no defaults to fill.
func (t *tmpl) pyVarArgs(first, n uint16, noDirect, dicts, pack, pushed, varMove, moved int, x *pyCallExits) {
	s := &x.slow
	t.a.patchTbz(noDirect, len(t.a.buf))
	x.tbs = append(x.tbs, len(t.a.buf))
	t.a.emit32(0x36000000 | 8<<19 | 5) // tbz w5, #8 (FnTabFlagPyVarArgs)
	t.ldrWAt(16, 4, mem.FnTabParamsOff)
	t.a.emit32(0x7100001F | uint32(n)<<10 | 16<<5) // cmp w16, #n
	s.conds = append(s.conds, t.a.bCond(condHS))
	t.a.patchBUncond(t.a.bUncond(), dicts)

	t.a.patchTbz(pack, len(t.a.buf))
	t.a.movImm64(10, uint64(t.slot(first)))
	t.a.movImm64(11, uint64(n))
	t.ldrAbs(16, regArena, mem.HdrJitCore)
	t.ldrAbs(16, 16, uint32(8*jitcore.HandIndex(jitcore.HandPyPackArgs)))
	t.a.emit32(0x10000000 | 2<<5 | 17) // adr x17, the B two instructions on
	t.a.emit32(0xD61F0000 | 16<<5)     // br x16
	packed := t.a.bUncond()
	s.conds = append(s.conds, t.a.bCond(condAL)) // the kernel's handoff: the call's
	t.a.patchBUncond(packed, len(t.a.buf))
	t.a.emit32(0x53007C00 | 16<<16 | 5<<5 | 17) // lsr w17, w5, #16: the closure's register, again
	t.a.patchBUncond(t.a.bUncond(), pushed)

	// The parameters and the tuple after them.
	t.a.patchTbz(varMove, len(t.a.buf))
	t.ldrWAt(16, 4, mem.FnTabParamsOff)
	t.a.emit32(0x11000400 | 16<<5 | 16) // add w16, w16, #1
	t.a.movImm64(9, uint64(t.slot(first)))
	t.a.addX(9, regWindow, 9)
	t.a.emit32(0xAA0803EC) // mov x12, x8
	loop := len(t.a.buf)
	t.a.emit32(0x3DC00000 | 9<<5)                       // ldr q0, [x9]
	t.a.emit32(0x3C810400 | 12<<5)                      // str q0, [x12], #16
	t.a.emit32(0xA8800000 | 2<<15 | 31<<10 | 9<<5 | 31) // stp xzr, xzr, [x9], #16
	t.a.emit32(0x71000400 | 16<<5 | 16)                 // subs w16, w16, #1
	t.a.patchBCond(t.a.bCond(condNE), loop)
	t.a.patchBUncond(t.a.bUncond(), moved)
}

// pyCallReturned is a call's continuation, where the callee's return comes back with the window and
// the constant pool the caller's and the result, one counted reference, in the out slot: the callee
// let go of (slot b; the arguments' slots are empty), the result moved into slot a, whose old value
// is let go of, and the call's deaths, as vm.go's OpPyCall and the next instruction's prologue do. A
// release that would reach zero exits to the driver to finish the call before any of it: an exit past
// Template.Resume is the call's CALL-DONE (HandoffCallFlag). A construct's slot b is already empty
// (!withB).
func (t *tmpl) pyCallReturned(a, b, c, nlocals uint16, withB bool) {
	var s pySlow
	sa, sb := t.slot(a), t.slot(b)
	t.pyLoose = t.pyLoose[:0]
	for _, r := range t.deaths {
		if (r < b || r > b+c) && r != a {
			t.pyLoose = append(t.pyLoose, r)
		}
	}
	aDies := slices.Contains(t.deaths, a)
	// The other deaths are let go of after the callee and slot a's old value, so they are checked
	// first, through those releases too.
	var rel []uint16
	if withB {
		rel = append(rel, b)
	}
	if a < nlocals {
		rel = append(rel, a)
	}
	rel = append(rel, t.pyLoose...)
	others := func(i int) []uint16 { return append(append([]uint16(nil), rel[:i]...), rel[i+1:]...) }
	for i, r := range rel[len(rel)-len(t.pyLoose):] {
		t.ldrAbs(7, regWindow, t.slot(r))
		t.ldrAbs(8, regWindow, t.slot(r)+payloadOff)
		t.pyAliveAmong(7, 8, others(len(rel)-len(t.pyLoose)+i), &s)
	}
	if aDies {
		t.ldrAbs(9, regArena, mem.HdrStackSP)
		t.a.addX(9, regArena, 9)
		t.ldrAbs(7, 9, mem.FrameHeaderSize)
		t.ldrAbs(8, 9, mem.FrameHeaderSize+payloadOff)
		t.pyAlive(7, 8, 2, &s)
		// A counted result that is a register's object too would need the count of both.
		near := t.pyLoose
		if withB {
			near = append([]uint16{b}, near...)
		}
		for _, r := range near {
			t.ldrAbs(14, regWindow, t.slot(r)+payloadOff)
			t.a.emit32(0xEB00001F | 14<<16 | 8<<5) // cmp x8, x14
			s.conds = append(s.conds, t.a.bCond(condEQ))
		}
		t.pyLoose = append(t.pyLoose, a)
	}
	// The callee and slot a's old value are each counted one fewer as they are checked to stay
	// alive; slot a's failing gives the callee its reference back before it joins s.
	var undo pySlow
	if withB {
		t.ldrAbs(9, regWindow, sb)
		t.ldrAbs(11, regWindow, sb+payloadOff)
		t.pyAliveDecRef(9, 11, 2, &s)
	}
	if a < nlocals {
		t.ldrAbs(9, regWindow, sa)
		t.ldrAbs(11, regWindow, sa+payloadOff)
		if withB {
			t.pyAliveDecRef(9, 11, 2, &undo)
		} else {
			t.pyAliveDecRef(9, 11, 2, &s)
		}
	}
	if withB {
		t.strX(31, sb)
		t.strX(31, sb+payloadOff)
	}
	for _, r := range t.pyHeld {
		t.ldrAbs(9, regWindow, t.slot(r))
		t.ldrAbs(11, regWindow, t.slot(r)+payloadOff)
		t.pyDecRef(9, 11)
		t.strX(31, t.slot(r))
		t.strX(31, t.slot(r)+payloadOff)
	}
	t.ldrAbs(9, regArena, mem.HdrStackSP)
	t.a.addX(9, regArena, 9)
	t.a.emit32(0x3CC00000 | uint32(mem.FrameHeaderSize)<<12 | 9<<5) // ldur q0, [x9, frameHeaderSize]
	t.a.emit32(0x3D800000 | sa/16<<10 | regWindow<<5)               // str q0, [x0, a]
	defer t.pyCallDeaths(a, b, c)()
	t.pyRelease()
	t.edge(EdgeToNext)
	if !undo.empty() {
		t.pyLand(&undo)
		t.ldrAbs(9, regWindow, sb)
		t.ldrAbs(11, regWindow, sb+payloadOff)
		t.pyIncRefLive(9, 11) // the callee is alive: slot b still holds it
	}
	t.pyLand(&s)
	t.handoff()
}

// pyIncRefLive counts one more reference to the value of kind X k and payload X p, a live one: a
// mortal object's count goes up. It uses X10 and X12.
func (t *tmpl) pyIncRefLive(k, p byte) {
	var none pySlow
	t.pyCounted(k, p, &none)
	t.pyCountWord(p)
	immortal := len(t.a.buf)
	t.a.emit32(0x37000000 | 8<<19 | 12)                   // tbnz w12, #8 (pyRCImmortal)
	t.a.emit32(0x91400000 | pyRCOne>>12<<10 | 12<<5 | 12) // add x12, x12, #pyRCOne
	t.a.emit32(0xF8206800 | 10<<16 | regArena<<5 | 12)    // str x12, [x1, x10]
	t.a.patchTbz(immortal, len(t.a.buf))
	t.pyLand(&none)
}

// pyReturn is PyReturnTemplate's code. With no frame the call template pushed (HdrPyDepth 0) the
// return exits to Go (returned). Otherwise each register but a is counted one reference fewer, a count that would
// reach zero undoing those already let go of and handing off; slot a's reference moves to slot 0, the
// out slot once the frame is popped; and the return pops the frame, restores HdrCurrent, the depth,
// the window and the constant pool from the call record and jumps to the caller's continuation.
//
// Registers: X3 the register being let go of, X4 the registers' end, X5 slot a, X6 where a release
// stopped.
func (t *tmpl) pyReturn(a, numRegs uint16, gen bool) {
	var s pySlow
	t.ldrWAt(9, regArena, mem.HdrPyDepth)
	goFrame := len(t.a.buf)
	t.a.emit32(0x34000000 | 9) // cbz w9: a frame of Go's
	meta := uint32(numRegs) * 16
	if gen {
		// A generator's frame machine code resumed (its record names the generator) returning None
		// ends the resume; any other return is Go's.
		t.ldrWAt(9, regWindow, meta+mem.PyRecGenOff)
		s.cbs = append(s.cbs, len(t.a.buf))
		t.a.emit32(0x34000000 | 9) // cbz w9
		t.ldrAbs(9, regWindow, t.slot(a))
		t.a.cmpXImm(9, uint32(model.KNone))
		s.conds = append(s.conds, t.a.bCond(condNE))
	}
	bounds := func() {
		t.a.movImm64(4, uint64(meta))
		t.a.addX(4, regWindow, 4)
		t.a.movImm64(5, uint64(a)*16)
		t.a.addX(5, regWindow, 5)
	}
	// Up to pyReturnUnroll registers are let go of in straight code, each last reference with X3 at
	// its register; past it, in a loop. In the cold part, the loop goes on past one that died in the
	// kernel.
	unrolled := numRegs <= pyReturnUnroll
	type stub struct {
		at int
		r  uint16
	}
	var lasts []stub
	if unrolled {
		for r := range numRegs {
			if r != a {
				lasts = append(lasts, stub{t.pyReleaseSlot(r), r})
			}
		}
	}
	var released, lastAt []int
	nextAt := 0
	loop := func() {
		loop := len(t.a.buf)
		t.a.emit32(0xEB00001F | 4<<16 | 3<<5) // cmp x3, x4
		released = append(released, t.a.bCond(condHS))
		var next pySlow
		t.a.emit32(0xEB00001F | 5<<16 | 3<<5) // cmp x3, x5
		next.conds = append(next.conds, t.a.bCond(condEQ))
		t.a.emit32(0xA9400000 | 11<<10 | 3<<5 | 9) // ldp x9, x11, [x3]
		t.pyCounted(9, 11, &next)
		t.pyCountWord(11)
		immortal := len(t.a.buf)
		t.a.emit32(0x37000000 | 8<<19 | 12)                        // tbnz w12, #8 (pyRCImmortal)
		t.a.emit32(0xF140001F | uint32(2*pyRCOne)>>12<<10 | 12<<5) // cmp x12, #2*pyRCOne
		lastAt = append(lastAt, t.a.bCond(condLO))
		t.a.emit32(0xD1400000 | pyRCOne>>12<<10 | 12<<5 | 12) // sub x12, x12, #pyRCOne
		t.a.emit32(0xF8206800 | 10<<16 | regArena<<5 | 12)    // str x12, [x1, x10]
		t.a.patchTbz(immortal, len(t.a.buf))
		t.pyLand(&next)
		nextAt = len(t.a.buf)
		t.a.emit32(0x91004063) // add x3, x3, #16
		t.a.patchBUncond(t.a.bUncond(), loop)
	}
	if !unrolled {
		bounds()
		t.a.emit32(0xAA0003E3) // mov x3, x0
		loop()
	}
	tail := len(t.a.buf)
	t.outOfLine(pySlow{}, func() {
		var stubs []int
		for _, l := range lasts {
			t.a.patchBCond(l.at, len(t.a.buf))
			bounds()
			t.a.emit32(0x91000000 | t.slot(l.r)<<10 | regWindow<<5 | 3) // add x3, x0, #the register
			stubs = append(stubs, t.a.bUncond())
		}
		if unrolled {
			loop()
		}
		for _, at := range released {
			t.a.patchBCond(at, tail)
		}

		// The last reference of kind X9, payload X11, in the register at X3: a tuple, a list, a dict, an
		// iterator or a view dies in the kernel.
		for _, at := range lastAt {
			t.a.patchBCond(at, len(t.a.buf))
		}
		for _, at := range stubs {
			t.a.patchBUncond(at, len(t.a.buf))
		}
		var clear pySlow
		var drops []int
		for _, kind := range pyDropKinds {
			t.a.cmpXImm(9, uint32(kind))
			drops = append(drops, t.a.bCond(condEQ))
		}
		clear.conds = append(clear.conds, t.a.bCond(condAL))
		for _, d := range drops {
			t.a.patchBCond(d, len(t.a.buf))
		}
		t.ldrAbs(16, regArena, mem.HdrStackSP)
		t.a.emit32(0x91000000 | (mem.FrameHeaderSize+32)<<10 | 16<<5 | 16) // add x16, x16, #past the out slot and the entry
		t.a.emit32(0x91000000 | 48<<10 | 16<<5 | 17)                       // add x17, x16, #48: the region's end
		t.ldrAbs(15, regArena, mem.HdrStackLimit)
		t.a.emit32(0xEB00001F | 15<<16 | 17<<5) // cmp x17, x15
		clear.conds = append(clear.conds, t.a.bCond(condHI))
		t.strAt(3, regArena, mem.HdrScratch2) // the register's place, kept
		t.a.addX(16, regArena, 16)
		t.a.emit32(0xA9000000 | 31<<10 | 16<<5 | 31)         // stp xzr, xzr, [x16]: the receiver unbound
		t.a.emit32(0xA9000000 | 2<<15 | 31<<10 | 16<<5 | 31) // stp xzr, xzr, [x16, #16]: the callee
		t.a.emit32(0xA9000000 | 4<<15 | 11<<10 | 16<<5 | 9)  // stp x9, x11, [x16, #32]: the tuple
		t.a.emit32(0xAA1003E3)                               // mov x3, x16
		t.a.movImm64(9, 1<<32)                               // one argument
		t.ldrAbs(16, regArena, mem.HdrJitCore)
		t.a.ldrX(16, 16, uint32(jitcore.GenPyDrop)*8) // the kernel
		t.a.emit32(0x10000000 | 2<<5 | 17)            // adr x17, the B two instructions on
		t.a.emit32(0xD61F0000 | 16<<5)                // br x16
		died := t.a.bUncond()
		left := t.a.bUncond() // a decline comes back 4 bytes past the return address
		t.a.patchBUncond(died, len(t.a.buf))
		t.ldrAbs(3, regArena, mem.HdrScratch2)
		bounds()
		t.a.patchBUncond(t.a.bUncond(), nextAt)
		t.a.patchBUncond(left, len(t.a.buf))
		t.ldrAbs(3, regArena, mem.HdrScratch2)
		bounds()

		// The registers below the one at X3, but slot a, were let go of: they are emptied for Go's
		// return, which lets go of the rest.
		t.pyLand(&clear)
		t.a.emit32(0xAA0303E6) // mov x6, x3
		t.a.emit32(0xAA0003E3) // mov x3, x0
		cloop := len(t.a.buf)
		t.a.emit32(0xEB00001F | 6<<16 | 3<<5) // cmp x3, x6
		s.conds = append(s.conds, t.a.bCond(condHS))
		var cnext pySlow
		t.a.emit32(0xEB00001F | 5<<16 | 3<<5) // cmp x3, x5
		cnext.conds = append(cnext.conds, t.a.bCond(condEQ))
		t.a.emit32(0xA9000000 | 31<<10 | 3<<5 | 31) // stp xzr, xzr, [x3]
		t.pyLand(&cnext)
		t.a.emit32(0x91004063) // add x3, x3, #16
		t.a.patchBUncond(t.a.bUncond(), cloop)
		t.pyHandoff(&s)
	})
	switch {
	case gen:
		// The generator is done: the out slot unbound says so to the resume's continuation, slot a's
		// None needing no release.
		t.a.emit32(0xA9000000 | 31<<10 | regWindow<<5 | 31) // stp xzr, xzr, [x0]
		t.ldrWAt(9, regWindow, meta+mem.PyRecGenOff)
		t.a.addX(9, regArena, 9)
		t.ldrWAt(9, 9, mem.CellHeaderSize+value.ObjInternalOff)
		t.a.addX(9, regArena, 9)
		t.a.movImm64(10, uint64(value.GenCompleted))
		t.strWAt(10, 9, mem.CellHeaderSize+value.GenStateOff)
	case a != 0:
		// Two words, as the slot was written: a 16-byte load of them would wait for both stores.
		t.ldrAbs(9, regWindow, t.slot(a))
		t.ldrAbs(11, regWindow, t.slot(a)+payloadOff)
		t.a.emit32(0xA9000000 | 11<<10 | regWindow<<5 | 9) // stp x9, x11, [x0]: the out slot
	}
	// Pop: the call record past the registers is at X4 when they were let go of in a loop, which the
	// unrolled releases do not set.
	rec, recOff := byte(4), uint32(0)
	if unrolled {
		rec, recOff = regWindow, meta
	}
	t.pyPop(rec, recOff)
	t.pyHandoff(&s)
	t.a.patchCbz(goFrame, len(t.a.buf))
	t.returned()
	t.coldTail()
}

// pyPop pops the frame a call template or a generator's resume pushed, its call record at [X rec +
// recOff]: the stack pointer back to the frame; HdrCurrent, the depth, the window and the constant
// pool the caller's, from the record; and a jump to the caller's continuation.
func (t *tmpl) pyPop(rec byte, recOff uint32) {
	t.a.emit32(0xCB000000 | regArena<<16 | regWindow<<5 | 9)    // sub x9, x0, x1
	t.a.emit32(0xD1000000 | mem.FrameHeaderSize<<10 | 9<<5 | 9) // sub x9, x9, #frameHeaderSize
	t.strAt(9, regArena, mem.HdrStackSP)
	t.ldrAbs(11, rec, recOff+mem.PyRecCallerOff)
	t.strAt(11, regArena, mem.HdrCurrent)
	t.ldrWAt(9, regArena, mem.HdrPyDepth)
	t.a.emit32(0x51000400 | 9<<5 | 9) // sub w9, w9, #1
	t.strWAt(9, regArena, mem.HdrPyDepth)
	t.ldrWAt(regConsts, rec, recOff+mem.PyRecConstsOff)
	t.a.addX(regConsts, regArena, regConsts)
	t.ldrAbs(9, rec, recOff+mem.PyRecResumeOff)
	t.a.emit32(0x2A0003E0 | 11<<16 | 11)                            // mov w11, w11: the caller's frame
	t.a.addX(regWindow, regArena, 11)                               // add x0, x1, x11
	t.a.emit32(0x91000000 | mem.FrameHeaderSize<<10 | regWindow<<5) // add x0, x0, #frameHeaderSize
	t.a.emit32(0xD61F0000 | 9<<5)                                   // br x9
}

// pyNewInstance makes the instance of the class in slot b from its construct plan, in the jitcore
// (HandPyNewInstance), or hands the call off with nothing changed; the instance takes slot b, the
// class's reference passing to it. The kernel uses X8 to X12, X14, X16 and X17, none of the
// registers the checks before it leave for the frame's push.
func (t *tmpl) pyNewInstance(b uint16) {
	sb := t.slot(b)
	t.ldrWAt(10, regWindow, sb+payloadOff)
	t.a.addX(10, regArena, 10)
	t.ldrWAt(10, 10, mem.CellHeaderSize+value.PyClsPlanOff+payloadOff)
	t.ldrAbs(16, regArena, mem.HdrJitCore)
	t.ldrAbs(16, 16, uint32(8*jitcore.HandIndex(jitcore.HandPyNewInstance)))
	t.a.emit32(0x10000000 | 2<<5 | 17) // adr x17, the B two instructions on
	t.a.emit32(0xD61F0000 | 16<<5)     // br x16
	made := t.a.bUncond()
	t.handoff()
	t.a.patchBUncond(made, len(t.a.buf))
	t.a.movImm64(9, model.KObj)
	t.strX(9, sb)
	t.strX(10, sb+payloadOff)
}

// pySpecialFunc loads into register r the special method pySpecialOff names in the plan of the class
// of the instance at window offset sb.
func (t *tmpl) pySpecialFunc(r byte, sb uint32) {
	t.ldrWAt(r, regWindow, sb+payloadOff)
	t.a.addX(r, regArena, r)
	t.ldrWAt(r, r, mem.CellHeaderSize+value.PyInstClassOff+payloadOff)
	t.a.addX(r, regArena, r)
	t.ldrWAt(r, r, mem.CellHeaderSize+value.PyClsPlanOff+payloadOff)
	t.a.addX(r, regArena, r)
	t.ldrWAt(r, r, t.pySpecialOff)
}

// pyMethodRec loads into register r the arena address of the bound method in the slot at sb.
func (t *tmpl) pyMethodRec(r byte, sb uint32) {
	t.ldrWAt(r, regWindow, sb+payloadOff)
	t.a.addX(r, regArena, r)
}
