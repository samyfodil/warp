package util

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/util/inspect, node 23.11.1's lib/internal/util/inspect.js in Go: util.inspect,
// util.format and their helpers. Wherever node's JS runs code the caller gave it (options' getters
// and conversions, custom inspectors, stylize, constructors' names and Symbol.hasInstance, getters,
// toStringTag, iterators, proxies' traps, errors' fields), the Go runs it in node's frame at node's
// line and column, so a throw or a stack trace there reads as node's. The output is built from Go
// strings.
//
// Two places differ from node's JS. A stylize the caller passes in the options is called with the
// context's options as `this`, an object made once per inspect call, so its writes to `this` are
// not seen by the inspection. And its result is converted to a string with String() as it returns,
// where node's template literals and joins convert it at each use (a stylize that returns no string
// makes node's inspect return or embed that value as it is).

const inspectScript = "node:internal/util/inspect"

func init() { builtin.RegisterInternal("internal/util/inspect", loadInspect) }

const (
	optShowHidden = iota
	optDepth
	optColors
	optCustomInspect
	optShowProxy
	optMaxArrayLength
	optMaxStringLength
	optBreakLength
	optCompact
	optSorted
	optGetters
	optNumericSeparator
	numOptions
)

// optionNames are inspectDefaultOptions' keys, in its order.
var optionNames = [numOptions]string{"showHidden", "depth", "colors", "customInspect", "showProxy",
	"maxArrayLength", "maxStringLength", "breakLength", "compact", "sorted", "getters", "numericSeparator"}

var optionDefaults = [numOptions]any{false, 2, false, true, false, 100, 10000, 80, 3, false, false, false}

// builtInObjects is node's set of the global names that start with a capital letter and are made of
// letters and digits, as its snapshot computes it when inspect.js loads, before node adds its own
// globals and while Iterator, SharedArrayBuffer and WebAssembly are not yet on the global object.
var builtInObjects = map[string]bool{}

func init() {
	for _, n := range []string{"Object", "Function", "Array", "Number", "Infinity", "NaN", "Boolean", "String",
		"Symbol", "Date", "Promise", "RegExp", "Error", "AggregateError", "EvalError", "RangeError",
		"ReferenceError", "SyntaxError", "TypeError", "URIError", "JSON", "Math", "Intl", "ArrayBuffer",
		"Atomics", "Uint8Array", "Int8Array", "Uint16Array", "Int16Array", "Uint32Array", "Int32Array",
		"Float32Array", "Float64Array", "Uint8ClampedArray", "BigUint64Array", "BigInt64Array", "DataView",
		"Map", "BigInt", "Set", "WeakMap", "WeakSet", "Proxy", "Reflect", "FinalizationRegistry", "WeakRef"} {
		builtInObjects[n] = true
	}
}

// inspect.colors in node's order: each color's code and its reset code.
var colorTable = [...]struct {
	name    string
	on, off int
}{
	{"reset", 0, 0}, {"bold", 1, 22}, {"dim", 2, 22}, {"italic", 3, 23}, {"underline", 4, 24}, {"blink", 5, 25},
	{"inverse", 7, 27}, {"hidden", 8, 28}, {"strikethrough", 9, 29}, {"doubleunderline", 21, 24},
	{"black", 30, 39}, {"red", 31, 39}, {"green", 32, 39}, {"yellow", 33, 39}, {"blue", 34, 39},
	{"magenta", 35, 39}, {"cyan", 36, 39}, {"white", 37, 39}, {"bgBlack", 40, 49}, {"bgRed", 41, 49},
	{"bgGreen", 42, 49}, {"bgYellow", 43, 49}, {"bgBlue", 44, 49}, {"bgMagenta", 45, 49}, {"bgCyan", 46, 49},
	{"bgWhite", 47, 49}, {"framed", 51, 54}, {"overlined", 53, 55}, {"gray", 90, 39}, {"redBright", 91, 39},
	{"greenBright", 92, 39}, {"yellowBright", 93, 39}, {"blueBright", 94, 39}, {"magentaBright", 95, 39},
	{"cyanBright", 96, 39}, {"whiteBright", 97, 39}, {"bgGray", 100, 49}, {"bgRedBright", 101, 49},
	{"bgGreenBright", 102, 49}, {"bgYellowBright", 103, 49}, {"bgBlueBright", 104, 49},
	{"bgMagentaBright", 105, 49}, {"bgCyanBright", 106, 49}, {"bgWhiteBright", 107, 49},
}

