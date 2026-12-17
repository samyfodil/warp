package eventloop

import "github.com/samyfodil/warp/js"

// The async contexts of the nextTick queue's calls. node's nextTick gives each tick object an async
// id and, as its trigger, the default trigger id when it queues it; processTicksAndRejections runs
// the tick inside that context (emitBefore and emitAfter around it, emitDestroy in its finally), so
// executionAsyncId() in a tick is the tick's. Here nextTick queues in machine code, and the calls it
// queued get their contexts later, in queue order, at the next step that changes the async context
// or takes an id (flushTicks): until then the ids and the default trigger are what they were when
// the calls were queued, so the contexts are the ones node gives. The tick object, the context's
// resource, is made when something can see it: an init hook as the tick is queued (nextTick then
// runs in Go), or executionAsyncResource() during the call.

// A tickContext is one call's async context.
type tickContext struct {
	id, trigger float64
	resource    js.Value // the tick object, once made (kept)
}

// A runningTick is a call being made: its index in the queue, the index of its context in the async
// id stack once pushed, and the context.
//
// With no before or after hook to see it, a tick's context is pushed only when something is about to
// read or change the async context (settleTicks): a tick that does nothing of the kind runs with it
// unpushed, and ends having queued its own ticks under it. Only JavaScript reading the binding's
// async_id_fields or async_ids_stack itself (internalBinding('async_wrap'), --expose-internals) sees
// the difference; settling on those arrays' reads would need the engine to watch them.
type runningTick struct {
	call, depth int
	ctx         tickContext
	pushed      bool
}

type tickContexts struct {
	r     *js.Runtime
	queue js.Value
	// The contexts of the calls queued and not yet started, oldest first from head.
	pending []tickContext
	head    int
	// The calls the run in progress has started, which stay in the queue until it ends.
	started int
	running []runningTick
	lazy    int      // the running ticks with their contexts not pushed
	frame   js.Value // the tick object's kAsyncContextFrame symbol, once made

	before, after, init js.FrameSite // emitBefore's, emitAfter's and nextTick's emitInit's
	enter               func(int) error
	exit                func(int, bool) error
}

// flushTicks gives the calls queued since it last ran their contexts: each a new id, and the
// default trigger id.
func (h *asyncHooks) flushTicks() {
	t := h.ticks
	if t == nil {
		return
	}
	h.settleTicks()
	if n := t.unstamped(); n > 0 {
		h.stampTicks(n, h.defaultTrigger())
	}
}

// unstamped is the number of calls queued since the last stamp.
func (t *tickContexts) unstamped() int {
	return t.r.CallbackCount(t.queue) - t.started - (len(t.pending) - t.head)
}

// stampTicks gives the n calls queued since the last stamp their contexts, with trigger.
func (h *asyncHooks) stampTicks(n int, trigger float64) {
	t := h.ticks
	for ; n > 0; n-- {
		t.pending = append(t.pending, tickContext{id: h.nextID(), trigger: trigger})
	}
}

// settleTicks pushes the contexts of the running ticks that have none pushed, outermost first.
func (h *asyncHooks) settleTicks() {
	t := h.ticks
	if t == nil || t.lazy == 0 {
		return
	}
	for k := range t.running {
		if rt := &t.running[k]; !rt.pushed {
			rt.depth, rt.pushed = int(h.fields.Uint32(kStackLength)), true
			h.pushReserved(rt.ctx.id, rt.ctx.trigger, rt.ctx.resource)
		}
	}
	t.lazy = 0
}

// installTicks makes the loop's tick contexts, the hooks' once they exist.
func (loop *EventLoop) installTicks() {
	const taskQueues = "node:internal/process/task_queues"
	vm := loop.vm
	t := &tickContexts{
		r:      vm,
		queue:  loop.ticks,
		before: vm.FrameSite("processTicksAndRejections", taskQueues, 80, 7),
		after:  vm.FrameSite("processTicksAndRejections", taskQueues, 101, 7),
		init:   vm.FrameSite("nextTick", taskQueues, 143, 5),
	}
	t.enter, t.exit = loop.enterTick, loop.exitTick
	loop.tickCtx = t
	if loop.async != nil {
		loop.async.ticks = t
	}
}

// runTicks is processTicksAndRejections' loop over the ticks queued.
func (loop *EventLoop) runTicks() error {
	t := loop.tickCtx
	err := loop.vm.RunCallbacksObserved(loop.ticks, loop.tickSites, t.enter, t.exit)
	t.started = 0
	return err
}

// enterTick is what processTicksAndRejections does before tick i's call (emitBefore): its context
// pushed, then the before hooks.
func (loop *EventLoop) enterTick(i int) error {
	h, err := loop.hooks()
	if err != nil {
		return err
	}
	h.flushTicks()
	t := h.ticks
	if t.head == len(t.pending) {
		// A call the queue gained where no flush saw it (a run of the queue inside one of its
		// calls): its context is the one current now.
		t.pending = append(t.pending, tickContext{id: h.nextID(), trigger: h.defaultTrigger()})
	}
	c := t.pending[t.head]
	t.pending[t.head] = tickContext{}
	if t.head++; t.head == len(t.pending) {
		t.pending, t.head = t.pending[:0], 0
	}
	t.started++
	depth := int(h.fields.Uint32(kStackLength))
	if !h.hooked(kBefore) && !h.hooked(kAfter) {
		if err := h.reserve(loop.vm, depth+t.lazy+1); err != nil {
			return err
		}
		t.running = append(t.running, runningTick{call: i, ctx: c})
		t.lazy++
		return nil
	}
	if err := h.pushFlushed(loop.vm, c.id, c.trigger, c.resource); err != nil {
		return err
	}
	t.running = append(t.running, runningTick{call: i, depth: depth, ctx: c, pushed: true})
	if !h.hooked(kBefore) {
		return nil
	}
	loop.vm.MoveFrame(t.before)
	return loop.in(h, ahsEmitBeforeScript, js.Value{}, func() error { return loop.emitHook(h, kBefore, loop.vm.Number(c.id)) })
}

