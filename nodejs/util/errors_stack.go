package util

import (
	"strings"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// tb builds a template literal's string in the running frame of the function name: its text and
// the ToString of each substitution, which may run code, at the substitution's position.
type tb struct {
	m    *errMod
	name string
	ctor bool
	b    strings.Builder
	err  error
}

func (m *errMod) tpl(name string) *tb    { return &tb{m: m, name: name} }
func (m *errMod) tplNew(name string) *tb { return &tb{m: m, name: name, ctor: true} }

func (t *tb) at(line, col int) {
	if t.ctor {
		t.m.toNew(t.name, line, col)
	} else {
		t.m.to(t.name, line, col)
	}
}

// s appends literal text.
func (t *tb) s(lit string) *tb {
	if t.err == nil {
		t.b.WriteString(lit)
	}
	return t
}

// v appends ToString(x), converted at line:col.
func (t *tb) v(x js.Value, line, col int) *tb {
	if t.err != nil {
		return t
	}
	if x.IsString() {
		t.b.WriteString(x.String())
		return t
	}
	if x.IsObject() || x.IsSymbol() {
		t.at(line, col)
	}
	s, err := x.ToString()
	if err != nil {
		t.err = err
		return t
	}
	t.b.WriteString(s)
	return t
}

// get is o[key], read at line:col.
func (t *tb) get(o js.Value, key string, line, col int) js.Value {
	if t.err != nil {
		return js.Value{}
	}
	t.at(line, col)
	v, err := t.m.getV(o, key)
	t.err = err
	return v
}

// prop appends ToString(o[key]), read and converted at line:col.
func (t *tb) prop(o js.Value, key string, line, col int) *tb {
	return t.v(t.get(o, key, line, col), line, col)
}

func (t *tb) string() (string, error) {
	if t.err != nil {
		return "", t.err
	}
	return wtf8.Canonicalize(t.b.String()), nil
}

func (t *tb) value() (js.Value, error) {
	s, err := t.string()
	if err != nil {
		return js.Value{}, err
	}
	return t.m.str(s), nil
}

func arg(args []js.Value, i int) js.Value {
	if i < len(args) {
		return args[i]
	}
	return js.Value{}
}

// functions makes the module's functions other than its classes.
func (m *errMod) functions() error {
	r := m.r
	var err error
	decl := func(name string, length int, f js.Func) js.Value {
		if err != nil {
			return js.Value{}
		}
		var v js.Value
		v, err = goutil.ScopedFunction(r, name, length, f)
		m.fn[name] = v.Keep()
		return m.fn[name]
	}
	arrow := func(name string, length int, f js.Func) {
		if err != nil {
			return
		}
		var v js.Value
		v, err = r.NewScopedMethod(name, length, f)
		m.fn[name] = v.Keep()
	}
	decl("defaultPrepareStackTrace", 2, func(c js.FunctionCall) (js.Value, error) {
		return m.defaultPrepare(c.This, c.Argument(0), c.Argument(1))
	})
	decl("setInternalPrepareStackTrace", 1, func(c js.FunctionCall) (js.Value, error) {
		m.internalPrepare = c.Argument(0).Keep()
		return js.Value{}, nil
	})
	decl("prepareStackTraceCallback", 3, func(c js.FunctionCall) (js.Value, error) {
		return m.prepareCallback(c.This, c.Argument(0), c.Argument(1), c.Argument(2))
	})
	decl("ErrorPrepareStackTrace", 2, func(c js.FunctionCall) (js.Value, error) {
		return m.errorPrepare(c.This, c.Argument(0), c.Argument(1))
	})
	arrow("aggregateTwoErrors", 2, func(c js.FunctionCall) (js.Value, error) {
		return m.aggregateTwoErrors(c.This, c.Argument(0), c.Argument(1))
	})
	decl("isErrorStackTraceLimitWritable", 0, func(c js.FunctionCall) (js.Value, error) {
		w, err := m.limitWritableAs(c.This)
		return m.boolean(w), err
	})
	decl("inspectWithNoCustomRetry", 2, func(c js.FunctionCall) (js.Value, error) {
		return m.inspectWithNoCustomRetry(c.This, c.Argument(0), c.Argument(1))
	})
	decl("hideStackFrames", 1, func(c js.FunctionCall) (js.Value, error) { return m.hideStackFrames(c.Argument(0)) })
	decl("E", 3, m.eCall)
	decl("getMessage", 3, m.getMessageCall)
	decl("uvErrmapGet", 1, func(c js.FunctionCall) (js.Value, error) { return m.uvErrmapGet(c.This, c.Argument(0)) })
	decl("isStackOverflowError", 1, m.isStackOverflowCall)
	decl("setArrowMessage", 2, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.setArrowMessage(c.This, c.Argument(0), c.Argument(1))
	})
	decl("hideInternalStackFrames", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.hideInternalStackFrames(c.This, c.Argument(0))
	})
	decl("determineSpecificType", 1, func(c js.FunctionCall) (js.Value, error) {
		s, err := m.determineSpecificType(c.This, c.Argument(0))
		return m.str(s), err
	})
	decl("formatList", 1, func(c js.FunctionCall) (js.Value, error) {
		return m.formatList(c.This, c.Argument(0), c.Argument(1))
	})
	inner := decl("genericNodeError", 2, m.genericNodeError)
	if err != nil {
		return err
	}
	if m.fn["genericNodeError"], err = m.hideStackFrames(inner); err != nil {
		return err
	}
	m.fn["genericNodeError"] = m.fn["genericNodeError"].Keep()
	m.notInternalFn, err = r.NewScopedMethod("", 1, m.notInternalFrame)
	if err != nil {
		return err
	}
	m.notInternalFn = m.notInternalFn.Keep()
	return m.fatalEnhancers()
}

