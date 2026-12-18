package util

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// errorsExport is internal/errors' export name.
func (u *internalUtil) errorsExport(name string) (js.Value, error) {
	errs, err := builtin.Require(u.r, "internal/errors")
	if err != nil {
		return js.Value{}, err
	}
	return errs.Get(name)
}

// throwCode throws new codes[code](args...), node's NodeError, from site.
func (u *internalUtil) throwCode(site js.FrameSite, this, callee js.Value, code string, args ...js.Value) error {
	return u.in(site, this, callee, func() error {
		codes, err := u.errorsExport("codes")
		if err != nil {
			return err
		}
		ctor, err := codes.Get(code)
		if err != nil {
			return err
		}
		e, err := u.r.New(ctor, args...)
		if err != nil {
			return err
		}
		return u.r.Throw(e)
	})
}

// caseMap is String.prototype.toLowerCase (or toUpperCase) of ToString(v), Go's for ASCII, the
// builtin's (Unicode's full case mapping) otherwise.
func (u *internalUtil) caseMap(v js.Value, upper bool) (string, error) {
	if v.IsString() {
		s := v.String()
		ascii := true
		for i := 0; i < len(s); i++ {
			if s[i] >= 0x80 {
				ascii = false
				break
			}
		}
		if ascii {
			if upper {
				return strings.ToUpper(s), nil
			}
			return strings.ToLower(s), nil
		}
	}
	name := "StringPrototypeToLowerCase"
	if upper {
		name = "StringPrototypeToUpperCase"
	}
	out, err := u.callPrimordial(name, v)
	if err != nil {
		return "", err
	}
	return out.String(), nil
}

// plus is a + b for a string a, JS's + operator: b's primitive as a string after a.
func (u *internalUtil) plus(a, b js.Value) (js.Value, error) {
	p, err := u.r.ToPrimitive(b)
	if err != nil {
		return js.Value{}, err
	}
	if !p.IsString() {
		s, err := p.ToString()
		if err != nil {
			return js.Value{}, err
		}
		p = u.str(s)
	}
	return u.r.Concat(a, p)
}

// defineProperty is ObjectDefineProperty(target, key, desc) for a descriptor Go builds: an ordinary
// object target defines it in place, anything else goes through Object.defineProperty for its errors
// and traps.
func (u *internalUtil) defineProperty(target, key js.Value, desc func(js.Value) error, data *[3]bool, value js.Value) error {
	if target.IsObject() && !u.r.IsProxy(target) && (key.IsString() || key.IsSymbol()) && data != nil {
		return target.DefineDataProperty(key, value, data[0], data[1], data[2])
	}
	d, err := u.r.NewObjectWithPrototype(u.null())
	if err != nil {
		return err
	}
	if err := desc(d); err != nil {
		return err
	}
	_, err = u.callPrimordial("ObjectDefineProperty", target, key, d)
	return err
}

// defineData is defineProperty of a data property with node's attributes.
func (u *internalUtil) defineData(target, key, value js.Value, writable, enumerable, configurable bool) error {
	attrs := [3]bool{writable, enumerable, configurable}
	return u.defineProperty(target, key, func(d js.Value) error {
		for _, f := range []struct {
			name string
			v    bool
		}{{"writable", writable}, {"enumerable", enumerable}, {"configurable", configurable}} {
			if err := d.Set(f.name, f.v); err != nil {
				return err
			}
		}
		return d.Set("value", value)
	}, &attrs, value)
}

func (u *internalUtil) assertCrypto(c js.FunctionCall) (js.Value, error) {
	if !u.noCrypto {
		return js.Value{}, nil
	}
	return js.Value{}, u.throwCode(u.sites.assertCrypto, c.This, js.Value{}, "ERR_NO_CRYPTO")
}

func (u *internalUtil) assertTypeScript(c js.FunctionCall) (js.Value, error) {
	if !u.noTypeScript {
		return js.Value{}, nil
	}
	return js.Value{}, u.throwCode(u.sites.assertTypeScript, c.This, js.Value{}, "ERR_NO_TYPESCRIPT")
}

// convertToValidSignal is convertToValidSignal(signal): a signal number node knows, or the number of
// a signal name in any case.
func (u *internalUtil) convertToValidSignal(c js.FunctionCall) (js.Value, error) {
	signal := c.Argument(0)
	if signal.IsNumber() {
		n, err := signal.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		if n == math.Trunc(n) && !math.IsInf(n, 0) && builtin.SignalName(int(n)) != "" {
			return signal, nil
		}
	}
	if signal.IsString() {
		name, err := u.caseMap(signal, true)
		if err != nil {
			return js.Value{}, err
		}
		if u.signals.IsUndefined() {
			constants, err := builtin.Binding(u.r, "constants")
			if err != nil {
				return js.Value{}, err
			}
			os, err := constants.Get("os")
			if err != nil {
				return js.Value{}, err
			}
			signals, err := os.Get("signals")
			if err != nil {
				return js.Value{}, err
			}
			u.signals = signals.Keep()
		}
		n, err := u.signals.Get(name)
		if err != nil || n.ToBoolean() {
			return n, err
		}
	}
	return js.Value{}, u.throwCode(u.sites.signal, c.This, js.Value{}, "ERR_UNKNOWN_SIGNAL", signal)
}

