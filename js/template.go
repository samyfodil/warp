package js

import (
	"errors"
	"fmt"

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
	r       *Runtime
	proto   Value
	ctor    bool
	noProto bool
	legacy  bool
}

// NewConstructorTemplate is NewFunctionTemplate for functions `new` may call, as V8's
// FunctionTemplate makes them by default (ConstructorBehavior::kAllow): a construct's call sees its
// new.target as NewTarget, and New gives each function a prototype whose constructor it is, as a
// function expression is born with, unless RemovePrototype was called.
func (r *Runtime) NewConstructorTemplate(name string, length int, fn Func) (*FunctionTemplate, error) {
	body := func(c FunctionCall) (Value, error) {
		c.Data = r.scoped(r.vm.HostData())
		return fn(c)
	}
	proto, err := r.newDirectFunction(name, r.scopedHostFunc(body, true), &direct{fn: body, kind: scopedBody})
	if err != nil {
		return nil, err
	}
	x, err := r.raw(proto)
	if err != nil {
		return nil, err
	}
	if err := r.opErr(func() error { return r.vm.SetFunctionLength(x, float64(length)) }); err != nil {
		return nil, err
	}
	return &FunctionTemplate{r: r, proto: proto.Keep(), ctor: true}, nil
}

// RemovePrototype is V8's FunctionTemplate::RemovePrototype: the functions of a constructor template
// are born without a prototype, for one the host gives them itself.
func (t *FunctionTemplate) RemovePrototype() { t.noProto = true }

// LegacyAccessors makes the functions of a constructor template V8's API functions in full: born
// with their own arguments and caller, null, before their prototype, as V8 gives an API function
// the sloppy function map. A template for a function of JavaScript's, strict, leaves it unset.
func (t *FunctionTemplate) LegacyAccessors() { t.legacy = true }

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

// New makes a function of t carrying data, an object, or none when data is undefined.
func (t *FunctionTemplate) New(data Value) (Value, error) {
	r := t.r
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	d, err := r.raw(data)
	if err != nil {
		return Value{}, err
	}
	p, err := r.raw(t.proto)
	if err != nil {
		return Value{}, err
	}
	return r.alloc(func() (Value, error) {
		f, err := r.vm.NewHostInstance(p, d)
		switch {
		case err != nil || !t.ctor || t.noProto:
		case t.legacy:
			err = r.vm.MakeAPIConstructor(f)
		default:
			err = r.vm.MakeConstructorLazy(f)
		}
		return r.wrapErr(f, err)
	})
}

// An ObjectTemplate makes objects with the hooks of V8's ObjectTemplate (docs/81): named and indexed
// interceptors (SetHandler), a call handler (SetCallAsFunctionHandler) and the [[IsHTMLDDA]] slot
// (MarkAsUndetectable), the hooks a browser builds document.all from; code-like instances
// (SetCodeLike); and with its own data properties (Set). An instance of a template with properties
// and no hooks is born whole, by one copy of a boilerplate object, as V8 clones a template's cached
// instance and an object literal is born.
type ObjectTemplate struct {
	r              *Runtime
	named, indexed Interceptor
	call           *FunctionTemplate
	undetectable   bool
	codeLike       bool
	names, values  []Value                 // Set's, in its order
	boilerplate    uint32                  // the instances' boilerplate (TemplateBoilerplate), made by the first one
	keys           *jsruntime.InstanceKeys // the names as keys (TemplateKeys), made by the first Configure
}

// maxTemplateProps is the most properties of a template whose instances are copies of a boilerplate:
// one less than the keys at which an object keeps a hash index, which no copy may share.
const maxTemplateProps = 31

// NewObjectTemplate makes a template for ordinary objects.
func (r *Runtime) NewObjectTemplate() *ObjectTemplate { return &ObjectTemplate{r: r} }

// Set is V8's Template::Set(name, value): every instance gets an own data property name, a string or
// symbol, holding value, enumerable, configurable and writable, in the order of the calls. value is a
// primitive, as V8 requires: an object would be one object every instance shared. A name given twice
// is an error.
func (t *ObjectTemplate) Set(name, value Value) error {
	if value.IsObject() {
		return &EngineError{errors.New("ObjectTemplate.Set: the value is an object")}
	}
	for _, n := range t.names {
		if n.StrictEquals(name) {
			return &EngineError{fmt.Errorf("ObjectTemplate.Set: %s set twice", name.String())}
		}
	}
	if t.boilerplate != 0 {
		t.r.vm.ReleaseTemplateBoilerplate(t.boilerplate)
		t.boilerplate = 0
	}
	t.names, t.values = append(t.names, name.Keep()), append(t.values, value.Keep())
	t.keys = nil
	return nil
}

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
func (t *ObjectTemplate) NewInstance(proto Value) (Value, error) { return t.newInstance(proto, nil) }

