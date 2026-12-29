package runtime

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// sys.settrace and sys.setprofile (docs/56 §7.95), CPython 3.12's legacy tracing: a thread's trace
// function gets each new frame's "call" event and returns the frame's local trace function
// (frame.f_trace), which gets its "line", "return", "exception" and "opcode" events; a profile
// function gets "call", "return" and the builtins' "c_call", "c_return" and "c_exception". Hooks
// do not trace themselves, and a frame keeps one frame object for its life, which carries f_trace.

// hooked reports whether thread t has a trace or a profile function.
func (t *pyThread) hooked() bool { return t.trace.Kind != 0 || t.profile.Kind != 0 }

// setHook makes fn (None for none) thread t's trace function, or its profile function.
func (r *Runtime) setHook(t *pyThread, trace bool, fn Value) {
	if fn.Kind == model.KNone {
		fn = Value{}
	}
	before := t.hooked()
	if trace {
		r.recount(t.trace, fn)
		t.trace = fn
	} else {
		r.recount(t.profile, fn)
		t.profile = fn
	}
	switch after := t.hooked(); {
	case after && !before:
		r.tracers++
	case before && !after:
		r.tracers--
	}
}

// hookValue is a hook as sys.gettrace returns it: None when unset.
func hookValue(v Value) Value {
	if v.Kind == 0 {
		return None
	}
	return v
}

func lazyInit107() {
	for _, trace := range []bool{true, false} {
		set, get, all := "settrace", "gettrace", "_settraceallthreads"
		if !trace {
			set, get, all = "setprofile", "getprofile", "_setprofileallthreads"
		}
		modFn("sys", set, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(set, args, 1, 1); err != nil {
				return Value{}, err
			}
			r.setHook(r.cur, trace, args[0])
			if trace {
				// _PyEval_SetTrace arms the instruction events when a frame has ever asked for them.
				r.opcodeArmed = r.opcodeTraceSet
			}
			return None, nil
		})
		modFn("sys", get, func(r *Runtime, args []Value) (Value, error) {
			if trace {
				return hookValue(r.cur.trace), nil
			}
			return hookValue(r.cur.profile), nil
		})
		modFn("sys", all, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(all, args, 1, 1); err != nil {
				return Value{}, err
			}
			for _, t := range r.threads {
				r.setHook(t, trace, args[0])
			}
			return None, nil
		})
	}
}

// eventName is the event string a hook receives.
var eventName = [...]string{"call", "exception", "line", "return", "c_call", "c_exception", "c_return", "opcode"}

const (
	evCall = iota
	evException
	evLine
	evReturn
	evCCall
	evCException
	evCReturn
	evOpcode
)

// frameFor is the frame object of stack entry i, kept for the activation's life.
func (r *Runtime) frameFor(i int) (Value, error) { return r.liveFrame(i) }

// callHook calls hook fn with stack entry i's frame object, the event and arg, with tracing off
// meanwhile, as call_trampoline does: the frame's locals are fresh for it, and what it binds in
// f_locals goes back to the frame's variables.
func (r *Runtime) callHook(fn Value, i, event int, arg Value) (Value, error) {
	f, err := r.frameFor(i)
	if err != nil {
		return Value{}, err
	}
	r.hold(f)
	if event == evCall {
		// A frame starting is at its def line (RESUME); a generator resuming, at its yield.
		af := r.frames[i]
		line := int(r.pyFunc(af.fi).FirstLine)
		if af.pc > 0 {
			line = r.lineAt(af.fi, af.pc-1)
		}
		r.setTbAttr(f, "f_lineno", Int(int64(line)))
	}
	ev, err := r.newStr(eventName[event])
	if err != nil {
		return Value{}, err
	}
	r.hold(ev)
	saved, savedAt := r.cur.jumpErr, r.cur.jumpAt
	r.cur.jumpErr, r.cur.jumpAt = r.jumpRule(i, event), i
	r.cur.tracing++
	res, err := r.call(fn, []Value{f, ev, arg})
	r.cur.tracing--
	r.cur.jumpErr, r.cur.jumpAt = saved, savedAt
	if err != nil {
		return Value{}, err
	}
	r.localsToFast(i)
	return res, nil
}

