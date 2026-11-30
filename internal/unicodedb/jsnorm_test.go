package unicodedb

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"os"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// TestJSNormTableUpToDate checks jsnorm.gz against the table x/text's data makes. ZZ_JSNORM=1
// rewrites it.
func TestJSNormTableUpToDate(t *testing.T) {
	want, err := buildJSNormTable()
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("ZZ_JSNORM") == "1" {
		var buf bytes.Buffer
		zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := zw.Write(want); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("jsnorm.gz", buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := JSNormTable()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("jsnorm.gz is out of date: ZZ_JSNORM=1 go test -run TestJSNormTableUpToDate ./internal/unicodedb/")
	}
}

// TestJSNormTable reads JSNormTable as the machine code does, for every code point: the decompositions
// and classes are x/text's, a Hangul syllable has none, and every composition pair composes under NFC.
func TestJSNormTable(t *testing.T) {
	tab, err := JSNormTable()
	if err != nil {
		t.Fatal(err)
	}
	u16 := func(at int) int { return int(binary.LittleEndian.Uint16(tab[at:])) }
	u32 := func(at int) int { return int(binary.LittleEndian.Uint32(tab[at:])) }
	stage2, records, decomps, pairs, npairs := u32(0), u32(4), u32(8), u32(12), u32(16)
	read := func(off, n int) string {
		var s []rune
		for j := range n {
			s = append(s, rune(u32(decomps+4*(off+j))&(1<<NormCCCShift-1)))
		}
		return string(s)
	}
	for r := rune(0); r <= utf8.MaxRune; r++ {
		blk := u16(NormHeader + 2*int(r>>NormBlockShift))
		rec := records + NormRecord*u16(stage2+2*(blk<<NormBlockShift|int(r&(NormBlock-1))))
		if r >= 0xD800 && r <= 0xDFFF || isHangul(r) {
			if rec != records {
				t.Fatalf("%U has a record", r)
			}
			continue
		}
		s := string(r)
		want := s
		if n := tab[rec+NormRecCanonLen]; n != 0 {
			want = read(u16(rec+NormRecCanonOff), int(n))
		}
		if want != norm.NFD.String(s) {
			t.Fatalf("%U: canonical %q, x/text %q", r, want, norm.NFD.String(s))
		}
		want = s
		if n := tab[rec+NormRecCompatLen]; n != 0 {
			want = read(u16(rec+NormRecCompatOff), int(n))
		}
		if want != norm.NFKD.String(s) {
			t.Fatalf("%U: compatibility %q, x/text %q", r, want, norm.NFKD.String(s))
		}
		if got, want := tab[rec+NormRecCCC], norm.NFC.PropertiesString(s).CCC(); got != want {
			t.Fatalf("%U: class %d, x/text %d", r, got, want)
		}
	}
	prev := uint64(0)
	for i := range npairs {
		at := pairs + NormPair*i
		key := binary.LittleEndian.Uint64(tab[at:])
		if i > 0 && key <= prev {
			t.Fatalf("pair %d is out of order", i)
		}
		prev = key
		a, b, c := rune(key>>32), rune(key&0xffffffff), rune(u32(at+8))
		if norm.NFC.String(string([]rune{a, b})) != string(c) {
			t.Fatalf("%U %U does not compose to %U", a, b, c)
		}
	}
	if npairs < 900 {
		t.Fatalf("%d composition pairs", npairs)
	}
	compose := map[[2]rune]rune{}
	for i := range npairs {
		at := pairs + NormPair*i
		key := binary.LittleEndian.Uint64(tab[at:])
		compose[[2]rune{rune(key >> 32), rune(key & 0xffffffff)}] = rune(u32(at + 8))
	}
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if r >= 0xD800 && r <= 0xDFFF || isHangul(r) {
			continue
		}
		d := []rune(norm.NFD.String(string(r)))
		out := []rune{d[0]}
		for _, c := range d[1:] {
			if p, ok := compose[[2]rune{out[len(out)-1], c}]; ok {
				out[len(out)-1] = p
				continue
			}
			out = append(out, c)
		}
		if want := norm.NFC.String(string(r)); string(out) != want && len(d) <= 3 {
			t.Fatalf("%U: pairs compose %q, x/text %q", r, string(out), want)
		}
	}
}

// TestHangulParts is the multiplications the machine code splits a syllable by, for every syllable.
func TestHangulParts(t *testing.T) {
	for s := range NormSCount {
		l := s * 28533 >> 24
		rem := s - l*NormNCount
		v := rem * 149797 >> 22
		tt := rem - v*NormTCount
		if l != s/NormNCount || v != s%NormNCount/NormTCount || tt != s%NormTCount {
			t.Fatalf("syllable %d: %d %d %d", s, l, v, tt)
		}
	}
}
