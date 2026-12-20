package url

import (
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func init() { builtin.RegisterInternal("internal/data_url", loadDataURL) }

// node 23.11.1's lib/internal/data_url.js in Go: dataURLProcessor, the fetch standard's data: URL
// processor. Each function runs in node's frame, its reads and calls at node's line and column;
// the string work between them reads UTF-16 code units where the strings lie in the arena.

type dataURLLib struct {
	r                                                    *js.Runtime
	l                                                    *goutil.Lib
	f                                                    *goutil.Frames
	assert, buffer, mimeType                             js.Value
	stringSlice, fromCharCodeApply, subarray, uint8Array js.Value
	encoder                                              js.Value // lazyEncoder's TextEncoder, once made
	failure                                              js.Value
}

func loadDataURL(r *js.Runtime, module js.Value) error {
	d := &dataURLLib{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/data_url")}
	if err := builtin.Take(r, d.l,
		builtin.Prim(&d.fromCharCodeApply, "StringFromCharCodeApply"), builtin.Prim(&d.stringSlice, "StringPrototypeSlice"),
		builtin.Prim(&d.subarray, "TypedArrayPrototypeSubarray"), builtin.Prim(&d.uint8Array, "Uint8Array"),
		builtin.Imp("internal/assert", &d.assert), builtin.Imp("buffer", &d.buffer, "Buffer"),
		builtin.Imp("internal/mime", &d.mimeType, "MIMEType"),
	); err != nil {
		return err
	}
	d.failure = d.l.Key("failure")
	var process js.Value
	if err := d.l.Functions(goutil.Declare(&process, "dataURLProcessor", 1, d.process)); err != nil {
		return err
	}
	exports, err := d.l.Scope("dataURLProcessor", process)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// process is dataURLProcessor(dataURL): 'failure', or { mimeType, body }, body a Uint8Array.
func (d *dataURLLib) process(c js.FunctionCall) (js.Value, error) {
	url := c.Argument(0)
	return d.l.In(d.f, "dataURLProcessor", 34, 18, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		protocol := x.Get(34, 18, url, "protocol")
		if x.Err == nil && !goutil.Is(protocol, "data:") {
			x.Call(34, 3, d.assert, js.Value{}, "assert", x.Bool(false))
		}
		serialized := x.Do(39, 15, func() (js.Value, error) { return d.serialize(url) })
		input := x.Prim(42, 11, d.stringSlice, serialized, x.Number(5))
		if x.Err != nil {
			return js.Value{}
		}
		s, err := input.Reader()
		if err != nil {
			x.Fail(err)
			return js.Value{}
		}
		mimeLength := s.Len()
		for i := 0; i < s.Len(); i++ {
			if s.At(i) == ',' {
				mimeLength = i
				break
			}
		}
		if mimeLength >= s.Len() {
			return d.failure
		}
		lo, hi := trimASCIIWhitespace(s, mimeLength)
		encodedBody := x.Do(75, 23, func() (js.Value, error) { return d.r.Substring(input, mimeLength+1, s.Len()) })
		body := x.Do(78, 14, func() (js.Value, error) { return d.stringPercentDecode(encodedBody) })
		if x.Err != nil {
			return js.Value{}
		}
		if end, ok := base64Type(s, lo, hi); ok {
			stringBody := x.Do(85, 24, func() (js.Value, error) { return d.isomorphicDecode(body) })
			body = x.Do(89, 12, func() (js.Value, error) { return d.forgivingBase64(stringBody) })
			if x.Err != nil || body.StrictEquals(d.failure) {
				return body
			}
			hi = end
		}
		mimeType := x.Do(120, 22, func() (js.Value, error) {
			return d.r.BuildString(func(b *js.StringBuilder) error {
				if hi > lo && s.At(lo) == ';' {
					b.WriteString("text/plain")
				}
				return b.WriteSlice(input, lo, hi)
			})
		})
		record := x.Construct(120, 22, d.mimeType, mimeType)
		if _, ok := goutil.Thrown(x.Err); ok {
			x.Err = nil
			record = x.Construct(122, 22, d.mimeType, x.Str("text/plain;charset=US-ASCII"))
		}
		return x.Object("mimeType", record, "body", body)
	})
}

// serialize is URLSerializer(url, true), called at 39:15: url's href without its fragment.
func (d *dataURLLib) serialize(url js.Value) (js.Value, error) {
	return d.l.In(d.f, "URLSerializer", 137, 11, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		href := x.Get(137, 11, url, "href")
		hashLength := x.Get(143, 31, x.Get(143, 26, url, "hash"), "length")
		if x.Err != nil {
			return js.Value{}
		}
		serialized := href
		if !goutil.IsNumber(hashLength, 0) {
			end := x.Sub(144, 90, x.Get(144, 83, href, "length"), hashLength)
			serialized = x.Prim(144, 48, d.stringSlice, href, x.Number(0), end)
		}
		if x.Err == nil && !hashLength.ToBoolean() {
			last := x.GetK(146, 26, href, x.Sub(146, 39, x.Get(146, 32, href, "length"), x.Number(1)))
			if goutil.Is(last, "#") {
				return x.Prim(147, 12, d.stringSlice, serialized, x.Number(0), x.Number(-1))
			}
		}
		return serialized
	})
}

// stringPercentDecode is stringPercentDecode(input), called at 78:14: the percent-decoding of
// input's UTF-8, which lazyEncoder()'s encode makes.
func (d *dataURLLib) stringPercentDecode(input js.Value) (js.Value, error) {
	return d.l.In(d.f, "stringPercentDecode", 176, 17, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		encoder := x.Do(176, 17, d.lazyEncoder)
		bytes := x.Invoke(176, 31, encoder, "encode", "lazyEncoder(...).encode", input)
		return x.Do(179, 10, func() (js.Value, error) { return d.percentDecode(bytes) })
	})
}

