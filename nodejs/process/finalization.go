package process

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/warning"
)

// finalization is process.finalization (lib/internal/process/finalization.js): functions that run
// when the process exits ('exit') or is about to ('beforeExit') with an object that is still alive,
// and that are dropped when the object is collected first.
type finalization struct {
	r        *js.Runtime
	process  js.Value
	registry js.Value // a FinalizationRegistry, while any ref is registered
	refs     map[string][]js.Value
	handlers map[string]js.Value
}

var finalizationEvents = []string{"exit", "beforeExit"}

func newFinalization(r *js.Runtime, process js.Value) (js.Value, error) {
	f := &finalization{r: r, process: process, refs: map[string][]js.Value{}, handlers: map[string]js.Value{}}
	for _, ev := range finalizationEvents {
		name := "onExit"
		if ev == "beforeExit" {
			name = "onBeforeExit"
		}
		h, err := r.NewFunction(name, func(js.FunctionCall) (js.Value, error) { return js.Value{}, f.callRefsToFree(ev) })
		if err != nil {
			return js.Value{}, err
		}
		f.handlers[ev] = h
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, m := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"register", 2, func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, f.register("exit", "process.finalization.register", call)
		}},
		{"registerBeforeExit", 2, func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, f.register("beforeExit", "process.finalization.registerBeforeExit", call)
		}},
		{"unregister", 1, f.unregister},
	} {
		fn, err := goutil.Function(r, m.name, m.length, m.fn)
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(m.name, fn); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func (f *finalization) call(target js.Value, method string, args ...js.Value) (js.Value, error) {
	m, err := target.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return f.r.Call(m, target, args...)
}

func (f *finalization) eventName(ev string) (js.Value, error) { return f.r.ToValue(ev) }

func (f *finalization) install(ev string) error {
	if len(f.refs[ev]) > 0 {
		return nil
	}
	name, err := f.eventName(ev)
	if err != nil {
		return err
	}
	_, err = f.call(f.process, "on", name, f.handlers[ev])
	return err
}

func (f *finalization) uninstall(ev string) error {
	if len(f.refs[ev]) > 0 {
		return nil
	}
	name, err := f.eventName(ev)
	if err != nil {
		return err
	}
	if _, err := f.call(f.process, "removeListener", name, f.handlers[ev]); err != nil {
		return err
	}
	if len(f.refs["exit"]) == 0 && len(f.refs["beforeExit"]) == 0 {
		f.registry = js.Value{}
	}
	return nil
}

// callRefsToFree calls each live ref's function with its object and the event, and drops the refs.
func (f *finalization) callRefsToFree(ev string) error {
	refs := f.refs[ev]
	f.refs[ev] = nil
	name, err := f.eventName(ev)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		obj, err := f.call(ref, "deref")
		if err != nil {
			return err
		}
		fn, err := ref.Get("fn")
		if err != nil {
			return err
		}
		if !obj.IsUndefined() {
			if _, err := f.r.Call(fn, js.Value{}, obj, name); err != nil {
				return err
			}
		}
	}
	return nil
}

// clear is the registry's cleanup: the collected object's ref leaves both lists, as node's splice
// leaves them.
func (f *finalization) clear(call js.FunctionCall) (js.Value, error) {
	ref := call.Argument(0)
	for _, ev := range finalizationEvents {
		list := f.refs[ev]
		index := -1
		for i, x := range list {
			if x.SameAs(ref) {
				index = i
				break
			}
		}
		// ArrayPrototypeSplice(refs[event], index, index + 1), with index -1 when absent.
		start, count := index, index+1
		if start < 0 {
			start += len(list)
		}
		if start >= 0 && start < len(list) && count > 0 {
			end := min(start+count, len(list))
			f.refs[ev] = append(list[:start:start], list[end:]...)
		}
		if err := f.uninstall(ev); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}

func (f *finalization) register(ev, feature string, call js.FunctionCall) error {
	r := f.r
	if err := warning.Experimental(r, feature); err != nil {
		return err
	}
	obj, fn := call.Argument(0), call.Argument(1)
	if err := errors.ValidateObject(r, obj, "obj", errors.AllowFunction); err != nil {
		return err
	}
	if err := f.install(ev); err != nil {
		return err
	}
	weakRef, err := r.Get("WeakRef")
	if err != nil {
		return err
	}
	ref, err := r.New(weakRef, obj)
	if err != nil {
		return err
	}
	if err := ref.Set("fn", fn); err != nil {
		return err
	}
	if f.registry.IsUndefined() {
		fr, err := r.Get("FinalizationRegistry")
		if err != nil {
			return err
		}
		cleanup, err := r.NewFunction("clear", f.clear)
		if err != nil {
			return err
		}
		if f.registry, err = r.New(fr, cleanup); err != nil {
			return err
		}
	}
	if _, err := f.call(f.registry, "register", obj, ref); err != nil {
		return err
	}
	f.refs[ev] = append(f.refs[ev], ref)
	return nil
}

func (f *finalization) unregister(call js.FunctionCall) (js.Value, error) {
	r := f.r
	if err := warning.Experimental(r, "process.finalization.unregister"); err != nil {
		return js.Value{}, err
	}
	if f.registry.IsUndefined() {
		return js.Value{}, nil
	}
	obj := call.Argument(0)
	if _, err := f.call(f.registry, "unregister", obj); err != nil {
		return js.Value{}, err
	}
	for _, ev := range finalizationEvents {
		var kept []js.Value
		for _, ref := range f.refs[ev] {
			o, err := f.call(ref, "deref")
			if err != nil {
				return js.Value{}, err
			}
			if o.ToBoolean() && !o.SameAs(obj) {
				kept = append(kept, ref)
			}
		}
		f.refs[ev] = kept
		if err := f.uninstall(ev); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}
