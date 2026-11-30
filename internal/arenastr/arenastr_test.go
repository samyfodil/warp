package arenastr

import (
	"math"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

const (
	hiSur = "\xed\xa0\xbd" // U+D83D alone
	loSur = "\xed\xb8\x80" // U+DE00 alone
	smile = "\xf0\x9f\x98\x80"
)

var texts = []string{
	"", "a", "abc", "hello world", "abcabcab", " \t\n trim me  ",
	"héllo", "日本語テキスト", "a" + smile + "b", smile + smile, hiSur, loSur, "x" + hiSur, loSur + "y",
	"a" + hiSur + "b" + loSur + "c", "　wide space ", "1e3", "  42  ", "0x1F", "-0", "Infinity",
}

func flat(t testing.TB, m *mem.Memory, s string) uint32 {
	t.Helper()
	r, err := m.AllocString(value.TagString, s, uint32(len(s)))
	if err != nil {
		t.Fatal(err)
	}
	return uint32(r)
}

func cons(t testing.TB, m *mem.Memory, l, r uint32) uint32 {
	t.Helper()
	c, err := m.Alloc(value.TagConsString, value.ConsBodySize)
	if err != nil {
		t.Fatal(err)
	}
	m.WriteU32(c, value.ConsLenOff, Len(m, l)+Len(m, r))
	m.WriteU32(c, value.ConsLeftOff, l)
	m.WriteU32(c, value.ConsRightOff, r)
	return uint32(c)
}

// forms is s as a flat cell and as ropes split at each byte boundary between code points, and at a
// pair's halves (a high surrogate leaf then a low one).
func forms(t testing.TB, m *mem.Memory, s string) []uint32 {
	out := []uint32{flat(t, m, s)}
	for i := 1; i < len(s); i++ {
		if s[i]&0xC0 == 0x80 {
			continue
		}
		out = append(out, cons(t, m, flat(t, m, s[:i]), cons(t, m, flat(t, m, s[i:]), flat(t, m, ""))))
	}
	u := wtf8.Decode(s)
	for i := 1; i < len(u); i++ {
		if u[i-1] >= 0xD800 && u[i-1] < 0xDC00 && u[i] >= 0xDC00 && u[i] < 0xE000 {
			out = append(out, cons(t, m, flat(t, m, wtf8.Encode(u[:i])), flat(t, m, wtf8.Encode(u[i:]))))
		}
	}
	return out
}

func text(t testing.TB, m *mem.Memory, ref uint32) string {
	t.Helper()
	v, err := View(m, ref)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func refIndex(h, n []uint16, from int) int {
	from = max(0, min(from, len(h)))
	for i := from; i+len(n) <= len(h); i++ {
		if unitsEq(h[i:i+len(n)], n) {
			return i
		}
	}
	return -1
}

func refLastIndex(h, n []uint16, from int) int {
	for i := min(from, len(h)-len(n)); i >= 0; i-- {
		if unitsEq(h[i:i+len(n)], n) {
			return i
		}
	}
	return -1
}

func unitsEq(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestFlattenJoinsSplitPair(t *testing.T) {
	m := mem.New(1<<20, 1<<12)
	r := cons(t, m, flat(t, m, "a"+hiSur), flat(t, m, loSur+"b"))
	if got := text(t, m, r); got != "a"+smile+"b" {
		t.Fatalf("flatten = %q", got)
	}
	if Len(m, r) != uint32(len("a"+smile+"b")) {
		t.Fatalf("cons length not healed: %d", Len(m, r))
	}
}

func TestAgainstUnits(t *testing.T) {
	m := mem.New(8<<20, 1<<12)
	for _, a := range texts {
		ua := wtf8.Decode(a)
		for _, ra := range forms(t, m, a) {
			if n, err := UnitLen(m, ra); err != nil || n != len(ua) {
				t.Fatalf("UnitLen(%q) = %d, want %d", a, n, len(ua))
			}
			for i := -1; i <= len(ua); i++ {
				u, ok, err := UnitAt(m, ra, i)
				want := i >= 0 && i < len(ua)
				if err != nil || ok != want || ok && u != ua[i] {
					t.Fatalf("UnitAt(%q, %d) = %x %v", a, i, u, ok)
				}
			}
			for lo := 0; lo <= len(ua); lo++ {
				for hi := lo; hi <= len(ua); hi++ {
					s, err := Slice(m, ra, lo, hi)
					if err != nil {
						t.Fatal(err)
					}
					if got, want := text(t, m, s), wtf8.Encode(ua[lo:hi]); got != want {
						t.Fatalf("Slice(%q, %d, %d) = %q, want %q", a, lo, hi, got, want)
					}
				}
			}
			for lo := -1; lo <= len(ua)+1; lo++ {
				for hi := lo; hi <= len(ua)+1; hi++ {
					var b Builder
					b.Init(m)
					if err := b.WriteString("<"); err != nil {
						t.Fatal(err)
					}
					if err := b.WriteSlice(ra, lo, hi); err != nil {
						t.Fatal(err)
					}
					r, err := b.Finish()
					if err != nil {
						t.Fatal(err)
					}
					cl, ch := max(0, min(lo, len(ua))), max(0, min(hi, len(ua)))
					want := "<"
					if ch > cl {
						want += wtf8.Encode(ua[cl:ch])
					}
					if got := text(t, m, r); got != want {
						t.Fatalf("WriteSlice(%q, %d, %d) = %q, want %q", a, lo, hi, got, want)
					}
				}
			}
			for i, u := range ua {
				r, err := FromUnit(m, u)
				if err != nil {
					t.Fatal(err)
				}
				if got := text(t, m, r); got != wtf8.Encode(ua[i:i+1]) {
					t.Fatalf("FromUnit(%x) = %q", u, got)
				}
			}
			tr, err := Trim(m, ra, true, true)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := text(t, m, tr), value.TrimJSSpace(a); got != want {
				t.Fatalf("Trim(%q) = %q, want %q", a, got, want)
			}
			if f, err := ToNumber(m, ra); err != nil || !sameNumber(f, value.ParseNumber(a)) {
				t.Fatalf("ToNumber(%q) = %v", a, f)
			}
			if h, err := Hash(m, ra); err != nil || h != HashString(a) {
				t.Fatalf("Hash(%q) differs", a)
			}
			for _, b := range texts {
				ub := wtf8.Decode(b)
				for _, rb := range forms(t, m, b)[:1] {
					pairCase(t, m, a, b, ua, ub, ra, rb)
				}
			}
		}
	}
}

func sameNumber(a, b float64) bool { return a == b || math.IsNaN(a) && math.IsNaN(b) }

func pairCase(t *testing.T, m *mem.Memory, a, b string, ua, ub []uint16, ra, rb uint32) {
	t.Helper()
	if eq, err := Equal(m, ra, rb); err != nil || eq != (a == b) {
		t.Fatalf("Equal(%q, %q) = %v", a, b, eq)
	}
	if c, err := Compare(m, ra, rb); err != nil || c != wtf8.Compare(a, b) {
		t.Fatalf("Compare(%q, %q) = %d", a, b, c)
	}
	c, err := Concat(m, ra, rb)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := text(t, m, c), wtf8.Encode(append(append([]uint16{}, ua...), ub...)); got != want {
		t.Fatalf("Concat(%q, %q) = %q, want %q", a, b, got, want)
	}
	for from := -1; from <= len(ua)+1; from++ {
		if i, err := IndexOf(m, ra, rb, from); err != nil || i != refIndex(ua, ub, from) {
			t.Fatalf("IndexOf(%q, %q, %d) = %d, want %d", a, b, from, i, refIndex(ua, ub, from))
		}
		if i, err := LastIndexOf(m, ra, rb, from); err != nil || i != refLastIndex(ua, ub, max(from, 0)) {
			t.Fatalf("LastIndexOf(%q, %q, %d) = %d, want %d", a, b, from, i, refLastIndex(ua, ub, max(from, 0)))
		}
		pos := max(0, min(from, len(ua)))
		want := pos+len(ub) <= len(ua) && unitsEq(ua[pos:pos+len(ub)], ub)
		if ok, err := StartsWith(m, ra, rb, from); err != nil || ok != want {
			t.Fatalf("StartsWith(%q, %q, %d) = %v", a, b, from, ok)
		}
		want = pos-len(ub) >= 0 && unitsEq(ua[pos-len(ub):pos], ub)
		if ok, err := EndsWith(m, ra, rb, from); err != nil || ok != want {
			t.Fatalf("EndsWith(%q, %q, %d) = %v", a, b, from, ok)
		}
	}
}

func TestBuilderUnits(t *testing.T) {
	m := mem.New(1<<20, 1<<12)
	var b Builder
	b.Init(m)
	units := wtf8.Decode("ab" + smile + "é日" + hiSur + "z" + loSur)
	for _, u := range units {
		if err := b.WriteUnit(u); err != nil {
			t.Fatal(err)
		}
	}
	for range 100 {
		if err := b.WriteString("xyz"); err != nil {
			t.Fatal(err)
		}
	}
	r, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	want := wtf8.Encode(units)
	for range 100 {
		want += "xyz"
	}
	if got := text(t, m, r); got != want {
		t.Fatalf("builder = %q, want %q", got, want)
	}
	if m.ReadU32(mem.Ref(r), 4) != uint32(len(want)) {
		t.Fatal("a finished string is not frozen (cap != len)")
	}
	if ASCIIState(m, r) != value.StrAsciiNo {
		t.Fatal("builder recorded a non-ASCII result as ASCII")
	}
}

func TestNumberAndCase(t *testing.T) {
	m := mem.New(1<<20, 1<<12)
	for _, f := range []float64{0, -1, 42, 1.5, 1e21, 1e-7, math.Inf(-1), math.NaN()} {
		r, err := FromNumber(m, f)
		if err != nil {
			t.Fatal(err)
		}
		if got := text(t, m, r); got != value.NumberToString(f) {
			t.Fatalf("FromNumber(%v) = %q", f, got)
		}
	}
	src := flat(t, m, "Hello, World")
	lo, ok, err := ASCIICase(m, src, false)
	if err != nil || !ok || text(t, m, lo) != "hello, world" {
		t.Fatalf("lower = %q %v", text(t, m, lo), ok)
	}
	up, ok, err := ASCIICase(m, src, true)
	if err != nil || !ok || text(t, m, up) != "HELLO, WORLD" {
		t.Fatalf("upper = %q %v", text(t, m, up), ok)
	}
	same := flat(t, m, "already lower")
	if r, ok, _ := ASCIICase(m, same, false); !ok || r != same {
		t.Fatal("an unchanged string was copied")
	}
	if _, ok, _ := ASCIICase(m, flat(t, m, "héllo"), true); ok {
		t.Fatal("a non-ASCII string took the ASCII mapping")
	}
}

// TestNoGoGarbage proves the operations allocate nothing on the Go heap, over flat and cons strings,
// ASCII and not.
func TestNoGoGarbage(t *testing.T) {
	m := mem.New(64<<20, 1<<12)
	left, right := flat(t, m, "the quick brown "+smile+" fox jumps"), flat(t, m, " over the lazy dog é")
	hay := cons(t, m, left, right)
	// rope is a fresh rope over hay's leaves: AllocsPerRun's warm-up run flattens hay itself.
	rope := func() uint32 {
		c, err := m.Alloc(value.TagConsString, value.ConsBodySize)
		if err != nil {
			panic(err)
		}
		m.WriteU32(c, value.ConsLenOff, Len(m, left)+Len(m, right))
		m.WriteU32(c, value.ConsLeftOff, left)
		m.WriteU32(c, value.ConsRightOff, right)
		return uint32(c)
	}
	asciiHay := cons(t, m, flat(t, m, "the quick brown fox jumps"), flat(t, m, " over the lazy dog"))
	needle := flat(t, m, "lazy")
	other := flat(t, m, "the quick brown fox")
	pad := flat(t, m, "  padded  ")
	ops := map[string]func(){
		"Flatten":     func() { Flatten(m, rope()) },
		"EqualRope":   func() { Equal(m, rope(), other) },
		"IndexOfRope": func() { IndexOf(m, rope(), needle, 3) },
		"Equal":       func() { Equal(m, hay, other) },
		"Compare":     func() { Compare(m, hay, other) },
		"Hash":        func() { Hash(m, hay) },
		"UnitLen":     func() { UnitLen(m, hay) },
		"UnitAt":      func() { UnitAt(m, hay, 20) },
		"IndexOf":     func() { IndexOf(m, hay, needle, 3) },
		"IndexOfA":    func() { IndexOf(m, asciiHay, needle, 3) },
		"LastIndexOf": func() { LastIndexOf(m, hay, needle, 40) },
		"StartsWith":  func() { StartsWith(m, hay, other, 0) },
		"EndsWith":    func() { EndsWith(m, asciiHay, needle, 40) },
		"Slice":       func() { Slice(m, hay, 2, 30) },
		"Concat":      func() { Concat(m, hay, needle) },
		"Trim":        func() { Trim(m, pad, true, true) },
		"ToNumber":    func() { ToNumber(m, pad) },
		"FromNumber":  func() { FromNumber(m, 1.25) },
		"FromUnit":    func() { FromUnit(m, 0xE9) },
		"WriteSlice": func() {
			var b Builder
			b.Init(m)
			b.WriteSlice(hay, 3, 21)
			b.Finish()
		},
		"ASCIICase": func() { ASCIICase(m, asciiHay, true) },
		"Builder": func() {
			var b Builder
			b.Init(m)
			b.WriteRef(hay)
			b.WriteUnit(0xD83D)
			b.WriteUnit(0xDE00)
			b.Finish()
		},
	}
	for name, op := range ops {
		if n := testing.AllocsPerRun(100, op); n != 0 {
			t.Errorf("%s: %v Go allocations per run, want 0", name, n)
		}
	}
}
