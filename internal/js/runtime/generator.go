package runtime

// Generators (`function*`), with one VM loop and no goroutine. A generator's frame lives in a
// TagFrame heap cell (a heap cell's body is a valid register window) that the existing dispatch loop
// runs over. `yield` (OpYield) parks the frame, saving the resume pc and the register the resume
// value lands in, and returns to the .next() driver; the frame is never popped. Calling a generator
// function builds the generator object (makeGenerator); Generator.prototype.next/return/throw drive
// it (resumeGenerator).

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// suspendFrame allocates a parked register window (a TagFrame heap cell) for a call to fnVal, binds
// the arguments / this / arguments-object / rest exactly as a normal call entry would, and wraps it
// in a TagGenerator state cell initialized to run from the function entry (GenStart). It is the
// shared core of generator construction (makeGenerator wraps it in a generator object) and async
// invocation (makeAsync drives it). Returns the TagGenerator cell ref.
func (vm *VM) suspendFrame(fnVal value.Value, args []value.Value, this value.Value) (uint32, error) {
	cell := vm.objInternal(fnVal.Ref())
	target := vm.readU32(cell, value.FuncTargetOff) // packed (module, index) — stored in GenFuncOff as-is
	callee := vm.protoRef(target)

	// On baseline code (docs/68) the frame holds what the function's code takes.
	baseSlots := vm.baselineGenSlots(int(target))
	slots := max(frameSlots(callee), baseSlots)
	frameCell, err := vm.mem.Alloc(value.TagFrame, slots*uint32(mem.SlotSize))
	if err != nil {
		return 0, err
	}
	frame := frameCell
	nargs := callee.NumParams
	if a := uint16(len(args)); a < nargs {
		nargs = a
	}
	for i := range nargs {
		vm.setReg(frame, i, args[i])
	}
	for i := nargs; i < callee.NumParams; i++ {
		vm.setReg(frame, i, value.Undefined)
	}
	if callee.UsesArguments {
		// A sloppy simple-param suspendable gets a MAPPED arguments object (10.4.4): mappedArgBoxes boxes
		// the parameter slots in this parked window and shares each box with the matching index. It runs
		// HERE, before the window is parked; the entry segment's own OpBoxLocal is idempotent and reuses
		// these boxes.
		argv, aerr := vm.argumentsValue(callee, args, fnVal,
			vm.mappedArgBoxes(frame, callee, uint16(len(args))))
		if aerr != nil {
			return 0, aerr
		}
		vm.setReg(frame, callee.ArgumentsReg, argv)
	}
	if callee.HasRest {
		rv, rerr := vm.restFromSlice(args, callee.NumParams)
		if rerr != nil {
			return 0, rerr
		}
		vm.setReg(frame, callee.RestReg, rv)
	}
	boundThis, berr := vm.bindThisArg(callee.Strict, this, fnVal)
	if berr != nil {
		return 0, berr
	}
	vm.writeThis(frame, callee.NumRegs, boundThis)
	vm.writeFuncObj(frame, callee.NumRegs, fnVal)
	if callee.UsesSuper || callee.UsesNewTarget {
		vm.writeNewTarget(frame, callee.NumRegs, value.Undefined) // a generator/async fn is never `new`-invoked
	}
	if e := vm.installFrameEnv(frame, callee, callee.NumRegs, fnVal); e != nil { // env-participating only
		return 0, e
	}
	vm.writeCallRecord(frame, callee.NumRegs, 0, 0, 0, 0) // never read (dispatch returns to Go), but kept clean

	genCell, err := vm.mem.Alloc(value.TagGenerator, value.GenBodySize)
	if err != nil {
		return 0, err
	}
	vm.writeU32(genCell, value.GenStateOff, value.GenStart)
	vm.writeU32(genCell, value.GenPcOff, callee.Entry)
	vm.writeU32(genCell, value.GenFuncOff, target)
	vm.writeU32(genCell, value.GenFrameOff, uint32(frameCell))
	return genCell, nil
}