// decorateErrorStack is decorateErrorStack(err): err's arrow message (the source line a SyntaxError
// points at) put before its stack, once.
func (u *internalUtil) decorateErrorStack(c js.FunctionCall) (js.Value, error) {
	r, e := u.r, c.Argument(0)
	isErr, err := u.isErrorValue(e)
	if err != nil || !isErr {
		return js.Value{}, err
	}
	stack, err := e.Get("stack")
	if err != nil || !stack.ToBoolean() {
		return js.Value{}, err
	}
	decorated, err := builtin.PrivateSymbol(r, "decorated_private_symbol")
	if err != nil {
		return js.Value{}, err
	}
	if done, err := e.GetKey(decorated); err != nil || done.ToBoolean() {
		return js.Value{}, err
	}
	arrowSym, err := builtin.PrivateSymbol(r, "arrow_message_private_symbol")
	if err != nil {
		return js.Value{}, err
	}
	arrow, err := e.GetKey(arrowSym)
	if err != nil || !arrow.ToBoolean() {
		return js.Value{}, err
	}
	stack, err = e.Get("stack")
	if err != nil {
		return js.Value{}, err
	}
	p, err := r.ToPrimitive(arrow)
	if err != nil {
		return js.Value{}, err
	}
	var joined js.Value
	if p.IsString() {
		joined, err = u.plus(p, stack)
	} else {
		s, serr := p.ToString()
		if serr != nil {
			return js.Value{}, serr
		}
		joined, err = u.plus(u.str(s), stack)
	}
	if err != nil {
		return js.Value{}, err
	}
	if err := e.Set("stack", joined); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, e.SetKeyValue(decorated, r.Bool(true))
}

// isErrorValue is isError(e) called plainly: a native error, or an instance of Error.
func (u *internalUtil) isErrorValue(e js.Value) (bool, error) { return u.isErrorOn(js.Value{}, e) }

func (u *internalUtil) isError(c js.FunctionCall) (js.Value, error) {
	ok, err := u.isErrorOn(c.This, c.Argument(0))
	return u.r.Bool(ok), err
}

// isErrorOn is isError(e) called on this, its instanceof in node's frame, which a proxy's trap or an
// Error[Symbol.hasInstance] sees.
func (u *internalUtil) isErrorOn(this, e js.Value) (bool, error) {
	if u.r.IsNativeError(e) {
		return true, nil
	}
	errCtor, err := u.primordial("Error")
	if err != nil {
		return false, err
	}
	var is bool
	err = u.in(u.sites.isError, this, js.Value{}, func() (err error) {
		is, err = u.r.InstanceOf(e, errCtor)
		return err
	})
	return is, err
}

func (u *internalUtil) defineOperation(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, u.defineData(c.Argument(0), c.Argument(1), c.Argument(2), true, true, true)
}

// exposeInterface is exposeInterface and exposeNamespace: a writable, configurable, non-enumerable
// value.
func (u *internalUtil) exposeInterface(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, u.defineData(c.Argument(0), c.Argument(1), c.Argument(2), true, false, true)
}

func (u *internalUtil) exposeGetterAndSetter(c js.FunctionCall) (js.Value, error) {
	target, key, get, set := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	if target.IsObject() && !u.r.IsProxy(target) && (key.IsString() || key.IsSymbol()) &&
		(get.IsFunction() || get.IsUndefined()) && (set.IsFunction() || set.IsUndefined()) {
		return js.Value{}, target.DefineAccessorProperty(key, get, set, false, true)
	}
	d, err := u.r.NewObjectWithPrototype(u.null())
	if err != nil {
		return js.Value{}, err
	}
	for _, f := range []struct {
		name string
		v    any
	}{{"enumerable", false}, {"configurable", true}, {"get", get}, {"set", set}} {
		if err := d.Set(f.name, f.v); err != nil {
			return js.Value{}, err
		}
	}
	_, err = u.callPrimordial("ObjectDefineProperty", target, key, d)
	return js.Value{}, err
}

func (u *internalUtil) setOwnProperty(c js.FunctionCall) (js.Value, error) {
	obj := c.Argument(0)
	return obj, u.defineData(obj, c.Argument(1), c.Argument(2), true, true, true)
}

// The data of a defineReplaceableLazyAttribute accessor pair: the key, the value, setterCalled,
// check, the module id, the module (a one-element array the keys of one call share), the getter's
// name and the getter.
const (
	lazyKey = iota
	lazyValue
	lazySetterCalled
	lazyCheck
	lazyID
	lazyMod
	lazyName
	lazySelf
)

// defineReplaceableLazyAttribute is defineReplaceableLazyAttribute(target, id, keys, writable =
// true, check): each key an accessor whose getter requires id the first time and reads its key.
func (u *internalUtil) defineReplaceableLazyAttribute(c js.FunctionCall) (js.Value, error) {
	r := u.r
	target, id, keys, check := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(4)
	writable := c.Argument(3)
	if writable.IsUndefined() {
		writable = r.Bool(true)
	}
	mod, err := r.NewArray(js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); ; i++ {
		n, err := goutil.Get(r, keys, u.str("length"))
		if err != nil {
			return js.Value{}, err
		}
		if ok, err := lessThan(r, float64(i), n); err != nil || !ok {
			return js.Value{}, err
		}
		key, err := keys.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		name, err := key.ToString()
		if err != nil {
			return js.Value{}, err
		}
		data, err := r.NewArray(key, js.Value{}, r.Bool(false), check, id, mod, u.str("get "+name), js.Value{})
		if err != nil {
			return js.Value{}, err
		}
		get, err := u.lazyGetT.New(data)
		if err != nil {
			return js.Value{}, err
		}
		if err := data.SetIndex(lazySelf, get); err != nil {
			return js.Value{}, err
		}
		if err := get.DefineDataProperty("name", u.str("get "+name), false, false, true); err != nil {
			return js.Value{}, err
		}
		set, err := u.lazySetT.New(data)
		if err != nil {
			return js.Value{}, err
		}
		if err := set.DefineDataProperty("name", u.str("set "+name), false, false, true); err != nil {
			return js.Value{}, err
		}
		var setter js.Value
		if writable.ToBoolean() {
			setter = set
		}
		if target.IsObject() && !r.IsProxy(target) && (key.IsString() || key.IsSymbol()) {
			err = target.DefineAccessorProperty(key, get, setter, true, true)
		} else {
			d, derr := r.NewObjectWithPrototype(u.null())
			if derr != nil {
				return js.Value{}, derr
			}
			for _, f := range []struct {
				name string
				v    any
			}{{"enumerable", true}, {"configurable", true}, {"get", get}, {"set", setter}} {
				if err := d.Set(f.name, f.v); err != nil {
					return js.Value{}, err
				}
			}
			_, err = u.callPrimordial("ObjectDefineProperty", target, key, d)
		}
		if err != nil {
			return js.Value{}, err
		}
	}
}

