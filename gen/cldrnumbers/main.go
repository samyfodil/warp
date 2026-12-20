// Command gen/cldrnumbers generates the CLDR number-formatting data Intl.NumberFormat reads
// (internal/js/runtime/intl_nf_cldr_data.go). Like gen/cldrdates it fetches the PINNED cldr-json release and
// emits committed Go source — golang.org/x/text carries this data but does not export it, and its
// copy is CLDR 32's. A locale's entry holds its latn data; "loc@ns" holds what the numbering system
// ns has of its own there (ar@arab's symbols and currency patterns, lo@laoo's compact tables) — the
// runtime reads a pattern or symbol from the "@ns" entries of its chain, then the plain ones, as ICU
// reads NumberElements/<ns> and then latn. "und@arab" and "und@arabext" are root's own. Emitted:
//
//   - the symbols (decimal, group, minus and plus signs, percent sign, NaN, infinity, the exponent
//     separator) and the standard decimal and percent patterns, which fix the grouping sizes
//     ("#,##,##0.###" groups by 3 then 2) and the percent affixes ("#,##0\u00a0%");
//   - decimalFormats short/long: the compact-notation tables — per power of ten (10^3..10^14), per
//     plural count, the CLDR pattern whose zero-count fixes the compact divisor ("0K", "00 Mio'.'",
//     the bare "0" that means "no compact form at this magnitude");
//   - currencyFormats: the standard and accounting patterns (affix placement, the accounting
//     parentheses), their -alphaNextToNumber variants (the space CLDR inserts when a letter-edged
//     symbol like "US$" reversed would abut the digits), the compact-currency short table, and the
//     unitPattern used by currencyDisplay:"name";
//   - per-currency symbol / narrow symbol, only where they differ from the ISO code (ko writes USD
//     as "US$", en as "$");
//   - miscPatterns range + approximately (formatRange's "{0}–{1}" and "~{0}");
//   - minimumGroupingDigits (pt-PT and es do not group 4-digit integers under useGrouping "auto");
//   - the unit patterns for the ECMA-402 sanctioned units in the three widths, with perUnitPattern
//     and the compound "per" pattern for synthesized "<num>-per-<den>" units;
//   - supplemental currencyData's fraction digits (JPY 0, KWD 3): ECMA-402's CurrencyDigits, which
//     recommends CLDR's data.
//
// WHICH locales: the BASE (region-free) locales CLDR rates "modern" plus root ("und") — the same set
// and reasoning as gen/cldrdates. Regional modern-coverage variants (en-IN, pt-PT) are emitted as
// SPARSE overrides holding only the number axes that DIFFER from what the runtime reads through
// their fallback parents (CLDR parentLocales: en-IN's is en-001, pt-MO's pt-PT): en-IN's lakh/crore
// compact table and pt-PT's suffix-euro currency pattern are real per-region CLDR deltas that the
// base cannot answer. Regional UNIT overrides are deliberately not modelled: CLDR carries almost no
// regional unit deltas and none is observable in the corpus.
//
// WHAT is deliberately NOT emitted, and why:
//   - per-currency display names (currencyDisplay:"name"): gen/cldrcurrencies emits those;
//   - currencySpacing: superseded for our purposes by the -alphaNextToNumber pattern variants, which
//     CLDR 42+ provides precomposed and which cover the letter-abuts-digit case the spacing rules
//     existed for;
//   - supplemental pluralRanges: only consulted when a collapsed formatRange must pick ONE plural
//     form for two endpoints in different categories; the runtime uses the END endpoint's category,
//     which is TR35's documented default when a pair has no rule.
//
// Regenerate with:
//
//	go run ./gen/cldrnumbers > internal/js/runtime/intl_nf_cldr_data.go && gofmt -w internal/js/runtime/intl_nf_cldr_data.go
package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/samyfodil/warp/gen/internal/cldrjson"
	"github.com/samyfodil/warp/gen/internal/lazytab"
)

// cldrRef PINS the cldr-json release, same value and same reasoning as gen/cldr's and gen/cldrdates'.
const cldrRef = "48.2.1"

const repo = "https://raw.githubusercontent.com/unicode-org/cldr-json/" + cldrRef + "/cldr-json/"

