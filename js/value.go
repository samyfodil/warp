package js

import (
	"math/big"
	"strconv"
	"strings"
	"sync/atomic"

	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/value"
)

// Value is a JS value. The zero Value is undefined. A Value that references the heap keeps what it
// references alive for as long as Go holds it (see the package comment), so it may be stored freely;
// it may only be used with the Runtime that produced it, from that Runtime's goroutine.
type Value struct {
	r *Runtime
	v value.Value
	p *pin
}

// Runtime returns the Runtime v belongs to (nil for the zero Value).
func (v Value) Runtime() *Runtime { return v.r }

func (v Value) kind() uint64 {
	if v.r == nil {
		return value.KindUndefined
	}
	return v.v.Kind
}

// IsUndefined reports v === undefined.
func (v Value) IsUndefined() bool { return v.kind() == value.KindUndefined }

// IsNull reports v === null.
func (v Value) IsNull() bool { return v.kind() == value.KindNull }

// IsNullish reports v == null (undefined or null).
func (v Value) IsNullish() bool { return v.IsUndefined() || v.IsNull() }

// IsString reports typeof v === "string".
func (v Value) IsString() bool { return v.kind() == value.KindString }

// IsNumber reports typeof v === "number".
func (v Value) IsNumber() bool { return v.r != nil && v.v.IsNumber() }

// IsBool reports typeof v === "boolean".
func (v Value) IsBool() bool { return v.kind() == value.KindBool }

// IsBigInt reports typeof v === "bigint".
func (v Value) IsBigInt() bool { return v.kind() == value.KindBigInt }

// IsSymbol reports typeof v === "symbol".
func (v Value) IsSymbol() bool { return v.kind() == value.KindSymbol }

// IsObject reports whether v is an object, functions included.
func (v Value) IsObject() bool { return v.r != nil && v.v.IsObjectLike() }

// IsFunction reports typeof v === "function".
func (v Value) IsFunction() bool { return v.kind() == value.KindFunction }

// IsArray is Array.isArray(v).
func (v Value) IsArray() bool {
	if v.r != nil && v.r.faultErr != nil {
		return false
	}
	if !v.IsObject() {
		return false
	}
	is, err := v.r.vm.IsArray(v.val())
	return err == nil && is
}

// IsArrayBufferView is ArrayBuffer.isView(v): a typed array or a DataView.
func (v Value) IsArrayBufferView() bool {
	if v.r != nil && v.r.faultErr != nil {
		return false
	}
	if !v.IsObject() {
		return false
	}
	return v.r.vm.IsArrayBufferView(v.val())
}

// IsCodeLike is V8's Object::IsCodeLike: v is an instance of a code-like template
// (ObjectTemplate.SetCodeLike).
func (v Value) IsCodeLike() bool {
	if v.r == nil || v.r.faultErr != nil || !v.IsObject() {
		return false
	}
	return v.r.vm.IsCodeLike(v.val())
}

// IsPromise is V8's Value::IsPromise: v is a promise, of %Promise% or a subclass.
func (v Value) IsPromise() bool {
	if v.r == nil || v.r.faultErr != nil || !v.IsObject() {
		return false
	}
	_, _, ok := v.r.vm.PromiseState(v.val())
	return ok
}

// TypeOf is `typeof v`.
func (v Value) TypeOf() string {
	if v.r != nil && v.r.faultErr != nil {
		return ""
	}
	if v.r == nil {
		return "undefined"
	}
	return v.r.vm.TypeOf(v.val())
}

// String is ToString(v), with String(symbol)'s rendering for a symbol (ToString would throw).
func (v Value) String() string {
	if v.r != nil && v.r.faultErr != nil {
		return ""
	}
	if v.r == nil {
		return "undefined"
	}
	if s, ok := v.r.vm.StringContent(v.val()); ok {
		return s
	}
	if v.IsSymbol() || v.IsObject() {
		return v.r.describe(v.val())
	}
	return v.r.vm.ToString(v.val())
}

// AppendString appends String() of v to dst. A string's bytes are copied from where it lies in the
// arena, with no Go string in between, for a host that parses, compares or forwards the text
// without keeping it.
func (v Value) AppendString(dst []byte) ([]byte, error) {
	if v.r != nil && v.r.faultErr != nil {
		return dst, v.r.faultErr
	}
	if !v.IsString() {
		return append(dst, v.String()...), nil
	}
	dst, err := v.r.vm.AppendString(dst, v.val())
	return dst, v.r.convertErr(err)
}

