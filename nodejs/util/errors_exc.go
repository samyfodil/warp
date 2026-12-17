package util

import (
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// The accessors a SystemError has over its context: errno and syscall, and path and dest when the
// context has them.
var sysProps = [4]struct {
	key            string
	getLine, setLn int
	buffer         bool
}{
	{"errno", 321, 324, false},
	{"syscall", 332, 335, false},
	{"path", 351, 355, true},
	{"dest", 367, 371, true},
}

// sysContext is the context a SystemError accessor's data holds: the data itself, or for a context
// that is not an object (boxed), the data's element 0.
func sysContext(data js.Value, boxed bool) (js.Value, error) {
	if !boxed {
		return data, nil
	}
	return data.GetIndex(0)
}

// sysGet is the getter of SystemError's sysProps[i], its context the getter's data.
func (m *errMod) sysGet(i int, boxed bool) js.Func {
	p := sysProps[i]
	return func(c js.FunctionCall) (js.Value, error) {
		ctx, err := sysContext(c.Data, boxed)
		if err != nil {
			return js.Value{}, err
		}
		var out js.Value
		err = m.in("get", p.getLine, 26, c.This, js.Value{}, func() error {
			v, err := m.getV(ctx, p.key)
			if err != nil || !p.buffer {
				out = v
				return err
			}
			if v.IsNullish() {
				m.to("get", p.getLine+1, 47)
				out, err = m.getV(ctx, p.key)
				return err
			}
			m.to("get", p.getLine+1, 21)
			if v, err = m.getV(ctx, p.key); err != nil {
				return err
			}
			m.to("get", p.getLine+1, 26)
			out, err = m.callMethod(v, "context."+p.key+".toString")
			return err
		})
		return out, err
	}
}

// sysSet is the setter of SystemError's sysProps[i]: path and dest are kept as Buffers.
func (m *errMod) sysSet(i int, boxed bool) js.Func {
	p := sysProps[i]
	return func(c js.FunctionCall) (js.Value, error) {
		ctx, err := sysContext(c.Data, boxed)
		if err != nil {
			return js.Value{}, err
		}
		v := c.Argument(0)
		err = m.in("set", p.setLn, 19, c.This, js.Value{}, func() error {
			if !p.buffer {
				return m.setV(ctx, p.key, v)
			}
			x := js.Value{}
			if v.ToBoolean() {
				buffer, err := builtin.Require(m.r, "buffer")
				if err != nil {
					return err
				}
				b, err := buffer.Get("Buffer")
				if err != nil {
					return err
				}
				m.to("set", p.setLn+1, 26)
				from, err := m.getV(b, "from")
				if err != nil {
					return err
				}
				m.to("set", p.setLn+1, 37)
				s, err := m.callMethod(v, "value.toString")
				if err != nil {
					return err
				}
				m.to("set", p.setLn+1, 26)
				if !from.IsFunction() {
					return m.r.ThrowTypeError("lazyBuffer(...).from is not a function")
				}
				if x, err = m.r.Call(from, b, s); err != nil {
					return err
				}
			}
			m.to("set", p.setLn, 18)
			return m.setV(ctx, p.key, x)
		})
		return js.Value{}, err
	}
}

// callMethod is the method call src (its source text, as "obj.name") on v, at the running frame's position.
func (m *errMod) callMethod(v js.Value, src string, args ...js.Value) (js.Value, error) {
	f, err := m.getV(v, src[strings.LastIndexByte(src, '.')+1:])
	if err != nil {
		return js.Value{}, err
	}
	return m.call(src, f, v, args...)
}

// call is f.call(this, ...args) for a call whose callee's source text is src, which names f when it
// is not a function.
func (m *errMod) call(src string, f, this js.Value, args ...js.Value) (js.Value, error) {
	if !f.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("%s is not a function", src)
	}
	return m.r.Call(f, this, args...)
}

// setV is v[key] = x for an assignment, which throws on undefined and null.
func (m *errMod) setV(v js.Value, key string, x js.Value) error {
	if v.IsNullish() {
		return m.r.ThrowTypeError("Cannot set properties of %s (setting '%s')", v.String(), key)
	}
	if !v.IsObject() {
		return m.r.ThrowTypeError("Cannot create property '%s' on %s '%s'", key, v.TypeOf(), v.String())
	}
	return v.Set(key, x)
}

