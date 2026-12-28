package runtime

import (
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/unicodedb"
	"github.com/samyfodil/warp/internal/value"
)

// _codecs is CPython's Modules/_codecsmodule.c with the codecs of Objects/unicodeobject.c it
// exposes (docs/56 §7.51): the codec registry and its search functions, the error handler
// registry, and the UTF-8, UTF-16, UTF-32, UTF-7, ASCII, Latin-1, charmap and escape codecs.
// CPython's codecs.py and the encodings package run on top. str.encode and bytes.decode take
// CPython's fast paths for UTF-8, UTF-16, UTF-32, ASCII and Latin-1 and the registry for any other
// encoding.

// encoder is one codec's encoding rules; encodeStr runs them with the error handlers.
type encoder struct {
	name   string
	ok     func(c rune) bool
	put    func(b []byte, c rune) []byte
	reason string
	// surr writes a surrogate for surrogatepass; nil where that handler does not apply.
	surr func(b []byte, c rune) []byte
	// unit is the size bytes a handler returns must be a multiple of.
	unit int
	// asciiRep: a handler's str replacement must be ASCII (the UTF codecs); otherwise encodable.
	asciiRep bool
	// err is an error a failed ok met (a charmap's mapping raising or holding a bad value), which
	// stops the encoding before any error handler; nil where ok cannot fail that way.
	err func() error
}

// decoder is one codec's decoding rules. step decodes at s[i:] into sb and returns the bytes it
// took; or bad > 0, the bytes that do not decode, and why; or neither, an incomplete sequence at
// the end of input that is not final.
type decoder struct {
	name string
	step func(s string, i int, final bool, sb *strings.Builder) (n, bad int, reason string)
	surr func(s string, i int) (rune, int)
	// err is encoder.err for decoding.
	err func() error
}

var builtinHandlers = []string{"strict", "ignore", "replace", "backslashreplace", "xmlcharrefreplace", "namereplace", "surrogateescape", "surrogatepass"}

// nameEscape is namereplace's replacement of c: \N{name}, else its backslash escape.
func nameEscape(c rune) string {
	if n, ok := unicodedb.Name(c); ok {
		return `\N{` + n + `}`
	}
	return escapeRune(c)
}

func (r *Runtime) encodeStr(e *encoder, s, errors string) (string, error) {
	rs := runes(s)
	out := make([]byte, 0, len(s))
	lookupErr := func() error {
		if e.err == nil {
			return nil
		}
		return e.err()
	}
	putAll := func(rep string, fail *codecError) error {
		for _, c := range rep {
			if !e.ok(c) {
				if err := lookupErr(); err != nil {
					return err
				}
				return fail
			}
			out = e.put(out, c)
		}
		return nil
	}
	for i := 0; i < len(rs); {
		if c := rs[i]; e.ok(c) {
			out = e.put(out, c)
			i++
			continue
		}
		j := i + 1
		for j < len(rs) && !e.ok(rs[j]) {
			j++
		}
		if err := lookupErr(); err != nil {
			return "", err
		}
		fail := &codecError{"encode", e.name, s, i, j, e.reason}
		switch errors {
		case "strict":
			return "", fail
		case "ignore":
		case "replace":
			if err := putAll(strings.Repeat("?", j-i), fail); err != nil {
				return "", err
			}
		case "backslashreplace", "xmlcharrefreplace", "namereplace":
			var sb strings.Builder
			for k := i; k < j; k++ {
				switch errors {
				case "xmlcharrefreplace":
					fmt.Fprintf(&sb, "&#%d;", rs[k])
				case "namereplace":
					sb.WriteString(nameEscape(rs[k]))
				default:
					sb.WriteString(escapeRune(rs[k]))
				}
			}
			if err := putAll(sb.String(), fail); err != nil {
				return "", err
			}
		case "surrogateescape", "surrogatepass":
			// Either handler takes the whole run or fails with it.
			for k := i; k < j; k++ {
				if errors == "surrogateescape" && (rs[k] < 0xdc80 || rs[k] > 0xdcff) || errors == "surrogatepass" && (e.surr == nil || !isSurrogate(rs[k])) {
					return "", fail
				}
			}
			if errors == "surrogateescape" && (j-i)%e.unit != 0 {
				return "", fail
			}
			for k := i; k < j; k++ {
				if errors == "surrogateescape" {
					out = append(out, byte(rs[k]-0xdc00))
				} else {
					out = e.surr(out, rs[k])
				}
			}
		default:
			rep, pos, err := r.callErrorHandler(errors, fail, len(rs))
			if err != nil {
				return "", err
			}
			if rep.Kind == model.KBytes {
				b := r.bytesOf(rep)
				if len(b)%e.unit != 0 {
					return "", fail
				}
				out = append(out, b...)
			} else {
				str := r.m.ReadString(mem.Ref(rep.Payload))
				if e.asciiRep {
					for k := 0; k < len(str); k++ {
						if str[k] >= 0x80 {
							return "", fail
						}
					}
				}
				if err := putAll(str, fail); err != nil {
					return "", err
				}
			}
			i = pos
			continue
		}
		i = j
	}
	return string(out), nil
}

func (r *Runtime) decodeStr(d *decoder, s, errors string, final bool) (string, int, error) {
	return r.decodeStrAt(d, s, 0, errors, final)
}

// decodeStrAt decodes s from byte i on. It returns where decoding stopped, in s or, when an error
// handler replaced the exception's object, in that object.
func (r *Runtime) decodeStrAt(d *decoder, s string, i int, errors string, final bool) (string, int, error) {
	var sb strings.Builder
	for i < len(s) {
		n, bad, reason := d.step(s, i, final, &sb)
		if n > 0 {
			i += n
			continue
		}
		if bad == 0 {
			break
		}
		if d.err != nil {
			if err := d.err(); err != nil {
				return "", 0, err
			}
		}
		fail := &codecError{"decode", d.name, s, i, i + bad, reason}
		switch errors {
		case "strict":
			return "", 0, fail
		case "ignore":
			i += bad
		case "replace":
			sb.WriteRune(utf8.RuneError)
			i += bad
		case "backslashreplace":
			for k := i; k < i+bad; k++ {
				fmt.Fprintf(&sb, `\x%02x`, s[k])
			}
			i += bad
		case "surrogateescape":
			k := i
			for k < i+bad && k-i < 4 && s[k] >= 0x80 {
				writeRune(&sb, 0xdc00+rune(s[k]))
				k++
			}
			if k == i {
				return "", 0, fail
			}
			i = k
		case "surrogatepass":
			if d.surr == nil {
				return "", 0, fail
			}
			c, k := d.surr(s, i)
			if k == 0 {
				return "", 0, fail
			}
			writeRune(&sb, c)
			i += k
		case "xmlcharrefreplace", "namereplace":
			return "", 0, raise("TypeError", "don't know how to handle UnicodeDecodeError in error callback")
		default:
			rep, pos, obj, err := r.callErrorHandlerObj(errors, fail, len(s))
			if err != nil {
				return "", 0, err
			}
			sb.WriteString(r.m.ReadString(mem.Ref(rep.Payload)))
			s, i = obj, pos
		}
	}
	return sb.String(), i, nil
}

// callErrorHandler calls a registered error handler with the exception for fail, and checks what
// it returns: a replacement (str, or bytes when encoding) and where to go on in an input of n.
func (r *Runtime) callErrorHandler(name string, fail *codecError, n int) (Value, int, error) {
	rep, pos, _, err := r.callErrorHandlerObj(name, fail, n)
	return rep, pos, err
}

