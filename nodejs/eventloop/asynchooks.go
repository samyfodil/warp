package eventloop

import (
	"errors"
	"slices"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/async_hooks (lib/internal/async_hooks.js) in Go: the hooks AsyncHook enabled and the
// functions that run them, which node's C++ calls (the native ones) and its lib (the script ones),
// over AsyncHooks' fields and id stack (asyncwrap.go). The hooks live in Go, so getHookArrays answers
// a copy of them.

func init() {
	builtin.RegisterInternal("internal/async_hooks", loadInternalAsyncHooks)
}

// hookNames are AsyncHook's callbacks, by their fields (kInit to kPromiseResolve).
var hookNames = [kTotals]string{"init", "before", "after", "destroy", "promiseResolve"}

// jsHooks is internal/async_hooks' state.
type jsHooks struct {
	// active are the enabled hooks (active_hooks.array). While their callbacks run (depth > 0),
	// enable and disable change the copies tmp and tmpFields (tmpSet), which become the hooks once
	// the outermost run returns. tmpTotals is tmp_fields[kTotals], which node's copy leaves unset
	// (tmpHasTotals false).
	active       []js.Value
	depth        int
	tmp          []js.Value
	tmpSet       bool
	tmpFields    [kTotals]float64
	tmpTotals    float64
	tmpHasTotals bool

	syms                         [kTotals]js.Value // Symbol('init') to Symbol('promiseResolve')
	noPromiseHook                js.Value          // kNoPromiseHook
	asyncID, triggerID, resource js.Value          // internalBinding('symbols')'s
	topLevel                     js.Value          // topLevelResource
	domain                       js.Value          // what useDomainTrampoline set
	promiseType                  js.Value          // 'PROMISE'
	null                         js.Value
	exports                      js.Value

	wantPromiseHook bool
	stopPromiseHook func() error
	promiseFns      [numPromiseFns]js.Value
	stopIfUnwanted  js.Value // disablePromiseHookIfNecessary
}

// The promise hooks updatePromiseHookMode picks from.
const (
	pfInit = iota
	pfInitDestroy
	pfDestroyTracking
	pfBefore
	pfAfter
	pfResolve
	numPromiseFns
)

// jsHooksOf is the loop's AsyncHooks with internal/async_hooks loaded.
func (loop *EventLoop) jsHooksOf() (*asyncHooks, error) {
	h, err := loop.hooks()
	if err != nil || h.js != nil {
		return h, err
	}
	if _, err := builtin.Require(loop.vm, "internal/async_hooks"); err != nil {
		return nil, err
	}
	return h, nil
}

func (h *asyncHooks) has(field int) bool { return h.fields.Uint32(field) > 0 }

// in runs fn in the frame of s with receiver this (the zero Value for none).
func (loop *EventLoop) in(h *asyncHooks, s ahs, this js.Value, fn func() error) error {
	return loop.vm.InFrame(h.sites[s], this, fn)
}

// inV is in for an fn with a result.
func (loop *EventLoop) inV(h *asyncHooks, s ahs, this js.Value, fn func() (js.Value, error)) (js.Value, error) {
	var v js.Value
	err := loop.vm.InFrame(h.sites[s], this, func() (err error) {
		v, err = fn()
		return err
	})
	return v, err
}

// number is v when v is a number.
func number(v js.Value) (float64, bool) {
	if !v.IsNumber() {
		return 0, false
	}
	n, err := v.ToNumber()
	return n, err == nil
}

// publicResource is lookupPublicResource: an object's resource_symbol, when it has one.
func (h *asyncHooks) publicResource(resource js.Value) (js.Value, error) {
	if !resource.IsObject() {
		return resource, nil
	}
	pub, err := resource.GetKey(h.js.resource)
	if err != nil || pub.IsUndefined() {
		return resource, err
	}
	return pub, nil
}

// eachHook runs each active hook's callback of kind with args, as node's loops do: the callback read
// for its type, then again for the call (text names it in the TypeError of one that changed).
func (loop *EventLoop) eachHook(h *asyncHooks, kind int, text string, args ...js.Value) error {
	sym := h.js.syms[kind]
	for i := 0; i < len(h.js.active); i++ {
		hook := h.js.active[i]
		fn, err := hook.GetKey(sym)
		if err != nil {
			return err
		}
		if !fn.IsFunction() {
			continue
		}
		if fn, err = hook.GetKey(sym); err != nil {
			return err
		}
		if !fn.IsFunction() {
			return loop.vm.ThrowTypeError("%s is not a function", text)
		}
		if _, err := fn.Call(hook, args...); err != nil {
			return err
		}
	}
	return nil
}

// ranHooks ends a run of hooks: what a callback threw is fatal (fatalError), and the hooks enable
// and disable changed meanwhile become the hooks once no run is left.
func (loop *EventLoop) ranHooks(h *asyncHooks, err error) error {
	if err != nil {
		err = loop.hookFatal(err)
	}
	h.js.depth--
	if err != nil {
		return err
	}
	if h.js.depth == 0 && h.js.tmpSet {
		h.restoreActive()
		return loop.updateTickFastPath()
	}
	return nil
}

// emitInitNative runs each hook's init (emitInitNative): node's C++ calls it on a wrap's object,
// emitInitScript plainly.
func (loop *EventLoop) emitInitNative(h *asyncHooks, this, id, typ, trigger, resource js.Value) error {
	return loop.in(h, ahsEmitInitNative, this, func() error {
		h.js.depth++
		pub, err := h.publicResource(resource)
		if err != nil {
			h.js.depth--
			return err
		}
		return loop.ranHooks(h, loop.eachHook(h, kInit, "active_hooks.array[i][init_symbol]", id, typ, trigger, pub))
	})
}

// emitHook runs each hook's callback of kind (kBefore, kAfter, kDestroy or kPromiseResolve) with id
// (emitHook, which emitBeforeNative and the others bind).
func (loop *EventLoop) emitHook(h *asyncHooks, kind int, id js.Value) error {
	return loop.in(h, ahsEmitHook, js.Value{}, func() error {
		h.js.depth++
		return loop.ranHooks(h, loop.eachHook(h, kind, "active_hooks.array[i][symbol]", id))
	})
}

// emitInitScript is emitInitScript: the init hooks, when there are any, with the default trigger
// id for a null one.
func (loop *EventLoop) emitInitScript(h *asyncHooks, id, typ, trigger, resource js.Value) error {
	if !h.hooked(kInit) {
		return nil
	}
	if trigger.IsNull() {
		trigger = loop.vm.Number(loop.defaultTriggerID(h))
	}
	return loop.in(h, ahsEmitInitScript, js.Value{}, func() error {
		return loop.emitInitNative(h, js.Value{}, id, typ, trigger, resource)
	})
}

// emitBeforeScript is emitBeforeScript: resource's context pushed, then the before hooks. The
// context holds resource until it is popped, so a resource local to the caller's call must be
// popped before that returns, or kept.
func (loop *EventLoop) emitBeforeScript(h *asyncHooks, id, trigger, resource js.Value) error {
	n, err := id.ToNumber()
	if err != nil {
		return err
	}
	t, err := trigger.ToNumber()
	if err != nil {
		return err
	}
	if h.pushChecks(n, t) {
		err = loop.in(h, ahsEmitBeforePush, js.Value{}, func() error { return loop.pushScript(h, n, t, resource) })
	} else {
		err = h.push(loop.vm, n, t, resource)
	}
	if err != nil {
		return err
	}
	if !h.hooked(kBefore) {
		return nil
	}
	return loop.in(h, ahsEmitBeforeScript, js.Value{}, func() error { return loop.emitHook(h, kBefore, id) })
}

// emitAfterScript is emitAfterScript: the after hooks, then the context popped.
func (loop *EventLoop) emitAfterScript(h *asyncHooks, id js.Value) error {
	if h.hooked(kAfter) {
		if err := loop.in(h, ahsEmitAfterScript, js.Value{}, func() error { return loop.emitHook(h, kAfter, id) }); err != nil {
			return err
		}
	}
	n, err := id.ToNumber()
	if err != nil {
		return err
	}
	return loop.emitAfterPop(h, n, js.FrameSite{})
}

// emitAfterPop is emitAfterScript's popAsyncContext(asyncId). Should the pop crash, its caller's
// frame is moved to at first (when not the zero FrameSite), its call of emitAfter.
func (loop *EventLoop) emitAfterPop(h *asyncHooks, id float64, at js.FrameSite) error {
	if _, ok := h.pop(id); ok {
		return nil
	}
	if at != (js.FrameSite{}) {
		loop.vm.MoveFrame(at)
	}
	return loop.in(h, ahsEmitAfterPop, js.Value{}, func() error { return loop.popCrash(h, id) })
}

// pushScript is lib's pushAsyncContext: the context pushed, by the native push
// (pushAsyncContext_) from pushAsyncContext's frame where that grows the id stack, with its checks.
func (loop *EventLoop) pushScript(h *asyncHooks, id, trigger float64, resource js.Value) error {
	if !h.pushChecks(id, trigger) {
		return h.push(loop.vm, id, trigger, resource)
	}
	return loop.in(h, ahsPushAsyncContext, js.Value{}, func() error { return loop.pushAsyncContext(id, trigger, resource) })
}

// pushChecks reports whether lib's push of id and trigger fails the native push's checks: the push
// grows the id stack, so it is native, the checks are on and an id is below -1.
func (h *asyncHooks) pushChecks(id, trigger float64) bool {
	if id >= -1 && trigger >= -1 {
		return false
	}
	h.flushTicks()
	f, _, stack := h.views()
	return f != nil && f[kCheck] > 0 && int(f[kStackLength])*2 >= len(stack)
}

// popScript is lib's popAsyncContext(asyncId): the context popped, or on a mismatch while the
// checks are on the native pop's crash (popAsyncContext_), from popAsyncContext's frame.
func (loop *EventLoop) popScript(h *asyncHooks, id float64) (bool, error) {
	if more, ok := h.pop(id); ok {
		return more, nil
	}
	return false, loop.popCrash(h, id)
}

// popCrash is the crash of lib's popAsyncContext(id), in its frame.
func (loop *EventLoop) popCrash(h *asyncHooks, id float64) error {
	return loop.in(h, ahsPopAsyncContext, js.Value{}, func() error {
		return loop.failCorruptedAsyncStack(h.executionID(), id)
	})
}

// emitDestroyScript is emitDestroyScript: id queued for the destroy hooks, when there are any.
func (loop *EventLoop) emitDestroyScript(h *asyncHooks, id js.Value) error {
	if !h.has(kDestroy) {
		return nil
	}
	n, err := id.ToNumber()
	if err != nil || n <= 0 {
		return err
	}
	return loop.EmitDestroy(n)
}

// newAsyncID is newAsyncId: the id counter, incremented.
func (h *asyncHooks) newAsyncID() float64 {
	h.flushTicks()
	return h.nextID()
}

// newIDs is newAsyncID and then defaultTrigger, a new resource's ids.
func (h *asyncHooks) newIDs() (id, trigger float64) {
	h.flushTicks()
	ids := h.idFields.Float64s()
	if len(ids) < kUidFieldsCount {
		return h.nextID(), h.defaultTrigger()
	}
	id = ids[kAsyncIdCounter] + 1
	ids[kAsyncIdCounter] = id
	if trigger = ids[kDefaultTriggerAsyncId]; trigger < 0 {
		trigger = ids[kExecutionAsyncId]
	}
	return id, trigger
}

// nextID is the id counter incremented, for an id taken after the ticks queued before it have
// theirs.
func (h *asyncHooks) nextID() float64 {
	id := h.idFields.Float64(kAsyncIdCounter) + 1
	h.idFields.SetFloat64(kAsyncIdCounter, id)
	return id
}

// defaultTrigger is getDefaultTriggerAsyncId: the default trigger id when one is set, else the
// execution id.
func (h *asyncHooks) defaultTrigger() float64 {
	if t := h.idFields.Float64(kDefaultTriggerAsyncId); t >= 0 {
		return t
	}
	return h.executionID()
}

// executionID is the execution id, a running tick's as well.
func (h *asyncHooks) executionID() float64 {
	h.settleTicks()
	return h.idFields.Float64(kExecutionAsyncId)
}

// setDefaultTrigger sets the default trigger id, -1 for none, once the ticks queued before have
// their contexts.
func (h *asyncHooks) setDefaultTrigger(id float64) {
	h.flushTicks()
	h.idFields.SetFloat64(kDefaultTriggerAsyncId, id)
}

// getOrSetAsyncID is getOrSetAsyncId(object): its own async_id_symbol, given a new id when it has
// none.
func (loop *EventLoop) getOrSetAsyncID(h *asyncHooks, object js.Value) (js.Value, error) {
	r := loop.vm
	if object.IsNullish() {
		return js.Value{}, r.ThrowTypeError("Cannot convert undefined or null to object")
	}
	if object.IsObject() {
		_, _, own, err := object.OwnDataProperty(h.js.asyncID)
		if err != nil {
			return js.Value{}, err
		}
		if own {
			return object.GetKey(h.js.asyncID)
		}
	}
	id := r.Number(h.newAsyncID())
	return id, goutil.Set(r, object, h.js.asyncID, id)
}

// executionAsyncResource is executionAsyncResource(): the resource of the current context, the
// top-level resource outside any.
func (loop *EventLoop) executionAsyncResource(h *asyncHooks) (js.Value, error) {
	h.fields.SetUint32(kUsesExecutionAsyncResource, 1)
	h.settleTicks()
	index := int(h.fields.Uint32(kStackLength)) - 1
	if index == -1 {
		return h.js.topLevel, nil
	}
	var resource js.Value
	if index < len(h.native) {
		resource = h.native[index]
	}
	if resource.IsUndefined() && h.ticks != nil {
		if rt, ok := h.ticks.runningTickAt(index); ok {
			return loop.tickResource(h, rt)
		}
	}
	if resource.IsUndefined() {
		res, ok, err := loop.microtaskResourceAt(h, index)
		if err != nil {
			return js.Value{}, err
		}
		if ok {
			resource = res
		}
	}
	return h.publicResource(resource)
}

// storeActive is storeActiveHooks: the hooks and their counts copied, for enable and disable to
// change while hooks run.
func (h *asyncHooks) storeActive() {
	j := h.js
	j.tmp = slices.Clone(j.active)
	for k := range j.tmpFields {
		j.tmpFields[k] = float64(h.fields.Uint32(k))
	}
	j.tmpHasTotals = false
	j.tmpSet = true
}

// restoreActive is restoreActiveHooks: the copies made the hooks, their counts but kTotals written
// back.
func (h *asyncHooks) restoreActive() {
	j := h.js
	j.active = j.tmp
	for k, n := range j.tmpFields {
		h.fields.SetUint32(k, uint32(int64(n)))
	}
	j.tmp, j.tmpSet = nil, false
}

// countHook is AsyncHook's enable (by 1) or disable (by -1) of hook in the hooks getHookArrays
// answers: whether hook was added or removed, and kTotals before (ok false when the copy's was unset)
// and after.
func (loop *EventLoop) countHook(h *asyncHooks, hook js.Value, by float64) (changed bool, prev, total float64, ok bool, err error) {
	h.settleTicks() // a running tick's after hooks run if they are on when it ends
	j := h.js
	list := &j.active
	inTmp := j.depth > 0
	if inTmp {
		if !j.tmpSet {
			h.storeActive()
		}
		list = &j.tmp
	}
	i := slices.IndexFunc(*list, hook.StrictEquals)
	if by > 0 && i >= 0 || by < 0 && i < 0 {
		return false, 0, 0, false, nil
	}
	var has [kTotals]float64
	for k := range has {
		fn, err := hook.GetKey(j.syms[k])
		if err != nil {
			return false, 0, 0, false, err
		}
		if fn.ToBoolean() {
			has[k] = 1
		}
	}
	if inTmp {
		prev, ok = j.tmpTotals, j.tmpHasTotals
		for k := range has {
			j.tmpFields[k] += by * has[k]
			total += j.tmpFields[k]
		}
		j.tmpTotals, j.tmpHasTotals = total, true
	} else {
		prev, ok = float64(h.fields.Uint32(kTotals)), true
		for k := range has {
			h.fields.SetUint32(k, uint32(int64(float64(h.fields.Uint32(k))+by*has[k])))
			total += float64(h.fields.Uint32(k))
		}
		h.fields.SetUint32(kTotals, uint32(int64(total)))
	}
	if by > 0 {
		*list = append(*list, hook.Keep())
	} else {
		*list = slices.Delete(*list, i, i+1)
	}
	if !inTmp {
		if err := loop.updateTickFastPath(); err != nil {
			return false, 0, 0, false, err
		}
	}
	return true, prev, total, ok, nil
}

// enableHooks is enableHooks: the check on, and the callback trampoline set.
func (h *asyncHooks) enableHooks() {
	h.fields.SetUint32(kCheck, h.fields.Uint32(kCheck)+1)
	h.trampoline = true
}

// disableHooks is disableHooks: the check off, no trampoline, and the promise hooks stopped from a
// microtask, as this may run between a promise's before and after hooks.
func (loop *EventLoop) disableHooks(h *asyncHooks) error {
	h.fields.SetUint32(kCheck, h.fields.Uint32(kCheck)-1)
	h.js.wantPromiseHook = false
	h.trampoline = false
	return loop.vm.QueueJob(h.js.stopIfUnwanted)
}

// updatePromiseHookMode is updatePromiseHookMode: the promise hooks the hooks' callbacks want, in
// place of those it set before.
func (loop *EventLoop) updatePromiseHookMode(h *asyncHooks) error {
	j := h.js
	j.wantPromiseHook = true
	var init js.Value
	switch {
	case h.has(kInit) && h.has(kDestroy):
		init = j.promiseFns[pfInitDestroy]
	case h.has(kInit):
		init = j.promiseFns[pfInit]
	case h.has(kDestroy):
		init = j.promiseFns[pfDestroyTracking]
	}
	if j.stopPromiseHook != nil {
		if err := j.stopPromiseHook(); err != nil {
			return err
		}
	}
	var settled js.Value
	if h.has(kPromiseResolve) {
		settled = j.promiseFns[pfResolve]
	}
	p, err := loop.promiseHooksOf()
	if err != nil {
		return err
	}
	j.stopPromiseHook, err = p.create([numPromiseHooks]js.Value{init, j.promiseFns[pfBefore], j.promiseFns[pfAfter], settled})
	return err
}

// trackPromise is trackPromise(promise, parent): the promise's async ids unless it has a truthy one,
// its trigger its parent's id (given one if it has none) or the default.
func (loop *EventLoop) trackPromise(h *asyncHooks, promise, parent js.Value) error {
	r := loop.vm
	j := h.js
	cur, err := goutil.Get(r, promise, j.asyncID)
	if err != nil || cur.ToBoolean() {
		return err
	}
	trigger := r.Number(loop.defaultTriggerID(h))
	if parent.ToBoolean() {
		if trigger, err = loop.getOrSetAsyncID(h, parent); err != nil {
			return err
		}
	}
	if err := goutil.Set(r, promise, j.asyncID, r.Number(h.newAsyncID())); err != nil {
		return err
	}
	return goutil.Set(r, promise, j.triggerID, trigger)
}

// promiseIDs is the promise's async_id_symbol and trigger_async_id_symbol: undefined until
// internal/async_hooks loads, whose promise hooks give a promise its ids.
func (h *asyncHooks) promiseIDs(promise js.Value) (id, trigger js.Value, err error) {
	if h.js == nil {
		return
	}
	if id, err = promise.GetKey(h.js.asyncID); err != nil {
		return
	}
	trigger, err = promise.GetKey(h.js.triggerID)
	return
}

// promiseInitHook is promiseInitHook(promise, parent).
func (loop *EventLoop) promiseInitHook(h *asyncHooks, promise, parent js.Value) error {
	if err := loop.trackPromise(h, promise, parent); err != nil {
		return err
	}
	id, trigger, err := h.promiseIDs(promise)
	if err != nil {
		return err
	}
	return loop.in(h, ahsPromiseInit, js.Value{}, func() error {
		return loop.emitInitScript(h, id, h.js.promiseType, trigger, promise)
	})
}

// destroyTracking is destroyTracking(promise, parent): the promise's destroy hook queued once the
// collector takes it.
func (loop *EventLoop) destroyTracking(h *asyncHooks, promise, parent js.Value) error {
	if err := loop.trackPromise(h, promise, parent); err != nil {
		return err
	}
	id, err := promise.GetKey(h.js.asyncID)
	if err != nil {
		return err
	}
	return loop.registerDestroyHook(h, promise, id, js.Value{}, false)
}

// promiseBeforeHook is promiseBeforeHook(promise): its context, which holds it until the after hook,
// pushed.
func (loop *EventLoop) promiseBeforeHook(h *asyncHooks, promise js.Value) error {
	if err := loop.trackPromise(h, promise, js.Value{}); err != nil {
		return err
	}
	id, trigger, err := h.promiseIDs(promise)
	if err != nil {
		return err
	}
	return loop.in(h, ahsPromiseBefore, js.Value{}, func() error {
		return loop.emitBeforeScript(h, id, trigger, promise.Keep())
	})
}

// promiseAfterHook is promiseAfterHook(promise): the after hooks, and the promise's context popped
// when it is the current one. It may not be, when async_hooks was enabled during the reaction, whose
// before hook then never ran.
func (loop *EventLoop) promiseAfterHook(h *asyncHooks, promise js.Value) error {
	if err := loop.trackPromise(h, promise, js.Value{}); err != nil {
		return err
	}
	id, err := promise.GetKey(h.js.asyncID)
	if err != nil {
		return err
	}
	if h.has(kAfter) {
		if err := loop.in(h, ahsPromiseAfter, js.Value{}, func() error { return loop.emitHook(h, kAfter, id) }); err != nil {
			return err
		}
	}
	if n, ok := number(id); ok && n == h.executionID() {
		_, err = loop.popAsyncContext(n)
	}
	return err
}

// promiseResolveHook is promiseResolveHook(promise).
func (loop *EventLoop) promiseResolveHook(h *asyncHooks, promise js.Value) error {
	if err := loop.trackPromise(h, promise, js.Value{}); err != nil {
		return err
	}
	id, err := promise.GetKey(h.js.asyncID)
	if err != nil {
		return err
	}
	return loop.in(h, ahsPromiseResolve, js.Value{}, func() error { return loop.emitHook(h, kPromiseResolve, id) })
}

// callbackTrampoline is callbackTrampoline(asyncId, resource, cb, ...args), which a callback scope
// calls fn through on recv while hooks are on (fn's Go body body, when it has one): the before and
// after hooks around the call, or the domain's callback for a callback of no async id. The scope
// pushed resource's context already.
func (loop *EventLoop) callbackTrampoline(h *asyncHooks, recv js.Value, id float64, fn js.Value, body js.Func, args []js.Value) (js.Value, error) {
	r := loop.vm
	return loop.inV(h, ahsTrampolineBefore, recv, func() (js.Value, error) {
		idV := r.Number(id)
		if id != 0 && h.has(kBefore) {
			if err := loop.emitHook(h, kBefore, idV); err != nil {
				return js.Value{}, err
			}
		}
		var res js.Value
		var err error
		switch {
		case id == 0 && h.js.domain.IsFunction():
			r.MoveFrame(h.sites[ahsTrampolineDomain])
			res, err = h.js.domain.Call(recv, append([]js.Value{fn}, args...)...)
		case body != nil:
			r.MoveFrame(h.sites[ahsTrampolineCall])
			res, err = r.CallFunc(body, recv, args...)
		default:
			r.MoveFrame(h.sites[ahsTrampolineCall])
			res, err = fn.Call(recv, args...)
		}
		if err != nil {
			return js.Value{}, err
		}
		if id != 0 && h.has(kAfter) {
			r.MoveFrame(h.sites[ahsTrampolineAfter])
			if err := loop.emitHook(h, kAfter, idV); err != nil {
				return js.Value{}, err
			}
		}
		return res, nil
	})
}

// errHookFatal is what a hook's fatal error returns should process.exit come back.
var errHookFatal = errors.New("eventloop: an async hook threw")

// hookFatal is fatalError(e) for what a hook threw: its stack (or inspection) on stderr, then the
// process aborted or exited with kGenericUserError. Any other error (an exit, an engine fault)
// passes.
func (loop *EventLoop) hookFatal(err error) error {
	var ex *js.Exception
	if !errors.As(err, &ex) {
		return err
	}
	r := loop.vm
	process, err := r.Get("process")
	if err != nil {
		return err
	}
	e := ex.Value()
	var text js.Value
	if e.IsObject() {
		if text, err = e.Get("stack"); err != nil {
			return err
		}
	}
	if !text.IsString() {
		msg, err := nerrors.Inspect(r, e)
		if err != nil {
			return err
		}
		o, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := o.Set("message", msg); err != nil {
			return err
		}
		if err := captureStackTrace(r, o); err != nil {
			return err
		}
		if text, err = o.Get("stack"); err != nil {
			return err
		}
	}
	call := func(name string, args ...js.Value) error {
		fn, err := process.Get(name)
		if err != nil {
			return err
		}
		_, err = fn.Call(process, args...)
		return err
	}
	if err := call("_rawDebug", text); err != nil {
		return err
	}
	if builtin.OptionBool(loop.vm, "--abort-on-uncaught-exception") {
		if err := call("abort"); err != nil {
			return err
		}
	}
	if err := call("exit", r.Number(1)); err != nil {
		return err
	}
	return errHookFatal
}

// captureStackTrace is ErrorCaptureStackTrace(o).
func captureStackTrace(r *js.Runtime, o js.Value) error {
	errCtor, err := r.Get("Error")
	if err != nil {
		return err
	}
	capture, err := errCtor.Get("captureStackTrace")
	if err != nil {
		return err
	}
	_, err = capture.Call(errCtor, o)
	return err
}

// registerDestroyHook is the binding's registerDestroyHook(resource, asyncId, propBag): the destroy
// hook for asyncId queued once the collector takes resource, unless propBag's destroyed is set by
// then.
func (loop *EventLoop) registerDestroyHook(h *asyncHooks, resource, id, bag js.Value, hasBag bool) error {
	r := loop.vm
	held, err := r.NewObject()
	if err != nil {
		return err
	}
	n, err := id.ToNumber()
	if err != nil {
		return err
	}
	if err := held.Set("asyncId", n); err != nil {
		return err
	}
	if hasBag {
		if err := held.Set("propBag", bag); err != nil {
			return err
		}
	}
	register, err := h.registry.Get("register")
	if err != nil {
		return err
	}
	_, err = register.Call(h.registry, resource, held)
	return err
}

// libFn is a plain function of a module of node's lib, lent (js.Runtime.NewLentFunction).
type libFn struct {
	name   string
	length int
	fn     js.Func
}

// setFns puts each function on o.
func setFns(r *js.Runtime, o js.Value, fns []libFn) error {
	for _, f := range fns {
		v, err := goutil.LentFunction(r, f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		if err := o.Set(f.name, v); err != nil {
			return err
		}
	}
	return nil
}

// newObject is an object of the given keys and values, in order.
func newObject(r *js.Runtime, kv ...any) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i < len(kv); i += 2 {
		if err := o.Set(kv[i].(string), kv[i+1]); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// makeSites makes the frames of ahSites, once.
func (h *asyncHooks) makeSites(r *js.Runtime) {
	if h.sites != nil {
		return
	}
	h.sites = new([numAhs]js.FrameSite)
	for s, d := range ahSites {
		switch {
		case d.construct:
			h.sites[s] = r.ConstructFrameSite(d.name, d.script, d.line, d.column)
		case d.method != "":
			h.sites[s] = r.MethodFrameSite(d.name, d.method, d.script, d.line, d.column)
		default:
			h.sites[s] = r.FrameSite(d.name, d.script, d.line, d.column)
		}
	}
}

func loadInternalAsyncHooks(r *js.Runtime, module js.Value) error {
	loop := Get(r)
	if loop == nil {
		return nerrors.Throw(r.NewError("Error", "internal/async_hooks needs an event loop"))
	}
	h, err := loop.hooks()
	if err != nil {
		return err
	}
	j := &jsHooks{}
	keep := func(v js.Value, err error) (js.Value, error) { return v.Keep(), err }
	for k, name := range hookNames {
		if j.syms[k], err = keep(r.NewSymbol(name)); err != nil {
			return err
		}
	}
	if j.noPromiseHook, err = keep(r.NewSymbol("kNoPromiseHook")); err != nil {
		return err
	}
	symbols, err := builtin.Binding(r, "symbols")
	if err != nil {
		return err
	}
	var owner js.Value
	for _, s := range []struct {
		name string
		v    *js.Value
	}{{"async_id_symbol", &j.asyncID}, {"trigger_async_id_symbol", &j.triggerID}, {"resource_symbol", &j.resource}, {"owner_symbol", &owner}} {
		if *s.v, err = keep(symbols.Get(s.name)); err != nil {
			return err
		}
	}
	if j.topLevel, err = keep(r.NewObject()); err != nil {
		return err
	}
	if j.promiseType, err = keep(r.ToValue("PROMISE")); err != nil {
		return err
	}
	if j.null, err = r.ToValue(nil); err != nil {
		return err
	}
	h.makeSites(r)
	h.js = j

	promiseFns := [numPromiseFns]libFn{
		pfInit: {"promiseInitHook", 2, func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, loop.promiseInitHook(h, call.Argument(0), call.Argument(1))
		}},
		pfInitDestroy: {"promiseInitHookWithDestroyTracking", 2, func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, loop.in(h, ahsPromiseInitDestroy, js.Value{}, func() error {
				if err := loop.promiseInitHook(h, call.Argument(0), call.Argument(1)); err != nil {
					return err
				}
				return loop.destroyTracking(h, call.Argument(0), call.Argument(1))
			})
		}},
		pfDestroyTracking: {"destroyTracking", 2, func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, loop.destroyTracking(h, call.Argument(0), call.Argument(1))
		}},
		pfBefore: {"promiseBeforeHook", 1, func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, loop.promiseBeforeHook(h, call.Argument(0))
		}},
		pfAfter: {"promiseAfterHook", 1, func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, loop.promiseAfterHook(h, call.Argument(0))
		}},
		pfResolve: {"promiseResolveHook", 1, func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, loop.promiseResolveHook(h, call.Argument(0))
		}},
	}
	for i, f := range promiseFns {
		if j.promiseFns[i], err = keep(goutil.LentFunction(r, f.name, f.length, f.fn)); err != nil {
			return err
		}
	}
	if j.stopIfUnwanted, err = keep(goutil.LentFunction(r, "disablePromiseHookIfNecessary", 0, func(js.FunctionCall) (js.Value, error) {
		if !j.wantPromiseHook && j.stopPromiseHook != nil {
			return js.Value{}, j.stopPromiseHook()
		}
		return js.Value{}, nil
	})); err != nil {
		return err
	}

	if j.exports, err = keep(r.NewObject()); err != nil {
		return err
	}
	var undefined js.Value
	arg := func(call js.FunctionCall) js.Value { return call.Argument(0) }
	fns := []libFn{
		{"executionAsyncId", 0, func(js.FunctionCall) (js.Value, error) {
			return r.Number(h.executionID()), nil
		}},
		{"triggerAsyncId", 0, func(js.FunctionCall) (js.Value, error) {
			h.settleTicks()
			return r.Number(h.idFields.Float64(kTriggerAsyncId)), nil
		}},
		{"getHookArrays", 0, func(js.FunctionCall) (js.Value, error) {
			// A copy: AsyncHook's enable and disable change the hooks in Go.
			if j.depth == 0 {
				hooks, err := r.NewArray(j.active...)
				if err != nil {
					return js.Value{}, err
				}
				return r.NewArray(hooks, h.fields.Array())
			}
			if !j.tmpSet {
				h.storeActive()
			}
			hooks, err := r.NewArray(j.tmp...)
			if err != nil {
				return js.Value{}, err
			}
			counts := make([]js.Value, len(j.tmpFields))
			for k, n := range j.tmpFields {
				counts[k] = r.Number(n)
			}
			fields, err := r.NewArray(counts...)
			if err != nil {
				return js.Value{}, err
			}
			return r.NewArray(hooks, fields)
		}},
		{"enableHooks", 0, func(js.FunctionCall) (js.Value, error) {
			h.enableHooks()
			return undefined, nil
		}},
		{"disableHooks", 0, func(js.FunctionCall) (js.Value, error) {
			return undefined, loop.disableHooks(h)
		}},
		{"updatePromiseHookMode", 0, func(js.FunctionCall) (js.Value, error) {
			return undefined, loop.updatePromiseHookMode(h)
		}},
		{"clearDefaultTriggerAsyncId", 0, func(js.FunctionCall) (js.Value, error) {
			h.setDefaultTrigger(-1)
			return undefined, nil
		}},
		{"hasAsyncIdStack", 0, func(js.FunctionCall) (js.Value, error) {
			h.settleTicks()
			return r.Bool(h.has(kStackLength)), nil
		}},
		{"executionAsyncResource", 0, func(js.FunctionCall) (js.Value, error) {
			return loop.executionAsyncResource(h)
		}},
		{"newAsyncId", 0, func(js.FunctionCall) (js.Value, error) {
			return r.Number(h.newAsyncID()), nil
		}},
		{"getOrSetAsyncId", 1, func(call js.FunctionCall) (js.Value, error) {
			return loop.getOrSetAsyncID(h, arg(call))
		}},
		{"getDefaultTriggerAsyncId", 0, func(js.FunctionCall) (js.Value, error) {
			return r.Number(loop.defaultTriggerID(h)), nil
		}},
		{"defaultTriggerAsyncIdScope", 2, func(call js.FunctionCall) (js.Value, error) {
			var args []js.Value
			if len(call.Arguments) > 2 {
				args = call.Arguments[2:]
			}
			return loop.defaultTriggerAsyncIDScope(h, call.This, call.Argument(0), call.Argument(1), args)
		}},
		{"enabledHooksExist", 0, func(js.FunctionCall) (js.Value, error) { return r.Bool(h.has(kCheck)), nil }},
		{"initHooksExist", 0, func(js.FunctionCall) (js.Value, error) { return r.Bool(h.has(kInit)), nil }},
		{"afterHooksExist", 0, func(js.FunctionCall) (js.Value, error) { return r.Bool(h.has(kAfter)), nil }},
		{"destroyHooksExist", 0, func(js.FunctionCall) (js.Value, error) { return r.Bool(h.has(kDestroy)), nil }},
		{"emitInit", 4, func(call js.FunctionCall) (js.Value, error) {
			return undefined, loop.emitInitScript(h, call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3))
		}},
		{"emitBefore", 3, func(call js.FunctionCall) (js.Value, error) {
			return undefined, loop.emitBeforeScript(h, call.Argument(0), call.Argument(1), call.Argument(2).Keep())
		}},
		{"emitAfter", 1, func(call js.FunctionCall) (js.Value, error) {
			return undefined, loop.emitAfterScript(h, arg(call))
		}},
		{"emitDestroy", 1, func(call js.FunctionCall) (js.Value, error) {
			return undefined, loop.emitDestroyScript(h, arg(call))
		}},
		{"pushAsyncContext", 3, func(call js.FunctionCall) (js.Value, error) {
			n, err := call.Argument(0).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			t, err := call.Argument(1).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			return undefined, loop.pushScript(h, n, t, call.Argument(2).Keep())
		}},
		{"popAsyncContext", 1, func(call js.FunctionCall) (js.Value, error) {
			n, err := arg(call).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			more, err := loop.popScript(h, n)
			return r.Bool(more), err
		}},
		{"useDomainTrampoline", 1, func(call js.FunctionCall) (js.Value, error) {
			j.domain = arg(call).Keep()
			return undefined, nil
		}},
	}
	if err := setFns(r, j.exports, fns); err != nil {
		return err
	}
	for _, name := range []string{"clearAsyncIdStack", "registerDestroyHook"} {
		f, err := h.binding.Get(name)
		if err != nil {
			return err
		}
		if err := j.exports.Set(name, f); err != nil {
			return err
		}
	}
	symsObj, err := newObject(r, "async_id_symbol", j.asyncID, "trigger_async_id_symbol", j.triggerID,
		"init_symbol", j.syms[kInit], "before_symbol", j.syms[kBefore], "after_symbol", j.syms[kAfter],
		"destroy_symbol", j.syms[kDestroy], "promise_resolve_symbol", j.syms[kPromiseResolve], "owner_symbol", owner)
	if err != nil {
		return err
	}
	consts, err := newObject(r, "kInit", kInit, "kBefore", kBefore, "kAfter", kAfter, "kDestroy", kDestroy,
		"kTotals", kTotals, "kPromiseResolve", kPromiseResolve)
	if err != nil {
		return err
	}
	natives, err := r.NewObject()
	if err != nil {
		return err
	}
	init, err := goutil.LentFunction(r, "emitInitNative", 4, func(call js.FunctionCall) (js.Value, error) {
		return undefined, loop.emitInitNative(h, call.This, call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3))
	})
	if err != nil {
		return err
	}
	if err := natives.Set("init", init); err != nil {
		return err
	}
	for _, n := range []struct {
		key, name string
		kind      int
	}{{"before", "emitBeforeNative", kBefore}, {"after", "emitAfterNative", kAfter}, {"destroy", "emitDestroyNative", kDestroy},
		{"promise_resolve", "emitPromiseResolveNative", kPromiseResolve}} {
		f, err := goutil.LentFunction(r, n.name, 1, func(call js.FunctionCall) (js.Value, error) {
			return undefined, loop.emitHook(h, n.kind, arg(call))
		})
		if err != nil {
			return err
		}
		if err := natives.Set(n.key, f); err != nil {
			return err
		}
	}
	providers, err := h.binding.Get("Providers")
	if err != nil {
		return err
	}
	wrap, err := newObject(r, "Providers", providers)
	if err != nil {
		return err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"symbols", symsObj}, {"constants", consts}, {"nativeHooks", natives}, {"asyncWrap", wrap}, {"kNoPromiseHook", j.noPromiseHook}} {
		if err := j.exports.Set(kv.k, kv.v); err != nil {
			return err
		}
	}
	return module.Set("exports", j.exports)
}