// jumpRule is why a hook given event for stack entry i may not set a frame's f_lineno, "" when it
// may (frame_setlineno): from a line, from a generator resuming or yielding.
func (r *Runtime) jumpRule(i, event int) string {
	switch event {
	case evLine:
		return ""
	case evCall:
		if r.frames[i].pc > 0 {
			return ""
		}
		return "can't jump from the 'call' trace event of a new frame"
	case evReturn:
		if r.cur.yielding {
			return ""
		}
	case evCCall, evCReturn:
		return "can't jump during a call"
	}
	return "can only jump from a 'line' trace event"
}

// frameTrace is stack entry i's local trace function, zero when it has none.
func (r *Runtime) frameTrace(i int) Value {
	f := r.frames[i].fobj
	if f.Kind == 0 {
		return Value{}
	}
	if v, ok := r.tbAttr(f, "f_trace"); ok && v.Kind != model.KNone {
		return v
	}
	return Value{}
}

// frameFlag is a frame's f_trace_lines or f_trace_opcodes.
func (r *Runtime) frameFlag(i int, name string) bool {
	if f := r.frames[i].fobj; f.Kind != 0 {
		if v, ok := r.tbAttr(f, name); ok {
			t, err := r.truth(v)
			return err == nil && t
		}
	}
	return name == "f_trace_lines"
}

// setFrameTrace sets stack entry i's f_trace.
func (r *Runtime) setFrameTrace(i int, fn Value) error {
	f, err := r.frameFor(i)
	if err != nil {
		return err
	}
	r.setTbAttr(f, "f_trace", fn)
	return nil
}

// traceFail is trace_trampoline's failure: the trace function off, the frame's local one cleared,
// and err raised where the frame runs.
func (r *Runtime) traceFail(i int, err error) error {
	r.setHook(r.cur, true, None)
	if r.frames[i].fobj.Kind != 0 {
		r.setFrameTrace(i, None)
	}
	return err
}

// localTrace sends event to stack entry i's local trace function, whose result (unless None) is its
// next one.
func (r *Runtime) localTrace(i, event int, arg Value) error {
	fn := r.frameTrace(i)
	if fn.Kind == 0 {
		return nil
	}
	res, err := r.callHook(fn, i, event, arg)
	if err != nil {
		return r.traceFail(i, err)
	}
	if res.Kind != model.KNone {
		return r.setFrameTrace(i, res)
	}
	return nil
}

// profile sends event to the thread's profile function, which, failing, is turned off.
func (r *Runtime) profile(i, event int, arg Value) error {
	fn := r.cur.profile
	if fn.Kind == 0 {
		return nil
	}
	if _, err := r.callHook(fn, i, event, arg); err != nil {
		r.setHook(r.cur, false, None)
		return err
	}
	return nil
}

// traceEnter is a frame's "call" event, once an activation: stack entry i starts running (or a
// generator resumes). The trace function's result becomes the frame's local trace function.
func (r *Runtime) traceEnter(i int) error {
	t := r.cur
	if t.tracing > 0 || r.frames[i].traceEntered {
		return nil
	}
	r.frames[i].traceEntered = true
	// The line before: none for a frame starting, its yield's for a generator resuming.
	r.frames[i].lastLine = -1
	r.frames[i].lastPC, r.frames[i].runPC = r.frames[i].pc-1, r.frames[i].pc
	if pc := r.frames[i].pc; pc > 0 {
		r.frames[i].lastLine = r.lineAt(r.frames[i].fi, pc-1)
	}
	if err := r.profile(i, evCall, None); err != nil {
		return err
	}
	if t.trace.Kind == 0 {
		return nil
	}
	res, err := r.callHook(t.trace, i, evCall, None)
	if err != nil {
		return r.traceFail(i, err)
	}
	if res.Kind != model.KNone {
		return r.setFrameTrace(i, res)
	}
	return nil
}

// traceAdopt makes the frame at stack entry i, running function fi since before tracing began, a
// traced one from instruction prior: no "call", but a local trace function a debugger gives it sees
// its lines from here on, and its "return".
func (r *Runtime) traceAdopt(i, fi, prior int) {
	if r.frames[i].traceEntered {
		return
	}
	r.frames[i].traceEntered = true
	r.frames[i].lastPC, r.frames[i].lastLine, r.frames[i].runPC = prior, r.lineAt(fi, prior), prior
}

