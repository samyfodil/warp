package webidl

import (
	"math"

	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func init() { builtin.RegisterInternal("internal/webidl", loadModule) }

// node 23.11.1's lib/internal/webidl.js in Go: type, the converters, convertToInt, evenRound,
// makeException and the converter factories. Each function runs in node's frame, its reads, calls
// and conversions at node's line and column; the arithmetic between them is Go's.

// The values type answers, in the order of node's symbols.
const (
	tUndefined = iota
	tBoolean
	tString
	tSymbol
	tNumber
	tBigInt
	tNull
	tObject
	numTypes
)

var typeNames = [numTypes]string{"undefined", "boolean", "string", "symbol", "number", "bigint", "null", "object"}

const seqMessage = "can not be converted to sequence."

type idlLib struct {
	r                                            *js.Runtime
	l                                            *goutil.Lib
	f                                            *goutil.Frames
	kEmptyObject, symIterator, null              js.Value
	typeError, assign, safeSet, setHas, toSorted js.Value
	isPrototypeOf, str, trunc, pow, push         js.Value
	types                                        [numTypes]js.Value
	typeFn, convertToIntFn, evenRoundFn          js.Value
	makeExceptionFn, createEnumFn, createDictFn  js.Value
	createSeqFn, createIfaceFn                   js.Value
	anyFn, objectFn, domStringFn, compareFn      js.Value
	enumT, dictT, seqT, ifaceT                   *js.FunctionTemplate
}

func loadModule(r *js.Runtime, module js.Value) error {
	w := &idlLib{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/webidl")}
	if err := builtin.Take(r, w.l,
		builtin.Prim(&w.push, "ArrayPrototypePush"), builtin.Prim(&w.toSorted, "ArrayPrototypeToSorted"),
		builtin.Prim(&w.pow, "MathPow"), builtin.Prim(&w.trunc, "MathTrunc"), builtin.Prim(&w.assign, "ObjectAssign"),
		builtin.Prim(&w.isPrototypeOf, "ObjectPrototypeIsPrototypeOf"), builtin.Prim(&w.safeSet, "SafeSet"),
		builtin.Prim(&w.setHas, "SetPrototypeHas"), builtin.Prim(&w.str, "String"),
		builtin.Prim(&w.symIterator, "SymbolIterator"), builtin.Prim(&w.typeError, "TypeError"),
		builtin.Imp("internal/util", &w.kEmptyObject, "kEmptyObject"),
	); err != nil {
		return err
	}
	for i, name := range typeNames {
		s, err := r.NewSymbol(name)
		if err != nil {
			return err
		}
		w.types[i] = s.Keep()
	}
	if err := w.l.Functions(
		goutil.Declare(&w.typeFn, "type", 1, w.typeOf),
		goutil.Declare(&w.convertToIntFn, "convertToInt", 3, w.convertToInt),
		goutil.Declare(&w.evenRoundFn, "evenRound", 1, w.evenRound),
		goutil.Declare(&w.makeExceptionFn, "makeException", 1, w.makeExceptionCall),
		goutil.Declare(&w.createEnumFn, "createEnumConverter", 2, w.createEnumConverter),
		goutil.Declare(&w.createIfaceFn, "createInterfaceConverter", 2, w.createInterfaceConverter),
		goutil.Declare(&w.createSeqFn, "createSequenceConverter", 1, w.createSequenceConverter),
		goutil.Declare(&w.createDictFn, "createDictionaryConverter", 1, w.createDictionaryConverter),
		goutil.Declare(&w.domStringFn, "DOMString", 1, w.domString),
	); err != nil {
		return err
	}
	for _, a := range []struct {
		dst    *js.Value
		length int
		fn     js.Func
	}{{&w.anyFn, 1, w.anyConv}, {&w.objectFn, 1, w.object}, {&w.compareFn, 2, w.compareMembers}} {
		f, err := r.NewScopedMethod("", a.length, a.fn)
		if err != nil {
			return err
		}
		*a.dst = f.Keep()
	}
	seqObject, err := w.sequence(w.objectFn)
	if err != nil {
		return err
	}
	if w.null, err = r.ToValue(nil); err != nil {
		return err
	}
	converters, err := r.NewObjectWithPrototype(w.null)
	if err != nil {
		return err
	}
	for _, kv := range []struct {
		key string
		fn  js.Value
	}{{"any", w.anyFn}, {"object", w.objectFn}, {"DOMString", w.domStringFn}, {"sequence<object>", seqObject}} {
		if err := w.l.Define(converters, kv.key, kv.fn); err != nil {
			return err
		}
	}
	exports, err := w.l.Scope("type", w.typeFn, "converters", converters, "convertToInt", w.convertToIntFn,
		"createEnumConverter", w.createEnumFn, "createInterfaceConverter", w.createIfaceFn,
		"createSequenceConverter", w.createSeqFn, "createDictionaryConverter", w.createDictFn,
		"evenRound", w.evenRoundFn, "makeException", w.makeExceptionFn)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// isObject is type(v) === OBJECT.
func isObject(v js.Value) bool {
	t := v.TypeOf()
	return t == "function" || t == "object" && !v.IsNull()
}

// num is the Number v holds.
func num(v js.Value) float64 {
	f, _ := v.ToNumber()
	return f
}

// optsArg is argument i, an `opts = kEmptyObject` parameter.
func (w *idlLib) optsArg(c js.FunctionCall, i int) js.Value {
	if o := c.Argument(i); !o.IsUndefined() {
		return o
	}
	return w.kEmptyObject
}

// typeOf is type(V): the symbol of V's ECMAScript type.
func (w *idlLib) typeOf(c js.FunctionCall) (js.Value, error) {
	v := c.Argument(0)
	switch v.TypeOf() {
	case "undefined":
		return w.types[tUndefined], nil
	case "boolean":
		return w.types[tBoolean], nil
	case "number":
		return w.types[tNumber], nil
	case "string":
		return w.types[tString], nil
	case "symbol":
		return w.types[tSymbol], nil
	case "bigint":
		return w.types[tBigInt], nil
	}
	if v.IsNull() {
		return w.types[tNull], nil
	}
	return w.types[tObject], nil
}

// anyConv is converters.any(V): V.
func (w *idlLib) anyConv(c js.FunctionCall) (js.Value, error) { return c.Argument(0), nil }

// object is converters.object(V): V when it is an object.
func (w *idlLib) object(c js.FunctionCall) (js.Value, error) {
	v := c.Argument(0)
	if isObject(v) {
		return v, nil
	}
	return w.l.In(w.f, "", 54, 11, c.This, w.objectFn, func(x *goutil.Run) js.Value {
		w.throwException(x, 54, 11, x.Str("is not an object"), w.kEmptyObject)
		return js.Value{}
	})
}

// domString is converters.DOMString(V): String(V), but no Symbol.
func (w *idlLib) domString(c js.FunctionCall) (js.Value, error) {
	v := c.Argument(0)
	if v.IsString() {
		return v, nil
	}
	return w.l.In(w.f, "DOMString", 206, 7, c.This, w.domStringFn, func(x *goutil.Run) js.Value {
		if v.IsSymbol() {
			x.Do(207, 11, func() (js.Value, error) {
				return js.Value{}, nerrors.ThrowNew(w.r, "", "ERR_INVALID_ARG_VALUE", "value", v)
			})
			return js.Value{}
		}
		return x.Prim(210, 10, w.str, v)
	})
}

// evenRound is evenRound(x): x rounded to the nearest integer, an even one when halfway, +0
// rather than -0.
func (w *idlLib) evenRound(c js.FunctionCall) (js.Value, error) {
	v := c.Argument(0)
	if v.IsNumber() {
		return w.r.Number(roundEven(num(v))), nil
	}
	return w.l.In(w.f, "evenRound", 73, 13, c.This, w.evenRoundFn, func(x *goutil.Run) js.Value {
		i := x.Prim(73, 13, w.trunc, v)
		m := x.Do(74, 30, func() (js.Value, error) { return goutil.Mod(w.r, v, w.r.Number(1)) })
		if x.Err != nil {
			return js.Value{}
		}
		return x.Number(evenRoundOf(num(i), math.Abs(num(m))))
	})
}

func roundEven(x float64) float64 { return evenRoundOf(math.Trunc(x), math.Abs(math.Mod(x, 1))) }

// evenRoundOf is evenRound of the number whose integer part is i and whose fraction's magnitude is
// reminder.
func evenRoundOf(i, reminder float64) float64 {
	if i == 0 {
		i = 0
	}
	sign := mathSign(i)
	if reminder == 0.5 {
		if math.Mod(i, 2) == 0 {
			return i
		}
		return i + sign
	}
	r := i
	if !(reminder < 0.5) {
		r = i + sign
	}
	if r == 0 {
		return 0
	}
	return r
}

// mathSign is Math.sign(x).
func mathSign(x float64) float64 {
	switch {
	case x > 0:
		return 1
	case x < 0:
		return -1
	}
	return x
}

// jsMax and jsMin are Math.max(a, b) and Math.min(a, b): NaN when either is.
func jsMax(a, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.NaN()
	}
	return math.Max(a, b)
}

func jsMin(a, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.NaN()
	}
	return math.Min(a, b)
}

// modulo is modulo(x, y): x % y, +0 for a zero.
func modulo(x, y float64) float64 {
	r := math.Mod(x, y)
	if r == 0 {
		return 0
	}
	return r
}

// pow2 is pow2(e) called at line:col: 2 to the e, through `1 << e` below 31.
func (w *idlLib) pow2(x *goutil.Run, line, col int, e js.Value) float64 {
	if x.Err != nil {
		return 0
	}
	if !e.IsNumber() {
		return num(x.Do(line, col, func() (js.Value, error) { return w.pow2Generic(e) }))
	}
	switch f := num(e); {
	case f < 31:
		return shl1(f)
	case f == 31:
		return 0x8000_0000
	case f == 32:
		return 0x1_0000_0000
	case f == math.Trunc(f):
		return math.Ldexp(1, int(math.Min(f, 2000)))
	default:
		v, err := w.r.Call(w.pow, js.Value{}, w.r.Number(2), e)
		x.Fail(err)
		return num(v)
	}
}

// shl1 is 1 << e for a Number e.
func shl1(e float64) float64 { return float64(int32(1) << (uint32(value.ToInt32(e)) & 31)) }

// pow2Generic is pow2(e) in its frame, for an e that is no Number: its comparison and shift convert
// it, each time.
func (w *idlLib) pow2Generic(e js.Value) (js.Value, error) {
	return w.l.In(w.f, "pow2", 89, 16, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if !x.Lt(89, 16, e, x.Number(31)) {
			return x.Prim(98, 10, w.pow, x.Number(2), e)
		}
		return x.Do(90, 14, func() (js.Value, error) {
			n, err := w.r.ToNumeric(e)
			if err != nil {
				return js.Value{}, err
			}
			if n.IsBigInt() {
				return js.Value{}, w.r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
			}
			return w.r.Number(shl1(num(n))), nil
		})
	})
}

