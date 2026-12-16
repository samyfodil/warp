package util

import (
	"math"
	"math/big"
	"strconv"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/validators, node 23.11.1's lib/internal/validators.js in Go.
//
// A call that can run no JavaScript and throws nothing is answered at once (quick): the fast
// variant machine code calls, and the first thing every other caller does. Anything else runs the
// function as node's does (vcall.run), in the frames node's shows: hideStackFrames' wrappedFn
// (node:internal/errors:537:14) and its anonymous arrow function under it, or the function
// declaration's own, each moved to the line and column of every call and conversion that can run
// JavaScript or throw. What the arrow throws the wrapper takes the stack of again, from its caller
// (hide). Its errors are internal/errors' HideStackFramesError classes, which take no frames of
// their own.

const (
	validatorsScript = "node:internal/validators"
	errorsScript     = "node:internal/errors"
	maxArgs          = 5 // checkRangesOrGetDefault's
	maxSafeInteger   = 1<<53 - 1
	modeDesc         = "must be a 32-bit unsigned integer or an octal string"
	linkDesc         = `must be an array or string of format "</styles.css>; rel=preload; as=style"`
	linkValueRegExp  = `^(?:<[^>]*>)(?:\s*;\s*[^;"\s]+(?:=(")?[^;"\s]*\1)?)*$`
)

func init() { builtin.RegisterInternal("internal/validators", loadValidators) }

// Validator is a function of internal/validators, which Validate calls.
type Validator int

// Validate is internal/validators' function v called with args, as node's JS calls it, with no
// receiver: what it returns, or what it throws from its frames.
func Validate(r *js.Runtime, v Validator, args ...js.Value) (js.Value, error) {
	m, err := validatorsOf(r)
	if err != nil {
		return js.Value{}, err
	}
	return m.call(v, js.Value{}, args...)
}

// The functions of internal/validators, by node's names.
const (
	IsInt32 Validator = iota
	IsUint32
	ParseFileMode
	ValidateArray
	ValidateStringArray
	ValidateBooleanArray
	ValidateAbortSignalArray
	ValidateBoolean
	ValidateBuffer
	ValidateDictionary
	ValidateEncoding
	ValidateFunction
	ValidateInt32
	ValidateInteger
	ValidateNumber
	ValidateObject
	ValidateOneOf
	ValidatePlainFunction
	ValidatePort
	ValidateSignalName
	ValidateString
	ValidateUint32
	ValidateUndefined
	ValidateUnion
	ValidateAbortSignal
	ValidateLinkHeaderValue
	ValidateInternalField
	ValidateFiniteNumber
	CheckRangesOrGetDefault
	validateLinkHeaderFormat // not exported
	numValidators
)

// vspec is a function of internal/validators: its name, its length, whether hideStackFrames wraps
// it (an arrow function) or it is a function declaration, whether quick answers any of its calls,
// and the line and column its frame starts at.
type vspec struct {
	name      string
	length    int
	wrapped   bool
	fast      bool
	line, col int
}

var vspecs = [numValidators]vspec{
	IsInt32:                  {"isInt32", 1, false, true, 45, 27},
	IsUint32:                 {"isUint32", 1, false, true, 53, 27},
	ParseFileMode:            {"parseFileMode", 3, false, true, 79, 3},
	ValidateArray:            {"validateArray", 2, true, true, 301, 8},
	ValidateStringArray:      {"validateStringArray", 2, true, false, 319, 3},
	ValidateBooleanArray:     {"validateBooleanArray", 2, true, false, 338, 3},
	ValidateAbortSignalArray: {"validateAbortSignalArray", 2, false, false, 357, 3},
	ValidateBoolean:          {"validateBoolean", 2, true, true, 219, 11},
	ValidateBuffer:           {"validateBuffer", 1, true, false, 396, 11},
	ValidateDictionary:       {"validateDictionary", 2, true, true, 287, 13},
	ValidateEncoding:         {"validateEncoding", 2, true, false, 407, 30},
	ValidateFunction:         {"validateFunction", 2, true, true, 461, 11},
	ValidateInt32:            {"validateInt32", 2, true, true, 123, 15},
	ValidateInteger:          {"validateInteger", 2, true, true, 99, 15},
	ValidateNumber:           {"validateNumber", 2, true, true, 180, 29},
	ValidateObject:           {"validateObject", 2, true, true, 243, 29},
	ValidateOneOf:            {"validateOneOf", 3, true, false, 199, 8},
	ValidatePlainFunction:    {"validatePlainFunction", 2, true, false, 474, 11},
	ValidatePort:             {"validatePort", 1, true, true, 430, 11},
	ValidateSignalName:       {"validateSignalName", 1, true, false, 374, 3},
	ValidateString:           {"validateString", 2, true, true, 163, 11},
	ValidateUint32:           {"validateUint32", 2, true, true, 149, 11},
	ValidateUndefined:        {"validateUndefined", 2, true, true, 487, 11},
	ValidateUnion:            {"validateUnion", 3, false, false, 497, 8},
	ValidateAbortSignal:      {"validateAbortSignal", 2, true, true, 446, 20},
	ValidateLinkHeaderValue:  {"validateLinkHeaderValue", 1, true, false, 543, 14},
	ValidateInternalField:    {"validateInternalField", 3, true, true, 530, 57},
	ValidateFiniteNumber:     {"validateFiniteNumber", 2, true, true, 589, 3},
	CheckRangesOrGetDefault:  {"checkRangesOrGetDefault", 5, true, true, 601, 10},
	validateLinkHeaderFormat: {"validateLinkHeaderFormat", 2, true, false, 519, 6},
}

type validatorsKey struct{}

// validators is internal/validators in a Runtime.
type validators struct {
	r *js.Runtime
	u *internalUtil

	// fns are the functions, a wrapper for one hideStackFrames wraps, whose arrow function is in inner
	fns, inner [numValidators]js.Value

	wrapper, limit, capture js.FrameSite // wrappedFn's calls in internal/errors
	sites                   map[siteKey]js.FrameSite
	errs                    map[string]js.Value // the HideStackFramesError class of each code

	errorCtor, captureFn, linkRE, signals, oneOfString js.Value
}

type siteKey struct {
	name      string
	line, col int
}

// validatorsOf is r's internal/validators, made on first use: by the module's load, or by a Go
// module's call (Validate).
func validatorsOf(r *js.Runtime) (*validators, error) {
	if m, ok := r.Data(validatorsKey{}).(*validators); ok {
		return m, nil
	}
	u, err := of(r)
	if err != nil {
		return nil, err
	}
	if _, err := builtin.Require(r, "internal/util"); err != nil {
		return nil, err
	}
	m := &validators{
		r: r, u: u, sites: map[siteKey]js.FrameSite{}, errs: map[string]js.Value{},
		wrapper: r.FrameSite("wrappedFn", errorsScript, 537, 14),
		limit:   r.FrameSite("wrappedFn", errorsScript, 539, 13),
		capture: r.FrameSite("wrappedFn", errorsScript, 539, 32),
	}
	if err := m.init(); err != nil {
		return nil, err
	}
	r.SetData(validatorsKey{}, m)
	return m, nil
}

func (m *validators) init() error {
	r, u := m.r, m.u
	var err error
	keep := func(v js.Value, e error) js.Value {
		if err == nil {
			err = e
		}
		return v.Keep()
	}
	m.errorCtor = keep(u.primordial("Error"))
	m.captureFn = keep(u.primordial("ErrorCaptureStackTrace"))
	regExp := keep(u.primordial("RegExp"))
	if err != nil {
		return err
	}
	m.linkRE = keep(r.New(regExp, u.str(linkValueRegExp)))
	constants := keep(builtin.Binding(r, "constants"))
	if err != nil {
		return err
	}
	os := keep(constants.Get("os"))
	if err != nil {
		return err
	}
	m.signals = keep(os.Get("signals"))
	m.oneOfString = keep(r.NewScopedMethod("", 1, m.oneOfStringCall))
	if err != nil {
		return err
	}
	for id := range numValidators {
		if err := m.makeFunction(id); err != nil {
			return err
		}
	}
	return nil
}

// makeFunction makes the function id: a function declaration's shape, or hideStackFrames' wrappedFn
// (constructible, of length 0, owning a prototype) whose withoutStackTrace is the arrow function.
func (m *validators) makeFunction(id Validator) error {
	r, s := m.r, &vspecs[id]
	name, length := s.name, s.length
	if s.wrapped {
		name, length = "wrappedFn", 0
	}
	var f js.Value
	var err error
	if s.fast {
		f, err = r.NewFastConstructor(name, m.fastFunc(id), m.rawFunc(id, true))
	} else {
		f, err = r.NewRawConstructor(name, m.rawFunc(id, true))
	}
	if err != nil {
		return err
	}
	if err := r.MakeConstructor(f, length); err != nil {
		return err
	}
	m.fns[id] = f.Keep()
	if !s.wrapped {
		return nil
	}
	var inner js.Value
	if s.fast {
		inner, err = r.NewFastMethod("", s.length, m.fastFunc(id), m.rawFunc(id, false))
	} else {
		inner, err = r.NewRawMethod("", s.length, m.rawFunc(id, false))
	}
	if err != nil {
		return err
	}
	m.inner[id] = inner.Keep()
	return f.Set("withoutStackTrace", inner)
}

// vargs are a call's arguments, undefined past the ones passed.
type vargs [maxArgs]js.Raw

// fastFunc is the fast variant of id's function and of its arrow function.
func (m *validators) fastFunc(id Validator) js.FastFunc {
	return func(c js.FastCall) (js.Raw, bool) {
		var a vargs
		for i := range a {
			a[i] = c.Arg(i)
		}
		q, ok := m.quick(id, &a)
		if !ok {
			return js.Raw{}, false
		}
		return q.raw(&a), true
	}
}

// rawFunc is id's function (wrapper: hideStackFrames' wrapper, else its arrow function, which
// takes no stack again).
func (m *validators) rawFunc(id Validator, wrapper bool) js.RawFunc {
	return func(c js.RawCall) (js.Raw, error) {
		var a vargs
		for i := range a {
			a[i] = c.Arg(i)
		}
		if vspecs[id].fast {
			if q, ok := m.quick(id, &a); ok {
				return q.raw(&a), nil
			}
		}
		var args [maxArgs]js.Value
		for i := range args {
			args[i] = c.Lend(a[i])
		}
		out, err := m.slow(id, c.Lend(c.This()), &args, wrapper)
		return out.Raw(), err
	}
}

// call is id's function called with this, as JavaScript calls it.
func (m *validators) call(id Validator, this js.Value, args ...js.Value) (js.Value, error) {
	var a vargs
	var lent [maxArgs]js.Value
	for i := 0; i < len(args) && i < maxArgs; i++ {
		a[i], lent[i] = args[i].Raw(), args[i]
	}
	if vspecs[id].fast {
		if q, ok := m.quick(id, &a); ok {
			return q.value(m.r, &lent), nil
		}
	}
	return m.slow(id, this, &lent, true)
}

// slow runs id's function in its frames, with wrapper as hideStackFrames' wrapper does.
func (m *validators) slow(id Validator, this js.Value, args *[maxArgs]js.Value, wrapper bool) (js.Value, error) {
	s := &vspecs[id]
	c := vcall{m: m, this: this, a: *args}
	var out js.Value
	run := func() (err error) {
		out, err = c.run(id)
		return err
	}
	var err error
	switch {
	case !s.wrapped:
		c.name = s.name
		err = m.r.InFrameOf(m.site(s.name, s.line, s.col), this, m.fns[id], run)
	case !wrapper:
		err = m.r.InFrameOf(m.site("", s.line, s.col), this, m.inner[id], run)
	default:
		w := m.fns[id]
		err = m.r.InFrameOf(m.wrapper, this, w, func() error {
			if err := m.r.InFrameOf(m.site("", s.line, s.col), this, m.inner[id], run); err != nil {
				return m.hide(err, w)
			}
			return nil
		})
	}
	return out, err
}

// hide is what hideStackFrames' wrappedFn does with what its function threw: unless
// Error.stackTraceLimit is falsy, the stack taken again from the wrapper's caller
// (ErrorCaptureStackTrace(error, wrappedFn)), whose throws replace the error's.
func (m *validators) hide(err error, w js.Value) error {
	e, ok := thrown(err)
	if !ok {
		return err
	}
	m.r.MoveFrame(m.limit)
	limit, lerr := m.errorCtor.Get("stackTraceLimit")
	if lerr != nil {
		return lerr
	}
	if !limit.ToBoolean() {
		return err
	}
	m.r.MoveFrame(m.capture)
	if _, cerr := m.r.Call(m.captureFn, js.Value{}, e, w); cerr != nil {
		return cerr
	}
	if rerr := nerrors.Restack(m.r, e); rerr != nil {
		return rerr
	}
	return err
}

func (m *validators) site(name string, line, col int) js.FrameSite {
	k := siteKey{name, line, col}
	s, ok := m.sites[k]
	if !ok {
		s = m.r.FrameSite(name, validatorsScript, line, col)
		m.sites[k] = s
	}
	return s
}

// hsfe is internal/errors' codes[code].HideStackFramesError.
func (m *validators) hsfe(code string) (js.Value, error) {
	if c, ok := m.errs[code]; ok {
		return c, nil
	}
	codes, err := m.u.errorsExport("codes")
	if err != nil {
		return js.Value{}, err
	}
	cls, err := codes.Get(code)
	if err != nil {
		return js.Value{}, err
	}
	c, err := cls.Get("HideStackFramesError")
	if err != nil {
		return js.Value{}, err
	}
	m.errs[code] = c.Keep()
	return c, nil
}

// isArray is ArrayIsArray(v), whose answer for a revoked proxy is a throw.
func (m *validators) isArray(v js.Value) (bool, error) {
	if is, ok := m.r.IsArray(v.Raw()); ok {
		return is, nil
	}
	res, err := m.u.callPrimordial("ArrayIsArray", v)
	return err == nil && res.ToBoolean(), err
}

// qres is quick's answer: undefined, a boolean, a number, or one of the arguments.
type qres struct {
	kind qkind
	b    bool
	f    float64
	arg  int
}

type qkind uint8

const (
	qUndefined qkind = iota
	qBool
	qNumber
	qArg
)

func qbool(b bool) qres   { return qres{kind: qBool, b: b} }
func qnum(f float64) qres { return qres{kind: qNumber, f: f} }
func qarg(i int) qres     { return qres{kind: qArg, arg: i} }
func (q qres) raw(a *vargs) js.Raw {
	switch q.kind {
	case qBool:
		return js.BoolRaw(q.b)
	case qNumber:
		return js.NumberRaw(q.f)
	case qArg:
		return a[q.arg]
	}
	return js.Raw{}
}

func (q qres) value(r *js.Runtime, args *[maxArgs]js.Value) js.Value {
	switch q.kind {
	case qBool:
		return r.Bool(q.b)
	case qNumber:
		return r.Number(q.f)
	case qArg:
		return args[q.arg]
	}
	return js.Value{}
}

// quick answers a call of id that runs no JavaScript and throws nothing, as the function would; ok
// is false for any other.
func (m *validators) quick(id Validator, a *vargs) (q qres, ok bool) {
	switch id {
	case IsInt32:
		if f, ok := a[0].Number(); ok {
			return qbool(f == float64(toInt32(f))), true
		}
	case IsUint32:
		if f, ok := a[0].Number(); ok {
			return qbool(f == float64(toUint32(f))), true
		}
	case ParseFileMode:
		i := 0
		if a[0].IsNullish() {
			i = 2
		}
		if f, ok := a[i].Number(); ok && isInteger(f) && f >= 0 && f <= math.MaxUint32 {
			return qarg(i), true
		}
	case ValidateArray:
		if is, ok := m.r.IsArray(a[0]); ok && is {
			if a[2].IsUndefined() {
				return q, true
			}
			if n, ok := a[2].Number(); ok && n <= 0 {
				return q, true
			}
		}
	case ValidateBoolean:
		return q, a[0].IsBoolean()
	case ValidateDictionary:
		return q, a[0].IsNullish() || a[0].IsObject()
	case ValidateFunction:
		return q, a[0].IsFunction()
	case ValidateInt32:
		return q, integerIn(a, math.MinInt32, math.MaxInt32)
	case ValidateInteger:
		return q, integerIn(a, -maxSafeInteger, maxSafeInteger)
	case ValidateNumber:
		f, ok := a[0].Number()
		lo, loSet, ok1 := bound(a[2])
		hi, hiSet, ok2 := bound(a[3])
		if !ok || !ok1 || !ok2 || loSet && f < lo || hiSet && f > hi || (loSet || hiSet) && math.IsNaN(f) {
			break
		}
		return q, true
	case ValidateObject:
		return q, m.quickObject(a[0], a[2])
	case ValidatePort:
		f, ok := a[0].Number()
		if !ok || f != float64(toUint32(f)) || f > 0xFFFF {
			break
		}
		if f == 0 && !(a[2].IsUndefined() || a[2].IsTrue()) {
			break
		}
		return qnum(float64(toInt32(f))), true
	case ValidateString:
		return q, a[0].IsString()
	case ValidateUint32:
		f, ok := a[0].Number()
		if !ok || !isInteger(f) || !(a[2].IsUndefined() || a[2].IsBoolean()) {
			break
		}
		lo := 0.0
		if a[2].IsTrue() {
			lo = 1
		}
		return q, f >= lo && f <= math.MaxUint32
	case ValidateUndefined, ValidateAbortSignal:
		return q, a[0].IsUndefined()
	case ValidateFiniteNumber:
		if a[0].IsUndefined() {
			return qbool(false), true
		}
		if f, ok := a[0].Number(); ok && !math.IsInf(f, 0) {
			return qbool(!math.IsNaN(f)), true
		}
	case ValidateInternalField:
		if a[0].IsObject() && !a[0].IsFunction() {
			if has, ok := m.r.HasOwnProperty(a[0], a[1]); ok && has {
				return q, true
			}
		}
	case CheckRangesOrGetDefault:
		if a[0].IsUndefined() {
			return qarg(4), true
		}
		f, ok := a[0].Number()
		if !ok || math.IsInf(f, 0) {
			break
		}
		if math.IsNaN(f) {
			return qarg(4), true
		}
		lo, ok1 := a[2].Number()
		hi, ok2 := a[3].Number()
		if ok1 && ok2 && !(f < lo) && !(f > hi) {
			return qarg(0), true
		}
	}
	return q, false
}

// quickObject is whether validateObject(value, name, options) passes, for a number or undefined
// options and a value whose answer runs nothing.
func (m *validators) quickObject(v, options js.Raw) bool {
	none, flags := options.IsUndefined(), int32(0)
	if !none {
		f, ok := options.Number()
		if !ok {
			return false
		}
		none, flags = f == 0, toInt32(f)
	}
	notArray := func() bool {
		is, ok := m.r.IsArray(v)
		return ok && !is
	}
	switch {
	case none:
		return v.IsObject() && !v.IsFunction() && notArray()
	case v.IsNull():
		return flags&1 != 0
	case !v.IsObject():
		return false
	case flags&2 == 0 && !notArray():
		return false
	}
	return !v.IsFunction() || flags&4 != 0
}

// integerIn is whether validateInteger or validateInt32(value, name, min, max) passes for an
// integer value and number bounds, lo and hi the defaults.
func integerIn(a *vargs, lo, hi float64) bool {
	f, ok := a[0].Number()
	if !ok || !isInteger(f) {
		return false
	}
	if !a[2].IsUndefined() {
		if lo, ok = a[2].Number(); !ok {
			return false
		}
	}
	if !a[3].IsUndefined() {
		if hi, ok = a[3].Number(); !ok {
			return false
		}
	}
	return !(f < lo) && !(f > hi)
}

// bound is validateNumber's min or max: set when not null or undefined; ok is false for one that
// is no number.
func bound(x js.Raw) (f float64, set, ok bool) {
	if x.IsNullish() {
		return 0, false, true
	}
	f, ok = x.Number()
	return f, true, ok
}

func isInteger(f float64) bool { return f == math.Trunc(f) && !math.IsInf(f, 0) }

// toInt32 is ToInt32 of a number.
func toInt32(f float64) int32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	m := math.Mod(math.Trunc(f), 1<<32)
	if m < 0 {
		m += 1 << 32
	}
	return int32(uint32(m))
}

