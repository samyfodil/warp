package runtime

import (
	"math"
	"strings"
	"sync"

	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"
)

// ── CLDR number symbols + grouping sizes ─────────────────────────────────────────────
//
// PartitionNumberPattern's group/decimal separators, its "nan" and "infinity" strings, and the
// grouping SIZES are locale data: de-DE groups by "." and decimals by ",", en-IN groups by lakh
// (1,00,000 — three digits then twos), zh-TW spells NaN "非數值".
//
// golang.org/x/text carries exactly that CLDR data (it is what backs message.Printer + number), but
// does not export the symbol table. It does not have to: formatting a PROBE value through the printer
// and reading the separators back off the result recovers the same values, because the probe has
// nothing in it but ASCII digits and the symbols themselves. That is a derivation from the vendored
// CLDR tables, not a hand-written list, so it stays correct for every locale x/text covers.

type nfSymbols struct {
	decimal       string // decimal separator
	group         string // grouping separator ("" when the locale does not group)
	minus         string // minus sign (sv uses U+2212, not the ASCII hyphen)
	nan           string
	infinity      string
	percentPrefix string // percent-pattern text before the number ("" for a suffix locale)
	percentSuffix string // percent-pattern text after it (de: NBSP + "%")
	primary       int    // digits in the least significant group
	secondary     int    // digits in every further group (the Indic lakh grouping is 3 then 2s)
}

var (
	nfSymbolsMu    sync.Mutex
	nfSymbolsCache = map[string]*nfSymbols{}
)

// latnSymbols is the fallback for a locale x/text cannot parse at all.
var latnSymbols = &nfSymbols{decimal: ".", group: ",", minus: "-", nan: "NaN", infinity: "∞", percentSuffix: "%", primary: 3, secondary: 3}

// localeNumberSymbols returns the CLDR number symbols of `locale`, memoized.
func localeNumberSymbols(locale string) *nfSymbols {
	nfSymbolsMu.Lock()
	defer nfSymbolsMu.Unlock()
	if s, ok := nfSymbolsCache[locale]; ok {
		return s
	}
	s := deriveNumberSymbols(locale)
	nfSymbolsCache[locale] = s
	return s
}

func deriveNumberSymbols(locale string) *nfSymbols {
	// Probe the BASE locale: x/text honours a -u-nu- extension, and a probe rendered in a non-latn
	// numbering system has no ASCII digits to read the separators between. The digit substitution is
	// a separate, later step (localizeDigits), so the symbols wanted here are always the latn ones.
	tag, err := language.Parse(baseLocaleName(locale))
	if err != nil {
		return latnSymbols
	}
	p := message.NewPrinter(tag)
	s := &nfSymbols{primary: 3, secondary: 3}

	// Grouping: a 10-digit integer shows every group boundary at once, so both sizes and the
	// separator fall out of one probe. "1,23,45,67,890" ⇒ primary 3, secondary 2, separator ",".
	runs, seps := splitDigitRuns(p.Sprint(number.Decimal(1234567890.0, number.MaxFractionDigits(0))))
	if len(runs) == 0 { // the probe did not come back in ASCII digits at all — trust nothing from it
		return latnSymbols
	}
	if len(seps) > 0 {
		s.group = seps[len(seps)-1]
		s.primary = len(runs[len(runs)-1])
		s.secondary = s.primary
		if len(runs) >= 3 {
			s.secondary = len(runs[len(runs)-2])
		}
	}
	// Decimal separator: the only non-digit in "1<sep>5".
	if _, seps := splitDigitRuns(p.Sprint(number.Decimal(1.5))); len(seps) == 1 {
		s.decimal = seps[0]
	}
	// Minus sign: everything in the rendering of -1 that is not the digit. Some locales prefix a
	// bidi mark, which is part of the sign for rendering purposes.
	s.minus = strings.Replace(p.Sprint(number.Decimal(-1.0)), "1", "", 1)
	s.nan = p.Sprint(number.Decimal(math.NaN()))
	s.infinity = p.Sprint(number.Decimal(math.Inf(1)))
	// Percent affixes: whatever the percent pattern puts before and after the digits.
	pct := p.Sprint(number.Percent(0.25))
	if lo, hi := digitBounds(pct); lo >= 0 {
		s.percentPrefix, s.percentSuffix = pct[:lo], pct[hi+1:]
	}

	// Any field the probe could not recover keeps the root value rather than an empty string.
	if s.decimal == "" {
		s.decimal = latnSymbols.decimal
	}
	if s.minus == "" {
		s.minus = latnSymbols.minus
	}
	if s.nan == "" {
		s.nan = latnSymbols.nan
	}
	if s.infinity == "" {
		s.infinity = latnSymbols.infinity
	}
	if s.percentPrefix == "" && s.percentSuffix == "" {
		s.percentSuffix = latnSymbols.percentSuffix
	}
	return s
}

// baseLocaleName strips every extension sequence from a resolved locale tag, leaving the
// unicode_language_id. A singleton subtag is one character long, so the first of those starts the
// extensions.
func baseLocaleName(tag string) string {
	for i, sub := range strings.Split(tag, "-") {
		if len(sub) == 1 && i > 0 {
			return strings.Join(strings.Split(tag, "-")[:i], "-")
		}
	}
	return tag
}

// digitBounds returns the indices of the first and last ASCII digit of s, or (-1, -1).
func digitBounds(s string) (lo, hi int) {
	lo, hi = -1, -1
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			if lo < 0 {
				lo = i
			}
			hi = i
		}
	}
	return lo, hi
}

// splitDigitRuns splits s into its maximal ASCII-digit runs and the separator strings between them.
// len(seps) == len(runs)-1; leading/trailing non-digits are ignored (they are sign or unit text).
func splitDigitRuns(s string) (runs, seps []string) {
	i := 0
	for i < len(s) {
		if s[i] < '0' || s[i] > '9' {
			i++
			continue
		}
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if len(runs) > 0 {
			seps = append(seps, sepBefore(s, start))
		}
		runs = append(runs, s[start:i])
	}
	return runs, seps
}

// sepBefore returns the non-digit run ending just before index `at`.
func sepBefore(s string, at int) string {
	j := at
	for j > 0 && (s[j-1] < '0' || s[j-1] > '9') {
		j--
	}
	return s[j:at]
}
