package util

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

var inf = math.Inf(1)

const (
	kObjectType = iota
	kArrayType
	kArrayExtrasType
)

// maxInspectDepth bounds formatValue's nesting, where V8's stack would overflow under node's JS: a
// deeper value is cut short as node cuts one, "Inspection interrupted prematurely".
const maxInspectDepth = 1000

// num is v's value when v is a Number.
func num(v js.Value) (float64, bool) {
	if !v.IsNumber() {
		return 0, false
	}
	f, _ := v.ToNumber()
	return f, true
}

// greater is `a > b` for an option b, at fn's line:col where b converts.
func (m *inspectMod) greater(a float64, b js.Value, fn string, line, col int) (bool, error) {
	if f, ok := num(b); ok {
		return a > f, nil
	}
	m.at(fn, line, col)
	return m.r.GreaterThan(m.r.Number(a), b)
}

// less is `a < b` for an option b.
func (m *inspectMod) less(a float64, b js.Value, fn string, line, col int) (bool, error) {
	if f, ok := num(b); ok {
		return a < f, nil
	}
	m.at(fn, line, col)
	return m.r.LessThan(m.r.Number(a), b)
}

// below is `b < a` for an option b.
func (m *inspectMod) below(b js.Value, a float64, fn string, line, col int) (bool, error) {
	if f, ok := num(b); ok {
		return f < a, nil
	}
	m.at(fn, line, col)
	return m.r.LessThan(b, m.r.Number(a))
}

// depthExceeded is `recurseTimes > ctx.depth && ctx.depth !== null`.
func (m *inspectMod) depthExceeded(ctx *inspectCtx, recurseTimes float64, fn string, line, col int) (bool, error) {
	d := ctx.opt[optDepth]
	if d.IsNull() {
		return false, nil
	}
	return m.greater(recurseTimes, d, fn, line, col)
}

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

// remainingText is node's remainingText(remaining).
func (m *inspectMod) remainingText(remaining float64) string {
	s := "... " + m.fmtNum(remaining) + " more item"
	if remaining > 1 {
		s += "s"
	}
	return s
}

// fmtNum is ToString of a number.
func (m *inspectMod) fmtNum(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		if f == 0 {
			return "0"
		}
		return strconv.FormatInt(int64(f), 10)
	}
	return m.r.Number(f).String()
}

// ulen is s's length in UTF-16 code units.
func ulen(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return wtf8.CountUnits(s)
		}
	}
	return len(s)
}

func spaces(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat(" ", n)
}

// overflow is the RangeError V8 throws when its stack is full.
func (m *inspectMod) overflow() error {
	e, err := m.r.NewError("RangeError", "Maximum call stack size exceeded")
	if err != nil {
		return err
	}
	return m.r.Throw(e)
}

// formatValue is node's formatValue(ctx, value, recurseTimes, typedArray).
func (m *inspectMod) formatValue(ctx *inspectCtx, value js.Value, recurseTimes float64, typedArray bool) (string, error) {
	if m.depth >= maxInspectDepth {
		return "", m.overflow()
	}
	m.depth++
	defer func() { m.depth-- }()
	var out string
	err := m.in("formatValue", 815, 12, func() (err error) {
		out, err = m.formatValueIn(ctx, value, recurseTimes, typedArray)
		return err
	})
	return out, err
}

func (m *inspectMod) formatValueIn(ctx *inspectCtx, value js.Value, recurseTimes float64, typedArray bool) (string, error) {
	const fn = "formatValue"
	r := m.r
	if value.IsNull() {
		m.at(fn, 818, 16)
		return m.stylize(ctx, ctx.stylize, "ctx.stylize", "null", "null")
	}
	if !value.IsObject() {
		return m.formatPrimitive(ctx, ctx.stylize, "fn", value)
	}
	context := value
	target, handler, isProxy, err := r.ProxyParts(value)
	if err != nil {
		return "", err
	}
	if isProxy {
		revoked := target.IsNull()
		showProxy := ctx.opt[optShowProxy].ToBoolean()
		if !revoked && !showProxy {
			m.at(fn, 827, 32)
			first, err := target.GetIndex(0)
			if err != nil {
				return "", err
			}
			revoked = first.IsNull()
		}
		if revoked {
			m.at(fn, 828, 18)
			return m.stylize(ctx, ctx.stylize, "ctx.stylize", "<Revoked Proxy>", "special")
		}
		if showProxy {
			m.at(fn, 831, 14)
			return m.formatProxy(ctx, target, handler, recurseTimes)
		}
		value = target
	}
	if ctx.opt[optCustomInspect].ToBoolean() {
		m.at(fn, 839, 30)
		maybeCustom, err := value.GetKey(m.custom)
		if err != nil {
			return "", err
		}
		if maybeCustom.IsFunction() && !maybeCustom.SameAs(m.inspectFn) {
			m.at(fn, 844, 9)
			desc, err := m.ownDescriptorValue(value, "constructor", "getOwnPropertyDescriptor")
			if err != nil {
				return "", err
			}
			var proto js.Value
			if !desc.IsNullish() {
				m.at(fn, 844, 68)
				if proto, err = desc.Get("prototype"); err != nil {
					return "", err
				}
			}
			if !proto.SameAs(value) {
				out, done, err := m.callCustom(ctx, maybeCustom, context, isProxy, recurseTimes)
				if err != nil || done {
					return out, err
				}
			}
		}
	}
	for _, s := range ctx.seen {
		if !s.SameAs(value) {
			continue
		}
		index := 0
		for i, c := range ctx.circular {
			if c.SameAs(value) {
				index = i + 1
				break
			}
		}
		if index == 0 {
			ctx.circular = append(ctx.circular, value)
			index = len(ctx.circular)
		}
		m.at(fn, 882, 16)
		return m.stylize(ctx, ctx.stylize, "ctx.stylize", "[Circular *"+strconv.Itoa(index)+"]", "special")
	}
	m.at(fn, 885, 10)
	return m.formatRaw(ctx, value, recurseTimes, typedArray)
}

