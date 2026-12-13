package http

import (
	"math"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
)

// in runs fn in the frame of site s, with this as the frame's receiver.
func (m *outgoingMod) in(s osite, this js.Value, fn func() error) error {
	return m.r.InFrame(m.fr[s], this, fn)
}

// call is o[k](...args) at site s.
func (m *outgoingMod) call(s osite, this, o js.Value, k js.PropKey, args ...js.Value) (ret js.Value, err error) {
	err = m.in(s, this, func() (err error) {
		ret, err = invoke(m.r, o, k, args...)
		return err
	})
	return ret, err
}

// callOwn is o[h.K](...args) at site s, for a method of OutgoingMessage.prototype: its Go body runs
// with no JS call in between while o's method is still it.
func (m *outgoingMod) callOwn(s osite, this js.Value, h goutil.HostFn, o js.Value, args ...js.Value) (ret js.Value, err error) {
	err = m.in(s, this, func() (err error) {
		ret, err = m.callOwnHere(h, o, args...)
		return err
	})
	return ret, err
}

// callOwnHere is callOwn in the frame the caller is in.
func (m *outgoingMod) callOwnHere(h goutil.HostFn, o js.Value, args ...js.Value) (js.Value, error) {
	f, err := getStrict(m.r, o, h.K)
	if err != nil {
		return js.Value{}, err
	}
	if f.StrictEquals(h.V) {
		return h.Fn(js.FunctionCall{This: o, Arguments: args})
	}
	return callMethod(m.r, f, o, h.K.Name(), args...)
}

// callFn is fn(...args) at site s, fn called with no receiver.
func (m *outgoingMod) callFn(s osite, this, fn js.Value, args ...js.Value) error {
	return m.in(s, this, func() error {
		_, err := fn.Call(js.Value{}, args...)
		return err
	})
}

// emit is o.emit(...args) at site s.
func (m *outgoingMod) emit(s osite, this, o js.Value, args ...js.Value) (ret js.Value, err error) {
	err = m.in(s, this, func() (err error) {
		ret, err = m.ee.Emit(o, args...)
		return err
	})
	return ret, err
}

// newErr is `new ctor(...args)` at site s.
func (m *outgoingMod) newErr(s osite, this, ctor js.Value, args ...js.Value) (e js.Value, err error) {
	err = m.in(s, this, func() (err error) {
		e, err = m.r.New(ctor, args...)
		return err
	})
	return e, err
}

// throw is `throw new ctor(...args)` at site s.
func (m *outgoingMod) throw(s osite, this, ctor js.Value, args ...js.Value) error {
	e, err := m.newErr(s, this, ctor, args...)
	if err != nil {
		return err
	}
	return m.r.Throw(e)
}

// throwHidden is what a function hideStackFrames wraps throws when called at site s (no site: from
// the JS that called the exported validator): its error, ctor's HideStackFramesError, with the stack
// recaptured from the caller, as the wrapper does.
func (m *outgoingMod) throwHidden(s osite, at bool, this, ctor js.Value, args ...js.Value) error {
	e, err := m.r.New(ctor, args...)
	if err != nil {
		return err
	}
	capture := func() error {
		_, err := m.captureStackTrace.Call(js.Value{}, e)
		return err
	}
	if at {
		err = m.in(s, this, capture)
	} else {
		err = capture()
	}
	if err != nil {
		return err
	}
	return m.r.Throw(e)
}

// assert is internal/assert's assert(value) at site s: ERR_INTERNAL_ASSERTION for a falsy value.
func (m *outgoingMod) assert(s osite, this js.Value, ok bool) error {
	if ok {
		return nil
	}
	var e js.Value
	err := m.in(s, this, func() error {
		return m.r.InFrame(m.asr, js.Value{}, func() (err error) {
			e, err = m.r.New(m.e.assertion, js.Value{})
			return err
		})
	})
	if err != nil {
		return err
	}
	return m.r.Throw(e)
}

