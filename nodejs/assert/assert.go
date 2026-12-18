package assert

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/agen"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
	"github.com/samyfodil/warp/nodejs/util"
)

// assert and assert/strict: lib/assert.js. Each function runs in node's frame whenever it can run
// user code or throw; one whose check runs no code and passes takes none.

// assertMod is the assert module in a Runtime.
type assertMod struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames
	e *errMod
	u *utilsMod

	assertFn, sentinel, comparisonProto, process                   js.Value
	inspect, isError, emitExperimentalWarning                      js.Value
	errorCtor, objectKeys, regexpExec, isPrototypeOf, reflectApply js.Value
	objectAssign                                                   js.Value
	cmp                                                            [3]js.Value // isDeepEqual, isDeepStrictEqual, isPartialStrictEqual
	fns                                                            map[string]js.Value
	warned                                                         bool
	async                                                          *asyncFns
}

// failOptions are an AssertionError's options as assert's functions pass them.
var failOptions = goutil.NewLiteral("actual", "expected", "message", "operator", "stackStartFn")

func loadAssert(r *js.Runtime, module js.Value) error {
	m := &assertMod{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:assert"), fns: map[string]js.Value{}}
	if _, err := builtin.Require(r, "internal/errors"); err != nil {
		return err
	}
	var err error
	if m.e, err = errModOf(r); err != nil {
		return err
	}
	take := func(dst *js.Value, id, name string) {
		if err == nil {
			var v js.Value
			v, err = exported(r, id, name)
			err = keep(dst, v, err)
		}
	}
	take(&m.inspect, "internal/util/inspect", "inspect")
	if err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/util/types"); err != nil {
		return err
	}
	take(&m.isError, "internal/util", "isError")
	take(&m.emitExperimentalWarning, "internal/util", "emitExperimentalWarning")
	if err != nil {
		return err
	}
	if m.u, err = utilsOf(r); err != nil {
		return err
	}
	tracker, err := builtin.Require(r, "internal/assert/calltracker")
	if err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/validators"); err != nil {
		return err
	}
	prims, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{
		{&m.errorCtor, "Error"}, {&m.objectKeys, "ObjectKeys"}, {&m.regexpExec, "RegExpPrototypeExec"},
		{&m.isPrototypeOf, "ObjectPrototypeIsPrototypeOf"}, {&m.reflectApply, "ReflectApply"},
		{&m.objectAssign, "ObjectAssign"},
	} {
		v, err := prims.Get(p.name)
		if err := keep(p.dst, v, err); err != nil {
			return err
		}
	}
	process, err := require.Require(r, "process")
	if err := keep(&m.process, process, err); err != nil {
		return err
	}
	sentinel, err := r.NewObject()
	if err := keep(&m.sentinel, sentinel, err); err != nil {
		return err
	}
	cmpCls, err := goutil.Class(r, "Comparison", 3, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.ThrowTypeError("Illegal constructor")
	})
	if err != nil {
		return err
	}
	proto, err := cmpCls.Get("prototype")
	if err := keep(&m.comparisonProto, proto, err); err != nil {
		return err
	}

	fn := func(name string, length int, body js.Func) js.Value {
		if err != nil {
			return js.Value{}
		}
		var v js.Value
		v, err = goutil.ScopedFunction(r, name, length, body)
		if err == nil {
			v = v.Keep()
			m.fns[name] = v
		}
		return v
	}
	asyncFn := func(name string, length int, body js.Func) js.Value {
		if err != nil {
			return js.Value{}
		}
		var v js.Value
		v, err = goutil.AsyncFunction(r, name, length, body)
		if err == nil {
			v = v.Keep()
			m.fns[name] = v
		}
		return v
	}
	deep := func(name string) js.Value {
		for i := range deeps {
			if d := &deeps[i]; d.name == name {
				return fn(name, 3, func(c js.FunctionCall) (js.Value, error) { return m.deep(c, d) })
			}
		}
		return js.Value{}
	}
	ok := fn("ok", 0, func(c js.FunctionCall) (js.Value, error) { return m.ok(c, "ok", 157) })
	m.assertFn = ok
	exports := [...]struct {
		name string
		v    js.Value
	}{
		{"fail", fn("fail", 5, m.fail)},
		{"AssertionError", m.e.cls},
		{"ok", ok},
		{"equal", fn("equal", 3, m.equal)},
		{"notEqual", fn("notEqual", 3, m.notEqual)},
		{"deepEqual", deep("deepEqual")},
		{"notDeepEqual", deep("notDeepEqual")},
		{"deepStrictEqual", deep("deepStrictEqual")},
		{"notDeepStrictEqual", deep("notDeepStrictEqual")},
		{"strictEqual", fn("strictEqual", 3, m.strictEqual)},
		{"notStrictEqual", fn("notStrictEqual", 3, m.notStrictEqual)},
		{"partialDeepStrictEqual", deep("partialDeepStrictEqual")},
		{"throws", fn("throws", 1, m.throws)},
		{"rejects", asyncFn("rejects", 1, func(c js.FunctionCall) (js.Value, error) {
			return m.rejectsLike(c, "rejects", 687, 25, 31, m.expectsError)
		})},
		{"doesNotThrow", fn("doesNotThrow", 1, m.doesNotThrow)},
		{"doesNotReject", asyncFn("doesNotReject", 1, func(c js.FunctionCall) (js.Value, error) {
			return m.rejectsLike(c, "doesNotReject", 707, 33, 39, m.expectsNoError)
		})},
		{"ifError", fn("ifError", 1, m.ifError)},
		{"match", fn("match", 3, func(c js.FunctionCall) (js.Value, error) { return m.match(c, "match", 813) })},
		{"doesNotMatch", fn("doesNotMatch", 3, func(c js.FunctionCall) (js.Value, error) {
			return m.match(c, "doesNotMatch", 824)
		})},
	}
	if err != nil {
		return err
	}
	for _, e := range exports {
		if err := ok.Set(e.name, e.v); err != nil {
			return err
		}
	}
	msg, err := r.ToValue("assert.CallTracker is deprecated.")
	if err != nil {
		return err
	}
	code, err := r.ToValue("DEP0173")
	if err != nil {
		return err
	}
	deprecated, err := util.Deprecate(r, tracker, msg, code)
	if err != nil {
		return err
	}
	if err := ok.Set("CallTracker", deprecated); err != nil {
		return err
	}
	strict := fn("strict", 0, func(c js.FunctionCall) (js.Value, error) { return m.ok(c, "strict", 835) })
	if err != nil {
		return err
	}
	overrides, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, kv := range [...][2]string{{"equal", "strictEqual"}, {"deepEqual", "deepStrictEqual"},
		{"notEqual", "notStrictEqual"}, {"notDeepEqual", "notDeepStrictEqual"}} {
		v, err := ok.Get(kv[1])
		if err != nil {
			return err
		}
		if err := overrides.Set(kv[0], v); err != nil {
			return err
		}
	}
	if _, err := r.Call(m.objectAssign, js.Value{}, strict, ok, overrides); err != nil {
		return err
	}
	if err := ok.Set("strict", strict); err != nil {
		return err
	}
	if err := strict.Set("strict", strict); err != nil {
		return err
	}
	return module.Set("exports", ok)
}