func toUint32(f float64) uint32 { return uint32(toInt32(f)) }

// vcall is a call of a function of internal/validators run as node runs it (run), in its frame,
// named name ("" for an arrow function's).
type vcall struct {
	m    *validators
	name string
	this js.Value
	a    [maxArgs]js.Value
}

func (c *vcall) run(id Validator) (js.Value, error) {
	switch id {
	case IsInt32:
		return c.isInt32(45, 27, false)
	case IsUint32:
		return c.isInt32(53, 27, true)
	case ParseFileMode:
		return c.parseFileMode()
	case ValidateArray:
		return js.Value{}, c.validateArray()
	case ValidateStringArray:
		return js.Value{}, c.validateStringArray()
	case ValidateBooleanArray:
		return js.Value{}, c.validateBooleanArray()
	case ValidateAbortSignalArray:
		return js.Value{}, c.validateAbortSignalArray()
	case ValidateBoolean:
		return js.Value{}, c.typeIs(c.a[0].IsBool(), 219, 11, "boolean")
	case ValidateBuffer:
		return js.Value{}, c.validateBuffer()
	case ValidateDictionary:
		v := c.a[0]
		return js.Value{}, c.typeIs(v.IsNullish() || v.IsObject(), 287, 13, "a dictionary")
	case ValidateEncoding:
		return js.Value{}, c.validateEncoding()
	case ValidateFunction:
		return js.Value{}, c.typeIs(c.a[0].IsFunction(), 461, 11, "Function")
	case ValidateInt32:
		return js.Value{}, c.validateInteger(118, 121, 123, 124, math.MinInt32, math.MaxInt32)
	case ValidateInteger:
		return js.Value{}, c.validateInteger(96, 98, 99, 100, -maxSafeInteger, maxSafeInteger)
	case ValidateNumber:
		return js.Value{}, c.validateNumber()
	case ValidateObject:
		return js.Value{}, c.validateObject()
	case ValidateOneOf:
		return js.Value{}, c.validateOneOf()
	case ValidatePlainFunction:
		v := c.a[0]
		ok := v.IsFunction()
		if ok {
			_, async := c.m.r.FunctionKind(v)
			ok = !async
		}
		return js.Value{}, c.typeIs(ok, 474, 11, "Function")
	case ValidatePort:
		return c.validatePort()
	case ValidateSignalName:
		return js.Value{}, c.validateSignalName()
	case ValidateString:
		return js.Value{}, c.typeIs(c.a[0].IsString(), 163, 11, "string")
	case ValidateUint32:
		return js.Value{}, c.validateUint32()
	case ValidateUndefined:
		return js.Value{}, c.typeIs(c.a[0].IsUndefined(), 487, 11, "undefined")
	case ValidateUnion:
		return js.Value{}, c.validateUnion()
	case ValidateAbortSignal:
		return js.Value{}, c.validateAbortSignal()
	case ValidateLinkHeaderValue:
		return c.validateLinkHeaderValue()
	case ValidateInternalField:
		return js.Value{}, c.validateInternalField()
	case ValidateFiniteNumber:
		return c.validateFiniteNumber()
	case CheckRangesOrGetDefault:
		return c.checkRangesOrGetDefault()
	case validateLinkHeaderFormat:
		return js.Value{}, c.validateLinkHeaderFormat()
	}
	return js.Value{}, nil
}