// exceptions makes the module's classes.
func (m *errMod) exceptions() error {
	r := m.r
	errorCtor := m.bases[kError]
	var err error
	class := func(name string, length int, base js.Value, init js.Func) js.Value {
		if err != nil {
			return js.Value{}
		}
		var c js.Value
		c, err = goutil.Subclass(r, name, length, base, r.NewScopedFunction, init)
		m.fn[name] = c.Keep()
		return m.fn[name]
	}
	sys := class("SystemError", 2, errorCtor, func(c js.FunctionCall) (js.Value, error) {
		return m.newSystemError(c.NewTarget, arg(c.Arguments, 0), arg(c.Arguments, 1))
	})
	ctorErr := func(name string, length int, init func(nt js.Value, a []js.Value) (js.Value, error)) {
		cls := class(name, length, errorCtor, func(c js.FunctionCall) (js.Value, error) { return init(c.NewTarget, c.Arguments) })
		if err == nil {
			err = m.ctorGetter(cls, errorCtor)
		}
	}
	ctorErr("UVException", 1, m.newUVException)
	ctorErr("UVExceptionWithHostPort", 4, m.newUVExceptionWithHostPort)
	ctorErr("ErrnoException", 3, m.newErrnoException)
	ctorErr("ExceptionWithHostPort", 5, m.newExceptionWithHostPort)
	ctorErr("DNSException", 3, m.newDNSException)
	ctorErr("ConnResetException", 1, func(nt js.Value, a []js.Value) (js.Value, error) {
		var e js.Value
		err := m.inNew("ConnResetException", 833, 5, m.fn["ConnResetException"], func() error {
			var err error
			if e, err = r.Construct(errorCtor, nt, arg(a, 0)); err != nil {
				return err
			}
			m.toNew("ConnResetException", 834, 10)
			return e.Set("code", m.str("ECONNRESET"))
		})
		return e, err
	})
	class("AbortError", 0, errorCtor, func(c js.FunctionCall) (js.Value, error) {
		return m.newAbortError(c.NewTarget, c.Arguments)
	})
	agg := class("NodeAggregateError", 2, m.aggregate, func(c js.FunctionCall) (js.Value, error) {
		return m.newNodeAggregateError(c.NewTarget, arg(c.Arguments, 0), arg(c.Arguments, 1))
	})
	if err != nil {
		return err
	}
	if err := m.ctorGetter(agg, m.aggregate); err != nil {
		return err
	}
	proto, err := agg.Get("prototype")
	if err != nil {
		return err
	}
	isNode, err := m.isNodeT.New(m.aggregate)
	if err != nil {
		return err
	}
	if err := proto.DefineAccessorProperty(m.kIsNodeError, isNode, js.Value{}, false, true); err != nil {
		return err
	}
	m.bases[kSystemError] = sys
	return m.systemErrorProto(sys)
}

// ctorGetter gives cls's prototype the `get constructor` that answers base.
func (m *errMod) ctorGetter(cls, base js.Value) error {
	proto, err := cls.Get("prototype")
	if err != nil {
		return err
	}
	g, err := m.getCtorT.New(base)
	if err != nil {
		return err
	}
	return proto.DefineAccessorProperty("constructor", g, js.Value{}, false, true)
}

// systemErrorProto gives SystemError.prototype its toString and its util.inspect.custom.
func (m *errMod) systemErrorProto(sys js.Value) error {
	r := m.r
	proto, err := sys.Get("prototype")
	if err != nil {
		return err
	}
	toString, err := r.NewScopedMethod("toString", 0, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		err := m.in("toString", 381, 20, c.This, js.Value{}, func() error {
			t := m.tpl("toString")
			t.prop(c.This, "name", 381, 20).s(" [").prop(c.This, "code", 381, 34).s("]: ").prop(c.This, "message", 381, 49)
			var err error
			out, err = t.value()
			return err
		})
		return out, err
	})
	if err != nil {
		return err
	}
	custom, err := r.NewScopedMethod("[nodejs.util.inspect.custom]", 2, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		err := m.in("[nodejs.util.inspect.custom]", 385, 38, c.This, js.Value{}, func() error {
			mod, err := m.require("internal/util/inspect", &m.inspectMod)
			if err != nil {
				return err
			}
			inspect, err := mod.Get("inspect")
			if err != nil {
				return err
			}
			opts, err := r.NewObject()
			if err != nil {
				return err
			}
			if err := opts.CopyDataProperties(c.Argument(1)); err != nil {
				return err
			}
			if err := opts.DefineDataProperty("getters", m.boolean(true), true, true, true); err != nil {
				return err
			}
			if err := opts.DefineDataProperty("customInspect", m.boolean(false), true, true, true); err != nil {
				return err
			}
			out, err = m.call("lazyInternalUtilInspect(...).inspect", inspect, mod, c.This, opts)
			return err
		})
		return out, err
	})
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty("toString", toString, true, false, true); err != nil {
		return err
	}
	return proto.DefineDataProperty(m.inspectCustom, custom, true, false, true)
}