// colorAliases are defineColorAlias's calls: an alias and the color it reads and writes.
var colorAliases = [...][2]string{
	{"gray", "grey"}, {"gray", "blackBright"}, {"bgGray", "bgGrey"}, {"bgGray", "bgBlackBright"},
	{"dim", "faint"}, {"strikethrough", "crossedout"}, {"strikethrough", "strikeThrough"},
	{"strikethrough", "crossedOut"}, {"hidden", "conceal"}, {"inverse", "swapColors"},
	{"inverse", "swapcolors"}, {"doubleunderline", "doubleUnderline"},
}

var styleTable = [...][2]string{
	{"special", "cyan"}, {"number", "yellow"}, {"bigint", "yellow"}, {"boolean", "yellow"},
	{"undefined", "grey"}, {"null", "bold"}, {"string", "green"}, {"symbol", "green"}, {"date", "magenta"},
	{"regexp", "red"}, {"module", "underline"},
}

// wellKnownPrototype is an entry of node's wellKnownPrototypes: a builtin prototype, its name and
// its constructor, which name an object even when the prototype's constructor property was changed.
type wellKnownPrototype struct {
	proto, ctor js.Value
	name        string
}

type inspectKey struct{}

// inspectMod is internal/util/inspect in a Runtime.
type inspectMod struct {
	r       *js.Runtime
	u       *internalUtil
	sites   map[uint32]js.FrameSite
	exports js.Value

	inspectFn, formatFn, formatWithOptionsFn, getStringWidthFn, stripVTFn, isrFn js.Value
	stylizeNoColorFn, stylizeWithColorFn, defaultsGetFn, defaultsSetFn           js.Value

	defaults                                    js.Value // inspectDefaultOptions
	custom                                      js.Value // customInspectSymbol
	symToStringTag, symIterator, symToPrimitive js.Value
	optKeys                                     [numOptions]js.PropKey
	stylizeKey                                  js.PropKey
	objectCtor                                  js.Value
	wellKnown                                   [7]wellKnownPrototype

	hexSlice, urlCtor, isStackOverflowFn js.Value
	circularMsg                          string
	circularKnown                        bool
	depth                                int // formatValue calls in progress
}

// inspectOf is r's internal/util/inspect, made on first use: by the module's load, or by a Go
// caller.
func inspectOf(r *js.Runtime) (*inspectMod, error) {
	if m, ok := r.Data(inspectKey{}).(*inspectMod); ok {
		return m, nil
	}
	u, err := of(r)
	if err != nil {
		return nil, err
	}
	m := &inspectMod{r: r, u: u, sites: map[uint32]js.FrameSite{}}
	if err := m.init(); err != nil {
		return nil, err
	}
	r.SetData(inspectKey{}, m)
	return m, nil
}

func loadInspect(r *js.Runtime, module js.Value) error {
	m, err := inspectOf(r)
	if err != nil {
		return err
	}
	return module.Set("exports", m.exports)
}

// site is node's frame of the function name at line:col.
func (m *inspectMod) site(name string, line, col int) js.FrameSite {
	k := uint32(line)<<12 | uint32(col)
	s, ok := m.sites[k]
	if !ok {
		s = m.r.FrameSite(name, inspectScript, line, col)
		m.sites[k] = s
	}
	return s
}

