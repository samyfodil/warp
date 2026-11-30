package wtf8

import "testing"

// TestEndsWithHighSurrogate pins the predicate the LOWERED template fill uses to decide whether it may
// splice its parts as raw bytes at all. Canonicalize repairs a buffer after the fact; generated code
// cannot call it, so compile.emitConcatTemplateFused instead refuses any part that could supply the LEFT
// half of a split pair and falls back to the pairwise concat. That makes this the exact question "may a
// following piece fuse with this one?", and only a lone HIGH surrogate (ED A0..AF 80..BF) answers yes.
//
// Ablate: `return len(s) >= 3 && s[len(s)-3] == 0xED` (the lead byte alone). d7ff, hangul and
// lone_low_end then fail — and in the engine that is a Korean or U+D000..U+D7FF template needlessly
// losing its one-alloc fill.
//
// The negative rows are the load-bearing half: 0xED also leads U+D000..U+D7FF (most of the Hangul
// syllable block), a lone LOW surrogate cannot start a pair, and an ALREADY-canonical astral character
// is four bytes with no 0xED in it — none of those may answer yes.
func TestEndsWithHighSurrogate(t *testing.T) {
	var (
		hi   = Encode([]uint16{0xD83D}) // ED A0 BD
		lo   = Encode([]uint16{0xDE00}) // ED B8 80
		pair = Encode([]uint16{0xD83D, 0xDE00})
		d7ff = Encode([]uint16{0xD7FF}) // ED 9F BF — a 0xED lead one byte below the surrogates
		hiLo = Encode([]uint16{0xDBFF}) // ED AF BF — the LAST high surrogate, the A0..AF upper edge
	)
	for _, c := range []struct {
		name string
		in   string
		want bool
	}{
		{"lone_high", hi, true},
		{"last_high_surrogate", hiLo, true},
		{"text_then_high", "abc" + hi, true},
		{"low_then_high", lo + hi, true}, // the TAIL is what counts, not what precedes it
		{"astral_then_high", pair + hi, true},
		// Negatives.
		{"empty", "", false},
		{"ascii", "abc", false},
		{"too_short", hi[:2], false}, // a truncated sequence must not be read as a whole one
		{"lone_low_end", lo, false},
		{"canonical_pair", pair, false}, // F0 9F 98 80 — no 0xED at all
		{"d7ff", d7ff, false},
		{"hangul", "한글", false},
		{"high_then_ascii", hi + "a", false},
		{"high_then_low", hi + lo, false}, // already a complete pair: nothing further can fuse with it
	} {
		if got := EndsWithHighSurrogate(c.in); got != c.want {
			t.Errorf("%s: EndsWithHighSurrogate(% x) = %v, want %v", c.name, c.in, got, c.want)
		}
	}
}