// chargeActivation charges one JS activation of function `target` to the shared mem call-stack
// budget and returns the frame to PopFrame when it ends: the SUSPENDABLE counterpart of the
// PushFrame every other tier does for an ordinary call. A suspendable function's registers live in a
// heap TagFrame cell, so the window pushed here is only for ACCOUNTING. Without it the entry cycle
// (makeGenerator/makeAsync/makeAsyncGen -> runEntry -> dispatch) and the resume cycle (next/throw/
// return/advanceAsync -> stepFrame -> dispatch) recurse unbounded and die with an unrecoverable Go
// `fatal error: stack overflow` instead of a catchable RangeError.
//
// SIZE: frameSlots(callee), the BYTECODE frame an ORDINARY call would cost. That keeps the overflow
// depth the same whether or not the entry lowered (runEntry charges BEFORE the lowered-entry
// branch) and the same order as a plain recursive function. Boundedness does not depend on the size
// being exact: frameSlots is at least NumRegs+2, so the corpus's 768KB stack budget caps
// suspendable nesting near 19.6k levels, under the Go goroutine-stack limit.
func (vm *VM) chargeActivation(target uint32) (mem.Ref, error) {
	return vm.pushFrame(frameSlots(vm.protoRef(target)))
}

// runEntry runs a freshly-suspended frame's parameter-instantiation entry code (defaults,
// destructuring, local hoists) eagerly — the spec's FunctionDeclarationInstantiation, which happens
// when the function is CALLED, before the generator object exists / the result promise is returned.
// The compiler emits OpGenStart at the end of that entry code, which parks the frame at the body
// start (state stays GenStart, so the first resume delivers no value and runs the body). A throw in
// the entry code (a default initializer or iterator step) propagates out as a *ThrownError; the
// caller decides whether that is a synchronous throw (generators) or a rejected promise (async).
// The frame runs with its OWN (empty) handler stack so a param-eval throw can't reach the caller's
// try handlers by mistake.
func (vm *VM) runEntry(genCell uint32) error {
	frame := mem.Ref(vm.readU32(genCell, value.GenFrameOff))
	target := int(vm.readU32(genCell, value.GenFuncOff))
	pc := int(vm.readU32(genCell, value.GenPcOff)) // == callee.Entry

	// Charge this activation to the shared mem call-stack budget (see chargeActivation). The entry
	// segment runs parameter defaults, which is full JS that can call the function it belongs to.
	acct, cerr := vm.chargeActivation(uint32(target))
	if cerr != nil {
		return cerr // the stack-limit RangeError, exactly as an ordinary call at this depth would report
	}
	defer vm.mem.PopFrame(acct)
	if vm.skipEmptyEntry(genCell) || vm.pureEntry(uint32(target)) {
		return nil
	}

	// The entry segment runs on baseline code when the function has it (docs/68), on the bytecode tier
	// otherwise, against this same heap frame.
	vm.driveGen(genCell, vm.enterGenHandlers(genCell, uint32(target)), 0)

	_, ran, err := vm.genRunBaseline(frame, target, pc)
	if ran {
		vm.entryLoweredRuns++
	} else {
		_, err = vm.dispatch(frame, target, pc, 0)
	}

	vm.endDrive()

	if err != nil {
		vm.writeU32(genCell, value.GenStateOff, value.GenCompleted)
		return err
	}
	// On success OpGenStart parked the frame (saving the body-start pc); state stays GenStart.
	return nil
}

// skipEmptyEntry parks genCell at its body when its entry segment is empty, as OpGenStart would park
// it, with no tier to enter; it reports whether it did.
func (vm *VM) skipEmptyEntry(genCell uint32) bool {
	pc := vm.readU32(genCell, value.GenPcOff)
	code := vm.modules[vm.fnRefMid(vm.readU32(genCell, value.GenFuncOff))].art.Code
	if op, _, _, _ := bytecode.DecodeAt(code, int(pc)); op != bytecode.OpGenStart {
		return false
	}
	vm.writeU32(genCell, value.GenPcOff, pc+bytecode.InstrSize)
	return true
}

// pureEntry reports whether generator target's entry segment can wait for its first resume, which
// runs it on through OpGenStart (a frame stepFrame runs does not park there): a plain generator's
// segment of register loads, local boxes and closures, which cannot throw and which nothing outside
// the frame sees.
func (vm *VM) pureEntry(ref uint32) bool {
	m := vm.modules[vm.fnRefMid(ref)]
	i := ref - m.fnBase
	if m.pureEntries == nil {
		m.pureEntries = make([]uint8, len(m.art.Funcs))
	}
	if p := m.pureEntries[i]; p != 0 {
		return p == 2
	}
	fn := &m.art.Funcs[i]
	p := uint8(1)
	if fn.IsGenerator && !fn.IsAsync {
	scan:
		for at := int(fn.Entry); at < int(fn.Entry+fn.Length); at += bytecode.InstrSize {
			switch op, _, _, _ := bytecode.DecodeAt(m.art.Code, at); op {
			case bytecode.OpGenStart:
				p = 2
				break scan
			case bytecode.OpLoadUndef, bytecode.OpLoadTDZ, bytecode.OpLoadThis, bytecode.OpLoadSmallInt, bytecode.OpMov,
				bytecode.OpBoxLocal, bytecode.OpMakeFunc, bytecode.OpMakeClosure, bytecode.OpNop, bytecode.OpLoadUpvals,
				bytecode.OpBoxLocals:
			default:
				break scan
			}
		}
	}
	m.pureEntries[i] = p
	return p == 2
}