// traceStep is what runs before instruction pc of the frame at stack entry i, after instruction
// prior, while tracing: a "line" event at an instruction of a line other than the one before it, or
// reached by a jump back (the code before a function's first line, its argument binding, has
// none), then an "opcode" event when the frame asks for them.
func (r *Runtime) traceStep(fi, i, pc, prior int) error {
	if r.cur.tracing > 0 {
		return nil
	}
	if !r.frames[i].traceEntered {
		r.traceAdopt(i, fi, prior)
	}
	lines := r.pyFunc(fi).Lines
	if len(lines) == 0 || pc < int(lines[0].IP) {
		return nil
	}
	line := r.ownLine(fi, pc)
	prev, prevPC := r.frames[i].lastLine, r.frames[i].lastPC
	r.frames[i].lastPC = pc
	if line != 0 {
		r.frames[i].lastLine = line
	}
	// A jump back within one line is that line again (sys_trace_jump_func), unless the run of it
	// began past the target: a loop's increment sits at its for line, ahead of the test it jumps
	// back to, both CPython's FOR_ITER. No increment precedes a jump back to a FOR_ITER.
	again := pc <= prevPC && line == prev && (r.frames[i].runPC <= pc || r.opAt(fi, pc) == bytecode.OpPyForIter)
	pass := line > 0 && (line != prev || again)
	if pass {
		r.frames[i].runPC = pc
	}
	if r.frameTrace(i).Kind == 0 {
		return nil
	}
	if pass && r.frameFlag(i, "f_trace_lines") {
		if err := r.localTrace(i, evLine, None); err != nil || r.frames[i].jumping {
			return err
		}
	}
	if r.opcodeArmed && r.frameTrace(i).Kind != 0 && r.frameFlag(i, "f_trace_opcodes") {
		return r.localTrace(i, evOpcode, None)
	}
	return nil
}

// opAt is the opcode of function fi's instruction pc.
func (r *Runtime) opAt(fi, pc int) bytecode.Op {
	op, _, _, _ := bytecode.DecodeAt(r.unitOf(fi).art.Code[r.fn(fi).Entry:], pc*bytecode.InstrSize)
	return op
}

// traceException is the "exception" event of an exception raised in the frame at stack entry i or
// propagating into it (a bare re-raise has none): arg is (type, exception, traceback).
func (r *Runtime) traceException(i int, err error) error {
	pe, ok := err.(*PyError)
	if !ok || r.cur.tracing > 0 || r.frameTrace(i).Kind == 0 {
		return err
	}
	// A frame a debugger gave f_trace and that raises before its next line still gets its "return".
	r.traceAdopt(i, r.frames[i].fi, r.frames[i].pc)
	exc, ok := r.caught(pe)
	if !ok {
		return err
	}
	r.hold(exc)
	arg, terr := r.newTuple([]Value{r.classOf(exc), exc, r.excField(mem.Ref(exc.Payload), excTracebackF)})
	if terr != nil {
		return terr
	}
	r.hold(arg)
	if terr := r.localTrace(i, evException, arg); terr != nil {
		return terr
	}
	return err
}

// traceStopIteration is the "exception" event of what a yield from or an await in the frame at
// stack entry i delegates to finishing with v: a generator or a coroutine returning
// (INSTRUMENTED_END_SEND), or an async generator's asend raising StopIteration (SEND).
func (r *Runtime) traceStopIteration(i int, v Value) error {
	// PyErr_SetObject: None makes the exception with no arguments, a tuple with its items.
	args := []Value{v}
	switch {
	case v.Kind == model.KNone:
		args = nil
	case v.Kind == model.KTuple:
		args, _ = r.items(v)
	}
	return r.traceStop(i, args)
}

