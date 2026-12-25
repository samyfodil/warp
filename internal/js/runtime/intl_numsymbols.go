package runtime

import (
	"strings"
)

// ── CLDR number symbols + grouping sizes ─────────────────────────────────────────────
//
// PartitionNumberPattern's group/decimal separators, its signs, "nan" and "infinity" strings, the
// exponent separator and the grouping SIZES are locale data, per numbering system: de-DE groups by
// "." and decimals by ",", en-IN groups by lakh (1,00,000 — three digits then twos), ar-EG's arab
// digits take "٬" and "٫", and zh-TW spells NaN "非數值". They come from the pinned CLDR
// (intl_nf_cldr_data.go, gen/cldrnumbers), as the rest of the number data does.

// nfSymbols is what a resolved locale formats one numbering system with: its symbols, the grouping
// sizes of its standard decimal and percent patterns (0 when the pattern does not group), and the
// percent pattern's affixes, "%" standing for the percent sign.
type nfSymbols struct {
	nfCLDRSymbols
	primary, secondary               int
	percentPrimary, percentSecondary int
	percentPrefix, percentSuffix     string
}

// nfSymbolsCache memoizes localeNumberSymbols by locale and numbering system.
var nfSymbolsCache cldrCache[*nfSymbols]

// localeNumberSymbols is the symbols the resolved locale formats numbering system nu with.
func localeNumberSymbols(locale, nu string) *nfSymbols {
	return nfSymbolsCache.get(locale+"\x00"+nu, func() *nfSymbols { return nfBuildSymbols(locale, nu) })
}

func nfBuildSymbols(locale, nu string) *nfSymbols {
	view := nfLocaleView(locale, nu)
	decimal, percent := view.numberPatterns()
	s := &nfSymbols{nfCLDRSymbols: view.symbols()}
	s.primary, s.secondary = nfPatternGrouping(decimal)
	s.percentPrimary, s.percentSecondary = nfPatternGrouping(percent)
	positive, _, _ := strings.Cut(percent, ";")
	s.percentPrefix, s.percentSuffix, _ = nfSplitPattern(positive)
	return s
}

// nfPatternGrouping is the primary and secondary grouping sizes of a number pattern's integer part
// (ICU's Grouper): "#,##,##0.###" groups by 3 then 2, "#,##0" by 3s, and one without "," not at all.
func nfPatternGrouping(pattern string) (primary, secondary int) {
	const integerChars = "#0123456789@,"
	positive, _, _ := strings.Cut(pattern, ";")
	lo := strings.IndexAny(positive, integerChars)
	if lo < 0 {
		return 0, 0
	}
	integer := positive[lo:]
	if end := strings.IndexFunc(integer, func(r rune) bool { return !strings.ContainsRune(integerChars, r) }); end >= 0 {
		integer = integer[:end]
	}
	groups := strings.Split(integer, ",")
	if len(groups) < 2 {
		return 0, 0
	}
	primary = len(groups[len(groups)-1])
	secondary = primary
	if len(groups) >= 3 {
		secondary = len(groups[len(groups)-2])
	}
	return primary, secondary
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
