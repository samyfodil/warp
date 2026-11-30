// Package uax29 implements Unicode Text Segmentation (UAX #29): the default grapheme cluster, word
// and sentence boundary rules, over UTF-16 code units.
//
// The property tables are generated from the UCD (see gen/main.go); this file is the literal rule set.
// The API works in UTF-16 code-unit indices because that is what a JavaScript String index is: the
// boundaries an Intl.Segmenter reports must be positions in the code-unit sequence, and a boundary
// never falls inside a valid surrogate pair (a pair is one code point, hence inside one cluster).
package uax29

import "sort"

// Granularity selects a rule set.
type Granularity int

const (
	Grapheme Granularity = iota
	Word
	Sentence
)

// lookup binary-searches a sorted, non-overlapping range table.
func lookup(tab []segRange, r rune) uint8 {
	i := sort.Search(len(tab), func(i int) bool { return tab[i].hi >= r })
	if i < len(tab) && tab[i].lo <= r {
		return tab[i].val
	}
	return 0
}

func gcbOf(r rune) uint8  { return lookup(gcbTable, r) }
func wbOf(r rune) uint8   { return lookup(wbTable, r) }
func sbOf(r rune) uint8   { return lookup(sbTable, r) }
func incbOf(r rune) uint8 { return lookup(incbTable, r) }
func extPict(r rune) bool { return lookup(extPictTable, r) != 0 }

// decode converts a UTF-16 code-unit sequence into code points, recording for each code point the
// index of the code unit it starts at. A lone surrogate is its own code point (WTF-16), which is what
// a JavaScript String can hold and what the segmentation rules must therefore tolerate.
func decode(units []uint16) (cps []rune, at []int) {
	cps = make([]rune, 0, len(units))
	at = make([]int, 0, len(units)+1)
	for i := 0; i < len(units); {
		c := rune(units[i])
		n := 1
		if c >= 0xD800 && c <= 0xDBFF && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] <= 0xDFFF {
			c = 0x10000 + (c-0xD800)<<10 + (rune(units[i+1]) - 0xDC00)
			n = 2
		}
		cps = append(cps, c)
		at = append(at, i)
		i += n
	}
	at = append(at, len(units))
	return cps, at
}

// Boundaries returns every break position in units, in increasing order, for the given granularity.
// The result always starts with 0 and ends with len(units); an empty input yields just {0}.
func Boundaries(units []uint16, g Granularity) []int {
	cps, at := decode(units)
	if len(cps) == 0 {
		return []int{0}
	}
	var brk []bool // brk[i] reports a break BEFORE code point i, for i in [1,len(cps))
	switch g {
	case Word:
		brk = wordBreaks(cps)
	case Sentence:
		brk = sentenceBreaks(cps)
	default:
		brk = graphemeBreaks(cps)
	}
	out := make([]int, 0, len(cps)+1)
	out = append(out, 0)
	for i := 1; i < len(cps); i++ {
		if brk[i] {
			out = append(out, at[i])
		}
	}
	return append(out, len(units))
}

// ── grapheme cluster boundaries (UAX #29 §3.1) ───────────────────────────────────────

