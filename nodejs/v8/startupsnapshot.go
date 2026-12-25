package v8

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// internal/v8/startup_snapshot, node 23.11.1's lib/internal/v8/startup_snapshot.js in Go: whether a
// startup snapshot is being built (internalBinding('mksnapshot')'s isBuildingSnapshotBuffer), the
// checks that need one or refuse one, and the callbacks a snapshot build runs.

const startupSnapshotScript = "node:internal/v8/startup_snapshot"

func init() { builtin.RegisterInternal("internal/v8/startup_snapshot", loadStartupSnapshot) }

// A snapshotCallback is a callback added with its data.
type snapshotCallback struct{ fn, data js.Value }

// startupSnapshot is internal/v8/startup_snapshot in a Runtime.
type startupSnapshot struct {
	lib *v8Lib

	buffer                                                 js.Value // isBuildingSnapshotBuffer
	setSerialize, setDeserialize, setMain                  js.Value // the binding's
	isBuilding, throwIfBuilding, addDeserialize, addSerial js.Value
	setMainFn, initialize, runDeserialize, runSerialize    js.Value
	addAfterUser                                           js.Value
	deserializeCallbacks, serializeCallbacks, afterUserCbs []snapshotCallback
	deserializeCallbackIsSet, deserializeMainIsSet         bool
	mainT                                                  *js.FunctionTemplate
}

func loadStartupSnapshot(r *js.Runtime, module js.Value) error {
	lib := libOf(r)
	s := &startupSnapshot{lib: lib}
	if err := builtin.Take(lib.r, lib.l,
		builtin.Imp("internal/validators", nil), builtin.Imp("internal/errors", nil),
		builtin.Bind("mksnapshot", &s.setSerialize, "setSerializeCallback"),
		builtin.Bind("mksnapshot", &s.setDeserialize, "setDeserializeCallback"),
		builtin.Bind("mksnapshot", &s.setMain, "setDeserializeMainFunction"),
		builtin.Bind("mksnapshot", &s.buffer, "isBuildingSnapshotBuffer"),
	); err != nil {
		return err
	}
	if err := lib.l.Functions(
		goutil.Declare(&s.isBuilding, "isBuildingSnapshot", 0, s.isBuildingJS),
		goutil.Declare(&s.throwIfBuilding, "throwIfBuildingSnapshot", 1, s.throwIfBuildingJS),
		goutil.Declare(&s.runDeserialize, "runDeserializeCallbacks", 0, s.runDeserializeJS),
		goutil.Declare(&s.addDeserialize, "addDeserializeCallback", 2, s.addDeserializeJS),
		goutil.Declare(&s.runSerialize, "runSerializeCallbacks", 0, s.runSerializeJS),
		goutil.Declare(&s.addSerial, "addSerializeCallback", 2, s.addSerializeJS),
		goutil.Declare(&s.addAfterUser, "addAfterUserSerializeCallback", 2, s.addAfterUserJS),
		goutil.Declare(&s.initialize, "initializeCallbacks", 0, s.initializeJS),
		goutil.Declare(&s.setMainFn, "setDeserializeMainFunction", 2, s.setMainJS),
	); err != nil {
		return err
	}
	lib.snap = s
	namespace, err := lib.l.Scope("addDeserializeCallback", s.addDeserialize, "addSerializeCallback", s.addSerial,
		"setDeserializeMainFunction", s.setMainFn, "isBuildingSnapshot", s.isBuilding)
	if err != nil {
		return err
	}
	exports, err := lib.l.Scope("initializeCallbacks", s.initialize, "runDeserializeCallbacks", s.runDeserialize,
		"throwIfBuildingSnapshot", s.throwIfBuilding, "namespace", namespace,
		"addAfterUserSerializeCallback", s.addAfterUser)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// building is isBuildingSnapshotBuffer[0].
func (s *startupSnapshot) building() byte {
	if b, ok := s.lib.r.Bytes(s.buffer); ok && len(b) > 0 {
		return b[0]
	}
	return 0
}

func (s *startupSnapshot) isBuildingJS(js.FunctionCall) (js.Value, error) {
	return s.lib.r.Number(float64(s.building())), nil
}

// throwIfNotBuilding is throwIfNotBuildingSnapshot() called at line:3.
func (s *startupSnapshot) throwIfNotBuilding(x *goutil.Run, line int) {
	if x.Err != nil || s.building() != 0 {
		return
	}
	x.Do(line, 3, func() (js.Value, error) {
		return s.lib.l.In(s.lib.fsnap, "throwIfNotBuildingSnapshot", 27, 11, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			y.Fail(nerrors.ThrowNew(s.lib.r, "", "ERR_NOT_BUILDING_SNAPSHOT"))
			return js.Value{}
		})
	})
}

func (s *startupSnapshot) throwIfBuildingJS(c js.FunctionCall) (js.Value, error) {
	if s.building() == 0 {
		return js.Value{}, nil
	}
	return s.lib.l.In(s.lib.fsnap, "throwIfBuildingSnapshot", 33, 11, c.This, s.throwIfBuilding, func(x *goutil.Run) js.Value {
		x.Fail(nerrors.ThrowNew(s.lib.r, "", "ERR_NOT_SUPPORTED_IN_SNAPSHOT", c.Argument(0)))
		return js.Value{}
	})
}

// validateCallback is validateFunction(callback, 'callback') at line:3.
func (s *startupSnapshot) validateCallback(x *goutil.Run, line int, callback js.Value) {
	x.Do(line, 3, func() (js.Value, error) {
		return util.Validate(s.lib.r, util.ValidateFunction, callback, x.Str("callback"))
	})
}

