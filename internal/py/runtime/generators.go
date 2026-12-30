package runtime

import (
	"unsafe"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Generators are docs/56 §7.9, on the shared generator layout (§7.44 step 8): an object cell whose
// internal cell is a TagGenerator, its registers in a TagFrame (the function object in the slot
// after them) and its handler stack in TagHandlers records. The registers are copied onto a fresh
// frame at each resume and back at each yield.

const (
	genCreated       = value.GenStart
	genSuspended     = value.GenSuspended
	genSuspendedFrom = value.GenSuspendedFrom
	genSuspendedJump = value.GenSuspendedJump
	genRunning       = value.GenRunning
	genDone          = value.GenCompleted
)

// yieldSignal is how exec hands a yielded value to the resume that ran it: pc is where to continue.
type yieldSignal struct {
	v       Value
	pc      int
	from    bool
	wrapped bool // an async generator's yield, as opposed to an await's suspension
	jumped  bool // a trace function moved the frame at its yield (pc is where to)
	// native is the code offset machine code resumes the generator at (value.GenNativeOff), 0 for none:
	// a plain generator's yield with a template, in code the frame ran, with no handler installed.
	native uint32
	dst    uint16 // the yield's register, which the resume's value goes in (with native)
}

func (*yieldSignal) Error() string { return "py: yield outside a generator" }

// yielded is exec's yield: the thread's one signal, which the resume reads before the thread can
// yield again. Under a trace or profile function, which runs Python between the two
// (traceReturn), it is a signal of its own.
func (r *Runtime) yielded(y yieldSignal) *yieldSignal {
	if r.tracers != 0 {
		p := new(yieldSignal) // not &y, which would move y to the heap on every yield
		*p = y
		return p
	}
	r.cur.ysig = y
	return &r.cur.ysig
}

// genCell is a generator's TagGenerator cell.
func (r *Runtime) genCell(g Value) mem.Ref { return mem.Ref(r.heap.ObjInternal(uint32(g.Payload))) }

func (r *Runtime) genState(ref mem.Ref) uint32 { return r.m.ReadU32(ref, value.GenStateOff) }
func (r *Runtime) setGenState(ref mem.Ref, s uint32) {
	r.m.WriteU32(ref, value.GenStateOff, s)
}
func (r *Runtime) genFunc(ref mem.Ref) int { return int(r.m.ReadU32(ref, value.GenFuncOff)) }

// markGen is the tracer's hook for a Python generator's TagGenerator cell: its parked registers,
// function and frame object, and its handler records.
func (r *Runtime) markGen(ref uint32) {
	cell := mem.Ref(ref)
	frame := mem.Ref(r.m.ReadU32(cell, value.GenFrameOff))
	r.tracer.Mark(frame)
	for i, n := 0, int(r.fn(r.genFunc(cell)).NumRegs); i <= n+1; i++ {
		r.tracer.MarkPush(r.get(frame, i))
	}
	if hands := mem.Ref(r.m.ReadU32(cell, value.GenHandlersOff)); hands != 0 {
		r.tracer.Mark(hands)
	}
}

// genFrameSlot is the slot of a parked generator window of function fi its frame object is kept in.
func genFrameSlot(r *Runtime, fi int) int { return int(r.fn(fi).NumRegs) + 1 }

// newGen makes the generator a call of a generator function returns: frame holds the bound
// arguments, copied out, and the function runs from its first instruction at the first resume.
func (r *Runtime) newGen(fn Value, fi int, frame mem.Ref) (Value, error) {
	// The heap's AppendSlot takes the first FuncDirectProps entries of any object to be direct, so
	// the cell has room for them: an assigned __name__ or __qualname__, or cr_origin.
	return r.newGenBody(fn, fi, frame, value.ObjEntriesOff+value.FuncDirectProps*value.PropEntrySize)
}

// newGenBody is newGen with an object cell of body bytes: room for property entries when the
// generator keeps some (an async generator's state).
func (r *Runtime) newGenBody(fn Value, fi int, frame mem.Ref, body uint32) (Value, error) {
	obj, err := r.heap.NewObject(body, 0)
	if err != nil {
		return Value{}, err
	}
	g := r.held(Value{Kind: model.KGen, Payload: uint64(obj)})
	// The parked window holds the registers, the function and the generator's one frame object,
	// made at first use (genFrameSlot).
	n := int(r.fn(fi).NumRegs)
	regs, err := r.m.Alloc(value.TagFrame, uint32(mem.SlotSize*(n+2)))
	if err != nil {
		return Value{}, err
	}
	for i := 0; i < n; i++ {
		r.set(regs, i, r.get(frame, i))
	}
	r.set(regs, n, fn)
	cell, err := r.m.Alloc(value.TagGenerator, value.GenBodySize)
	if err != nil {
		return Value{}, err
	}
	r.m.WriteU32(cell, value.GenFuncOff, uint32(fi))
	r.m.WriteU32(cell, value.GenStateOff, genCreated)
	r.m.WriteU32(cell, value.GenFrameOff, uint32(regs))
	r.heap.SetInternal(obj, uint32(cell))
	// The generator keeps the code its function had when called (gi_code), when one was assigned.
	if c, ok := r.fnProp(fn, pkCode); ok && c != r.codeObjs[fi] {
		if err := r.setFnProp(g, pkGenCode, c); err != nil {
			return Value{}, err
		}
	}
	// It takes the names its function has now (gi_name, gi_qualname), when they were assigned.
	for _, p := range [...][2]string{{fnAttrProps["__name__"], pkGenName}, {fnAttrProps["__qualname__"], pkGenQualname}} {
		if v, ok := r.fnProp(fn, p[0]); ok {
			if err := r.setFnProp(g, p[1], v); err != nil {
				return Value{}, err
			}
		}
	}
	return g, nil
}

// suspend copies a yielding generator's registers and handlers out of its frame.
func (r *Runtime) suspend(g Value, ref mem.Ref, frame mem.Ref, y *yieldSignal, hs []handler) error {
	fi := r.genFunc(ref)
	regs := mem.Ref(r.m.ReadU32(ref, value.GenFrameOff))
	r.m.MoveSlots(regs, frame, int(r.fn(fi).NumRegs))
	var hands mem.Ref
	if len(hs) > 0 {
		var err error
		if hands, err = r.m.Alloc(value.TagHandlers, uint32(value.HandlerRecSize*len(hs))); err != nil {
			return err
		}
		for i, h := range hs {
			r.m.WriteU32(hands, value.HandlerRecSize*i+value.HdlrCatchPCOff, uint32(h.pc))
			r.m.WriteU32(hands, value.HandlerRecSize*i+value.HdlrCatchRegOff, uint32(h.reg))
		}
	}
	state := genSuspended
	switch {
	case y.jumped:
		state = genSuspendedJump
	case y.from:
		state = genSuspendedFrom
	}
	r.setGenState(ref, state)
	if top := len(r.frames) - 1; r.frames[top].lazyTB != 0 {
		r.forceLazyAt(top)
	}
	if fo := r.frames[len(r.frames)-1].fobj; fo.Kind != 0 {
		at := y.pc
		if !y.from && !y.jumped {
			at--
		}
		if err := r.parkFrameObject(g, fi, regs, fo, at); err != nil {
			return err
		}
	}
	r.m.WriteU32(ref, value.GenPcOff, uint32(y.pc))
	r.m.WriteU32(ref, value.GenNativeOff, y.native)
	if y.native != 0 {
		r.m.WriteU32(ref, value.GenYieldOff, uint32(y.dst))
	}
	r.m.WriteU32(ref, value.GenHandlerSPOff, uint32(len(hs)))
	r.m.WriteU32(ref, value.GenHandlersOff, uint32(hands))
	// The parked registers and the handler records are traced through this cell (markGen).
	r.m.Barrier(ref)
	return nil
}

// parkFrameObject keeps frame object fo of a generator suspending at instruction at with its
// registers: suspended, the frame has no caller, and clearing it closes the generator.
func (r *Runtime) parkFrameObject(g Value, fi int, regs mem.Ref, fo Value, at int) error {
	r.setTbField(fo, frCallerFn, rawInt(-1))
	r.setFrameGen(fo, g)
	r.set(regs, genFrameSlot(r, fi), fo)
	r.setTbAttr(fo, "f_lineno", Int(int64(r.lineAt(fi, at))))
	r.setTbAttr(fo, "f_lasti", lasti(at))
	return nil
}

// delegateStep is what one step of a suspended yield from's delegate gave: a value it yielded, or
// done with its return value, or an error.
type delegateStep struct {
	v    Value
	done bool
	err  error
}

// resume runs a generator to its next yield: the yielded value, or done with its return value.
// sent is what the suspended yield evaluates to; thrown, when set, is raised there instead.
func (r *Runtime) resume(g, sent Value, thrown error) (Value, bool, error) {
	v, done, _, err := r.resumeW(g, sent, thrown)
	return v, done, err
}

// resumeW is resume that also reports whether the value came from an async generator's yield
// (wrapped) rather than from an await it suspended in.
func (r *Runtime) resumeW(g, sent Value, thrown error) (Value, bool, bool, error) {
	return r.resumeStep(g, sent, thrown, nil, true)
}

// resumeStep is resumeW, given for a generator suspended in yield from the step its delegate took,
// when that ran without it (runParked). closeOnExit is _gen_throw's close_on_genexit.
func (r *Runtime) resumeStep(g, sent Value, thrown error, step *delegateStep, closeOnExit bool) (Value, bool, bool, error) {
	ref := r.genCell(g)
	if g.Kind == model.KGen && r.pyFunc(r.genFunc(ref)).Coroutine {
		g.Kind = model.KCoro // the generator a coroutine's __await__ returns runs the coroutine
	}
	state := r.genState(ref)
	switch state {
	case genRunning:
		return Value{}, false, false, raise("ValueError", "%s already executing", genKindName(g))
	case genDone:
		if thrown != nil {
			return Value{}, false, false, thrown
		}
		if g.Kind == model.KCoro {
			return Value{}, false, false, raise("RuntimeError", "cannot reuse already awaited coroutine")
		}
		return None, true, false, nil
	case genCreated:
		if thrown != nil {
			r.setGenState(ref, genDone)
			// The frame starts and raises it at once: its traceback entry is at the def line.
			fi := r.genFunc(ref)
			regs := mem.Ref(r.m.ReadU32(ref, value.GenFrameOff))
			frame, err := r.pushFrame(fi, r.fnGlobals(r.get(regs, int(r.fn(fi).NumRegs))), r.fnBuiltins(r.get(regs, int(r.fn(fi).NumRegs))))
			if err != nil {
				return Value{}, false, false, err
			}
			r.traceHere(thrown, fi, -1)
			r.popFrame(frame)
			return Value{}, false, false, thrown
		}
		if sent.Kind != model.KNone {
			return Value{}, false, false, raise("TypeError", "can't send non-None value to a just-started %s", genKindName(g))
		}
	}
	if state == genSuspended && thrown == nil && step == nil && sent.Kind == model.KNone && g.Kind == model.KGen {
		if v, done, ok, err := r.genIn(g); ok {
			return v, done, false, err
		}
	}
	fi := r.genFunc(ref)
	f := r.fn(fi)
	n := int(f.NumRegs)
	pc := int(r.m.ReadU32(ref, value.GenPcOff))
	regs := mem.Ref(r.m.ReadU32(ref, value.GenFrameOff))
	code := r.unitOf(fi).art.Code[f.Entry:]
	if state == genSuspendedFrom && thrown == nil && step == nil {
		if _, _, _, ok := r.parkable(g); ok {
			return r.runParked(g, sent)
		}
	}
	frame, err := r.pushFrame(fi, r.fnGlobals(r.get(regs, n)), r.fnBuiltins(r.get(regs, n)))
	if err != nil {
		return Value{}, false, false, err
	}
	v, done, wrapped, err := r.resumeIn(g, sent, thrown, step, closeOnExit, ref, state, fi, n, pc, regs, code, frame)
	r.genStopped(ref, frame)
	r.popFrame(frame)
	return v, done, wrapped, err
}

// resumeIn runs generator g, its frame pushed.
func (r *Runtime) resumeIn(g, sent Value, thrown error, step *delegateStep, closeOnExit bool, ref mem.Ref, state uint32, fi, n, pc int, regs mem.Ref, code []byte, frame mem.Ref) (Value, bool, bool, error) {
	// A throw runs the delegate before the frame executes: a collection there bounds the frame's live
	// registers, and its traceback line, at the suspension point.
	r.frames[len(r.frames)-1].pc = pc
	live := genLive{cell: ref, frame: frame}
	if g.Kind == model.KAsyncGen {
		live.ag = mem.Ref(g.Payload)
	}
	r.genLive = append(r.genLive, live)
	if fo := r.get(regs, n+1); fo.Kind != 0 {
		// The generator's frame object is this activation's.
		r.setRecordValue(&r.frames[len(r.frames)-1].fobj, fo)
		if err := r.markExecuting(fo, fi, frame); err != nil {
			return Value{}, false, false, err
		}
		if err := r.markCaller(fo, frame); err != nil {
			return Value{}, false, false, err
		}
	}
	// The registers move to the frame while the generator runs: one place holds them, as CPython's
	// one frame does, so a value the body lets go of dies there (docs/65).
	r.m.MoveSlots(frame, regs, n)
	hs := make([]handler, r.m.ReadU32(ref, value.GenHandlerSPOff))
	if hands := mem.Ref(r.m.ReadU32(ref, value.GenHandlersOff)); len(hs) > 0 {
		for i := range hs {
			rec := value.HandlerRecSize * i
			hs[i] = handler{int(r.m.ReadU32(hands, rec+value.HdlrCatchPCOff)), uint16(r.m.ReadU32(hands, rec+value.HdlrCatchRegOff))}
		}
	}
	r.setGenState(ref, genRunning)
	switch state {
	case genSuspended:
		if thrown == nil {
			_, a, _, _ := bytecode.DecodeAt(code, (pc-1)*bytecode.InstrSize)
			r.set(frame, int(a), sent)
		}
	case genSuspendedFrom:
		_, a, b, _ := bytecode.DecodeAt(code, pc*bytecode.InstrSize)
		switch sub := r.get(frame, int(b)); {
		case step == nil && thrown == nil:
			r.set(frame, int(a), sent)
		default:
			if step == nil {
				// The delegate gets the throw first: it may handle it and yield again, or finish.
				v, done, err := r.delegateThrow(sub, thrown, closeOnExit)
				step = &delegateStep{v, done, err}
			}
			switch {
			case step.err != nil:
				thrown = step.err
			case !step.done:
				if err := r.suspend(g, ref, frame, &yieldSignal{v: step.v, pc: pc, from: true}, hs); err != nil {
					return Value{}, false, false, err
				}
				return step.v, false, false, nil
			default:
				r.set(frame, int(a), step.v)
				thrown, pc = nil, pc+1
			}
		}
	}
	if pe, ok := thrown.(*PyError); ok {
		// gen_send_ex2's _PyErr_ChainStackItem: the exception the generator was handling.
		if h := r.frameHandled(len(r.frames) - 1); h.Kind == model.KExc && h != pe.Exc {
			pe.Context = h
		}
	}
	at := pc
	if state == genSuspended {
		at--
	}
	v, err := r.runFrom(fi, frame, pc, at, &hs, thrown)
	if y, ok := err.(*yieldSignal); ok {
		if err := r.suspend(g, ref, frame, y, hs); err != nil {
			return Value{}, false, false, err
		}
		if state == genCreated && (g.Kind == model.KGen || g.Kind == model.KAsyncGen && !r.agHasFinalizer(g)) {
			// Suspended, a generator the collector frees is closed first (_PyGen_Finalize); an
			// async generator with a finalizer hook is on agFinList, which calls that instead.
			if err := r.weakListAdd(&r.delFinList, g); err != nil {
				return Value{}, false, false, err
			}
		}
		return y.v, false, y.wrapped, nil
	}
	r.setGenState(ref, genDone)
	if pe, ok := err.(*PyError); ok && (pe.Type == "StopIteration" || g.Kind == model.KAsyncGen && pe.Type == "StopAsyncIteration") {
		return Value{}, false, false, r.fromCause(raise("RuntimeError", "%s raised %s", genKindName(g), pe.Type), pe)
	}
	return v, err == nil, false, err
}

// parkedLevel is a generator runParked keeps parked on the frame stack.
type parkedLevel struct {
	g    Value
	ref  mem.Ref
	fi   int
	pc   int
	regs mem.Ref
}

// runParked is the next() or send() of generator g, suspended in yield from another, that leaves
// the frames of the chain of generators each suspended in yield from the next parked while the
// first that is not runs, as CPython's SEND_GEN pushes each frame without running it: each is on
// the frame stack, its registers where they are parked, and runs again only when its delegate
// finishes or raises (resumeStep continues it from there).
func (r *Runtime) runParked(g, sent Value) (Value, bool, bool, error) {
	t := r.cur
	base := len(t.parked)
	var step delegateStep
	l, n, b, _ := r.parkable(g)
	for {
		if err := r.parkLevel(t, l, n); err != nil {
			if len(t.parked) == base {
				return Value{}, false, false, err
			}
			step.err = err
			break
		}
		sub := r.get(l.regs, b)
		var ok bool
		if l, n, b, ok = r.parkable(sub); !ok {
			step.v, step.done, step.err = r.resume(sub, sent, nil)
			break
		}
	}
	for len(t.parked) > base {
		l := t.parked[len(t.parked)-1]
		if err := r.unparkLevel(t, l); err != nil && step.err == nil {
			step = delegateStep{err: err}
		}
		if step.err == nil && !step.done {
			continue
		}
		if len(t.parked) == base {
			return r.resumeStep(l.g, None, nil, &step, true)
		}
		var err error
		step.v, step.done, _, err = r.resumeStep(l.g, None, nil, &step, true)
		step.err = err
	}
	return step.v, false, false, nil
}

// parkable is generator v's level, its register count and the register of its delegate, when it is
// suspended in yield from another generator and nothing traces: what runParked can leave parked.
func (r *Runtime) parkable(v Value) (parkedLevel, int, int, bool) {
	if v.Kind != model.KGen || r.tracers != 0 {
		return parkedLevel{}, 0, 0, false
	}
	ref := r.genCell(v)
	if r.genState(ref) != genSuspendedFrom {
		return parkedLevel{}, 0, 0, false
	}
	fi := r.genFunc(ref)
	f := r.fn(fi)
	pc := int(r.m.ReadU32(ref, value.GenPcOff))
	regs := mem.Ref(r.m.ReadU32(ref, value.GenFrameOff))
	_, _, b, _ := bytecode.DecodeAt(r.unitOf(fi).art.Code[f.Entry:], pc*bytecode.InstrSize)
	if r.get(regs, int(b)).Kind != model.KGen {
		return parkedLevel{}, 0, 0, false
	}
	return parkedLevel{v, ref, fi, pc, regs}, int(f.NumRegs), int(b), true
}

// parkLevel puts generator level l, suspended in yield from, on the frame stack as running.
func (r *Runtime) parkLevel(t *pyThread, l parkedLevel, n int) error {
	if len(r.frames) >= r.recursionLimit() {
		return raise("RecursionError", "maximum recursion depth exceeded")
	}
	fn := r.get(l.regs, n)
	r.frames = append(r.frames, activeFrame{frame: l.regs, fi: l.fi, pc: l.pc, globals: r.fnGlobals(fn), builtins: r.fnBuiltins(fn), inGen: true})
	r.holdRecord(&r.frames[len(r.frames)-1])
	r.genLive = append(r.genLive, genLive{cell: l.ref, frame: l.regs})
	t.parked = append(t.parked, l)
	if fo := r.get(l.regs, n+1); fo.Kind != 0 {
		r.setRecordValue(&r.frames[len(r.frames)-1].fobj, fo)
		err := r.markExecuting(fo, l.fi, l.regs)
		if err == nil {
			err = r.markCaller(fo, l.regs)
		}
		if err != nil {
			r.unparkLevel(t, l)
			return err
		}
	}
	r.setGenState(l.ref, genRunning)
	return nil
}

// unparkLevel takes the top parked level off the frame stack, suspended in its yield from again.
func (r *Runtime) unparkLevel(t *pyThread, l parkedLevel) error {
	t.parked = t.parked[:len(t.parked)-1]
	r.setGenState(l.ref, genSuspendedFrom)
	r.genStopped(l.ref, l.regs)
	if top := len(r.frames) - 1; r.frames[top].lazyTB != 0 {
		r.forceLazyAt(top)
	}
	fo := r.frames[len(r.frames)-1].fobj
	r.releaseRecord(&r.frames[len(r.frames)-1])
	r.frames = r.frames[:len(r.frames)-1]
	if fo.Kind != 0 {
		return r.parkFrameObject(l.g, l.fi, l.regs, fo, l.pc)
	}
	return nil
}

// genKindName is how messages name g's kind.
func genKindName(g Value) string {
	switch g.Kind {
	case model.KCoro:
		return "coroutine"
	case model.KAsyncGen:
		return "async generator"
	}
	return "generator"
}

// delegate is one step of yield from: send into the delegate, or next() it when sent is None.
func (r *Runtime) delegate(sub, sent Value) (Value, bool, error) {
	if isGenLike(sub) {
		return r.resume(sub, sent, nil)
	}
	if sub.Kind == model.KAGenAwait {
		return r.agAwaitStep(sub, sent, nil)
	}
	if sent.Kind != model.KNone {
		fn, ok := r.special(sub, "send")
		if !ok {
			return Value{}, false, raise("AttributeError", "'%s' object has no attribute 'send'", r.typeName(sub))
		}
		v, err := r.callSpecial(fn, sub, sent)
		if pe, ok := err.(*PyError); ok && pe.Type == "StopIteration" {
			return None, true, nil
		}
		return v, false, err
	}
	v, ok, err := r.next(sub)
	if err != nil {
		return Value{}, false, err
	}
	if !ok {
		return None, true, nil
	}
	return v, false, nil
}

// genClose is close(): GeneratorExit thrown in, which the generator must not answer with a yield.
// Suspended at a yield that no try or with statement and no except or finally clause surrounds,
// there is nothing to run: as CPython's gen_close, it finishes without resuming the frame, whose
// locals live until the generator dies. A trace function that moved the frame at its yield leaves it
// resuming elsewhere, after an instruction that need not be the yield.
func (r *Runtime) genClose(g Value) error {
	ref := r.genCell(g)
	switch r.genState(ref) {
	case genCreated, genDone:
		r.setGenState(ref, genDone)
		return nil
	case genSuspended:
		f := r.fn(r.genFunc(ref))
		code := r.unitOf(r.genFunc(ref)).art.Code[f.Entry:]
		pc := int(r.m.ReadU32(ref, value.GenPcOff))
		if pc == 0 {
			break
		}
		if op, _, _, c := bytecode.DecodeAt(code, (pc-1)*bytecode.InstrSize); op == bytecode.OpPyYield && c&bytecode.PyYieldHandled == 0 {
			r.setGenState(ref, genDone)
			return nil
		}
	}
	exit, err := r.newExc(typeIDs["GeneratorExit"], nil)
	if err != nil {
		return err
	}
	_, done, err := r.resume(g, None, r.excError(exit))
	if pe, ok := err.(*PyError); ok && (pe.Type == "GeneratorExit" || pe.Type == "StopIteration") {
		return nil
	}
	if err == nil && !done {
		return raise("RuntimeError", "%s ignored GeneratorExit", genKindName(g))
	}
	if err == nil && g.Kind == model.KAsyncGen {
		// It returned: gen_close clears a StopIteration, not the StopAsyncIteration this is.
		return raise("StopAsyncIteration", "")
	}
	return err
}

// delegateThrow is _gen_throw's turn for a yield from's delegate. GeneratorExit closes the delegate
// and is then raised at the yield from, or what closing raised is. Without closeOnExit (an async
// generator's athrow() or aclose(), which may await while it finishes) the delegate gets it thrown
// in, and a generator or coroutine delegate passes the same on.
func (r *Runtime) delegateThrow(sub Value, thrown error, closeOnExit bool) (Value, bool, error) {
	if !r.errIs(thrown, "GeneratorExit") {
		return r.awaitThrow(sub, thrown)
	}
	if !closeOnExit {
		if isGenLike(sub) {
			v, done, _, err := r.resumeStep(sub, None, thrown, nil, false)
			return v, done, err
		}
		return r.awaitThrow(sub, thrown)
	}
	// Closing runs code, where the exception, which nothing counts, stays alive.
	pe := r.fly(thrown)
	err := r.closeIter(sub)
	r.landed(pe)
	if err != nil {
		return Value{}, false, err
	}
	return Value{}, false, thrown
}

// closeIter is gen_close_iter: a generator or coroutine is closed; another iterator's close(), when
// it has one, is called, and a lookup that fails is unraisable.
func (r *Runtime) closeIter(it Value) error {
	if isGenLike(it) {
		return r.genClose(it)
	}
	fn, ok, err := r.lookupAttr(it, "close")
	if err != nil {
		r.unraisable(it, err)
	}
	if !ok {
		return nil
	}
	_, err = r.call(fn, nil)
	return err
}

// genFinish turns a finished resume into send's or __next__'s result: StopIteration carries the
// return value.
func (r *Runtime) genFinish(v Value, done bool, err error) (Value, error) {
	if err != nil {
		return Value{}, err
	}
	if done {
		if v.Kind == model.KNone {
			return Value{}, raise("StopIteration", "")
		}
		return Value{}, &PyError{Type: "StopIteration", Args: []Value{v}}
	}
	return v, nil
}

func genMethods() {
	def("send", model.KGen, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("send", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		return r.genFinish(r.resume(args[0], args[1], nil))
	})
	def("__next__", model.KGen, func(r *Runtime, args []Value) (Value, error) {
		return r.genFinish(r.resume(args[0], None, nil))
	})
	def("throw", model.KGen, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("throw", args[1:], 1, 3); err != nil {
			return Value{}, err
		}
		if err := r.throwSignature(args[1:], "throw"); err != nil {
			return Value{}, err
		}
		thrown, err := r.throwArgs(args[1:])
		if err != nil {
			return Value{}, err
		}
		return r.genFinish(r.resume(args[0], None, thrown))
	})
	def("close", model.KGen, func(r *Runtime, args []Value) (Value, error) {
		return None, r.genClose(args[0])
	})
}