// defaultPrepareStackTrace(error, trace): "Name: message" (a NodeError's "Name [CODE]: message")
// and a line per CallSite.
func (m *errMod) defaultPrepare(this, e, trace js.Value) (js.Value, error) {
	const name = "defaultPrepareStackTrace"
	var out js.Value
	err := m.in(name, 101, 20, this, m.fn[name], func() error {
		isNode, err := e.Has(m.kIsNodeError)
		if err != nil {
			return err
		}
		var head string
		if isNode {
			t := m.tpl(name)
			t.prop(e, "name", 102, 28).s(" [").prop(e, "code", 102, 43).s("]: ").prop(e, "message", 102, 59)
			if head, err = t.string(); err != nil {
				return err
			}
		} else {
			m.to(name, 104, 19)
			h, err := m.u.callPrimordial("ErrorPrototypeToString", e)
			if err != nil {
				return err
			}
			head = h.String()
		}
		m.to(name, 106, 13)
		n, err := m.getV(trace, "length")
		if err != nil {
			return err
		}
		if f, _ := n.ToNumber(); n.IsNumber() && f == 0 {
			out = m.str(head)
			return nil
		}
		m.to(name, 109, 36)
		joined, err := m.u.callPrimordial("ArrayPrototypeJoin", trace, m.str("\n    at "))
		if err != nil {
			return err
		}
		out = m.str(wtf8.Canonicalize(head + "\n    at " + joined.String()))
		return nil
	})
	return out, err
}

// callPrepare calls the stack formatter fn, the module's own in Go.
func (m *errMod) callPrepare(fn, this, e, trace js.Value) (js.Value, error) {
	switch {
	case fn.StrictEquals(m.fn["defaultPrepareStackTrace"]):
		return m.defaultPrepare(this, e, trace)
	case fn.StrictEquals(m.fn["ErrorPrepareStackTrace"]):
		return m.errorPrepare(this, e, trace)
	}
	return m.r.Call(fn, this, e, trace)
}

