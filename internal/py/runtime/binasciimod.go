package runtime

import (
	"fmt"
	"hash/crc32"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// binascii is docs/56 §7.80, Modules/binascii.c: uuencode, base64 (a2b_base64's lenient and strict
// modes as the C loop decides them), hex with sep, quoted-printable, CRC-HQX and CRC-32, and the
// Error and Incomplete classes; base64.py and quopri.py run over it.

var hqxCRCTable = func() (t [256]uint16) {
	for i := range t {
		c := uint16(i) << 8
		for range 8 {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x1021
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return
}()

const b64Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

var b64Decode = func() (t [256]byte) {
	for i := range t {
		t[i] = 0xff
	}
	for i := 0; i < len(b64Alphabet); i++ {
		t[b64Alphabet[i]] = byte(i)
	}
	return
}()

// asciiBuffer is ascii_buffer_converter: an ASCII str's bytes or a buffer's.
func (r *Runtime) asciiBuffer(v Value) (string, error) {
	if u := r.unwrap(v); u.Kind == value.KindString {
		s := r.m.ReadString(mem.Ref(u.Payload))
		if !isASCII(s) {
			return "", raise("ValueError", "string argument should contain only ASCII characters")
		}
		return s, nil
	}
	if u := r.unwrap(v); u.Kind == model.KMemView {
		if err := r.mvCheck(u); err != nil {
			return "", err
		}
		if c, ok, err := r.mvAttr(u, "c_contiguous"); err != nil {
			return "", err
		} else if ok && !truthyBool(c) {
			return "", raise("TypeError", "argument should be a contiguous buffer, not '%s'", r.typeName(v))
		}
	}
	if u := r.unwrap(v); !isBytesLike(u) && u.Kind != model.KMemView && !r.isBuffer(u) {
		return "", raise("TypeError", "argument should be bytes, buffer or ASCII string, not '%s'", r.typeName(v))
	}
	b, err := r.ioBuffer(v, "")
	return string(b), err
}

func binasciiFn(name string, posonly int, kw []string, minpos, maxpos int, fn func(r *Runtime, a []Value) (Value, error)) {
	p := &clinicParser{name, posonly, kw}
	impl := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := p.unpack(args, kwn, kwv, minpos, maxpos)
		if err != nil {
			return Value{}, err
		}
		return fn(r, a)
	}
	id := modFn("binascii", name, func(r *Runtime, args []Value) (Value, error) { return impl(r, args, nil, nil) })
	if len(kw) > 0 {
		builtins[id].kw = impl
	}
}

// binasciiPositional registers a function whose parameters are all positional-only.
func binasciiPositional(name string, lo, hi int, fn func(r *Runtime, a []Value) (Value, error)) {
	modFn("binascii", name, func(r *Runtime, args []Value) (Value, error) {
		if len(args) < lo || len(args) > hi {
			return Value{}, checkPositional(name, len(args), lo, hi)
		}
		return fn(r, args)
	})
}

func (r *Runtime) flag(v Value, dflt bool) (bool, error) {
	if v.Kind == 0 {
		return dflt, nil
	}
	return r.truth(v)
}

func (r *Runtime) simpleBuffer(v Value) (string, error) {
	b, err := r.zlibBuffer(v)
	return string(b), err
}

func lazyInit7() {
	binasciiPositional("a2b_uu", 1, 1, func(r *Runtime, a []Value) (Value, error) {
		data, err := r.asciiBuffer(a[0])
		if err != nil {
			return Value{}, err
		}
		// The C reads the first byte unchecked: an empty buffer's is its NUL terminator.
		at := func(i int) byte {
			if i < len(data) {
				return data[i]
			}
			return 0
		}
		binLen := int((at(0) - ' ') & 0o77)
		in := 1
		out := make([]byte, 0, binLen)
		leftbits, leftchar := 0, uint(0)
		for ; binLen > 0; in++ {
			c := byte(0)
			if in < len(data) {
				c = data[in]
			}
			if c == '\n' || c == '\r' || in >= len(data) {
				c = 0
			} else {
				if c < ' ' || c > ' '+64 {
					return Value{}, r.binasciiError("Illegal char")
				}
				c = (c - ' ') & 0o77
			}
			leftchar = leftchar<<6 | uint(c)
			leftbits += 6
			if leftbits >= 8 {
				leftbits -= 8
				out = append(out, byte(leftchar>>leftbits))
				leftchar &= 1<<leftbits - 1
				binLen--
			}
		}
		for ; in < len(data); in++ {
			if c := data[in]; c != ' ' && c != ' '+64 && c != '\n' && c != '\r' {
				return Value{}, r.binasciiError("Trailing garbage")
			}
		}
		return r.newBytes(string(out))
	})
	binasciiFn("b2a_uu", 1, []string{"backtick"}, 1, 1, func(r *Runtime, a []Value) (Value, error) {
		data, err := r.simpleBuffer(a[0])
		if err != nil {
			return Value{}, err
		}
		backtick, err := r.flag(a[1], false)
		if err != nil {
			return Value{}, err
		}
		if len(data) > 45 {
			return Value{}, r.binasciiError("At most 45 bytes at once")
		}
		out := make([]byte, 0, 2+(len(data)+2)/3*4)
		if backtick && len(data) == 0 {
			out = append(out, '`')
		} else {
			out = append(out, ' '+byte(len(data)))
		}
		leftbits, leftchar := 0, uint(0)
		for i := 0; i < len(data) || leftbits != 0; i++ {
			if i < len(data) {
				leftchar = leftchar<<8 | uint(data[i])
			} else {
				leftchar <<= 8
			}
			leftbits += 8
			for leftbits >= 6 {
				c := byte(leftchar>>(leftbits-6)) & 0x3f
				leftbits -= 6
				if backtick && c == 0 {
					out = append(out, '`')
				} else {
					out = append(out, c+' ')
				}
			}
		}
		return r.newBytes(string(append(out, '\n')))
	})
	binasciiFn("a2b_base64", 1, []string{"strict_mode"}, 1, 1, func(r *Runtime, a []Value) (Value, error) {
		data, err := r.asciiBuffer(a[0])
		if err != nil {
			return Value{}, err
		}
		strict, err := r.flag(a[1], false)
		if err != nil {
			return Value{}, err
		}
		if strict && len(data) > 0 && data[0] == '=' {
			return Value{}, r.binasciiError("Leading padding not allowed")
		}
		out := make([]byte, 0, (len(data)+3)/4*3)
		quad, pads := 0, 0
		var leftchar byte
		padding := false
		for i := 0; i < len(data); i++ {
			c := data[i]
			if c == '=' {
				padding = true
				if pads++; quad >= 2 && quad+pads >= 4 {
					if strict && i+1 < len(data) {
						return Value{}, r.binasciiError("Excess data after padding")
					}
					return r.newBytes(string(out))
				}
				continue
			}
			v := b64Decode[c]
			if v >= 64 {
				if strict {
					return Value{}, r.binasciiError("Only base64 data is allowed")
				}
				continue
			}
			if strict && padding {
				return Value{}, r.binasciiError("Discontinuous padding not allowed")
			}
			pads = 0
			switch quad {
			case 0:
				quad, leftchar = 1, v
			case 1:
				out = append(out, leftchar<<2|v>>4)
				quad, leftchar = 2, v&0x0f
			case 2:
				out = append(out, leftchar<<4|v>>2)
				quad, leftchar = 3, v&0x03
			case 3:
				out = append(out, leftchar<<6|v)
				quad, leftchar = 0, 0
			}
		}
		switch quad {
		case 0:
			return r.newBytes(string(out))
		case 1:
			return Value{}, r.binasciiError("Invalid base64-encoded string: number of data characters (%d) cannot be 1 more than a multiple of 4", len(out)/3*4+1)
		}
		return Value{}, r.binasciiError("Incorrect padding")
	})
	binasciiFn("b2a_base64", 1, []string{"newline"}, 1, 1, func(r *Runtime, a []Value) (Value, error) {
		data, err := r.simpleBuffer(a[0])
		if err != nil {
			return Value{}, err
		}
		newline, err := r.flag(a[1], true)
		if err != nil {
			return Value{}, err
		}
		out := make([]byte, 0, len(data)*2+3)
		leftbits, leftchar := 0, uint(0)
		for i := 0; i < len(data); i++ {
			leftchar = leftchar<<8 | uint(data[i])
			leftbits += 8
			for leftbits >= 6 {
				out = append(out, b64Alphabet[(leftchar>>(leftbits-6))&0x3f])
				leftbits -= 6
			}
		}
		switch leftbits {
		case 2:
			out = append(out, b64Alphabet[(leftchar&3)<<4], '=', '=')
		case 4:
			out = append(out, b64Alphabet[(leftchar&0xf)<<2], '=')
		}
		if newline {
			out = append(out, '\n')
		}
		return r.newBytes(string(out))
	})
	binasciiPositional("crc_hqx", 2, 2, func(r *Runtime, a []Value) (Value, error) {
		data, err := r.simpleBuffer(a[0])
		if err != nil {
			return Value{}, err
		}
		crc, err := r.clinicUintMask(a[1])
		if err != nil {
			return Value{}, err
		}
		c := uint16(crc)
		for i := 0; i < len(data); i++ {
			c = c<<8 ^ hqxCRCTable[byte(c>>8)^data[i]]
		}
		return Int(int64(c)), nil
	})
	binasciiPositional("crc32", 1, 2, func(r *Runtime, a []Value) (Value, error) {
		data, err := r.simpleBuffer(a[0])
		if err != nil {
			return Value{}, err
		}
		crc := uint32(0)
		if len(a) == 2 {
			if crc, err = r.clinicUintMask(a[1]); err != nil {
				return Value{}, err
			}
		}
		return Int(int64(crc32.Update(crc, crc32.IEEETable, []byte(data)))), nil
	})
	for _, name := range []string{"b2a_hex", "hexlify"} {
		binasciiFn(name, 0, []string{"data", "sep", "bytes_per_sep"}, 1, 3, func(r *Runtime, a []Value) (Value, error) {
			data, err := r.simpleBuffer(a[0])
			if err != nil {
				return Value{}, err
			}
			per := 1
			if a[2].Kind != 0 {
				if per, err = r.clinicInt(a[2]); err != nil {
					return Value{}, err
				}
			}
			s, err := r.strhex(data, a[1], per, true)
			if err != nil {
				return Value{}, err
			}
			return r.newBytes(s)
		})
	}
	for _, name := range []string{"a2b_hex", "unhexlify"} {
		binasciiPositional(name, 1, 1, func(r *Runtime, a []Value) (Value, error) {
			data, err := r.asciiBuffer(a[0])
			if err != nil {
				return Value{}, err
			}
			if len(data)%2 != 0 {
				return Value{}, r.binasciiError("Odd-length string")
			}
			out := make([]byte, len(data)/2)
			for i := range out {
				top, bot := hexDigit(data[2*i]), hexDigit(data[2*i+1])
				if top >= 16 || bot >= 16 {
					return Value{}, r.binasciiError("Non-hexadecimal digit found")
				}
				out[i] = top<<4 | bot
			}
			return r.newBytes(string(out))
		})
	}
	binasciiFn("a2b_qp", 0, []string{"data", "header"}, 1, 2, func(r *Runtime, a []Value) (Value, error) {
		data, err := r.asciiBuffer(a[0])
		if err != nil {
			return Value{}, err
		}
		header, err := r.flag(a[1], false)
		if err != nil {
			return Value{}, err
		}
		return r.newBytes(a2bQP(data, header))
	})
	binasciiFn("b2a_qp", 0, []string{"data", "quotetabs", "istext", "header"}, 1, 4, func(r *Runtime, a []Value) (Value, error) {
		data, err := r.simpleBuffer(a[0])
		if err != nil {
			return Value{}, err
		}
		quotetabs, err := r.flag(a[1], false)
		if err != nil {
			return Value{}, err
		}
		istext, err := r.flag(a[2], true)
		if err != nil {
			return Value{}, err
		}
		header, err := r.flag(a[3], false)
		if err != nil {
			return Value{}, err
		}
		return r.newBytes(b2aQP(data, quotetabs, istext, header))
	})
	spec("binascii").consts = func(r *Runtime) ([]moduleConst, error) {
		errCls, err := r.binasciiClass("Error")
		if err != nil {
			return nil, err
		}
		r.hold(errCls)
		inc, err := r.binasciiClass("Incomplete")
		if err != nil {
			return nil, err
		}
		return []moduleConst{{"Error", errCls}, {"Incomplete", inc}}, nil
	}
}

// hexDigit is _PyLong_DigitValue for a hex digit, 16 or more for anything else.
func hexDigit(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	}
	return 37
}

func isHex(c byte) bool { return hexDigit(c) < 16 }

// a2bQP is binascii_a2b_qp_impl.
func a2bQP(data string, header bool) string {
	out := make([]byte, 0, len(data))
	for in := 0; in < len(data); {
		switch c := data[in]; {
		case c == '=':
			in++
			if in >= len(data) {
				return string(out)
			}
			switch d := data[in]; {
			case d == '\n' || d == '\r':
				if d != '\n' {
					for in < len(data) && data[in] != '\n' {
						in++
					}
				}
				if in < len(data) {
					in++
				}
			case d == '=':
				out = append(out, '=')
				in++
			case in+1 < len(data) && isHex(d) && isHex(data[in+1]):
				out = append(out, hexDigit(d)<<4|hexDigit(data[in+1]))
				in += 2
			default:
				out = append(out, '=')
			}
		case header && c == '_':
			out = append(out, ' ')
			in++
		default:
			out = append(out, c)
			in++
		}
	}
	return string(out)
}

// b2aQP is binascii_b2a_qp_impl's second pass (the first only sizes its buffer).
func b2aQP(data string, quotetabs, istext, header bool) string {
	const maxLine = 76
	crlf := false
	if p := indexByte(data, '\n'); p > 0 && data[p-1] == '\r' {
		crlf = true
	}
	const hexUpper = "0123456789ABCDEF"
	var out []byte
	softBreak := func() {
		out = append(out, '=')
		if crlf {
			out = append(out, '\r')
		}
		out = append(out, '\n')
	}
	linelen := 0
	for in := 0; in < len(data); {
		c := data[in]
		quote := c > 126 || c == '=' || header && c == '_' ||
			c == '.' && linelen == 0 && (in+1 == len(data) || data[in+1] == '\n' || data[in+1] == '\r' || data[in+1] == 0) ||
			!istext && (c == '\r' || c == '\n') ||
			(c == '\t' || c == ' ') && in+1 == len(data) ||
			c < 33 && c != '\r' && c != '\n' && (quotetabs || c != '\t' && c != ' ')
		switch {
		case quote:
			if linelen+3 >= maxLine {
				softBreak()
				linelen = 0
			}
			out = append(out, '=', hexUpper[c>>4], hexUpper[c&0xf])
			in++
			linelen += 3
		case istext && (c == '\n' || in+1 < len(data) && c == '\r' && data[in+1] == '\n'):
			linelen = 0
			if n := len(out); n > 0 && (out[n-1] == ' ' || out[n-1] == '\t') {
				ch := out[n-1]
				out[n-1] = '='
				out = append(out, hexUpper[ch>>4], hexUpper[ch&0xf])
			}
			if crlf {
				out = append(out, '\r')
			}
			out = append(out, '\n')
			if c == '\r' {
				in += 2
			} else {
				in++
			}
		default:
			if in+1 != len(data) && data[in+1] != '\n' && linelen+1 >= maxLine {
				softBreak()
				linelen = 0
			}
			linelen++
			if header && c == ' ' {
				out = append(out, '_')
			} else {
				out = append(out, c)
			}
			in++
		}
	}
	return string(out)
}

func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

// binasciiClass makes binascii's exception classes, both ValueError subclasses.
func (r *Runtime) binasciiClass(name string) (Value, error) {
	return r.goClass("binascii", name, typeValue(typeIDs["ValueError"]), nil)
}

// binasciiError raises binascii.Error with a formatted message.
func (r *Runtime) binasciiError(format string, a ...any) error {
	mod, err := r.importModule("binascii")
	if err != nil {
		return err
	}
	cls, err := r.getAttr(mod, "Error")
	if err != nil {
		return err
	}
	msg, err := r.newStr(fmt.Sprintf(format, a...))
	if err != nil {
		return err
	}
	exc, err := r.call(cls, []Value{msg})
	if err != nil {
		return err
	}
	return r.excError(exc)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func init() { lazyInits = append(lazyInits, lazyInit7) }