// callCustom calls a custom inspector, maybeCustom, on context with the depth left, the options and
// inspect: a string it returns is the output, indented, anything else but context is formatted.
// done is false when it returned context, which formatValue goes on to format.
func (m *inspectMod) callCustom(ctx *inspectCtx, maybeCustom, context js.Value, isProxy bool, recurseTimes float64) (string, bool, error) {
	const fn = "formatValue"
	r := m.r
	depth := ctx.opt[optDepth]
	if !depth.IsNull() {
		var err error
		if f, ok := num(depth); ok {
			depth = r.Number(f - recurseTimes)
		} else {
			m.at(fn, 847, 59)
			if depth, err = goutil.Sub(r, depth, r.Number(recurseTimes)); err != nil {
				return "", false, err
			}
		}
	}
	crossContext := isProxy
	if !crossContext {
		m.at(fn, 849, 33)
		is, err := m.hasInstance(m.objectCtor, m.wellKnown[4].proto, context)
		if err != nil {
			return "", false, err
		}
		crossContext = !is
	}
	m.at(fn, 854, 9)
	opts, err := m.getUserOptions(ctx, crossContext)
	if err != nil {
		return "", false, err
	}
	m.at(fn, 850, 19)
	ret, err := r.Call(maybeCustom, context, depth, opts, m.inspectFn)
	if err != nil || ret.SameAs(context) {
		return "", false, err
	}
	if !ret.IsString() {
		m.at(fn, 861, 18)
		s, err := m.formatValue(ctx, ret, recurseTimes, false)
		return s, true, err
	}
	s := ret.String()
	if ctx.indentationLvl == 0 || !strings.Contains(s, "\n") {
		return s, true, nil
	}
	return strings.ReplaceAll(s, "\n", "\n"+spaces(ctx.indentationLvl)), true, nil
}

// hasInstance is FunctionPrototypeSymbolHasInstance(ctor, v), OrdinaryHasInstance: whether proto,
// ctor's prototype, is on v's prototype chain. A proxy on the chain answers through its trap, in the
// real function's frame.
func (m *inspectMod) hasInstance(ctor, proto, v js.Value) (bool, error) {
	if !v.IsObject() {
		return false, nil
	}
	for x := v; ; {
		if m.r.IsProxy(x) {
			res, err := m.u.callPrimordial("FunctionPrototypeSymbolHasInstance", ctor, v)
			if err != nil {
				return false, err
			}
			return res.ToBoolean(), nil
		}
		p, err := x.Prototype()
		if err != nil {
			return false, err
		}
		if p.IsNull() || p.IsUndefined() {
			return false, nil
		}
		if p.SameAs(proto) {
			return true, nil
		}
		x = p
	}
}

// ownDescriptorValue is ObjectGetOwnPropertyDescriptor(o, key)?.value: undefined for no property,
// or for an accessor.
func (m *inspectMod) ownDescriptorValue(o js.Value, key, builtinName string) (js.Value, error) {
	d, ok, err := m.ownDescriptor(o, m.str(key), builtinName)
	if err != nil || !ok || d.Accessor {
		return js.Value{}, err
	}
	return d.Value, nil
}

// ownDescriptor is ObjectGetOwnPropertyDescriptor(o, key); a proxy's trap runs under the real
// builtin.
func (m *inspectMod) ownDescriptor(o, key js.Value, _ string) (d js.PropertyDescriptor, ok bool, err error) {
	if !m.r.IsProxy(o) {
		return o.OwnPropertyDescriptor(key)
	}
	desc, err := m.u.callPrimordial("ObjectGetOwnPropertyDescriptor", o, key)
	if err != nil || desc.IsUndefined() {
		return d, false, err
	}
	field := func(name string) js.Value {
		if err != nil {
			return js.Value{}
		}
		var v js.Value
		v, err = desc.Get(name)
		return v
	}
	if has, herr := desc.Has("get"); herr != nil {
		return d, false, herr
	} else if has {
		d.Accessor = true
		d.Get, d.Set = field("get"), field("set")
	} else {
		d.Value, d.Writable = field("value"), field("writable").ToBoolean()
	}
	d.Enumerable, d.Configurable = field("enumerable").ToBoolean(), field("configurable").ToBoolean()
	return d, true, err
}

// prototypeOf is ObjectGetPrototypeOf(o); a proxy's trap runs under the real builtin.
func (m *inspectMod) prototypeOf(o js.Value) (js.Value, error) {
	if !m.r.IsProxy(o) {
		return o.Prototype()
	}
	return m.u.callPrimordial("ObjectGetPrototypeOf", o)
}

// hasOwn is ObjectPrototypeHasOwnProperty(o, key).
func (m *inspectMod) hasOwn(o, key js.Value) (bool, error) {
	if !m.r.IsProxy(o) {
		if has, ok := m.r.HasOwnProperty(o.Raw(), key.Raw()); ok {
			return has, nil
		}
	}
	res, err := m.u.callPrimordial("ObjectPrototypeHasOwnProperty", o, key)
	if err != nil {
		return false, err
	}
	return res.ToBoolean(), nil
}