// newSystemError is new SystemError(key, context) for new.target nt.
func (m *errMod) newSystemError(nt, key, ctx js.Value) (js.Value, error) {
	const name = "SystemError"
	r := m.r
	var e js.Value
	err := m.inNew(name, 277, 5, m.fn[name], func() error {
		var err error
		if e, err = r.Construct(m.bases[kError], nt); err != nil {
			return err
		}
		m.toNew(name, 278, 20)
		prefix, err := m.getMessage(m.keyOf(key), nil, e, js.Value{})
		if err != nil {
			return err
		}
		t := m.tplNew(name)
		t.v(prefix, 279, 19).s(": ").prop(ctx, "syscall", 279, 41).s(" returned ")
		t.prop(ctx, "code", 280, 30).s(" (").prop(ctx, "message", 280, 47).s(")")
		if p := t.get(ctx, "path", 282, 17); t.err == nil && !p.IsUndefined() {
			t.s(" ").prop(ctx, "path", 283, 30)
		}
		if d := t.get(ctx, "dest", 284, 17); t.err == nil && !d.IsUndefined() {
			t.s(" => ").prop(ctx, "dest", 285, 33)
		}
		msg, err := t.value()
		if err != nil {
			return err
		}
		m.toNew(name, 287, 10)
		if err := e.Set("code", key); err != nil {
			return err
		}
		m.toNew(name, 289, 5)
		if err := e.DefineDataProperty(m.kIsNodeError, m.boolean(true), false, false, true); err != nil {
			return err
		}
		if err := e.DefineDataProperty("name", m.str("SystemError"), true, false, true); err != nil {
			return err
		}
		if err := e.DefineDataProperty("message", msg, true, false, true); err != nil {
			return err
		}
		if err := e.DefineDataProperty("info", ctx, false, true, true); err != nil {
			return err
		}
		data, boxed := ctx, 0
		if !ctx.IsObject() {
			if data, err = r.NewArray(ctx); err != nil {
				return err
			}
			boxed = 1
		}
		accessor := func(i int) error {
			g, err := m.sysT[boxed][i][0].New(data)
			if err != nil {
				return err
			}
			s, err := m.sysT[boxed][i][1].New(data)
			if err != nil {
				return err
			}
			return e.DefineAccessorProperty(sysProps[i].key, g, s, true, true)
		}
		if err := accessor(0); err != nil {
			return err
		}
		if err := accessor(1); err != nil {
			return err
		}
		for i, line := range [...]int{342, 363} {
			m.toNew(name, line, 17)
			v, err := m.getV(ctx, sysProps[2+i].key)
			if err != nil {
				return err
			}
			if v.IsUndefined() {
				continue
			}
			if err := accessor(2 + i); err != nil {
				return err
			}
		}
		return nil
	})
	return e, err
}

// systemErrorClass is makeSystemErrorWithCode(key): class NodeError extends SystemError, made of
// key and a context.
func (m *errMod) systemErrorClass(key codeKey) (js.Value, error) {
	key.val = key.val.Keep()
	r := m.r
	sys := m.bases[kSystemError]
	var cls js.Value
	cls, err := goutil.Subclass(r, "NodeError", 1, sys, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		var e js.Value
		err := m.inNew("NodeError", 396, 7, cls, func() error {
			var err error
			e, err = r.Construct(sys, c.NewTarget, key.val, arg(c.Arguments, 0))
			return err
		})
		return e, err
	})
	if err != nil {
		return js.Value{}, err
	}
	cls = cls.Keep()
	return cls, nil
}

