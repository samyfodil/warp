package runtime

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samyfodil/warp/internal/value"
)

// CLDR-backed pattern selection and rendering for Intl.DateTimeFormat — the [[LocaleData]].[[formats]]
// and [[styles]] halves of the spec, over the tables gen/cldrdates emits (intl_dtf_cldr_data.go).
//
// The shape follows UTS 35 "Matching Skeletons" the way the spec's BestFitFormatMatcher permits: the
// resolved components become a SKELETON (a bag of pattern fields), the skeleton is matched against
// the locale's availableFormats, the winning pattern's field widths are adjusted to the request, and
// the pattern is rendered token by token. dateStyle/timeStyle skip the skeleton and use the locale's
// dateFormats/timeFormats patterns directly, glued by dateTimeFormats when both halves are present.
//
// What is approximated, deliberately:
//   - BestFitFormatMatcher's distance metric: an exact FIELD-SET hit (widths ignored, hour cycles
//     folded) is taken as the best format, composing the date half and the time half separately when
//     no single skeleton carries both. CLDR guarantees availableFormats covers each half's subsets
//     (the spec's LocaleData constraints list them), so composition is the common path, not a rarity.
//   - Metazone display names are not in the data (see gen/cldrdates): z/zzzz/v/vvvv fall back to the
//     per-zone override names and then the localized-GMT offset format.
//   - chinese/dangi presentation (cyclic years U, related years r, leap-month patterns) is not
//     modelled; those calendars render their arithmetic fields numerically.

// dtfCLDRLocale is one locale's emitted data; gen/cldrdates documents each field's source.
type dtfCLDRLocale struct {
	months                         [3][]string          // wide, abbreviated, narrow (format context)
	days                           [3][]string          // Sunday-first
	dayPeriods                     [3]map[string]string // am, pm, noon, morning1, … per width
	eras                           [3][]string          // gregorian [era0, era1]
	dateFmt                        [4]string            // full, long, medium, short
	timeFmt                        [4]string
	glue                           [4]string
	avail                          map[string]string
	intervals                      map[string]map[string]string
	intervalFallback               string
	gmtFormat, gmtZero, hourFormat string
	zoneNames                      map[string][6]string // zone → longStd,longDlt,longGen,shortStd,shortDlt,shortGen
	mzNames                        map[int][6]string    // metazone index (cldrMetazones) → the same six forms
	nuDecimal                      map[string]string    // numbering system → decimal separator, where ≠ "."
	defaultNu                      string               // defaultNumberingSystem, where ≠ "latn" (ar → "arab")
	cals                           map[string]*dtfCLDRCal
}

type dtfCLDRCal struct {
	months  [3][]string          // nil: this width has no own names (numeric fallback, or gregorian's when ALL widths are nil)
	eras    map[string][3]string // CLDR era index → [wide, abbr, narrow]
	dateFmt [4]string            // lunisolar only: the calendar's own full/long/medium/short patterns
	avail   map[string]string    // lunisolar only: the calendar's own availableFormats
	cyclic  [3][]string          // lunisolar only: the 60 cyclic year names, per width
	leapPat [4]string            // lunisolar only: the leap-month pattern [numeric, wide, abbr, narrow]
}

// dtfCalChain walks the locale fallback chain, handing each level's entry for calendar calKey to
// fn until fn reports it has everything it needs. The lunisolar tables are SPARSE — gen/cldrdates
// drops a locale's copy when its fallback parent spells it the same — so a level that carries the
// calendar at all may still leave a field for an ancestor to answer.
func dtfCalChain(locale, calKey string, fn func(*dtfCLDRCal) bool) {
	if j := strings.Index(locale, "-u-"); j >= 0 {
		locale = locale[:j]
	}
	for {
		if d, ok := dtfCLDRLocales.get(locale); ok {
			if c := d.cals[calKey]; c != nil && fn(c) {
				return
			}
		}
		i := strings.LastIndexByte(locale, '-')
		if i < 0 {
			break
		}
		locale = locale[:i]
	}
	if d, ok := dtfCLDRLocales.get("und"); ok {
		if c := d.cals[calKey]; c != nil {
			fn(c)
		}
	}
}

// dtfCalendarView returns the locale's data as the CALENDAR sees it. chinese and dangi use fields no
// gregorian pattern has (cyclic year U, related year r), so they match skeletons against their own
// availableFormats and dateFormats; every other calendar gets `data` itself.
func dtfCalendarView(locale string, data *dtfCLDRLocale, calendarID string) *dtfCLDRLocale {
	key := dtfCLDRCalKey(calendarID)
	if key == "" {
		return data
	}
	var avail map[string]string
	var dateFmt [4]string
	dtfCalChain(locale, key, func(c *dtfCLDRCal) bool {
		if avail == nil {
			avail = c.avail
		}
		if dateFmt == ([4]string{}) {
			dateFmt = c.dateFmt
		}
		return avail != nil && dateFmt != [4]string{}
	})
	if avail == nil && dateFmt == ([4]string{}) {
		return data
	}
	v := *data
	if avail != nil {
		v.avail = avail
	}
	if dateFmt != ([4]string{}) {
		v.dateFmt = dateFmt
	}
	return &v
}

// dtfCyclicYearName is pattern field U: the sexagenary cycle name of a lunisolar year. The cycle
// runs 60 years from 甲子, which the Gregorian year 4 CE anchors, and the calendar's year field is
// already the RELATED Gregorian year (what Temporal's chinese/dangi calendars call year), so the
// index is that year measured from the anchor. "" when the locale chain has no cyclic names.
func dtfCyclicYearName(locale, calendarID string, wi, relatedYear int) string {
	key := dtfCLDRCalKey(calendarID)
	if key == "" {
		return ""
	}
	idx := ((relatedYear-4)%60 + 60) % 60
	name := ""
	dtfCalChain(locale, key, func(c *dtfCLDRCal) bool {
		for w := wi; w >= 0; w-- { // a width the locale does not tailor falls back to the wider one
			if c.cyclic[w] != nil {
				name = c.cyclic[w][idx]
				return true
			}
		}
		return false
	})
	return name
}

// dtfLocaleData resolves a resolved-locale tag to its data by truncation fallback — "de-AT" is served
// by "de" (the same language-level model intlAvailableLocale documents for every x/text-backed
// service) — bottoming out at root ("und"), which is always emitted.
func dtfLocaleData(locale string) *dtfCLDRLocale {
	if j := strings.Index(locale, "-u-"); j >= 0 {
		locale = locale[:j]
	}
	for {
		if d, ok := dtfCLDRLocales.get(locale); ok {
			return d
		}
		i := strings.LastIndexByte(locale, '-')
		if i < 0 {
			break
		}
		locale = locale[:i]
	}
	d, _ := dtfCLDRLocales.get("und")
	return d
}

// ── hour-cycle locale data (supplemental timeData) ───────────────────────────────────

