package regexp2

import (
	"math/rand"
	"strings"
	"testing"
)

// The word-at-a-time scans (scan.go) against the obvious byte loop, over random subjects drawn from
// small alphabets (so candidates, near-misses and overlaps are frequent), every start offset, and
// lengths around the 8-byte word and the 64-byte switch to the word filter.
func TestScanSWARDifferential(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	alpha := []string{"ab", "abc", "abcdefghij", "a\x01b\x00", "\x7f\x01a"}
	rstr := func(a string, n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = a[rng.Intn(len(a))]
		}
		return string(b)
	}
	for iter := 0; iter < 20000; iter++ {
		a := alpha[rng.Intn(len(alpha))]
		subj := rstr(a, rng.Intn(140))
		from := 0
		if len(subj) > 0 {
			from = rng.Intn(len(subj) + 1)
		}
		lit := rstr(a, 1+rng.Intn(5))
		want := strings.Index(subj[from:], lit)
		if want >= 0 {
			want += from
		}
		if got := indexASCII(subj, lit, from); got != want {
			t.Fatalf("indexASCII(%q, %q, %d) = %d, want %d", subj, lit, from, got, want)
		}
		if got := indexASCIISWAR(subj, lit, from); got != want {
			t.Fatalf("indexASCIISWAR(%q, %q, %d) = %d, want %d", subj, lit, from, got, want)
		}
		lits := make([]string, 1+rng.Intn(litSetSWARMax))
		for i := range lits {
			lits[i] = rstr(a, 1+rng.Intn(4))
		}
		wantAny := -1
		for k := from; k < len(subj) && wantAny < 0; k++ {
			for _, l := range lits {
				if strings.HasPrefix(subj[k:], l) {
					wantAny = k
					break
				}
			}
		}
		if got := indexAnyASCII(subj, lits, from); got != wantAny {
			t.Fatalf("indexAnyASCII(%q, %q, %d) = %d, want %d", subj, lits, from, got, wantAny)
		}
		var set [128]bool
		for i := 0; i < 1+rng.Intn(6); i++ {
			lo := rng.Intn(128)
			hi := min(127, lo+rng.Intn(12))
			for c := lo; c <= hi; c++ {
				set[c] = true
			}
		}
		br := newByteRanges(&set)
		if br == nil {
			continue
		}
		subj2 := rstr("\x00\x01/09:@AZ[`az{\x7f"+a, rng.Intn(70))
		from2 := 0
		if len(subj2) > 0 {
			from2 = rng.Intn(len(subj2) + 1)
		}
		want2 := len(subj2)
		for k := from2; k < len(subj2); k++ {
			if set[subj2[k]] {
				want2 = k
				break
			}
		}
		if got := br.index(subj2, from2); got != want2 {
			t.Fatalf("byteRanges.index(%q, %d) = %d, want %d (set %v)", subj2, from2, got, want2, set)
		}
	}
}

// litSet.index against the obvious loop, on all-ASCII subjects and on runes, with sets of every size
// (past litSetSWARMax the scan filters on the first two runes) over alphabets that mix ASCII and
// non-ASCII runes, some of whose pairs share a bucket of the pair filter.
func TestLitSetIndexDifferential(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	alpha := [][]rune{[]rune("ab"), []rune("abc"), []rune("aé"), []rune("aĀ\u0080b"), []rune("x　΁")}
	rstr := func(a []rune, n int) []rune {
		r := make([]rune, n)
		for i := range r {
			r[i] = a[rng.Intn(len(a))]
		}
		return r
	}
	for iter := 0; iter < 20000; iter++ {
		a := alpha[rng.Intn(len(alpha))]
		lits := make([][]rune, 1+rng.Intn(8))
		short := rng.Intn(4) == 0
		for i := range lits {
			n := 2 + rng.Intn(3)
			if short {
				n = 1 + rng.Intn(4)
			}
			lits[i] = rstr(a, n)
		}
		ls := newLitSet(lits)
		subj := rstr(a, rng.Intn(140))
		from := 0
		if len(subj) > 0 {
			from = rng.Intn(len(subj) + 1)
		}
		want := -1
		for k := from; k < len(subj) && want < 0; k++ {
			for _, l := range lits {
				if len(subj)-k >= len(l) && runesHavePrefix(subj[k:], l) {
					want = k
					break
				}
			}
		}
		sub := &Subject{Runes: subj}
		if s := string(subj); len(s) == len(subj) {
			sub.ASCII, sub.IsASCII = s, true
		}
		if got := ls.index(sub, from); got != want {
			t.Fatalf("index(%q, %d) with %q = %d, want %d", string(subj), from, lits, got, want)
		}
	}
}

// BenchmarkLitSetScan is the re_alternation search: three literals over a 204-byte subject whose only
// occurrence is at the end.
func BenchmarkLitSetScan(b *testing.B) {
	s := strings.Repeat("the quick brown fox jumps over the lazy ", 5) + "bird"
	lits := []string{"cat", "dog", "bird"}
	b.Run("four", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if indexAnyASCIIFour(s, lits, 0) != 200 {
				b.Fatal("miss")
			}
		}
	})
	b.Run("any", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if indexAnyASCII(s, lits, 0) != 200 {
				b.Fatal("miss")
			}
		}
	})
	long := strings.Repeat("the quick brown fox jumps over the lazy ", 50) + "bird"
	b.Run("any-long", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if indexAnyASCII(long, lits, 0) != 2000 {
				b.Fatal("miss")
			}
		}
	})
}