// isEnumerable is ObjectPrototypePropertyIsEnumerable(o, key).
func (m *inspectMod) isEnumerable(o, key js.Value) (bool, error) {
	if m.r.IsProxy(o) {
		res, err := m.u.callPrimordial("ObjectPrototypePropertyIsEnumerable", o, key)
		if err != nil {
			return false, err
		}
		return res.ToBoolean(), nil
	}
	d, ok, err := o.OwnPropertyDescriptor(key)
	return ok && d.Enumerable, err
}

// formatProxy is node's formatProxy: Proxy [ target, handler ].
func (m *inspectMod) formatProxy(ctx *inspectCtx, target, handler js.Value, recurseTimes float64) (string, error) {
	const fn = "formatProxy"
	var out string
	err := m.in(fn, 793, 20, func() error {
		exceeded, err := m.depthExceeded(ctx, recurseTimes, fn, 793, 20)
		if err != nil {
			return err
		}
		if exceeded {
			m.at(fn, 794, 16)
			out, err = m.stylize(ctx, ctx.stylize, "ctx.stylize", "Proxy [Array]", "special")
			return err
		}
		recurseTimes++
		ctx.indentationLvl += 2
		m.at(fn, 799, 5)
		a, err := m.formatValue(ctx, target, recurseTimes, false)
		if err != nil {
			return err
		}
		m.at(fn, 800, 5)
		b, err := m.formatValue(ctx, handler, recurseTimes, false)
		if err != nil {
			return err
		}
		ctx.indentationLvl -= 2
		m.at(fn, 803, 10)
		out, err = m.reduceToSingleString(ctx, []string{a, b}, "", [2]string{"Proxy [", "]"}, kArrayExtrasType, recurseTimes, js.Value{})
		return err
	})
	return out, err
}

// getPrefix is node's getPrefix(constructor, tag, fallback, size); ctorNull is constructor === null.
func getPrefix(constructor string, ctorNull bool, tag, fallback, size string) string {
	if ctorNull {
		if tag != "" && fallback != tag {
			return "[" + fallback + size + ": null prototype] [" + tag + "] "
		}
		return "[" + fallback + size + ": null prototype] "
	}
	if tag != "" && constructor != tag {
		return constructor + size + " [" + tag + "] "
	}
	return constructor + size + " "
}

// getCtxStyle is node's getCtxStyle(value, constructor, tag).
func (m *inspectMod) getCtxStyle(value js.Value, constructor string, ctorNull bool, tag string) string {
	fallback := ""
	if ctorNull {
		fallback = m.r.ConstructorName(value)
		if fallback == tag {
			fallback = "Object"
		}
	}
	return getPrefix(constructor, ctorNull, tag, fallback, "")
}

// getKeys is node's getKeys(value, showHidden): the own keys inspect lists, strings then symbols,
// the non-enumerable ones too when showHidden.
func (m *inspectMod) getKeys(value js.Value, showHidden bool) ([]js.Value, error) {
	var keys []js.Value
	err := m.in("getKeys", 755, 19, func() (err error) {
		if m.r.IsProxy(value) {
			keys, err = m.getKeysOfProxy(value, showHidden)
			return err
		}
		if showHidden {
			keys, err = value.OwnPropertyNames(0, false)
			return err
		}
		keys, err = value.OwnPropertyNames(js.OnlyEnumerable, false)
		if err == nil || !m.r.IsModuleNamespace(value) {
			return err
		}
		if _, ok := thrown(err); !ok {
			return err
		}
		if keys, err = value.OwnPropertyNames(js.SkipSymbols, false); err != nil {
			return err
		}
		syms, err := value.OwnPropertyNames(js.OnlyEnumerable|js.SkipStrings, false)
		keys = append(keys, syms...)
		return err
	})
	return keys, err
}

// getKeysOfProxy is getKeys of a proxy, whose traps run in the order and the builtins' frames of
// node's calls.
func (m *inspectMod) getKeysOfProxy(value js.Value, showHidden bool) ([]js.Value, error) {
	const fn = "getKeys"
	symsV, err := m.u.callPrimordial("ObjectGetOwnPropertySymbols", value)
	if err != nil {
		return nil, err
	}
	syms, err := m.r.Iterate(symsV)
	if err != nil {
		return nil, err
	}
	var keysV js.Value
	if showHidden {
		m.at(fn, 757, 12)
		keysV, err = m.u.callPrimordial("ObjectGetOwnPropertyNames", value)
	} else {
		m.at(fn, 767, 14)
		keysV, err = m.u.callPrimordial("ObjectKeys", value)
	}
	if err != nil {
		return nil, err
	}
	keys, err := m.r.Iterate(keysV)
	if err != nil || len(syms) == 0 {
		return keys, err
	}
	if showHidden {
		return append(keys, syms...), nil
	}
	m.at(fn, 774, 31)
	for _, s := range syms {
		ok, err := m.isEnumerable(value, s)
		if err != nil {
			return nil, err
		}
		if ok {
			keys = append(keys, s)
		}
	}
	return keys, nil
}

