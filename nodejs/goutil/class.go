package goutil

import (
	"fmt"
	"regexp"

	"github.com/samyfodil/warp/js"
)

// FuncMaker makes a host function of one of the runtime's kinds (js.Runtime.NewFunction,
// NewScopedFunction, NewLentFunction).
type FuncMaker func(name string, fn js.Func) (js.Value, error)

type kind int

const (
	plain kind = iota
	withTarget
	raw
)

type classKey struct {
	kind kind
	name string
}

var identifier = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// shell is the factory of the class name's shell, compiled once per runtime: the class is named in
// its source, as V8 names it in "Class constructor X cannot be invoked without 'new'".
func shell(r *js.Runtime, k kind, name string) (js.Value, error) {
	key := classKey{k, name}
	if f, ok := r.Data(key).(js.Value); ok {
		return f, nil
	}
	if !identifier.MatchString(name) {
		return js.Value{}, fmt.Errorf("goutil: %q is not a class name", name)
	}
	call := "init.apply(this, a)"
	if k == withTarget {
		call = "init.call(this, new.target, ...a)"
	}
	f, err := r.RunScript("node:internal/goutil/class", "(init) => class "+name+" { constructor(...a) { return "+call+"; } }")
	if err != nil {
		return js.Value{}, err
	}
	r.SetData(key, f)
	return f, nil
}

// withNewTargetArg runs init for a shell constructor that passes new.target first.
func withNewTargetArg(init js.Func) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return init(js.FunctionCall{This: c.This, NewTarget: c.Argument(0), Arguments: c.Arguments[1:]})
	}
}

// Class makes name a JS class, as node's lib defines one with class syntax: calling it without new
// throws, its prototype is not writable, and util.inspect prints [class name]. Its constructor runs
// init, with This the new instance; the methods are whatever the caller puts on its prototype.
func Class(r *js.Runtime, name string, length int, mk FuncMaker, init js.Func) (js.Value, error) {
	f, err := mk(name, init)
	if err != nil {
		return js.Value{}, err
	}
	return build(r, plain, name, length, f)
}

// ClassWithNewTarget is Class for an init that reads NewTarget, which costs the constructor an
// argument per construction.
func ClassWithNewTarget(r *js.Runtime, name string, length int, mk FuncMaker, init js.Func) (js.Value, error) {
	f, err := mk(name, withNewTargetArg(init))
	if err != nil {
		return js.Value{}, err
	}
	return build(r, withTarget, name, length, f)
}

// RawClass is Class with a raw init (js.RawFunc).
func RawClass(r *js.Runtime, name string, length int, init js.RawFunc) (js.Value, error) {
	f, err := r.NewRawFunction(name, init)
	if err != nil {
		return js.Value{}, err
	}
	return build(r, raw, name, length, f)
}

// Extends makes class c inherit from super: c's prototype from super's, c from super. It is for a
// class whose init does all the work a superclass constructor would, so it never runs one.
func Extends(c, super js.Value) error {
	pp, err := super.Get("prototype")
	if err != nil {
		return err
	}
	proto, err := c.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(pp); err != nil {
		return err
	}
	return c.SetPrototype(super)
}

func build(r *js.Runtime, k kind, name string, length int, init js.Value) (js.Value, error) {
	factory, err := shell(r, k, name)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := factory.Call(js.Value{}, init)
	if err != nil {
		return js.Value{}, err
	}
	return ctor, ctor.DefineDataProperty("length", r.Number(float64(length)), false, false, true)
}
