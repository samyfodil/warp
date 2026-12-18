package tls

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

// node 23.11.1's lib/tls.js, lib/_tls_common.js and lib/internal/tls/secure-context.js in Go. Each
// function runs in the frame node's has, moved to each of its calls that can throw or run
// JavaScript, at the line and column of the call in node's file, so what they throw shows node's
// stack. They read and call what node's code reads and calls: a property node reads off a value it
// was given is read off it, and a method it calls on one is looked up and called, so a value with
// its own replace, split or reduce sees what it sees under node.

const (
	tlsScript    = "node:tls"
	commonScript = "node:_tls_common"
	configScript = "node:internal/tls/secure-context"
)

func init() {
	builtin.RegisterInternal("tls", loadTLS)
	builtin.RegisterInternal("_tls_common", loadCommon)
	builtin.RegisterInternal("internal/tls/secure-context", loadConfig)
}

type libKey struct{}

// tlsLib is what the three modules share in a Runtime.
type tlsLib struct {
	r                       *js.Runtime
	tlsF, commonF, configF  *goutil.Frames
	process, buffer, null   js.Value
	isArray, forEach, split js.Value
	freeze, jsonParse       js.Value
	fromCharCode            js.Value
	arrayCtor               js.Value
	emptyObject             js.Value
	tlsExports              js.Value

	// _tls_common's
	secureContext, nativeSecureContext js.Value

	// tls's
	net, canonicalizeIP, getOptionValue                      js.Value
	isUint8Array, isArrayBufferView                          js.Value
	toLowerCase, altNamePattern                              js.Value
	cryptoBinding                                            js.Value
	bundledCAs, extraCAs, systemCAs, defaultCAs              js.Value
	haveBundledCAs, haveExtraCAs, haveSystemCAs, haveDefault bool

	// secure-context's
	toBuf js.Value

	ws  *wrapState           // _tls_wrap's
	hs  *httpsState          // https's
	sp  *securePairState     // internal/tls/secure-pair's
	jss *jsStreamSocketState // internal/js_stream_socket's

	keys  map[string]js.Value   // interned constant strings and property names
	props map[string]js.PropKey // property names with their inline caches

	// templates of the functions made per call
	isBadT, wildcardT, eachNameT, sumT, infoAccessT, caCertT, certT, pfxT *js.FunctionTemplate
}

func libOf(r *js.Runtime) (*tlsLib, error) {
	if l, ok := r.Data(libKey{}).(*tlsLib); ok {
		return l, nil
	}
	p, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	l := &tlsLib{
		r:       r,
		tlsF:    goutil.NewFrames(r, tlsScript),
		commonF: goutil.NewFrames(r, commonScript),
		configF: goutil.NewFrames(r, configScript),
		keys:    map[string]js.Value{},
		props:   map[string]js.PropKey{},
	}
	for _, x := range []struct {
		v    *js.Value
		name string
	}{
		{&l.isArray, "ArrayIsArray"}, {&l.forEach, "ArrayPrototypeForEach"}, {&l.split, "StringPrototypeSplit"},
		{&l.freeze, "ObjectFreeze"}, {&l.jsonParse, "JSONParse"}, {&l.fromCharCode, "StringFromCharCode"},
		{&l.arrayCtor, "Array"},
	} {
		v, err := p.Get(x.name)
		if err != nil {
			return nil, err
		}
		*x.v = v.Keep()
	}
	if l.process, err = require.Require(r, "process"); err != nil {
		return nil, err
	}
	l.process = l.process.Keep()
	if l.null, err = r.ToValue(nil); err != nil {
		return nil, err
	}
	l.null = l.null.Keep()
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return nil, err
	}
	if l.emptyObject, err = util.Get("kEmptyObject"); err != nil {
		return nil, err
	}
	l.emptyObject = l.emptyObject.Keep()
	buffer, err := builtin.Require(r, "buffer")
	if err != nil {
		return nil, err
	}
	if l.buffer, err = buffer.Get("Buffer"); err != nil {
		return nil, err
	}
	l.buffer = l.buffer.Keep()
	r.SetData(libKey{}, l)
	return l, nil
}

// str is the JS string s; making one fails only on a full arena, which the next operation reports.
func (l *tlsLib) str(s string) js.Value {
	v, _ := l.r.ToValue(s)
	return v
}

func (l *tlsLib) num(f float64) js.Value { return l.r.Number(f) }

// key is the constant string s, interned (Runtime.Key) once: a property name or a literal of node's.
func (l *tlsLib) key(s string) js.Value {
	if v, ok := l.keys[s]; ok {
		return v
	}
	v, err := l.r.Key(s)
	if err != nil {
		return l.str(s)
	}
	v = v.Keep()
	l.keys[s] = v
	return v
}

