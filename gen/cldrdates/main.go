// Command gen/cldrdates generates the CLDR date-time formatting data Intl.DateTimeFormat reads
// (internal/js/runtime/intl_dtf_cldr_data.go). Like gen/cldr it fetches the PINNED cldr-json release and
// emits committed Go source — golang.org/x/text ships this data but does not export it (x/text/date
// exports exactly one identifier, CLDRVersion), so the only honest sources are CLDR itself or nothing.
//
// WHAT is emitted, per locale:
//   - gregorian month/weekday/era/day-period names in the three format widths;
//   - the four dateFormats/timeFormats/dateTimeFormats(glue) patterns and the availableFormats
//     skeleton→pattern map (the material GetDateTimeFormatPattern matches against);
//   - the intervalFormats map + fallback (formatRange's range patterns);
//   - localized-GMT offset formats and the per-ZONE name overrides (Etc/UTC's "UTC" etc.);
//   - month/era names for the non-Gregorian calendars the engine models, keyed by CLDR era index.
//
// WHICH locales: the BASE (region-free) locales CLDR itself rates at "modern" coverage
// (cldr-core/coverageLevels.json), plus root ("und"). Region variants (de-AT, en-GB) are served by
// their parent at runtime — the same language-level data model intlAvailableLocale already documents
// for every x/text-backed service — so their per-region pattern deltas are NOT modelled; their hour
// cycle IS, because that comes from supplemental timeData by region, not from the locale file.
//
// WHAT is deliberately NOT emitted, and why:
//   - metazone display names ("Central European Standard Time"): ~10KB per locale across ~180
//     metazones; the CLDR fallback when a metazone name is missing is the localized-GMT offset
//     format, which IS emitted, so omission degrades to "GMT+1", never to a wrong name;
//   - exemplar cities (only feed the generic-location fallback, same offset fallback applies);
//   - chinese/dangi lunisolar naming (cyclic years, leap-month patterns, related years): a whole
//     rendering system of its own, not a table — the lunisolar arithmetic exists in the engine but
//     its CLDR presentation layer does not yet.
//
// Regenerate with:
//
//	go run ./gen/cldrdates > internal/js/runtime/intl_dtf_cldr_data.go && gofmt -w internal/js/runtime/intl_dtf_cldr_data.go
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samyfodil/warp/gen/internal/lazytab"
)

// cldrRef PINS the cldr-json release, same value and same reasoning as gen/cldr's.
const cldrRef = "48.2.1"

const repo = "https://raw.githubusercontent.com/unicode-org/cldr-json/" + cldrRef + "/cldr-json/"

// nonGregorian lists the non-Gregorian calendar files fetched per locale. The islamic tabular
// variants (islamic-civil/-tbla/-umalqura) inherit islamic's names in CLDR, so only "islamic" is
// fetched and the runtime maps the variants onto it.
var nonGregorian = []string{"buddhist", "chinese", "coptic", "dangi", "ethiopic", "hebrew", "indian", "islamic", "japanese", "persian", "roc"}

// lunisolar lists the calendars whose CLDR patterns differ from gregorian's in KIND rather than in
// era spelling, so only these carry their own dateFormats/availableFormats (plus cyclic year names
// and leap-month patterns where they have them). chinese and dangi are written with the cyclic year
// name U and the related Gregorian year r, fields no gregorian pattern has; hebrew never writes its
// month numerically (CLDR-15510) — even its "yMd" is "d MMM y". Every other calendar's pattern delta
// is which era field it shows, which the gregorian patterns plus per-calendar era names cover.
var lunisolar = map[string]bool{"chinese": true, "dangi": true, "hebrew": true}

type calData struct {
	months   [3][]string // wide, abbr, narrow (format context); nil width = inherits gregorian
	eraByIdx map[string][3]string
	dateFmt  [4]string         // lunisolar only: full, long, medium, short ([4]string{} = inherit)
	avail    map[string]string // lunisolar only: skeleton → pattern (nil = inherit)
	cyclic   [3][]string       // lunisolar only: the 60 cyclic year names per width (nil = inherit)
	leapPat  [4]string         // lunisolar only: the leap-month pattern, [numeric, wide, abbr, narrow]
}

type localeData struct {
	months, days           [3][]string
	dayPeriods             [3]map[string]string
	eras                   [3][]string // [width][eraIdx 0,1]
	dateFmt, timeFmt, glue [4]string
	avail                  map[string]string
	intervals              map[string]map[string]string
	intervalFallback       string
	gmtFormat, gmtZero     string
	hourFormat             string
	zoneNames              map[string][6]string // zone → longStd,longDlt,longGen,shortStd,shortDlt,shortGen
	mzNames                map[int][6]string    // metazone INDEX → the same six forms
	nuDecimal              map[string]string    // numbering system → decimal separator, where ≠ "."
	defaultNu              string               // defaultNumberingSystem, where ≠ "latn" (ar → "arab")
	cals                   map[string]*calData
}

