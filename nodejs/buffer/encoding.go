package buffer

import (
	"encoding/base64"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/textcodec"
)

// Node's Buffer encodings (lib/buffer.js encodingOps over src/node_buffer.cc and nbytes), on the
// WTF-8 strings warp hands Go, where a lone surrogate is a 3-byte sequence.

type encoding int

const (
	encUTF8 encoding = iota
	encUCS2
	encLatin1
	encASCII
	encBase64
	encBase64URL
	encHex
)

// names are the canonical names, as normalizeEncoding returns them.
var encNames = [...]string{encUTF8: "utf8", encUCS2: "utf16le", encLatin1: "latin1", encASCII: "ascii",
	encBase64: "base64", encBase64URL: "base64url", encHex: "hex"}

// getEncoding is lib/buffer.js's getEncodingOps: the encoding a name names, any case, with its
// aliases.
func getEncoding(name string) (encoding, bool) {
	switch len(name) {
	case 3:
		if strings.EqualFold(name, "hex") {
			return encHex, true
		}
	case 4:
		switch strings.ToLower(name) {
		case "utf8":
			return encUTF8, true
		case "ucs2":
			return encUCS2, true
		}
	case 5:
		switch strings.ToLower(name) {
		case "utf-8":
			return encUTF8, true
		case "ascii":
			return encASCII, true
		case "ucs-2":
			return encUCS2, true
		}
	case 6:
		switch strings.ToLower(name) {
		case "latin1", "binary":
			return encLatin1, true
		case "base64":
			return encBase64, true
		}
	case 7:
		if strings.EqualFold(name, "utf16le") {
			return encUCS2, true
		}
	case 8:
		if strings.EqualFold(name, "utf-16le") {
			return encUCS2, true
		}
	case 9:
		if strings.EqualFold(name, "base64url") {
			return encBase64URL, true
		}
	}
	return 0, false
}

// normalizeEncoding is internal/util's normalizeEncoding: null, undefined and ” are utf8; a
// non-string names none.
func normalizeEncoding(v js.Value) (encoding, bool) {
	if v.IsNullish() {
		return encUTF8, true
	}
	if !v.IsString() {
		return 0, false
	}
	if v.EqualsString("") {
		return encUTF8, true
	}
	return getEncoding(v.String())
}

// unitLen is a string's length in UTF-16 code units, as JS counts it.
func unitLen(s string) int { return wtf8.CountUnits(s) }

// byteLength is ops.byteLength: the bytes a string takes in e, as node counts them before writing
// (base64 and hex from the string's length).
func byteLength(s string, e encoding) int {
	if e == encUTF8 {
		return len(s) // a lone surrogate's 3 WTF-8 bytes are the 3 of the U+FFFD written for it
	}
	return unitsByteLength(s, unitLen(s), e)
}

// unitsByteLength is byteLength of s, n units long.
func unitsByteLength(s string, n int, e encoding) int {
	switch e {
	case encUTF8:
		return len(s)
	case encUCS2:
		return n * 2
	case encLatin1, encASCII:
		return n
	case encBase64, encBase64URL:
		// a final '=' byte is a final '=' unit: no other unit's WTF-8 ends in an ASCII byte
		if n > 0 && s[len(s)-1] == '=' {
			n--
			if n > 1 && s[len(s)-2] == '=' {
				n--
			}
		}
		return int(uint32(n*3) >> 2)
	case encHex:
		return int(uint32(n) >> 1)
	}
	return 0
}