// convertToInt is convertToInt(name, value, bitLength, options): WebIDL's ConvertToInt.
func (w *idlLib) convertToInt(c js.FunctionCall) (js.Value, error) {
	name, v, bits, options := c.Argument(0), c.Argument(1), c.Argument(2), w.optsArg(c, 3)
	return w.l.In(w.f, "convertToInt", 114, 11, c.This, w.convertToIntFn, func(x *goutil.Run) js.Value {
		signed := x.Get(114, 11, options, "signed").ToBoolean()
		enforceRange := x.Get(114, 27, options, "enforceRange").ToBoolean()
		clamp := x.Get(114, 49, options, "clamp").ToBoolean()
		var lower, upper float64
		switch {
		case goutil.IsNumber(bits, 64):
			upper = 1<<53 - 1
			if signed {
				lower = -upper
			}
		case !signed:
			upper = w.pow2(x, 130, 18, bits) - 1
		default:
			lower = -w.pow2(x, 135, 19, x.Sub(135, 34, bits, x.Number(1)))
			upper = w.pow2(x, 136, 18, x.Sub(136, 33, bits, x.Number(1))) - 1
		}
		n := num(x.Do(140, 11, func() (js.Value, error) {
			f, err := v.ToNumber()
			return w.r.Number(f), err
		}))
		if x.Err != nil {
			return js.Value{}
		}
		if n == 0 {
			n = 0
		}
		if enforceRange {
			if math.IsNaN(n) || math.IsInf(n, 0) {
				w.invalidValue(x, 151, 13, name, n)
				return js.Value{}
			}
			n = math.Trunc(n)
			if n < lower || n > upper {
				w.invalidValue(x, 158, 13, name, n)
				return js.Value{}
			}
			return x.Number(n)
		}
		if clamp && !math.IsNaN(n) {
			return x.Number(roundEven(jsMin(jsMax(n, lower), upper)))
		}
		if math.IsNaN(n) || n == 0 || math.IsInf(n, 0) {
			return x.Number(0)
		}
		n = modulo(math.Trunc(n), w.pow2(x, 188, 17, bits))
		if signed && n >= w.pow2(x, 192, 22, x.Sub(192, 37, bits, x.Number(1))) {
			return x.Number(n - w.pow2(x, 193, 16, bits))
		}
		return x.Number(n)
	})
}

