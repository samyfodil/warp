package process

import (
	"slices"
	"strings"
	"sync"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// allowedFlags is process.allowedNodeEnvironmentFlags: on first read, per_thread's buildAllowedFlags(),
// which then replaces the accessor; a write replaces it with the value written.
func (p *proc) allowedFlags(b *builder) {
	r := p.r
	b.accessor("allowedNodeEnvironmentFlags", func(call js.FunctionCall) (js.Value, error) {
		flags, err := p.pt.buildFlags(js.FunctionCall{This: js.Value{}})
		if err != nil {
			return js.Value{}, err
		}
		if err := p.o.Set("allowedNodeEnvironmentFlags", flags); err != nil {
			return js.Value{}, err
		}
		return p.o.Get("allowedNodeEnvironmentFlags")
	}, func(call js.FunctionCall) (js.Value, error) {
		if !call.This.IsObject() {
			return js.Value{}, r.ThrowTypeError("Object.defineProperty called on non-object")
		}
		return js.Value{}, call.This.DefineDataProperty("allowedNodeEnvironmentFlags", call.Argument(0), true, true, true)
	}, true, true)
}

// trimmedFlags are buildAllowedFlags' nodeFlags: the allowed flags without their leading dashes.
var trimmedFlags = sync.OnceValue(func() []string {
	flags := builtin.AllowedEnvFlags()
	out := make([]string, len(flags))
	for i, f := range flags {
		out[i] = trimLeadingDashes(f)
	}
	return out
})

// trimLeadingDashes is flag without what /^--?/ matches.
func trimLeadingDashes(flag string) string {
	if s, ok := strings.CutPrefix(flag, "--"); ok {
		return s
	}
	return strings.TrimPrefix(flag, "-")
}

// trimTrailingValue is key without what /=.*$/ matches: from the first "=" after the last line
// terminator, which "." does not match.
func trimTrailingValue(key string) string {
	start := 0
	if i := strings.LastIndexAny(key, "\n\r  "); i >= 0 {
		start = i
	}
	if i := strings.IndexByte(key[start:], '='); i >= 0 {
		return key[:start+i]
	}
	return key
}

// The methods of buildAllowedFlags' class, in their order.
const (
	fAdd = iota
	fDelete
	fClear
	fHas
	fEntries
	fForEach
	fSize
	fValues
	numFlagsMethods
)

var flagsMethods = [numFlagsMethods]struct {
	name   string
	length int
}{{"add", 0}, {"delete", 0}, {"clear", 0}, {"has", 1}, {"entries", 0}, {"forEach", 1}, {"get size", 0}, {"values", 0}}

// buildFlags is buildAllowedFlags(): a frozen instance of a fresh NodeEnvironmentFlagsSet class over
// the allowed flags.
func (t *perThread) buildFlags(c js.FunctionCall) (js.Value, error) {
	r := t.r
	if err := t.take(); err != nil {
		return js.Value{}, err
	}
	array, err := r.ToValue(append([]string{}, builtin.AllowedEnvFlags()...))
	if err != nil {
		return js.Value{}, err
	}
	scope, err := t.l.Scope()
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := goutil.Subclass(r, "NodeEnvironmentFlagsSet", 1, t.setCtor, func(name string, fn js.Func) (js.Value, error) {
		return t.l.Closure(&t.flagsCtorT, name, 0, fn, scope, false)
	}, t.flagsInit)
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	bodies := [numFlagsMethods]js.Func{
		fAdd:     func(c js.FunctionCall) (js.Value, error) { return c.This, nil },
		fDelete:  func(js.FunctionCall) (js.Value, error) { return r.Bool(false), nil },
		fClear:   func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil },
		fHas:     t.flagsHas,
		fEntries: func(c js.FunctionCall) (js.Value, error) { return t.flagsIterate(c, fEntries) },
		fForEach: t.flagsForEach,
		fSize:    t.flagsSize,
		fValues:  func(c js.FunctionCall) (js.Value, error) { return t.flagsIterate(c, fValues) },
	}
	var values js.Value
	for i, m := range flagsMethods {
		fn, err := t.l.Closure(&t.flagsT[i], m.name, m.length, bodies[i], scope, false)
		if err != nil {
			return js.Value{}, err
		}
		if i == fSize {
			err = proto.DefineAccessorProperty("size", fn, js.Value{}, false, true)
		} else {
			err = proto.DefineDataProperty(m.name, fn, true, false, true)
		}
		if err != nil {
			return js.Value{}, err
		}
		if i == fValues {
			values = fn
		}
	}
	iter, err := r.Symbol("iterator")
	if err != nil {
		return js.Value{}, err
	}
	for _, k := range []any{iter, "keys"} {
		if err := proto.DefineDataProperty(k, values, false, false, false); err != nil {
			return js.Value{}, err
		}
	}
	for _, v := range []js.Value{ctor, proto} {
		if err := v.SetIntegrityLevel(true); err != nil {
			return js.Value{}, err
		}
	}
	set, err := r.New(ctor, array)
	if err != nil {
		return js.Value{}, err
	}
	return set, set.SetIntegrityLevel(true)
}

