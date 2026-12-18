package util

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// util, node 23.11.1's lib/util.js in Go: the public module's own functions (styleText, inherits,
// _extend, callbackify, the system error lookups, the errno exceptions, parseEnv, getCallSites,
// isDeepStrictEqual, toUSVString) beside what it takes from the internal modules, each at node's
// lines and columns.

const publicUtilScript = "node:util"

func init() {
	builtin.RegisterInternal("util", loadUtil)
	builtin.RegisterInternal("util/types", func(r *js.Runtime, module js.Value) error {
		types, err := builtin.Require(r, "internal/util/types")
		if err != nil {
			return err
		}
		return module.Set("exports", types)
	})
}

// utilMod is the util module in a Runtime: what lib/util.js takes from other modules when it loads,
// what it requires on first use, and its own functions, which name their frames.
type utilMod struct {
	r     *js.Runtime
	u     *internalUtil
	sites map[siteKey]js.FrameSite
	keys  map[string]js.Value

	errnoException, exceptionWithHostPort, limitWritable js.Value
	errArgType, errOutOfRange, errFalsy                  js.Value
	inspect                                              js.Value
	isReadable, isWritable, isNode                       js.Value
	getOptionValue, binding                              js.Value
	sysErrName, sysErrMessage, getLazy                   js.Value
	lazySourceMap                                        js.Value

	errorCtor, arrayIsArray, objectKeys, objectValues  js.Value
	defineProperty, defineProperties, setPrototypeOf   js.Value
	getOwnPropertyDescriptors, captureStackTrace, bind js.Value
	toWellFormed                                       js.Value

	colors, abort, deepEqual js.Value // required on first use

	styleTextFn, inheritsFn, extendFn, callbackifyFn, onRejectedFn js.Value
	errnoFn, hostPortFn, sysNameFn, sysMessageFn, parseEnvFn       js.Value
	getCallSitesFn, isDeepFn, toUSVFn                              js.Value

	deepSites *[2]js.FrameSite // isDeepStrictEqual's call and its call of comparisons', once made
}

func (m *utilMod) site(name string, line, col int) js.FrameSite {
	k := siteKey{name, line, col}
	s, ok := m.sites[k]
	if !ok {
		s = m.r.FrameSite(name, publicUtilScript, line, col)
		m.sites[k] = s
	}
	return s
}

func (m *utilMod) at(name string, line, col int) { m.r.MoveFrame(m.site(name, line, col)) }

// key is the property key name, interned once.
func (m *utilMod) key(name string) js.Value {
	k, ok := m.keys[name]
	if !ok {
		k, _ = m.r.Key(name)
		k = k.Keep()
		m.keys[name] = k
	}
	return k
}

// get is strict code's o.name.
func (m *utilMod) get(o js.Value, name string) (js.Value, error) {
	return goutil.Get(m.r, o, m.key(name))
}

// throwNew throws new ctor(args...) from the frame where it is.
func (m *utilMod) throwNew(ctor js.Value, args ...js.Value) error {
	e, err := m.r.New(ctor, args...)
	if err != nil {
		return err
	}
	return m.r.Throw(e)
}

// call calls the plain function f (a primordial or an import) with no receiver.
func (m *utilMod) call(f js.Value, args ...js.Value) (js.Value, error) {
	return m.r.Call(f, js.Value{}, args...)
}

