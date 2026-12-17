package util

import (
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node's lib/internal/errors.js in Go: the NodeError classes of every error code, the exception
// classes, and the helpers of node's error and stack formatting, each in the frames node's JS
// shows while user code runs inside it.

func init() { builtin.RegisterInternal("internal/errors", loadErrors) }

type errorsKey struct{}

// errMessage is a code's message: a built-in code's spec, or the value E was given.
type errMessage struct {
	spec *codeSpec
	val  js.Value
}

// codeKey is an error code as E got it: its value, and the string it is when it is one.
type codeKey struct {
	val   js.Value
	str   string
	isStr bool
}

type keyedMessage struct {
	key js.Value
	msg errMessage
}

type esiteKey struct {
	name      string
	line, col int
	construct bool
}

// errMod is the module's state, one per Runtime.
type errMod struct {
	r                      *js.Runtime
	u                      *internalUtil
	exports, codes         js.Value
	kIsNodeError, kEnhance js.Value
	inspectCustom          js.Value
	bases                  [numKinds]js.Value
	aggregate, safeIter    js.Value
	hsfeMarker             js.Value
	captureFn              js.Value
	overrides              js.Value
	internalPrepare        js.Value
	notInternalFn          js.Value
	fn                     map[string]js.Value
	messages               map[string]errMessage
	otherMessages          []keyedMessage // the messages of codes that are not strings
	sites                  map[esiteKey]js.FrameSite
	getCtorT, isNodeT      *js.FunctionTemplate
	sysT                   [2][4][2]*js.FunctionTemplate
	overrideT, wrappedT    *js.FunctionTemplate
	assertFn, inspectMod   js.Value
	uv, utilMod            js.Value
	maxStack               *[2]js.Value
	// preset is the message a Go module formatted for the coded error it makes (nodeErrorMessage),
	// which the next NodeError constructor takes in place of formatting its arguments.
	preset   js.Value
	presetOn bool
}

func loadErrors(r *js.Runtime, module js.Value) error {
	m, err := errorsOf(r)
	if err != nil {
		return err
	}
	return module.Set("exports", m.exports)
}

func errorsOf(r *js.Runtime) (*errMod, error) {
	if m, ok := r.Data(errorsKey{}).(*errMod); ok {
		return m, nil
	}
	u, err := of(r)
	if err != nil {
		return nil, err
	}
	m := &errMod{r: r, u: u, fn: map[string]js.Value{}, messages: map[string]errMessage{}, sites: map[esiteKey]js.FrameSite{}}
	if err := m.init(); err != nil {
		return nil, err
	}
	r.SetData(errorsKey{}, m)
	return m, nil
}

// exportOrder is module.exports' keys in node's order.
var exportOrder = [...]string{
	"AbortError", "aggregateTwoErrors", "NodeAggregateError", "codes", "ConnResetException",
	"DNSException", "determineSpecificType", "E", "ErrnoException", "ExceptionWithHostPort",
	"fatalExceptionStackEnhancers", "formatList", "genericNodeError", "getMessage",
	"hideInternalStackFrames", "hideStackFrames", "inspectWithNoCustomRetry",
	"isErrorStackTraceLimitWritable", "isStackOverflowError", "kEnhanceStackBeforeInspector",
	"kIsNodeError", "defaultPrepareStackTrace", "setInternalPrepareStackTrace", "overrideStackTrace",
	"prepareStackTraceCallback", "ErrorPrepareStackTrace", "setArrowMessage", "SystemError",
	"uvErrmapGet", "UVException", "UVExceptionWithHostPort",
}

func (m *errMod) init() error {
	r, u := m.r, m.u
	var err error
	keep := func(v js.Value, e error) js.Value {
		if err == nil {
			err = e
		}
		return v.Keep()
	}
	for k := kError; k < kSystemError; k++ {
		m.bases[k] = keep(u.primordial(kindNames[k]))
	}
	m.aggregate = keep(u.primordial("AggregateError"))
	m.safeIter = keep(u.primordial("SafeArrayIterator"))
	m.captureFn = keep(u.primordial("ErrorCaptureStackTrace"))
	symbolFor := keep(u.primordial("SymbolFor"))
	safeWeakMap := keep(u.primordial("SafeWeakMap"))
	if err != nil {
		return err
	}
	m.inspectCustom = keep(u.call(symbolFor, u.str("nodejs.util.inspect.custom")))
	m.kIsNodeError = keep(r.NewSymbol("kIsNodeError"))
	m.kEnhance = keep(r.NewSymbol("kEnhanceStackBeforeInspector"))
	m.overrides = keep(r.New(safeWeakMap))
	m.codes = keep(r.NewObject())
	m.exports = keep(r.NewObject())
	if err != nil {
		return err
	}
	if err := m.templates(); err != nil {
		return err
	}
	errorCtor := m.bases[kError]
	m.hsfeMarker = keep(goutil.Subclass(r, "HideStackFramesError", 0, errorCtor, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return r.Construct(errorCtor, c.NewTarget, c.Arguments...)
	}))
	if err != nil {
		return err
	}
	if err := m.functions(); err != nil {
		return err
	}
	m.internalPrepare = m.fn["defaultPrepareStackTrace"]
	if err := m.exceptions(); err != nil {
		return err
	}
	for i := range codeSpecs {
		s := &codeSpecs[i]
		m.messages[s.code] = errMessage{spec: s}
		err := m.codes.SetLazyDataProperty(s.code, func() (js.Value, error) {
			others := make([]js.Value, len(s.others))
			for j, k := range s.others {
				others[j] = m.bases[k]
			}
			return m.codeClass(m.keyOf(m.str(s.code)), m.bases[s.base], others, s.hide)
		}, true)
		if err != nil {
			return err
		}
	}
	return m.exportAll()
}

