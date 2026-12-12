package goutil

import "github.com/samyfodil/warp/js"

// A HostFn is a host function, its Go body and the name it is read under. A Go caller holding a
// function that is still V calls Fn directly, with no JS call in between; any other function (one
// JS put in its place) is called as JS would.
type HostFn struct {
	V  js.Value
	Fn js.Func
	K  js.PropKey
}

// Call is f.call(this, ...args).
func (h HostFn) Call(f, this js.Value, args ...js.Value) (js.Value, error) {
	if h.Fn != nil && f.StrictEquals(h.V) {
		return h.Fn(js.FunctionCall{This: this, Arguments: args})
	}
	return f.Call(this, args...)
}

// Invoke is o[K](...args).
func (h HostFn) Invoke(o js.Value, args ...js.Value) (js.Value, error) {
	f, err := o.GetProp(h.K)
	if err != nil {
		return js.Value{}, err
	}
	return h.Call(f, o, args...)
}