// sanctionedUnits is ECMA-402 Table 2 (sanctioned single unit identifiers) — spec data, the same list
// internal/js/runtime/intl.go's intlUnits carries. The generator keys CLDR's categorized unit identifiers
// ("length-meter") back to these bare names, and additionally emits every precomposed CLDR
// "<num>-per-<den>" unit whose halves are both sanctioned (kilometer-per-hour has its own CLDR
// patterns — "時速 {0} キロメートル" is not synthesizable from kilometer + hour).
var sanctionedUnits = []string{
	"acre", "bit", "byte", "celsius", "centimeter", "day", "degree", "fahrenheit", "fluid-ounce",
	"foot", "gallon", "gigabit", "gigabyte", "gram", "hectare", "hour", "inch", "kilobit",
	"kilobyte", "kilogram", "kilometer", "liter", "megabit", "megabyte", "meter", "microsecond",
	"mile", "mile-scandinavian", "milliliter", "millimeter", "millisecond", "minute", "month",
	"nanosecond", "ounce", "percent", "petabyte", "pound", "second", "stone", "terabit", "terabyte",
	"week", "yard", "year",
}

var sanctionedSet = func() map[string]bool {
	m := map[string]bool{}
	for _, u := range sanctionedUnits {
		m[u] = true
	}
	return m
}()

// wantedUnit reports whether a bare (category-stripped) CLDR unit name should be emitted: a
// sanctioned simple unit, or a precomposed per-compound of two sanctioned ones.
func wantedUnit(name string) bool {
	if sanctionedSet[name] {
		return true
	}
	if num, den, ok := strings.Cut(name, "-per-"); ok {
		return sanctionedSet[num] && sanctionedSet[den]
	}
	return false
}

// nfWidths is the emission order for unit widths; the runtime indexes unitDisplay the same way.
var nfWidths = [3]string{"short", "narrow", "long"}

type unitData struct {
	patterns [3]map[string]string // count → pattern, per width
	perUnit  [3]string
}

type localeData struct {
	compactShort, compactLong map[int]map[string]string // 10^exp → count → pattern
	curStd, curAcc            string
	curStdAlpha, curAccAlpha  string // "" when absent or identical to the base pattern
	curShort                  map[int]map[string]string
	curName                   map[string]string // count → currencyFormats unitPattern ("{0} {1}")
	rangePat, approxPat       string
	minGroup                  int
	curSymbols                map[string][2]string // currency → [symbol, narrow-if-different]
	units                     map[string]*unitData
	perPatterns               [3]string  // compound "per" pattern per width
	symbols                   *symbolSet // the numbering system's symbols
	decimalPat, percentPat    string     // standard decimal and percent patterns
	// nu is the other numbering systems' own data while the generator reduces it; each is emitted
	// as "loc@ns", holding what differs from what the runtime would otherwise take for it.
	nu map[string]*localeData
}

// symbolSet is one numbering system's symbols in a locale, the shape the runtime's nfCLDRSymbols
// has; "" is a symbol this entry does not give. currencyDecimal and currencyGroup are the monetary
// separators a currency amount uses where they differ (fr-CH writes "1'234.50 €" but "1'234,5").
type symbolSet struct {
	decimal, group, minus, plus, percent, nan, infinity, exponential string
	currencyDecimal, currencyGroup                                   string
}