// exportAll fills module.exports, in node's order.
func (m *errMod) exportAll() error {
	values := map[string]js.Value{
		"codes": m.codes, "kEnhanceStackBeforeInspector": m.kEnhance, "kIsNodeError": m.kIsNodeError,
		"overrideStackTrace": m.overrides,
	}
	for _, name := range exportOrder {
		v, ok := values[name]
		if !ok {
			v = m.fn[name]
		}
		if err := m.exports.Set(name, v); err != nil {
			return err
		}
	}
	return nil
}

// templates makes the templates of the functions the module makes per class or per call.
func (m *errMod) templates() error {
	r := m.r
	var err error
	tmpl := func(name string, length int, fn js.Func) *js.FunctionTemplate {
		if err != nil {
			return nil
		}
		var t *js.FunctionTemplate
		t, err = r.NewFunctionTemplate(name, length, fn)
		return t
	}
	m.getCtorT = tmpl("get constructor", 0, func(c js.FunctionCall) (js.Value, error) { return c.Data, nil })
	m.isNodeT = tmpl("get [kIsNodeError]", 0, func(js.FunctionCall) (js.Value, error) { return m.boolean(true), nil })
	for b, boxed := range [2]bool{false, true} {
		for i := range sysProps {
			m.sysT[b][i][0] = tmpl("get", 0, m.sysGet(i, boxed))
			m.sysT[b][i][1] = tmpl("set", 1, m.sysSet(i, boxed))
		}
	}
	m.overrideT = tmpl("", 2, m.hiddenInternalFrames)
	if err != nil {
		return err
	}
	m.wrappedT, err = r.NewConstructorTemplate("wrappedFn", 0, m.wrappedCall)
	return err
}

// site is node's frame of the function name at line:col of internal/errors.
func (m *errMod) site(name string, line, col int) js.FrameSite {
	k := esiteKey{name: name, line: line, col: col}
	s, ok := m.sites[k]
	if !ok {
		s = m.r.FrameSite(name, errorsScript, line, col)
		m.sites[k] = s
	}
	return s
}

// csite is site for the frame of a constructor new called ("new name").
func (m *errMod) csite(name string, line, col int) js.FrameSite {
	k := esiteKey{name: name, line: line, col: col, construct: true}
	s, ok := m.sites[k]
	if !ok {
		s = m.r.ConstructFrameSite(name, errorsScript, line, col)
		m.sites[k] = s
	}
	return s
}

