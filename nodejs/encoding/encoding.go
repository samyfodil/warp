// Package encoding is the Encoding Standard's interfaces as node has them: TextEncoder, TextDecoder
// (every WHATWG encoding node's ICU knows), TextEncoderStream and TextDecoderStream, with node's
// error codes and inspection.
package encoding

import (
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/textcodec"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	"github.com/samyfodil/warp/nodejs/require"
	"github.com/samyfodil/warp/nodejs/webstreams"
)

// decoder is a TextDecoder's (or TextDecoderStream's) Go data.
type decoder struct {
	name             string
	fatal, ignoreBOM bool
	dec              textcodec.Decoder
	streamed         bool // the decoder has decoded a piece of a stream (node's fast paths are off for good)
}

func (*decoder) LibObject() {}

// encoderStream is a TextEncoderStream's Go data: a lead surrogate a chunk ended with.
type encoderStream struct {
	pendingHigh []byte
}

func (*encoderStream) LibObject() {}

var (
	streamTransform = js.NewPrivate("encoding.transform")
	// encoderBrand is a TextEncoder's brand, its first own entry (FastEncodeInto reads it there).
	encoderBrand = js.NewPrivate("encoding.encoder")
)

type state struct {
	r                                    *js.Runtime
	encoderClass, decoderClass           *webidl.Class
	encoderStreamClass, decoderStreamCls *webidl.Class
	uint8Array                           js.Value
	fns                                  map[string]js.Value
	fatalKey, ignoreBOMKey               js.PropKey
}

type stateKey struct{}

func get(r *js.Runtime) (*state, error) {
	if s, ok := r.Data(stateKey{}).(*state); ok {
		return s, nil
	}
	s := &state{r: r, fns: map[string]js.Value{}}
	r.SetData(stateKey{}, s)
	if err := r.Unscoped(s.init); err != nil {
		r.SetData(stateKey{}, nil)
		return nil, err
	}
	return s, nil
}

func (s *state) bytesValue(b []byte) (js.Value, error) {
	ab, err := s.r.NewArrayBuffer(b)
	if err != nil {
		return js.Value{}, err
	}
	return s.r.New(s.uint8Array, ab)
}

// encodeInto writes as much of str's UTF-8 as fits whole in buf, each lone surrogate U+FFFD, and
// returns the UTF-16 units read and the bytes written.
func encodeInto(str string, buf []byte) (read, written int) {
	for i := 0; i < len(str); {
		c, n := wtf8.DecodeRuneInString(str[i:])
		units := 1
		if c >= 0x10000 {
			units = 2
		}
		if c >= 0xD800 && c <= 0xDFFF {
			c = utf8.RuneError
		}
		size := utf8.RuneLen(c)
		if written+size > len(buf) {
			break
		}
		utf8.EncodeRune(buf[written:], c)
		written += size
		read += units
		i += n
	}
	return read, written
}

// encodeUTF8 is a USVString's UTF-8: each lone surrogate U+FFFD.
func encodeUTF8(str string) []byte { return []byte(webidl.ToWellFormed(str)) }

// newDecoder reads a decoder's label and options, as node's TextDecoder constructor does.
func (s *state) newDecoder(c js.RawCall, label, opts js.Raw) (*decoder, error) {
	r := s.r
	l := "utf-8"
	if !label.IsUndefined() {
		str, err := c.ToString(label)
		if err != nil {
			return nil, err
		}
		l = str
	}
	if !opts.IsNullish() && !opts.IsObject() {
		return nil, webidl.InvalidArgType(r, "options", "of type object", c.Lend(opts))
	}
	name, ok := textcodec.Lookup(l)
	if !ok {
		return nil, webidl.Coded(r, "RangeError", "ERR_ENCODING_NOT_SUPPORTED", "The \"%s\" encoding is not supported", l)
	}
	d := &decoder{name: name}
	if !opts.IsNullish() {
		f, err := c.Get(opts, s.fatalKey)
		if err != nil {
			return nil, err
		}
		b, err := c.Get(opts, s.ignoreBOMKey)
		if err != nil {
			return nil, err
		}
		d.fatal, d.ignoreBOM = c.ToBoolean(f), c.ToBoolean(b)
	}
	d.dec = textcodec.NewDecoder(name, d.fatal, d.ignoreBOM)
	return d, nil
}

