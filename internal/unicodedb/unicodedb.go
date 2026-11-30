// Package unicodedb is CPython's Unicode database: what CPython 3.12's unicodedata module and str
// methods report for each code point, generated from CPython itself by gen/pyunidata (tables.go,
// names.gz). The str methods, the regular expression engine, unicodedata and the tokenizer all ask
// it, so they agree with each other and with CPython; the machine code of str's case methods and of
// String.prototype.toLowerCase and toUpperCase reads its flat Table.
package unicodedb

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"strconv"
	"strings"
	"sync"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

type dbRecord struct {
	cat, bidi, eaw, ccc uint8
	mirrored            bool
}

type typeRecord struct {
	flags                                 uint32
	lower, upper, title, fold             int32
	extLower, extUpper, extTitle, extFold uint16
	decimal, digit                        int8
	numeric                               uint16
}

// The flag bits of a type record.
const (
	fAlpha = 1 << iota
	fDecimal
	fDigit
	fNumeric
	fSpace
	fPrintable
	fLower
	fUpper
	fTitle
	fXIDStart
	fXIDContinue
	fLinebreak
	fCased
	fCaseIgnorable
	fCompExclusion
)

const shift = 7

func lookup(index1, index2 []uint16, r rune) int {
	if r < 0 || r >= 0x110000 {
		return 0
	}
	return int(index2[int(index1[r>>shift])<<shift+int(r&(1<<shift-1))])
}

func db(r rune) *dbRecord       { return &dbRecords[lookup(dbIndex1[:], dbIndex2[:], r)] }
func typ(r rune) *typeRecord    { return &typeRecords[lookup(typeIndex1[:], typeIndex2[:], r)] }
func has(r rune, f uint32) bool { return typ(r).flags&f != 0 }

// Category is unicodedata.category.
func Category(r rune) string { return categoryNames[db(r).cat] }

// Bidirectional is unicodedata.bidirectional.
func Bidirectional(r rune) string { return bidiNames[db(r).bidi] }

// EastAsianWidth is unicodedata.east_asian_width.
func EastAsianWidth(r rune) string { return eawNames[db(r).eaw] }

// Combining is unicodedata.combining, the canonical combining class.
func Combining(r rune) int { return int(db(r).ccc) }

// Mirrored is unicodedata.mirrored.
func Mirrored(r rune) bool { return db(r).mirrored }

// Decomposition is unicodedata.decomposition: the mapping, with its <tag> when not canonical.
func Decomposition(r rune) string { return decompositions[lookup(decompIndex1[:], decompIndex2[:], r)] }

// Decimal is unicodedata.decimal's value, ok false when r has none.
func Decimal(r rune) (int, bool) { d := typ(r).decimal; return int(d), d >= 0 }

// Digit is unicodedata.digit's value, ok false when r has none.
func Digit(r rune) (int, bool) { d := typ(r).digit; return int(d), d >= 0 }

