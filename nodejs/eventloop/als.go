package eventloop

import (
	"math"
	"slices"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// AsyncLocalStorage in Go, both of node's (lib/internal/async_local_storage): the one over the
// async context frame the engine carries along each continuation (async_context_frame, the one
// async_hooks gives with --experimental-async-context-frame, warp's default), and the one keeping
// each store on the resource of the current async context, given on to every resource an init hook
// sees made (async_hooks).

func init() {
	builtin.RegisterInternal("internal/async_local_storage/async_context_frame", loadFrameStorage)
	builtin.RegisterInternal("internal/async_local_storage/async_hooks", loadHookStorage)
}

// sameValue is ObjectIs(a, b).
func sameValue(a, b js.Value) bool {
	x, xok := number(a)
	y, yok := number(b)
	if xok && yok {
		if math.IsNaN(x) && math.IsNaN(y) {
			return true
		}
		return x == y && math.Signbit(x) == math.Signbit(y)
	}
	return a.StrictEquals(b)
}

// storageStatics gives the AsyncLocalStorage class als its static bind(fn), AsyncResource.bind(fn),
// and snapshot(), a function calling its argument in the scope snapshot was called in; at the sites
// of bind's call, snapshot's and that of the arrow snapshot binds.
func storageStatics(loop *EventLoop, h *asyncHooks, als, asyncResource js.Value, bindSite, snapshotSite, arrowSite ahs) error {
	r := loop.vm
	if err := method(r, als, "bind", 1, func(call js.FunctionCall) (js.Value, error) {
		return loop.inV(h, bindSite, call.This, func() (js.Value, error) {
			bind, err := asyncResource.Get("bind")
			if err != nil {
				return js.Value{}, err
			}
			return apply(r, bind, asyncResource, []js.Value{call.Argument(0)})
		})
	}); err != nil {
		return err
	}
	return method(r, als, "snapshot", 0, func(call js.FunctionCall) (js.Value, error) {
		arrow, err := r.NewLentMethod("", 1, func(call js.FunctionCall) (js.Value, error) {
			return loop.inV(h, arrowSite, js.Value{}, func() (js.Value, error) {
				cb := call.Argument(0)
				if !cb.IsFunction() {
					return js.Value{}, r.ThrowTypeError("cb is not a function")
				}
				return cb.Call(js.Value{}, rest(call, 1)...)
			})
		})
		if err != nil {
			return js.Value{}, err
		}
		return loop.inV(h, snapshotSite, call.This, func() (js.Value, error) {
			bind, err := als.Get("bind")
			if err != nil {
				return js.Value{}, err
			}
			return apply(r, bind, als, []js.Value{arrow})
		})
	})
}

// storageDeps are what both AsyncLocalStorage modules start from: the loop's hooks and async_hooks'
// AsyncResource.
func storageDeps(r *js.Runtime) (*EventLoop, *asyncHooks, js.Value, js.Value, error) {
	loop := Get(r)
	if loop == nil {
		return nil, nil, js.Value{}, js.Value{}, nerrors.Throw(r.NewError("Error", "AsyncLocalStorage needs an event loop"))
	}
	h, err := loop.jsHooksOf()
	if err != nil {
		return nil, nil, js.Value{}, js.Value{}, err
	}
	hooks, err := builtin.Require(r, "async_hooks")
	if err != nil {
		return nil, nil, js.Value{}, js.Value{}, err
	}
	asyncResource, err := hooks.Get("AsyncResource")
	return loop, h, hooks, asyncResource.Keep(), err
}

func loadFrameStorage(r *js.Runtime, module js.Value) error {
	loop, h, _, asyncResource, err := storageDeps(r)
	if err != nil {
		return err
	}
	frameCtor, err := builtin.Require(r, "internal/async_context_frame")
	if err != nil {
		return err
	}
	frameCtor = frameCtor.Keep()
	fc, err := frameClassOf(r, frameCtor)
	if err != nil {
		return err
	}
	enabled := builtin.OptionValue("--experimental-async-context-frame") == true
	mapCtor, err := r.Get("Map")
	if err != nil {
		return err
	}
	mapProto, err := mapCtor.Get("prototype")
	if err != nil {
		return err
	}
	mapGet, err := mapProto.Get("get")
	if err != nil {
		return err
	}
	mapGet = mapGet.Keep()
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
	enterWith := func(this, data js.Value) error {
		frame, err := r.New(frameCtor, this, data)
		if err != nil {
			return err
		}
		set(frame)
		return nil
	}

	als, err := goutil.Class(r, "AsyncLocalStorage", 0, r.NewLentFunction, func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	als = als.Keep()
	if err := storageStatics(loop, h, als, asyncResource, ahsFrameBind, ahsFrameSnapshot, ahsFrameSnapshotArrow); err != nil {
		return err
	}
	proto, err := als.Get("prototype")
	if err != nil {
		return err
	}
	var enterWithFn js.Value
	enterWithKey, err := r.PropKey("enterWith")
	if err != nil {
		return err
	}
	getKey, err := r.PropKey("get")
	if err != nil {
		return err
	}
	// runEnter is run's this.enterWith(store) on another enterWith than the class's own.
	runEnter := func(this, data js.Value) error {
		fn, err := getProp(r, this, enterWithKey)
		if err != nil {
			return err
		}
		if fn.StrictEquals(enterWithFn) {
			return enterWith(this, data)
		}
		return loop.in(h, ahsFrameRunEnter, this, func() error {
			if !fn.IsFunction() {
				return r.ThrowTypeError("this.enterWith is not a function")
			}
			_, err := fn.Call(this, data)
			return err
		})
	}
	methods := []struct {
		name   string
		length int
		fn     js.Func
		raw    js.RawFunc
	}{
		{"disable", 0, func(call js.FunctionCall) (js.Value, error) {
			disable, err := frameCtor.Get("disable")
			if err != nil {
				return js.Value{}, err
			}
			_, err = disable.Call(frameCtor, call.This)
			return js.Value{}, err
		}, nil},
		{"enterWith", 1, func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, enterWith(call.This, call.Argument(0))
		}, nil},
		{"run", 2, nil, func(c js.RawCall) (js.Raw, error) {
			this := c.This()
			prior, err := current()
			if err != nil {
				return js.Raw{}, err
			}
			if fn, ok := r.DataProperty(this, enterWithKey); ok && fn.SameObject(enterWithFn.Raw()) {
				var frame js.Raw
				if frame, err = fc.construct(r, c, fc.ctor.Raw(), this, c.Arg(0)); err == nil && enabled {
					r.SetContinuationRaw(frame)
				}
			} else {
				err = runEnter(c.Lend(this), c.Lend(c.Arg(0)))
			}
			if err != nil {
				return js.Raw{}, err
			}
			c.EnterFrame(h.sites[ahsFrameRun], this)
			res, err := applyRest(r, c, c.Arg(1), h.js.null, 2)
			c.LeaveFrame()
			set(prior)
			return res, err
		}},
		{"exit", 1, func(call js.FunctionCall) (js.Value, error) {
			this := call.This
			return loop.inV(h, ahsFrameExit, this, func() (js.Value, error) {
				run, err := getName(r, this, "run")
				if err != nil {
					return js.Value{}, err
				}
				if !run.IsFunction() {
					return js.Value{}, r.ThrowTypeError("this.run is not a function")
				}
				return run.Call(this, append([]js.Value{{}}, call.Arguments...)...)
			})
		}, nil},
	}
	for _, m := range methods {
		var f js.Value
		if m.raw != nil {
			f, err = r.NewRawMethod(m.name, m.length, m.raw)
		} else {
			f, err = r.NewLentMethod(m.name, m.length, m.fn)
		}
		if err != nil {
			return err
		}
		if err := proto.DefineDataProperty(m.name, f, true, false, true); err != nil {
			return err
		}
		if m.name == "enterWith" {
			enterWithFn = f.Keep()
		}
	}
	// getStore is AsyncContextFrame.current()?.get(this). Its fast variant answers when the frame's get
	// is Map.prototype.get, read with no getter run, as the builtin's own lookup.
	getStore, err := r.NewFastMethod("getStore", 0, func(c js.FastCall) (js.Raw, bool) {
		if !enabled {
			return js.Raw{}, true
		}
		frame := r.ContinuationRaw()
		if frame.IsNullish() {
			return js.Raw{}, true
		}
		if get, ok := r.DataProperty(frame, getKey); !ok || !get.SameObject(mapGet.Raw()) {
			return js.Raw{}, false
		}
		return r.MapEntry(frame, c.This())
	}, func(c js.RawCall) (js.Raw, error) {
		frame, err := current()
		if err != nil || frame.IsNullish() {
			return js.Raw{}, err
		}
		get, err := frame.GetProp(getKey)
		if err != nil {
			return js.Raw{}, err
		}
		var v js.Value
		switch this := c.Lend(c.This()); {
		case get.StrictEquals(mapGet):
			v, err = frame.MapGet(this)
		case !get.IsFunction():
			err = r.ThrowTypeError("AsyncContextFrame.current(...)?.get is not a function")
		default:
			v, err = get.Call(frame, this)
		}
		return v.Raw(), err
	})
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty("getStore", getStore, true, false, true); err != nil {
		return err
	}
	return module.Set("exports", als)
}

func loadHookStorage(r *js.Runtime, module js.Value) error {
	loop, h, hooks, asyncResource, err := storageDeps(r)
	if err != nil {
		return err
	}
	var storageList []js.Value
	// call is this[name](...args), the TypeError of a method that is not one V8's.
	call := func(this js.Value, name string, args ...js.Value) (js.Value, error) {
		fn, err := getName(r, this, name)
		if err != nil {
			return js.Value{}, err
		}
		if !fn.IsFunction() {
			return js.Value{}, r.ThrowTypeError("this.%s is not a function", name)
		}
		return fn.Call(this, args...)
	}
	// store is this.kResourceStore.
	store := func(this js.Value) (js.Value, error) { return getName(r, this, "kResourceStore") }
	init, err := r.NewLentMethod("init", 4, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, loop.in(h, ahsStoreInit, c.This, func() error {
			current, err := loop.executionAsyncResource(h)
			if err != nil {
				return err
			}
			for i := 0; i < len(storageList); i++ {
				if _, err := call(storageList[i], "_propagate", c.Argument(3), current, c.Argument(1)); err != nil {
					return err
				}
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	fns, err := newObject(r, "init", init)
	if err != nil {
		return err
	}
	createHook, err := hooks.Get("createHook")
	if err != nil {
		return err
	}
	storageHook, err := createHook.Call(js.Value{}, fns)
	if err != nil {
		return err
	}
	storageHook = storageHook.Keep()

	als, err := goutil.Class(r, "AsyncLocalStorage", 0, r.NewLentFunction, func(c js.FunctionCall) (js.Value, error) {
		sym, err := r.NewSymbol("kResourceStore")
		if err != nil {
			return js.Value{}, err
		}
		if err := c.This.Set("kResourceStore", sym); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, c.This.Set("enabled", false)
	})
	if err != nil {
		return err
	}
	als = als.Keep()
	if err := storageStatics(loop, h, als, asyncResource, ahsStoreBind, ahsStoreSnapshot, ahsStoreSnapshotArrow); err != nil {
		return err
	}
	proto, err := als.Get("prototype")
	if err != nil {
		return err
	}
	enabled := func(this js.Value) (bool, error) {
		v, err := getName(r, this, "enabled")
		return v.ToBoolean(), err
	}
	// scoped is ReflectApply(callback, null, args) at site s.
	scoped := func(s ahs, this, callback js.Value, args []js.Value) (js.Value, error) {
		return loop.inV(h, s, this, func() (js.Value, error) { return apply(r, callback, h.js.null, args) })
	}
	methods := []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"disable", 0, func(c js.FunctionCall) (js.Value, error) {
			this := c.This
			on, err := enabled(this)
			if err != nil || !on {
				return js.Value{}, err
			}
			if err := setName(r, this, "enabled", false); err != nil {
				return js.Value{}, err
			}
			i := slices.IndexFunc(storageList, this.StrictEquals)
			if i < 0 {
				i = len(storageList) - 1 // ArrayPrototypeSplice(list, -1, 1) takes the last
			}
			if i >= 0 {
				storageList = slices.Delete(storageList, i, i+1)
			}
			if len(storageList) == 0 {
				_, err = call(storageHook, "disable")
			}
			return js.Value{}, err
		}},
		{"_enable", 0, func(c js.FunctionCall) (js.Value, error) {
			this := c.This
			on, err := enabled(this)
			if err != nil || on {
				return js.Value{}, err
			}
			if err := setName(r, this, "enabled", true); err != nil {
				return js.Value{}, err
			}
			storageList = append(storageList, this.Keep())
			_, err = call(storageHook, "enable")
			return js.Value{}, err
		}},
		{"_propagate", 3, func(c js.FunctionCall) (js.Value, error) {
			this, resource, trigger := c.This, c.Argument(0), c.Argument(1)
			key, err := store(this)
			if err != nil {
				return js.Value{}, err
			}
			v, err := goutil.Get(r, trigger, key)
			if err != nil {
				return js.Value{}, err
			}
			on, err := enabled(this)
			if err != nil || !on {
				return js.Value{}, err
			}
			return js.Value{}, goutil.Set(r, resource, key, v)
		}},
		{"enterWith", 1, func(c js.FunctionCall) (js.Value, error) {
			this := c.This
			if err := loop.in(h, ahsStoreEnterEnable, this, func() error {
				_, err := call(this, "_enable")
				return err
			}); err != nil {
				return js.Value{}, err
			}
			resource, err := loop.executionAsyncResource(h)
			if err != nil {
				return js.Value{}, err
			}
			key, err := store(this)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, goutil.Set(r, resource, key, c.Argument(0))
		}},
		{"run", 2, func(c js.FunctionCall) (js.Value, error) {
			this, data, callback, args := c.This, c.Argument(0), c.Argument(1), rest(c, 2)
			cur, err := loop.inV(h, ahsStoreRunGet, this, func() (js.Value, error) { return call(this, "getStore") })
			if err != nil {
				return js.Value{}, err
			}
			if sameValue(data, cur) {
				return scoped(ahsStoreRunSame, this, callback, args)
			}
			if err := loop.in(h, ahsStoreRunEnable, this, func() error {
				_, err := call(this, "_enable")
				return err
			}); err != nil {
				return js.Value{}, err
			}
			resource, err := loop.executionAsyncResource(h)
			if err != nil {
				return js.Value{}, err
			}
			key, err := store(this)
			if err != nil {
				return js.Value{}, err
			}
			old, err := goutil.Get(r, resource, key)
			if err != nil {
				return js.Value{}, err
			}
			if err := goutil.Set(r, resource, key, data); err != nil {
				return js.Value{}, err
			}
			res, err := scoped(ahsStoreRun, this, callback, args)
			if serr := goutil.Set(r, resource, key, old); serr != nil {
				return js.Value{}, serr
			}
			return res, err
		}},
		{"exit", 1, func(c js.FunctionCall) (js.Value, error) {
			this, callback, args := c.This, c.Argument(0), rest(c, 1)
			on, err := enabled(this)
			if err != nil {
				return js.Value{}, err
			}
			if !on {
				return scoped(ahsStoreExitOff, this, callback, args)
			}
			if err := loop.in(h, ahsStoreExitDisable, this, func() error {
				_, err := call(this, "disable")
				return err
			}); err != nil {
				return js.Value{}, err
			}
			res, err := scoped(ahsStoreExit, this, callback, args)
			if eerr := loop.in(h, ahsStoreExitEnable, this, func() error {
				_, err := call(this, "_enable")
				return err
			}); eerr != nil {
				return js.Value{}, eerr
			}
			return res, err
		}},
		{"getStore", 0, func(c js.FunctionCall) (js.Value, error) {
			this := c.This
			on, err := enabled(this)
			if err != nil || !on {
				return js.Value{}, err
			}
			resource, err := loop.executionAsyncResource(h)
			if err != nil {
				return js.Value{}, err
			}
			key, err := store(this)
			if err != nil {
				return js.Value{}, err
			}
			return goutil.Get(r, resource, key)
		}},
	}
	for _, m := range methods {
		if err := method(r, proto, m.name, m.length, m.fn); err != nil {
			return err
		}
	}
	return module.Set("exports", als)
}

// setName is strict-mode o[name] = v: assigning to undefined, null or another primitive throws V8's
// TypeError.
func setName(r *js.Runtime, o js.Value, name string, v any) error {
	switch {
	case o.IsNullish():
		return r.ThrowTypeError("Cannot set properties of %s (setting '%s')", o.String(), name)
	case !o.IsObject():
		return r.ThrowTypeError("Cannot create property '%s' on %s '%s'", name, o.TypeOf(), o.String())
	}
	return o.Set(name, v)
}
