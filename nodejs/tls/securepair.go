package tls

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node 23.11.1's lib/internal/tls/secure-pair.js in Go: createSecurePair's SecurePair, an
// EventEmitter whose cleartext TLSSocket runs over one of two DuplexSockets joined back to back, the
// other its encrypted side. Each function runs in the frame node's has.

const securePairScript = "node:internal/tls/secure-pair"

func init() { builtin.RegisterInternal("internal/tls/secure-pair", loadSecurePair) }

// securePairState is secure-pair's: what it requires and the classes it made.
type securePairState struct {
	f *goutil.Frames

	kCallback, kOtherSide                    js.Value
	duplex, eventEmitter, tlsWrap, tlsCommon js.Value
	duplexSocket, duplexPair, securePair     js.Value
	read, write, final, destroy, create      js.Value
	onSecureT                                *js.FunctionTemplate
}

func loadSecurePair(r *js.Runtime, module js.Value) error {
	l, err := libOf(r)
	if err != nil {
		return err
	}
	sp := &securePairState{f: goutil.NewFrames(r, securePairScript)}
	l.sp = sp
	ee, err := builtin.Require(r, "events")
	if err != nil {
		return err
	}
	sp.eventEmitter = ee.Keep()
	if _, err := builtin.Require(r, "internal/util"); err != nil {
		return err
	}
	if err := l.requireKept(&sp.duplex, "stream", "Duplex"); err != nil {
		return err
	}
	for _, m := range []struct {
		dst *js.Value
		id  string
	}{{&sp.tlsWrap, "_tls_wrap"}, {&sp.tlsCommon, "_tls_common"}} {
		v, err := builtin.Require(r, m.id)
		if err := keep(m.dst, v, err); err != nil {
			return err
		}
	}
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{{&sp.kCallback, "Callback"}, {&sp.kOtherSide, "Other"}} {
		v, err := r.NewSymbol(s.desc)
		if err := keep(s.dst, v, err); err != nil {
			return err
		}
	}
	if err := l.defineDuplexSocket(); err != nil {
		return err
	}
	pair, err := goutil.Class(r, "DuplexPair", 0, r.NewLentFunction, l.duplexPairCtor)
	if err := keep(&sp.duplexPair, pair, err); err != nil {
		return err
	}
	secure, err := goutil.Subclass(r, "SecurePair", 0, sp.eventEmitter, r.NewLentFunction, l.securePairCtor)
	if err := keep(&sp.securePair, secure, err); err != nil {
		return err
	}
	proto, err := secure.Get("prototype")
	if err != nil {
		return err
	}
	if err := l.classMethod(proto, &sp.destroy, "destroy", 0, l.securePairDestroy); err != nil {
		return err
	}
	create, err := goutil.LentFunction(r, "createSecurePair", 0, func(c js.FunctionCall) (out js.Value, err error) {
		return out, sp.f.Method("createSecurePair", 86, 10, c.This, sp.create, func() error {
			out, err = r.Construct(sp.securePair, sp.securePair, c.Arguments...)
			return err
		})
	})
	if err := keep(&sp.create, create, err); err != nil {
		return err
	}
	exports, err := module.Get("exports")
	if err != nil {
		return err
	}
	return l.set(exports, "createSecurePair", create)
}

// classMethod defines o[name] as class syntax does a method: not enumerable, no constructor.
func (l *tlsLib) classMethod(o js.Value, dst *js.Value, name string, length int, fn js.Func) error {
	f, err := l.r.NewScopedMethod(name, length, fn)
	if err := keep(dst, f, err); err != nil {
		return err
	}
	return o.DefineDataProperty(name, f, true, false, true)
}

// defineDuplexSocket makes DuplexSocket, a Duplex whose writes are pushed to the other side's reads.
func (l *tlsLib) defineDuplexSocket() error {
	r, sp := l.r, l.sp
	ctor, err := goutil.Subclass(r, "DuplexSocket", 0, sp.duplex, r.NewLentFunction, l.duplexSocketCtor)
	if err := keep(&sp.duplexSocket, ctor, err); err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	for _, m := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&sp.read, "_read", 0, l.duplexSocketRead},
		{&sp.write, "_write", 3, l.duplexSocketWrite},
		{&sp.final, "_final", 1, l.duplexSocketFinal},
	} {
		if err := l.classMethod(proto, m.dst, m.name, m.length, m.fn); err != nil {
			return err
		}
	}
	return nil
}