// dtfLocaleHourCycles answers [[LocaleData]]'s hourCycle / hourCycle12 / hourCycle24 for a locale:
// the region's preferred cycle and its preferred 12- and 24-hour cycles, from CLDR supplemental
// timeData. The region comes from the tag, or through likely subtags for a bare language ("de" →
// de-DE → DE), with world ("001") as the last resort. This is what makes ja answer h11 to
// {hour12: true} where en answers h12.
func dtfLocaleHourCycles(locale string) (dflt, twelve, twentyFour string) {
	if j := strings.Index(locale, "-u-"); j >= 0 {
		locale = locale[:j]
	}
	region := ""
	for _, sub := range strings.Split(locale, "-")[1:] {
		if len(sub) == 2 || (len(sub) == 3 && sub[0] >= '0' && sub[0] <= '9') {
			region = strings.ToUpper(sub)
			break
		}
	}
	if region == "" {
		if full, ok := cldrLikelySubtags()[strings.ToLower(locale)]; ok {
			parts := strings.Split(full, "-")
			region = strings.ToUpper(parts[len(parts)-1])
		}
	}
	hc, ok := cldrHourCycles()[region]
	if !ok {
		hc = cldrHourCycles()["001"]
	}
	return hc[0], hc[1], hc[2]
}

// ── skeleton building and matching ───────────────────────────────────────────────────

type dtfField struct {
	ch    byte // canonical pattern character (hour always 'h'; rewritten to the cycle's char later)
	width string
}

// dtfSkeletonFields converts a resolved component map (slot → width) into pattern fields.
// fractionalSecondDigits and timeZoneName are not part of the skeleton: they are appended to the
// matched pattern afterwards (UTS 35 appendItems), by dtfPartition.
func dtfSkeletonFields(fields map[string]string) []dtfField {
	var out []dtfField
	for _, e := range [...]struct {
		slot string
		ch   byte
	}{
		{dtfWeekday, 'E'}, {dtfEra, 'G'}, {dtfYear, 'y'}, {dtfMonth, 'M'}, {dtfDay, 'd'},
		{dtfDayPeriod, 'B'}, {dtfHour, 'h'}, {dtfMinute, 'm'}, {dtfSecond, 's'},
	} {
		if w, ok := fields[e.slot]; ok {
			out = append(out, dtfField{e.ch, w})
		}
	}
	return out
}

// dtfFieldSet is the width-less field set of a skeleton string: hour-cycle characters fold to 'h',
// stand-alone forms to their format twins, 'a' to nothing (a 12-hour skeleton implies its day
// period; it is not a selectable field). ok=false marks a skeleton with a field the renderer does
// not model, so it is never selected.
func dtfFieldSet(skeleton string) (uint64, bool) {
	var set uint64
	for i := 0; i < len(skeleton); i++ {
		c := skeleton[i]
		switch c {
		case 'H', 'K', 'k', 'j', 'J':
			c = 'h'
		case 'L':
			c = 'M'
		case 'c', 'e':
			c = 'E'
		case 'b':
			c = 'B'
		case 'a':
			continue
		case 'G', 'y', 'M', 'd', 'E', 'B', 'h', 'm', 's', 'v', 'z', 'S':
		default:
			return 0, false
		}
		set |= 1 << (c - 'A')
	}
	return set, true
}

func dtfFieldsToSet(fields []dtfField) uint64 {
	var set uint64
	for _, f := range fields {
		set |= 1 << (f.ch - 'A')
	}
	return set
}

// dtfMatchSkeleton finds the availableFormats pattern for a field set — the UTS 35 "closest widths"
// idea reduced to the two distinctions that change a pattern's SHAPE:
//
//   - the hour family must match the resolved cycle ("hms" for h11/h12, "Hms" for h23/h24) — that
//     choice is what carries the day-period field into 12-hour patterns; and
//   - each field's width CLASS (numeric run ≤2 vs name run ≥3) should match the request — "yMd"
//     ("M/d/y") answers a numeric month, "yMMMd" ("MMM d, y") a named one; the literals differ, not
//     just the field, so width rewriting alone cannot fix a wrong pick.
//
// Remaining ties break lexically (map order is random). "" means no key has exactly this set.
func dtfMatchSkeleton(avail map[string]string, fields []dtfField, twelveHour bool) string {
	want := dtfFieldsToSet(fields)
	nameWidth := map[byte]bool{}
	for _, f := range fields {
		nameWidth[f.ch] = f.width == "long" || f.width == "short" || f.width == "narrow"
	}
	best, bestScore := "", -1
	for key := range avail {
		score, ok := dtfSkeletonScore(key, want, nameWidth, twelveHour)
		if !ok {
			continue
		}
		if score > bestScore || (score == bestScore && key < best) {
			best, bestScore = key, score
		}
	}
	if best == "" {
		return ""
	}
	return avail[best]
}

// dtfSkeletonScore scores one candidate skeleton key against a requested field set + width classes;
// ok=false when the key's field set is not exactly the requested one.
func dtfSkeletonScore(key string, want uint64, nameWidth map[byte]bool, twelveHour bool) (int, bool) {
	set, ok := dtfFieldSet(key)
	if !ok || set != want {
		return 0, false
	}
	score := 0
	has12 := strings.ContainsAny(key, "hK")
	has24 := strings.ContainsAny(key, "Hk")
	if twelveHour && has12 || !twelveHour && has24 {
		score += 8
	} else if !has12 && !has24 {
		score += 4
	}
	for _, tk := range dtfTokenize(key) {
		if tk.ch == 0 {
			continue
		}
		canon := tk.ch
		switch tk.ch {
		case 'H', 'K', 'k':
			canon = 'h'
		case 'L':
			canon = 'M'
		case 'c', 'e':
			canon = 'E'
		}
		if isName, tracked := nameWidth[canon]; tracked && isName == (tk.n >= 3) {
			score++
		}
	}
	return score, true
}

// dtfSelectPattern turns resolved components into a concrete pattern for the resolved hour cycle:
// matched whole when some skeleton carries the full field set, otherwise composed from the date half
// and the time half with the dateTimeFormats glue UTS 35 prescribes (glue style by month width:
// numeric month → short, MMM → medium, MMMM → long, full when a weekday shows too).
func dtfSelectPattern(data *dtfCLDRLocale, fields map[string]string, hc string) string {
	sk := dtfSkeletonFields(fields)
	if len(sk) == 0 {
		return ""
	}
	twelve := hc == "h11" || hc == "h12"
	if pat := dtfMatchSkeleton(data.avail, sk, twelve); pat != "" {
		return dtfAdjustPattern(pat, sk, hc)
	}
	var dateF, timeF []dtfField
	for _, f := range sk {
		if f.ch == 'B' || f.ch == 'h' || f.ch == 'm' || f.ch == 's' {
			timeF = append(timeF, f)
		} else {
			dateF = append(dateF, f)
		}
	}
	var datePat, timePat string
	if len(dateF) > 0 {
		datePat = dtfMatchSkeleton(data.avail, dateF, twelve)
		if datePat == "" {
			datePat = dtfBuildFallbackPattern(dateF)
		}
		datePat = dtfAdjustPattern(datePat, dateF, hc)
	}
	if len(timeF) > 0 {
		timePat = dtfMatchSkeleton(data.avail, timeF, twelve)
		if timePat == "" {
			timePat = dtfBuildFallbackPattern(timeF)
		}
		timePat = dtfAdjustPattern(timePat, timeF, hc)
	}
	switch {
	case datePat == "":
		return timePat
	case timePat == "":
		return datePat
	}
	glue := data.glue[3] // short
	switch fields[dtfMonth] {
	case "long", "narrow":
		if _, hasWd := fields[dtfWeekday]; hasWd {
			glue = data.glue[0] // full
		} else {
			glue = data.glue[1] // long
		}
	case "short":
		glue = data.glue[2] // medium
	}
	return strings.ReplaceAll(strings.ReplaceAll(glue, "{1}", datePat), "{0}", timePat)
}

