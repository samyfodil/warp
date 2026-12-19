package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/agen"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// stream/consumers: node's async functions that read a stream, or any async iterable, to its end:
// blob and text a for await each, arrayBuffer, buffer and json an await of another of them.

// A consumer's fields.
const (
	csArg = agen.MFields + iota // the stream; buffer's Buffer.from
	csAcc                       // blob's chunks; text's string so far
	csDec                       // text's TextDecoder
	csIter
)

const (
	csClosing   = csIter + agen.ItFields
	csFieldsEnd = csClosing + 2
)

const (
	cpNext = 1 + iota
	cpClose
	cpInner // arrayBuffer's await of blob, buffer's of arrayBuffer, json's of text
)

type consumers struct {
	r *js.Runtime
	a *agen.Machines

	kBlob, kText, kArrayBuffer, kBuffer, kJSON int

	blobCtor, decoderCtor, buffer, jsonParse js.Value
	streaming, flush                         js.Value // decode's options: { stream: true }, { stream: false }
}

type consumersKey struct{}

func consumersOf(r *js.Runtime) (*consumers, error) {
	if c, ok := r.Data(consumersKey{}).(*consumers); ok {
		return c, nil
	}
	var c *consumers
	err := r.Unscoped(func() (err error) {
		c, err = newConsumers(r)
		return err
	})
	if err != nil {
		return nil, err
	}
	r.SetData(consumersKey{}, c)
	return c, nil
}

func newConsumers(r *js.Runtime) (*consumers, error) {
	a, err := agen.Of(r)
	if err != nil {
		return nil, err
	}
	c := &consumers{r: r, a: a}
	for _, in := range []struct {
		dst      *js.Value
		id, name string
	}{
		{&c.blobCtor, "internal/blob", "Blob"},
		{&c.decoderCtor, "internal/encoding", "TextDecoder"},
		{&c.buffer, "buffer", "Buffer"},
	} {
		if *in.dst, err = streamRequire(r, in.id, in.name); err != nil {
			return nil, err
		}
	}
	if c.jsonParse, err = primordial(r, "JSONParse"); err != nil {
		return nil, err
	}
	for _, o := range []struct {
		dst    *js.Value
		stream bool
	}{{&c.streaming, true}, {&c.flush, false}} {
		v, err := r.NewObject()
		if err != nil {
			return nil, err
		}
		if err := v.Set("stream", r.Bool(o.stream)); err != nil {
			return nil, err
		}
		*o.dst = v.Keep()
	}
	c.kBlob = a.Register(agen.Kind{Step: c.loopStep})
	c.kText = a.Register(agen.Kind{Step: c.loopStep})
	c.kArrayBuffer = a.Register(agen.Kind{Step: c.innerStep})
	c.kBuffer = a.Register(agen.Kind{Step: c.innerStep})
	c.kJSON = a.Register(agen.Kind{Step: c.innerStep})
	return c, nil
}

