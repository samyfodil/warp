package unicodedb

import (
	"encoding/binary"
	"fmt"
	"sync"
	"unicode"
	"unicode/utf16"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"github.com/samyfodil/warp/internal/mem"
)

// JavaScript's case mappings are those of Go's Unicode version (unicode.Version, x/text's tables),
// newer than CPython's: JSTable is them in Table's layout, so the same machine code reads either.
// Its records hold the flags Cased and Case_Ignorable and the simple and full lower and upper
// mappings; nothing else.

// jsMidLetter is Word_Break MidLetter, MidNumLet and Single_Quote, which Case_Ignorable takes beside
// the general categories JSCaseIgnorable lists; Go's unicode package has no Word_Break table.
var jsMidLetter = []rune{
	0x0027, // ' APOSTROPHE (Single_Quote)
	0x002E, // . FULL STOP (MidNumLet)
	0x003A, // : COLON (MidLetter)
	0x00B7, // · MIDDLE DOT
	0x0387, // · GREEK ANO TELEIA
	0x055F, // ՟ ARMENIAN ABBREVIATION MARK
	0x05F4, // ״ HEBREW PUNCTUATION GERSHAYIM
	0x2018, // ' LEFT SINGLE QUOTATION MARK (MidNumLet)
	0x2019, // ' RIGHT SINGLE QUOTATION MARK (MidNumLet)
	0x2024, // ․ ONE DOT LEADER (MidNumLet)
	0x2027, // ‧ HYPHENATION POINT
	0xFE13, // ︓ PRESENTATION FORM FOR VERTICAL COLON
	0xFE52, // ﹒ SMALL FULL STOP (MidNumLet)
	0xFE55, // ﹕ SMALL COLON
	0xFF07, // ＇ FULLWIDTH APOSTROPHE (MidNumLet)
	0xFF0E, // ． FULLWIDTH FULL STOP (MidNumLet)
	0xFF1A, // ： FULLWIDTH COLON
}

var (
	jsCasedTables  = []*unicode.RangeTable{unicode.Ll, unicode.Lu, unicode.Lt, unicode.Other_Lowercase, unicode.Other_Uppercase}
	jsIgnoreTables = []*unicode.RangeTable{unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk}
)

// JSCased is the derived property Cased: Lowercase (Ll, Other_Lowercase), Uppercase (Lu,
// Other_Uppercase) and gc=Lt.
func JSCased(r rune) bool { return unicode.IsOneOf(jsCasedTables, r) }

// JSCaseIgnorable is the derived property Case_Ignorable: Word_Break MidLetter, MidNumLet or
// Single_Quote, or gc Mn, Me, Cf, Lm or Sk.
func JSCaseIgnorable(r rune) bool {
	for _, m := range jsMidLetter {
		if m == r {
			return true
		}
	}
	return unicode.IsOneOf(jsIgnoreTables, r)
}

// JSTable is JavaScript's case table (made once).
var JSTable = sync.OnceValues(buildJSTable)

// PinJSTable copies JSTable into a pinned cell of m, its body's address at mem.HdrJSCaseTab
// (coreout.TableJSCase).
func PinJSTable(m *mem.Memory) error {
	t, err := JSTable()
	if err != nil {
		return err
	}
	return pin(m, t, mem.HdrJSCaseTab)
}

const (
	jsCasedBit = 1 << iota
	jsIgnoreBit
	jsMapsBit
)

