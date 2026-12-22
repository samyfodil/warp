package eventloop

import (
	"fmt"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internalBinding('async_wrap') and the C++ it stands for: Environment::AsyncHooks (src/env.cc:
// the async id fields and stack, which lib/internal/async_hooks.js reads and writes through the
// same typed arrays), AsyncWrap (src/async_wrap.cc: a resource's ids, its init and destroy hooks)
// and InternalCallbackScope / InternalMakeCallback (src/api/callback.cc: what runs around every
// callback a handle or request makes into JS).

// AsyncHooks::Fields and UidFields (src/env.h).
const (
	kInit = iota
	kBefore
	kAfter
	kDestroy
	kPromiseResolve
	kTotals
	kCheck
	kStackLength
	kUsesExecutionAsyncResource
	kFieldsCount
)

const (
	kExecutionAsyncId = iota
	kTriggerAsyncId
	kAsyncIdCounter
	kDefaultTriggerAsyncId
	kUidFieldsCount
)

// Providers is NODE_ASYNC_PROVIDER_TYPES (src/async_wrap.h), in order: a provider is its index.
var Providers = []string{
	"NONE", "DIRHANDLE", "DNSCHANNEL", "ELDHISTOGRAM", "FILEHANDLE", "FILEHANDLECLOSEREQ",
	"BLOBREADER", "FSEVENTWRAP", "FSREQCALLBACK", "FSREQPROMISE", "GETADDRINFOREQWRAP",
	"GETNAMEINFOREQWRAP", "HEAPSNAPSHOT", "HTTP2SESSION", "HTTP2STREAM", "HTTP2PING",
	"HTTP2SETTINGS", "HTTPINCOMINGMESSAGE", "HTTPCLIENTREQUEST", "JSSTREAM", "JSUDPWRAP",
	"MESSAGEPORT", "PIPECONNECTWRAP", "PIPESERVERWRAP", "PIPEWRAP", "PROCESSWRAP", "PROMISE",
	"QUERYWRAP", "QUIC_ENDPOINT", "QUIC_LOGSTREAM", "QUIC_PACKET", "QUIC_SESSION", "QUIC_STREAM",
	"QUIC_UDP", "SHUTDOWNWRAP", "SIGNALWRAP", "STATWATCHER", "STREAMPIPE", "TCPCONNECTWRAP",
	"TCPSERVERWRAP", "TCPWRAP", "TTYWRAP", "UDPSENDWRAP", "UDPWRAP", "SIGINTWATCHDOG", "WORKER",
	"WORKERHEAPSNAPSHOT", "WRITEWRAP", "ZLIB", "CHECKPRIMEREQUEST", "PBKDF2REQUEST",
	"KEYPAIRGENREQUEST", "KEYGENREQUEST", "KEYEXPORTREQUEST", "CIPHERREQUEST", "DERIVEBITSREQUEST",
	"HASHREQUEST", "RANDOMBYTESREQUEST", "RANDOMPRIMEREQUEST", "SCRYPTREQUEST", "SIGNREQUEST",
	"TLSWRAP", "VERIFYREQUEST",
}

// Provider is the index of a provider's name in Providers.
func Provider(name string) int {
	for i, p := range Providers {
		if p == name {
			return i
		}
	}
	return 0
}

// asyncHooks is Environment::AsyncHooks. Its typed arrays are the binding's; Go reads and writes them
// in place, as node's AliasedBuffers do. native holds the resource of each context on the stack
// (node's native and JS execution_async_resources in one), until it is popped.
type asyncHooks struct {
	binding  js.Value
	fields   js.View // Uint32Array(kFieldsCount)
	idFields js.View // Float64Array(kUidFieldsCount)
	idsStack js.View // Float64Array, grown by three when full
	native   []js.Value

	trampoline   bool // async_hooks_callback_trampoline set: hooks are on
	promiseHooks [numPromiseHooks]js.Value

	destroyIds []float64
	registry   js.Value // the FinalizationRegistry behind registerDestroyHook

	scopeDepth int // async_callback_scope_depth

	js       *jsHooks      // internal/async_hooks', once loaded
	promise  *promiseHooks // internal/promise_hooks', once loaded
	sites    *[numAhs]js.FrameSite
	ticks    *tickContexts  // the nextTick queue's
	resource *resourceClass // async_hooks' AsyncResource, once loaded
}

// newView is a new typed array made by the constructor ctor (a primordial) with n elements, as a
// View.
func newView(r *js.Runtime, ctor string, n int) (js.View, error) {
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.View{}, err
	}
	c, err := prim.Get(ctor)
	if err != nil {
		return js.View{}, err
	}
	size, err := r.ToValue(n)
	if err != nil {
		return js.View{}, err
	}
	arr, err := r.New(c, size)
	if err != nil {
		return js.View{}, err
	}
	v, ok := r.NewView(arr)
	if !ok {
		return js.View{}, fmt.Errorf("eventloop: no view of a new %s", ctor)
	}
	return v, nil
}

// hooks is the loop's AsyncHooks, made with the binding.
func (loop *EventLoop) hooks() (*asyncHooks, error) {
	if loop.async != nil {
		return loop.async, nil
	}
	if _, err := builtin.Binding(loop.vm, "async_wrap"); err != nil {
		return nil, err
	}
	return loop.async, nil
}

func asyncWrapBinding(r *js.Runtime) (js.Value, error) {
	loop := Get(r)
	if loop == nil {
		return js.Value{}, nerrors.Throw(r.NewError("Error", "internalBinding('async_wrap') needs an event loop"))
	}
	h := &asyncHooks{}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	h.binding = o
	if h.fields, err = newView(r, "Uint32Array", kFieldsCount); err != nil {
		return js.Value{}, err
	}
	if h.idFields, err = newView(r, "Float64Array", kUidFieldsCount); err != nil {
		return js.Value{}, err
	}
	if h.idsStack, err = newView(r, "Float64Array", 16*2); err != nil {
		return js.Value{}, err
	}
	consts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range []struct {
		k string
		v int
	}{{"kInit", kInit}, {"kBefore", kBefore}, {"kAfter", kAfter}, {"kDestroy", kDestroy},
		{"kPromiseResolve", kPromiseResolve}, {"kTotals", kTotals}, {"kCheck", kCheck},
		{"kExecutionAsyncId", kExecutionAsyncId}, {"kTriggerAsyncId", kTriggerAsyncId},
		{"kAsyncIdCounter", kAsyncIdCounter}, {"kDefaultTriggerAsyncId", kDefaultTriggerAsyncId},
		{"kUsesExecutionAsyncResource", kUsesExecutionAsyncResource}, {"kStackLength", kStackLength}} {
		if err := consts.Set(c.k, c.v); err != nil {
			return js.Value{}, err
		}
	}
	providers, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i, p := range Providers {
		if err := providers.Set(p, i); err != nil {
			return js.Value{}, err
		}
	}
	// The registry behind registerDestroyHook: a resource collected before it was destroyed (its
	// propBag's destroyed not set) queues its destroy hook.
	cleanup, err := r.NewFunction("", func(call js.FunctionCall) (js.Value, error) {
		held := call.Argument(0)
		asyncID, err := held.Get("asyncId")
		if err != nil {
			return js.Value{}, err
		}
		bag, err := held.Get("propBag")
		if err != nil {
			return js.Value{}, err
		}
		if !bag.IsUndefined() {
			destroyed, err := bag.Get("destroyed")
			if err != nil || destroyed.ToBoolean() {
				return js.Value{}, err
			}
		}
		id, err := asyncID.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, loop.EmitDestroy(id)
	})
	if err != nil {
		return js.Value{}, err
	}
	g, err := r.GlobalObject()
	if err != nil {
		return js.Value{}, err
	}
	fr, err := g.Get("FinalizationRegistry")
	if err != nil {
		return js.Value{}, err
	}
	if h.registry, err = r.New(fr, cleanup); err != nil {
		return js.Value{}, err
	}
	// AsyncHooks::AsyncHooks.
	loop.async = h
	if err := h.clearStack(r); err != nil {
		return js.Value{}, err
	}
	h.fields.SetUint32(kCheck, 1)
	if builtin.OptionBool(r, "--no-force-async-hooks-checks") {
		h.fields.SetUint32(kCheck, h.fields.Uint32(kCheck)-1) // the Environment's no_force_checks
	}
	h.idFields.SetFloat64(kDefaultTriggerAsyncId, -1)
	h.idFields.SetFloat64(kAsyncIdCounter, 1)
	h.ticks = loop.tickCtx // the ticks queued before now get their contexts at the next flush

	fns := []struct {
		name string
		f    js.Func
	}{
		{"pushAsyncContext", func(call js.FunctionCall) (js.Value, error) {
			id, err := call.Argument(0).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			trigger, err := call.Argument(1).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, loop.pushAsyncContext(id, trigger, js.Value{})
		}},
		{"popAsyncContext", func(call js.FunctionCall) (js.Value, error) {
			id, err := call.Argument(0).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			more, err := loop.popAsyncContext(id)
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(more)
		}},
		{"executionAsyncResource", func(call js.FunctionCall) (js.Value, error) {
			i, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			if i >= 0 && int(i) < len(h.native) {
				return h.native[i], nil
			}
			return js.Value{}, nil
		}},
		{"clearAsyncIdStack", func(js.FunctionCall) (js.Value, error) {
			return js.Value{}, h.clearStack(r)
		}},
		{"queueDestroyAsyncId", func(call js.FunctionCall) (js.Value, error) {
			id, err := call.Argument(0).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, loop.EmitDestroy(id)
		}},
		{"setPromiseHooks", func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, h.setPromiseHooks(r, [numPromiseHooks]js.Value{call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3)})
		}},
		{"getPromiseHooks", func(js.FunctionCall) (js.Value, error) {
			out := make([]any, len(h.promiseHooks))
			for i, fn := range h.promiseHooks {
				out[i] = fn
			}
			return r.ToValue(out)
		}},
		{"registerDestroyHook", func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, loop.registerDestroyHook(h, call.Argument(0), call.Argument(1), call.Argument(2), len(call.Arguments) > 2)
		}},
	}
	for _, f := range fns {
		if err := goutil.SetFunc(r, o, f.name, f.f); err != nil {
			return js.Value{}, err
		}
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"async_hook_fields", h.fields.Array()}, {"async_id_fields", h.idFields.Array()},
		{"async_ids_stack", h.idsStack.Array()}, {"constants", consts}, {"Providers", providers}} {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// setPromiseHooks is the binding's setPromiseHooks(init, before, after, settled): the engine's
// promise hooks, a non-function leaving one off.
func (h *asyncHooks) setPromiseHooks(r *js.Runtime, hooks [numPromiseHooks]js.Value) error {
	for i, fn := range hooks {
		h.promiseHooks[i] = js.Value{}
		if fn.IsFunction() {
			h.promiseHooks[i] = fn.Keep()
		}
	}
	return r.SetPromiseHooks(h.promiseHooks[phInit], h.promiseHooks[phBefore], h.promiseHooks[phAfter], h.promiseHooks[phSettled])
}

func (h *asyncHooks) clearStack(r *js.Runtime) error {
	h.flushTicks()
	h.native = nil
	h.idFields.SetFloat64(kExecutionAsyncId, 0)
	h.idFields.SetFloat64(kTriggerAsyncId, 0)
	h.fields.SetUint32(kStackLength, 0)
	return nil
}

// pushAsyncContext is AsyncHooks::push_async_context.
func (loop *EventLoop) pushAsyncContext(id, trigger float64, resource js.Value) error {
	h, err := loop.hooks()
	if err != nil {
		return err
	}
	if h.fields.Uint32(kCheck) > 0 {
		const fn = "void node::AsyncHooks::push_async_context(double, double, v8::Local<v8::Object>)"
		switch {
		case !(id >= -1):
			return loop.CheckFailed(fn, "../src/env.cc:130", "(async_id) >= (-1)")
		case !(trigger >= -1):
			return loop.CheckFailed(fn, "../src/env.cc:131", "(trigger_async_id) >= (-1)")
		}
	}
	return h.push(loop.vm, id, trigger, resource)
}

// push is pushAsyncContext (lib/internal/async_hooks.js): push_async_context without its checks.
// The context holds resource until it is popped.
func (h *asyncHooks) push(r *js.Runtime, id, trigger float64, resource js.Value) error {
	h.flushTicks()
	return h.pushFlushed(r, id, trigger, resource)
}

// pushFlushed is push with the ticks' contexts given out already.
func (h *asyncHooks) pushFlushed(r *js.Runtime, id, trigger float64, resource js.Value) error {
	f, ids, stack := h.views()
	if f == nil {
		return nil
	}
	if n := int(f[kStackLength]) + 1; n*2 > len(stack) {
		if err := h.reserve(r, n); err != nil {
			return err
		}
		if f, ids, stack = h.views(); f == nil {
			return nil
		}
	}
	h.pushOnto(f, ids, stack, id, trigger, resource)
	return nil
}

// reserve makes the stack room for n contexts.
func (h *asyncHooks) reserve(r *js.Runtime, n int) error {
	for n*2 > len(h.idsStack.Bytes())/8 {
		if err := h.grow(r); err != nil {
			return err
		}
	}
	return nil
}

// pushReserved is pushFlushed onto a stack with room for it.
func (h *asyncHooks) pushReserved(id, trigger float64, resource js.Value) {
	if f, ids, stack := h.views(); f != nil {
		h.pushOnto(f, ids, stack, id, trigger, resource)
	}
}

// pushOnto is pushReserved onto the views of a stack with room for it.
func (h *asyncHooks) pushOnto(f []uint32, ids, stack []float64, id, trigger float64, resource js.Value) {
	offset := int(f[kStackLength])
	if 2*offset+1 < len(stack) {
		stack[2*offset], stack[2*offset+1] = ids[kExecutionAsyncId], ids[kTriggerAsyncId]
	}
	f[kStackLength] = uint32(offset + 1)
	ids[kExecutionAsyncId], ids[kTriggerAsyncId] = id, trigger
	if !resource.IsUndefined() {
		for len(h.native) < offset+1 {
			h.native = append(h.native, js.Value{})
		}
		clear(h.native[offset+1:])
		h.native = h.native[:offset+1]
		h.native[offset] = resource
	}
}

// grow is AsyncHooks::grow_async_ids_stack: a stack three times the size, given to the binding.
func (h *asyncHooks) grow(r *js.Runtime) error {
	saved := append([]byte(nil), h.idsStack.Bytes()...)
	grown, err := newView(r, "Float64Array", len(saved)/8*3)
	if err != nil {
		return err
	}
	copy(grown.Bytes(), saved)
	h.idsStack = grown
	return h.binding.Set("async_ids_stack", grown.Array())
}

// popAsyncContext is AsyncHooks::pop_async_context.
func (loop *EventLoop) popAsyncContext(id float64) (bool, error) {
	h, err := loop.hooks()
	if err != nil {
		return false, err
	}
	more, ok := h.pop(id)
	if !ok {
		return false, loop.failCorruptedAsyncStack(h.executionID(), id)
	}
	return more, nil
}

// pop is pop_async_context but for its crash: false, the stack as it was, when another context
// than id's is on top while the checks are on.
func (h *asyncHooks) pop(id float64) (more, ok bool) {
	h.flushTicks()
	f, ids, stack := h.views()
	if f == nil || f[kStackLength] == 0 {
		return false, true
	}
	if f[kCheck] > 0 && ids[kExecutionAsyncId] != id {
		return false, false
	}
	offset := int(f[kStackLength]) - 1
	if 2*offset+1 < len(stack) {
		ids[kExecutionAsyncId], ids[kTriggerAsyncId] = stack[2*offset], stack[2*offset+1]
	} else {
		ids[kExecutionAsyncId], ids[kTriggerAsyncId] = 0, 0
	}
	f[kStackLength] = uint32(offset)
	if offset < len(h.native) {
		clear(h.native[offset:])
		h.native = h.native[:offset]
	}
	return offset > 0, true
}

// views are the fields, the id fields and the id stack as their elements, valid until the next
// allocation or JavaScript call; nil fields when a buffer was detached from under them.
func (h *asyncHooks) views() (fields []uint32, ids, stack []float64) {
	fields, ids = h.fields.Uint32s(), h.idFields.Float64s()
	if len(fields) < kFieldsCount || len(ids) < kUidFieldsCount {
		return nil, nil, nil
	}
	return fields, ids, h.idsStack.Float64s()
}

// emit runs the before or after hooks with id when there are any (AsyncWrap::EmitBefore and
// EmitAfter).
func (loop *EventLoop) emit(h *asyncHooks, kind int, id float64) error {
	if !h.hooked(kind) {
		return nil
	}
	return loop.emitHook(h, kind, loop.vm.Number(id))
}

// hooked reports whether hooks of kind are on: counted, and internal/async_hooks, which runs them,
// loaded.
func (h *asyncHooks) hooked(kind int) bool { return h.js != nil && h.has(kind) }

// keepTop keeps the resource of the innermost context, for a context that outlives the call that
// pushed it, which failed before popping it.
func (h *asyncHooks) keepTop() {
	if n := len(h.native); n > 0 {
		h.native[n-1] = h.native[n-1].Keep()
	}
}

// EmitDestroy queues id for the destroy hooks, which run from an unref'd native immediate
// (AsyncWrap::EmitDestroy, DestroyAsyncIdsCallback).
func (loop *EventLoop) EmitDestroy(id float64) error {
	h, err := loop.hooks()
	if err != nil {
		return err
	}
	if h.fields.Uint32(kDestroy) == 0 {
		return nil
	}
	if len(h.destroyIds) == 0 {
		loop.nativeImmediates = append(loop.nativeImmediates, func() error {
			for len(h.destroyIds) > 0 {
				if h.fields.Uint32(kDestroy) == 0 {
					h.destroyIds = nil
					return nil
				}
				ids := h.destroyIds
				h.destroyIds = nil
				if h.js == nil {
					return nil
				}
				for _, id := range ids {
					if err := loop.emitHook(h, kDestroy, loop.vm.Number(id)); err != nil {
						return err
					}
				}
			}
			return nil
		})
	}
	h.destroyIds = append(h.destroyIds, id)
	return nil
}

// An AsyncWrap is a resource's async identity (src/async_wrap.cc): its object, ids and provider, and
// the async context frame current when it was made, which its callbacks run in. It keeps its object
// as BaseObject keeps its wrapper, strongly until MakeWeak.
type AsyncWrap struct {
	loop      *EventLoop
	object    js.Global
	Provider  int
	ID        float64
	TriggerID float64
	frame     js.Value // the frame of a wrap with no object; an object's is its private slot
}

// asyncFrameKey is the private slot of a wrap's object that holds the async context frame current
// when the wrap was made, so the frame lives as long as the object does and takes no pin.
var asyncFrameKey = js.NewPrivate("async_wrap_frame")

// enterFrame makes the wrap's frame current. Call it in a handle scope.
func (w *AsyncWrap) enterFrame(r *js.Runtime) {
	frame := w.frame
	if obj := w.Object(); obj.IsObject() {
		if f, err := obj.GetPrivate(asyncFrameKey); err == nil {
			frame = f
		}
	}
	r.SetContinuationData(frame)
}

// NewAsyncWrap gives object a new async id (AsyncWrap::AsyncReset) and runs the init hooks.
func (loop *EventLoop) NewAsyncWrap(object js.Value, provider int) (*AsyncWrap, error) {
	w := &AsyncWrap{loop: loop, Provider: provider, ID: -1}
	if object.IsObject() {
		g, err := loop.vm.NewGlobal(object)
		if err != nil {
			return nil, err
		}
		w.object = g
		err = loop.vm.HandleScope(func() error {
			frame, err := loop.vm.ContinuationData()
			if err != nil {
				return err
			}
			return object.SetPrivate(asyncFrameKey, frame)
		})
		if err != nil {
			return nil, err
		}
	} else {
		w.frame = loop.currentFrame()
	}
	return w, loop.AsyncReset(w, object, -1)
}

// Object is the resource's object, undefined once the collector took it.
func (w *AsyncWrap) Object() js.Value {
	v, _ := w.object.Value()
	return v
}

// MakeWeak lets the collector take the object once JS no longer refers to it (BaseObject::MakeWeak):
// a handle once closed, a request done, an object only JS keeps alive.
func (w *AsyncWrap) MakeWeak() { w.object.SetWeak() }

// OnCollect runs fn once the collector has taken obj, as BaseObject's weak callback runs
// OnGCCollect: an open handle wrap's closes its handle then.
func (loop *EventLoop) OnCollect(obj js.Value, fn func() error) error {
	r := loop.vm
	if loop.collectFns == nil {
		prim, err := builtin.Primordials(r)
		if err != nil {
			return err
		}
		ctor, err := prim.Get("FinalizationRegistry")
		if err != nil {
			return err
		}
		if loop.collectRegister, err = prim.Get("FinalizationRegistryPrototypeRegister"); err != nil {
			return err
		}
		cleanup, err := r.NewFunction("", func(call js.FunctionCall) (js.Value, error) {
			id, _ := call.Argument(0).ToNumber()
			f := loop.collectFns[id]
			delete(loop.collectFns, id)
			if f == nil {
				return js.Value{}, nil
			}
			return js.Value{}, f()
		})
		if err != nil {
			return err
		}
		reg, err := r.New(ctor, cleanup)
		if err != nil {
			return err
		}
		loop.collected, loop.collectRegister = reg.Keep(), loop.collectRegister.Keep()
		loop.collectFns = map[float64]func() error{}
	}
	loop.collectSeq++
	id, err := r.ToValue(loop.collectSeq)
	if err != nil {
		return err
	}
	if _, err := r.Call(loop.collectRegister, js.Value{}, loop.collected, obj, id); err != nil {
		return err
	}
	loop.collectFns[loop.collectSeq] = fn
	return nil
}

// ClearWeak keeps the object alive again until MakeWeak, while it has work in flight.
func (w *AsyncWrap) ClearWeak() { w.object.ClearWeak() }

// Reset is the binding's asyncReset: a new id (executionID unless it is -1), init hooks with
// resource.
func (w *AsyncWrap) Reset(resource js.Value, executionID float64) error {
	return w.loop.AsyncReset(w, resource, executionID)
}

// AsyncReset is AsyncWrap::AsyncReset: the destroy hook for the old id, a new id (executionID when
// it is not -1), the default trigger id, and the init hooks with resource.
func (loop *EventLoop) AsyncReset(w *AsyncWrap, resource js.Value, executionID float64) error {
	r := loop.vm
	h, err := loop.hooks()
	if err != nil {
		return err
	}
	if w.ID != -1 {
		if err := loop.EmitDestroy(w.ID); err != nil {
			return err
		}
	}
	if executionID == -1 {
		executionID = h.newAsyncID()
	}
	w.ID = executionID
	w.TriggerID = h.defaultTrigger()
	if !h.hooked(kInit) {
		return nil
	}
	typ, err := r.ToValue(Providers[w.Provider])
	if err != nil {
		return err
	}
	return loop.emitInitNative(h, resource, r.Number(w.ID), typ, r.Number(w.TriggerID), resource)
}

func (loop *EventLoop) defaultTriggerID(h *asyncHooks) float64 { return h.defaultTrigger() }

// WithDefaultTrigger runs fn with id as the default trigger id (DefaultTriggerAsyncIdScope).
func (loop *EventLoop) WithDefaultTrigger(id float64, fn func() error) error {
	h, err := loop.hooks()
	if err != nil {
		return err
	}
	old := h.idFields.Float64(kDefaultTriggerAsyncId)
	h.setDefaultTrigger(id)
	err = fn()
	h.setDefaultTrigger(old)
	return err
}

// MakeCallback is InternalMakeCallback: fn called on recv with args inside w's callback scope —
// its async context frame and ids pushed, the before and after hooks (or the async_hooks
// trampoline), and, as the outermost scope, the checkpoint when it closes.
//
// As the outermost scope, it reports an exception the call or the checkpoint throws while still in
// the scope (with w's async ids, as node's message listener sees them), and returns errUncaught.
func (loop *EventLoop) MakeCallback(w *AsyncWrap, recv, fn js.Value, args ...js.Value) (js.Value, error) {
	return loop.makeCallback(w, false, false, recv, fn, nil, args)
}

// MakeCallbackDirect is MakeCallback for a function fn whose Go body is body: the scope runs body
// itself, as a call of fn would, unless the async_hooks trampoline needs fn to call.
func (loop *EventLoop) MakeCallbackDirect(w *AsyncWrap, recv, fn js.Value, body js.Func, args ...js.Value) (js.Value, error) {
	return loop.makeCallback(w, false, false, recv, fn, body, args)
}

// MakeCallbackCaught is MakeCallback under a native TryCatch that is not verbose (JSStream's): an
// exception comes back as it is, after the scope closed, for the caller to report.
func (loop *EventLoop) MakeCallbackCaught(w *AsyncWrap, recv, fn js.Value, args ...js.Value) (js.Value, error) {
	return loop.makeCallback(w, false, true, recv, fn, nil, args)
}

// CallInScope is fn in w's callback scope without the task queues (InternalCallbackScope with
// kSkipTaskQueues, around a call node's C++ makes itself): the frame, ids and hooks, no checkpoint.
func (loop *EventLoop) CallInScope(w *AsyncWrap, recv, fn js.Value, args ...js.Value) (js.Value, error) {
	return loop.makeCallback(w, true, false, recv, fn, nil, args)
}

// CallInScopeDirect is CallInScope for a function fn whose Go body is body, as MakeCallbackDirect.
func (loop *EventLoop) CallInScopeDirect(w *AsyncWrap, recv, fn js.Value, body js.Func, args ...js.Value) (js.Value, error) {
	return loop.makeCallback(w, true, false, recv, fn, body, args)
}

// makeCallback is InternalCallbackScope around fn's call, in a handle scope: the Values it makes on
// the way, the hooks' arguments and the async context's, die with it, and only the result escapes.
// body, when there is one, is fn's Go body.
func (loop *EventLoop) makeCallback(w *AsyncWrap, skipTicks, caught bool, recv, fn js.Value, body js.Func, args []js.Value) (js.Value, error) {
	return loop.vm.EscapableHandleScope(func() (js.Value, error) {
		return loop.callbackScope(w, skipTicks, caught, recv, fn, body, args)
	})
}

func (loop *EventLoop) callbackScope(w *AsyncWrap, skipTicks, caught bool, recv, fn js.Value, body js.Func, args []js.Value) (js.Value, error) {
	r := loop.vm
	h, err := loop.hooks()
	if err != nil {
		return js.Value{}, err
	}
	skipHooks := false
	useTrampoline := false
	if h.trampoline && !skipTicks {
		skipHooks = true
		useTrampoline = h.fields.Uint32(kBefore)+h.fields.Uint32(kAfter)+h.fields.Uint32(kUsesExecutionAsyncResource) > 0
	}
	h.scopeDepth++
	defer func() { h.scopeDepth-- }()
	prior, err := r.ContinuationData()
	if err != nil {
		return js.Value{}, err
	}
	w.enterFrame(r)
	if err := loop.pushAsyncContext(w.ID, w.TriggerID, w.Object()); err != nil {
		return js.Value{}, err
	}
	if w.ID != 0 && !skipHooks {
		if err := loop.emit(h, kBefore, w.ID); err != nil {
			loop.popAsyncContext(w.ID) // the scope closes on every path, as node's does
			r.SetContinuationData(prior)
			return js.Value{}, err
		}
	}
	var ret js.Value
	if useTrampoline {
		ret, err = loop.callbackTrampoline(h, recv, w.ID, fn, body, args)
	} else if body != nil {
		ret, err = loop.vm.CallFunc(body, recv, args...)
	} else {
		ret, err = fn.Call(recv, args...)
	}
	failed := err != nil
	if !failed && w.ID != 0 && !skipHooks {
		err = loop.emit(h, kAfter, w.ID)
		failed = err != nil
	}
	if failed && h.scopeDepth == 1 && !caught {
		loop.HandleError(err)
		err = errUncaught
	}
	if _, perr := loop.popAsyncContext(w.ID); perr != nil && err == nil {
		err = perr
	}
	r.SetContinuationData(prior)
	if failed || err != nil {
		return js.Value{}, err
	}
	if h.scopeDepth > 1 || skipTicks || loop.stopping() {
		return ret, nil
	}
	if err = loop.checkpoint(); err != nil {
		if !caught {
			loop.HandleError(err)
			err = errUncaught
		}
		return js.Value{}, err
	}
	return ret, nil
}

// installAsyncHooks is the async_hooks part of node's bootstrap (lib/internal/bootstrap/node.js),
// whose setupHooks gives AsyncWrap internal/async_hooks' native hooks: here AsyncWrap calls them in
// Go. What is left is the resource of the main script's callback scope.
func (loop *EventLoop) installAsyncHooks() error {
	var err error
	loop.mainResource, err = loop.vm.NewObject()
	return err
}
