package js

import "github.com/samyfodil/warp/internal/value"

// IsMap is V8's Value::IsMap: v is a Map, of %Map% or a subclass.
func (v Value) IsMap() bool {
	if v.r == nil || v.r.faultErr != nil || !v.IsObject() {
		return false
	}
	return v.r.vm.IsCollection(v.val(), true)
}

// IsSet is V8's Value::IsSet: v is a Set, of %Set% or a subclass.
func (v Value) IsSet() bool {
	if v.r == nil || v.r.faultErr != nil || !v.IsObject() {
		return false
	}
	return v.r.vm.IsCollection(v.val(), false)
}

// NewMap is V8's Map::New: an empty Map.
func (r *Runtime) NewMap() (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.op(r.vm.NewMap) })
}

// NewSet is V8's Set::New: an empty Set.
func (r *Runtime) NewSet() (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.op(r.vm.NewSet) })
}

// The operations of V8's v8::Map and v8::Set on the Map or Set v: Map.prototype's and Set.prototype's
// own algorithms, whatever v's prototype chain holds, so they run no JS. On another v they throw
// the TypeError the builtin throws.

// MapGet is V8's Map::Get: Map.prototype.get.call(v, key).
func (v Value) MapGet(key Value) (Value, error) {
	return v.collOp(key, func(x, k value.Value) (value.Value, error) { return v.r.vm.MapGet(x, k) })
}

// MapSet is V8's Map::Set: Map.prototype.set.call(v, key, val).
func (v Value) MapSet(key, val Value) error {
	if err := v.collCheck(); err != nil {
		return err
	}
	k, err := v.r.raw(key)
	if err != nil {
		return err
	}
	x, err := v.r.raw(val)
	if err != nil {
		return err
	}
	return v.r.opErr(func() error { return v.r.vm.MapSet(v.val(), k, x) })
}

// MapHas is V8's Map::Has.
func (v Value) MapHas(key Value) (bool, error) {
	return v.collTest(key, func(x, k value.Value) (bool, error) { return v.r.vm.MapHas(x, k) })
}

// MapDelete is V8's Map::Delete: whether key was there.
func (v Value) MapDelete(key Value) (bool, error) {
	return v.collTest(key, func(x, k value.Value) (bool, error) { return v.r.vm.MapDelete(x, k) })
}

// MapClear is V8's Map::Clear.
func (v Value) MapClear() error {
	if err := v.collCheck(); err != nil {
		return err
	}
	return v.r.opErr(func() error { return v.r.vm.MapClear(v.val()) })
}

// MapEntryAt is the entry of the Map v in slot i of its table or the first one after it, in insertion
// order, and the slot after that entry: a walk from slot 0 reads every entry where the map holds it,
// as a Map Iterator does, with nothing copied out. false past the last entry. The map is not to
// change during a walk.
func (v Value) MapEntryAt(i int) (key, val Value, next int, ok bool, err error) {
	if err := v.collCheck(); err != nil {
		return Value{}, Value{}, 0, false, err
	}
	k, x, next, ok, err := v.r.vm.MapEntryAt(v.val(), i)
	if err != nil || !ok {
		return Value{}, Value{}, next, false, v.r.convertErr(err)
	}
	if key, err = v.r.wrap(k); err == nil {
		val, err = v.r.wrap(x)
	}
	return key, val, next, err == nil, err
}

// SetAdd is V8's Set::Add: Set.prototype.add.call(v, val).
func (v Value) SetAdd(val Value) error {
	if err := v.collCheck(); err != nil {
		return err
	}
	x, err := v.r.raw(val)
	if err != nil {
		return err
	}
	return v.r.opErr(func() error { return v.r.vm.SetAdd(v.val(), x) })
}

// SetHas is V8's Set::Has.
func (v Value) SetHas(val Value) (bool, error) {
	return v.collTest(val, func(x, k value.Value) (bool, error) { return v.r.vm.SetHas(x, k) })
}

// SetDelete is V8's Set::Delete: whether val was there.
func (v Value) SetDelete(val Value) (bool, error) {
	return v.collTest(val, func(x, k value.Value) (bool, error) { return v.r.vm.SetDelete(x, k) })
}

// Size is V8's Map::Size or Set::Size: the size of the Map or Set v.
func (v Value) Size() (int, error) {
	if err := v.collCheck(); err != nil {
		return 0, err
	}
	var n int
	err := v.r.opErr(func() (err error) {
		n, err = v.r.vm.CollectionSize(v.val(), v.IsMap())
		return err
	})
	return n, err
}

func (v Value) collCheck() error {
	if v.r == nil {
		return ErrZeroValue
	}
	if v.r.faultErr != nil {
		return v.r.faultErr
	}
	return nil
}

func (v Value) collOp(key Value, f func(x, k value.Value) (value.Value, error)) (Value, error) {
	if err := v.collCheck(); err != nil {
		return Value{}, err
	}
	k, err := v.r.raw(key)
	if err != nil {
		return Value{}, err
	}
	return v.r.op(func() (value.Value, error) { return f(v.val(), k) })
}

func (v Value) collTest(key Value, f func(x, k value.Value) (bool, error)) (bool, error) {
	if err := v.collCheck(); err != nil {
		return false, err
	}
	k, err := v.r.raw(key)
	if err != nil {
		return false, err
	}
	var ok bool
	err = v.r.opErr(func() (err error) {
		ok, err = f(v.val(), k)
		return err
	})
	return ok, err
}
