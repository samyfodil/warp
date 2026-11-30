package unicodedb

import (
	"encoding/binary"
	"testing"
	"unicode"
	"unicode/utf16"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// TestJSTable reads JSTable as the machine code does, for every code point: the flags agree with
// JSCased and JSCaseIgnorable, and the full upper and lower mappings with x/text's.
func TestJSTable(t *testing.T) {
	tab, err := JSTable()
	if err != nil {
		t.Fatal(err)
	}
	stage2, records, exts, _ := TableLayout()
	u16 := func(at int) int { return int(binary.LittleEndian.Uint16(tab[at:])) }
	u32 := func(at int) int32 { return int32(binary.LittleEndian.Uint32(tab[at:])) }
	full := func(r rune, rec, ext, delta int) string {
		if e := u16(rec + ext); e != 0 {
			var s []rune
			for j := 0; j < ExtEntry/4; j++ {
				if c := u32(exts + ExtEntry*e + 4*j); c != 0 {
					s = append(s, rune(c))
				}
			}
			return string(s)
		}
		return string(r + rune(u32(rec+delta)))
	}
	up, low := cases.Upper(language.Und), cases.Lower(language.Und)
	for r := rune(0); r <= unicode.MaxRune; r++ {
		blk := u16(2 * int(r>>TableShift))
		rec := records + TableRecord*u16(stage2+2*(blk<<TableShift|int(r&(1<<TableShift-1))))
		flags := uint32(u32(rec))
		if got := flags&FlagCased != 0; got != JSCased(r) {
			t.Fatalf("%U: cased %v", r, got)
		}
		if got := flags&FlagCaseIgnorable != 0; got != JSCaseIgnorable(r) {
			t.Fatalf("%U: case-ignorable %v", r, got)
		}
		if utf16.IsSurrogate(r) {
			continue
		}
		s := string(r)
		if got, want := full(r, rec, RecordExtUpper, RecordUpper), up.String(s); got != want {
			t.Fatalf("%U: upper %q, x/text %q", r, got, want)
		}
		if got, want := full(r, rec, RecordExtLower, RecordLower), low.String(s); got != want && r != 'Σ' {
			t.Fatalf("%U: lower %q, x/text %q", r, got, want)
		}
	}
}