// loadStrict is assert/strict: require('assert').strict.
func loadStrict(r *js.Runtime, module js.Value) error {
	a, err := builtin.Require(r, "assert")
	if err != nil {
		return err
	}
	s, err := a.Get("strict")
	if err != nil {
		return err
	}
	return module.Set("exports", s)
}

// run runs the body of name, one of the module's functions, in its frame at line:col, called on this.
func (m *assertMod) run(name string, line, col int, this js.Value, body func(x *goutil.Run)) (js.Value, error) {
	return m.l.In(m.f, name, line, col, this, m.fns[name], func(x *goutil.Run) js.Value {
		body(x)
		return js.Value{}
	})
}

// in runs body as the module's function name, called from x's frame at line:col, its frame at
// line0:col0 until body moves it.
func (m *assertMod) in(x *goutil.Run, line, col int, name string, line0, col0 int, body func(y *goutil.Run) js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	x.At(line, col)
	v, err := m.l.In(m.f, name, line0, col0, js.Value{}, js.Value{}, body)
	x.Fail(err)
	return v
}

// throw throws v from x's call.
func (m *assertMod) throw(x *goutil.Run, v js.Value) {
	if x.Err == nil {
		x.Fail(m.r.Throw(v))
	}
}

func arg(args []js.Value, i int) js.Value {
	if i < len(args) {
		return args[i]
	}
	return js.Value{}
}

func isNaN(v js.Value) bool {
	if !v.IsNumber() {
		return false
	}
	f, err := v.ToNumber()
	return err == nil && f != f
}

func (m *assertMod) isRegExp(v js.Value) bool { return m.r.InternalClass(v) == "RegExp" }

// ok is ok(...args), or strict(...args): innerOk(fn, args.length, ...args) at line:3.
func (m *assertMod) ok(c js.FunctionCall, name string, line int) (js.Value, error) {
	if c.Argument(0).ToBoolean() && m.r.ArrayIterationIntact() {
		return js.Value{}, nil
	}
	fn := m.fns[name]
	return m.run(name, line, 3, c.This, func(x *goutil.Run) {
		args := x.Spread(line, 3, c.Arguments)
		m.u.innerOk(x, line, 3, fn, len(c.Arguments), arg(args, 0), arg(args, 1))
	})
}

// innerFail is innerFail(obj), called at line:col, obj the options literal of these values.
func (m *assertMod) innerFail(x *goutil.Run, line, col int, actual, expected, message, operator, fn js.Value) {
	obj := x.New(failOptions, actual, expected, message, operator, fn)
	m.in(x, line, col, "innerFail", 93, 11, func(y *goutil.Run) js.Value {
		msg := y.Get(93, 11, obj, "message")
		if y.InstanceOf(93, 19, msg, m.errorCtor) {
			m.throw(y, msg)
			return js.Value{}
		}
		m.throw(y, m.e.newError(y, 95, 9, obj))
		return js.Value{}
	})
}

func (m *assertMod) fail(c js.FunctionCall) (js.Value, error) {
	argsLen := len(c.Arguments)
	actual, expected, message, operator, stackStartFn := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4)
	return m.run("fail", 109, 7, c.This, func(x *goutil.Run) {
		internalMessage := false
		switch {
		case actual.IsNullish() && argsLen <= 1:
			internalMessage = true
			message = x.Str("Failed")
		case argsLen == 1:
			message, actual = actual, js.Value{}
		default:
			if !m.warned {
				m.warned = true
				x.Invoke(118, 15, m.process, "emitWarning", "process.emitWarning",
					x.Str("assert.fail() with more than one argument is deprecated. Please use assert.strictEqual() instead or only pass a message."),
					x.Str("DeprecationWarning"), x.Str("DEP0094"))
			}
			if argsLen == 2 {
				operator = x.Str("!=")
			}
		}
		if x.InstanceOf(129, 15, message, m.errorCtor) {
			m.throw(x, message)
			return
		}
		if operator.IsUndefined() {
			operator = x.Str("fail")
		}
		if !stackStartFn.ToBoolean() {
			stackStartFn = m.fns["fail"]
		}
		err := m.e.newError(x, 138, 15, x.New(failOptions, actual, expected, message, operator, stackStartFn))
		if internalMessage {
			x.Set(140, 26, err, "generatedMessage", x.Bool(true))
		}
		m.throw(x, err)
	})
}