// flagsInit is NodeEnvironmentFlagsSet's constructor(array): super(), then this[kInternal] = { array }.
func (t *perThread) flagsInit(c js.FunctionCall) (js.Value, error) {
	self, err := t.r.Construct(t.setCtor, c.NewTarget)
	if err != nil {
		return js.Value{}, err
	}
	internal, err := t.l.Scope("array", c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	return self, self.SetKey(t.kInternal, internal)
}

// internalArray is this[kInternal].array, the reads at line, this[kInternal] at col and .array at
// arrayCol.
func (t *perThread) internalArray(x *goutil.Run, this js.Value, line, col, arrayCol int) js.Value {
	internal := x.GetK(line, col, this, t.kInternal)
	return x.Get(line, arrayCol, internal, "array")
}

func (t *perThread) flagsHas(c js.FunctionCall) (js.Value, error) {
	key := c.Argument(0)
	if !key.IsString() {
		return t.r.Bool(false), nil
	}
	k := strings.ReplaceAll(key.String(), "_", "-")
	if !strings.HasPrefix(k, "-") {
		return t.r.Bool(slices.Contains(trimmedFlags(), k)), nil
	}
	k = trimTrailingValue(k)
	return t.l.In(t.f, "has", 467, 18, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		array := t.internalArray(x, c.This, 467, 45, 57)
		return x.Call(467, 18, t.arrayIncludes, js.Value{}, "ArrayPrototypeIncludes", array, x.Str(k))
	})
}

func (t *perThread) flagsSize(c js.FunctionCall) (js.Value, error) {
	return t.l.In(t.f, "get size", 488, 18, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Get(488, 36, t.internalArray(x, c.This, 488, 18, 30), "length")
	})
}

// flagsIterate is entries() or values(): this[kInternal].set, made from the array on first use, and
// its entries or values.
func (t *perThread) flagsIterate(c js.FunctionCall, which int) (js.Value, error) {
	line, name, fn, expr := 492, "values", t.setValues, "SetPrototypeValues"
	if which == fEntries {
		line, name, fn, expr = 475, "entries", t.setEntries, "SetPrototypeEntries"
	}
	return t.l.In(t.f, name, line, 11, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		internal := x.GetK(line, 11, c.This, t.kInternal)
		set := x.Get(line, 11, internal, "set")
		if x.Err == nil && set.IsNullish() {
			array := t.internalArray(x, c.This, line+1, 43, 55)
			it := x.Construct(line+1, 17, t.safeArrayIterator, array)
			set = x.Construct(line+1, 9, t.setCtor, it)
			x.Set(line, 11, internal, "set", set)
		}
		col := 37
		if which == fEntries {
			col = 38
		}
		internal = x.GetK(line+2, col, c.This, t.kInternal)
		set = x.Get(line+2, col+12, internal, "set")
		return x.Call(line+2, 14, fn, js.Value{}, expr, set)
	})
}

func (t *perThread) flagsForEach(c js.FunctionCall) (js.Value, error) {
	callback, thisArg := c.Argument(0), c.Argument(1)
	return t.l.In(t.f, "forEach", 481, 7, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		array := t.internalArray(x, c.This, 482, 13, 25)
		scope := x.Object("callback", callback, "thisArg", thisArg, "this", c.This)
		arrow := x.Closure(&t.flagsArrowT, "", 1, t.flagsEach, scope, false)
		x.Call(481, 7, t.arrayForEach, js.Value{}, "ArrayPrototypeForEach", array, arrow)
		return js.Value{}
	})
}

// flagsEach is forEach's arrow (v) => ReflectApply(callback, thisArg, [v, v, this]).
func (t *perThread) flagsEach(c js.FunctionCall) (js.Value, error) {
	v := c.Argument(0)
	return t.l.In(t.f, "", 483, 16, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		args := x.Array(v, v, t.l.Var(c.Data, "this"))
		return x.Call(483, 16, t.reflectApply, js.Value{}, "ReflectApply",
			t.l.Var(c.Data, "callback"), t.l.Var(c.Data, "thisArg"), args)
	})
}