func main() {
	locales := cldrjson.BaseLocales()
	fmt.Fprintf(os.Stderr, "base locales: %d\n", len(locales))

	data := map[string]*localeData{}
	var mu sync.Mutex
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, loc := range locales {
		wg.Add(1)
		go func(loc string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ld := fetchLocale(loc, true)
			mu.Lock()
			data[loc] = ld
			mu.Unlock()
		}(loc)
	}
	wg.Wait()
	und := data["und"]
	addRootNumberSystems(und)
	// A numbering system's entry holds what differs from what the runtime would take without it:
	// the runtime looks for a pattern or symbol through the "@ns" entries of the chain, then the
	// plain ones (ICU's NumberElements/<ns>, then latn's).
	for _, loc := range locales {
		if ld := data[loc]; loc != "und" {
			for ns, nd := range ld.nu {
				ld.nu[ns] = diffLocale(nd, overlay(und.nu[ns], ld))
			}
		}
	}

	// Regional modern-coverage locales: fetch the numbers/currencies axes only and keep what differs
	// from what the runtime would read without the entry, through the locale's fallback parents
	// (CLDR parentLocales: en-GB's is en-001).
	regionalLocs := cldrjson.RegionalLocales()
	fmt.Fprintf(os.Stderr, "regional locales: %d\n", len(regionalLocs))
	full := map[string]*localeData{}
	for _, loc := range regionalLocs {
		wg.Add(1)
		go func(loc string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ld := fetchLocale(loc, false)
			mu.Lock()
			full[loc] = ld
			mu.Unlock()
		}(loc)
	}
	wg.Wait()
	regional := map[string]*localeData{}
	done := map[string]bool{}
	var diffRegional func(loc string)
	diffRegional = func(loc string) {
		if done[loc] {
			return
		}
		done[loc] = true
		var chain []string // the regional parents, nearest first, then the base
		for p := cldrjson.Parent(loc); p != ""; p = cldrjson.Parent(p) {
			if full[p] != nil {
				diffRegional(p)
				chain = append(chain, p)
			} else if data[p] != nil {
				chain = append(chain, p)
				break
			}
		}
		if len(chain) == 0 {
			return
		}
		ld, parent, base := full[loc], chain[0], data[chain[len(chain)-1]]
		pd := full[parent]
		if pd == nil {
			pd = base
		}
		if d := diffLocale(ld, pd); d != nil {
			regional[loc] = d
		}
		for ns, nd := range ld.nu {
			var layers []*localeData
			for _, p := range chain[:len(chain)-1] {
				layers = append(layers, regional[p+"@"+ns])
			}
			layers = append(layers, base.nu[ns], und.nu[ns], ld)
			if d := diffLocale(nd, overlay(layers...)); d != nil {
				regional[loc+"@"+ns] = d
			}
		}
	}
	for _, loc := range regionalLocs {
		diffRegional(loc)
	}

	for _, loc := range locales {
		for ns, nd := range data[loc].nu {
			if nd != nil {
				data[loc+"@"+ns] = nd
			}
		}
	}
	emit(sortedKeys(data), data, regional, fetchCurrencyDigits())
}

// fetchCurrencyDigits is supplemental currencyData's fraction digits of each currency whose count is
// not the default 2 (JPY 0, KWD 3): ECMA-402 CurrencyDigits, which recommends CLDR's data.
func fetchCurrencyDigits() map[string]int {
	var doc struct {
		Supplemental struct {
			CurrencyData struct {
				Fractions map[string]struct {
					Digits   string `json:"_digits"`
					Rounding string `json:"_rounding"`
				} `json:"fractions"`
			} `json:"currencyData"`
		} `json:"supplemental"`
	}
	must(json.Unmarshal(fetch(repo+"cldr-core/supplemental/currencyData.json"), &doc))
	fractions := doc.Supplemental.CurrencyData.Fractions
	if d := fractions["DEFAULT"]; d.Digits != "2" {
		fatal("currencyData DEFAULT digits %q, the runtime assumes 2", d.Digits)
	}
	out := map[string]int{}
	for code, f := range fractions {
		if f.Rounding != "0" {
			fatal("currencyData %s has a rounding increment, which the runtime does not model", code)
		}
		if code != "DEFAULT" && f.Digits != "2" {
			out[code] = int(f.Digits[0] - '0')
		}
	}
	return out
}

// diffLocale keeps only the axes `ld` has that differ from `base`; nil when nothing differs.
func diffLocale(ld, base *localeData) *localeData {
	d := &localeData{}
	any := false
	if ld.compactShort != nil && !samePowerMap(ld.compactShort, base.compactShort) {
		d.compactShort, any = ld.compactShort, true
	}
	if ld.compactLong != nil && !samePowerMap(ld.compactLong, base.compactLong) {
		d.compactLong, any = ld.compactLong, true
	}
	if (ld.curStd != "" || ld.curAcc != "") &&
		(ld.curStd != base.curStd || ld.curAcc != base.curAcc || ld.curStdAlpha != base.curStdAlpha || ld.curAccAlpha != base.curAccAlpha) {
		d.curStd, d.curAcc, d.curStdAlpha, d.curAccAlpha = ld.curStd, ld.curAcc, ld.curStdAlpha, ld.curAccAlpha
		any = true
	}
	if ld.curShort != nil && !samePowerMap(ld.curShort, base.curShort) {
		d.curShort, any = ld.curShort, true
	}
	if ld.curName != nil && !maps.Equal(ld.curName, base.curName) {
		d.curName, any = ld.curName, true
	}
	if (ld.rangePat != "" || ld.approxPat != "") && (ld.rangePat != base.rangePat || ld.approxPat != base.approxPat) {
		d.rangePat, d.approxPat, any = ld.rangePat, ld.approxPat, true
	}
	if ld.minGroup != 0 && ld.minGroup != base.minGroup {
		d.minGroup, any = ld.minGroup, true
	}
	if ld.symbols != nil && (base.symbols == nil || *ld.symbols != *base.symbols) {
		d.symbols, any = ld.symbols, true
	}
	if ld.decimalPat != "" && ld.decimalPat != base.decimalPat {
		d.decimalPat, any = ld.decimalPat, true
	}
	if ld.percentPat != "" && ld.percentPat != base.percentPat {
		d.percentPat, any = ld.percentPat, true
	}
	symDelta := map[string][2]string{}
	for c, s := range ld.curSymbols {
		if base.curSymbols[c] != s {
			symDelta[c] = s
		}
	}
	for c := range base.curSymbols { // a symbol the region spells as the code (de-CH "EUR")
		if _, ok := ld.curSymbols[c]; !ok {
			symDelta[c] = [2]string{c, ""}
		}
	}
	if len(symDelta) > 0 {
		d.curSymbols, any = symDelta, true
	}
	if !any {
		return nil
	}
	return d
}

