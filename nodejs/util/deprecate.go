package util

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/warning"
)

// The data of a deprecated wrapper (deprecate, pendingDeprecate): the wrapper, the function it
// wraps, the warning's message and code, and its state.
const (
	depSelf = iota
	depFn
	depMsg
	depCode
	depState
)

// A deprecated wrapper's state bits: useEmitSync, and the warning already emitted (warned).
const (
	depSync   = 1
	depWarned = 2
)

// deprecate is deprecate(fn, msg, code, useEmitSync).
func (u *internalUtil) deprecate(c js.FunctionCall) (js.Value, error) {
	code := c.Argument(2)
	if !code.IsUndefined() {
		if err := u.in(u.sites.deprecateValidate, c.This, u.deprecateFn, func() error {
			return nerrors.ValidateString(u.r, code, "code")
		}); err != nil {
			return js.Value{}, err
		}
	}
	return u.newDeprecated(c.Argument(0), c.Argument(1), code, c.Argument(3), c.This)
}

// newDeprecated is the function deprecate returns: born from the template with fn's prototype as
// its own when fn has one, a fresh one otherwise, and fn as its prototype.
func (u *internalUtil) newDeprecated(fn, msg, code, sync, this js.Value) (js.Value, error) {
	r := u.r
	state := 0
	if sync.ToBoolean() {
		state = depSync
	}
	data, err := r.NewArray(js.Value{}, fn, msg, code, r.Number(float64(state)))
	if err != nil {
		return js.Value{}, err
	}
	f, err := u.deprecatedT.New(data)
	if err != nil {
		return js.Value{}, err
	}
	if err := data.SetIndex(depSelf, f); err != nil {
		return js.Value{}, err
	}
	if fn.IsObject() {
		err = f.SetPrototype(fn)
	} else {
		_, err = u.inV(u.sites.deprecateSetProto, this, u.deprecateFn, func() (js.Value, error) {
			return u.callPrimordial("ObjectSetPrototypeOf", f, fn)
		})
	}
	if err != nil {
		return js.Value{}, err
	}
	proto, err := u.inV(u.sites.deprecateProto, this, u.deprecateFn, func() (js.Value, error) {
		if fn.IsObject() {
			return fn.GetProp(u.protoKey)
		}
		return goutil.Get(r, fn, u.protoKey.Value())
	})
	if err != nil {
		return js.Value{}, err
	}
	if proto.ToBoolean() {
		err = f.DefineDataProperty("prototype", proto, true, false, false)
	} else {
		err = r.MakeConstructor(f, 0)
	}
	return f, err
}

// deprecated is the call of a deprecate wrapper: the warning unless process.noDeprecation, then fn
// called, or constructed with new.target.
func (u *internalUtil) deprecated(c js.FunctionCall) (js.Value, error) {
	d := c.Data
	self, err := d.GetIndex(depSelf)
	if err != nil {
		return js.Value{}, err
	}
	noDeprecation, err := u.processGet("noDeprecation")
	if err != nil {
		return js.Value{}, err
	}
	if !noDeprecation.ToBoolean() {
		if err := u.emitDeprecation(d, self, c.This, u.sites.deprecatedEmit, false); err != nil {
			return js.Value{}, err
		}
	}
	fn, err := d.GetIndex(depFn)
	if err != nil {
		return js.Value{}, err
	}
	if !c.NewTarget.IsUndefined() {
		return u.inV(u.sites.deprecatedConstruct, c.This, self, func() (js.Value, error) {
			return u.reflectConstruct(fn, c.Arguments, c.NewTarget)
		})
	}
	return u.inV(u.sites.deprecatedCall, c.This, self, func() (js.Value, error) {
		return u.reflectApply(fn, c.This, c.Arguments)
	})
}

// pendingDeprecate is pendingDeprecate(fn, msg, code): deprecate's wrapper whose warning waits for
// --pending-deprecation.
func (u *internalUtil) pendingDeprecate(c js.FunctionCall) (js.Value, error) {
	r := u.r
	st, err := r.ToValue(0)
	if err != nil {
		return js.Value{}, err
	}
	data, err := r.NewArray(js.Value{}, c.Argument(0), c.Argument(1), c.Argument(2), st)
	if err != nil {
		return js.Value{}, err
	}
	f, err := u.pendingT.New(data)
	if err != nil {
		return js.Value{}, err
	}
	return f, data.SetIndex(depSelf, f)
}

// pendingDeprecated is the call of a pendingDeprecate wrapper.
func (u *internalUtil) pendingDeprecated(c js.FunctionCall) (js.Value, error) {
	d := c.Data
	self, err := d.GetIndex(depSelf)
	if err != nil {
		return js.Value{}, err
	}
	if err := u.emitDeprecation(d, self, c.This, u.sites.pendingEmit, true); err != nil {
		return js.Value{}, err
	}
	fn, err := d.GetIndex(depFn)
	if err != nil {
		return js.Value{}, err
	}
	site := u.sites.pendingCall
	if !c.NewTarget.IsUndefined() {
		site = u.sites.pendingConstruct
	}
	return u.inV(site, c.This, self, func() (js.Value, error) { return u.reflectApply(fn, c.This, c.Arguments) })
}

