package process

import (
	"regexp"
	"slices"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// allowedFlags is process.allowedNodeEnvironmentFlags: on first read, the frozen set of the flags
// NODE_OPTIONS may carry (per_thread.js's buildAllowedFlags), which then replaces the accessor; a
// write replaces it with the value written.
func (p *proc) allowedFlags(b *builder) {
	r := p.r
	define := func(this, v js.Value) error {
		return this.DefineDataProperty("allowedNodeEnvironmentFlags", v, true, true, true)
	}
	b.accessor("allowedNodeEnvironmentFlags", func(call js.FunctionCall) (js.Value, error) {
		flags, err := newFlagsSet(r, builtin.AllowedEnvFlags())
		if err != nil {
			return js.Value{}, err
		}
		if err := p.o.Set("allowedNodeEnvironmentFlags", flags); err != nil {
			return js.Value{}, err
		}
		return p.o.Get("allowedNodeEnvironmentFlags")
	}, func(call js.FunctionCall) (js.Value, error) {
		return js.Value{}, define(call.This, call.Argument(0))
	}, true, true)
}

var (
	leadingDashes       = regexp.MustCompile(`^--?`)
	trailingValues      = regexp.MustCompile(`=.*$`)
	replaceUnderscoreRe = regexp.MustCompile(`_`)
)

// newFlagsSet is a frozen NodeEnvironmentFlagsSet over flags: a Set subclass that cannot be changed,
// whose has() accepts a flag with or without its leading dashes, with underscores for dashes and with
// a value after "=".
func newFlagsSet(r *js.Runtime, flags []string) (js.Value, error) {
	setCtor, err := r.Get("Set")
	if err != nil {
		return js.Value{}, err
	}
	setProto, err := setCtor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := r.NewConstructor("NodeEnvironmentFlagsSet", func(call js.FunctionCall) (js.Value, error) {
		if call.NewTarget.IsUndefined() {
			return js.Value{}, r.ThrowTypeError("Class constructor NodeEnvironmentFlagsSet cannot be invoked without 'new'")
		}
		return call.This, nil
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := ctor.SetPrototype(setCtor); err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(setProto); err != nil {
		return js.Value{}, err
	}
	nodeFlags := make([]string, len(flags))
	for i, f := range flags {
		nodeFlags[i] = leadingDashes.ReplaceAllString(f, "")
	}
	array, err := r.ToValue(append([]string{}, flags...))
	if err != nil {
		return js.Value{}, err
	}
	kInternal, err := r.NewSymbol("internal properties")
	if err != nil {
		return js.Value{}, err
	}
	// values is this[kInternal].set's method, the set made on first use.
	values := func(this js.Value, method string) (js.Value, error) {
		internal, err := this.GetKey(kInternal)
		if err != nil {
			return js.Value{}, err
		}
		set, err := internal.Get("set")
		if err != nil {
			return js.Value{}, err
		}
		if set.IsNullish() {
			arr, err := internal.Get("array")
			if err != nil {
				return js.Value{}, err
			}
			if set, err = r.New(setCtor, arr); err != nil {
				return js.Value{}, err
			}
			if err := internal.Set("set", set); err != nil {
				return js.Value{}, err
			}
		}
		m, err := setProto.Get(method)
		if err != nil {
			return js.Value{}, err
		}
		return r.Call(m, set)
	}
	methods := []struct {
		name   string
		length int
		f      js.Func
	}{
		{"add", 0, func(call js.FunctionCall) (js.Value, error) { return call.This, nil }},
		{"delete", 0, func(js.FunctionCall) (js.Value, error) { return r.ToValue(false) }},
		{"clear", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }},
		{"has", 1, func(call js.FunctionCall) (js.Value, error) {
			key := call.Argument(0)
			if !key.IsString() {
				return r.ToValue(false)
			}
			k := replaceUnderscoreRe.ReplaceAllString(key.String(), "-")
			if leadingDashes.MatchString(k) {
				k = trailingValues.ReplaceAllString(k, "")
				return r.ToValue(slices.Contains(flags, k))
			}
			return r.ToValue(slices.Contains(nodeFlags, k))
		}},
		{"entries", 0, func(call js.FunctionCall) (js.Value, error) { return values(call.This, "entries") }},
		{"forEach", 1, func(call js.FunctionCall) (js.Value, error) {
			cb, thisArg := call.Argument(0), call.Argument(1)
			for _, f := range flags {
				v, err := r.ToValue(f)
				if err != nil {
					return js.Value{}, err
				}
				if _, err := r.Call(cb, thisArg, v, v, call.This); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, nil
		}},
	}
	for _, m := range methods {
		f, err := r.NewMethod(m.name, m.length, m.f)
		if err != nil {
			return js.Value{}, err
		}
		if err := proto.DefineDataProperty(m.name, f, true, false, true); err != nil {
			return js.Value{}, err
		}
	}
	size, err := r.NewMethod("get size", 0, func(js.FunctionCall) (js.Value, error) { return r.ToValue(len(flags)) })
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.DefineAccessorProperty("size", size, js.Value{}, false, true); err != nil {
		return js.Value{}, err
	}
	valuesFn, err := r.NewMethod("values", 0, func(call js.FunctionCall) (js.Value, error) { return values(call.This, "values") })
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.DefineDataProperty("values", valuesFn, true, false, true); err != nil {
		return js.Value{}, err
	}
	iter, err := r.Symbol("iterator")
	if err != nil {
		return js.Value{}, err
	}
	for _, k := range []any{iter, "keys"} {
		if err := proto.DefineDataProperty(k, valuesFn, false, false, false); err != nil {
			return js.Value{}, err
		}
	}
	reflect, err := r.Get("Reflect")
	if err != nil {
		return js.Value{}, err
	}
	construct, err := reflect.Get("construct")
	if err != nil {
		return js.Value{}, err
	}
	noArgs, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	set, err := r.Call(construct, reflect, setCtor, noArgs, ctor)
	if err != nil {
		return js.Value{}, err
	}
	internal, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := internal.Set("array", array); err != nil {
		return js.Value{}, err
	}
	if err := set.SetKey(kInternal, internal); err != nil {
		return js.Value{}, err
	}
	for _, v := range []js.Value{ctor, proto, set} {
		if err := v.SetIntegrityLevel(true); err != nil {
			return js.Value{}, err
		}
	}
	return set, nil
}
