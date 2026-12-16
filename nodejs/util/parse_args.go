package util

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/util/parse_args/utils and internal/util/parse_args/parse_args, node 23.11.1's
// lib/internal/util/parse_args/{utils,parse_args}.js in Go: util.parseArgs and the predicates it
// tokenizes with.

const (
	paUtilsScript = "node:internal/util/parse_args/utils"
	paMainScript  = "node:internal/util/parse_args/parse_args"
)

func init() {
	builtin.RegisterInternal("internal/util/parse_args/utils", loadParseArgsUtils)
	builtin.RegisterInternal("internal/util/parse_args/parse_args", loadParseArgs)
}

type parseArgsKey struct{}

// paFn is a function of the two modules: the function object frames name, and its script.
type paFn struct {
	name, script string
	v            js.Value
}

// paToken is a token argsToTokens made: its kind, and the fields of that kind.
type paToken struct {
	kind                   string
	name                   string
	rawName, value, inline js.Value
	index                  int
	obj                    js.Value
}

// parseArgsMod is both modules in a Runtime.
type parseArgsMod struct {
	r     *js.Runtime
	u     *internalUtil
	sites map[siteKey]js.FrameSite

	findLong, loneLong, loneShort, longAndValue, optionValue, optionLike *paFn
	shortAndValue, shortGroup, useDefault, getOwn, optionsOwn            *paFn
	mainArgs, checkLike, checkUsage, store, toTokens, parse              *paFn

	kEmpty js.Value

	// pendingThis is the receiver of the exported function being called, for its frame.
	pendingThis js.Value
}

func parseArgsOf(r *js.Runtime) (*parseArgsMod, error) {
	if m, ok := r.Data(parseArgsKey{}).(*parseArgsMod); ok {
		return m, nil
	}
	u, err := of(r)
	if err != nil {
		return nil, err
	}
	m := &parseArgsMod{r: r, u: u, sites: map[siteKey]js.FrameSite{}}
	if err := m.init(); err != nil {
		return nil, err
	}
	r.SetData(parseArgsKey{}, m)
	return m, nil
}

func (m *parseArgsMod) init() error {
	var err error
	decl := func(script, name string, length int, f js.Func) *paFn {
		fn := &paFn{name: name, script: script}
		if err == nil {
			var v js.Value
			if v, err = goutil.ScopedFunction(m.r, name, length, f); err == nil {
				fn.v = v.Keep()
			}
		}
		return fn
	}
	one := func(f func(js.Value) (js.Value, error)) js.Func {
		return func(c js.FunctionCall) (js.Value, error) {
			m.pendingThis = c.This
			return f(c.Argument(0))
		}
	}
	two := func(f func(a, b js.Value) (js.Value, error)) js.Func {
		return func(c js.FunctionCall) (js.Value, error) {
			m.pendingThis = c.This
			return f(c.Argument(0), c.Argument(1))
		}
	}
	m.findLong = decl(paUtilsScript, "findLongOptionForShort", 2, two(m.findLongOptionForShort))
	m.loneLong = decl(paUtilsScript, "isLoneLongOption", 1, one(m.isLoneLongOption))
	m.loneShort = decl(paUtilsScript, "isLoneShortOption", 1, one(m.isLoneShortOption))
	m.longAndValue = decl(paUtilsScript, "isLongOptionAndValue", 1, one(m.isLongOptionAndValue))
	m.optionValue = decl(paUtilsScript, "isOptionValue", 1, one(func(v js.Value) (js.Value, error) {
		return m.r.Bool(!v.IsNullish()), nil
	}))
	m.optionLike = decl(paUtilsScript, "isOptionLikeValue", 1, one(m.isOptionLikeValue))
	m.shortAndValue = decl(paUtilsScript, "isShortOptionAndValue", 2, two(m.isShortOptionAndValue))
	m.shortGroup = decl(paUtilsScript, "isShortOptionGroup", 2, two(m.isShortOptionGroup))
	m.useDefault = decl(paUtilsScript, "useDefaultValueOption", 3, func(c js.FunctionCall) (js.Value, error) {
		m.pendingThis = c.This
		return m.useDefaultValueOption(c.Argument(0), c.Argument(1), c.Argument(2))
	})
	m.getOwn = decl(paUtilsScript, "objectGetOwn", 2, two(func(o, p js.Value) (js.Value, error) {
		return m.objectGetOwn(o, p)
	}))
	m.optionsOwn = decl(paUtilsScript, "optionsGetOwn", 3, func(c js.FunctionCall) (js.Value, error) {
		m.pendingThis = c.This
		return m.optionsGetOwn(c.Argument(0), c.Argument(1), c.Argument(2))
	})
	noop := func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }
	m.mainArgs = decl(paMainScript, "getMainArgs", 0, noop)
	m.checkLike = decl(paMainScript, "checkOptionLikeValue", 1, noop)
	m.checkUsage = decl(paMainScript, "checkOptionUsage", 2, noop)
	m.store = decl(paMainScript, "storeOption", 4, noop)
	m.toTokens = decl(paMainScript, "argsToTokens", 2, noop)
	if err != nil {
		return err
	}
	parse, err := m.r.NewScopedMethod("parseArgs", 0, func(c js.FunctionCall) (js.Value, error) {
		return m.parseArgs(c.Argument(0))
	})
	if err != nil {
		return err
	}
	m.parse = &paFn{name: "parseArgs", script: paMainScript, v: parse.Keep()}
	util, err := builtin.Require(m.r, "internal/util")
	if err != nil {
		return err
	}
	k, err := util.Get("kEmptyObject")
	if err != nil {
		return err
	}
	m.kEmpty = k.Keep()
	return nil
}