// in runs fn in the frame of name at line:col, the function callee called on this.
func (m *errMod) in(name string, line, col int, this, callee js.Value, fn func() error) error {
	return m.r.InFrameOf(m.site(name, line, col), this, callee, fn)
}

// inNew runs fn in the frame of new name at line:col.
func (m *errMod) inNew(name string, line, col int, callee js.Value, fn func() error) error {
	return m.r.InFrameOf(m.csite(name, line, col), js.Value{}, callee, fn)
}

// to moves the running frame, name's, to line:col.
func (m *errMod) to(name string, line, col int) { m.r.MoveFrame(m.site(name, line, col)) }

// toNew is to for a constructor's frame.
func (m *errMod) toNew(name string, line, col int) { m.r.MoveFrame(m.csite(name, line, col)) }

func (m *errMod) str(s string) js.Value { return m.u.str(s) }

func (m *errMod) boolean(b bool) js.Value {
	v, _ := m.r.ToValue(b)
	return v
}

// getV is v[key] for a property read that throws on undefined and null, as JS's does.
func (m *errMod) getV(v js.Value, key string) (js.Value, error) {
	if v.IsNullish() {
		return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", v.String(), key)
	}
	return v.Get(key)
}

// require is the internal module id's exports.
func (m *errMod) require(id string, cache *js.Value) (js.Value, error) {
	if !cache.IsUndefined() {
		return *cache, nil
	}
	v, err := builtin.Require(m.r, id)
	if err != nil {
		return js.Value{}, err
	}
	*cache = v.Keep()
	return v, nil
}

// assert is internal/assert's assert(ok, message), called where the running frame is.
func (m *errMod) assert(ok bool, message ...string) error {
	if ok {
		return nil
	}
	a, err := m.require("internal/assert", &m.assertFn)
	if err != nil {
		return err
	}
	args := []js.Value{m.boolean(false)}
	if len(message) > 0 {
		args = append(args, m.str(message[0]))
	}
	_, err = m.r.Call(a, js.Value{}, args...)
	return err
}

func (m *errMod) keyOf(v js.Value) codeKey {
	if v.IsString() {
		return codeKey{val: v, str: v.String(), isStr: true}
	}
	return codeKey{val: v}
}

// keyString is `${key}` in the running frame, converted at line:col (of a constructor's frame when
// ctor).
func (m *errMod) keyString(k codeKey, name string, ctor bool, line, col int) (string, error) {
	if k.isStr {
		return k.str, nil
	}
	t := &tb{m: m, name: name, ctor: ctor}
	return t.v(k.val, line, col).string()
}

func sameValueZero(a, b js.Value) bool {
	if a.IsNumber() && b.IsNumber() {
		x, _ := a.ToNumber()
		y, _ := b.ToNumber()
		return x == y || x != x && y != y
	}
	return a.StrictEquals(b)
}

// msgOf is messages.get(key).
func (m *errMod) msgOf(k codeKey) errMessage {
	if k.isStr {
		return m.messages[k.str]
	}
	for _, e := range m.otherMessages {
		if sameValueZero(e.key, k.val) {
			return e.msg
		}
	}
	return errMessage{}
}

// setMsg is messages.set(key, msg).
func (m *errMod) setMsg(k codeKey, msg errMessage) {
	if k.isStr {
		m.messages[k.str] = msg
		return
	}
	for i, e := range m.otherMessages {
		if sameValueZero(e.key, k.val) {
			m.otherMessages[i].msg = msg
			return
		}
	}
	m.otherMessages = append(m.otherMessages, keyedMessage{k.val.Keep(), msg})
}

// arity is the message of getMessage's and NodeError's assertion on the number of arguments.
func arity(key string, got int, want string) string {
	return "Code: " + key + "; The provided arguments length (" + strconv.Itoa(got) + ") does not match the required ones (" + want + ")."
}