// dtfBuildFallbackPattern is the last resort when no skeleton matches even a half: the fields in
// canonical order, colon-joined for a pure h/m/s time, space-separated otherwise. Reached only for
// combinations CLDR's guaranteed subsets do not cover (e.g. a lone dayPeriod).
func dtfBuildFallbackPattern(fields []dtfField) string {
	set := dtfFieldsToSet(fields)
	const hms = 1<<('h'-'A') | 1<<('m'-'A') | 1<<('s'-'A')
	if set&^uint64(hms) == 0 {
		var bits []string
		for _, ch := range []byte{'h', 'm', 's'} {
			if set&(1<<(ch-'A')) != 0 {
				if ch == 'h' {
					bits = append(bits, "h")
				} else {
					bits = append(bits, strings.Repeat(string(ch), 2))
				}
			}
		}
		return strings.Join(bits, ":")
	}
	var bits []string
	for _, ch := range []byte{'G', 'E', 'M', 'd', 'y', 'B', 'h', 'm', 's'} {
		if set&(1<<(ch-'A')) != 0 {
			bits = append(bits, string(ch))
		}
	}
	return strings.Join(bits, " ")
}

// dtfAdjustPattern rewrites the matched pattern's field widths to the requested ones (UTS 35: name
// widths and most numeric widths follow the request; minute and second keep the PATTERN's width —
// which is why en answers {minute:"numeric"} with "02") and the hour field to the resolved cycle's
// character. A day-period field the pattern carries without a dayPeriod request survives only under a
// 12-hour cycle, as plain am/pm ('a').
func dtfAdjustPattern(pat string, fields []dtfField, hc string) string {
	widths := map[byte]string{}
	for _, f := range fields {
		widths[f.ch] = f.width
	}
	// Under a 24-hour cycle an unrequested day-period field disappears WITH its attaching literal —
	// dropping just the field would leave "14:12:47 " with a dangling separator.
	if _, req := widths['B']; !req && (hc == "h23" || hc == "h24") {
		pat = dtfFilterPattern(pat, func(c byte) bool { return c != 'B' })
	}
	var b strings.Builder
	for _, tk := range dtfTokenize(pat) {
		if tk.ch == 0 {
			// re-quote literal text so rendering cannot mistake it for fields
			b.WriteString(dtfQuoteLiteral(tk.lit))
			continue
		}
		canon := tk.ch
		switch tk.ch {
		case 'H', 'K', 'k':
			canon = 'h'
		case 'L':
			canon = 'M'
		case 'c', 'e':
			canon = 'E'
		case 'b':
			canon = 'B'
		case 'a':
			canon = 'B'
		}
		w, requested := widths[canon]
		if canon == 'B' && !requested {
			if hc == "h11" || hc == "h12" {
				b.WriteString(strings.Repeat("a", tk.n))
			}
			continue
		}
		switch canon {
		case 'h':
			// The hour keeps the PATTERN's width unless "2-digit" was asked: the h23 patterns spell
			// "HH" and a numeric-hour request must still answer "00", exactly as ICU does — only the
			// 12-hour patterns' single "h" yields the unpadded hour.
			n := tk.n
			if w == "2-digit" {
				n = 2
			}
			b.WriteString(strings.Repeat(dtfHourChar(hc), n))
		case 'y':
			if w == "2-digit" {
				b.WriteString("yy")
			} else {
				b.WriteString("y")
			}
		case 'M':
			b.WriteString(dtfNameWidthRun('M', w, dtfNumWidth(w, tk.n)))
		case 'E':
			switch w {
			case "narrow":
				b.WriteString("EEEEE")
			case "long":
				b.WriteString("EEEE")
			default:
				b.WriteString("EEE")
			}
		case 'G', 'B':
			switch w {
			case "narrow":
				b.WriteString(strings.Repeat(string(canon), 5))
			case "long":
				b.WriteString(strings.Repeat(string(canon), 4))
			default:
				b.WriteString(string(canon))
			}
		case 'd':
			b.WriteString(strings.Repeat("d", dtfNumWidth(w, tk.n)))
		default: // m, s and anything else keep the pattern's width
			b.WriteString(strings.Repeat(string(tk.ch), tk.n))
		}
	}
	return b.String()
}

func dtfNameWidthRun(ch byte, w string, numeric int) string {
	switch w {
	case "narrow":
		return strings.Repeat(string(ch), 5)
	case "long":
		return strings.Repeat(string(ch), 4)
	case "short":
		return strings.Repeat(string(ch), 3)
	}
	return strings.Repeat(string(ch), numeric)
}

func dtfNumWidth(w string, patternWidth int) int {
	switch w {
	case "2-digit":
		return 2
	case "numeric":
		return 1
	}
	if patternWidth > 2 {
		return 2
	}
	return patternWidth
}

// dtfHourChar is the pattern character of an hour cycle (UTS 35): h11 'K', h12 'h', h23 'H', h24 'k'.
func dtfHourChar(hc string) string {
	switch hc {
	case "h11":
		return "K"
	case "h23":
		return "H"
	case "h24":
		return "k"
	}
	return "h"
}

// dtfQuoteLiteral re-quotes literal text for embedding in a pattern.
func dtfQuoteLiteral(s string) string {
	needs := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '\'' {
			needs = true
			break
		}
	}
	if !needs {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// ── pattern tokenizing ───────────────────────────────────────────────────────────────

type dtfToken struct {
	lit string // literal text (ch == 0)
	ch  byte   // field character
	n   int    // field run length
}

// dtfTokenize splits a CLDR pattern into field runs and literal runs. Quoting per UTS 35: '…' is
// literal text, ” a literal apostrophe.
func dtfTokenize(pat string) []dtfToken {
	var toks []dtfToken
	var lit strings.Builder
	flushLit := func() {
		if lit.Len() > 0 {
			toks = append(toks, dtfToken{lit: lit.String()})
			lit.Reset()
		}
	}
	for i := 0; i < len(pat); {
		c := pat[i]
		if c == '\'' {
			if i+1 < len(pat) && pat[i+1] == '\'' {
				lit.WriteByte('\'')
				i += 2
				continue
			}
			j := i + 1
			for j < len(pat) && pat[j] != '\'' {
				j++
			}
			lit.WriteString(pat[i+1 : j])
			i = j + 1
			continue
		}
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			flushLit()
			j := i
			for j < len(pat) && pat[j] == c {
				j++
			}
			toks = append(toks, dtfToken{ch: c, n: j - i})
			i = j
			continue
		}
		lit.WriteByte(c)
		i++
	}
	flushLit()
	return toks
}