// nextTraced is next for a for loop in the frame at stack entry i while tracing: an iterator that
// stops by raising StopIteration, a generator returning a value or a __next__ raising it, gives the
// frame an "exception" event (FOR_ITER's monitor_raise).
func (r *Runtime) nextTraced(i int, it Value) (Value, bool, error) {
	if it.Kind == model.KGen {
		v, done, err := r.resume(it, None, nil)
		if err == nil && done && v.Kind != model.KNone && v.Kind != 0 {
			// _PyGen_SetStopIterationValue: the value is the one argument.
			return Value{}, false, r.traceStop(i, []Value{v})
		}
		return v, err == nil && !done, err
	}
	if fn, ok := r.special(it, "__next__"); ok {
		v, err := r.callSpecial(fn, it)
		if pe, ok := err.(*PyError); ok && pe.Type == "StopIteration" {
			if terr := r.traceException(i, err); terr != err {
				return Value{}, false, terr
			}
			return Value{}, false, nil
		}
		return v, err == nil, err
	}
	return r.next(it)
}

// traceStop is the "exception" event, in the frame at stack entry i, of a StopIteration of args that
// is not raised.
func (r *Runtime) traceStop(i int, args []Value) error {
	if r.cur.tracing > 0 || r.frameTrace(i).Kind == 0 {
		return nil
	}
	exc, err := r.newExc(typeIDs["StopIteration"], args)
	if err != nil {
		return err
	}
	r.hold(exc)
	stop := r.excError(exc)
	if err := r.traceException(i, stop); err != stop {
		return err
	}
	return nil
}

// traceReturn is the "return" event of the frame at stack entry i leaving: arg the value it returns
// or yields, None when an exception ends it.
func (r *Runtime) traceReturn(i int, v Value, err error) error {
	if r.cur.tracing > 0 || !r.frames[i].traceEntered {
		return err
	}
	arg := v
	y, yielding := err.(*yieldSignal)
	if yielding {
		arg = y.v
	} else if err != nil || arg.Kind == 0 {
		arg = None
	}
	r.hold(arg)
	r.cur.yielding = yielding
	defer func() { r.cur.yielding = false }()
	// The hooks run code, where the exception ending the frame, which nothing counts, stays alive.
	pe := r.fly(err)
	herr := r.profile(i, evReturn, arg)
	if herr == nil {
		herr = r.localTrace(i, evReturn, arg)
	}
	r.landed(pe)
	if herr != nil {
		return herr
	}
	return err
}

// leaveTraced is traceReturn for the frame at stack entry i leaving runFrom, whose handlers are hs: a
// generator's frame its trace function moves at a yield resumes where it was moved to.
func (r *Runtime) leaveTraced(i int, v Value, err error, hs *[]handler) error {
	err = r.traceReturn(i, v, err)
	if y, ok := err.(*yieldSignal); ok && r.frames[i].jumping {
		y.pc, y.jumped = r.jumped(i, hs), true
	}
	return err
}

// profileC runs call, a call of builtin fn from the frame at stack entry i, between the profile
// function's "c_call" and its "c_return" or "c_exception".
func (r *Runtime) profileC(i int, fn Value, call func() (Value, error)) (Value, error) {
	if r.cur.tracing > 0 || r.cur.profile.Kind == 0 {
		return call()
	}
	if err := r.profile(i, evCCall, fn); err != nil {
		return Value{}, err
	}
	v, err := call()
	r.hold(v)
	if err != nil {
		// The profile function runs code, where the call's exception, which nothing counts, stays
		// alive.
		pe := r.fly(err)
		perr := r.profile(i, evCException, fn)
		r.landed(pe)
		if perr != nil {
			return Value{}, perr
		}
		return Value{}, err
	}
	if perr := r.profile(i, evCReturn, fn); perr != nil {
		return Value{}, perr
	}
	return v, nil
}

// localsToFast is PyFrame_LocalsToFast after a hook: stack entry i's variables take what its f_locals
// holds, a name missing there unbinding the variable (a cell keeps its contents).
func (r *Runtime) localsToFast(i int) {
	af := r.frames[i]
	if af.flocals == 0 {
		return
	}
	d := af.flocals
	for reg, name := range r.pyFunc(af.fi).Locals {
		if name == "" || name[0] == '.' {
			continue
		}
		v, ok := r.dictGetStr(d, name)
		if cur := r.get(af.frame, reg); cur.Kind == value.KindBox {
			if ok {
				r.boxSet(uint32(cur.Payload), v)
			}
			continue
		}
		if !ok {
			v = Value{}
		}
		r.set(af.frame, reg, v)
	}
}

func init() { lazyInits = append(lazyInits, lazyInit107) }
