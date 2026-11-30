//go:build amd64 || arm64

package runtime

import (
	"math"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/unicodedb"
)

// TestCoreUnicodeTable runs the str class predicates' machine code (docs/80) over single characters
// of every plane, which it answers from the Unicode table the first non-ASCII str asks Go to make
// (coreout.OutTable), and wants unicodedb's answer for each.
func TestCoreUnicodeTable(t *testing.T) {
	r, _ := kernelRuntime(t)
	ascii, err := r.newStr("abc")
	if err != nil {
		t.Fatal(err)
	}
	if v, err := strIsalphaFn(r, []Value{ascii}); err != nil || v != Bool(true) {
		t.Fatalf("isalpha('abc'): %v, %v", v, err)
	}
	if r.m.ReadUint64(mem.HdrUniTab) != 0 {
		t.Fatal("an ASCII str made the Unicode table")
	}
	preds := []struct {
		name string
		fn   func(*Runtime, []Value) (Value, error)
		test func(rune) bool
	}{
		{"isalpha", strIsalphaFn, unicodedb.IsAlpha},
		{"isdecimal", strIsdecimalFn, unicodedb.IsDecimal},
		{"isdigit", strIsdigitFn, unicodedb.IsDigit},
		{"isnumeric", strIsnumericFn, unicodedb.IsNumeric},
		{"isalnum", strIsalnumFn, unicodedb.IsAlnum},
		{"isspace", strIsspaceFn, unicodedb.IsSpace},
		{"isprintable", strIsprintableFn, unicodedb.IsPrintable},
		{"islower", strIslowerFn, func(c rune) bool { return unicodedb.IsLower(c) && !unicodedb.IsTitle(c) }},
		{"isupper", strIsupperFn, func(c rune) bool { return unicodedb.IsUpper(c) && !unicodedb.IsTitle(c) }},
		{"isidentifier", strIsidentifierFn, func(c rune) bool { return c == '_' || unicodedb.IsXIDStart(c) }},
		{"istitle", strIstitleFn, func(c rune) bool { return unicodedb.IsUpper(c) || unicodedb.IsTitle(c) }},
	}
	step := func(c rune) rune {
		if c < 0x30000 || c >= 0xe0000 && c < 0xe0200 {
			return 1
		}
		return 7
	}
	for c := rune(0); c < 0x110000; c += step(c) {
		s, err := r.newStr(runesString([]rune{c}))
		if err != nil {
			t.Fatal(err)
		}
		r.hold(s)
		for _, p := range preds {
			got, err := p.fn(r, []Value{s})
			if err != nil || got != Bool(p.test(c)) {
				t.Fatalf("%s(%U) = %v, %v; want %v", p.name, c, got, err, p.test(c))
			}
		}
	}
	if r.m.ReadUint64(mem.HdrUniTab) == 0 {
		t.Fatal("no Unicode table")
	}
}

// TestCoreStrClassRaise checks the argument count of a str method that takes none.
func TestCoreStrClassRaise(t *testing.T) {
	r, _ := kernelRuntime(t)
	s, err := r.newStr("é")
	if err != nil {
		t.Fatal(err)
	}
	_, err = strIsalphaFn(r, []Value{s, None, None})
	if pe, ok := err.(*PyError); !ok || pe.Type != "TypeError" || pe.Msg != "str.isalpha() takes no arguments (2 given)" {
		t.Fatalf("isalpha(None, None): %v", err)
	}
}

