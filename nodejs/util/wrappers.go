package util

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// namedAt is the frames of the call at line and column of a function internal/util makes whose name
// property is name, as V8 names a frame by its function's name property.
func (u *internalUtil) namedAt(name string, line, col int) namedSite {
	key := namedKey{name, line, col}
	s, ok := u.namedSites[key]
	if !ok {
		s = namedSite{u.r.FrameSite(name, utilScript, line, col), u.r.ConstructFrameSite(name, utilScript, line, col)}
		u.namedSites[key] = s
	}
	return s
}

// frameName is the name V8 gives a frame of f: its name property when that is a string data
// property, otherwise def, the name its source gives it.
func frameName(f js.Value, def string) string {
	key, err := f.Runtime().ToValue("name")
	if err != nil {
		return def
	}
	v, isData, found, err := f.OwnDataProperty(key)
	if err != nil || !found || !isData || !v.IsString() {
		return def
	}
	return v.String()
}

// The data of a promisify wrapper: the wrapper, original, original[kCustomPromisifyArgsSymbol] and
// the wrapper's name.
const (
	promSelf = iota
	promOriginal
	promNames
	promName
)

// promisify is promisify(original).
func (u *internalUtil) promisify(c js.FunctionCall) (js.Value, error) {
	r := u.r
	original := c.Argument(0)
	if err := u.in(u.sites.promisifyValidate, c.This, u.promisifyFn, func() error {
		return nerrors.ValidateFunction(r, original, "original")
	}); err != nil {
		return js.Value{}, err
	}
	custom, err := original.GetKey(u.promisifyCustom)
	if err != nil {
		return js.Value{}, err
	}
	if custom.ToBoolean() {
		if err := u.in(u.sites.promisifyCustom, c.This, u.promisifyFn, func() error {
			return nerrors.ValidateFunction(r, custom, "util.promisify.custom")
		}); err != nil {
			return js.Value{}, err
		}
		return custom, u.in(u.sites.promisifyCustomDefine, c.This, u.promisifyFn, func() error {
			return custom.DefineDataProperty(u.promisifyCustom, custom, false, false, true)
		})
	}
	names, err := original.GetKey(u.promisifyArgs)
	if err != nil {
		return js.Value{}, err
	}
	data, err := r.NewArray(js.Value{}, original, names, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	fn, err := u.promisifiedT.New(data)
	if err != nil {
		return js.Value{}, err
	}
	if err := data.SetIndex(promSelf, fn); err != nil {
		return js.Value{}, err
	}
	if err := u.in(u.sites.promisifySetProto, c.This, u.promisifyFn, func() error {
		proto, err := original.Prototype()
		if err != nil {
			return err
		}
		return fn.SetPrototype(proto)
	}); err != nil {
		return js.Value{}, err
	}
	if err := fn.DefineDataProperty(u.promisifyCustom, fn, false, false, true); err != nil {
		return js.Value{}, err
	}
	descriptors, err := u.inV(u.sites.promisifyDescriptors, c.This, u.promisifyFn, func() (js.Value, error) {
		return u.callPrimordial("ObjectGetOwnPropertyDescriptors", original)
	})
	if err != nil {
		return js.Value{}, err
	}
	values, err := u.callPrimordial("ObjectValues", descriptors)
	if err != nil {
		return js.Value{}, err
	}
	n, err := values.Length()
	if err != nil {
		return js.Value{}, err
	}
	setProto, err := u.primordial("ObjectSetPrototypeOf")
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); i < n; i++ {
		d, err := values.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := u.call(setProto, d, u.null()); err != nil {
			return js.Value{}, err
		}
	}
	if _, err := u.inV(u.sites.promisifyCopy, c.This, u.promisifyFn, func() (js.Value, error) {
		return u.callPrimordial("ObjectDefineProperties", fn, descriptors)
	}); err != nil {
		return js.Value{}, err
	}
	return fn, data.SetIndex(promName, u.str(frameName(fn, "fn")))
}