func loadParseArgsUtils(r *js.Runtime, module js.Value) error {
	m, err := parseArgsOf(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, f := range []*paFn{m.findLong, m.loneLong, m.loneShort, m.longAndValue, m.optionValue, m.optionLike,
		m.shortAndValue, m.shortGroup, m.useDefault, m.getOwn, m.optionsOwn} {
		if err := exports.Set(f.name, f.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func loadParseArgs(r *js.Runtime, module js.Value) error {
	m, err := parseArgsOf(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := exports.Set("parseArgs", m.parse.v); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

func (m *parseArgsMod) site(f *paFn, line, col int) js.FrameSite {
	k := siteKey{f.name, line, col}
	if f.name == "" {
		k.name = f.script
	}
	s, ok := m.sites[k]
	if !ok {
		s = m.r.FrameSite(f.name, f.script, line, col)
		m.sites[k] = s
	}
	return s
}

func (m *parseArgsMod) at(f *paFn, line, col int) { m.r.MoveFrame(m.site(f, line, col)) }

// run is body in f's frame, which starts at line and column.
func (m *parseArgsMod) run(f *paFn, line, col int, body func() (js.Value, error)) (js.Value, error) {
	this := m.pendingThis
	m.pendingThis = js.Value{}
	return m.u.inV(m.site(f, line, col), this, f.v, body)
}

// arrow makes the anonymous arrow function of script whose body runs in its own frame.
func (m *parseArgsMod) arrow(script string, length int, f func(self *paFn, c js.FunctionCall) (js.Value, error)) (*paFn, error) {
	fn := &paFn{script: script}
	v, err := m.r.NewScopedMethod("", length, func(c js.FunctionCall) (js.Value, error) { return f(fn, c) })
	fn.v = v
	return fn, err
}

func (m *parseArgsMod) prim(name string, args ...js.Value) (js.Value, error) {
	return m.u.callPrimordial(name, args...)
}

func (m *parseArgsMod) str(s string) js.Value { return m.u.str(s) }

func isStr(v js.Value, s string) bool { return v.IsString() && v.String() == s }

// length is v.length at line and column of f.
func (m *parseArgsMod) length(f *paFn, line, col int, v js.Value) (js.Value, error) {
	m.at(f, line, col)
	if v.IsNullish() {
		return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading 'length')", v.String())
	}
	return v.Get("length")
}

// lengthIs is v.length === n.
func (m *parseArgsMod) lengthIs(f *paFn, line, col int, v js.Value, n float64) (bool, error) {
	l, err := m.length(f, line, col, v)
	if err != nil || !l.IsNumber() {
		return false, err
	}
	x, err := l.ToNumber()
	return x == n, err
}

// lengthCmp is v.length > n, or v.length <= n when le, the operator at col.
func (m *parseArgsMod) lengthCmp(f *paFn, line, col, opCol int, v js.Value, n float64, le bool) (bool, error) {
	l, err := m.length(f, line, col, v)
	if err != nil {
		return false, err
	}
	m.at(f, line, opCol)
	if !le {
		return m.r.GreaterThan(l, m.r.Number(n))
	}
	x, err := m.r.ToNumeric(l)
	if err != nil {
		return false, err
	}
	if x.IsBigInt() {
		gt, err := m.r.GreaterThan(x, m.r.Number(n))
		return !gt, err
	}
	f64, err := x.ToNumber()
	return f64 <= n, err
}

// lengthAbove is i < v.length, the operator at opCol.
func (m *parseArgsMod) lengthAbove(f *paFn, line, col, opCol int, v js.Value, i float64) (bool, error) {
	l, err := m.length(f, line, col, v)
	if err != nil {
		return false, err
	}
	m.at(f, line, opCol)
	return m.r.LessThan(m.r.Number(i), l)
}

// lengthIsLast is i === v.length - 1, the '-' at opCol.
func (m *parseArgsMod) lengthIsLast(f *paFn, line, col, opCol int, v js.Value, i float64) (bool, error) {
	l, err := m.length(f, line, col, v)
	if err != nil {
		return false, err
	}
	m.at(f, line, opCol)
	x, err := m.r.ToNumeric(l)
	if err != nil {
		return false, err
	}
	if x.IsBigInt() {
		return false, m.r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
	}
	n, err := x.ToNumber()
	return i == n-1, err
}

// charIs is StringPrototypeCharAt(v, i) === '-' (or !== '-' when ne) at line and column of f.
func (m *parseArgsMod) charAt(f *paFn, line, col int, v js.Value, i int) (js.Value, error) {
	m.at(f, line, col)
	return m.prim("StringPrototypeCharAt", v, m.r.Number(float64(i)))
}

func (m *parseArgsMod) objectGetOwn(obj, prop js.Value) (js.Value, error) {
	return m.run(m.getOwn, 27, 7, func() (js.Value, error) {
		has, err := m.prim("ObjectPrototypeHasOwnProperty", obj, prop)
		if err != nil || !has.ToBoolean() {
			return js.Value{}, err
		}
		m.at(m.getOwn, 28, 15)
		return obj.GetKey(prop)
	})
}

func (m *parseArgsMod) optionsGetOwn(options, longOption, prop js.Value) (js.Value, error) {
	return m.run(m.optionsOwn, 35, 7, func() (js.Value, error) {
		has, err := m.prim("ObjectPrototypeHasOwnProperty", options, longOption)
		if err != nil || !has.ToBoolean() {
			return js.Value{}, err
		}
		m.at(m.optionsOwn, 36, 32)
		cfg, err := options.GetKey(longOption)
		if err != nil {
			return js.Value{}, err
		}
		m.at(m.optionsOwn, 36, 12)
		return m.objectGetOwn(cfg, prop)
	})
}

func (m *parseArgsMod) optionType(f *paFn, line, col int, options, longOption js.Value) (js.Value, error) {
	m.at(f, line, col)
	return m.optionsGetOwn(options, longOption, m.str("type"))
}

func (m *parseArgsMod) isOptionLikeValue(value js.Value) (js.Value, error) {
	return m.run(m.optionLike, 61, 7, func() (js.Value, error) {
		if value.IsNullish() {
			return m.r.Bool(false), nil
		}
		gt, err := m.lengthCmp(m.optionLike, 63, 16, 23, value, 1, false)
		if err != nil || !gt {
			return m.r.Bool(false), err
		}
		c, err := m.charAt(m.optionLike, 63, 30, value, 0)
		return m.r.Bool(isStr(c, "-")), err
	})
}

func (m *parseArgsMod) isLoneShortOption(arg js.Value) (js.Value, error) {
	return m.run(m.loneShort, 71, 14, func() (js.Value, error) {
		ok, err := m.lengthIs(m.loneShort, 71, 14, arg, 2)
		if err != nil || !ok {
			return m.r.Bool(false), err
		}
		c, err := m.charAt(m.loneShort, 72, 5, arg, 0)
		if err != nil || !isStr(c, "-") {
			return m.r.Bool(false), err
		}
		c, err = m.charAt(m.loneShort, 73, 5, arg, 1)
		return m.r.Bool(!isStr(c, "-")), err
	})
}

// longOption is the shared body of isLoneLongOption and isLongOptionAndValue: a '--' prefix longer
// than two, with '=' from index 3 (want) or without.
func (m *parseArgsMod) longOption(f *paFn, line int, arg js.Value, want bool) (js.Value, error) {
	return m.run(f, line, 14, func() (js.Value, error) {
		gt, err := m.lengthCmp(f, line, 14, 21, arg, 2, false)
		if err != nil || !gt {
			return m.r.Bool(false), err
		}
		m.at(f, line+1, 5)
		s, err := m.prim("StringPrototypeStartsWith", arg, m.str("--"))
		if err != nil || !s.ToBoolean() {
			return m.r.Bool(false), err
		}
		col := 5
		if !want {
			col = 6
		}
		m.at(f, line+2, col)
		in, err := m.prim("StringPrototypeIncludes", arg, m.str("="), m.r.Number(3))
		return m.r.Bool(in.ToBoolean() == want), err
	})
}

func (m *parseArgsMod) isLoneLongOption(arg js.Value) (js.Value, error) {
	return m.longOption(m.loneLong, 85, arg, false)
}

func (m *parseArgsMod) isLongOptionAndValue(arg js.Value) (js.Value, error) {
	return m.longOption(m.longAndValue, 97, arg, true)
}

func (m *parseArgsMod) isShortOptionGroup(arg, options js.Value) (js.Value, error) {
	return m.run(m.shortGroup, 125, 11, func() (js.Value, error) {
		f := m.shortGroup
		le, err := m.lengthCmp(f, 125, 11, 18, arg, 2, true)
		if err != nil || le {
			return m.r.Bool(false), err
		}
		c, err := m.charAt(f, 126, 7, arg, 0)
		if err != nil || !isStr(c, "-") {
			return m.r.Bool(false), err
		}
		if c, err = m.charAt(f, 127, 7, arg, 1); err != nil || isStr(c, "-") {
			return m.r.Bool(false), err
		}
		first, err := m.charAt(f, 129, 22, arg, 1)
		if err != nil {
			return js.Value{}, err
		}
		m.at(f, 130, 22)
		long, err := m.findLongOptionForShort(first, options)
		if err != nil {
			return js.Value{}, err
		}
		t, err := m.optionType(f, 131, 10, options, long)
		return m.r.Bool(!isStr(t, "string")), err
	})
}

func (m *parseArgsMod) isShortOptionAndValue(arg, options js.Value) (js.Value, error) {
	return m.run(m.shortAndValue, 144, 3, func() (js.Value, error) {
		f := m.shortAndValue
		if _, err := Validate(m.r, ValidateObject, options, m.str("options")); err != nil {
			return js.Value{}, err
		}
		le, err := m.lengthCmp(f, 146, 11, 18, arg, 2, true)
		if err != nil || le {
			return m.r.Bool(false), err
		}
		c, err := m.charAt(f, 147, 7, arg, 0)
		if err != nil || !isStr(c, "-") {
			return m.r.Bool(false), err
		}
		if c, err = m.charAt(f, 148, 7, arg, 1); err != nil || isStr(c, "-") {
			return m.r.Bool(false), err
		}
		short, err := m.charAt(f, 150, 23, arg, 1)
		if err != nil {
			return js.Value{}, err
		}
		m.at(f, 151, 22)
		long, err := m.findLongOptionForShort(short, options)
		if err != nil {
			return js.Value{}, err
		}
		t, err := m.optionType(f, 152, 10, options, long)
		return m.r.Bool(isStr(t, "string")), err
	})
}

func (m *parseArgsMod) findLongOptionForShort(shortOption, options js.Value) (js.Value, error) {
	return m.run(m.findLong, 165, 3, func() (js.Value, error) {
		f := m.findLong
		if _, err := Validate(m.r, ValidateObject, options, m.str("options")); err != nil {
			return js.Value{}, err
		}
		m.at(f, 167, 5)
		entries, err := m.prim("ObjectEntries", options)
		if err != nil {
			return js.Value{}, err
		}
		cb, err := m.arrow(paUtilsScript, 1, func(cb *paFn, c js.FunctionCall) (js.Value, error) {
			return m.run(cb, 168, 30, func() (js.Value, error) {
				cfg, err := c.Argument(0).GetIndex(1)
				if err != nil {
					return js.Value{}, err
				}
				v, err := m.objectGetOwn(cfg, m.str("short"))
				if err != nil {
					return js.Value{}, err
				}
				return m.r.Bool(v.StrictEquals(shortOption)), nil
			})
		})
		if err != nil {
			return js.Value{}, err
		}
		m.at(f, 166, 27)
		entry, err := m.prim("ArrayPrototypeFind", entries, cb.v)
		if err != nil || entry.IsNullish() {
			return shortOption, err
		}
		long, err := entry.GetIndex(0)
		if err != nil || long.IsNullish() {
			return shortOption, err
		}
		return long, nil
	})
}

func (m *parseArgsMod) useDefaultValueOption(longOption, optionConfig, values js.Value) (js.Value, error) {
	return m.run(m.useDefault, 181, 10, func() (js.Value, error) {
		d, err := m.objectGetOwn(optionConfig, m.str("default"))
		if err != nil || d.IsUndefined() {
			return m.r.Bool(false), err
		}
		m.at(m.useDefault, 182, 11)
		if values.IsNullish() {
			if longOption.IsObject() {
				return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s", values.String())
			}
			return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", values.String(), longOption.String())
		}
		v, err := values.GetKey(longOption)
		return m.r.Bool(v.IsUndefined()), err
	})
}