func samePowerMap(a, b map[int]map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		bv, ok := b[k]
		if !ok || len(av) != len(bv) {
			return false
		}
		for c, p := range av {
			if bv[c] != p {
				return false
			}
		}
	}
	return true
}

// numberSystems is the numbering systems other than latn that nums (a numbers.json "numbers" object)
// has symbols for.
func numberSystems(nums any) []string {
	m, _ := nums.(map[string]any)
	var out []string
	for k := range m {
		if ns, ok := strings.CutPrefix(k, "symbols-numberSystem-"); ok && ns != "latn" {
			out = append(out, ns)
		}
	}
	sort.Strings(out)
	return out
}

// readAxes reads the numbering system ns's own symbols and patterns in nums into ld; an axis nums has
// nothing for stays unset.
func readAxes(ld *localeData, nums any, ns string) {
	if v := dig(nums, "symbols-numberSystem-"+ns); v != nil {
		s := symbolSet{
			decimal: str(dig(v, "decimal")), group: str(dig(v, "group")), minus: str(dig(v, "minusSign")),
			plus: str(dig(v, "plusSign")), percent: str(dig(v, "percentSign")), nan: str(dig(v, "nan")),
			infinity: str(dig(v, "infinity")), exponential: str(dig(v, "exponential")),
		}
		for _, f := range []string{s.decimal, s.group, s.minus, s.plus, s.percent, s.nan, s.infinity, s.exponential} {
			if f == "" {
				fatal("symbols-numberSystem-%s: incomplete %+v", ns, s)
			}
		}
		s.currencyDecimal, s.currencyGroup = str(dig(v, "currencyDecimal")), str(dig(v, "currencyGroup"))
		ld.symbols = &s
	}

	df := dig(nums, "decimalFormats-numberSystem-"+ns)
	ld.decimalPat = str(dig(df, "standard"))
	ld.compactShort = compactTable(dig(df, "short", "decimalFormat"))
	ld.compactLong = compactTable(dig(df, "long", "decimalFormat"))
	ld.percentPat = str(dig(nums, "percentFormats-numberSystem-"+ns, "standard"))

	cf := dig(nums, "currencyFormats-numberSystem-"+ns)
	ld.curStd = str(dig(cf, "standard"))
	ld.curAcc = str(dig(cf, "accounting"))
	if a := str(dig(cf, "standard-alphaNextToNumber")); a != "" && a != ld.curStd {
		ld.curStdAlpha = a
	}
	if a := str(dig(cf, "accounting-alphaNextToNumber")); a != "" && a != ld.curAcc {
		ld.curAccAlpha = a
	}
	ld.curShort = compactTable(dig(cf, "short", "standard"))
	// The currency unit patterns are the locale's, whatever the numbering system: ICU keeps one
	// CurrencyUnitPatterns per locale (zh-u-nu-hanidec still names with "{0}{1}").
	if cfm, ok := cf.(map[string]any); ok && ns == "latn" {
		other, _ := cfm["unitPattern-count-other"].(string)
		for k, v := range cfm {
			if c, ok := strings.CutPrefix(k, "unitPattern-count-"); ok {
				if s, _ := v.(string); s != "" && (c == "other" || s != other) {
					if ld.curName == nil {
						ld.curName = map[string]string{}
					}
					ld.curName[c] = s
				}
			}
		}
	}

	misc := dig(nums, "miscPatterns-numberSystem-"+ns)
	ld.rangePat = str(dig(misc, "range"))
	ld.approxPat = str(dig(misc, "approximately"))
}