// ToNumber is ToNumber(v) as a float64. For an object it runs valueOf / toString /
// Symbol.toPrimitive; if one of those throws (or v is a BigInt or a Symbol) it returns the
// *Exception, which a host function returning it propagates as the JS throw it is.
func (v Value) ToNumber() (float64, error) {
	if v.r != nil && v.r.faultErr != nil {
		return 0, v.r.faultErr
	}
	if v.r == nil {
		return nan(), nil
	}
	if v.v.IsNumber() {
		return v.v.Number(), nil
	}
	if v.IsObject() || v.IsBigInt() || v.IsSymbol() {
		var n float64
		err := v.r.opErr(func() (err error) {
			n, err = v.r.vm.ToNumberOrThrow(v.val())
			return err
		})
		if err != nil {
			return nan(), err
		}
		return n, nil
	}
	return v.r.vm.ToNumber(v.val()), nil
}

// ToInteger is ToIntegerOrInfinity(v), clamped to int64.
func (v Value) ToInteger() (int64, error) {
	if v.r != nil && v.r.faultErr != nil {
		return 0, v.r.faultErr
	}
	n, err := v.ToNumber()
	return toInteger(n), err
}

// ToInt32 is ToInt32(v), V8's Value::Int32Value: ToNumber, which may run the object's conversion
// and throw, then the wrap to 32 bits.
func (v Value) ToInt32() (int32, error) {
	n, err := v.ToNumber()
	if err != nil {
		return 0, err
	}
	return value.ToInt32(n), nil
}

// ToBoolean is ToBoolean(v).
func (v Value) ToBoolean() bool {
	if v.r != nil && v.r.faultErr != nil {
		return false
	}
	if v.r == nil {
		return false
	}
	return v.r.vm.ToBoolean(v.val())
}

// ToBigInt returns a BigInt's value; nil when v is not a BigInt.
func (v Value) ToBigInt() *big.Int {
	if v.r != nil && v.r.faultErr != nil {
		return nil
	}
	if !v.IsBigInt() {
		return nil
	}
	n, ok := new(big.Int).SetString(strings.TrimSuffix(v.r.vm.ToString(v.val()), "n"), 10)
	if !ok {
		return nil
	}
	return n
}

// Export converts v to a plain Go value: nil for undefined and null, string, bool, float64, *big.Int;
// an array → []any and any other object → map[string]any of its own enumerable string-keyed
// properties, both converted recursively (a cycle stays a cycle); a Date → time.Time; a function or a
// symbol → nil. Runtime.ExportTo converts into a typed Go value instead.
func (v Value) Export() any {
	if v.r != nil && v.r.faultErr != nil {
		return nil
	}
	switch {
	case v.IsString():
		return v.String()
	case v.IsBool():
		return v.ToBoolean()
	case v.IsNumber():
		return v.v.Number()
	case v.IsBigInt():
		return v.ToBigInt()
	case v.IsObject():
		return v.exportDeep()
	}
	return nil
}

// StrictEquals is v === o.
func (v Value) StrictEquals(o Value) bool {
	if v.r != nil && v.r.faultErr != nil {
		return false
	}
	if v.IsNumber() && o.IsNumber() {
		return v.v.Number() == o.v.Number()
	}
	if v.IsString() && o.IsString() {
		if v.r == o.r {
			return v.r.vm.StrictEquals(v.val(), o.val())
		}
		return v.String() == o.String()
	}
	if v.IsBigInt() && o.IsBigInt() {
		return v.ToBigInt().Cmp(o.ToBigInt()) == 0
	}
	return v.SameAs(o)
}

// SameAs is Object.is(v, o) (SameValue).
func (v Value) SameAs(o Value) bool {
	if v.r != nil && v.r.faultErr != nil {
		return false
	}
	if v.r == nil || o.r == nil {
		return v.kind() == o.kind() && (v.r == nil || v.IsUndefined()) && (o.r == nil || o.IsUndefined())
	}
	return v.r.vm.SameValue(v.val(), o.val())
}

// Private is a key for private values on objects (V8's v8::Private): Go keeps a JS value with the
// object that owns it, traced by the collector with the object (where a Value Go holds is a root, see
// SetHostData) and invisible to scripts, reflection and proxies. Keys from NewPrivate are distinct
// even when their names are equal.
type Private struct {
	key string
	id  uint64 // its slot in each Runtime's interned keys
}

var privateSeq atomic.Uint64