// in runs fn in the frame of node's function name, which a plain call made, at line:col.
func (m *inspectMod) in(name string, line, col int, fn func() error) error {
	return m.r.InFrame(m.site(name, line, col), js.Value{}, fn)
}

// at moves the running frame, name's, to line:col.
func (m *inspectMod) at(name string, line, col int) { m.r.MoveFrame(m.site(name, line, col)) }

func (m *inspectMod) str(s string) js.Value { return m.u.str(s) }

func (m *inspectMod) init() error {
	r := m.r
	var err error
	keep := func(v js.Value, e error) js.Value {
		if err == nil {
			err = e
		}
		return v.Keep()
	}
	for i, n := range optionNames {
		if m.optKeys[i], err = r.PropKey(n); err != nil {
			return err
		}
	}
	if m.stylizeKey, err = r.PropKey("stylize"); err != nil {
		return err
	}
	m.defaults = keep(r.NewObject())
	if err != nil {
		return err
	}
	for i, n := range optionNames {
		if err := m.defaults.Set(n, optionDefaults[i]); err != nil {
			return err
		}
	}
	if err := m.defaults.SetIntegrityLevel(false); err != nil {
		return err
	}
	internalUtil, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	m.custom = keep(internalUtil.Get("customInspectSymbol"))
	m.symToStringTag = keep(m.u.primordial("SymbolToStringTag"))
	m.symIterator = keep(m.u.primordial("SymbolIterator"))
	m.symToPrimitive = keep(m.u.primordial("SymbolToPrimitive"))
	m.objectCtor = keep(m.u.primordial("Object"))
	for i, wk := range [...][3]string{{"ArrayPrototype", "Array", "Array"},
		{"ArrayBufferPrototype", "ArrayBuffer", "ArrayBuffer"}, {"FunctionPrototype", "Function", "Function"},
		{"MapPrototype", "Map", "Map"}, {"ObjectPrototype", "Object", "Object"}, {"SetPrototype", "Set", "Set"},
		{"TypedArrayPrototype", "TypedArray", "TypedArray"}} {
		m.wellKnown[i] = wellKnownPrototype{proto: keep(m.u.primordial(wk[0])), ctor: keep(m.u.primordial(wk[1])), name: wk[2]}
	}
	if err != nil {
		return err
	}
	fn := func(name string, length int, f js.Func) js.Value {
		return keep(goutil.ScopedFunction(r, name, length, f))
	}
	m.isrFn = fn("identicalSequenceRange", 2, m.identicalSequenceRangeCall)
	m.inspectFn = fn("inspect", 2, m.inspectCall)
	m.formatFn = fn("format", 0, m.formatCall)
	m.formatWithOptionsFn = fn("formatWithOptions", 1, m.formatWithOptionsCall)
	m.getStringWidthFn = fn("getStringWidth", 1, m.getStringWidthCall)
	m.stripVTFn = fn("stripVTControlCharacters", 1, m.stripVTCall)
	isZeroWidth := fn("isZeroWidthCodePoint", 1, m.isZeroWidthCall)
	m.stylizeNoColorFn = fn("stylizeNoColor", 1, func(c js.FunctionCall) (js.Value, error) { return c.Argument(0), nil })
	m.stylizeWithColorFn = fn("stylizeWithColor", 2, m.stylizeWithColorCall)
	m.defaultsGetFn = keep(r.NewScopedMethod("get", 0, func(js.FunctionCall) (js.Value, error) { return m.defaults, nil }))
	m.defaultsSetFn = keep(r.NewScopedMethod("set", 1, m.setDefaultOptions))
	if err != nil {
		return err
	}
	if err := m.inspectFn.SetKeyValue(m.str("custom"), m.custom); err != nil {
		return err
	}
	if err := m.inspectFn.DefineAccessorProperty("defaultOptions", m.defaultsGetFn, m.defaultsSetFn, false, false); err != nil {
		return err
	}
	colors, err := m.colorsObject()
	if err != nil {
		return err
	}
	if err := m.inspectFn.Set("colors", colors); err != nil {
		return err
	}
	styles, err := r.NewObjectWithPrototype(m.u.null())
	if err != nil {
		return err
	}
	for _, s := range styleTable {
		if err := styles.Set(s[0], s[1]); err != nil {
			return err
		}
	}
	if err := m.inspectFn.Set("styles", styles); err != nil {
		return err
	}
	m.exports = keep(r.NewObject())
	if err != nil {
		return err
	}
	for _, e := range [...]struct {
		name string
		v    js.Value
	}{{"identicalSequenceRange", m.isrFn}, {"inspect", m.inspectFn}, {"inspectDefaultOptions", m.defaults},
		{"format", m.formatFn}, {"formatWithOptions", m.formatWithOptionsFn}, {"getStringWidth", m.getStringWidthFn},
		{"stripVTControlCharacters", m.stripVTFn}, {"isZeroWidthCodePoint", isZeroWidth}} {
		if err := m.exports.Set(e.name, e.v); err != nil {
			return err
		}
	}
	return nil
}