// prepareStackTraceCallback(globalThis, error, trace): the realm's stack formatter, which the
// runtime calls to format an error's stack.
func (m *errMod) prepareCallback(this, global, e, trace js.Value) (js.Value, error) {
	const name = "prepareStackTraceCallback"
	var out js.Value
	err := m.in(name, 133, 27, this, m.fn[name], func() error {
		has, err := m.overrideCall("has", e)
		if err != nil {
			return err
		}
		if has.ToBoolean() {
			m.to(name, 134, 34)
			f, err := m.overrideCall("get", e)
			if err != nil {
				return err
			}
			m.to(name, 135, 24)
			if _, err := m.overrideCall("delete", e); err != nil {
				return err
			}
			m.to(name, 136, 12)
			out, err = m.r.Call(f, js.Value{}, e, trace)
			return err
		}
		m.to(name, 143, 25)
		errCtor, err := m.getV(global, "Error")
		if err != nil {
			return err
		}
		if !errCtor.IsNullish() {
			m.to(name, 143, 30)
			p, err := errCtor.Get("prepareStackTrace")
			if err != nil {
				return err
			}
			if p.IsFunction() {
				m.to(name, 144, 23)
				if errCtor, err = m.getV(global, "Error"); err != nil {
					return err
				}
				m.to(name, 144, 29)
				if p, err = m.getV(errCtor, "prepareStackTrace"); err != nil {
					return err
				}
				if !p.IsFunction() {
					return m.r.ThrowTypeError("globalThis.Error.prepareStackTrace is not a function")
				}
				out, err = m.callPrepare(p, errCtor, e, trace)
				return err
			}
		}
		main := m.bases[kError]
		m.to(name, 149, 31)
		p, err := main.Get("prepareStackTrace")
		if err != nil {
			return err
		}
		if p.IsFunction() {
			m.to(name, 150, 29)
			if p, err = main.Get("prepareStackTrace"); err != nil {
				return err
			}
			if !p.IsFunction() {
				return m.r.ThrowTypeError("MainContextError.prepareStackTrace is not a function")
			}
			out, err = m.callPrepare(p, main, e, trace)
			return err
		}
		m.to(name, 155, 10)
		out, err = m.callPrepare(m.internalPrepare, js.Value{}, e, trace)
		return err
	})
	return out, err
}

// overrideCall is overrideStackTrace[method](e).
func (m *errMod) overrideCall(method string, e js.Value) (js.Value, error) {
	f, err := m.overrides.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return m.r.Call(f, m.overrides, e)
}

// ErrorPrepareStackTrace(error, trace): Error.prepareStackTrace's default.
func (m *errMod) errorPrepare(this, e, trace js.Value) (js.Value, error) {
	const name = "ErrorPrepareStackTrace"
	var out js.Value
	err := m.in(name, 162, 10, this, m.fn[name], func() error {
		var err error
		out, err = m.callPrepare(m.internalPrepare, js.Value{}, e, trace)
		return err
	})
	return out, err
}

