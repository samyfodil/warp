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
	switch e {
	case encUTF8:
		return len(s) // a lone surrogate's 3 WTF-8 bytes are the 3 of the U+FFFD written for it
	case encUCS2:
		return unitLen(s) * 2
	case encLatin1, encASCII:
		return unitLen(s)
	case encBase64, encBase64URL:
		n := unitLen(s)
		units := wtf8.Decode(s)
		if n > 0 && units[n-1] == '=' {
			n--
		}
		if n > 1 && units[n-1] == '=' {
			n--
		}
		return int(uint32(n*3) >> 2)
	case encHex:
		return int(uint32(unitLen(s)) >> 1)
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
		units := wtf8.Decode(s)
		n := min(len(units), len(dst)/2)
		for i := 0; i < n; i++ {
			dst[2*i] = byte(units[i])
			dst[2*i+1] = byte(units[i] >> 8)
		}
		return 2 * n
	case encLatin1, encASCII:
		units := wtf8.Decode(s)
		n := min(len(units), len(dst))
		for i := 0; i < n; i++ {
			dst[i] = byte(units[i])
		}
		return n
	case encBase64, encBase64URL:
		return base64DecodeInto(dst, s)
	case encHex:
		units := wtf8.Decode(s)
		n := 0
		for i := 0; i+1 < len(units) && n < len(dst); i += 2 {
			hi, lo := unhex(units[i]), unhex(units[i+1])
			if hi < 0 || lo < 0 {
				break
			}
			dst[n] = byte(hi<<4 | lo)
			n++
		}
		return n
	}
	return 0
}

func unhex(c uint16) int {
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

// unbase64 is nbytes' table: both alphabets, 64 or more for anything else.
func unbase64(c uint16) uint8 {
	switch {
	case c >= 'A' && c <= 'Z':
		return uint8(c - 'A')
	case c >= 'a' && c <= 'z':
		return uint8(c-'a') + 26
	case c >= '0' && c <= '9':
		return uint8(c-'0') + 52
	case c == '+' || c == '-':
		return 62
	case c == '/' || c == '_':
		return 63
	}
	return 64
}

// base64DecodeInto is nbytes' Base64Decode into dst: characters outside both alphabets are skipped, a
// '=' or the end stops it, and a final group of fewer than four characters gives what it can.
func base64DecodeInto(dst []byte, s string) int {
	units := wtf8.Decode(s)
	i, k := 0, 0
	next := func() (uint8, bool) {
		for i < len(units) {
			c := units[i]
			i++
			if v := unbase64(c); v < 64 {
				return v, true
			}
			if c == '=' {
				return 0, false
			}
		}
		return 0, false
	}
	for k < len(dst) {
		a, ok := next()
		if !ok {
			break
		}
		b, ok := next()
		if !ok {
			break
		}
		dst[k] = a<<2 | b>>4
		k++
		if k >= len(dst) {
			break
		}
		c, ok := next()
		if !ok {
			break
		}
		dst[k] = b<<4 | c>>2
		k++
		if k >= len(dst) {
			break
		}
		d, ok := next()
		if !ok {
			break
		}
		dst[k] = c<<6 | d
		k++
	}
	return k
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