// buildJSTable sets each code point's flags from the range tables, takes the mappings of every
// character in unicode.CaseRanges or cased from x/text, and lays the records out as Table does:
// blocks of 1<<TableShift record numbers, alike blocks shared, within Table's sizes.
func buildJSTable() ([]byte, error) {
	const n = unicode.MaxRune + 1
	bits := make([]uint8, n)
	mark := func(t *unicode.RangeTable, bit uint8) {
		for _, r := range t.R16 {
			for c := uint32(r.Lo); c <= uint32(r.Hi); c += uint32(r.Stride) {
				bits[c] |= bit
			}
		}
		for _, r := range t.R32 {
			for c := r.Lo; c <= r.Hi; c += r.Stride {
				bits[c] |= bit
			}
		}
	}
	for _, t := range jsCasedTables {
		mark(t, jsCasedBit|jsMapsBit)
	}
	for _, t := range jsIgnoreTables {
		mark(t, jsIgnoreBit)
	}
	for _, r := range jsMidLetter {
		bits[r] |= jsIgnoreBit
	}
	for _, cr := range unicode.CaseRanges {
		for c := cr.Lo; c <= cr.Hi; c++ {
			bits[c] |= jsMapsBit
		}
	}
	type record struct {
		flags              uint32
		lower, upper       int32
		extLower, extUpper uint16
	}
	records := []record{{}}
	recordOf := map[record]uint16{{}: 0}
	exts := [][]rune{nil}
	extOf := map[string]uint16{}
	mapping := func(r rune, s string) (int32, uint16, error) {
		rs := []rune(s)
		if len(rs) == 1 {
			return rs[0] - r, 0, nil
		}
		if len(rs) == 0 || len(rs) > ExtEntry/4 {
			return 0, 0, fmt.Errorf("unicodedb: %U maps to %d characters", r, len(rs))
		}
		e, ok := extOf[s]
		if !ok {
			e = uint16(len(exts))
			extOf[s] = e
			exts = append(exts, rs)
		}
		return 0, e, nil
	}
	up, low := cases.Upper(language.Und), cases.Lower(language.Und)
	recs := make([]uint16, n)
	for c := rune(0); c < n; c++ {
		b := bits[c]
		if b == 0 {
			continue
		}
		var x record
		if b&jsCasedBit != 0 {
			x.flags |= FlagCased
		}
		if b&jsIgnoreBit != 0 {
			x.flags |= FlagCaseIgnorable
		}
		if b&jsMapsBit != 0 && !utf16.IsSurrogate(c) {
			var err error
			if x.upper, x.extUpper, err = mapping(c, up.String(string(c))); err != nil {
				return nil, err
			}
			if x.lower, x.extLower, err = mapping(c, low.String(string(c))); err != nil {
				return nil, err
			}
		}
		i, ok := recordOf[x]
		if !ok {
			i = uint16(len(records))
			recordOf[x] = i
			records = append(records, x)
		}
		recs[c] = i
	}
	stage2, recordsAt, extsAt, size := TableLayout()
	const block = 1 << TableShift
	if n/block != len(typeIndex1) || len(records) > len(typeRecords) || len(exts) > len(extCases) {
		return nil, fmt.Errorf("unicodedb: JavaScript's case table (%d records, %d mappings) does not fit Table's layout", len(records), len(exts))
	}
	t := make([]byte, size)
	blocks := map[string]uint16{}
	key := make([]byte, 2*block)
	for i := range n / block {
		for j, x := range recs[i*block : (i+1)*block] {
			binary.LittleEndian.PutUint16(key[2*j:], x)
		}
		k, ok := blocks[string(key)]
		if !ok {
			k = uint16(len(blocks))
			if (int(k)+1)*block > len(typeIndex2) {
				return nil, fmt.Errorf("unicodedb: JavaScript's case table has more blocks than Table's layout")
			}
			blocks[string(key)] = k
			copy(t[stage2+2*block*int(k):], key)
		}
		binary.LittleEndian.PutUint16(t[2*i:], k)
	}
	for i, x := range records {
		rec := t[recordsAt+TableRecord*i:]
		binary.LittleEndian.PutUint32(rec, x.flags)
		binary.LittleEndian.PutUint32(rec[RecordLower:], uint32(x.lower))
		binary.LittleEndian.PutUint32(rec[RecordUpper:], uint32(x.upper))
		binary.LittleEndian.PutUint16(rec[RecordExtLower:], x.extLower)
		binary.LittleEndian.PutUint16(rec[RecordExtUpper:], x.extUpper)
	}
	for i, e := range exts {
		for j, c := range e {
			binary.LittleEndian.PutUint32(t[extsAt+ExtEntry*i+4*j:], uint32(c))
		}
	}
	return t, nil
}