// aggregateTwoErrors(innerError, outerError): one error of the two, an AggregateError of both when
// both are there and differ.
func (m *errMod) aggregateTwoErrors(this, inner, outer js.Value) (js.Value, error) {
	const name = "aggregateTwoErrors"
	if !inner.ToBoolean() || !outer.ToBoolean() || inner.StrictEquals(outer) {
		if inner.ToBoolean() {
			return inner, nil
		}
		return outer, nil
	}
	r := m.r
	var out js.Value
	err := m.in(name, 167, 33, this, m.fn[name], func() error {
		errs, err := outer.Get("errors")
		if err != nil {
			return err
		}
		if errs.IsArray() {
			m.to(name, 169, 37)
			if errs, err = outer.Get("errors"); err != nil {
				return err
			}
			m.to(name, 169, 7)
			if err := errs.Push(inner); err != nil {
				return err
			}
			out = outer
			return nil
		}
		m.to(name, 173, 9)
		writable, err := m.limitWritable()
		if err != nil {
			return err
		}
		line := 185
		var limit js.Value
		errorCtor := m.bases[kError]
		if writable {
			line = 177
			m.to(name, 174, 27)
			if limit, err = errorCtor.Get("stackTraceLimit"); err != nil {
				return err
			}
			m.to(name, 175, 13)
			if err := errorCtor.Set("stackTraceLimit", r.Number(0)); err != nil {
				return err
			}
		}
		pair, err := r.NewArray(outer, inner)
		if err != nil {
			return err
		}
		m.to(name, line, 32)
		iter, err := r.New(m.safeIter, pair)
		if err != nil {
			return err
		}
		m.to(name, line+3, 22)
		msg, err := outer.Get("message")
		if err != nil {
			return err
		}
		m.to(name, line, 13)
		agg, err := r.New(m.aggregate, iter, msg)
		if err != nil {
			return err
		}
		if writable {
			m.to(name, 181, 13)
			if err := errorCtor.Set("stackTraceLimit", limit); err != nil {
				return err
			}
			m.to(name, 182, 7)
			if _, err := r.Call(m.captureFn, js.Value{}, agg, m.fn[name]); err != nil {
				return err
			}
		}
		m.to(name, 190, 27)
		code, err := outer.Get("code")
		if err != nil {
			return err
		}
		m.to(name, 190, 9)
		if err := agg.Set("code", code); err != nil {
			return err
		}
		out = agg
		return nil
	})
	return out, err
}

// ErrorStackTraceLimitWritable is internal/errors' isErrorStackTraceLimitWritable() for Go
// modules, called from the running frame.
func ErrorStackTraceLimitWritable(r *js.Runtime) (bool, error) {
	m, err := errorsOf(r)
	if err != nil {
		return false, err
	}
	return m.limitWritable()
}

// limitWritable is isErrorStackTraceLimitWritable(), called from the running frame.
func (m *errMod) limitWritable() (bool, error) { return m.limitWritableAs(js.Value{}) }

func (m *errMod) limitWritableAs(this js.Value) (bool, error) {
	const name = "isErrorStackTraceLimitWritable"
	var w bool
	err := m.in(name, 243, 7, this, m.fn[name], func() error {
		snap, err := builtin.Require(m.r, "internal/v8/startup_snapshot")
		if err != nil {
			return err
		}
		m.to(name, 243, 47)
		ns, err := m.getV(snap, "namespace")
		if err != nil {
			return err
		}
		m.to(name, 243, 57)
		f, err := m.getV(ns, "isBuildingSnapshot")
		if err != nil {
			return err
		}
		building, err := m.r.Call(f, ns)
		if err != nil || building.ToBoolean() {
			return err
		}
		errorCtor := m.bases[kError]
		m.to(name, 247, 16)
		desc, err := m.u.callPrimordial("ObjectGetOwnPropertyDescriptor", errorCtor, m.str("stackTraceLimit"))
		if err != nil {
			return err
		}
		if desc.IsUndefined() {
			m.to(name, 249, 12)
			ext, err := m.u.callPrimordial("ObjectIsExtensible", errorCtor)
			w = ext.ToBoolean()
			return err
		}
		m.to(name, 252, 10)
		own, err := m.u.callPrimordial("ObjectPrototypeHasOwnProperty", desc, m.str("writable"))
		if err != nil {
			return err
		}
		if own.ToBoolean() {
			m.to(name, 253, 10)
			v, err := desc.Get("writable")
			w = v.ToBoolean()
			return err
		}
		m.to(name, 254, 10)
		set, err := desc.Get("set")
		w = !set.IsUndefined()
		return err
	})
	return w, err
}

