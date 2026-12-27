package runtime

// Embedding entry points over string cells: an embedder reads, compares and builds strings where
// they lie in the arena, with no Go string in between.

import (
	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/value"
)

// ToStringValue is ToString(v) as a string value (V8's Value::ToString): a string passes through,
// anything else is converted in the arena, a throw returned as the thrown error.
func (vm *VM) ToStringValue(v value.Value) (value.Value, error) { return vm.toStringValue(v) }

// StringEquals reports whether v is a string holding the text s.
func (vm *VM) StringEquals(v value.Value, s string) (bool, error) {
	if !v.IsString() {
		return false, nil
	}
	return arenastr.EqualString(vm.mem, v.Ref(), s)
}

// AppendString appends the bytes of the string v to dst, read where it lies; nothing for a value that
// is no string.
func (vm *VM) AppendString(dst []byte, v value.Value) ([]byte, error) {
	if !v.IsString() {
		return dst, nil
	}
	s, err := arenastr.View(vm.mem, v.Ref())
	if err != nil {
		return dst, err
	}
	return append(dst, s...), nil
}

// StringUnitLength is the string v's length in UTF-16 code units, 0 for a value that is no string.
func (vm *VM) StringUnitLength(v value.Value) (int, error) {
	if !v.IsString() {
		return 0, nil
	}
	return arenastr.UnitLen(vm.mem, v.Ref())
}

// StringUnitAt is the UTF-16 code unit at index i of the string v (charCodeAt), false when i is out
// of range or v is no string. Reading a long string's units in order costs a step each.
func (vm *VM) StringUnitAt(v value.Value, i int) (uint16, bool, error) {
	if !v.IsString() {
		return 0, false, nil
	}
	return arenastr.UnitAt(vm.mem, v.Ref(), i)
}

// A StringBuilder writes a string straight into an arena cell. Its cell is not a root: no
// collection may run between Init and Finish (HoldCollection).
type StringBuilder struct {
	vm *VM
	b  arenastr.Builder
}

// InitStringBuilder starts b empty.
func (vm *VM) InitStringBuilder(b *StringBuilder) {
	b.vm = vm
	b.b.Init(vm.mem)
}

// WriteString appends the text s.
func (b *StringBuilder) WriteString(s string) error { return b.b.WriteString(s) }

// Write appends the UTF-8 text p.
func (b *StringBuilder) Write(p []byte) error { return b.b.Write(p) }

// WriteUnit appends the UTF-16 code unit u; a low surrogate after a high one joins it into a pair.
func (b *StringBuilder) WriteUnit(u uint16) error { return b.b.WriteUnit(u) }

// WriteValue appends the text of the string v; nothing for a value that is no string.
func (b *StringBuilder) WriteValue(v value.Value) error {
	if !v.IsString() {
		return nil
	}
	return b.b.WriteRef(v.Ref())
}

// WriteSlice appends code units [lo, hi) of the string v, both clamped to it; nothing for a value
// that is no string.
func (b *StringBuilder) WriteSlice(v value.Value, lo, hi int) error {
	if !v.IsString() {
		return nil
	}
	return b.b.WriteSlice(v.Ref(), lo, hi)
}

// Finish is the string written; b is empty afterwards.
func (b *StringBuilder) Finish() (value.Value, error) {
	ref, err := b.b.Finish()
	if err != nil {
		return value.Undefined, err
	}
	return value.NewString(ref), nil
}