// uvError is uvErrmapGet(errno) || uvUnmappedError: the code and message of a libuv errno.
func (m *errMod) uvError(errno js.Value) (code, msg js.Value, err error) {
	pair, err := m.uvErrmapGet(js.Value{}, errno)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if !pair.ToBoolean() {
		return m.str("UNKNOWN"), m.str("unknown error"), nil
	}
	if code, err = pair.Get("0"); err != nil {
		return js.Value{}, js.Value{}, err
	}
	msg, err = pair.Get("1")
	return code, msg, err
}

// newUVException is new UVException(ctx): the error of a libuv call's context.
func (m *errMod) newUVException(nt js.Value, a []js.Value) (js.Value, error) {
	const name = "UVException"
	r := m.r
	ctx := arg(a, 0)
	var e js.Value
	err := m.inNew(name, 640, 51, m.fn[name], func() error {
		errno, err := m.getV(ctx, "errno")
		if err != nil {
			return err
		}
		m.toNew(name, 640, 35)
		code, uvmsg, err := m.uvError(errno)
		if err != nil {
			return err
		}
		t := m.tplNew(name)
		t.v(code, 641, 19).s(": ")
		if detail := t.get(ctx, "message", 641, 35); detail.ToBoolean() {
			t.v(detail, 641, 35)
		} else {
			t.v(uvmsg, 641, 35)
		}
		t.s(", ").prop(ctx, "syscall", 641, 60)
		var path, dest js.Value
		if t.get(ctx, "path", 645, 13).ToBoolean() {
			p := t.get(ctx, "path", 646, 18)
			if t.err == nil {
				t.at(646, 23)
				path, t.err = m.callMethod(p, "ctx.path.toString")
			}
			t.s(" '").v(path, 647, 23).s("'")
		}
		if t.get(ctx, "dest", 649, 13).ToBoolean() {
			d := t.get(ctx, "dest", 650, 18)
			if t.err == nil {
				t.at(650, 23)
				dest, t.err = m.callMethod(d, "ctx.dest.toString")
			}
			t.s(" -> '").v(dest, 651, 26).s("'")
		}
		msg, err := t.value()
		if err != nil {
			return err
		}
		m.toNew(name, 654, 5)
		if e, err = r.Construct(m.bases[kError], nt, msg); err != nil {
			return err
		}
		m.toNew(name, 656, 23)
		keys, err := m.u.callPrimordial("ObjectKeys", ctx)
		if err != nil {
			return err
		}
		err = r.ForOf(keys, func(prop js.Value) error {
			if s := prop.String(); s == "message" || s == "path" || s == "dest" {
				return nil
			}
			m.toNew(name, 660, 23)
			v, err := ctx.GetKey(prop)
			if err != nil {
				return err
			}
			m.toNew(name, 660, 11)
			return e.SetKey(prop, v)
		})
		if err != nil {
			return err
		}
		m.toNew(name, 663, 10)
		if err := e.Set("code", code); err != nil {
			return err
		}
		if path.ToBoolean() {
			m.toNew(name, 665, 12)
			if err := e.Set("path", path); err != nil {
				return err
			}
		}
		if dest.ToBoolean() {
			m.toNew(name, 668, 12)
			return e.Set("dest", dest)
		}
		return nil
	})
	return e, err
}

// hostPortDetails is UVExceptionWithHostPort's and ExceptionWithHostPort's " address:port" or
// " address", built at line.
func (m *errMod) hostPortDetails(t *tb, address, port js.Value, line int) {
	if t.err != nil {
		return
	}
	positive := false
	if port.ToBoolean() {
		t.at(line-1, 22)
		gt, err := m.r.GreaterThan(port, m.r.Number(0))
		if err != nil {
			t.err = err
			return
		}
		positive = gt
	}
	switch {
	case positive:
		t.s(" ").v(address, line, 21).s(":").v(port, line, 32)
	case address.ToBoolean():
		t.s(" ").v(address, line+2, 21)
	}
}

