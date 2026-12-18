package readline

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/util"
)

// run is one call of a function of one of readline's lib files, in its frame (goutil.Run), with
// readline's state for the operations of its own.
type run struct {
	goutil.Run
	m *ifaceMod
}

// newRun is a run of the function name of the lib file whose frames f are, a constructor's when ctor.
func (m *ifaceMod) newRun(f *goutil.Frames, name string, ctor bool) *run {
	return &run{Run: goutil.Run{L: m.l.Lib, F: f, Name: name, Ctor: ctor}, m: m}
}

// in runs body as the function name of interface.js called on this, at line:col.
func (m *ifaceMod) in(name string, line, col int, this, callee js.Value, body func(x *run) js.Value) (js.Value, error) {
	return m.inF(m.f, name, line, col, this, callee, body)
}

// inF is in for a function of the lib file whose frames f are.
func (m *ifaceMod) inF(f *goutil.Frames, name string, line, col int, this, callee js.Value, body func(x *run) js.Value) (out js.Value, err error) {
	x := m.newRun(f, name, false)
	err = f.Method(name, line, col, this, callee, func() error {
		out = body(x)
		return x.Err
	})
	return out, err
}

// method runs body as Interface.prototype's method key called on c.This, at line:col.
func (m *ifaceMod) method(key string, line, col int, c js.FunctionCall, body func(x *run) js.Value) (js.Value, error) {
	return m.in(key, line, col, c.This, m.methods[key].v, body)
}

// body is the Go body a call of fn runs with no call in between (goutil.Lib.Body) when fn is a method
// of EventEmitter.prototype's.
func (m *ifaceMod) body(fn js.Value) js.Func {
	if b, ok := events.Method(m.r, fn); ok {
		return b
	}
	return nil
}

// validate is internal/validators' v(...args).
func (x *run) validate(line, col int, v util.Validator, args ...js.Value) {
	x.Do(line, col, func() (js.Value, error) { return util.Validate(x.m.r, v, args...) })
}

// self is this[key](...args), for a method of node's that calls one of its own methods.
func (x *run) self(line, getCol, callCol int, this, key js.Value, desc string, args ...js.Value) js.Value {
	return x.CallK(line, getCol, callCol, this, key, "this["+desc+"]", args...)
}

// selfA is self whose arguments args makes after the method is read, as node evaluates them.
func (x *run) selfA(line, getCol, callCol int, this, key js.Value, desc string, args func() []js.Value) js.Value {
	fn := x.GetK(line, getCol, this, key)
	if x.Err != nil {
		return js.Value{}
	}
	a := args()
	return x.CallFn(line, callCol, fn, this, "this["+desc+"]", a...)
}

// units are the UTF-16 code units of the string s.
func (x *run) units(s js.Value) []uint16 {
	if x.Err != nil {
		return nil
	}
	u, err := s.AppendUnits(nil)
	x.Err = err
	return u
}

// fromUnits is the string of the units.
func (x *run) fromUnits(u []uint16) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	v, err := x.m.r.StringFromUnits(u)
	x.Err = err
	return v
}

// slice is StringPrototypeSlice(s, start[, end]).
func (x *run) slice(line, col int, s, start js.Value, end ...js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	e := js.Value{}
	if len(end) > 0 {
		e = end[0]
	}
	if s.IsString() && start.IsNumber() && (e.IsUndefined() || e.IsNumber()) {
		length, err := s.Length()
		if err != nil {
			x.Err = err
			return js.Value{}
		}
		n := float64(length)
		from := relIndex(start, n)
		to := n
		if !e.IsUndefined() {
			to = relIndex(e, n)
		}
		if from >= to {
			return x.Str("")
		}
		return x.substring(s, int(from), int(to))
	}
	args := []js.Value{s, start}
	if len(end) > 0 {
		args = append(args, e)
	}
	return x.Prim(line, col, x.m.prim.slice, args...)
}

// relIndex is a relative index of slice's: v as an integer, from the end when negative, clamped
// to [0, n].
func relIndex(v js.Value, n float64) float64 {
	f, _ := v.ToNumber()
	switch {
	case math.IsNaN(f):
		return 0
	case f < 0:
		return math.Max(n+math.Ceil(f), 0)
	}
	return math.Min(math.Trunc(f), n)
}

// startsWith is StringPrototypeStartsWith(s, search).
func (x *run) startsWith(line, col int, s, search js.Value) bool {
	if x.Err != nil {
		return false
	}
	if s.IsString() && search.IsString() {
		a, b := x.units(s), x.units(search)
		if len(b) > len(a) {
			return false
		}
		for i := range b {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}
	return x.Prim(line, col, x.m.prim.startsWith, s, search).ToBoolean()
}

// codePointAt is StringPrototypeCodePointAt(s, pos): undefined past the end.
func (x *run) codePointAt(line, col int, s, pos js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	if s.IsString() && (pos.IsNumber() || pos.IsUndefined()) {
		f, _ := pos.ToNumber()
		if math.IsNaN(f) {
			f = 0
		}
		n, err := s.Length()
		if err != nil {
			x.Err = err
			return js.Value{}
		}
		i := math.Trunc(f)
		if i < 0 || i >= float64(n) {
			return js.Value{}
		}
		u := x.units(x.substring(s, int(i), int(i)+2))
		if len(u) == 0 {
			return js.Value{}
		}
		c := rune(u[0])
		if c >= 0xd800 && c <= 0xdbff && len(u) > 1 {
			if d := rune(u[1]); d >= 0xdc00 && d <= 0xdfff {
				c = (c-0xd800)<<10 + (d - 0xdc00) + 0x10000
			}
		}
		return x.Number(float64(c))
	}
	return x.Prim(line, col, x.m.prim.codePointAt, s, pos)
}

// sliceUnits is StringPrototypeSlice(s, from, to) for u, the units of s made a string: a string's
// slice is cut from u.
func (x *run) sliceUnits(line, col int, s js.Value, u []uint16, from, to int) js.Value {
	if s.IsString() {
		if from >= to {
			return x.Str("")
		}
		return x.substring(s, from, to)
	}
	if to == len(u) {
		return x.slice(line, col, s, x.Number(float64(from)))
	}
	return x.slice(line, col, s, x.Number(float64(from)), x.Number(float64(to)))
}

// substring is the units from up to to of the string s.
func (x *run) substring(s js.Value, from, to int) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	v, err := x.m.r.Substring(s, from, to)
	x.Err = err
	return v
}