func (c *vcall) str(s string) js.Value { return c.m.u.str(s) }

// at moves the frame to the call or conversion at line and column.
func (c *vcall) at(line, col int) { c.m.r.MoveFrame(c.m.site(c.name, line, col)) }

// throw is `throw new code(args...)` at line and column, code's HideStackFramesError.
func (c *vcall) throw(line, col int, code string, args ...js.Value) error {
	c.at(line, col)
	ctor, err := c.m.hsfe(code)
	if err != nil {
		return err
	}
	e, err := c.m.r.New(ctor, args...)
	if err != nil {
		return err
	}
	return c.m.r.Throw(e)
}

// typeIs throws ERR_INVALID_ARG_TYPE(name, expected, value) at line and column unless ok.
func (c *vcall) typeIs(ok bool, line, col int, expected string) error {
	if ok {
		return nil
	}
	return c.throw(line, col, "ERR_INVALID_ARG_TYPE", c.a[1], c.str(expected), c.a[0])
}

// invoke is the call of id's function (with no receiver) at line and column.
func (c *vcall) invoke(line, col int, id Validator, args ...js.Value) (js.Value, error) {
	c.at(line, col)
	return c.m.call(id, js.Value{}, args...)
}

// numeric is ToNumeric(v) as the operand of an operator whose other operand is a Number: a BigInt
// is the TypeError for mixing them.
func (c *vcall) numeric(v js.Value) (float64, error) {
	n, err := c.m.r.ToNumeric(v)
	if err != nil {
		return 0, err
	}
	if n.IsBigInt() {
		return 0, c.m.r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
	}
	return n.ToNumber()
}

