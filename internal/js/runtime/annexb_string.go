package runtime

// Annex B's legacy string surface: the global escape/unescape functions (B.2.1) and the String.prototype HTML
// methods (B.2.2.2 CreateHTML and its thirteen wrappers). trimLeft/trimRight are installed in builtins.go as
// aliases of trimStart/trimEnd (B.2.2.1: the same function objects).
//
// escape/unescape work on UTF-16 code units (via the wtf8 codec); unescape never validates and copies a malformed
// percent sequence through verbatim.

import (
	"strings"
	"unsafe"

	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// escapeUnescaped is B.2.1.1's `unescapedSet`: the ASCII word characters plus "@*+-./".
func escapeUnescaped(c uint16) bool {
	switch {
	case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		return true
	}
	switch c {
	case '_', '@', '*', '+', '-', '.', '/':
		return true
	}
	return false
}

// hostEscape is the global escape(string) (B.2.1.1): uppercase hex, %XX below U+0100 else %uXXXX.
func hostEscape(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	s, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	var b strings.Builder
	b.Grow(len(s))
	var units []uint16
	for lo := 0; lo < len(s); {
		hi, err := vm.pollBlockAt(lo, len(s))
		if err != nil {
			return value.Undefined, err
		}
		hi = sequenceEnd(s, hi)
		units = wtf8.AppendDecode(units[:0], s[lo:hi])
		for _, c := range units {
			switch {
			case escapeUnescaped(c):
				b.WriteByte(byte(c))
			case c < 256:
				b.WriteByte('%')
				b.WriteByte(hexUpper[c>>4])
				b.WriteByte(hexUpper[c&0xF])
			default:
				b.WriteString("%u")
				b.WriteByte(hexUpper[c>>12])
				b.WriteByte(hexUpper[(c>>8)&0xF])
				b.WriteByte(hexUpper[(c>>4)&0xF])
				b.WriteByte(hexUpper[c&0xF])
			}
		}
		lo = hi
	}
	return vm.AllocString(b.String())
}

// hostUnescape is the global unescape(string) (B.2.1.2): the inverse of escape, but forgiving. A '%' that is not
// followed by well-formed hex is emitted literally and scanning resumes at the next unit. Never throws.
func hostUnescape(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	s, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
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
		// A '%' in the last five units may start a sequence the next chunk ends, so they wait for it.
		end := len(units)
		if !last {
			end -= 5
		}
		k := 0
		for ; k < end; k++ {
			c := units[k]
			if c == '%' {
				// The %u guard is "k + 5 < len" (step 5.b.iii). A guard that passes with non-hex digits does not fall back to %XX
				// (step 5.b.iv is an `else if` on the guard), so `unescape("%uZZZZ")` is unchanged.
				if k+5 < len(units) && units[k+1] == 'u' {
					if n, ok := hexUnits(units[k+2 : k+6]); ok {
						c, k = uint16(n), k+5
					}
				} else if k+3 <= len(units) {
					if n, ok := hexUnits(units[k+1 : k+3]); ok {
						c, k = uint16(n), k+2
					}
				}
			}
			out = append(out, c)
		}
		units = append(units[:0], units[min(k, len(units)):]...)
		b, out = appendEncodeChunk(b, out, last)
		if last {
			return vm.AllocString(unsafe.String(unsafe.SliceData(b), len(b)))
		}
	}
}

// sequenceEnd moves i forward to the start of the next WTF-8 sequence, so a chunk ending at i decodes whole.
func sequenceEnd(s string, i int) int {
	for i < len(s) && s[i]&0xC0 == 0x80 {
		i++
	}
	return i
}

// appendEncodeChunk encodes a chunk's output onto b, all but a trailing high surrogate the next chunk may pair with,
// which it returns as the start of the next chunk's output.
func appendEncodeChunk(b []byte, out []uint16, last bool) ([]byte, []uint16) {
	n := len(out)
	if !last && n > 0 && isHighSurrogate(out[n-1]) {
		n--
	}
	b = wtf8.AppendEncode(b, out[:n])
	return b, append(out[:0], out[n:]...)
}

// hexUnits is ParseText(hexDigits, HexDigits): the run must be all hex digits.
func hexUnits(units []uint16) (int, bool) {
	n := 0
	for _, u := range units {
		d := uriHexDigit(u)
		if d < 0 {
			return 0, false
		}
		n = n<<4 | d
	}
	return n, true
}

// annexBHTMLMethods is the B.2.2 table: property name -> its function and the attribute it takes (an empty
// attribute means no argument).
var annexBHTMLMethods = map[string]struct {
	fn        HostFunc
	attribute string
}{
	"anchor":    {stringPrototypeAnchorFn, "name"},
	"big":       {stringPrototypeBigFn, ""},
	"blink":     {stringPrototypeBlinkFn, ""},
	"bold":      {stringPrototypeBoldFn, ""},
	"fixed":     {stringPrototypeFixedFn, ""},
	"fontcolor": {stringPrototypeFontcolorFn, "color"},
	"fontsize":  {stringPrototypeFontsizeFn, "size"},
	"italics":   {stringPrototypeItalicsFn, ""},
	"link":      {stringPrototypeLinkFn, "href"},
	"small":     {stringPrototypeSmallFn, ""},
	"strike":    {stringPrototypeStrikeFn, ""},
	"sub":       {stringPrototypeSubFn, ""},
	"sup":       {stringPrototypeSupFn, ""},
}

// installAnnexBString adds the B.2.2 HTML methods to String.prototype and aliases trimLeft/trimRight onto the
// existing trimStart/trimEnd function objects (B.2.2.1), so identity and .name match.
func (vm *VM) installAnnexBString(strProto value.Value) error {
	methods := make(map[string]HostFunc, len(annexBHTMLMethods))
	lengths := make(map[string]int, len(annexBHTMLMethods))
	for name, h := range annexBHTMLMethods {
		methods[name] = h.fn
		lengths[name] = 0
		if h.attribute != "" {
			lengths[name] = 1
		}
	}
	if err := vm.defineMethods(strProto, methods); err != nil {
		return err
	}
	if err := vm.setMethodLengths(strProto.Ref(), lengths); err != nil {
		return err
	}
	for _, a := range []struct{ alias, orig string }{{"trimLeft", "trimStart"}, {"trimRight", "trimEnd"}} {
		fn, _, found := vm.getOwnProp(strProto.Ref(), vm.mustKey(a.orig))
		if !found {
			continue
		}
		if err := vm.setHidden(strProto, a.alias, fn); err != nil {
			return err
		}
	}
	return nil
}
