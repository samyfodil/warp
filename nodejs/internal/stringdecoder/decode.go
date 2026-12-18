// Package stringdecoder is node's src/string_decoder.cc, the decoder of
// internalBinding('string_decoder'): a byte stream into strings, no character split across chunks.
package stringdecoder

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
)

// A decoder's state is kSize bytes (node's src/string_decoder.cc): up to four bytes of an
// incomplete character, how many more it needs, how many are buffered, and the encoding.
const (
	IncompleteStart = 0
	IncompleteEnd   = 4
	MissingBytes    = 4
	BufferedBytes   = 5
	EncodingField   = 6
	NumFields       = 7
	Size            = NumFields
)

// State is a decoder's state.
type State = [Size]byte

// node's enum encoding.
const (
	encASCII = iota
	encUTF8
	encBase64
	encUCS2
	encLatin1
	encHex
	encBuffer
	encBase64URL
)

func makeString(r *js.Runtime, data []byte, enc byte) (js.Value, error) {
	if int(enc) >= len(nodeutil.Encodings) || enc == encBuffer {
		enc = encUTF8
	}
	name, err := r.ToValue(nodeutil.Encodings[enc])
	if err != nil {
		return js.Value{}, err
	}
	return buffer.EncodeBytes(r, data, name)
}

func concat(r *js.Runtime, a, b js.Value) (js.Value, error) {
	return r.ToValue(a.String() + b.String())
}

// UTF8State is the state of a new UTF-8 decoder.
func UTF8State() (st State) {
	st[EncodingField] = encUTF8
	return st
}

// Decode is StringDecoder::DecodeData: data decoded, an incomplete character at its end kept in st.
func Decode(r *js.Runtime, st *State, data []byte) (js.Value, error) {
	enc := st[EncodingField]
	if enc != encUTF8 && enc != encUCS2 && enc != encBase64 && enc != encBase64URL {
		return makeString(r, data, enc)
	}
	var prepend js.Value
	havePrepend := false
	var err error
	if st[MissingBytes] > 0 {
		if enc == encUTF8 {
			// An incomplete character cut short by a byte that is not a continuation byte: keep the
			// bytes it has, and let the new byte start a new character.
			for i := 0; i < len(data) && i < int(st[MissingBytes]); i++ {
				if data[i]&0xC0 != 0x80 {
					st[MissingBytes] = 0
					copy(st[int(st[BufferedBytes]):], data[:i])
					st[BufferedBytes] += byte(i)
					data = data[i:]
					break
				}
			}
		}
		found := min(len(data), int(st[MissingBytes]))
		copy(st[int(st[BufferedBytes]):], data[:found])
		data = data[found:]
		st[MissingBytes] -= byte(found)
		st[BufferedBytes] += byte(found)
		if st[MissingBytes] == 0 {
			if prepend, err = makeString(r, append([]byte(nil), st[:st[BufferedBytes]]...), enc); err != nil {
				return js.Value{}, err
			}
			havePrepend = true
			st[BufferedBytes] = 0
		}
	}
	var body js.Value
	if len(data) == 0 {
		if havePrepend {
			return prepend, nil
		}
		return r.ToValue("")
	}
	n := len(data)
	switch {
	case enc == encUTF8 && data[n-1]&0x80 != 0:
		for i := n - 1; ; i-- {
			st[BufferedBytes]++
			if data[i]&0xC0 == 0x80 {
				if st[BufferedBytes] >= 4 || i == 0 {
					st[BufferedBytes] = 0
					break
				}
				continue
			}
			switch {
			case data[i]&0xE0 == 0xC0:
				st[MissingBytes] = 2
			case data[i]&0xF0 == 0xE0:
				st[MissingBytes] = 3
			case data[i]&0xF8 == 0xF0:
				st[MissingBytes] = 4
			default:
				st[BufferedBytes] = 0
			}
			if st[BufferedBytes] == 0 {
				break
			}
			if st[BufferedBytes] >= st[MissingBytes] {
				st[MissingBytes] = 0
				st[BufferedBytes] = 0
			}
			st[MissingBytes] -= st[BufferedBytes]
			break
		}
	case enc == encUCS2:
		if n%2 == 1 {
			st[BufferedBytes], st[MissingBytes] = 1, 1
		} else if data[n-1]&0xFC == 0xD8 {
			st[BufferedBytes], st[MissingBytes] = 2, 2
		}
	case enc == encBase64 || enc == encBase64URL:
		st[BufferedBytes] = byte(n % 3)
		if st[BufferedBytes] > 0 {
			st[MissingBytes] = 3 - st[BufferedBytes]
		}
	}
	if b := int(st[BufferedBytes]); b > 0 {
		n -= b
		copy(st[IncompleteStart:], data[n:n+b])
	}
	if n > 0 {
		body, err = makeString(r, data[:n], enc)
	} else {
		body, err = r.ToValue("")
	}
	if err != nil {
		return js.Value{}, err
	}
	if havePrepend {
		return concat(r, prepend, body)
	}
	return body, nil
}

// Flush is StringDecoder::FlushData: what st holds, decoded, and st emptied.
func Flush(r *js.Runtime, st *State) (js.Value, error) {
	enc := st[EncodingField]
	if enc == encUCS2 && st[BufferedBytes]%2 == 1 {
		st[MissingBytes]--
		st[BufferedBytes]--
	}
	if st[BufferedBytes] == 0 {
		return r.ToValue("")
	}
	s, err := makeString(r, append([]byte(nil), st[:st[BufferedBytes]]...), enc)
	if err != nil {
		return js.Value{}, err
	}
	st[MissingBytes] = 0
	st[BufferedBytes] = 0
	return s, nil
}

// decodeInto runs Decode or Flush on the state held in the bytes of stateV, a Buffer of Size bytes,
// writing it back after (the string's allocation may have moved the bytes).
func decodeInto(r *js.Runtime, stateV js.Value, f func(*State) (js.Value, error)) (js.Value, error) {
	b, ok := r.Bytes(stateV)
	if !ok || len(b) < Size {
		return js.Value{}, r.ThrowTypeError("invalid StringDecoder state")
	}
	var st State
	copy(st[:], b)
	s, err := f(&st)
	if err != nil {
		return js.Value{}, err
	}
	b, _ = r.Bytes(stateV)
	copy(b, st[:])
	return s, nil
}

// DecodeBuffer is the binding's decode(state, buf).
func DecodeBuffer(r *js.Runtime, stateV, buf js.Value) (js.Value, error) {
	data, ok := r.Bytes(buf)
	if !ok {
		return js.Value{}, r.ThrowTypeError("The \"buf\" argument must be an ArrayBufferView")
	}
	data = append([]byte(nil), data...)
	return decodeInto(r, stateV, func(st *State) (js.Value, error) { return Decode(r, st, data) })
}

// FlushBuffer is the binding's flush(state).
func FlushBuffer(r *js.Runtime, stateV js.Value) (js.Value, error) {
	return decodeInto(r, stateV, func(st *State) (js.Value, error) { return Flush(r, st) })
}
