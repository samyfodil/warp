package builtin

import (
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
)

// internalBinding('encoding_binding') (src/encoding_binding.cc): UTF-8 encoding into and out of
// buffers for TextEncoder / TextDecoder, latin1 decoding, and IDNA.

func init() {
	RegisterBinding("encoding_binding", encodingBinding)
}

func encodingBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	prim, err := Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	u32, err := prim.Get("Uint32Array")
	if err != nil {
		return js.Value{}, err
	}
	u8, err := prim.Get("Uint8Array")
	if err != nil {
		return js.Value{}, err
	}
	two, err := r.ToValue(2)
	if err != nil {
		return js.Value{}, err
	}
	results, err := r.New(u32, two)
	if err != nil {
		return js.Value{}, err
	}
	bufferArg := func(v js.Value, what string) ([]byte, error) {
		b, ok := r.Bytes(v)
		if !ok {
			return nil, nerrors.Throw(nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_ARG_TYPE", "The \""+what+"\" argument must be an instance of SharedArrayBuffer, ArrayBuffer or ArrayBufferView."))
		}
		return b, nil
	}
	fns := map[string]js.Func{
		// encodeInto(source, dest): as much of source as fits in dest, whole code points only;
		// encodeIntoResults gets the UTF-16 units read and the bytes written.
		"encodeInto": func(call js.FunctionCall) (js.Value, error) {
			src := call.Argument(0).String()
			dst, ok := r.Bytes(call.Argument(1))
			if !ok {
				return js.Value{}, nerrors.Throw(r.NewError("TypeError", "encodeInto: dest is not a Uint8Array"))
			}
			read, written := 0, 0
			for _, c := range src {
				n := utf8.RuneLen(c)
				if n < 0 {
					c, n = utf8.RuneError, 3
				}
				if written+n > len(dst) {
					break
				}
				utf8.EncodeRune(dst[written:], c)
				written += n
				read++
				if c >= 0x10000 {
					read++
				}
			}
			if err := results.Set("0", read); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, results.Set("1", written)
		},
		"encodeUtf8String": func(call js.FunctionCall) (js.Value, error) {
			s := strings.ToValidUTF8(call.Argument(0).String(), "�")
			n, err := r.ToValue(len(s))
			if err != nil {
				return js.Value{}, err
			}
			out, err := r.New(u8, n)
			if err != nil {
				return js.Value{}, err
			}
			b, _ := r.Bytes(out)
			copy(b, s)
			return out, nil
		},
		// decodeUTF8(input, ignoreBOM, fatal).
		"decodeUTF8": func(call js.FunctionCall) (js.Value, error) {
			b, err := bufferArg(call.Argument(0), "list")
			if err != nil {
				return js.Value{}, err
			}
			s, ok := decodeUTF8(b, call.Argument(1).ToBoolean(), call.Argument(2).ToBoolean())
			if !ok {
				return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "TypeError", "ERR_ENCODING_INVALID_ENCODED_DATA", "The encoded data was not valid for encoding utf-8"))
			}
			return r.ToValue(s)
		},
		// decodeLatin1(input, ignoreBOM, fatal): each byte its own code point.
		"decodeLatin1": func(call js.FunctionCall) (js.Value, error) {
			b, err := bufferArg(call.Argument(0), "input")
			if err != nil {
				return js.Value{}, err
			}
			if call.Argument(1).ToBoolean() && len(b) > 0 && b[0] == 0xFF {
				b = b[1:]
			}
			var sb strings.Builder
			for _, c := range b {
				sb.WriteRune(rune(c))
			}
			return r.ToValue(sb.String())
		},
		// toASCII and toUnicode are UTS #46 with the URL Standard's flags (ada::idna); a domain
		// ToASCII refuses is "".
		"toASCII": func(call js.FunctionCall) (js.Value, error) {
			out, _ := whatwgurl.DomainToASCII(call.Argument(0).String())
			return r.ToValue(out)
		},
		"toUnicode": func(call js.FunctionCall) (js.Value, error) {
			return r.ToValue(whatwgurl.DomainToUnicode(call.Argument(0).String()))
		},
	}
	// encoding_binding.cc's order.
	for _, name := range []string{"encodeInto", "encodeUtf8String", "decodeUTF8", "toASCII", "toUnicode", "decodeLatin1"} {
		if err := goutil.SetFunc(r, o, name, fns[name]); err != nil {
			return js.Value{}, err
		}
	}
	return o, o.Set("encodeIntoResults", results)
}

// decodeUTF8 is the Encoding Standard's UTF-8 decode: a leading BOM dropped unless ignoreBOM, each
// maximal ill-formed subsequence one U+FFFD, or with fatal, ok false at the first.
func decodeUTF8(b []byte, ignoreBOM, fatal bool) (string, bool) {
	if !ignoreBOM && len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		b = b[3:]
	}
	if utf8.Valid(b) {
		return string(b), true
	}
	var sb strings.Builder
	var cp rune
	needed, seen := 0, 0
	lower, upper := byte(0x80), byte(0xBF)
	for i := 0; i < len(b); {
		c := b[i]
		if needed == 0 {
			i++
			switch {
			case c <= 0x7F:
				sb.WriteByte(c)
			case c >= 0xC2 && c <= 0xDF:
				needed, cp = 1, rune(c&0x1F)
			case c >= 0xE0 && c <= 0xEF:
				if c == 0xE0 {
					lower = 0xA0
				} else if c == 0xED {
					upper = 0x9F
				}
				needed, cp = 2, rune(c&0xF)
			case c >= 0xF0 && c <= 0xF4:
				if c == 0xF0 {
					lower = 0x90
				} else if c == 0xF4 {
					upper = 0x8F
				}
				needed, cp = 3, rune(c&0x7)
			default:
				if fatal {
					return "", false
				}
				sb.WriteRune(utf8.RuneError)
			}
			continue
		}
		if c < lower || c > upper {
			// The byte starts over: it is not consumed.
			cp, needed, seen, lower, upper = 0, 0, 0, 0x80, 0xBF
			if fatal {
				return "", false
			}
			sb.WriteRune(utf8.RuneError)
			continue
		}
		i++
		lower, upper = 0x80, 0xBF
		cp = cp<<6 | rune(c&0x3F)
		seen++
		if seen == needed {
			sb.WriteRune(cp)
			cp, needed, seen = 0, 0, 0
		}
	}
	if needed != 0 {
		if fatal {
			return "", false
		}
		sb.WriteRune(utf8.RuneError)
	}
	return sb.String(), true
}