// toString is a template literal's ToString(v) at line and column.
func (c *vcall) toString(line, col int, v js.Value) (string, error) {
	c.at(line, col)
	return v.ToString()
}

// typeofObject is typeof v === 'object'.
func typeofObject(v js.Value) bool { return v.IsNull() || v.IsObject() && !v.IsFunction() }

// isInt32 is isInt32(value), value === (value | 0), or isUint32's value === (value >>> 0).
func (c *vcall) isInt32(line, col int, unsigned bool) (js.Value, error) {
	v := c.a[0]
	c.at(line, col)
	f, err := c.numeric(v)
	if err != nil {
		return js.Value{}, err
	}
	same := float64(toInt32(f)) == f
	if unsigned {
		same = float64(toUint32(f)) == f
	}
	return c.m.r.Bool(v.IsNumber() && same), nil
}

func (c *vcall) parseFileMode() (js.Value, error) {
	value, name := c.a[0], c.a[1]
	if value.IsNullish() {
		value = c.a[2]
	}
	if value.IsString() {
		s := value.String()
		if !octal(s) {
			return js.Value{}, c.throw(74, 13, "ERR_INVALID_ARG_VALUE", name, value, c.str(modeDesc))
		}
		value = c.m.r.Number(parseOctal(s))
	}
	if _, err := c.invoke(79, 3, ValidateUint32, value, name); err != nil {
		return js.Value{}, err
	}
	return value, nil
}