// write is ops.write: s into dst in e, as much as fits (whole characters for UTF-8 and UTF-16), and
// the bytes written.
func write(dst []byte, s string, e encoding) int {
	switch e {
	case encUTF8:
		if len(s) <= len(dst) && strings.IndexByte(s, 0xED) < 0 {
			// No 0xED, so no surrogate (U+D800-DFFF is ED A0-BF xx): the WTF-8 bytes are the UTF-8.
			return copy(dst, s)
		}
		n := 0
		for i := 0; i < len(s); {
			r, size := wtf8.DecodeRuneInString(s[i:])
			var buf [4]byte
			var enc []byte
			if r >= 0xD800 && r <= 0xDFFF {
				enc = []byte{0xEF, 0xBF, 0xBD}
			} else {
				enc = buf[:utf8.EncodeRune(buf[:], r)]
			}
			if n+len(enc) > len(dst) {
				break
			}
			copy(dst[n:], enc)
			n += len(enc)
			i += size
		}
		return n
	case encUCS2:
		n := 0
		for it := wtf8.NewUnits(s, 0); n+2 <= len(dst); n += 2 {
			u, ok := it.Next()
			if !ok {
				break
			}
			dst[n] = byte(u)
			dst[n+1] = byte(u >> 8)
		}
		return n
	case encLatin1, encASCII:
		if p := s[:min(len(s), len(dst))]; wtf8.IsASCII(p) {
			return copy(dst, p)
		}
		n := 0
		for it := wtf8.NewUnits(s, 0); n < len(dst); n++ {
			u, ok := it.Next()
			if !ok {
				break
			}
			dst[n] = byte(u)
		}
		return n
	case encBase64, encBase64URL:
		return base64DecodeInto(dst, s)
	case encHex:
		return hexDecodeInto(dst, s)
	}
	return 0
}

// lowBytes reads a WTF-8 string's UTF-16 units as nbytes' decoders read a two-byte string, each as
// its low byte (static_cast<uint8_t>(src[i])).
type lowBytes struct {
	s   string
	i   int
	low int // a supplementary character's second unit, when it is still to read; else -1
}

func (r *lowBytes) next() (byte, bool) {
	if r.low >= 0 {
		c := byte(r.low)
		r.low = -1
		return c, true
	}
	if r.i >= len(r.s) {
		return 0, false
	}
	if c := r.s[r.i]; c < 0x80 {
		r.i++
		return c, true
	}
	c, n := wtf8.DecodeRuneInString(r.s[r.i:])
	r.i += n
	if c > 0xFFFF {
		c -= 0x10000
		r.low = int(c & 0xFF) // DC00 + (c & 0x3FF)
		return byte(0xD800 + c>>10), true
	}
	return byte(c), true
}

// hexDecodeInto is nbytes' HexDecode into dst: pairs of hex digits up to the first pair that is not.
func hexDecodeInto(dst []byte, s string) int {
	n, i := 0, 0
	for ; i+1 < len(s) && n < len(dst) && s[i]|s[i+1] < 0x80; i += 2 {
		hi, lo := unhex(s[i]), unhex(s[i+1])
		if hi < 0 || lo < 0 {
			return n
		}
		dst[n] = byte(hi<<4 | lo)
		n++
	}
	r := lowBytes{s: s, i: i, low: -1}
	for n < len(dst) {
		a, ok := r.next()
		if !ok {
			break
		}
		b, ok := r.next()
		if !ok {
			break
		}
		hi, lo := unhex(a), unhex(b)
		if hi < 0 || lo < 0 {
			break
		}
		dst[n] = byte(hi<<4 | lo)
		n++
	}
	return n
}

