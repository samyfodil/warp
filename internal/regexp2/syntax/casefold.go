package syntax

import "sort"

// ECMAScript case-insensitive matching is NOT "lowercase both sides", which is what this .NET-derived
// engine did (unicode.ToLower in the parser, the runner and the Boyer-Moore prefix). It is the
// Canonicalize abstract operation, 22.2.2.7.3:
//
//	Canonicalize ( rer, ch )
//	1. If rer.[[Unicode]] is true and rer.[[IgnoreCase]] is true, then
//	   a. If the file CaseFolding.txt of the UCD provides a simple or common case folding mapping for
//	      ch, return the result of applying that mapping to ch.
//	   b. Return ch.
//	2. If rer.[[IgnoreCase]] is false, return ch.
//	3. Assert: ch is a UTF-16 code unit.
//	4. Let cp be the code point whose numeric value is that of ch.
//	5. Let u be toUppercase(cp) per the Unicode Default Case Conversion.
//	6. If u does not consist of a single code unit, return ch.
//	7. Let cu be u's single code unit element.
//	8. If the numeric value of ch >= 128 and the numeric value of cu < 128, return ch.
//	9. Return cu.
//
// The two disagree in both directions, which is why swapping them moves thousands of differential
// cases: ToLower joins pairs Canonicalize keeps apart (U+212A KELVIN SIGN lowercases to 'k', so
// /\u212a/i wrongly matched "k" — step 8 exists precisely to stop that) and separates pairs
// Canonicalize joins (U+1FD3 and U+0390 are the same folded character but neither is the other's
// lowercase, so /[\u0390]/ui wrongly missed U+1FD3).
//
// The structure of the old model carries over unchanged: canonicalize the PATTERN's characters and
// sets once at compile time, canonicalize each SUBJECT character at match time, compare the two. That
// is sound because Canonicalize is idempotent (asserted in gen/casefold when the tables are built),
// which also means a set may keep its pre-canonical members: no canonicalized subject character can
// ever equal one, so they are unreachable rather than wrong.

// CaseMode selects which canonicalization a compiled program uses for case-insensitive comparison. It
// is a whole-pattern property — the ECMAScript inline modifiers `(?i:…)` / `(?-i:…)` turn case
// sensitivity on and off per node (the Ci opcode bit), but never change which mapping applies.
type CaseMode uint8

const (
	// CaseFoldLower is the .NET behaviour: unicode.ToLower on both sides. Used when the pattern was
	// not compiled with the ECMAScript option.
	CaseFoldLower CaseMode = iota
	// CaseFoldECMA is Canonicalize for an ECMAScript pattern without `u`/`v`.
	CaseFoldECMA
	// CaseFoldECMAUnicode is Canonicalize for an ECMAScript pattern with `u` or `v`.
	CaseFoldECMAUnicode
)

// CaseModeFor returns the CaseMode implied by a pattern's options.
func CaseModeFor(opt RegexOptions) CaseMode {
	if opt&ECMAScript == 0 {
		return CaseFoldLower
	}
	if opt&(Unicode|UnicodeSets) != 0 {
		return CaseFoldECMAUnicode
	}
	return CaseFoldECMA
}

// Canonicalize maps ch to its case-equivalence representative under this mode. CaseFoldLower is
// handled by the caller (it needs unicode.ToLower, which this package deliberately does not use for
// ECMAScript patterns); calling it here returns ch unchanged.
func (m CaseMode) Canonicalize(ch rune) rune {
	switch m {
	case CaseFoldECMA:
		return lookupCaseMap(ecmaUpperRanges, ch)
	case CaseFoldECMAUnicode:
		return lookupCaseMap(scfRanges, ch)
	}
	return ch
}

// IsECMA reports whether this mode is one of the ECMAScript canonicalizations.
func (m CaseMode) IsECMA() bool { return m == CaseFoldECMA || m == CaseFoldECMAUnicode }

// lookupCaseMap returns ch's image under tbl, or ch when tbl does not map it.
func lookupCaseMap(tbl []caseMapRange, ch rune) rune {
	i := sort.Search(len(tbl), func(i int) bool { return tbl[i].hi >= ch })
	if i == len(tbl) {
		return ch
	}
	r := tbl[i]
	if ch < r.lo || (ch-r.lo)%r.stride != 0 {
		return ch
	}
	return ch + r.delta
}

// eachCaseMapped calls fn(ch, image) for every code point in [lo,hi] that tbl maps somewhere else. It
// is how a whole character-class range is canonicalized without walking a million code points: a set
// like `[\u0000-\uffff]` has only ~1500 case-varying members.
func eachCaseMapped(tbl []caseMapRange, lo, hi rune, fn func(ch, image rune)) {
	i := sort.Search(len(tbl), func(i int) bool { return tbl[i].hi >= lo })
	for ; i < len(tbl) && tbl[i].lo <= hi; i++ {
		r := tbl[i]
		start := r.lo
		if start < lo {
			// advance to the first on-stride code point at or after lo
			start += ((lo - r.lo) + r.stride - 1) / r.stride * r.stride
		}
		for ch := start; ch <= r.hi && ch <= hi; ch += r.stride {
			fn(ch, ch+r.delta)
		}
	}
}

// caseTable returns the mapping table this mode canonicalizes with, or nil for CaseFoldLower.
func (m CaseMode) caseTable() []caseMapRange {
	switch m {
	case CaseFoldECMA:
		return ecmaUpperRanges
	case CaseFoldECMAUnicode:
		return scfRanges
	}
	return nil
}

// basicWordChar is "a-zA-Z0-9_", the sixty-three characters of GetWordCharacters step 1.
func basicWordChar(r rune) bool {
	return r == '_' || ('0' <= r && r <= '9') || ('A' <= r && r <= 'Z') || ('a' <= r && r <= 'z')
}

// extraWordChars is GetWordCharacters (22.2.2.7.2) step 2 for the unicode+ignoreCase modifiers: every
// character that is not in "a-zA-Z0-9_" but whose Canonicalize is. Simple case folding maps only
// U+017F LATIN SMALL LETTER LONG S (to "s") and U+212A KELVIN SIGN (to "k") into that set, but the
// list is derived from the table rather than written down so a Unicode bump carries automatically. The
// spec asserts this set is empty for every other combination of modifiers, and it is: the non-unicode
// Canonicalize cannot produce an ASCII character from a non-ASCII one (step 8), and no ASCII
// non-word character uppercases into a word character.
var extraWordChars = func() []rune {
	var out []rune
	eachCaseMapped(scfRanges, 0, 0x10FFFF, func(ch, image rune) {
		if !basicWordChar(ch) && basicWordChar(image) {
			out = append(out, ch)
		}
	})
	return out
}()

// IsECMAWordCharMod is IsWordChar's membership test (22.2.2.9 step 2): is ch in
// WordCharacters(rer)? Unlike the character-class escapes, this consults the RAW character, so the
// modifiers in scope at the `\b` decide whether the two extra folding characters count — which is what
// makes `/(?-i:\b)/ui` differ from `/\b/ui`.
func IsECMAWordCharMod(ch rune, ignoreCase bool, mode CaseMode) bool {
	if basicWordChar(ch) {
		return true
	}
	if !ignoreCase || mode != CaseFoldECMAUnicode {
		return false
	}
	for _, e := range extraWordChars {
		if e == ch {
			return true
		}
	}
	return false
}
