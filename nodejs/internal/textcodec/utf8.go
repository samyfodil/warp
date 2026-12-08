// Package textcodec is the Encoding Standard's UTF-8 in Go: decoding with its exact replacement of
// ill-formed input, as TextDecoder, Blob.text() and Body.text() decode.
package textcodec

import "unicode/utf8"

// UTF8Decoder is the Encoding Standard's UTF-8 decoder, fed in pieces: a sequence split between two
// Decode calls is decoded whole.
type UTF8Decoder struct {
	// Fatal makes ill-formed input an error rather than U+FFFD.
	Fatal bool
	// IgnoreBOM keeps a leading byte order mark as U+FEFF.
	IgnoreBOM bool

	pending  [4]byte
	npending int
	sawStart bool // past the stream's start (where a BOM is stripped)
}

// Decode decodes p, keeping an incomplete trailing sequence for the next call unless last. ok is
// false when Fatal and p is ill-formed.
func (d *UTF8Decoder) Decode(p []byte, last bool) (s string, ok bool) {
	b, ok := d.DecodeBytes(p, last)
	return string(b), ok
}

// DecodeBytes is Decode's string as UTF-8 bytes: p itself, less a leading BOM, when p is well-formed
// and nothing is pending.
func (d *UTF8Decoder) DecodeBytes(p []byte, last bool) (b []byte, ok bool) {
	if d.npending == 0 && utf8.Valid(p) {
		// Well-formed input, every sequence complete: the decode is the bytes themselves, less a
		// leading BOM.
		if !d.sawStart && len(p) > 0 {
			d.sawStart = true
			if !d.IgnoreBOM && len(p) >= 3 && p[0] == 0xEF && p[1] == 0xBB && p[2] == 0xBF {
				p = p[3:]
			}
		}
		if last {
			d.sawStart = false
		}
		return p, true
	}
	in := p
	if d.npending > 0 {
		in = append(append([]byte(nil), d.pending[:d.npending]...), p...)
		d.npending = 0
	}
	out := make([]byte, 0, len(in))
	i := 0
	for i < len(in) {
		c := in[i]
		if c < 0x80 {
			out = append(out, c)
			i++
			continue
		}
		n, lo, hi := seqLen(c)
		if n == 0 {
			if d.Fatal {
				return nil, false
			}
			out = append(out, "\uFFFD"...)
			i++
			continue
		}
		j := 1
		for ; j < n && i+j < len(in); j++ {
			b := in[i+j]
			if j == 1 {
				if b < lo || b > hi {
					break
				}
			} else if b < 0x80 || b > 0xBF {
				break
			}
		}
		if j == n {
			out = append(out, in[i:i+n]...)
			i += n
			continue
		}
		if i+j == len(in) && !last {
			d.npending = copy(d.pending[:], in[i:])
			break
		}
		if d.Fatal {
			return nil, false
		}
		out = append(out, "\uFFFD"...) // one U+FFFD for the maximal subpart
		i += j
	}
	if !d.sawStart && len(out) > 0 {
		d.sawStart = true
		if !d.IgnoreBOM && len(out) >= 3 && out[0] == 0xEF && out[1] == 0xBB && out[2] == 0xBF {
			out = out[3:]
		}
	}
	if last {
		d.npending, d.sawStart = 0, false
	}
	return out, true
}

// seqLen is a lead byte's sequence length and the range its second byte must fall in; n is 0 for a
// byte that cannot start one.
func seqLen(c byte) (n int, lo, hi byte) {
	switch {
	case c >= 0xC2 && c <= 0xDF:
		return 2, 0x80, 0xBF
	case c == 0xE0:
		return 3, 0xA0, 0xBF
	case c >= 0xE1 && c <= 0xEC, c == 0xEE, c == 0xEF:
		return 3, 0x80, 0xBF
	case c == 0xED:
		return 3, 0x80, 0x9F
	case c == 0xF0:
		return 4, 0x90, 0xBF
	case c >= 0xF1 && c <= 0xF3:
		return 4, 0x80, 0xBF
	case c == 0xF4:
		return 4, 0x80, 0x8F
	}
	return 0, 0, 0
}

// DecodeUTF8 decodes all of p as UTF-8 with replacement, a leading BOM stripped (TextDecoder's
// default, and Body.text()'s).
func DecodeUTF8(p []byte) string {
	if utf8.Valid(p) {
		if len(p) >= 3 && p[0] == 0xEF && p[1] == 0xBB && p[2] == 0xBF {
			p = p[3:]
		}
		return string(p)
	}
	var d UTF8Decoder
	s, _ := d.Decode(p, true)
	return s
}

// DecodeUTF8NoBOM decodes all of p as UTF-8 with replacement, a leading BOM kept ("UTF-8 decode
// without BOM").
func DecodeUTF8NoBOM(p []byte) string {
	if utf8.Valid(p) {
		return string(p)
	}
	d := UTF8Decoder{IgnoreBOM: true}
	s, _ := d.Decode(p, true)
	return s
}