// expected is getExpectedArgumentLength(msg) of a string: the count of %d, %f, %i, %j, %o, %O and
// %s in msg.
func expected(msg string) int {
	n := 0
	for i := 0; i+1 < len(msg); i++ {
		if msg[i] != '%' {
			continue
		}
		switch msg[i+1] {
		case 'd', 'f', 'i', 'j', 'o', 'O', 's':
			n++
			i++
		}
	}
	return n
}

// expectedOf is getExpectedArgumentLength(msg) of any message: each exec of the regular expression
// converts msg to a string again.
func (m *errMod) expectedOf(msg js.Value) (int, error) {
	if msg.IsString() {
		return expected(msg.String()), nil
	}
	n := 0
	err := m.in("getExpectedArgumentLength", 585, 10, js.Value{}, js.Value{}, func() error {
		last := 0
		for {
			s, err := msg.ToString()
			if err != nil {
				return err
			}
			found := -1
			for i := last; i+1 < len(s); i++ {
				if s[i] == '%' && strings.IndexByte("dfijoOs", s[i+1]) >= 0 {
					found = i
					break
				}
			}
			if found < 0 {
				return nil
			}
			n++
			last = found + 2
		}
	})
	return n, err
}

// template is the message msg is when it is a string, ok false when it is not.
func (msg errMessage) template() (string, bool) {
	if msg.spec != nil {
		return msg.spec.msg, !msg.spec.fn
	}
	if msg.val.IsString() {
		return msg.val.String(), true
	}
	return "", false
}

func (msg errMessage) isFunction() bool {
	if msg.spec != nil {
		return msg.spec.fn
	}
	return msg.val.IsFunction()
}

// value is msg as a JavaScript value.
func (m *errMod) msgValue(msg errMessage) js.Value {
	if msg.spec != nil && !msg.spec.fn {
		return m.str(msg.spec.msg)
	}
	return msg.val
}

// codeClass is the class E(key, msg, def, ...others) makes, hide whether HideStackFramesError was
// among the others: makeSystemErrorWithCode or makeNodeErrorWithCode, with a class per other base
// and the HideStackFramesError variants.
func (m *errMod) codeClass(key codeKey, def js.Value, others []js.Value, hide bool) (js.Value, error) {
	var cls js.Value
	var err error
	if def.StrictEquals(m.bases[kSystemError]) {
		cls, err = m.systemErrorClass(key)
	} else {
		cls, err = m.nodeErrorClass(def, key)
	}
	if err != nil {
		return js.Value{}, err
	}
	for _, other := range others {
		name, err := m.className(other)
		if err != nil {
			return js.Value{}, err
		}
		c, err := m.nodeErrorClass(other, key)
		if err != nil {
			return js.Value{}, err
		}
		if err := cls.SetKey(name, c); err != nil {
			return js.Value{}, err
		}
		if !hide {
			continue
		}
		if name, err = m.className(other); err != nil {
			return js.Value{}, err
		}
		if c, err = cls.GetKey(name); err != nil {
			return js.Value{}, err
		}
		h, err := m.hsfeClass(c, other)
		if err != nil {
			return js.Value{}, err
		}
		if err := c.Set("HideStackFramesError", h); err != nil {
			return js.Value{}, err
		}
	}
	if hide {
		h, err := m.hsfeClass(cls, def)
		if err != nil {
			return js.Value{}, err
		}
		if err := cls.Set("HideStackFramesError", h); err != nil {
			return js.Value{}, err
		}
	}
	return cls, nil
}

// className is clazz.name, as a property key.
func (m *errMod) className(clazz js.Value) (js.Value, error) {
	for k := kError; k < kSystemError; k++ {
		if clazz.StrictEquals(m.bases[k]) {
			return m.str(kindNames[k]), nil
		}
	}
	return m.getV(clazz, "name")
}