// NewPrivate makes a private key; name is for diagnostics.
func NewPrivate(name string) Private {
	id := privateSeq.Add(1)
	return Private{key: name + "#" + strconv.FormatUint(id, 10), id: id}
}

// privKey is a Private's interned key in one Runtime and the entry indexes it was found at last.
type privKey struct {
	ref uint32
	at  [2]uint32
}

// privateKey is p's interned key in r, made on its first use there.
func (r *Runtime) privateKey(p Private) (uint32, error) {
	k, err := r.privSlot(p)
	if err != nil {
		return 0, err
	}
	return k.ref, nil
}

// privSlot is p's privKey in r.
func (r *Runtime) privSlot(p Private) (*privKey, error) {
	if p.id < uint64(len(r.privKeys)) && r.privKeys[p.id].ref != 0 {
		return &r.privKeys[p.id], nil
	}
	k, err := r.vm.PrivateKey(p.key)
	if err != nil {
		return nil, err
	}
	if p.id >= uint64(len(r.privKeys)) {
		r.privKeys = append(r.privKeys, make([]privKey, p.id+1-uint64(len(r.privKeys)))...)
	}
	r.privKeys[p.id].ref = k
	return &r.privKeys[p.id], nil
}

// GetPrivate reads v's private value for p (V8's Object::GetPrivate): undefined when it has none.
func (v Value) GetPrivate(p Private) (Value, error) {
	if v.r != nil && v.r.faultErr != nil {
		return Value{}, v.r.faultErr
	}
	if v.r == nil {
		return Value{}, nil
	}
	k, err := v.r.privSlot(p)
	if err != nil {
		return Value{}, v.r.engineErr(err)
	}
	x, _ := v.r.vm.GetPrivateAt(v.val(), k.ref, &k.at)
	return v.r.wrap(x)
}

// GetPrivateNumber is v's private value for p as a number, false when it has none or it is not a
// number: a host's counters and flags in private slots, read with no Value made.
func (v Value) GetPrivateNumber(p Private) (float64, bool) {
	if v.r == nil || v.r.faultErr != nil {
		return 0, false
	}
	k, err := v.r.privSlot(p)
	if err != nil {
		return 0, false
	}
	x, ok := v.r.vm.GetPrivateAt(v.val(), k.ref, &k.at)
	if !ok || !x.IsNumber() {
		return 0, false
	}
	return x.Number(), true
}

// HasPrivate reports whether v has a private value for p (V8's Object::HasPrivate).
func (v Value) HasPrivate(p Private) bool {
	if v.r == nil || v.r.faultErr != nil {
		return false
	}
	k, err := v.r.privSlot(p)
	if err != nil {
		return false
	}
	_, ok := v.r.vm.GetPrivateAt(v.val(), k.ref, &k.at)
	return ok
}

// SetPrivate sets v's private value for p (V8's Object::SetPrivate). v must be an object.
func (v Value) SetPrivate(p Private, x Value) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	raw, err := v.r.raw(x)
	if err != nil {
		return err
	}
	k, err := v.r.privSlot(p)
	if err != nil {
		return v.r.engineErr(err)
	}
	return v.r.convertErr(v.r.vm.SetPrivateAt(v.val(), k.ref, raw, &k.at))
}

// SetInternalFieldCount gives v, an object a host constructs, n internal fields, every one undefined
// (V8's ObjectTemplate::SetInternalFieldCount for the objects of a template): value slots kept with
// the object in the arena and traced with it, invisible to scripts, read and written by index with no
// key lookup. A host gives them as it makes the object, before its private values, so every object of
// the kind finds them at one place. An object that already has internal fields keeps them.
func (v Value) SetInternalFieldCount(n int) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	return v.r.convertErr(v.r.vm.SetInternalFieldCount(v.val(), n))
}

// InternalFieldCount is how many internal fields v has (V8's Object::InternalFieldCount), 0 for a
// value with none.
func (v Value) InternalFieldCount() int {
	if v.r == nil || v.r.faultErr != nil {
		return 0
	}
	return v.r.vm.InternalFieldCount(v.val())
}

// GetInternalField is v's internal field i (V8's Object::GetInternalField): undefined when v has no
// field i.
func (v Value) GetInternalField(i int) (Value, error) {
	r := v.r
	if r == nil {
		return Value{}, nil
	}
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	o := v.val()
	if o.IsObjectLike() {
		if ctx, n, ok := r.vm.CachedInternalFields(o.Ref()); ok && uint(i) < uint(n) {
			return r.wrap(r.vm.ReadFieldAt(ctx, i))
		}
	}
	x, _ := r.vm.GetInternalField(o, i)
	return r.wrap(x)
}