// invalidValue is `throw new ERR_INVALID_ARG_VALUE(name, n)` at line:col.
func (w *idlLib) invalidValue(x *goutil.Run, line, col int, name js.Value, n float64) {
	x.Do(line, col, func() (js.Value, error) {
		return js.Value{}, nerrors.ThrowNew(w.r, "", "ERR_INVALID_ARG_VALUE", name, n)
	})
}

// makeExceptionCall is makeException(message, opts).
func (w *idlLib) makeExceptionCall(c js.FunctionCall) (js.Value, error) {
	return w.makeException(c.This, c.Argument(0), c.Argument(1))
}

// throwException is `throw makeException(message, opts)` at line:col.
func (w *idlLib) throwException(x *goutil.Run, line, col int, message, opts js.Value) {
	e := x.Do(line, col, func() (js.Value, error) { return w.makeException(js.Value{}, message, opts) })
	if x.Err == nil {
		x.Fail(w.r.Throw(e))
	}
}

// makeException is makeException(message, opts) called on this: a TypeError whose message opts'
// prefix and context lead, coded opts.code or ERR_INVALID_ARG_TYPE.
func (w *idlLib) makeException(this, message, opts js.Value) (js.Value, error) {
	if opts.IsUndefined() {
		opts = w.kEmptyObject
	}
	return w.l.In(w.f, "makeException", 223, 23, this, w.makeExceptionFn, func(x *goutil.Run) js.Value {
		prefix := x.Str("")
		if x.Get(223, 23, opts, "prefix").ToBoolean() {
			prefix = x.Add(223, 44, x.Get(223, 37, opts, "prefix"), x.Str(": "))
		}
		empty := false
		if ctx := x.Get(224, 24, opts, "context"); x.Err == nil && !ctx.IsNullish() {
			empty = goutil.IsNumber(x.Get(224, 33, ctx, "length"), 0)
		}
		context := x.Str("")
		if !empty {
			ctx := x.Get(225, 16, opts, "context")
			if x.Err == nil && ctx.IsNullish() {
				ctx = x.Str("Value")
			}
			context = x.Add(225, 36, ctx, x.Str(" "))
		}
		msg := x.ToStr(227, 27, message)
		code := x.Get(228, 18, opts, "code")
		if x.Err != nil {
			return js.Value{}
		}
		if !code.ToBoolean() {
			code = x.Str("ERR_INVALID_ARG_TYPE")
		}
		text := x.Build(func(b *js.StringBuilder) error {
			b.WriteValue(prefix)
			b.WriteValue(context)
			return b.WriteValue(msg)
		})
		props := x.Object("code", code)
		return x.Do(226, 10, func() (js.Value, error) { return w.codedTypeError(text, props) })
	})
}