// missingArgs throws ERR_MISSING_ARGS('actual', 'expected') at line:11.
func (m *assertMod) missingArgs(x *goutil.Run, line int) {
	x.At(line, 11)
	x.Fail(errors.MissingArgs(m.r, "actual", "expected"))
}

func (m *assertMod) equal(c js.FunctionCall) (js.Value, error) {
	return m.loose(c, "equal", 171, false)
}

func (m *assertMod) notEqual(c js.FunctionCall) (js.Value, error) {
	return m.loose(c, "notEqual", 195, true)
}

// loose is equal (not false) or notEqual (not true), whose missing arguments throw at line: ==, with
// NaN equal to NaN.
func (m *assertMod) loose(c js.FunctionCall, name string, line int, not bool) (js.Value, error) {
	actual, expected, message := c.Argument(0), c.Argument(1), c.Argument(2)
	operator := "=="
	if not {
		operator = "!="
	}
	fails := func(eq bool) bool {
		bothNaN := isNaN(actual) && isNaN(expected)
		if not {
			return eq || bothNaN
		}
		return !eq && !bothNaN
	}
	if len(c.Arguments) >= 2 && !actual.IsObject() && !expected.IsObject() {
		eq, err := m.r.Equals(actual, expected)
		if err != nil || !fails(eq) {
			return js.Value{}, err
		}
	}
	return m.run(name, line+3, 14, c.This, func(x *goutil.Run) {
		if len(c.Arguments) < 2 {
			m.missingArgs(x, line)
			return
		}
		eq := x.Do(line+3, 14, func() (js.Value, error) {
			eq, err := m.r.Equals(actual, expected)
			return m.r.Bool(eq), err
		}).ToBoolean()
		if x.Err == nil && fails(eq) {
			m.innerFail(x, line+4, 5, actual, expected, message, x.Str(operator), m.fns[name])
		}
	})
}

// strictEqual and notStrictEqual: Object.is.
func (m *assertMod) strictEqual(c js.FunctionCall) (js.Value, error) {
	return m.strict(c, "strictEqual", 314, 317, false)
}

func (m *assertMod) notStrictEqual(c js.FunctionCall) (js.Value, error) {
	return m.strict(c, "notStrictEqual", 336, 339, true)
}

func (m *assertMod) strict(c js.FunctionCall, name string, throwLine, failLine int, not bool) (js.Value, error) {
	actual, expected := c.Argument(0), c.Argument(1)
	if len(c.Arguments) >= 2 && actual.SameAs(expected) != not {
		return js.Value{}, nil
	}
	return m.run(name, throwLine, 11, c.This, func(x *goutil.Run) {
		if len(c.Arguments) < 2 {
			m.missingArgs(x, throwLine)
			return
		}
		m.innerFail(x, failLine, 5, actual, expected, c.Argument(2), x.Str(name), m.fns[name])
	})
}

// deepFn is one of the deep comparisons: its comparison (isDeepEqual, isDeepStrictEqual or
// isPartialStrictEqual), whether it fails on equal, and its lines and columns.
type deepFn struct {
	name                                             string
	mode                                             int
	not                                              bool
	throwLine, lazyLine, callLine, callCol, failLine int
}

var deeps = [...]deepFn{
	{"deepEqual", 0, false, 218, 220, 221, 8, 222},
	{"notDeepEqual", 0, true, 241, 243, 244, 7, 245},
	{"deepStrictEqual", 1, false, 266, 268, 269, 8, 270},
	{"notDeepStrictEqual", 1, true, 291, 293, 294, 7, 295},
	{"partialDeepStrictEqual", 2, false, 363, 365, 366, 8, 367},
}

func (m *assertMod) deep(c js.FunctionCall, d *deepFn) (js.Value, error) {
	actual, expected, message := c.Argument(0), c.Argument(1), c.Argument(2)
	return m.run(d.name, d.throwLine, 11, c.This, func(x *goutil.Run) {
		if d.mode == 2 {
			x.Call(361, 3, m.emitExperimentalWarning, js.Value{}, "emitExperimentalWarning", x.Str("assert.partialDeepStrictEqual"))
		}
		if x.Err != nil {
			return
		}
		if len(c.Arguments) < 2 {
			m.missingArgs(x, d.throwLine)
			return
		}
		m.lazyLoad(x, d.lazyLine, 34)
		if m.deepEqual(x, d.callLine, d.callCol, d.mode, actual, expected) == d.not && x.Err == nil {
			m.innerFail(x, d.failLine, 5, actual, expected, message, x.Str(d.name), m.fns[d.name])
		}
	})
}

// lazyLoad is if (isDeepEqual === undefined) lazyLoadComparison(), called at line:col.
func (m *assertMod) lazyLoad(x *goutil.Run, line, col int) {
	if !m.cmp[0].IsUndefined() {
		return
	}
	m.in(x, line, col, "lazyLoadComparison", 70, 22, func(y *goutil.Run) js.Value {
		mod := y.Do(70, 22, func() (js.Value, error) { return builtin.Require(m.r, "internal/util/comparisons") })
		for i, g := range [...]struct {
			name string
			col  int
		}{{"isDeepEqual", 28}, {"isDeepStrictEqual", 34}, {"isPartialStrictEqual", 37}} {
			if v := y.Get(71+i, g.col, mod, g.name); y.Err == nil {
				m.cmp[i] = v.Keep()
			}
		}
		return js.Value{}
	})
}

