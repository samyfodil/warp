package pytok

import "unicode/utf8"

// utf8Step is CPython's UTF-8 decoder at s[i]: the end of the sequence there, and when it is not
// valid the decoder's reason, with end the end of the bytes its error covers (unicode_decode_utf8).
func utf8Step(s []byte, i int) (end int, reason string) {
	c := s[i]
	if c < 0x80 {
		return i + 1, ""
	}
	need, lo, hi := 0, byte(0x80), byte(0xBF)
	switch {
	case c < 0xC2:
		return i + 1, "invalid start byte"
	case c < 0xE0:
		need = 1
	case c == 0xE0:
		need, lo = 2, 0xA0
	case c == 0xED:
		need, hi = 2, 0x9F
	case c < 0xF0:
		need = 2
	case c == 0xF0:
		need, lo = 3, 0x90
	case c < 0xF4:
		need = 3
	case c == 0xF4:
		need, hi = 3, 0x8F
	default:
		return i + 1, "invalid start byte"
	}
	for k := 1; k <= need; k++ {
		if i+k >= len(s) {
			return len(s), "unexpected end of data"
		}
		b := s[i+k]
		if k == 1 && (b < lo || b > hi) || k > 1 && (b < 0x80 || b > 0xBF) {
			return i + k, "invalid continuation byte"
		}
	}
	return i + need + 1, ""
}

// DecodeReplace is PyUnicode_DecodeUTF8(b, "replace"): each undecodable stretch one U+FFFD.
func DecodeReplace(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	out := make([]byte, 0, len(b)+8)
	for i := 0; i < len(b); {
		end, reason := utf8Step(b, i)
		if reason != "" {
			out = utf8.AppendRune(out, utf8.RuneError)
		} else {
			out = append(out, b[i:end]...)
		}
		i = end
	}
	return string(out)
}

// StrictUTF8 is the error of a strict PyUnicode_DecodeUTF8 of b, nil when b decodes.
func StrictUTF8(b []byte) *DecodeError {
	for i := 0; i < len(b); {
		end, reason := utf8Step(b, i)
		if reason != "" {
			return &DecodeError{Object: append([]byte(nil), b...), Start: i, End: end, Reason: reason}
		}
		i = end
	}
	return nil
}

// CharOffset is _PyPegen_byte_offset_to_character_offset_raw: the characters in the first col bytes
// of the NUL-terminated str, col capped one past the terminator (which counts as one).
func CharOffset(str []byte, col int) int {
	if col > len(str)+1 {
		col = len(str) + 1
	}
	if col > len(str) {
		return utf8.RuneCountInString(DecodeReplace(str)) + col - len(str)
	}
	return utf8.RuneCountInString(DecodeReplace(str[:col]))
}