// codedTypeError is codedTypeError(message, errorProperties): a TypeError given errorProperties.
func (w *idlLib) codedTypeError(message, props js.Value) (js.Value, error) {
	return w.l.In(w.f, "codedTypeError", 217, 15, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		err := x.Construct(217, 15, w.typeError, message)
		x.Prim(218, 3, w.assign, err, props)
		return err
	})
}

// closure makes a converter of t running fn over a scope of the pairs kv, which holds the converter
// itself as self for its frames.
func (w *idlLib) closure(t **js.FunctionTemplate, fn js.Func, ctor bool, kv ...any) (js.Value, error) {
	scope, err := w.l.Scope(kv...)
	if err != nil {
		return js.Value{}, err
	}
	f, err := w.l.Closure(t, "", 1, fn, scope, ctor)
	if err != nil {
		return js.Value{}, err
	}
	return f, w.l.Set(scope, "self", f)
}

// nullObject is an object literal { __proto__: null, ...src } at line:col.
func (w *idlLib) nullObject(x *goutil.Run, line, col int, src js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	o, err := w.r.NewObjectWithPrototype(w.null)
	if err != nil {
		x.Fail(err)
		return js.Value{}
	}
	if !src.IsUndefined() {
		x.Do(line, col, func() (js.Value, error) { return js.Value{}, o.CopyDataProperties(src) })
	}
	return o
}