// decode decodes bytes, stream telling whether more follow. Like node, a windows-1252 decoder not in
// a stream takes each byte for the code point of the same number (node's latin1 fast path).
func (s *state) decode(d *decoder, b []byte, stream bool) (js.Value, error) {
	str, err := s.decodeString(d, b, stream)
	if err != nil {
		return js.Value{}, err
	}
	return s.r.ToValue(str)
}

// decodeStream reads decode's options as node does. A UTF-8 or windows-1252 decoder never streamed
// is on its fast path: it reads options?.stream and checks nothing else. Off it, options must be an
// object or null, null meaning a call that does not flush, and options.stream is read (again, by a
// decoder whose stream option just took it off its fast path).
func decodeStream(call js.RawCall, d *decoder, opts js.Raw, key js.PropKey) (bool, error) {
	if !d.streamed && (d.name == "utf-8" || d.name == "windows-1252") {
		if opts.IsNullish() {
			return false, nil
		}
		v, err := call.Get(opts, key)
		if err != nil || !call.ToBoolean(v) {
			return false, err
		}
		d.streamed = true
	}
	switch {
	case opts.IsUndefined():
		return false, nil
	case opts.IsNullish():
		return true, nil
	case !opts.IsObject():
		v, err := call.Value(opts)
		if err != nil {
			return false, err
		}
		return false, webidl.InvalidArgType(call.Runtime(), "options", "of type object", v)
	}
	v, err := call.Get(opts, key)
	if err != nil {
		return false, err
	}
	return call.ToBoolean(v), nil
}

func (s *state) decodeString(d *decoder, b []byte, stream bool) (string, error) {
	d.streamed = d.streamed || stream
	if d.name == "windows-1252" && !d.streamed {
		rs := make([]rune, len(b))
		for i, c := range b {
			rs[i] = rune(c)
		}
		return string(rs), nil
	}
	str, ok := d.dec.Decode(b, !stream)
	if !ok {
		return "", s.decodeFailed(d)
	}
	return str, nil
}

// notInput is decode's error for input that is no BufferSource, worded by whichever of node's decodes
// gets it: decodeUTF8 and decodeLatin1 on their fast paths, the ICU converter's otherwise.
func (s *state) notInput(d *decoder) error {
	msg := "The \"input\" argument must be an instance of SharedArrayBuffer, ArrayBuffer or ArrayBufferView."
	if !d.streamed {
		switch d.name {
		case "utf-8":
			msg = "The \"list\" argument must be an instance of SharedArrayBuffer, ArrayBuffer or ArrayBufferView."
		case "windows-1252":
			msg = "The \"input\" argument must be an instance of ArrayBuffer, SharedArrayBuffer, or ArrayBufferView."
		}
	}
	return webidl.Coded(s.r, "TypeError", "ERR_INVALID_ARG_TYPE", msg)
}

// decodeFailed is the error of ill-formed input to fatal decoder d, which starts over.
func (s *state) decodeFailed(d *decoder) error {
	d.dec = textcodec.NewDecoder(d.name, d.fatal, d.ignoreBOM)
	return webidl.Coded(s.r, "TypeError", "ERR_ENCODING_INVALID_ENCODED_DATA", "The encoded data was not valid for encoding %s", d.name)
}

func (s *state) init() error {
	r := s.r
	var err error
	if s.uint8Array, err = r.Get("Uint8Array"); err != nil {
		return err
	}
	fns := map[string]js.Func{
		"encodeChunk": s.encodeChunk,
		"encodeFlush": s.encodeFlush,
		"decodeChunk": s.decodeChunk,
		"decodeFlush": s.decodeFlush,
	}
	for name, f := range fns {
		v, err := r.NewScopedFunction(name, f)
		if err != nil {
			return err
		}
		s.fns[name] = v
	}
	for _, def := range []func() error{s.defineEncoder, s.defineDecoder, s.defineStreams} {
		if err := def(); err != nil {
			return err
		}
	}
	return nil
}

