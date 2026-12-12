package eventloop

import (
	"encoding/binary"
	"fmt"
	"math"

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

// asyncHooks is Environment::AsyncHooks.
type asyncHooks struct {
	binding     js.Value
	fields      js.Value // Uint32Array(kFieldsCount)
	idFields    js.Value // Float64Array(kUidFieldsCount)
	idsStack    js.Value // Float64Array, grown by three when full
	jsResources js.Value // execution_async_resources, the JS side's
	native      []js.Value

	init, before, after, destroy js.Value
	promiseResolve               js.Value
	trampoline                   js.Value
	promiseHooks                 [4]js.Value

	destroyIds []float64
	registry   js.Value // the FinalizationRegistry behind registerDestroyHook

	scopeDepth int // async_callback_scope_depth
}

func (h *asyncHooks) u32(r *js.Runtime, arr js.Value, i int) uint32 {
	b, ok := r.Bytes(arr)
	if !ok || len(b) < 4*(i+1) {
		return 0
	}
	return binary.NativeEndian.Uint32(b[4*i:])
}

func (h *asyncHooks) setU32(r *js.Runtime, arr js.Value, i int, v uint32) {
	if b, ok := r.Bytes(arr); ok && len(b) >= 4*(i+1) {
		binary.NativeEndian.PutUint32(b[4*i:], v)
	}
}

func (h *asyncHooks) f64(r *js.Runtime, arr js.Value, i int) float64 {
	b, ok := r.Bytes(arr)
	if !ok || len(b) < 8*(i+1) {
		return 0
	}
	return math.Float64frombits(binary.NativeEndian.Uint64(b[8*i:]))
}

func (h *asyncHooks) setF64(r *js.Runtime, arr js.Value, i int, v float64) {
	if b, ok := r.Bytes(arr); ok && len(b) >= 8*(i+1) {
		binary.NativeEndian.PutUint64(b[8*i:], math.Float64bits(v))
	}
}

func (h *asyncHooks) stackLen(r *js.Runtime) int {
	b, ok := r.Bytes(h.idsStack)
	if !ok {
		return 0
	}
	return len(b) / 8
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
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	typed := func(name string, n int) (js.Value, error) {
		ctor, err := prim.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		size, err := r.ToValue(n)
		if err != nil {
			return js.Value{}, err
		}
		return r.New(ctor, size)
	}
	if h.fields, err = typed("Uint32Array", kFieldsCount); err != nil {
		return js.Value{}, err
	}
	if h.idFields, err = typed("Float64Array", kUidFieldsCount); err != nil {
		return js.Value{}, err
	}
	if h.idsStack, err = typed("Float64Array", 16*2); err != nil {
		return js.Value{}, err
	}
	if h.jsResources, err = r.NewArray(); err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"async_hook_fields", h.fields}, {"async_id_fields", h.idFields}, {"async_ids_stack", h.idsStack},
		{"execution_async_resources", h.jsResources}} {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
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
	if err := o.Set("constants", consts); err != nil {
		return js.Value{}, err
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
	if err := o.Set("Providers", providers); err != nil {
		return js.Value{}, err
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
	h.setU32(r, h.fields, kCheck, 1)
	h.setF64(r, h.idFields, kDefaultTriggerAsyncId, -1)
	h.setF64(r, h.idFields, kAsyncIdCounter, 1)

	fns := []struct {
		name string
		f    js.Func
	}{
		{"setupHooks", func(call js.FunctionCall) (js.Value, error) {
			fns := call.Argument(0)
			var err error
			for _, p := range []struct {
				k string
				v *js.Value
			}{{"init", &h.init}, {"before", &h.before}, {"after", &h.after}, {"destroy", &h.destroy},
				{"promise_resolve", &h.promiseResolve}} {
				if *p.v, err = fns.Get(p.k); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, nil
		}},
		{"setCallbackTrampoline", func(call js.FunctionCall) (js.Value, error) {
			h.trampoline = js.Value{}
			if fn := call.Argument(0); fn.IsFunction() {
				h.trampoline = fn
			}
			return js.Value{}, nil
		}},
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
		{"registerDestroyHook", func(call js.FunctionCall) (js.Value, error) {
			id, err := call.Argument(1).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			held, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			if err := held.Set("asyncId", id); err != nil {
				return js.Value{}, err
			}
			if len(call.Arguments) > 2 {
				if err := held.Set("propBag", call.Argument(2)); err != nil {
					return js.Value{}, err
				}
			}
			register, err := h.registry.Get("register")
			if err != nil {
				return js.Value{}, err
			}
			return register.Call(h.registry, call.Argument(0), held)
		}},
		{"setPromiseHooks", func(call js.FunctionCall) (js.Value, error) {
			for i := range h.promiseHooks {
				h.promiseHooks[i] = js.Value{}
				if fn := call.Argument(i); fn.IsFunction() {
					h.promiseHooks[i] = fn
				}
			}
			return js.Value{}, r.SetPromiseHooks(h.promiseHooks[0], h.promiseHooks[1], h.promiseHooks[2], h.promiseHooks[3])
		}},
		{"getPromiseHooks", func(js.FunctionCall) (js.Value, error) {
			out := make([]any, len(h.promiseHooks))
			for i, fn := range h.promiseHooks {
				out[i] = fn
			}
			return r.ToValue(out)
		}},
	}
	for _, f := range fns {
		if err := goutil.SetFunc(r, o, f.name, f.f); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func (h *asyncHooks) clearStack(r *js.Runtime) error {
	if h.jsResources.IsObject() {
		if err := h.jsResources.Set("length", 0); err != nil {
			return err
		}
	}
	h.native = nil
	h.setF64(r, h.idFields, kExecutionAsyncId, 0)
	h.setF64(r, h.idFields, kTriggerAsyncId, 0)
	h.setU32(r, h.fields, kStackLength, 0)
	return nil
}

// pushAsyncContext is AsyncHooks::push_async_context.
func (loop *EventLoop) pushAsyncContext(id, trigger float64, resource js.Value) error {
	r := loop.vm
	h, err := loop.hooks()
	if err != nil {
		return err
	}
	if h.u32(r, h.fields, kCheck) > 0 && (!(id >= -1) || !(trigger >= -1)) {
		return loop.Abort(134, fmt.Sprintf("Assertion failed: async_id >= -1 (async id %v, trigger %v)", id, trigger))
	}
	offset := int(h.u32(r, h.fields, kStackLength))
	if offset*2 >= h.stackLen(r) {
		if err := h.grow(r); err != nil {
			return err
		}
	}
	h.setF64(r, h.idsStack, 2*offset, h.f64(r, h.idFields, kExecutionAsyncId))
	h.setF64(r, h.idsStack, 2*offset+1, h.f64(r, h.idFields, kTriggerAsyncId))
	h.setU32(r, h.fields, kStackLength, uint32(offset+1))
	h.setF64(r, h.idFields, kExecutionAsyncId, id)
	h.setF64(r, h.idFields, kTriggerAsyncId, trigger)
	if !resource.IsUndefined() {
		for len(h.native) < offset+1 {
			h.native = append(h.native, js.Value{})
		}
		clear(h.native[offset+1:])
		h.native = h.native[:offset+1]
		h.native[offset] = resource
	}
	return nil
}

// grow is AsyncHooks::grow_async_ids_stack: a stack three times the size, given to the binding.
func (h *asyncHooks) grow(r *js.Runtime) error {
	old, ok := r.Bytes(h.idsStack)
	if !ok {
		return nil
	}
	saved := append([]byte(nil), old...)
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	ctor, err := prim.Get("Float64Array")
	if err != nil {
		return err
	}
	size, err := r.ToValue(len(saved) / 8 * 3)
	if err != nil {
		return err
	}
	grown, err := r.New(ctor, size)
	if err != nil {
		return err
	}
	if b, ok := r.Bytes(grown); ok {
		copy(b, saved)
	}
	h.idsStack = grown.Keep()
	return h.binding.Set("async_ids_stack", grown)
}

// popAsyncContext is AsyncHooks::pop_async_context.
func (loop *EventLoop) popAsyncContext(id float64) (bool, error) {
	r := loop.vm
	h, err := loop.hooks()
	if err != nil {
		return false, err
	}
	if h.u32(r, h.fields, kStackLength) == 0 {
		return false, nil
	}
	if h.u32(r, h.fields, kCheck) > 0 && h.f64(r, h.idFields, kExecutionAsyncId) != id {
		return false, loop.Abort(1, fmt.Sprintf("Error: async hook stack has become corrupted (actual: %.f, expected: %.f)",
			h.f64(r, h.idFields, kExecutionAsyncId), id))
	}
	offset := int(h.u32(r, h.fields, kStackLength)) - 1
	h.setF64(r, h.idFields, kExecutionAsyncId, h.f64(r, h.idsStack, 2*offset))
	h.setF64(r, h.idFields, kTriggerAsyncId, h.f64(r, h.idsStack, 2*offset+1))
	h.setU32(r, h.fields, kStackLength, uint32(offset))
	if offset < len(h.native) {
		clear(h.native[offset:])
		h.native = h.native[:offset]
	}
	n, err := h.jsResources.Get("length")
	if err != nil {
		return false, err
	}
	if l, err := n.ToInteger(); err == nil && int(l) > offset {
		if err := h.jsResources.Set("length", offset); err != nil {
			return false, err
		}
	}
	return h.u32(r, h.fields, kStackLength) > 0, nil
}

// emit calls a before or after hook with id when any is registered (AsyncWrap::Emit).
func (loop *EventLoop) emit(h *asyncHooks, kind int, fn js.Value, id float64) error {
	if h.u32(loop.vm, h.fields, kind) == 0 || !fn.IsFunction() {
		return nil
	}
	v, err := loop.vm.ToValue(id)
	if err != nil {
		return err
	}
	_, err = fn.Call(js.Value{}, v)
	return err
}

// EmitDestroy queues id for the destroy hooks, which run from an unref'd native immediate
// (AsyncWrap::EmitDestroy, DestroyAsyncIdsCallback).
func (loop *EventLoop) EmitDestroy(id float64) error {
	h, err := loop.hooks()
	if err != nil {
		return err
	}
	if h.u32(loop.vm, h.fields, kDestroy) == 0 {
		return nil
	}
	if len(h.destroyIds) == 0 {
		loop.nativeImmediates = append(loop.nativeImmediates, func() error {
			for len(h.destroyIds) > 0 {
				if h.u32(loop.vm, h.fields, kDestroy) == 0 {
					h.destroyIds = nil
					return nil
				}
				ids := h.destroyIds
				h.destroyIds = nil
				if !h.destroy.IsFunction() {
					return nil
				}
				for _, id := range ids {
					v, err := loop.vm.ToValue(id)
					if err != nil {
						return err
					}
					if _, err := h.destroy.Call(js.Value{}, v); err != nil {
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
		executionID = h.f64(r, h.idFields, kAsyncIdCounter) + 1
		h.setF64(r, h.idFields, kAsyncIdCounter, executionID)
	}
	w.ID = executionID
	w.TriggerID = loop.defaultTriggerID(h)
	if h.u32(r, h.fields, kInit) == 0 || !h.init.IsFunction() {
		return nil
	}
	id, err := r.ToValue(w.ID)
	if err != nil {
		return err
	}
	typ, err := r.ToValue(Providers[w.Provider])
	if err != nil {
		return err
	}
	trigger, err := r.ToValue(w.TriggerID)
	if err != nil {
		return err
	}
	_, err = h.init.Call(js.Value{}, id, typ, trigger, resource)
	return err
}

func (loop *EventLoop) defaultTriggerID(h *asyncHooks) float64 {
	r := loop.vm
	if t := h.f64(r, h.idFields, kDefaultTriggerAsyncId); t >= 0 {
		return t
	}
	return h.f64(r, h.idFields, kExecutionAsyncId)
}

// WithDefaultTrigger runs fn with id as the default trigger id (DefaultTriggerAsyncIdScope).
func (loop *EventLoop) WithDefaultTrigger(id float64, fn func() error) error {
	h, err := loop.hooks()
	if err != nil {
		return err
	}
	r := loop.vm
	old := h.f64(r, h.idFields, kDefaultTriggerAsyncId)
	h.setF64(r, h.idFields, kDefaultTriggerAsyncId, id)
	err = fn()
	h.setF64(r, h.idFields, kDefaultTriggerAsyncId, old)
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
	if h.trampoline.IsFunction() && !skipTicks {
		skipHooks = true
		useTrampoline = h.u32(r, h.fields, kBefore)+h.u32(r, h.fields, kAfter)+h.u32(r, h.fields, kUsesExecutionAsyncResource) > 0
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
		if err := loop.emit(h, kBefore, h.before, w.ID); err != nil {
			loop.popAsyncContext(w.ID) // the scope closes on every path, as node's does
			r.SetContinuationData(prior)
			return js.Value{}, err
		}
	}
	var ret js.Value
	if useTrampoline {
		id, err := r.ToValue(w.ID)
		if err != nil {
			return js.Value{}, err
		}
		ret, err = h.trampoline.Call(recv, append([]js.Value{id, w.Object(), fn}, args...)...)
	} else if body != nil {
		ret, err = body(js.FunctionCall{This: recv, Arguments: args})
	} else {
		ret, err = fn.Call(recv, args...)
	}
	failed := err != nil
	if !failed && w.ID != 0 && !skipHooks {
		err = loop.emit(h, kAfter, h.after, w.ID)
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

// installAsyncHooks is the async_hooks part of node's bootstrap (lib/internal/bootstrap/node.js):
// the callbacks AsyncWrap calls when there are hooks, set before anything can hijack setupHooks.
func (loop *EventLoop) installAsyncHooks() error {
	internal, err := builtin.Require(loop.vm, "internal/async_hooks")
	if err != nil {
		return err
	}
	native, err := internal.Get("nativeHooks")
	if err != nil {
		return err
	}
	binding, err := builtin.Binding(loop.vm, "async_wrap")
	if err != nil {
		return err
	}
	setup, err := binding.Get("setupHooks")
	if err != nil {
		return err
	}
	if _, err := setup.Call(binding, native); err != nil {
		return err
	}
	loop.mainResource, err = loop.vm.NewObject()
	return err
}