// colorsObject is inspect.colors: a null-prototype object of [code, reset] pairs, and its aliases,
// accessors that read and write the color they name through `this`.
func (m *inspectMod) colorsObject() (js.Value, error) {
	r := m.r
	colors, err := r.NewObjectWithPrototype(m.u.null())
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range colorTable {
		pair, err := r.NewArray(r.Number(float64(c.on)), r.Number(float64(c.off)))
		if err != nil {
			return js.Value{}, err
		}
		if err := colors.Set(c.name, pair); err != nil {
			return js.Value{}, err
		}
	}
	for _, a := range colorAliases {
		target := m.str(a[0]).Keep()
		get, err := r.NewScopedMethod("get", 0, func(c js.FunctionCall) (js.Value, error) {
			var v js.Value
			err := r.InFrameOf(m.site("get", 460, 18), c.This, js.Value{}, func() (err error) {
				v, err = goutil.Get(r, c.This, target)
				return err
			})
			return v, err
		})
		if err != nil {
			return js.Value{}, err
		}
		set, err := r.NewScopedMethod("set", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, r.InFrameOf(m.site("set", 463, 20), c.This, js.Value{}, func() error {
				return goutil.Set(r, c.This, target, c.Argument(0))
			})
		})
		if err != nil {
			return js.Value{}, err
		}
		if err := colors.DefineAccessorProperty(a[1], get, set, false, true); err != nil {
			return js.Value{}, err
		}
	}
	return colors, nil
}

// setDefaultOptions is the setter of inspect.defaultOptions: options' own enumerable properties
// assigned onto inspectDefaultOptions, which is sealed.
func (m *inspectMod) setDefaultOptions(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := m.r.InFrameOf(m.site("set", 397, 5), c.This, m.defaultsSetFn, func() error {
		options := c.Argument(0)
		if _, err := Validate(m.r, ValidateObject, options, m.str("options")); err != nil {
			return err
		}
		m.at("set", 398, 12)
		var err error
		out, err = m.u.callPrimordial("ObjectAssign", m.defaults, options)
		return err
	})
	return out, err
}

// inspectCtx is node's ctx of one inspect call: its options, as the caller gave them, and the
// state of the walk.
type inspectCtx struct {
	opt            [numOptions]js.Value
	stylize        js.Value
	userOptions    js.Value
	indentationLvl int
	currentDepth   float64
	seen           []js.Value
	circular       []js.Value // the objects [Circular *n] names, n-1 their index
	budget         map[int]int
	this           js.Value // the ctx object a caller's stylize is called on
}

// newCtx is inspect's ctx before the caller's options: inspectDefaultOptions' values.
func (m *inspectMod) newCtx() (*inspectCtx, error) {
	ctx := &inspectCtx{stylize: m.stylizeNoColorFn}
	for i, k := range m.optKeys {
		v, err := m.defaults.GetProp(k)
		if err != nil {
			return nil, err
		}
		ctx.opt[i] = v
	}
	return ctx, nil
}