// deepEqual is the comparison of mode called on a and b at line:col.
func (m *assertMod) deepEqual(x *goutil.Run, line, col, mode int, a, b js.Value) bool {
	fn := m.cmp[mode]
	return x.Do(line, col, func() (js.Value, error) {
		if !fn.IsFunction() {
			return js.Value{}, m.r.ThrowTypeError("%s is not a function", cmpNames[mode])
		}
		eq, err := util.CallDeepEqual(m.r, fn, a, b)
		return m.r.Bool(eq), err
	}).ToBoolean()
}

var cmpNames = [...]string{"isDeepEqual", "isDeepStrictEqual", "isPartialStrictEqual"}

// comparison is new Comparison(obj, keys, actual), called at line:col: obj's values of keys, a
// string of actual's in place of each RegExp it matches.
func (m *assertMod) comparison(x *goutil.Run, line, col int, obj, keys, actual js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	x.At(line, col)
	inst, err := m.r.NewObjectWithPrototype(m.comparisonProto)
	if err != nil {
		x.Fail(err)
		return js.Value{}
	}
	err = m.f.Construct("Comparison", 379, 23, inst, func() error {
		y := &goutil.Run{L: m.l, F: m.f, Name: "Comparison", Ctor: true}
		y.Each(379, 23, elements(y, keys), func(key js.Value) bool {
			in := y.Do(380, 15, func() (js.Value, error) {
				in, err := obj.Has(key)
				return m.r.Bool(in), err
			}).ToBoolean()
			if !in {
				return y.Err == nil
			}
			if !actual.IsUndefined() && y.GetK(382, 26, actual, key).IsString() && m.isRegExp(y.GetK(383, 25, obj, key)) &&
				!y.Prim(384, 13, m.regexpExec, y.GetK(384, 36, obj, key), y.GetK(384, 49, actual, key)).IsNull() {
				y.SetK(385, 21, inst, key, y.GetK(385, 29, actual, key))
			} else {
				y.SetK(387, 21, inst, key, y.GetK(387, 26, obj, key))
			}
			return y.Err == nil
		})
		return y.Err
	})
	x.Fail(err)
	return inst
}

// compareExceptionKey is compareExceptionKey(actual, expected, key, message, keys, fn), called at
// line:col.
func (m *assertMod) compareExceptionKey(x *goutil.Run, line, col int, actual, expected, key, message, keys, fn js.Value) {
	m.in(x, line, col, "compareExceptionKey", 395, 13, func(y *goutil.Run) js.Value {
		in := y.Do(395, 13, func() (js.Value, error) {
			in, err := actual.Has(key)
			return m.r.Bool(in), err
		}).ToBoolean()
		if y.Err != nil || in && m.deepEqual(y, 395, 28, 1, y.GetK(395, 52, actual, key), y.GetK(395, 67, expected, key)) {
			return js.Value{}
		}
		if y.Err != nil {
			return js.Value{}
		}
		if !message.ToBoolean() {
			a := m.comparison(y, 398, 17, actual, keys, js.Value{})
			b := m.comparison(y, 399, 17, expected, keys, actual)
			err := m.e.newError(y, 401, 19, y.New(failOptions, a, b, js.Value{}, y.Str("deepStrictEqual"), fn))
			y.Set(407, 18, err, "actual", actual)
			y.Set(408, 20, err, "expected", expected)
			y.Set(409, 20, err, "operator", y.Get(409, 25, fn, "name"))
			m.throw(y, err)
			return js.Value{}
		}
		m.innerFail(y, 412, 5, actual, expected, message, y.Get(416, 20, fn, "name"), fn)
		return js.Value{}
	})
}