// makeGenerator builds a generator object for a `function*` call: it allocates the parked frame
// (a heap register window), binds the arguments / this / arguments-object / rest exactly as a normal
// call entry would, and wraps it in a generator object (proto = %GeneratorPrototype%) whose internal
// TagGenerator cell holds the suspended state (initially GenStart, resuming at the function entry).
func (vm *VM) makeGenerator(fnVal value.Value, args []value.Value, this value.Value) (value.Value, error) {
	genCell, err := vm.suspendFrame(fnVal, args, this)
	if err != nil {
		return value.Undefined, err
	}
	// Eager parameter instantiation: a parameter error throws here, at the call, before the generator
	// object exists (spec: EvaluateGeneratorBody runs `? FunctionDeclarationInstantiation` first).
	if eerr := vm.runEntry(genCell); eerr != nil {
		return value.Undefined, eerr
	}
	vm.noteGenStartNative(genCell)
	obj, err := vm.newObjectSized(value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	// The instance's [[Prototype]] is OrdinaryCreateFromConstructor(genFn, "%GeneratorPrototype%"): the
	// generator function's OWN .prototype property when it is an object (the usual case — it chains to
	// %GeneratorPrototype%), else the shared %GeneratorPrototype% intrinsic. This makes `g() instanceof g`
	// and `Object.getPrototypeOf(g()) === g.prototype` hold while still reaching next/return/throw.
	proto := vm.generatorProto
	if p, perr := vm.GetProperty(fnVal, "prototype"); perr == nil && p.IsObjectLike() {
		proto = p.Ref()
	} else {
		// GetPrototypeFromConstructor step 3.a: the named intrinsic comes from GetFunctionRealm(genFn)'s
		// realm, not the running one — `other.eval('(0,function*(){})')` with .prototype nulled yields an
		// instance whose proto is the OTHER realm's %GeneratorPrototype%
		// (language/expressions/generators/eval-body-proto-realm.js).
		rp, rerr := vm.realmIntrinsicProto(fnVal, func(rf realmFields) uint32 { return rf.generatorProto })
		if rerr != nil {
			return value.Undefined, rerr
		}
		if rp != 0 {
			proto = rp
		}
	}
	if proto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, proto)
	}
	vm.setObjInternal(obj.Ref(), genCell)
	return obj, nil
}

// handlerState is the active handler stack's control words, saved while a generator's own stack runs;
// held when the save pinned the stack (holdHandlers).
type handlerState struct {
	stack, sp, cap uint32
	held           bool
}

// holdHandlers pins the active handler stack, which Go is about to keep aside, when nothing pinned it:
// one machine code made (an async body's, handAsyncCall) is rooted only while it is the active one.
// It reports whether it pinned it.
func (vm *VM) holdHandlers() bool { return vm.holdStack(vm.handlerStack()) }

// holdStack pins handler stack s, which Go is about to keep aside, when nothing pinned it, and
// reports whether it did.
func (vm *VM) holdStack(s uint32) bool {
	if s == 0 || vm.mem.IsPinned(mem.Ref(s)) {
		return false
	}
	vm.mem.Pin(mem.Ref(s))
	return true
}

// enterGenHandlers swaps in genCell's own handler stack and returns the one it replaces. The active
// stack is pinned, as ensureHandlerCap pins the VM's own: the enclosing stacks a nest of resumes saves
// live only in Go (the one replaced is held when nothing pinned it). A stack parked in its generator is not pinned, and lives as long as the generator
// does (markGeneratorFrame marks it). While it runs the generator does not hold it: growing it frees
// the cell, and the collector must not mark a freed ref. A generator with no stack takes a spare one
// (see takeSpareHandlers), which the pushes of the functions it calls need. Flat function fn, the
// generator's, gets its stack on its first run when its code has a try and no spare was there, ahead
// of the first push, which machine code would otherwise hand off to make it.
func (vm *VM) enterGenHandlers(genCell, fn uint32) handlerState {
	saved := handlerState{vm.handlerStack(), vm.handlerSP(), vm.handlerCap(), vm.holdHandlers()}
	stack := vm.readU32(genCell, value.GenHandlersOff)
	if stack == 0 {
		stack = vm.takeSpareHandlers()
	}
	vm.setHandlerStack(stack)
	vm.setHandlerSP(vm.readU32(genCell, value.GenHandlerSPOff))
	vm.setHandlerCap(vm.handlerCapOf(vm.handlerStack()))
	vm.mem.Pin(mem.Ref(vm.handlerStack()))
	vm.writeU32(genCell, value.GenHandlersOff, 0)
	if vm.handlerStack() == 0 && vm.fnHasTry(fn) {
		vm.ensureHandlerCap(1) // a failure leaves none: the first push makes it and reports the failure
	}
	return saved
}