// define is the property key: v of the object literal o.
func (w *idlLib) define(x *goutil.Run, o js.Value, key string, v js.Value) {
	if x.Err == nil {
		x.Fail(w.l.Define(o, key, v))
	}
}

// createEnumConverter is createEnumConverter(name, values): a converter to one of values' strings.
func (w *idlLib) createEnumConverter(c js.FunctionCall) (js.Value, error) {
	name, values := c.Argument(0), c.Argument(1)
	return w.l.In(w.f, "createEnumConverter", 233, 13, c.This, w.createEnumFn, func(x *goutil.Run) js.Value {
		set := x.Construct(233, 13, w.safeSet, values)
		return x.Do(235, 10, func() (js.Value, error) { return w.closure(&w.enumT, w.enumConvert, true, "E", set, "name", name) })
	})
}

// enumConvert is an enum converter's (V, opts = kEmptyObject): String(V), when one of its values.
func (w *idlLib) enumConvert(c js.FunctionCall) (js.Value, error) {
	set, name, self := w.l.Var(c.Data, "E"), w.l.Var(c.Data, "name"), w.l.Var(c.Data, "self")
	v, opts := c.Argument(0), w.optsArg(c, 1)
	return w.l.In(w.f, "", 236, 15, c.This, self, func(x *goutil.Run) js.Value {
		s := v
		if !s.IsString() {
			s = x.Prim(236, 15, w.str, v)
		}
		if x.Err != nil || x.Prim(238, 12, w.setHas, set, s).ToBoolean() {
			return s
		}
		n := x.ToStr(240, 59, name)
		o := w.nullObject(x, 241, 31, opts)
		w.define(x, o, "code", x.Str("ERR_INVALID_ARG_VALUE"))
		if x.Err != nil {
			return js.Value{}
		}
		msg := x.Build(func(b *js.StringBuilder) error {
			b.WriteString("value '")
			b.WriteValue(s)
			b.WriteString("' is not a valid enum value of type ")
			b.WriteValue(n)
			return b.WriteString(".")
		})
		w.throwException(x, 239, 13, msg, o)
		return js.Value{}
	})
}

// createDictionaryConverter is createDictionaryConverter(members): a converter to a dictionary of
// members, which it converts in the order of their keys.
func (w *idlLib) createDictionaryConverter(c js.FunctionCall) (js.Value, error) {
	members := c.Argument(0)
	return w.l.In(w.f, "createDictionaryConverter", 282, 25, c.This, w.createDictFn, func(x *goutil.Run) js.Value {
		sorted := x.Prim(282, 25, w.toSorted, members, w.compareFn)
		return x.Do(289, 10, func() (js.Value, error) {
			return w.closure(&w.dictT, w.dictConvert, true, "sortedMembers", sorted)
		})
	})
}

