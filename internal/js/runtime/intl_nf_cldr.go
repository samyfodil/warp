package runtime

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// ── CLDR number-formatting data access (tables in intl_nf_cldr_data.go, gen/cldrnumbers) ──
//
// The number SYMBOLS (separators, minus, NaN/∞, grouping sizes) stay derived from x/text probes
// (intl_numsymbols.go) — those are single characters a probe can read back. Everything here is
// pattern/table data a probe cannot recover: compact-notation tables, currency/unit patterns,
// per-currency symbols, the formatRange misc patterns. gen/cldrnumbers documents what is emitted
// and what is deliberately left out.

// nfCLDRUnit is one sanctioned unit's patterns; width order [short, narrow, long] matches
// nfWidthIndex. A count key absent from a width's map falls back to "other".
type nfCLDRUnit struct {
	patterns [3]map[string]string // count → pattern ("{0} km/h")
	perUnit  [3]string            // perUnitPattern ("{0}/h"), "" when the unit has none
}

// nfCLDRLocale is one locale's emitted number data; gen/cldrnumbers documents each field's source.
// Zero fields mean "no data at this level" — nfCLDRView falls through to the next chain entry —
// which is also what lets nfCLDRRegional hold sparse per-region deltas.
type nfCLDRLocale struct {
	compactShort, compactLong map[int]map[string]string // 10^exp → plural count → pattern
	curStd, curAcc            string                    // currency patterns (standard / accounting)
	curStdAlpha, curAccAlpha  string                    // -alphaNextToNumber variants ("" = same)
	curShort                  map[int]map[string]string // compact-currency patterns
	curName                   map[string]string         // count → "{0} {1}" (currencyDisplay "name")
	rangePat, approxPat       string                    // miscPatterns range / approximately
	minGroup                  int                       // minimumGroupingDigits (0 = 1)
	curSymbols                map[string][2]string      // currency → [symbol, narrow-if-different]
	units                     map[string]*nfCLDRUnit
	perPatterns               [3]string // compound "per" pattern per width
}

// nfWidthIndex maps a resolved unitDisplay to the width axis of the unit tables.
func nfWidthIndex(display string) int {
	switch display {
	case "narrow":
		return 1
	case "long":
		return 2
	}
	return 0 // short (the default)
}

// nfCLDRView is the resolution chain for one resolved locale, most specific entry first. Each
// accessor walks the chain and answers from the first entry that carries the axis, so a regional
// override (en-IN) only has to hold what actually differs from its base.
type nfCLDRView struct {
	locale string // the resolved locale (extensions stripped), for plural-rule selection
	chain  []*nfCLDRLocale
}

// nfLocaleView builds the chain for a resolved locale tag: the regional override and exact entry,
// then the script-refined forms through likely subtags, then truncations, then root. The script
// step is what routes zh-TW to zh-Hant — the compact tables differ BY SCRIPT (万 vs 萬), so plain
// truncation to "zh" would answer with the wrong script's data.
func nfLocaleView(locale string) nfCLDRView {
	base := baseLocaleName(locale)
	tags := []string{base}
	// Script refinement: maximize once and wedge lang-Script-Region / lang-Script between the
	// exact tag and its truncations.
	if lc, ok := canonicalizeUnicodeLocale(base); ok {
		if lang, script, region, lok := addLikelySubtags(lc.lang, lc.script, lc.region); lok && script != "" {
			if region != "" {
				tags = append(tags, lang+"-"+script+"-"+region)
			}
			tags = append(tags, lang+"-"+script)
		}
	}
	for t := base; ; {
		i := strings.LastIndexByte(t, '-')
		if i < 0 {
			break
		}
		t = t[:i]
		tags = append(tags, t)
	}
	tags = append(tags, "und")
	v := nfCLDRView{locale: base}
	seen := map[string]bool{}
	for _, t := range tags {
		if seen[t] {
			continue
		}
		seen[t] = true
		if d, ok := nfCLDRRegional.get(t); ok {
			v.chain = append(v.chain, d)
		}
		if d, ok := nfCLDRLocales.get(t); ok {
			v.chain = append(v.chain, d)
		}
	}
	return v
}

func (v nfCLDRView) compactTable(long bool) map[int]map[string]string {
	for _, d := range v.chain {
		t := d.compactShort
		if long {
			t = d.compactLong
		}
		if t != nil {
			return t
		}
	}
	return nil
}