// lazyEncoder is lazyEncoder(): a TextEncoder, made on the first call.
func (d *dataURLLib) lazyEncoder() (js.Value, error) {
	if d.encoder.IsObject() {
		return d.encoder, nil
	}
	encoder, err := d.l.In(d.f, "lazyEncoder", 21, 29, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		encoding := x.Do(21, 29, func() (js.Value, error) { return builtin.Require(d.r, "internal/encoding") })
		return x.Construct(22, 15, x.Get(21, 13, encoding, "TextEncoder"))
	})
	if err != nil {
		return js.Value{}, err
	}
	d.encoder = encoder.Keep()
	return encoder, nil
}

// percentDecode is percentDecode(input), called at 179:10: a Uint8Array of input's bytes with each
// %XX decoded. A view whose length reads as one element a byte is decoded in Go; anything else
// takes node's steps, each read, comparison and conversion of a JS value at its place.
func (d *dataURLLib) percentDecode(input js.Value) (js.Value, error) {
	return d.l.In(d.f, "percentDecode", 207, 24, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		length := x.Get(207, 24, input, "length")
		output := x.Construct(210, 18, d.uint8Array, length)
		if x.Err != nil {
			return js.Value{}
		}
		in, ok := d.r.Bytes(input)
		var j int
		if ok && input.IsArrayBufferView() && goutil.IsNumber(length, float64(len(in))) {
			out, _ := d.r.Bytes(output)
			j = percentDecodeBytes(out, in)
		} else {
			j = d.percentDecodeValues(x, input, length, output)
		}
		if x.Err != nil || goutil.IsNumber(length, float64(j)) {
			return output
		}
		return x.Prim(244, 34, d.subarray, output, x.Number(0), x.Number(float64(j)))
	})
}

// percentDecodeBytes writes the percent-decoding of in to out, as long, and returns its length.
func percentDecodeBytes(out, in []byte) int {
	j := 0
	for i := 0; i < len(in); i++ {
		b := in[i]
		if b == '%' && i+2 < len(in) && isHexByte(in[i+1]) && isHexByte(in[i+2]) {
			b = hexValue(in[i+1])<<4 | hexValue(in[i+2])
			i += 2
		}
		out[j] = b
		j++
	}
	return j
}

