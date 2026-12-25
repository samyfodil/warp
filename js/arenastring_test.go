package js

import (
	"slices"
	"testing"
)

// The arena string API reads, compares and builds strings where they lie, ropes and non-ASCII text
// included, and allocates nothing on the Go heap doing it.
func TestArenaStrings(t *testing.T) {
	r := newRT(t)
	ascii := must(t)(r.RunString(`"text/HTML"`))
	rope := must(t)(r.RunString(`"caf" + "é 😀 x".repeat(3)`))
	lone := must(t)(r.RunString(`"a\ud800"`))
	low := must(t)(r.RunString(`"\udc00b"`))

	for _, s := range []Value{ascii, rope, lone} {
		want := must2[[]uint16](t)(s.AppendUnits(nil))
		rd, err := s.Reader()
		if err != nil || rd.Len() != len(want) {
			t.Fatalf("Reader of %q: len %d, %v; want %d", s.String(), rd.Len(), err, len(want))
		}
		for i, u := range want {
			if rd.At(i) != u {
				t.Fatalf("%q At(%d) = %x, want %x", s.String(), i, rd.At(i), u)
			}
		}
	}
	if rd, err := r.Number(1).Reader(); err != nil || rd.Len() != 0 {
		t.Fatalf("a number's reader reads %d units, %v", rd.Len(), err)
	}

	if !ascii.EqualsString("text/HTML") || ascii.EqualsString("text/html") || !rope.EqualsString("café 😀 xé 😀 xé 😀 x") ||
		r.Number(1).EqualsString("1") || (Value{}).EqualsString("undefined") {
		t.Fatal("EqualsString")
	}

	built := must(t)(r.BuildString(func(b *StringBuilder) error {
		b.WriteValue(ascii)
		b.WriteString(";")
		b.WriteSlice(rope, 2, 6)
		b.WriteInt(-42)
		b.WriteValue(lone)
		b.WriteValue(low) // the lone surrogates meet as a pair
		b.WriteUnit('!')
		return b.WriteValue(r.Number(7))
	}))
	if got, want := must2[[]uint16](t)(built.AppendUnits(nil)), []uint16{'t', 'e', 'x', 't', '/', 'H', 'T', 'M', 'L', ';', 'f', 0xe9, ' ', 0xd83d, '-', '4', '2', 'a', 0xd800, 0xdc00, 'b', '!'}; !slices.Equal(got, want) {
		t.Fatalf("built %x, want %x", got, want)
	}
	if pair := must(t)(r.RunString(`"a𐀀b!"`)); !built.StrictEquals(must(t)(r.Concat(must(t)(r.Substring(built, 0, 17)), pair))) {
		t.Fatal("a joined pair is not the pair's own text")
	}
	nested := must(t)(r.BuildString(func(b *StringBuilder) error {
		b.WriteString("<")
		inner, err := r.BuildString(func(b *StringBuilder) error { return b.WriteString("in") })
		if err != nil {
			return err
		}
		b.WriteValue(inner)
		return b.WriteString(">")
	}))
	if !nested.EqualsString("<in>") {
		t.Fatalf("nested build %q", nested.String())
	}

	obj := must(t)(r.RunString(`({ toString() { return "from toString" } })`))
	for _, c := range []struct {
		v    Value
		want string
	}{{r.Number(1.5), "1.5"}, {r.Bool(true), "true"}, {obj, "from toString"}, {ascii, "text/HTML"}} {
		if s, err := r.ToStringValue(c.v); err != nil || !s.IsString() || !s.EqualsString(c.want) {
			t.Fatalf("ToStringValue = %q, %v; want %q", s.String(), err, c.want)
		}
	}
	if _, err := r.ToStringValue(must(t)(r.RunString(`Symbol("s")`))); err == nil {
		t.Fatal("a Symbol's ToStringValue does not throw")
	}

	m := must(t)(r.RunString(`new Map([["a", 1], ["b", 2], ["c", 3]])`))
	if _, err := m.MapDelete(must(t)(r.ToValue("b"))); err != nil {
		t.Fatal(err)
	}
	var walked string
	for i := 0; ; {
		k, v, next, ok, err := m.MapEntryAt(i)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		walked += k.String() + "=" + v.String() + " "
		i = next
	}
	if walked != "a=1 c=3 " {
		t.Fatalf("walked %q", walked)
	}
	if _, _, _, _, err := ascii.MapEntryAt(0); err == nil {
		t.Fatal("a string walked as a Map")
	}

	n := testing.AllocsPerRun(100, func() {
		r.HandleScope(func() error {
			s, err := r.BuildString(func(b *StringBuilder) error {
				b.WriteValue(ascii)
				b.WriteSlice(rope, 0, 5)
				return b.WriteInt(1234567)
			})
			if err != nil || !s.EqualsString("text/HTMLcafé 1234567") {
				t.Fatal("build")
			}
			rd, _ := rope.Reader()
			for i := range rd.Len() {
				rd.At(i)
			}
			if v, err := r.ToStringValue(r.Number(12)); err != nil || !v.EqualsString("12") {
				t.Fatal("ToStringValue")
			}
			for i := 0; ; {
				_, _, next, ok, err := m.MapEntryAt(i)
				if err != nil || !ok {
					return err
				}
				i = next
			}
		})
	})
	if n != 0 {
		t.Fatalf("arena string work allocated %v Go objects, want 0", n)
	}
}

func must2[T any](t testing.TB) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}