// nextTick is process.nextTick(fn, ...args): the tick queue's, unless a script replaced it.
func (m *outgoingMod) nextTick(fn js.Value, args ...js.Value) error {
	nt, err := m.process.GetProp(m.k.nextTick)
	if err != nil {
		return err
	}
	if orig, err := m.loop.NextTick(); err == nil && nt.StrictEquals(orig) {
		return m.loop.QueueTick(fn, args...)
	}
	_, err = callMethod(m.r, nt, m.process, "process.nextTick", append([]js.Value{fn}, args...)...)
	return err
}

// add is a + b.
func (m *outgoingMod) add(a, b js.Value) (js.Value, error) {
	if a.IsNumber() && b.IsNumber() {
		x, _ := a.ToNumber()
		y, _ := b.ToNumber()
		return m.r.Number(x + y), nil
	}
	pa, err := m.r.ToPrimitive(a)
	if err != nil {
		return js.Value{}, err
	}
	pb, err := m.r.ToPrimitive(b)
	if err != nil {
		return js.Value{}, err
	}
	if pa.IsString() || pb.IsString() {
		sa, err := m.toStr(pa)
		if err != nil {
			return js.Value{}, err
		}
		sb, err := m.toStr(pb)
		if err != nil {
			return js.Value{}, err
		}
		return m.r.Concat(sa, sb)
	}
	x, err := pa.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	y, err := pb.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	return m.r.Number(x + y), nil
}

// toStr is ToString(v) as a string value.
func (m *outgoingMod) toStr(v js.Value) (js.Value, error) {
	if v.IsString() {
		return v, nil
	}
	s, err := v.ToString()
	if err != nil {
		return js.Value{}, err
	}
	return m.r.ToValue(s)
}

// lessThan is a < b.
func lessThan(r *js.Runtime, a, b js.Value) (bool, error) {
	less, _, err := compare(r, a, b)
	return less, err
}

// atLeast is a >= b, false when a or b is NaN.
func atLeast(r *js.Runtime, a, b js.Value) (bool, error) {
	less, unordered, err := compare(r, a, b)
	return !less && !unordered, err
}

// compare is JS's IsLessThan(a, b): whether a < b, and whether a and b are unordered (a NaN), when
// every relational operator is false.
func compare(r *js.Runtime, a, b js.Value) (less, unordered bool, err error) {
	if !a.IsNumber() || !b.IsNumber() {
		pa, err := r.ToPrimitive(a)
		if err != nil {
			return false, false, err
		}
		pb, err := r.ToPrimitive(b)
		if err != nil {
			return false, false, err
		}
		if pa.IsString() && pb.IsString() {
			return lessUnits(pa.String(), pb.String()), false, nil
		}
		a, b = pa, pb
	}
	x, err := a.ToNumber()
	if err != nil {
		return false, false, err
	}
	y, err := b.ToNumber()
	if err != nil {
		return false, false, err
	}
	return x < y, math.IsNaN(x) || math.IsNaN(y), nil
}

// lessUnits compares two strings by their UTF-16 code units, as JS's < does.
func lessUnits(a, b string) bool {
	ua, ub := wtf8.Decode(a), wtf8.Decode(b)
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return ua[i] < ub[i]
		}
	}
	return len(ua) < len(ub)
}

// number is ToNumber(v).
func number(v js.Value) (float64, error) {
	if v.IsNumber() {
		f, _ := v.ToNumber()
		return f, nil
	}
	return v.ToNumber()
}

// isNumber is v === n for a number n.
func isNumber(v js.Value, n float64) bool {
	if !v.IsNumber() {
		return false
	}
	f, _ := v.ToNumber()
	return f == n
}

// appendNumber appends f as JS's Number::toString(10) writes it.
func (m *outgoingMod) appendNumber(b []byte, f float64) []byte {
	if f == math.Trunc(f) && math.Abs(f) < 1e21 {
		if math.Abs(f) < 1<<53 {
			return strconv.AppendInt(b, int64(f), 10)
		}
		return strconv.AppendFloat(b, f, 'f', -1, 64)
	}
	return append(b, m.r.Number(f).String()...)
}