func (s *state) defineEncoder() error {
	r := s.r
	var err error
	if s.encoderClass, err = webidl.NewScopedClass(r, "TextEncoder", 0, func(call js.FunctionCall) (any, error) {
		return nil, call.This.SetPrivate(encoderBrand, r.Number(1))
	}, webidl.TagLater); err != nil {
		return err
	}
	this := func(call js.FunctionCall) error {
		if !call.This.HasPrivate(encoderBrand) {
			return webidl.Coded(r, "TypeError", "ERR_INVALID_THIS", "Value of \"this\" must be of type TextEncoder")
		}
		return nil
	}
	c := s.encoderClass
	if err := c.Attribute("encoding", func(call js.FunctionCall) (js.Value, error) {
		if err := this(call); err != nil {
			return js.Value{}, err
		}
		return r.ToValue("utf-8")
	}, nil); err != nil {
		return err
	}
	if err := c.RawMethod("encode", 0, func(call js.RawCall) (js.Raw, error) {
		if !call.HasPrivate(call.This(), encoderBrand) {
			return js.Raw{}, webidl.Coded(r, "TypeError", "ERR_INVALID_THIS", "Value of \"this\" must be of type TextEncoder")
		}
		in := call.Arg(0)
		if in.IsString() {
			// node's EncodeUtf8String: the string's UTF-8 written straight into the new array.
			n, err := call.UTF8Length(in)
			if err != nil {
				return js.Raw{}, err
			}
			u8, err := call.NewUint8Array(n)
			if err != nil {
				return js.Raw{}, err
			}
			b, _ := call.Bytes(u8)
			_, err = call.WriteUTF8(b, in)
			return u8, err
		}
		str := ""
		if !in.IsUndefined() {
			var err error
			if str, err = call.ToString(in); err != nil {
				return js.Raw{}, err
			}
		}
		b := encodeUTF8(str)
		u8, err := call.NewUint8Array(len(b))
		if err != nil {
			return js.Raw{}, err
		}
		dst, _ := call.Bytes(u8)
		copy(dst, b)
		return u8, nil
	}); err != nil {
		return err
	}
	readKey, err := r.PropKey("read")
	if err != nil {
		return err
	}
	writtenKey, err := r.PropKey("written")
	if err != nil {
		return err
	}
	if err := c.RawMethod("encodeInto", 2, func(call js.RawCall) (js.Raw, error) {
		if !call.HasPrivate(call.This(), encoderBrand) {
			return js.Raw{}, webidl.Coded(r, "TypeError", "ERR_INVALID_THIS", "Value of \"this\" must be of type TextEncoder")
		}
		src := call.Arg(0)
		if !src.IsString() {
			return js.Raw{}, webidl.InvalidArgType(r, "src", "of type string", call.Lend(src))
		}
		str, err := call.ToString(src)
		if err != nil {
			return js.Raw{}, err
		}
		dest := call.Arg(1)
		if call.TypedArrayName(dest) != "Uint8Array" {
			return js.Raw{}, webidl.InvalidArgType(r, "dest", "an instance of Uint8Array", call.Lend(dest))
		}
		buf, _ := call.Bytes(dest)
		read, written := encodeInto(str, buf)
		o, err := call.NewObject()
		if err != nil {
			return js.Raw{}, err
		}
		if err := call.Set(o, readKey, js.NumberRaw(float64(read))); err != nil {
			return js.Raw{}, err
		}
		return o, call.Set(o, writtenKey, js.NumberRaw(float64(written)))
	}); err != nil {
		return err
	}
	for _, fp := range []struct {
		name string
		fp   js.FastPath
		keys []string
	}{{"encode", js.FastEncode, nil}, {"encodeInto", js.FastEncodeInto, []string{"read", "written"}}} {
		fn, err := c.Proto.Get(fp.name)
		if err != nil {
			return err
		}
		if err := r.SetFastPath(fn, fp.fp, js.FastPathData{Brand: encoderBrand, Keys: fp.keys}); err != nil {
			return err
		}
	}
	err = webidl.DefineInspect(r, c.Proto, webidl.InspectBare, func(this js.Value) (string, js.Value, error) {
		if !this.HasPrivate(encoderBrand) {
			return "", js.Value{}, nil
		}
		o, err := r.NewObject()
		if err != nil {
			return "", js.Value{}, err
		}
		return "TextEncoder", o, o.Set("encoding", "utf-8")
	})
	if err != nil {
		return err
	}
	return c.Tag()
}