// fnHasTry reports whether flat function ref's code installs a try handler.
func (vm *VM) fnHasTry(ref uint32) bool {
	m := vm.modules[vm.fnRefMid(ref)]
	i := ref - m.fnBase
	if m.tries == nil {
		m.tries = make([]uint8, len(m.art.Funcs))
	}
	if t := m.tries[i]; t != 0 {
		return t == 2
	}
	fn := &m.art.Funcs[i]
	t := uint8(1)
	for at := int(fn.Entry); at < int(fn.Entry+fn.Length); at += bytecode.InstrSize {
		if op, _, _, _ := bytecode.DecodeAt(m.art.Code, at); op == bytecode.OpPushHandler {
			t = 2
			break
		}
	}
	m.tries[i] = t
	return t == 2
}

// takeSpareHandlers removes the first spare handler stack (mem.HdrSpareHandlers) and returns it, 0
// when there is none. The activations that park or end with no handler live give their stacks back
// (giveSpareHandlers, and the drain and async call kernels), so the ones that call a function with a
// try need not hand off to make one. A spare is unpinned: markRoots marks the list.
func (vm *VM) takeSpareHandlers() uint32 {
	head := vm.mem.ReadUint32(mem.HdrSpareHandlers)
	if head != 0 {
		vm.mem.WriteUint32(mem.HdrSpareHandlers, vm.readU32(head, 0))
	}
	return head
}

// maxSpareHandlers is how many spare handler stacks a collection keeps.
const maxSpareHandlers = 8

// markSpareHandlers marks the first maxSpareHandlers spares and drops the rest from the list, for
// the collector to sweep: every activation that ends with no handler live gives its stack, whether
// it took one or made its own.
func (vm *VM) markSpareHandlers() {
	r := vm.mem.ReadUint32(mem.HdrSpareHandlers)
	for n := 1; r != 0; n++ {
		vm.tracer.Mark(mem.Ref(r))
		if n == maxSpareHandlers {
			vm.writeU32(r, 0, 0)
			return
		}
		r = vm.readU32(r, 0)
	}
}

func (vm *VM) giveSpareHandlers(stack uint32) {
	vm.writeU32(stack, 0, vm.mem.ReadUint32(mem.HdrSpareHandlers))
	vm.mem.WriteUint32(mem.HdrSpareHandlers, stack)
}

// leaveGenHandlers parks the generator's handler stack (possibly grown or advanced) back in genCell,
// unpinned, and restores saved, unpinned again when the save held it. A stack with no handler live
// goes to the spares instead.
func (vm *VM) leaveGenHandlers(genCell uint32, saved handlerState) {
	stack, sp := vm.handlerStack(), vm.handlerSP()
	vm.mem.Unpin(mem.Ref(stack))
	if stack != 0 && sp == 0 {
		vm.giveSpareHandlers(stack)
		stack = 0
	}
	vm.writeU32(genCell, value.GenHandlersOff, stack)
	vm.writeU32(genCell, value.GenHandlerSPOff, sp)
	vm.setHandlerStack(saved.stack)
	vm.setHandlerSP(saved.sp)
	vm.setHandlerCap(saved.cap)
	if saved.held {
		vm.mem.Unpin(mem.Ref(saved.stack))
	}
}

// handlerCapOf is the capacity (number of records) of a handler-stack cell, 0 for the nil ref. The
// body is cap*handlerRecSize and handlerRecSize is 8-aligned, so the cell's body size divides exactly.
func (vm *VM) handlerCapOf(stackRef uint32) uint32 {
	if stackRef == 0 {
		return 0
	}
	return (vm.mem.Cell(mem.Ref(stackRef)).Size - uint32(mem.CellHeaderSize)) / handlerRecSize
}