// run calls each callback of *list with its data, first to last, as the callbacks may add more.
func (s *startupSnapshot) run(x *goutil.Run, line int, list *[]snapshotCallback) {
	for len(*list) > 0 && x.Err == nil {
		cb := (*list)[0]
		*list = (*list)[1:]
		x.Call(line, 5, cb.fn, js.Value{}, "callback", cb.data)
	}
}

func (s *startupSnapshot) runDeserializeJS(c js.FunctionCall) (js.Value, error) {
	return s.lib.l.In(s.lib.fsnap, "runDeserializeCallbacks", 42, 5, c.This, s.runDeserialize, func(x *goutil.Run) js.Value {
		s.run(x, 42, &s.deserializeCallbacks)
		return js.Value{}
	})
}

func (s *startupSnapshot) runSerializeJS(c js.FunctionCall) (js.Value, error) {
	return s.lib.l.In(s.lib.fsnap, "runSerializeCallbacks", 65, 5, c.This, s.runSerialize, func(x *goutil.Run) js.Value {
		s.run(x, 65, &s.serializeCallbacks)
		s.run(x, 69, &s.afterUserCbs)
		return js.Value{}
	})
}

func (s *startupSnapshot) addDeserializeJS(c js.FunctionCall) (js.Value, error) {
	callback, data := c.Argument(0), c.Argument(1)
	return s.lib.l.In(s.lib.fsnap, "addDeserializeCallback", 47, 3, c.This, s.addDeserialize, func(x *goutil.Run) js.Value {
		s.throwIfNotBuilding(x, 47)
		s.validateCallback(x, 48, callback)
		if x.Err != nil {
			return js.Value{}
		}
		if !s.deserializeCallbackIsSet {
			x.Call(54, 5, s.setDeserialize, js.Value{}, "setDeserializeCallback", s.runDeserialize)
			s.deserializeCallbackIsSet = x.Err == nil
		}
		s.deserializeCallbacks = append(s.deserializeCallbacks, snapshotCallback{callback.Keep(), data.Keep()})
		return js.Value{}
	})
}

func (s *startupSnapshot) addSerializeJS(c js.FunctionCall) (js.Value, error) {
	callback, data := c.Argument(0), c.Argument(1)
	return s.lib.l.In(s.lib.fsnap, "addSerializeCallback", 74, 3, c.This, s.addSerial, func(x *goutil.Run) js.Value {
		s.throwIfNotBuilding(x, 74)
		s.validateCallback(x, 75, callback)
		if x.Err == nil {
			s.serializeCallbacks = append(s.serializeCallbacks, snapshotCallback{callback.Keep(), data.Keep()})
		}
		return js.Value{}
	})
}

func (s *startupSnapshot) addAfterUserJS(c js.FunctionCall) (js.Value, error) {
	s.afterUserCbs = append(s.afterUserCbs, snapshotCallback{c.Argument(0).Keep(), c.Argument(1).Keep()})
	return js.Value{}, nil
}

// initializeJS is initializeCallbacks(): the serialize callbacks run only in a snapshot build.
func (s *startupSnapshot) initializeJS(c js.FunctionCall) (js.Value, error) {
	if s.building() == 0 {
		return js.Value{}, nil
	}
	return s.lib.l.In(s.lib.fsnap, "initializeCallbacks", 87, 5, c.This, s.initialize, func(x *goutil.Run) js.Value {
		return x.Call(87, 5, s.setSerialize, js.Value{}, "setSerializeCallback", s.runSerialize)
	})
}

func (s *startupSnapshot) setMainJS(c js.FunctionCall) (js.Value, error) {
	callback, data := c.Argument(0), c.Argument(1)
	return s.lib.l.In(s.lib.fsnap, "setDeserializeMainFunction", 93, 3, c.This, s.setMainFn, func(x *goutil.Run) js.Value {
		s.throwIfNotBuilding(x, 93)
		s.validateCallback(x, 97, callback)
		if x.Err != nil {
			return js.Value{}
		}
		if s.deserializeMainIsSet {
			x.Do(99, 11, func() (js.Value, error) {
				return js.Value{}, nerrors.ThrowNew(s.lib.r, "", "ERR_DUPLICATE_STARTUP_SNAPSHOT_MAIN_FUNCTION")
			})
			return js.Value{}
		}
		s.deserializeMainIsSet = true
		main := x.Closure(&s.mainT, "deserializeMain", 0, s.deserializeMain, x.Object("callback", callback, "data", data), true)
		return x.Call(103, 3, s.setMain, js.Value{}, "_setDeserializeMainFunction", main)
	})
}

// deserializeMain is the main function a snapshot's deserialization runs: the main thread's
// preparation, then the callback with its data.
func (s *startupSnapshot) deserializeMain(c js.FunctionCall) (js.Value, error) {
	lib := s.lib
	return lib.l.In(lib.fsnap, "deserializeMain", 107, 9, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		pre := x.Do(107, 9, func() (js.Value, error) { return builtin.Require(lib.r, "internal/process/pre_execution") })
		prepare := x.Get(105, 7, pre, "prepareMainThreadExecution")
		mark := x.Get(106, 7, pre, "markBootstrapComplete")
		x.Call(112, 5, prepare, js.Value{}, "prepareMainThreadExecution", x.Bool(false))
		x.Call(113, 5, mark, js.Value{}, "markBootstrapComplete")
		x.Call(114, 5, lib.l.Var(c.Data, "callback"), js.Value{}, "callback", lib.l.Var(c.Data, "data"))
		return js.Value{}
	})
}