// getConstructorName is node's getConstructorName(obj, ctx, recurseTimes, protoProps): the name
// of the constructor whose prototype obj's chain holds, isNull for a chain that ends without one.
// protoProps, when not nil, collects the properties of the prototypes up to it.
func (m *inspectMod) getConstructorName(obj js.Value, ctx *inspectCtx, recurseTimes float64, protoProps *[]string) (name string, isNull bool, err error) {
	const fn = "getConstructorName"
	err = m.in(fn, 627, 11, func() error {
		tmp := obj
		var firstProto js.Value
		firstSet := false
		for obj.IsObject() {
			for _, wk := range m.wellKnown {
				if !wk.proto.SameAs(obj) {
					continue
				}
				m.at(fn, 627, 11)
				is, err := m.hasInstance(wk.ctor, wk.proto, tmp)
				if err != nil {
					return err
				}
				if !is {
					break
				}
				if protoProps != nil && (!firstSet || !firstProto.SameAs(obj)) {
					from := firstProto
					if !firstSet || !from.ToBoolean() {
						from = tmp
					}
					m.at(fn, 629, 11)
					if err := m.addPrototypeProperties(ctx, tmp, from, recurseTimes, protoProps); err != nil {
						return err
					}
				}
				name = wk.name
				return nil
			}
			m.at(fn, 635, 24)
			ctor, err := m.ownDescriptorValue(obj, "constructor", "getOwnPropertyDescriptor")
			if err != nil {
				return err
			}
			if ctor.IsFunction() {
				m.at(fn, 638, 26)
				n, err := ctor.Get("name")
				if err != nil {
					return err
				}
				if !(n.IsString() && n.String() == "") {
					m.at(fn, 639, 9)
					is, err := m.isInstanceof(tmp, ctor)
					if err != nil {
						return err
					}
					if is {
						if protoProps != nil {
							add := !firstSet || !firstProto.SameAs(obj)
							if !add {
								m.at(fn, 642, 47)
								n2, err := ctor.Get("name")
								if err != nil {
									return err
								}
								add = !n2.IsString() || !builtInObjects[n2.String()]
							}
							if add {
								from := firstProto
								if !firstSet || !from.ToBoolean() {
									from = tmp
								}
								m.at(fn, 643, 9)
								if err := m.addPrototypeProperties(ctx, tmp, from, recurseTimes, protoProps); err != nil {
									return err
								}
							}
						}
						m.at(fn, 646, 38)
						n3, err := ctor.Get("name")
						if err != nil {
							return err
						}
						m.at(fn, 646, 14)
						name, err = m.callString(n3)
						return err
					}
				}
			}
			m.at(fn, 649, 11)
			if obj, err = m.prototypeOf(obj); err != nil {
				return err
			}
			if !firstSet {
				firstProto, firstSet = obj, true
			}
		}
		if firstProto.IsNull() {
			isNull = true
			return nil
		}
		res := m.r.ConstructorName(tmp)
		exceeded, err := m.depthExceeded(ctx, recurseTimes, fn, 661, 20)
		if err != nil {
			return err
		}
		if exceeded {
			name = res + " <Complex prototype>"
			return nil
		}
		m.at(fn, 665, 23)
		protoConstr, protoNull, err := m.getConstructorName(firstProto, ctx, recurseTimes+1, protoProps)
		if err != nil {
			return err
		}
		if !protoNull {
			name = res + " <" + protoConstr + ">"
			return nil
		}
		m.at(fn, 669, 23)
		inner := &inspectCtx{opt: ctx.opt, stylize: ctx.stylize}
		inner.opt[optCustomInspect] = m.r.Bool(false)
		inner.opt[optDepth] = m.r.Number(-1)
		s, err := m.inspectInner(inner, firstProto)
		if err != nil {
			return err
		}
		name = res + " <" + s + ">"
		return nil
	})
	return name, isNull, err
}

// inspectInner is a plain call of inspect with a ctx's options, in inspect's frame.
func (m *inspectMod) inspectInner(ctx *inspectCtx, v js.Value) (string, error) {
	var out string
	err := m.in("inspect", 387, 10, func() (err error) {
		out, err = m.inspectWith(ctx, v)
		return err
	})
	return out, err
}

// callString is String(v): a string as it is, a symbol's description, anything else through
// ToString in String's frame.
func (m *inspectMod) callString(v js.Value) (string, error) {
	if v.IsString() {
		return v.String(), nil
	}
	if !v.IsObject() {
		return v.String(), nil
	}
	res, err := m.u.callPrimordial("String", v)
	if err != nil {
		return "", err
	}
	return res.String(), nil
}

// isInstanceof is node's isInstanceof(object, proto): object instanceof proto, false when that
// throws.
func (m *inspectMod) isInstanceof(object, proto js.Value) (bool, error) {
	var out bool
	err := m.in("isInstanceof", 604, 19, func() error {
		is, err := m.r.InstanceOf(object, proto)
		if err != nil {
			return m.swallow(err)
		}
		out = is
		return nil
	})
	return out, err
}

// addPrototypeProperties is node's addPrototypeProperties(ctx, main, obj, recurseTimes, output):
// the properties of up to three prototypes of main, below the first builtin constructor's, that
// are no functions and that main does not have itself, formatted onto output.
func (m *inspectMod) addPrototypeProperties(ctx *inspectCtx, main, obj js.Value, recurseTimes float64, output *[]string) error {
	const fn = "addPrototypeProperties"
	return m.in(fn, 688, 13, func() error {
		var keys, keySet []js.Value
		for depth := 0; depth != 3; depth++ {
			if depth != 0 || main.SameAs(obj) {
				m.at(fn, 688, 13)
				var err error
				if obj, err = m.prototypeOf(obj); err != nil {
					return err
				}
				if obj.IsNull() {
					return nil
				}
				m.at(fn, 694, 26)
				ctor, err := m.ownDescriptorValue(obj, "constructor", "getOwnPropertyDescriptor")
				if err != nil {
					return err
				}
				if ctor.IsFunction() {
					m.at(fn, 697, 47)
					n, err := ctor.Get("name")
					if err != nil {
						return err
					}
					if n.IsString() && builtInObjects[n.String()] {
						return nil
					}
				}
			}
			if depth == 0 {
				keySet = keySet[:0]
			} else {
				keySet = append(keySet, keys...)
			}
			m.at(fn, 708, 12)
			var err error
			if keys, err = m.reflectOwnKeys(obj); err != nil {
				return err
			}
			ctx.seen = append(ctx.seen, main)
			for _, key := range keys {
				if key.IsString() && key.String() == "constructor" {
					continue
				}
				m.at(fn, 713, 11)
				own, err := m.hasOwn(main, key)
				if err != nil {
					return err
				}
				if own || depth != 0 && containsKey(keySet, key) {
					continue
				}
				m.at(fn, 717, 20)
				d, ok, err := m.ownDescriptor(obj, key, "getOwnPropertyDescriptor")
				if err != nil {
					return err
				}
				if !ok {
					m.at(fn, 718, 23)
					return m.r.ThrowTypeError("Cannot read properties of undefined (reading 'value')")
				}
				if !d.Accessor && d.Value.IsFunction() {
					continue
				}
				m.at(fn, 721, 21)
				value, err := m.formatProperty(ctx, obj, recurseTimes, key, kObjectType, &d, main)
				if err != nil {
					return err
				}
				if ctx.opt[optColors].ToBoolean() {
					value = "\x1b[2m" + value + "\x1b[22m"
				}
				*output = append(*output, value)
			}
			ctx.seen = ctx.seen[:len(ctx.seen)-1]
		}
		return nil
	})
}