// dtfFilterPattern is AdjustDateTimeStyleFormat's core: drop every field token `allowed` refuses,
// together with the literal run that attaches it to the rest of the pattern — the one BEFORE it, or
// the one AFTER it when the dropped field leads the pattern ("EEEE, MMMM d" minus the weekday must
// shed the ", ", not keep it as a dangling prefix).
func dtfFilterPattern(pat string, allowed func(canon byte) bool) string {
	toks := dtfTokenize(pat)
	keep := make([]bool, len(toks))
	for i, tk := range toks {
		if tk.ch == 0 {
			keep[i] = true
			continue
		}
		canon := tk.ch
		switch tk.ch {
		case 'H', 'K', 'k', 'j':
			canon = 'h'
		case 'L':
			canon = 'M'
		case 'c', 'e':
			canon = 'E'
		case 'b', 'a':
			canon = 'B'
		}
		keep[i] = allowed(canon)
		if !keep[i] {
			if i > 0 && toks[i-1].ch == 0 {
				keep[i-1] = false
			} else if i+1 < len(toks) && toks[i+1].ch == 0 {
				keep[i+1] = false
			}
		}
	}
	var b strings.Builder
	for i, tk := range toks {
		if !keep[i] {
			continue
		}
		if tk.ch == 0 {
			b.WriteString(dtfQuoteLiteral(tk.lit))
		} else {
			b.WriteString(strings.Repeat(string(tk.ch), tk.n))
		}
	}
	return strings.TrimSpace(b.String())
}

// ── field computation (calendar-aware) ───────────────────────────────────────────────

// dtfDateFields is everything the token renderer needs about the moment being formatted, in the
// formatter calendar's own field space.
type dtfDateFields struct {
	eraIdx                   string // CLDR era index ("0", "1", "236", …); "" = era-less calendar
	eraCode                  string // the engine's era code — the unlocalized last resort
	year                     int    // era year (what pattern 'y' shows)
	month, day               int
	monthCode                string // the calendar's month code ("M05L"), which a leap-month calendar's ordinal does not give
	weekday                  int    // 0 = Sunday
	hour, minute, second, ms int
	t                        time.Time
}

// dtfComputeFields maps the zone-adjusted time into the formatter calendar's field space using the
// SAME calendar implementations Temporal uses — one arithmetic, not two.
func dtfComputeFields(t time.Time, calendarID string) dtfDateFields {
	f := dtfDateFields{
		weekday: int(t.Weekday()),
		hour:    t.Hour(), minute: t.Minute(), second: t.Second(), ms: t.Nanosecond() / 1_000_000,
		t: t,
	}
	iso := isoDate{t.Year(), int(t.Month()), t.Day()}
	id, ok := canonicalCalendarID(calendarID)
	if !ok {
		id = value.CalISO8601
	}
	c := calendarOf(id)
	cd := c.toCal(iso)
	f.month, f.day, f.monthCode = cd.month, cd.day, c.calMonthCode(cd.year, cd.month)
	if code, eraYear, hasEra := c.eraOf(cd); hasEra {
		f.eraCode, f.year = code, eraYear
		f.eraIdx = dtfCLDREraIndex(c.id, code)
	} else {
		f.year = cd.year
	}
	return f
}

// dtfCLDREraIndex maps an engine era code to the CLDR era index its display names are keyed by. The
// japanese modern eras map to CLDR's 232-236; the engine folds pre-Meiji japanese years to ce/bce,
// which render with the GREGORIAN era names (CLDR's own 0-231 historic japanese eras are not
// modelled by the engine's calendar). The mapping is calendar-aware because "am" is three different
// eras: hebrew Anno Mundi (CLDR 0), but ethiopic/coptic's LATER era (CLDR 1, after Amete Alem /
// after Diocletian).
func dtfCLDREraIndex(calendarID, code string) string {
	switch code {
	case "bce", "bc", "broc":
		return "0"
	case "ce", "ad", "roc":
		return "1"
	case "meiji":
		return "232"
	case "taisho":
		return "233"
	case "showa":
		return "234"
	case "heisei":
		return "235"
	case "reiwa":
		return "236"
	case "am":
		if calendarID == "ethiopic" || calendarID == "coptic" {
			return "1"
		}
		return "0" // hebrew Anno Mundi
	case "ah", "aa", "be", "ap", "shaka": // the single-era calendars
		return "0"
	}
	// bh (islamic before-Hijra) and anything else CLDR has no name for: the era CODE renders instead,
	// which keeps distinct eras distinct — mapping bh onto index 0 would spell it "Anno Hegirae".
	return ""
}

// ── rendering ────────────────────────────────────────────────────────────────────────