// mzIndex maps a metazone id to its index in mzList; both are filled by main before any locale is
// fetched, because fetchLocale keys its per-locale name table by index.
var (
	mzList  []string
	mzIndex map[string]int
	mzZones map[string][]mzSpan
)

func main() {
	locales := modernBaseLocales()
	fmt.Fprintf(os.Stderr, "locales: %d\n", len(locales))

	mzList, mzZones = fetchMetazones()
	mzIndex = make(map[string]int, len(mzList))
	for i, m := range mzList {
		mzIndex[m] = i
	}
	fmt.Fprintf(os.Stderr, "metazones: %d, zones mapped: %d\n", len(mzList), len(mzZones))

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
			ld := fetchLocale(loc)
			mu.Lock()
			data[loc] = ld
			mu.Unlock()
		}(loc)
	}
	wg.Wait()
	dedupLunisolar(locales, data)

	emit(locales, data, fetchHourCycles(), fetchDayPeriodRules(), fetchRootNuDecimal(), fetchRegionalDefaultNu(data))
}

// fetchRegionalDefaultNu collects defaultNumberingSystem for the REGIONAL modern-coverage locales —
// the one number-affecting delta a region variant carries that its base cannot answer: ar's default
// is latn but ar-EG's is arab, and a date formatted for ar-EG must come out in Arabic-Indic digits.
// Only variants that DIFFER from their base are emitted.
func fetchRegionalDefaultNu(base map[string]*localeData) map[string]string {
	var doc struct {
		Levels map[string]string `json:"effectiveCoverageLevels"`
	}
	must(json.Unmarshal(fetch(repo+"cldr-core/coverageLevels.json"), &doc))
	type result struct{ loc, nu string }
	var regional []string
	for loc, lv := range doc.Levels {
		if lv != "modern" || !strings.Contains(loc, "-") {
			continue
		}
		parts := strings.Split(loc, "-")
		hasRegion := false
		for _, p := range parts[1:] {
			if len(p) == 2 || (len(p) == 3 && p[0] >= '0' && p[0] <= '9') {
				hasRegion = true
			}
		}
		if hasRegion {
			regional = append(regional, loc)
		}
	}
	sort.Strings(regional)
	out := map[string]string{}
	var mu sync.Mutex
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, loc := range regional {
		wg.Add(1)
		go func(loc string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			nj := fetchJSON(repo + "cldr-numbers-full/main/" + loc + "/numbers.json")
			nu := str(dig(nj, "main", loc, "numbers", "defaultNumberingSystem"))
			if nu == "" {
				return
			}
			parentNu := "latn"
			parent := loc
			for {
				i := strings.LastIndexByte(parent, '-')
				if i < 0 {
					break
				}
				parent = parent[:i]
				if ld, ok := base[parent]; ok {
					if ld.defaultNu != "" {
						parentNu = ld.defaultNu
					}
					break
				}
			}
			if nu != parentNu {
				mu.Lock()
				out[loc] = nu
				mu.Unlock()
			}
		}(loc)
	}
	wg.Wait()
	return out
}

// fetchRootNuDecimal extracts the ROOT locale's per-numbering-system decimal separators — what a
// locale WITHOUT its own symbols for a requested system inherits (en-u-nu-arab resolves arab's "٫"
// through root). cldr-json's und/numbers.json publishes only the latn symbols, so this one table
// comes from the CLDR SOURCE repository's root.xml, at the release tag matching cldrRef. Only
// non-"." separators are kept; "." is the runtime default.
func fetchRootNuDecimal() map[string]string {
	const rootXML = "https://raw.githubusercontent.com/unicode-org/cldr/release-48-2/common/main/root.xml"
	src := string(fetch(rootXML))
	out := map[string]string{}
	for {
		i := strings.Index(src, `<symbols numberSystem="`)
		if i < 0 {
			break
		}
		src = src[i+len(`<symbols numberSystem="`):]
		q := strings.IndexByte(src, '"')
		nu := src[:q]
		end := strings.Index(src, "</symbols>")
		body := src[:end]
		if d := strings.Index(body, "<decimal>"); d >= 0 {
			rest := body[d+len("<decimal>"):]
			dec := rest[:strings.Index(rest, "</decimal>")]
			if dec != "." {
				out[nu] = dec
			}
		}
		src = src[end:]
	}
	return out
}

