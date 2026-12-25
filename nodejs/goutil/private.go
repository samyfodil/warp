package goutil

import "github.com/samyfodil/warp/js"

// A class's private members are js.Private keys on its instances; an object has them when its
// class's constructor ran on it (V8's brand).

// PrivateGet is o.#name, the private member p: V8's TypeError for an object whose class did not
// declare it.
func (x *Run) PrivateGet(line, col int, o js.Value, p js.Private, name string) js.Value {
	return x.Do(line, col, func() (js.Value, error) {
		if !o.IsObject() || !o.HasPrivate(p) {
			return js.Value{}, x.L.R.ThrowTypeError("Cannot read private member %s from an object whose class did not declare it", name)
		}
		return o.GetPrivate(p)
	})
}

// PrivateSet is o.#name = v.
func (x *Run) PrivateSet(line, col int, o js.Value, p js.Private, name string, v js.Value) {
	x.Do(line, col, func() (js.Value, error) {
		if !o.IsObject() || !o.HasPrivate(p) {
			return js.Value{}, x.L.R.ThrowTypeError("Cannot write private member %s to an object whose class did not declare it", name)
		}
		return js.Value{}, o.SetPrivate(p, v)
	})
}

// Brand is the check a call this.#method() of class's private method makes, p a private member
// every instance of class has: false, with V8's TypeError, for anything else.
func (x *Run) Brand(line, col int, this js.Value, p js.Private, class string) bool {
	if x.Err != nil {
		return false
	}
	if this.IsObject() && this.HasPrivate(p) {
		return true
	}
	x.Do(line, col, func() (js.Value, error) {
		return js.Value{}, x.L.R.ThrowTypeError("Receiver must be an instance of class %s", class)
	})
	return false
}
