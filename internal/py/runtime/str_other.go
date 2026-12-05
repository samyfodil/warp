//go:build (!amd64 && !arm64) || coreoracle

package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/unicodedb"
)

// The Go bodies of the str builtins jitcore implements (docs/80), for the architectures it has no
// machine code for and for the tests that check its machine code against them (coreoracle).

func strNoArgs(r *Runtime, args []Value, name string) (string, error) {
	if len(args) != 1 {
		return "", raise("TypeError", "str.%s() takes no arguments (%d given)", name, len(args)-1)
	}
	return r.m.ReadString(mem.Ref(args[0].Payload)), nil
}

func strAllGo(r *Runtime, args []Value, name string, test func(c rune) bool, empty bool) (Value, error) {
	s, err := strNoArgs(r, args, name)
	if err != nil {
		return Value{}, err
	}
	if s == "" {
		return Bool(empty), nil
	}
	for _, c := range runes(s) {
		if !test(c) {
			return Bool(false), nil
		}
	}
	return Bool(true), nil
}

func strIsdigitGo(r *Runtime, args []Value) (Value, error) {
	return strAllGo(r, args, "isdigit", unicodedb.IsDigit, false)
}

func strIsdecimalGo(r *Runtime, args []Value) (Value, error) {
	return strAllGo(r, args, "isdecimal", unicodedb.IsDecimal, false)
}

func strIsnumericGo(r *Runtime, args []Value) (Value, error) {
	return strAllGo(r, args, "isnumeric", unicodedb.IsNumeric, false)
}

func strIsalphaGo(r *Runtime, args []Value) (Value, error) {
	return strAllGo(r, args, "isalpha", unicodedb.IsAlpha, false)
}

func strIsalnumGo(r *Runtime, args []Value) (Value, error) {
	return strAllGo(r, args, "isalnum", unicodedb.IsAlnum, false)
}

func strIsspaceGo(r *Runtime, args []Value) (Value, error) {
	return strAllGo(r, args, "isspace", isPySpace, false)
}

func strIsasciiGo(r *Runtime, args []Value) (Value, error) {
	return strAllGo(r, args, "isascii", func(c rune) bool { return c < 0x80 }, true)
}

func strIsprintableGo(r *Runtime, args []Value) (Value, error) {
	return strAllGo(r, args, "isprintable", unicodedb.IsPrintable, true)
}

// strCasedGo is str.isupper (upper) or str.islower, Objects/unicodeobject.c's: a titlecase letter is
// neither, and fails both.
func strCasedGo(r *Runtime, args []Value, name string, upper bool) (Value, error) {
	s, err := strNoArgs(r, args, name)
	if err != nil {
		return Value{}, err
	}
	cased := false
	for _, c := range runes(s) {
		switch {
		case unicodedb.IsTitle(c), upper && unicodedb.IsLower(c), !upper && unicodedb.IsUpper(c):
			return Bool(false), nil
		case upper && unicodedb.IsUpper(c), !upper && unicodedb.IsLower(c):
			cased = true
		}
	}
	return Bool(cased), nil
}

func strIsupperGo(r *Runtime, args []Value) (Value, error) {
	return strCasedGo(r, args, "isupper", true)
}

func strIslowerGo(r *Runtime, args []Value) (Value, error) {
	return strCasedGo(r, args, "islower", false)
}

func strIstitleGo(r *Runtime, args []Value) (Value, error) {
	s, err := strNoArgs(r, args, "istitle")
	if err != nil {
		return Value{}, err
	}
	cased, prev := false, false
	for _, c := range runes(s) {
		switch {
		case unicodedb.IsUpper(c) || unicodedb.IsTitle(c):
			if prev {
				return Bool(false), nil
			}
			prev, cased = true, true
		case unicodedb.IsLower(c):
			if !prev {
				return Bool(false), nil
			}
			prev, cased = true, true
		default:
			prev = false
		}
	}
	return Bool(cased), nil
}

func strIsidentifierGo(r *Runtime, args []Value) (Value, error) {
	s, err := strNoArgs(r, args, "isidentifier")
	if err != nil {
		return Value{}, err
	}
	return Bool(isIdentifier(s)), nil
}

func strCaseGo(r *Runtime, args []Value, name string, f func(string) string) (Value, error) {
	s, err := strNoArgs(r, args, name)
	if err != nil {
		return Value{}, err
	}
	return r.newStr(f(s))
}

func strLowerGo(r *Runtime, args []Value) (Value, error) {
	return strCaseGo(r, args, "lower", strLower)
}
func strUpperGo(r *Runtime, args []Value) (Value, error) {
	return strCaseGo(r, args, "upper", strUpper)
}
func strCasefoldGo(r *Runtime, args []Value) (Value, error) {
	return strCaseGo(r, args, "casefold", strCasefold)
}
func strSwapcaseGo(r *Runtime, args []Value) (Value, error) {
	return strCaseGo(r, args, "swapcase", strSwapcase)
}
func strCapitalizeGo(r *Runtime, args []Value) (Value, error) {
	return strCaseGo(r, args, "capitalize", strCapitalize)
}
func strTitleGo(r *Runtime, args []Value) (Value, error) {
	return strCaseGo(r, args, "title", strTitle)
}