// lazyAttrGet is a defineReplaceableLazyAttribute getter.
func (u *internalUtil) lazyAttrGet(c js.FunctionCall) (js.Value, error) {
	r, d := u.r, c.Data
	check, err := d.GetIndex(lazyCheck)
	if err != nil {
		return js.Value{}, err
	}
	nameV, err := d.GetIndex(lazyName)
	if err != nil {
		return js.Value{}, err
	}
	self, err := d.GetIndex(lazySelf)
	if err != nil {
		return js.Value{}, err
	}
	name := nameV.String()
	if !check.IsUndefined() {
		if err := u.in(u.namedAt(name, 614, 9).call, c.This, self, func() error {
			if check.IsFunction() {
				_, err := r.Call(check, c.This)
				return err
			}
			_, err := u.callPrimordial("FunctionPrototypeCall", check, c.This)
			return err
		}); err != nil {
			return js.Value{}, err
		}
	}
	called, err := d.GetIndex(lazySetterCalled)
	if err != nil {
		return js.Value{}, err
	}
	if called.ToBoolean() {
		return d.GetIndex(lazyValue)
	}
	box, err := d.GetIndex(lazyMod)
	if err != nil {
		return js.Value{}, err
	}
	mod, err := box.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	if mod.IsNullish() {
		id, err := d.GetIndex(lazyID)
		if err != nil {
			return js.Value{}, err
		}
		if mod, err = u.inV(u.namedAt(name, 619, 15).call, c.This, self, func() (js.Value, error) {
			s, err := id.ToString()
			if err != nil {
				return js.Value{}, err
			}
			return builtin.Require(r, s)
		}); err != nil {
			return js.Value{}, err
		}
		if err := box.SetIndex(0, mod); err != nil {
			return js.Value{}, err
		}
	}
	value, err := d.GetIndex(lazyValue)
	if err != nil {
		return js.Value{}, err
	}
	if value.IsNullish() {
		key, err := d.GetIndex(lazyKey)
		if err != nil {
			return js.Value{}, err
		}
		if value, err = u.inV(u.namedAt(name, 620, 17).call, c.This, self, func() (js.Value, error) {
			return goutil.Get(r, mod, key)
		}); err != nil {
			return js.Value{}, err
		}
		if err := d.SetIndex(lazyValue, value); err != nil {
			return js.Value{}, err
		}
	}
	return value, nil
}

// lazyAttrSet is a defineReplaceableLazyAttribute setter.
func (u *internalUtil) lazyAttrSet(c js.FunctionCall) (js.Value, error) {
	if err := c.Data.SetIndex(lazySetterCalled, u.r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, c.Data.SetIndex(lazyValue, c.Argument(0))
}

// exposeLazyInterfaces is defineLazyProperties(target, id, keys, false), the util binding's.
func (u *internalUtil) exposeLazyInterfaces(c js.FunctionCall) (js.Value, error) {
	b, err := builtin.Binding(u.r, "util")
	if err != nil {
		return js.Value{}, err
	}
	define, err := b.Get("defineLazyProperties")
	if err != nil {
		return js.Value{}, err
	}
	_, err = u.r.Call(define, js.Value{}, c.Argument(0), c.Argument(1), c.Argument(2), u.r.Bool(false))
	return js.Value{}, err
}

// filterDuplicateStrings is filterDuplicateStrings(items, low): the items once each regardless of
// case (the last spelling, or lower case with low), sorted.
func (u *internalUtil) filterDuplicateStrings(c js.FunctionCall) (js.Value, error) {
	r := u.r
	items, low := c.Argument(0), c.Argument(1).ToBoolean()
	index := map[string]int{}
	var values []js.Value
	for i := int64(0); ; i++ {
		n, err := goutil.Get(r, items, u.str("length"))
		if err != nil {
			return js.Value{}, err
		}
		if ok, err := lessThan(r, float64(i), n); err != nil {
			return js.Value{}, err
		} else if !ok {
			break
		}
		item, err := items.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		key, err := u.caseMap(item, false)
		if err != nil {
			return js.Value{}, err
		}
		v := item
		if low {
			v = u.str(key)
		}
		if at, ok := index[key]; ok {
			values[at] = v
			continue
		}
		index[key] = len(values)
		values = append(values, v)
	}
	list, err := r.NewArray(values...)
	if err != nil {
		return js.Value{}, err
	}
	return u.callPrimordial("ArrayPrototypeSort", list)
}

func (u *internalUtil) filterOwnProperties(c js.FunctionCall) (js.Value, error) {
	r := u.r
	source, keys := c.Argument(0), c.Argument(1)
	filtered, err := r.NewObjectWithPrototype(u.null())
	if err != nil {
		return js.Value{}, err
	}
	hasOwn, err := u.primordial("ObjectPrototypeHasOwnProperty")
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); ; i++ {
		n, err := goutil.Get(r, keys, u.str("length"))
		if err != nil {
			return js.Value{}, err
		}
		if ok, err := lessThan(r, float64(i), n); err != nil {
			return js.Value{}, err
		} else if !ok {
			return filtered, nil
		}
		key, err := keys.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		own, err := u.call(hasOwn, source, key)
		if err != nil {
			return js.Value{}, err
		}
		if !own.ToBoolean() {
			continue
		}
		v, err := goutil.Get(r, source, key)
		if err != nil {
			return js.Value{}, err
		}
		if err := filtered.SetKeyValue(key, v); err != nil {
			return js.Value{}, err
		}
	}
}