// eCall is E(sym, val, def, ...otherClasses): codes[sym] made, of val's message.
func (m *errMod) eCall(c js.FunctionCall) (js.Value, error) {
	const name = "E"
	sym, val, def := c.Argument(0), c.Argument(1), c.Argument(2)
	var others []js.Value
	hide := false
	for _, o := range c.Arguments[min(3, len(c.Arguments)):] {
		if o.StrictEquals(m.hsfeMarker) {
			hide = true
		}
	}
	for _, o := range c.Arguments[min(3, len(c.Arguments)):] {
		if hide && o.StrictEquals(m.hsfeMarker) {
			continue
		}
		others = append(others, o)
	}
	err := m.in(name, 549, 12, c.This, m.fn[name], func() error {
		k := m.keyOf(sym)
		if !k.isStr {
			k.val = k.val.Keep()
		}
		m.setMsg(k, errMessage{val: val.Keep()})
		m.to(name, 552, 5)
		cls, err := m.codeClass(k, def, others, hide)
		if err != nil {
			return err
		}
		m.to(name, 575, 13)
		return m.codes.SetKey(sym, cls)
	})
	return js.Value{}, err
}

// nodeErrorClass is makeNodeErrorWithCode(base, key): class NodeError extends base, its instances
// of code key and key's message.
func (m *errMod) nodeErrorClass(base js.Value, key codeKey) (js.Value, error) {
	r := m.r
	key.val, base = key.val.Keep(), base.Keep()
	want := -1
	tpl, isTemplate := m.msgOf(key).template()
	if isTemplate {
		want = expected(tpl)
	}
	var cls js.Value
	cls, err := goutil.Subclass(r, "NodeError", 0, base, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return m.newNodeError(cls, base, key, tpl, want, c.NewTarget, c.Arguments)
	})
	if err != nil {
		return js.Value{}, err
	}
	cls = cls.Keep()
	toStringLine := 520
	switch want {
	case 0:
		toStringLine = 457
	case -1:
		toStringLine = 488
	}
	proto, err := cls.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	getCtor, err := m.getCtorT.New(base)
	if err != nil {
		return js.Value{}, err
	}
	isNode, err := m.isNodeT.New(base)
	if err != nil {
		return js.Value{}, err
	}
	toString, err := r.NewScopedMethod("toString", 0, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		err := m.in("toString", toStringLine, 26, c.This, js.Value{}, func() error {
			t := m.tpl("toString")
			t.prop(c.This, "name", toStringLine, 26).s(" [")
			if t.err == nil {
				ks, err := m.keyString(key, "toString", false, toStringLine, 35)
				t.s(ks)
				t.err = err
			}
			t.s("]: ").prop(c.This, "message", toStringLine, 49)
			var err error
			out, err = t.value()
			return err
		})
		return out, err
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.DefineAccessorProperty("constructor", getCtor, js.Value{}, false, true); err != nil {
		return js.Value{}, err
	}
	if err := proto.DefineAccessorProperty(m.kIsNodeError, isNode, js.Value{}, false, true); err != nil {
		return js.Value{}, err
	}
	return cls, proto.DefineDataProperty("toString", toString, true, false, true)
}

// newNodeError is a NodeError's constructor: its instance for new.target nt, made of args.
func (m *errMod) newNodeError(cls, base js.Value, key codeKey, tpl string, want int, nt js.Value, args []js.Value) (js.Value, error) {
	const name = "NodeError"
	r := m.r
	var e js.Value
	line, col, assertLine, fieldLine := 499, 11, 501, 496
	switch want {
	case 0:
		line, assertLine, fieldLine = 438, 440, 435
	case -1:
		line, fieldLine = 467, 464
	}
	preset, presetOn := m.preset, m.presetOn
	m.preset, m.presetOn = js.Value{}, false
	err := m.inNew(name, line, col, cls, func() error {
		var err error
		if presetOn {
			if want == -1 {
				e, err = r.Construct(base, nt)
			} else {
				e, err = r.Construct(base, nt, preset)
			}
			if err != nil {
				return err
			}
			m.toNew(name, fieldLine, 9)
			if err := e.DefineDataProperty("code", key.val, true, true, true); err != nil {
				return err
			}
			if want != -1 {
				return nil
			}
			return e.DefineDataProperty("message", preset, true, false, true)
		}
		if want >= 0 {
			ks := key.str
			if !key.isStr {
				if ks, err = m.keyString(key, name, true, assertLine, 22); err != nil {
					return err
				}
			}
			if len(args) != want {
				if err := m.assert(false, arity(ks, len(args), strconv.Itoa(want))); err != nil {
					return err
				}
			}
		}
		switch want {
		case 0:
			m.toNew(name, 443, 11)
			e, err = r.Construct(base, nt, m.str(tpl))
		case -1:
			e, err = r.Construct(base, nt)
		default:
			m.toNew(name, 506, 17)
			var s js.Value
			if s, err = m.format(m.str(tpl), args); err != nil {
				return err
			}
			m.toNew(name, 506, 11)
			e, err = r.Construct(base, nt, s)
		}
		if err != nil {
			return err
		}
		m.toNew(name, fieldLine, 9)
		if err := e.DefineDataProperty("code", key.val, true, true, true); err != nil {
			return err
		}
		if want != -1 {
			return nil
		}
		m.toNew(name, 470, 20)
		msg, err := m.getMessage(key, args, e, js.Value{})
		if err != nil {
			return err
		}
		m.toNew(name, 468, 11)
		return e.DefineDataProperty("message", msg, true, false, true)
	})
	return e, err
}