// expectedException is expectedException(actual, expected, message, fn), called at line:col.
func (m *assertMod) expectedException(x *goutil.Run, line, col int, actual, expected, message, fn js.Value) {
	m.in(x, line, col, "expectedException", 428, 9, func(y *goutil.Run) js.Value {
		generated, throwError := false, false
		switch {
		case !expected.IsFunction():
			switch {
			case m.isRegExp(expected):
				str := y.Prim(429, 19, m.e.stringFn, actual)
				if !y.Prim(430, 11, m.regexpExec, expected, str).IsNull() || y.Err != nil {
					return js.Value{}
				}
				if !message.ToBoolean() {
					generated = true
					message = text(nil).s("The input did not match the regular expression ").v(m.inspectV(y, 436, 22, expected)).
						s(". Input:\n\n").v(m.inspectV(y, 436, 54, str)).s("\n").value(y)
				}
				throwError = true
			case !isObject(actual):
				err := m.e.newError(y, 441, 19, y.New(failOptions, actual, expected, message, y.Str("deepStrictEqual"), fn))
				y.Set(448, 20, err, "operator", y.Get(448, 25, fn, "name"))
				m.throw(y, err)
				return js.Value{}
			default:
				keys := y.Prim(452, 20, m.objectKeys, expected)
				if y.InstanceOf(455, 20, expected, m.errorCtor) {
					y.Push(456, 9, keys, y.Str("name"), y.Str("message"))
				} else if n, err := keys.Length(); y.Err == nil && err == nil && n == 0 {
					y.At(458, 15)
					y.Fail(errors.ArgValue(m.r, "error", expected, "may not be an empty object"))
				}
				m.lazyLoad(y, 461, 38)
				y.Each(462, 25, elements(y, keys), func(key js.Value) bool {
					if y.GetK(463, 26, actual, key).IsString() && m.isRegExp(y.GetK(464, 30, expected, key)) &&
						!y.Prim(465, 13, m.regexpExec, y.GetK(465, 41, expected, key), y.GetK(465, 54, actual, key)).IsNull() {
						return y.Err == nil
					}
					m.compareExceptionKey(y, 468, 9, actual, expected, key, message, keys, fn)
					return y.Err == nil
				})
				return js.Value{}
			}
		case !y.Get(474, 23, expected, "prototype").IsUndefined() && y.InstanceOf(474, 57, actual, expected):
			return js.Value{}
		case y.Err != nil:
			return js.Value{}
		case y.Prim(476, 14, m.isPrototypeOf, m.errorCtor, expected).ToBoolean():
			if !message.ToBoolean() {
				generated = true
				msg := text(nil).s(`The error is expected to be an instance of "`).
					u(stringOf(y, 480, 22, m.e.stringFn, y.Get(480, 22, expected, "name"))).s(`". Received `)
				if y.Call(481, 11, m.isError, js.Value{}, "isError", actual).ToBoolean() {
					var name js.Value
					if ctor := y.Get(482, 30, actual, "constructor"); !ctor.IsNullish() {
						name = y.Get(482, 41, ctor, "name")
					}
					if !name.ToBoolean() {
						name = y.Get(483, 29, actual, "name")
					}
					if y.Get(484, 22, expected, "name").StrictEquals(name) {
						msg = msg.s("an error with identical name but a different prototype.")
					} else {
						msg = msg.s(`"`).u(stringOf(y, 487, 26, m.e.stringFn, name)).s(`"`)
					}
					if y.Get(489, 20, actual, "message").ToBoolean() {
						msg = msg.s("\n\nError message:\n\n").u(stringOf(y, 490, 54, m.e.stringFn, y.Get(490, 54, actual, "message")))
					}
				} else {
					msg = msg.s(`"`).v(m.inspectV(y, 493, 24, actual, y.Object("depth", y.Number(-1)))).s(`"`)
				}
				message = msg.value(y)
			}
			throwError = true
		default:
			res := y.Prim(499, 17, m.reflectApply, expected, y.Object(), y.Array(actual))
			if y.Err != nil || res.StrictEquals(m.r.Bool(true)) {
				return js.Value{}
			}
			if !message.ToBoolean() {
				generated = true
				msg := text(nil).s("The ")
				if y.Get(503, 31, expected, "name").ToBoolean() {
					msg = msg.s(`"`).u(stringOf(y, 503, 51, m.e.stringFn, y.Get(503, 51, expected, "name"))).s(`" `)
				}
				msg = msg.s(`validation function is expected to return "true". Received `).v(m.inspectV(y, 505, 32, res))
				if y.Call(507, 13, m.isError, js.Value{}, "isError", actual).ToBoolean() {
					msg = msg.s("\n\nCaught error:\n\n").u(stringOf(y, 508, 46, m.e.stringFn, actual))
				}
				message = msg.value(y)
			}
			throwError = true
		}
		if throwError {
			op := y.Get(520, 20, fn, "name")
			err := m.e.newError(y, 516, 17, y.New(failOptions, actual, expected, message, op, fn))
			y.Set(523, 26, err, "generatedMessage", y.Bool(generated))
			m.throw(y, err)
		}
		return js.Value{}
	})
}

// inspectV is inspect(v, ...opts) called at line:col.
func (m *assertMod) inspectV(x *goutil.Run, line, col int, v js.Value, opts ...js.Value) js.Value {
	return x.Call(line, col, m.inspect, js.Value{}, "inspect", append([]js.Value{v}, opts...)...)
}

// getActual is getActual(fn), called at line:col: what fn throws, the sentinel when it returns.
func (m *assertMod) getActual(x *goutil.Run, line, col int, fn js.Value) js.Value {
	return m.in(x, line, col, "getActual", 529, 3, func(y *goutil.Run) js.Value {
		y.Do(529, 3, func() (js.Value, error) { return util.Validate(m.r, util.ValidateFunction, fn, y.Str("fn")) })
		if y.Err != nil {
			return js.Value{}
		}
		y.At(531, 5)
		if _, err := m.r.Call(fn, js.Value{}); err != nil {
			if ex, ok := err.(*js.Exception); ok {
				return ex.Value()
			}
			y.Fail(err)
			return js.Value{}
		}
		return m.sentinel
	})
}