// TestCoreStrCase runs the case mappings' machine code on texts whose answer CPython documents: full
// mappings that lengthen the text (ß, ligatures, the dotted I), the final sigma, titlecase letters
// and four-byte characters, each with the encoded length it asks Go for room by.
func TestCoreStrCase(t *testing.T) {
	r, _ := kernelRuntime(t)
	for _, c := range []struct {
		fn       func(*Runtime, []Value) (Value, error)
		name     string
		in, want string
	}{
		{strUpperFn, "upper", "straße", "STRASSE"},
		{strUpperFn, "upper", "ﬃx", "FFIX"},
		{strUpperFn, "upper", "\U00010428", "\U00010400"},
		{strLowerFn, "lower", "İ", "i̇"},
		{strLowerFn, "lower", "ΑΣ", "ας"},
		{strLowerFn, "lower", "Σ", "σ"},
		{strLowerFn, "lower", "AΣ B", "aς b"},
		{strLowerFn, "lower", "A.Σ.B", "a.σ.b"},
		{strCasefoldFn, "casefold", "ß", "ss"},
		{strCapitalizeFn, "capitalize", "ǆABC", "ǅabc"},
		{strTitleFn, "title", "hello wORLD-foo_bar 3d4", "Hello World-Foo_Bar 3D4"},
		{strTitleFn, "title", "ǆx ßy", "ǅx Ssy"},
		{strSwapcaseFn, "swapcase", "aßBǅ", "ASSbǅ"},
		{strSwapcaseFn, "swapcase", "İ", "i̇"},
	} {
		in, err := r.newStr(c.in)
		if err != nil {
			t.Fatal(err)
		}
		r.hold(in)
		got, err := c.fn(r, []Value{in})
		if err != nil {
			t.Fatalf("%s(%q): %v", c.name, c.in, err)
		}
		if s, _ := r.strValue(got); s != c.want {
			t.Fatalf("%s(%q) = %q, want %q", c.name, c.in, s, c.want)
		}
	}
}

// TestCoreStrPad runs ljust, rjust, center and zfill's machine code on widths and fills whose answer
// CPython documents: the odd fill character left of an odd width, a two-byte and a four-byte fill, a
// sign kept in front of the zeros, and the receiver itself when it is wide enough.
func TestCoreStrPad(t *testing.T) {
	r, _ := kernelRuntime(t)
	str := func(s string) Value {
		v, err := r.newStr(s)
		if err != nil {
			t.Fatal(err)
		}
		r.hold(v)
		return v
	}
	for _, c := range []struct {
		fn   func(*Runtime, []Value) (Value, error)
		args []Value
		want string
	}{
		{strCenterFn, []Value{str("ab"), Int(7), str("*")}, "***ab**"},
		{strCenterFn, []Value{str("ab"), Int(6), str("*")}, "**ab**"},
		{strCenterFn, []Value{str("abc"), Int(8), str("*")}, "**abc***"},
		{strCenterFn, []Value{str("é"), Int(4)}, " \u00e9  "},
		{strLjustFn, []Value{str("x"), Int(4), str("é")}, "xééé"},
		{strRjustFn, []Value{str("é"), Int(3), str("\U0001f600")}, "\U0001f600\U0001f600é"},
		{strRjustFn, []Value{str("ab"), Int(5)}, "   ab"},
		{strZfillFn, []Value{str("-42"), Int(6)}, "-00042"},
		{strZfillFn, []Value{str("+"), Int(3)}, "+00"},
		{strZfillFn, []Value{str("é"), Int(3)}, "00é"},
		{strZfillFn, []Value{str(""), Int(2)}, "00"},
	} {
		got, err := c.fn(r, c.args)
		if err != nil {
			t.Fatalf("%v: %v", c.want, err)
		}
		if s, _ := r.strValue(got); s != c.want {
			t.Fatalf("got %q, want %q", s, c.want)
		}
	}
	self := str("abc")
	if got, err := strCenterFn(r, []Value{self, Int(2)}); err != nil || got != self {
		t.Fatalf("center(2) of a wider str: %v, %v", got, err)
	}
	for _, fn := range []func(*Runtime, []Value) (Value, error){strLjustFn, strRjustFn, strCenterFn, strZfillFn} {
		if got, err := fn(r, []Value{self, Int(math.MinInt64)}); err != nil || got != self {
			t.Fatalf("a width of -2**63: %v, %v", got, err)
		}
	}
	_, err := strLjustFn(r, []Value{self, Int(5), str("ab")})
	if pe, ok := err.(*PyError); !ok || pe.Msg != "The fill character must be exactly one character long" {
		t.Fatalf("ljust fill 'ab': %v", err)
	}
	_, err = strLjustFn(r, []Value{self, Int(5), Int(1)})
	if pe, ok := err.(*PyError); !ok || pe.Msg != "The fill character must be a unicode character, not int" {
		t.Fatalf("ljust fill 1: %v", err)
	}
}
