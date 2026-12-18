// Package goutil holds what the host functions share: function and class makers, operators, and
// the transferable registry.
package goutil

import (
	"fmt"

	"github.com/samyfodil/warp/js"
)

// SetFuncs sets the functions of fns on o (SetFunc) in the order names gives them, node's: its
// C++ sets them one after another, and the object's keys keep that order. Each of fns is named
// once.
func SetFuncs(r *js.Runtime, o js.Value, fns map[string]js.Func, names ...string) error {
	return setFuncs(r, o, SetFunc, fns, names)
}

// SetScopedFuncs is SetFuncs for scoped host functions (SetScopedFunc).
func SetScopedFuncs(r *js.Runtime, o js.Value, fns map[string]js.Func, names ...string) error {
	return setFuncs(r, o, SetScopedFunc, fns, names)
}

func setFuncs(r *js.Runtime, o js.Value, set func(*js.Runtime, js.Value, string, js.Func) error, fns map[string]js.Func, names []string) error {
	if len(names) != len(fns) {
		return fmt.Errorf("goutil.SetFuncs: %d names for %d functions", len(names), len(fns))
	}
	for _, name := range names {
		fn, ok := fns[name]
		if !ok {
			return fmt.Errorf("goutil.SetFuncs: no function %q", name)
		}
		if err := set(r, o, name, fn); err != nil {
			return err
		}
	}
	return nil
}

// SetFunc makes fn a host function named name and assigns it to o[name].
func SetFunc(r *js.Runtime, o js.Value, name string, fn js.Func) error {
	f, err := r.NewFunction(name, fn)
	if err != nil {
		return err
	}
	return o.Set(name, f)
}

// SetScopedFunc is SetFunc for a scoped host function (js.Runtime.NewScopedFunction).
func SetScopedFunc(r *js.Runtime, o js.Value, name string, fn js.Func) error {
	f, err := r.NewScopedFunction(name, fn)
	if err != nil {
		return err
	}
	return o.Set(name, f)
}

// SetRawFunc is SetFunc for a raw host function (docs/70).
func SetRawFunc(r *js.Runtime, o js.Value, name string, fn js.RawFunc) error {
	f, err := r.NewRawFunction(name, fn)
	if err != nil {
		return err
	}
	return o.Set(name, f)
}

// SetContinuationFunc makes o[name] the function that reads the continuation-preserved data, or with
// set the one that replaces it (js.Runtime.NewContinuationFunction).
func SetContinuationFunc(r *js.Runtime, o js.Value, name string, set bool) error {
	f, err := r.NewContinuationFunction(name, set)
	if err != nil {
		return err
	}
	return o.Set(name, f)
}

// DropConstructor deletes the constructor of a prototype that has no other property yet, for
// ConstructorLast to define after the methods. Deleting a property that is not an object's last takes
// its shape away, so it goes before the methods, not after.
func DropConstructor(proto js.Value) error { return proto.Delete("constructor") }

// ConstructorLast defines proto's constructor after the methods put on it, where V8 instantiating a
// FunctionTemplate puts it: its prototype template's properties first, constructor (writable,
// configurable, not enumerable) last. DropConstructor took the first one away.
func ConstructorLast(proto, ctor js.Value) error {
	return proto.DefineDataProperty("constructor", ctor, true, false, true)
}

// SetMethod is node's SetMethod: fn as a function that is not a constructor, at o[name].
func SetMethod(r *js.Runtime, o js.Value, name string, fn js.Func) error {
	f, err := r.NewMethod(name, 0, fn)
	if err != nil {
		return err
	}
	return o.Set(name, f)
}

// Function makes a host function shaped as a strict-mode JS `function name(...)`: constructible,
// owning length, name and a prototype whose constructor is the function.
func Function(r *js.Runtime, name string, length int, fn js.Func) (js.Value, error) {
	f, err := r.NewFunction(name, fn)
	if err != nil {
		return js.Value{}, err
	}
	return asFunction(r, f, length)
}