func optionIndex(key string) int {
	for i, n := range optionNames {
		if n == key {
			return i
		}
	}
	return -1
}

// inspectCall is inspect(value, opts), the export.
func (m *inspectMod) inspectCall(c js.FunctionCall) (js.Value, error) {
	s, err := m.inspect(c.This, m.inspectFn, c.Arguments)
	if err != nil {
		return js.Value{}, err
	}
	return m.str(s), nil
}

// inspect is a call of inspect on this with args, in inspect's frame.
func (m *inspectMod) inspect(this, callee js.Value, args []js.Value) (string, error) {
	var out string
	err := m.r.InFrameOf(m.site("inspect", 367, 23), this, callee, func() error {
		ctx, err := m.newCtx()
		if err != nil {
			return err
		}
		if len(args) > 1 {
			if len(args) > 2 {
				if !args[2].IsUndefined() {
					ctx.opt[optDepth] = args[2]
				}
				if len(args) > 3 && !args[3].IsUndefined() {
					ctx.opt[optColors] = args[3]
				}
			}
			if err := m.applyOptions(ctx, args[1]); err != nil {
				return err
			}
		}
		var v js.Value
		if len(args) > 0 {
			v = args[0]
		}
		out, err = m.inspectWith(ctx, v)
		return err
	})
	return out, err
}

// applyOptions is inspect's reading of opts: a boolean is showHidden; an object's own enumerable
// keys that name an option, or stylize, set it, and any other key makes opts the userOptions handed
// to custom inspectors.
func (m *inspectMod) applyOptions(ctx *inspectCtx, opts js.Value) error {
	if opts.IsBool() {
		ctx.opt[optShowHidden] = opts
		return nil
	}
	if !opts.ToBoolean() {
		return nil
	}
	var keys []js.Value
	if m.r.IsProxy(opts) || !opts.IsObject() {
		ks, err := m.u.callPrimordial("ObjectKeys", opts)
		if err != nil {
			return err
		}
		if keys, err = m.r.Iterate(ks); err != nil {
			return err
		}
	} else {
		names, err := opts.Keys()
		if err != nil {
			return err
		}
		keys = make([]js.Value, len(names))
		for i, n := range names {
			keys[i] = m.str(n)
		}
	}
	m.at("inspect", 376, 26)
	for _, key := range keys {
		name := key.String()
		i := optionIndex(name)
		if i < 0 && name != "stylize" {
			if ctx.userOptions.IsUndefined() {
				ctx.userOptions = opts
			}
			continue
		}
		v, err := opts.GetKey(key)
		if err != nil {
			return err
		}
		if i < 0 {
			ctx.stylize = v
		} else {
			ctx.opt[i] = v
		}
	}
	return nil
}

// inspectWith is the end of inspect, ctx's options set: the colors' stylize, the null lengths, and
// formatValue.
func (m *inspectMod) inspectWith(ctx *inspectCtx, v js.Value) (string, error) {
	if ctx.opt[optColors].ToBoolean() {
		ctx.stylize = m.stylizeWithColorFn
	}
	if ctx.opt[optMaxArrayLength].IsNull() {
		ctx.opt[optMaxArrayLength] = m.r.Number(inf)
	}
	if ctx.opt[optMaxStringLength].IsNull() {
		ctx.opt[optMaxStringLength] = m.r.Number(inf)
	}
	m.at("inspect", 387, 10)
	return m.formatValue(ctx, v, 0, false)
}