// expectsError is expectsError(stackStartFn, actual, ...args), called at line:col.
func (m *assertMod) expectsError(x *goutil.Run, line, col int, fn, actual js.Value, args []js.Value) {
	argc := 2 + len(args)
	expectedErr, message := arg(args, 0), arg(args, 1)
	m.in(x, line, col, "expectsError", 574, 3, func(y *goutil.Run) js.Value {
		r := m.r
		switch {
		case expectedErr.IsString():
			if argc == 4 {
				y.At(576, 13)
				y.Fail(errors.ArgType(r, "error", []string{"Object", "Error", "Function", "RegExp"}, expectedErr))
				return js.Value{}
			}
			if isObject(actual) {
				if y.Get(581, 18, actual, "message").StrictEquals(expectedErr) {
					s := stringOf(y, 584, 40, m.e.stringFn, y.Get(584, 40, actual, "message"))
					m.ambiguous(y, 582, 15, text(nil).s(`The error message "`).u(s).s(`" is identical to the message.`))
					return js.Value{}
				}
			} else if actual.StrictEquals(expectedErr) {
				s := stringOf(y, 590, 23, m.e.stringFn, actual)
				m.ambiguous(y, 588, 13, text(nil).s(`The error "`).u(s).s(`" is identical to the message.`))
				return js.Value{}
			}
			message, expectedErr = expectedErr, js.Value{}
		case !expectedErr.IsNullish() && expectedErr.TypeOf() != "object" && !expectedErr.IsFunction():
			y.At(598, 11)
			y.Fail(errors.ArgType(r, "error", []string{"Object", "Error", "Function", "RegExp"}, expectedErr))
			return js.Value{}
		}
		if y.Err != nil {
			return js.Value{}
		}
		if actual.SameAs(m.sentinel) {
			details := text(nil)
			if !expectedErr.IsNullish() && y.Get(605, 14, expectedErr, "name").ToBoolean() {
				details = details.s(" (").u(stringOf(y, 606, 29, m.e.stringFn, y.Get(606, 29, expectedErr, "name"))).s(")")
			}
			if message.ToBoolean() {
				details = details.s(": ").u(stringOf(y, 608, 31, m.e.stringFn, message))
			} else {
				details = details.s(".")
			}
			fnType := "exception"
			if fn.SameAs(y.Get(609, 44, m.assertFn, "rejects")) {
				fnType = "rejection"
			}
			op := y.Get(613, 30, fn, "name")
			msg := text(nil).s("Missing expected ").s(fnType).u(details).value(y)
			m.innerFail(y, 610, 5, js.Value{}, expectedErr, msg, op, fn)
			return js.Value{}
		}
		if !expectedErr.ToBoolean() {
			return js.Value{}
		}
		m.expectedException(y, 622, 3, actual, expectedErr, message, fn)
		return js.Value{}
	})
}

// ambiguous throws ERR_AMBIGUOUS_ARGUMENT('error/message', reason) at line:col.
func (m *assertMod) ambiguous(x *goutil.Run, line, col int, reason text) {
	v := reason.value(x)
	if x.Err != nil {
		return
	}
	x.At(line, col)
	x.Fail(errors.ThrowNew(m.r, "", "ERR_AMBIGUOUS_ARGUMENT", "error/message", v))
}

// hasMatchingError is hasMatchingError(actual, expected), called at line:col.
func (m *assertMod) hasMatchingError(x *goutil.Run, line, col int, actual, expected js.Value) bool {
	return m.in(x, line, col, "hasMatchingError", 627, 9, func(y *goutil.Run) js.Value {
		if !expected.IsFunction() {
			if m.isRegExp(expected) {
				str := y.Prim(628, 19, m.e.stringFn, actual)
				return y.Bool(!y.Prim(629, 14, m.regexpExec, expected, str).IsNull())
			}
			y.At(631, 11)
			y.Fail(errors.ArgType(m.r, "expected", []string{"Function", "RegExp"}, expected))
			return js.Value{}
		}
		if !y.Get(636, 16, expected, "prototype").IsUndefined() && y.InstanceOf(636, 50, actual, expected) {
			return y.Bool(true)
		}
		if y.Err != nil || y.Prim(639, 7, m.isPrototypeOf, m.errorCtor, expected).ToBoolean() {
			return y.Bool(false)
		}
		return y.Bool(y.Prim(642, 10, m.reflectApply, expected, y.Object(), y.Array(actual)).StrictEquals(m.r.Bool(true)))
	}).ToBoolean()
}

// expectsNoError is expectsNoError(stackStartFn, actual, ...args), called at line:col.
func (m *assertMod) expectsNoError(x *goutil.Run, line, col int, fn, actual js.Value, args []js.Value) {
	if x.Err != nil || actual.SameAs(m.sentinel) {
		return
	}
	expectedErr, message := arg(args, 0), arg(args, 1)
	m.in(x, line, col, "expectsNoError", 649, 3, func(y *goutil.Run) js.Value {
		if expectedErr.IsString() {
			message, expectedErr = expectedErr, js.Value{}
		}
		if expectedErr.ToBoolean() && !m.hasMatchingError(y, 654, 17, actual, expectedErr) {
			if y.Err == nil {
				m.throw(y, actual)
			}
			return js.Value{}
		}
		details := text(nil).s(".")
		if message.ToBoolean() {
			details = text(nil).s(": ").u(stringOf(y, 655, 36, m.e.stringFn, message))
		}
		fnType := "exception"
		if fn.SameAs(y.Get(656, 44, m.assertFn, "doesNotReject")) {
			fnType = "rejection"
		}
		op := y.Get(661, 30, fn, "name")
		var am js.Value
		if !actual.IsNullish() {
			am = y.Get(663, 42, actual, "message")
		}
		msg := text(nil).s("Got unwanted ").s(fnType).u(details).s("\nActual message: \"").
			u(stringOf(y, 663, 42, m.e.stringFn, am)).s(`"`).value(y)
		m.innerFail(y, 658, 5, actual, expectedErr, msg, op, fn)
		return js.Value{}
	})
}

func (m *assertMod) throws(c js.FunctionCall) (js.Value, error) {
	return m.run("throws", 677, 24, c.This, func(x *goutil.Run) {
		actual := m.getActual(x, 677, 24, c.Argument(0))
		m.expectsError(x, 677, 3, m.fns["throws"], actual, x.Spread(677, 3, rest(c)))
	})
}