// promisified is the call of a promisify wrapper: a promise the callback appended to the arguments
// settles, original called from the promise's executor.
func (u *internalUtil) promisified(c js.FunctionCall) (js.Value, error) {
	r, d := u.r, c.Data
	self, err := d.GetIndex(promSelf)
	if err != nil {
		return js.Value{}, err
	}
	original, err := d.GetIndex(promOriginal)
	if err != nil {
		return js.Value{}, err
	}
	names, err := d.GetIndex(promNames)
	if err != nil {
		return js.Value{}, err
	}
	name, err := d.GetIndex(promName)
	if err != nil {
		return js.Value{}, err
	}
	sites := u.namedAt(name.String(), 442, 12)
	site := sites.call
	if !c.NewTarget.IsUndefined() {
		site = sites.construct
	}
	return u.inV(site, c.This, self, func() (js.Value, error) {
		p, err := r.NewPendingPromise()
		if err != nil {
			return js.Value{}, err
		}
		cbData, err := r.NewArray(p, names)
		if err != nil {
			return js.Value{}, err
		}
		cb, err := u.callbackT.New(cbData)
		if err != nil {
			return js.Value{}, err
		}
		args := make([]js.Value, len(c.Arguments)+1)
		copy(args, c.Arguments)
		args[len(c.Arguments)] = cb
		return p, u.in(u.sites.promiseCtor, p, js.Value{}, func() error {
			err := u.in(u.sites.executorCall, js.Value{}, js.Value{}, func() error {
				res, err := u.reflectApply(original, c.This, args)
				if err != nil || !res.IsPromise() {
					return err
				}
				r.MoveFrame(u.sites.executorWarn)
				return u.emitWarning(u.str("Calling promisify on a function that returns a Promise is likely a mistake."),
					u.str("DeprecationWarning"), u.str("DEP0174"))
			})
			if v, ok := thrown(err); ok {
				return r.RejectPromise(p, v)
			}
			return err
		})
	})
}

