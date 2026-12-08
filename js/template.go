package js

import (
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/value"
)

// A FunctionTemplate makes functions that share one Go function and each carry their own data, as
// V8's Function::New(context, callback, data) makes them: every call gets its function's data as
// FunctionCall.Data. A function costs an object, not a host-table entry or a Go closure, and its
// data lives on it in the arena, so functions Go makes per call (listeners, callbacks) pin nothing
// and the cycles they close (an emitter, its listener and the emitter in the listener's data) are
// the collector's to break. fn keeps per-function state in the data, never in Go.
type FunctionTemplate struct {
	r     *Runtime
	proto Value
}

// NewFunctionTemplate makes the template for functions named name, of length length, that `new`
// refuses, calling fn as scoped host functions (NewScopedFunction).
func (r *Runtime) NewFunctionTemplate(name string, length int, fn Func) (*FunctionTemplate, error) {
	proto, err := r.NewScopedMethod(name, length, func(c FunctionCall) (Value, error) {
		c.Data = r.scoped(r.vm.HostData())
		return fn(c)
	})
	if err != nil {
		return nil, err
	}
	return &FunctionTemplate{r: r, proto: proto.Keep()}, nil
}

// New makes a function of t carrying data, an object.
func (t *FunctionTemplate) New(data Value) (Value, error) {
	r := t.r
	d, err := r.raw(data)
	if err != nil {
		return Value{}, err
	}
	p, err := r.raw(t.proto)
	if err != nil {
		return Value{}, err
	}
	return r.alloc(func() (Value, error) { return r.wrapErr(r.vm.NewHostInstance(p, d)) })
}

// An ObjectTemplate makes objects with the hooks of V8's ObjectTemplate (docs/81): named and indexed
// interceptors (SetHandler), a call handler (SetCallAsFunctionHandler), the [[IsHTMLDDA]] slot
// (MarkAsUndetectable), the hooks a browser builds document.all from.
// SetCodeLike makes its instances code-like.
type ObjectTemplate struct {
	r              *Runtime
	named, indexed Interceptor
	call           *FunctionTemplate
	undetectable   bool
	codeLike       bool
}

// NewObjectTemplate makes a template for ordinary objects.
func (r *Runtime) NewObjectTemplate() *ObjectTemplate { return &ObjectTemplate{r: r} }

// SetHandler makes instances intercept their string and symbol keys through named and their
// array-index keys through indexed, either nil to intercept none, as NewInterceptedObject does.
func (t *ObjectTemplate) SetHandler(named, indexed Interceptor) { t.named, t.indexed = named, indexed }

// SetCallAsFunctionHandler makes instances callable: a call runs fn, its FunctionCall.Data the object
// called (V8's Holder). An instance is no function: it has no own length or name, and `new` throws.
func (t *ObjectTemplate) SetCallAsFunctionHandler(fn Func) error {
	ft, err := t.r.NewFunctionTemplate("", 0, fn)
	if err != nil {
		return err
	}
	t.call = ft
	return nil
}

// MarkAsUndetectable gives instances ECMAScript's [[IsHTMLDDA]] slot (Annex B.3.6): typeof is
// "undefined", ToBoolean false, and == equal to null and undefined.
func (t *ObjectTemplate) MarkAsUndetectable() { t.undetectable = true }

// SetCodeLike makes instances code-like, as V8's ObjectTemplate::SetCodeLike does for the TC39
// dynamic code brand checks: eval and the Function constructors tell the code generation callback
// (SetModifyCodeGenerationFromStringsCallback) so, and eval compiles the source it gives for one
// rather than return the object.
func (t *ObjectTemplate) SetCodeLike() { t.codeLike = true }

// NewInstance makes an object of t whose prototype is proto, an object or null.
func (t *ObjectTemplate) NewInstance(proto Value) (Value, error) {
	r := t.r
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	p, err := r.raw(proto)
	if err != nil {
		return Value{}, err
	}
	var call value.Value
	if t.call != nil {
		if call, err = r.raw(t.call.proto); err != nil {
			return Value{}, err
		}
	}
	var n, i jsruntime.Interceptor
	if t.named != nil {
		n = &interceptorAdapter{r: r, ic: t.named}
	}
	if t.indexed != nil {
		i = &interceptorAdapter{r: r, ic: t.indexed}
	}
	return r.alloc(func() (Value, error) {
		return r.wrapErr(r.vm.NewTemplateInstance(n, i, call, t.undetectable, t.codeLike, p))
	})
}