// callErrorHandlerObj is callErrorHandler that also returns the exception's object after the call: a
// decoding handler may replace it, and decoding goes on in the new object (n is then its length).
func (r *Runtime) callErrorHandlerObj(name string, fail *codecError, n int) (Value, int, string, error) {
	h, ok := r.errorHandlers[name]
	if !ok {
		return Value{}, 0, "", raise("LookupError", "unknown error handler name '%s'", name)
	}
	exc, err := r.newUniExc(fail)
	if err != nil {
		return Value{}, 0, "", err
	}
	res, err := r.call(h, []Value{exc})
	if err != nil {
		return Value{}, 0, "", err
	}
	what := "encoding error handler must return (str/bytes, int) tuple"
	if fail.kind == "decode" {
		what = "decoding error handler must return (str, int) tuple"
	}
	if res.Kind != model.KTuple || r.tupleLen(mem.Ref(res.Payload)) != 2 {
		return Value{}, 0, "", raise("TypeError", "%s", what)
	}
	t := r.tupleItems(res)
	if !(t[0].Kind == value.KindString || fail.kind == "encode" && t[0].Kind == model.KBytes) || !isIntLike(t[1]) {
		return Value{}, 0, "", raise("TypeError", "%s", what)
	}
	r.hold(t[0])
	obj := fail.object
	if fail.kind == "decode" {
		o, _, err := r.uniAttr(exc, "object")
		if err != nil {
			return Value{}, 0, "", err
		}
		if o.Kind != model.KBytes {
			return Value{}, 0, "", raise("TypeError", "object attribute must be bytes")
		}
		obj = r.bytesOf(o)
		n = len(obj)
	}
	pos := r.bigOf(t[1])
	if !pos.IsInt64() {
		return Value{}, 0, "", raise("IndexError", "position %s from error handler out of bounds", pos)
	}
	p := pos.Int64()
	if p < 0 {
		p += int64(n)
	}
	if p < 0 || p > int64(n) {
		return Value{}, 0, "", raise("IndexError", "position %d from error handler out of bounds", pos.Int64())
	}
	return t[0], int(p), obj, nil
}

var (
	utf8Encoder = &encoder{name: "utf-8", ok: func(c rune) bool { return !isSurrogate(c) }, put: utf8.AppendRune,
		reason: "surrogates not allowed", surr: appendRune, unit: 1, asciiRep: true}
	asciiEncoder = &encoder{name: "ascii", ok: func(c rune) bool { return c < 0x80 },
		put: func(b []byte, c rune) []byte { return append(b, byte(c)) }, reason: "ordinal not in range(128)", unit: 1}
	latin1Encoder = &encoder{name: "latin-1", ok: func(c rune) bool { return c < 0x100 },
		put: func(b []byte, c rune) []byte { return append(b, byte(c)) }, reason: "ordinal not in range(256)", unit: 1}
	utf16LE, utf16BE = utf16Encoder("utf-16-le", binary.LittleEndian), utf16Encoder("utf-16-be", binary.BigEndian)
	utf32LE, utf32BE = utf32Encoder("utf-32-le", binary.LittleEndian), utf32Encoder("utf-32-be", binary.BigEndian)

	utf8Decoder = &decoder{name: "utf-8", step: func(s string, i int, final bool, sb *strings.Builder) (int, int, string) {
		if s[i] < 0x80 {
			sb.WriteByte(s[i])
			return 1, 0, ""
		}
		n, reason := utf8Error(s, i)
		if n == 0 {
			_, size := utf8.DecodeRuneInString(s[i:])
			sb.WriteString(s[i : i+size])
			return size, 0, ""
		}
		if reason == "unexpected end of data" && !final {
			return 0, 0, ""
		}
		return 0, n, reason
	}, surr: func(s string, i int) (rune, int) {
		if i+3 <= len(s) && s[i] == 0xed && s[i+1] >= 0xa0 && s[i+1] <= 0xbf && s[i+2]&0xc0 == 0x80 {
			return 0xd000 | rune(s[i+1]&0x3f)<<6 | rune(s[i+2]&0x3f), 3
		}
		return 0, 0
	}}
	asciiDecoder = &decoder{name: "ascii", step: func(s string, i int, final bool, sb *strings.Builder) (int, int, string) {
		if s[i] < 0x80 {
			sb.WriteByte(s[i])
			return 1, 0, ""
		}
		return 0, 1, "ordinal not in range(128)"
	}}
	latin1Decoder = &decoder{name: "latin-1", step: func(s string, i int, final bool, sb *strings.Builder) (int, int, string) {
		sb.WriteRune(rune(s[i]))
		return 1, 0, ""
	}}
	utf16LEDec, utf16BEDec = utf16Decoder("utf-16-le", binary.LittleEndian), utf16Decoder("utf-16-be", binary.BigEndian)
	utf32LEDec, utf32BEDec = utf32Decoder("utf-32-le", binary.LittleEndian), utf32Decoder("utf-32-be", binary.BigEndian)
)

type byteOrder interface {
	binary.ByteOrder
	binary.AppendByteOrder
}

func utf16Encoder(name string, bo byteOrder) *encoder {
	unit := func(b []byte, u uint16) []byte { return bo.AppendUint16(b, u) }
	return &encoder{name: name, ok: func(c rune) bool { return !isSurrogate(c) }, put: func(b []byte, c rune) []byte {
		if c >= 0x10000 {
			c -= 0x10000
			return unit(unit(b, uint16(0xd800+(c>>10))), uint16(0xdc00+c&0x3ff))
		}
		return unit(b, uint16(c))
	}, reason: "surrogates not allowed", surr: func(b []byte, c rune) []byte { return unit(b, uint16(c)) }, unit: 2, asciiRep: true}
}

func utf32Encoder(name string, bo byteOrder) *encoder {
	put := func(b []byte, c rune) []byte { return bo.AppendUint32(b, uint32(c)) }
	return &encoder{name: name, ok: func(c rune) bool { return !isSurrogate(c) }, put: put,
		reason: "surrogates not allowed", surr: put, unit: 4, asciiRep: true}
}

func utf16Decoder(name string, bo byteOrder) *decoder {
	return &decoder{name: name, step: func(s string, i int, final bool, sb *strings.Builder) (int, int, string) {
		if len(s)-i < 2 {
			if !final {
				return 0, 0, ""
			}
			return 0, len(s) - i, "truncated data"
		}
		u := rune(bo.Uint16([]byte(s[i : i+2])))
		switch {
		case u >= 0xdc00 && u <= 0xdfff:
			return 0, 2, "illegal encoding"
		case u >= 0xd800 && u <= 0xdbff:
			if len(s)-i < 4 {
				if !final {
					return 0, 0, ""
				}
				return 0, len(s) - i, "unexpected end of data"
			}
			u2 := rune(bo.Uint16([]byte(s[i+2 : i+4])))
			if u2 < 0xdc00 || u2 > 0xdfff {
				return 0, 2, "illegal UTF-16 surrogate"
			}
			sb.WriteRune(0x10000 + (u-0xd800)<<10 + (u2 - 0xdc00))
			return 4, 0, ""
		}
		sb.WriteRune(u)
		return 2, 0, ""
	}, surr: func(s string, i int) (rune, int) {
		if len(s)-i >= 2 {
			if u := rune(bo.Uint16([]byte(s[i : i+2]))); isSurrogate(u) {
				return u, 2
			}
		}
		return 0, 0
	}}
}

func utf32Decoder(name string, bo byteOrder) *decoder {
	return &decoder{name: name, step: func(s string, i int, final bool, sb *strings.Builder) (int, int, string) {
		if len(s)-i < 4 {
			if !final {
				return 0, 0, ""
			}
			return 0, len(s) - i, "truncated data"
		}
		v := bo.Uint32([]byte(s[i : i+4]))
		switch {
		case v > 0x10ffff:
			return 0, 4, "code point not in range(0x110000)"
		case v >= 0xd800 && v <= 0xdfff:
			return 0, 4, "code point in surrogate code point range(0xd800, 0xe000)"
		}
		sb.WriteRune(rune(v))
		return 4, 0, ""
	}, surr: func(s string, i int) (rune, int) {
		if len(s)-i >= 4 {
			if v := rune(bo.Uint32([]byte(s[i : i+4]))); isSurrogate(v) {
				return v, 4
			}
		}
		return 0, 0
	}}
}

// utfBOM decodes UTF-16 or UTF-32 whose byte order a BOM may give: order is -1 little-endian, 1
// big-endian, 0 read from a BOM (little-endian, the host's, without one). It returns the order
// found, which stays 0 while too few bytes have come to tell.
func (r *Runtime) utfBOM(s, errors string, order int, final bool, width int) (string, int, int, error) {
	start := 0
	if order == 0 {
		var le, be string
		if width == 2 {
			le, be = "\xff\xfe", "\xfe\xff"
		} else {
			le, be = "\xff\xfe\x00\x00", "\x00\x00\xfe\xff"
		}
		switch {
		case strings.HasPrefix(s, le):
			order, start = -1, width
		case strings.HasPrefix(s, be):
			order, start = 1, width
		case len(s) < width && !final:
			return "", 0, 0, nil
		}
	}
	d := map[int]*decoder{-1: utf16LEDec, 0: utf16LEDec, 1: utf16BEDec}[order]
	if width == 4 {
		d = map[int]*decoder{-1: utf32LEDec, 0: utf32LEDec, 1: utf32BEDec}[order]
	}
	out, n, err := r.decodeStrAt(d, s, start, errors, final)
	if ce, ok := err.(*codecError); ok {
		ce.encoding = map[int]string{2: "utf-16", 4: "utf-32"}[width] + map[int]string{-1: "-le", 0: "-le", 1: "-be"}[order]
	}
	return out, n, order, err
}