// stepFrame runs a parked frame from its saved point until it next parks (yield or await), returns,
// or throws. It returns (value, suspendKind, error): suspendYield/suspendAwait when it parked (value
// = the yielded/awaited operand), or suspendNone when it ran to completion (value = the return value).
// mode selects how the suspend point receives resumeVal: resumeNext delivers it as the
// `yield`/`await` value; resumeThrow injects it as a thrown exception (gen.throw / await rejection);
// resumeReturn injects a return completion that runs any covering finally on the way out (gen.return).
// The frame's OWN try-handler stack is swapped in for the step so a `yield`/`await` parked inside a
// `try` keeps its handlers across the suspend; curGen/suspendKind are saved and restored so a frame
// driving another nests safely.
func (vm *VM) stepFrame(genCell uint32, resumeVal value.Value, mode uint8) (value.Value, uint8, error) {
	switch vm.readU32(genCell, value.GenStateOff) {
	case value.GenCompleted:
		switch mode {
		case resumeThrow:
			return value.Undefined, suspendNone, &ThrownError{Value: resumeVal}
		case resumeReturn:
			return resumeVal, suspendNone, nil // .return(v) on a done generator → { value: v, done: true }
		}
		return value.Undefined, suspendNone, nil
	case value.GenRunning:
		return value.Undefined, suspendNone, vm.throwType("Generator is already running")
	}
	frame := mem.Ref(vm.readU32(genCell, value.GenFrameOff))
	target := int(vm.readU32(genCell, value.GenFuncOff))
	pc := int(vm.readU32(genCell, value.GenPcOff))
	suspended := vm.readU32(genCell, value.GenStateOff) == value.GenSuspended
	if !suspended && mode != resumeNext {
		// .throw()/.return() before the body started: complete without running it (no handlers yet).
		vm.writeU32(genCell, value.GenStateOff, value.GenCompleted)
		if mode == resumeThrow {
			return value.Undefined, suspendNone, &ThrownError{Value: resumeVal}
		}
		return resumeVal, suspendNone, nil
	}

	// Charge this activation to the shared mem call-stack budget (see chargeActivation). A RESUMPTION
	// is an activation and runs full JS that can reach this generator again; runEntry's charge is
	// released when the entry parks. Taken before GenRunning is written so an overflow leaves the
	// generator as it was.
	acct, cerr := vm.chargeActivation(uint32(target))
	if cerr != nil {
		return value.Undefined, suspendNone, cerr // the stack-limit RangeError, as an ordinary call reports
	}
	defer vm.mem.PopFrame(acct)

	// A resumption runs in the generator function's own realm, as its first step did (a call): an
	// async function resumed by a promise job would otherwise run in whatever realm the job queue
	// drains in. The caller's realm is parked on the callee-realm stack under this frame, where the
	// collector marks it and where the frame's return or unwind restores it.
	var realmFrame mem.Ref
	if vm.pushResumeRealm(frame, uint32(target)) {
		realmFrame = frame
	}

	// Swap in this frame's own handler stack (handlerBase 0 = its bottom); save the VM's shared one.
	saved := vm.enterGenHandlers(genCell, uint32(target))
	vm.writeU32(genCell, value.GenStateOff, value.GenRunning)
	vm.writeU32(genCell, value.GenNativeOff, 0)
	vm.driveGen(genCell, saved, realmFrame)

	var v value.Value
	var err error
	completedNoFinally := false
	rawYield := vm.readU32(genCell, value.GenYieldOff)
	switch {
	case suspended && rawYield&genYieldStarBit != 0:
		// Delegating (yield*) park: deliver the resume value to R[dst] and the resume MODE to R[dst+1]
		// for ANY mode, then continue at the yield's continuation — the yield* loop forwards the
		// completion to the inner iterator (no throw injection / finally run here).
		dst := uint16(rawYield &^ genYieldStarBit)
		vm.setReg(frame, dst, resumeVal)
		vm.setReg(frame, dst+1, value.Number(float64(mode)))
		v, err = vm.genRun(frame, target, pc)
	case mode == resumeThrow:
		// Inject the exception at the suspend point: deliver to this frame's innermost handler. An async
		// body can be parked inside for-of fast paths, whose elided iterators the throw closes as it
		// leaves them; callerCallIP of the resume point is the await.
		ip := vm.callerCallIP(uint32(target), uint32(pc))
		te := &ThrownError{Value: resumeVal}
		vm.noteNewThrow(te, uint32(target), int32(ip)) // V8 throws it anew at the suspend point
		if nf, nfn, npc, _, _, ok := vm.catchThrow(resumeVal, frame, target, 0, ip); ok {
			v, err = vm.genRun(nf, nfn, npc)
		} else {
			vm.closeFastForOfOnThrow(frame, uint32(target), ip, -1, resumeVal)
			err = te // uncaught — the frame throws out
		}
	case mode == resumeReturn:
		// Inject a return completion at the suspend point: run any covering finally, else just complete.
		if hf, npc, ok := vm.returnThroughFinally(frame, resumeVal); ok {
			v, err = vm.genRun(frame, hf, npc)
		} else {
			v, completedNoFinally = resumeVal, true
		}
	default: // resumeNext
		if suspended { // on the first step (GenStart) there is no parked yield to deliver into
			vm.setReg(frame, uint16(rawYield), resumeVal) // the yield/await expr's value
		}
		v, err = vm.genRun(frame, target, pc)
	}

	kind := vm.suspendKind
	vm.endDrive()
	return vm.genStepped(genCell, v, kind, err, completedNoFinally)
}