// hsfeClass is makeNodeErrorForHideStackFrame(base, clazz): class HideStackFramesError extends base,
// whose instances are made with Error.stackTraceLimit 0, so with no stack.
func (m *errMod) hsfeClass(base, clazz js.Value) (js.Value, error) {
	const name = "HideStackFramesError"
	base = base.Keep()
	r := m.r
	var cls js.Value
	cls, err := goutil.Subclass(r, name, 0, base, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		var e js.Value
		err := m.inNew(name, 408, 11, cls, func() error {
			writable, err := m.limitWritable()
			if err != nil {
				return err
			}
			if !writable {
				m.toNew(name, 414, 9)
				e, err = r.Construct(base, c.NewTarget, c.Arguments...)
				return err
			}
			errorCtor := m.bases[kError]
			m.toNew(name, 409, 29)
			limit, err := errorCtor.Get("stackTraceLimit")
			if err != nil {
				return err
			}
			m.toNew(name, 410, 31)
			if err := errorCtor.Set("stackTraceLimit", r.Number(0)); err != nil {
				return err
			}
			m.toNew(name, 411, 9)
			if e, err = r.Construct(base, c.NewTarget, c.Arguments...); err != nil {
				return err
			}
			m.toNew(name, 412, 31)
			return errorCtor.Set("stackTraceLimit", limit)
		})
		return e, err
	})
	if err != nil {
		return js.Value{}, err
	}
	cls = cls.Keep()
	return cls, m.ctorGetter(cls, clazz)
}

// getMessage is getMessage(key, args, self), its frame's receiver this, for an argument list no code
// sees: the message of code key, of args, for the error self.
func (m *errMod) getMessage(key codeKey, args []js.Value, self, this js.Value) (js.Value, error) {
	const name = "getMessage"
	msg := m.msgOf(key)
	var out js.Value
	line, col := 593, 5
	if !msg.isFunction() {
		line, col = 601, 26
	}
	err := m.in(name, line, col, this, m.fn[name], func() error {
		var err error
		if msg.isFunction() {
			ok, length, err := m.lengthAtMost(msg, len(args))
			if err != nil {
				return err
			}
			ks, err := m.keyString(key, name, false, 595, 16)
			if err != nil {
				return err
			}
			m.to(name, 593, 5)
			if err := m.assert(ok, arity(ks, len(args), length)); err != nil {
				return err
			}
			m.to(name, 598, 12)
			if msg.spec != nil {
				out, err = m.message(msg.spec, args, self)
			} else {
				out, err = m.r.Call(msg.val, self, args...)
			}
			return err
		}
		n, err := m.expectedOf(m.msgValue(msg))
		if err != nil {
			return err
		}
		ks, err := m.keyString(key, name, false, 604, 14)
		if err != nil {
			return err
		}
		m.to(name, 602, 3)
		if err := m.assert(n == len(args), arity(ks, len(args), strconv.Itoa(n))); err != nil {
			return err
		}
		if len(args) == 0 {
			out = m.msgValue(msg)
			return nil
		}
		m.to(name, 611, 10)
		out, err = m.format(m.msgValue(msg), args)
		return err
	})
	return out, err
}