// thisObject is the ctx a caller's stylize is called on: an object of ctx's state and options as
// they are when it is first called.
func (m *inspectMod) thisObject(ctx *inspectCtx) (js.Value, error) {
	if !ctx.this.IsUndefined() {
		return ctx.this, nil
	}
	r := m.r
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	budget, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	seen, err := r.NewArray(ctx.seen...)
	if err != nil {
		return js.Value{}, err
	}
	for _, e := range [...]struct {
		k string
		v js.Value
	}{{"budget", budget}, {"indentationLvl", r.Number(float64(ctx.indentationLvl))}, {"seen", seen},
		{"currentDepth", r.Number(ctx.currentDepth)}, {"stylize", ctx.stylize}} {
		if err := o.Set(e.k, e.v); err != nil {
			return js.Value{}, err
		}
	}
	for i, k := range m.optKeys {
		if err := o.SetProp(k, ctx.opt[i]); err != nil {
			return js.Value{}, err
		}
	}
	if !ctx.userOptions.IsUndefined() {
		if err := o.Set("userOptions", ctx.userOptions); err != nil {
			return js.Value{}, err
		}
	}
	ctx.this = o
	return o, nil
}

// getUserOptions is the options object a custom inspector gets: ctx's stylize and options, then the
// caller's own options spread over them. For a value from another context (or a proxy), it has no
// prototype and no object-valued options, and its stylize is a wrapper that returns a string or the
// value it was given.
func (m *inspectMod) getUserOptions(ctx *inspectCtx, crossContext bool) (js.Value, error) {
	var ret js.Value
	err := m.in("getUserOptions", 292, 12, func() error {
		r := m.r
		keys := make([]js.PropKey, 0, numOptions+1)
		vals := make([]js.Value, 0, numOptions+1)
		keys = append(keys, m.stylizeKey)
		vals = append(vals, ctx.stylize)
		keys = append(keys, m.optKeys[:]...)
		vals = append(vals, ctx.opt[:]...)
		var err error
		if ret, err = r.NewObjectWith(js.Value{}, keys, vals); err != nil {
			return err
		}
		if !ctx.userOptions.IsUndefined() {
			if err := ret.CopyDataProperties(ctx.userOptions); err != nil {
				return err
			}
		}
		if !crossContext {
			return nil
		}
		if err := ret.SetPrototype(m.u.null()); err != nil {
			return err
		}
		names, err := ret.Keys()
		if err != nil {
			return err
		}
		for _, n := range names {
			v, err := ret.Get(n)
			if err != nil {
				return err
			}
			if v.IsObject() {
				if err := ret.Delete(n); err != nil {
					return err
				}
			}
		}
		wrapper, err := m.crossContextStylize(ctx)
		if err != nil {
			return err
		}
		return ret.Set("stylize", wrapper)
	})
	return ret, err
}

// crossContextStylize is the stylize getUserOptions gives a value from another context: ctx's
// stylize called on value and flavour, its result as a string, or value when it throws.
func (m *inspectMod) crossContextStylize(ctx *inspectCtx) (js.Value, error) {
	r := m.r
	this, err := m.thisObject(ctx)
	if err != nil {
		return js.Value{}, err
	}
	this = this.Keep()
	var wrapper js.Value
	wrapper, err = r.NewMethod("", 2, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		err := r.InFrameOf(m.site("", 311, 27), c.This, wrapper, func() error {
			value := c.Argument(0)
			out = value
			fn, err := this.Get("stylize")
			if err != nil {
				return m.swallow(err)
			}
			if !fn.IsFunction() {
				return m.swallow(r.ThrowTypeError("ctx.stylize is not a function"))
			}
			res, err := r.Call(fn, this, value, c.Argument(1))
			if err != nil {
				return m.swallow(err)
			}
			s, err := res.ToString()
			if err != nil {
				return m.swallow(err)
			}
			out = m.str(s)
			return nil
		})
		return out, err
	})
	if err != nil {
		return js.Value{}, err
	}
	wrapper = wrapper.Keep()
	return wrapper, wrapper.SetPrototype(m.u.null())
}

// swallow is a catch that drops what JS threw; an error no JS catch sees goes on.
func (m *inspectMod) swallow(err error) error {
	if _, ok := thrown(err); ok {
		return nil
	}
	return err
}