// genStepped is the end of a step of generator genCell (stepFrame) that ran to v, parked as kind, or
// failed with err: its state, and what the step answers.
func (vm *VM) genStepped(genCell uint32, v value.Value, kind uint8, err error, completedNoFinally bool) (value.Value, uint8, error) {
	if err != nil {
		vm.writeU32(genCell, value.GenStateOff, value.GenCompleted)
		return value.Undefined, suspendNone, err
	}
	if !completedNoFinally && (kind == suspendYield || kind == suspendAwait) {
		vm.writeU32(genCell, value.GenStateOff, value.GenSuspended)
		return v, kind, nil
	}
	vm.writeU32(genCell, value.GenStateOff, value.GenCompleted)
	return v, suspendNone, nil
}

// genRun runs the parked frame of generator or async function fn (a flat id) from code offset pc as
// dispatch does: on its baseline code when it has some this frame can hold (docs/68), else on the
// bytecode tier.
func (vm *VM) genRun(frame mem.Ref, fn, pc int) (value.Value, error) {
	jsEntry, builtinEntries := vm.enterJS(frame)
	v, ran, err := vm.genRunBaseline(frame, fn, pc)
	vm.leaveJS(jsEntry, builtinEntries)
	if ran {
		return v, err
	}
	return vm.dispatch(frame, fn, pc, 0)
}

// genYieldStarBit marks a GenYieldOff value as a DELEGATING (yield*) park: stepFrame then delivers the
// resume value and mode into R[dst]/R[dst+1] for any resume mode rather than injecting a throw / running
// a finally. The dst register is < 2^16, so the top bit is free.
const genYieldStarBit = value.GenYieldStar

// yieldStarResume performs one inner next/throw/return step of `yield* src` (the OpYieldStarResume op):
// it forwards `v` to the inner iterator in `modeV` (resumeNext/Throw/Return). Returns (innerResult,
// status): status 0 = a normal inner result (a promise in an async generator) to await/inspect; status 1
// = "return with no inner return method" → innerResult is the pass-through value the outer generator
// should return. A missing `throw` method closes the iterator and throws a TypeError (spec yield* step).
// s is the yield*, where a method that is not callable fails. In an async generator the result is
// checked once it is awaited (the compiler's OpIterResultCheck), as the spec awaits it first.
func (vm *VM) yieldStarResume(iter, cachedNext, v, modeV value.Value, s errSite, async bool) (value.Value, int, error) {
	var fn value.Value
	switch uint8(vm.toNumber(modeV)) {
	case resumeThrow:
		m, err := vm.yieldStarMethod(iter, "throw", s)
		if err != nil {
			return value.Undefined, 0, err
		}
		if m == value.Undefined {
			if cerr := vm.iterClose(iter); cerr != nil { // close the iterator, then report the protocol violation
				return value.Undefined, 0, cerr
			}
			return value.Undefined, 0, vm.throwType("The iterator does not provide a 'throw' method.")
		}
		fn = m
	case resumeReturn:
		m, err := vm.yieldStarMethod(iter, "return", s)
		if err != nil {
			return value.Undefined, 0, err
		}
		if m == value.Undefined {
			return v, 1, nil // no inner return() → the outer generator returns the forwarded value
		}
		fn = m
	default: // resumeNext — call the cached [[NextMethod]] (fetched once by GetIterator; not re-read here)
		if !cachedNext.IsFunction() {
			return value.Undefined, 0, vm.notCallableNextError(cachedNext, s)
		}
		fn = cachedNext
	}
	res, err := vm.call1(fn, iter, v)
	if err != nil {
		return value.Undefined, 0, err
	}
	if !async && !res.IsObjectLike() {
		return value.Undefined, 0, vm.iterResultError(res)
	}
	return res, 0, nil
}