// fastEncoding is the codec str.encode and bytes.decode run without the registry, as CPython's
// fast paths: utf_8, utf_16, utf_32, ascii and latin_1 by their normalized names, else "".
func fastEncoding(enc string) string {
	if !plainUTF8(enc) {
		return "" // codecLookup refuses a name with a lone surrogate
	}
	n := normalizeEncoding(enc)
	switch n {
	case "utf_8", "utf8":
		return "utf-8"
	case "utf_16", "utf16":
		return "utf-16"
	case "utf_32", "utf32":
		return "utf-32"
	case "ascii", "us_ascii":
		return "ascii"
	case "latin1", "latin_1", "iso_8859_1", "iso8859_1":
		return "latin-1"
	}
	return ""
}

// normalizeEncoding is CPython's _Py_normalize_encoding: lower case, with each run of characters
// other than ASCII letters, digits and dots between two kept ones a single underscore.
// standardEncoding is CPython's get_standard_encoding for surrogatepass: "utf8", "utf16",
// "utf16le", "utf16be", "utf32", "utf32le" or "utf32be" for the spellings it accepts
// (case-insensitive, "-" or "_" after "utf" and before the byte order), else "".
func standardEncoding(name string) string {
	s := strings.ToLower(name)
	if !strings.HasPrefix(s, "utf") {
		return ""
	}
	s = s[3:]
	if s != "" && (s[0] == '-' || s[0] == '_') {
		s = s[1:]
	}
	if s == "8" {
		return "utf8"
	}
	if !strings.HasPrefix(s, "16") && !strings.HasPrefix(s, "32") {
		return ""
	}
	w, s := s[:2], s[2:]
	if s != "" && (s[0] == '-' || s[0] == '_') {
		s = s[1:]
	}
	switch s {
	case "", "le", "be":
		return "utf" + w + s
	}
	return ""
}

func normalizeEncoding(s string) string {
	var b strings.Builder
	punct := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' {
			if punct && b.Len() > 0 {
				b.WriteByte('_')
			}
			punct = false
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			b.WriteByte(c)
		} else {
			punct = true
		}
	}
	return b.String()
}

// errorHandler is codecs.lookup_error(name).
func (r *Runtime) errorHandler(name string) (Value, error) {
	if h, ok := r.errorHandlers[name]; ok {
		return h, nil
	}
	if id, ok := handlerFns[name]; ok {
		return Value{Kind: model.KBuiltin, Payload: uint64(id)}, nil
	}
	return Value{}, raise("LookupError", "unknown error handler name '%s'", name)
}

// checkEncodingErrors is unicode_check_encoding_errors: in development mode an unknown encoding or
// error handler is refused even where no data reaches it.
func (r *Runtime) checkEncodingErrors(enc, errors string) error {
	if r.opts.Config.Flags.DevMode == 0 {
		return nil
	}
	switch enc {
	case "utf-8", "utf8", "ascii":
	default:
		if _, err := r.codecLookup(enc); err != nil {
			return err
		}
	}
	switch errors {
	case "strict", "ignore", "replace", "surrogateescape", "surrogatepass":
		return nil
	}
	_, err := r.errorHandler(errors)
	return err
}

// encodeTo is str.encode: a fast path, else the codec the registry finds, which must make bytes.
func (r *Runtime) encodeTo(s, enc, errors string) (Value, error) {
	if err := r.checkEncodingErrors(enc, errors); err != nil {
		return Value{}, err
	}
	var out string
	var err error
	switch fastEncoding(enc) {
	case "utf-8":
		if plainUTF8(s) {
			return r.newBytes(s)
		}
		out, err = r.encodeStr(utf8Encoder, s, errors)
	case "utf-16":
		out, err = r.encodeStr(utf16LE, s, errors)
		out = "\xff\xfe" + out
		if ce, ok := err.(*codecError); ok {
			ce.encoding = "utf-16"
		}
	case "utf-32":
		out, err = r.encodeStr(utf32LE, s, errors)
		out = "\xff\xfe\x00\x00" + out
		if ce, ok := err.(*codecError); ok {
			ce.encoding = "utf-32"
		}
	case "ascii":
		out, err = r.encodeStr(asciiEncoder, s, errors)
	case "latin-1":
		out, err = r.encodeStr(latin1Encoder, s, errors)
	default:
		str, err := r.newStr(s)
		if err != nil {
			return Value{}, err
		}
		v, err := r.textCodecCall(str, enc, errors, 0)
		if err != nil {
			return Value{}, err
		}
		switch v.Kind {
		case model.KBytes:
			return v, nil
		case model.KByteArray:
			return r.newBytes(r.bytesOf(v))
		}
		return Value{}, raise("TypeError", "'%s' encoder returned '%s' instead of 'bytes'; use codecs.encode() to encode to arbitrary types", enc, r.typeName(v))
	}
	if err != nil {
		return Value{}, r.uniErr(err)
	}
	return r.newBytes(out)
}

// decodeFrom is bytes.decode: a fast path, else the codec the registry finds, which must make a
// str.
func (r *Runtime) decodeFrom(s, enc, errors string) (Value, error) {
	if err := r.checkEncodingErrors(enc, errors); err != nil {
		return Value{}, err
	}
	var out string
	var err error
	switch fastEncoding(enc) {
	case "utf-8":
		if utf8.ValidString(s) {
			return r.newStr(s)
		}
		out, _, err = r.decodeStr(utf8Decoder, s, errors, true)
	case "utf-16":
		out, _, _, err = r.utfBOM(s, errors, 0, true, 2)
	case "utf-32":
		out, _, _, err = r.utfBOM(s, errors, 0, true, 4)
	case "ascii":
		out, _, err = r.decodeStr(asciiDecoder, s, errors, true)
	case "latin-1":
		out, _, err = r.decodeStr(latin1Decoder, s, errors, true)
	default:
		b, err := r.newBytes(s)
		if err != nil {
			return Value{}, err
		}
		v, err := r.textCodecCall(b, enc, errors, 1)
		if err != nil {
			return Value{}, err
		}
		if r.unwrap(v).Kind != value.KindString {
			return Value{}, raise("TypeError", "'%s' decoder returned '%s' instead of 'str'; use codecs.decode() to decode to arbitrary types", enc, r.typeName(v))
		}
		return v, nil
	}
	if err != nil {
		return Value{}, r.uniErr(err)
	}
	return r.newStr(out)
}

// codecCall runs the registry's codec for enc on obj: its encoder (which 0) or decoder (1), whose
// result must be a (object, length) tuple.
func (r *Runtime) codecCall(obj Value, enc, errors string, which int) (Value, error) {
	info, err := r.codecLookup(enc)
	if err != nil {
		return Value{}, err
	}
	fn, err := r.getItem(info, Int(int64(which)))
	if err != nil {
		return Value{}, err
	}
	ev, err := r.newStr(errors)
	if err != nil {
		return Value{}, err
	}
	res, err := r.call(fn, []Value{obj, ev})
	if err != nil {
		return Value{}, err
	}
	if res.Kind != model.KTuple || r.tupleLen(mem.Ref(res.Payload)) != 2 {
		return Value{}, raise("TypeError", "%s must return a tuple (object, integer)", []string{"encoder", "decoder"}[which])
	}
	return r.tupleItems(res)[0], nil
}

// textCodecCall is codecCall for str.encode and bytes.decode, which take only a text encoding: a
// CodecInfo whose _is_text_encoding is false (rot13, the bytes-to-bytes codecs) is refused.
func (r *Runtime) textCodecCall(obj Value, enc, errors string, which int) (Value, error) {
	info, err := r.codecLookup(enc)
	if err != nil {
		return Value{}, err
	}
	if v, err := r.getAttr(info, "_is_text_encoding"); err == nil {
		if t, err := r.truth(v); err == nil && !t {
			return Value{}, raise("LookupError", "'%s' is not a text encoding; use %s() to handle arbitrary codecs", enc, []string{"codecs.encode", "codecs.decode"}[which])
		}
	} else if !r.errIs(err, "AttributeError") {
		return Value{}, err
	}
	return r.codecCall(obj, enc, errors, which)
}