// fetchHourCycles extracts, per region, [preferred, preferred-12h, preferred-24h] hour cycles from
// supplemental timeData. The preferred cycle is `_preferred` directly; the 12- and 24-hour preferred
// cycles come from the FIRST allowed pattern of that family — which is how ja (allowed "H K h")
// answers h11 for hour12:true while nearly everyone else answers h12.
func fetchHourCycles() map[string][3]string {
	var doc struct {
		Supplemental struct {
			TimeData map[string]struct {
				Allowed   string `json:"_allowed"`
				Preferred string `json:"_preferred"`
			} `json:"timeData"`
		} `json:"supplemental"`
	}
	must(json.Unmarshal(fetch(repo+"cldr-core/supplemental/timeData.json"), &doc))
	cycleOf := func(pat string) string {
		switch strings.TrimRight(pat, "bB") {
		case "h":
			return "h12"
		case "H":
			return "h23"
		case "K":
			return "h11"
		case "k":
			return "h24"
		}
		return ""
	}
	out := map[string][3]string{}
	for region, td := range doc.Supplemental.TimeData {
		if strings.Contains(region, "-") { // a handful of "lang-REGION" overrides; region rows suffice
			continue
		}
		pref := cycleOf(td.Preferred)
		if pref == "" {
			continue
		}
		twelve, twentyFour := "", ""
		for _, p := range strings.Fields(td.Allowed) { // first hit of each family wins
			switch c := cycleOf(p); {
			case (c == "h11" || c == "h12") && twelve == "":
				twelve = c
			case (c == "h23" || c == "h24") && twentyFour == "":
				twentyFour = c
			}
		}
		if twelve == "" {
			twelve = "h12"
		}
		if twentyFour == "" {
			twentyFour = "h23"
		}
		out[region] = [3]string{pref, twelve, twentyFour}
	}
	return out
}

// fetchDayPeriodRules extracts the flexible day-period rule set per language: name → [fromMinute,
// beforeMinute] for the range rules, and the _at rules as [at, at].
func fetchDayPeriodRules() map[string]map[string][2]int {
	var doc struct {
		Supplemental struct {
			Rules map[string]map[string]map[string]string `json:"dayPeriodRuleSet"`
		} `json:"supplemental"`
	}
	must(json.Unmarshal(fetch(repo+"cldr-core/supplemental/dayPeriods.json"), &doc))
	minutes := func(s string) int {
		parts := strings.SplitN(s, ":", 2)
		h, _ := strconv.Atoi(parts[0])
		m := 0
		if len(parts) == 2 {
			m, _ = strconv.Atoi(parts[1])
		}
		return h*60 + m
	}
	out := map[string]map[string][2]int{}
	for lang, rules := range doc.Supplemental.Rules {
		m := map[string][2]int{}
		for name, spec := range rules {
			if at, ok := spec["_at"]; ok {
				m[name] = [2]int{minutes(at), minutes(at)}
				continue
			}
			m[name] = [2]int{minutes(spec["_from"]), minutes(spec["_before"]) % (24 * 60)}
		}
		out[lang] = m
	}
	return out
}

// dedupLunisolar drops a locale's lunisolar patterns/cyclic names when its FALLBACK PARENT — the
// locale the runtime's truncation chain reaches next, "und" for a bare language — spells them the
// same. Only a handful of locales tailor the Chinese calendar, so this turns ~117 copies of root's
// table into a handful. Deeper locales are deduped first, against the parent's ORIGINAL table, so
// dropping a parent later never changes what a child resolves to.
func dedupLunisolar(locales []string, data map[string]*localeData) {
	type orig struct {
		dateFmt [4]string
		avail   map[string]string
		cyclic  [3][]string
		leapPat [4]string
	}
	snap := map[string]map[string]orig{}
	for loc, ld := range data {
		snap[loc] = map[string]orig{}
		for c, cd := range ld.cals {
			snap[loc][c] = orig{cd.dateFmt, cd.avail, cd.cyclic, cd.leapPat}
		}
	}
	deep := append([]string(nil), locales...)
	sort.Slice(deep, func(i, j int) bool {
		return strings.Count(deep[i], "-") > strings.Count(deep[j], "-")
	})
	for _, loc := range deep {
		if loc == "und" {
			continue
		}
		parent := "und"
		if i := strings.LastIndexByte(loc, '-'); i > 0 {
			parent = loc[:i]
		}
		ld, pd := data[loc], snap[parent]
		if ld == nil || pd == nil {
			continue
		}
		for c := range lunisolar {
			cd, p := ld.cals[c], pd[c]
			if cd == nil {
				continue
			}
			if cd.dateFmt == p.dateFmt {
				cd.dateFmt = [4]string{}
			}
			if sameStrMap(cd.avail, p.avail) {
				cd.avail = nil
			}
			same := true
			for wi := range cd.cyclic {
				if !sameList(cd.cyclic[wi], p.cyclic[wi]) {
					same = false
				}
			}
			if same {
				cd.cyclic = [3][]string{}
			}
			if cd.leapPat == p.leapPat {
				cd.leapPat = [4]string{}
			}
		}
	}
}

