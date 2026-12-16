package eventloop

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/async_context_frame (lib/internal/async_context_frame.js) in Go: AsyncContextFrame, the
// Map from AsyncLocalStorage instances to their stores that the engine's continuation-preserved data
// carries. Node's classes are kept: ActiveAsyncContextFrame and InactiveAsyncContextFrame extend Map,
// and AsyncContextFrame extends the one --experimental-async-context-frame picks (on by warp's
// default, node 24's).

func init() {
	builtin.RegisterInternal("internal/async_context_frame", loadAsyncContextFrame)
}

func loadAsyncContextFrame(r *js.Runtime, module js.Value) error {
	mapCtor, err := r.Get("Map")
	if err != nil {
		return err
	}
	mapProto, err := mapCtor.Get("prototype")
	if err != nil {
		return err
	}
	mapCtor = mapCtor.Keep()
	setKey, err := r.PropKey("set")
	if err != nil {
		return err
	}
	enabled := builtin.OptionValue("--experimental-async-context-frame") == true
	current := func() (js.Value, error) {
		if !enabled {
			return js.Value{}, nil
		}
		return r.ContinuationData()
	}
	set := func(frame js.Value) {
		if enabled {
			r.SetContinuationData(frame)
		}
	}
	parentName := "InactiveAsyncContextFrame"
	if enabled {
		parentName = "ActiveAsyncContextFrame"
	}
	// The parent's constructor is a class's default derived one, super(...args) to Map, which reads
	// only its first argument.
	parent, parentProto, err := subclass(r, parentName, 0, mapCtor, mapProto, func(call js.RawCall) (js.Raw, error) {
		return call.Construct(mapCtor.Raw(), call.NewTarget(), call.Arg(0))
	})
	if err != nil {
		return err
	}
	isEnabled, err := r.NewLentMethod("get enabled", 0, func(js.FunctionCall) (js.Value, error) {
		return r.ToValue(enabled)
	})
	if err != nil {
		return err
	}
	if err := parent.DefineAccessorProperty("enabled", isEnabled, js.Value{}, false, true); err != nil {
		return err
	}
	statics := []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"current", 0, func(js.FunctionCall) (js.Value, error) { return current() }},
		{"set", 1, func(call js.FunctionCall) (js.Value, error) {
			set(call.Argument(0))
			return js.Value{}, nil
		}},
		{"exchange", 1, func(call js.FunctionCall) (js.Value, error) {
			prior, err := current()
			if err != nil {
				return js.Value{}, err
			}
			set(call.Argument(0))
			return prior, nil
		}},
		{"disable", 1, func(call js.FunctionCall) (js.Value, error) {
			frame, err := current()
			if err != nil || frame.IsNullish() {
				return js.Value{}, err
			}
			disable, err := frame.Get("disable")
			if err != nil {
				return js.Value{}, err
			}
			_, err = disable.Call(frame, call.Argument(0))
			return js.Value{}, err
		}},
	}
	// Enabled, current, set and exchange are the continuation-preserved data's own builtins, which
	// machine code calls without leaving it.
	native := map[string]js.ContinuationOp{"current": js.ContinuationGet, "set": js.ContinuationSet, "exchange": js.ContinuationExchange}
	for _, s := range statics {
		op, ok := native[s.name]
		if !enabled || !ok {
			if err := method(r, parent, s.name, s.length, s.fn); err != nil {
				return err
			}
			continue
		}
		f, err := r.NewContinuationMethod(s.name, s.length, op)
		if err != nil {
			return err
		}
		if err := parent.DefineDataProperty(s.name, f, true, false, true); err != nil {
			return err
		}
	}
	fc := &frameClass{mapCtor: mapCtor, setKey: setKey, enabled: enabled}
	frame, frameProto, err := subclass(r, "AsyncContextFrame", 2, parent, parentProto, func(call js.RawCall) (js.Raw, error) {
		return fc.construct(r, call, call.NewTarget(), call.Arg(0), call.Arg(1))
	})
	if err != nil {
		return err
	}
	fc.ctor = frame.Keep()
	if err := method(r, frameProto, "disable", 1, func(call js.FunctionCall) (js.Value, error) {
		del, err := call.This.Get("delete")
		if err != nil {
			return js.Value{}, err
		}
		_, err = del.Call(call.This, call.Argument(0))
		return js.Value{}, err
	}); err != nil {
		return err
	}
	return module.Set("exports", frame)
}

// frameClass is AsyncContextFrame, whose instances Go can make without calling it: its constructor
// adds nothing to its body, and its prototype property cannot change.
type frameClass struct {
	ctor, mapCtor js.Value
	setKey        js.PropKey
	enabled       bool
}

// frameClassOf is the frameClass of ctor, the AsyncContextFrame its realm's module exported: the
// Map it extends is its parent's [[Prototype]].
func frameClassOf(r *js.Runtime, ctor js.Value) (*frameClass, error) {
	parent, err := ctor.Prototype()
	if err != nil {
		return nil, err
	}
	mapCtor, err := parent.Prototype()
	if err != nil {
		return nil, err
	}
	setKey, err := r.PropKey("set")
	if err != nil {
		return nil, err
	}
	enabled := builtin.OptionValue("--experimental-async-context-frame") == true
	return &frameClass{ctor: ctor.Keep(), mapCtor: mapCtor.Keep(), setKey: setKey, enabled: enabled}, nil
}

// construct is the body of new AsyncContextFrame(store, data) with new.target newTarget:
// super(AsyncContextFrame.current()), then this.set(store, data).
func (fc *frameClass) construct(r *js.Runtime, c js.RawCall, newTarget, store, data js.Raw) (js.Raw, error) {
	var cur js.Raw
	if fc.enabled {
		cur = r.ContinuationRaw()
	}
	f, err := c.Construct(fc.mapCtor.Raw(), newTarget, cur)
	if err != nil {
		return js.Raw{}, err
	}
	setFn, err := c.Get(f, fc.setKey)
	if err != nil {
		return js.Raw{}, err
	}
	if _, err := c.Call(setFn, f, store, data); err != nil {
		return js.Raw{}, err
	}
	return f, nil
}

// subclass makes class name extends base (whose prototype is baseProto): a raw constructor running
// construct, which only new may call.
func subclass(r *js.Runtime, name string, length int, base, baseProto js.Value, construct js.RawFunc) (ctor, proto js.Value, err error) {
	ctor, err = r.NewRawConstructor(name, func(call js.RawCall) (js.Raw, error) {
		if call.NewTarget().IsUndefined() {
			return js.Raw{}, nerrors.Throw(r.NewError("TypeError", "Class constructor "+name+" cannot be invoked without 'new'"))
		}
		return construct(call)
	})
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	l, err := r.ToValue(length)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := ctor.DefineDataProperty("length", l, false, false, true); err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := ctor.SetPrototype(base); err != nil {
		return js.Value{}, js.Value{}, err
	}
	if proto, err = ctor.Get("prototype"); err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := proto.SetPrototype(baseProto); err != nil {
		return js.Value{}, js.Value{}, err
	}
	return ctor, proto, ctor.DefineDataProperty("prototype", proto, false, false, false)
}

// method defines a class's method name on o: writable, configurable, not enumerable.
func method(r *js.Runtime, o js.Value, name string, length int, fn js.Func) error {
	f, err := r.NewLentMethod(name, length, fn)
	if err != nil {
		return err
	}
	return o.DefineDataProperty(name, f, true, false, true)
}
