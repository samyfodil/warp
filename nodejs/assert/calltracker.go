package assert

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
	"github.com/samyfodil/warp/nodejs/util"
)

// internal/assert/calltracker: CallTracker, whose tracked functions count their calls. A tracker's
// and a context's private fields are internal fields, so what they hold is traced with them.

// A tracker's internal fields: its brand, its contexts in the order calls made them (#callChecks),
// and the WeakMap from each function it tracks to the function's context (#trackedFunctions).
const (
	ctBrand = iota
	ctChecks
	ctTracked
	ctFields
)

// A context's internal fields: CallTrackerContext's private fields.
const (
	cxCalls = iota
	cxExpected
	cxName
	cxStack
	cxFields
)

// trackerMod is internal/assert/calltracker in a Runtime.
type trackerMod struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames
	e *errMod

	brand, process, errorCtor, proxyCtor, noop                js.Value
	weakMap, wmGet, wmSet, wmHas, freeze, slice, reflectApply js.Value
	ctxProto                                                  js.Value // CallTrackerContext.prototype
	fns                                                       map[string]js.Value
	trap                                                      *js.FunctionTemplate
}

func loadCallTracker(r *js.Runtime, module js.Value) error {
	t := &trackerMod{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/assert/calltracker"), fns: map[string]js.Value{}}
	if _, err := builtin.Require(r, "internal/errors"); err != nil {
		return err
	}
	var err error
	if t.e, err = errModOf(r); err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/validators"); err != nil {
		return err
	}
	prims, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{
		{&t.errorCtor, "Error"}, {&t.proxyCtor, "Proxy"}, {&t.noop, "FunctionPrototype"},
		{&t.weakMap, "WeakMap"}, {&t.wmGet, "WeakMapPrototypeGet"}, {&t.wmSet, "WeakMapPrototypeSet"},
		{&t.wmHas, "WeakMapPrototypeHas"}, {&t.freeze, "ObjectFreeze"}, {&t.slice, "ArrayPrototypeSlice"},
		{&t.reflectApply, "ReflectApply"},
	} {
		v, err := prims.Get(p.name)
		if err := keep(p.dst, v, err); err != nil {
			return err
		}
	}
	process, err := require.Require(r, "process")
	if err := keep(&t.process, process, err); err != nil {
		return err
	}
	brand, err := r.NewObject()
	if err := keep(&t.brand, brand, err); err != nil {
		return err
	}
	ctxCls, err := goutil.Class(r, "CallTrackerContext", 1, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.ThrowTypeError("Illegal constructor")
	})
	if err != nil {
		return err
	}
	ctxProto, err := ctxCls.Get("prototype")
	if err := keep(&t.ctxProto, ctxProto, err); err != nil {
		return err
	}
	cls, err := goutil.Class(r, "CallTracker", 0, r.NewScopedFunction, t.construct)
	if err != nil {
		return err
	}
	proto, err := cls.Get("prototype")
	if err != nil {
		return err
	}
	for _, m := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"reset", 1, t.reset}, {"getCalls", 1, t.getCalls}, {"calls", 1, t.calls}, {"report", 0, t.report},
		{"verify", 0, t.verify},
	} {
		fn, err := r.NewScopedMethod(m.name, m.length, m.fn)
		if err != nil {
			return err
		}
		t.fns[m.name] = fn.Keep()
		if err := proto.DefineDataProperty(m.name, fn, true, false, true); err != nil {
			return err
		}
	}
	return module.Set("exports", cls)
}

// construct is new CallTracker(): its private fields made.
func (t *trackerMod) construct(c js.FunctionCall) (js.Value, error) {
	this := c.This
	if err := this.SetInternalFieldCount(ctFields); err != nil {
		return js.Value{}, err
	}
	checks, err := t.r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	tracked, err := t.r.Construct(t.weakMap, t.weakMap)
	if err != nil {
		return js.Value{}, err
	}
	for i, v := range [...]js.Value{t.brand, checks, tracked} {
		if err := this.SetInternalField(i, v); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}

// field is this.#name, the tracker's internal field i; V8's TypeError when this is no tracker.
func (t *trackerMod) field(x *goutil.Run, line, col int, this js.Value, i int, name string) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	if !t.isTracker(this) {
		x.At(line, col)
		x.Fail(t.r.ThrowTypeError("Cannot read private member %s from an object whose class did not declare it", name))
		return js.Value{}
	}
	v, err := this.GetInternalField(i)
	x.Fail(err)
	return v
}