// compareMembers is createDictionaryConverter's (a, b) => ...: the order of a.key and b.key.
func (w *idlLib) compareMembers(c js.FunctionCall) (js.Value, error) {
	a, b := c.Argument(0), c.Argument(1)
	return w.l.In(w.f, "", 283, 11, c.This, w.compareFn, func(x *goutil.Run) js.Value {
		same := x.Get(283, 11, a, "key").StrictEquals(x.Get(283, 21, b, "key"))
		if x.Err != nil {
			return js.Value{}
		}
		if same {
			return x.Number(0)
		}
		if x.Lt(286, 18, x.Get(286, 14, a, "key"), x.Get(286, 22, b, "key")) {
			return x.Number(-1)
		}
		return x.Number(1)
	})
}

// dictConvert is a dictionary converter's (V, opts = kEmptyObject): a null-prototype object of the
// members V has, converted, and the defaults of those it has not.
func (w *idlLib) dictConvert(c js.FunctionCall) (js.Value, error) {
	sorted, self := w.l.Var(c.Data, "sortedMembers"), w.l.Var(c.Data, "self")
	v, opts := c.Argument(0), w.optsArg(c, 1)
	return w.l.In(w.f, "", 293, 9, c.This, self, func(x *goutil.Run) js.Value {
		if !v.IsNullish() && !isObject(v) {
			w.throwException(x, 294, 13, x.Str("cannot be converted to a dictionary"), opts)
			return js.Value{}
		}
		dict := w.nullObject(x, 300, 21, js.Value{})
		n, err := sorted.Length()
		if err != nil {
			x.Fail(err)
		}
		for i := range n {
			if x.Err != nil {
				return js.Value{}
			}
			member, err := sorted.GetIndex(int64(i))
			if err != nil {
				x.Fail(err)
				return js.Value{}
			}
			key := x.Get(303, 26, member, "key")
			var memberValue js.Value
			if !v.IsNullish() {
				memberValue = x.GetK(308, 26, v, key)
			}
			if x.Err != nil {
				return js.Value{}
			}
			switch {
			case !memberValue.IsUndefined():
				var context js.Value
				if x.Get(312, 36, opts, "context").ToBoolean() {
					k := x.ToStr(312, 49, key)
					ctx := x.ToStr(312, 64, x.Get(312, 64, opts, "context"))
					if x.Err == nil {
						context = x.Build(func(b *js.StringBuilder) error {
							b.WriteValue(k)
							b.WriteString(" in ")
							return b.WriteValue(ctx)
						})
					}
				} else {
					context = x.ToStr(312, 79, key)
				}
				converter := x.Get(313, 34, member, "converter")
				arg := w.nullObject(x, 316, 11, js.Value{})
				w.define(x, arg, "prefix", x.Get(318, 26, opts, "prefix"))
				w.define(x, arg, "context", context)
				converted := x.Call(314, 32, converter, js.Value{}, "converter", memberValue, arg)
				x.SetK(322, 22, dict, key, converted)
			case x.Get(323, 32, member, "defaultValue").IsFunction():
				x.SetK(325, 22, dict, key, x.Invoke(324, 39, member, "defaultValue", "member.defaultValue"))
			case x.Get(326, 25, member, "required").ToBoolean():
				k := x.ToStr(328, 58, key)
				if x.Err == nil {
					msg := x.Build(func(b *js.StringBuilder) error {
						b.WriteString("cannot be converted because of the missing '")
						b.WriteValue(k)
						return b.WriteString("'")
					})
					w.throwException(x, 327, 15, msg, opts)
				}
				return js.Value{}
			}
		}
		return dict
	})
}

// createSequenceConverter is createSequenceConverter(converter): a converter to an array of what
// converter makes of an iterable's values.
func (w *idlLib) createSequenceConverter(c js.FunctionCall) (js.Value, error) {
	return w.sequence(c.Argument(0))
}

