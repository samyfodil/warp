package readline

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/util"
)

// run is one call of a function of one of readline's lib files, in its frame. Each operation moves
// the frame to its place in node's file first; after one fails the rest do nothing, so a body reads
// as node's does and returns the first error (x.err). A body checks x.err before a loop that
// operations do not end.
type run struct {
	m    *ifaceMod
	f    *goutil.Frames // the frames of the file the function is in
	name string
	ctor bool // the frame is a constructor's, which new called
	err  error
}

// in runs body as the function name of interface.js called on this, at line:col.
func (m *ifaceMod) in(name string, line, col int, this, callee js.Value, body func(x *run) js.Value) (js.Value, error) {
	return m.inF(m.f, name, line, col, this, callee, body)
}

// inF is in for a function of the lib file whose frames f are.
func (m *ifaceMod) inF(f *goutil.Frames, name string, line, col int, this, callee js.Value, body func(x *run) js.Value) (out js.Value, err error) {
	x := &run{m: m, f: f, name: name}
	err = f.Method(name, line, col, this, callee, func() error {
		out = body(x)
		return x.err
	})
	return out, err
}

// method runs body as Interface.prototype's method key called on c.This, at line:col.
func (m *ifaceMod) method(key string, line, col int, c js.FunctionCall, body func(x *run) js.Value) (js.Value, error) {
	return m.in(key, line, col, c.This, m.methods[key].v, body)
}

func (x *run) at(line, col int) {
	if x.ctor {
		x.f.ConstructAt(x.name, line, col)
		return
	}
	x.f.At(x.name, line, col)
}

func (x *run) fail(err error) {
	if x.err == nil {
		x.err = err
	}
}

// do is op at line:col, unless an operation failed.
func (x *run) do(line, col int, op func() (js.Value, error)) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	x.at(line, col)
	v, err := op()
	x.err = err
	return v
}

// get is o.key.
func (x *run) get(line, col int, o js.Value, key string) js.Value {
	return x.do(line, col, func() (js.Value, error) { return x.m.l.get(o, key) })
}

// getK is o[key].
func (x *run) getK(line, col int, o, key js.Value) js.Value {
	return x.do(line, col, func() (js.Value, error) { return goutil.Get(x.m.r, o, key) })
}

// set is o.key = v.
func (x *run) set(line, col int, o js.Value, key string, v js.Value) {
	x.do(line, col, func() (js.Value, error) { return js.Value{}, x.m.l.set(o, key, v) })
}

// setK is o[key] = v.
func (x *run) setK(line, col int, o, key, v js.Value) {
	x.do(line, col, func() (js.Value, error) { return js.Value{}, goutil.Set(x.m.r, o, key, v) })
}

// call is fn(...args) with this, expr naming fn in the TypeError when it is no function.
func (x *run) call(line, col int, fn, this js.Value, expr string, args ...js.Value) js.Value {
	return x.do(line, col, func() (js.Value, error) { return x.m.l.call(fn, this, expr, args...) })
}

// invoke is o.key(...args), read and called at the name. (Arguments that read or call anything
// are made between a get and a callFn instead, in node's order.)
func (x *run) invoke(line, col int, o js.Value, key, expr string, args ...js.Value) js.Value {
	fn := x.get(line, col, o, key)
	return x.callFn(line, col, fn, o, expr, args...)
}

// callFn is call for a method read from o: Interface.prototype's and EventEmitter.prototype's run
// their Go bodies.
func (x *run) callFn(line, col int, fn, o js.Value, expr string, args ...js.Value) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	if body := x.m.bodyOf(fn); body != nil {
		return x.do(line, col, func() (js.Value, error) { return body(js.FunctionCall{This: o, Arguments: args}) })
	}
	if body, ok := events.Method(x.m.r, fn); ok {
		return x.do(line, col, func() (js.Value, error) { return body(js.FunctionCall{This: o, Arguments: args}) })
	}
	return x.call(line, col, fn, o, expr, args...)
}

// construct is new ctor(...args).
func (x *run) construct(line, col int, ctor js.Value, args ...js.Value) js.Value {
	return x.do(line, col, func() (js.Value, error) { return x.m.r.Construct(ctor, ctor, args...) })
}

// validate is internal/validators' v(...args).
func (x *run) validate(line, col int, v util.Validator, args ...js.Value) {
	x.do(line, col, func() (js.Value, error) { return util.Validate(x.m.r, v, args...) })
}

// array is the array literal [...items].
func (x *run) array(items ...js.Value) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	v, err := x.m.r.NewArray(items...)
	x.err = err
	return v
}

