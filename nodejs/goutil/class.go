package goutil

import (
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/samyfodil/warp/js"
)

// FuncMaker makes a host function of one of the runtime's kinds (js.Runtime.NewFunction,
// NewScopedFunction, NewLentFunction).
type FuncMaker func(name string, fn js.Func) (js.Value, error)

type kind int

const (
	plain kind = iota
	withTarget
	derived
	raw
)

type classKey struct {
	kind kind
	name string
}

var identifier = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// ReflectApply gives the Reflect.apply node's lib captured before any user code ran (primordials'
// ReflectApply), which a shell calls its init with, so no patch of Function.prototype or of the
// array iterator runs between new and init. internal/builtin sets it; without it a shell takes the
// global Reflect.apply as it is when the class is made.
var ReflectApply func(r *js.Runtime) (js.Value, error)

// programs holds each shell compiled once for the process: a runtime only runs it.
var programs sync.Map

// shell is the factory of the class name's shell: the class is named in its source, as V8 names it
// in "Class constructor X cannot be invoked without 'new'". A shell for an init that reads new.target
// hands it over first and the arguments as one array. It is compiled as js.InternalScript: a stack
// trace shows the frame its init runs in (a js.Runtime.ConstructFrameSite), not the shell's.
func shell(r *js.Runtime, k kind, name string) (js.Value, error) {
	key := classKey{k, name}
	if f, ok := r.Data(key).(js.Value); ok {
		return f, nil
	}
	p, err := program(key)
	if err != nil {
		return js.Value{}, err
	}
	f, err := r.RunProgram(p)
	if err != nil {
		return js.Value{}, err
	}
	f = f.Keep()
	r.SetData(key, f)
	return f, nil
}

func program(key classKey) (*js.Program, error) {
	if p, ok := programs.Load(key); ok {
		return p.(*js.Program), nil
	}
	if !identifier.MatchString(key.name) {
		return nil, fmt.Errorf("goutil: %q is not a class name", key.name)
	}
	src := "(init, apply) => class " + key.name + " { constructor(...a) { return apply(init, this, a); } }"
	switch key.kind {
	case withTarget:
		src = "(init, apply) => class " + key.name + " { constructor(...a) { return apply(init, this, [new.target, a]); } }"
	case derived:
		src = "(init, apply, base) => class " + key.name + " extends base { constructor(...a) { return apply(init, new.target, a); } }"
	}
	p, err := js.Compile(js.InternalScript, src)
	if err != nil {
		return nil, err
	}
	stored, _ := programs.LoadOrStore(key, p)
	return stored.(*js.Program), nil
}

func reflectApply(r *js.Runtime) (js.Value, error) {
	if ReflectApply != nil {
		return ReflectApply(r)
	}
	reflect, err := r.Get("Reflect")
	if err != nil {
		return js.Value{}, err
	}
	return reflect.Get("apply")
}

// withNewTargetArg runs init for a shell that passes new.target and then the arguments' array.
func withNewTargetArg(init js.Func) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		args := c.Argument(1)
		n, err := args.Length()
		if err != nil {
			return js.Value{}, err
		}
		list := make([]js.Value, n)
		for i := range list {
			if list[i], err = args.GetIndex(int64(i)); err != nil {
				return js.Value{}, err
			}
		}
		return init(js.FunctionCall{This: c.This, NewTarget: c.Argument(0), Arguments: list})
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

// ClassFrom is Class for an init function made already: one of a js.FunctionTemplate, whose data
// keeps what the class's methods share, for a class made per call of the code that makes it.
func ClassFrom(r *js.Runtime, name string, length int, init js.Value) (js.Value, error) {
	return build(r, plain, name, length, init)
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

// Subclass makes name a JS class extending base, as node's lib writes `class name extends base`:
// calling it without new throws, its prototype inherits base's, and util.inspect prints [class name
// extends base]. A construct runs init with NewTarget the construct's new.target; init makes the
// instance and returns it, as super(...) would (js.Runtime.Construct of base with that new.target).
func Subclass(r *js.Runtime, name string, length int, base js.Value, mk FuncMaker, init js.Func) (js.Value, error) {
	f, err := mk(name, func(c js.FunctionCall) (js.Value, error) {
		c.NewTarget, c.This = c.This, js.Value{}
		return init(c)
	})
	if err != nil {
		return js.Value{}, err
	}
	factory, err := shell(r, derived, name)
	if err != nil {
		return js.Value{}, err
	}
	apply, err := reflectApply(r)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := factory.Call(js.Value{}, f, apply, base)
	if err != nil {
		return js.Value{}, err
	}
	return ctor, ctor.DefineDataProperty("length", r.Number(float64(length)), false, false, true)
}

// A Method is one of a class's methods: its key (a string or a symbol), its function's name and
// length, and its body. A name starting "get " makes it its key's getter.
type Method struct {
	Key    any
	Name   string
	Length int
	Fn     js.Func
	dst    *js.Value
	async  bool
}

// NewMethod is the method key, its function named name, of length length, running fn.
func NewMethod(key any, name string, length int, fn js.Func) Method {
	return Method{Key: key, Name: name, Length: length, Fn: fn}
}

// Into keeps the method's function in dst when DefineMethods makes it.
func (m Method) Into(dst *js.Value) Method {
	m.dst = dst
	return m
}

// Async makes the method an async one, of prototype %AsyncFunction.prototype%: Fn returns its promise.
func (m Method) Async() Method {
	m.async = true
	return m
}

// DefineMethods defines methods on proto as a class body does, in their order: not enumerable, a
// method writable and configurable, a getter configurable.
func DefineMethods(r *js.Runtime, proto js.Value, methods ...Method) error {
	for _, m := range methods {
		fn, err := r.NewScopedMethod(m.Name, m.Length, m.Fn)
		if err != nil {
			return err
		}
		if m.async {
			if err := asyncShape(r, fn); err != nil {
				return err
			}
		}
		if m.dst != nil {
			*m.dst = fn.Keep()
		}
		if strings.HasPrefix(m.Name, "get ") {
			err = proto.DefineAccessorProperty(m.Key, fn, js.Value{}, false, true)
		} else {
			err = proto.DefineDataProperty(m.Key, fn, true, false, true)
		}
		if err != nil {
			return err
		}
	}
	return nil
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
	apply, err := reflectApply(r)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := factory.Call(js.Value{}, init, apply)
	if err != nil {
		return js.Value{}, err
	}
	return ctor, ctor.DefineDataProperty("length", r.Number(float64(length)), false, false, true)
}