func containsKey(keys []js.Value, k js.Value) bool {
	for _, x := range keys {
		if x.StrictEquals(k) {
			return true
		}
	}
	return false
}

// reflectOwnKeys is ReflectOwnKeys(o), a proxy's trap in the builtin's frame.
func (m *inspectMod) reflectOwnKeys(o js.Value) ([]js.Value, error) {
	if !m.r.IsProxy(o) {
		return o.OwnPropertyNames(0, false)
	}
	res, err := m.u.callPrimordial("ReflectOwnKeys", o)
	if err != nil {
		return nil, err
	}
	return m.r.Iterate(res)
}

// formatRaw is node's formatRaw(ctx, value, recurseTimes, typedArray).
func (m *inspectMod) formatRaw(ctx *inspectCtx, value js.Value, recurseTimes float64, typedArray bool) (string, error) {
	var out string
	err := m.in("formatRaw", 891, 39, func() (err error) {
		out, err = m.formatRawIn(ctx, value, recurseTimes, typedArray)
		return err
	})
	return out, err
}

// rawFormatter is the formatter formatRaw picks: what it writes before the keys.
type rawFormatter func(ctx *inspectCtx, value js.Value, recurseTimes float64) ([]string, error)

func emptyFormatter(*inspectCtx, js.Value, float64) ([]string, error) { return []string{}, nil }