// octal is whether s matches /^[0-7]+$/.
func octal(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '7' {
			return false
		}
	}
	return s != ""
}

// parseOctal is NumberParseInt(s, 8) of octal digits: the integer they write, rounded to a double.
func parseOctal(s string) float64 {
	if u, err := strconv.ParseUint(s, 8, 64); err == nil {
		return float64(u)
	}
	b, _ := new(big.Int).SetString(s, 8)
	f, _ := new(big.Float).SetInt(b).Float64()
	return f
}

func (c *vcall) validateArray() error {
	value, name, minLength := c.a[0], c.a[1], c.a[2]
	if minLength.IsUndefined() {
		minLength = c.m.r.Number(0)
	}
	c.at(301, 8)
	is, err := c.m.isArray(value)
	if err != nil {
		return err
	}
	if !is {
		return c.throw(302, 11, "ERR_INVALID_ARG_TYPE", name, c.str("Array"), value)
	}
	c.at(304, 13)
	length, err := value.Get("length")
	if err != nil {
		return err
	}
	c.at(304, 20)
	short, err := c.m.r.LessThan(length, minLength)
	if err != nil || !short {
		return err
	}
	n, err := c.toString(305, 43, minLength)
	if err != nil {
		return err
	}
	return c.throw(306, 11, "ERR_INVALID_ARG_VALUE", name, value, c.str("must be longer than "+n))
}

// below is i < value.length, the length read at the given column of line and compared at cmp.
func (c *vcall) below(i int, value js.Value, line, col, cmp int) (bool, error) {
	c.at(line, col)
	length, err := value.Get("length")
	if err != nil {
		return false, err
	}
	c.at(line, cmp)
	return c.m.r.LessThan(c.m.r.Number(float64(i)), length)
}

// indexed is `${name}[${i}]`, name's conversion at line and column.
func (c *vcall) indexed(line, col int, name js.Value, i int) (js.Value, error) {
	s, err := c.toString(line, col, name)
	if err != nil {
		return js.Value{}, err
	}
	return c.str(s + "[" + strconv.Itoa(i) + "]"), nil
}

// element is value[i], read at line and column.
func (c *vcall) element(line, col int, value js.Value, i int) (js.Value, error) {
	c.at(line, col)
	return value.GetIndex(int64(i))
}

func (c *vcall) validateStringArray() error {
	value, name := c.a[0], c.a[1]
	if _, err := c.invoke(319, 3, ValidateArray, value, name); err != nil {
		return err
	}
	for i := 0; ; i++ {
		if more, err := c.below(i, value, 320, 29, 21); err != nil || !more {
			return err
		}
		v, err := c.element(323, 21, value, i)
		if err != nil {
			return err
		}
		if v.IsString() {
			continue
		}
		key, err := c.indexed(324, 41, name, i)
		if err != nil {
			return err
		}
		if v, err = c.element(324, 70, value, i); err != nil {
			return err
		}
		return c.throw(324, 13, "ERR_INVALID_ARG_TYPE", key, c.str("string"), v)
	}
}

func (c *vcall) validateBooleanArray() error {
	value, name := c.a[0], c.a[1]
	if _, err := c.invoke(338, 3, ValidateArray, value, name); err != nil {
		return err
	}
	for i := 0; ; i++ {
		if more, err := c.below(i, value, 339, 29, 21); err != nil || !more {
			return err
		}
		v, err := c.element(342, 14, value, i)
		if err != nil {
			return err
		}
		if v.IsBool() && v.ToBoolean() {
			continue
		}
		if v, err = c.element(342, 35, value, i); err != nil {
			return err
		}
		if v.IsBool() && !v.ToBoolean() {
			continue
		}
		key, err := c.indexed(343, 41, name, i)
		if err != nil {
			return err
		}
		if v, err = c.element(343, 71, value, i); err != nil {
			return err
		}
		return c.throw(343, 13, "ERR_INVALID_ARG_TYPE", key, c.str("boolean"), v)
	}
}