// object is an object literal of keys and values in pairs.
func (x *run) object(kv ...any) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	v, err := x.m.l.scope(kv...)
	x.err = err
	return v
}

// closure is a function of node's made in the running function, from its template, with scope.
func (x *run) closure(t **js.FunctionTemplate, name string, length int, fn js.Func, scope js.Value, ctor bool) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	mk := x.m.l.closure
	if ctor {
		mk = x.m.l.fnClosure
	}
	v, err := mk(t, name, length, fn, scope)
	x.err = err
	return v
}

func (x *run) null() js.Value {
	v, err := x.m.r.ToValue(nil)
	x.fail(err)
	return v
}

func (x *run) bool(b bool) js.Value { return x.m.r.Bool(b) }

// callK is o[key](...args): read at line:getCol (the [) and called at line:callCol (the ( ). A
// method of Interface.prototype's runs its Go body with no call in between.
func (x *run) callK(line, getCol, callCol int, o, key js.Value, expr string, args ...js.Value) js.Value {
	fn := x.getK(line, getCol, o, key)
	return x.callFn(line, callCol, fn, o, expr, args...)
}

// self is this[key](...args), for a method of node's that calls one of its own methods.
func (x *run) self(line, getCol, callCol int, this, key js.Value, desc string, args ...js.Value) js.Value {
	return x.callK(line, getCol, callCol, this, key, "this["+desc+"]", args...)
}

// selfA is self whose arguments args makes after the method is read, as node evaluates them.
func (x *run) selfA(line, getCol, callCol int, this, key js.Value, desc string, args func() []js.Value) js.Value {
	fn := x.getK(line, getCol, this, key)
	if x.err != nil {
		return js.Value{}
	}
	a := args()
	return x.callFn(line, callCol, fn, this, "this["+desc+"]", a...)
}

// toStr is ToString(v).
func (x *run) toStr(line, col int, v js.Value) js.Value {
	if x.err != nil || v.IsString() {
		return v
	}
	return x.do(line, col, func() (js.Value, error) {
		s, err := v.ToString()
		if err != nil {
			return js.Value{}, err
		}
		return x.m.r.ToValue(s)
	})
}

// is is v === s.
func is(v js.Value, s string) bool { return v.IsString() && v.String() == s }

// emit is o.emit(...args).
func (x *run) emit(line, col int, o js.Value, expr string, args ...js.Value) js.Value {
	return x.invoke(line, col, o, "emit", expr, args...)
}

// bodyOf is the Go body of fn when fn is a method of Interface.prototype's.
func (m *ifaceMod) bodyOf(fn js.Value) js.Func {
	if !fn.IsFunction() {
		return nil
	}
	if i, ok := fn.GetPrivateNumber(methodIndex); ok && int(i) < len(m.bodies) {
		return m.bodies[int(i)]
	}
	return nil
}

// lt is a < b.
func (x *run) lt(line, col int, a, b js.Value) bool {
	return x.cmp(line, col, a, b, x.m.r.LessThan)
}

// gt is a > b.
func (x *run) gt(line, col int, a, b js.Value) bool {
	return x.cmp(line, col, a, b, x.m.r.GreaterThan)
}

// le is a <= b.
func (x *run) le(line, col int, a, b js.Value) bool {
	return x.cmp(line, col, a, b, x.m.r.LessThanOrEqual)
}

// ge is a >= b.
func (x *run) ge(line, col int, a, b js.Value) bool {
	return x.cmp(line, col, a, b, x.m.r.GreaterThanOrEqual)
}

func (x *run) cmp(line, col int, a, b js.Value, op func(a, b js.Value) (bool, error)) bool {
	if x.err != nil {
		return false
	}
	if !a.IsNumber() || !b.IsNumber() {
		x.at(line, col)
	}
	out, err := op(a, b)
	x.err = err
	return out
}

// add is a + b.
func (x *run) add(line, col int, a, b js.Value) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	if a.IsString() && b.IsString() {
		v, err := x.m.r.Concat(a, b)
		x.err = err
		return v
	}
	return x.do(line, col, func() (js.Value, error) { return goutil.Add(x.m.r, a, b) })
}

// sub is a - b.
func (x *run) sub(line, col int, a, b js.Value) js.Value {
	return x.do(line, col, func() (js.Value, error) { return goutil.Sub(x.m.r, a, b) })
}