func (m *assertMod) doesNotThrow(c js.FunctionCall) (js.Value, error) {
	return m.run("doesNotThrow", 697, 32, c.This, func(x *goutil.Run) {
		actual := m.getActual(x, 697, 32, c.Argument(0))
		m.expectsNoError(x, 697, 3, m.fns["doesNotThrow"], actual, x.Spread(697, 3, rest(c)))
	})
}

// rest is a function's ...args after its first parameter.
func rest(c js.FunctionCall) []js.Value {
	if len(c.Arguments) > 1 {
		return c.Arguments[1:]
	}
	return nil
}

func (m *assertMod) ifError(c js.FunctionCall) (js.Value, error) {
	err := c.Argument(0)
	if err.IsNullish() {
		return js.Value{}, nil
	}
	return m.run("ifError", 718, 47, c.This, func(x *goutil.Run) {
		message := x.Str("ifError got unwanted exception: ")
		if err.TypeOf() == "object" && x.Get(718, 47, err, "message").IsString() {
			em := x.Get(719, 15, err, "message")
			if goutil.IsNumber(x.Get(719, 23, em, "length"), 0) && x.Get(719, 43, err, "constructor").ToBoolean() {
				message = x.Add(720, 17, message, x.Get(720, 36, x.Get(720, 24, err, "constructor"), "name"))
			} else {
				message = x.Add(722, 17, message, x.Get(722, 24, err, "message"))
			}
		} else {
			message = text(units(message)).v(m.inspectV(x, 725, 18, err)).value(x)
		}
		newErr := m.e.newError(x, 728, 11, x.New(failOptions, err, x.Null(), message, x.Str("ifError"), m.fns["ifError"]))
		origStack := x.Get(737, 27, err, "stack")
		if x.Err != nil {
			return
		}
		if origStack.IsString() {
			os := units(origStack)
			if at := indexOf(os, lit("\n    at")); at != -1 {
				originalFrames := split(os[at+1:], '\n')
				newFrames := split(stringOf(x, 750, 53, m.e.stringFn, x.Get(750, 53, newErr, "stack")), '\n')
				items := make([]js.Value, len(originalFrames))
				for i, f := range originalFrames {
					items[i] = text(f).value(x)
				}
				x.Each(751, 32, items, func(item js.Value) bool {
					if !item.IsString() {
						return true
					}
					f := units(item)
					for pos, nf := range newFrames {
						if same(nf, f) {
							newFrames = newFrames[:pos]
							return false
						}
					}
					return true
				})
				x.Set(762, 22, newErr, "stack", text(join(newFrames)).s("\n").lines(originalFrames).value(x))
			}
		}
		m.throw(x, newErr)
	})
}