// graphemeBreaks applies GB1..GB999. brk[i] is the verdict for the boundary between cps[i-1] and
// cps[i]; the rules are tried in order and the first that matches decides, GB999 (break) being last.
func graphemeBreaks(cps []rune) []bool {
	n := len(cps)
	brk := make([]bool, n)
	cls := make([]uint8, n)
	for i, r := range cps {
		cls[i] = gcbOf(r)
	}
	// GB12 (sot (RI RI)* RI × RI) and GB13 ([^RI] (RI RI)* RI × RI) together say: join iff the run of
	// Regional_Indicators immediately before this position has ODD length.
	riRun := 0
	for i := 1; i < n; i++ {
		if cls[i-1] == gcbRegionalIndicator {
			riRun++
		} else {
			riRun = 0
		}
		a, b := cls[i-1], cls[i]
		switch {
		case a == gcbCR && b == gcbLF: // GB3
			brk[i] = false
		case a == gcbControl || a == gcbCR || a == gcbLF: // GB4
			brk[i] = true
		case b == gcbControl || b == gcbCR || b == gcbLF: // GB5
			brk[i] = true
		case a == gcbL && (b == gcbL || b == gcbV || b == gcbLV || b == gcbLVT): // GB6
			brk[i] = false
		case (a == gcbLV || a == gcbV) && (b == gcbV || b == gcbT): // GB7
			brk[i] = false
		case (a == gcbLVT || a == gcbT) && b == gcbT: // GB8
			brk[i] = false
		case b == gcbExtend || b == gcbZWJ: // GB9
			brk[i] = false
		case b == gcbSpacingMark: // GB9a
			brk[i] = false
		case a == gcbPrepend: // GB9b
			brk[i] = false
		case incbConsonantBefore(cps, i): // GB9c
			brk[i] = false
		case a == gcbZWJ && extPict(cps[i]) && extPictBeforeZWJ(cps, cls, i-1): // GB11
			brk[i] = false
		case a == gcbRegionalIndicator && b == gcbRegionalIndicator && riRun%2 == 1: // GB12/GB13
			brk[i] = false
		default: // GB999
			brk[i] = true
		}
	}
	return brk
}

// extPictBeforeZWJ tests GB11's left context: \p{Extended_Pictographic} Extend* ending at zwj (which
// is the index OF the ZWJ).
func extPictBeforeZWJ(cps []rune, cls []uint8, zwj int) bool {
	j := zwj - 1
	for j >= 0 && cls[j] == gcbExtend {
		j--
	}
	return j >= 0 && extPict(cps[j])
}

// incbConsonantBefore tests GB9c:
//
//	InCB=Consonant [InCB=Extend InCB=Linker]* InCB=Linker [InCB=Extend InCB=Linker]* × InCB=Consonant
//
// i is the position of the candidate right-hand Consonant.
func incbConsonantBefore(cps []rune, i int) bool {
	if incbOf(cps[i]) != incbConsonant {
		return false
	}
	sawLinker := false
	for j := i - 1; j >= 0; j-- {
		switch incbOf(cps[j]) {
		case incbLinker:
			sawLinker = true
		case incbExtend:
			// keep scanning
		case incbConsonant:
			return sawLinker
		default:
			return false
		}
	}
	return false
}

// ── word boundaries (UAX #29 §4.1) ───────────────────────────────────────────────────

func isAHLetter(c uint8) bool   { return c == wbALetter || c == wbHebrewLetter }
func isMidNumLetQ(c uint8) bool { return c == wbMidNumLet || c == wbSingleQuote }

