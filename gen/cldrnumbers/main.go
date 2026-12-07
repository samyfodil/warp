// Command gen/cldrnumbers generates the CLDR number-formatting data Intl.NumberFormat reads
// (internal/js/runtime/intl_nf_cldr_data.go). Like gen/cldrdates it fetches the PINNED cldr-json release and
// emits committed Go source — golang.org/x/text carries this data but does not export it. The number
// SYMBOLS (separators, minus, NaN/∞, grouping sizes) stay derived from x/text probes
// (intl_numsymbols.go); what is emitted here is everything a probe cannot recover because it is
// pattern/table data, not separator characters:
//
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
//     and the compound "per" pattern for synthesized "<num>-per-<den>" units.
//
// WHICH locales: the BASE (region-free) locales CLDR rates "modern" plus root ("und") — the same set
// and reasoning as gen/cldrdates. Regional modern-coverage variants (en-IN, pt-PT) are emitted as
// SPARSE overrides holding only the number axes that DIFFER from their base: en-IN's lakh/crore
// compact table and pt-PT's suffix-euro currency pattern are real per-region CLDR deltas that the
// base cannot answer, the same per-REGION axis model gen/cldrdates uses for hour cycles. Regional
// UNIT overrides are deliberately not modelled: CLDR carries almost no regional unit deltas and none
// is observable in the corpus.
//
// WHAT is deliberately NOT emitted, and why:
//   - per-currency display NAMES (currencyDisplay:"name"): ~300 currencies × count forms × ~90
//     locales for a display mode no corpus test observes; CLDR's own fallback for a missing display
//     name is the ISO code, which is exactly what the runtime renders, so omission degrades to the
//     spec'd fallback, never to a wrong name;
//   - currencySpacing: superseded for our purposes by the -alphaNextToNumber pattern variants, which
//     CLDR 42+ provides precomposed and which cover the letter-abuts-digit case the spacing rules
//     existed for;
//   - supplemental currencyData fractions: ECMA-402 CurrencyDigits is defined against ISO 4217, not
//     CLDR, and the existing currencyDigits table already implements that (CLDR deliberately
//     diverges from ISO for a few currencies, e.g. it gives IQD 0 digits where ISO says 3);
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
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"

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
	perPatterns               [3]string // compound "per" pattern per width
}

func main() {
	locales := modernBaseLocales()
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

	// Regional modern-coverage locales: fetch the numbers/currencies axes only and keep the deltas.
	regionalLocs := modernRegionalLocales()
	fmt.Fprintf(os.Stderr, "regional locales: %d\n", len(regionalLocs))
	regional := map[string]*localeData{}
	for _, loc := range regionalLocs {
		wg.Add(1)
		go func(loc string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ld := fetchLocale(loc, false)
			base := baseOf(loc, data)
			if base == nil {
				return
			}
			delta := diffLocale(ld, base)
			if delta == nil {
				return
			}
			mu.Lock()
			regional[loc] = delta
			mu.Unlock()
		}(loc)
	}
	wg.Wait()

	emit(locales, data, regional)
}

// baseOf resolves a regional locale's base entry by truncation (en-IN → en, zh-Hant-HK → zh-Hant).
func baseOf(loc string, data map[string]*localeData) *localeData {
	for {
		i := strings.LastIndexByte(loc, '-')
		if i < 0 {
			return nil
		}
		loc = loc[:i]
		if ld, ok := data[loc]; ok {
			return ld
		}
	}
}