// getConstructorOf is getConstructorOf(obj): the first named function an object of obj's prototype
// chain owns as its constructor data property, or null.
func (u *internalUtil) getConstructorOf(c js.FunctionCall) (js.Value, error) {
	r := u.r
	obj := c.Argument(0)
	ctorKey := u.str("constructor")
	for obj.ToBoolean() {
		var ctor js.Value
		if obj.IsObject() && !r.IsProxy(obj) {
			v, isData, found, err := obj.OwnDataProperty(ctorKey)
			if err != nil {
				return js.Value{}, err
			}
			if found && isData {
				ctor = v
			}
		} else {
			d, err := u.callPrimordial("ObjectGetOwnPropertyDescriptor", obj, ctorKey)
			if err != nil {
				return js.Value{}, err
			}
			if !d.IsUndefined() {
				if ctor, err = d.Get("value"); err != nil {
					return js.Value{}, err
				}
			}
		}
		if ctor.IsFunction() {
			name, err := ctor.Get("name")
			if err != nil {
				return js.Value{}, err
			}
			if !(name.IsString() && name.String() == "") {
				return ctor, nil
			}
		}
		var err error
		if obj.IsObject() && !r.IsProxy(obj) {
			obj, err = obj.Prototype()
		} else {
			obj, err = u.callPrimordial("ObjectGetPrototypeOf", obj)
		}
		if err != nil {
			return js.Value{}, err
		}
	}
	return u.null(), nil
}

// getCWDURL is getCWDURL(): the file URL of the working directory, the root's when that is gone,
// remade only when the directory changes.
func (u *internalUtil) getCWDURL(c js.FunctionCall) (js.Value, error) {
	r := u.r
	path, err := builtin.Require(r, "path")
	if err != nil {
		return js.Value{}, err
	}
	sep, err := path.Get("sep")
	if err != nil {
		return js.Value{}, err
	}
	url, err := builtin.Require(r, "internal/url")
	if err != nil {
		return js.Value{}, err
	}
	toURL, err := url.Get("pathToFileURL")
	if err != nil {
		return js.Value{}, err
	}
	cwd, err := u.inV(u.sites.cwd, c.This, js.Value{}, func() (js.Value, error) {
		p, err := u.processObject()
		if err != nil {
			return js.Value{}, err
		}
		f, err := p.Get("cwd")
		if err != nil {
			return js.Value{}, err
		}
		return r.Call(f, p)
	})
	if err != nil {
		if _, ok := thrown(err); !ok {
			return js.Value{}, err
		}
		cwd = js.Value{}
		if u.cwdURL.IsUndefined() {
			v, err := u.inV(u.sites.cwdRoot, c.This, js.Value{}, func() (js.Value, error) { return r.Call(toURL, js.Value{}, sep) })
			if err != nil {
				return js.Value{}, err
			}
			u.cwdURL = v.Keep()
		}
	}
	if !cwd.IsNullish() && !(u.cwdKnown && cwd.IsString() && cwd.String() == u.cwd) {
		p, err := u.plusAny(cwd, sep)
		if err != nil {
			return js.Value{}, err
		}
		v, err := u.inV(u.sites.cwdURL, c.This, js.Value{}, func() (js.Value, error) { return r.Call(toURL, js.Value{}, p) })
		if err != nil {
			return js.Value{}, err
		}
		u.cwdURL = v.Keep()
		u.cwd, u.cwdKnown = cwd.String(), cwd.IsString()
	}
	return u.cwdURL, nil
}

// plusAny is a + b for any a whose primitive is a string or b's is (process.cwd() replaced by one
// returning something else).
func (u *internalUtil) plusAny(a, b js.Value) (js.Value, error) {
	pa, err := u.r.ToPrimitive(a)
	if err != nil {
		return js.Value{}, err
	}
	s, err := pa.ToString()
	if err != nil {
		return js.Value{}, err
	}
	return u.plus(u.str(s), b)
}

// vmRun is require('vm').runInNewContext(code, sandbox, options).
func (u *internalUtil) vmRun(code string, sandbox js.Value, options map[string]string) (js.Value, error) {
	r := u.r
	vm, err := builtin.Require(r, "vm")
	if err != nil {
		return js.Value{}, err
	}
	run, err := vm.Get("runInNewContext")
	if err != nil {
		return js.Value{}, err
	}
	opts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for k, v := range options {
		if err := opts.Set(k, v); err != nil {
			return js.Value{}, err
		}
	}
	return r.Call(run, vm, u.str(code), sandbox, opts)
}

// structuredStackSource is the script getStructuredStack runs in a new context, node's.
const structuredStackSource = `(function() {
      try { Error.stackTraceLimit = Infinity; } catch {}
      return function structuredStack() {
        const e = new Error();
        overrideStackTrace.set(e, (err, trace) => trace);
        return e.stack;
      };
    })()`

func (u *internalUtil) getStructuredStack(c js.FunctionCall) (js.Value, error) {
	r := u.r
	if u.structuredStack.IsUndefined() {
		override, err := u.errorsExport("overrideStackTrace")
		if err != nil {
			return js.Value{}, err
		}
		sandbox, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := sandbox.Set("overrideStackTrace", override); err != nil {
			return js.Value{}, err
		}
		fn, err := u.vmRun(structuredStackSource, sandbox, map[string]string{"filename": "structured-stack"})
		if err != nil {
			return js.Value{}, err
		}
		u.structuredStack = fn.Keep()
	}
	return u.inV(u.sites.structuredStack, c.This, js.Value{}, func() (js.Value, error) {
		return r.Call(u.structuredStack, js.Value{})
	})
}

// internalGlobalValue is getInternalGlobal(): the global of a context of its own, made once.
func (u *internalUtil) internalGlobalValue() (js.Value, error) {
	if u.internalGlobal.IsNullish() {
		g, err := u.vmRun("this", js.Value{}, map[string]string{"contextName": "internal"})
		if err != nil {
			return js.Value{}, err
		}
		u.internalGlobal = g.Keep()
	}
	return u.internalGlobal, nil
}

func (u *internalUtil) getInternalGlobal(js.FunctionCall) (js.Value, error) {
	return u.internalGlobalValue()
}