func loadUtil(r *js.Runtime, module js.Value) error {
	u, err := of(r)
	if err != nil {
		return err
	}
	m := &utilMod{r: r, u: u, sites: map[siteKey]js.FrameSite{}, keys: map[string]js.Value{}}
	if err := m.imports(); err != nil {
		return err
	}
	exports, err := m.exports()
	if err != nil {
		return err
	}
	for _, l := range []struct {
		id   string
		keys []string
	}{
		{"internal/util/parse_args/parse_args", []string{"parseArgs"}},
		{"internal/encoding", []string{"TextDecoder", "TextEncoder"}},
		{"internal/mime", []string{"MIMEType", "MIMEParams"}},
		{"internal/util/diff", []string{"diff"}},
	} {
		keys := make([]js.Value, len(l.keys))
		for i, k := range l.keys {
			keys[i] = m.u.str(k)
		}
		if err := builtin.DefineLazyProperties(r, exports, m.u.str(l.id), keys, true); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// imports takes what lib/util.js destructures from other modules as it loads, and the primordials
// it calls.
func (m *utilMod) imports() error {
	r := m.r
	take := func(id string, names ...string) ([]js.Value, error) {
		mod, err := builtin.Require(r, id)
		if err != nil {
			return nil, err
		}
		out := make([]js.Value, len(names))
		for i, n := range names {
			v, err := mod.Get(n)
			if err != nil {
				return nil, err
			}
			out[i] = v.Keep()
		}
		return out, nil
	}
	errs, err := take("internal/errors", "ErrnoException", "ExceptionWithHostPort", "codes", "isErrorStackTraceLimitWritable")
	if err != nil {
		return err
	}
	m.errnoException, m.exceptionWithHostPort, m.limitWritable = errs[0], errs[1], errs[3]
	for _, c := range []struct {
		dst  *js.Value
		name string
	}{{&m.errFalsy, "ERR_FALSY_VALUE_REJECTION"}, {&m.errArgType, "ERR_INVALID_ARG_TYPE"}, {&m.errOutOfRange, "ERR_OUT_OF_RANGE"}} {
		v, err := errs[2].Get(c.name)
		if err != nil {
			return err
		}
		*c.dst = v.Keep()
	}
	insp, err := take("internal/util/inspect", "inspect")
	if err != nil {
		return err
	}
	m.inspect = insp[0]
	streams, err := take("internal/streams/utils", "isReadableStream", "isWritableStream", "isNodeStream")
	if err != nil {
		return err
	}
	m.isReadable, m.isWritable, m.isNode = streams[0], streams[1], streams[2]
	opts, err := take("internal/options", "getOptionValue")
	if err != nil {
		return err
	}
	m.getOptionValue = opts[0]
	if m.binding, err = builtin.Binding(r, "util"); err != nil {
		return err
	}
	m.binding = m.binding.Keep()
	iu, err := take("internal/util", "getSystemErrorName", "getSystemErrorMessage", "getLazy")
	if err != nil {
		return err
	}
	m.sysErrName, m.sysErrMessage, m.getLazy = iu[0], iu[1], iu[2]
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{
		{&m.errorCtor, "Error"}, {&m.arrayIsArray, "ArrayIsArray"}, {&m.objectKeys, "ObjectKeys"},
		{&m.objectValues, "ObjectValues"}, {&m.defineProperty, "ObjectDefineProperty"},
		{&m.defineProperties, "ObjectDefineProperties"}, {&m.setPrototypeOf, "ObjectSetPrototypeOf"},
		{&m.getOwnPropertyDescriptors, "ObjectGetOwnPropertyDescriptors"},
		{&m.captureStackTrace, "ErrorCaptureStackTrace"}, {&m.bind, "FunctionPrototypeBind"},
		{&m.toWellFormed, "StringPrototypeToWellFormed"},
	} {
		v, err := m.u.primordial(p.name)
		if err != nil {
			return err
		}
		*p.dst = v.Keep()
	}
	loader, err := r.NewScopedMethod("", 0, func(js.FunctionCall) (js.Value, error) {
		var out js.Value
		err := m.u.in(m.site("", 324, 37), js.Value{}, js.Value{}, func() error {
			var err error
			out, err = builtin.Require(r, "internal/source_map/source_map_cache")
			return err
		})
		return out, err
	})
	if err != nil {
		return err
	}
	if m.lazySourceMap, err = m.call(m.getLazy, loader); err != nil {
		return err
	}
	m.lazySourceMap = m.lazySourceMap.Keep()
	return nil
}

// exports is lib/util.js's module.exports literal, in its order.
func (m *utilMod) exports() (js.Value, error) {
	r := m.r
	exports, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	fn := func(dst *js.Value, name string, length int, f js.Func) error {
		v, err := goutil.ScopedFunction(r, name, length, f)
		if err != nil {
			return err
		}
		*dst = v.Keep()
		return nil
	}
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		f      js.Func
	}{
		{&m.styleTextFn, "styleText", 2, m.styleText},
		{&m.inheritsFn, "inherits", 2, m.inherits},
		{&m.extendFn, "_extend", 2, m.extend},
		{&m.callbackifyFn, "callbackify", 1, m.callbackify},
		{&m.sysMessageFn, "getSystemErrorMessage", 1, func(c js.FunctionCall) (js.Value, error) {
			return m.systemError(c, "getSystemErrorMessage", 271, m.sysMessageFn, m.sysErrMessage)
		}},
		{&m.sysNameFn, "getSystemErrorName", 1, func(c js.FunctionCall) (js.Value, error) {
			return m.systemError(c, "getSystemErrorName", 283, m.sysNameFn, m.sysErrName)
		}},
		{&m.errnoFn, "_errnoException", 0, func(c js.FunctionCall) (js.Value, error) {
			return m.exception(c, "_errnoException", 291, m.errnoFn, m.errnoException)
		}},
		{&m.hostPortFn, "_exceptionWithHostPort", 0, func(c js.FunctionCall) (js.Value, error) {
			return m.exception(c, "_exceptionWithHostPort", 303, m.hostPortFn, m.exceptionWithHostPort)
		}},
		{&m.parseEnvFn, "parseEnv", 1, m.parseEnv},
		{&m.getCallSitesFn, "getCallSites", 0, m.getCallSites},
	} {
		if err := fn(f.dst, f.name, f.length, f.f); err != nil {
			return js.Value{}, err
		}
	}
	onRejected, err := r.NewScopedMethod("callbackifyOnRejected", 2, func(c js.FunctionCall) (js.Value, error) {
		return m.callbackifyOnRejected(c.Argument(0), c.Argument(1))
	})
	if err != nil {
		return js.Value{}, err
	}
	m.onRejectedFn = onRejected.Keep()
	if m.isDeepFn, err = r.NewScopedMethod("isDeepStrictEqual", 2, m.isDeepStrictEqual); err != nil {
		return js.Value{}, err
	}
	m.isDeepFn = m.isDeepFn.Keep()
	if m.toUSVFn, err = r.NewScopedMethod("toUSVString", 1, m.toUSVString); err != nil {
		return js.Value{}, err
	}
	m.toUSVFn = m.toUSVFn.Keep()

	iu, err := builtin.Require(r, "internal/util")
	if err != nil {
		return js.Value{}, err
	}
	deprecate, err := iu.Get("deprecate")
	if err != nil {
		return js.Value{}, err
	}
	deprecated := func(f js.Value, msg, code string) (js.Value, error) {
		return m.call(deprecate, f, m.u.str(msg), m.u.str(code))
	}
	inspectMod, err := builtin.Require(r, "internal/util/inspect")
	if err != nil {
		return js.Value{}, err
	}
	debuglogMod, err := builtin.Require(r, "internal/util/debuglog")
	if err != nil {
		return js.Value{}, err
	}
	debuglog, err := debuglogMod.Get("debuglog")
	if err != nil {
		return js.Value{}, err
	}
	types, err := builtin.Require(r, "internal/util/types")
	if err != nil {
		return js.Value{}, err
	}
	from := func(mod js.Value, name string) func() (js.Value, error) {
		return func() (js.Value, error) { return mod.Get(name) }
	}
	is := func(v js.Value) func() (js.Value, error) { return func() (js.Value, error) { return v, nil } }
	for _, e := range []struct {
		name  string
		value func() (js.Value, error)
	}{
		{"_errnoException", is(m.errnoFn)},
		{"_exceptionWithHostPort", is(m.hostPortFn)},
		{"_extend", func() (js.Value, error) {
			return deprecated(m.extendFn, "The `util._extend` API is deprecated. Please use Object.assign() instead.", "DEP0060")
		}},
		{"callbackify", is(m.callbackifyFn)},
		{"debug", is(debuglog)},
		{"debuglog", is(debuglog)},
		{"deprecate", is(deprecate)},
		{"format", from(inspectMod, "format")},
		{"styleText", is(m.styleTextFn)},
		{"formatWithOptions", from(inspectMod, "formatWithOptions")},
		{"getCallSite", func() (js.Value, error) {
			return deprecated(m.getCallSitesFn, "The `util.getCallSite` API has been renamed to `util.getCallSites()`.", "ExperimentalWarning")
		}},
		{"getCallSites", is(m.getCallSitesFn)},
		{"getSystemErrorMap", from(iu, "getSystemErrorMap")},
		{"getSystemErrorName", is(m.sysNameFn)},
		{"getSystemErrorMessage", is(m.sysMessageFn)},
		{"inherits", is(m.inheritsFn)},
		{"inspect", is(m.inspect)},
		{"isArray", func() (js.Value, error) {
			return deprecated(m.arrayIsArray, "The `util.isArray` API is deprecated. Please use `Array.isArray()` instead.", "DEP0044")
		}},
		{"isDeepStrictEqual", is(m.isDeepFn)},
		{"promisify", from(iu, "promisify")},
		{"stripVTControlCharacters", from(inspectMod, "stripVTControlCharacters")},
		{"toUSVString", is(m.toUSVFn)},
		{"transferableAbortSignal", nil},
		{"transferableAbortController", nil},
		{"aborted", nil},
		{"types", is(types)},
		{"parseEnv", is(m.parseEnvFn)},
	} {
		if e.value == nil {
			if err := m.abortGetter(exports, e.name); err != nil {
				return js.Value{}, err
			}
			continue
		}
		v, err := e.value()
		if err != nil {
			return js.Value{}, err
		}
		if err := exports.Set(e.name, v); err != nil {
			return js.Value{}, err
		}
	}
	return exports, nil
}

// abortGetter is the literal's `get name() { return lazyAbortController().name; }`.
func (m *utilMod) abortGetter(exports js.Value, name string) error {
	line := map[string]int{"transferableAbortSignal": 457, "transferableAbortController": 460, "aborted": 463}[name]
	fname := "get " + name
	var self js.Value
	get, err := m.r.NewScopedMethod(fname, 0, func(c js.FunctionCall) (js.Value, error) {
		return m.u.inV(m.site(fname, line, 12), c.This, self, func() (js.Value, error) {
			if m.abort.IsUndefined() {
				err := m.u.in(m.site("lazyAbortController", 96, 23), js.Value{}, js.Value{}, func() error {
					mod, err := builtin.Require(m.r, "internal/abort_controller")
					if err == nil {
						m.abort = mod.Keep()
					}
					return err
				})
				if err != nil {
					return js.Value{}, err
				}
			}
			m.at(fname, line, 33)
			return m.get(m.abort, name)
		})
	})
	if err != nil {
		return err
	}
	self = get.Keep()
	return exports.DefineAccessorProperty(name, get, js.Value{}, true, true)
}

// styleText is styleText(format, text, { validateStream = true, stream = process.stdout } = {}).
func (m *utilMod) styleText(c js.FunctionCall) (js.Value, error) {
	const name = "styleText"
	r := m.r
	format, text, opts := c.Argument(0), c.Argument(1), c.Argument(2)
	return m.u.inV(m.site(name, 118, 36), c.This, m.styleTextFn, func() (js.Value, error) {
		var validateStream, stream js.Value
		if !opts.IsUndefined() {
			var err error
			if validateStream, err = m.get(opts, "validateStream"); err != nil {
				return js.Value{}, err
			}
			m.at(name, 118, 59)
			if stream, err = m.get(opts, "stream"); err != nil {
				return js.Value{}, err
			}
		}
		if validateStream.IsUndefined() {
			validateStream = r.Bool(true)
		}
		if stream.IsUndefined() {
			m.at(name, 118, 76)
			var err error
			if stream, err = m.u.processGet("stdout"); err != nil {
				return js.Value{}, err
			}
		}
		m.at(name, 119, 3)
		if _, err := Validate(r, ValidateString, text, m.u.str("text")); err != nil {
			return js.Value{}, err
		}
		m.at(name, 120, 3)
		if _, err := Validate(r, ValidateBoolean, validateStream, m.u.str("options.validateStream")); err != nil {
			return js.Value{}, err
		}
		skip := false
		if validateStream.ToBoolean() {
			is := false
			for i, f := range []js.Value{m.isReadable, m.isWritable, m.isNode} {
				m.at(name, 125+i, 8)
				v, err := m.call(f, stream)
				if err != nil {
					return js.Value{}, err
				}
				if is = v.ToBoolean(); is {
					break
				}
			}
			if !is {
				m.at(name, 129, 13)
				kinds, err := r.NewArray(m.u.str("ReadableStream"), m.u.str("WritableStream"), m.u.str("Stream"))
				if err != nil {
					return js.Value{}, err
				}
				return js.Value{}, m.throwNew(m.errArgType, m.u.str("stream"), kinds, stream)
			}
			m.at(name, 133, 21)
			colors, err := m.lazyColors()
			if err != nil {
				return js.Value{}, err
			}
			m.at(name, 133, 37)
			should, err := m.get(colors, "shouldColorize")
			if err != nil {
				return js.Value{}, err
			}
			m.at(name, 133, 38)
			if !should.IsFunction() {
				return js.Value{}, r.ThrowTypeError("lazyUtilColors(...).shouldColorize is not a function")
			}
			v, err := r.Call(should, colors, stream)
			if err != nil {
				return js.Value{}, err
			}
			skip = !v.ToBoolean()
		}
		m.at(name, 137, 23)
		isArray, err := m.call(m.arrayIsArray, format)
		if err != nil {
			return js.Value{}, err
		}
		formatArray := format
		if !isArray.ToBoolean() {
			if formatArray, err = r.NewArray(format); err != nil {
				return js.Value{}, err
			}
		}
		var left, right string
		at := js.ForOfSites{Iterator: m.site(name, 141, 21), Next: m.site(name, 141, 18), Close: m.site(name, 141, 3)}
		err = r.ForOfAt(formatArray, at, func(key js.Value) error {
			m.at(name, 142, 33)
			colors, err := m.get(m.inspect, "colors")
			if err != nil {
				return err
			}
			m.at(name, 142, 39)
			codes, err := goutil.Get(r, colors, key)
			if err != nil {
				return err
			}
			if codes.IsNullish() {
				m.at(name, 145, 55)
				colors, err := m.get(m.inspect, "colors")
				if err != nil {
					return err
				}
				m.at(name, 145, 36)
				keys, err := m.call(m.objectKeys, colors)
				if err != nil {
					return err
				}
				m.at(name, 145, 7)
				if _, err := Validate(r, ValidateOneOf, key, m.u.str("format"), keys); err != nil {
					return err
				}
			}
			if skip {
				return nil
			}
			m.at(name, 148, 40)
			open, err := goutil.Get(r, codes, r.Number(0))
			if err != nil {
				return err
			}
			m.at(name, 148, 13)
			s, err := m.escapeStyleCode(open)
			if err != nil {
				return err
			}
			left += s
			m.at(name, 149, 43)
			closing, err := goutil.Get(r, codes, r.Number(1))
			if err != nil {
				return err
			}
			m.at(name, 149, 16)
			if s, err = m.escapeStyleCode(closing); err != nil {
				return err
			}
			right = s + right
			return nil
		})
		if err != nil {
			return js.Value{}, err
		}
		if skip {
			return text, nil
		}
		return r.ToValue(left + text.String() + right)
	})
}

// escapeStyleCode is `\u001b[${code}m`.
func (m *utilMod) escapeStyleCode(code js.Value) (string, error) {
	var s string
	err := m.u.in(m.site("escapeStyleCode", 107, 20), js.Value{}, js.Value{}, func() error {
		var err error
		s, err = code.ToString()
		return err
	})
	return "\u001b[" + s + "m", err
}

// lazyColors is lazyUtilColors(): internal/util/colors, required on first use.
func (m *utilMod) lazyColors() (js.Value, error) {
	if m.colors.IsUndefined() {
		err := m.u.in(m.site("lazyUtilColors", 76, 18), js.Value{}, js.Value{}, func() error {
			c, err := builtin.Require(m.r, "internal/util/colors")
			if err == nil {
				m.colors = c.Keep()
			}
			return err
		})
		if err != nil {
			return js.Value{}, err
		}
	}
	return m.colors, nil
}

// inherits is inherits(ctor, superCtor): ctor.super_ and ctor.prototype's prototype.
func (m *utilMod) inherits(c js.FunctionCall) (js.Value, error) {
	const name = "inherits"
	r := m.r
	ctor, super := c.Argument(0), c.Argument(1)
	return js.Value{}, m.u.in(m.site(name, 172, 11), c.This, m.inheritsFn, func() error {
		if ctor.IsNullish() {
			return m.throwNew(m.errArgType, m.u.str("ctor"), m.u.str("Function"), ctor)
		}
		if super.IsNullish() {
			m.at(name, 175, 11)
			return m.throwNew(m.errArgType, m.u.str("superCtor"), m.u.str("Function"), super)
		}
		m.at(name, 177, 17)
		proto, err := m.get(super, "prototype")
		if err != nil {
			return err
		}
		if proto.IsUndefined() {
			m.at(name, 179, 56)
			if proto, err = m.get(super, "prototype"); err != nil {
				return err
			}
			m.at(name, 178, 11)
			return m.throwNew(m.errArgType, m.u.str("superCtor.prototype"), m.u.str("Object"), proto)
		}
		desc, err := r.NewObjectWithPrototype(m.u.null())
		if err != nil {
			return err
		}
		for _, kv := range []struct {
			k string
			v js.Value
		}{{"value", super}, {"writable", r.Bool(true)}, {"configurable", r.Bool(true)}} {
			if err := desc.Set(kv.k, kv.v); err != nil {
				return err
			}
		}
		m.at(name, 181, 3)
		if _, err := m.call(m.defineProperty, ctor, m.u.str("super_"), desc); err != nil {
			return err
		}
		m.at(name, 187, 29)
		ctorProto, err := m.get(ctor, "prototype")
		if err != nil {
			return err
		}
		m.at(name, 187, 50)
		superProto, err := m.get(super, "prototype")
		if err != nil {
			return err
		}
		m.at(name, 187, 3)
		_, err = m.call(m.setPrototypeOf, ctorProto, superProto)
		return err
	})
}

// extend is _extend(target, source), which the export wraps in a deprecation: source's own
// enumerable keys copied onto target, last first.
func (m *utilMod) extend(c js.FunctionCall) (js.Value, error) {
	const name = "_extend"
	r := m.r
	target, source := c.Argument(0), c.Argument(1)
	if !source.IsObject() || source.IsFunction() {
		return target, nil
	}
	return m.u.inV(m.site(name, 202, 16), c.This, m.extendFn, func() (js.Value, error) {
		keys, err := m.call(m.objectKeys, source)
		if err != nil {
			return js.Value{}, err
		}
		n, err := keys.Length()
		if err != nil {
			return js.Value{}, err
		}
		for i := n - 1; i >= 0; i-- {
			k, err := keys.GetIndex(i)
			if err != nil {
				return js.Value{}, err
			}
			m.at(name, 205, 29)
			v, err := goutil.Get(r, source, k)
			if err != nil {
				return js.Value{}, err
			}
			m.at(name, 205, 21)
			if err := goutil.Set(r, target, k, v); err != nil {
				return js.Value{}, err
			}
		}
		return target, nil
	})
}

// callbackify is callbackify(original): a function taking a callback last that calls original and
// hands its promise's outcome to the callback on the next tick, with original's own properties,
// its length one more and its name suffixed.
func (m *utilMod) callbackify(c js.FunctionCall) (js.Value, error) {
	const name = "callbackify"
	r := m.r
	original := c.Argument(0)
	return m.u.inV(m.site(name, 231, 3), c.This, m.callbackifyFn, func() (js.Value, error) {
		if _, err := Validate(r, ValidateFunction, original, m.u.str("original")); err != nil {
			return js.Value{}, err
		}
		original := original.Keep()
		site := new(string)
		var self js.Value
		fn, err := goutil.ScopedFunction(r, "callbackified", 0, func(cc js.FunctionCall) (js.Value, error) {
			return m.callbackified(*site, self, original, cc)
		})
		if err != nil {
			return js.Value{}, err
		}
		self = fn.Keep()
		m.at(name, 247, 23)
		descs, err := m.call(m.getOwnPropertyDescriptors, original)
		if err != nil {
			return js.Value{}, err
		}
		lengthDesc, err := m.get(descs, "length")
		if err != nil {
			return js.Value{}, err
		}
		m.at(name, 250, 33)
		length, err := m.get(lengthDesc, "value")
		if err != nil {
			return js.Value{}, err
		}
		if length.IsNumber() {
			n, err := goutil.Add(r, length, r.Number(1))
			if err != nil {
				return js.Value{}, err
			}
			if err := lengthDesc.Set("value", n); err != nil {
				return js.Value{}, err
			}
		}
		nameDesc, err := m.get(descs, "name")
		if err != nil {
			return js.Value{}, err
		}
		m.at(name, 253, 31)
		fname, err := m.get(nameDesc, "value")
		if err != nil {
			return js.Value{}, err
		}
		*site = "callbackified"
		if fname.IsString() {
			*site = fname.String() + "Callbackified"
			if err := nameDesc.Set("value", m.u.str(*site)); err != nil {
				return js.Value{}, err
			}
		}
		m.at(name, 256, 28)
		values, err := m.call(m.objectValues, descs)
		if err != nil {
			return js.Value{}, err
		}
		n, err := values.Length()
		if err != nil {
			return js.Value{}, err
		}
		for i := int64(0); i < n; i++ {
			d, err := values.GetIndex(i)
			if err != nil {
				return js.Value{}, err
			}
			m.at(name, 260, 5)
			if _, err := m.call(m.setPrototypeOf, d, m.u.null()); err != nil {
				return js.Value{}, err
			}
		}
		m.at(name, 262, 3)
		if _, err := m.call(m.defineProperties, fn, descs); err != nil {
			return js.Value{}, err
		}
		return fn, nil
	})
}

// callbackified is the function callbackify returns, its frames named name.
func (m *utilMod) callbackified(name string, self, original js.Value, c js.FunctionCall) (js.Value, error) {
	r := m.r
	args := c.Arguments
	var maybeCb js.Value
	if len(args) > 0 {
		maybeCb, args = args[len(args)-1], args[:len(args)-1]
	}
	this := c.This
	return js.Value{}, m.u.in(m.site(name, 238, 5), this, self, func() error {
		if _, err := Validate(r, ValidateFunction, maybeCb, m.u.str("last argument")); err != nil {
			return err
		}
		m.at(name, 239, 16)
		cb, err := m.u.call(m.bind, maybeCb, this)
		if err != nil {
			return err
		}
		cb = cb.Keep()
		m.at(name, 242, 5)
		p, err := r.Call(original, this, args...)
		if err != nil {
			return err
		}
		m.at(name, 243, 7)
		then, err := m.get(p, "then")
		if err != nil {
			return err
		}
		m.at(name, 243, 8)
		if !then.IsFunction() {
			return r.ThrowTypeError("ReflectApply(...).then is not a function")
		}
		onFulfilled, err := m.tickArrow(243, func(ret js.Value) []js.Value { return []js.Value{cb, m.u.null(), ret} })
		if err != nil {
			return err
		}
		onRejected, err := m.tickArrow(244, func(rej js.Value) []js.Value { return []js.Value{m.onRejectedFn, rej, cb} })
		if err != nil {
			return err
		}
		_, err = r.Call(then, p, onFulfilled, onRejected)
		return err
	})
}

// tickArrow is callbackified's `(x) => process.nextTick(...args(x))` on line.
func (m *utilMod) tickArrow(line int, args func(js.Value) []js.Value) (js.Value, error) {
	return m.r.NewScopedMethod("", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.u.in(m.site("", line, 30), js.Value{}, js.Value{}, func() error {
			p, err := m.u.processObject()
			if err != nil {
				return err
			}
			tick, err := m.get(p, "nextTick")
			if err != nil {
				return err
			}
			if !tick.IsFunction() {
				return m.r.ThrowTypeError("process.nextTick is not a function")
			}
			_, err = m.r.Call(tick, p, args(c.Argument(0))...)
			return err
		})
	})
}