func (c *vcall) validateAbortSignalArray() error {
	value, name := c.a[0], c.a[1]
	if _, err := c.invoke(357, 3, ValidateArray, value, name); err != nil {
		return err
	}
	for i := 0; ; i++ {
		if more, err := c.below(i, value, 358, 29, 21); err != nil || !more {
			return err
		}
		signal, err := c.element(359, 25, value, i)
		if err != nil {
			return err
		}
		key, err := c.indexed(360, 25, name, i)
		if err != nil {
			return err
		}
		if signal.IsNullish() {
			return c.throw(362, 13, "ERR_INVALID_ARG_TYPE", key, c.str("AbortSignal"), signal)
		}
		if _, err := c.invoke(364, 5, ValidateAbortSignal, signal, key); err != nil {
			return err
		}
	}
}

func (c *vcall) validateBuffer() error {
	buffer, name := c.a[0], c.a[1]
	if buffer.IsArrayBufferView() {
		return nil
	}
	if name.IsUndefined() {
		name = c.str("buffer")
	}
	expected, err := c.m.r.NewArray(c.str("Buffer"), c.str("TypedArray"), c.str("DataView"))
	if err != nil {
		return err
	}
	return c.throw(396, 11, "ERR_INVALID_ARG_TYPE", name, expected, buffer)
}

func (c *vcall) validateEncoding() error {
	data, encoding := c.a[0], c.a[1]
	c.at(407, 30)
	normalized, err := c.m.u.normalizeEncodingOf(js.Value{}, encoding)
	if err != nil {
		return err
	}
	c.at(408, 23)
	length, err := goutil.Get(c.m.r, data, c.str("length"))
	if err != nil || !normalized.IsString() || normalized.String() != "hex" {
		return err
	}
	c.at(410, 46)
	n, err := c.numeric(length)
	if err != nil || math.Mod(n, 2) == 0 {
		return err
	}
	s, err := c.toString(412, 70, length)
	if err != nil {
		return err
	}
	return c.throw(411, 11, "ERR_INVALID_ARG_VALUE", c.str("encoding"), encoding, c.str("is invalid for data of length "+s))
}

// validateInteger is validateInteger(value, name, min, max), or validateInt32's: its throws on the
// lines typeLine and intLine, its comparisons on cmpLine and its range's conversions on rangeLine.
func (c *vcall) validateInteger(typeLine, intLine, cmpLine, rangeLine int, lo, hi float64) error {
	value, name, min, max := c.a[0], c.a[1], c.a[2], c.a[3]
	if min.IsUndefined() {
		min = c.m.r.Number(lo)
	}
	if max.IsUndefined() {
		max = c.m.r.Number(hi)
	}
	if !value.IsNumber() {
		return c.throw(typeLine, 13, "ERR_INVALID_ARG_TYPE", name, c.str("number"), value)
	}
	if f, _ := value.ToNumber(); !isInteger(f) {
		return c.throw(intLine, 13, "ERR_OUT_OF_RANGE", name, c.str("an integer"), value)
	}
	out, err := c.outside(cmpLine, 15, 30, value, min, max)
	if err != nil || !out {
		return err
	}
	los, err := c.toString(rangeLine, 46, min)
	if err != nil {
		return err
	}
	his, err := c.toString(rangeLine, 59, max)
	if err != nil {
		return err
	}
	return c.throw(rangeLine, 13, "ERR_OUT_OF_RANGE", name, c.str(">= "+los+" && <= "+his), value)
}

// outside is value < min || value > max, the comparisons at the columns lt and gt of line.
func (c *vcall) outside(line, lt, gt int, value, min, max js.Value) (bool, error) {
	c.at(line, lt)
	below, err := c.m.r.LessThan(value, min)
	if err != nil || below {
		return below, err
	}
	c.at(line, gt)
	return c.m.r.GreaterThan(value, max)
}

func (c *vcall) validateUint32() error {
	value, name := c.a[0], c.a[1]
	if !value.IsNumber() {
		return c.throw(140, 11, "ERR_INVALID_ARG_TYPE", name, c.str("number"), value)
	}
	f, _ := value.ToNumber()
	if !isInteger(f) {
		return c.throw(143, 11, "ERR_OUT_OF_RANGE", name, c.str("an integer"), value)
	}
	lo, los := 0.0, "0"
	if c.a[2].ToBoolean() {
		lo, los = 1, "1"
	}
	if f >= lo && f <= math.MaxUint32 {
		return nil
	}
	return c.throw(149, 11, "ERR_OUT_OF_RANGE", name, c.str(">= "+los+" && <= 4294967295"), value)
}

func (c *vcall) validateNumber() error {
	value, name, min, max := c.a[0], c.a[1], c.a[2], c.a[3]
	if !value.IsNumber() {
		return c.throw(178, 11, "ERR_INVALID_ARG_TYPE", name, c.str("number"), value)
	}
	minSet, maxSet := !min.IsNullish(), !max.IsNullish()
	bad := false
	if minSet {
		c.at(180, 29)
		below, err := c.m.r.LessThan(value, min)
		if err != nil {
			return err
		}
		bad = below
	}
	if !bad && maxSet {
		c.at(180, 61)
		above, err := c.m.r.GreaterThan(value, max)
		if err != nil {
			return err
		}
		bad = above
	}
	if f, _ := value.ToNumber(); !bad && !((minSet || maxSet) && math.IsNaN(f)) {
		return nil
	}
	var rng string
	if minSet {
		s, err := c.toString(184, 30, min)
		if err != nil {
			return err
		}
		rng = ">= " + s
	}
	if minSet && maxSet {
		rng += " && "
	}
	if maxSet {
		s, err := c.toString(184, 106, max)
		if err != nil {
			return err
		}
		rng += "<= " + s
	}
	return c.throw(182, 11, "ERR_OUT_OF_RANGE", name, c.str(rng), value)
}