// throwSignature is gen_throw's and async_gen_athrow's DeprecationWarning for the three-argument
// form.
func (r *Runtime) throwSignature(args []Value, name string) error {
	if len(args) < 2 {
		return nil
	}
	return r.warn("DeprecationWarning", "the (type, exc, tb) signature of "+name+"() is deprecated, use the single-arg signature instead.")
}

// genIn is resume's next() of plain generator g made in machine code (load.NewPyGoEntry's generator
// step, jitcore's HandPyGenResume), when g is parked where its code resumes it and nothing is due that
// the interpreter sees to first: the value the step yielded, or done when the generator returned
// None. A step whose code exits goes on in Go (genInExit). ok is false, with nothing done, when the
// code declines.
func (r *Runtime) genIn(g Value) (v Value, done, ok bool, err error) {
	if r.goGenOff < 0 || r.tracers != 0 || len(r.zero) != 0 || r.zeroKept != 0 || r.zeroDue ||
		r.m.Attention() != 0 && (r.m.InterruptRequested() || r.switchOrGCDue()) {
		return Value{}, false, false, nil
	}
	if r.m.ReadU32(r.genCell(g), value.GenNativeOff) == 0 {
		return Value{}, false, false, nil
	}
	base := unsafe.Pointer(unsafe.SliceData(r.m.Bytes()))
	stage := uintptr(*(*uint64)(unsafe.Add(base, mem.HdrStackSP)))
	if stage+mem.FrameHeaderSize+2*mem.SlotSize > uintptr(*(*uint64)(unsafe.Add(base, mem.HdrStackLimit))) {
		return Value{}, false, false, nil
	}
	w := unsafe.Add(base, stage+mem.FrameHeaderSize)
	*(*Value)(unsafe.Add(w, mem.SlotSize)) = g
	*(*uint64)(unsafe.Add(base, mem.HdrPyDepth)) = uint64(max(r.recursionLimit()-len(r.frames), 0)) << 32
	r.Stats.Entries++
	r.m.SetInlineFree(r.inlineDeaths())
	exit := load.EnterHooked(r.goCode, r.goGenOff, (*uint64)(w), (*byte)(base), (*uint64)(base), &r.hook)
	if exit != load.PyGoEntryDone {
		return r.genInExit(g, mem.Ref(stage), exit)
	}
	// The step's value, one reference, in the out slot past the stage: the generator's parked
	// registers hold it too, as a yield Go steps leaves it.
	r.Stats.GoEntered++
	base = unsafe.Pointer(unsafe.SliceData(r.m.Bytes()))
	*(*uint64)(unsafe.Add(base, mem.HdrStackSP)) = uint64(stage)
	v = *(*Value)(unsafe.Add(base, stage+2*mem.FrameHeaderSize+2*mem.SlotSize))
	if v.Kind == 0 {
		return None, true, true, nil
	}
	if mayCount(v.Kind) {
		r.decRef(v)
	}
	return v, false, true, nil
}