// newUVExceptionWithHostPort is new UVExceptionWithHostPort(err, syscall, address, port).
func (m *errMod) newUVExceptionWithHostPort(nt js.Value, a []js.Value) (js.Value, error) {
	const name = "UVExceptionWithHostPort"
	r := m.r
	errno, syscall, address, port := arg(a, 0), arg(a, 1), arg(a, 2), arg(a, 3)
	var e js.Value
	err := m.inNew(name, 690, 35, m.fn[name], func() error {
		code, uvmsg, err := m.uvError(errno)
		if err != nil {
			return err
		}
		t := m.tplNew(name)
		t.v(syscall, 691, 21).s(" ").v(code, 691, 35).s(": ").v(uvmsg, 691, 44)
		m.hostPortDetails(t, address, port, 695)
		msg, err := t.value()
		if err != nil {
			return err
		}
		m.toNew(name, 700, 5)
		if e, err = r.Construct(m.bases[kError], nt, msg); err != nil {
			return err
		}
		for i, kv := range [...]struct {
			key string
			v   js.Value
		}{{"code", code}, {"errno", errno}, {"syscall", syscall}, {"address", address}} {
			m.toNew(name, 702+i, 10)
			if err := e.Set(kv.key, kv.v); err != nil {
				return err
			}
		}
		if port.ToBoolean() {
			m.toNew(name, 707, 12)
			return e.Set("port", port)
		}
		return nil
	})
	return e, err
}

// systemErrorName is util.getSystemErrorName(err), at the running frame's position.
func (m *errMod) systemErrorName(errno js.Value) (js.Value, error) {
	util, err := m.require("util", &m.utilMod)
	if err != nil {
		return js.Value{}, err
	}
	return m.callMethod(util, "util.getSystemErrorName", errno)
}

// newErrnoException is new ErrnoException(err, syscall, original).
func (m *errMod) newErrnoException(nt js.Value, a []js.Value) (js.Value, error) {
	const name = "ErrnoException"
	r := m.r
	errno, syscall, original := arg(a, 0), arg(a, 1), arg(a, 2)
	var e js.Value
	err := m.inNew(name, 731, 23, m.fn[name], func() error {
		code, err := m.systemErrorName(errno)
		if err != nil {
			return err
		}
		t := m.tplNew(name)
		if original.ToBoolean() {
			t.v(syscall, 733, 10).s(" ").v(code, 733, 21).s(" ").v(original, 733, 29)
		} else {
			t.v(syscall, 733, 46).s(" ").v(code, 733, 57)
		}
		msg, err := t.value()
		if err != nil {
			return err
		}
		m.toNew(name, 735, 5)
		if e, err = r.Construct(m.bases[kError], nt, msg); err != nil {
			return err
		}
		for i, kv := range [...]struct {
			key string
			v   js.Value
		}{{"errno", errno}, {"code", code}, {"syscall", syscall}} {
			m.toNew(name, 737+i, 10)
			if err := e.Set(kv.key, kv.v); err != nil {
				return err
			}
		}
		return nil
	})
	return e, err
}

// newExceptionWithHostPort is new ExceptionWithHostPort(err, syscall, address, port, additional).
func (m *errMod) newExceptionWithHostPort(nt js.Value, a []js.Value) (js.Value, error) {
	const name = "ExceptionWithHostPort"
	r := m.r
	errno, syscall, address, port, additional := arg(a, 0), arg(a, 1), arg(a, 2), arg(a, 3), arg(a, 4)
	var e js.Value
	err := m.inNew(name, 765, 23, m.fn[name], func() error {
		code, err := m.systemErrorName(errno)
		if err != nil {
			return err
		}
		d := m.tplNew(name)
		m.hostPortDetails(d, address, port, 768)
		if additional.ToBoolean() {
			d.s(" - Local (").v(additional, 773, 31).s(")")
		}
		details, err := d.string()
		if err != nil {
			return err
		}
		t := m.tplNew(name)
		t.v(syscall, 776, 14).s(" ").v(code, 776, 25).s(details)
		msg, err := t.value()
		if err != nil {
			return err
		}
		m.toNew(name, 776, 5)
		if e, err = r.Construct(m.bases[kError], nt, msg); err != nil {
			return err
		}
		for i, kv := range [...]struct {
			key string
			v   js.Value
		}{{"errno", errno}, {"code", code}, {"syscall", syscall}, {"address", address}} {
			m.toNew(name, 778+i, 10)
			if err := e.Set(kv.key, kv.v); err != nil {
				return err
			}
		}
		if port.ToBoolean() {
			m.toNew(name, 783, 12)
			return e.Set("port", port)
		}
		return nil
	})
	return e, err
}