// rootXML is root's CLDR source at the pinned release: cldr-json's und has only root's latn data.
const rootXML = "https://raw.githubusercontent.com/unicode-org/cldr/release-48-2/common/main/root.xml"

type rootPattern struct {
	Alt  string `xml:"alt,attr"`
	Text string `xml:",chardata"`
}

// rootBlock is one of root's per-numbering-system pattern blocks; one that is only an alias is the
// locale's latn block.
type rootBlock struct {
	NumberSystem string        `xml:"numberSystem,attr"`
	Alias        *struct{}     `xml:"alias"`
	Percent      []rootPattern `xml:"percentFormatLength>percentFormat>pattern"`
	Currency     []struct {
		Type     string        `xml:"type,attr"`
		Alias    *struct{}     `xml:"alias"`
		Patterns []rootPattern `xml:"pattern"`
	} `xml:"currencyFormatLength>currencyFormat"`
	Any []struct{ XMLName xml.Name } `xml:",any"`
}

// addRootNumberSystems gives und root's own data for the other numbering systems: the symbols it
// has for arab and arabext, and arab's percent and currency patterns. A symbol or pattern root does
// not give is the locale's latn one (root's aliases). A block of a kind the runtime does not read
// per numbering system fails the generator rather than being dropped.
func addRootNumberSystems(und *localeData) {
	var doc struct {
		Symbols []struct {
			NumberSystem string    `xml:"numberSystem,attr"`
			Alias        *struct{} `xml:"alias"`
			Decimal      string    `xml:"decimal"`
			Group        string    `xml:"group"`
			Minus        string    `xml:"minusSign"`
			Plus         string    `xml:"plusSign"`
			Percent      string    `xml:"percentSign"`
			NaN          string    `xml:"nan"`
			Infinity     string    `xml:"infinity"`
			Exponential  string    `xml:"exponential"`
		} `xml:"numbers>symbols"`
		Decimal    []rootBlock `xml:"numbers>decimalFormats"`
		Scientific []rootBlock `xml:"numbers>scientificFormats"`
		Percent    []rootBlock `xml:"numbers>percentFormats"`
		Currency   []rootBlock `xml:"numbers>currencyFormats"`
		Misc       []rootBlock `xml:"numbers>miscPatterns"`
	}
	must(xml.Unmarshal(fetch(rootXML), &doc))
	entry := func(ns string) *localeData {
		if und.nu == nil {
			und.nu = map[string]*localeData{}
		}
		if und.nu[ns] == nil {
			und.nu[ns] = &localeData{}
		}
		return und.nu[ns]
	}
	for _, s := range doc.Symbols {
		if s.Alias != nil || s.NumberSystem == "" || s.NumberSystem == "latn" {
			continue
		}
		entry(s.NumberSystem).symbols = &symbolSet{decimal: s.Decimal, group: s.Group, minus: s.Minus, plus: s.Plus,
			percent: s.Percent, nan: s.NaN, infinity: s.Infinity, exponential: s.Exponential}
	}
	own := func(b rootBlock) bool { return b.NumberSystem != "latn" && b.NumberSystem != "" && b.Alias == nil }
	for _, blocks := range [][]rootBlock{doc.Decimal, doc.Scientific, doc.Misc} {
		for _, b := range blocks {
			if own(b) {
				fatal("root has its own %v for %s: not modelled per numbering system", b.Any, b.NumberSystem)
			}
		}
	}
	plain := func(ps []rootPattern) string {
		for _, p := range ps {
			if p.Alt == "" {
				return p.Text
			}
		}
		return ""
	}
	for _, b := range doc.Percent {
		if own(b) {
			entry(b.NumberSystem).percentPat = plain(b.Percent)
		}
	}
	for _, b := range doc.Currency {
		if !own(b) {
			continue
		}
		e := entry(b.NumberSystem)
		for _, c := range b.Currency {
			switch {
			case c.Type == "standard" && c.Alias == nil:
				e.curStd = plain(c.Patterns)
			case c.Type == "accounting" && c.Alias == nil:
				e.curAcc = plain(c.Patterns)
			case c.Type != "accounting":
				fatal("root %s currencyFormat %q is an alias", b.NumberSystem, c.Type)
			}
		}
		if e.curAcc == "" { // accounting aliases standard
			e.curAcc = e.curStd
		}
	}
}