// codecLookup is codecs.lookup: the cached CodecInfo, else the first the search functions give.
// The encodings package registers its search function when it is first imported, as CPython does
// at start-up.
func (r *Runtime) codecLookup(enc string) (Value, error) {
	if !plainUTF8(enc) {
		// The name is looked up as UTF-8 (_PyCodec_Lookup), which a lone surrogate cannot be.
		if _, err := r.encodeTo(enc, "utf-8", "strict"); err != nil {
			return Value{}, err
		}
	}
	norm := normalizeEncoding(enc)
	if v, ok := r.codecCache[norm]; ok {
		return v, nil
	}
	if len(r.codecSearch) == 0 {
		if _, err := r.importModule("encodings"); err != nil {
			return Value{}, err
		}
	}
	nv, err := r.newStr(norm)
	if err != nil {
		return Value{}, err
	}
	for _, fn := range append([]Value(nil), r.codecSearch...) {
		res, err := r.call(fn, []Value{nv})
		if err != nil {
			return Value{}, err
		}
		if res.Kind == model.KNone {
			continue
		}
		if ok, _ := r.isinstance(res, typeValue(tyTuple)); !ok || r.lenOf(res) != 4 {
			return Value{}, raise("TypeError", "codec search functions must return 4-tuples")
		}
		if r.codecCache == nil {
			r.codecCache = map[string]Value{}
		}
		r.recount(r.codecCache[norm], res)
		r.codecCache[norm] = res
		return res, nil
	}
	return Value{}, raise("LookupError", "unknown encoding: %s", enc)
}

func (r *Runtime) lenOf(v Value) int {
	n, err := r.length(v)
	if err != nil {
		return -1
	}
	return n
}

// codecData is a codec function's input as bytes: a bytes-like object, or for the functions that
// take one, a str as its UTF-8.
func (r *Runtime) codecData(v Value, strOK bool) (string, error) {
	if strOK && v.Kind == value.KindString {
		return r.m.ReadString(mem.Ref(v.Payload)), nil
	}
	return r.bytesArg(v)
}

func (r *Runtime) codecStr(v Value, fn string) (string, error) {
	if v.Kind != value.KindString {
		if b, ok := r.baseOf(v); ok && b.Kind == value.KindString {
			return r.m.ReadString(mem.Ref(b.Payload)), nil
		}
		return "", raise("TypeError", "%s() argument 1 must be str, not %s", fn, r.typeName(v))
	}
	return r.m.ReadString(mem.Ref(v.Payload)), nil
}

// errorsArg is a codec function's errors argument: None or absent is strict.
func (r *Runtime) errorsArg(args []Value, i int, fn string) (string, error) {
	if i >= len(args) || args[i].Kind == model.KNone {
		return "strict", nil
	}
	s, ok := r.strValue(args[i])
	if !ok {
		return "", raise("TypeError", "%s() argument %d must be str or None, not %s", fn, i+1, r.typeName(args[i]))
	}
	return s, nil
}

func (r *Runtime) finalArg(args []Value, i int) (bool, error) {
	if i >= len(args) {
		return false, nil
	}
	return r.truth(args[i])
}

func (r *Runtime) codecPair(out string, n int, isStr bool) (Value, error) {
	var v Value
	var err error
	if isStr {
		v, err = r.newStr(out)
	} else {
		v, err = r.newBytes(out)
	}
	if err != nil {
		return Value{}, err
	}
	return r.newTuple([]Value{v, Int(int64(n))})
}