func (t *trackerMod) isTracker(v js.Value) bool {
	if !v.IsObject() || v.InternalFieldCount() != ctFields {
		return false
	}
	b, err := v.GetInternalField(ctBrand)
	return err == nil && b.SameAs(t.brand)
}

// method runs the method name's body in its frame, called on this.
func (t *trackerMod) method(name string, line, col int, this js.Value, body func(x *goutil.Run) js.Value) (js.Value, error) {
	return t.l.In(t.f, name, line, col, this, t.fns[name], body)
}

// trackedContext is this.#getTrackedFunction(tracked), called at line:col.
func (t *trackerMod) trackedContext(x *goutil.Run, line, col int, this, tracked js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	x.At(line, col)
	if !t.isTracker(this) {
		x.Fail(t.r.ThrowTypeError("Receiver must be an instance of class CallTracker"))
		return js.Value{}
	}
	v, err := t.l.In(t.f, "#getTrackedFunction", 78, 33, this, js.Value{}, func(y *goutil.Run) js.Value {
		wm := t.field(y, 78, 10, this, ctTracked, "#trackedFunctions")
		if !y.Prim(78, 33, t.wmHas, wm, tracked).ToBoolean() {
			y.At(79, 13)
			y.Fail(errors.ArgValue(t.r, "tracked", tracked, "is not a tracked function"))
			return js.Value{}
		}
		return y.Prim(81, 35, t.wmGet, wm, tracked)
	})
	x.Fail(err)
	return v
}

// resetContext is context.reset().
func (t *trackerMod) resetContext(x *goutil.Run, ctx js.Value) {
	calls := x.Array()
	if x.Err == nil {
		x.Fail(ctx.SetInternalField(cxCalls, calls))
	}
}

func (t *trackerMod) reset(c js.FunctionCall) (js.Value, error) {
	tracked := c.Argument(0)
	return t.method("reset", 86, 24, c.This, func(x *goutil.Run) js.Value {
		if tracked.IsUndefined() {
			checks := t.field(x, 86, 12, c.This, ctChecks, "#callChecks")
			for _, ctx := range elements(x, checks) {
				t.resetContext(x, ctx)
			}
			return js.Value{}
		}
		ctx := t.trackedContext(x, 90, 29, c.This, tracked)
		if x.Err == nil {
			t.resetContext(x, ctx)
		}
		return js.Value{}
	})
}

func (t *trackerMod) getCalls(c js.FunctionCall) (js.Value, error) {
	tracked := c.Argument(0)
	return t.method("getCalls", 94, 36, c.This, func(x *goutil.Run) js.Value {
		ctx := t.trackedContext(x, 94, 36, c.This, tracked)
		if x.Err != nil {
			return js.Value{}
		}
		calls, err := ctx.GetInternalField(cxCalls)
		x.Fail(err)
		return x.Prim(53, 12, t.freeze, x.Prim(53, 25, t.slice, calls))
	})
}

// reportFields are the keys of a context's report.
var reportFields = goutil.NewLiteral("message", "actual", "expected", "operator", "stack")

func (t *trackerMod) calls(c js.FunctionCall) (js.Value, error) {
	fn, expected := c.Argument(0), c.Argument(1)
	if expected.IsUndefined() {
		expected = t.r.Number(1)
	}
	return t.method("calls", 98, 17, c.This, func(x *goutil.Run) js.Value {
		if x.Get(98, 17, t.process, "_exiting").ToBoolean() {
			x.At(99, 13)
			x.Fail(errors.ThrowNew(t.r, "", "ERR_UNAVAILABLE_DURING_EXIT"))
			return js.Value{}
		}
		if fn.IsNumber() {
			expected, fn = fn, t.noop
		} else if fn.IsUndefined() {
			fn = t.noop
		}
		x.Do(107, 5, func() (js.Value, error) {
			return util.Validate(t.r, util.ValidateUint32, expected, x.Str("expected"), x.Bool(true))
		})
		stack := x.Construct(112, 19, t.errorCtor)
		name := x.Get(113, 16, fn, "name")
		if x.Err != nil {
			return js.Value{}
		}
		if !name.ToBoolean() {
			name = x.Str("calls")
		}
		ctx := x.Do(109, 21, func() (js.Value, error) {
			ctx, err := t.r.NewObjectWithPrototype(t.ctxProto)
			if err != nil {
				return js.Value{}, err
			}
			if err := ctx.SetInternalFieldCount(cxFields); err != nil {
				return js.Value{}, err
			}
			calls, err := t.r.NewArray()
			if err != nil {
				return js.Value{}, err
			}
			for i, v := range [...]js.Value{calls, expected, name, stack} {
				if err := ctx.SetInternalField(i, v); err != nil {
					return js.Value{}, err
				}
			}
			return ctx, nil
		})
		handler := x.Do(115, 21, func() (js.Value, error) {
			h, err := t.r.NewObjectWithPrototype(x.Null())
			if err != nil {
				return js.Value{}, err
			}
			trap, err := t.l.Closure(&t.trap, "apply", 3, t.apply, ctx, false)
			if err != nil {
				return js.Value{}, err
			}
			return h, h.Set("apply", trap)
		})
		tracked := x.Do(115, 21, func() (js.Value, error) { return t.r.Construct(t.proxyCtor, t.proxyCtor, fn, handler) })
		checks := t.field(x, 122, 10, c.This, ctChecks, "#callChecks")
		x.Push(122, 22, checks, ctx)
		wm := t.field(x, 123, 10, c.This, ctTracked, "#trackedFunctions")
		x.Prim(123, 28, t.wmSet, wm, tracked, ctx)
		return tracked
	})
}

