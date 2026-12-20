package assert

import (
	"math"
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
	"github.com/samyfodil/warp/nodejs/util"
)

// internal/assert/assertion_error: the AssertionError class, whose messages show the two values
// inspected and diffed.

// readableOperators is kReadableOperator, in its order.
var readableOperators = [...][2]string{
	{"deepStrictEqual", "Expected values to be strictly deep-equal:"},
	{"partialDeepStrictEqual", "Expected values to be partially and strictly deep-equal:"},
	{"strictEqual", "Expected values to be strictly equal:"},
	{"strictEqualObject", `Expected "actual" to be reference-equal to "expected":`},
	{"deepEqual", "Expected values to be loosely deep-equal:"},
	{"notDeepStrictEqual", `Expected "actual" not to be strictly deep-equal to:`},
	{"notStrictEqual", `Expected "actual" to be strictly unequal to:`},
	{"notStrictEqualObject", `Expected "actual" not to be reference-equal to "expected":`},
	{"notDeepEqual", `Expected "actual" not to be loosely deep-equal to:`},
	{"notIdentical", "Values have same structure but are not reference-equal:"},
	{"notDeepEqualUnequal", "Expected values not to be loosely deep-equal:"},
}

// readable is kReadableOperator[op] for one of its keys.
func readable(op string) string {
	for _, kv := range readableOperators {
		if kv[0] == op {
			return kv[1]
		}
	}
	return ""
}

const (
	kMaxShortStringLength = 12
	kMaxLongStringLength  = 512
)

// inspectOptions is inspectValue's options literal.
var inspectOptions = goutil.NewLiteral("compact", "customInspect", "depth", "maxArrayLength", "showHidden",
	"showProxy", "sorted", "getters")

type errModKey struct{}

// errMod is internal/assert/assertion_error in a Runtime.
type errMod struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames

	cls, process                                                         js.Value
	errorCtor, captureStackTrace, defineProperty, objectAssign, getProto js.Value
	hasOwn, stringFn                                                     js.Value
	inspect, isError, limitWritable, colors                              js.Value
	myersDiff, printMyersDiff, printSimpleMyersDiff                      js.Value
	customDiff, readableObj                                              js.Value // kMethodsWithCustomMessageDiff, kReadableOperator
}

// errModOf is r's internal/assert/assertion_error, loaded on first use.
func errModOf(r *js.Runtime) (*errMod, error) {
	if m, ok := r.Data(errModKey{}).(*errMod); ok {
		return m, nil
	}
	if _, err := builtin.Require(r, "internal/assert/assertion_error"); err != nil {
		return nil, err
	}
	return r.Data(errModKey{}).(*errMod), nil
}