// wordBreaks applies WB1..WB999.
//
// Two layers, because UAX #29 states that rules WB1–WB3d take precedence over the WB4 ignore rule:
//
//	WB4:  X (Extend | Format | ZWJ)* → X
//
//	 1. WB3..WB3d are decided on the RAW adjacency. This is what keeps <WSegSpace, Extend, WSegSpace>
//	    from being read as <WSegSpace, WSegSpace> and joined by WB3d — the conformance suite's line
//	    1206 is exactly that case, and it must break before the second space.
//	 2. Everything from WB5 on runs over the sequence with the ignorables collapsed onto their
//	    predecessor ("sig"), and a boundary may only fall before a significant code point.
func wordBreaks(cps []rune) []bool {
	n := len(cps)
	brk := make([]bool, n)
	cls := make([]uint8, n)
	for i, r := range cps {
		cls[i] = wbOf(r)
	}
	ignorable := func(i int) bool {
		return cls[i] == wbExtend || cls[i] == wbFormat || cls[i] == wbZWJ
	}
	// WB4's X may not be CR/LF/Newline, so those never absorb a following ignorable: sig collects the
	// indices the reduced sequence is made of, and sigAt inverts it.
	var sig []int
	sigAt := make([]int, n)
	for i := 0; i < n; i++ {
		if i > 0 && ignorable(i) && cls[i-1] != wbCR && cls[i-1] != wbLF && cls[i-1] != wbNewline {
			sigAt[i] = -1
			continue
		}
		sigAt[i] = len(sig)
		sig = append(sig, i)
	}
	m := len(sig)
	// c(k) is the Word_Break class of the k-th significant code point.
	c := func(k int) uint8 {
		if k < 0 || k >= m {
			return 0xFF // out of range: matches nothing
		}
		return cls[sig[k]]
	}
	// WB15/WB16 join a pair of Regional_Indicators: join iff the run immediately before is odd.
	riRun := make([]int, m)
	for k, run := 0, 0; k < m; k++ {
		riRun[k] = run
		if c(k) == wbRegionalIndicator {
			run++
		} else {
			run = 0
		}
	}
	for i := 1; i < n; i++ {
		a, b := cls[i-1], cls[i]
		// Layer 1: the raw-adjacency rules.
		switch {
		case a == wbCR && b == wbLF: // WB3
			continue // brk[i] stays false
		case a == wbNewline || a == wbCR || a == wbLF: // WB3a
			brk[i] = true
			continue
		case b == wbNewline || b == wbCR || b == wbLF: // WB3b
			brk[i] = true
			continue
		case a == wbZWJ && extPict(cps[i]): // WB3c
			continue
		case a == wbWSegSpace && b == wbWSegSpace: // WB3d
			continue
		}
		// Layer 2: WB4 glues an ignorable to its predecessor; anything else consults the reduced view.
		k := sigAt[i]
		if k < 0 {
			continue
		}
		a, b = c(k-1), c(k)
		var brake bool
		switch {
		case isAHLetter(a) && isAHLetter(b): // WB5
			brake = false
		case isAHLetter(a) && (b == wbMidLetter || isMidNumLetQ(b)) && isAHLetter(c(k+1)): // WB6
			brake = false
		case (a == wbMidLetter || isMidNumLetQ(a)) && isAHLetter(b) && isAHLetter(c(k-2)): // WB7
			brake = false
		case a == wbHebrewLetter && b == wbSingleQuote: // WB7a
			brake = false
		case a == wbHebrewLetter && b == wbDoubleQuote && c(k+1) == wbHebrewLetter: // WB7b
			brake = false
		case a == wbDoubleQuote && b == wbHebrewLetter && c(k-2) == wbHebrewLetter: // WB7c
			brake = false
		case a == wbNumeric && b == wbNumeric: // WB8
			brake = false
		case isAHLetter(a) && b == wbNumeric: // WB9
			brake = false
		case a == wbNumeric && isAHLetter(b): // WB10
			brake = false
		case (a == wbMidNum || isMidNumLetQ(a)) && b == wbNumeric && c(k-2) == wbNumeric: // WB11
			brake = false
		case a == wbNumeric && (b == wbMidNum || isMidNumLetQ(b)) && c(k+1) == wbNumeric: // WB12
			brake = false
		case a == wbKatakana && b == wbKatakana: // WB13
			brake = false
		case (isAHLetter(a) || a == wbNumeric || a == wbKatakana || a == wbExtendNumLet) && b == wbExtendNumLet: // WB13a
			brake = false
		case a == wbExtendNumLet && (isAHLetter(b) || b == wbNumeric || b == wbKatakana): // WB13b
			brake = false
		case a == wbRegionalIndicator && b == wbRegionalIndicator && riRun[k]%2 == 1: // WB15/WB16
			brake = false
		default: // WB999
			brake = true
		}
		brk[i] = brake
	}
	return brk
}

// ── sentence boundaries (UAX #29 §5.1) ───────────────────────────────────────────────

func sbParaSep(c uint8) bool { return c == sbSep || c == sbCR || c == sbLF }