// duplexSocketCtor is DuplexSocket's constructor: a Duplex with no callback and no other side yet.
func (l *tlsLib) duplexSocketCtor(c js.FunctionCall) (out js.Value, err error) {
	sp := l.sp
	err = sp.f.Construct("DuplexSocket", 19, 5, js.Value{}, func() (err error) {
		out, err = l.r.Construct(sp.duplex, c.NewTarget)
		return err
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := out.SetKey(sp.kCallback, l.null); err != nil {
		return js.Value{}, err
	}
	return out, out.SetKey(sp.kOtherSide, l.null)
}

// otherSide is this[kOtherSide], read at line:col of the method name's.
func (l *tlsLib) otherSide(name string, line, col int, this js.Value) (js.Value, error) {
	l.sp.f.At(name, line, col)
	return goutil.Get(l.r, this, l.sp.kOtherSide)
}

// duplexSocketRead is DuplexSocket.prototype._read(): the other side's last write, which this side
// pushed, is called back.
func (l *tlsLib) duplexSocketRead(c js.FunctionCall) (js.Value, error) {
	sp, this := l.sp, c.This
	const name = "_read"
	return js.Value{}, sp.f.Method(name, 25, 26, this, sp.read, func() error {
		callback, err := goutil.Get(l.r, this, sp.kCallback)
		if err != nil || !callback.ToBoolean() {
			return err
		}
		if err := goutil.Set(l.r, this, sp.kCallback, l.null); err != nil {
			return err
		}
		sp.f.At(name, 28, 7)
		_, err = l.call(callback, js.Value{}, "callback")
		return err
	})
}

// duplexSocketWrite is DuplexSocket.prototype._write(chunk, encoding, callback): the chunk is the
// other side's to read, and callback is called back when it reads; an empty chunk is done at once.
func (l *tlsLib) duplexSocketWrite(c js.FunctionCall) (js.Value, error) {
	sp, this := l.sp, c.This
	chunk, callback := c.Argument(0), c.Argument(2)
	const name = "_write"
	return js.Value{}, sp.f.Method(name, 33, 15, this, sp.write, func() error {
		n, err := l.get(chunk, "length")
		if err != nil {
			return err
		}
		if n.StrictEquals(l.num(0)) {
			sp.f.At(name, 34, 15)
			_, err := l.invoke(l.process, "nextTick", "process.nextTick", callback)
			return err
		}
		other, err := l.otherSide(name, 36, 11, this)
		if err != nil {
			return err
		}
		sp.f.At(name, 36, 24)
		if _, err := l.invoke(other, "push", "this[kOtherSide].push", chunk); err != nil {
			return err
		}
		if other, err = l.otherSide(name, 37, 11, this); err != nil {
			return err
		}
		sp.f.At(name, 37, 35)
		return goutil.Set(l.r, other, sp.kCallback, callback)
	})
}

// duplexSocketFinal is DuplexSocket.prototype._final(callback): the other side's readable side ends,
// and callback is called back when it has.
func (l *tlsLib) duplexSocketFinal(c js.FunctionCall) (js.Value, error) {
	sp, this, callback := l.sp, c.This, c.Argument(0)
	const name = "_final"
	return js.Value{}, sp.f.Method(name, 42, 22, this, sp.final, func() error {
		other, err := l.otherSide(name, 42, 9, this)
		if err != nil {
			return err
		}
		sp.f.At(name, 42, 22)
		if _, err := l.invoke(other, "on", "this[kOtherSide].on", l.key("end"), callback); err != nil {
			return err
		}
		if other, err = l.otherSide(name, 43, 9, this); err != nil {
			return err
		}
		sp.f.At(name, 43, 22)
		_, err = l.invoke(other, "push", "this[kOtherSide].push", l.null)
		return err
	})
}

// duplexPairCtor is DuplexPair's constructor: two DuplexSockets, each the other's other side.
func (l *tlsLib) duplexPairCtor(c js.FunctionCall) (js.Value, error) {
	sp, this := l.sp, c.This
	const name = "DuplexPair"
	return js.Value{}, sp.f.Construct(name, 49, 20, this, func() error {
		for _, s := range []struct {
			key  string
			line int
		}{{"socket1", 49}, {"socket2", 50}} {
			sp.f.ConstructAt(name, s.line, 20)
			sock, err := l.r.Construct(sp.duplexSocket, sp.duplexSocket)
			if err != nil {
				return err
			}
			if err := l.set(this, s.key, sock); err != nil {
				return err
			}
		}
		for _, s := range []struct {
			from, to string
			line     int
		}{{"socket1", "socket2", 51}, {"socket2", "socket1", 52}} {
			sp.f.ConstructAt(name, s.line, 10)
			from, err := l.get(this, s.from)
			if err != nil {
				return err
			}
			sp.f.ConstructAt(name, s.line, 37)
			to, err := l.get(this, s.to)
			if err != nil {
				return err
			}
			sp.f.ConstructAt(name, s.line, 30)
			if err := goutil.Set(l.r, from, sp.kOtherSide, to); err != nil {
				return err
			}
		}
		return nil
	})
}

// securePairCtor is SecurePair's constructor(secureContext, isServer, requestCert,
// rejectUnauthorized, options): an EventEmitter with the encrypted DuplexSocket and the cleartext
// TLSSocket over its other side, whose 'secure' is the pair's.
func (l *tlsLib) securePairCtor(c js.FunctionCall) (this js.Value, err error) {
	r, sp := l.r, l.sp
	secureContext, isServer, requestCert := c.Argument(0), c.Argument(1), c.Argument(2)
	rejectUnauthorized, options := c.Argument(3), c.Argument(4)
	const name = "SecurePair"
	at := func(line, col int) { sp.f.ConstructAt(name, line, col) }
	return this, sp.f.Construct(name, 57, 43, js.Value{}, func() error {
		if secureContext.IsUndefined() {
			if secureContext, err = l.invoke(sp.tlsCommon, "createSecureContext", "_tls_common.createSecureContext"); err != nil {
				return err
			}
		}
		if isServer.IsUndefined() {
			isServer = r.Bool(false)
		}
		if requestCert.IsUndefined() {
			requestCert = r.Bool(!isServer.ToBoolean())
		}
		if rejectUnauthorized.IsUndefined() {
			rejectUnauthorized = r.Bool(false)
		}
		if options.IsUndefined() {
			options = l.emptyObject
		}
		at(62, 5)
		if this, err = r.Construct(sp.eventEmitter, c.NewTarget); err != nil {
			return err
		}
		at(63, 34)
		pair, err := r.Construct(sp.duplexPair, sp.duplexPair)
		if err != nil {
			return err
		}
		at(63, 13)
		socket1, err := l.get(pair, "socket1")
		if err != nil {
			return err
		}
		at(63, 22)
		socket2, err := l.get(pair, "socket2")
		if err != nil {
			return err
		}
		at(65, 27)
		server, err := l.get(options, "server")
		if err != nil {
			return err
		}
		for _, p := range []struct {
			key string
			v   js.Value
		}{{"server", server}, {"credentials", secureContext}, {"encrypted", socket1}} {
			if err := l.set(this, p.key, p.v); err != nil {
				return err
			}
		}
		at(69, 36)
		tlsSocket, err := l.get(sp.tlsWrap, "TLSSocket")
		if err != nil {
			return err
		}
		opts, err := r.NewObject()
		if err != nil {
			return err
		}
		for _, p := range []struct {
			key string
			v   js.Value
		}{{"secureContext", secureContext}, {"isServer", isServer}, {"requestCert", requestCert}, {"rejectUnauthorized", rejectUnauthorized}} {
			if err := l.define(opts, p.key, p.v); err != nil {
				return err
			}
		}
		at(74, 10)
		if err := opts.CopyDataProperties(options); err != nil {
			return err
		}
		at(69, 22)
		cleartext, err := r.Construct(tlsSocket, tlsSocket, socket2, opts)
		if err != nil {
			return err
		}
		if err := l.set(this, "cleartext", cleartext); err != nil {
			return err
		}
		at(76, 10)
		if cleartext, err = l.get(this, "cleartext"); err != nil {
			return err
		}
		onSecure, err := l.closure(&sp.onSecureT, "", 0, l.securePairOnSecure, this)
		if err != nil {
			return err
		}
		at(76, 20)
		_, err = l.invoke(cleartext, "once", "this.cleartext.once", l.key("secure"), onSecure)
		return err
	})
}

// securePairOnSecure is the cleartext's 'secure' listener, () => this.emit('secure').
func (l *tlsLib) securePairOnSecure(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, l.sp.f.Method("", 76, 46, c.This, js.Value{}, func() error {
		_, err := l.invoke(c.Data, "emit", "this.emit", l.key("secure"))
		return err
	})
}

// securePairDestroy is SecurePair.prototype.destroy(): both sides destroyed, the cleartext first.
func (l *tlsLib) securePairDestroy(c js.FunctionCall) (js.Value, error) {
	sp, this := l.sp, c.This
	const name = "destroy"
	return js.Value{}, sp.f.Method(name, 80, 20, this, sp.destroy, func() error {
		for _, s := range []struct {
			key, expr string
			line      int
		}{{"cleartext", "this.cleartext.destroy", 80}, {"encrypted", "this.encrypted.destroy", 81}} {
			sp.f.At(name, s.line, 10)
			side, err := l.get(this, s.key)
			if err != nil {
				return err
			}
			sp.f.At(name, s.line, 20)
			if _, err := l.invoke(side, "destroy", s.expr); err != nil {
				return err
			}
		}
		return nil
	})
}
