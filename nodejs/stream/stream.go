package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// streamRequire is require(id)[path[0]][path[1]]...
func streamRequire(r *js.Runtime, id string, path ...string) (js.Value, error) {
	v, err := builtin.Require(r, id)
	for _, name := range path {
		if err != nil {
			return js.Value{}, err
		}
		v, err = v.Get(name)
	}
	return v.Keep(), err
}

// operatorMethod defines key on Readable.prototype as lib/stream.js does: a function named and
// sized like op that refuses `new` and calls op on its receiver; wrap, when not nil, is applied to
// the result.
func operatorMethod(r *js.Runtime, proto, op js.Value, key string, illegal js.Value, wrap func(js.Value) (js.Value, error)) error {
	fn, err := r.NewScopedConstructor("fn", func(c js.FunctionCall) (js.Value, error) {
		if !c.NewTarget.IsUndefined() {
			e, err := r.New(illegal)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, r.Throw(e)
		}
		res, err := op.Call(c.This, c.Arguments...)
		if err != nil || wrap == nil {
			return res, err
		}
		return wrap(res)
	})
	if err != nil {
		return err
	}
	name, err := op.Get("name")
	if err != nil {
		return err
	}
	length, err := op.Get("length")
	if err != nil {
		return err
	}
	if err := fn.DefineDataProperty("name", name, false, false, true); err != nil {
		return err
	}
	if err := fn.DefineDataProperty("length", length, false, false, true); err != nil {
		return err
	}
	return proto.DefineDataProperty(key, fn, true, false, true)
}

// streamMember is one property of the stream module: require(id)[path...].
type streamMember struct {
	name, id string
	path     []string
}

// loadStream is node's lib/stream.js.
func loadStream(r *js.Runtime, module js.Value) error {
	m, err := readableOf(r)
	if err != nil {
		return err
	}
	Stream, err := streamRequire(r, "internal/streams/legacy", "Stream")
	if err != nil {
		return err
	}
	if err := module.Set("exports", Stream); err != nil {
		return err
	}
	set := func(members ...streamMember) error {
		for _, x := range members {
			v, err := streamRequire(r, x.id, x.path...)
			if err != nil {
				return err
			}
			if err := Stream.Set(x.name, v); err != nil {
				return err
			}
		}
		return nil
	}
	utils := func(name string) streamMember { return streamMember{name, "internal/streams/utils", []string{name}} }
	if err := set(utils("isDestroyed"), utils("isDisturbed"), utils("isErrored"), utils("isReadable"), utils("isWritable"),
		streamMember{"Readable", "internal/streams/readable", nil}); err != nil {
		return err
	}

	illegal, err := streamRequire(r, "internal/errors", "codes", "ERR_ILLEGAL_CONSTRUCTOR")
	if err != nil {
		return err
	}
	readableFrom := func(v js.Value) (js.Value, error) {
		readable, err := Stream.Get("Readable")
		if err != nil {
			return js.Value{}, err
		}
		from, err := readable.Get("from")
		if err != nil {
			return js.Value{}, err
		}
		return from.Call(readable, v)
	}
	for _, ops := range []struct {
		name string
		wrap func(js.Value) (js.Value, error)
	}{{"streamReturningOperators", readableFrom}, {"promiseReturningOperators", nil}} {
		set, err := streamRequire(r, "internal/streams/operators", ops.name)
		if err != nil {
			return err
		}
		keys, err := set.Keys()
		if err != nil {
			return err
		}
		for _, key := range keys {
			op, err := set.Get(key)
			if err != nil {
				return err
			}
			if err := operatorMethod(r, m.proto, op.Keep(), key, illegal, ops.wrap); err != nil {
				return err
			}
		}
	}

	if err := set(
		streamMember{"Writable", "internal/streams/writable", nil},
		streamMember{"Duplex", "internal/streams/duplex", nil},
		streamMember{"Transform", "internal/streams/transform", nil},
		streamMember{"PassThrough", "internal/streams/passthrough", nil},
		streamMember{"duplexPair", "internal/streams/duplexpair", nil},
		streamMember{"pipeline", "internal/streams/pipeline", []string{"pipeline"}},
		streamMember{"addAbortSignal", "internal/streams/add-abort-signal", []string{"addAbortSignal"}},
		streamMember{"finished", "internal/streams/end-of-stream", nil},
		streamMember{"destroy", "internal/streams/destroy", []string{"destroyer"}},
		streamMember{"compose", "internal/streams/compose", nil},
		streamMember{"setDefaultHighWaterMark", "internal/streams/state", []string{"setDefaultHighWaterMark"}},
		streamMember{"getDefaultHighWaterMark", "internal/streams/state", []string{"getDefaultHighWaterMark"}},
	); err != nil {
		return err
	}

	promises, err := streamRequire(r, "stream/promises")
	if err != nil {
		return err
	}
	getPromises, err := r.NewScopedMethod("get", 0, func(js.FunctionCall) (js.Value, error) { return promises, nil })
	if err != nil {
		return err
	}
	if err := Stream.DefineAccessorProperty("promises", getPromises, js.Value{}, true, true); err != nil {
		return err
	}
	promisify, err := streamRequire(r, "internal/util", "promisify", "custom")
	if err != nil {
		return err
	}
	for _, x := range []struct{ target, name string }{{"pipeline", "pipeline"}, {"finished", "finished"}} {
		name := x.name
		target, err := Stream.Get(x.target)
		if err != nil {
			return err
		}
		get, err := r.NewScopedMethod("get", 0, func(js.FunctionCall) (js.Value, error) { return promises.Get(name) })
		if err != nil {
			return err
		}
		if err := target.DefineAccessorProperty(promisify, get, js.Value{}, true, false); err != nil {
			return err
		}
	}

	if err := Stream.Set("Stream", Stream); err != nil {
		return err
	}
	if err := set(
		streamMember{"_isArrayBufferView", "internal/util/types", []string{"isArrayBufferView"}},
		streamMember{"_isUint8Array", "internal/util/types", []string{"isUint8Array"}},
	); err != nil {
		return err
	}
	fastBuffer, err := streamRequire(r, "internal/buffer", "FastBuffer")
	if err != nil {
		return err
	}
	toBuffer, err := goutil.ScopedFunction(r, "_uint8ArrayToBuffer", 1, func(c js.FunctionCall) (js.Value, error) {
		chunk := c.Argument(0)
		var args [3]js.Value
		for i, name := range []string{"buffer", "byteOffset", "byteLength"} {
			v, err := chunk.Get(name)
			if err != nil {
				return js.Value{}, err
			}
			args[i] = v
		}
		return r.New(fastBuffer, args[:]...)
	})
	if err != nil {
		return err
	}
	return Stream.Set("_uint8ArrayToBuffer", toBuffer)
}

