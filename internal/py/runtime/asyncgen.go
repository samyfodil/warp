package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Async generators are docs/56 §7.47, after CPython's genobject.c. An async generator is the
// generator layout under kind KAsyncGen, its flags (running_async, closed, hooks_inited) and the
// finalizer the asyncgen hooks gave it in a RecAGen record under a private entry. Its yields are
// wrapped (PyYieldWrapped), so the awaitables its methods return can tell a yield, which completes
// the step with StopIteration(value), from the suspension of an await, which they hand out to
// whatever drives them. __anext__ and asend() return an async_generator_asend, athrow() and
// aclose() an async_generator_athrow, both KAGenAwait records.

const pkAGen = "\x00PyAGen"

// RecAGen fields.
const (
	agRunning = iota
	agClosed
	agHooked
	agFinalizer
)

// Awaitable states.
const (
	awInit = iota
	awIter
	awClosed
)

// RecASend fields: the generator, the value to send, the state. RecAThrow: the generator, the
// exception arguments (None for aclose), the state. RecANext: the awaitable, its iterator once
// taken (None before), the default.
const (
	awGen   = 0
	awArg   = 1
	awState = 2
	anAw    = 0
	anIter  = 1
	anDef   = 2
)

var tyAsyncGen, tyASend, tyAThrow, tyANext int

func (r *Runtime) newAsyncGen(fn Value, fi int, frame mem.Ref) (Value, error) {
	g, err := r.newGenBody(fn, fi, frame, value.ObjBodySize)
	if err != nil {
		return Value{}, err
	}
	g.Kind = model.KAsyncGen
	r.held(g)
	st, err := r.newRecord(model.RecAGen, rawInt(0), rawInt(0), rawInt(0), None)
	if err != nil {
		return Value{}, err
	}
	k, err := r.internKey(pkAGen)
	if err != nil {
		return Value{}, err
	}
	return g, r.heap.AppendProp(uint32(g.Payload), k, Value{Kind: model.KTuple, Payload: uint64(st)}, value.PropPrivate|value.PropWritable)
}

func (r *Runtime) agState(g Value) mem.Ref {
	cell, off, _ := r.privateEntry(mem.Ref(g.Payload), pkAGen)
	return mem.Ref(r.heap.EntryRaw(cell, off).Payload)
}

func (r *Runtime) agFlag(g Value, f int) bool { return r.intField(r.agState(g), f) != 0 }
func (r *Runtime) setAgFlag(g Value, f int, b bool) {
	r.setIntField(r.agState(g), f, map[bool]int64{true: 1}[b])
}

// agInitHooks is async_gen_init_hooks: at the first iteration, take the thread's finalizer and call
// its firstiter hook.
func (r *Runtime) agInitHooks(g Value) error {
	if r.agFlag(g, agHooked) {
		return nil
	}
	r.setAgFlag(g, agHooked, true)
	if fin := r.cur.agHooks[1]; fin.Kind != model.KNone && fin.Kind != 0 {
		r.setField(r.agState(g), agFinalizer, fin)
		if err := r.registerAgFinalizer(g); err != nil {
			return err
		}
	}
	if first := r.cur.agHooks[0]; first.Kind != model.KNone && first.Kind != 0 {
		if _, err := r.call(first, []Value{g}); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runtime) newAGenAwait(variant uint8, g, arg Value) (Value, error) {
	ref, err := r.newRecord(variant, g, arg, rawInt(awInit))
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KAGenAwait, Payload: uint64(ref)}), nil
}

// agUnwrap is async_gen_unwrap_value: a step's outcome as its awaitable reports it. A wrapped
// yield completes the step (StopIteration carries the value); the generator's end is
// StopAsyncIteration; an await's suspension is handed out.
func (r *Runtime) agUnwrap(g Value, v Value, done, wrapped bool, err error) (Value, bool, error) {
	if err != nil || done {
		if err == nil {
			err = raise("StopAsyncIteration", "")
		}
		if pe, ok := err.(*PyError); ok && (pe.Type == "StopAsyncIteration" || pe.Type == "GeneratorExit") {
			r.setAgFlag(g, agClosed, true)
		}
		r.setAgFlag(g, agRunning, false)
		return Value{}, false, err
	}
	if wrapped {
		r.setAgFlag(g, agRunning, false)
		return v, true, nil
	}
	return v, false, nil
}