// overlay is what a chain of entries answers axis by axis — each axis the first layer's that has
// it, the symbols symbol by symbol — for the axes a numbering system's entry can carry.
func overlay(layers ...*localeData) *localeData {
	o := &localeData{symbols: &symbolSet{}}
	pick := func(dst *string, src string) {
		if *dst == "" {
			*dst = src
		}
	}
	for _, l := range layers {
		if l == nil {
			continue
		}
		if s := l.symbols; s != nil {
			pick(&o.symbols.decimal, s.decimal)
			pick(&o.symbols.group, s.group)
			pick(&o.symbols.minus, s.minus)
			pick(&o.symbols.plus, s.plus)
			pick(&o.symbols.percent, s.percent)
			pick(&o.symbols.nan, s.nan)
			pick(&o.symbols.infinity, s.infinity)
			pick(&o.symbols.exponential, s.exponential)
			pick(&o.symbols.currencyDecimal, s.currencyDecimal)
			pick(&o.symbols.currencyGroup, s.currencyGroup)
		}
		pick(&o.decimalPat, l.decimalPat)
		pick(&o.percentPat, l.percentPat)
		if o.compactShort == nil {
			o.compactShort = l.compactShort
		}
		if o.compactLong == nil {
			o.compactLong = l.compactLong
		}
		if o.curStd == "" && o.curAcc == "" {
			o.curStd, o.curAcc, o.curStdAlpha, o.curAccAlpha = l.curStd, l.curAcc, l.curStdAlpha, l.curAccAlpha
		}
		if o.curShort == nil {
			o.curShort = l.curShort
		}
		if o.curName == nil {
			o.curName = l.curName
		}
		if o.rangePat == "" && o.approxPat == "" {
			o.rangePat, o.approxPat = l.rangePat, l.approxPat
		}
	}
	return o
}

var compactKeyRe = regexp.MustCompile(`^(10*)-count-([a-z]+)$`)

// compactTable reads a decimalFormat/currency-short pattern map into 10^exp → count → pattern,
// dropping counts whose pattern duplicates "other" (the overwhelmingly common case).
func compactTable(v any) map[int]map[string]string {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := map[int]map[string]string{}
	for k, pv := range m {
		mm := compactKeyRe.FindStringSubmatch(k)
		if mm == nil {
			continue
		}
		p, _ := pv.(string)
		exp := len(mm[1]) - 1
		if out[exp] == nil {
			out[exp] = map[string]string{}
		}
		out[exp][mm[2]] = p
	}
	for _, counts := range out {
		other := counts["other"]
		for c, p := range counts {
			if c != "other" && p == other {
				delete(counts, c)
			}
		}
	}
	// An all-"0" table (root: no compact forms at any magnitude) still matters — it is the signal
	// that the locale does not abbreviate — so nothing more is trimmed here.
	return out
}