// stylize is a call of ctx's stylize fn, which the JS calls as callee (ctx.stylize, a method of
// ctx, or a variable holding it), on str and style; the caller has moved its frame to the call.
func (m *inspectMod) stylize(ctx *inspectCtx, fn js.Value, callee string, str, style string) (string, error) {
	switch {
	case fn.SameAs(m.stylizeNoColorFn):
		return str, nil
	case fn.SameAs(m.stylizeWithColorFn):
		return m.stylizeWithColor(str, style)
	case !fn.IsFunction():
		return "", m.r.ThrowTypeError("%s is not a function", callee)
	}
	var this js.Value
	if callee == "ctx.stylize" {
		var err error
		if this, err = m.thisObject(ctx); err != nil {
			return "", err
		}
	}
	res, err := m.r.Call(fn, this, m.str(str), m.str(style))
	if err != nil {
		return "", err
	}
	if res.IsString() {
		return res.String(), nil
	}
	return res.ToString()
}

// stylizeWithColor is str in the colors inspect.styles[styleType] names in inspect.colors, as node's
// function reads them at each call.
func (m *inspectMod) stylizeWithColor(str, styleType string) (string, error) {
	var out string
	err := m.in("stylizeWithColor", 584, 31, func() error {
		styles, err := m.inspectFn.Get("styles")
		if err != nil {
			return err
		}
		if styles.IsNullish() {
			return m.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", styles.String(), styleType)
		}
		style, err := styles.Get(styleType)
		if err != nil {
			return err
		}
		out = str
		if style.IsUndefined() {
			return nil
		}
		m.at("stylizeWithColor", 586, 27)
		colors, err := m.inspectFn.Get("colors")
		if err != nil {
			return err
		}
		m.at("stylizeWithColor", 586, 33)
		color, err := goutil.Get(m.r, colors, style)
		if err != nil || color.IsUndefined() {
			return err
		}
		m.at("stylizeWithColor", 588, 21)
		on, err := m.indexString(color, 0)
		if err != nil {
			return err
		}
		m.at("stylizeWithColor", 588, 29)
		off, err := m.indexString(color, 1)
		if err != nil {
			return err
		}
		out = "\x1b[" + on + "m" + str + "\x1b[" + off + "m"
		return nil
	})
	return out, err
}

// indexString is `${v[i]}`.
func (m *inspectMod) indexString(v js.Value, i int) (string, error) {
	x, err := goutil.Get(m.r, v, m.r.Number(float64(i)))
	if err != nil {
		return "", err
	}
	return x.ToString()
}

// stylizeWithColorCall is stylizeWithColor(str, styleType) as a caller's code calls it, from the
// options a custom inspector got: str itself when no color applies.
func (m *inspectMod) stylizeWithColorCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := m.r.InFrameOf(m.site("stylizeWithColor", 584, 31), c.This, m.stylizeWithColorFn, func() error {
		str, styleType := c.Argument(0), c.Argument(1)
		out = str
		styles, err := m.inspectFn.Get("styles")
		if err != nil {
			return err
		}
		style, err := goutil.Get(m.r, styles, styleType)
		if err != nil || style.IsUndefined() {
			return err
		}
		m.at("stylizeWithColor", 586, 27)
		colors, err := m.inspectFn.Get("colors")
		if err != nil {
			return err
		}
		m.at("stylizeWithColor", 586, 33)
		color, err := goutil.Get(m.r, colors, style)
		if err != nil || color.IsUndefined() {
			return err
		}
		m.at("stylizeWithColor", 588, 21)
		on, err := m.indexString(color, 0)
		if err != nil {
			return err
		}
		s, err := str.ToString()
		if err != nil {
			return err
		}
		m.at("stylizeWithColor", 588, 29)
		off, err := m.indexString(color, 1)
		if err != nil {
			return err
		}
		out = m.str("\x1b[" + on + "m" + s + "\x1b[" + off + "m")
		return nil
	})
	return out, err
}