// callbackifyOnRejected is callbackifyOnRejected(reason, cb): a falsy reason wrapped in
// ERR_FALSY_VALUE_REJECTION, which takes the stack below it.
func (m *utilMod) callbackifyOnRejected(reason, cb js.Value) (js.Value, error) {
	const name = "callbackifyOnRejected"
	return m.u.inV(m.site(name, 216, 14), js.Value{}, m.onRejectedFn, func() (js.Value, error) {
		if !reason.ToBoolean() {
			m.at(name, 216, 40)
			ctor, err := m.get(m.errFalsy, "HideStackFramesError")
			if err != nil {
				return js.Value{}, err
			}
			m.at(name, 216, 14)
			if reason, err = m.r.New(ctor, reason); err != nil {
				return js.Value{}, err
			}
			m.at(name, 217, 5)
			if _, err := m.call(m.captureStackTrace, reason, m.onRejectedFn); err != nil {
				return js.Value{}, err
			}
		}
		m.at(name, 219, 10)
		if !cb.IsFunction() {
			return js.Value{}, m.r.ThrowTypeError("cb is not a function")
		}
		return m.call(cb, reason)
	})
}

// systemError is getSystemErrorMessage(err) or getSystemErrorName(err), whose validation starts on
// line: a negative safe integer's lookup.
func (m *utilMod) systemError(c js.FunctionCall, name string, line int, self, lookup js.Value) (js.Value, error) {
	r := m.r
	e := c.Argument(0)
	return m.u.inV(m.site(name, line, 3), c.This, self, func() (js.Value, error) {
		if _, err := Validate(r, ValidateNumber, e, m.u.str("err")); err != nil {
			return js.Value{}, err
		}
		f, err := e.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		if f >= 0 || !isSafeInteger(f) {
			m.at(name, line+2, 11)
			return js.Value{}, m.throwNew(m.errOutOfRange, m.u.str("err"), m.u.str("a negative integer"), e)
		}
		m.at(name, line+4, 10)
		return m.call(lookup, e)
	})
}