func fetchLocale(loc string, withUnits bool) *localeData {
	ld := &localeData{}
	nj := fetchJSON(repo + "cldr-numbers-full/main/" + loc + "/numbers.json")
	nums := dig(nj, "main", loc, "numbers")
	readAxes(ld, nums, "latn")
	for _, ns := range numberSystems(nums) {
		nd := &localeData{}
		readAxes(nd, nums, ns)
		if ld.nu == nil {
			ld.nu = map[string]*localeData{}
		}
		ld.nu[ns] = nd
	}
	// Kept even when 1, the runtime's default: a regional locale's 1 must override its parent's 2
	// (es-MX groups "1,234" where es writes "1234").
	if mg := str(dig(nums, "minimumGroupingDigits")); mg != "" {
		ld.minGroup = int(mg[0] - '0')
	}

	cj := fetchJSON(repo + "cldr-numbers-full/main/" + loc + "/currencies.json")
	ld.curSymbols = map[string][2]string{}
	if curs, ok := dig(cj, "main", loc, "numbers", "currencies").(map[string]any); ok {
		for code, v := range curs {
			sym := str(dig(v, "symbol"))
			narrow := str(dig(v, "symbol-alt-narrow"))
			if narrow == sym {
				narrow = ""
			}
			if (sym != "" && sym != code) || narrow != "" {
				ld.curSymbols[code] = [2]string{sym, narrow}
			}
		}
	}

	if !withUnits {
		return ld
	}
	uj := fetchJSON(repo + "cldr-units-full/main/" + loc + "/units.json")
	units := dig(uj, "main", loc, "units")
	ld.units = map[string]*unitData{}
	for wi, w := range nfWidths {
		wm, ok := dig(units, w).(map[string]any)
		if !ok {
			continue
		}
		ld.perPatterns[wi] = str(dig(wm["per"], "compoundUnitPattern"))
		for key, v := range wm {
			_, name, ok := strings.Cut(key, "-")
			if !ok || !wantedUnit(name) {
				continue
			}
			ud := ld.units[name]
			if ud == nil {
				ud = &unitData{}
				ld.units[name] = ud
			}
			counts := map[string]string{}
			if vm, ok := v.(map[string]any); ok {
				other, _ := vm["unitPattern-count-other"].(string)
				for k, pv := range vm {
					// Only the plain plural patterns and perUnitPattern are wanted; displayName,
					// gender and the grammatical-case (accusative-…) forms are inflection data the
					// formatter never selects.
					if c, ok := strings.CutPrefix(k, "unitPattern-count-"); ok && !strings.Contains(c, "-") {
						if s, _ := pv.(string); s != "" && (c == "other" || s != other) {
							counts[c] = s
						}
					}
				}
				ud.perUnit[wi] = str(vm["perUnitPattern"])
			}
			ud.patterns[wi] = counts
		}
	}
	return ld
}

// ── emission ─────────────────────────────────────────────────────────────────────────

func emit(locales []string, data map[string]*localeData, regional map[string]*localeData, currencyDigits map[string]int) {
	var b strings.Builder
	b.WriteString("// Code generated by gen/cldrnumbers; DO NOT EDIT.\n")
	b.WriteString("// CLDR number formatting data for Intl.NumberFormat (intl_nf_cldr.go).\n")
	b.WriteString("package runtime\n\n")
	b.WriteString("var nfCLDRLocales = map[string]*nfCLDRLocale{\n")
	for _, loc := range locales {
		emitLocale(&b, loc, data[loc])
	}
	b.WriteString("}\n\n")
	b.WriteString("// nfCLDRRegional: modern-coverage REGION variants, holding only the number axes that differ\n")
	b.WriteString("// from their base locale (en-IN's lakh compact table, pt-PT's suffix-euro currency pattern), and\n")
	b.WriteString("// their numbering systems' \"loc@ns\" entries. Unset fields fall through to the base; units are\n")
	b.WriteString("// never overridden per region.\n")
	b.WriteString("var nfCLDRRegional = map[string]*nfCLDRLocale{\n")
	for _, loc := range sortedKeys(regional) {
		emitLocale(&b, loc, regional[loc])
	}
	b.WriteString("}\n")
	b.WriteString("\n// nfCurrencyDigits: supplemental currencyData's fraction digits, for each currency not using 2.\n")
	b.WriteString("var nfCurrencyDigits = map[string]int{")
	for _, c := range sortedKeys(currencyDigits) {
		fmt.Fprintf(&b, "%q: %d, ", c, currencyDigits[c])
	}
	b.WriteString("}\n")
	src, err := lazytab.Rewrite([]byte(b.String()), "nfCLDRLocales", "nfCLDRRegional")
	if err != nil {
		panic(err)
	}
	os.Stdout.Write(src)
}

