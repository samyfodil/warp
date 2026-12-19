package net

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node 23.11.1's lib/internal/net.js in Go: isIP, isIPv4 and isIPv6, makeSyncWrite's writer,
// isLoopback and the two symbols, each function in node's frame. isIPv4 and isIPv6 run node's
// RegExpPrototypeTest on node's regexps; a string is answered in Go (ipaddr.go) instead while the
// regexp is unmodified, which no JS can have done to it while no JS has held it, and a replaced
// RegExp.prototype.exec is the only JS that can get it.

const inetScript = "node:internal/net"

// internal/net's IPv4Reg and IPv6Reg sources.
const (
	v4Seg      = `(?:25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9][0-9]|[0-9])`
	v4Str      = `(?:` + v4Seg + `\.){3}` + v4Seg
	v6Seg      = `(?:[0-9a-fA-F]{1,4})`
	ipv4Source = `^` + v4Str + `$`
	ipv6Source = `^(?:` +
		`(?:` + v6Seg + `:){7}(?:` + v6Seg + `|:)|` +
		`(?:` + v6Seg + `:){6}(?:` + v4Str + `|:` + v6Seg + `|:)|` +
		`(?:` + v6Seg + `:){5}(?::` + v4Str + `|(?::` + v6Seg + `){1,2}|:)|` +
		`(?:` + v6Seg + `:){4}(?:(?::` + v6Seg + `){0,1}:` + v4Str + `|(?::` + v6Seg + `){1,3}|:)|` +
		`(?:` + v6Seg + `:){3}(?:(?::` + v6Seg + `){0,2}:` + v4Str + `|(?::` + v6Seg + `){1,4}|:)|` +
		`(?:` + v6Seg + `:){2}(?:(?::` + v6Seg + `){0,3}:` + v4Str + `|(?::` + v6Seg + `){1,5}|:)|` +
		`(?:` + v6Seg + `:){1}(?:(?::` + v6Seg + `){0,4}:` + v4Str + `|(?::` + v6Seg + `){1,6}|:)|` +
		`(?::(?:(?::` + v6Seg + `){0,5}:` + v4Str + `|(?::` + v6Seg + `){1,7}|:))` +
		`)(?:%[0-9a-zA-Z-.:]{1,})?$`
)

func init() {
	builtin.RegisterInternal("internal/net", loadInternalNet)
}

type inetKey struct{}

// inetMod is internal/net's state in a Runtime.
type inetMod struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames

	test, buffer, writeBuffer, uvException                  js.Value
	isIP, isIPv4Fn, isIPv6Fn, makeSyncWriteFn, isLoopbackFn js.Value
	regs                                                    [2]inetReg // IPv4Reg, IPv6Reg
	writeT                                                  *js.FunctionTemplate
}

// inetReg is IPv4Reg or IPv6Reg: the regexp, its test's frame, the Go test of a string it stands for,
// and whether JS may hold it, which a test that could run JS (a replaced exec, a value's toString)
// leaves so: its tests then all run the regexp.
type inetReg struct {
	re      js.Value
	name    string
	line    int
	match   func(string) bool
	exposed bool
}

// inetOf is internal/net's state, the module loaded first.
func inetOf(r *js.Runtime) (*inetMod, error) {
	if m, ok := r.Data(inetKey{}).(*inetMod); ok {
		return m, nil
	}
	if _, err := builtin.Require(r, "internal/net"); err != nil {
		return nil, err
	}
	return r.Data(inetKey{}).(*inetMod), nil
}