func isSafeInteger(f float64) bool {
	return !math.IsInf(f, 0) && f == math.Trunc(f) && math.Abs(f) <= maxSafeInteger
}

// exception is _errnoException(...args) or _exceptionWithHostPort(...args), whose body starts on
// line: new ctor(...args) made with no stack frames, which then takes the stack below
// _exceptionWithHostPort, when Error.stackTraceLimit can be written.
func (m *utilMod) exception(c js.FunctionCall, name string, line int, self, ctor js.Value) (js.Value, error) {
	r := m.r
	return m.u.inV(m.site(name, line, 7), c.This, self, func() (js.Value, error) {
		writable, err := m.call(m.limitWritable)
		if err != nil {
			return js.Value{}, err
		}
		if !writable.ToBoolean() {
			m.at(name, line+8, 10)
			return r.New(ctor, c.Arguments...)
		}
		limitKey := m.key("stackTraceLimit")
		m.at(name, line+1, 25)
		limit, err := m.errorCtor.GetKey(limitKey)
		if err != nil {
			return js.Value{}, err
		}
		m.at(name, line+2, 27)
		if err := goutil.Set(r, m.errorCtor, limitKey, r.Number(0)); err != nil {
			return js.Value{}, err
		}
		m.at(name, line+3, 15)
		e, err := r.New(ctor, c.Arguments...)
		if err != nil {
			return js.Value{}, err
		}
		m.at(name, line+4, 27)
		if err := goutil.Set(r, m.errorCtor, limitKey, limit); err != nil {
			return js.Value{}, err
		}
		m.at(name, line+5, 3)
		if _, err := m.call(m.captureStackTrace, e, m.hostPortFn); err != nil {
			return js.Value{}, err
		}
		return e, nil
	})
}

