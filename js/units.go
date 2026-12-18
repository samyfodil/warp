package js

import "github.com/samyfodil/warp/internal/value"

// AppendUnits appends the UTF-16 code units of the string v to dst, decoded where the string lies in
// the arena, with no Go string in between; nothing when v is not a string.
func (v Value) AppendUnits(dst []uint16) ([]uint16, error) {
	if v.r == nil {
		return dst, nil
	}
	if v.r.faultErr != nil {
		return dst, v.r.faultErr
	}
	return v.r.vm.StringUnits(dst, v.val())
}

// Concat is the string a + b for two strings a and b (V8's String::Concat): a long result joins the
// two lazily, as the + operator does, rather than copying them.
func (r *Runtime) Concat(a, b Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	r.maybeCollect()
	x, err := r.raw(a)
	if err != nil {
		return Value{}, err
	}
	y, err := r.raw(b)
	if err != nil {
		return Value{}, err
	}
	for _, s := range [2]value.Value{x, y} {
		if !s.IsString() {
			return Value{}, r.ThrowTypeError("Concat: %s is not a string", r.vm.TypeOf(s))
		}
	}
	return r.wrapErr(r.vm.ConcatStrings(x, y))
}

// Substring is s.substring(from, to) for the string s: the code units between from and to, each
// clamped to the string, the smaller first, cut where s lies in the arena (V8's
// Factory::NewSubString).
func (r *Runtime) Substring(s Value, from, to int) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	r.maybeCollect()
	x, err := r.raw(s)
	if err != nil {
		return Value{}, err
	}
	if !x.IsString() {
		return Value{}, r.ThrowTypeError("Substring: %s is not a string", r.vm.TypeOf(x))
	}
	return r.wrapErr(r.vm.Substring(x, from, to))
}

// UTF8Length is the length of string v's UTF-8, a lone surrogate as U+FFFD (V8's String::Utf8Length);
// 0 for a value that is no string.
func (r *Runtime) UTF8Length(v Value) (int, error) {
	if r.faultErr != nil {
		return 0, r.faultErr
	}
	x, err := r.raw(v)
	if err != nil {
		return 0, err
	}
	n, err := r.vm.UTF8Length(x)
	return n, r.convertErr(err)
}

// StringFromUnits is a string holding the UTF-16 code units, written straight into the arena.
func (r *Runtime) StringFromUnits(units []uint16) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	r.maybeCollect()
	return r.wrapErr(r.vm.StringFromUnits(units))
}
