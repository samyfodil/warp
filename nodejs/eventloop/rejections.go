package eventloop

import (
	"errors"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// Node's lib/internal/process/promises.js. The VM's promise reject callback is its
// promiseRejectHandler, called from inside the operation that rejects a promise with no handler,
// adds a handler to one reported, or calls a resolving function of a resolved promise.
// processPromiseRejections, at the end of a checkpoint, reports the rejections as
// --unhandled-rejections says. Each function runs in the frame its JS would show.

const rejectionsScript = "node:internal/process/promises"

// The private slots of a promise whose rejection waits in rejections.pending (node's PromiseInfo):
// its reason, and process.domain and the async context frame when it was rejected. Once it is
// reported, warnedKey holds its rejection id until a handler comes (node's maybeUnhandledPromises),
// and dies with it as a WeakMap entry does.
var (
	reasonKey = js.NewPrivate("unhandled rejection reason")
	domainKey = js.NewPrivate("unhandled rejection domain")
	frameKey  = js.NewPrivate("unhandled rejection context frame")
	warnedKey = js.NewPrivate("unhandled rejection id")
)

// rejectionMode is the handler --unhandled-rejections picks (getUnhandledRejectionsMode).
type rejectionMode uint8

const (
	modeUnset rejectionMode = iota
	modeThrow
	modeStrict
	modeWarn
	modeNone
	modeWarnWithErrorCode
)

func rejectionModeOf(option string) rejectionMode {
	switch option {
	case "none":
		return modeNone
	case "warn":
		return modeWarn
	case "strict":
		return modeStrict
	case "warn-with-error-code":
		return modeWarnWithErrorCode
	}
	return modeThrow
}

// The strings the module uses, made once.
const (
	sUnhandledRejection = iota
	sRejectionHandled
	sMultipleResolves
	sReject
	sResolve
	sError
	sWarningName
	sStack
	sDeprecated
	sDeprecationCode
	nRejectionStrings
)

var rejectionStrings = [nRejectionStrings]string{
	sUnhandledRejection: "unhandledRejection",
	sRejectionHandled:   "rejectionHandled",
	sMultipleResolves:   "multipleResolves",
	sReject:             "reject",
	sResolve:            "resolve",
	sError:              "error",
	sWarningName:        "UnhandledPromiseRejectionWarning",
	sStack:              "stack",
	sDeprecated:         "The multipleResolves event has been deprecated.",
	sDeprecationCode:    "DEP0160",
}

type rejectionSite struct {
	name      string
	line, col int
	construct bool
}

type rejections struct {
	// pendingUnhandledRejections: a Map of each promise rejected with no handler to its rejection id,
	// replaced by a new one whenever processPromiseRejections takes it.
	pending js.Value
	// asyncHandledRejections: a Map of each promise handled after its rejection was reported to its
	// PromiseRejectionHandledWarning.
	asyncHandled js.Value
	lastID       int
	mode         rejectionMode
	// hasMultipleResolvesListener, true until process says otherwise.
	multipleResolves bool
	// primordials.Error, and the classes UnhandledPromiseRejection, UnhandledPromiseRejectionWarning
	// and PromiseRejectionHandledWarning.
	errorCtor, rejectionClass, warningClass, handledClass js.Value
	// The functions process.nextTick gets for a 'multipleResolves' event, whose data is
	// [promise, value], and multipleResolvesDeprecate.
	rejectTick, resolveTick *js.FunctionTemplate
	deprecate               js.Value
	strs                    [nRejectionStrings]js.Value
	sites                   map[rejectionSite]js.FrameSite
}

func (loop *EventLoop) str(i int) (js.Value, error) {
	rj := &loop.rejections
	if !rj.strs[i].IsString() {
		v, err := loop.vm.ToValue(rejectionStrings[i])
		if err != nil {
			return js.Value{}, err
		}
		rj.strs[i] = v.Keep()
	}
	return rj.strs[i], nil
}

func (loop *EventLoop) rsite(name string, line, col int) js.FrameSite {
	return loop.rejectionSiteOf(rejectionSite{name: name, line: line, col: col})
}

func (loop *EventLoop) rcsite(name string, line, col int) js.FrameSite {
	return loop.rejectionSiteOf(rejectionSite{name: name, line: line, col: col, construct: true})
}

func (loop *EventLoop) rejectionSiteOf(k rejectionSite) js.FrameSite {
	rj := &loop.rejections
	s, ok := rj.sites[k]
	if !ok {
		if rj.sites == nil {
			rj.sites = map[rejectionSite]js.FrameSite{}
		}
		if k.construct {
			s = loop.vm.ConstructFrameSite(k.name, rejectionsScript, k.line, k.col)
		} else {
			s = loop.vm.FrameSite(k.name, rejectionsScript, k.line, k.col)
		}
		rj.sites[k] = s
	}
	return s
}

// rin runs fn in the frame of promises.js's function name at line:col, called with no receiver.
func (loop *EventLoop) rin(name string, line, col int, fn func() error) error {
	return loop.vm.InFrame(loop.rsite(name, line, col), js.Value{}, fn)
}

// rto moves the running frame, name's, to line:col.
func (loop *EventLoop) rto(name string, line, col int) {
	loop.vm.MoveFrame(loop.rsite(name, line, col))
}

// listenForRejections makes promiseRejectHandler the VM's promise reject callback.
func (loop *EventLoop) listenForRejections() error {
	loop.rejections.multipleResolves = true
	return loop.vm.SetPromiseRejectCallback(loop.promiseRejectHandler)
}

// ListenForRejections is what promises.js does to process as it loads: hasMultipleResolvesListener
// follows process's 'multipleResolves' listeners from here on, by a 'newListener' and a
// 'removeListener' listener.
func (loop *EventLoop) ListenForRejections(process js.Value) error {
	r := loop.vm
	rj := &loop.rejections
	on, err := process.Get("on")
	if err != nil || !on.ToBoolean() {
		return err
	}
	event, err := loop.str(sMultipleResolves)
	if err != nil {
		return err
	}
	count := func(process js.Value) (bool, error) {
		fn, err := process.Get("listenerCount")
		if err != nil {
			return false, err
		}
		n, err := r.Call(fn, process, event)
		if err != nil {
			return false, err
		}
		return !n.StrictEquals(r.Number(0)), nil
	}
	if rj.multipleResolves, err = count(process); err != nil {
		return err
	}
	added, err := r.NewScopedMethod("", 1, func(c js.FunctionCall) (js.Value, error) {
		if c.Argument(0).EqualsString(rejectionStrings[sMultipleResolves]) {
			rj.multipleResolves = true
		}
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	removed, err := r.NewScopedMethod("", 1, func(c js.FunctionCall) (js.Value, error) {
		if !c.Argument(0).EqualsString(rejectionStrings[sMultipleResolves]) {
			return js.Value{}, nil
		}
		return js.Value{}, r.InFrame(loop.rsite("", 62, 45), c.This, func() (err error) {
			rj.multipleResolves, err = count(loop.process)
			return err
		})
	})
	if err != nil {
		return err
	}
	for _, l := range []struct {
		event    string
		listener js.Value
	}{{"newListener", added}, {"removeListener", removed}} {
		on, err := process.Get("on")
		if err != nil {
			return err
		}
		name, err := r.ToValue(l.event)
		if err != nil {
			return err
		}
		if _, err := r.Call(on, process, name, l.listener); err != nil {
			return err
		}
	}
	return nil
}

// promiseRejectHandler is promiseRejectHandler(type, promise, reason). An exception it throws goes
// to stderr, as node's PromiseRejectCallback prints it, and the operation goes on.
func (loop *EventLoop) promiseRejectHandler(event js.PromiseRejectEvent, promise, v js.Value) error {
	rj := &loop.rejections
	if rj.mode == modeUnset {
		rj.mode = rejectionModeOf(builtin.OptionString(loop.vm, "--unhandled-rejections"))
	}
	var err error
	switch event {
	case js.PromiseRejectWithNoHandler:
		err = loop.unhandledRejection(promise, v)
	case js.PromiseHandlerAddedAfterReject:
		err = loop.handledRejection(promise)
	case js.PromiseRejectAfterResolved:
		if rj.multipleResolves {
			err = loop.rin("promiseRejectHandler", 196, 9, func() error {
				return loop.resolveError(promise, v, rj.rejectTick, "resolveErrorReject", 237, sReject)
			})
		}
	case js.PromiseResolveAfterResolved:
		if rj.multipleResolves {
			err = loop.rin("promiseRejectHandler", 201, 9, func() error {
				return loop.resolveError(promise, v, rj.resolveTick, "resolveErrorResolve", 220, sResolve)
			})
		}
	}
	var ex *js.Exception
	if err != nil && errors.As(err, &ex) {
		loop.printRejectCallbackException(ex.Value())
		return nil
	}
	return err
}

// printRejectCallbackException is node's report of what the promise reject callback threw:
// PrintCaughtException after its header.
func (loop *EventLoop) printRejectCallbackException(exc js.Value) {
	text := "Exception in PromiseRejectCallback:\n"
	if site := loop.throwSite(exc, false); site.ok {
		text += builtin.ThrowSource(loop.vm, site.ThrowSite)
	}
	text += "\n" + loop.vm.NoSideEffectsToString(exc) + "\n\n"
	loop.stderr.Write(builtin.CStdio(text))
}

// unhandledRejection is unhandledRejection(promise, reason).
func (loop *EventLoop) unhandledRejection(promise, reason js.Value) error {
	r := loop.vm
	rj := &loop.rejections
	rj.lastID++
	id := r.Number(float64(rj.lastID))
	var domain js.Value
	if loop.process.IsObject() {
		err := loop.rin("promiseRejectHandler", 189, 7, func() error {
			return loop.rin("unhandledRejection", 264, 21, func() (err error) {
				domain, err = loop.process.Get("domain")
				return err
			})
		})
		if err != nil {
			return err
		}
	}
	frame, err := loop.contextFrame()
	if err != nil {
		return err
	}
	if !rj.pending.IsObject() {
		m, err := r.NewMap()
		if err != nil {
			return err
		}
		rj.pending = m.Keep()
	}
	if err := rj.pending.MapSet(promise, id); err != nil {
		return err
	}
	for _, kv := range [...]struct {
		key js.Private
		v   js.Value
	}{{reasonKey, reason}, {domainKey, domain}, {frameKey, frame}} {
		if err := promise.SetPrivate(kv.key, kv.v); err != nil {
			return err
		}
	}
	loop.hasRejectionToWarn = true
	return nil
}

// contextFrame is AsyncContextFrame.current().
func (loop *EventLoop) contextFrame() (js.Value, error) {
	if !builtin.OptionBool(loop.vm, "--experimental-async-context-frame") {
		return js.Value{}, nil
	}
	return loop.vm.ContinuationData()
}

// setContextFrame is AsyncContextFrame.set(frame).
func (loop *EventLoop) setContextFrame(frame js.Value) {
	if builtin.OptionBool(loop.vm, "--experimental-async-context-frame") {
		loop.vm.SetContinuationData(frame)
	}
}

// forget drops what promise's slots hold of its rejection.
func forget(promise js.Value) error {
	for _, k := range [...]js.Private{reasonKey, domainKey, frameKey} {
		if err := promise.SetPrivate(k, js.Value{}); err != nil {
			return err
		}
	}
	return nil
}

// handledRejection is handledRejection(promise).
func (loop *EventLoop) handledRejection(promise js.Value) error {
	r := loop.vm
	rj := &loop.rejections
	if rj.pending.IsObject() {
		deleted, err := rj.pending.MapDelete(promise)
		if err != nil || deleted {
			if err == nil {
				err = forget(promise)
			}
			return err
		}
	}
	id, ok := promise.GetPrivateNumber(warnedKey)
	if !ok {
		return nil
	}
	if err := promise.SetPrivate(warnedKey, js.Value{}); err != nil {
		return err
	}
	var warning js.Value
	err := loop.rin("promiseRejectHandler", 192, 7, func() error {
		return loop.rin("handledRejection", 283, 23, func() error {
			cls, err := loop.rejectionClass(&rj.handledClass)
			if err != nil {
				return err
			}
			warning, err = r.New(cls, r.Number(id))
			return err
		})
	})
	if err != nil {
		return err
	}
	if !rj.asyncHandled.IsObject() {
		m, err := r.NewMap()
		if err != nil {
			return err
		}
		rj.asyncHandled = m.Keep()
	}
	if err := rj.asyncHandled.MapSet(promise, warning); err != nil {
		return err
	}
	loop.hasRejectionToWarn = true
	return nil
}

// resolveError is resolveErrorReject or resolveErrorResolve (fn, whose process.nextTick call is at
// line:11): the 'multipleResolves' event, from a tick.
func (loop *EventLoop) resolveError(promise, v js.Value, tick *js.FunctionTemplate, fn string, line, kind int) error {
	r := loop.vm
	if !loop.process.IsObject() {
		return nil
	}
	if tick == nil {
		var err error
		if tick, err = loop.multipleResolvesTick(kind); err != nil {
			return err
		}
	}
	data, err := r.NewArray(promise, v)
	if err != nil {
		return err
	}
	cb, err := tick.New(data)
	if err != nil {
		return err
	}
	return loop.rin(fn, line, 11, func() error {
		nextTick, err := loop.process.Get("nextTick")
		if err != nil {
			return err
		}
		_, err = r.Call(nextTick, loop.process, cb)
		return err
	})
}

// multipleResolvesTick makes the template of the arrow resolveErrorReject (kind sReject) or
// resolveErrorResolve gives process.nextTick: process.emit('multipleResolves', kind, promise, value),
// then, when a listener heard it, multipleResolvesDeprecate().
func (loop *EventLoop) multipleResolvesTick(kind int) (*js.FunctionTemplate, error) {
	r := loop.vm
	rj := &loop.rejections
	emitLine, deprecateLine, slot := 238, 239, &rj.rejectTick
	if kind == sResolve {
		emitLine, deprecateLine, slot = 223, 225, &rj.resolveTick
	}
	t, err := r.NewFunctionTemplate("", 0, func(c js.FunctionCall) (js.Value, error) {
		promise, err := c.Data.GetIndex(0)
		if err != nil {
			return js.Value{}, err
		}
		v, err := c.Data.GetIndex(1)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, loop.rin("", emitLine, 17, func() error {
			event, err := loop.str(sMultipleResolves)
			if err != nil {
				return err
			}
			k, err := loop.str(kind)
			if err != nil {
				return err
			}
			heard, err := loop.emitProcess(event, k, promise, v)
			if err != nil || !heard {
				return err
			}
			loop.rto("", deprecateLine, 7)
			deprecate, err := loop.multipleResolvesDeprecate()
			if err != nil {
				return err
			}
			_, err = r.Call(deprecate, js.Value{})
			return err
		})
	})
	if err != nil {
		return nil, err
	}
	*slot = t
	return t, nil
}

// multipleResolvesDeprecate is deprecate(() => {}, 'The multipleResolves event has been
// deprecated.', 'DEP0160').
func (loop *EventLoop) multipleResolvesDeprecate() (js.Value, error) {
	rj := &loop.rejections
	if rj.deprecate.IsFunction() {
		return rj.deprecate, nil
	}
	r := loop.vm
	noop, err := r.NewScopedMethod("", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return js.Value{}, err
	}
	msg, err := loop.str(sDeprecated)
	if err != nil {
		return js.Value{}, err
	}
	code, err := loop.str(sDeprecationCode)
	if err != nil {
		return js.Value{}, err
	}
	fn, err := util.Deprecate(r, noop, msg, code)
	if err != nil {
		return js.Value{}, err
	}
	rj.deprecate = fn.Keep()
	return rj.deprecate, nil
}

// rejectionClass is the class *slot holds, made the first time: UnhandledPromiseRejection,
// UnhandledPromiseRejectionWarning or PromiseRejectionHandledWarning, each extending
// primordials.Error.
func (loop *EventLoop) rejectionClass(slot *js.Value) (js.Value, error) {
	if slot.IsFunction() {
		return *slot, nil
	}
	r := loop.vm
	rj := &loop.rejections
	if !rj.errorCtor.IsFunction() {
		p, err := builtin.Primordials(r)
		if err != nil {
			return js.Value{}, err
		}
		e, err := p.Get("Error")
		if err != nil {
			return js.Value{}, err
		}
		rj.errorCtor = e.Keep()
	}
	var name string
	var init func(c js.FunctionCall) (js.Value, error)
	switch slot {
	case &rj.rejectionClass:
		name, init = "UnhandledPromiseRejection", loop.newUnhandledPromiseRejection
	case &rj.warningClass:
		name, init = "UnhandledPromiseRejectionWarning", loop.newUnhandledPromiseRejectionWarning
	default:
		name, init = "PromiseRejectionHandledWarning", loop.newPromiseRejectionHandledWarning
	}
	cls, err := goutil.Subclass(r, name, 1, rj.errorCtor, r.NewScopedFunction, init)
	if err != nil {
		return js.Value{}, err
	}
	*slot = cls.Keep()
	return *slot, nil
}

// fields defines an error's class fields, as name = value pairs.
func (loop *EventLoop) fields(e js.Value, kv ...string) error {
	for i := 0; i+1 < len(kv); i += 2 {
		v, err := loop.vm.ToValue(kv[i+1])
		if err != nil {
			return err
		}
		if err := e.DefineDataProperty(kv[i], v, true, true, true); err != nil {
			return err
		}
	}
	return nil
}

// newUnhandledPromiseRejection is new UnhandledPromiseRejection(reason).
func (loop *EventLoop) newUnhandledPromiseRejection(c js.FunctionCall) (js.Value, error) {
	const name = "UnhandledPromiseRejection"
	r := loop.vm
	rj := &loop.rejections
	var e js.Value
	err := r.InFrameOf(loop.rcsite(name, 78, 5), js.Value{}, rj.rejectionClass, func() error {
		msg, err := r.BuildString(func(b *js.StringBuilder) error {
			b.WriteString("This error originated either by throwing inside of an async function without a catch block, " +
				"or by rejecting a promise which was not handled with .catch(). The promise rejected with the reason \"")
			b.WriteString(r.NoSideEffectsToString(c.Argument(0)))
			return b.WriteString("\".")
		})
		if err != nil {
			return err
		}
		if e, err = r.Construct(rj.errorCtor, c.NewTarget, msg); err != nil {
			return err
		}
		return loop.fields(e, "code", "ERR_UNHANDLED_REJECTION", "name", name)
	})
	return e, err
}

// newUnhandledPromiseRejectionWarning is new UnhandledPromiseRejectionWarning(uid), which makes
// its error with no stack trace when it may: emitUnhandledRejectionWarning gives it the reason's.
func (loop *EventLoop) newUnhandledPromiseRejectionWarning(c js.FunctionCall) (js.Value, error) {
	const name = "UnhandledPromiseRejectionWarning"
	r := loop.vm
	rj := &loop.rejections
	var e js.Value
	err := r.InFrameOf(loop.rcsite(name, 102, 9), js.Value{}, rj.warningClass, func() error {
		uid, err := r.ToStringValue(c.Argument(0))
		if err != nil {
			return err
		}
		msg, err := r.BuildString(func(b *js.StringBuilder) error {
			b.WriteString("Unhandled promise rejection. This error originated either by throwing inside of an async " +
				"function without a catch block, or by rejecting a promise which was not handled with .catch(). To " +
				"terminate the node process on unhandled promise rejection, use the CLI flag " +
				"`--unhandled-rejections=strict` (see https://nodejs.org/api/cli.html#cli_unhandled_rejections_mode). " +
				"(rejection id: ")
			b.WriteValue(uid)
			return b.WriteString(")")
		})
		if err != nil {
			return err
		}
		writable, err := util.ErrorStackTraceLimitWritable(r)
		if err != nil {
			return err
		}
		construct := func(line int) (err error) {
			r.MoveFrame(loop.rcsite(name, line, 7))
			if e, err = r.Construct(rj.errorCtor, c.NewTarget, msg); err != nil {
				return err
			}
			return loop.fields(e, "name", name)
		}
		if !writable {
			return construct(108)
		}
		r.MoveFrame(loop.rcsite(name, 103, 37))
		limit, err := rj.errorCtor.Get("stackTraceLimit")
		if err != nil {
			return err
		}
		r.MoveFrame(loop.rcsite(name, 104, 29))
		if err := rj.errorCtor.Set("stackTraceLimit", r.Number(0)); err != nil {
			return err
		}
		if err := construct(105); err != nil {
			return err
		}
		r.MoveFrame(loop.rcsite(name, 106, 29))
		return rj.errorCtor.Set("stackTraceLimit", limit)
	})
	return e, err
}

// newPromiseRejectionHandledWarning is new PromiseRejectionHandledWarning(uid).
func (loop *EventLoop) newPromiseRejectionHandledWarning(c js.FunctionCall) (js.Value, error) {
	const name = "PromiseRejectionHandledWarning"
	r := loop.vm
	rj := &loop.rejections
	uid := c.Argument(0)
	var e js.Value
	err := r.InFrameOf(loop.rcsite(name, 120, 5), js.Value{}, rj.handledClass, func() error {
		text, err := r.ToStringValue(uid)
		if err != nil {
			return err
		}
		msg, err := r.BuildString(func(b *js.StringBuilder) error {
			b.WriteString("Promise rejection was handled asynchronously (rejection id: ")
			b.WriteValue(text)
			return b.WriteString(")")
		})
		if err != nil {
			return err
		}
		if e, err = r.Construct(rj.errorCtor, c.NewTarget, msg); err != nil {
			return err
		}
		if err := loop.fields(e, "name", name); err != nil {
			return err
		}
		r.MoveFrame(loop.rcsite(name, 121, 13))
		return e.Set("id", uid)
	})
	return e, err
}

// processPromiseRejections reports whether it may have queued ticks or microtasks, or left
// rejections to report.
func (loop *EventLoop) processPromiseRejections() (more bool, err error) {
	err = loop.vm.HandleScope(func() error {
		return loop.rin("processPromiseRejections", 444, 18, func() (err error) {
			more, err = loop.reportRejections()
			return err
		})
	})
	return more, err
}

func (loop *EventLoop) reportRejections() (bool, error) {
	r := loop.vm
	rj := &loop.rejections
	more := false
	if rj.asyncHandled.IsObject() {
		n, err := rj.asyncHandled.Size()
		if err != nil {
			return false, err
		}
		more = n > 0
		for {
			promise, warning, _, ok, err := rj.asyncHandled.MapEntryAt(0)
			if err != nil || !ok {
				if err != nil {
					return false, err
				}
				break
			}
			if _, err := rj.asyncHandled.MapDelete(promise); err != nil {
				return false, err
			}
			if !loop.process.IsObject() {
				continue
			}
			loop.rto("processPromiseRejections", 444, 18)
			event, err := loop.str(sRejectionHandled)
			if err != nil {
				return false, err
			}
			heard, err := loop.emitProcess(event, promise)
			if err != nil {
				return false, err
			}
			if !heard {
				loop.rto("processPromiseRejections", 445, 15)
				if _, err := loop.callProcess("emitWarning", warning); err != nil {
					return false, err
				}
			}
		}
	}
	pending := rj.pending
	if !pending.IsObject() {
		return more, nil
	}
	if n, err := pending.Size(); err != nil || n == 0 {
		return more, err
	}
	m, err := r.NewMap()
	if err != nil {
		return false, err
	}
	rj.pending = m.Keep()
	needPop := true
	for i := 0; ; {
		promise, id, next, ok, err := pending.MapEntryAt(i)
		if err != nil {
			return false, err
		}
		if !ok {
			break
		}
		i = next
		if needPop, err = loop.reportRejection(promise, id, needPop); err != nil {
			return false, err
		}
		more = true
	}
	n, err := rj.pending.Size()
	return more || n > 0, err
}

// reportRejection is one turn of processPromiseRejections's loop over the pending rejections:
// promise's reported by the mode in its context. needPop is the loop's, which a mode that throws
// leaves as it was.
func (loop *EventLoop) reportRejection(promise, id js.Value, needPop bool) (bool, error) {
	r := loop.vm
	if err := promise.SetPrivate(warnedKey, id); err != nil {
		return needPop, err
	}
	var info [3]js.Value
	for i, k := range [...]js.Private{reasonKey, domainKey, frameKey} {
		v, err := promise.GetPrivate(k)
		if err != nil {
			return needPop, err
		}
		info[i] = v
	}
	if err := forget(promise); err != nil {
		return needPop, err
	}
	reason, domain, frame := info[0], info[1], info[2]
	var asyncID, triggerID js.Value
	if loop.async != nil {
		var err error
		if asyncID, triggerID, err = loop.async.promiseIDs(promise); err != nil {
			return needPop, err
		}
	}
	hasID := !asyncID.IsUndefined()
	if hasID {
		loop.rto("processPromiseRejections", 465, 7)
		if err := loop.async.push(r, number0(asyncID), number0(triggerID), promise); err != nil {
			return needPop, err
		}
	}
	prior, err := loop.contextFrame()
	if err != nil {
		return needPop, err
	}
	loop.setContextFrame(frame)
	loop.rto("processPromiseRejections", 475, 17)
	p := pendingRejection{promise: promise, reason: reason, domain: domain, id: id, hasAsyncID: hasID}
	popped, err := loop.rejectionsMode(p)
	if err == nil {
		needPop = popped
	}
	loop.setContextFrame(prior)
	if needPop && hasID {
		loop.rto("processPromiseRejections", 480, 7)
		n, nerr := asyncID.ToNumber()
		if nerr == nil {
			_, nerr = loop.popScript(loop.async, n)
		}
		if err == nil {
			err = nerr
		}
	}
	return needPop, err
}

// number0 is v as a number, NaN for undefined, as a Float64Array stores it.
func number0(v js.Value) float64 {
	n, _ := v.ToNumber()
	return n
}

// pendingRejection is a promise being reported and its PromiseInfo.
type pendingRejection struct {
	promise, reason, domain, id js.Value
	hasAsyncID                  bool
}

// rejectionsMode is unhandledRejectionsMode(promise, promiseInfo, promiseAsyncId): whether the
// async context it ran in is still to be popped.
func (loop *EventLoop) rejectionsMode(p pendingRejection) (needPop bool, err error) {
	switch loop.rejections.mode {
	case modeStrict:
		err = loop.rin("strictUnhandledRejectionsMode", 342, 15, func() error { return loop.strictMode(p) })
		return true, err
	case modeNone:
		err = loop.rin("ignoreUnhandledRejectionsMode", 364, 3, func() error {
			_, err := loop.emitUnhandledRejection(p)
			return err
		})
		return true, err
	case modeWarn:
		err = loop.rin("alwaysWarnUnhandledRejectionsMode", 374, 3, func() error {
			if _, err := loop.emitUnhandledRejection(p); err != nil {
				return err
			}
			loop.rto("alwaysWarnUnhandledRejectionsMode", 375, 3)
			return loop.emitUnhandledRejectionWarning(p)
		})
		return true, err
	case modeWarnWithErrorCode:
		err = loop.rin("warnWithErrorCodeUnhandledRejectionsMode", 407, 19, func() error {
			handled, err := loop.emitUnhandledRejection(p)
			if err != nil || handled {
				return err
			}
			loop.rto("warnWithErrorCodeUnhandledRejectionsMode", 409, 5)
			if err := loop.emitUnhandledRejectionWarning(p); err != nil {
				return err
			}
			loop.rto("warnWithErrorCodeUnhandledRejectionsMode", 410, 22)
			return loop.process.Set("exitCode", loop.vm.Number(1))
		})
		return true, err
	}
	needPop = true
	err = loop.rin("throwUnhandledRejectionsMode", 388, 19, func() error {
		handled, err := loop.emitUnhandledRejection(p)
		if err != nil || handled {
			return err
		}
		e, err := loop.uncaughtRejection(p.reason, "throwUnhandledRejectionsMode", 390, 17, 392, 7)
		if err != nil {
			return err
		}
		loop.rto("throwUnhandledRejectionsMode", 394, 5)
		needPop = false
		return loop.TriggerUncaughtException(e, true)
	})
	return needPop, err
}

// strictMode is strictUnhandledRejectionsMode's body.
func (loop *EventLoop) strictMode(p pendingRejection) error {
	const fn = "strictUnhandledRejectionsMode"
	e, err := loop.uncaughtRejection(p.reason, fn, 342, 15, 343, 14)
	if err != nil {
		return err
	}
	loop.rto(fn, 345, 3)
	if err := loop.TriggerUncaughtException(e, true); err != nil {
		return err
	}
	if !p.hasAsyncID {
		loop.rto(fn, 347, 5)
		h, err := loop.hooks()
		if err != nil {
			return err
		}
		id, trigger, err := h.promiseIDs(p.promise)
		if err != nil {
			return err
		}
		if err := h.push(loop.vm, number0(id), number0(trigger), p.promise); err != nil {
			return err
		}
	}
	loop.rto(fn, 353, 19)
	handled, err := loop.emitUnhandledRejection(p)
	if err != nil || handled {
		return err
	}
	loop.rto(fn, 354, 17)
	return loop.emitUnhandledRejectionWarning(p)
}

// uncaughtRejection is `isErrorLike(reason) ? reason : new UnhandledPromiseRejection(reason)` in
// fn, with the two calls at the lines and columns given.
func (loop *EventLoop) uncaughtRejection(reason js.Value, fn string, likeLine, likeCol, newLine, newCol int) (js.Value, error) {
	loop.rto(fn, likeLine, likeCol)
	like, err := loop.isErrorLike(reason)
	if err != nil || like {
		return reason, err
	}
	loop.rto(fn, newLine, newCol)
	cls, err := loop.rejectionClass(&loop.rejections.rejectionClass)
	if err != nil {
		return js.Value{}, err
	}
	return loop.vm.New(cls, reason)
}

// emitUnhandledRejection is emitUnhandledRejection(promise, promiseInfo): whether a listener
// heard it.
func (loop *EventLoop) emitUnhandledRejection(p pendingRejection) (heard bool, err error) {
	r := loop.vm
	if p.domain.ToBoolean() {
		err = loop.rin("emitUnhandledRejection", 251, 24, func() error {
			emit, err := p.domain.Get("emit")
			if err != nil {
				return err
			}
			event, err := loop.str(sError)
			if err != nil {
				return err
			}
			res, err := r.Call(emit, p.domain, event, p.reason)
			heard = res.ToBoolean()
			return err
		})
		return heard, err
	}
	if !loop.process.IsObject() {
		return false, nil
	}
	err = loop.rin("emitUnhandledRejection", 252, 13, func() error {
		event, err := loop.str(sUnhandledRejection)
		if err != nil {
			return err
		}
		heard, err = loop.emitProcess(event, p.reason, p.promise)
		return err
	})
	return heard, err
}

// emitUnhandledRejectionWarning is emitUnhandledRejectionWarning(promiseInfo).
func (loop *EventLoop) emitUnhandledRejectionWarning(p pendingRejection) error {
	const fn = "emitUnhandledRejectionWarning"
	r := loop.vm
	return loop.rin(fn, 296, 19, func() error {
		cls, err := loop.rejectionClass(&loop.rejections.warningClass)
		if err != nil {
			return err
		}
		warning, err := r.New(cls, p.id)
		if err != nil {
			return err
		}
		name, err := loop.str(sWarningName)
		if err != nil {
			return err
		}
		describe := func(line int) error {
			desc, err := r.ToValue(r.NoSideEffectsToString(p.reason))
			if err != nil {
				return err
			}
			loop.rto(fn, line, 15)
			_, err = loop.callProcess("emitWarning", desc, name)
			return err
		}
		err = func() error {
			loop.rto(fn, 299, 9)
			like, err := loop.isErrorLike(p.reason)
			if err != nil {
				return err
			}
			if !like {
				return describe(303)
			}
			stackKey, err := loop.str(sStack)
			if err != nil {
				return err
			}
			loop.rto(fn, 300, 30)
			stack, err := p.reason.GetKey(stackKey)
			if err != nil {
				return err
			}
			if err := warning.Set("stack", stack); err != nil {
				return err
			}
			loop.rto(fn, 301, 34)
			if stack, err = p.reason.GetKey(stackKey); err != nil {
				return err
			}
			loop.rto(fn, 301, 15)
			_, err = loop.callProcess("emitWarning", stack, name)
			return err
		}()
		var ex *js.Exception
		if err != nil {
			if !errors.As(err, &ex) {
				return err
			}
			if err := describe(308); err != nil && !errors.As(err, &ex) {
				return err
			}
		}
		loop.rto(fn, 315, 11)
		_, err = loop.callProcess("emitWarning", warning)
		return err
	})
}

// isErrorLike is isErrorLike(obj): an object, not a function, with its own stack.
func (loop *EventLoop) isErrorLike(v js.Value) (bool, error) {
	if v.TypeOf() != "object" || v.IsNull() {
		return false, nil
	}
	key, err := loop.str(sStack)
	if err != nil {
		return false, err
	}
	var own bool
	err = loop.rin("isErrorLike", 175, 10, func() (err error) {
		_, own, err = v.OwnPropertyDescriptor(key)
		return err
	})
	return own, err
}

// emitProcess is process.emit(event, args...), whether a listener heard it.
func (loop *EventLoop) emitProcess(event js.Value, args ...js.Value) (bool, error) {
	res, err := loop.callProcess("emit", append([]js.Value{event}, args...)...)
	return res.ToBoolean(), err
}

func (loop *EventLoop) callProcess(method string, args ...js.Value) (js.Value, error) {
	fn, err := loop.process.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return fn.Call(loop.process, args...)
}