// aSend is one send() into an async_generator_asend: (value, finished, error), finished meaning
// the step completed with v (StopIteration(v) to a caller of send).
func (r *Runtime) aSend(aw, sent Value) (Value, bool, error) {
	ref := mem.Ref(aw.Payload)
	g := r.field(ref, awGen)
	switch r.intField(ref, awState) {
	case awClosed:
		return Value{}, false, raise("RuntimeError", "cannot reuse already awaited __anext__()/asend()")
	case awInit:
		if r.agFlag(g, agRunning) {
			r.setIntField(ref, awState, awClosed)
			return Value{}, false, raise("RuntimeError", "anext(): asynchronous generator is already running")
		}
		if sent.Kind == model.KNone {
			sent = r.field(ref, awArg)
		}
		r.setIntField(ref, awState, awIter)
	}
	r.setAgFlag(g, agRunning, true)
	v, done, wrapped, err := r.resumeW(g, sent, nil)
	v, fin, err := r.agUnwrap(g, v, done, wrapped, err)
	if err != nil || fin {
		r.setIntField(ref, awState, awClosed)
	}
	return v, fin, err
}

func (r *Runtime) aSendThrow(aw Value, thrown error) (Value, bool, error) {
	ref := mem.Ref(aw.Payload)
	if r.intField(ref, awState) == awClosed {
		return Value{}, false, raise("RuntimeError", "cannot reuse already awaited __anext__()/asend()")
	}
	g := r.field(ref, awGen)
	v, done, wrapped, err := r.resumeW(g, None, thrown)
	v, fin, err := r.agUnwrap(g, v, done, wrapped, err)
	if err != nil || fin {
		r.setIntField(ref, awState, awClosed)
	}
	return v, fin, err
}

// aThrow is one send() into an async_generator_athrow (async_gen_athrow_send); arg None means
// aclose().
func (r *Runtime) aThrow(aw, sent Value) (Value, bool, error) {
	ref := mem.Ref(aw.Payload)
	g := r.field(ref, awGen)
	args := r.field(ref, awArg)
	closing := args.Kind == model.KNone
	what := "athrow"
	if closing {
		what = "aclose"
	}
	if r.intField(ref, awState) == awClosed {
		return Value{}, false, raise("RuntimeError", "cannot reuse already awaited aclose()/athrow()")
	}
	if r.genState(r.genCell(g)) == genDone {
		r.setIntField(ref, awState, awClosed)
		return None, true, nil
	}
	var v Value
	var done, wrapped bool
	var err error
	if r.intField(ref, awState) == awInit {
		if r.agFlag(g, agRunning) {
			r.setIntField(ref, awState, awClosed)
			return Value{}, false, raise("RuntimeError", "%s(): asynchronous generator is already running", what)
		}
		if r.agFlag(g, agClosed) {
			r.setIntField(ref, awState, awClosed)
			return Value{}, false, raise("StopAsyncIteration", "")
		}
		if sent.Kind != model.KNone {
			return Value{}, false, raise("RuntimeError", "can't send non-None value to a just-started coroutine")
		}
		r.setIntField(ref, awState, awIter)
		r.setAgFlag(g, agRunning, true)
		var thrown error
		if closing {
			r.setAgFlag(g, agClosed, true)
			exit, xerr := r.newExc(typeIDs["GeneratorExit"], nil)
			if xerr != nil {
				return Value{}, false, xerr
			}
			thrown = r.excError(exit)
		} else {
			if thrown, err = r.throwArgs(r.tupleItems(args)); err != nil {
				return Value{}, false, err
			}
		}
		// What an await is on gets the exception thrown in rather than closed: the generator may
		// still await while it finishes.
		v, done, wrapped, err = r.resumeStep(g, None, thrown, nil, false)
	} else {
		v, done, wrapped, err = r.resumeW(g, sent, nil)
	}
	return r.aThrowResult(ref, g, closing, v, done, wrapped, err)
}

func (r *Runtime) aThrowThrow(aw Value, thrown error) (Value, bool, error) {
	ref := mem.Ref(aw.Payload)
	if r.intField(ref, awState) == awClosed {
		return Value{}, false, raise("RuntimeError", "cannot reuse already awaited aclose()/athrow()")
	}
	g := r.field(ref, awGen)
	v, done, wrapped, err := r.resumeW(g, None, thrown)
	return r.aThrowResult(ref, g, r.field(ref, awArg).Kind == model.KNone, v, done, wrapped, err)
}