func lazyInit12() {
	codecFn := func(name string, lo, hi int, fn func(r *Runtime, args []Value) (Value, error)) {
		modFn("_codecs", name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, lo, hi); err != nil {
				return Value{}, err
			}
			v, err := fn(r, args)
			return v, r.uniErr(err)
		})
	}
	codecFn("register", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		if !r.isCallable(args[0]) {
			return Value{}, raise("TypeError", "argument must be callable")
		}
		r.own(args[0])
		r.codecSearch = append(r.codecSearch, args[0])
		return None, nil
	})
	codecFn("unregister", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		for i, fn := range r.codecSearch {
			if fn == args[0] {
				r.disown(fn)
				r.codecSearch = append(r.codecSearch[:i:i], r.codecSearch[i+1:]...)
				r.dropCodecCache()
				break
			}
		}
		return None, nil
	})
	codecFn("lookup", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		enc, err := r.codecStr(args[0], "lookup")
		if err != nil {
			return Value{}, err
		}
		return r.codecLookup(enc)
	})
	codecFn("_forget_codec", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		enc, err := r.codecStr(args[0], "_forget_codec")
		if err != nil {
			return Value{}, err
		}
		r.disown(r.codecCache[normalizeEncoding(enc)])
		delete(r.codecCache, normalizeEncoding(enc))
		return None, nil
	})
	for which, name := range []string{"encode", "decode"} {
		modKw("_codecs", name, []string{"obj", "encoding", "errors"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
			obj := kwOr(kw, args, 0, "obj", Value{})
			if obj.Kind == 0 {
				return Value{}, raise("TypeError", "%s() missing required argument 'obj' (pos 1)", name)
			}
			enc, errs := "utf-8", "strict"
			for i, p := range []*string{&enc, &errs} {
				v := kwOr(kw, args, i+1, []string{"encoding", "errors"}[i], Value{})
				if v.Kind == 0 {
					continue
				}
				s, ok := r.strValue(v)
				if !ok {
					return Value{}, raise("TypeError", "%s() argument '%s' must be str, not %s", name, []string{"encoding", "errors"}[i], r.typeName(v))
				}
				*p = s
			}
			return r.codecCall(obj, enc, errs, which)
		})
	}
	codecFn("register_error", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		name, err := r.codecStr(args[0], "register_error")
		if err != nil {
			return Value{}, err
		}
		if !r.isCallable(args[1]) {
			return Value{}, raise("TypeError", "handler must be callable")
		}
		if r.errorHandlers == nil {
			r.errorHandlers = map[string]Value{}
		}
		r.recount(r.errorHandlers[name], args[1])
		r.errorHandlers[name] = args[1]
		return None, nil
	})
	codecFn("lookup_error", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		name, err := r.codecStr(args[0], "lookup_error")
		if err != nil {
			return Value{}, err
		}
		return r.errorHandler(name)
	})

	encFn := func(name string, e *encoder) {
		codecFn(name, 1, 2, func(r *Runtime, args []Value) (Value, error) {
			s, err := r.codecStr(args[0], name)
			if err != nil {
				return Value{}, err
			}
			errs, err := r.errorsArg(args, 1, name)
			if err != nil {
				return Value{}, err
			}
			out, err := r.encodeStr(e, s, errs)
			if err != nil {
				return Value{}, err
			}
			return r.codecPair(out, runeCount(s), false)
		})
	}
	decFn := func(name string, d *decoder, finalDefault bool) {
		codecFn(name, 1, 3, func(r *Runtime, args []Value) (Value, error) {
			s, err := r.codecData(args[0], false)
			if err != nil {
				return Value{}, err
			}
			errs, err := r.errorsArg(args, 1, name)
			if err != nil {
				return Value{}, err
			}
			final := finalDefault
			if len(args) > 2 {
				if final, err = r.truth(args[2]); err != nil {
					return Value{}, err
				}
			}
			out, n, err := r.decodeStr(d, s, errs, final)
			if err != nil {
				return Value{}, err
			}
			return r.codecPair(out, n, true)
		})
	}
	encFn("utf_8_encode", utf8Encoder)
	decFn("utf_8_decode", utf8Decoder, false)
	encFn("ascii_encode", asciiEncoder)
	decFn("ascii_decode", asciiDecoder, true)
	encFn("latin_1_encode", latin1Encoder)
	decFn("latin_1_decode", latin1Decoder, true)
	encFn("utf_16_le_encode", utf16LE)
	encFn("utf_16_be_encode", utf16BE)
	decFn("utf_16_le_decode", utf16LEDec, false)
	decFn("utf_16_be_decode", utf16BEDec, false)
	encFn("utf_32_le_encode", utf32LE)
	encFn("utf_32_be_encode", utf32BE)
	decFn("utf_32_le_decode", utf32LEDec, false)
	decFn("utf_32_be_decode", utf32BEDec, false)
	for _, w := range []int{2, 4} {
		width := w
		base := map[int]string{2: "utf_16", 4: "utf_32"}[width]
		codecFn(base+"_encode", 1, 3, func(r *Runtime, args []Value) (Value, error) {
			s, err := r.codecStr(args[0], base+"_encode")
			if err != nil {
				return Value{}, err
			}
			errs, err := r.errorsArg(args, 1, base+"_encode")
			if err != nil {
				return Value{}, err
			}
			order := 0
			if len(args) > 2 {
				if order, err = r.clinicInt(args[2]); err != nil {
					return Value{}, err
				}
			}
			e := map[bool]*encoder{false: utf16LE, true: utf16BE}[order > 0]
			bom := "\xff\xfe"
			if width == 4 {
				e, bom = map[bool]*encoder{false: utf32LE, true: utf32BE}[order > 0], "\xff\xfe\x00\x00"
			}
			out, err := r.encodeStr(e, s, errs)
			if ce, ok := err.(*codecError); ok {
				ce.encoding = strings.ReplaceAll(base, "_", "-") + map[bool]string{true: "", false: map[bool]string{true: "-be", false: "-le"}[order > 0]}[order == 0]
			}
			if err != nil {
				return Value{}, err
			}
			if order == 0 {
				out = bom + out
			}
			return r.codecPair(out, runeCount(s), false)
		})
		codecFn(base+"_decode", 1, 3, func(r *Runtime, args []Value) (Value, error) {
			s, err := r.codecData(args[0], false)
			if err != nil {
				return Value{}, err
			}
			errs, err := r.errorsArg(args, 1, base+"_decode")
			if err != nil {
				return Value{}, err
			}
			final, err := r.finalArg(args, 2)
			if err != nil {
				return Value{}, err
			}
			out, n, _, err := r.utfBOM(s, errs, 0, final, width)
			if err != nil {
				return Value{}, err
			}
			return r.codecPair(out, n, true)
		})
		codecFn(base+"_ex_decode", 1, 4, func(r *Runtime, args []Value) (Value, error) {
			s, err := r.codecData(args[0], false)
			if err != nil {
				return Value{}, err
			}
			errs, err := r.errorsArg(args, 1, base+"_ex_decode")
			if err != nil {
				return Value{}, err
			}
			order := 0
			if len(args) > 2 {
				if order, err = r.clinicInt(args[2]); err != nil {
					return Value{}, err
				}
			}
			final, err := r.finalArg(args, 3)
			if err != nil {
				return Value{}, err
			}
			o := 0
			if order < 0 {
				o = -1
			} else if order > 0 {
				o = 1
			}
			out, n, found, err := r.utfBOM(s, errs, o, final, width)
			if err != nil {
				return Value{}, err
			}
			sv, err := r.newStr(out)
			if err != nil {
				return Value{}, err
			}
			return r.newTuple([]Value{sv, Int(int64(n)), Int(int64(found))})
		})
	}
	codecFn("utf_7_encode", 1, 2, func(r *Runtime, args []Value) (Value, error) {
		s, err := r.codecStr(args[0], "utf_7_encode")
		if err != nil {
			return Value{}, err
		}
		return r.codecPair(utf7Encode(runes(s)), runeCount(s), false)
	})
	codecFn("utf_7_decode", 1, 3, func(r *Runtime, args []Value) (Value, error) {
		s, err := r.codecData(args[0], false)
		if err != nil {
			return Value{}, err
		}
		errs, err := r.errorsArg(args, 1, "utf_7_decode")
		if err != nil {
			return Value{}, err
		}
		final, err := r.finalArg(args, 2)
		if err != nil {
			return Value{}, err
		}
		out, n, err := r.utf7Decode(s, errs, final)
		if err != nil {
			return Value{}, err
		}
		return r.codecPair(out, n, true)
	})
	for _, raw := range []bool{false, true} {
		raw := raw
		name := map[bool]string{false: "unicode_escape", true: "raw_unicode_escape"}[raw]
		codecFn(name+"_encode", 1, 2, func(r *Runtime, args []Value) (Value, error) {
			s, err := r.codecStr(args[0], name+"_encode")
			if err != nil {
				return Value{}, err
			}
			return r.codecPair(unicodeEscape(runes(s), raw), runeCount(s), false)
		})
		codecFn(name+"_decode", 1, 3, func(r *Runtime, args []Value) (Value, error) {
			s, err := r.codecData(args[0], true)
			if err != nil {
				return Value{}, err
			}
			errs, err := r.errorsArg(args, 1, name+"_decode")
			if err != nil {
				return Value{}, err
			}
			final := true
			if len(args) > 2 {
				if final, err = r.truth(args[2]); err != nil {
					return Value{}, err
				}
			}
			d := unicodeEscapeDecoder
			if raw {
				d = rawUnicodeEscapeDecoder
			}
			out, n, err := r.decodeStr(d, s, errs, final)
			if err != nil {
				return Value{}, err
			}
			if !raw {
				if err := r.warnInvalidEscape(s[:n]); err != nil {
					return Value{}, err
				}
			}
			return r.codecPair(out, n, true)
		})
	}
	codecFn("escape_encode", 1, 2, func(r *Runtime, args []Value) (Value, error) {
		if args[0].Kind != model.KBytes {
			return Value{}, raise("TypeError", "escape_encode() argument 1 must be bytes, not %s", r.typeName(args[0]))
		}
		s := r.bytesOf(args[0])
		return r.codecPair(bytesEscape(s), len(s), false)
	})
	codecFn("escape_decode", 1, 2, func(r *Runtime, args []Value) (Value, error) {
		s, err := r.codecData(args[0], true)
		if err != nil {
			return Value{}, err
		}
		errs, err := r.errorsArg(args, 1, "escape_decode")
		if err != nil {
			return Value{}, err
		}
		out, err := escapeDecode(s, errs)
		if err != nil {
			return Value{}, err
		}
		if err := r.warnInvalidEscape(s); err != nil {
			return Value{}, err
		}
		return r.codecPair(out, len(s), false)
	})
	codecFn("readbuffer_encode", 1, 2, func(r *Runtime, args []Value) (Value, error) {
		s, err := r.codecData(args[0], true)
		if err != nil {
			return Value{}, err
		}
		return r.codecPair(s, len(s), false)
	})
	codecFn("charmap_build", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		s, err := r.codecStr(args[0], "charmap_build")
		if err != nil {
			return Value{}, err
		}
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		for i, c := range runes(s) {
			if c == 0xfffe {
				continue
			}
			if err := r.dictSet(mem.Ref(d.Payload), Int(int64(c)), Int(int64(i))); err != nil {
				return Value{}, err
			}
		}
		return d, nil
	})
	codecFn("charmap_encode", 1, 3, func(r *Runtime, args []Value) (Value, error) {
		s, err := r.codecStr(args[0], "charmap_encode")
		if err != nil {
			return Value{}, err
		}
		errs, err := r.errorsArg(args, 1, "charmap_encode")
		if err != nil {
			return Value{}, err
		}
		e := latin1Encoder
		if len(args) > 2 && args[2].Kind != model.KNone {
			if e, err = r.charmapEncoder(args[2]); err != nil {
				return Value{}, err
			}
		}
		out, err := r.encodeStr(e, s, errs)
		if err != nil {
			return Value{}, err
		}
		return r.codecPair(out, runeCount(s), false)
	})
	codecFn("charmap_decode", 1, 3, func(r *Runtime, args []Value) (Value, error) {
		s, err := r.codecData(args[0], false)
		if err != nil {
			return Value{}, err
		}
		errs, err := r.errorsArg(args, 1, "charmap_decode")
		if err != nil {
			return Value{}, err
		}
		d := latin1Decoder
		if len(args) > 2 && args[2].Kind != model.KNone {
			if d, err = r.charmapDecoder(args[2]); err != nil {
				return Value{}, err
			}
		}
		out, n, err := r.decodeStr(d, s, errs, true)
		if err != nil {
			return Value{}, err
		}
		return r.codecPair(out, n, true)
	})
	errorHandlerFns()
}