// NewInstanceWith is NewInstance with the properties Set gave t's instances holding values instead,
// one per Set call in its order: the object NewInstance and setting each of them would make, born
// with them.
func (t *ObjectTemplate) NewInstanceWith(proto Value, values ...Value) (Value, error) {
	if len(values) != len(t.names) {
		return Value{}, &EngineError{fmt.Errorf("NewInstanceWith: %d values for %d properties", len(values), len(t.names))}
	}
	return t.newInstance(proto, values)
}

// newInstance is NewInstanceWith, or NewInstance when values is nil.
func (t *ObjectTemplate) newInstance(proto Value, values []Value) (Value, error) {
	r := t.r
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	p, err := r.raw(proto)
	if err != nil {
		return Value{}, err
	}
	if len(t.names) > 0 && len(t.names) <= maxTemplateProps && !t.hooked() {
		if t.boilerplate == 0 {
			if err := t.makeBoilerplate(p); err != nil {
				return Value{}, err
			}
		}
		return r.alloc(func() (Value, error) {
			vs, top, err := r.rawArgs(values)
			if err != nil {
				return Value{}, err
			}
			defer r.popRaw(top)
			return r.wrapErr(r.vm.BoilerplateInstance(t.boilerplate, p, vs))
		})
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
		if values == nil {
			values = t.values
		}
		names, err := r.rawSlice(t.names)
		if err != nil {
			return Value{}, err
		}
		vs, err := r.rawSlice(values)
		if err != nil {
			return Value{}, err
		}
		return r.wrapErr(r.vm.NewTemplateInstance(n, i, call, t.undetectable, t.codeLike, p, names, vs))
	})
}

// hooked reports whether t's instances have any of the hooks: interceptors, a call handler,
// [[IsHTMLDDA]], the code-like brand.
func (t *ObjectTemplate) hooked() bool {
	return t.named != nil || t.indexed != nil || t.call != nil || t.undetectable || t.codeLike
}

// Configure gives obj the properties Set gave t's instances, holding values instead (one per Set call,
// in its order), as V8 configures an API constructor's receiver from its instance template: obj, an
// ordinary extensible object with no own property yet, ends as if each were assigned to it in turn.
// ok is false, obj untouched, for any other obj, for a template with hooks, and when obj's prototype
// chain holds one of the names as an accessor or a read-only property, where assigning is no defining.
func (t *ObjectTemplate) Configure(obj Value, values ...Value) (ok bool, err error) {
	r := t.r
	if r.faultErr != nil {
		return false, r.faultErr
	}
	if len(values) != len(t.names) {
		return false, &EngineError{fmt.Errorf("Configure: %d values for %d properties", len(values), len(t.names))}
	}
	if t.hooked() || !obj.IsObject() {
		return false, nil
	}
	_, err = r.alloc(func() (Value, error) {
		o, err := r.raw(obj)
		if err != nil {
			return Value{}, err
		}
		vs, top, err := r.rawArgs(values)
		if err != nil {
			return Value{}, err
		}
		defer r.popRaw(top)
		return r.op(func() (value.Value, error) {
			if t.keys == nil {
				names, err := r.rawSlice(t.names)
				if err != nil {
					return value.Undefined, err
				}
				if t.keys, err = r.vm.TemplateKeys(names); err != nil {
					return value.Undefined, err
				}
			}
			ok, err = r.vm.ConfigureInstance(o, t.keys, vs)
			return value.Undefined, err
		})
	})
	return ok, err
}

// makeBoilerplate makes the boilerplate of t's instances, of prototype p.
func (t *ObjectTemplate) makeBoilerplate(p value.Value) error {
	r := t.r
	names, err := r.rawSlice(t.names)
	if err != nil {
		return err
	}
	values, err := r.rawSlice(t.values)
	if err != nil {
		return err
	}
	_, err = r.op(func() (value.Value, error) {
		var err error
		t.boilerplate, err = r.vm.TemplateBoilerplate(p, names, values)
		return value.Undefined, err
	})
	return err
}