// parseEnv is parseEnv(content): the binding's parse of a .env file's content.
func (m *utilMod) parseEnv(c js.FunctionCall) (js.Value, error) {
	const name = "parseEnv"
	content := c.Argument(0)
	return m.u.inV(m.site(name, 320, 3), c.This, m.parseEnvFn, func() (js.Value, error) {
		if _, err := Validate(m.r, ValidateString, content, m.u.str("content")); err != nil {
			return js.Value{}, err
		}
		m.at(name, 321, 18)
		return m.method(m.binding, "parseEnv", "binding", content)
	})
}

// method calls recv's method key, as recvName.key(args...) in strict code.
func (m *utilMod) method(recv js.Value, key, recvName string, args ...js.Value) (js.Value, error) {
	f, err := m.get(recv, key)
	if err != nil {
		return js.Value{}, err
	}
	if !f.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("%s.%s is not a function", recvName, key)
	}
	return m.r.Call(f, recv, args...)
}

// getCallSites is getCallSites(frameCount = 10, options): the call sites of the caller's stack,
// mapped through source maps when options.sourceMap or --enable-source-maps asks.
func (m *utilMod) getCallSites(c js.FunctionCall) (js.Value, error) {
	const name = "getCallSites"
	r := m.r
	frameCount, options := c.Argument(0), c.Argument(1)
	if frameCount.IsUndefined() {
		frameCount = r.Number(10)
	}
	return m.u.inV(m.site(name, 390, 7), c.This, m.getCallSitesFn, func() (js.Value, error) {
		sourceMapOption := func(readLine, readCol, validateLine, validateCol int) error {
			m.at(name, readLine, readCol)
			sm, err := m.get(options, "sourceMap")
			if err != nil || sm.IsUndefined() {
				return err
			}
			m.at(name, validateLine, validateCol+24)
			if sm, err = m.get(options, "sourceMap"); err != nil {
				return err
			}
			m.at(name, validateLine, validateCol)
			_, err = Validate(r, ValidateBoolean, sm, m.u.str("options.sourceMap"))
			return err
		}
		if options.IsUndefined() {
			if frameCount.TypeOf() == "object" {
				options = frameCount
				if _, err := Validate(r, ValidateObject, options, m.u.str("options")); err != nil {
					return js.Value{}, err
				}
				if err := sourceMapOption(391, 19, 392, 9); err != nil {
					return js.Value{}, err
				}
				frameCount = r.Number(10)
			} else {
				var err error
				if options, err = r.NewObject(); err != nil {
					return js.Value{}, err
				}
			}
		} else {
			m.at(name, 401, 5)
			if _, err := Validate(r, ValidateObject, options, m.u.str("options")); err != nil {
				return js.Value{}, err
			}
			if err := sourceMapOption(402, 17, 403, 7); err != nil {
				return js.Value{}, err
			}
		}
		m.at(name, 408, 3)
		if _, err := Validate(r, ValidateNumber, frameCount, m.u.str("frameCount"), r.Number(1), r.Number(200)); err != nil {
			return js.Value{}, err
		}
		m.at(name, 410, 15)
		sm, err := m.get(options, "sourceMap")
		if err != nil {
			return js.Value{}, err
		}
		mapped := sm.IsBool() && sm.ToBoolean()
		if !mapped {
			m.at(name, 410, 38)
			on, err := m.call(m.getOptionValue, m.u.str("--enable-source-maps"))
			if err != nil {
				return js.Value{}, err
			}
			if on.ToBoolean() {
				m.at(name, 410, 88)
				if sm, err = m.get(options, "sourceMap"); err != nil {
					return js.Value{}, err
				}
				mapped = !sm.IsBool() || sm.ToBoolean()
			}
		}
		if !mapped {
			m.at(name, 413, 18)
			return m.method(m.binding, "getCallSites", "binding", frameCount)
		}
		m.at(name, 411, 32)
		sites, err := m.method(m.binding, "getCallSites", "binding", frameCount)
		if err != nil {
			return js.Value{}, err
		}
		m.at(name, 411, 12)
		return m.mapCallSite(sites)
	})
}