func loadAssertionError(r *js.Runtime, module js.Value) error {
	m := &errMod{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/assert/assertion_error")}
	var err error
	take := func(dst *js.Value, id, name string) {
		if err == nil {
			var v js.Value
			v, err = exported(r, id, name)
			err = keep(dst, v, err)
		}
	}
	take(&m.isError, "internal/util", "isError")
	take(&m.inspect, "internal/util/inspect", "inspect")
	if err != nil {
		return err
	}
	colors, err := builtin.Require(r, "internal/util/colors")
	if err := keep(&m.colors, colors, err); err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/validators"); err != nil {
		return err
	}
	take(&m.limitWritable, "internal/errors", "isErrorStackTraceLimitWritable")
	take(&m.myersDiff, "internal/assert/myers_diff", "myersDiff")
	take(&m.printMyersDiff, "internal/assert/myers_diff", "printMyersDiff")
	take(&m.printSimpleMyersDiff, "internal/assert/myers_diff", "printSimpleMyersDiff")
	if err != nil {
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
		{&m.errorCtor, "Error"}, {&m.captureStackTrace, "ErrorCaptureStackTrace"},
		{&m.defineProperty, "ObjectDefineProperty"}, {&m.objectAssign, "ObjectAssign"},
		{&m.getProto, "ObjectGetPrototypeOf"}, {&m.hasOwn, "ObjectPrototypeHasOwnProperty"},
		{&m.stringFn, "String"},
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
	ro, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, kv := range readableOperators {
		if err := ro.Set(kv[0], kv[1]); err != nil {
			return err
		}
	}
	m.readableObj = ro.Keep()
	cd, err := r.NewArray(m.l.Key("deepStrictEqual"), m.l.Key("strictEqual"), m.l.Key("partialDeepStrictEqual"))
	if err := keep(&m.customDiff, cd, err); err != nil {
		return err
	}
	cls, err := goutil.Subclass(r, "AssertionError", 1, m.errorCtor, r.NewScopedFunction, m.construct)
	if err := keep(&m.cls, cls, err); err != nil {
		return err
	}
	proto, err := cls.Get("prototype")
	if err != nil {
		return err
	}
	toString, err := r.NewScopedMethod("toString", 0, m.toString)
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty("toString", toString, true, false, true); err != nil {
		return err
	}
	custom, err := m.inspect.Get("custom")
	if err != nil {
		return err
	}
	inspectFn, err := r.NewScopedMethod("[nodejs.util.inspect.custom]", 2, m.inspectCustom)
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty(custom, inspectFn, true, false, true); err != nil {
		return err
	}
	r.SetData(errModKey{}, m)
	return module.Set("exports", cls)
}

// in runs body as node's function name, called from x's frame at line:col, its own frame at
// line0:col0 until body moves it.
func (m *errMod) in(x *goutil.Run, line, col int, name string, line0, col0 int, body func(y *goutil.Run) js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	x.At(line, col)
	v, err := m.l.In(m.f, name, line0, col0, js.Value{}, js.Value{}, body)
	x.Fail(err)
	return v
}

// newError is new AssertionError(options), from x's frame at line:col.
func (m *errMod) newError(x *goutil.Run, line, col int, options js.Value) js.Value {
	return x.Construct(line, col, m.cls, options)
}

// writable is isErrorStackTraceLimitWritable(), called at line:col.
func (m *errMod) writable(x *goutil.Run, line, col int) bool {
	return x.Call(line, col, m.limitWritable, js.Value{}, "isErrorStackTraceLimitWritable").ToBoolean()
}

// color is colors[name], which refresh set.
func (m *errMod) color(name string) []uint16 {
	v, err := m.colors.Get(name)
	if err != nil || !v.IsString() {
		return nil
	}
	return units(v)
}

func (m *errMod) hasColors() bool {
	v, err := m.colors.Get("hasColors")
	return err == nil && v.ToBoolean()
}

// copyError is copyError(source), called at line:col.
func (m *errMod) copyError(x *goutil.Run, line, col int, source js.Value) js.Value {
	return m.in(x, line, col, "copyError", 49, 18, func(y *goutil.Run) js.Value {
		r := m.r
		proto := y.Prim(49, 18, m.getProto, source)
		obj := y.Do(48, 18, func() (js.Value, error) { return r.NewObjectWithPrototype(proto) })
		target := y.Prim(48, 18, m.objectAssign, obj, source)
		msg := y.Get(54, 19, source, "message")
		y.Prim(52, 3, m.defineProperty, target, y.Str("message"), m.valueDesc(y, msg))
		if y.Prim(56, 7, m.hasOwn, source, y.Str("cause")).ToBoolean() {
			cause := y.Get(57, 11, source, "cause")
			if y.Call(59, 9, m.isError, js.Value{}, "isError", cause).ToBoolean() {
				cause = m.copyError(y, 60, 15, cause)
			}
			y.Prim(63, 5, m.defineProperty, target, y.Str("cause"), m.valueDesc(y, cause))
		}
		return target
	})
}

// valueDesc is the descriptor { __proto__: null, value: v }.
func (m *errMod) valueDesc(x *goutil.Run, v js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	d, err := m.r.NewObjectWithPrototype(x.Null())
	if err == nil {
		err = d.Set("value", v)
	}
	x.Fail(err)
	return d
}

// inspectValue is inspectValue(val), called at line:col.
func (m *errMod) inspectValue(x *goutil.Run, line, col int, val js.Value) []uint16 {
	return units(m.in(x, line, col, "inspectValue", 71, 10, func(y *goutil.Run) js.Value {
		f, t := y.Bool(false), y.Bool(true)
		opts := y.New(inspectOptions, f, f, y.Number(1000), y.Number(math.Inf(1)), f, f, t, t)
		return y.Call(71, 10, m.inspect, js.Value{}, "inspect", val, opts)
	}))
}

// checkOperator is checkOperator(actual, expected, operator).
func checkOperator(actual, expected js.Value, operator string) string {
	if operator == "strictEqual" && (isObject(actual) && isObject(expected) || actual.IsFunction() && expected.IsFunction()) {
		return "strictEqualObject"
	}
	return operator
}

// simpleDiff is what getSimpleDiff returns: its message, and its header when it has one.
type simpleDiff struct {
	message, header []uint16
	hasHeader       bool
}

// getSimpleDiff is getSimpleDiff(originalActual, actual, originalExpected, expected), called at
// line:col.
func (m *errMod) getSimpleDiff(x *goutil.Run, line, col int, origActual js.Value, actual []uint16, origExpected js.Value, expected []uint16) simpleDiff {
	var d simpleDiff
	m.in(x, line, col, "getSimpleDiff", 170, 10, func(y *goutil.Run) js.Value {
		n := len(actual) + len(expected)
		if origActual.IsString() {
			n -= 2
		}
		if origExpected.IsString() {
			n -= 2
		}
		if n <= kMaxShortStringLength && (!goutil.IsNumber(origActual, 0) || !goutil.IsNumber(origExpected, 0)) {
			d = simpleDiff{message: text(nil).u(actual).s(" !== ").u(expected), hasHeader: true}
			return js.Value{}
		}
		if origActual.IsString() && origExpected.IsString() && m.hasColors() {
			d = m.coloredMyersDiff(y, actual, expected)
			return js.Value{}
		}
		d.message = m.stackedDiff(y, actual, expected)
		return js.Value{}
	})
	return d
}

// coloredMyersDiff is getColoredMyersDiff(actual, expected), called at 167:12.
func (m *errMod) coloredMyersDiff(x *goutil.Run, actual, expected []uint16) simpleDiff {
	header := text(nil).u(m.color("green")).s("actual").u(m.color("white")).s(" ").u(m.color("red")).
		s("expected").u(m.color("white"))
	var msg []uint16
	m.in(x, 167, 12, "getColoredMyersDiff", 111, 16, func(y *goutil.Run) js.Value {
		chars := func(u []uint16) js.Value {
			items := make([]js.Value, len(u))
			for i := range u {
				items[i] = text(u[i : i+1]).value(y)
			}
			return y.Array(items...)
		}
		a, e := chars(actual), chars(expected)
		diff := y.Call(111, 16, m.myersDiff, js.Value{}, "myersDiff", a, e)
		msg = units(y.Call(112, 17, m.printSimpleMyersDiff, js.Value{}, "printSimpleMyersDiff", diff))
		return js.Value{}
	})
	return simpleDiff{message: msg, header: header, hasHeader: true}
}

// stackedDiff is getStackedDiff(actual, expected), called at 170:10: both strings.
func (m *errMod) stackedDiff(x *goutil.Run, actual, expected []uint16) []uint16 {
	msg := text(nil).s("\n").u(m.color("green")).s("+").u(m.color("white")).s(" ").u(actual).s("\n").
		u(m.color("red")).s("- ").u(m.color("white")).u(expected)
	m.in(x, 170, 10, "getStackedDiff", 126, 37, func(y *goutil.Run) js.Value {
		n := len(actual) + len(expected)
		stderr := y.Get(126, 37, m.process, "stderr")
		max := y.Number(80)
		if y.Get(126, 44, stderr, "isTTY").ToBoolean() {
			stderr = y.Get(126, 60, m.process, "stderr")
			max = y.Get(126, 67, stderr, "columns")
		}
		if !y.Le(127, 59, y.Number(float64(n)), max) {
			return js.Value{}
		}
		idx := -1
		for i := range actual {
			if i >= len(expected) || actual[i] != expected[i] {
				if i >= 3 {
					idx = i
				}
				break
			}
		}
		if idx != -1 {
			msg = text(msg).s("\n")
			for range idx + 2 {
				msg = append(msg, ' ')
			}
			msg = text(msg).s("^")
		}
		return js.Value{}
	})
	return msg
}

// createErrDiff is createErrDiff(actual, expected, operator, customMessage), called at line:col.
func (m *errMod) createErrDiff(x *goutil.Run, line, col int, actual, expected js.Value, operator string, customMessage js.Value) js.Value {
	return m.in(x, line, col, "createErrDiff", 186, 27, func(y *goutil.Run) js.Value {
		operator := checkOperator(actual, expected, operator)
		skipped := false
		var message []uint16
		ia := m.inspectValue(y, 186, 27, actual)
		ie := m.inspectValue(y, 187, 29, expected)
		if y.Err != nil {
			return js.Value{}
		}
		sa, se := split(ia, '\n'), split(ie, '\n')
		header := text(nil).u(m.color("green")).s("+ actual").u(m.color("white")).s(" ").u(m.color("red")).
			s("- expected").u(m.color("white"))
		switch {
		case len(sa) <= 1 && len(se) <= 1 && (!isObject(actual) || !isObject(expected)):
			d := m.getSimpleDiff(y, 194, 24, actual, sa[0], expected, se[0])
			message = d.message
			if d.hasHeader {
				header = d.header
			}
		case same(ia, ie):
			operator = "notIdentical"
			if len(sa) > 50 {
				message = text(nil).lines(sa[:50]).s("\n...}")
				skipped = true
			} else {
				message = ia
			}
			header = nil
		default:
			toArray := func(ls [][]uint16) js.Value {
				items := make([]js.Value, len(ls))
				for i, l := range ls {
					items[i] = text(l).value(y)
				}
				return y.Array(items...)
			}
			check := !actual.IsNullish() && actual.TypeOf() == "object"
			diff := y.Call(214, 18, m.myersDiff, js.Value{}, "myersDiff", toArray(sa), toArray(se), y.Bool(check))
			res := y.Call(216, 30, m.printMyersDiff, js.Value{}, "printMyersDiff", diff, y.Str(operator))
			message = units(y.Get(217, 32, res, "message"))
			if operator == "partialDeepStrictEqual" {
				header = text(nil).u(m.color("gray"))
				if !m.hasColors() {
					header = text(header).s("+ ")
				}
				header = text(header).s("actual").u(m.color("white")).s(" ").u(m.color("red")).s("- expected").
					u(m.color("white"))
			}
			if y.Get(223, 26, res, "skipped").ToBoolean() {
				skipped = true
			}
		}
		var head []uint16
		if customMessage.ToBoolean() {
			head = stringOf(y, 228, 28, m.stringFn, customMessage)
		} else {
			head = lit(readable(operator))
		}
		out := text(head).s("\n").u(header)
		if skipped {
			out = out.s("\n... Skipped lines")
		}
		return out.s("\n").u(message).s("\n").value(y)
	})
}

// addEllipsis is addEllipsis(s).
func addEllipsis(s []uint16) []uint16 {
	if ls := split(s, '\n'); len(ls) > 10 {
		return text(nil).lines(ls[:10]).s("\n...")
	}
	if len(s) > kMaxLongStringLength {
		return text(nil).u(s[kMaxLongStringLength:]).s("...")
	}
	return s
}

// truncated is s cut to n units with "..." when longer than limit.
func truncated(s []uint16, limit, n int) []uint16 {
	if len(s) > limit {
		return text(nil).u(s[:n]).s("...")
	}
	return s
}

// construct is AssertionError's constructor, for new.target c.NewTarget.
func (m *errMod) construct(c js.FunctionCall) (js.Value, error) {
	const name = "AssertionError"
	x := &goutil.Run{L: m.l, F: m.f, Name: name, Ctor: true}
	var this js.Value
	err := m.f.Construct(name, 247, 5, js.Value{}, func() error {
		this = m.init(x, c.NewTarget, c.Argument(0))
		return x.Err
	})
	return this, err
}

func (m *errMod) init(x *goutil.Run, nt, options js.Value) js.Value {
	r := m.r
	x.Do(247, 5, func() (js.Value, error) { return util.Validate(r, util.ValidateObject, options, x.Str("options")) })
	message := x.Get(249, 7, options, "message")
	operator := x.Get(250, 7, options, "operator")
	stackStartFn := x.Get(251, 7, options, "stackStartFn")
	details := x.Get(252, 7, options, "details")
	stackStartFunction := x.Get(254, 7, options, "stackStartFunction")
	actual := x.Get(257, 7, options, "actual")
	expected := x.Get(258, 7, options, "expected")
	limit := x.Get(261, 25, m.errorCtor, "stackTraceLimit")
	if m.writable(x, 262, 9) {
		x.Set(262, 65, m.errorCtor, "stackTraceLimit", x.Number(0))
	}
	super := func(line int, msg js.Value) js.Value {
		return x.Do(line, 9, func() (js.Value, error) { return r.Construct(m.errorCtor, nt, msg) })
	}
	customDiff := func(line int) bool {
		return x.Invoke(line, 41, m.customDiff, "includes", "kMethodsWithCustomMessageDiff.includes", operator).ToBoolean()
	}
	var this js.Value
	switch {
	case x.Err != nil:
	case !message.IsNullish():
		if customDiff(265) {
			this = super(266, m.createErrDiff(x, 266, 15, actual, expected, operator.String(), message))
		} else {
			this = super(268, x.Prim(268, 15, m.stringFn, message))
		}
	default:
		x.Invoke(273, 14, m.colors, "refresh", "colors.refresh")
		if isObject(actual) && isObject(expected) && m.has(x, 279, 19, actual) && x.InstanceOf(279, 39, actual, m.errorCtor) &&
			m.has(x, 280, 19, expected) && x.InstanceOf(280, 43, expected, m.errorCtor) {
			actual = m.copyError(x, 281, 18, actual)
			expected = m.copyError(x, 282, 20, expected)
		}
		switch {
		case customDiff(285):
			this = super(286, m.createErrDiff(x, 286, 15, actual, expected, operator.String(), js.Value{}))
		case goutil.Is(operator, "notDeepStrictEqual") || goutil.Is(operator, "notStrictEqual"):
			base := readable(operator.String())
			res := split(m.inspectValue(x, 292, 42, actual), '\n')
			if operator.EqualsString("notStrictEqual") && (isObject(actual) || actual.IsFunction()) {
				base = readable("notStrictEqualObject")
			}
			if len(res) > 50 {
				res[46] = text(nil).u(m.color("blue")).s("...").u(m.color("white"))
				res = res[:47]
			}
			if len(res) == 1 {
				sep := " "
				if len(res[0]) > 5 {
					sep = "\n\n"
				}
				this = super(313, text(nil).s(base).s(sep).u(res[0]).value(x))
			} else {
				this = super(315, text(nil).s(base).s("\n\n").lines(res).s("\n").value(x))
			}
		default:
			res := m.inspectValue(x, 318, 19, actual)
			other := m.inspectValue(x, 319, 21, expected)
			known := x.GetK(320, 48, m.readableObj, operator)
			if goutil.Is(operator, "notDeepEqual") && same(res, other) {
				res = truncated(text(nil).u(stringOf(x, 322, 20, m.stringFn, known)).s("\n\n").u(res), 1024, 1021)
				this = super(326, text(res).value(x))
				break
			}
			res = truncated(res, kMaxLongStringLength, 509)
			other = truncated(other, kMaxLongStringLength, 509)
			if goutil.Is(operator, "deepEqual") {
				res = text(nil).u(stringOf(x, 335, 22, m.stringFn, known)).s("\n\n").u(res).
					s("\n\nshould loosely deep-equal\n\n")
			} else {
				key := text(stringOf(x, 337, 48, m.stringFn, operator)).s("Unequal").value(x)
				newOp := x.GetK(337, 44, m.readableObj, key)
				if newOp.ToBoolean() {
					res = text(nil).u(stringOf(x, 339, 24, m.stringFn, newOp)).s("\n\n").u(res).
						s("\n\nshould not loosely deep-equal\n\n")
				} else {
					other = text(nil).s(" ").u(stringOf(x, 341, 27, m.stringFn, operator)).s(" ").u(other)
				}
			}
			this = super(344, text(res).u(other).value(x))
		}
	}
	if x.Err != nil {
		return js.Value{}
	}
	if m.writable(x, 349, 9) {
		x.Set(349, 65, m.errorCtor, "stackTraceLimit", limit)
	}
	x.Set(351, 27, this, "generatedMessage", x.Bool(!message.ToBoolean()))
	x.Do(352, 5, func() (js.Value, error) {
		return js.Value{}, this.DefineDataProperty("name", x.Str("AssertionError [ERR_ASSERTION]"), true, false, true)
	})
	x.Set(359, 15, this, "code", x.Str("ERR_ASSERTION"))
	if details.ToBoolean() {
		x.Set(361, 19, this, "actual", js.Value{})
		x.Set(362, 21, this, "expected", js.Value{})
		x.Set(363, 21, this, "operator", js.Value{})
		// this['message ' + i] = details[i].message, and so on: the store's =, the [ of details[i],
		// the property read.
		fields := [...]struct {
			key, prop             string
			line, set, elem, read int
		}{
			{"message ", "message", 365, 30, 39, 43}, {"actual ", "actual", 366, 29, 38, 42},
			{"expected ", "expected", 367, 31, 40, 44}, {"operator ", "operator", 368, 31, 40, 44},
			{"stack trace ", "stack", 369, 34, 43, 47},
		}
		for i := 0; x.Err == nil; i++ {
			n := x.Get(364, 35, details, "length")
			if !x.Lt(364, 25, x.Number(float64(i)), n) {
				break
			}
			for _, f := range fields {
				d := x.GetK(f.line, f.elem, details, x.Number(float64(i)))
				v := x.Get(f.line, f.read, d, f.prop)
				x.SetK(f.line, f.set, this, x.Text(f.key+strconv.Itoa(i)), v)
			}
		}
	} else {
		x.Set(372, 19, this, "actual", actual)
		x.Set(373, 21, this, "expected", expected)
		x.Set(374, 21, this, "operator", operator)
	}
	start := stackStartFn
	if !start.ToBoolean() {
		start = stackStartFunction
	}
	x.Prim(376, 5, m.captureStackTrace, this, start)
	x.Get(378, 10, this, "stack")
	x.Set(380, 15, this, "name", x.Str("AssertionError"))
	return this
}

// has is 'stack' in o, at line:col.
func (m *errMod) has(x *goutil.Run, line, col int, o js.Value) bool {
	return x.Do(line, col, func() (js.Value, error) {
		in, err := o.Has("stack")
		return m.r.Bool(in), err
	}).ToBoolean()
}

// toString is AssertionError.prototype.toString.
func (m *errMod) toString(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "toString", 384, 20, c.This, js.Value{}, func(y *goutil.Run) js.Value {
		name := stringOf(y, 384, 20, m.stringFn, y.Get(384, 20, c.This, "name"))
		code := stringOf(y, 384, 34, m.stringFn, y.Get(384, 34, c.This, "code"))
		msg := stringOf(y, 384, 49, m.stringFn, y.Get(384, 49, c.This, "message"))
		return text(name).s(" [").u(code).s("]: ").u(msg).value(y)
	})
}