func strPadGo(r *Runtime, args []Value, name string, align byte) (Value, error) {
	if len(args) < 2 {
		return Value{}, raise("TypeError", "%s expected at least 1 argument, got %d", name, len(args)-1)
	}
	if len(args) > 3 {
		return Value{}, raise("TypeError", "%s expected at most 2 arguments, got %d", name, len(args)-1)
	}
	w, err := r.clinicSsize(args[1])
	if err != nil {
		return Value{}, err
	}
	fill := ' '
	if len(args) == 3 {
		f, ok := r.strValue(args[2])
		if !ok {
			return Value{}, raise("TypeError", "The fill character must be a unicode character, not %s", r.typeName(args[2]))
		}
		if runeCount(f) != 1 {
			return Value{}, raise("TypeError", "The fill character must be exactly one character long")
		}
		fill, _ = decodeRune(f)
	}
	s := r.m.ReadString(mem.Ref(args[0].Payload))
	if w <= runeCount(s) {
		return args[0], nil
	}
	n := w - runeCount(s)
	if err := r.sizeLimit(int64(n)); err != nil {
		return Value{}, err
	}
	f := string(appendRune(nil, fill))
	if err := r.sizeLimit(int64(n)*int64(len(f)) + int64(len(s))); err != nil {
		return Value{}, err
	}
	rep := func(k int) string { return strings.Repeat(f, k) }
	switch align {
	case '<':
		s += rep(n)
	case '>':
		s = rep(n) + s
	default:
		// CPython puts the odd fill character on the left when the width is odd.
		left := n / 2
		if n%2 == 1 && w%2 == 1 {
			left++
		}
		s = rep(left) + s + rep(n-left)
	}
	return r.newStr(s)
}

func strLjustGo(r *Runtime, args []Value) (Value, error)  { return strPadGo(r, args, "ljust", '<') }
func strRjustGo(r *Runtime, args []Value) (Value, error)  { return strPadGo(r, args, "rjust", '>') }
func strCenterGo(r *Runtime, args []Value) (Value, error) { return strPadGo(r, args, "center", '^') }

func strZfillGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 2 {
		return Value{}, raise("TypeError", "str.zfill() takes exactly one argument (%d given)", len(args)-1)
	}
	w, err := r.clinicSsize(args[1])
	if err != nil {
		return Value{}, err
	}
	s := r.m.ReadString(mem.Ref(args[0].Payload))
	if w <= runeCount(s) {
		return args[0], nil
	}
	n := w - runeCount(s)
	if err := r.sizeLimit(int64(n) + int64(len(s))); err != nil {
		return Value{}, err
	}
	sign := ""
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		sign, s = s[:1], s[1:]
	}
	return r.newStr(sign + strings.Repeat("0", n) + s)
}

// str's case operations as Objects/unicodeobject.c does them: full case mappings from the Unicode
// database, and a capital sigma lowercased to the final form where Final_Sigma says.

// lowerAt is the full lowercase of rs[i], in context for U+03A3 (handle_capital_sigma).
func lowerAt(rs []rune, i int) []rune {
	if rs[i] != 0x3A3 {
		return unicodedb.Lower(rs[i])
	}
	j := i - 1
	for j >= 0 && unicodedb.IsCaseIgnorable(rs[j]) {
		j--
	}
	final := j >= 0 && unicodedb.IsCased(rs[j])
	if final {
		j = i + 1
		for j < len(rs) && unicodedb.IsCaseIgnorable(rs[j]) {
			j++
		}
		final = j == len(rs) || !unicodedb.IsCased(rs[j])
	}
	if final {
		return []rune{0x3C2}
	}
	return []rune{0x3C3}
}

func caseMap(s string, f func(rs []rune, i int) []rune) string {
	rs := runes(s)
	var b strings.Builder
	for i := range rs {
		for _, c := range f(rs, i) {
			writeRune(&b, c)
		}
	}
	return b.String()
}

// asciiCase is s with its ASCII letters of the range lo..hi shifted by 'a'-'A', ok false when s has
// a character beyond ASCII; s itself when no letter changes.
func asciiCase(s string, lo, hi byte, up bool) (out string, ok bool) {
	changed := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 0x80:
			return "", false
		case c >= lo && c <= hi:
			changed = true
		}
	}
	if !changed {
		return s, true
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= lo && c <= hi {
			if up {
				c -= 'a' - 'A'
			} else {
				c += 'a' - 'A'
			}
		}
		b.WriteByte(c)
	}
	return b.String(), true
}

func strLower(s string) string {
	if out, ok := asciiCase(s, 'A', 'Z', false); ok {
		return out
	}
	return caseMap(s, lowerAt)
}

func strUpper(s string) string {
	if out, ok := asciiCase(s, 'a', 'z', true); ok {
		return out
	}
	return caseMap(s, func(rs []rune, i int) []rune { return unicodedb.Upper(rs[i]) })
}

func strCasefold(s string) string {
	if out, ok := asciiCase(s, 'A', 'Z', false); ok {
		return out
	}
	return caseMap(s, func(rs []rune, i int) []rune { return unicodedb.Fold(rs[i]) })
}

func strSwapcase(s string) string {
	return caseMap(s, func(rs []rune, i int) []rune {
		switch c := rs[i]; {
		case unicodedb.IsUpper(c):
			return lowerAt(rs, i)
		case unicodedb.IsLower(c):
			return unicodedb.Upper(c)
		default:
			return []rune{c}
		}
	})
}

func strCapitalize(s string) string {
	return caseMap(s, func(rs []rune, i int) []rune {
		if i == 0 {
			return unicodedb.Title(rs[0])
		}
		return lowerAt(rs, i)
	})
}

func strTitle(s string) string {
	prev := false
	return caseMap(s, func(rs []rune, i int) []rune {
		var out []rune
		if prev {
			out = lowerAt(rs, i)
		} else {
			out = unicodedb.Title(rs[i])
		}
		prev = unicodedb.IsCased(rs[i])
		return out
	})
}