// promisifyCallback is the callback a promisify wrapper appends, (err, ...values) => {...}: its data
// is the promise and the argument names.
func (u *internalUtil) promisifyCallback(c js.FunctionCall) (js.Value, error) {
	r := u.r
	p, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	if e := c.Argument(0); e.ToBoolean() {
		return js.Value{}, r.RejectPromise(p, e)
	}
	var values []js.Value
	if len(c.Arguments) > 1 {
		values = c.Arguments[1:]
	}
	names, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	if !names.IsUndefined() && len(values) > 1 {
		obj, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for i := int64(0); ; i++ {
			n, err := goutil.Get(r, names, u.str("length"))
			if err != nil {
				return js.Value{}, err
			}
			ok, err := lessThan(r, float64(i), n)
			if err != nil || !ok {
				if err != nil {
					return js.Value{}, err
				}
				break
			}
			key, err := names.GetIndex(i)
			if err != nil {
				return js.Value{}, err
			}
			var v js.Value
			if i < int64(len(values)) {
				v = values[i]
			}
			if err := obj.SetKeyValue(key, v); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, r.ResolvePromise(p, obj)
	}
	var first js.Value
	if len(values) > 0 {
		first = values[0]
	}
	return js.Value{}, r.ResolvePromise(p, first)
}

// lessThan is i < v.
func lessThan(r *js.Runtime, i float64, v js.Value) (bool, error) {
	p, err := r.ToPrimitive(v)
	if err != nil {
		return false, err
	}
	n, err := p.ToNumber()
	if err != nil {
		return false, err
	}
	return i < n, nil
}

// The data of a once wrapper: the callback, called, the return value kept, preserveReturnValue and
// the wrapper.
const (
	onceCallback = iota
	onceCalled
	onceReturn
	oncePreserve
	onceSelf
)

// once is once(callback, { preserveReturnValue = false } = kEmptyObject).
func (u *internalUtil) once(c js.FunctionCall) (js.Value, error) {
	r := u.r
	preserve := js.Value{}
	if opts := c.Argument(1); !opts.IsUndefined() {
		v, err := u.inV(u.sites.onceDestructure, c.This, u.onceFn, func() (js.Value, error) {
			return goutil.Get(r, opts, u.str("preserveReturnValue"))
		})
		if err != nil {
			return js.Value{}, err
		}
		preserve = v
	}
	data, err := r.NewArray(c.Argument(0), r.Bool(false), js.Value{}, preserve, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	f, err := u.onceT.New(data)
	if err != nil {
		return js.Value{}, err
	}
	return f, data.SetIndex(onceSelf, f)
}

// onceCall is the call of a once wrapper.
func (u *internalUtil) onceCall(c js.FunctionCall) (js.Value, error) {
	r, d := u.r, c.Data
	called, err := d.GetIndex(onceCalled)
	if err != nil {
		return js.Value{}, err
	}
	if called.ToBoolean() {
		return d.GetIndex(onceReturn)
	}
	if err := d.SetIndex(onceCalled, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	callback, err := d.GetIndex(onceCallback)
	if err != nil {
		return js.Value{}, err
	}
	self, err := d.GetIndex(onceSelf)
	if err != nil {
		return js.Value{}, err
	}
	result, err := u.inV(u.sites.onceCall, c.This, self, func() (js.Value, error) {
		return u.reflectApply(callback, c.This, c.Arguments)
	})
	if err != nil {
		return js.Value{}, err
	}
	preserve, err := d.GetIndex(oncePreserve)
	if err != nil {
		return js.Value{}, err
	}
	keep := js.Value{}
	if preserve.ToBoolean() {
		keep = result
	}
	return result, d.SetIndex(onceReturn, keep)
}

// getLazy is getLazy(initializer): a function that calls initializer the first time and returns what
// it returned every time.
func (u *internalUtil) getLazy(c js.FunctionCall) (js.Value, error) {
	data, err := u.r.NewArray(c.Argument(0), u.r.Bool(false), js.Value{}, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	f, err := u.lazyT.New(data)
	if err != nil {
		return js.Value{}, err
	}
	return f, data.SetIndex(3, f)
}

// lazyCall is the call of a getLazy function; its data is the initializer, initialized, the value
// and the function.
func (u *internalUtil) lazyCall(c js.FunctionCall) (js.Value, error) {
	r, d := u.r, c.Data
	initialized, err := d.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	if initialized.ToBoolean() {
		return d.GetIndex(2)
	}
	init, err := d.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	self, err := d.GetIndex(3)
	if err != nil {
		return js.Value{}, err
	}
	v, err := u.inV(u.sites.lazyCall, js.Value{}, self, func() (js.Value, error) { return callNamed(r, init, "initializer") })
	if err != nil {
		return js.Value{}, err
	}
	if err := d.SetIndex(2, v); err != nil {
		return js.Value{}, err
	}
	return v, d.SetIndex(1, r.Bool(true))
}

// callNamed is name(), the call of the variable name holding fn: V8's TypeError names the variable
// when fn is no function.
func callNamed(r *js.Runtime, fn js.Value, name string) (js.Value, error) {
	if !fn.IsFunction() {
		return js.Value{}, r.ThrowTypeError("%s is not a function", name)
	}
	return r.Call(fn, js.Value{})
}

// cachedResult is cachedResult(fn): an arrow function that calls fn once and returns a copy of its
// result each time.
func (u *internalUtil) cachedResult(c js.FunctionCall) (js.Value, error) {
	data, err := u.r.NewArray(c.Argument(0), js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	return u.cachedT.New(data)
}

func (u *internalUtil) cachedCall(c js.FunctionCall) (js.Value, error) {
	r, d := u.r, c.Data
	result, err := d.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	if result.IsUndefined() {
		fn, err := d.GetIndex(0)
		if err != nil {
			return js.Value{}, err
		}
		if result, err = u.inV(u.sites.cachedCall, js.Value{}, js.Value{}, func() (js.Value, error) {
			return callNamed(r, fn, "fn")
		}); err != nil {
			return js.Value{}, err
		}
		if err := d.SetIndex(1, result); err != nil {
			return js.Value{}, err
		}
	}
	return u.inV(u.sites.cachedSlice, js.Value{}, js.Value{}, func() (js.Value, error) {
		return u.callPrimordial("ArrayPrototypeSlice", result)
	})
}

// createClassWrapper is createClassWrapper(type): a function that constructs type with or without
// new, with type's name and length, type as its prototype and type.prototype as its own.
func (u *internalUtil) createClassWrapper(c js.FunctionCall) (js.Value, error) {
	r, typ := u.r, c.Argument(0)
	name, err := goutil.Get(r, typ, u.str("name"))
	if err != nil {
		return js.Value{}, err
	}
	length, err := goutil.Get(r, typ, u.str("length"))
	if err != nil {
		return js.Value{}, err
	}
	data, err := r.NewArray(js.Value{}, typ, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	fn, err := u.classT.New(data)
	if err != nil {
		return js.Value{}, err
	}
	if err := data.SetIndex(0, fn); err != nil {
		return js.Value{}, err
	}
	if err := fn.DefineDataProperty("name", name, false, false, true); err != nil {
		return js.Value{}, err
	}
	if err := fn.DefineDataProperty("length", length, false, false, true); err != nil {
		return js.Value{}, err
	}
	if typ.IsObject() {
		err = fn.SetPrototype(typ)
	} else {
		_, err = u.callPrimordial("ObjectSetPrototypeOf", fn, typ)
	}
	if err != nil {
		return js.Value{}, err
	}
	proto, err := goutil.Get(r, typ, u.str("prototype"))
	if err != nil {
		return js.Value{}, err
	}
	if err := fn.DefineDataProperty("prototype", proto, true, false, false); err != nil {
		return js.Value{}, err
	}
	return fn, data.SetIndex(2, u.str(frameName(fn, "fn")))
}

// classCall is the call of a createClassWrapper function: ReflectConstruct(type, args, new.target ||
// type).
func (u *internalUtil) classCall(c js.FunctionCall) (js.Value, error) {
	d := c.Data
	self, err := d.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	typ, err := d.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	name, err := d.GetIndex(2)
	if err != nil {
		return js.Value{}, err
	}
	sites := u.namedAt(name.String(), 319, 12)
	site, target := sites.call, typ
	if !c.NewTarget.IsUndefined() {
		site, target = sites.construct, c.NewTarget
	}
	return u.inV(site, c.This, self, func() (js.Value, error) { return u.reflectConstruct(typ, c.Arguments, target) })
}