func unhex(c byte) int {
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

const (
	b64Pad   = 64 // '='
	b64Other = 65
)

// unbase64 is nbytes' table: both alphabets, '=' and anything else.
var unbase64 = func() (t [256]uint8) {
	for i := range t {
		t[i] = b64Other
	}
	for i := range 26 {
		t['A'+i], t['a'+i] = uint8(i), uint8(26+i)
	}
	for i := range 10 {
		t['0'+i] = uint8(52 + i)
	}
	t['+'], t['-'], t['/'], t['_'], t['='] = 62, 62, 63, 63, b64Pad
	return t
}()

// base64DecodeInto is nbytes' Base64Decode into dst: characters outside both alphabets are skipped, a
// '=' or the end stops it, and a final group of fewer than four characters gives what it can. Whole
// groups of ASCII alphabet characters decode straight from the bytes (Base64DecodeFast), the rest
// one group at a time (Base64DecodeGroupSlow).
func base64DecodeInto(dst []byte, s string) int {
	r := lowBytes{s: s, low: -1}
	k := 0
	for k < len(dst) {
		if r.low < 0 {
			i := r.i
			for i+8 <= len(s) && k+6 <= len(dst) {
				g, d := s[i:i+8], dst[k:k+6]
				a0, a1, a2, a3 := unbase64[g[0]], unbase64[g[1]], unbase64[g[2]], unbase64[g[3]]
				a4, a5, a6, a7 := unbase64[g[4]], unbase64[g[5]], unbase64[g[6]], unbase64[g[7]]
				if a0|a1|a2|a3|a4|a5|a6|a7 >= b64Pad {
					break
				}
				v := uint64(a0)<<42 | uint64(a1)<<36 | uint64(a2)<<30 | uint64(a3)<<24 |
					uint64(a4)<<18 | uint64(a5)<<12 | uint64(a6)<<6 | uint64(a7)
				d[0], d[1], d[2], d[3], d[4], d[5] = byte(v>>40), byte(v>>32), byte(v>>24), byte(v>>16), byte(v>>8), byte(v)
				i += 8
				k += 6
			}
			for i+4 <= len(s) && k+3 <= len(dst) {
				g, d := s[i:i+4], dst[k:k+3]
				a, b, c, e := unbase64[g[0]], unbase64[g[1]], unbase64[g[2]], unbase64[g[3]]
				if a|b|c|e >= b64Pad {
					break
				}
				d[0], d[1], d[2] = a<<2|b>>4, b<<4|c>>2, c<<6|e
				i += 4
				k += 3
			}
			r.i = i
		}
		n, more := r.base64Group(dst[k:])
		k += n
		if !more {
			break
		}
	}
	return k
}

// base64Group decodes the next group of four alphabet characters into dst, as much of it as fits,
// and whether decoding goes on: not when a '=' or the end stopped it, or dst is full.
func (r *lowBytes) base64Group(dst []byte) (int, bool) {
	var prev uint8
	k := 0
	for j := range 4 {
		v, ok := r.base64Value()
		if !ok {
			return k, false
		}
		switch j {
		case 1:
			dst[k] = prev<<2 | v>>4
			k++
		case 2:
			dst[k] = prev<<4 | v>>2
			k++
		case 3:
			dst[k] = prev<<6 | v
			k++
		}
		if k >= len(dst) {
			return k, false
		}
		prev = v
	}
	return k, true
}

// base64Value is the next alphabet character's value, false at a '=' or the end.
func (r *lowBytes) base64Value() (uint8, bool) {
	for {
		c, ok := r.next()
		if !ok {
			return 0, false
		}
		if v := unbase64[c]; v < b64Pad {
			return v, true
		}
		if c == '=' {
			return 0, false
		}
	}
}

// slice is ops.slice: src decoded from e as a JS string.
func slice(src []byte, e encoding) string {
	switch e {
	case encUTF8:
		return textcodec.DecodeUTF8NoBOM(src)
	case encUCS2:
		units := make([]uint16, len(src)/2)
		for i := range units {
			units[i] = uint16(src[2*i]) | uint16(src[2*i+1])<<8
		}
		return wtf8.Encode(units)
	case encLatin1:
		return latin1String(src, 0xFF)
	case encASCII:
		return latin1String(src, 0x7F)
	case encBase64:
		return base64.StdEncoding.EncodeToString(src)
	case encBase64URL:
		return base64.RawURLEncoding.EncodeToString(src)
	case encHex:
		const digits = "0123456789abcdef"
		out := make([]byte, 2*len(src))
		for i, c := range src {
			out[2*i] = digits[c>>4]
			out[2*i+1] = digits[c&15]
		}
		return string(out)
	}
	return ""
}

// latin1String is each byte, masked, as a character.
func latin1String(src []byte, mask byte) string {
	ascii := true
	for _, c := range src {
		if c&mask >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii && mask == 0xFF {
		return string(src)
	}
	b := make([]byte, 0, len(src)*2)
	for _, c := range src {
		b = utf8.AppendRune(b, rune(c&mask))
	}
	return string(b)
}

// needleBytes is a search string as the bytes indexOf looks for in e.
func needleBytes(s string, e encoding) []byte {
	switch e {
	case encUTF8:
		buf := make([]byte, byteLength(s, e))
		return buf[:write(buf, s, e)]
	case encUCS2:
		buf := make([]byte, unitLen(s)*2)
		return buf[:write(buf, s, e)]
	case encLatin1, encASCII:
		buf := make([]byte, unitLen(s))
		return buf[:write(buf, s, e)]
	}
	buf := make([]byte, byteLength(s, e))
	return buf[:write(buf, s, e)]
}