// GetInternalFieldNumber is v's internal field i as a number, false when v has no field i or it is not
// a number: a host's counters and flags, read with no Value made.
func (v Value) GetInternalFieldNumber(i int) (float64, bool) {
	r := v.r
	if r == nil || r.faultErr != nil {
		return 0, false
	}
	o := v.val()
	if o.IsObjectLike() {
		if ctx, n, ok := r.vm.CachedInternalFields(o.Ref()); ok && uint(i) < uint(n) {
			if x := r.vm.ReadFieldAt(ctx, i); x.IsNumber() {
				return x.Number(), true
			}
			return 0, false
		}
	}
	x, ok := r.vm.GetInternalField(o, i)
	if !ok || !x.IsNumber() {
		return 0, false
	}
	return x.Number(), true
}

// SetInternalField stores x in v's internal field i (V8's Object::SetInternalField), a TypeError when
// v has no field i.
func (v Value) SetInternalField(i int, x Value) error {
	r := v.r
	if r == nil {
		return ErrZeroValue
	}
	if r.faultErr != nil {
		return r.faultErr
	}
	raw, err := r.raw(x)
	if err != nil {
		return err
	}
	o := v.val()
	if o.IsObjectLike() {
		if ctx, n, ok := r.vm.CachedInternalFields(o.Ref()); ok && uint(i) < uint(n) {
			r.vm.WriteFieldAt(ctx, i, raw)
			return nil
		}
	}
	return r.convertErr(r.vm.SetInternalField(o, i, raw))
}

// SetInternalFieldNumber stores the number f in v's internal field i with no Value made, the write
// GetInternalFieldNumber reads: a host's counters and flags. A TypeError when v has no field i.
func (v Value) SetInternalFieldNumber(i int, f float64) error {
	r := v.r
	if r == nil {
		return ErrZeroValue
	}
	if r.faultErr != nil {
		return r.faultErr
	}
	o := v.val()
	if o.IsObjectLike() {
		if ctx, n, ok := r.vm.CachedInternalFields(o.Ref()); ok && uint(i) < uint(n) {
			r.vm.WriteFieldAt(ctx, i, value.Number(f))
			return nil
		}
	}
	return r.convertErr(r.vm.SetInternalField(o, i, value.Number(f)))
}

// ToString is ToString(v): an object's toString / valueOf / Symbol.toPrimitive run, and their throw,
// or the TypeError a Symbol gets, is returned as its *Exception.
func (v Value) ToString() (string, error) {
	if v.r != nil && v.r.faultErr != nil {
		return "", v.r.faultErr
	}
	if v.r == nil {
		return "undefined", nil
	}
	if s, ok := v.r.vm.StringContent(v.val()); ok {
		return s, nil
	}
	if !v.IsObject() && !v.IsSymbol() {
		return v.r.vm.ToString(v.val()), nil
	}
	var s string
	err := v.r.opErr(func() (err error) {
		s, err = v.r.vm.ToStringOrThrow(v.val())
		return err
	})
	return s, err
}

// Get reads v[key]. On a primitive it reads through the wrapper prototype ("abc".length); on
// undefined or null it returns undefined rather than throwing. A getter's throw is returned as its
// *Exception.
func (v Value) Get(key string) (Value, error) {
	if v.r != nil && v.r.faultErr != nil {
		return Value{}, v.r.faultErr
	}
	if v.IsObject() {
		return v.r.wrapErr(v.r.vm.GetProperty(v.val(), key))
	}
	if v.IsNullish() {
		return Value{}, nil
	}
	return v.r.op(func() (value.Value, error) {
		k, err := v.r.str(key)
		if err != nil {
			return value.Undefined, err
		}
		return v.r.vm.ObjectGet(v.val(), k)
	})
}

// Has is `key in v` (V8's Object::Has), for a string or any property key; v not an object throws
// the TypeError `in` throws.
func (v Value) Has(key any) (bool, error) {
	if v.r != nil && v.r.faultErr != nil {
		return false, v.r.faultErr
	}
	if v.r == nil {
		return false, ErrZeroValue
	}
	kv, err := v.r.keyOf(key)
	if err != nil {
		return false, err
	}
	k, err := v.r.raw(kv)
	if err != nil {
		return false, err
	}
	var has bool
	err = v.r.opErr(func() (err error) {
		has, err = v.r.vm.ObjectHas(v.val(), k)
		return err
	})
	return has, err
}