// ScopedFunction is Function for a scoped host function (js.Runtime.NewScopedFunction).
func ScopedFunction(r *js.Runtime, name string, length int, fn js.Func) (js.Value, error) {
	f, err := r.NewScopedFunction(name, fn)
	if err != nil {
		return js.Value{}, err
	}
	return asFunction(r, f, length)
}

// LentFunction is Function for a lent host function (js.Runtime.NewLentFunction).
func LentFunction(r *js.Runtime, name string, length int, fn js.Func) (js.Value, error) {
	f, err := r.NewLentFunction(name, fn)
	if err != nil {
		return js.Value{}, err
	}
	return asFunction(r, f, length)
}

// RawFunction is Function for a js.RawFunc (js.Runtime.NewRawFunction).
func RawFunction(r *js.Runtime, name string, length int, fn js.RawFunc) (js.Value, error) {
	f, err := r.NewRawFunction(name, fn)
	if err != nil {
		return js.Value{}, err
	}
	return asFunction(r, f, length)
}

// asFunction gives the host function f its length and a prototype, as Function makes it.
func asFunction(r *js.Runtime, f js.Value, length int) (js.Value, error) {
	return f, r.MakeConstructor(f, length)
}

// keyName is how V8's messages name a property key.
func keyName(key js.Value) string { return key.String() }

// Get is strict-mode o[key]: reading off undefined or null throws V8's TypeError.
func Get(r *js.Runtime, o, key js.Value) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, r.ThrowTypeError("Cannot read properties of %s (reading '%s')", o.String(), keyName(key))
	}
	return o.GetKey(key)
}

// Destructure is a pattern { key, ... } taking v apart: v[key], or V8's TypeError for undefined or
// null, which names v src, or by its value ('undefined', 'object null') for a parameter's pattern
// when src is "".
func Destructure(r *js.Runtime, v js.Value, key, src string) (js.Value, error) {
	if !v.IsNullish() {
		return v.Get(key)
	}
	what := "undefined"
	if v.IsNull() {
		what = "null"
	}
	if src == "" {
		src = what
		if v.IsNull() {
			src = "object null"
		}
	}
	return js.Value{}, r.ThrowTypeError("Cannot destructure property '%s' of '%s' as it is %s.", key, src, what)
}

// Set is strict-mode o[key] = v: assigning to undefined, null or another primitive throws V8's
// TypeError.
func Set(r *js.Runtime, o, key, v js.Value) error {
	switch {
	case o.IsNullish():
		return r.ThrowTypeError("Cannot set properties of %s (setting '%s')", o.String(), keyName(key))
	case !o.IsObject():
		return r.ThrowTypeError("Cannot create property '%s' on %s '%s'", keyName(key), o.TypeOf(), o.String())
	}
	return o.SetKeyValue(key, v)
}

// ExposeGetterAndSetter is node's exposeGetterAndSetter (lib/internal/util.js), as its bootstrap
// puts process and Buffer on globalThis: a non-enumerable accessor name on o whose method get()
// returns value and whose method set(value) replaces it, native builtins whose read of the value runs
// no function (js.NewValueAccessor).
func ExposeGetterAndSetter(r *js.Runtime, o js.Value, name string, value js.Value) error {
	get, set, err := r.NewValueAccessor(js.ValueAccessor{GetName: "get", SetName: "set", Value: value})
	if err != nil {
		return err
	}
	return o.DefineAccessorProperty(name, get, set, false, true)
}

// Global is globalThis[path[0]][path[1]]...: a global, or a property path from one.
func Global(r *js.Runtime, path ...string) (js.Value, error) {
	v, err := r.GlobalObject()
	for _, name := range path {
		if err != nil {
			return js.Value{}, err
		}
		v, err = v.Get(name)
	}
	return v, err
}

// NewTypedArray is new globalThis[ctor](length).
func NewTypedArray(r *js.Runtime, ctor string, length int) (js.Value, error) {
	c, err := Global(r, ctor)
	if err != nil {
		return js.Value{}, err
	}
	n, err := r.ToValue(length)
	if err != nil {
		return js.Value{}, err
	}
	return r.New(c, n)
}