// otherRealmRegExp is the internal global's RegExp.
func (u *internalUtil) otherRealmRegExp() (js.Value, error) {
	g, err := u.internalGlobalValue()
	if err != nil {
		return js.Value{}, err
	}
	return g.Get("RegExp")
}

func (u *internalUtil) sideEffectFreeExec(c js.FunctionCall) (js.Value, error) {
	return u.inV(u.sites.regexpExec, c.This, js.Value{}, func() (js.Value, error) {
		re, err := u.otherRealmRegExp()
		if err != nil {
			return js.Value{}, err
		}
		proto, err := re.Get("prototype")
		if err != nil {
			return js.Value{}, err
		}
		exec, err := proto.Get("exec")
		if err != nil {
			return js.Value{}, err
		}
		return u.callPrimordial("FunctionPrototypeCall", exec, c.Argument(0), c.Argument(1))
	})
}

// crossRealmRegex is getCrossRealmRegex(regex): regex made again in the internal context, once.
func (u *internalUtil) crossRealmRegex(regex js.Value) (js.Value, error) {
	r := u.r
	if u.crossRealm.IsUndefined() {
		wm, err := u.primordial("SafeWeakMap")
		if err != nil {
			return js.Value{}, err
		}
		m, err := r.New(wm)
		if err != nil {
			return js.Value{}, err
		}
		u.crossRealm = m.Keep()
	}
	method := func(name string, args ...js.Value) (js.Value, error) {
		f, err := u.crossRealm.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		return r.Call(f, u.crossRealm, args...)
	}
	cached, err := method("get", regex)
	if err != nil || cached.ToBoolean() {
		return cached, err
	}
	flags := ""
	for _, f := range []struct{ getter, flag string }{
		{"RegExpPrototypeGetHasIndices", "d"}, {"RegExpPrototypeGetGlobal", "g"}, {"RegExpPrototypeGetIgnoreCase", "i"},
		{"RegExpPrototypeGetMultiline", "m"}, {"RegExpPrototypeGetDotAll", "s"}, {"RegExpPrototypeGetUnicode", "u"},
		{"RegExpPrototypeGetSticky", "y"},
	} {
		v, err := u.callPrimordial(f.getter, regex)
		if err != nil {
			return js.Value{}, err
		}
		if v.ToBoolean() {
			flags += f.flag
		}
	}
	re, err := u.otherRealmRegExp()
	if err != nil {
		return js.Value{}, err
	}
	source, err := u.callPrimordial("RegExpPrototypeGetSource", regex)
	if err != nil {
		return js.Value{}, err
	}
	other, err := r.New(re, source, u.str(flags))
	if err != nil {
		return js.Value{}, err
	}
	_, err = method("set", regex, other)
	return other, err
}

// regexSymbolCall is getCrossRealmRegex(regex)[symbol](args...).
func (u *internalUtil) regexSymbolCall(site js.FrameSite, this, regex js.Value, symbol string, args ...js.Value) (js.Value, error) {
	return u.inV(site, this, js.Value{}, func() (js.Value, error) {
		other, err := u.crossRealmRegex(regex)
		if err != nil {
			return js.Value{}, err
		}
		sym, err := u.r.Symbol(symbol)
		if err != nil {
			return js.Value{}, err
		}
		f, err := goutil.Get(u.r, other, sym)
		if err != nil {
			return js.Value{}, err
		}
		return u.r.Call(f, other, args...)
	})
}

func (u *internalUtil) sideEffectFreeReplace(c js.FunctionCall) (js.Value, error) {
	return u.regexSymbolCall(u.sites.regexpReplace, c.This, c.Argument(0), "replace", c.Argument(1), c.Argument(2))
}

func (u *internalUtil) sideEffectFreeSplit(c js.FunctionCall) (js.Value, error) {
	return u.regexSymbolCall(u.sites.regexpSplit, c.This, c.Argument(0), "split", c.Argument(1), c.Argument(2))
}

func (u *internalUtil) uvBinding() (js.Value, error) {
	if u.uv.IsUndefined() {
		uv, err := builtin.Binding(u.r, "uv")
		if err != nil {
			return js.Value{}, err
		}
		u.uv = uv.Keep()
	}
	return u.uv, nil
}

// uvCall is lazyUv()[name](args...) at site.
func (u *internalUtil) uvCall(site js.FrameSite, this js.Value, name string, args ...js.Value) (js.Value, error) {
	return u.inV(site, this, js.Value{}, func() (js.Value, error) {
		uv, err := u.uvBinding()
		if err != nil {
			return js.Value{}, err
		}
		f, err := uv.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		return u.r.Call(f, uv, args...)
	})
}

func (u *internalUtil) getSystemErrorMessage(c js.FunctionCall) (js.Value, error) {
	return u.uvCall(u.sites.systemErrorMessage, c.This, "getErrorMessage", c.Argument(0))
}

func (u *internalUtil) getSystemErrorMap(c js.FunctionCall) (js.Value, error) {
	return u.uvCall(u.sites.systemErrorMap, c.This, "getErrorMap")
}

func (u *internalUtil) getSystemErrorName(c js.FunctionCall) (js.Value, error) {
	e := c.Argument(0)
	entry, err := u.inV(u.sites.systemErrorName, c.This, js.Value{}, func() (js.Value, error) {
		get, err := u.errorsExport("uvErrmapGet")
		if err != nil {
			return js.Value{}, err
		}
		return u.r.Call(get, js.Value{}, e)
	})
	if err != nil {
		return js.Value{}, err
	}
	if entry.ToBoolean() {
		return goutil.Get(u.r, entry, u.str("0"))
	}
	s, err := e.ToString()
	if err != nil {
		return js.Value{}, err
	}
	return u.str("Unknown system error " + s), nil
}