// PropertyDescriptor is an own property's complete descriptor: Value for a data property, Get and Set
// for an accessor (Accessor true), and its attributes.
type PropertyDescriptor struct {
	Value, Get, Set                              Value
	Accessor, Writable, Enumerable, Configurable bool
}

// OwnPropertyDescriptor is Object.getOwnPropertyDescriptor(v, key) as V8's
// Object::GetOwnPropertyDescriptor reads it: ok is false when v has no own property key. A proxy's
// comes from its getOwnPropertyDescriptor trap; a module namespace's export still in its TDZ throws.
func (v Value) OwnPropertyDescriptor(key Value) (d PropertyDescriptor, ok bool, err error) {
	if v.r != nil && v.r.faultErr != nil {
		return d, false, v.r.faultErr
	}
	if v.r == nil {
		return d, false, ErrZeroValue
	}
	r := v.r
	k, err := r.raw(key)
	if err != nil {
		return d, false, err
	}
	desc, err := r.op(func() (value.Value, error) { return r.vm.OwnPropertyDescriptor(v.val(), k) })
	if err != nil || desc.IsUndefined() {
		return d, false, err
	}
	val, get, set, accessor, w, e, c := r.vm.DescriptorFields(desc.val())
	d = PropertyDescriptor{Accessor: accessor, Writable: w, Enumerable: e, Configurable: c}
	if accessor {
		d.Get, d.Set = r.value(get), r.value(set)
	} else {
		d.Value = r.value(val)
	}
	return d, true, nil
}

// GetKey reads v[key] for any property key (a symbol, say).
func (v Value) GetKey(key Value) (Value, error) {
	if v.r != nil && v.r.faultErr != nil {
		return Value{}, v.r.faultErr
	}
	if v.IsNullish() {
		return Value{}, nil
	}
	k, err := v.r.raw(key)
	if err != nil {
		return Value{}, err
	}
	if x, ok, err := v.r.vm.GetKeyCached(v.val(), k); ok {
		return v.r.wrapErr(x, err)
	}
	if x, _, ok := v.r.vm.PrivateSymbolGet(v.val(), k); ok {
		return v.r.wrap(x)
	}
	return v.r.op(func() (value.Value, error) { return v.r.vm.ObjectGet(v.val(), k) })
}

// Push is Array.prototype.push.call(v, ...xs), unaffected by a script that replaced it.
func (v Value) Push(xs ...Value) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	var buf [4]value.Value
	raws := buf[:0]
	for _, x := range xs {
		raw, err := v.r.raw(x)
		if err != nil {
			return err
		}
		raws = append(raws, raw)
	}
	// Each element a plain store at the length while one is (push's Set of the element and then
	// of the length), the rest by push itself.
	if n, ok := v.r.vm.ArrayLength(v.val()); ok {
		for len(raws) > 0 && v.r.vm.SetDenseElement(v.val(), int64(n), raws[0]) {
			raws, n = raws[1:], n+1
		}
		if len(raws) == 0 {
			return nil
		}
	}
	return v.r.opErr(func() error { return v.r.vm.ArrayPush(v.val(), raws...) })
}

// GetIndex is v[i] (V8's Object::Get with an index); a present element of an array is read directly.
func (v Value) GetIndex(i int64) (Value, error) {
	if v.r != nil && v.r.faultErr != nil {
		return Value{}, v.r.faultErr
	}
	if v.r == nil {
		return Value{}, ErrZeroValue
	}
	if x, ok := v.r.vm.DenseElement(v.val(), i); ok {
		return v.r.wrap(x)
	}
	if v.IsNullish() {
		return Value{}, nil
	}
	return v.r.op(func() (value.Value, error) { return v.r.vm.ObjectGet(v.val(), value.Number(float64(i))) })
}

// Shift is Array.prototype.shift.call(v), unaffected by a script that replaced it.
func (v Value) Shift() (Value, error) {
	if v.r != nil && v.r.faultErr != nil {
		return Value{}, v.r.faultErr
	}
	if v.r == nil {
		return Value{}, ErrZeroValue
	}
	return v.r.op(func() (value.Value, error) { return v.r.vm.ArrayShift(v.val()) })
}