// lengthAtMost is `msg.length <= args.length` for a message function msg and n arguments, with the
// length the assertion's message shows.
func (m *errMod) lengthAtMost(msg errMessage, n int) (bool, string, error) {
	if msg.spec != nil {
		return msg.spec.fnLen <= n, strconv.Itoa(msg.spec.fnLen), nil
	}
	m.to("getMessage", 594, 11)
	l, err := msg.val.Get("length")
	if err != nil {
		return false, "", err
	}
	m.to("getMessage", 594, 18)
	ok, err := m.lessEq(l, m.r.Number(float64(n)))
	if err != nil {
		return false, "", err
	}
	m.to("getMessage", 596, 41)
	l2, err := msg.val.Get("length")
	if err != nil {
		return false, "", err
	}
	t := m.tpl("getMessage")
	s, err := t.v(l2, 596, 41).string()
	return ok, s, err
}

// lessEq is a <= b: both converted to primitives, a first, and false when either is NaN.
func (m *errMod) lessEq(a, b js.Value) (bool, error) {
	if a.IsNumber() && b.IsNumber() {
		x, _ := a.ToNumber()
		y, _ := b.ToNumber()
		return x <= y, nil
	}
	pa, err := m.r.ToPrimitive(a)
	if err != nil {
		return false, err
	}
	pb, err := m.r.ToPrimitive(b)
	if err != nil {
		return false, err
	}
	if !pa.IsString() || !pb.IsString() {
		if pa, err = m.r.ToNumeric(pa); err != nil {
			return false, err
		}
		if pb, err = m.r.ToNumeric(pb); err != nil {
			return false, err
		}
		for _, v := range [...]js.Value{pa, pb} {
			if f, _ := v.ToNumber(); v.IsNumber() && f != f {
				return false, nil
			}
		}
	}
	lt, err := m.r.LessThan(pb, pa)
	return !lt, err
}

// getMessageCall is the exported getMessage(key, args, self), whose args is the caller's array:
// read as JavaScript reads it, and given the message in front when the message is formatted.
func (m *errMod) getMessageCall(c js.FunctionCall) (js.Value, error) {
	const name = "getMessage"
	key, args, self := m.keyOf(c.Argument(0)), c.Argument(1), c.Argument(2)
	msg := m.msgOf(key)
	var out js.Value
	line, col := 593, 5
	if !msg.isFunction() {
		line, col = 601, 26
	}
	err := m.in(name, line, col, c.This, m.fn[name], func() error {
		if msg.isFunction() {
			m.to(name, 594, 11)
			var l js.Value
			if msg.spec != nil {
				l = m.r.Number(float64(msg.spec.fnLen))
			} else {
				var err error
				if l, err = msg.val.Get("length"); err != nil {
					return err
				}
			}
			m.to(name, 594, 26)
			n, err := m.getV(args, "length")
			if err != nil {
				return err
			}
			m.to(name, 594, 18)
			ok, err := m.lessEq(l, n)
			if err != nil {
				return err
			}
			t := m.tpl(name)
			t.s("Code: ").v(key.val, 595, 16)
			n2 := t.get(args, "length", 595, 60)
			t.s("; The provided arguments length (").v(n2, 595, 60).s(") does not match the required ones (")
			if msg.spec != nil {
				t.s(strconv.Itoa(msg.spec.fnLen))
			} else {
				t.prop(msg.val, "length", 596, 41)
			}
			t.s(").")
			text, err := t.string()
			if err != nil {
				return err
			}
			m.to(name, 593, 5)
			if err := m.assert(ok, text); err != nil {
				return err
			}
			m.to(name, 598, 12)
			if msg.spec == nil {
				out, err = m.u.callPrimordial("ReflectApply", msg.val, self, args)
				return err
			}
			list, err := m.listFromArrayLike(args)
			if err != nil {
				return err
			}
			out, err = m.message(msg.spec, list, self)
			return err
		}
		mv := m.msgValue(msg)
		want, err := m.expectedOf(mv)
		if err != nil {
			return err
		}
		m.to(name, 603, 29)
		n, err := m.getV(args, "length")
		if err != nil {
			return err
		}
		t := m.tpl(name)
		t.s("Code: ").v(key.val, 604, 14)
		n2 := t.get(args, "length", 604, 58)
		t.s("; The provided arguments length (").v(n2, 604, 58).s(") does not match the required ones (").s(strconv.Itoa(want)).s(").")
		text, err := t.string()
		if err != nil {
			return err
		}
		m.to(name, 602, 3)
		f, _ := n.ToNumber()
		if err := m.assert(n.IsNumber() && f == float64(want), text); err != nil {
			return err
		}
		m.to(name, 607, 12)
		if n, err = m.getV(args, "length"); err != nil {
			return err
		}
		if f, _ := n.ToNumber(); n.IsNumber() && f == 0 {
			out = mv
			return nil
		}
		m.to(name, 610, 3)
		if _, err := m.u.callPrimordial("ArrayPrototypeUnshift", args, mv); err != nil {
			return err
		}
		inspect, err := m.require("internal/util/inspect", &m.inspectMod)
		if err != nil {
			return err
		}
		m.to(name, 611, 49)
		format, err := inspect.Get("format")
		if err != nil {
			return err
		}
		m.to(name, 611, 10)
		out, err = m.u.callPrimordial("ReflectApply", format, js.Value{}, args)
		return err
	})
	return out, err
}