// dtfRenderPattern renders a concrete pattern into parts. calendarID picks the month/era name
// tables; a non-gregorian month whose name table was not emitted renders numerically rather than
// borrowing gregorian names that would be wrong.
func (vm *VM) dtfRenderPattern(pat string, data *dtfCLDRLocale, calendarID string, f dtfDateFields, ref uint32) []dtfPart {
	var parts []dtfPart
	calData := data.cals[dtfCLDRCalKey(calendarID)]
	widthIdx := func(n int) int { // run length → name-table index: 4 → wide(0), 5 → narrow(2), else abbr(1)
		switch {
		case n >= 5:
			return 2
		case n == 4:
			return 0
		}
		return 1
	}
	pad := func(v, n int) string {
		s := strconv.Itoa(v)
		for len(s) < n {
			s = "0" + s
		}
		return s
	}
	for _, tk := range dtfTokenize(pat) {
		if tk.ch == 0 {
			parts = append(parts, dtfPart{"literal", tk.lit})
			continue
		}
		switch tk.ch {
		case 'G':
			if f.eraCode == "" {
				continue // an era-less calendar (chinese/dangi/iso without eras): no era part at all
			}
			wi := widthIdx(tk.n)
			name := ""
			if calData != nil {
				if names, ok := calData.eras[f.eraIdx]; ok {
					name = names[wi]
				}
			}
			if name == "" && (f.eraIdx == "0" || f.eraIdx == "1") {
				if i, _ := strconv.Atoi(f.eraIdx); i < len(data.eras[wi]) {
					name = data.eras[wi][i]
				}
			}
			if name == "" {
				name = f.eraCode
			}
			parts = append(parts, dtfPart{"era", name})
		case 'y', 'r':
			// A lunisolar year is not a count from an epoch: what chinese/dangi carry in the year
			// field IS the related Gregorian year (Temporal defines their `year` that way), so both
			// the calendar's own year field and CLDR's explicit related-year field r show the same
			// number — and both are honestly typed "relatedYear", never "year".
			typ := "year"
			if dtfLunisolarCalendar(calendarID) || tk.ch == 'r' {
				typ = "relatedYear"
			}
			if tk.ch == 'y' && tk.n == 2 {
				parts = append(parts, dtfPart{typ, pad(((f.year%100)+100)%100, 2)})
			} else {
				parts = append(parts, dtfPart{typ, pad(f.year, tk.n)})
			}
		case 'U':
			if name := dtfCyclicYearName(vm.slotStr(ref, dtfLocale, "und"), calendarID, widthIdx(tk.n), f.year); name != "" {
				parts = append(parts, dtfPart{"yearName", name})
			}
		case 'M', 'L':
			// A leap-month calendar's month is identified by its CODE, not by its position in the
			// year: the chinese leap month M05L sits at ordinal 6 and pushes M11 to ordinal 12.
			num, leapMonth := dtfCLDRMonthSlot(calendarID, f.month, f.monthCode)
			width := tk.n
			if calendarID == "hebrew" && width <= 2 {
				// CLDR-15510: the hebrew month is never written as a number — a bare "6" cannot say
				// whether it means Adar or Adar I. CLDR's own hebrew patterns spell even the short
				// date with MMM; a numeric request answers with the abbreviated name, as ICU does.
				width = 3
			}
			if width <= 2 {
				val := pad(num, width)
				if leapMonth {
					val = dtfLeapMonthName(vm.slotStr(ref, dtfLocale, "und"), calendarID, 0, val)
				}
				parts = append(parts, dtfPart{"month", val})
				break
			}
			wi := widthIdx(width)
			name := ""
			switch {
			case calData != nil && calData.months[wi] != nil:
				if num >= 1 && num <= len(calData.months[wi]) {
					name = calData.months[wi][num-1]
				}
			case calData == nil || calData.months[0] == nil && calData.months[1] == nil && calData.months[2] == nil:
				// gregorian months, or a calendar that inherits them wholesale (buddhist/japanese/roc).
				// A calendar with SOME own month names but not this width (a trimmed numeric narrow set)
				// falls through to the numeric spelling — gregorian names would be the wrong calendar's.
				if f.month >= 1 && f.month <= len(data.months[wi]) {
					name = data.months[wi][f.month-1]
				}
			}
			if name == "" {
				name = strconv.Itoa(num)
			}
			if leapMonth {
				name = dtfLeapMonthName(vm.slotStr(ref, dtfLocale, "und"), calendarID, wi+1, name)
			}
			parts = append(parts, dtfPart{"month", name})
		case 'd':
			parts = append(parts, dtfPart{"day", pad(f.day, tk.n)})
		case 'E', 'c', 'e':
			wi := widthIdx(tk.n)
			name := ""
			if f.weekday >= 0 && f.weekday < 7 && data.days[wi] != nil {
				name = data.days[wi][f.weekday]
			}
			parts = append(parts, dtfPart{"weekday", name})
		case 'a', 'b', 'B':
			wi := widthIdx(tk.n)
			parts = append(parts, dtfPart{"dayPeriod", vm.dtfDayPeriodName(data, tk.ch, wi, f, ref)})
		case 'h':
			parts = append(parts, dtfPart{"hour", pad(dtfCycleHour(f.hour, "h12"), tk.n)})
		case 'K':
			parts = append(parts, dtfPart{"hour", pad(dtfCycleHour(f.hour, "h11"), tk.n)})
		case 'H':
			parts = append(parts, dtfPart{"hour", pad(f.hour, tk.n)})
		case 'k':
			parts = append(parts, dtfPart{"hour", pad(dtfCycleHour(f.hour, "h24"), tk.n)})
		case 'm':
			parts = append(parts, dtfPart{"minute", pad(f.minute, tk.n)})
		case 's':
			parts = append(parts, dtfPart{"second", pad(f.second, tk.n)})
		case 'S':
			frac := pad(f.ms, 3)
			for len(frac) < tk.n {
				frac += "0"
			}
			parts = append(parts, dtfPart{"fractionalSecond", frac[:tk.n]})
		case 'z', 'v', 'O', 'Z':
			parts = append(parts, dtfPart{"timeZoneName",
				vm.dtfZoneDisplayName(data, vm.slotStr(ref, dtfTimeZone, "UTC"), f.t,
					tk.n >= 4, tk.ch == 'v', tk.ch == 'O' || tk.ch == 'Z')})
		default:
			// an unmodelled field (w, Q, …): render nothing rather than something wrong
		}
	}
	return parts
}

// dtfLunisolarCalendar reports whether the calendar's year field is a related Gregorian year rather
// than a count of its own (see the 'y'/'r' case in dtfRenderPattern).
func dtfLunisolarCalendar(id string) bool { return id == "chinese" || id == "dangi" }

// dtfCLDRMonthSlot maps a date's month ordinal to the slot CLDR keys its month names by, and reports
// whether the leap-month pattern applies. The two differ only for the leap-month calendars, where the
// ordinal shifts with the year and the CODE does not:
//   - chinese/dangi key their twelve names by the code's number and spell a leap month through
//     monthPatterns ("{0}bis", "闰{0}"), so M05 and M05L share a slot and differ by the wrapper;
//   - hebrew keys thirteen names by the LEAP-year position (6 Adar I, 7 Adar), which is where the
//     code sits — a common year's ordinal 6 is M06 (Adar) and must not read slot 6 (Adar I).
//
// Every other calendar's ordinal is its code's number, so it maps to itself.
func dtfCLDRMonthSlot(calendarID string, ordinal int, monthCode string) (int, bool) {
	n, leap, ok := parseCalMonthCode(monthCode)
	if !ok {
		return ordinal, false
	}
	switch {
	case dtfLunisolarCalendar(calendarID):
		return n, leap
	case calendarID == "hebrew":
		switch {
		case leap: // M05L
			return 6, false
		case n >= 6:
			return n + 1, false
		}
		return n, false
	}
	return ordinal, false
}

// dtfLeapMonthName wraps a chinese/dangi month in the locale's leap-month pattern ("{0}bis" in en,
// "闰{0}" in zh). idx selects the pattern width: 0 numeric, then wide/abbr/narrow. An absent pattern
// leaves the month as it is rather than inventing a marker.
func dtfLeapMonthName(locale, calendarID string, idx int, month string) string {
	pat := ""
	dtfCalChain(locale, dtfCLDRCalKey(calendarID), func(c *dtfCLDRCal) bool {
		pat = c.leapPat[idx]
		return pat != ""
	})
	if pat == "" {
		return month
	}
	return strings.ReplaceAll(pat, "{0}", month)
}

// dtfCLDRCalKey maps a resolved calendar id to the generated per-calendar data key: the islamic
// tabular variants inherit "islamic"'s names, ethioaa ethiopic's; gregory/iso8601 use the top-level
// gregorian tables.
func dtfCLDRCalKey(id string) string {
	switch id {
	case "islamic-civil", "islamic-tbla", "islamic-umalqura", "islamic-rgsa", "islamic":
		return "islamic"
	case "ethioaa":
		return "ethiopic"
	case "gregory", "iso8601":
		return ""
	}
	return id
}