// charmapEncoder encodes through a mapping from code points to byte values, bytes or None.
func (r *Runtime) charmapEncoder(m Value) (*encoder, error) {
	cache := map[rune][]byte{}
	var lookupErr error
	look := func(c rune) []byte {
		if b, ok := cache[c]; ok {
			return b
		}
		// The mapping's error stops the encoding, as charmapencode_lookup's does: asking the mapping
		// again would run code while Go holds the exception, which nothing counts.
		if lookupErr != nil {
			return nil
		}
		var b []byte
		v, err := r.getItem(m, Int(int64(c)))
		v = r.unwrap(v)
		switch {
		case err != nil:
			if !r.errIs(err, "LookupError") && lookupErr == nil {
				lookupErr = err
			}
		case isIntLike(v):
			if n, ok := r.int64Of(v); !ok || n < 0 || n > 255 {
				if lookupErr == nil {
					lookupErr = raise("TypeError", "character mapping must be in range(256)")
				}
			} else {
				b = []byte{byte(n)}
			}
		case v.Kind == model.KBytes:
			b = []byte(r.bytesOf(v))
		case v.Kind == model.KNone:
		default:
			if lookupErr == nil {
				lookupErr = raise("TypeError", "character mapping must return integer, bytes or None, not %s", r.typeName(v))
			}
		}
		cache[c] = b
		return b
	}
	e := &encoder{name: "charmap", reason: "character maps to <undefined>", unit: 1,
		ok:  func(c rune) bool { return look(c) != nil },
		put: func(b []byte, c rune) []byte { return append(b, look(c)...) },
		err: func() error { return lookupErr }}
	return e, nil
}

// charmapDecoder decodes through a str of up to 256 code points (U+FFFE undefined) or a mapping
// from byte values to code points, str or None.
func (r *Runtime) charmapDecoder(m Value) (*decoder, error) {
	undefined := "character maps to <undefined>"
	if m.Kind == value.KindString {
		table := runes(r.m.ReadString(mem.Ref(m.Payload)))
		return &decoder{name: "charmap", step: func(s string, i int, final bool, sb *strings.Builder) (int, int, string) {
			if b := int(s[i]); b < len(table) && table[b] != 0xfffe {
				writeRune(sb, table[b])
				return 1, 0, ""
			}
			return 0, 1, undefined
		}}, nil
	}
	var lookupErr error
	d := &decoder{name: "charmap", step: func(s string, i int, final bool, sb *strings.Builder) (int, int, string) {
		if lookupErr != nil {
			return 0, 1, undefined
		}
		v, err := r.getItem(m, Int(int64(s[i])))
		switch {
		case err != nil:
			if !r.errIs(err, "LookupError") {
				lookupErr = err
			}
		case isIntLike(v):
			if n := r.bigOf(v); n.Sign() < 0 || n.Int64() > 0x10ffff || !n.IsInt64() {
				lookupErr = raise("TypeError", "character mapping must be in range(0x110000)")
			} else if n.Int64() != 0xfffe {
				writeRune(sb, rune(n.Int64()))
				return 1, 0, ""
			}
		case r.unwrap(v).Kind == value.KindString:
			if str, _ := r.strValue(v); str != "￾" {
				sb.WriteString(str)
				return 1, 0, ""
			}
		case v.Kind == model.KNone:
		default:
			lookupErr = raise("TypeError", "character mapping must return integer, None or str")
		}
		return 0, 1, undefined
	}}
	d.err = func() error { return lookupErr }
	return d, nil
}