// mapCallSite is mapCallSite(callSites): each call site reconstructed from its source map, or as it
// is when it has none.
func (m *utilMod) mapCallSite(callSites js.Value) (js.Value, error) {
	const name = "mapCallSite"
	r := m.r
	return m.u.inV(m.site(name, 365, 33), js.Value{}, js.Value{}, func() (js.Value, error) {
		result, err := r.NewArray()
		if err != nil {
			return js.Value{}, err
		}
		for i := 0; ; i++ {
			m.at(name, 365, 33)
			n, err := m.get(callSites, "length")
			if err != nil {
				return js.Value{}, err
			}
			more, err := r.LessThan(r.Number(float64(i)), n)
			if err != nil || !more {
				return result, err
			}
			m.at(name, 366, 31)
			site, err := goutil.Get(r, callSites, r.Number(float64(i)))
			if err != nil {
				return js.Value{}, err
			}
			m.at(name, 367, 19)
			found, err := m.reconstructCallSite(site)
			if err != nil {
				return js.Value{}, err
			}
			if found.IsNullish() {
				found = site
			}
			m.at(name, 368, 5)
			if err := result.Push(found); err != nil {
				return js.Value{}, err
			}
		}
	})
}

// reconstructCallSite is reconstructCallSite(callSite): the call site at its original position, by
// its script's source map, or undefined.
func (m *utilMod) reconstructCallSite(callSite js.Value) (js.Value, error) {
	const name = "reconstructCallSite"
	r := m.r
	return m.u.inV(m.site(name, 340, 11), js.Value{}, js.Value{}, func() (js.Value, error) {
		var parts [3]js.Value
		for i, p := range []struct {
			key string
			col int
		}{{"scriptName", 11}, {"lineNumber", 23}, {"columnNumber", 35}} {
			m.at(name, 340, p.col)
			v, err := m.get(callSite, p.key)
			if err != nil {
				return js.Value{}, err
			}
			parts[i] = v
		}
		m.at(name, 341, 21)
		cache, err := m.call(m.lazySourceMap)
		if err != nil {
			return js.Value{}, err
		}
		m.at(name, 341, 36)
		find, err := m.get(cache, "findSourceMap")
		if err != nil {
			return js.Value{}, err
		}
		m.at(name, 341, 37)
		if !find.IsFunction() {
			return js.Value{}, r.ThrowTypeError("lazySourceMap(...).findSourceMap is not a function")
		}
		sourceMap, err := r.Call(find, cache, parts[0])
		if err != nil || !sourceMap.ToBoolean() {
			return js.Value{}, err
		}
		var at [2]js.Value
		for i, v := range parts[1:] {
			m.at(name, 343, 48+i*18)
			var err error
			if at[i], err = goutil.Sub(r, v, r.Number(1)); err != nil {
				return js.Value{}, err
			}
		}
		m.at(name, 343, 27)
		entry, err := m.method(sourceMap, "findEntry", "sourceMap", at[0], at[1])
		if err != nil {
			return js.Value{}, err
		}
		if entry.IsNullish() {
			return js.Value{}, nil
		}
		m.at(name, 344, 13)
		source, err := m.get(entry, "originalSource")
		if err != nil || !source.ToBoolean() {
			return js.Value{}, err
		}
		out, err := r.NewObjectWithPrototype(m.u.null())
		if err != nil {
			return js.Value{}, err
		}
		m.at(name, 348, 25)
		fname, err := m.get(entry, "name")
		if err != nil {
			return js.Value{}, err
		}
		if fname.IsNullish() {
			fname = m.u.str("")
		}
		m.at(name, 349, 23)
		if source, err = m.get(entry, "originalSource"); err != nil {
			return js.Value{}, err
		}
		plusOne := func(line, readCol, opCol int, key string) (js.Value, error) {
			m.at(name, line, readCol)
			v, err := m.get(entry, key)
			if err != nil {
				return js.Value{}, err
			}
			m.at(name, line, opCol)
			return goutil.Add(r, v, r.Number(1))
		}
		line, err := plusOne(350, 23, 36, "originalLine")
		if err != nil {
			return js.Value{}, err
		}
		column, err := plusOne(351, 19, 34, "originalColumn")
		if err != nil {
			return js.Value{}, err
		}
		columnNumber, err := plusOne(352, 25, 40, "originalColumn")
		if err != nil {
			return js.Value{}, err
		}
		for _, kv := range []struct {
			k string
			v js.Value
		}{{"functionName", fname}, {"scriptName", source}, {"lineNumber", line}, {"column", column}, {"columnNumber", columnNumber}} {
			if err := out.Set(kv.k, kv.v); err != nil {
				return js.Value{}, err
			}
		}
		return out, nil
	})
}