func (c *vcall) validateObject() error {
	value, name, options := c.a[0], c.a[1], c.a[2]
	objectType := func(line, col int) error {
		return c.throw(line, col, "ERR_INVALID_ARG_TYPE", name, c.str("Object"), value)
	}
	if options.IsUndefined() || options.IsNumber() && options.StrictEquals(c.m.r.Number(0)) {
		if value.IsNull() {
			return objectType(244, 15)
		}
		c.at(243, 29)
		is, err := c.m.isArray(value)
		if err != nil {
			return err
		}
		if is {
			return objectType(244, 15)
		}
		if !typeofObject(value) {
			return objectType(248, 15)
		}
		return nil
	}
	// flag is (bit & options) === 0, the conversion at line and column.
	flag := func(line, col int, bit int32) (bool, error) {
		c.at(line, col)
		f, err := c.numeric(options)
		return bit&toInt32(f) == 0, err
	}
	throwOnNullable, err := flag(251, 61, 1)
	if err != nil {
		return err
	}
	if throwOnNullable && value.IsNull() {
		return objectType(254, 15)
	}
	throwOnArray, err := flag(257, 55, 2)
	if err != nil {
		return err
	}
	if throwOnArray {
		c.at(259, 27)
		is, err := c.m.isArray(value)
		if err != nil {
			return err
		}
		if is {
			return objectType(260, 15)
		}
	}
	throwOnFunction, err := flag(263, 61, 4)
	if err != nil {
		return err
	}
	if !typeofObject(value) && (throwOnFunction || !value.IsFunction()) {
		return objectType(267, 15)
	}
	return nil
}

func (c *vcall) validateOneOf() error {
	value, name, oneOf := c.a[0], c.a[1], c.a[2]
	c.at(199, 8)
	in, err := c.m.u.callPrimordial("ArrayPrototypeIncludes", oneOf, value)
	if err != nil || in.ToBoolean() {
		return err
	}
	c.at(201, 7)
	strs, err := c.m.u.callPrimordial("ArrayPrototypeMap", oneOf, c.m.oneOfString)
	if err != nil {
		return err
	}
	c.at(200, 21)
	allowed, err := c.m.u.callPrimordial("ArrayPrototypeJoin", strs, c.str(", "))
	if err != nil {
		return err
	}
	reason, err := c.m.r.Concat(c.str("must be one of: "), allowed)
	if err != nil {
		return err
	}
	return c.throw(205, 11, "ERR_INVALID_ARG_VALUE", name, value, reason)
}

// oneOfStringCall is validateOneOf's (v) => (typeof v === 'string' ? `'${v}'` : String(v)).
func (m *validators) oneOfStringCall(c js.FunctionCall) (js.Value, error) {
	v := c.Argument(0)
	if v.IsString() {
		q := m.u.str("'")
		s, err := m.r.Concat(q, v)
		if err != nil {
			return js.Value{}, err
		}
		return m.r.Concat(s, q)
	}
	var out js.Value
	err := m.r.InFrameOf(m.site("", 202, 45), c.This, m.oneOfString, func() (err error) {
		out, err = m.u.callPrimordial("String", v)
		return err
	})
	return out, err
}

func (c *vcall) validatePort() (js.Value, error) {
	port, name, allowZero := c.a[0], c.a[1], c.a[2]
	if name.IsUndefined() {
		name = c.str("Port")
	}
	if allowZero.IsUndefined() {
		allowZero = c.m.r.Bool(true)
	}
	isNumber, isString := port.IsNumber(), port.IsString()
	var f float64
	bad := !isNumber && !isString || isString && trimmedEmpty(port.String())
	if !bad {
		var err error
		if f, err = port.ToNumber(); err != nil {
			return js.Value{}, err
		}
		bad = f != float64(toUint32(f)) || f > 0xFFFF || isNumber && f == 0 && !allowZero.ToBoolean()
	}
	if bad {
		return js.Value{}, c.throw(430, 11, "ERR_SOCKET_BAD_PORT", name, port, allowZero)
	}
	return c.m.r.Number(float64(toInt32(f))), nil
}

// trimmedEmpty is whether StringPrototypeTrim(s) is empty: s is all white space and line
// terminators.
func trimmedEmpty(s string) bool {
	for _, r := range s {
		if !jsSpace(r) {
			return false
		}
	}
	return true
}

// jsSpace is whether r is WhiteSpace or a LineTerminator.
func jsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func (c *vcall) validateSignalName() error {
	signal, name := c.a[0], c.a[1]
	if name.IsUndefined() {
		name = c.str("signal")
	}
	if _, err := c.invoke(374, 3, ValidateString, signal, name); err != nil {
		return err
	}
	known, err := c.m.signals.Get(signal.String())
	if err != nil || !known.IsUndefined() {
		return err
	}
	upper, err := c.m.u.caseMap(signal, true)
	if err != nil {
		return err
	}
	if known, err = c.m.signals.Get(upper); err != nil {
		return err
	}
	if !known.IsUndefined() {
		msg, err := c.m.r.Concat(signal, c.str(" (signals must use all capital letters)"))
		if err != nil {
			return err
		}
		return c.throw(378, 13, "ERR_UNKNOWN_SIGNAL", msg)
	}
	return c.throw(382, 11, "ERR_UNKNOWN_SIGNAL", signal)
}

func (c *vcall) validateUnion() error {
	value, name, union := c.a[0], c.a[1], c.a[2]
	c.at(497, 8)
	in, err := c.m.u.callPrimordial("ArrayPrototypeIncludes", union, value)
	if err != nil || in.ToBoolean() {
		return err
	}
	c.at(498, 47)
	joined, err := c.m.u.callPrimordial("ArrayPrototypeJoin", union, c.str("|"))
	if err != nil {
		return err
	}
	expected, err := c.m.r.Concat(c.str("('"), joined)
	if err == nil {
		expected, err = c.m.r.Concat(expected, c.str("')"))
	}
	if err != nil {
		return err
	}
	return c.throw(498, 11, "ERR_INVALID_ARG_TYPE", name, expected, value)
}