func (r *Runtime) aThrowResult(ref mem.Ref, g Value, closing bool, v Value, done, wrapped bool, err error) (Value, bool, error) {
	if closing {
		if err == nil && !done && wrapped {
			r.setAgFlag(g, agRunning, false)
			r.setIntField(ref, awState, awClosed)
			return Value{}, false, raise("RuntimeError", "async generator ignored GeneratorExit")
		}
		if err == nil && !done {
			return v, false, nil
		}
		r.setAgFlag(g, agRunning, false)
		r.setIntField(ref, awState, awClosed)
		if pe, ok := err.(*PyError); err == nil || ok && (pe.Type == "StopAsyncIteration" || pe.Type == "GeneratorExit") {
			return None, true, nil
		}
		return Value{}, false, err
	}
	v, fin, err := r.agUnwrap(g, v, done, wrapped, err)
	if err != nil || fin {
		r.setIntField(ref, awState, awClosed)
	}
	return v, fin, err
}

// throwArgs makes the exception throw(typ[, val[, tb]]) raises.
func (r *Runtime) throwArgs(args []Value) (error, error) {
	typ, val, tb := args[0], None, None
	if len(args) > 1 {
		val = args[1]
	}
	if len(args) > 2 {
		tb = args[2]
	}
	// _gen_throw: the traceback first, then the type with its value normalized, or an instance.
	if tb.Kind != model.KNone {
		if c, err := r.tbClass(tbTraceback); err != nil || r.classOf(tb) != c {
			if err != nil {
				return nil, err
			}
			return nil, raise("TypeError", "throw() third argument must be a traceback object")
		}
	}
	var exc Value
	switch {
	case r.isExcClassValue(typ):
		if val.Kind == model.KExc {
			ok, err := r.isinstance(val, typ)
			if err != nil {
				return nil, err
			}
			if ok {
				exc = val
			}
		}
		if exc.Kind == 0 {
			var cargs []Value
			switch {
			case val.Kind == model.KNone:
			case val.Kind == model.KTuple:
				cargs = r.tupleItems(val)
			default:
				cargs = []Value{val}
			}
			// PyErr_NormalizeException: what making the instance raises is what is thrown.
			var err error
			if exc, err = r.call(typ, cargs); err != nil {
				if _, ok := err.(*PyError); ok {
					return err, nil
				}
				return nil, err
			}
			if exc.Kind != model.KExc {
				return raise("TypeError", "calling %s should have returned an instance of BaseException, not %s", r.repr(typ), r.typeName(exc)), nil
			}
		}
	case typ.Kind == model.KExc:
		if val.Kind != model.KNone {
			return nil, raise("TypeError", "instance exception may not have a separate value")
		}
		exc = typ
	default:
		return nil, raise("TypeError", "exceptions must be classes or instances deriving from BaseException, not %s", r.typeName(typ))
	}
	if tb.Kind != model.KNone {
		r.setExcField(mem.Ref(exc.Payload), excTracebackF, tb)
	}
	err := r.raiseValue(exc, None, false)
	if pe, ok := err.(*PyError); ok {
		// _gen_throw restores the exception: its context is the generator's own handled exception,
		// set where the frame takes it (resumeStep), never the caller's.
		pe.Context = None
	}
	return err, nil
}

func (r *Runtime) tupleItems(t Value) []Value {
	xs := make([]Value, r.tupleLen(mem.Ref(t.Payload)))
	for i := range xs {
		xs[i] = r.tupleAt(mem.Ref(t.Payload), i)
	}
	return xs
}

// anextIter is an anext_awaitable's inner iterator: its awaitable's, taken at the first step.
func (r *Runtime) anextIter(aw Value) (Value, error) {
	ref := mem.Ref(aw.Payload)
	if it := r.field(ref, anIter); it.Kind != model.KNone {
		return it, nil
	}
	it, err := r.awaitable(r.field(ref, anAw))
	if err != nil {
		return Value{}, err
	}
	r.setField(ref, anIter, it)
	return it, nil
}