// isDeepStrictEqual is the method isDeepStrictEqual(a, b): internal/util/comparisons', required on
// first use.
func (m *utilMod) isDeepStrictEqual(c js.FunctionCall) (js.Value, error) {
	const name = "isDeepStrictEqual"
	if m.deepSites == nil {
		m.deepSites = &[2]js.FrameSite{m.site(name, 446, 27), m.site(name, 449, 12)}
	}
	return m.u.inV(m.deepSites[0], c.This, m.isDeepFn, func() (js.Value, error) {
		if m.deepEqual.IsUndefined() {
			mod, err := builtin.Require(m.r, "internal/util/comparisons")
			if err != nil {
				return js.Value{}, err
			}
			m.at(name, 447, 9)
			f, err := m.get(mod, "isDeepStrictEqual")
			if err != nil {
				return js.Value{}, err
			}
			m.deepEqual = f.Keep()
		}
		m.r.MoveFrame(m.deepSites[1])
		if !m.deepEqual.IsFunction() {
			return js.Value{}, m.r.ThrowTypeError("internalDeepEqual is not a function")
		}
		if cmp := m.u.cmp; cmp != nil && m.deepEqual.SameAs(cmp.exports[kStrict]) {
			eq, err := cmp.deepEqual(kStrict, js.Value{}, c.Argument(0), c.Argument(1))
			return m.r.Bool(eq), err
		}
		return m.call(m.deepEqual, c.Argument(0), c.Argument(1))
	})
}

// toUSVString is the method toUSVString(input): `${input}` with lone surrogates as U+FFFD.
func (m *utilMod) toUSVString(c js.FunctionCall) (js.Value, error) {
	const name = "toUSVString"
	input := c.Argument(0)
	return m.u.inV(m.site(name, 454, 43), c.This, m.toUSVFn, func() (js.Value, error) {
		s, err := input.ToString()
		if err != nil {
			return js.Value{}, err
		}
		m.at(name, 454, 12)
		return m.u.call(m.toWellFormed, m.u.str(s))
	})
}
