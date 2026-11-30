package js

import (
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/value"
)

// Fields is an object's internal fields (SetInternalFieldCount) found once, so a host that reads
// and writes several of them, as an embedder reads the fields V8 keeps at fixed slots of the object,
// pays for finding them once. It is valid while the object is: a host holds it for one call, never
// past it.
type Fields struct {
	r   *Runtime
	ctx uint32
	n   int
}

// Fields is v's internal fields, Len 0 for a value with none.
func (v Value) Fields() Fields {
	if v.r == nil || v.r.faultErr != nil {
		return Fields{}
	}
	ctx, n := v.r.vm.InternalFieldsOf(v.val())
	return Fields{r: v.r, ctx: ctx, n: n}
}

// Len is how many fields there are.
func (f Fields) Len() int { return f.n }

// Get is field i, undefined past the last field.
func (f Fields) Get(i int) Value {
	if uint(i) >= uint(f.n) {
		return Value{}
	}
	x, err := f.r.wrap(f.r.vm.ReadFieldAt(f.ctx, i))
	if err != nil {
		return Value{}
	}
	return x
}

// Number is field i as a number, false when there is no field i or it is not a number.
func (f Fields) Number(i int) (float64, bool) {
	if uint(i) >= uint(f.n) {
		return 0, false
	}
	x := f.r.vm.ReadFieldAt(f.ctx, i)
	if !x.IsNumber() {
		return 0, false
	}
	return x.Number(), true
}

// Set stores x in field i, a TypeError past the last field.
func (f Fields) Set(i int, x Value) error {
	if uint(i) >= uint(f.n) {
		if f.r == nil {
			return ErrZeroValue
		}
		return f.r.ThrowTypeError("no internal field %d", i)
	}
	raw, err := f.r.raw(x)
	if err != nil {
		return err
	}
	f.r.vm.WriteFieldAt(f.ctx, i, raw)
	return nil
}

// SetNumber stores the number x in field i, with no Value made; nothing past the last field.
func (f Fields) SetNumber(i int, x float64) {
	if uint(i) < uint(f.n) {
		f.r.vm.WriteFieldAt(f.ctx, i, value.Number(x))
	}
}

// A PropKey is a property name interned once (Runtime.PropKey): Value.GetProp and SetProp read and
// write it as Get and Set do the name, with no hashing of the name, and through an inline cache of
// where the name was last found as an own data property, as a property access in JS code has. The
// interned string lives while the PropKey does.
type PropKey struct {
	name  string
	key   Value
	plain bool
	ic    *uint32
}

// PropKey is name as a PropKey.
func (r *Runtime) PropKey(name string) (PropKey, error) {
	k, err := r.Key(name)
	if err != nil {
		return PropKey{}, err
	}
	return PropKey{name: name, key: k.Keep(), plain: jsruntime.PlainPropKey(name), ic: new(uint32)}, nil
}

// Name is the key's name.
func (k PropKey) Name() string { return k.name }

// Value is the key as the interned string.
func (k PropKey) Value() Value { return k.key }

// GetProp is v.Get(k.Name()).
func (v Value) GetProp(k PropKey) (Value, error) {
	if v.r != nil && v.r.faultErr != nil {
		return Value{}, v.r.faultErr
	}
	if k.plain && v.IsObject() {
		return v.r.wrapErr(v.r.vm.GetPropertyCached(v.val(), k.key.val().Ref(), k.ic))
	}
	return v.Get(k.name)
}

// SetProp is v.SetKey(k, x): strict-mode v[k] = x.
func (v Value) SetProp(k PropKey, x Value) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if !k.plain || !v.IsObject() {
		return v.SetKey(k.key, x)
	}
	raw, err := v.r.raw(x)
	if err != nil {
		return err
	}
	return v.r.convertErr(v.r.vm.SetPropertyCached(v.val(), k.key.val().Ref(), raw, k.ic))
}