// declare makes the function declaration name, of length length, running fn: new may call it and it
// has a prototype, as a declaration's function does.
func declare(r *js.Runtime, name string, length int, fn js.Func) (js.Value, error) {
	t, err := r.NewConstructorTemplate(name, length, fn)
	if err != nil {
		return js.Value{}, err
	}
	f, err := t.New(js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	return f.Keep(), nil
}

// newRegExp is `new RegExp(source)`, the primordial RegExp's.
func newRegExp(r *js.Runtime, source string) (js.Value, error) {
	p, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := p.Get("RegExp")
	if err != nil {
		return js.Value{}, err
	}
	s, err := r.ToValue(source)
	if err != nil {
		return js.Value{}, err
	}
	re, err := r.Construct(ctor, ctor, s)
	if err != nil {
		return js.Value{}, err
	}
	return re.Keep(), nil
}

func loadInternalNet(r *js.Runtime, module js.Value) error {
	m := &inetMod{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, inetScript),
		regs: [2]inetReg{{name: "isIPv4", line: 37, match: isIPv4}, {name: "isIPv6", line: 44, match: isIPv6}}}
	p, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	if m.test, err = p.Get("RegExpPrototypeTest"); err != nil {
		return err
	}
	m.test = m.test.Keep()
	var fs js.Value
	if err := builtin.Take(r, m.l, builtin.Imp("buffer", &m.buffer, "Buffer")); err != nil {
		return err
	}
	if fs, err = builtin.Binding(r, "fs"); err != nil {
		return err
	}
	if m.writeBuffer, err = m.l.Get(fs, "writeBuffer"); err != nil {
		return err
	}
	m.writeBuffer = m.writeBuffer.Keep()
	if err := builtin.Take(r, m.l, builtin.Imp("internal/errors", &m.uvException, "UVException")); err != nil {
		return err
	}
	for i, src := range [...]string{ipv4Source, ipv6Source} {
		if m.regs[i].re, err = newRegExp(r, src); err != nil {
			return err
		}
	}
	reinit, err := r.NewSymbol("kReinitializeHandle")
	if err != nil {
		return err
	}
	normalized, err := r.NewSymbol("normalizedArgs")
	if err != nil {
		return err
	}
	for _, f := range []struct {
		dst  *js.Value
		name string
		body js.Func
	}{
		{&m.isIPv4Fn, "isIPv4", func(c js.FunctionCall) (js.Value, error) { return m.testFn(c, 0) }},
		{&m.isIPv6Fn, "isIPv6", func(c js.FunctionCall) (js.Value, error) { return m.testFn(c, 1) }},
		{&m.isIP, "isIP", m.isIPFn},
		{&m.makeSyncWriteFn, "makeSyncWrite", m.makeSyncWrite},
		{&m.isLoopbackFn, "isLoopback", m.isLoopback},
	} {
		if *f.dst, err = declare(r, f.name, 1, f.body); err != nil {
			return err
		}
	}
	exports, err := m.l.Scope("kReinitializeHandle", reinit, "isIP", m.isIP, "isIPv4", m.isIPv4Fn,
		"isIPv6", m.isIPv6Fn, "makeSyncWrite", m.makeSyncWriteFn, "normalizedArgsSymbol", normalized,
		"isLoopback", m.isLoopbackFn)
	if err != nil {
		return err
	}
	r.SetData(inetKey{}, m)
	return module.Set("exports", exports)
}

// fast reports whether the test of regs[i] on s is the Go one: s is a string, and the regexp
// unmodified and never held by JS.
func (m *inetMod) fast(i int, s js.Value) bool {
	reg := &m.regs[i]
	return !reg.exposed && s.IsString() && m.r.RegExpExecUnmodified(reg.re)
}

// testAt is `RegExpPrototypeTest(regs[i], s)` in the frame of its isIPv4 or isIPv6.
func (m *inetMod) testAt(x *goutil.Run, i int, s js.Value) bool {
	if m.fast(i, s) {
		return m.regs[i].match(s.String())
	}
	reg := &m.regs[i]
	if s.IsObject() || !m.r.RegExpExecUnmodified(reg.re) {
		reg.exposed = true
	}
	return x.Prim(reg.line, 10, m.test, reg.re, s).ToBoolean()
}

// testFn is isIPv4(s) (i 0) or isIPv6(s) (i 1).
func (m *inetMod) testFn(c js.FunctionCall, i int) (js.Value, error) {
	s := c.Argument(0)
	if m.fast(i, s) {
		return m.r.Bool(m.regs[i].match(s.String())), nil
	}
	callee := m.isIPv4Fn
	if i == 1 {
		callee = m.isIPv6Fn
	}
	return m.l.In(m.f, m.regs[i].name, m.regs[i].line, 10, c.This, callee, func(x *goutil.Run) js.Value {
		return x.Bool(m.testAt(x, i, s))
	})
}

// version is isIP(s) answered in Go, ok false when a test of it must run its regexp.
func (m *inetMod) version(s js.Value) (v int, ok bool) {
	if !m.fast(0, s) {
		return 0, false
	}
	str := s.String()
	if isIPv4(str) {
		return 4, true
	}
	if !m.fast(1, s) {
		return 0, false
	}
	if isIPv6(str) {
		return 6, true
	}
	return 0, true
}

// isIPFn is isIP(s): 4 for an IPv4 address, 6 for an IPv6 one, else 0.
func (m *inetMod) isIPFn(c js.FunctionCall) (js.Value, error) {
	s := c.Argument(0)
	if v, ok := m.version(s); ok {
		return m.r.Number(float64(v)), nil
	}
	return m.l.In(m.f, "isIP", 48, 7, c.This, m.isIP, func(x *goutil.Run) js.Value {
		for i, line := range [...]int{48, 49} {
			if m.isIPvAt(x, line, i, s) {
				return x.Number(float64(4 + 2*i))
			}
			if x.Err != nil {
				return js.Value{}
			}
		}
		return x.Number(0)
	})
}