// yieldStarMethod is GetMethod(iter, name) for a yield* step at s: undefined when iter has none, and
// V8's message about the yield* when it is not callable.
func (vm *VM) yieldStarMethod(iter value.Value, name string, s errSite) (value.Value, error) {
	key, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, err
	}
	if !iter.IsObjectLike() {
		return value.Undefined, nil
	}
	m, err := vm.readMember(iter, iter.Ref(), key)
	if err != nil {
		return value.Undefined, err
	}
	if m == value.Undefined || m == value.Null {
		return value.Undefined, nil
	}
	if !m.IsFunction() {
		return value.Undefined, vm.notCallableNextError(m, s)
	}
	return m, nil
}

// resumeGenerator drives a SYNC generator one .next() step: it reports done unless the body yielded
// (a sync generator never awaits). resumeGeneratorThrow/Return are the gen.throw()/gen.return()
// counterparts — they inject the value at the parked point (a surrounding try may catch it / a finally
// runs on the way out). The async paths call stepFrame directly to tell await from return.
func (vm *VM) resumeGenerator(gen value.Value, genCell uint32, resumeVal value.Value) (value.Value, bool, error) {
	return vm.stepSync(gen, genCell, resumeVal, resumeNext)
}

func (vm *VM) resumeGeneratorThrow(gen value.Value, genCell uint32, throwVal value.Value) (value.Value, bool, error) {
	return vm.stepSync(gen, genCell, throwVal, resumeThrow)
}

func (vm *VM) resumeGeneratorReturn(gen value.Value, genCell uint32, retVal value.Value) (value.Value, bool, error) {
	return vm.stepSync(gen, genCell, retVal, resumeReturn)
}

// stepSync is one step of the sync generator gen (state cell genCell) for its builtin (next, throw,
// return). The body runs as JS called from JS does: its frame and state cell are rooted while it runs
// (genRoots), the value reaches the frame before it starts, and gen is held (closeRoots), as a callee
// frame holds its this for whoever called the method on it; the builtin uses only genCell after the
// step. So the builtin's own hold on collection (callHost counts it in hostCallDepth) is lifted for
// the step, as forwardCall's is. Without this a generator body could not collect, and one that made
// more garbage than the arena holds ran out of memory.
func (vm *VM) stepSync(gen value.Value, genCell uint32, val value.Value, mode uint8) (value.Value, bool, error) {
	mark := vm.holdRoots(gen)
	vm.hostLifted++
	vm.genSteps = append(vm.genSteps, genStep{frame: mem.Ref(vm.readU32(genCell, value.GenFrameOff)), gen: gen, mode: mode, depth: vm.hostCallDepth})
	v, kind, err := vm.stepFrame(genCell, val, mode)
	vm.genSteps = vm.genSteps[:len(vm.genSteps)-1]
	vm.hostLifted--
	vm.releaseRoots(mark)
	return v, kind != suspendYield, err
}

// genCellOf resolves the TagGenerator state cell of a generator object, or a TypeError if `this` is
// not a generator (a Generator.prototype method called on the wrong receiver).
//
// The tag alone is NOT the brand: an async generator reuses the same suspended frame cell
// (asyncgen.go), so GeneratorValidate's RequireInternalSlot(generator, [[GeneratorState]]) has to be
// spelled out. asyncGenCellOf makes the mirror-image check.
func (vm *VM) genCellOf(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if c := vm.objInternal(this.Ref()); c != 0 && vm.mem.Cell(mem.Ref(c)).Tag == value.TagGenerator {
			fn := vm.protoRef(vm.readU32(c, value.GenFuncOff)) // GenFuncOff is a packed (module, index) ref
			if fn.IsGenerator && !fn.IsAsync {
				return c, nil
			}
		}
	}
	return 0, vm.incompatibleReceiver("[Generator].prototype."+method, this)
}