func (u *internalUtil) guessHandleType(c js.FunctionCall) (js.Value, error) {
	t, err := u.inV(u.sites.guessHandleType, c.This, js.Value{}, func() (js.Value, error) {
		b, err := builtin.Binding(u.r, "util")
		if err != nil {
			return js.Value{}, err
		}
		f, err := b.Get("guessHandleType")
		if err != nil {
			return js.Value{}, err
		}
		return u.r.Call(f, b, c.Argument(0))
	})
	if err != nil || !t.IsNumber() {
		return js.Value{}, err
	}
	n, err := t.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	types := [...]string{"TCP", "TTY", "UDP", "FILE", "PIPE", "UNKNOWN"}
	if n < 0 || n >= float64(len(types)) || n != math.Trunc(n) {
		return js.Value{}, nil
	}
	return u.str(types[int(n)]), nil
}

// isUnderNodeModules is isUnderNodeModules(filename): filename when falsy, else whether its first
// line has a node_modules directory (/^(?:.*)[\\/]node_modules[\\/]/).
func (u *internalUtil) isUnderNodeModules(c js.FunctionCall) (js.Value, error) {
	f := c.Argument(0)
	if !f.ToBoolean() {
		return f, nil
	}
	s, err := f.ToString()
	if err != nil {
		return js.Value{}, err
	}
	if i := strings.IndexAny(s, "\n\r  "); i >= 0 {
		s = s[:i]
	}
	for i := 1; i+len("node_modules") < len(s); i++ {
		if (s[i-1] == '/' || s[i-1] == '\\') && strings.HasPrefix(s[i:], "node_modules") {
			if c := s[i+len("node_modules")]; c == '/' || c == '\\' {
				return u.r.Bool(true), nil
			}
		}
	}
	return u.r.Bool(false), nil
}

// join is join(output, separator), the elements with separator between them.
func (u *internalUtil) join(c js.FunctionCall) (js.Value, error) {
	r := u.r
	output, sep := c.Argument(0), c.Argument(1)
	str := u.str("")
	n, err := goutil.Get(r, output, u.str("length"))
	if err != nil {
		return js.Value{}, err
	}
	if n.IsNumber() {
		if f, _ := n.ToNumber(); f == 0 {
			return str, nil
		}
	}
	if n, err = goutil.Get(r, output, u.str("length")); err != nil {
		return js.Value{}, err
	}
	np, err := r.ToPrimitive(n)
	if err != nil {
		return js.Value{}, err
	}
	last, err := np.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	last--
	for i := 0.0; i < last; i++ {
		v, err := output.GetIndex(int64(i))
		if err != nil {
			return js.Value{}, err
		}
		if str, err = u.plus(str, v); err != nil {
			return js.Value{}, err
		}
		if str, err = u.plus(str, sep); err != nil {
			return js.Value{}, err
		}
	}
	key, err := r.ToValue(last)
	if err != nil {
		return js.Value{}, err
	}
	v, err := goutil.Get(r, output, key)
	if err != nil {
		return js.Value{}, err
	}
	return u.plus(str, v)
}

// spliceOne is spliceOne(list, index): list[index] removed, the rest moved down, the length one
// less.
func (u *internalUtil) spliceOne(c js.FunctionCall) (js.Value, error) {
	r := u.r
	list := c.Argument(0)
	index, err := c.Argument(1).ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	for ; ; index++ {
		n, err := goutil.Get(r, list, u.str("length"))
		if err != nil {
			return js.Value{}, err
		}
		if ok, err := lessThan(r, index+1, n); err != nil {
			return js.Value{}, err
		} else if !ok {
			break
		}
		next, err := r.ToValue(index + 1)
		if err != nil {
			return js.Value{}, err
		}
		v, err := goutil.Get(r, list, next)
		if err != nil {
			return js.Value{}, err
		}
		at, err := r.ToValue(index)
		if err != nil {
			return js.Value{}, err
		}
		if err := goutil.Set(r, list, at, v); err != nil {
			return js.Value{}, err
		}
	}
	pop, err := goutil.Get(r, list, u.str("pop"))
	if err != nil {
		return js.Value{}, err
	}
	if !pop.IsFunction() {
		return js.Value{}, r.ThrowTypeError("list.pop is not a function")
	}
	_, err = r.Call(pop, list)
	return js.Value{}, err
}

// removeColors is removeColors(str): str without its SGR color codes (/\u001b\[\d\d?m/g).
func (u *internalUtil) removeColors(c js.FunctionCall) (js.Value, error) {
	s := c.Argument(0)
	if s.IsString() && !strings.Contains(s.String(), "\x1b") {
		return s, nil
	}
	ctor, err := u.primordial("RegExp")
	if err != nil {
		return js.Value{}, err
	}
	re, err := u.r.New(ctor, u.str(`\u001b\[\d\d?m`), u.str("g"))
	if err != nil {
		return js.Value{}, err
	}
	return u.callPrimordial("StringPrototypeReplace", s, re, u.str(""))
}

// domExceptionClass is lazyDOMExceptionClass(): the messaging binding's DOMException.
func (u *internalUtil) domExceptionClass() (js.Value, error) {
	if u.domException.IsUndefined() {
		b, err := builtin.Binding(u.r, "messaging")
		if err != nil {
			return js.Value{}, err
		}
		cls, err := b.Get("DOMException")
		if err != nil {
			return js.Value{}, err
		}
		u.domException = cls.Keep()
	}
	return u.domException, nil
}

func (u *internalUtil) lazyDOMExceptionClass(js.FunctionCall) (js.Value, error) {
	return u.domExceptionClass()
}