// Length is LengthOfArrayLike(v), the length Array.prototype's methods read.
func (v Value) Length() (int64, error) {
	if v.r != nil && v.r.faultErr != nil {
		return 0, v.r.faultErr
	}
	if v.r == nil {
		return 0, ErrZeroValue
	}
	if n, ok := v.r.vm.ArrayLength(v.val()); ok {
		return int64(n), nil
	}
	var n int64
	err := v.r.opErr(func() (err error) {
		n, err = v.r.vm.LengthOf(v.val())
		return err
	})
	return n, err
}

// Set assigns v[key] = x (x through ToValue).
func (v Value) Set(key string, x any) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	if !v.IsObject() {
		return v.setError(key)
	}
	val, err := v.r.ToValue(x)
	if err != nil {
		return err
	}
	return v.r.convertErr(v.r.vm.SetProperty(v.val(), key, val.val()))
}

// setError is what strict code's v[key] = x throws for a v that is no object, in V8's words.
func (v Value) setError(key string) error {
	if v.IsNullish() {
		return v.r.ThrowTypeError("Cannot set properties of %s (setting '%s')", v.String(), key)
	}
	return v.r.ThrowTypeError("Cannot create property '%s' on %s '%s'", key, v.TypeOf(), v.String())
}

// SetKey assigns v[key] = x for any property key.
func (v Value) SetKey(key Value, x any) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	val, err := v.r.ToValue(x)
	if err != nil {
		return err
	}
	k, err := v.r.raw(key)
	if err != nil {
		return err
	}
	return v.setKey(k, val.val())
}

// SetKeyValue is SetKey for an x that is already a Value: it boxes nothing, where SetKey's any
// parameter allocates for every Value passed to it.
func (v Value) SetKeyValue(key, x Value) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	val, err := v.r.raw(x)
	if err != nil {
		return err
	}
	k, err := v.r.raw(key)
	if err != nil {
		return err
	}
	return v.setKey(k, val)
}

// setKey is v[k] = x, as strict code assigns it: for a private symbol k too, which a proxy v refuses
// as V8 does (SetPrivateSymbol is the embedder's write that does not).
func (v Value) setKey(k, x value.Value) error {
	if v.IsObject() {
		if ok, err := v.r.vm.SetKeyCached(v.val(), k, x); ok {
			return v.r.convertErr(err)
		}
	}
	return v.r.opErr(func() error { return v.r.vm.ObjectSet(v.val(), k, x) })
}

// SetPrivateSymbol sets v's element for key, a private symbol NewPrivateSymbol made (V8's
// Object::SetPrivate): it is added whatever v's extensibility, a proxy included, and runs no code.
// It is an error when v is not an object or key not a private symbol.
func (v Value) SetPrivateSymbol(key, x Value) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	if !v.IsObject() {
		return v.r.ThrowTypeError("SetPrivateSymbol on %s", v.TypeOf())
	}
	val, err := v.r.raw(x)
	if err != nil {
		return err
	}
	k, err := v.r.raw(key)
	if err != nil {
		return err
	}
	ok, err := v.r.vm.PrivateSymbolPut(v.val(), k, val)
	if !ok {
		return v.r.ThrowTypeError("SetPrivateSymbol: %s is no private symbol", key.String())
	}
	return v.r.convertErr(err)
}

// SetValue is Set for an x that is already a Value, boxing nothing.
func (v Value) SetValue(key string, x Value) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	if !v.IsObject() {
		return v.setError(key)
	}
	val, err := v.r.raw(x)
	if err != nil {
		return err
	}
	return v.r.convertErr(v.r.vm.SetProperty(v.val(), key, val))
}

// SetIndex assigns v[i] = x (V8's Object::Set with an index). Unlike SetKey, which takes any Go
// value, it boxes nothing and converts nothing.
func (v Value) SetIndex(i int64, x Value) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	if !v.IsObject() {
		return v.setError(strconv.FormatInt(i, 10))
	}
	raw, err := v.r.raw(x)
	if err != nil {
		return err
	}
	if v.r.vm.SetDenseElement(v.val(), i, raw) {
		return nil
	}
	return v.r.opErr(func() error { return v.r.vm.ObjectSet(v.val(), value.Number(float64(i)), raw) })
}

// Delete is `delete v[key]`.
func (v Value) Delete(key string) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	k, err := v.r.str(key)
	if err != nil {
		return v.r.convertErr(err)
	}
	return v.r.opErr(func() error { return v.r.vm.ObjectDelete(v.val(), k) })
}

// DeleteKey is Delete for a key that is a value: strict-mode delete v[key], a string, symbol or
// other value made a property key.
func (v Value) DeleteKey(key Value) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	k, err := v.r.raw(key)
	if err != nil {
		return err
	}
	return v.r.opErr(func() error { return v.r.vm.ObjectDelete(v.val(), k) })
}