// anextStep is anext_awaitable's step: the inner awaitable's, its StopAsyncIteration turned into
// completion with the default.
func (r *Runtime) anextStep(aw Value, sent Value, thrown error) (Value, bool, error) {
	it, err := r.anextIter(aw)
	if err != nil {
		return Value{}, false, err
	}
	var v Value
	var fin bool
	if thrown != nil {
		v, fin, err = r.awaitThrow(it, thrown)
	} else {
		v, fin, err = r.delegate(it, sent)
	}
	if pe, ok := err.(*PyError); ok && pe.Type == "StopAsyncIteration" {
		return r.field(mem.Ref(aw.Payload), anDef), true, nil
	}
	return v, fin, err
}

// agAwaitStep is one step of an async generator awaitable: (value, finished, error).
func (r *Runtime) agAwaitStep(aw, sent Value, thrown error) (Value, bool, error) {
	switch r.variant(mem.Ref(aw.Payload)) {
	case model.RecASend:
		if thrown != nil {
			return r.aSendThrow(aw, thrown)
		}
		return r.aSend(aw, sent)
	case model.RecAThrow:
		if thrown != nil {
			return r.aThrowThrow(aw, thrown)
		}
		return r.aThrow(aw, sent)
	}
	return r.anextStep(aw, sent, thrown)
}

// awaitThrow throws into the iterator an await delegates to: a generator-like one, an async
// generator awaitable, or one with a throw method.
func (r *Runtime) awaitThrow(it Value, thrown error) (Value, bool, error) {
	switch {
	case isGenLike(it):
		return r.resume(it, None, thrown)
	case it.Kind == model.KAGenAwait:
		return r.agAwaitStep(it, None, thrown)
	}
	if fn, ok := r.special(it, "throw"); ok {
		pe, _ := thrown.(*PyError)
		exc, ok := r.caught(pe)
		if !ok {
			return Value{}, false, thrown
		}
		v, err := r.callSpecial(fn, it, exc)
		if pe, ok := err.(*PyError); ok && pe.Type == "StopIteration" {
			return r.stopValue(pe), true, nil
		}
		return v, false, err
	}
	return Value{}, false, thrown
}

// stopValue is the value a StopIteration carries.
func (r *Runtime) stopValue(pe *PyError) Value {
	if len(pe.Args) > 0 {
		return pe.Args[0]
	}
	if pe.Exc.Kind == model.KExc {
		if args := r.excArgs(mem.Ref(pe.Exc.Payload)); r.tupleLen(mem.Ref(args.Payload)) > 0 {
			return r.tupleAt(mem.Ref(args.Payload), 0)
		}
	}
	return None
}

// awaitFinish turns an awaitable step into what its send() or __next__() returns.
func (r *Runtime) awaitFinish(v Value, fin bool, err error) (Value, error) {
	if err != nil {
		return Value{}, err
	}
	if fin {
		return r.genFinish(v, true, nil)
	}
	return v, nil
}