func sameStrMap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// modernBaseLocales: region-free locales at modern coverage + "und".
func modernBaseLocales() []string {
	var doc struct {
		Levels map[string]string `json:"effectiveCoverageLevels"`
	}
	must(json.Unmarshal(fetch(repo+"cldr-core/coverageLevels.json"), &doc))
	set := map[string]bool{"und": true}
	for loc, lv := range doc.Levels {
		if lv != "modern" {
			continue
		}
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
	out := make([]string, 0, len(set))
	for l := range set {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

func fetchLocale(loc string) *localeData {
	ld := &localeData{cals: map[string]*calData{}}
	greg := fetchJSON(repo + "cldr-dates-full/main/" + loc + "/ca-gregorian.json")
	cal := dig(greg, "main", loc, "dates", "calendars", "gregorian")
	widths := []string{"wide", "abbreviated", "narrow"}
	for wi, w := range widths {
		ld.months[wi] = monthList(dig(cal, "months", "format", w), 12)
		ld.days[wi] = dayList(dig(cal, "days", "format", w))
		ld.dayPeriods[wi] = strMap(dig(cal, "dayPeriods", "format", w))
	}
	for wi, key := range []string{"eraNames", "eraAbbr", "eraNarrow"} {
		em := strMap(dig(cal, "eras", key))
		ld.eras[wi] = []string{em["0"], em["1"]}
	}
	styles := []string{"full", "long", "medium", "short"}
	for si, s := range styles {
		ld.dateFmt[si] = prefASCII(dig(cal, "dateFormats"), s)
		ld.timeFmt[si] = prefASCII(dig(cal, "timeFormats"), s)
		ld.glue[si] = prefASCII(dig(cal, "dateTimeFormats"), s)
	}
	ld.avail = strMap(dig(cal, "dateTimeFormats", "availableFormats"))
	ld.intervals = map[string]map[string]string{}
	if iv, ok := dig(cal, "dateTimeFormats", "intervalFormats").(map[string]any); ok {
		for k, v := range iv {
			if k == "intervalFormatFallback" {
				ld.intervalFallback, _ = v.(string)
				continue
			}
			if m, ok := v.(map[string]any); ok {
				sm := map[string]string{}
				for f, p := range m {
					if s, ok := p.(string); ok {
						sm[f] = s
					}
				}
				ld.intervals[k] = sm
			}
		}
	}
	tzj := fetchJSON(repo + "cldr-dates-full/main/" + loc + "/timeZoneNames.json")
	tz := dig(tzj, "main", loc, "dates", "timeZoneNames")
	ld.hourFormat = str(dig(tz, "hourFormat"))
	ld.gmtFormat = str(dig(tz, "gmtFormat"))
	ld.gmtZero = str(dig(tz, "gmtZeroFormat"))
	ld.zoneNames = map[string][6]string{}
	collectZones(dig(tz, "zone"), "", ld.zoneNames)
	// Metazone names, keyed by INDEX so the per-locale table does not repeat the id strings.
	// Only metazones some zone actually references are kept.
	ld.mzNames = map[int][6]string{}
	if mm, ok := dig(tz, "metazone").(map[string]any); ok {
		for name, blk := range mm {
			i, known := mzIndex[name]
			if !known {
				continue
			}
			var n [6]string
			for k, path := range [][2]string{{"long", "standard"}, {"long", "daylight"}, {"long", "generic"},
				{"short", "standard"}, {"short", "daylight"}, {"short", "generic"}} {
				n[k] = str(dig(blk, path[0], path[1]))
			}
			if n != ([6]string{}) {
				ld.mzNames[i] = n
			}
		}
	}

	// Per-numbering-system decimal separators (numbers.json symbols-numberSystem-<nu>): the
	// fractionalSecond field is rendered through a NumberFormat carrying the formatter's numbering
	// system, and en-u-nu-arab writes its decimal point as "٫", not ".". Only non-"." separators are
	// emitted; "." is the runtime default.
	nj := fetchJSON(repo + "cldr-numbers-full/main/" + loc + "/numbers.json")
	ld.nuDecimal = map[string]string{}
	if nu := str(dig(nj, "main", loc, "numbers", "defaultNumberingSystem")); nu != "" && nu != "latn" {
		ld.defaultNu = nu
	}
	if numbers, ok := dig(nj, "main", loc, "numbers").(map[string]any); ok {
		for k, v := range numbers {
			const p = "symbols-numberSystem-"
			if !strings.HasPrefix(k, p) {
				continue
			}
			if dec := str(dig(v, "decimal")); dec != "" {
				ld.nuDecimal[strings.TrimPrefix(k, p)] = dec // emit() drops entries that match the resolution default
			}
		}
	}

	for _, c := range nonGregorian {
		// The non-Gregorian calendars ship in their own cldr-json packages (cldr-cal-<c>-full), not in
		// cldr-dates-full.
		cj := fetchJSON(repo + "cldr-cal-" + c + "-full/main/" + loc + "/ca-" + c + ".json")
		cc := dig(cj, "main", loc, "dates", "calendars", c)
		cd := &calData{eraByIdx: map[string][3]string{}}
		n := 12
		if c == "hebrew" {
			n = 13
		}
		for wi, w := range widths {
			m := monthList(dig(cc, "months", "format", w), n)
			// Emit month names only when they differ from gregorian's (most calendars inherit) AND are
			// not just the numerals "1".."13" (typical narrow forms) — the renderer's numeric fallback
			// already produces those.
			if !sameList(m, ld.months[wi]) && !allNumeric(m) {
				cd.months[wi] = m
			}
		}
		for wi, key := range []string{"eraNames", "eraAbbr", "eraNarrow"} {
			for idx, name := range strMap(dig(cc, "eras", key)) {
				if strings.Contains(idx, "alt") {
					continue
				}
				e := cd.eraByIdx[idx]
				e[wi] = name
				cd.eraByIdx[idx] = e
			}
		}
		// Japanese: keep only the modern eras the engine's calendar produces (232 Meiji … 236 Reiwa);
		// the 230 historic ones would quadruple the table for years the engine maps to CE/BCE anyway.
		if c == "japanese" {
			for idx := range cd.eraByIdx {
				if idx < "232" || len(idx) != 3 {
					delete(cd.eraByIdx, idx)
				}
			}
		}
		if lunisolar[c] {
			for si, s := range styles {
				cd.dateFmt[si] = patStr(dig(cc, "dateFormats", s))
			}
			cd.avail = strMap(dig(cc, "dateTimeFormats", "availableFormats"))
			for wi, w := range widths {
				cd.cyclic[wi] = cyclicList(dig(cc, "cyclicNameSets", "years", "format", w))
				cd.leapPat[wi+1] = str(dig(cc, "monthPatterns", "format", w, "leap"))
			}
			cd.leapPat[0] = str(dig(cc, "monthPatterns", "numeric", "all", "leap"))
		}
		ld.cals[c] = cd
	}
	return ld
}

// ── metazones ────────────────────────────────────────────────────────────────────────
//
// CLDR names most time zones through a METAZONE, not per zone: "Central European Standard Time" is
// the name of metazone Europe_Central, which Europe/Vienna, Europe/Berlin, Europe/Paris and ~30
// others all share at the relevant date. Emitting names per ZONE would repeat every string ~3x; the
// metazone is the indirection CLDR itself publishes, so the tables here are
//
//	cldrMetazones      index → metazone id (191 entries, for readability of the two below)
//	cldrZoneMetazone   IANA zone → the spans saying which metazone it used when (locale-independent)
//	<locale>.mzNames   metazone INDEX → the six name forms (the only per-locale part)
//
// A zone's metazone CHANGES over time for 131 of the 419 zones CLDR maps (Europe/Simferopol has been
// Moscow, then Europe_Eastern, then Moscow again, then Europe_Eastern, then Moscow), so the spans
// carry the UTC seconds the CLDR range covers; 0 means unbounded on that side.
type mzSpan struct {
	mz       int
	from, to int64 // UTC seconds; 0 = unbounded
}

// fetchMetazones returns the metazone id list (sorted, indexable) and the zone → spans map.
func fetchMetazones() ([]string, map[string][]mzSpan) {
	mj := fetchJSON(repo + "cldr-core/supplemental/metaZones.json")
	tree := dig(mj, "supplemental", "metaZones", "metazoneInfo", "timezone")
	raw := map[string][]any{}
	flattenZoneTree(tree, "", raw)

	ids := map[string]bool{}
	for _, entries := range raw {
		for _, e := range entries {
			if m := str(dig(e, "usesMetazone", "_mzone")); m != "" {
				ids[m] = true
			}
		}
	}
	list := make([]string, 0, len(ids))
	for m := range ids {
		list = append(list, m)
	}
	sort.Strings(list)
	idx := make(map[string]int, len(list))
	for i, m := range list {
		idx[m] = i
	}

	out := map[string][]mzSpan{}
	for z, entries := range raw {
		var spans []mzSpan
		for _, e := range entries {
			u := dig(e, "usesMetazone")
			m := str(dig(u, "_mzone"))
			if m == "" {
				continue
			}
			spans = append(spans, mzSpan{idx[m], mzTime(str(dig(u, "_from"))), mzTime(str(dig(u, "_to")))})
		}
		if len(spans) > 0 {
			out[z] = spans
		}
	}
	return list, out
}

// flattenZoneTree turns CLDR's nested {"Europe":{"Vienna":[…]}} into "Europe/Vienna" → […].
func flattenZoneTree(v any, prefix string, out map[string][]any) {
	m, ok := v.(map[string]any)
	if !ok {
		return
	}
	for k, sub := range m {
		name := k
		if prefix != "" {
			name = prefix + "/" + k
		}
		switch t := sub.(type) {
		case []any:
			out[name] = t
		case map[string]any:
			flattenZoneTree(t, name, out)
		}
	}
}

// mzTime parses metaZones.json's "YYYY-MM-DD HH:MM" UTC bound; "" (absent) is 0 = unbounded.
func mzTime(s string) int64 {
	if s == "" {
		return 0
	}
	t, err := time.Parse("2006-01-02 15:04", s)
	must(err)
	return t.Unix()
}

func collectZones(v any, prefix string, out map[string][6]string) {
	m, ok := v.(map[string]any)
	if !ok {
		return
	}
	if hasNameForms(m) {
		var n [6]string
		for i, path := range [][2]string{{"long", "standard"}, {"long", "daylight"}, {"long", "generic"},
			{"short", "standard"}, {"short", "daylight"}, {"short", "generic"}} {
			n[i] = str(dig(m, path[0], path[1]))
		}
		if n != ([6]string{}) {
			out[strings.TrimSuffix(prefix, "/")] = n
		}
		return
	}
	for k, sub := range m {
		if strings.HasPrefix(k, "_") || k == "exemplarCity" {
			continue
		}
		collectZones(sub, prefix+k+"/", out)
	}
}

func hasNameForms(m map[string]any) bool {
	_, l := m["long"]
	_, s := m["short"]
	return l || s
}

// ── emission ─────────────────────────────────────────────────────────────────────────

func emit(locales []string, data map[string]*localeData, hourCycles map[string][3]string, dayPeriodRules map[string]map[string][2]int, globalNuDecimal, regionalNu map[string]string) {
	var b strings.Builder
	b.WriteString("// Code generated by gen/cldrdates; DO NOT EDIT.\n")
	b.WriteString("// CLDR date-time formatting data for Intl.DateTimeFormat (intl_dtf_pattern.go).\n")
	b.WriteString("package runtime\n\n")
	b.WriteString("// cldrHourCycles: region → [preferred, preferred-12h, preferred-24h] hour cycle (supplemental timeData).\n")
	b.WriteString("var cldrHourCycles = map[string][3]string{\n")
	for _, r := range sortedKeys(hourCycles) {
		fmt.Fprintf(&b, "%q: %#v,\n", r, hourCycles[r])
	}
	b.WriteString("}\n\n")
	b.WriteString("// cldrDayPeriodRules: language → flexible day-period name → [fromMinute, beforeMinute]\n")
	b.WriteString("// (an _at rule has from == before). From supplemental dayPeriods.json.\n")
	b.WriteString("var cldrDayPeriodRules = map[string]map[string][2]int{\n")
	for _, l := range sortedKeys(dayPeriodRules) {
		fmt.Fprintf(&b, "%q: {", l)
		for _, name := range sortedKeys(dayPeriodRules[l]) {
			fmt.Fprintf(&b, "%q: %#v, ", name, dayPeriodRules[l][name])
		}
		b.WriteString("},\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("// cldrNuDecimal: numbering system → decimal separator (non-\".\" only), from the ROOT locale's\n")
	b.WriteString("// symbols — the value a locale without its own symbols for the system inherits (arab \"٫\").\n")
	b.WriteString("var cldrNuDecimal = map[string]string")
	emitStrMapInline(&b, globalNuDecimal)
	b.WriteString("\n\n")
	b.WriteString("// cldrRegionalDefaultNu: regional locale → defaultNumberingSystem, for the region variants\n")
	b.WriteString("// whose default DIFFERS from their base language's (ar-EG \"arab\" over ar's latn).\n")
	b.WriteString("var cldrRegionalDefaultNu = map[string]string")
	emitStrMapInline(&b, regionalNu)
	b.WriteString("\n\n")
	b.WriteString("// cldrMetazones: index → CLDR metazone id. The per-locale mzNames tables and\n")
	b.WriteString("// cldrZoneMetazone below are keyed by these indices.\n")
	b.WriteString("var cldrMetazones = []string{")
	for _, m := range mzList {
		fmt.Fprintf(&b, "%q, ", m)
	}
	b.WriteString("}\n\n")
	b.WriteString("// cldrZoneMetazone: IANA zone → the metazone spans it has used, oldest first. A span's\n")
	b.WriteString("// from/to are UTC seconds, 0 meaning unbounded on that side (supplemental metaZones.json).\n")
	b.WriteString("var cldrZoneMetazone = map[string][]cldrMzSpan{\n")
	for _, z := range sortedKeys(mzZones) {
		fmt.Fprintf(&b, "%q: {", z)
		for _, s := range mzZones[z] {
			fmt.Fprintf(&b, "{%d, %d, %d}, ", s.mz, s.from, s.to)
		}
		b.WriteString("},\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("var dtfCLDRLocales = map[string]*dtfCLDRLocale{\n")
	for _, loc := range locales {
		ld := data[loc]
		if ld == nil {
			continue
		}
		fmt.Fprintf(&b, "%q: {\n", loc)
		emitLists(&b, "months", ld.months[:])
		emitLists(&b, "days", ld.days[:])
		emitMapArr(&b, "dayPeriods", ld.dayPeriods[:])
		emitLists(&b, "eras", ld.eras[:])
		fmt.Fprintf(&b, "dateFmt: %#v, timeFmt: %#v, glue: %#v,\n", ld.dateFmt, ld.timeFmt, ld.glue)
		emitStrMap(&b, "avail", ld.avail)
		b.WriteString("intervals: map[string]map[string]string{")
		for _, k := range sortedKeys(ld.intervals) {
			fmt.Fprintf(&b, "%q: {", k)
			for _, f := range sortedKeys(ld.intervals[k]) {
				fmt.Fprintf(&b, "%q: %q, ", f, ld.intervals[k][f])
			}
			b.WriteString("},\n")
		}
		b.WriteString("},\n")
		fmt.Fprintf(&b, "intervalFallback: %q,\n", ld.intervalFallback)
		fmt.Fprintf(&b, "gmtFormat: %q, gmtZero: %q, hourFormat: %q,\n", ld.gmtFormat, ld.gmtZero, ld.hourFormat)
		b.WriteString("zoneNames: map[string][6]string{")
		for _, z := range sortedKeys(ld.zoneNames) {
			fmt.Fprintf(&b, "%q: %#v, ", z, ld.zoneNames[z])
		}
		b.WriteString("},\n")
		b.WriteString("mzNames: map[int][6]string{")
		for _, i := range sortedInts(ld.mzNames) {
			n := ld.mzNames[i]
			last := 5
			for last >= 0 && n[last] == "" {
				last--
			}
			fmt.Fprintf(&b, "%d: {", i)
			for k := 0; k <= last; k++ {
				fmt.Fprintf(&b, "%q, ", n[k])
			}
			b.WriteString("}, ")
		}
		b.WriteString("},\n")
		// Per-locale entries are emitted only where they CHANGE the runtime resolution (locale map,
		// then cldrNuDecimal, then "."): de's latn ",", and sd's arab "." overriding root's "٫".
		nuOverrides := map[string]string{}
		for nu, dec := range ld.nuDecimal {
			dflt := globalNuDecimal[nu]
			if dflt == "" {
				dflt = "."
			}
			if dec != dflt {
				nuOverrides[nu] = dec
			}
		}
		emitStrMap(&b, "nuDecimal", nuOverrides)
		if ld.defaultNu != "" {
			fmt.Fprintf(&b, "defaultNu: %q,\n", ld.defaultNu)
		}
		b.WriteString("cals: map[string]*dtfCLDRCal{\n")
		for _, c := range sortedKeys(ld.cals) {
			cd := ld.cals[c]
			fmt.Fprintf(&b, "%q: {", c)
			emitLists(&b, "months", cd.months[:])
			b.WriteString("eras: map[string][3]string{")
			for _, idx := range sortedKeys(cd.eraByIdx) {
				fmt.Fprintf(&b, "%q: %#v, ", idx, cd.eraByIdx[idx])
			}
			b.WriteString("},\n")
			if cd.dateFmt != ([4]string{}) {
				fmt.Fprintf(&b, "dateFmt: %#v,\n", cd.dateFmt)
			}
			if len(cd.avail) > 0 {
				emitStrMap(&b, "avail", cd.avail)
			}
			if cd.cyclic[0] != nil || cd.cyclic[1] != nil || cd.cyclic[2] != nil {
				emitLists(&b, "cyclic", cd.cyclic[:])
			}
			if cd.leapPat != ([4]string{}) {
				fmt.Fprintf(&b, "leapPat: %#v,\n", cd.leapPat)
			}
			b.WriteString("},\n")
		}
		b.WriteString("},\n},\n")
	}
	b.WriteString("}\n")
	src, err := lazytab.Rewrite([]byte(b.String()), "dtfCLDRLocales")
	if err != nil {
		panic(err)
	}
	os.Stdout.Write(src)
}

func emitLists(b *strings.Builder, name string, lists [][]string) {
	fmt.Fprintf(b, "%s: [3][]string{", name)
	for _, l := range lists {
		if l == nil {
			b.WriteString("nil, ")
			continue
		}
		fmt.Fprintf(b, "%#v, ", l)
	}
	b.WriteString("},\n")
}

func emitMapArr(b *strings.Builder, name string, ms []map[string]string) {
	fmt.Fprintf(b, "%s: [3]map[string]string{", name)
	for _, m := range ms {
		emitStrMapInline(b, m)
		b.WriteString(", ")
	}
	b.WriteString("},\n")
}

func emitStrMap(b *strings.Builder, name string, m map[string]string) {
	fmt.Fprintf(b, "%s: ", name)
	b.WriteString("map[string]string")
	emitStrMapInline(b, m)
	b.WriteString(",\n")
}

func emitStrMapInline(b *strings.Builder, m map[string]string) {
	b.WriteString("{")
	for _, k := range sortedKeys(m) {
		fmt.Fprintf(b, "%q: %q, ", k, m[k])
	}
	b.WriteString("}")
}

func sortedInts[V any](m map[int]V) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}

func sortedKeys[M ~map[string]V, V any](m M) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ── plumbing ─────────────────────────────────────────────────────────────────────────

func monthList(v any, n int) []string {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := make([]string, n)
	for i := 1; i <= n; i++ {
		out[i-1], _ = m[fmt.Sprint(i)].(string)
	}
	return out
}

func dayList(v any) []string {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	order := []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
	out := make([]string, 7)
	for i, d := range order {
		out[i], _ = m[d].(string)
	}
	return out
}

func strMap(v any) map[string]string {
	m, ok := v.(map[string]any)
	if !ok {
		return map[string]string{}
	}
	out := map[string]string{}
	for k, val := range m {
		if strings.Contains(k, "-alt-") {
			continue
		}
		if s, ok := val.(string); ok {
			out[k] = s
		}
	}
	for k, def := range out {
		if s, ok := m[k+altASCII].(string); ok {
			out[k] = pickASCII(def, s)
		}
	}
	return out
}

// altASCII is the CLDR alternative-pattern suffix holding the ASCII spelling of a pattern whose
// default spelling uses a non-ASCII space. Across the 117 locales emitted here CLDR 48 publishes it
// for exactly two - en and hi-Latn, 13 patterns each (9 availableFormats + the 4 timeFormats).
//
// We prefer it for its SPACE, and only for its space. ICU's own locale data KEEPS U+202F NARROW
// NO-BREAK SPACE before the day-period field - icu4c .../locales/en.txt gregorian/DateTimePatterns
// reads "h:mm:ss<U+202F>a", and so does so.txt, which has no ascii variant at all - yet V8 emits
// U+0020 for every locale, so every string the web has ever seen out of Date#toLocaleString carries
// the ordinary space. Matching that is a compatibility decision about ONE CHARACTER, which is why
// pickASCII takes the variant only when it is the default with U+202F swapped for U+0020.
//
// The two pairs where it is not - hi-Latn's Eh ("E,<U+202F>h a" vs "E h a") and hv ("h<U+202F>a, v"
// vs "h a v") - also delete a comma, a restyling that reason does not cover, and V8 keeps the comma
// there (hi-Latn weekday+hour formats as "Som, 2 PM"). Those two keep CLDR's default.
const altASCII = "-alt-ascii"

// narrowNBSP is U+202F, the only character altASCII is allowed to rewrite.
const narrowNBSP = "\u202f"

// pickASCII returns alt when it is def with every U+202F replaced by a plain space, else def.
func pickASCII(def, alt string) string {
	if strings.ReplaceAll(def, narrowNBSP, " ") == alt {
		return alt
	}
	return def
}

// prefASCII reads pattern `key` from `v`, preferring its "-alt-ascii" variant. See altASCII.
func prefASCII(v any, key string) string {
	m, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	def, _ := m[key].(string)
	if s, ok := m[key+altASCII].(string); ok {
		return pickASCII(def, s)
	}
	return def
}

func allNumeric(m []string) bool {
	for _, s := range m {
		for i := 0; i < len(s); i++ {
			if s[i] < '0' || s[i] > '9' {
				return false
			}
		}
	}
	return true
}

func sameList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func str(v any) string { s, _ := v.(string); return s }

// patStr reads a pattern that may be annotated: zh's chinese dateFormats are objects carrying the
// pattern under "_value" plus a "_numbers" override (d=hanidays), which the renderer does not model.
func patStr(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if m, ok := v.(map[string]any); ok {
		return str(m["_value"])
	}
	return ""
}

// cyclicList reads a cyclicNameSets width (keys "1".."60") into a 0-indexed slice.
func cyclicList(v any) []string {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := make([]string, 60)
	for i := 1; i <= 60; i++ {
		out[i-1], _ = m[strconv.Itoa(i)].(string)
		if out[i-1] == "" {
			return nil // a partial set is not usable; inherit instead
		}
	}
	return out
}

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