func emitLocale(b *strings.Builder, loc string, ld *localeData) {
	if ld == nil {
		return
	}
	fmt.Fprintf(b, "%q: {\n", loc)
	emitPowerMap(b, "compactShort", ld.compactShort)
	emitPowerMap(b, "compactLong", ld.compactLong)
	if ld.curStd != "" || ld.curAcc != "" {
		fmt.Fprintf(b, "curStd: %q, curAcc: %q,\n", ld.curStd, ld.curAcc)
	}
	if ld.curStdAlpha != "" || ld.curAccAlpha != "" {
		fmt.Fprintf(b, "curStdAlpha: %q, curAccAlpha: %q,\n", ld.curStdAlpha, ld.curAccAlpha)
	}
	emitPowerMap(b, "curShort", ld.curShort)
	if len(ld.curName) > 0 {
		fmt.Fprintf(b, "curName: ")
		emitStrMap(b, ld.curName)
		b.WriteString(",\n")
	}
	if ld.rangePat != "" || ld.approxPat != "" {
		fmt.Fprintf(b, "rangePat: %q, approxPat: %q,\n", ld.rangePat, ld.approxPat)
	}
	if ld.minGroup != 0 {
		fmt.Fprintf(b, "minGroup: %d,\n", ld.minGroup)
	}
	if s := ld.symbols; s != nil {
		fmt.Fprintf(b, "symbols: &nfCLDRSymbols{decimal: %+q, group: %+q, minus: %+q, plus: %+q, percent: %+q, nan: %q, infinity: %q, exponential: %q",
			s.decimal, s.group, s.minus, s.plus, s.percent, s.nan, s.infinity, s.exponential)
		if s.currencyDecimal != "" {
			fmt.Fprintf(b, ", currencyDecimal: %+q", s.currencyDecimal)
		}
		if s.currencyGroup != "" {
			fmt.Fprintf(b, ", currencyGroup: %+q", s.currencyGroup)
		}
		b.WriteString("},\n")
	}
	if ld.decimalPat != "" || ld.percentPat != "" {
		fmt.Fprintf(b, "decimalPat: %+q, percentPat: %+q,\n", ld.decimalPat, ld.percentPat)
	}
	if len(ld.curSymbols) > 0 {
		b.WriteString("curSymbols: map[string][2]string{")
		for _, c := range sortedKeys(ld.curSymbols) {
			fmt.Fprintf(b, "%q: %#v, ", c, ld.curSymbols[c])
		}
		b.WriteString("},\n")
	}
	if len(ld.units) > 0 {
		if ld.perPatterns != ([3]string{}) {
			fmt.Fprintf(b, "perPatterns: %#v,\n", ld.perPatterns)
		}
		b.WriteString("units: map[string]*nfCLDRUnit{\n")
		for _, u := range sortedKeys(ld.units) {
			ud := ld.units[u]
			fmt.Fprintf(b, "%q: {patterns: [3]map[string]string{", u)
			for _, m := range ud.patterns {
				emitStrMap(b, m)
				b.WriteString(", ")
			}
			b.WriteString("}")
			if ud.perUnit != ([3]string{}) {
				fmt.Fprintf(b, ", perUnit: %#v", ud.perUnit)
			}
			b.WriteString("},\n")
		}
		b.WriteString("},\n")
	}
	b.WriteString("},\n")
}

func emitPowerMap(b *strings.Builder, name string, m map[int]map[string]string) {
	if len(m) == 0 {
		return
	}
	fmt.Fprintf(b, "%s: map[int]map[string]string{", name)
	exps := make([]int, 0, len(m))
	for e := range m {
		exps = append(exps, e)
	}
	sort.Ints(exps)
	for _, e := range exps {
		fmt.Fprintf(b, "%d: ", e)
		emitStrMap(b, m[e])
		b.WriteString(", ")
	}
	b.WriteString("},\n")
}

func emitStrMap(b *strings.Builder, m map[string]string) {
	b.WriteString("map[string]string{")
	for _, k := range sortedKeys(m) {
		fmt.Fprintf(b, "%q: %q, ", k, m[k])
	}
	b.WriteString("}")
}

func sortedKeys[M ~map[string]V, V any](m M) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ── plumbing (same shape as gen/cldrdates) ───────────────────────────────────────────

func str(v any) string { s, _ := v.(string); return s }

func dig(v any, path ...string) any {
	for _, p := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[p]
	}
	return v
}

func fetchJSON(url string) any {
	var v any
	must(json.Unmarshal(fetch(url), &v))
	return v
}

var fetchClient = &http.Client{}

func fetch(url string) []byte {
	for attempt := 0; ; attempt++ {
		resp, err := fetchClient.Get(url)
		if err == nil && resp.StatusCode == 200 {
			data, rerr := io.ReadAll(resp.Body)
			resp.Body.Close()
			if rerr == nil {
				return data
			}
			err = rerr
		} else if err == nil {
			resp.Body.Close()
			err = fmt.Errorf("status %d", resp.StatusCode)
		}
		if attempt >= 3 {
			fatal("fetch %s: %v", url, err)
		}
	}
}

func must(err error) {
	if err != nil {
		fatal("%v", err)
	}
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}