func asyncGenMethods() {
	tyAsyncGen, tyASend, tyAThrow, tyANext = typeIDs["async_generator"], typeIDs["async_generator_asend"], typeIDs["async_generator_athrow"], typeIDs["anext_awaitable"]
	self := func(r *Runtime, args []Value) (Value, error) { return args[0], nil }
	def("__aiter__", model.KAsyncGen, self)
	def("__anext__", model.KAsyncGen, func(r *Runtime, args []Value) (Value, error) {
		if err := r.agInitHooks(args[0]); err != nil {
			return Value{}, err
		}
		return r.newAGenAwait(model.RecASend, args[0], None)
	})
	def("asend", model.KAsyncGen, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("asend", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		if err := r.agInitHooks(args[0]); err != nil {
			return Value{}, err
		}
		return r.newAGenAwait(model.RecASend, args[0], args[1])
	})
	def("athrow", model.KAsyncGen, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("athrow", args[1:], 1, 3); err != nil {
			return Value{}, err
		}
		if err := r.throwSignature(args[1:], "athrow"); err != nil {
			return Value{}, err
		}
		if err := r.agInitHooks(args[0]); err != nil {
			return Value{}, err
		}
		t, err := r.newTuple(args[1:])
		if err != nil {
			return Value{}, err
		}
		return r.newAGenAwait(model.RecAThrow, args[0], t)
	})
	def("aclose", model.KAsyncGen, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("aclose", args[1:], 0, 0); err != nil {
			return Value{}, err
		}
		if err := r.agInitHooks(args[0]); err != nil {
			return Value{}, err
		}
		return r.newAGenAwait(model.RecAThrow, args[0], None)
	})
	def("__await__", model.KAGenAwait, self)
	def("__iter__", model.KAGenAwait, self)
	def("__next__", model.KAGenAwait, func(r *Runtime, args []Value) (Value, error) {
		return r.awaitFinish(r.agAwaitStep(args[0], None, nil))
	})
	def("send", model.KAGenAwait, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("send", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		return r.awaitFinish(r.agAwaitStep(args[0], args[1], nil))
	})
	def("throw", model.KAGenAwait, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("throw", args[1:], 1, 3); err != nil {
			return Value{}, err
		}
		// async_gen_asend_throw and async_gen_athrow_throw pass to gen_throw.
		if err := r.throwSignature(args[1:], "throw"); err != nil {
			return Value{}, err
		}
		thrown, err := r.throwArgs(args[1:])
		if err != nil {
			return Value{}, err
		}
		return r.awaitFinish(r.agAwaitStep(args[0], None, thrown))
	})
	def("close", model.KAGenAwait, func(r *Runtime, args []Value) (Value, error) {
		ref := mem.Ref(args[0].Payload)
		if r.variant(ref) == model.RecANext {
			if it := r.field(ref, anIter); it.Kind != model.KNone {
				if fn, ok := r.specialAny(it, "close"); ok {
					_, err := r.callSpecial(fn, it)
					return None, err
				}
			}
			return None, nil
		}
		r.setIntField(ref, awState, awClosed)
		return None, nil
	})
	def("aiter", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("aiter", args, 1, 1); err != nil {
			return Value{}, err
		}
		fn, ok := r.specialAny(args[0], "__aiter__")
		if !ok {
			return Value{}, raise("TypeError", "'%s' object is not an async iterable", r.typeName(args[0]))
		}
		it, err := r.callSpecial(fn, args[0])
		if err != nil {
			return Value{}, err
		}
		if _, ok := r.specialAny(it, "__anext__"); !ok {
			return Value{}, raise("TypeError", "aiter() returned not an async iterator of type '%s'", r.typeName(it))
		}
		return it, nil
	})
	def("anext", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("anext", args, 1, 2); err != nil {
			return Value{}, err
		}
		fn, ok := r.specialAny(args[0], "__anext__")
		if !ok {
			return Value{}, raise("TypeError", "'%s' object is not an async iterator", r.typeName(args[0]))
		}
		aw, err := r.callSpecial(fn, args[0])
		if err != nil || len(args) == 1 {
			return aw, err
		}
		ref, err := r.newRecord(model.RecANext, aw, None, args[1])
		if err != nil {
			return Value{}, err
		}
		return r.held(Value{Kind: model.KAGenAwait, Payload: uint64(ref)}), nil
	})
	modFn("sys", "set_asyncgen_hooks", func(r *Runtime, args []Value) (Value, error) {
		return Value{}, raise("TypeError", "set_asyncgen_hooks() takes keyword arguments")
	})
	setKw(len(builtins)-1, "set_asyncgen_hooks", []string{"firstiter", "finalizer"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if len(args) > 2 {
			return Value{}, raise("TypeError", "set_asyncgen_hooks() takes at most 2 arguments (%d given)", len(args))
		}
		hooks := r.cur.agHooks
		names := [2]string{"firstiter", "finalizer"}
		for i := range 2 {
			v, ok := kw[names[i]]
			if i < len(args) {
				v, ok = args[i], true
			}
			if !ok {
				continue
			}
			if v.Kind != model.KNone && !r.isCallable(v) {
				return Value{}, raise("TypeError", "callable %s expected, got %s", names[i], r.typeName(v))
			}
			hooks[i] = v
		}
		for i := range hooks {
			r.recount(r.cur.agHooks[i], hooks[i])
		}
		r.cur.agHooks = hooks
		return None, nil
	})
	modFn("sys", "get_asyncgen_hooks", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("get_asyncgen_hooks", args, 0, 0); err != nil {
			return Value{}, err
		}
		h := r.cur.agHooks
		for i := range h {
			if h[i].Kind == 0 {
				h[i] = None
			}
		}
		t, err := r.structSeqType("builtins", "asyncgen_hooks", []string{"firstiter", "finalizer"})
		if err != nil {
			return Value{}, err
		}
		return r.newStructSeq(t, h[:])
	})
}