func isHexByte(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'A' && b <= 'F' || b >= 'a' && b <= 'f'
}

func hexValue(b byte) byte {
	if b <= '9' {
		return b - '0'
	}
	return b&0xdf - 55
}

// percentDecodeValues is percentDecode's loop over input as JS values, into output: its length.
func (d *dataURLLib) percentDecodeValues(x *goutil.Run, input, length, output js.Value) int {
	j := 0
	for i := 0; x.Lt(213, 21, x.Number(float64(i)), length); i++ {
		b := x.GetK(214, 23, input, x.Number(float64(i)))
		switch {
		case x.Err != nil:
			return j
		case !goutil.IsNumber(b, 0x25):
			x.SetK(218, 19, output, x.Number(float64(j)), b)
		case !(d.isHex(x, 227, 9, x.GetK(227, 28, input, x.Number(float64(i+1)))) &&
			d.isHex(x, 227, 40, x.GetK(227, 59, input, x.Number(float64(i+2))))):
			x.SetK(229, 19, output, x.Number(float64(j)), b)
		default:
			hi := d.hexNumber(x, 236, 22, x.GetK(236, 43, input, x.Number(float64(i+1))))
			lo := d.hexNumber(x, 236, 60, x.GetK(236, 81, input, x.Number(float64(i+2))))
			x.SetK(236, 19, output, x.Number(float64(j)), x.Number(float64(value.ToInt32(hi)<<4|value.ToInt32(lo))))
			i += 2
		}
		j++
	}
	return j
}

// isHex is isHexCharByte(b), called at line:col; a number's answer needs no call.
func (d *dataURLLib) isHex(x *goutil.Run, line, col int, b js.Value) bool {
	if x.Err != nil {
		return false
	}
	if b.IsNumber() {
		f, _ := b.ToNumber()
		return f >= 0x30 && f <= 0x39 || f >= 0x41 && f <= 0x46 || f >= 0x61 && f <= 0x66
	}
	var out bool
	x.Do(line, col, func() (js.Value, error) {
		_, err := d.l.In(d.f, "isHexCharByte", 187, 16, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			num := func(f float64) js.Value { return y.Number(f) }
			out = y.Ge(187, 16, b, num(0x30)) && y.Le(187, 32, b, num(0x39)) ||
				y.Ge(187, 50, b, num(0x41)) && y.Le(187, 66, b, num(0x46)) ||
				y.Ge(187, 84, b, num(0x61)) && y.Le(187, 100, b, num(0x66))
			return js.Value{}
		})
		return js.Value{}, err
	})
	return out
}

// hexNumber is hexByteToNumber(b), called at line:col.
func (d *dataURLLib) hexNumber(x *goutil.Run, line, col int, b js.Value) float64 {
	if x.Err != nil {
		return 0
	}
	if b.IsNumber() {
		f, _ := b.ToNumber()
		if f >= 0x30 && f <= 0x39 {
			return f - 48
		}
		return float64(value.ToInt32(f)&0xdf - 55)
	}
	v := x.Do(line, col, func() (js.Value, error) {
		return d.l.In(d.f, "hexByteToNumber", 196, 10, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			if y.Ge(196, 10, b, y.Number(0x30)) && y.Le(196, 26, b, y.Number(0x39)) {
				return y.Sub(197, 13, b, y.Number(48))
			}
			masked := y.Do(200, 14, func() (js.Value, error) { return goutil.BitAnd(d.r, b, d.r.Number(0xdf)) })
			return y.Sub(200, 22, masked, y.Number(55))
		})
	})
	f, _ := v.ToNumber()
	return f
}