// Keys is Object.keys(v).
func (v Value) Keys() ([]string, error) {
	if v.r != nil && v.r.faultErr != nil {
		return nil, v.r.faultErr
	}
	if v.r == nil {
		return nil, ErrZeroValue
	}
	var keys []string
	err := v.r.opErr(func() (err error) {
		keys, err = v.r.vm.ObjectKeys(v.val())
		return err
	})
	return keys, err
}

// DefineDataProperty is Object.defineProperty(v, key, {value, writable, enumerable, configurable}).
// key is a string or a symbol Value.
func (v Value) DefineDataProperty(key any, val Value, writable, enumerable, configurable bool) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	r := v.r
	k, err := r.keyOf(key)
	if err != nil {
		return err
	}
	x, err := r.raw(val)
	if err != nil {
		return err
	}
	return r.opErr(func() error {
		return r.vm.DefineOwnProperty(v.val(), k.val(), jsruntime.PropertyDescriptor{Value: x, Writable: writable,
			Enumerable: enumerable, Configurable: configurable, HasValue: true, HasWritable: true,
			HasEnumerable: true, HasConfigurable: true})
	})
}

// CopyDataProperties copies source's own enumerable properties onto v as data properties, as
// `{ ...source }` does (CopyDataProperties): getters on source run, setters on v's prototypes do
// not. A string source gives its characters; any other primitive, and a nullish one, nothing.
func (v Value) CopyDataProperties(source Value) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	r := v.r
	src, err := r.raw(source)
	if err != nil {
		return err
	}
	return r.opErr(func() error { return r.vm.CopyDataProperties(v.val(), src) })
}

// DefineAccessorProperty is Object.defineProperty(v, key, {get, set, enumerable, configurable}); an
// undefined getter or setter is left out.
func (v Value) DefineAccessorProperty(key any, getter, setter Value, enumerable, configurable bool) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	r := v.r
	k, err := r.keyOf(key)
	if err != nil {
		return err
	}
	get, err := r.raw(getter)
	if err != nil {
		return err
	}
	set, err := r.raw(setter)
	if err != nil {
		return err
	}
	return r.opErr(func() error {
		return r.vm.DefineOwnProperty(v.val(), k.val(), jsruntime.PropertyDescriptor{Get: get, Set: set,
			Enumerable: enumerable, Configurable: configurable, HasGet: get != value.Undefined,
			HasSet: set != value.Undefined, HasEnumerable: true, HasConfigurable: true})
	})
}

// Prototype is Object.getPrototypeOf(v).
func (v Value) Prototype() (Value, error) {
	if v.r != nil && v.r.faultErr != nil {
		return Value{}, v.r.faultErr
	}
	if v.r == nil {
		return Value{}, ErrZeroValue
	}
	if p, ok := v.r.vm.OrdinaryPrototype(v.val()); ok {
		return v.r.wrap(p)
	}
	return v.r.op(func() (value.Value, error) { return v.r.vm.ObjectGetPrototype(v.val()) })
}

// SetPrototype is Object.setPrototypeOf(v, proto).
func (v Value) SetPrototype(proto Value) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	p, err := v.r.raw(proto)
	if err != nil {
		return err
	}
	return v.r.opErr(func() error { return v.r.vm.ObjectSetPrototype(v.val(), p) })
}

// SetIntegrityLevel freezes v, or seals it when frozen is false, as Object.freeze and Object.seal
// do (V8's Object::SetIntegrityLevel).
func (v Value) SetIntegrityLevel(frozen bool) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	return v.r.convertErr(v.r.vm.SetIntegrityLevel(v.val(), frozen))
}

// Call calls v as a function.
func (v Value) Call(this Value, args ...Value) (Value, error) {
	if v.r != nil && v.r.faultErr != nil {
		return Value{}, v.r.faultErr
	}
	if v.r == nil {
		return Value{}, &EngineError{errNotFunction}
	}
	return v.r.Call(v, this, args...)
}