// indexOf is StringPrototypeIndexOf(s, sub).
func indexOf(s, sub []uint16) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if same(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

// match is match (the input must match) or doesNotMatch: internalMatch(string, regexp, message, fn),
// called at line:3.
func (m *assertMod) match(c js.FunctionCall, name string, line int) (js.Value, error) {
	str, regexp, message := c.Argument(0), c.Argument(1), c.Argument(2)
	fn := m.fns[name]
	return m.run(name, line, 3, c.This, func(x *goutil.Run) {
		m.in(x, line, 3, "internalMatch", 771, 8, func(y *goutil.Run) js.Value {
			if !m.isRegExp(regexp) {
				y.At(772, 11)
				y.Fail(errors.ArgType(m.r, "regexp", []string{"RegExp"}, regexp))
				return js.Value{}
			}
			match := fn.SameAs(y.Get(776, 31, m.assertFn, "match"))
			if y.Err != nil || str.IsString() && !y.Prim(778, 7, m.regexpExec, regexp, str).IsNull() == match {
				return js.Value{}
			}
			if y.Err != nil {
				return js.Value{}
			}
			if y.InstanceOf(779, 17, message, m.errorCtor) {
				m.throw(y, message)
				return js.Value{}
			}
			generated := !message.ToBoolean()
			if generated {
				if !str.IsString() {
					message = text(nil).s(`The "string" argument must be of type string. Received type `).s(str.TypeOf()).s(" (").
						v(m.inspectV(y, 788, 30, str)).s(")").value(y)
				} else {
					prefix := "The input was expected to not match the regular expression "
					if match {
						prefix = "The input did not match the regular expression "
					}
					message = text(nil).s(prefix).v(m.inspectV(y, 792, 14, regexp)).s(". Input:\n\n").
						v(m.inspectV(y, 792, 44, str)).s("\n").value(y)
				}
			}
			op := y.Get(797, 20, fn, "name")
			err := m.e.newError(y, 793, 17, y.New(failOptions, str, regexp, message, op, fn))
			y.Set(800, 26, err, "generatedMessage", y.Bool(generated))
			m.throw(y, err)
			return js.Value{}
		})
	})
}

// The async functions: a call's agen state holds its rest arguments; each await goes on in a Go
// continuation run in the function's frame at the await (modules/asyncfn.go's pattern), with the
// function as callee so that captureStackTrace(err, rejects) cuts there.

const (
	acCont   = agen.MFields + iota // the key in asyncFns.conts of what goes on after the await
	acArgs                         // the call's rest arguments
	acFields = iota
)

type asyncFns struct {
	m     *agen.Machines
	kind  int
	conts map[int]asyncCont
	next  int
}

// asyncCont is what goes on after an await: k, in the frame at site of callee with receiver this.
type asyncCont struct {
	site         js.FrameSite
	this, callee js.Value
	k            func(ok bool, v js.Value) error
}

func (m *assertMod) asyncFns() (*asyncFns, error) {
	if m.async != nil {
		return m.async, nil
	}
	a, err := agen.Of(m.r)
	if err != nil {
		return nil, err
	}
	m.async = &asyncFns{m: a, conts: map[int]asyncCont{}}
	m.async.kind = a.Register(agen.Kind{Step: m.asyncStep})
	return m.async, nil
}

// await suspends st on v at the await at site of callee, called with this: k goes on with how v
// settled, what it throws rejecting st's promise.
func (m *assertMod) await(st, v js.Value, site js.FrameSite, this, callee js.Value, k func(ok bool, v js.Value) error) error {
	a := m.async
	a.next++
	a.conts[a.next] = asyncCont{site, this.Keep(), callee, k}
	if err := st.SetInternalFieldNumber(acCont, float64(a.next)); err != nil {
		return err
	}
	if err := m.r.AsyncFrame(st, site, this, agen.Field(st, agen.MPromise)); err != nil {
		return err
	}
	return a.m.Await(st, v, 0)
}

func (m *assertMod) asyncStep(st js.Value, _ int, ok bool, v js.Value) error {
	a := m.async
	key := agen.IntField(st, acCont)
	c := a.conts[key]
	delete(a.conts, key)
	if err := m.r.InFrameOf(c.site, c.this, c.callee, func() error { return c.k(ok, v) }); err != nil {
		return a.m.EndErr(st, err)
	}
	return nil
}

// rejectsLike is rejects (expects expectsError) or doesNotReject (expectsNoError): expects(name,
// await waitForActual(promiseFn), ...args) on line, the await at awaitCol, waitForActual at waitCol.
func (m *assertMod) rejectsLike(c js.FunctionCall, name string, line, awaitCol, waitCol int,
	expects func(x *goutil.Run, line, col int, fn, actual js.Value, args []js.Value)) (js.Value, error) {
	a, err := m.asyncFns()
	if err != nil {
		return js.Value{}, err
	}
	st, err := a.m.Async(a.kind, acFields)
	if err != nil {
		return js.Value{}, err
	}
	st = st.Keep()
	fn, this := m.fns[name], c.This
	site := m.f.Site(name, line, awaitCol)
	_, err = m.l.In(m.f, name, line, waitCol, this, fn, func(x *goutil.Run) js.Value {
		p := m.waitForActual(x, line, waitCol, c.Argument(0))
		if args := x.Array(rest(c)...); x.Err == nil {
			x.Fail(st.SetInternalField(acArgs, args))
		}
		if x.Err != nil {
			return js.Value{}
		}
		x.Fail(m.await(st, p, site, this, fn, func(ok bool, v js.Value) error {
			if !ok {
				return m.r.Throw(v)
			}
			y := &goutil.Run{L: m.l, F: m.f, Name: name}
			args := elements(y, agen.Field(st, acArgs))
			expects(y, line, 3, fn, v, y.Spread(line, 3, args))
			if y.Err != nil {
				return y.Err
			}
			return a.m.End(st, agen.Normal(js.Value{}))
		}))
		return js.Value{}
	})
	if err != nil {
		if err := a.m.EndErr(st, err); err != nil {
			return js.Value{}, err
		}
	}
	return agen.Field(st, agen.MPromise), nil
}

// waitForActual is waitForActual(promiseFn), called at line:col: the promise of the async call,
// which settles with what the promise rejects with, or the sentinel when it fulfills.
func (m *assertMod) waitForActual(x *goutil.Run, line, col int, promiseFn js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	a := m.async
	st, err := a.m.Async(a.kind, acFields)
	if err != nil {
		x.Fail(err)
		return js.Value{}
	}
	st = st.Keep()
	x.At(line, col)
	_, err = m.l.In(m.f, "waitForActual", 552, 21, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
		var result js.Value
		switch {
		case promiseFn.IsFunction():
			result = y.Call(552, 21, promiseFn, js.Value{}, "promiseFn")
			if y.Err == nil && !m.checkIsPromise(y, 554, 10, result) && y.Err == nil {
				y.At(555, 13)
				y.Fail(errors.InvalidReturnValue(m.r, "instance of Promise", "promiseFn", result))
			}
		case m.checkIsPromise(y, 558, 14, promiseFn):
			result = promiseFn
		case y.Err == nil:
			y.At(561, 11)
			y.Fail(errors.ArgType(m.r, "promiseFn", []string{"Function", "Promise"}, promiseFn))
		}
		if y.Err != nil {
			return js.Value{}
		}
		y.Fail(m.await(st, result, m.f.Site("waitForActual", 566, 5), js.Value{}, js.Value{}, func(ok bool, v js.Value) error {
			if ok {
				v = m.sentinel
			}
			return a.m.End(st, agen.Normal(v))
		}))
		return js.Value{}
	})
	if err != nil {
		if err := a.m.EndErr(st, err); err != nil {
			x.Fail(err)
			return js.Value{}
		}
	}
	return agen.Field(st, agen.MPromise)
}

// checkIsPromise is checkIsPromise(obj), called at line:col: a promise, or an object with then and
// catch methods.
func (m *assertMod) checkIsPromise(x *goutil.Run, line, col int, obj js.Value) bool {
	if obj.IsPromise() {
		return true
	}
	if !isObject(obj) || x.Err != nil {
		return false
	}
	return m.in(x, line, col, "checkIsPromise", 544, 16, func(y *goutil.Run) js.Value {
		if !y.Get(544, 16, obj, "then").IsFunction() {
			return y.Bool(false)
		}
		return y.Bool(y.Get(545, 16, obj, "catch").IsFunction())
	}).ToBoolean()
}