// num is the number a numeric operator with a Number on its other side takes of v: a BigInt is the
// TypeError of mixing the two.
func (x *run) num(line, col int, v js.Value) float64 {
	if x.err != nil {
		return 0
	}
	if v.IsNumber() {
		f, _ := v.ToNumber()
		return f
	}
	x.at(line, col)
	n, err := x.m.r.ToNumeric(v)
	if err != nil {
		x.err = err
		return 0
	}
	if n.IsBigInt() {
		x.err = x.m.r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
		return 0
	}
	f, _ := n.ToNumber()
	return f
}

func (x *run) number(f float64) js.Value { return x.m.r.Number(f) }

// str is the constant string s.
func (x *run) str(s string) js.Value { return x.m.l.key(s) }

// length is v.length: a string's units.
func (x *run) length(line, col int, v js.Value) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	if v.IsString() {
		n, err := v.Length()
		x.err = err
		return x.number(float64(n))
	}
	return x.get(line, col, v, "length")
}

// units are the UTF-16 code units of the string s.
func (x *run) units(s js.Value) []uint16 {
	if x.err != nil {
		return nil
	}
	u, err := s.AppendUnits(nil)
	x.err = err
	return u
}

// fromUnits is the string of the units.
func (x *run) fromUnits(u []uint16) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	v, err := x.m.r.StringFromUnits(u)
	x.err = err
	return v
}

// prim is the primordial fn called with args at line:col.
func (x *run) prim(line, col int, fn js.Value, args ...js.Value) js.Value {
	return x.do(line, col, func() (js.Value, error) { return x.m.r.Call(fn, js.Value{}, args...) })
}

// slice is StringPrototypeSlice(s, start[, end]).
func (x *run) slice(line, col int, s, start js.Value, end ...js.Value) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	e := js.Value{}
	if len(end) > 0 {
		e = end[0]
	}
	if s.IsString() && start.IsNumber() && (e.IsUndefined() || e.IsNumber()) {
		u := x.units(s)
		n := float64(len(u))
		from := relIndex(start, n)
		to := n
		if !e.IsUndefined() {
			to = relIndex(e, n)
		}
		if from >= to {
			return x.str("")
		}
		return x.fromUnits(u[int(from):int(to)])
	}
	args := []js.Value{s, start}
	if len(end) > 0 {
		args = append(args, e)
	}
	return x.prim(line, col, x.m.prim.slice, args...)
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
	if x.err != nil {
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
	return x.prim(line, col, x.m.prim.startsWith, s, search).ToBoolean()
}

// codePointAt is StringPrototypeCodePointAt(s, pos): undefined past the end.
func (x *run) codePointAt(line, col int, s, pos js.Value) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	if s.IsString() && (pos.IsNumber() || pos.IsUndefined()) {
		f, _ := pos.ToNumber()
		u := x.units(s)
		if math.IsNaN(f) {
			f = 0
		}
		i := math.Trunc(f)
		if i < 0 || i >= float64(len(u)) {
			return js.Value{}
		}
		c := rune(u[int(i)])
		if c >= 0xd800 && c <= 0xdbff && int(i)+1 < len(u) {
			if d := rune(u[int(i)+1]); d >= 0xdc00 && d <= 0xdfff {
				c = (c-0xd800)<<10 + (d - 0xdc00) + 0x10000
			}
		}
		return x.number(float64(c))
	}
	return x.prim(line, col, x.m.prim.codePointAt, s, pos)
}

// text is the string s, made for this call (str interns constants).
func (x *run) text(s string) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	v, err := x.m.r.ToValue(s)
	x.err = err
	return v
}

// sliceUnits is StringPrototypeSlice(s, from, to) for u, the units of s made a string: a string's
// slice is cut from u.
func (x *run) sliceUnits(line, col int, s js.Value, u []uint16, from, to int) js.Value {
	if s.IsString() {
		if from >= to {
			return x.str("")
		}
		return x.fromUnits(u[from:to])
	}
	if to == len(u) {
		return x.slice(line, col, s, x.number(float64(from)))
	}
	return x.slice(line, col, s, x.number(float64(from)), x.number(float64(to)))
}

// instanceOf is v instanceof ctor.
func (x *run) instanceOf(line, col int, v, ctor js.Value) bool {
	return x.do(line, col, func() (js.Value, error) {
		ok, err := x.m.r.InstanceOf(v, ctor)
		return x.m.r.Bool(ok), err
	}).ToBoolean()
}

// isNumber is v === n.
func isNumber(v js.Value, n float64) bool {
	if !v.IsNumber() {
		return false
	}
	f, _ := v.ToNumber()
	return f == n
}

// notObject is v === null || typeof v !== 'object'.
func notObject(v js.Value) bool { return v.IsNull() || v.TypeOf() != "object" }
