package buffer

import "strings"

// StringCodec converts between strings and bytes in one of Buffer's encodings, for modules written in
// Go: Decode is Buffer.from(s, enc)'s bytes, Encode is buf.toString(enc).
type StringCodec interface {
	DecodeAppend(string, []byte) []byte
	Encode([]byte) string
	Decode(s string) []byte
}

type codec struct{ e encoding }

// StringCodecByName is the codec of a Buffer encoding name (any case, with its aliases), nil for
// an unknown one.
func StringCodecByName(name string) StringCodec {
	e, ok := getEncoding(name)
	if !ok {
		return nil
	}
	return codec{e}
}

func (c codec) Decode(s string) []byte { return c.DecodeAppend(s, nil) }

func (c codec) DecodeAppend(s string, b []byte) []byte {
	if c.e == encUTF8 && strings.IndexByte(s, 0xED) < 0 {
		return append(b, s...) // no surrogate: the bytes are the UTF-8 (write's direct copy)
	}
	var room int
	switch c.e {
	case encUTF8:
		room = len(s)
	case encUCS2:
		room = 2 * unitLen(s)
	case encLatin1, encASCII:
		room = unitLen(s)
	case encBase64, encBase64URL:
		room = unitLen(s)*3/4 + 3
	case encHex:
		room = unitLen(s) / 2
	}
	n := len(b)
	b = append(b, make([]byte, room)...)
	return b[:n+write(b[n:], s, c.e)]
}

func (c codec) Encode(b []byte) string { return slice(b, c.e) }