func loadConsumers(r *js.Runtime, module js.Value) error {
	c, err := consumersOf(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, f := range []struct {
		name string
		fn   func(js.Value) (js.Value, error)
	}{
		{"arrayBuffer", c.arrayBuffer}, {"blob", c.blob}, {"buffer", c.bufferOf}, {"text", c.text}, {"json", c.json},
	} {
		fn := f.fn
		v, err := goutil.AsyncFunction(r, f.name, 1, func(call js.FunctionCall) (js.Value, error) { return fn(call.Argument(0)) })
		if err != nil {
			return err
		}
		if err := exports.Set(f.name, v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// forAwait starts the for await of blob or text over stream.
func (c *consumers) forAwait(kind int, stream, acc js.Value) (js.Value, error) {
	st, err := c.a.Async(kind, csFieldsEnd-agen.MFields)
	if err != nil {
		return js.Value{}, err
	}
	p := agen.Field(st, agen.MPromise)
	if err := st.SetInternalField(csAcc, acc); err != nil {
		return js.Value{}, err
	}
	if kind == c.kText {
		dec, err := c.r.New(c.decoderCtor)
		if err != nil {
			return p, c.a.EndErr(st, err)
		}
		if err := st.SetInternalField(csDec, dec); err != nil {
			return js.Value{}, err
		}
	}
	if err := c.a.ForAwait(st, csIter, stream, "stream"); err != nil {
		return p, c.a.EndErr(st, err)
	}
	return p, c.next(st)
}

func (c *consumers) next(st js.Value) error {
	if err := c.a.IterNext(st, csIter, js.Value{}, false, cpNext); err != nil {
		return c.a.EndErr(st, err)
	}
	return nil
}

// blob is `async function blob(stream)`: its chunks, in a Blob.
func (c *consumers) blob(stream js.Value) (js.Value, error) {
	chunks, err := c.r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	return c.forAwait(c.kBlob, stream, chunks)
}

// text is `async function text(stream)`: its string chunks and its others decoded as UTF-8, one
// TextDecoder streaming across them.
func (c *consumers) text(stream js.Value) (js.Value, error) {
	empty, err := c.r.ToValue("")
	if err != nil {
		return js.Value{}, err
	}
	return c.forAwait(c.kText, stream, empty)
}

func (c *consumers) loopStep(st js.Value, phase int, ok bool, v js.Value) error {
	a := c.a
	if phase == cpClose {
		return a.End(st, a.Closed(agen.Completion{Type: agen.IntField(st, csClosing), Value: agen.Field(st, csClosing+1)}, ok, v))
	}
	if !ok {
		return a.End(st, agen.Throwing(v))
	}
	done, chunk, err := a.IterResult(v, false)
	if err != nil {
		return a.EndErr(st, err)
	}
	acc := agen.Field(st, csAcc)
	text := agen.IntField(st, agen.MKind) == c.kText
	if done {
		if !text {
			b, err := c.r.New(c.blobCtor, acc)
			if err != nil {
				return a.EndErr(st, err)
			}
			return a.End(st, agen.Normal(b))
		}
		tail, err := c.decode(st, js.Value{}, c.flush)
		if err == nil {
			acc, err = c.r.Concat(acc, tail)
		}
		if err != nil {
			return a.EndErr(st, err)
		}
		return a.End(st, agen.Normal(acc))
	}
	if !text {
		if err := acc.Push(chunk); err != nil {
			return err
		}
		return c.next(st)
	}
	piece := chunk
	if !chunk.IsString() {
		piece, err = c.decode(st, chunk, c.streaming)
	}
	if err == nil {
		acc, err = c.r.Concat(acc, piece)
	}
	if err != nil {
		th, terr := agen.Thrown(err)
		if terr != nil {
			return terr
		}
		return c.close(st, th)
	}
	if err := st.SetInternalField(csAcc, acc); err != nil {
		return err
	}
	return c.next(st)
}

// decode is dec.decode(input, options) on text's decoder.
func (c *consumers) decode(st, input, options js.Value) (js.Value, error) {
	dec := agen.Field(st, csDec)
	fn, err := dec.Get("decode")
	if err != nil {
		return js.Value{}, err
	}
	return c.r.Call(fn, dec, input, options)
}

// close leaves the for await with comp, which then ends the function.
func (c *consumers) close(st js.Value, comp agen.Completion) error {
	if err := st.SetInternalFieldNumber(csClosing, float64(comp.Type)); err != nil {
		return err
	}
	if err := st.SetInternalField(csClosing+1, comp.Value); err != nil {
		return err
	}
	waits, err := c.a.AsyncClose(st, csIter, comp, cpClose)
	if err != nil {
		return c.a.EndErr(st, err)
	}
	if waits {
		return nil
	}
	return c.a.End(st, comp)
}

// awaiting starts an async function of kind whose body awaits inner(stream) first.
func (c *consumers) awaiting(kind int, arg js.Value, inner func(js.Value) (js.Value, error), stream js.Value) (js.Value, error) {
	st, err := c.a.Async(kind, csFieldsEnd-agen.MFields)
	if err != nil {
		return js.Value{}, err
	}
	p := agen.Field(st, agen.MPromise)
	if err := st.SetInternalField(csArg, arg); err != nil {
		return js.Value{}, err
	}
	q, err := inner(stream)
	if err != nil {
		return p, c.a.EndErr(st, err)
	}
	if err := c.a.Await(st, q, cpInner); err != nil {
		return p, c.a.EndErr(st, err)
	}
	return p, nil
}

// arrayBuffer is `async function arrayBuffer(stream)`: the Blob of blob(stream), its arrayBuffer().
func (c *consumers) arrayBuffer(stream js.Value) (js.Value, error) {
	return c.awaiting(c.kArrayBuffer, js.Value{}, c.blob, stream)
}

// bufferOf is `async function buffer(stream)`: Buffer.from(await arrayBuffer(stream)).
func (c *consumers) bufferOf(stream js.Value) (js.Value, error) {
	from, err := c.buffer.Get("from")
	if err != nil {
		return goutil.Settle(c.r, js.Value{}, err)
	}
	return c.awaiting(c.kBuffer, from, c.arrayBuffer, stream)
}

// json is `async function json(stream)`: JSONParse(await text(stream)).
func (c *consumers) json(stream js.Value) (js.Value, error) {
	return c.awaiting(c.kJSON, js.Value{}, c.text, stream)
}

func (c *consumers) innerStep(st js.Value, _ int, ok bool, v js.Value) error {
	a := c.a
	if !ok {
		return a.End(st, agen.Throwing(v))
	}
	var res js.Value
	var err error
	switch agen.IntField(st, agen.MKind) {
	case c.kArrayBuffer:
		var fn js.Value
		if fn, err = v.Get("arrayBuffer"); err == nil {
			res, err = c.r.Call(fn, v)
		}
	case c.kBuffer:
		res, err = c.r.Call(agen.Field(st, csArg), c.buffer, v)
	default:
		res, err = c.r.Call(c.jsonParse, js.Value{}, v)
	}
	if err != nil {
		return a.EndErr(st, err)
	}
	return a.End(st, agen.Normal(res))
}

func init() {
	builtin.RegisterInternal("stream/consumers", loadConsumers)
	builtin.CoreModule("stream/consumers", "stream/consumers")
}