func (w *idlLib) sequence(converter js.Value) (js.Value, error) {
	return w.closure(&w.seqT, w.seqConvert, true, "converter", converter)
}

// seqConvert is a sequence converter's (V, opts = kEmptyObject): an array of what its converter
// makes of each value V's iterator yields.
func (w *idlLib) seqConvert(c js.FunctionCall) (js.Value, error) {
	converter, self := w.l.Var(c.Data, "converter"), w.l.Var(c.Data, "self")
	v, opts := c.Argument(0), w.optsArg(c, 1)
	return w.l.In(w.f, "", 341, 9, c.This, self, func(x *goutil.Run) js.Value {
		if !isObject(v) {
			w.throwException(x, 342, 13, x.Str(seqMessage), opts)
			return js.Value{}
		}
		var iter js.Value
		if method := x.GetK(346, 21, v, w.symIterator); x.Err == nil && !method.IsNullish() {
			iter = x.Call(346, 39, method, v, "V?.[SymbolIterator]")
		}
		if x.Err != nil {
			return js.Value{}
		}
		if iter.IsUndefined() {
			w.throwException(x, 348, 13, x.Str(seqMessage), opts)
			return js.Value{}
		}
		array := x.Array()
		for count := 0; ; count++ {
			var res js.Value
			if !iter.IsNullish() {
				if next := x.Get(354, 25, iter, "next"); x.Err == nil && !next.IsNullish() {
					res = x.Call(354, 31, next, iter, "iter?.next")
				}
			}
			if x.Err != nil {
				return js.Value{}
			}
			if res.IsUndefined() {
				w.throwException(x, 356, 15, x.Str(seqMessage), opts)
				return js.Value{}
			}
			done := x.Get(360, 15, res, "done")
			if x.Err != nil {
				return js.Value{}
			}
			if done.StrictEquals(w.r.Bool(true)) {
				return array
			}
			item := x.Get(361, 33, res, "value")
			arg := w.nullObject(x, 363, 12, opts)
			ctx := x.ToStr(364, 26, x.Get(364, 26, opts, "context"))
			if x.Err != nil {
				return js.Value{}
			}
			w.define(x, arg, "context", x.Build(func(b *js.StringBuilder) error {
				b.WriteValue(ctx)
				b.WriteString("[")
				b.WriteInt(int64(count))
				return b.WriteString("]")
			}))
			converted := x.Call(361, 19, converter, js.Value{}, "converter", item, arg)
			x.Prim(366, 7, w.push, array, converted)
			if x.Err != nil {
				return js.Value{}
			}
		}
	})
}

// createInterfaceConverter is createInterfaceConverter(name, I): a converter to an object I is the
// prototype of.
func (w *idlLib) createInterfaceConverter(c js.FunctionCall) (js.Value, error) {
	return w.closure(&w.ifaceT, w.ifaceConvert, false, "name", c.Argument(0), "I", c.Argument(1))
}

// ifaceConvert is an interface converter's (V, opts = kEmptyObject) => ...: V when it implements I.
func (w *idlLib) ifaceConvert(c js.FunctionCall) (js.Value, error) {
	name, iface, self := w.l.Var(c.Data, "name"), w.l.Var(c.Data, "I"), w.l.Var(c.Data, "self")
	v, opts := c.Argument(0), w.optsArg(c, 1)
	return w.l.In(w.f, "", 377, 9, c.This, self, func(x *goutil.Run) js.Value {
		if x.Prim(377, 9, w.isPrototypeOf, iface, v).ToBoolean() {
			return v
		}
		arg := x.Str("value")
		if x.Get(380, 19, opts, "context").IsString() {
			arg = x.Get(380, 47, opts, "context")
		}
		x.Do(379, 11, func() (js.Value, error) {
			return js.Value{}, nerrors.ThrowNew(w.r, "", "ERR_INVALID_ARG_TYPE", arg, name, v)
		})
		return js.Value{}
	})
}