func (m *inspectMod) formatRawIn(ctx *inspectCtx, value js.Value, recurseTimes float64, typedArray bool) (string, error) {
	const fn = "formatRaw"
	r := m.r
	showHidden := ctx.opt[optShowHidden].ToBoolean()
	var protoProps *[]string
	if showHidden {
		within := ctx.opt[optDepth].IsNull()
		if !within {
			ex, err := m.greater(recurseTimes, ctx.opt[optDepth], fn, 891, 39)
			if err != nil {
				return "", err
			}
			within = !ex
		}
		if within {
			protoProps = &[]string{}
		}
	}
	m.at(fn, 895, 23)
	constructor, ctorNull, err := m.getConstructorName(value, ctx, recurseTimes, protoProps)
	if err != nil {
		return "", err
	}
	if protoProps != nil && len(*protoProps) == 0 {
		protoProps = nil
	}
	m.at(fn, 901, 18)
	tagV, err := value.GetKey(m.symToStringTag)
	if err != nil {
		return "", err
	}
	tag := ""
	if tagV.IsString() {
		tag = tagV.String()
		if tag != "" {
			m.at(fn, 908, 44)
			var listed bool
			if showHidden {
				listed, err = m.hasOwn(value, m.symToStringTag)
			} else {
				listed, err = m.isEnumerable(value, m.symToStringTag)
			}
			if err != nil {
				return "", err
			}
			if listed {
				tag = ""
			}
		}
	}
	base := ""
	formatter := rawFormatter(emptyFormatter)
	var braces [2]string
	noIterator := true
	filter := js.OnlyEnumerable
	if showHidden {
		filter = 0
	}
	extrasType := kObjectType
	var keys []js.Value
	noProps := func() bool { return len(keys) == 0 && protoProps == nil }
	m.at(fn, 925, 22)
	hasIterator, err := value.Has(m.symIterator)
	if err != nil {
		return "", err
	}
	if hasIterator || ctorNull {
		noIterator = false
		class := r.InternalClass(value)
		switch {
		case value.IsArray():
			prefix := ""
			if constructor != "Array" || ctorNull || tag != "" {
				m.at(fn, 930, 56)
				n, err := m.lengthString(value)
				if err != nil {
					return "", err
				}
				prefix = getPrefix(constructor, ctorNull, tag, "Array", "("+n+")")
			}
			m.at(fn, 932, 14)
			if keys, err = value.OwnPropertyNames(filter, true); err != nil {
				return "", err
			}
			braces = [2]string{prefix + "[", "]"}
			m.at(fn, 934, 17)
			n, err := value.Get("length")
			if err != nil {
				return "", err
			}
			if f, ok := num(n); ok && f == 0 && noProps() {
				return braces[0] + "]", nil
			}
			extrasType = kArrayExtrasType
			formatter = m.formatArray
		case class == "Set":
			size, err := value.Size()
			if err != nil {
				return "", err
			}
			prefix := getPrefix(constructor, ctorNull, tag, "Set", "("+strconv.Itoa(size)+")")
			m.at(fn, 941, 14)
			if keys, err = m.getKeys(value, showHidden); err != nil {
				return "", err
			}
			iterable := value
			if ctorNull {
				m.at(fn, 944, 48)
				if iterable, err = m.u.callPrimordial("SetPrototypeValues", value); err != nil {
					return "", err
				}
			}
			formatter = func(ctx *inspectCtx, _ js.Value, recurseTimes float64) ([]string, error) {
				return m.formatSet(ctx, iterable, recurseTimes)
			}
			if size == 0 && noProps() {
				return prefix + "{}", nil
			}
			braces = [2]string{prefix + "{", "}"}
		case class == "Map":
			size, err := value.Size()
			if err != nil {
				return "", err
			}
			prefix := getPrefix(constructor, ctorNull, tag, "Map", "("+strconv.Itoa(size)+")")
			m.at(fn, 951, 14)
			if keys, err = m.getKeys(value, showHidden); err != nil {
				return "", err
			}
			iterable := value
			if ctorNull {
				m.at(fn, 954, 48)
				if iterable, err = m.u.callPrimordial("MapPrototypeEntries", value); err != nil {
					return "", err
				}
			}
			formatter = func(ctx *inspectCtx, _ js.Value, recurseTimes float64) ([]string, error) {
				return m.formatMap(ctx, iterable, recurseTimes)
			}
			if size == 0 && noProps() {
				return prefix + "{}", nil
			}
			braces = [2]string{prefix + "{", "}"}
		case r.TypedArrayName(value) != "":
			m.at(fn, 959, 14)
			if keys, err = value.OwnPropertyNames(filter, true); err != nil {
				return "", err
			}
			bound := value
			fallback := ""
			if ctorNull {
				fallback = r.TypedArrayName(value)
				m.at(fn, 965, 17)
				ctor, err := m.u.primordial(fallback)
				if err != nil {
					return "", err
				}
				if bound, err = r.New(ctor, value); err != nil {
					return "", err
				}
			}
			sizeV, err := m.u.callPrimordial("TypedArrayPrototypeGetLength", value)
			if err != nil {
				return "", err
			}
			size, _ := sizeV.ToNumber()
			prefix := getPrefix(constructor, ctorNull, tag, fallback, "("+m.fmtNum(size)+")")
			braces = [2]string{prefix + "[", "]"}
			m.at(fn, 970, 17)
			n, err := value.Get("length")
			if err != nil {
				return "", err
			}
			if f, ok := num(n); ok && f == 0 && len(keys) == 0 && !showHidden {
				return braces[0] + "]", nil
			}
			formatter = func(ctx *inspectCtx, _ js.Value, recurseTimes float64) ([]string, error) {
				return m.formatTypedArray(bound, size, ctx, recurseTimes)
			}
			extrasType = kArrayExtrasType
		case class == "MapIterator" || class == "SetIterator":
			kind := "Map"
			line := 977
			if class == "SetIterator" {
				kind, line = "Set", 982
			}
			m.at(fn, line, 14)
			if keys, err = m.getKeys(value, showHidden); err != nil {
				return "", err
			}
			braces = getIteratorBraces(kind, tag)
			formatter = func(ctx *inspectCtx, value js.Value, recurseTimes float64) ([]string, error) {
				return m.formatIterator(&braces, ctx, value, recurseTimes)
			}
		default:
			noIterator = true
		}
	}
	if noIterator {
		m.at(fn, 991, 12)
		if keys, err = m.getKeys(value, showHidden); err != nil {
			return "", err
		}
		braces = [2]string{"{", "}"}
		class := r.InternalClass(value)
		_, boxed, err := r.BoxedPrimitive(value)
		if err != nil {
			return "", err
		}
		switch {
		case value.IsFunction():
			m.at(fn, 994, 14)
			if base, err = m.getFunctionBase(ctx, value, constructor, ctorNull, tag); err != nil {
				return "", err
			}
			if noProps() {
				m.at(fn, 996, 20)
				return m.stylize(ctx, ctx.stylize, "ctx.stylize", base, "special")
			}
		case constructor == "Object" && !ctorNull:
			if r.IsArgumentsObject(value) {
				braces[0] = "[Arguments] {"
			} else if tag != "" {
				braces[0] = getPrefix(constructor, ctorNull, tag, "Object", "") + "{"
			}
			if noProps() {
				return braces[0] + "}", nil
			}
		case class == "RegExp":
			m.at(fn, 1008, 14)
			re := value
			if ctorNull {
				m.at(fn, 1009, 40)
				ctor, err := m.u.primordial("RegExp")
				if err != nil {
					return "", err
				}
				if re, err = r.New(ctor, value); err != nil {
					return "", err
				}
				m.at(fn, 1008, 14)
			}
			s, err := m.u.callPrimordial("RegExpPrototypeToString", re)
			if err != nil {
				return "", err
			}
			base = s.String()
			if prefix := getPrefix(constructor, ctorNull, tag, "RegExp", ""); prefix != "RegExp " {
				base = prefix + base
			}
			done := noProps()
			if !done {
				if done, err = m.depthExceeded(ctx, recurseTimes, fn, 1015, 25); err != nil {
					return "", err
				}
			}
			if done {
				m.at(fn, 1016, 20)
				return m.stylize(ctx, ctx.stylize, "ctx.stylize", base, "regexp")
			}
		case class == "Date":
			m.at(fn, 1020, 26)
			t, err := m.u.callPrimordial("DatePrototypeGetTime", value)
			if err != nil {
				return "", err
			}
			var s js.Value
			if f, _ := t.ToNumber(); math.IsNaN(f) {
				m.at(fn, 1021, 9)
				s, err = m.u.callPrimordial("DatePrototypeToString", value)
			} else {
				m.at(fn, 1022, 9)
				s, err = m.u.callPrimordial("DatePrototypeToISOString", value)
			}
			if err != nil {
				return "", err
			}
			base = s.String()
			if prefix := getPrefix(constructor, ctorNull, tag, "Date", ""); prefix != "Date " {
				base = prefix + base
			}
			if noProps() {
				m.at(fn, 1027, 20)
				return m.stylize(ctx, ctx.stylize, "ctx.stylize", base, "date")
			}
		case m.isErrorAt(value, fn, 1029, 16):
			m.at(fn, 1030, 14)
			if base, err = m.formatError(value, constructor, ctorNull, tag, ctx, &keys); err != nil {
				return "", err
			}
			if noProps() {
				return base, nil
			}
		case class == "ArrayBuffer":
			arrayType := "ArrayBuffer"
			if r.IsSharedArrayBuffer(value) {
				arrayType = "SharedArrayBuffer"
			}
			prefix := getPrefix(constructor, ctorNull, tag, arrayType, "")
			if !typedArray {
				formatter = m.formatArrayBuffer
			} else if noProps() {
				m.at(fn, 1044, 18)
				n, err := value.Get("byteLength")
				if err != nil {
					return "", err
				}
				m.at(fn, 1044, 32)
				s, err := m.formatNumber(ctx, ctx.stylize, "fn", n, false)
				if err != nil {
					return "", err
				}
				return prefix + "{ byteLength: " + s + " }", nil
			}
			braces[0] = prefix + "{"
			keys = append([]js.Value{m.str("byteLength")}, keys...)
		case class == "DataView":
			braces[0] = getPrefix(constructor, ctorNull, tag, "DataView", "") + "{"
			keys = append([]js.Value{m.str("byteLength"), m.str("byteOffset"), m.str("buffer")}, keys...)
		case class == "Promise":
			braces[0] = getPrefix(constructor, ctorNull, tag, "Promise", "") + "{"
			formatter = m.formatPromise
		case class == "WeakSet":
			braces[0] = getPrefix(constructor, ctorNull, tag, "WeakSet", "") + "{"
			formatter = m.formatWeakCollection
			if showHidden {
				formatter = m.formatWeakSet
			}
		case class == "WeakMap":
			braces[0] = getPrefix(constructor, ctorNull, tag, "WeakMap", "") + "{"
			formatter = m.formatWeakCollection
			if showHidden {
				formatter = m.formatWeakMap
			}
		case r.IsModuleNamespace(value):
			braces[0] = getPrefix(constructor, ctorNull, tag, "Module", "") + "{"
			nsKeys := keys
			formatter = func(ctx *inspectCtx, value js.Value, recurseTimes float64) ([]string, error) {
				out, err := m.formatNamespaceObject(nsKeys, ctx, value, recurseTimes)
				keys = keys[:0]
				return out, err
			}
		case boxed:
			m.at(fn, 1066, 14)
			if base, err = m.getBoxedBase(value, ctx, &keys, constructor, ctorNull, tag); err != nil {
				return "", err
			}
			if noProps() {
				return base, nil
			}
		default:
			m.at(fn, 1070, 16)
			url, err := m.isURL(value)
			if err != nil {
				return "", err
			}
			if url {
				ex, err := m.depthExceeded(ctx, recurseTimes, fn, 1070, 47)
				if err != nil {
					return "", err
				}
				url = !ex
			}
			if url {
				m.at(fn, 1071, 20)
				href, err := value.Get("href")
				if err != nil {
					return "", err
				}
				if base, err = href.ToString(); err != nil {
					return "", err
				}
				if noProps() {
					return base, nil
				}
				break
			}
			if noProps() {
				return m.getCtxStyle(value, constructor, ctorNull, tag) + "{}", nil
			}
			braces[0] = m.getCtxStyle(value, constructor, ctorNull, tag) + "{"
		}
	}
	exceeded, err := m.depthExceeded(ctx, recurseTimes, fn, 1087, 20)
	if err != nil {
		return "", err
	}
	if exceeded {
		name := strings.TrimSuffix(m.getCtxStyle(value, constructor, ctorNull, tag), " ")
		if !ctorNull {
			name = "[" + name + "]"
		}
		m.at(fn, 1091, 16)
		return m.stylize(ctx, ctx.stylize, "ctx.stylize", name, "special")
	}
	recurseTimes++
	ctx.seen = append(ctx.seen, value)
	ctx.currentDepth = recurseTimes
	indentationLvl := ctx.indentationLvl
	output, err := func() ([]string, error) {
		m.at(fn, 1100, 14)
		output, err := formatter(ctx, value, recurseTimes)
		if err != nil {
			return nil, err
		}
		for i := 0; i < len(keys); i++ {
			m.at(fn, 1104, 9)
			s, err := m.formatProperty(ctx, value, recurseTimes, keys[i], extrasType, nil, value)
			if err != nil {
				return nil, err
			}
			output = append(output, s)
		}
		if protoProps != nil {
			output = append(output, *protoProps...)
		}
		return output, nil
	}()
	if err != nil {
		m.at(fn, 1111, 10)
		overflow, oerr := m.isStackOverflowError(err)
		if oerr != nil {
			return "", oerr
		}
		if !overflow {
			return "", err
		}
		name := strings.TrimSuffix(m.getCtxStyle(value, constructor, ctorNull, tag), " ")
		return m.handleMaxCallStackSize(ctx, name, indentationLvl)
	}
	for i, c := range ctx.circular {
		if !c.SameAs(value) {
			continue
		}
		m.at(fn, 1118, 29)
		reference, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", "<ref *"+strconv.Itoa(i+1)+">", "special")
		if err != nil {
			return "", err
		}
		if !isTrue(ctx.opt[optCompact]) {
			if base == "" {
				base = reference
			} else {
				base = reference + " " + base
			}
		} else {
			braces[0] = reference + " " + braces[0]
		}
		break
	}
	ctx.seen = ctx.seen[:len(ctx.seen)-1]
	if sorted := ctx.opt[optSorted]; sorted.ToBoolean() {
		var comparator js.Value
		if !isTrue(sorted) {
			comparator = sorted
		}
		if extrasType == kObjectType {
			m.at(fn, 1132, 7)
			if err := m.sortStrings(output, comparator); err != nil {
				return "", err
			}
		} else if len(keys) > 1 {
			m.at(fn, 1134, 22)
			if err := m.sortStrings(output[len(output)-len(keys):], comparator); err != nil {
				return "", err
			}
		}
	}
	m.at(fn, 1140, 15)
	res, err := m.reduceToSingleString(ctx, output, base, braces, extrasType, recurseTimes, value)
	if err != nil {
		return "", err
	}
	if ctx.budget == nil {
		ctx.budget = map[int]int{}
	}
	newLength := ctx.budget[ctx.indentationLvl] + ulen(res)
	ctx.budget[ctx.indentationLvl] = newLength
	if newLength > 1<<27 {
		ctx.opt[optDepth] = r.Number(-1)
	}
	return res, nil
}