func (s *state) defineDecoder() error {
	r := s.r
	var err error
	if s.fatalKey, err = r.PropKey("fatal"); err != nil {
		return err
	}
	if s.ignoreBOMKey, err = r.PropKey("ignoreBOM"); err != nil {
		return err
	}
	if s.decoderClass, err = webidl.NewRawClass(r, "TextDecoder", 0, func(c js.RawCall) (any, error) {
		return s.newDecoder(c, c.Arg(0), c.Arg(1))
	}, webidl.TagLater); err != nil {
		return err
	}
	this := func(call js.FunctionCall) (*decoder, error) {
		d, ok := webidl.Data[*decoder](r, call.This)
		if !ok {
			return nil, webidl.Coded(r, "TypeError", "ERR_INVALID_THIS", "Value of \"this\" must be of type TextDecoder")
		}
		return d, nil
	}
	c := s.decoderClass
	streamKey, err := r.PropKey("stream")
	if err != nil {
		return err
	}
	if err := c.RawMethod("decode", 0, func(call js.RawCall) (js.Raw, error) {
		d, ok := webidl.RawData[*decoder](call, call.This())
		if !ok {
			return js.Raw{}, webidl.Coded(r, "TypeError", "ERR_INVALID_THIS", "Value of \"this\" must be of type TextDecoder")
		}
		stream, err := decodeStream(call, d, call.Arg(1), streamKey)
		if err != nil {
			return js.Raw{}, err
		}
		var b []byte
		if in := call.Arg(0); !in.IsUndefined() {
			bytes, ok := webidl.RawBufferSourceBytes(call, in)
			if !ok {
				return js.Raw{}, s.notInput(d)
			}
			b = bytes
		}
		// A UTF-8 decode is UTF-8 bytes, b's own when they are well-formed, which the string copies.
		if bd, ok := d.dec.(textcodec.BytesDecoder); ok && d.name == "utf-8" {
			d.streamed = d.streamed || stream
			out, ok := bd.DecodeBytes(b, !stream)
			if !ok {
				return js.Raw{}, s.decodeFailed(d)
			}
			return call.StringFromUTF8(out)
		}
		str, err := s.decodeString(d, b, stream)
		if err != nil {
			return js.Raw{}, err
		}
		return call.String(str)
	}); err != nil {
		return err
	}
	if err := c.Attribute("encoding", func(call js.FunctionCall) (js.Value, error) {
		d, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(d.name)
	}, nil); err != nil {
		return err
	}
	if err := c.Attribute("fatal", func(call js.FunctionCall) (js.Value, error) {
		d, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(d.fatal)
	}, nil); err != nil {
		return err
	}
	if err := c.Attribute("ignoreBOM", func(call js.FunctionCall) (js.Value, error) {
		d, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(d.ignoreBOM)
	}, nil); err != nil {
		return err
	}
	err = webidl.DefineInspect(r, c.Proto, webidl.InspectAsGiven, func(this js.Value) (string, js.Value, error) {
		d, ok := webidl.Data[*decoder](r, this)
		if !ok {
			return "", js.Value{}, nil
		}
		o, err := r.NewObject()
		if err != nil {
			return "", js.Value{}, err
		}
		for _, kv := range []struct {
			k string
			v any
		}{{"encoding", d.name}, {"fatal", d.fatal}, {"ignoreBOM", d.ignoreBOM}} {
			if err := o.Set(kv.k, kv.v); err != nil {
				return "", js.Value{}, err
			}
		}
		return "TextDecoder", o, nil
	})
	if err != nil {
		return err
	}
	return c.Tag()
}

// ── streams ─────────────────────────────────────────────────────────────────────────────────────

// encodeChunk(stream, chunk, controller) is TextEncoderStream's transform: the chunk's UTF-8, a
// surrogate pair split across chunks kept whole.
func (s *state) encodeChunk(call js.FunctionCall) (js.Value, error) {
	r := s.r
	es, _ := webidl.Data[*encoderStream](r, call.Argument(0))
	str, err := call.Argument(1).ToString()
	if err != nil {
		return js.Value{}, err
	}
	src := append(es.pendingHigh, str...)
	es.pendingHigh = nil
	if wtf8.EndsWithHighSurrogate(string(src)) {
		es.pendingHigh = append([]byte(nil), src[len(src)-3:]...)
		src = src[:len(src)-3]
	}
	joined := wtf8.Canonicalize(string(src))
	if joined == "" {
		return js.Value{}, nil
	}
	chunk, err := s.bytesValue(encodeUTF8(joined))
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, webstreams.TransformEnqueue(r, call.Argument(2), chunk)
}