// unicodeEscape is the unicode_escape (raw false) or raw_unicode_escape encoding of rs.
func unicodeEscape(rs []rune, raw bool) string {
	var b strings.Builder
	for _, c := range rs {
		switch {
		case c >= 0x10000:
			fmt.Fprintf(&b, `\U%08x`, c)
		case c >= 0x100:
			fmt.Fprintf(&b, `\u%04x`, c)
		case raw:
			b.WriteByte(byte(c))
		case c == '\\':
			b.WriteString(`\\`)
		case c == '\t':
			b.WriteString(`\t`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c < ' ' || c >= 0x7f:
			fmt.Fprintf(&b, `\x%02x`, c)
		default:
			b.WriteByte(byte(c))
		}
	}
	return b.String()
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

var unicodeEscapeDecoder = &decoder{name: "unicodeescape", step: func(s string, i int, final bool, sb *strings.Builder) (int, int, string) {
	if s[i] != '\\' {
		sb.WriteRune(rune(s[i]))
		return 1, 0, ""
	}
	if i+1 >= len(s) {
		if !final {
			return 0, 0, ""
		}
		return 0, 1, "\\ at end of string"
	}
	c := s[i+1]
	if esc, ok := map[byte]byte{'\n': 0, '\\': '\\', '\'': '\'', '"': '"', 'b': '\b', 'f': '\f', 't': '\t', 'n': '\n', 'r': '\r', 'v': '\v', 'a': '\a'}[c]; ok {
		if c != '\n' {
			sb.WriteByte(esc)
		}
		return 2, 0, ""
	}
	switch c {
	case '0', '1', '2', '3', '4', '5', '6', '7':
		v, k := int(c-'0'), i+2
		for ; k < i+4 && k < len(s) && s[k] >= '0' && s[k] <= '7'; k++ {
			v = v*8 + int(s[k]-'0')
		}
		sb.WriteRune(rune(v))
		return k - i, 0, ""
	case 'x', 'u', 'U':
		n := map[byte]int{'x': 2, 'u': 4, 'U': 8}[c]
		what := map[byte]string{'x': `\xXX`, 'u': `\uXXXX`, 'U': `\UXXXXXXXX`}[c]
		v, k := 0, 0
		for ; k < n && i+2+k < len(s) && hexVal(s[i+2+k]) >= 0; k++ {
			v = v<<4 | hexVal(s[i+2+k])
		}
		if k < n {
			if i+2+k == len(s) && !final {
				return 0, 0, ""
			}
			return 0, 2 + k, "truncated " + what + " escape"
		}
		if v > 0x10ffff {
			return 0, 2 + n, "illegal Unicode character"
		}
		writeRune(sb, rune(v))
		return 2 + n, 0, ""
	case 'N':
		// \N{name}, aliases included, as the unicode-escape codec looks names up.
		const malformed = "malformed \\N character escape"
		if i+2 >= len(s) {
			if !final {
				return 0, 0, ""
			}
			return 0, len(s) - i, malformed
		}
		if s[i+2] != '{' {
			return 0, 2, malformed
		}
		end := strings.IndexByte(s[i+3:], '}')
		switch {
		case end < 0:
			if !final {
				return 0, 0, ""
			}
			return 0, len(s) - i, malformed
		case end == 0:
			return 0, 3, malformed
		}
		ch, ok := unicodedb.Lookup(s[i+3:i+3+end], true, false)
		if !ok {
			return 0, 4 + end, "unknown Unicode character name"
		}
		sb.WriteString(ch)
		return 4 + end, 0, ""
	}
	sb.WriteByte('\\')
	sb.WriteByte(c)
	return 2, 0, ""
}}

var rawUnicodeEscapeDecoder = &decoder{name: "rawunicodeescape", step: func(s string, i int, final bool, sb *strings.Builder) (int, int, string) {
	if s[i] != '\\' {
		sb.WriteRune(rune(s[i]))
		return 1, 0, ""
	}
	// A \u or \U escape counts only after an odd run of backslashes.
	k := i
	for k < len(s) && s[k] == '\\' {
		k++
	}
	run := k - i
	if run%2 == 0 || k >= len(s) || s[k] != 'u' && s[k] != 'U' {
		if k >= len(s) && !final && run%2 == 1 {
			return 0, 0, ""
		}
		sb.WriteString(s[i:k])
		return run, 0, ""
	}
	n := map[byte]int{'u': 4, 'U': 8}[s[k]]
	what := map[byte]string{'u': `\uXXXX`, 'U': `\UXXXXXXXX`}[s[k]]
	v, d := 0, 0
	for ; d < n && k+1+d < len(s) && hexVal(s[k+1+d]) >= 0; d++ {
		v = v<<4 | hexVal(s[k+1+d])
	}
	if d < n && k+1+d == len(s) && !final {
		return 0, 0, ""
	}
	if d < n || v > 0x10ffff {
		// The even run before the escape's backslash goes out first; the error starts at it.
		if run > 1 {
			sb.WriteString(s[i : k-1])
			return run - 1, 0, ""
		}
		if d < n {
			return 0, 2 + d, "truncated " + what + " escape"
		}
		return 0, 2 + n, "\\Uxxxxxxxx out of range"
	}
	sb.WriteString(s[i : k-1])
	writeRune(sb, rune(v))
	return run + 1 + n, 0, ""
}}

// bytesEscape is escape_encode: bytes as repr() spells them inside the quotes.
func bytesEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' || c == '\'':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c == '\t':
			b.WriteString(`\t`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c < ' ' || c >= 0x7f:
			fmt.Fprintf(&b, `\x%02x`, c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// escapeDecode is escape_decode: a bytes literal's escapes, decoded.
func escapeDecode(s, errors string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		i++
		if i >= len(s) {
			return "", raise("ValueError", "Trailing \\ in string")
		}
		c := s[i]
		if esc, ok := map[byte]byte{'\n': 0, '\\': '\\', '\'': '\'', '"': '"', 'b': '\b', 'f': '\f', 't': '\t', 'n': '\n', 'r': '\r', 'v': '\v', 'a': '\a'}[c]; ok {
			if c != '\n' {
				b.WriteByte(esc)
			}
			continue
		}
		switch c {
		case '0', '1', '2', '3', '4', '5', '6', '7':
			v := int(c - '0')
			for k := 0; k < 2 && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '7'; k++ {
				i++
				v = v*8 + int(s[i]-'0')
			}
			b.WriteByte(byte(v))
		case 'x':
			if i+2 < len(s)+0 && hexVal(s[i+1]) >= 0 && hexVal(s[i+2]) >= 0 {
				b.WriteByte(byte(hexVal(s[i+1])<<4 | hexVal(s[i+2])))
				i += 2
				continue
			}
			switch errors {
			case "strict":
				return "", raise("ValueError", "invalid \\x escape at position %d", i-1)
			case "replace":
				b.WriteByte('?')
			case "ignore":
			default:
				return "", raise("ValueError", "decoding error; unknown error handling code: %s", errors)
			}
			for k := 0; k < 2 && i+1 < len(s) && hexVal(s[i+1]) >= 0; k++ {
				i++
			}
		default:
			b.WriteByte('\\')
			b.WriteByte(c)
		}
	}
	return b.String(), nil
}

const base64Chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

// utf7Category is RFC 2152's sets: 0 Set D, 1 Set O, 2 whitespace, 3 special.
var utf7Category = [128]byte{
	3, 3, 3, 3, 3, 3, 3, 3, 3, 2, 2, 3, 3, 2, 3, 3,
	3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3,
	2, 1, 1, 1, 1, 1, 1, 0, 0, 0, 1, 3, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 0,
	1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 3, 1, 1, 1,
	1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 3, 3,
}

func isBase64(c rune) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '/'
}

func fromBase64(c byte) uint32 { return uint32(strings.IndexByte(base64Chars, c)) }

// utf7Encode is CPython's UTF-7 encoder, which writes Set O and whitespace directly.
func utf7Encode(rs []rune) string {
	direct := func(c rune) bool { return c > 0 && c < 128 && utf7Category[c] != 3 }
	var out []byte
	inShift := false
	bits, buf := uint(0), uint64(0)
	for _, c := range rs {
		if inShift {
			if direct(c) {
				if bits > 0 {
					out = append(out, base64Chars[(buf<<(6-bits))&0x3f])
					buf, bits = 0, 0
				}
				inShift = false
				if isBase64(c) || c == '-' {
					out = append(out, '-')
				}
				out = append(out, byte(c))
				continue
			}
		} else {
			switch {
			case c == '+':
				out = append(out, '+', '-')
				continue
			case direct(c):
				out = append(out, byte(c))
				continue
			}
			out = append(out, '+')
			inShift = true
		}
		units := []uint64{uint64(c)}
		if c >= 0x10000 {
			c -= 0x10000
			units = []uint64{uint64(0xd800 + c>>10), uint64(0xdc00 + c&0x3ff)}
		}
		for _, u := range units {
			bits += 16
			buf = buf<<16 | u
			for bits >= 6 {
				out = append(out, base64Chars[(buf>>(bits-6))&0x3f])
				bits -= 6
			}
		}
		buf &= 1<<bits - 1
	}
	if bits > 0 {
		out = append(out, base64Chars[(buf<<(6-bits))&0x3f])
	}
	if inShift {
		out = append(out, '-')
	}
	return string(out)
}

// utf7Decode is CPython's UTF-7 decoder (PyUnicode_DecodeUTF7Stateful): liberal, every ASCII byte
// but '+' decoding as itself.
func (r *Runtime) utf7Decode(s, errors string, final bool) (string, int, error) {
	var out []rune
	inShift := false
	var bits uint
	var buf uint64
	var surrogate rune
	start, shiftOut := 0, 0
	handle := func(i, end int, reason string) (int, error) {
		fail := &codecError{"decode", "utf-7", s, start, end, reason}
		switch errors {
		case "strict":
			return 0, fail
		case "ignore":
			return end, nil
		case "replace":
			out = append(out, utf8.RuneError)
			return end, nil
		case "backslashreplace":
			for k := start; k < end; k++ {
				out = append(out, []rune(fmt.Sprintf(`\x%02x`, s[k]))...)
			}
			return end, nil
		case "surrogateescape":
			k := start
			for k < end && k-start < 4 && s[k] >= 0x80 {
				out = append(out, 0xdc00+rune(s[k]))
				k++
			}
			if k == start {
				return 0, fail
			}
			return k, nil
		case "surrogatepass", "xmlcharrefreplace", "namereplace":
			if errors != "surrogatepass" {
				return 0, raise("TypeError", "don't know how to handle UnicodeDecodeError in error callback")
			}
			return 0, fail
		}
		rep, pos, obj, err := r.callErrorHandlerObj(errors, fail, len(s))
		if err != nil {
			return 0, err
		}
		s = obj
		out = append(out, runes(r.m.ReadString(mem.Ref(rep.Payload)))...)
		return pos, nil
	}
	i := 0
	for i < len(s) {
		c := s[i]
		var reason string
		switch {
		case inShift:
			if isBase64(rune(c)) {
				buf = buf<<6 | uint64(fromBase64(c))
				bits += 6
				i++
				if bits >= 16 {
					u := rune(buf >> (bits - 16))
					bits -= 16
					buf &= 1<<bits - 1
					if surrogate != 0 {
						if u >= 0xdc00 && u <= 0xdfff {
							out = append(out, 0x10000+(surrogate-0xd800)<<10+(u-0xdc00))
							surrogate = 0
							continue
						}
						out = append(out, surrogate)
						surrogate = 0
					}
					if u >= 0xd800 && u <= 0xdbff {
						surrogate = u
					} else {
						out = append(out, u)
					}
				}
				continue
			}
			inShift = false
			if bits > 0 {
				if bits >= 6 {
					i++
					reason = "partial character in shift sequence"
				} else if buf != 0 {
					i++
					reason = "non-zero padding bits in shift sequence"
				}
			}
			if reason == "" {
				if surrogate != 0 && c <= 127 && c != '+' {
					out = append(out, surrogate)
				}
				surrogate = 0
				if c == '-' {
					i++
				}
				continue
			}
		case c == '+':
			start = i
			i++
			switch {
			case i < len(s) && s[i] == '-':
				i++
				out = append(out, '+')
				continue
			case i < len(s) && !isBase64(rune(s[i])):
				i++
				reason = "ill-formed sequence"
			default:
				inShift, surrogate, shiftOut, bits, buf = true, 0, len(out), 0, 0
				continue
			}
		case c <= 127:
			i++
			out = append(out, rune(c))
			continue
		default:
			start = i
			i++
			reason = "unexpected special character"
		}
		next, err := handle(i, i, reason)
		if err != nil {
			return "", 0, err
		}
		i = next
	}
	if inShift && final {
		inShift = false
		if surrogate != 0 || bits >= 6 || bits > 0 && buf != 0 {
			next, err := handle(len(s), len(s), "unterminated shift sequence")
			if err != nil {
				return "", 0, err
			}
			if next < len(s) {
				rest, n, err := r.utf7Decode(s[next:], errors, final)
				if err != nil {
					return "", 0, err
				}
				return runeStr(out) + rest, next + n, nil
			}
		}
	}
	consumed := i
	if inShift {
		consumed = start
		out = out[:shiftOut]
	}
	return runeStr(out), consumed, nil
}

// handlerFns are the builtin error handlers codecs.lookup_error returns, by name.
var handlerFns = map[string]int{}

// errorHandlerFns makes CPython's builtin error handlers callable, as codecs.strict_errors and
// the rest: each takes the exception and returns the replacement and where to go on.
func errorHandlerFns() {
	add := func(name string, fn func(r *Runtime, exc Value, kind string, f []Value, start, end int) (Value, error)) {
		fname := name + "_errors"
		if strings.HasPrefix(name, "surrogate") {
			fname = name
		}
		builtins = append(builtins, builtin{name: fname, fn: func(r *Runtime, args []Value) (Value, error) {
			if err := arity(fname, args, 1, 1); err != nil {
				return Value{}, err
			}
			exc := args[0]
			kind := ""
			if exc.Kind == model.KExc {
				kind = uniKind(r.excType(mem.Ref(exc.Payload)))
			}
			if name == "strict" {
				if exc.Kind != model.KExc {
					return Value{}, raise("TypeError", "codec must pass exception instance")
				}
				return Value{}, r.excError(exc)
			}
			var f []Value
			if kind != "" {
				f = r.uniFieldsOf(exc)
			}
			if f == nil {
				return Value{}, raise("TypeError", "don't know how to handle %s in error callback", r.typeName(exc))
			}
			n := 0
			switch {
			case kind != "decode" && f[1].Kind == value.KindString:
				n = runeCount(r.m.ReadString(mem.Ref(f[1].Payload)))
			case kind == "decode" && (f[1].Kind == model.KBytes || f[1].Kind == model.KByteArray):
				n = len(r.bytesOf(f[1]))
			case kind == "decode":
				return Value{}, raise("TypeError", "object attribute must be bytes")
			default:
				return Value{}, raise("TypeError", "object attribute must be unicode")
			}
			start, end := int(int64(f[2].Payload)), int(int64(f[3].Payload))
			start, end = max(0, min(start, n-1)), max(1, min(end, n))
			return fn(r, exc, kind, f, start, end)
		}})
		handlerFns[name] = len(builtins) - 1
	}
	pair := func(r *Runtime, rep Value, err error, pos int) (Value, error) {
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{rep, Int(int64(pos))})
	}
	text := func(r *Runtime, f []Value) []rune { return runes(r.m.ReadString(mem.Ref(f[1].Payload))) }
	add("strict", nil)
	add("ignore", func(r *Runtime, exc Value, kind string, f []Value, start, end int) (Value, error) {
		v, err := r.newStr("")
		return pair(r, v, err, end)
	})
	add("replace", func(r *Runtime, exc Value, kind string, f []Value, start, end int) (Value, error) {
		var v Value
		var err error
		switch kind {
		case "encode":
			v, err = r.newStr(strings.Repeat("?", end-start))
		case "decode":
			v, err = r.newStr("�")
		default:
			v, err = r.newStr(strings.Repeat("�", end-start))
		}
		return pair(r, v, err, end)
	})
	add("backslashreplace", func(r *Runtime, exc Value, kind string, f []Value, start, end int) (Value, error) {
		var sb strings.Builder
		if kind == "decode" {
			b := r.bytesOf(f[1])
			for k := start; k < end; k++ {
				fmt.Fprintf(&sb, `\x%02x`, b[k])
			}
		} else {
			for _, c := range text(r, f)[start:end] {
				sb.WriteString(escapeRune(c))
			}
		}
		v, err := r.newStr(sb.String())
		return pair(r, v, err, end)
	})
	add("namereplace", func(r *Runtime, exc Value, kind string, f []Value, start, end int) (Value, error) {
		if kind != "encode" {
			return Value{}, raise("TypeError", "don't know how to handle %s in error callback", r.typeName(exc))
		}
		var sb strings.Builder
		for _, c := range text(r, f)[start:end] {
			sb.WriteString(nameEscape(c))
		}
		v, err := r.newStr(sb.String())
		return pair(r, v, err, end)
	})
	add("xmlcharrefreplace", func(r *Runtime, exc Value, kind string, f []Value, start, end int) (Value, error) {
		if kind != "encode" {
			return Value{}, raise("TypeError", "don't know how to handle %s in error callback", r.typeName(exc))
		}
		var sb strings.Builder
		for _, c := range text(r, f)[start:end] {
			fmt.Fprintf(&sb, "&#%d;", c)
		}
		v, err := r.newStr(sb.String())
		return pair(r, v, err, end)
	})
	add("surrogateescape", func(r *Runtime, exc Value, kind string, f []Value, start, end int) (Value, error) {
		switch kind {
		case "encode":
			var out []byte
			for _, c := range text(r, f)[start:end] {
				if c < 0xdc80 || c > 0xdcff {
					return Value{}, r.excError(exc)
				}
				out = append(out, byte(c-0xdc00))
			}
			v, err := r.newBytes(string(out))
			return pair(r, v, err, end)
		case "decode":
			b := r.bytesOf(f[1])
			var sb strings.Builder
			k := start
			for k < end && k-start < 4 && b[k] >= 0x80 {
				writeRune(&sb, 0xdc00+rune(b[k]))
				k++
			}
			if k == start {
				return Value{}, r.excError(exc)
			}
			v, err := r.newStr(sb.String())
			return pair(r, v, err, k)
		}
		return Value{}, raise("TypeError", "don't know how to handle %s in error callback", r.typeName(exc))
	})
	add("surrogatepass", func(r *Runtime, exc Value, kind string, f []Value, start, end int) (Value, error) {
		if kind == "translate" {
			return Value{}, raise("TypeError", "don't know how to handle %s in error callback", r.typeName(exc))
		}
		enc := ""
		if f[0].Kind == value.KindString {
			enc = standardEncoding(r.m.ReadString(mem.Ref(f[0].Payload)))
		}
		var e *encoder
		var d *decoder
		switch enc {
		case "utf8":
			e, d = utf8Encoder, utf8Decoder
		case "utf16", "utf16le":
			e, d = utf16LE, utf16LEDec
		case "utf16be":
			e, d = utf16BE, utf16BEDec
		case "utf32", "utf32le":
			e, d = utf32LE, utf32LEDec
		case "utf32be":
			e, d = utf32BE, utf32BEDec
		default:
			return Value{}, r.excError(exc)
		}
		switch kind {
		case "encode":
			var out []byte
			for _, c := range text(r, f)[start:end] {
				if !isSurrogate(c) {
					return Value{}, r.excError(exc)
				}
				out = e.surr(out, c)
			}
			v, err := r.newBytes(string(out))
			return pair(r, v, err, end)
		case "decode":
			c, n := d.surr(r.bytesOf(f[1]), start)
			if n == 0 {
				return Value{}, r.excError(exc)
			}
			v, err := r.newStr(runeString(c))
			return pair(r, v, err, start+n)
		}
		return Value{}, raise("TypeError", "don't know how to handle %s in error callback", r.typeName(exc))
	})
}

// warnInvalidEscape raises the DeprecationWarning CPython's escape decoders raise for the first
// escape a string literal would not accept: an unknown letter, or an octal escape above \377.
func (r *Runtime) warnInvalidEscape(s string) error {
	for i := 0; i+1 < len(s); i++ {
		if s[i] != '\\' {
			continue
		}
		i++
		c := s[i]
		switch {
		case strings.IndexByte("\n\\'\"abfnrtvxuUN", c) >= 0:
		case c >= '0' && c <= '7':
			if c >= '4' && i+2 < len(s) && s[i+1] >= '0' && s[i+1] <= '7' && s[i+2] >= '0' && s[i+2] <= '7' {
				return r.warn("DeprecationWarning", "invalid octal escape sequence '\\"+s[i:i+3]+"'")
			}
			for k := 0; k < 2 && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '7'; k++ {
				i++
			}
		default:
			return r.warn("DeprecationWarning", "invalid escape sequence '\\"+string(rune(c))+"'")
		}
	}
	return nil
}

// dropCodecCache forgets every codec lookup.
func (r *Runtime) dropCodecCache() {
	for _, v := range r.codecCache {
		r.disown(v)
	}
	r.codecCache = nil
}

func init() { lazyInits = append(lazyInits, lazyInit12) }