func isTrue(v js.Value) bool { return v.IsBool() && v.ToBoolean() }

// lengthString is `${value.length}`.
func (m *inspectMod) lengthString(value js.Value) (string, error) {
	n, err := value.Get("length")
	if err != nil {
		return "", err
	}
	if f, ok := num(n); ok {
		return m.fmtNum(f), nil
	}
	return n.ToString()
}

// sortStrings is ArrayPrototypeSort(output, comparator) on output in place: by code units with no
// comparator, else through the real sort and the caller's comparator.
func (m *inspectMod) sortStrings(output []string, comparator js.Value) error {
	if comparator.IsUndefined() {
		sort.SliceStable(output, func(i, j int) bool { return wtf8.Compare(output[i], output[j]) < 0 })
		return nil
	}
	items := make([]js.Value, len(output))
	for i, s := range output {
		items[i] = m.str(s)
	}
	arr, err := m.r.NewArray(items...)
	if err != nil {
		return err
	}
	if _, err := m.u.callPrimordial("ArrayPrototypeSort", arr, comparator); err != nil {
		return err
	}
	for i := range output {
		v, err := arr.GetIndex(int64(i))
		if err != nil {
			return err
		}
		output[i] = v.String()
	}
	return nil
}

// isErrorAt is internal/util's isError(value) at line:col of fn; a throw from an instanceof that
// runs code is taken as false here and met again where formatError reads the value.
func (m *inspectMod) isErrorAt(value js.Value, fn string, line, col int) bool {
	m.at(fn, line, col)
	is, err := m.u.isErrorValue(value)
	return err == nil && is
}