// genResultObject is the iterator-result a generator's .next()/.throw()/.return() returns: normally
// iterResult(v, done), but a DELEGATING yield* park (genYieldStarBit set, still suspended) yields the
// INNER iterator's result object itself — GeneratorYield(innerResult) — so it is passed through
// unchanged rather than re-wrapped (re-wrapping would double-nest, and reading innerResult.value, which
// iterResult does not, is observable).
func (vm *VM) genResultObject(genCell uint32, v value.Value, done bool) (value.Value, error) {
	if !done && v.IsObjectLike() && vm.readU32(genCell, value.GenYieldOff)&genYieldStarBit != 0 {
		return v, nil
	}
	return vm.iterResult(v, done)
}

// iterResult builds an iterator-result object { value, done }.
func (vm *VM) iterResult(v value.Value, done bool) (value.Value, error) {
	return vm.newResult(value.ResultIter, v, value.Bool(done))
}

func hostGeneratorNext(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	genCell, err := vm.genCellOf(this, "next")
	if err != nil {
		return value.Undefined, err
	}
	v, done, err := vm.resumeGenerator(this, genCell, arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.genResultObject(genCell, v, done)
}

// hostGeneratorReturn implements gen.return(v): inject a return completion at the parked yield. Any
// finally covering it runs first (and may override the completion — e.g. a finally that yields keeps
// the generator going); with no finally the generator completes reporting { value: v, done: true }.
func hostGeneratorReturn(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	genCell, err := vm.genCellOf(this, "return")
	if err != nil {
		return value.Undefined, err
	}
	v, done, rerr := vm.resumeGeneratorReturn(this, genCell, arg(args, 0))
	if rerr != nil {
		return value.Undefined, rerr
	}
	return vm.genResultObject(genCell, v, done)
}

// hostGeneratorThrow implements gen.throw(e): inject e at the parked yield. A try/catch around that
// yield catches it and the generator resumes (its next yield/return is the result); otherwise the
// exception propagates out, completing the generator and rethrowing to the caller.
func hostGeneratorThrow(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	genCell, err := vm.genCellOf(this, "throw")
	if err != nil {
		return value.Undefined, err
	}
	v, done, terr := vm.resumeGeneratorThrow(this, genCell, arg(args, 0))
	if terr != nil {
		return value.Undefined, terr
	}
	return vm.genResultObject(genCell, v, done)
}

// A genDrive is a step from Go of a generator or async frame, gen (runEntry, stepFrame, a drain's
// resume of a native frame), pushed at host call depth depth: what the step swapped in for the frame's
// run, which its end (endDrive) puts back: the running generator and suspend kind, the frame's root
// (genRoots), the realm of realm, the frame whose resume switched realms (pushResumeRealm) or 0, and
// the handler stack, saved.
type genDrive struct {
	gen, cur uint32
	kind     uint8
	depth    int
	realm    mem.Ref
	saved    handlerState
}

func (vm *VM) driveGen(gen uint32, saved handlerState, realm mem.Ref) {
	vm.genDrives = append(vm.genDrives, genDrive{gen, vm.curGen, vm.suspendKind, vm.hostCallDepth, realm, saved})
	vm.curGen, vm.suspendKind = gen, suspendNone
	vm.genRoots = append(vm.genRoots, gen) // roots the WHOLE nest, not just curGen — see vm.go
}

func (vm *VM) endDrive() {
	d := vm.popDrive()
	vm.popGenRoot(d.gen)
	vm.leaveGenHandlers(d.gen, d.saved)
}

// popDrive ends the innermost step's realm and running generator, and returns it.
func (vm *VM) popDrive() genDrive {
	n := len(vm.genDrives) - 1
	d := vm.genDrives[n]
	vm.genDrives = vm.genDrives[:n]
	if d.realm != 0 {
		vm.popCalleeRealm(d.realm)
	}
	vm.curGen, vm.suspendKind = d.cur, d.kind
	return d
}

// unwindDrives ends the steps pushed deeper than host call depth depth that a panic unwound,
// innermost first, each as a step whose frame threw ends (the generator completed).
func (vm *VM) unwindDrives(depth int) {
	for n := len(vm.genDrives); n > 0 && vm.genDrives[n-1].depth > depth; n-- {
		gen := vm.genDrives[n-1].gen
		vm.endDrive()
		vm.writeU32(gen, value.GenStateOff, value.GenCompleted)
	}
}

// popGenRoot ends the driving of genCell's heap frame. The frame took its stores as a stack frame
// does, without the barrier, and a collection while it ran may have made it old: the generator is
// remembered, so the next collection traces the frame again (markGeneratorFrame).
func (vm *VM) popGenRoot(genCell uint32) {
	vm.genRoots = vm.genRoots[:len(vm.genRoots)-1]
	vm.mem.Barrier(mem.Ref(genCell))
}
