package js

import (
	"strconv"

	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/value"
)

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

// ToStringValue is ToString(v) as a string (V8's Value::ToString): a string is v itself, any other
// value is converted in the arena, an object's toString / valueOf / Symbol.toPrimitive run and their
// throw, or the TypeError a Symbol gets, returned as its *Exception.
func (r *Runtime) ToStringValue(v Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	x, err := r.raw(v)
	if err != nil {
		return Value{}, err
	}
	if x.IsString() && v.r == r {
		return v, nil
	}
	if !x.IsObject() && !x.IsSymbol() {
		r.maybeCollect()
		return r.wrapErr(r.vm.ToStringValue(x))
	}
	return r.op(func() (value.Value, error) { return r.vm.ToStringValue(x) })
}

// EqualsString reports whether v is a string holding the text s, compared where v lies in the arena.
func (v Value) EqualsString(s string) bool {
	if v.r == nil || v.r.faultErr != nil {
		return false
	}
	eq, err := v.r.vm.StringEquals(v.val(), s)
	return eq && err == nil
}

// A StringReader reads a string's UTF-16 code units where it lies in the arena (V8's
// String::ValueView). Reading them in order costs a step each.
type StringReader struct {
	v Value
	n int
}

// Reader is a reader of the string v's code units; it reads none for a value that is no string.
func (v Value) Reader() (StringReader, error) {
	if v.r == nil {
		return StringReader{}, nil
	}
	if v.r.faultErr != nil {
		return StringReader{}, v.r.faultErr
	}
	n, err := v.r.vm.StringUnitLength(v.val())
	if err != nil {
		return StringReader{}, v.r.convertErr(err)
	}
	// The length flattened the string, so a read allocates nothing and cannot fail.
	return StringReader{v: v, n: n}, nil
}

// Len is the string's length in code units.
func (s StringReader) Len() int { return s.n }

// At is the code unit at index i, which must be less than Len.
func (s StringReader) At(i int) uint16 {
	u, ok, err := s.v.r.vm.StringUnitAt(s.v.val(), i)
	if !ok || err != nil {
		panic("js: StringReader.At out of range")
	}
	return u
}

// A StringBuilder writes a string straight into the arena, for BuildString. As with a bufio.Writer,
// its first error sticks: later writes do nothing and return it, and BuildString returns it.
type StringBuilder struct {
	r   *Runtime
	b   jsruntime.StringBuilder
	err error
}

// BuildString is the string fn writes to b, written straight into an arena cell with no Go string in
// between. No collection runs while fn does; b is not to be kept.
func (r *Runtime) BuildString(fn func(b *StringBuilder) error) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	r.maybeCollect()
	if r.building == len(r.builders) {
		r.builders = append(r.builders, &StringBuilder{r: r})
	}
	b := r.builders[r.building]
	r.building++
	b.err = nil
	r.vm.InitStringBuilder(&b.b)
	r.vm.HoldCollection()
	defer func() {
		r.vm.ReleaseCollection()
		r.building--
	}()
	if err := fn(b); err != nil {
		return Value{}, err
	}
	if b.err != nil {
		return Value{}, b.err
	}
	return r.wrapErr(b.b.Finish())
}

func (b *StringBuilder) stick(err error) error {
	if err != nil {
		b.err = b.r.convertErr(err)
	}
	return b.err
}

// WriteString appends the text s.
func (b *StringBuilder) WriteString(s string) error {
	if b.err != nil {
		return b.err
	}
	return b.stick(b.b.WriteString(s))
}

// WriteUnit appends the UTF-16 code unit u; a low surrogate after a high one joins it into a pair.
func (b *StringBuilder) WriteUnit(u uint16) error {
	if b.err != nil {
		return b.err
	}
	return b.stick(b.b.WriteUnit(u))
}

// WriteInt appends n in decimal.
func (b *StringBuilder) WriteInt(n int64) error {
	if b.err != nil {
		return b.err
	}
	var digits [20]byte
	return b.stick(b.b.Write(strconv.AppendInt(digits[:0], n, 10)))
}

// WriteValue appends the text of the string v; nothing for a value that is no string.
func (b *StringBuilder) WriteValue(v Value) error {
	if b.err != nil {
		return b.err
	}
	x, err := b.r.raw(v)
	if err != nil {
		b.err = err
		return err
	}
	return b.stick(b.b.WriteValue(x))
}

// WriteSlice appends code units [lo, hi) of the string v, both clamped to it (v.substring(lo, hi)
// with lo <= hi); nothing for a value that is no string.
func (b *StringBuilder) WriteSlice(v Value, lo, hi int) error {
	if b.err != nil {
		return b.err
	}
	x, err := b.r.raw(v)
	if err != nil {
		b.err = err
		return err
	}
	return b.stick(b.b.WriteSlice(x, lo, hi))
}

// StringFromUnits is a string holding the UTF-16 code units, written straight into the arena.
func (r *Runtime) StringFromUnits(units []uint16) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	r.maybeCollect()
	return r.wrapErr(r.vm.StringFromUnits(units))
}