// prop is the property name with its inline cache.
func (l *tlsLib) prop(name string) (js.PropKey, bool) {
	if k, ok := l.props[name]; ok {
		return k, true
	}
	k, err := l.r.PropKey(name)
	if err != nil {
		return js.PropKey{}, false
	}
	l.props[name] = k
	return k, true
}

// get is strict-mode o[key].
func (l *tlsLib) get(o js.Value, key string) (js.Value, error) {
	if o.IsObject() {
		if k, ok := l.prop(key); ok {
			return o.GetProp(k)
		}
	}
	return goutil.Get(l.r, o, l.key(key))
}

// set is strict-mode o[key] = v.
func (l *tlsLib) set(o js.Value, key string, v js.Value) error {
	return goutil.Set(l.r, o, l.key(key), v)
}

// define is the property key: v of an object literal: defined, as no setter of the prototype chain
// sees it.
func (l *tlsLib) define(o js.Value, key string, v js.Value) error {
	return o.DefineDataProperty(key, v, true, true, true)
}

// call is a call of fn, which the expression expr names in V8's TypeError when fn is no function.
func (l *tlsLib) call(fn, this js.Value, expr string, args ...js.Value) (js.Value, error) {
	if !fn.IsFunction() {
		return js.Value{}, l.r.ThrowTypeError("%s is not a function", expr)
	}
	return l.r.Call(fn, this, args...)
}

// invoke is o.name(...args), expr naming o.name in V8's TypeError.
func (l *tlsLib) invoke(o js.Value, name, expr string, args ...js.Value) (js.Value, error) {
	fn, err := l.get(o, name)
	if err != nil {
		return js.Value{}, err
	}
	return l.call(fn, o, expr, args...)
}

// regExp is a regular expression literal's object: a new one each time the literal runs.
func (l *tlsLib) regExp(source, flags string) (js.Value, error) {
	return l.r.RegExpLiteral(source, flags)
}

// closure is a function of the template *t (made on first use from name, length and fn) carrying
// data, the state a closure of node's has: a function per call costs an object.
func (l *tlsLib) closure(t **js.FunctionTemplate, name string, length int, fn js.Func, data js.Value) (js.Value, error) {
	if *t == nil {
		tm, err := l.r.NewFunctionTemplate(name, length, fn)
		if err != nil {
			return js.Value{}, err
		}
		*t = tm
	}
	return (*t).New(data)
}

// fnClosure is closure for a function declaration or expression of node's: `new` may call it and it
// has a prototype.
func (l *tlsLib) fnClosure(t **js.FunctionTemplate, name string, length int, fn js.Func, data js.Value) (js.Value, error) {
	if *t == nil {
		tm, err := l.r.NewConstructorTemplate(name, length, fn)
		if err != nil {
			return js.Value{}, err
		}
		*t = tm
	}
	return (*t).New(data)
}

// arrayOf is ArrayIsArray(v) ? v : [v].
func (l *tlsLib) arrayOf(v js.Value) (js.Value, error) {
	is, err := l.r.Call(l.isArray, js.Value{}, v)
	if err != nil || is.ToBoolean() {
		return v, err
	}
	return l.r.NewArray(v)
}

// less is a < b of two values node compares as numbers.
func less(a, b js.Value) (bool, error) {
	x, err := a.ToNumber()
	if err != nil {
		return false, err
	}
	y, err := b.ToNumber()
	return x < y, err
}

// lessEq is a <= b of two values node compares as numbers: false when either is NaN.
func lessEq(a, b js.Value) (bool, error) {
	x, err := a.ToNumber()
	if err != nil {
		return false, err
	}
	y, err := b.ToNumber()
	return x <= y, err
}

// tls is tls's exports, as `require('tls')` in _tls_common and secure-context reads them.
func (l *tlsLib) tls() (js.Value, error) {
	if l.tlsExports.IsObject() {
		return l.tlsExports, nil
	}
	v, err := builtin.Require(l.r, "tls")
	if err != nil {
		return js.Value{}, err
	}
	l.tlsExports = v.Keep()
	return l.tlsExports, nil
}

// fn makes a function declaration of the module: a constructor with a prototype, as V8 makes one.
func (l *tlsLib) fn(name string, length int, body js.Func) (js.Value, error) {
	return goutil.ScopedFunction(l.r, name, length, body)
}

// arrow makes an arrow function (or a method): no prototype, and new refuses it.
func (l *tlsLib) arrow(name string, length int, body js.Func) (js.Value, error) {
	return l.r.NewScopedMethod(name, length, body)
}

// optionValue is internal/options' getOptionValue(name).
func (l *tlsLib) optionValue(name string) (js.Value, error) {
	return l.r.Call(l.getOptionValue, js.Value{}, l.str(name))
}

// throwNew throws `new codes[code](...args)`.
func (l *tlsLib) throwNew(code string, args ...any) error {
	return nerrors.ThrowNew(l.r, "", code, args...)
}