// isIPvAt is isIP's call isIPv4(s) (i 0) or isIPv6(s) (i 1) at line:7.
func (m *inetMod) isIPvAt(x *goutil.Run, line, i int, s js.Value) bool {
	return x.Do(line, 7, func() (js.Value, error) {
		return m.l.In(m.f, m.regs[i].name, m.regs[i].line, 10, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			return y.Bool(m.testAt(y, i, s))
		})
	}).ToBoolean()
}

// ipOf is `isIP(s)` called at line:col in x's frame.
func (m *inetMod) ipOf(x *goutil.Run, line, col int, s js.Value) int {
	if x.Err != nil {
		return 0
	}
	if v, ok := m.version(s); ok {
		return v
	}
	n := x.Call(line, col, m.isIP, js.Value{}, "isIP", s)
	if x.Err != nil {
		return 0
	}
	f, _ := n.ToNumber()
	return int(f)
}

// makeSyncWrite is makeSyncWrite(fd): a stream's _write that writes fd at once.
func (m *inetMod) makeSyncWrite(c js.FunctionCall) (js.Value, error) {
	fd := c.Argument(0)
	return m.l.In(m.f, "makeSyncWrite", 54, 10, c.This, m.makeSyncWriteFn, func(x *goutil.Run) js.Value {
		scope := x.Object("fd", fd)
		w := x.Closure(&m.writeT, "", 3, m.syncWrite, scope, true)
		if x.Err == nil {
			x.Fail(m.l.Define(scope, "callee", w))
		}
		return w
	})
}

// syncWrite is makeSyncWrite's function(chunk, enc, cb): chunk written to fd, then cb called with
// the write's UVException or nothing. Its scope holds fd and the function itself, which names its
// frame by the key its receiver holds it under ("Socket._write").
func (m *inetMod) syncWrite(c js.FunctionCall) (js.Value, error) {
	this, chunk, enc, cb := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	fd, callee := m.l.Var(c.Data, "fd"), m.l.Var(c.Data, "callee")
	return m.l.In(m.f, "", 56, 22, this, callee, func(x *goutil.Run) js.Value {
		if !goutil.Is(enc, "buffer") {
			chunk = x.Invoke(56, 22, m.buffer, "from", "Buffer.from", chunk, enc)
		}
		handle := x.Get(58, 10, this, "_handle")
		// V8 places a compound assignment's load at its object's position.
		written := x.Get(58, 10, handle, "bytesWritten")
		x.Set(58, 31, handle, "bytesWritten", x.Add(58, 31, written, x.Get(58, 40, chunk, "length")))
		ctx := x.Object()
		x.Call(61, 5, m.writeBuffer, js.Value{}, "writeBuffer", fd, chunk, x.Number(0), x.Get(61, 37, chunk, "length"),
			x.Null(), js.Value{}, ctx)
		if errno := x.Get(62, 13, ctx, "errno"); x.Err == nil && !errno.IsUndefined() {
			ex := x.Construct(63, 18, m.uvException, ctx)
			x.Set(64, 16, ex, "errno", x.Get(64, 22, ctx, "errno"))
			return x.Call(65, 14, cb, js.Value{}, "cb", ex)
		}
		x.Call(67, 5, cb, js.Value{}, "cb")
		return js.Value{}
	})
}

// isLoopback is isLoopback(host): whether host, lowercased, is localhost or starts as a loopback
// address does.
func (m *inetMod) isLoopback(c js.FunctionCall) (js.Value, error) {
	host := c.Argument(0)
	return m.l.In(m.f, "isLoopback", 77, 26, c.This, m.isLoopbackFn, func(x *goutil.Run) js.Value {
		lower := x.Invoke(77, 26, host, "toLowerCase", "host.toLowerCase")
		if x.Err != nil {
			return js.Value{}
		}
		if goutil.Is(lower, "localhost") {
			return x.Bool(true)
		}
		var v js.Value
		for i, prefix := range [...]string{"127.", "[::1]", "[0:0:0:0:0:0:0:1]"} {
			if v = x.Invoke(81+i, 15, lower, "startsWith", "hostLower.startsWith", x.Str(prefix)); x.Err != nil || v.ToBoolean() {
				return v
			}
		}
		return v
	})
}