// emitDeprecation is getDeprecationWarningEmitter's function, the wrapper self calling it at site:
// the first time (and with pending, only under --pending-deprecation), the warning, once per code.
func (u *internalUtil) emitDeprecation(d, self, this js.Value, site js.FrameSite, pending bool) error {
	stv, err := d.GetIndex(depState)
	if err != nil {
		return err
	}
	n, err := stv.ToNumber()
	if err != nil {
		return err
	}
	state := int(n)
	if state&depWarned != 0 || pending && !isPendingDeprecation() {
		return nil
	}
	st, err := u.r.ToValue(state | depWarned)
	if err != nil {
		return err
	}
	if err := d.SetIndex(depState, st); err != nil {
		return err
	}
	msg, err := d.GetIndex(depMsg)
	if err != nil {
		return err
	}
	code, err := d.GetIndex(depCode)
	if err != nil {
		return err
	}
	return u.in(site, this, self, func() error {
		if code.IsString() && code.String() == "ExperimentalWarning" {
			return u.in(u.sites.emitDeprecation, js.Value{}, js.Value{}, func() error { return u.emitWarning(msg, code, self) })
		}
		if code.IsUndefined() {
			return u.in(u.sites.emitDeprecationNo, js.Value{}, js.Value{}, func() error {
				return u.emitWarning(msg, u.str("DeprecationWarning"), self)
			})
		}
		warned, err := u.codesWarned.SetHas(code)
		if err != nil || warned {
			return err
		}
		if err := u.in(u.sites.emitDeprecationCode, js.Value{}, js.Value{}, func() error {
			args := []js.Value{msg, u.str("DeprecationWarning"), code, self}
			if state&depSync == 0 {
				return u.emitWarning(args...)
			}
			w, err := builtin.Require(u.r, "internal/process/warning")
			if err != nil {
				return err
			}
			sync, err := w.Get("emitWarningSync")
			if err != nil {
				return err
			}
			_, err = u.r.Call(sync, js.Value{}, args...)
			return err
		}); err != nil {
			return err
		}
		return u.codesWarned.SetAdd(code)
	})
}

// isPendingDeprecation is --pending-deprecation without --no-deprecation.
func isPendingDeprecation() bool {
	pending, _ := builtin.OptionValue("--pending-deprecation").(bool)
	no, _ := builtin.OptionValue("--no-deprecation").(bool)
	return pending && !no
}

// reflectApply is ReflectApply(fn, this, args): the call, or for an fn that is no function the
// TypeError Reflect.apply throws.
func (u *internalUtil) reflectApply(fn, this js.Value, args []js.Value) (js.Value, error) {
	if fn.IsFunction() {
		return u.r.Call(fn, this, args...)
	}
	list, err := u.r.NewArray(args...)
	if err != nil {
		return js.Value{}, err
	}
	return u.callPrimordial("ReflectApply", fn, this, list)
}

// reflectConstruct is ReflectConstruct(fn, args, newTarget).
func (u *internalUtil) reflectConstruct(fn js.Value, args []js.Value, newTarget js.Value) (js.Value, error) {
	list, err := u.r.NewArray(args...)
	if err != nil {
		return js.Value{}, err
	}
	return u.callPrimordial("ReflectConstruct", fn, list, newTarget)
}

// emitExperimentalWarning is emitExperimentalWarning(feature, messagePrefix, code, ctor), once per
// feature, the set shared with the Go modules' warning.Experimental.
func (u *internalUtil) emitExperimentalWarning(c js.FunctionCall) (js.Value, error) {
	r := u.r
	feature, prefix := c.Argument(0), c.Argument(1)
	seen, err := warning.ExperimentalWarnings(r)
	if err != nil {
		return js.Value{}, err
	}
	if has, err := seen.SetHas(feature); err != nil || has {
		return js.Value{}, err
	}
	if err := seen.SetAdd(feature); err != nil {
		return js.Value{}, err
	}
	name, err := feature.ToString()
	if err != nil {
		return js.Value{}, err
	}
	msg := name + " is an experimental feature and might change at any time"
	if prefix.ToBoolean() {
		p, err := r.ToPrimitive(prefix)
		if err != nil {
			return js.Value{}, err
		}
		s, err := p.ToString()
		if err != nil {
			return js.Value{}, err
		}
		msg = s + msg
	}
	return js.Value{}, u.in(u.sites.emitExperimental, c.This, u.emitExperimentalFn, func() error {
		return u.emitWarning(u.str(msg), u.str("ExperimentalWarning"), c.Argument(2), c.Argument(3))
	})
}