// diffLocale keeps only the axes of `ld` that differ from `base`; nil when nothing differs.
func diffLocale(ld, base *localeData) *localeData {
	d := &localeData{}
	any := false
	if !samePowerMap(ld.compactShort, base.compactShort) {
		d.compactShort, any = ld.compactShort, true
	}
	if !samePowerMap(ld.compactLong, base.compactLong) {
		d.compactLong, any = ld.compactLong, true
	}
	if ld.curStd != base.curStd || ld.curAcc != base.curAcc || ld.curStdAlpha != base.curStdAlpha || ld.curAccAlpha != base.curAccAlpha {
		d.curStd, d.curAcc, d.curStdAlpha, d.curAccAlpha = ld.curStd, ld.curAcc, ld.curStdAlpha, ld.curAccAlpha
		any = true
	}
	if !samePowerMap(ld.curShort, base.curShort) {
		d.curShort, any = ld.curShort, true
	}
	if ld.rangePat != base.rangePat || ld.approxPat != base.approxPat {
		d.rangePat, d.approxPat, any = ld.rangePat, ld.approxPat, true
	}
	if ld.minGroup != base.minGroup {
		d.minGroup, any = ld.minGroup, true
	}
	symDelta := map[string][2]string{}
	for c, s := range ld.curSymbols {
		if base.curSymbols[c] != s {
			symDelta[c] = s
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

// modernBaseLocales: region-free locales at modern coverage + "und" (same as gen/cldrdates).
func modernBaseLocales() []string {
	set := map[string]bool{"und": true}
	for loc := range coverage() {
		parts := strings.Split(loc, "-")
		ok := true
		for _, p := range parts[1:] {
			if len(p) != 4 { // only script subtags survive; regions (2-3) and variants (5+) drop
				ok = false
			}
		}
		if ok {
			set[loc] = true
		}
	}
	return sortedKeys(set)
}

// modernRegionalLocales: modern-coverage locales WITH a region subtag (the override candidates).
func modernRegionalLocales() []string {
	var out []string
	for loc := range coverage() {
		for _, p := range strings.Split(loc, "-")[1:] {
			if len(p) == 2 || (len(p) == 3 && p[0] >= '0' && p[0] <= '9') {
				out = append(out, loc)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

var (
	coverageOnce sync.Once
	coverageMap  map[string]bool
)

func coverage() map[string]bool {
	coverageOnce.Do(func() {
		var doc struct {
			Levels map[string]string `json:"effectiveCoverageLevels"`
		}
		must(json.Unmarshal(fetch(repo+"cldr-core/coverageLevels.json"), &doc))
		coverageMap = map[string]bool{}
		for loc, lv := range doc.Levels {
			if lv == "modern" {
				coverageMap[loc] = true
			}
		}
	})
	return coverageMap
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

	df := dig(nums, "decimalFormats-numberSystem-latn")
	ld.compactShort = compactTable(dig(df, "short", "decimalFormat"))
	ld.compactLong = compactTable(dig(df, "long", "decimalFormat"))

	cf := dig(nums, "currencyFormats-numberSystem-latn")
	ld.curStd = str(dig(cf, "standard"))
	ld.curAcc = str(dig(cf, "accounting"))
	if a := str(dig(cf, "standard-alphaNextToNumber")); a != "" && a != ld.curStd {
		ld.curStdAlpha = a
	}
	if a := str(dig(cf, "accounting-alphaNextToNumber")); a != "" && a != ld.curAcc {
		ld.curAccAlpha = a
	}
	ld.curShort = compactTable(dig(cf, "short", "standard"))
	ld.curName = map[string]string{}
	if cfm, ok := cf.(map[string]any); ok {
		other, _ := cfm["unitPattern-count-other"].(string)
		for k, v := range cfm {
			if c, ok := strings.CutPrefix(k, "unitPattern-count-"); ok {
				if s, _ := v.(string); s != "" && (c == "other" || s != other) {
					ld.curName[c] = s
				}
			}
		}
	}

	misc := dig(nums, "miscPatterns-numberSystem-latn")
	ld.rangePat = str(dig(misc, "range"))
	ld.approxPat = str(dig(misc, "approximately"))
	if mg := str(dig(nums, "minimumGroupingDigits")); mg != "" && mg != "1" {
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

func emit(locales []string, data map[string]*localeData, regional map[string]*localeData) {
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
	b.WriteString("// from their base locale (en-IN's lakh compact table, pt-PT's suffix-euro currency pattern).\n")
	b.WriteString("// Unset fields fall through to the base; units are never overridden per region.\n")
	b.WriteString("var nfCLDRRegional = map[string]*nfCLDRLocale{\n")
	for _, loc := range sortedKeys(regional) {
		emitLocale(&b, loc, regional[loc])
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