// SetLazyDataProperty makes key (a string or a symbol Value) on v a data property whose value get
// computes the first time anything reads it, reflection on the property included, after which it is
// an ordinary writable, configurable data property holding that value; a write before then replaces
// it with the value written (V8's Object::SetLazyDataProperty). What get returns or throws is what
// that first read gets.
func (v Value) SetLazyDataProperty(key any, get func() (Value, error), enumerable bool) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	r := v.r
	k, err := r.keyOf(key)
	if err != nil {
		return err
	}
	return r.opErr(func() error {
		return r.vm.SetLazyDataProperty(v.val(), k.val(), func() (value.Value, error) {
			var x Value
			var err error
			r.asHostCode(func() { x, err = get() })
			if err != nil {
				return value.Undefined, r.toThrow(err)
			}
			raw, err := r.raw(x)
			if err != nil {
				return value.Undefined, r.toThrow(err)
			}
			return raw, nil
		}, enumerable)
	})
}

// SetNativeDataProperty is V8's Object::SetNativeDataProperty: key is a data property, as its own
// reflection reports it, whose value get computes on every read and whose writes set takes; without
// a set, a write makes it an ordinary data property holding the value, as a redefinition does.
func (v Value) SetNativeDataProperty(key any, get func() (Value, error), set func(Value) error, enumerable bool) error {
	if v.r != nil && v.r.faultErr != nil {
		return v.r.faultErr
	}
	if v.r == nil {
		return ErrZeroValue
	}
	r := v.r
	k, err := r.keyOf(key)
	if err != nil {
		return err
	}
	var rawSet func(value.Value) error
	if set != nil {
		rawSet = func(x value.Value) error {
			w, err := r.wrap(x)
			if err != nil {
				return err
			}
			r.asHostCode(func() { err = set(w) })
			if err != nil {
				return r.toThrow(err)
			}
			return nil
		}
	}
	return r.opErr(func() error {
		return r.vm.SetNativeDataProperty(v.val(), k.val(), func() (value.Value, error) {
			var x Value
			var err error
			r.asHostCode(func() { x, err = get() })
			if err != nil {
				return value.Undefined, r.toThrow(err)
			}
			raw, err := r.raw(x)
			if err != nil {
				return value.Undefined, r.toThrow(err)
			}
			return raw, nil
		}, rawSet, enumerable)
	})
}

// OwnDataProperty is v's own property key as V8's GetOwnPropertyDescriptor finds it: found, and
// when it is a data property, its value. A proxy answers from its trap.
func (v Value) OwnDataProperty(key Value) (val Value, isData, found bool, err error) {
	if v.r == nil {
		return Value{}, false, false, ErrZeroValue
	}
	if v.r.faultErr != nil {
		return Value{}, false, false, v.r.faultErr
	}
	r := v.r
	k, err := r.raw(key)
	if err != nil {
		return Value{}, false, false, err
	}
	if x, has, ok := r.vm.PrivateSymbolGet(v.val(), k); ok {
		if !has {
			return Value{}, false, false, nil
		}
		val, err = r.wrap(x)
		return val, true, true, err
	}
	var raw value.Value
	if err = r.opErr(func() (e error) {
		raw, isData, found, e = r.vm.OwnDataProperty(v.val(), k)
		return e
	}); err != nil || !isData {
		return Value{}, isData, found, err
	}
	val, err = r.wrap(raw)
	return val, isData, found, err
}

// PropertyFilter is V8's PropertyFilter: the bits that leave keys out of OwnPropertyNames.
type PropertyFilter = jsruntime.PropertyFilter

// V8's PropertyFilter bits.
const (
	OnlyWritable     = jsruntime.OnlyWritable
	OnlyEnumerable   = jsruntime.OnlyEnumerable
	OnlyConfigurable = jsruntime.OnlyConfigurable
	SkipStrings      = jsruntime.SkipStrings
	SkipSymbols      = jsruntime.SkipSymbols
)

// OwnPropertyNames is V8's Object::GetPropertyNames for own keys: v's own keys in [[OwnPropertyKeys]]
// order but those filter leaves out, and its array indices when skipIndices; a proxy answers through
// its traps.
func (v Value) OwnPropertyNames(filter PropertyFilter, skipIndices bool) ([]Value, error) {
	if v.r != nil && v.r.faultErr != nil {
		return nil, v.r.faultErr
	}
	if v.r == nil {
		return nil, ErrZeroValue
	}
	r := v.r
	var keys []value.Value
	if err := r.opErr(func() (err error) {
		keys, err = r.vm.OwnPropertyNames(v.val(), filter, skipIndices)
		return err
	}); err != nil {
		return nil, err
	}
	out := make([]Value, len(keys))
	for i, k := range keys {
		w, err := r.wrap(k)
		if err != nil {
			return nil, err
		}
		out[i] = w
	}
	return out, nil
}