// Numeric is unicodedata.numeric's value, ok false when r has none.
func Numeric(r rune) (float64, bool) {
	s := numerics[typ(r).numeric]
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

// The str predicates of one character.
func IsAlpha(r rune) bool         { return has(r, fAlpha) }
func IsDecimal(r rune) bool       { return has(r, fDecimal) }
func IsDigit(r rune) bool         { return has(r, fDigit) }
func IsNumeric(r rune) bool       { return has(r, fNumeric) }
func IsSpace(r rune) bool         { return has(r, fSpace) }
func IsPrintable(r rune) bool     { return has(r, fPrintable) }
func IsLower(r rune) bool         { return has(r, fLower) }
func IsUpper(r rune) bool         { return has(r, fUpper) }
func IsTitle(r rune) bool         { return has(r, fTitle) }
func IsAlnum(r rune) bool         { return has(r, fAlpha|fDecimal|fDigit|fNumeric) }
func IsLinebreak(r rune) bool     { return has(r, fLinebreak) }
func IsCased(r rune) bool         { return has(r, fCased) }
func IsCaseIgnorable(r rune) bool { return has(r, fCaseIgnorable) }

// IsXIDStart and IsXIDContinue are the identifier properties str.isidentifier tests; '_' starts an
// identifier too.
func IsXIDStart(r rune) bool    { return has(r, fXIDStart) }
func IsXIDContinue(r rune) bool { return has(r, fXIDContinue) }

// The simple case mappings (Py_UNICODE_TOLOWER and the others): one character each.
func ToLower(r rune) rune { return r + rune(typ(r).lower) }
func ToUpper(r rune) rune { return r + rune(typ(r).upper) }
func ToTitle(r rune) rune { return r + rune(typ(r).title) }

// The full case mappings str.lower, upper, title and casefold make of one character.
func Lower(r rune) []rune { return full(r, typ(r).extLower, ToLower) }
func Upper(r rune) []rune { return full(r, typ(r).extUpper, ToUpper) }
func Title(r rune) []rune { return full(r, typ(r).extTitle, ToTitle) }
func Fold(r rune) []rune  { return full(r, typ(r).extFold, ToLower) }

func full(r rune, ext uint16, simple func(rune) rune) []rune {
	if ext == 0 {
		return []rune{simple(r)}
	}
	return hexRunes(extCases[ext])
}

func hexRunes(s string) []rune {
	var out []rune
	for _, h := range strings.Fields(s) {
		v, _ := strconv.ParseUint(h, 16, 32)
		out = append(out, rune(v))
	}
	return out
}

// Names.

//go:embed names.gz
var namesGz []byte

var (
	namesOnce sync.Once
	nameOf    map[rune]string
	codeOf    map[string]rune
	aliasOf   map[string]rune
	seqOf     map[string]string
)

func loadNames() {
	zr, err := gzip.NewReader(bytes.NewReader(namesGz))
	if err != nil {
		panic(err)
	}
	nameOf, codeOf, aliasOf, seqOf = map[rune]string{}, map[string]rune{}, map[string]rune{}, map[string]string{}
	sc := bufio.NewScanner(zr)
	section := ""
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "@") {
			section = line
			continue
		}
		switch section {
		case "":
			h, n, _ := strings.Cut(line, " ")
			v, _ := strconv.ParseUint(h, 16, 32)
			nameOf[rune(v)], codeOf[n] = n, rune(v)
		case "@aliases":
			h, n, _ := strings.Cut(line, " ")
			v, _ := strconv.ParseUint(h, 16, 32)
			aliasOf[n] = rune(v)
		case "@sequences":
			n, cps, _ := strings.Cut(line, ";")
			seqOf[n] = string(hexRunes(cps))
		}
	}
}

// Hangul syllables are named and composed algorithmically (Unicode 3.12 Conjoining Jamo).
const (
	sBase, lBase, vBase, tBase = 0xAC00, 0x1100, 0x1161, 0x11A7
	lCount, vCount, tCount     = 19, 21, 28
	nCount                     = vCount * tCount
	sCount                     = lCount * nCount
)

var jamoL = []string{"G", "GG", "N", "D", "DD", "R", "M", "B", "BB", "S", "SS", "", "J", "JJ", "C", "K", "T", "P", "H"}
var jamoV = []string{"A", "AE", "YA", "YAE", "EO", "E", "YEO", "YE", "O", "WA", "WAE", "OE", "YO", "U", "WEO", "WE", "WI", "YU", "EU", "YI", "I"}
var jamoT = []string{"", "G", "GG", "GS", "N", "NJ", "NH", "D", "L", "LG", "LM", "LB", "LS", "LT", "LP", "LH", "M", "B", "BS", "S", "SS", "NG", "J", "C", "K", "T", "P", "H"}

func isUnified(r rune) bool {
	for _, rg := range unifiedIdeographs {
		if int(r) >= rg[0] && int(r) <= rg[1] {
			return true
		}
	}
	return false
}

// Name is unicodedata.name, ok false for a code point without one.
func Name(r rune) (string, bool) {
	if r >= sBase && r < sBase+sCount {
		s := int(r - sBase)
		return "HANGUL SYLLABLE " + jamoL[s/nCount] + jamoV[s%nCount/tCount] + jamoT[s%tCount], true
	}
	if isUnified(r) {
		return "CJK UNIFIED IDEOGRAPH-" + strings.ToUpper(strconv.FormatInt(int64(r), 16)), true
	}
	namesOnce.Do(loadNames)
	n, ok := nameOf[r]
	return n, ok
}

// Lookup is unicodedata.lookup and \N{name}: a character by its name, case-insensitively; with
// aliases, by an alias too, with sequences, a named sequence. ok false when nothing has the name.
func Lookup(name string, aliases, sequences bool) (string, bool) {
	n := strings.ToUpper(name)
	if rest, ok := strings.CutPrefix(n, "HANGUL SYLLABLE "); ok {
		for l := range jamoL {
			if !strings.HasPrefix(rest, jamoL[l]) {
				continue
			}
			for v := range jamoV {
				if !strings.HasPrefix(rest[len(jamoL[l]):], jamoV[v]) {
					continue
				}
				for t := range jamoT {
					if rest == jamoL[l]+jamoV[v]+jamoT[t] {
						return string(rune(sBase + (l*vCount+v)*tCount + t)), true
					}
				}
			}
		}
	}
	if h, ok := strings.CutPrefix(n, "CJK UNIFIED IDEOGRAPH-"); ok && (len(h) == 4 || len(h) == 5) {
		if v, err := strconv.ParseUint(h, 16, 32); err == nil && isUnified(rune(v)) {
			return string(rune(v)), true
		}
	}
	namesOnce.Do(loadNames)
	if r, ok := codeOf[n]; ok {
		return string(r), true
	}
	if r, ok := aliasOf[n]; ok && aliases {
		return string(r), true
	}
	if sequences {
		if s, ok := seqOf[n]; ok {
			return s, true
		}
	}
	return "", false
}