// exitTick is what processTicksAndRejections does after tick i's call: the destroy hooks queued (its
// finally), then, unless the call threw, the after hooks and its context popped (emitAfter). A tick
// that threw leaves its context current, as node's does, for the uncaught exception handler to end;
// its tick object is made then, while the queue still holds the call.
func (loop *EventLoop) exitTick(i int, failed bool) error {
	h := loop.async
	t := h.ticks
	if failed {
		h.settleTicks()
	}
	rt := t.running[len(t.running)-1]
	t.running = t.running[:len(t.running)-1]
	if !rt.pushed {
		t.lazy--
		if n := t.unstamped(); n > 0 {
			trigger := h.idFields.Float64(kDefaultTriggerAsyncId)
			if trigger < 0 {
				trigger = rt.ctx.id
			}
			h.stampTicks(n, trigger)
		}
		if h.has(kDestroy) {
			return loop.EmitDestroy(rt.ctx.id)
		}
		return nil
	}
	if h.has(kDestroy) {
		if err := loop.EmitDestroy(rt.ctx.id); err != nil {
			return err
		}
	}
	if failed {
		if rt.depth < len(h.native) && h.native[rt.depth].IsObject() {
			return nil
		}
		if _, err := loop.jsHooksOf(); err != nil {
			return err
		}
		_, err := loop.tickResource(h, rt)
		return err
	}
	if h.hooked(kAfter) {
		loop.vm.MoveFrame(t.after)
		return loop.emitAfterScript(h, loop.vm.Number(rt.ctx.id))
	}
	_, err := loop.popAsyncContext(rt.ctx.id)
	return err
}

// tickResource is the tick object of the running tick rt, made now and kept as its context's
// resource.
func (loop *EventLoop) tickResource(h *asyncHooks, rt runningTick) (js.Value, error) {
	o, err := loop.tickObject(h, rt.call, rt.ctx)
	if err != nil {
		return js.Value{}, err
	}
	o = o.Keep()
	for len(h.native) <= rt.depth {
		h.native = append(h.native, js.Value{})
	}
	h.native[rt.depth] = o
	return o, nil
}

// runningTickAt is the running tick whose context is the stack's index-th, if any.
func (t *tickContexts) runningTickAt(index int) (runningTick, bool) {
	for k := len(t.running) - 1; k >= 0; k-- {
		if t.running[k].depth == index {
			return t.running[k], true
		}
	}
	return runningTick{}, false
}

// tickObject is the tick object nextTick makes for the queue's call i with context c: its ids, its
// async context frame, callback and args.
func (loop *EventLoop) tickObject(h *asyncHooks, call int, c tickContext) (js.Value, error) {
	r := loop.vm
	t := h.ticks
	fn, args, frame, err := r.CallbackAt(t.queue, call)
	if err != nil {
		return js.Value{}, err
	}
	if t.frame.IsUndefined() {
		sym, err := r.NewSymbol("kAsyncContextFrame")
		if err != nil {
			return js.Value{}, err
		}
		t.frame = sym.Keep()
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		key, v js.Value
	}{
		{h.js.asyncID, r.Number(c.id)}, {h.js.triggerID, r.Number(c.trigger)}, {t.frame, frame},
	} {
		if err := o.SetKey(kv.key, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	if err := o.Set("callback", fn); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("args", args)
}

// tickQueued is the rest of nextTick once it queued its call, called on this: with init hooks on,
// the tick object made and the init hooks run with it.
func (loop *EventLoop) tickQueued(this js.Value) error {
	h := loop.async
	if h == nil || !h.hooked(kInit) {
		return nil
	}
	r := loop.vm
	h.flushTicks()
	t := h.ticks
	c := t.pending[len(t.pending)-1]
	o, err := loop.tickObject(h, r.CallbackCount(t.queue)-1, c)
	if err != nil {
		return err
	}
	t.pending[len(t.pending)-1].resource = o.Keep()
	typ, err := r.ToValue("TickObject")
	if err != nil {
		return err
	}
	return r.InFrame(t.init, this, func() error {
		return loop.emitInitScript(h, r.Number(c.id), typ, r.Number(c.trigger), o)
	})
}

// updateTickFastPath gives nextTick its native builtin while that does all nextTick does: not while
// the process is exiting, when nextTick queues nothing, nor while init hooks need to see each tick.
func (loop *EventLoop) updateTickFastPath() error {
	fast := !loop.exiting && (loop.async == nil || !loop.async.hooked(kInit))
	if fast == loop.tickFast {
		return nil
	}
	loop.tickFast = fast
	if fast {
		return loop.vm.SetFastPath(loop.nextTick, js.FastQueueCallback, js.FastPathData{Values: []js.Value{loop.ticks}})
	}
	return loop.vm.ClearFastPath(loop.nextTick)
}