// encodeFlush(stream, controller): a lead surrogate left at the end is U+FFFD.
func (s *state) encodeFlush(call js.FunctionCall) (js.Value, error) {
	es, _ := webidl.Data[*encoderStream](s.r, call.Argument(0))
	if es.pendingHigh == nil {
		return js.Value{}, nil
	}
	es.pendingHigh = nil
	chunk, err := s.bytesValue([]byte{0xEF, 0xBF, 0xBD})
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, webstreams.TransformEnqueue(s.r, call.Argument(1), chunk)
}

// decodeChunk(stream, chunk, controller) is TextDecoderStream's transform.
func (s *state) decodeChunk(call js.FunctionCall) (js.Value, error) {
	r := s.r
	d, _ := webidl.Data[*decoder](r, call.Argument(0))
	chunk := call.Argument(1)
	b, ok := webidl.BufferSourceBytes(r, chunk)
	if !ok {
		d.streamed = true
		return js.Value{}, s.notInput(d)
	}
	v, err := s.decode(d, b, true)
	if err != nil {
		return js.Value{}, err
	}
	if v.EqualsString("") {
		return js.Value{}, nil
	}
	return js.Value{}, webstreams.TransformEnqueue(r, call.Argument(2), v)
}

// decodeFlush(stream, controller): what the decoder holds back, decoded as the end.
func (s *state) decodeFlush(call js.FunctionCall) (js.Value, error) {
	d, _ := webidl.Data[*decoder](s.r, call.Argument(0))
	v, err := s.decode(d, nil, false)
	if err != nil {
		return js.Value{}, err
	}
	if v.EqualsString("") {
		return js.Value{}, nil
	}
	return js.Value{}, webstreams.TransformEnqueue(s.r, call.Argument(1), v)
}

func (s *state) transformFor(obj js.Value, chunkFn, flushFn string) error {
	r := s.r
	transform, err := r.Bind(s.fns[chunkFn], 2, obj)
	if err != nil {
		return err
	}
	flush, err := r.Bind(s.fns[flushFn], 1, obj)
	if err != nil {
		return err
	}
	ts, err := webstreams.NewTransform(r, transform, flush)
	if err != nil {
		return err
	}
	return obj.SetPrivate(streamTransform, ts)
}

