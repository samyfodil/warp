package assert

import (
	"unicode/utf16"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// Node's messages are JS strings, read and built here as their UTF-16 code units.

// units is the code units of the string v.
func units(v js.Value) []uint16 {
	u, _ := v.AppendUnits(nil)
	return u
}

// lit is the code units of s.
func lit(s string) []uint16 { return utf16.Encode([]rune(s)) }

// text builds a message.
type text []uint16

func (t text) s(s string) text          { return append(t, lit(s)...) }
func (t text) u(u []uint16) text        { return append(t, u...) }
func (t text) v(v js.Value) text        { return t.u(units(v)) }
func (t text) lines(ls [][]uint16) text { return append(t, join(ls)...) }

// value is t as a JS string, made in x's call.
func (t text) value(x *goutil.Run) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	v, err := x.L.R.StringFromUnits(t)
	x.Fail(err)
	return v
}

// split is StringPrototypeSplit(u, sep) for a separator of one unit.
func split(u []uint16, sep uint16) [][]uint16 {
	var out [][]uint16
	start := 0
	for i, c := range u {
		if c == sep {
			out = append(out, u[start:i])
			start = i + 1
		}
	}
	return append(out, u[start:])
}

// join is ArrayPrototypeJoin(ls, '\n').
func join(ls [][]uint16) []uint16 {
	var out []uint16
	for i, l := range ls {
		if i > 0 {
			out = append(out, '\n')
		}
		out = append(out, l...)
	}
	return out
}

func same(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// stringOf is `${v}` converted at line:col in x's frame: ToString, which a symbol fails.
func stringOf(x *goutil.Run, line, col int, stringFn, v js.Value) []uint16 {
	if x.Err != nil {
		return nil
	}
	if v.IsString() {
		return units(v)
	}
	if v.IsSymbol() {
		x.At(line, col)
		x.Fail(x.L.R.ThrowTypeError("Cannot convert a Symbol value to a string"))
		return nil
	}
	return units(x.Prim(line, col, stringFn, v))
}

// isObject is typeof v === 'object' && v !== null.
func isObject(v js.Value) bool { return !v.IsNull() && v.TypeOf() == "object" }

// elements is the elements of arr, an array the module made.
func elements(x *goutil.Run, arr js.Value) []js.Value {
	if x.Err != nil {
		return nil
	}
	n, err := arr.Length()
	if err != nil {
		x.Fail(err)
		return nil
	}
	out := make([]js.Value, n)
	for i := range out {
		if out[i], err = arr.GetIndex(int64(i)); err != nil {
			x.Fail(err)
			return nil
		}
	}
	return out
}