// isomorphicDecode is isomorphicDecode(input), called at 85:24: the string of input's bytes as code
// units, made by StringFromCharCodeApply over chunks of fewer than 65535.
func (d *dataURLLib) isomorphicDecode(input js.Value) (js.Value, error) {
	return d.l.In(d.f, "isomorphicDecode", 335, 24, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		length := x.Get(335, 24, input, "length")
		if x.Gt(336, 21, x.Number(65535), length) {
			return x.Prim(337, 12, d.fromCharCodeApply, input)
		}
		result, i, addition := x.Str(""), x.Number(0), x.Number(65535)
		for x.Lt(341, 12, i, length) {
			if x.Gt(342, 22, x.Add(342, 11, i, addition), length) {
				addition = x.Sub(343, 25, length, i)
			}
			from := i
			i = x.Add(345, 79, i, addition)
			chunk := x.Prim(345, 39, d.subarray, input, from, i)
			result = x.Add(345, 12, result, x.Prim(345, 15, d.fromCharCodeApply, chunk))
		}
		return result
	})
}

// forgivingBase64 is forgivingBase64(data), called at 89:12: the bytes data's base64 decodes to, a
// Uint8Array over Buffer.from's, or 'failure'.
func (d *dataURLLib) forgivingBase64(data js.Value) (js.Value, error) {
	s, err := data.Reader()
	if err != nil {
		return js.Value{}, err
	}
	// count, last and prev: data's code units that are no ASCII whitespace, its last and the one before.
	count, last, prev := 0, uint16(0), uint16(0)
	for i := 0; i < s.Len(); i++ {
		if c := s.At(i); !isASCIIWhitespace(c) {
			count, prev, last = count+1, last, c
		}
	}
	n := count
	if n%4 == 0 && n > 0 && last == '=' {
		n--
		if n > 0 && prev == '=' {
			n--
		}
	}
	if n%4 == 1 {
		return d.failure, nil
	}
	for i, k := 0, 0; k < n; i++ {
		c := s.At(i)
		if isASCIIWhitespace(c) {
			continue
		}
		if !(c == '+' || c == '/' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			return d.failure, nil
		}
		k++
	}
	stripped := data
	if count < s.Len() {
		stripped, err = d.r.BuildString(func(b *js.StringBuilder) error {
			for i := 0; i < s.Len(); i++ {
				if c := s.At(i); !isASCIIWhitespace(c) {
					b.WriteUnit(c)
				}
			}
			return nil
		})
		if err != nil {
			return js.Value{}, err
		}
	}
	return d.l.In(d.f, "forgivingBase64", 282, 25, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		buffer := x.Invoke(282, 25, d.buffer, "from", "Buffer.from", stripped, x.Str("base64"))
		ab := x.Get(283, 32, buffer, "buffer")
		offset := x.Get(283, 47, buffer, "byteOffset")
		length := x.Get(283, 66, buffer, "byteLength")
		return x.Construct(283, 10, d.uint8Array, ab, offset, length)
	})
}

// base64Type is the end of mimeType, the code units [lo, hi) of s, without its ';' + spaces +
// "base64" (any case) at its end, when it ends so.
func base64Type(s js.StringReader, lo, hi int) (int, bool) {
	n := hi - 6
	if n < lo+1 {
		return 0, false
	}
	for i, c := range "base64" {
		u := s.At(n + i)
		if u >= 'A' && u <= 'Z' {
			u += 'a' - 'A'
		}
		if u != uint16(c) {
			return 0, false
		}
	}
	for n > lo && s.At(n-1) == ' ' {
		n--
	}
	if n == lo || s.At(n-1) != ';' {
		return 0, false
	}
	return n - 1, true
}

func isASCIIWhitespace(c uint16) bool {
	return c == '\r' || c == '\n' || c == '\t' || c == '\f' || c == ' '
}

// trimASCIIWhitespace is removeASCIIWhitespace of the first n code units of s, both ends: those
// left, [lo, hi).
func trimASCIIWhitespace(s js.StringReader, n int) (lo, hi int) {
	lead, trail := 0, n-1
	for lead < n && isASCIIWhitespace(s.At(lead)) {
		lead++
	}
	for trail > 0 && isASCIIWhitespace(s.At(trail)) {
		trail--
	}
	if lead > trail {
		return 0, 0
	}
	return lead, trail + 1
}