// currencyPatterns answers (standard, accounting) or their -alphaNextToNumber variants; both
// pattern kinds ride together because a locale that overrides one overrides the pair.
func (v nfCLDRView) currencyPatterns(alpha bool) (std, acc string) {
	for _, d := range v.chain {
		if d.curStd == "" && d.curAcc == "" {
			continue
		}
		std, acc = d.curStd, d.curAcc
		if alpha {
			if d.curStdAlpha != "" {
				std = d.curStdAlpha
			}
			if d.curAccAlpha != "" {
				acc = d.curAccAlpha
			}
		}
		if acc == "" {
			acc = std
		}
		return std, acc
	}
	return "¤ #,##0.00", "¤ #,##0.00" // root's patterns; unreachable while "und" is emitted
}

func (v nfCLDRView) currencyShortTable() map[int]map[string]string {
	for _, d := range v.chain {
		if d.curShort != nil {
			return d.curShort
		}
	}
	return nil
}

// currencyNamePattern is currencyFormats' unitPattern for currencyDisplay "name" ("{0} {1}").
func (v nfCLDRView) currencyNamePattern(count string) string {
	for _, d := range v.chain {
		if len(d.curName) == 0 {
			continue
		}
		if p, ok := d.curName[count]; ok {
			return p
		}
		if p, ok := d.curName["other"]; ok {
			return p
		}
	}
	return "{0} {1}"
}

func (v nfCLDRView) rangePatterns() (rng, approx string) {
	for _, d := range v.chain {
		if d.rangePat != "" || d.approxPat != "" {
			rng, approx = d.rangePat, d.approxPat
			if rng == "" {
				rng = "{0}–{1}"
			}
			if approx == "" {
				approx = "~{0}"
			}
			return rng, approx
		}
	}
	return "{0}–{1}", "~{0}"
}

// minGrouping is CLDR minimumGroupingDigits: how many digits must stand before the first (least
// significant) group separator for grouping to happen at all under useGrouping "auto" (pt-PT and
// es say 2, so 1000 does not group but 10000 does).
func (v nfCLDRView) minGrouping() int {
	for _, d := range v.chain {
		if d.minGroup != 0 {
			return d.minGroup
		}
	}
	return 1
}

// currencySymbol resolves a currency code for currencyDisplay "symbol"/"narrowSymbol". The CLDR
// fallback chain is narrow → symbol → code; entries exist only where a step differs, so a missing
// entry means the symbol IS the code.
func (v nfCLDRView) currencySymbol(code string, narrow bool) string {
	for _, d := range v.chain {
		s, ok := d.curSymbols[code]
		if !ok {
			continue
		}
		if narrow && s[1] != "" {
			return s[1]
		}
		if s[0] != "" {
			return s[0]
		}
		break
	}
	return code
}

func (v nfCLDRView) unitData(name string) *nfCLDRUnit {
	for _, d := range v.chain {
		if u, ok := d.units[name]; ok {
			return u
		}
	}
	return nil
}

func (v nfCLDRView) perPattern(width int) string {
	for _, d := range v.chain {
		if d.perPatterns[width] != "" {
			return d.perPatterns[width]
		}
	}
	return "{0}/{1}"
}

// unitPattern picks a unit's pattern for (width, plural count), count falling back to "other" and
// a width missing its table falling back to short — CLDR data is resolved so this is belt-and-braces.
func (u *nfCLDRUnit) unitPattern(width int, count string) string {
	for _, w := range [3]int{width, 0, 2} {
		m := u.patterns[w]
		if m == nil {
			continue
		}
		if p, ok := m[count]; ok {
			return p
		}
		if p, ok := m["other"]; ok {
			return p
		}
	}
	return ""
}

// ── CLDR number pattern parsing ──────────────────────────────────────────────────────

// nfSplitPattern splits one number (sub)pattern into its affix strings, resolving TR35 quoting
// (” is a literal quote, 'x' quotes x — de's compact "0 Mio'.'" carries a quoted period). The
// number grammar itself — the unquoted run of # 0 , . digits — is dropped: grouping and digit
// rendering are produced by our own machinery, only the affixes and (for compact patterns) the
// zero count are wanted. Returns the resolved prefix/suffix and how many 0s the body holds.
func nfSplitPattern(pat string) (prefix, suffix string, zeros int) {
	var pre, suf strings.Builder
	inQuote := false
	seenBody, doneBody := false, false
	for i := 0; i < len(pat); {
		r, w := utf8.DecodeRuneInString(pat[i:])
		i += w
		if r == '\'' {
			if inQuote && i < len(pat) && pat[i] == '\'' { // '' inside a quote: literal apostrophe
				i++
				if !seenBody {
					pre.WriteByte('\'')
				} else {
					suf.WriteByte('\'')
				}
				continue
			}
			inQuote = !inQuote
			continue
		}
		isGrammar := !inQuote && (r == '#' || r == ',' || (r >= '0' && r <= '9') || (r == '.' && seenBody && !doneBody))
		if isGrammar && !doneBody {
			seenBody = true
			if r == '0' {
				zeros++
			}
			continue
		}
		if seenBody {
			doneBody = true
			suf.WriteRune(r)
		} else {
			pre.WriteRune(r)
		}
	}
	return pre.String(), suf.String(), zeros
}