// newDNSException is new DNSException(code, syscall, hostname).
func (m *errMod) newDNSException(nt js.Value, a []js.Value) (js.Value, error) {
	const name = "DNSException"
	r := m.r
	code, syscall, hostname := arg(a, 0), arg(a, 1), arg(a, 2)
	var e js.Value
	err := m.inNew(name, 817, 14, m.fn[name], func() error {
		var errno js.Value
		if code.IsNumber() {
			errno = code
			if m.uv.IsUndefined() {
				uv, err := builtin.Binding(r, "uv")
				if err != nil {
					return err
				}
				m.uv = uv.Keep()
			}
			fabricated := false
			for _, k := range [...]string{"UV_EAI_NODATA", "UV_EAI_NONAME"} {
				m.toNew(name, 811, 30)
				v, err := m.uv.Get(k)
				if err != nil {
					return err
				}
				if code.StrictEquals(v) {
					fabricated = true
					break
				}
			}
			if fabricated {
				code = m.str("ENOTFOUND")
			} else {
				m.toNew(name, 814, 33)
				iu, err := builtin.Require(r, "internal/util")
				if err != nil {
					return err
				}
				if code, err = m.callMethod(iu, "lazyInternalUtil(...).getSystemErrorName", code); err != nil {
					return err
				}
			}
		}
		t := m.tplNew(name)
		t.v(syscall, 817, 14).s(" ").v(code, 817, 25)
		if hostname.ToBoolean() {
			t.s(" ").v(hostname, 817, 47)
		}
		msg, err := t.value()
		if err != nil {
			return err
		}
		m.toNew(name, 817, 5)
		if e, err = r.Construct(m.bases[kError], nt, msg); err != nil {
			return err
		}
		for i, kv := range [...]struct {
			key string
			v   js.Value
		}{{"errno", errno}, {"code", code}, {"syscall", syscall}} {
			m.toNew(name, 818+i, 10)
			if err := e.Set(kv.key, kv.v); err != nil {
				return err
			}
		}
		if hostname.ToBoolean() {
			m.toNew(name, 822, 12)
			return e.Set("hostname", hostname)
		}
		return nil
	})
	return e, err
}

// newAbortError is new AbortError(message = 'The operation was aborted', options = undefined).
func (m *errMod) newAbortError(nt js.Value, a []js.Value) (js.Value, error) {
	const name = "AbortError"
	r := m.r
	message, options := arg(a, 0), arg(a, 1)
	if message.IsUndefined() {
		message = m.str("The operation was aborted")
	}
	var e js.Value
	err := m.inNew(name, 969, 5, m.fn[name], func() error {
		if !options.IsUndefined() && options.TypeOf() != "object" {
			m.toNew(name, 967, 23)
			ctor, err := m.codes.Get("ERR_INVALID_ARG_TYPE")
			if err != nil {
				return err
			}
			m.toNew(name, 967, 13)
			x, err := r.New(ctor, m.str("options"), m.str("Object"), options)
			if err != nil {
				return err
			}
			return r.Throw(x)
		}
		m.toNew(name, 969, 5)
		var err error
		if e, err = r.Construct(m.bases[kError], nt, message, options); err != nil {
			return err
		}
		m.toNew(name, 970, 10)
		if err := e.Set("code", m.str("ABORT_ERR")); err != nil {
			return err
		}
		m.toNew(name, 971, 10)
		return e.Set("name", m.str("AbortError"))
	})
	return e, err
}

// newNodeAggregateError is new NodeAggregateError(errors, message).
func (m *errMod) newNodeAggregateError(nt, errs, message js.Value) (js.Value, error) {
	const name = "NodeAggregateError"
	r := m.r
	var e js.Value
	err := m.inNew(name, 198, 11, m.fn[name], func() error {
		iter, err := r.New(m.safeIter, errs)
		if err != nil {
			return err
		}
		m.toNew(name, 198, 5)
		if e, err = r.Construct(m.aggregate, nt, iter, message); err != nil {
			return err
		}
		m.toNew(name, 199, 23)
		first, err := m.getV(errs, "0")
		if err != nil {
			return err
		}
		var code js.Value
		if !first.IsNullish() {
			m.toNew(name, 199, 26)
			if code, err = first.Get("code"); err != nil {
				return err
			}
		}
		m.toNew(name, 199, 10)
		return e.Set("code", code)
	})
	return e, err
}