// apply is the tracked function's apply trap: the call counted, then made.
func (t *trackerMod) apply(c js.FunctionCall) (js.Value, error) {
	ctx, fn, thisArg, argList := c.Data, c.Argument(0), c.Argument(1), c.Argument(2)
	return t.l.In(t.f, "apply", 118, 17, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.At(118, 17)
		_, err := t.l.In(t.f, "track", 41, 36, ctx, js.Value{}, func(y *goutil.Run) js.Value {
			clone := y.Prim(41, 23, t.freeze, y.Prim(41, 36, t.slice, argList))
			call := y.Object("thisArg", thisArg, "arguments", clone)
			calls, err := ctx.GetInternalField(cxCalls)
			y.Fail(err)
			y.Push(42, 5, calls, y.Prim(42, 37, t.freeze, call))
			return js.Value{}
		})
		x.Fail(err)
		return x.Prim(119, 16, t.reflectApply, fn, thisArg, argList)
	})
}

func (t *trackerMod) report(c js.FunctionCall) (js.Value, error) {
	return t.method("report", 129, 27, c.This, func(x *goutil.Run) js.Value {
		errs := x.Array()
		checks := t.field(x, 129, 27, c.This, ctChecks, "#callChecks")
		for _, ctx := range elements(x, checks) {
			x.At(130, 31)
			msg, err := t.l.In(t.f, "report", 57, 14, ctx, js.Value{}, func(y *goutil.Run) js.Value {
				return t.contextReport(y, ctx)
			})
			x.Fail(err)
			if x.Err == nil && !msg.IsUndefined() {
				x.Push(132, 9, errs, msg)
			}
		}
		return errs
	})
}

// contextReport is CallTrackerContext's report(): undefined when the function was called as often as
// expected, else the details of the miss.
func (t *trackerMod) contextReport(x *goutil.Run, ctx js.Value) js.Value {
	var f [cxFields]js.Value
	for i := range f {
		v, err := ctx.GetInternalField(i)
		if err != nil {
			x.Fail(err)
			return js.Value{}
		}
		f[i] = v
	}
	n, err := f[cxCalls].Length()
	if err != nil {
		x.Fail(err)
		return js.Value{}
	}
	if int(n)-toInt(f[cxExpected]) == 0 {
		return js.Value{}
	}
	msg := text(nil).s("Expected the ").u(stringOf(x, 58, 44, t.e.stringFn, f[cxName])).s(" function to be executed ").
		u(units(x.ToStr(59, 40, f[cxExpected]))).s(" time(s) but was executed ").u(units(x.ToStr(60, 47, x.Number(float64(n))))).
		s(" time(s).").value(x)
	return x.New(reportFields, msg, x.Number(float64(n)), f[cxExpected], f[cxName], f[cxStack])
}

func (t *trackerMod) verify(c js.FunctionCall) (js.Value, error) {
	return t.method("verify", 139, 25, c.This, func(x *goutil.Run) js.Value {
		errs := x.Invoke(139, 25, c.This, "report", "this.report")
		if goutil.IsNumber(x.Get(140, 16, errs, "length"), 0) || x.Err != nil {
			return js.Value{}
		}
		var message js.Value
		if goutil.IsNumber(x.Get(143, 28, errs, "length"), 1) {
			message = x.Get(144, 17, x.GetK(144, 13, errs, x.Number(0)), "message")
		} else {
			message = x.Str("Functions were not called the expected number of times")
		}
		err := t.e.newError(x, 146, 11, x.Object("message", message, "details", errs))
		if x.Err == nil {
			x.Fail(t.r.Throw(err))
		}
		return js.Value{}
	})
}