// specialAny is a special method of an instance's class or of a builtin value.
func (r *Runtime) specialAny(v Value, name string) (Value, bool) {
	if fn, ok := r.special(v, name); ok {
		return fn, true
	}
	if isInstance(v) {
		return Value{}, false
	}
	return r.builtinSpecial(v, name)
}

// registerAgFinalizer puts g on the list of async generators with a finalizer. The list does not
// keep them alive: a collection that finds one unreachable and unfinished resurrects it and calls
// its finalizer, as CPython's tp_finalize does (finalizePass).
func (r *Runtime) registerAgFinalizer(g Value) error { return r.weakListAdd(&r.agFinList, g) }

// weakList is an untraced list of values in an elements cell, in the order they were added, with
// holes where a collection took one off; n is the next free index.
type weakList struct {
	cell mem.Ref
	n    int
	at   map[mem.Ref]int // each listed object's index, for a death by count to take it off
}

// weakListAdd appends v, compacting the holes out of a full list before growing it.
func (r *Runtime) weakListAdd(l *weakList, v Value) error {
	if l.cell != 0 && l.n == r.tupleLen(l.cell) {
		k := 0
		for i := range l.n {
			if x := r.elemAt(l.cell, i); !x.IsMissing() {
				r.setElemWeak(l.cell, k, x)
				l.at[mem.Ref(x.Payload)] = k
				k++
			}
		}
		for i := k; i < l.n; i++ {
			r.setElemWeak(l.cell, i, value.Hole)
		}
		l.n = k
	}
	if l.cell == 0 || l.n == r.tupleLen(l.cell) {
		size := uint32(max(8, 2*l.n))
		e, err := r.heap.NewStorage(size, size, value.ElemFmtHoley)
		if err != nil {
			return err
		}
		for i := range int(size) {
			x := value.Hole
			if i < l.n {
				x = r.elemAt(l.cell, i)
			}
			r.setElemWeak(mem.Ref(e), i, x)
		}
		l.cell = mem.Ref(e)
	}
	if l.at == nil {
		l.at = map[mem.Ref]int{}
	}
	l.at[mem.Ref(v.Payload)] = l.n
	r.setElemWeak(l.cell, l.n, v)
	l.n++
	r.setRCFlag(v, rcFinalizer)
	return nil
}

// weakListRemove takes v off l, reporting whether it was listed.
func (r *Runtime) weakListRemove(l *weakList, v Value) bool {
	i, ok := l.at[mem.Ref(v.Payload)]
	if !ok {
		return false
	}
	delete(l.at, mem.Ref(v.Payload))
	r.setElemWeak(l.cell, i, value.Hole)
	return true
}

// finalizePass runs between marking and the sweep: each listed async generator left unmarked and
// unfinished, and each instance with a __del__ left unmarked, is taken off its list, marked again
// with all it reaches, and queued for its finalizer.
func (r *Runtime) finalizePass() {
	ag, del := len(r.agDue), len(r.delDue)
	if l := r.agFinList; l.cell != 0 {
		r.m.Mark(l.cell)
		for i := range l.n {
			g := r.elemAt(l.cell, i)
			if g.IsMissing() || r.marked(mem.Ref(g.Payload)) {
				continue
			}
			r.setElemWeak(l.cell, i, value.Hole)
			delete(l.at, mem.Ref(g.Payload))
			r.clearRCFlag(g, rcFinalizer)
			if r.genState(r.genCell(g)) == genDone {
				continue
			}
			r.agDue = append(r.agDue, g)
		}
	}
	if l := r.delFinList; l.cell != 0 {
		r.m.Mark(l.cell)
		for i := range l.n {
			o := r.elemAt(l.cell, i)
			if o.IsMissing() || r.marked(mem.Ref(o.Payload)) {
				continue
			}
			r.setElemWeak(l.cell, i, value.Hole)
			delete(l.at, mem.Ref(o.Payload))
			r.clearRCFlag(o, rcFinalizer)
			r.setRCFlag(o, rcFinalized)
			r.delDue = append(r.delDue, o)
		}
	}
	push := func() {
		for _, v := range r.agDue[ag:] {
			r.tracer.MarkPush(value.NewObject(uint32(v.Payload)))
		}
		for _, v := range r.delDue[del:] {
			r.tracer.MarkPush(value.NewObject(uint32(v.Payload)))
		}
	}
	pre, preWeak := r.zzMarks()
	push()
	r.tracer.Drain()
	r.zzMarkDiff(pre, preWeak, push)
}