// appendPlus appends what `s + v` adds to a string s: v's ToPrimitive, as a string.
func (m *outgoingMod) appendPlus(b []byte, v js.Value) ([]byte, error) {
	switch {
	case v.IsString():
		return append(b, v.String()...), nil
	case v.IsNumber():
		f, _ := v.ToNumber()
		return m.appendNumber(b, f), nil
	}
	p, err := m.r.ToPrimitive(v)
	if err != nil {
		return b, err
	}
	s, err := p.ToString()
	if err != nil {
		return b, err
	}
	return append(b, s...), nil
}

// lower is v.toLowerCase() (String.prototype.toLowerCase for a string, whatever method a value that
// is no string has).
func (m *outgoingMod) lower(v js.Value) (js.Value, error) {
	if !v.IsString() {
		return invoke(m.r, v, m.k.toLowerCase)
	}
	s := v.String()
	upper := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			l, err := nodeutil.ToLowerCase(m.r, v)
			if err != nil {
				return js.Value{}, err
			}
			return m.r.ToValue(l)
		}
		if 'A' <= c && c <= 'Z' {
			upper = true
		}
	}
	if !upper {
		return v, nil
	}
	if l, ok := m.lowered[s]; ok {
		return l, nil
	}
	l, err := m.r.Key(strings.ToLower(s))
	if err != nil || len(m.lowered) >= maxLowered {
		return l, err
	}
	if m.lowered == nil {
		m.lowered = map[string]js.Value{}
	}
	m.lowered[s] = l.Keep()
	return l, nil
}

// maxLowered is how many header names lower keeps the lower case of: those a server sends are few.
const maxLowered = 256

// unitLength is s.length for a string s: its UTF-16 code units.
func unitLength(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return wtf8.CountUnits(s)
		}
	}
	return len(s)
}

// isField is `s.length === len(name) && s.toLowerCase() === name` for a lower-case ASCII name.
func (m *outgoingMod) isField(s js.Value, name string) (bool, error) {
	if s.IsString() {
		str := s.String()
		if unitLength(str) != len(name) {
			return false, nil
		}
		ascii := true
		for i := 0; i < len(str); i++ {
			if str[i] >= 0x80 {
				ascii = false
				break
			}
		}
		if ascii {
			return strings.EqualFold(str, name), nil
		}
	} else {
		n, err := getStrict(m.r, s, m.k.length)
		if err != nil || !isNumber(n, float64(len(name))) {
			return false, err
		}
	}
	l, err := m.lower(s)
	if err != nil {
		return false, err
	}
	return l.IsString() && l.String() == name, nil
}

// length is o.length as a number.
func (m *outgoingMod) length(o js.Value) (int64, error) {
	n, err := getStrict(m.r, o, m.k.length)
	if err != nil {
		return 0, err
	}
	f, err := number(n)
	if err != nil || math.IsNaN(f) || f <= 0 {
		return 0, err
	}
	if f > 1<<53-1 {
		f = 1<<53 - 1
	}
	return int64(f), nil
}

// index is o[i], throwing as JavaScript does for an o that is null or undefined.
func (m *outgoingMod) index(o js.Value, i int64) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, throwRead(m.r, o, strconv.FormatInt(i, 10))
	}
	return o.GetIndex(i)
}

// token is checkIsHttpToken(v) for a string v.
func token(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 || !isToken[s[i]] {
			return false
		}
	}
	return true
}

// invalidChar is checkInvalidHeaderChar(v): v, made a string, has a code unit no field value may
// hold.
func invalidChar(v js.Value) (bool, error) {
	var s string
	if v.IsString() {
		s = v.String()
	} else {
		var err error
		if s, err = v.ToString(); err != nil {
			return false, err
		}
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c < 0x80:
			if c != '\t' && (c < 0x20 || c == 0x7f) {
				return true, nil
			}
			i++
		case c == 0xc2 || c == 0xc3: // U+0080 to U+00FF
			i += 2
		default:
			return true, nil
		}
	}
	return false, nil
}