// dtfDayPeriodName resolves a day-period field. 'a' is plain am/pm. 'b' adds noon/midnight at the
// exact instants. 'B' is the flexible form driven by the locale's day-period RULES, with one
// deliberate deviation the corpus pins (dayPeriod-long-en.js): midnight is NEVER produced — 00:00
// answers with its covering range ("in the morning" for en) — while exact noon still answers "noon".
// A language without rules falls back to am/pm.
func (vm *VM) dtfDayPeriodName(data *dtfCLDRLocale, ch byte, wi int, f dtfDateFields, ref uint32) string {
	names := data.dayPeriods[wi]
	pick := func(key, fallback string) string {
		if v, ok := names[key]; ok && v != "" {
			return v
		}
		return fallback
	}
	ampm := func() string {
		if f.hour < 12 {
			return pick("am", "AM")
		}
		return pick("pm", "PM")
	}
	if ch == 'a' {
		return ampm()
	}
	exact := f.minute == 0 && f.second == 0 && f.ms == 0
	if ch == 'b' {
		if exact && f.hour == 12 {
			return pick("noon", ampm())
		}
		if exact && f.hour == 0 {
			return pick("midnight", ampm())
		}
		return ampm()
	}
	lang := vm.slotStr(ref, dtfLocale, "en")
	if i := strings.IndexByte(lang, '-'); i >= 0 {
		lang = lang[:i]
	}
	rules, ok := cldrDayPeriodRules()[lang]
	if !ok {
		return ampm()
	}
	if exact && f.hour == 12 {
		if _, hasRule := rules["noon"]; hasRule {
			if v, has := names["noon"]; has && v != "" {
				return v
			}
		}
	}
	minute := f.hour*60 + f.minute
	for name, span := range rules {
		if name == "noon" || name == "midnight" {
			continue
		}
		from, before := span[0], span[1]
		in := minute >= from && minute < before
		if from > before { // wraps midnight
			in = minute >= from || minute < before
		}
		if in {
			if v, has := names[name]; has && v != "" {
				return v
			}
		}
	}
	return ampm()
}

// cldrMzSpan is one interval over which a zone used a metazone; from/to are UTC seconds and 0 means
// unbounded on that side. gen/cldrdates emits the table (cldrZoneMetazone).
type cldrMzSpan struct {
	mz       int
	from, to int64
}

// cldrZoneAlias resolves a PRIMARY identifier to the spelling CLDR files it under: metaZones.json is
// keyed by CLDR's canonical id, which for a renamed zone is the OLD IANA name (Asia/Calcutta, not
// Asia/Kolkata). Built once from ianaTZPrimary.
var cldrZoneAlias = sync.OnceValue(func() map[string]string {
	m := make(map[string]string)
	for alias, primary := range ianaTZPrimary() {
		if _, ok := cldrZoneMetazone()[alias]; ok {
			if _, ok := cldrZoneMetazone()[primary]; !ok {
				m[primary] = alias
			}
		}
	}
	return m
})

// dtfZoneMetazone returns the metazone index zone was in at t (a zone may change metazone over time).
func dtfZoneMetazone(zone string, t time.Time) (int, bool) {
	spans, ok := cldrZoneMetazone()[zone]
	if !ok {
		if alias, has := cldrZoneAlias()[zone]; has {
			spans, ok = cldrZoneMetazone()[alias]
		}
	}
	if !ok {
		return 0, false
	}
	sec := t.Unix()
	for _, s := range spans {
		if (s.from == 0 || sec >= s.from) && (s.to == 0 || sec < s.to) {
			return s.mz, true
		}
	}
	return 0, false
}

// dtfDSTCheckWindow is UTS 35 Type Fallback's "184 day +/- interval around the exact formatted
// time". 184 is the smallest number of days that is both at least six months and more than half a
// Gregorian year, so a zone with any daylight season at all has some of it inside the window.
const dtfDSTCheckWindow = 184 * 24 * time.Hour

// dtfZoneObservesDST reports whether the zone t carries is on a daylight offset at t, or moves onto
// one within ±184 days of it. It walks real transitions rather than sampling, so a short daylight
// season cannot slip between probes.
func dtfZoneObservesDST(t time.Time) bool {
	if t.IsDST() {
		return true
	}
	lo, hi := t.Add(-dtfDSTCheckWindow), t.Add(dtfDSTCheckWindow)
	for u := t; ; {
		_, end := u.ZoneBounds()
		if end.IsZero() || !end.Before(hi) {
			break
		}
		u = end
		if u.IsDST() {
			return true
		}
	}
	for u := t; ; {
		start, _ := u.ZoneBounds()
		if start.IsZero() || !start.After(lo) {
			break
		}
		u = start.Add(-time.Nanosecond)
		if u.IsDST() {
			return true
		}
	}
	return false
}

// dtfPickZoneName reads one of the six name forms — [longStd, longDlt, longGen, shortStd, shortDlt,
// shortGen] — for the requested width and the instant's DST state, falling back to the standard form
// when the daylight one is absent. "" means this table has nothing usable and the caller falls on.
//
// A GENERIC request ("v"/"vvvv") prefers the STANDARD form for a zone that observes no daylight time in
// the ±184-day window (UTS 35 Type Fallback): America/Phoenix is "Mountain Standard Time" though its
// metazone publishes a generic name, which America/Denver still gets.
func dtfPickZoneName(names [6]string, t time.Time, long, generic bool) string {
	base := 3 // short: [shortStd, shortDlt, shortGen]
	if long {
		base = 0
	}
	if generic {
		if names[base] != "" && !dtfZoneObservesDST(t) {
			return names[base]
		}
		if names[base+2] != "" {
			return names[base+2]
		}
	}
	idx := base
	if t.IsDST() {
		idx = base + 1
	}
	if names[idx] != "" {
		return names[idx]
	}
	return names[base]
}