// isStackOverflowError is internal/errors' isStackOverflowError(err) of what err threw.
func (m *inspectMod) isStackOverflowError(err error) (bool, error) {
	e, ok := thrown(err)
	if !ok {
		return false, nil
	}
	if m.isStackOverflowFn.IsUndefined() {
		errs, err := builtin.Require(m.r, "internal/errors")
		if err != nil {
			return false, err
		}
		f, err := errs.Get("isStackOverflowError")
		if err != nil {
			return false, err
		}
		m.isStackOverflowFn = f.Keep()
	}
	res, cerr := m.r.Call(m.isStackOverflowFn, js.Value{}, e)
	if cerr != nil {
		return false, cerr
	}
	return res.ToBoolean(), nil
}

// handleMaxCallStackSize is node's handleMaxCallStackSize: what a value too deep to inspect shows.
func (m *inspectMod) handleMaxCallStackSize(ctx *inspectCtx, constructorName string, indentationLvl int) (string, error) {
	var out string
	err := m.in("handleMaxCallStackSize", 1614, 14, func() (err error) {
		ctx.seen = ctx.seen[:len(ctx.seen)-1]
		ctx.indentationLvl = indentationLvl
		out, err = m.stylize(ctx, ctx.stylize, "ctx.stylize",
			"["+constructorName+": Inspection interrupted prematurely. Maximum call stack size exceeded.]", "special")
		return err
	})
	return out, err
}

// isURL is node's isURL(value): an href string and an instance of internal/url's URL.
func (m *inspectMod) isURL(value js.Value) (bool, error) {
	var out bool
	err := m.in("isURL", 185, 23, func() error {
		href, err := value.Get("href")
		if err != nil || !href.IsString() {
			return err
		}
		if m.urlCtor.IsUndefined() {
			u, err := builtin.Require(m.r, "internal/url")
			if err != nil {
				return err
			}
			c, err := u.Get("URL")
			if err != nil {
				return err
			}
			m.urlCtor = c.Keep()
		}
		m.at("isURL", 185, 45)
		out, err = m.r.InstanceOf(value, m.urlCtor)
		return err
	})
	return out, err
}

// getIteratorBraces is node's getIteratorBraces(type, tag).
func getIteratorBraces(kind, tag string) [2]string {
	if tag != kind+" Iterator" {
		if tag != "" {
			tag += "] ["
		}
		tag += kind + " Iterator"
	}
	return [2]string{"[" + tag + "] {", "}"}
}