// runAgFinalizers calls the finalizers a collection queued, at the safe point that ran it: the
// async generators' and the instances' __del__.
func (r *Runtime) runAgFinalizers() {
	due := r.agDue
	r.agDue = nil
	r.hold(due...)
	for _, g := range due {
		fin := r.field(r.agState(g), agFinalizer)
		if _, err := r.call(fin, []Value{g}); err != nil {
			r.unraisable(fin, err)
		}
	}
	dels := r.delDue
	r.delDue = nil
	r.hold(dels...)
	// Newest first: a wrapper made over an object (a buffered file over its raw file) is finalized
	// before it, as CPython's reference counting frees the outer one first.
	for i := len(dels) - 1; i >= 0; i-- {
		r.callDel(dels[i])
	}
}

// agHasFinalizer is whether async generator g took a finalizer hook at its first iteration.
func (r *Runtime) agHasFinalizer(g Value) bool {
	fin := r.field(r.agState(g), agFinalizer)
	return fin.Kind != model.KNone && fin.Kind != model.KUnbound
}

// genFinalize is a generator's finalizer (_PyGen_Finalize): a coroutine that never started warns
// it was never awaited, an async generator goes to its finalizer hook, and the rest are closed,
// what close raises reported as unraisable.
func (r *Runtime) genFinalize(g Value) {
	switch r.genState(r.genCell(g)) {
	case genDone:
		return
	case genCreated:
		if g.Kind == model.KCoro {
			r.warnUnawaited(g)
		}
	}
	if g.Kind == model.KAsyncGen && r.agHasFinalizer(g) {
		fin := r.field(r.agState(g), agFinalizer)
		if _, err := r.call(fin, []Value{g}); err != nil {
			r.unraisable(fin, err)
		}
		return
	}
	if err := r.genClose(g); err != nil {
		r.unraisable(g, err)
	}
}

// callDel runs an instance's __del__, reporting what it raises as unraisable, as CPython does; a
// generator's finalizer.
func (r *Runtime) callDel(o Value) {
	if isGenLike(o) || o.Kind == model.KAsyncGen {
		r.genFinalize(o)
		return
	}
	fn, ok := r.special(o, "__del__")
	if !ok {
		return
	}
	if _, err := r.callSpecial(fn, o); err != nil {
		r.unraisable(fn, err)
	}
}

// finalizeAll runs the __del__ of every instance still waiting for one at shutdown. CPython's
// order comes from clearing the program's globals in the order they were bound, an object being
// finalized when its last reference goes: so the values the globals hold go first, in that order,
// then what those containers hold, then the rest, newest first (an outer object before what it
// wraps).
func (r *Runtime) finalizeAll() {
	for r.delFinList.cell != 0 {
		l := r.delFinList
		r.delFinList = weakList{}
		pending := map[Value]bool{}
		var all []Value
		for i := range l.n {
			if o := r.elemAt(l.cell, i); !o.IsMissing() {
				pending[o] = true
				all = append(all, o)
			}
		}
		r.hold(all...)
		var order []Value
		visit := func(v Value) {
			if pending[v] {
				order = append(order, v)
				delete(pending, v)
			}
		}
		if _, vals, err := r.globalItems(); err == nil {
			for _, v := range vals {
				visit(v)
			}
			for _, v := range vals {
				switch v.Kind {
				case model.KList:
					// A list or tuple lets its items go last first.
					for i := r.listLen(mem.Ref(v.Payload)) - 1; i >= 0; i-- {
						visit(r.listAt(mem.Ref(v.Payload), i))
					}
				case model.KTuple:
					xs := r.tupleItems(v)
					for i := len(xs) - 1; i >= 0; i-- {
						visit(xs[i])
					}
				case model.KDict:
					_, xs := r.dictRecords(mem.Ref(v.Payload))
					for _, x := range xs {
						visit(x)
					}
				}
			}
		}
		for i := len(all) - 1; i >= 0; i-- {
			visit(all[i])
		}
		for _, o := range order {
			r.callDel(o)
		}
	}
}
