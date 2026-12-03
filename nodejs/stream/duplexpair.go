package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

var otherSide = js.NewPrivate("duplexPair otherSide")

// duplexPair is node's lib/internal/streams/duplexpair.js: two Duplex sides, what is written to
// one read from the other.
type duplexPair struct {
	r         *js.Runtime
	m         *duplexMod
	u         *utils
	kCallback js.Value
}

func (d *duplexPair) assert(ok bool) error {
	if ok {
		return nil
	}
	assert, err := builtin.Require(d.r, "internal/assert")
	if err != nil {
		return err
	}
	_, err = assert.Call(js.Value{}, d.r.Bool(false))
	return err
}

func (d *duplexPair) other(this js.Value) (js.Value, error) {
	return this.GetPrivate(otherSide)
}

func (d *duplexPair) construct(c js.FunctionCall) (js.Value, error) {
	if c.NewTarget.IsUndefined() {
		return js.Value{}, d.r.ThrowTypeError("Class constructor DuplexSide cannot be invoked without 'new'")
	}
	if err := d.m.init(c.This, c.Argument(0)); err != nil {
		return js.Value{}, err
	}
	if err := c.This.SetKey(d.kCallback, d.u.null()); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, c.This.SetPrivate(otherSide, d.u.null())
}

func (d *duplexPair) read(c js.FunctionCall) (js.Value, error) {
	cb, err := c.This.GetKey(d.kCallback)
	if err != nil || !cb.ToBoolean() {
		return js.Value{}, err
	}
	if err := c.This.SetKey(d.kCallback, d.u.null()); err != nil {
		return js.Value{}, err
	}
	return cb.Call(js.Value{})
}

func (d *duplexPair) write(c js.FunctionCall) (js.Value, error) {
	chunk, cb := c.Argument(0), c.Argument(2)
	other, err := d.other(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if err := d.assert(!other.IsNull()); err != nil {
		return js.Value{}, err
	}
	pending, err := other.GetKey(d.kCallback)
	if err != nil {
		return js.Value{}, err
	}
	if err := d.assert(pending.IsNull()); err != nil {
		return js.Value{}, err
	}
	n, err := chunk.Get("length")
	if err != nil {
		return js.Value{}, err
	}
	if n.StrictEquals(d.r.Number(0)) {
		return js.Value{}, d.u.nextTick(cb)
	}
	push, err := other.Get("push")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := push.Call(other, chunk); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, other.SetKey(d.kCallback, cb)
}

func (d *duplexPair) final(c js.FunctionCall) (js.Value, error) {
	other, err := d.other(c.This)
	if err != nil {
		return js.Value{}, err
	}
	on, err := other.Get("on")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := on.Call(other, d.u.name("end"), c.Argument(0)); err != nil {
		return js.Value{}, err
	}
	push, err := other.Get("push")
	if err != nil {
		return js.Value{}, err
	}
	return push.Call(other, d.u.null())
}

func (d *duplexPair) initOtherSide(c js.FunctionCall) (js.Value, error) {
	cur, err := d.other(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if cur.IsNull() {
		return js.Value{}, c.This.SetPrivate(otherSide, c.Argument(0))
	}
	return js.Value{}, d.assert(false)
}

func loadDuplexPair(r *js.Runtime, module js.Value) error {
	m, err := duplexOf(r)
	if err != nil {
		return err
	}
	d := &duplexPair{r: r, m: m, u: m.u}
	if d.kCallback, err = r.NewSymbol("Callback"); err != nil {
		return err
	}
	kInit, err := r.NewSymbol("InitOtherSide")
	if err != nil {
		return err
	}
	side, err := r.NewScopedConstructor("DuplexSide", d.construct)
	if err != nil {
		return err
	}
	proto, err := side.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(m.proto); err != nil {
		return err
	}
	if err := side.SetPrototype(m.ctor); err != nil {
		return err
	}
	if err := side.DefineDataProperty("length", r.Number(1), false, false, true); err != nil {
		return err
	}
	for _, x := range []struct {
		key    any
		name   string
		length int
		fn     js.Func
	}{
		{kInit, "[kInitOtherSide]", 1, d.initOtherSide},
		{"_read", "_read", 0, d.read},
		{"_write", "_write", 3, d.write},
		{"_final", "_final", 1, d.final},
	} {
		fn, err := r.NewScopedMethod(x.name, x.length, x.fn)
		if err != nil {
			return err
		}
		if err := proto.DefineDataProperty(x.key, fn, true, false, true); err != nil {
			return err
		}
	}
	duplexPair, err := r.NewScopedMethod("duplexPair", 1, func(c js.FunctionCall) (js.Value, error) {
		var sides [2]js.Value
		for i := range sides {
			s, err := r.New(side, c.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			sides[i] = s
		}
		for i := range sides {
			init, err := sides[i].GetKey(kInit)
			if err != nil {
				return js.Value{}, err
			}
			if _, err := init.Call(sides[i], sides[1-i]); err != nil {
				return js.Value{}, err
			}
		}
		return r.NewArray(sides[0], sides[1])
	})
	if err != nil {
		return err
	}
	return module.Set("exports", duplexPair)
}

func init() { builtin.RegisterInternal("internal/streams/duplexpair", loadDuplexPair) }
