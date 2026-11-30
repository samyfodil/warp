package runtime

// The global URI-handling functions: encodeURI / encodeURIComponent / decodeURI /
// decodeURIComponent (ECMAScript sec-uri-handling-functions). They operate on UTF-16 code units
// (via the wtf8 codec) so lone surrogates throw URIError, and percent-octets round-trip as UTF-8.

import (
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

const hexUpper = "0123456789ABCDEF"

func (vm *VM) throwURI() error {
	return &ThrownError{Value: mustError(vm, "URIError", "URI malformed")}
}

func uriAlphaDigit(c uint16) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

func uriMark(c uint16) bool {
	switch c {
	case '-', '_', '.', '!', '~', '*', '\'', '(', ')':
		return true
	}
	return false
}

func uriReserved(c uint16) bool {
	switch c {
	case ';', '/', '?', ':', '@', '&', '=', '+', '$', ',':
		return true
	}
	return false
}

func encodeURIKeep(c uint16) bool {
	return uriAlphaDigit(c) || uriMark(c) || uriReserved(c) || c == '#'
}

func encodeURIComponentKeep(c uint16) bool { return uriAlphaDigit(c) || uriMark(c) }

// decodeURI leaves an escape that decodes to a reserved char (or '#') as the literal %XX.
func decodeURIReserved(b byte) bool { return uriReserved(uint16(b)) || b == '#' }

func decodeURIComponentReserved(byte) bool { return false }

func (vm *VM) uriEncode(s string, keep func(uint16) bool) (value.Value, error) {
	var b strings.Builder
	b.Grow(len(s))
	var units []uint16
	for lo := 0; ; {
		hi, err := vm.pollBlockAt(lo, len(s))
		if err != nil {
			return value.Undefined, err
		}
		hi = sequenceEnd(s, hi)
		units = wtf8.AppendDecode(units, s[lo:hi])
		lo = hi
		last := lo == len(s)
		// A leading surrogate that ends a chunk pairs with the next chunk's first unit.
		end := len(units)
		if !last && end > 0 && isHighSurrogate(units[end-1]) {
			end--
		}
		i := 0
		for ; i < end; i++ {
			c := units[i]
			if c < 0x80 && keep(c) {
				b.WriteByte(byte(c))
				continue
			}
			var cp rune
			switch {
			case c >= 0xDC00 && c <= 0xDFFF: // unpaired trailing surrogate
				return value.Undefined, vm.throwURI()
			case c < 0xD800 || c > 0xDBFF: // BMP scalar
				cp = rune(c)
			default: // leading surrogate: require a trailing surrogate to follow
				if i+1 >= len(units) || units[i+1] < 0xDC00 || units[i+1] > 0xDFFF {
					return value.Undefined, vm.throwURI()
				}
				cp = 0x10000 + (rune(c)-0xD800)*0x400 + (rune(units[i+1]) - 0xDC00)
				i++
			}
			var buf [4]byte
			for _, octet := range buf[:utf8.EncodeRune(buf[:], cp)] {
				b.WriteByte('%')
				b.WriteByte(hexUpper[octet>>4])
				b.WriteByte(hexUpper[octet&0xF])
			}
		}
		units = append(units[:0], units[i:]...)
		if last {
			return vm.AllocString(b.String())
		}
	}
}

func (vm *VM) uriDecode(s string, reserved func(byte) bool) (value.Value, error) {
	b := make([]byte, 0, len(s))
	var units, out []uint16
	for lo := 0; ; {
		hi, err := vm.pollBlockAt(lo, len(s))
		if err != nil {
			return value.Undefined, err
		}
		hi = sequenceEnd(s, hi)
		units = wtf8.AppendDecode(units, s[lo:hi])
		lo = hi
		last := lo == len(s)
		// A %-sequence is at most twelve units: one that starts in a chunk's last eleven waits for the next chunk.
		n, end := len(units), len(units)
		if !last {
			end -= 11
		}
		i := 0
		for i < end {
			c := units[i]
			if c != '%' {
				out = append(out, c)
				i++
				continue
			}
			b0, ok := uriHexOctet(units, i, n)
			if !ok {
				return value.Undefined, vm.throwURI()
			}
			if b0 < 0x80 { // single-byte
				if reserved(byte(b0)) {
					out = append(out, units[i], units[i+1], units[i+2]) // keep the literal %XX
				} else {
					out = append(out, uint16(b0))
				}
				i += 3
				continue
			}
			// Multi-byte: the leading byte's high 1-bits give the octet count (2..4).
			nBytes := 0
			for mask := byte(0x80); byte(b0)&mask != 0; mask >>= 1 {
				nBytes++
			}
			if nBytes < 2 || nBytes > 4 {
				return value.Undefined, vm.throwURI()
			}
			octets := make([]byte, nBytes)
			octets[0] = byte(b0)
			j := i + 3
			for k := 1; k < nBytes; k++ {
				if j >= n || units[j] != '%' {
					return value.Undefined, vm.throwURI()
				}
				bk, ok := uriHexOctet(units, j, n)
				if !ok || bk < 0x80 || bk > 0xBF { // continuation bytes are 10xxxxxx
					return value.Undefined, vm.throwURI()
				}
				octets[k] = byte(bk)
				j += 3
			}
			r, size := utf8.DecodeRune(octets) // rejects overlong, surrogate-range, and >0x10FFFF
			if r == utf8.RuneError && size <= 1 || size != nBytes {
				return value.Undefined, vm.throwURI()
			}
			if r >= 0x10000 { // encode as a surrogate pair
				v := r - 0x10000
				out = append(out, uint16(0xD800+(v>>10)), uint16(0xDC00+(v&0x3FF)))
			} else {
				out = append(out, uint16(r))
			}
			i = j
		}
		units = append(units[:0], units[min(i, n):]...)
		b, out = appendEncodeChunk(b, out, last)
		if last {
			return vm.AllocString(unsafe.String(unsafe.SliceData(b), len(b)))
		}
	}
}

// uriHexOctet reads the two hex digits following the '%' at index i, returning the byte value.
func uriHexOctet(units []uint16, i, n int) (int, bool) {
	if i+2 >= n {
		return 0, false
	}
	h1, h2 := uriHexDigit(units[i+1]), uriHexDigit(units[i+2])
	if h1 < 0 || h2 < 0 {
		return 0, false
	}
	return h1<<4 | h2, true
}

func uriHexDigit(c uint16) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	}
	return -1
}

func hostEncodeURI(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	s, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.uriEncode(s, encodeURIKeep)
}

func hostEncodeURIComponent(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	s, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.uriEncode(s, encodeURIComponentKeep)
}

func hostDecodeURI(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	s, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.uriDecode(s, decodeURIReserved)
}

func hostDecodeURIComponent(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	s, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.uriDecode(s, decodeURIComponentReserved)
}