func (s *state) defineStreams() error {
	r := s.r
	var err error
	if s.encoderStreamClass, err = webidl.NewScopedClass(r, "TextEncoderStream", 0, func(call js.FunctionCall) (any, error) {
		if err := r.SetHostData(call.This, &encoderStream{}); err != nil {
			return nil, err
		}
		return nil, s.transformFor(call.This, "encodeChunk", "encodeFlush")
	}); err != nil {
		return err
	}
	if s.decoderStreamCls, err = webidl.NewRawClass(r, "TextDecoderStream", 0, func(c js.RawCall) (any, error) {
		d, err := s.newDecoder(c, c.Arg(0), c.Arg(1))
		if err != nil {
			return nil, err
		}
		this := c.Lend(c.This())
		if err := r.SetHostData(this, d); err != nil {
			return nil, err
		}
		return nil, s.transformFor(this, "decodeChunk", "decodeFlush")
	}); err != nil {
		return err
	}
	sides := func(iface string, check func(js.Value) bool) func(side int) js.Func {
		return func(side int) js.Func {
			return func(call js.FunctionCall) (js.Value, error) {
				if !check(call.This) {
					return js.Value{}, webidl.Coded(r, "TypeError", "ERR_INVALID_THIS", "Value of \"this\" must be of type %s", iface)
				}
				ts, err := call.This.GetPrivate(streamTransform)
				if err != nil {
					return js.Value{}, err
				}
				readable, writable := webstreams.TransformSides(r, ts)
				if side == 0 {
					return readable, nil
				}
				return writable, nil
			}
		}
	}
	isEnc := func(v js.Value) bool { _, ok := webidl.Data[*encoderStream](r, v); return ok }
	isDec := func(v js.Value) bool { _, ok := webidl.Data[*decoder](r, v); return ok && s.isDecoderStream(v) }
	encSide, decSide := sides("TextEncoderStream", isEnc), sides("TextDecoderStream", isDec)
	if err := s.encoderStreamClass.Attribute("encoding", func(call js.FunctionCall) (js.Value, error) {
		if !isEnc(call.This) {
			return js.Value{}, webidl.Coded(r, "TypeError", "ERR_INVALID_THIS", "Value of \"this\" must be of type TextEncoderStream")
		}
		return r.ToValue("utf-8")
	}, nil); err != nil {
		return err
	}
	for i, name := range []string{"readable", "writable"} {
		if err := s.encoderStreamClass.Attribute(name, encSide(i), nil); err != nil {
			return err
		}
	}
	decAttr := func(name string, f func(d *decoder) any) error {
		return s.decoderStreamCls.Attribute(name, func(call js.FunctionCall) (js.Value, error) {
			if !isDec(call.This) {
				return js.Value{}, webidl.Coded(r, "TypeError", "ERR_INVALID_THIS", "Value of \"this\" must be of type TextDecoderStream")
			}
			d, _ := webidl.Data[*decoder](r, call.This)
			return r.ToValue(f(d))
		}, nil)
	}
	if err := decAttr("encoding", func(d *decoder) any { return d.name }); err != nil {
		return err
	}
	if err := decAttr("fatal", func(d *decoder) any { return d.fatal }); err != nil {
		return err
	}
	if err := decAttr("ignoreBOM", func(d *decoder) any { return d.ignoreBOM }); err != nil {
		return err
	}
	for i, name := range []string{"readable", "writable"} {
		if err := s.decoderStreamCls.Attribute(name, decSide(i), nil); err != nil {
			return err
		}
	}
	streamFields := func(this js.Value, kv ...any) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for i := 0; i+1 < len(kv); i += 2 {
			if err := o.Set(kv[i].(string), kv[i+1]); err != nil {
				return js.Value{}, err
			}
		}
		ts, err := this.GetPrivate(streamTransform)
		if err != nil {
			return js.Value{}, err
		}
		readable, writable := webstreams.TransformSides(r, ts)
		if err := o.Set("readable", readable); err != nil {
			return js.Value{}, err
		}
		return o, o.Set("writable", writable)
	}
	if err := webidl.DefineInspect(r, s.encoderStreamClass.Proto, webidl.InspectStream, func(this js.Value) (string, js.Value, error) {
		if !isEnc(this) {
			return "", js.Value{}, nil
		}
		o, err := streamFields(this, "encoding", "utf-8")
		return "TextEncoderStream", o, err
	}); err != nil {
		return err
	}
	return webidl.DefineInspect(r, s.decoderStreamCls.Proto, webidl.InspectStream, func(this js.Value) (string, js.Value, error) {
		if !isDec(this) {
			return "", js.Value{}, nil
		}
		d, _ := webidl.Data[*decoder](r, this)
		o, err := streamFields(this, "encoding", d.name, "fatal", d.fatal, "ignoreBOM", d.ignoreBOM)
		return "TextDecoderStream", o, err
	})
}

// isDecoderStream tells a TextDecoderStream from a TextDecoder (both carry a decoder).
func (s *state) isDecoderStream(v js.Value) bool { return v.HasPrivate(streamTransform) }

// ── wiring ──────────────────────────────────────────────────────────────────────────────────────

// Exports are the four interfaces by name.
func Exports(r *js.Runtime) (js.Value, error) {
	s, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range []*webidl.Class{s.encoderClass, s.decoderClass, s.encoderStreamClass, s.decoderStreamCls} {
		if err := o.Set(c.Name, c.Ctor); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func init() {
	for _, name := range []string{"TextEncoderStream", "TextDecoderStream"} {
		webstreams.RegisterExport(name, func(r *js.Runtime) (js.Value, error) {
			e, err := Exports(r)
			if err != nil {
				return js.Value{}, err
			}
			return e.Get(name)
		})
	}
	require.RegisterCoreModule("internal/encoding", func(r *js.Runtime, module js.Value) error {
		exports, err := Exports(r)
		if err != nil {
			return err
		}
		return module.Set("exports", exports)
	})
}