// dtfZoneDisplayName is the CLDR time-zone name fallback chain: the per-zone override names
// (Etc/UTC's "UTC"/"Coordinated Universal Time", Europe/London's "British Summer Time", …), then the
// zone's METAZONE names for the formatted instant ("Central European Standard Time" for every zone
// in Europe_Central), then the localized-GMT offset format built from the locale's own
// hourFormat/gmtFormat/gmtZeroFormat. A zone in no metazone, or a locale that never translated the
// one it is in, still renders as "GMT+1" rather than a wrong name.
func (vm *VM) dtfZoneDisplayName(data *dtfCLDRLocale, id string, t time.Time, long, generic, offsetOnly bool) string {
	if !offsetOnly {
		zone := primaryTimeZone(id)
		if zone == "UTC" {
			zone = "Etc/UTC"
		}
		if names, ok := data.zoneNames[zone]; ok {
			if s := dtfPickZoneName(names, t, long, generic); s != "" {
				return s
			}
		}
		if mz, ok := dtfZoneMetazone(zone, t); ok {
			if names, ok := data.mzNames[mz]; ok {
				if s := dtfPickZoneName(names, t, long, generic); s != "" {
					return s
				}
			}
		}
	}
	_, off := t.Zone()
	if off == 0 {
		return data.gmtZero
	}
	pats := strings.SplitN(data.hourFormat, ";", 2)
	pat := pats[0]
	if off < 0 && len(pats) == 2 {
		pat = pats[1]
	}
	a := off
	if a < 0 {
		a = -a
	}
	h, m := a/3600, (a%3600)/60
	var b strings.Builder
	i := 0
	for i < len(pat) {
		c := pat[i]
		j := i
		for j < len(pat) && pat[j] == c {
			j++
		}
		switch c {
		case 'H', 'h':
			// The SHORT localized-GMT form uses minimal hour digits (UTS 35: "GMT+1"); only the long form pads.
			if long {
				b.WriteString(pad2(h))
			} else {
				b.WriteString(strconv.Itoa(h))
			}
		case 'm':
			if long || m != 0 {
				b.WriteString(pad2(m))
			} else if s := b.String(); len(s) > 0 && (s[len(s)-1] == ':' || s[len(s)-1] == '.') {
				// the short form drops the zero minutes AND their separator
				b.Reset()
				b.WriteString(s[:len(s)-1])
			}
		default:
			b.WriteString(pat[i:j])
		}
		i = j
	}
	return strings.ReplaceAll(data.gmtFormat, "{0}", b.String())
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// ── range patterns (formatRange / formatRangeToParts) ────────────────────────────────

// dtfPartitionRange is PartitionDateTimeRangePattern's rendering: a pair that formats identically
// collapses to a single date with every part "shared"; otherwise the locale's intervalFormats
// pattern for (this skeleton, the greatest differing field) renders the collapsed range
// ("Jan 3 – 5, 2019"); and when CLDR has no interval pattern for the combination, the
// intervalFormatFallback shape "{0} – {1}" applies — the full start parts, the shared separator, the
// full end parts. Interval patterns are matched for the component path only; a style-based formatter
// uses the fallback, whose separator is the same shared literal.
func (vm *VM) dtfPartitionRange(ref uint32, ta, tb float64, kind dtfFormatKind) ([]dtfPart, []string) {
	pa, pb := vm.dtfPartition(ref, ta, kind), vm.dtfPartition(ref, tb, kind)
	concat := func(ps []dtfPart) string {
		var b strings.Builder
		for _, p := range ps {
			b.WriteString(p.val)
		}
		return b.String()
	}
	if concat(pa) == concat(pb) {
		return pa, dtfSameSources(len(pa), "shared")
	}
	if parts, sources, ok := vm.dtfIntervalParts(ref, ta, tb, kind); ok {
		return parts, sources
	}
	// intervalFormatFallback, e.g. "{0} – {1}": the separator between the halves is the locale's own
	// (en uses THIN SPACE – THIN SPACE), so the fallback and the interval paths agree on the shared
	// literal a caller can observe.
	sep := " – "
	fb := dtfLocaleData(vm.slotStr(ref, dtfLocale, "und")).intervalFallback
	if i, j := strings.Index(fb, "{0}"), strings.Index(fb, "{1}"); i >= 0 && j > i {
		sep = fb[i+3 : j]
	}
	parts := make([]dtfPart, 0, len(pa)+len(pb)+1)
	sources := make([]string, 0, len(pa)+len(pb)+1)
	for _, p := range pa {
		parts, sources = append(parts, p), append(sources, "startRange")
	}
	parts, sources = append(parts, dtfPart{"literal", sep}), append(sources, "shared")
	for _, p := range pb {
		parts, sources = append(parts, p), append(sources, "endRange")
	}
	return parts, sources
}

// dtfIntervalParts renders a range through the locale's intervalFormats: pick the interval pattern
// for (the formatter's field set, the greatest differing calendar field), split it at the point the
// fields REPEAT — the first half formats the start, the second the end, and the literal between them
// is the range's shared separator.
func (vm *VM) dtfIntervalParts(ref uint32, ta, tb float64, kind dtfFormatKind) ([]dtfPart, []string, bool) {
	if _, ds := vm.getSlot(ref, dtfDateStyle); ds {
		return nil, nil, false
	}
	if _, ts := vm.getSlot(ref, dtfTimeStyle); ts {
		return nil, nil, false
	}
	locale := vm.slotStr(ref, dtfLocale, "und")
	calID := vm.slotStr(ref, dtfCalendar, "gregory")
	data := dtfCalendarView(locale, dtfLocaleData(locale), calID)
	hc := vm.slotStr(ref, dtfHourCycle, "h23")
	fields := vm.dtfKindFields(ref, kind)
	if _, hasTZ := fields[dtfTZName]; hasTZ {
		return nil, nil, false // interval patterns carry no zone field; the fallback keeps the name
	}
	sk := dtfSkeletonFields(fields)
	if len(sk) == 0 {
		return nil, nil, false
	}
	loc := time.UTC
	if !kind.isPlain() {
		if l, err := dtfLoadZone(vm.slotStr(ref, dtfTimeZone, "UTC")); err == nil {
			loc = l
		}
	}
	fa := dtfComputeFields(time.UnixMilli(int64(ta)).In(loc), calID)
	fb := dtfComputeFields(time.UnixMilli(int64(tb)).In(loc), calID)
	diff := dtfGreatestDiff(fa, fb, hc)
	if diff == 0 {
		return nil, nil, false
	}
	if parts, sources, ok := vm.dtfIntervalForSet(data, ref, calID, hc, sk, fa, fb, diff); ok {
		return parts, sources, true
	}
	// No interval pattern covers the whole field set. When the difference sits in the TIME half and
	// the formatter shows both halves, the DATE half is equal by construction and hoists out as
	// shared — "8/4/2021, 12:30:45 AM – 11:30:45 PM" — with the time half ranged by its own interval
	// pattern, or by the fallback separator when (as for h:mm:ss) CLDR has none.
	isTime := diff == 'a' || diff == 'h' || diff == 'm' || diff == 's'
	var dateF, timeF []dtfField
	for _, f := range sk {
		if f.ch == 'B' || f.ch == 'h' || f.ch == 'm' || f.ch == 's' {
			timeF = append(timeF, f)
		} else {
			dateF = append(dateF, f)
		}
	}
	if !isTime || len(dateF) == 0 || len(timeF) == 0 {
		return nil, nil, false
	}
	twelve := hc == "h11" || hc == "h12"
	datePat := dtfMatchSkeleton(data.avail, dateF, twelve)
	if datePat == "" {
		datePat = dtfBuildFallbackPattern(dateF)
	}
	dateParts := vm.dtfRenderPattern(dtfAdjustPattern(datePat, dateF, hc), data, calID, fa, ref)
	glue := data.glue[3]
	gi, gj := strings.Index(glue, "{1}"), strings.Index(glue, "{0}")
	if gi < 0 || gj < gi {
		return nil, nil, false // a {0}-before-{1} glue would need reordering nothing here exercises
	}
	glueLit := glue[gi+3 : gj]
	var parts []dtfPart
	var sources []string
	for _, p := range dateParts {
		parts, sources = append(parts, p), append(sources, "shared")
	}
	parts, sources = append(parts, dtfPart{"literal", glueLit}), append(sources, "shared")
	if tp, ts, ok := vm.dtfIntervalForSet(data, ref, calID, hc, timeF, fa, fb, diff); ok {
		parts, sources = append(parts, tp...), append(sources, ts...)
	} else {
		timePat := dtfMatchSkeleton(data.avail, timeF, twelve)
		if timePat == "" {
			timePat = dtfBuildFallbackPattern(timeF)
		}
		timePat = dtfAdjustPattern(timePat, timeF, hc)
		for _, p := range vm.dtfRenderPattern(timePat, data, calID, fa, ref) {
			parts, sources = append(parts, p), append(sources, "startRange")
		}
		parts, sources = append(parts, dtfPart{"literal", dtfIntervalSep(data)}), append(sources, "shared")
		for _, p := range vm.dtfRenderPattern(timePat, data, calID, fb, ref) {
			parts, sources = append(parts, p), append(sources, "endRange")
		}
	}
	if nu := vm.slotStr(ref, dtfNumbering, "latn"); nu != "latn" {
		for i := range parts {
			parts[i].val = localizeDigits(parts[i].val, nu)
		}
	}
	return parts, sources, true
}

// dtfIntervalSep is intervalFormatFallback's separator — the text between its {0} and {1}.
func dtfIntervalSep(data *dtfCLDRLocale) string {
	fb := data.intervalFallback
	if i, j := strings.Index(fb, "{0}"), strings.Index(fb, "{1}"); i >= 0 && j > i {
		return fb[i+3 : j]
	}
	return " – "
}

// dtfIntervalForSet matches ONE interval pattern for exactly this field set + difference and renders
// it with per-part source attribution.
func (vm *VM) dtfIntervalForSet(data *dtfCLDRLocale, ref uint32, calID, hc string, sk []dtfField, fa, fb dtfDateFields, diff byte) ([]dtfPart, []string, bool) {
	// Find the interval set whose skeleton has exactly our field set — width classes included, so a
	// numeric y/M/d request selects "yMd" ("M/d/y – M/d/y", which repeats fully) rather than
	// "yMMMd" ("MMM d – d, y", which collapses); the LITERALS differ between the two, not just the
	// field widths.
	twelve := hc == "h11" || hc == "h12"
	want := dtfFieldsToSet(sk)
	nameWidth := map[byte]bool{}
	for _, f := range sk {
		nameWidth[f.ch] = f.width == "long" || f.width == "short" || f.width == "narrow"
	}
	bestKey, bestScore := "", -1
	for key := range data.intervals {
		score, ok := dtfSkeletonScore(key, want, nameWidth, twelve)
		if !ok {
			continue
		}
		if score > bestScore || (score == bestScore && key < bestKey) {
			bestKey, bestScore = key, score
		}
	}
	if bestKey == "" {
		return nil, nil, false
	}
	entry := data.intervals[bestKey]
	pat := entry[string(diff)]
	if pat == "" && diff == 'h' { // the hour field key follows the skeleton's cycle spelling
		pat = entry["H"]
	}
	if pat == "" && diff == 'a' {
		pat = entry["B"]
	}
	if pat == "" {
		return nil, nil, false
	}
	pat = dtfAdjustPattern(pat, sk, hc)
	// Source attribution (matching ICU's span fields, which the corpus pins part by part): a field
	// occurring TWICE is the collapsed pair — first occurrence startRange, second endRange; a field
	// occurring once renders identically for both endpoints (everything above the greatest difference
	// is equal by construction) and is "shared". A literal takes its neighbours' source when they
	// agree, else "shared" — which is what makes the " – " between the halves, and the ", 2019" tail
	// after them, shared.
	toks := dtfTokenize(pat)
	occurrences := map[byte]int{}
	for _, tk := range toks {
		if tk.ch != 0 {
			occurrences[dtfCanonField(tk.ch)]++
		}
	}
	sourcesByTok := make([]string, len(toks))
	renderWith := make([]*dtfDateFields, len(toks))
	seen := map[byte]bool{}
	sawRepeat := false
	for i, tk := range toks {
		if tk.ch == 0 {
			continue
		}
		canon := dtfCanonField(tk.ch)
		switch {
		case occurrences[canon] < 2:
			sourcesByTok[i], renderWith[i] = "shared", &fa
		case seen[canon]:
			sourcesByTok[i], renderWith[i] = "endRange", &fb
			sawRepeat = true
		default:
			sourcesByTok[i], renderWith[i] = "startRange", &fa
			seen[canon] = true
		}
	}
	if !sawRepeat {
		return nil, nil, false // no collapsed pair — not an interval pattern we can attribute
	}
	prevFieldSource := func(i int) string {
		for j := i - 1; j >= 0; j-- {
			if toks[j].ch != 0 {
				return sourcesByTok[j]
			}
		}
		return ""
	}
	nextFieldSource := func(i int) string {
		for j := i + 1; j < len(toks); j++ {
			if toks[j].ch != 0 {
				return sourcesByTok[j]
			}
		}
		return ""
	}
	var parts []dtfPart
	var sources []string
	for i, tk := range toks {
		if tk.ch == 0 {
			src, next := prevFieldSource(i), nextFieldSource(i)
			switch {
			case src == "":
				src = next
			case next != "" && next != src:
				src = "shared"
			}
			if src == "" {
				src = "shared"
			}
			parts, sources = append(parts, dtfPart{"literal", tk.lit}), append(sources, src)
			continue
		}
		serialized := strings.Repeat(string(tk.ch), tk.n)
		rendered := vm.dtfRenderPattern(serialized, data, calID, *renderWith[i], ref)
		for _, p := range rendered {
			parts, sources = append(parts, p), append(sources, sourcesByTok[i])
		}
	}
	if nu := vm.slotStr(ref, dtfNumbering, "latn"); nu != "latn" {
		for i := range parts {
			parts[i].val = localizeDigits(parts[i].val, nu)
		}
	}
	return parts, sources, true
}

func dtfCanonField(ch byte) byte {
	switch ch {
	case 'H', 'K', 'k':
		return 'h'
	case 'L':
		return 'M'
	case 'c', 'e':
		return 'E'
	case 'b', 'B':
		return 'a'
	}
	return ch
}

// dtfGreatestDiff is the spec's greatest-difference walk (era, year, month, day, am/pm, hour,
// minute, second — in that order): the first calendar field on which the two moments differ. 0 means
// no difference at or above seconds (the caller falls back; sub-second differences have no interval
// patterns).
func dtfGreatestDiff(fa, fb dtfDateFields, hc string) byte {
	switch {
	case fa.eraIdx != fb.eraIdx || fa.eraCode != fb.eraCode:
		return 'G'
	case fa.year != fb.year:
		return 'y'
	case fa.month != fb.month:
		return 'M'
	case fa.day != fb.day:
		return 'd'
	case (fa.hour < 12) != (fb.hour < 12) && (hc == "h11" || hc == "h12"):
		return 'a'
	case fa.hour != fb.hour:
		return 'h'
	case fa.minute != fb.minute:
		return 'm'
	case fa.second != fb.second:
		return 's'
	}
	return 0
}