// lazyDOMException is lazyDOMException(message, name): a DOMException whose stack starts at the
// caller.
func (u *internalUtil) lazyDOMException(c js.FunctionCall) (js.Value, error) {
	r := u.r
	cls, err := u.domExceptionClass()
	if err != nil {
		return js.Value{}, err
	}
	writable, err := u.errorsExport("isErrorStackTraceLimitWritable")
	if err != nil {
		return js.Value{}, err
	}
	ok, err := r.Call(writable, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	if !ok.ToBoolean() {
		return u.inV(u.sites.lazyDOMExceptionPlain, js.Value{}, u.lazyDOMExceptionFn, func() (js.Value, error) {
			return r.New(cls, c.Argument(0), c.Argument(1))
		})
	}
	errCtor, err := u.primordial("Error")
	if err != nil {
		return js.Value{}, err
	}
	limit, err := errCtor.Get("stackTraceLimit")
	if err != nil {
		return js.Value{}, err
	}
	if err := errCtor.Set("stackTraceLimit", 0); err != nil {
		return js.Value{}, err
	}
	return u.inV(u.sites.lazyDOMException, js.Value{}, u.lazyDOMExceptionFn, func() (js.Value, error) {
		ex, err := r.New(cls, c.Argument(0), c.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		if err := errCtor.Set("stackTraceLimit", limit); err != nil {
			return js.Value{}, err
		}
		_, err = u.callPrimordial("ErrorCaptureStackTrace", ex, u.lazyDOMExceptionFn)
		return ex, err
	})
}

// normalizeEncoding is normalizeEncoding(enc): the canonical name of an encoding node knows, in any
// case, undefined for one it does not.
func (u *internalUtil) normalizeEncoding(c js.FunctionCall) (js.Value, error) {
	return u.normalizeEncodingOf(c.This, c.Argument(0))
}

// normalizeEncodingOf is normalizeEncoding(enc) called with this. An enc that is not a string runs
// in its frames and slowCases', for the code reading its length and converting it runs.
func (u *internalUtil) normalizeEncodingOf(this, enc js.Value) (js.Value, error) {
	if enc.IsNullish() {
		return u.str("utf8"), nil
	}
	var name string
	if enc.IsString() {
		if s := enc.String(); s == "utf8" || s == "utf-8" {
			return u.str("utf8"), nil
		}
		var err error
		if name, err = u.slowCases(enc); err != nil {
			return js.Value{}, err
		}
	} else {
		err := u.in(u.sites.normalizeEncoding, this, u.normalizeEncodingFn, func() error {
			return u.in(u.sites.slowCases, js.Value{}, js.Value{}, func() (err error) {
				name, err = u.slowCases(enc)
				return err
			})
		})
		if err != nil {
			return js.Value{}, err
		}
	}
	if name == "" {
		return js.Value{}, nil
	}
	return u.str(name), nil
}

// slowCases is normalizeEncoding's slowCases: "" for an encoding it does not know. An enc that is not
// a string it runs in its frame.
func (u *internalUtil) slowCases(enc js.Value) (string, error) {
	var n float64
	if enc.IsString() {
		units, err := enc.AppendUnits(nil)
		if err != nil {
			return "", err
		}
		n = float64(len(units))
	} else {
		l, err := goutil.Get(u.r, enc, u.str("length"))
		if err != nil {
			return "", err
		}
		if !l.IsNumber() {
			return "", nil
		}
		if n, err = l.ToNumber(); err != nil {
			return "", err
		}
	}
	s := ""
	if enc.IsString() {
		s = enc.String()
	}
	is := func(names ...string) bool {
		for _, name := range names {
			if enc.IsString() && s == name {
				return true
			}
		}
		return false
	}
	lower := func() (string, error) {
		if !enc.IsString() {
			u.r.MoveFrame(u.sites.slowCasesLower[int(n)])
		}
		return u.caseMap(enc, false)
	}
	// lowerIs is name when enc in lower case is name, "" otherwise.
	lowerIs := func(name string) (string, error) {
		l, err := lower()
		if err != nil || l != name {
			return "", err
		}
		return name, nil
	}
	switch n {
	case 4:
		if is("UTF8") {
			return "utf8", nil
		}
		if is("ucs2", "UCS2") {
			return "utf16le", nil
		}
		l, err := lower()
		if err != nil {
			return "", err
		}
		switch l {
		case "utf8":
			return "utf8", nil
		case "ucs2":
			return "utf16le", nil
		}
	case 3:
		if is("hex", "HEX") {
			return "hex", nil
		}
		return lowerIs("hex")
	case 5:
		switch {
		case is("ascii"):
			return "ascii", nil
		case is("ucs-2"):
			return "utf16le", nil
		case is("UTF-8"):
			return "utf8", nil
		case is("ASCII"):
			return "ascii", nil
		case is("UCS-2"):
			return "utf16le", nil
		}
		l, err := lower()
		if err != nil {
			return "", err
		}
		switch l {
		case "utf-8":
			return "utf8", nil
		case "ascii":
			return "ascii", nil
		case "ucs-2":
			return "utf16le", nil
		}
	case 6:
		switch {
		case is("base64"):
			return "base64", nil
		case is("latin1", "binary"):
			return "latin1", nil
		case is("BASE64"):
			return "base64", nil
		case is("LATIN1", "BINARY"):
			return "latin1", nil
		}
		l, err := lower()
		if err != nil {
			return "", err
		}
		switch l {
		case "base64":
			return "base64", nil
		case "latin1", "binary":
			return "latin1", nil
		}
	case 7:
		if is("utf16le", "UTF16LE") {
			return "utf16le", nil
		}
		return lowerIs("utf16le")
	case 8:
		if is("utf-16le", "UTF-16LE") {
			return "utf16le", nil
		}
		if l, err := lowerIs("utf-16le"); err != nil || l == "" {
			return "", err
		}
		return "utf16le", nil
	case 9:
		if is("base64url", "BASE64URL") {
			return "base64url", nil
		}
		return lowerIs("base64url")
	default:
		if is("") {
			return "utf8", nil
		}
	}
	return "", nil
}

func (u *internalUtil) sleep(c js.FunctionCall) (js.Value, error) {
	msec := c.Argument(0)
	if err := u.in(u.sites.sleepValidate, c.This, js.Value{}, func() error {
		return nerrors.ValidateUint32(u.r, msec, "msec", false)
	}); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, u.in(u.sites.sleep, c.This, js.Value{}, func() error {
		b, err := builtin.Binding(u.r, "util")
		if err != nil {
			return err
		}
		f, err := b.Get("sleep")
		if err != nil {
			return err
		}
		_, err = u.r.Call(f, b, msec)
		return err
	})
}

// setupCoverageHooks is setupCoverageHooks(dir): NODE_V8_COVERAGE's directory, resolved, given to the
// profiler, or a warning and "" when there is no inspector.
func (u *internalUtil) setupCoverageHooks(c js.FunctionCall) (js.Value, error) {
	r := u.r
	exec, err := builtin.Require(r, "internal/process/execution")
	if err != nil {
		return js.Value{}, err
	}
	cwd, err := u.inV(u.sites.coverage, c.This, js.Value{}, func() (js.Value, error) {
		f, err := exec.Get("tryGetCwd")
		if err != nil {
			return js.Value{}, err
		}
		return r.Call(f, exec)
	})
	if err != nil {
		return js.Value{}, err
	}
	path, err := builtin.Require(r, "path")
	if err != nil {
		return js.Value{}, err
	}
	resolve, err := path.Get("resolve")
	if err != nil {
		return js.Value{}, err
	}
	dir, err := r.Call(resolve, js.Value{}, cwd, c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	cache, err := builtin.Require(r, "internal/source_map/source_map_cache")
	if err != nil {
		return js.Value{}, err
	}
	toObject, err := cache.Get("sourceMapCacheToObject")
	if err != nil {
		return js.Value{}, err
	}
	features, err := u.processGet("features")
	if err != nil {
		return js.Value{}, err
	}
	inspector, err := goutil.Get(r, features, u.str("inspector"))
	if err != nil {
		return js.Value{}, err
	}
	if !inspector.ToBoolean() {
		return u.str(""), u.emitWarning(u.str("The inspector is disabled, coverage could not be collected"), u.str("Warning"))
	}
	profiler, err := builtin.Binding(r, "profiler")
	if err != nil {
		return js.Value{}, err
	}
	for _, m := range []struct {
		name string
		arg  js.Value
	}{{"setCoverageDirectory", dir}, {"setSourceMapCacheGetter", toObject}} {
		f, err := profiler.Get(m.name)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := r.Call(f, profiler, m.arg); err != nil {
			return js.Value{}, err
		}
	}
	return dir, nil
}

// WeakReference's internal fields: the WeakRef, the strong reference and the count.
const (
	wrWeak = iota
	wrStrong
	wrCount
	wrFields
)

// weakReferenceClass is class WeakReference: a weak reference that incRef makes strong until the
// count is back to zero.
func (u *internalUtil) weakReferenceClass() (js.Value, error) {
	r := u.r
	cls, err := goutil.Class(r, "WeakReference", 1, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrame(u.sites.weakReference, c.This, func() error {
			ctor, err := u.primordial("SafeWeakRef")
			if err != nil {
				return err
			}
			weak, err := r.New(ctor, c.Argument(0))
			if err != nil {
				return err
			}
			if err := c.This.SetInternalFieldCount(wrFields); err != nil {
				return err
			}
			if err := c.This.SetInternalField(wrWeak, weak); err != nil {
				return err
			}
			if err := c.This.SetInternalField(wrStrong, u.null()); err != nil {
				return err
			}
			zero, err := r.ToValue(0)
			if err != nil {
				return err
			}
			return c.This.SetInternalField(wrCount, zero)
		})
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := cls.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	// field is this's internal field i, or the TypeError of reading the private member of an object
	// whose class did not declare it.
	field := func(this js.Value, i int, member string) (js.Value, error) {
		if this.IsObject() && this.InternalFieldCount() == wrFields {
			return this.GetInternalField(i)
		}
		return js.Value{}, r.ThrowTypeError("Cannot read private member #%s from an object whose class did not declare it", member)
	}
	deref := func(weak js.Value) (js.Value, error) {
		f, err := weak.Get("deref")
		if err != nil {
			return js.Value{}, err
		}
		return r.Call(f, weak)
	}
	count := func(this js.Value, delta float64) (float64, error) {
		v, err := field(this, wrCount, "refCount")
		if err != nil {
			return 0, err
		}
		n, err := v.ToNumber()
		if err != nil {
			return 0, err
		}
		nv, err := r.ToValue(n + delta)
		if err != nil {
			return 0, err
		}
		return n + delta, this.SetInternalField(wrCount, nv)
	}
	methods := []struct {
		name string
		fn   js.Func
	}{
		{"incRef", func(c js.FunctionCall) (js.Value, error) {
			n, err := count(c.This, 1)
			if err != nil {
				return js.Value{}, err
			}
			if n == 1 {
				weak, err := field(c.This, wrWeak, "weak")
				if err != nil {
					return js.Value{}, err
				}
				v, err := deref(weak)
				if err != nil {
					return js.Value{}, err
				}
				if !v.IsUndefined() {
					if err := c.This.SetInternalField(wrStrong, v); err != nil {
						return js.Value{}, err
					}
				}
			}
			return r.ToValue(n)
		}},
		{"decRef", func(c js.FunctionCall) (js.Value, error) {
			n, err := count(c.This, -1)
			if err != nil {
				return js.Value{}, err
			}
			if n == 0 {
				if err := c.This.SetInternalField(wrStrong, u.null()); err != nil {
					return js.Value{}, err
				}
			}
			return r.ToValue(n)
		}},
		{"get", func(c js.FunctionCall) (js.Value, error) {
			weak, err := field(c.This, wrWeak, "weak")
			if err != nil {
				return js.Value{}, err
			}
			return deref(weak)
		}},
	}
	for _, m := range methods {
		f, err := r.NewScopedMethod(m.name, 0, m.fn)
		if err != nil {
			return js.Value{}, err
		}
		if err := proto.DefineDataProperty(m.name, f, true, false, true); err != nil {
			return js.Value{}, err
		}
	}
	return cls, nil
}