// sentenceBreaks applies SB1..SB998. SB5 ("X (Extend | Format)* → X") is handled the same way WB4 is:
// the rules run over the sequence with the ignorables collapsed onto their predecessor.
func sentenceBreaks(cps []rune) []bool {
	n := len(cps)
	brk := make([]bool, n)
	cls := make([]uint8, n)
	for i, r := range cps {
		cls[i] = sbOf(r)
	}
	var sig []int
	for i := 0; i < n; i++ {
		// SB5 does not reach across a paragraph separator (SB3/SB4 decide first).
		if i > 0 && (cls[i] == sbExtend || cls[i] == sbFormat) && !sbParaSep(cls[i-1]) {
			continue
		}
		sig = append(sig, i)
	}
	m := len(sig)
	c := func(k int) uint8 {
		if k < 0 || k >= m {
			return 0xFF
		}
		return cls[sig[k]]
	}
	for k := 1; k < m; k++ {
		a, b := c(k-1), c(k)
		var brake bool
		switch {
		case a == sbCR && b == sbLF: // SB3
			brake = false
		case sbParaSep(a): // SB4
			brake = true
		case a == sbATerm && b == sbNumeric: // SB6
			brake = false
		case a == sbATerm && b == sbUpper && (c(k-2) == sbUpper || c(k-2) == sbLower): // SB7
			brake = false
		case sb8(c, k, m): // SB8
			brake = false
		case sb8a(c, k): // SB8a
			brake = false
		case sb9(c, k): // SB9
			brake = false
		case sb10(c, k): // SB10
			brake = false
		case sb11(c, k): // SB11
			brake = true
		default: // SB998
			brake = false
		}
		brk[sig[k]] = brake
	}
	return brk
}

// termClose walks back from k-1 over Close* and reports the index of the (S|A)Term that opened the
// run, or -1. `sp` says whether Sp* may also be skipped (SB8/SB8a/SB10/SB11 allow it; SB9 does not).
func termClose(c func(int) uint8, k int, sp bool) int {
	j := k - 1
	if sp {
		for j >= 0 && c(j) == sbSp {
			j--
		}
	}
	for j >= 0 && c(j) == sbClose {
		j--
	}
	if j >= 0 && (c(j) == sbATerm || c(j) == sbSTerm) {
		return j
	}
	return -1
}

// SB8: ATerm Close* Sp* × (¬(OLetter | Upper | Lower | Sep | CR | LF | STerm | ATerm))* Lower
func sb8(c func(int) uint8, k, m int) bool {
	t := termClose(c, k, true)
	if t < 0 || c(t) != sbATerm {
		return false
	}
	for j := k; j < m; j++ {
		switch c(j) {
		case sbLower:
			return true
		case sbOLetter, sbUpper, sbSep, sbCR, sbLF, sbSTerm, sbATerm:
			return false
		}
	}
	return false
}

// SB8a: (STerm | ATerm) Close* Sp* × (SContinue | STerm | ATerm)
func sb8a(c func(int) uint8, k int) bool {
	if b := c(k); b != sbSContinue && b != sbSTerm && b != sbATerm {
		return false
	}
	return termClose(c, k, true) >= 0
}

// SB9: (STerm | ATerm) Close* × (Close | Sp | ParaSep)
func sb9(c func(int) uint8, k int) bool {
	if b := c(k); b != sbClose && b != sbSp && !sbParaSep(b) {
		return false
	}
	return termClose(c, k, false) >= 0
}

// SB10: (STerm | ATerm) Close* Sp* × (Sp | ParaSep)
func sb10(c func(int) uint8, k int) bool {
	if b := c(k); b != sbSp && !sbParaSep(b) {
		return false
	}
	return termClose(c, k, true) >= 0
}

// SB11: (STerm | ATerm) Close* Sp* ParaSep? ÷
func sb11(c func(int) uint8, k int) bool {
	j := k - 1
	if j >= 0 && sbParaSep(c(j)) {
		j--
	}
	return termClose(c, j+1, true) >= 0
}