// inspectCustom is AssertionError.prototype[inspect.custom](recurseTimes, ctx): the error inspected
// to depth 0, its long string values cut short.
func (m *errMod) inspectCustom(c js.FunctionCall) (js.Value, error) {
	this, ctx := c.This, c.Argument(1)
	return m.l.In(m.f, "[nodejs.util.inspect.custom]", 389, 28, this, js.Value{}, func(y *goutil.Run) js.Value {
		tmpActual := y.Get(389, 28, this, "actual")
		tmpExpected := y.Get(390, 30, this, "expected")
		if y.Get(392, 21, this, "actual").IsString() {
			s := y.Get(393, 38, this, "actual")
			y.Set(393, 19, this, "actual", text(addEllipsis(units(s))).value(y))
		}
		if y.Get(395, 21, this, "expected").IsString() {
			s := y.Get(396, 40, this, "expected")
			y.Set(396, 21, this, "expected", text(addEllipsis(units(s))).value(y))
		}
		opts := y.Do(404, 7, func() (js.Value, error) {
			o, err := m.r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			if err := o.CopyDataProperties(ctx); err != nil {
				return js.Value{}, err
			}
			if err := o.DefineDataProperty("customInspect", m.r.Bool(false), true, true, true); err != nil {
				return js.Value{}, err
			}
			return o, o.DefineDataProperty("depth", m.r.Number(0), true, true, true)
		})
		result := y.Call(403, 20, m.inspect, js.Value{}, "inspect", this, opts)
		y.Set(410, 17, this, "actual", tmpActual)
		y.Set(411, 19, this, "expected", tmpExpected)
		return result
	})
}