// listFromArrayLike is CreateListFromArrayLike(v), as Reflect.apply reads its arguments.
func (m *errMod) listFromArrayLike(v js.Value) ([]js.Value, error) {
	if !v.IsObject() {
		return nil, m.r.ThrowTypeError("CreateListFromArrayLike called on non-object")
	}
	n, err := v.Length()
	if err != nil {
		return nil, err
	}
	list := make([]js.Value, n)
	for i := range list {
		if list[i], err = v.GetIndex(int64(i)); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// format is internal/util/inspect's format(f, ...args).
func (m *errMod) format(f js.Value, args []js.Value) (js.Value, error) {
	if f.IsString() {
		if s, ok := quickFormat(f.String(), args); ok {
			return m.str(s), nil
		}
	}
	inspect, err := m.require("internal/util/inspect", &m.inspectMod)
	if err != nil {
		return js.Value{}, err
	}
	format, err := inspect.Get("format")
	if err != nil {
		return js.Value{}, err
	}
	return m.r.Call(format, js.Value{}, append([]js.Value{f}, args...)...)
}

// quickFormat is format(f, ...args) where it runs no code: %s of strings, booleans, undefined, null
// and safe integers other than 0, %% for a percent sign, and every argument consumed. ok is false
// otherwise.
func quickFormat(f string, args []js.Value) (string, bool) {
	var b strings.Builder
	a, last := 0, 0
	for i := 0; i < len(f)-1; i++ {
		if f[i] != '%' {
			continue
		}
		i++
		next := f[i]
		if a != len(args) {
			switch next {
			case 's':
				s, ok := quickString(args[a])
				if !ok {
					return "", false
				}
				a++
				b.WriteString(f[last : i-1])
				b.WriteString(s)
				last = i + 1
			case '%':
				b.WriteString(f[last:i])
				last = i + 1
			case 'j', 'd', 'O', 'o', 'i', 'f', 'c':
				return "", false
			}
		} else if next == '%' {
			b.WriteString(f[last:i])
			last = i + 1
		}
	}
	if last == 0 || a != len(args) {
		return "", false
	}
	b.WriteString(f[last:])
	return b.String(), true
}

// quickString is util.format's %s of v when no code runs for it.
func quickString(v js.Value) (string, bool) {
	switch {
	case v.IsString(), v.IsUndefined(), v.IsNull(), v.IsBool():
		return v.String(), true
	case v.IsNumber():
		f, _ := v.ToNumber()
		if f == 0 || f > 1<<53 || f < -(1<<53) || f != float64(int64(f)) {
			return "", false
		}
		return strconv.FormatInt(int64(f), 10), true
	}
	return "", false
}