// loadPromises is node's lib/stream/promises.js.
func loadPromises(r *js.Runtime, module js.Value) error {
	u, err := utilsOf(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := module.Set("exports", exports); err != nil {
		return err
	}
	isStreamLike := func(v js.Value) (bool, error) {
		u.err = nil
		defer func() { u.err = nil }()
		if u.isNode(v) || u.err != nil {
			return true, u.err
		}
		iterable, err := u.isIterable(v, js.Value{})
		if iterable || err != nil {
			return true, err
		}
		web := u.isWebStream(v)
		return web, u.err
	}
	pl, err := pipelineOf(r)
	if err != nil {
		return err
	}
	finished, err := streamRequire(r, "internal/streams/end-of-stream", "finished")
	if err != nil {
		return err
	}
	if _, err := builtin.Require(r, "stream"); err != nil {
		return err
	}
	promise, err := primordial(r, "Promise")
	if err != nil {
		return err
	}
	settle, err := r.NewFunctionTemplate("", 2, func(c js.FunctionCall) (js.Value, error) {
		resolve, reject := at0(c.Data, 0), at0(c.Data, 1)
		if e := c.Argument(0); e.ToBoolean() {
			return reject.Call(js.Value{}, e)
		}
		return resolve.Call(js.Value{}, c.Argument(1))
	})
	if err != nil {
		return err
	}
	executor, err := r.NewFunctionTemplate("", 2, func(e js.FunctionCall) (js.Value, error) {
		streams := e.Data
		n, err := streams.Length()
		if err != nil {
			return js.Value{}, err
		}
		var signal, end js.Value
		if n > 0 {
			last, err := streams.GetIndex(n - 1)
			if err != nil {
				return js.Value{}, err
			}
			if last.ToBoolean() && last.IsObject() && !last.IsFunction() {
				like, err := isStreamLike(last)
				if err != nil {
					return js.Value{}, err
				}
				if !like {
					if err := streams.Set("length", n-1); err != nil {
						return js.Value{}, err
					}
					if signal, err = last.Get("signal"); err != nil {
						return js.Value{}, err
					}
					if end, err = last.Get("end"); err != nil {
						return js.Value{}, err
					}
				}
			}
		}
		data, err := r.NewArray(e.Argument(0), e.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		done, err := settle.New(data)
		if err != nil {
			return js.Value{}, err
		}
		opts, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := opts.Set("signal", signal); err != nil {
			return js.Value{}, err
		}
		if err := opts.Set("end", end); err != nil {
			return js.Value{}, err
		}
		_, err = pl.impl(stages{arr: streams}, done, opts, false)
		return js.Value{}, err
	})
	if err != nil {
		return err
	}
	pipeline, err := goutil.ScopedFunction(r, "pipeline", 0, func(c js.FunctionCall) (js.Value, error) {
		streams, err := r.NewArray(c.Arguments...)
		if err != nil {
			return js.Value{}, err
		}
		fn, err := executor.New(streams)
		if err != nil {
			return js.Value{}, err
		}
		return r.New(promise, fn)
	})
	if err != nil {
		return err
	}
	if err := exports.Set("finished", finished); err != nil {
		return err
	}
	return exports.Set("pipeline", pipeline)
}

// primordial is node's primordials[name], kept: user code cannot replace it.
func primordial(r *js.Runtime, name string) (js.Value, error) {
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	v, err := prim.Get(name)
	return v.Keep(), err
}

func init() {
	builtin.RegisterInternal("stream", loadStream)
	builtin.RegisterInternal("stream/promises", loadPromises)
}