// defaultTriggerAsyncIDScope is defaultTriggerAsyncIdScope(triggerAsyncId, block, ...args) called on
// this: block called with triggerAsyncId the default trigger id, unless that is undefined.
func (loop *EventLoop) defaultTriggerAsyncIDScope(h *asyncHooks, this, trigger, block js.Value, args []js.Value) (js.Value, error) {
	return loop.triggerScope(h, this, trigger, block, nil, args)
}

// DefaultTriggerScope is defaultTriggerAsyncIdScope(trigger, block, ...args) called with no
// receiver, for a block whose Go body is body: body runs in the function's frame where the call of
// block would, its receiver null.
func (loop *EventLoop) DefaultTriggerScope(trigger, block js.Value, body js.Func, args ...js.Value) (js.Value, error) {
	h, err := loop.hooks()
	if err != nil {
		return js.Value{}, err
	}
	return loop.triggerScope(h, js.Value{}, trigger, block, body, args)
}

// triggerScope is defaultTriggerAsyncIDScope with block's Go body, nil when it has none.
func (loop *EventLoop) triggerScope(h *asyncHooks, this, trigger, block js.Value, body js.Func, args []js.Value) (js.Value, error) {
	r := loop.vm
	call := func() (js.Value, error) {
		if !block.IsFunction() {
			return js.Value{}, r.ThrowTypeError("block.apply is not a function")
		}
		if body != nil {
			return r.CallFunc(body, h.js.null, args...)
		}
		return block.Call(h.js.null, args...)
	}
	if trigger.IsUndefined() {
		return loop.inV(h, ahsScopeNone, this, call)
	}
	t, err := trigger.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	old := h.idFields.Float64(kDefaultTriggerAsyncId)
	h.setDefaultTrigger(t)
	v, err := loop.inV(h, ahsScope, this, call)
	h.setDefaultTrigger(old)
	return v, err
}