func (c *vcall) validateAbortSignal() error {
	signal, name := c.a[0], c.a[1]
	if signal.IsUndefined() {
		return nil
	}
	if !signal.IsNull() && typeofObject(signal) {
		c.at(446, 20)
		has, err := signal.Has("aborted")
		if err != nil || has {
			return err
		}
	}
	return c.throw(447, 11, "ERR_INVALID_ARG_TYPE", name, c.str("AbortSignal"), signal)
}

func (c *vcall) validateLinkHeaderFormat() error {
	value, name := c.a[0], c.a[1]
	if !value.IsUndefined() {
		c.at(519, 6)
		match, err := c.m.u.callPrimordial("RegExpPrototypeExec", c.m.linkRE, value)
		if err != nil || match.ToBoolean() {
			return err
		}
	}
	return c.throw(521, 11, "ERR_INVALID_ARG_VALUE", name, value, c.str(linkDesc))
}

// formatLink is validateLinkHeaderFormat.withoutStackTrace(link, 'hints') at line and column.
func (c *vcall) formatLink(line, col int, link js.Value) error {
	c.at(line, col)
	args := [maxArgs]js.Value{link, c.str("hints")}
	_, err := c.m.slow(validateLinkHeaderFormat, c.m.fns[validateLinkHeaderFormat], &args, false)
	return err
}

func (c *vcall) validateLinkHeaderValue() (js.Value, error) {
	hints := c.a[0]
	if hints.IsString() {
		return hints, c.formatLink(541, 30, hints)
	}
	c.at(543, 14)
	is, err := c.m.isArray(hints)
	if err != nil {
		return js.Value{}, err
	}
	if !is {
		return js.Value{}, c.throw(564, 9, "ERR_INVALID_ARG_VALUE", c.str("hints"), hints, c.str(linkDesc))
	}
	c.at(544, 31)
	n, err := hints.Get("length")
	if err != nil {
		return js.Value{}, err
	}
	result := c.str("")
	if n.IsNumber() && n.StrictEquals(c.m.r.Number(0)) {
		return result, nil
	}
	for i := 0; ; i++ {
		c.at(551, 23)
		more, err := c.m.r.LessThan(c.m.r.Number(float64(i)), n)
		if err != nil || !more {
			return result, err
		}
		link, err := c.element(552, 25, hints, i)
		if err != nil {
			return js.Value{}, err
		}
		if err := c.formatLink(553, 32, link); err != nil {
			return js.Value{}, err
		}
		c.at(554, 17)
		if result, err = c.m.u.plus(result, link); err != nil {
			return js.Value{}, err
		}
		c.at(556, 29)
		f, err := c.numeric(n)
		if err != nil {
			return js.Value{}, err
		}
		if float64(i) != f-1 {
			if result, err = c.m.r.Concat(result, c.str(", ")); err != nil {
				return js.Value{}, err
			}
		}
	}
}

func (c *vcall) validateInternalField() error {
	object, fieldKey, className := c.a[0], c.a[1], c.a[2]
	if !object.IsNull() && typeofObject(object) {
		c.at(530, 57)
		has, err := c.m.u.callPrimordial("ObjectPrototypeHasOwnProperty", object, fieldKey)
		if err != nil || has.ToBoolean() {
			return err
		}
	}
	return c.throw(531, 11, "ERR_INVALID_ARG_TYPE", c.str("this"), className, object)
}

func (c *vcall) validateFiniteNumber() (js.Value, error) {
	number, name := c.a[0], c.a[1]
	if number.IsUndefined() {
		return c.m.r.Bool(false), nil
	}
	if number.IsNumber() {
		f, _ := number.ToNumber()
		if !math.IsInf(f, 0) {
			return c.m.r.Bool(!math.IsNaN(f)), nil
		}
	}
	if _, err := c.invoke(589, 3, ValidateNumber, number, name); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, c.throw(592, 9, "ERR_OUT_OF_RANGE", name, c.str("a finite number"), number)
}

func (c *vcall) checkRangesOrGetDefault() (js.Value, error) {
	number, name, lower, upper := c.a[0], c.a[1], c.a[2], c.a[3]
	finite, err := c.invoke(601, 10, ValidateFiniteNumber, number, name)
	if err != nil {
		return js.Value{}, err
	}
	if !finite.ToBoolean() {
		return c.a[4], nil
	}
	out, err := c.outside(604, 16, 34, number, lower, upper)
	if err != nil || !out {
		return number, err
	}
	los, err := c.toString(605, 46, lower)
	if err != nil {
		return js.Value{}, err
	}
	his, err := c.toString(605, 62, upper)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, c.throw(605, 13, "ERR_OUT_OF_RANGE", name, c.str(">= "+los+" and <= "+his), number)
}

// loadValidators makes internal/validators' exports, in node's order.
func loadValidators(r *js.Runtime, module js.Value) error {
	m, err := validatorsOf(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	put := func(name string, v js.Value) {
		if err == nil {
			err = exports.Set(name, v)
		}
	}
	fn := func(ids ...Validator) {
		for _, id := range ids {
			put(vspecs[id].name, m.fns[id])
		}
	}
	fn(IsInt32, IsUint32, ParseFileMode, ValidateArray, ValidateStringArray, ValidateBooleanArray,
		ValidateAbortSignalArray, ValidateBoolean, ValidateBuffer, ValidateDictionary, ValidateEncoding,
		ValidateFunction, ValidateInt32, ValidateInteger, ValidateNumber, ValidateObject)
	for i, name := range []string{"kValidateObjectNone", "kValidateObjectAllowNullable", "kValidateObjectAllowArray",
		"kValidateObjectAllowFunction", "kValidateObjectAllowObjects", "kValidateObjectAllowObjectsAndNull"} {
		put(name, r.Number(float64([]int{0, 1, 2, 4, 6, 7}[i])))
	}
	fn(ValidateOneOf, ValidatePlainFunction, ValidatePort, ValidateSignalName, ValidateString,
		ValidateUint32, ValidateUndefined, ValidateUnion, ValidateAbortSignal, ValidateLinkHeaderValue,
		ValidateInternalField, ValidateFiniteNumber, CheckRangesOrGetDefault)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}
