package events

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// EventEmitterAsyncResource and the EventEmitterReferencingAsyncResource it holds, the classes node
// makes on first use (async_hooks is not ready while events loads). Their private fields are
// private slots.

var (
	privateEventEmitter  = js.NewPrivate("#eventEmitter")
	privateAsyncResource = js.NewPrivate("#asyncResource")
)

// class makes a class constructor named name over construct: `new` only, its prototype
// non-writable, inheriting from parent and parent.prototype.
func (m *mod) class(name string, length int, parent js.Value, construct js.Func) (js.Value, js.Value, error) {
	r := m.r
	ctor, err := r.NewConstructor(name, func(call js.FunctionCall) (js.Value, error) {
		if call.NewTarget.IsUndefined() {
			return js.Value{}, r.ThrowTypeError("Class constructor %s cannot be invoked without 'new'", name)
		}
		return construct(call)
	})
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := ctor.DefineDataProperty("length", m.val(length), false, false, true); err != nil {
		return js.Value{}, js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	parentProto, err := parent.Get("prototype")
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := proto.SetPrototype(parentProto); err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := ctor.SetPrototype(parent); err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := ctor.DefineDataProperty("prototype", proto, false, false, false); err != nil {
		return js.Value{}, js.Value{}, err
	}
	return ctor, proto, nil
}

// private reads a private field, throwing V8's TypeError for an object without it.
func (m *mod) private(o js.Value, p js.Private, name string) (js.Value, error) {
	if !o.IsObject() || !o.HasPrivate(p) {
		return js.Value{}, m.r.ThrowTypeError("Cannot read private member %s from an object whose class did not declare it", name)
	}
	return o.GetPrivate(p)
}

func (m *mod) defineMethod(proto js.Value, name string, length int, fn js.Func) error {
	f, err := m.r.NewMethod(name, length, fn)
	if err != nil {
		return err
	}
	return proto.DefineDataProperty(name, f, true, false, true)
}

func (m *mod) defineGetter(proto js.Value, name string, fn js.Func) error {
	f, err := m.r.NewMethod("get "+name, 0, fn)
	if err != nil {
		return err
	}
	return proto.DefineAccessorProperty(name, f, js.Value{}, false, true)
}

// asyncResourceClass is lazyEventEmitterAsyncResource: the class, made on first use.
func (m *mod) asyncResourceClass() (js.Value, error) {
	if !m.eventEmitterAsyncResource.IsUndefined() {
		return m.eventEmitterAsyncResource, nil
	}
	return m.eventEmitterAsyncResource, m.r.Unscoped(func() error {
		var err error
		m.eventEmitterAsyncResource, err = m.newAsyncResourceClass()
		return err
	})
}

// newAsyncResourceClass makes the class: its methods' closures keep what it makes.
func (m *mod) newAsyncResourceClass() (js.Value, error) {
	r := m.r
	asyncResource, err := m.internal("async_hooks", "AsyncResource")
	if err != nil {
		return js.Value{}, err
	}
	referencing, referencingProto, err := m.class("EventEmitterReferencingAsyncResource", 3, asyncResource, func(call js.FunctionCall) (js.Value, error) {
		self, err := r.Construct(asyncResource, call.NewTarget, call.Argument(1), call.Argument(2))
		if err != nil {
			return js.Value{}, err
		}
		return self, self.SetPrivate(privateEventEmitter, call.Argument(0))
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := m.defineGetter(referencingProto, "eventEmitter", func(call js.FunctionCall) (js.Value, error) {
		return m.private(call.This, privateEventEmitter, "#eventEmitter")
	}); err != nil {
		return js.Value{}, err
	}

	var eear js.Value
	eear, eearProto, err := m.class("EventEmitterAsyncResource", 0, m.ctor, func(call js.FunctionCall) (js.Value, error) {
		options := call.Argument(0)
		var name js.Value
		if options.IsString() {
			name, options = options, js.Value{}
		} else {
			optName := js.Value{}
			if !options.IsNullish() {
				var err error
				if optName, err = m.get(options, "name"); err != nil {
					return js.Value{}, err
				}
			}
			if call.NewTarget.SameAs(eear) {
				if err := errors.ValidateString(r, optName, "options.name"); err != nil {
					return js.Value{}, err
				}
				if optName, err = m.get(options, "name"); err != nil {
					return js.Value{}, err
				}
			}
			name = optName
			if !name.ToBoolean() {
				var err error
				if name, err = m.get(call.NewTarget, "name"); err != nil {
					return js.Value{}, err
				}
			}
		}
		self, err := r.Construct(m.ctor, call.NewTarget, options)
		if err != nil {
			return js.Value{}, err
		}
		res, err := r.Construct(referencing, referencing, self, name, options)
		if err != nil {
			return js.Value{}, err
		}
		return self, self.SetPrivate(privateAsyncResource, res)
	})
	if err != nil {
		return js.Value{}, err
	}
	resource := func(this js.Value) (js.Value, error) {
		return m.private(this, privateAsyncResource, "#asyncResource")
	}
	if err := m.defineMethod(eearProto, "emit", 1, func(call js.FunctionCall) (js.Value, error) {
		res, err := resource(call.This)
		if err != nil {
			return js.Value{}, err
		}
		parentProto, err := eearProto.Prototype()
		if err != nil {
			return js.Value{}, err
		}
		superEmit, err := goutil.Get(r, parentProto, m.val("emit"))
		if err != nil {
			return js.Value{}, err
		}
		run, err := m.get(res, "runInAsyncScope")
		if err != nil {
			return js.Value{}, err
		}
		if !run.IsFunction() {
			return js.Value{}, r.ThrowTypeError("asyncResource.runInAsyncScope is not a function")
		}
		return run.Call(res, append([]js.Value{superEmit, call.This}, call.Arguments...)...)
	}); err != nil {
		return js.Value{}, err
	}
	if err := m.defineMethod(eearProto, "emitDestroy", 0, func(call js.FunctionCall) (js.Value, error) {
		res, err := resource(call.This)
		if err != nil {
			return js.Value{}, err
		}
		_, err = m.call(res, "emitDestroy")
		return js.Value{}, err
	}); err != nil {
		return js.Value{}, err
	}
	for _, g := range []struct{ name, method string }{{"asyncId", "asyncId"}, {"triggerAsyncId", "triggerAsyncId"}} {
		method := g.method
		if err := m.defineGetter(eearProto, g.name, func(call js.FunctionCall) (js.Value, error) {
			res, err := resource(call.This)
			if err != nil {
				return js.Value{}, err
			}
			return m.call(res, method)
		}); err != nil {
			return js.Value{}, err
		}
	}
	if err := m.defineGetter(eearProto, "asyncResource", func(call js.FunctionCall) (js.Value, error) {
		return resource(call.This)
	}); err != nil {
		return js.Value{}, err
	}
	return eear, nil
}