// The flag bits Table's records hold, for the machine code that reads them (docs/80).
const (
	FlagAlpha         = fAlpha
	FlagDecimal       = fDecimal
	FlagDigit         = fDigit
	FlagNumeric       = fNumeric
	FlagSpace         = fSpace
	FlagPrintable     = fPrintable
	FlagLower         = fLower
	FlagUpper         = fUpper
	FlagTitle         = fTitle
	FlagXIDStart      = fXIDStart
	FlagXIDContinue   = fXIDContinue
	FlagCased         = fCased
	FlagCaseIgnorable = fCaseIgnorable
)

// TableShift is the log2 of the code points a table block holds.
const TableShift = shift

// A table record is TableRecord bytes: the flags (u32), the simple lower, upper and title case
// deltas (i32 each), and the extension numbers (u16 each) of the full lower, upper, title and fold
// mappings, which are 0 for a character whose full mapping is its simple one. Fold's simple mapping
// is the lower one.
const (
	TableRecordShift = 5
	TableRecord      = 1 << TableRecordShift
	RecordLower      = 4
	RecordUpper      = 8
	RecordTitle      = 12
	RecordExtLower   = 16
	RecordExtUpper   = 18
	RecordExtTitle   = 20
	RecordExtFold    = 22
	// ExtEntry is the bytes of a full mapping's entry: up to three code points (u32 each), a 0 ending
	// a shorter one.
	ExtEntry = 12
)

// TableLayout is where Table's four parts begin: the first stage (u16 block numbers by code point
// >> TableShift), the second (u16 record numbers, TableShift bits of code point per block number),
// the records and the full mappings (ExtEntry bytes each, by extension number), and the table's size
// in bytes.
func TableLayout() (stage2, records, exts, size int) {
	stage2 = 2 * len(typeIndex1)
	records = (stage2 + 2*len(typeIndex2) + 3) &^ 3
	exts = records + TableRecord*len(typeRecords)
	return stage2, records, exts, exts + ExtEntry*len(extCases)
}

// Table is the type records and the full mappings as the flat table machine code reads (TableLayout).
func Table() []byte {
	stage2, records, exts, size := TableLayout()
	t := make([]byte, size)
	for i, x := range typeIndex1 {
		binary.LittleEndian.PutUint16(t[2*i:], x)
	}
	for i, x := range typeIndex2 {
		binary.LittleEndian.PutUint16(t[stage2+2*i:], x)
	}
	for i := range typeRecords {
		rec, tr := t[records+TableRecord*i:], &typeRecords[i]
		binary.LittleEndian.PutUint32(rec, tr.flags)
		binary.LittleEndian.PutUint32(rec[RecordLower:], uint32(tr.lower))
		binary.LittleEndian.PutUint32(rec[RecordUpper:], uint32(tr.upper))
		binary.LittleEndian.PutUint32(rec[RecordTitle:], uint32(tr.title))
		binary.LittleEndian.PutUint16(rec[RecordExtLower:], tr.extLower)
		binary.LittleEndian.PutUint16(rec[RecordExtUpper:], tr.extUpper)
		binary.LittleEndian.PutUint16(rec[RecordExtTitle:], tr.extTitle)
		binary.LittleEndian.PutUint16(rec[RecordExtFold:], tr.extFold)
	}
	for i, e := range extCases {
		for j, c := range hexRunes(e) {
			binary.LittleEndian.PutUint32(t[exts+ExtEntry*i+4*j:], uint32(c))
		}
	}
	return t
}

// PinTable copies Table into a pinned cell of m the collector finds no references in, its body's
// address left at mem.HdrUniTab, where machine code reads the table (coreout.TableUnicode).
func PinTable(m *mem.Memory) error { return pin(m, Table(), mem.HdrUniTab) }

// pin copies table data into a pinned cell of m the collector finds no references in, its body's
// address left at header word word.
func pin(m *mem.Memory, data []byte, word mem.Ref) error {
	return m.PinTable(value.TagHandlers, data, word)
}