// nfSplitCurrencyPattern resolves a currency pattern into its positive and negative affix pairs.
// The negative subpattern follows an unquoted ';' when present ("¤#,##0.00;(¤#,##0.00)"); absent,
// TR35 defines the negative form as the minus sign prepended to the positive pattern's prefix.
// Affixes keep '¤' / '-' / '+' as placeholders for nfAffixParts to substitute.
func nfSplitCurrencyPattern(pat string) (posPre, posSuf, negPre, negSuf string) {
	pos, neg := pat, ""
	inQuote := false
	for i := 0; i < len(pat); i++ {
		switch pat[i] {
		case '\'':
			inQuote = !inQuote
		case ';':
			if !inQuote {
				pos, neg = pat[:i], pat[i+1:]
			}
		}
		if neg != "" {
			break
		}
	}
	posPre, posSuf, _ = nfSplitPattern(pos)
	if neg == "" {
		return posPre, posSuf, "-" + posPre, posSuf
	}
	negPre, negSuf, _ = nfSplitPattern(neg)
	return posPre, posSuf, negPre, negSuf
}

// nfAffixParts renders one currency-pattern affix into typed parts: '¤' becomes the resolved
// symbol as a "currency" part, '-'/'+' the locale sign parts, '%' a percentSign, and every other
// run — the accounting parentheses, a NBSP — is a literal.
func nfAffixParts(affix, symbol, minus string) []nfPart {
	var parts []nfPart
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			parts = append(parts, nfPart{"literal", lit.String()})
			lit.Reset()
		}
	}
	for _, r := range affix {
		switch r {
		case '¤':
			flush()
			parts = append(parts, nfPart{"currency", symbol})
		case '-':
			flush()
			parts = append(parts, nfPart{"minusSign", minus})
		case '+':
			flush()
			parts = append(parts, nfPart{"plusSign", "+"})
		case '%':
			flush()
			parts = append(parts, nfPart{"percentSign", "%"})
		default:
			lit.WriteRune(r)
		}
	}
	flush()
	return parts
}

// nfAnnotationParts splits a compact/unit annotation affix into typed parts. Only the whitespace
// run ADJACENT TO THE NUMBER becomes a literal — de's "988␣Mio." separates into a literal NBSP and
// a compact "Mio.", but the interior spaces of "kilometers per hour" stay inside the ONE unit part
// (the split test262 pins). `prefix` says which side of the number this affix sits on: a prefix
// abuts with its trailing whitespace, a suffix with its leading whitespace.
func nfAnnotationParts(text, typ string, prefix bool) []nfPart {
	if text == "" {
		return nil
	}
	body, space := text, ""
	if prefix {
		if i := strings.LastIndexFunc(text, func(r rune) bool { return !unicode.IsSpace(r) }); i >= 0 {
			_, w := utf8.DecodeRuneInString(text[i:])
			body, space = text[:i+w], text[i+w:]
		} else {
			body, space = "", text
		}
	} else {
		if i := strings.IndexFunc(text, func(r rune) bool { return !unicode.IsSpace(r) }); i >= 0 {
			space, body = text[:i], text[i:]
		} else {
			body, space = "", text
		}
	}
	var parts []nfPart
	emitSpace := func() {
		if space != "" {
			parts = append(parts, nfPart{"literal", space})
		}
	}
	emitBody := func() {
		if body != "" {
			parts = append(parts, nfPart{typ, body})
		}
	}
	if prefix {
		emitBody()
		emitSpace()
	} else {
		emitSpace()
		emitBody()
	}
	return parts
}

// cutPlaceholder splits a pattern around a placeholder ("{0}"); a pattern somehow without it is
// all prefix.
func cutPlaceholder(pat, ph string) (pre, suf string) {
	if i := strings.Index(pat, ph); i >= 0 {
		return pat[:i], pat[i+len(ph):]
	}
	return pat, ""
}

