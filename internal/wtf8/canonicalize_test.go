package wtf8

import (
	"math/rand"
	"strings"
	"testing"
	"unsafe"
)

// TestCanonicalize pins the buffer-level repair that JoinPair does one seam at a time: anywhere in a
// spliced WTF-8 buffer, a lone HIGH surrogate (ED A0..AF 80..BF) immediately followed by a lone LOW one
// (ED B0..BF 80..BF) is a valid pair written in 3+3 bytes where the encoding writes 4. Rewriting it
// never changes the decoded code units — the rows assert that separately — only the spelling, which is
// what string identity in the VM is actually made of.
//
// Ablate: make Canonicalize `return s`. Every want shorter than its input then fails on length.
//
// The negative rows are the load-bearing half. 0xED also leads U+D000..U+D7FF (all of Hangul), high+high
// and low+high are not pairs, and a pair that is ALREADY canonical is four bytes with no 0xED at all —
// none of those may be touched.
func TestCanonicalize(t *testing.T) {
	var (
		hi   = Encode([]uint16{0xD83D}) // ED A0 BD
		lo   = Encode([]uint16{0xDE00}) // ED B8 80
		pair = Encode([]uint16{0xD83D, 0xDE00})
		d7ff = Encode([]uint16{0xD7FF}) // ED 9F BF — a 0xED lead that is not a surrogate
	)
	for _, c := range []struct {
		name string
		in   string
		want string
	}{
		{"split_pair", hi + lo, pair},
		{"already_canonical", pair, pair},
		{"prefix_and_suffix", "a" + hi + lo + "b", "a" + pair + "b"},
		{"two_pairs", hi + lo + hi + lo, pair + pair},
		{"pair_then_lone_low", hi + lo + lo, pair + lo},
		{"lone_high_then_pair", hi + hi + lo, hi + pair},
		{"low_high_low", lo + hi + lo, lo + pair},
		{"separated_by_ascii", hi + "-" + lo, hi + "-" + lo},
		// Negatives: nothing here is a high-then-low meeting, so every byte must survive.
		{"empty", "", ""},
		{"ascii", "hello", "hello"},
		{"lone_high_alone", hi, hi},
		{"lone_low_alone", lo, lo},
		{"low_then_high", lo + hi, lo + hi},
		{"two_highs", hi + hi, hi + hi},
		{"two_lows", lo + lo, lo + lo},
		{"d7ff_pair", d7ff + d7ff, d7ff + d7ff},
		{"d7ff_then_low", d7ff + lo, d7ff + lo},
		{"high_then_d7ff", hi + d7ff, hi + d7ff},
		{"astral_then_lone_low", pair + lo, pair + lo},
		{"truncated_tail", hi + lo[:2], hi + lo[:2]}, // six bytes never complete — must not read past
	} {
		got := Canonicalize(c.in)
		if got != c.want {
			t.Errorf("%s: Canonicalize(% x) = % x, want % x", c.name, c.in, got, c.want)
		}
		// The repair is a re-spelling, never a change of contents: the code units must be identical.
		if a, b := Decode(c.in), Decode(got); string(Encode(a)) != string(Encode(b)) {
			t.Errorf("%s: units changed, %v -> %v", c.name, a, b)
		}
	}
}

// canonicalizeRef is the obvious form of Canonicalize: try to fuse at EVERY offset, emit one byte and
// step on when that fails. Over well-formed WTF-8 it is exactly equivalent — 0xED is never a
// continuation byte, so no candidate can begin inside a sequence the real scan steps over — and it is
// deliberately naive, since its whole job is to be the thing the word-at-a-time scan is checked against.
func canonicalizeRef(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if i+6 <= len(s) {
			if fix, ok := fuse(s[i], s[i+1], s[i+2], s[i+3], s[i+4], s[i+5]); ok {
				b.Write(fix[:])
				i += 6
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// TestCanonicalizeMatchesReference is what pins indexHighSurrogate, whose two strategies (a lane-
// parallel word test for 0xED-dense stretches, strings.IndexByte for clean ones) hand off to each other
// at window boundaries and at the 7-byte step that keeps a pair spanning bytes 7 and 8 covered. Those
// seams are invisible to a hand-written table, so the inputs are random splices of every WTF-8 shape —
// including the Hangul that the second-byte test exists to skip and the lone surrogates it must not —
// at lengths that straddle the 8-byte window on both sides.
//
// Ablate: change the step from `i += 7` to `i += 8` in indexHighSurrogate. Rows whose split pair lands
// across a window boundary then survive unfused and the reference disagrees.
func TestCanonicalizeMatchesReference(t *testing.T) {
	pieces := []string{
		"a", "z", "-", "é", "世", "퟿", "가", "한", "\U0001F600",
		Encode([]uint16{0xD83D}), Encode([]uint16{0xDE00}), // lone high, lone low
		Encode([]uint16{0xDBFF}), Encode([]uint16{0xDC00}), // the range ends of both halves
	}
	rng := rand.New(rand.NewSource(20260810))
	for n := 0; n < 4000; n++ {
		var b strings.Builder
		for k := rng.Intn(14); k >= 0; k-- {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		in := b.String()
		if got, want := Canonicalize(in), canonicalizeRef(in); got != want {
			t.Fatalf("Canonicalize(% x) = % x, want % x", in, got, want)
		}
	}
}

// TestCanonicalizeReturnsInputWhenClean: the zero-copy fast path is what makes it affordable to put
// this on EVERY AllocString — a string with nothing to fuse must come back as the same bytes, not a
// rebuilt copy. Compared by backing pointer, because equal contents cannot tell the two apart.
// Ablate: drop the `if b == nil { return s }` arm (build the copy unconditionally) and every row fails.
func TestCanonicalizeReturnsInputWhenClean(t *testing.T) {
	for _, s := range []string{"hello world", "héllo", "世界", "\U0001F600", Encode([]uint16{0xD7FF, 0xD7FF})} {
		if got := Canonicalize(s); unsafe.StringData(got) != unsafe.StringData(s) {
			t.Errorf("Canonicalize(%q) rebuilt the string; want the input returned as-is", s)
		}
	}
}
