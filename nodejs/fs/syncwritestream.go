package fs

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

// syncWriteStream is node's lib/internal/fs/sync_write_stream.js: a Writable writing each chunk
// with fs.writeSync, process.stdout's and process.stderr's when they are files. Its writeSync and
// closeSync are fs's when the module loads, as node's destructuring takes them.
type syncWriteStream struct {
	a                              *api
	writable, writeSync, closeSync js.Value
}

func loadSyncWriteStream(r *js.Runtime, module js.Value) error {
	if _, err := require.Require(r, ModuleName); err != nil {
		return err
	}
	a, _ := r.Data(apiKey{}).(*api)
	stream, err := builtin.Require(r, "stream")
	if err != nil {
		return err
	}
	s := &syncWriteStream{a: a}
	for _, f := range []struct {
		dst  *js.Value
		o    js.Value
		name string
	}{{&s.writable, stream, "Writable"}, {&s.closeSync, a.exports, "closeSync"}, {&s.writeSync, a.exports, "writeSync"}} {
		v, err := f.o.Get(f.name)
		if err != nil {
			return err
		}
		*f.dst = v.Keep()
	}
	ctor, err := s.define()
	if err != nil {
		return err
	}
	return module.Set("exports", ctor)
}

// define makes function SyncWriteStream(fd, options) over Writable, its methods assigned as node
// assigns them.
func (s *syncWriteStream) define() (js.Value, error) {
	r := s.a.r
	ctor, err := r.NewScopedConstructor("SyncWriteStream", s.construct)
	if err != nil {
		return js.Value{}, err
	}
	if err := ctor.DefineDataProperty("length", r.Number(2), false, false, true); err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	baseProto, err := s.writable.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(baseProto); err != nil {
		return js.Value{}, err
	}
	if err := ctor.SetPrototype(s.writable); err != nil {
		return js.Value{}, err
	}
	for _, m := range []struct {
		name   string
		length int
		fn     js.Func
	}{{"_write", 3, s.write}, {"_destroy", 2, s.destroy}} {
		fn, err := goutil.ScopedFunction(r, "", m.length, m.fn)
		if err != nil {
			return js.Value{}, err
		}
		if err := proto.Set(m.name, fn); err != nil {
			return js.Value{}, err
		}
	}
	destroy, err := proto.Get("destroy")
	if err != nil {
		return js.Value{}, err
	}
	return ctor, proto.Set("destroySoon", destroy)
}

func (s *syncWriteStream) construct(c js.FunctionCall) (js.Value, error) {
	a, this := s.a, c.This
	opts, err := a.options("autoDestroy", true)()
	if err != nil {
		return js.Value{}, err
	}
	if _, err := s.writable.Call(this, opts); err != nil {
		return js.Value{}, err
	}
	options := c.Argument(1)
	if !options.ToBoolean() {
		options = a.emptyObject
	}
	if err := this.Set("fd", c.Argument(0)); err != nil {
		return js.Value{}, err
	}
	if err := this.Set("readable", false); err != nil {
		return js.Value{}, err
	}
	autoClose, err := options.Get("autoClose")
	if err != nil {
		return js.Value{}, err
	}
	if autoClose.IsUndefined() {
		autoClose = a.val(true)
	}
	return js.Value{}, this.Set("autoClose", autoClose)
}

// write is _write: writeSync(this.fd, chunk, 0, chunk.length), what it throws going to cb.
func (s *syncWriteStream) write(c js.FunctionCall) (js.Value, error) {
	chunk, cb := c.Argument(0), c.Argument(2)
	err := func() error {
		fd, err := c.This.Get("fd")
		if err != nil {
			return err
		}
		n, err := chunk.Get("length")
		if err != nil {
			return err
		}
		_, err = s.writeSync.Call(js.Value{}, fd, chunk, s.a.val(0), n)
		return err
	}()
	if err != nil {
		v, ok := caught(err)
		if !ok {
			return js.Value{}, err
		}
		_, err := cb.Call(js.Value{}, v)
		return js.Value{}, err
	}
	_, err = cb.Call(js.Value{})
	return js.Value{}, err
}

// destroy is _destroy: the descriptor closed once, when autoClose says so.
func (s *syncWriteStream) destroy(c js.FunctionCall) (js.Value, error) {
	this, err0, cb := c.This, c.Argument(0), c.Argument(1)
	fd, err := this.Get("fd")
	if err != nil {
		return js.Value{}, err
	}
	if fd.IsNull() {
		return cb.Call(js.Value{}, err0)
	}
	autoClose, err := this.Get("autoClose")
	if err != nil {
		return js.Value{}, err
	}
	if autoClose.ToBoolean() {
		if fd, err = this.Get("fd"); err != nil {
			return js.Value{}, err
		}
		if _, err := s.closeSync.Call(js.Value{}, fd); err != nil {
			return js.Value{}, err
		}
	}
	if err := this.Set("fd", s.a.null()); err != nil {
		return js.Value{}, err
	}
	_, err = cb.Call(js.Value{}, err0)
	return js.Value{}, err
}

// loadInternals makes node's internal module id the object fs's internals hold under key: what
// node's lib files take from internal/fs/utils and internal/fs/promises.
func loadInternals(key string) func(r *js.Runtime, module js.Value) error {
	return func(r *js.Runtime, module js.Value) error {
		if _, err := require.Require(r, ModuleName); err != nil { // the module makes them as it loads
			return err
		}
		v, _ := r.Data(internalsKey{}).(js.Value)
		exports, err := v.Get(key)
		if err != nil {
			return err
		}
		return module.Set("exports", exports)
	}
}