// genInExit is genIn's way on from an exit of its code other than the step's end: a decline, or an
// exit in the generator's frame or one it pushed, which then becomes the activation Go entered, one
// frame less deep, and runs on in Go as resumeIn's does.
func (r *Runtime) genInExit(g Value, stage mem.Ref, exit uint64) (Value, bool, bool, error) {
	if exit == load.PyGoEntryDeclined || uint32(r.m.ReadUint64(mem.HdrPyDepth)) == 0 {
		r.m.PopFrame(stage)
		return Value{}, false, false, nil
	}
	r.Stats.GoEntered++
	w := r.m.ReadUint64(mem.HdrCurrent)
	frame, fi := mem.Ref(uint32(w)), int(w>>32)
	for {
		c := r.m.ReadUint64(r.recordAt(frame, fi) + mem.PyRecCallerOff)
		if mem.Ref(uint32(c)) == stage {
			break
		}
		frame, fi = mem.Ref(uint32(c)), int(c>>32)
	}
	r.m.WriteUint64(mem.HdrPyDepth, r.m.ReadUint64(mem.HdrPyDepth)-1)
	ref := r.genCell(g)
	fi = r.genFunc(ref)
	fn := r.get(mem.Ref(r.m.ReadU32(ref, value.GenFrameOff)), int(r.fn(fi).NumRegs))
	top := len(r.frames)
	if top == cap(r.frames) {
		r.frames = append(r.frames, activeFrame{})
	}
	r.frames = r.frames[:top+1]
	f := &r.frames[top]
	*f = activeFrame{frame: frame, fi: fi, globals: r.fnGlobals(fn), builtins: r.fnBuiltins(fn)}
	r.holdRecord(f)
	r.genLive = append(r.genLive, genLive{cell: ref, frame: frame})
	u := r.unitOf(fi)
	n := u.nats[fi-u.base]
	roots, pend := len(r.roots), len(r.pend)
	h, _, err := r.runNativeFrom(n, u, frame, 0, exit)
	at := h
	if err != nil {
		at = r.frames[top].pc
	} else {
		if len(r.roots) != roots {
			r.dropRoots(roots)
		}
		if len(r.pend) != pend {
			r.dropPending(pend)
		}
	}
	hs := r.takeHandlers()
	if n.hmap != nil {
		hs = n.handlersAt(hs, at)
	}
	v, err := r.resumeMarked(fi, frame, at, &hs, err, roots)
	v, done, err := r.genStepEnded(g, frame, v, err, hs)
	r.putHandlers(hs)
	r.popFrameRegs(frame, int(r.fn(fi).NumRegs))
	r.m.PopFrame(stage)
	return v, done, true, err
}