// inspectWithNoCustomRetry(obj, options): util.inspect(obj, options), again without custom
// inspection when that throws.
func (m *errMod) inspectWithNoCustomRetry(this, obj, options js.Value) (js.Value, error) {
	const name = "inspectWithNoCustomRetry"
	var out js.Value
	err := m.in(name, 261, 24, this, m.fn[name], func() error {
		mod, err := m.require("internal/util/inspect", &m.inspectMod)
		if err != nil {
			return err
		}
		inspect, err := mod.Get("inspect")
		if err != nil {
			return err
		}
		out, err = m.call("utilInspect.inspect", inspect, mod, obj, options)
		if _, ok := thrown(err); !ok {
			return err
		}
		m.to(name, 263, 24)
		if inspect, err = mod.Get("inspect"); err != nil {
			return err
		}
		opts, err := m.r.NewObject()
		if err != nil {
			return err
		}
		if err := opts.CopyDataProperties(options); err != nil {
			return err
		}
		if err := opts.DefineDataProperty("customInspect", m.boolean(false), true, true, true); err != nil {
			return err
		}
		out, err = m.call("utilInspect.inspect", inspect, mod, obj, opts)
		return err
	})
	return out, err
}

// hideStackFrames(fn): wrappedFn, which calls fn and, when fn throws, takes the error's stack again
// from wrappedFn's caller.
func (m *errMod) hideStackFrames(fn js.Value) (js.Value, error) {
	data, err := m.r.NewArray(fn, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	w, err := m.wrappedT.New(data)
	if err != nil {
		return js.Value{}, err
	}
	if err := data.SetIndex(1, w); err != nil {
		return js.Value{}, err
	}
	return w, w.Set("withoutStackTrace", fn)
}

func (m *errMod) wrappedCall(c js.FunctionCall) (js.Value, error) {
	fn, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	w, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	var out js.Value
	err = m.in("wrappedFn", 537, 14, c.This, w, func() error {
		var err error
		out, err = m.r.Call(fn, c.This, c.Arguments...)
		e, ok := thrown(err)
		if !ok {
			return err
		}
		m.to("wrappedFn", 539, 13)
		limit, lerr := m.bases[kError].Get("stackTraceLimit")
		if lerr != nil {
			return lerr
		}
		if !limit.ToBoolean() {
			return err
		}
		m.to("wrappedFn", 539, 32)
		if _, cerr := m.r.Call(m.captureFn, js.Value{}, e, w); cerr != nil {
			return cerr
		}
		return err
	})
	if err == nil && !c.NewTarget.IsUndefined() && !out.IsObject() {
		out = c.This
	}
	return out, err
}

// genericNodeError(message, errorProperties): new Error(message) with errorProperties' own
// enumerable properties.
func (m *errMod) genericNodeError(c js.FunctionCall) (js.Value, error) {
	const name = "genericNodeError"
	var out js.Value
	err := m.in(name, 983, 15, c.This, m.fn[name], func() error {
		e, err := m.r.New(m.bases[kError], c.Argument(0))
		if err != nil {
			return err
		}
		m.to(name, 984, 3)
		if _, err := m.u.callPrimordial("ObjectAssign", e, c.Argument(1)); err != nil {
			return err
		}
		out = e
		return nil
	})
	return out, err
}

// uvErrmapGet(name): the [code, message] libuv's error map holds for errno name.
func (m *errMod) uvErrmapGet(this, name js.Value) (js.Value, error) {
	const fname = "uvErrmapGet"
	var out js.Value
	err := m.in(fname, 625, 13, this, m.fn[fname], func() error {
		if m.uv.IsUndefined() {
			uv, err := builtin.Binding(m.r, "uv")
			if err != nil {
				return err
			}
			m.uv = uv.Keep()
		}
		errmap, err := m.uv.Get("errmap")
		if err != nil {
			return err
		}
		if errmap.IsNullish() {
			m.to(fname, 625, 34)
			get, err := m.uv.Get("getErrorMap")
			if err != nil {
				return err
			}
			if errmap, err = m.r.Call(get, m.uv); err != nil {
				return err
			}
			if err := m.uv.Set("errmap", errmap); err != nil {
				return err
			}
		}
		m.to(fname, 626, 36)
		if errmap, err = m.uv.Get("errmap"); err != nil {
			return err
		}
		m.to(fname, 626, 10)
		out, err = m.u.callPrimordial("MapPrototypeGet", errmap, name)
		return err
	})
	return out, err
}

// isStackOverflowError(err): whether err is named and worded as the error a stack overflow throws,
// learned from one overflow.
func (m *errMod) isStackOverflowCall(c js.FunctionCall) (js.Value, error) {
	const name = "isStackOverflowError"
	var out bool
	err := m.in(name, 856, 7, c.This, m.fn[name], func() error {
		if m.maxStack == nil {
			p, err := js.Compile(js.InternalScript, "(function overflowStack() { overflowStack(); })")
			if err != nil {
				return err
			}
			f, err := m.r.RunProgram(p)
			if err != nil {
				return err
			}
			_, err = m.r.Call(f, js.Value{})
			e, ok := thrown(err)
			if !ok {
				return err
			}
			msg, err := m.getV(e, "message")
			if err != nil {
				return err
			}
			ename, err := m.getV(e, "name")
			if err != nil {
				return err
			}
			m.maxStack = &[2]js.Value{ename.Keep(), msg.Keep()}
		}
		e := c.Argument(0)
		if !e.ToBoolean() {
			return nil
		}
		m.to(name, 863, 21)
		n, err := e.Get("name")
		if err != nil || !n.StrictEquals(m.maxStack[0]) {
			return err
		}
		m.to(name, 864, 14)
		msg, err := e.Get("message")
		out = msg.StrictEquals(m.maxStack[1])
		return err
	})
	if err != nil {
		return js.Value{}, err
	}
	if !c.Argument(0).ToBoolean() {
		return c.Argument(0), nil
	}
	return m.boolean(out), nil
}

// setArrowMessage(err, arrowMessage): the source line and caret a fatal exception prints over its
// stack.
func (m *errMod) setArrowMessage(this, e, arrow js.Value) error {
	return m.in("setArrowMessage", 942, 3, this, m.fn["setArrowMessage"], func() error {
		sym, err := builtin.PrivateSymbol(m.r, "arrow_message_private_symbol")
		if err != nil {
			return err
		}
		if !e.IsObject() {
			if e.IsNullish() {
				return m.r.ThrowTypeError("Cannot set properties of %s (setting '%s')", e.String(), sym.String())
			}
			return m.r.ThrowTypeError("Cannot create property '%s' on %s '%s'", sym.String(), e.TypeOf(), e.String())
		}
		return e.SetKey(sym, arrow)
	})
}

// hideInternalStackFrames(error): error's stack formatted without the frames of node's internals.
func (m *errMod) hideInternalStackFrames(this, e js.Value) error {
	const name = "hideInternalStackFrames"
	return m.in(name, 947, 22, this, m.fn[name], func() error {
		f, err := m.overrideT.New(m.exports)
		if err != nil {
			return err
		}
		set, err := m.overrides.Get("set")
		if err != nil {
			return err
		}
		_, err = m.r.Call(set, m.overrides, e, f)
		return err
	})
}

// hiddenInternalFrames is the formatter hideInternalStackFrames sets: the error over the frames
// whose file is not one of node's internals.
func (m *errMod) hiddenInternalFrames(c js.FunctionCall) (js.Value, error) {
	e, frames := c.Argument(0), c.Argument(1)
	var out js.Value
	err := m.in("", 950, 16, js.Value{}, js.Value{}, func() error {
		var err error
		if frames.TypeOf() == "object" {
			if frames, err = m.u.callPrimordial("ArrayPrototypeFilter", frames, m.notInternalFn); err != nil {
				return err
			}
		}
		m.to("", 956, 3)
		if _, err := m.u.callPrimordial("ArrayPrototypeUnshift", frames, e); err != nil {
			return err
		}
		m.to("", 957, 10)
		out, err = m.u.callPrimordial("ArrayPrototypeJoin", frames, m.str("\n    at "))
		return err
	})
	return out, err
}

// notInternalFrame is the filter of hiddenInternalFrames: whether a CallSite's file is not one of
// node's internals.
func (m *errMod) notInternalFrame(c js.FunctionCall) (js.Value, error) {
	frm := c.Argument(0)
	var out bool
	err := m.in("", 952, 49, js.Value{}, js.Value{}, func() error {
		get, err := m.getV(frm, "getFileName")
		if err != nil {
			return err
		}
		if !get.IsFunction() {
			return m.r.ThrowTypeError("frm.getFileName is not a function")
		}
		file, err := m.r.Call(get, frm)
		if err != nil {
			return err
		}
		if !file.ToBoolean() {
			file = m.str("")
		}
		m.to("", 952, 19)
		if file.IsString() {
			out = !strings.HasPrefix(file.String(), "node:internal")
			return nil
		}
		starts, err := m.u.callPrimordial("StringPrototypeStartsWith", file, m.str("node:internal"))
		out = !starts.ToBoolean()
		return err
	})
	return m.boolean(out), err
}

// fatalEnhancers makes fatalExceptionStackEnhancers, the stack enhancers of a fatal exception's
// report.
func (m *errMod) fatalEnhancers() error {
	r := m.r
	o, err := r.NewObject()
	if err != nil {
		return err
	}
	before, err := r.NewScopedMethod("beforeInspector", 1, func(c js.FunctionCall) (js.Value, error) {
		return m.beforeInspector(c.This, c.Argument(0))
	})
	if err != nil {
		return err
	}
	after, err := r.NewScopedMethod("afterInspector", 1, func(c js.FunctionCall) (js.Value, error) {
		return m.afterInspector(c.This, c.Argument(0))
	})
	if err != nil {
		return err
	}
	if err := o.Set("beforeInspector", before); err != nil {
		return err
	}
	if err := o.Set("afterInspector", after); err != nil {
		return err
	}
	m.fn["beforeInspector"], m.fn["afterInspector"] = before.Keep(), after.Keep()
	m.fn["fatalExceptionStackEnhancers"] = o.Keep()
	return nil
}

// beforeInspector(error): error's stack, enhanced by error[kEnhanceStackBeforeInspector]() first
// when error has one.
func (m *errMod) beforeInspector(this, e js.Value) (js.Value, error) {
	const name = "beforeInspector"
	var out js.Value
	err := m.in(name, 885, 21, this, m.fn[name], func() error {
		enhance, err := m.getKey(e, m.kEnhance)
		if err != nil {
			return err
		}
		if enhance.IsFunction() {
			err := func() error {
				m.to(name, 892, 26)
				enhance, err := m.getKey(e, m.kEnhance)
				if err != nil {
					return err
				}
				m.to(name, 892, 56)
				if !enhance.IsFunction() {
					return m.r.ThrowTypeError("error[kEnhanceStackBeforeInspector] is not a function")
				}
				stack, err := m.r.Call(enhance, e)
				if err != nil {
					return err
				}
				m.to(name, 892, 13)
				return e.Set("stack", stack)
			}()
			if _, ok := thrown(err); err != nil && !ok {
				return err
			}
			m.to(name, 896, 18)
		} else {
			m.to(name, 886, 20)
		}
		out, err = e.Get("stack")
		return err
	})
	return out, err
}

// afterInspector(error): error inspected for a fatal exception's report, colored as stderr is; its
// stack as it was when inspecting throws.
func (m *errMod) afterInspector(this, e js.Value) (js.Value, error) {
	const name = "afterInspector"
	r := m.r
	var out js.Value
	err := m.in(name, 899, 33, this, m.fn[name], func() error {
		original, err := m.getV(e, "stack")
		if err != nil {
			return err
		}
		useColors := true
		platform, err := m.u.processGet("platform")
		if err != nil {
			return err
		}
		if platform.EqualsString("win32") {
			if useColors, err = m.windowsColors(); err != nil {
				return err
			}
		}
		mod, err := m.require("internal/util/inspect", &m.inspectMod)
		if err != nil {
			return err
		}
		m.to(name, 917, 7)
		inspect, err := mod.Get("inspect")
		if err != nil {
			return err
		}
		m.to(name, 918, 7)
		defaults, err := mod.Get("inspectDefaultOptions")
		if err != nil {
			return err
		}
		m.to(name, 919, 9)
		defaultColors, err := m.getV(defaults, "colors")
		if err != nil {
			return err
		}
		colors := m.boolean(false)
		if useColors {
			m.to(name, 922, 50)
			colorsMod, err := builtin.Require(r, "internal/util/colors")
			if err != nil {
				return err
			}
			should, err := colorsMod.Get("shouldColorize")
			if err != nil {
				return err
			}
			proc, err := m.u.processObject()
			if err != nil {
				return err
			}
			m.to(name, 922, 73)
			stderr, err := proc.Get("stderr")
			if err != nil {
				return err
			}
			m.to(name, 922, 50)
			if colors, err = r.Call(should, colorsMod, stderr); err != nil {
				return err
			}
			if !colors.ToBoolean() {
				colors = defaultColors
			}
		}
		out, err = func() (js.Value, error) {
			opts, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			if err := opts.Set("colors", colors); err != nil {
				return js.Value{}, err
			}
			if err := opts.Set("customInspect", m.boolean(false)); err != nil {
				return js.Value{}, err
			}
			m.to(name, 927, 32)
			dopts, err := m.getV(inspect, "defaultOptions")
			if err != nil {
				return js.Value{}, err
			}
			m.to(name, 927, 47)
			depth, err := m.getV(dopts, "depth")
			if err != nil {
				return js.Value{}, err
			}
			m.to(name, 927, 16)
			d, err := m.u.callPrimordial("MathMax", depth, r.Number(5))
			if err != nil {
				return js.Value{}, err
			}
			if err := opts.Set("depth", d); err != nil {
				return js.Value{}, err
			}
			m.to(name, 924, 14)
			return m.call("inspect", inspect, js.Value{}, e, opts)
		}()
		if _, ok := thrown(err); ok {
			out, err = original, nil
		}
		return err
	})
	return out, err
}

// windowsColors is whether a Windows console shows a fatal error's colors: Windows 10 build 14393
// or later.
func (m *errMod) windowsColors() (bool, error) {
	const name = "afterInspector"
	os, err := builtin.Binding(m.r, "os")
	if err != nil {
		return false, err
	}
	m.to(name, 909, 42)
	get, err := os.Get("getOSInformation")
	if err != nil {
		return false, err
	}
	info, err := m.r.Call(get, os)
	if err != nil {
		return false, err
	}
	release, err := m.getV(info, "2")
	if err != nil {
		return false, err
	}
	m.to(name, 910, 35)
	parts, err := m.u.callPrimordial("StringPrototypeSplit", release, m.str("."), m.r.Number(3))
	if err != nil {
		return false, err
	}
	number, err := m.u.primordial("Number")
	if err != nil {
		return false, err
	}
	m.to(name, 910, 17)
	ver, err := m.u.callPrimordial("ArrayPrototypeMap", parts, number)
	if err != nil {
		return false, err
	}
	major, err := ver.GetIndex(0)
	if err != nil {
		return false, err
	}
	build, err := ver.GetIndex(2)
	if err != nil {
		return false, err
	}
	if f, _ := major.ToNumber(); !major.IsNumber() || f != 10 {
		return false, nil
	}
	lt, err := m.r.LessThan(build, m.r.Number(14393))
	return !lt, err
}

// getKey is v[key] for a property read that throws on undefined and null.
func (m *errMod) getKey(v, key js.Value) (js.Value, error) {
	if v.IsNullish() {
		return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", v.String(), key.String())
	}
	return v.GetKey(key)
}