// unitAffixes resolves the text around the number for a sanctioned unit: the unit's own CLDR
// pattern when one exists (the precomposed compounds like kilometer-per-hour carry real per-locale
// patterns — ja's "時速 {0} キロメートル" is not synthesizable), else TR35's compound rule for
// "<num>-per-<den>": the numerator's pattern, combined through the denominator's perUnitPattern
// when it has one ("{0}/h"), else through the width's "per" compoundUnitPattern with the
// denominator's SINGULAR name — its "one"-count pattern with the placeholder stripped, which is
// TR35's rule for deriving a unit name from its pattern.
func (v nfCLDRView) unitAffixes(unit string, width int, count string) (pre, suf string) {
	if ud := v.unitData(unit); ud != nil {
		if pat := ud.unitPattern(width, count); pat != "" {
			return cutPlaceholder(pat, "{0}")
		}
	}
	num, den, ok := strings.Cut(unit, "-per-")
	if !ok {
		return "", " " + unit // unreachable while the tables carry every sanctioned unit
	}
	numPre, numSuf := v.unitAffixes(num, width, count)
	denUnit := v.unitData(den)
	if denUnit != nil {
		if per := denUnit.perUnit[width]; per != "" {
			perPre, perSuf := cutPlaceholder(per, "{0}")
			return perPre + numPre, numSuf + perSuf
		}
	}
	denName := den
	if denUnit != nil {
		if p := denUnit.unitPattern(width, "one"); p != "" {
			if n := strings.TrimSpace(strings.ReplaceAll(p, "{0}", "")); n != "" {
				denName = n
			}
		}
	}
	per := v.perPattern(width) // "{0} per {1}" (long) / "{0}/{1}" (short, narrow)
	i := strings.Index(per, "{0}")
	j := strings.Index(per, "{1}")
	if i < 0 || j < i {
		return numPre, numSuf + "/" + denName
	}
	return per[:i] + numPre, numSuf + per[i+len("{0}"):j] + denName + per[j+len("{1}"):]
}

// ── plural selection for pattern choice ──────────────────────────────────────────────

// nfPluralCount is the locale's cardinal plural category for an already-rendered non-negative
// "int.frac" decimal string — the value the spec selects compact/unit patterns with is the SCALED,
// ROUNDED number, which is exactly what the renderer just produced.
func nfPluralCount(locale, rendered string) string {
	// Exponent 0: the pattern is chosen for the number as WRITTEN at this magnitude (de long picks
	// "Millionen" from the scaled 988, not from 988000000), so the compact exponent is not in play.
	return cldrPluralSelect(locale, false, plOperandsOf(rendered, 0))
}

// ── compact notation ─────────────────────────────────────────────────────────────────

// nfCompactExponent is ComputeExponentForMagnitude for a compact table: the decimal exponent the
// value is divided by at 10^mag. The pattern's zero count fixes it — "0K" at 10^3 divides by 10^3,
// "0000万" at 10^7 divides by 10^4 — and the bare pattern "0" means "no compact form at this
// magnitude" (de below 10^6), i.e. exponent 0. Magnitudes beyond the table clamp to its top entry
// (10^16 in en renders as "10,000T"), magnitudes below 10^3 never abbreviate.
func nfCompactExponent(table map[int]map[string]string, mag int) int {
	if table == nil || mag < 3 {
		return 0
	}
	power, zeros := -1, 0
	for p, counts := range table {
		if p > mag || p <= power {
			continue // the highest table power ≤ mag wins; iteration order does not matter
		}
		pre, suf, z := nfSplitPattern(counts["other"])
		if z == 0 || (z == 1 && pre == "" && suf == "") {
			continue // bare "0": no compact form here; keep looking at lower powers? No — see below.
		}
		power, zeros = p, z
	}
	// A bare "0" at the exact magnitude does NOT fall back to a lower power's pattern: CLDR tables
	// are monotone (once abbreviation starts it continues), so the loop above finding the highest
	// annotated power ≤ mag is the whole rule. Nothing annotated ≤ mag → no abbreviation.
	if power < 0 {
		return 0
	}
	return power - (zeros - 1)
}

// nfCompactAnnotation picks the compact pattern's affixes for the CLAMPED power and plural count.
// Returns empty affixes when the value is not abbreviated at this magnitude.
func nfCompactAnnotation(table map[int]map[string]string, mag int, count string) (prefix, suffix string) {
	if table == nil || mag < 3 {
		return "", ""
	}
	power := -1
	for p := range table {
		if p <= mag && p > power {
			power = p
		}
	}
	if power < 0 {
		return "", ""
	}
	counts := table[power]
	pat, ok := counts[count]
	if !ok {
		pat = counts["other"]
	}
	pre, suf, z := nfSplitPattern(pat)
	if z == 0 || (z == 1 && pre == "" && suf == "") {
		return "", "" // bare "0": standard rendering
	}
	return pre, suf
}
