package runtime

import (
	"strconv"
	"strings"
	"time"

	"github.com/samyfodil/warp/internal/value"
)

// Pattern selection and rendering for Intl.DateTimeFormat — the [[LocaleData]].[[formats]] and
// [[styles]] halves of the spec, over ICU's resource bundles (intl_icu_res.go).
//
// BestFitFormatMatcher is V8's: the resolved components become the skeleton V8 builds, which ICU's
// DateTimePatternGenerator (ported in intl_dtpg.go) turns into a pattern; dateStyle/timeStyle use the
// locale's dateFormats/timeFormats patterns, glued by dateTimeFormats. formatRange is ICU's
// DateIntervalFormat (intl_dtf_interval.go). The pattern is rendered token by token here.

// dtfSymbols is one locale's names and style patterns in one calendar, ICU's DateFormatSymbols and
// DateTimePatterns.
type dtfSymbols struct {
	months           [3][]string          // wide, abbreviated, narrow (format context)
	days             [3][]string          // Sunday-first
	monthsSA, daysSA [3][]string          // stand-alone context (L, c)
	amPm             [3][]string          // AmPmMarkers: wide, abbreviated, narrow
	dayPeriods       [3]map[string]string // noon, morning1, … per width (format context)
	eras             [3][]string          // per width, indexed by era number
	dateFmt          [4]string            // full, long, medium, short
	timeFmt          [4]string
	dateOvr, timeOvr [4]string // a style pattern's numbering override ("hanidec", "d=hanidays")
	glue             [4]string
	atTime           [4]string // full…short: the "at" glue ("{1} 'at' {0}")
	leapPats         [7]string // leap-month patterns: format, stand-alone (wide, abbr, narrow), numeric
	cyclicYears      []string  // the 60 cyclic year names (abbreviated, which is all ICU reads)
}

// dtfCalendarView returns the locale's names and patterns in the calendar as ICU's DateFormatSymbols
// and SimpleDateFormat read them from its resource bundles: each the calendar's resource, else
// gregorian's. The pattern tables the generator and the interval formatter read (availableFormats,
// appendItems, intervalFormats) are not part of it; dtpgBuild and dtfBuildIntervalInfo read those
// level by level, as ICU does.
func dtfCalendarView(locale, calendarID string) *dtfSymbols {
	typ := icuCalendarType(calendarID)
	return dtfCalViewCache.get(locale+"\x00"+typ, func() *dtfSymbols {
		var v dtfSymbols
		valid := icuOpen(locale)
		res := func(path ...string) *icuRes { return icuCalendarRes(valid, typ, path...) }
		for w, width := range [3]string{"wide", "abbreviated", "narrow"} {
			v.months[w] = res("monthNames", "format", width).strs()
			v.monthsSA[w] = res("monthNames", "stand-alone", width).strs()
			v.days[w] = res("dayNames", "format", width).strs()
			v.daysSA[w] = res("dayNames", "stand-alone", width).strs()
			v.eras[w] = icuEraNames(valid, typ, width)
			v.dayPeriods[w] = map[string]string{}
			if t := res("dayPeriod", "format", width); t != nil {
				for _, k := range icuDayPeriodKeys[:10] {
					if s := t.get(k); s != nil {
						v.dayPeriods[w][k] = s.first()
					}
				}
			}
			for c, ctx := range [2]string{"format", "stand-alone"} {
				if p := res("monthPatterns", ctx, width, "leap"); p != nil {
					v.leapPats[c*3+w] = p.first()
				}
			}
		}
		if p := res("monthPatterns", "numeric", "all", "leap"); p != nil {
			v.leapPats[6] = p.first()
		}
		// A wide or narrow day period the locale does not name takes the abbreviated one's name, and
		// wide and narrow AM/PM markers the abbreviated ones.
		for k, s := range v.dayPeriods[1] {
			for _, w := range [2]int{0, 2} {
				if _, ok := v.dayPeriods[w][k]; !ok {
					v.dayPeriods[w][k] = s
				}
			}
		}
		v.amPm = [3][]string{res("AmPmMarkers").strs(), res("AmPmMarkersAbbr").strs(), res("AmPmMarkersNarrow").strs()}
		if v.amPm[1] == nil {
			v.amPm[1] = []string{"AM", "PM"}
		}
		for _, w := range [2]int{0, 2} {
			if v.amPm[w] == nil {
				v.amPm[w] = v.amPm[1]
			}
		}
		v.cyclicYears = res("cyclicNameSets", "years", "format", "abbreviated").strs()
		// DateTimePatterns: the four time styles, the four date styles, the default glue and (in
		// current data) a glue per date style. An entry may be a [pattern, numbering override] pair.
		dtp := res("DateTimePatterns")
		entry := func(i int) (string, string) {
			if dtp == nil || i >= len(dtp.items) {
				return "", ""
			}
			if it := dtp.items[i]; it.kind == icuArray && len(it.items) >= 2 {
				return it.items[0].first(), it.items[1].first()
			}
			return dtp.items[i].first(), ""
		}
		v.atTime = [4]string{}
		at := res("DateTimePatterns%atTime")
		for i := range 4 {
			v.timeFmt[i], v.timeOvr[i] = entry(i)
			v.dateFmt[i], v.dateOvr[i] = entry(4 + i)
			if dtp != nil && len(dtp.items) >= 13 {
				v.glue[i], _ = entry(9 + i)
			} else {
				v.glue[i], _ = entry(8)
			}
			if at != nil && len(at.items) >= 4 {
				v.atTime[i] = at.items[i].first()
			}
		}
		return &v
	})
}

var dtfCalViewCache cldrCache[*dtfSymbols]

// dtfNumOverride is a SimpleDateFormat's numbering overrides (processOverrideString): the
// numbering system of each pattern letter whose numbers are not written in the formatter's own.
// hebrewYears is the "hebr" date override's rule that a year of the current millennium is written
// without it (5784 as תשפ״ד).
type dtfNumOverride struct {
	sys         map[byte]string
	hebrewYears bool
}

// The pattern letters a bare override sets, the date fields' and the time fields' (kDateFields,
// kTimeFields).
const (
	dtfOverrideDateLetters = "yMdDFwWYugcLQqUr"
	dtfOverrideTimeLetters = "kHmsShKAZO"
)

// dtfOverrides is what the SimpleDateFormat for pattern pat overrides: what its style patterns'
// date and time overrides say — each a ';'-separated list of "system" (every date, or time, field)
// and "letter=system" — and, when there is no date override, Gannen years ("y=jpanyear") for a ja
// japanese pattern with 年 (SimpleDateFormat::initialize and applyPattern).
func dtfOverrides(locale, calendarID, pat, dateOvr, timeOvr string) dtfNumOverride {
	if lang, _, _ := strings.Cut(locale, "-"); dateOvr == "" && calendarID == "japanese" && lang == "ja" && strings.ContainsRune(pat, '年') {
		dateOvr = "y=jpanyear"
	}
	o := dtfNumOverride{hebrewYears: dateOvr == "hebr"}
	for _, ovr := range [2]struct{ list, letters string }{{dateOvr, dtfOverrideDateLetters}, {timeOvr, dtfOverrideTimeLetters}} {
		if ovr.list == "" {
			continue
		}
		if o.sys == nil {
			o.sys = map[byte]string{}
		}
		for _, item := range strings.Split(ovr.list, ";") {
			field, nu, ok := strings.Cut(item, "=")
			switch {
			case !ok:
				for i := range len(ovr.letters) {
					o.sys[ovr.letters[i]] = field
				}
			case field != "":
				o.sys[field[0]] = nu
			}
		}
	}
	return o
}

// icuEraNames is a calendar's era names of one width, indexed by era number (the japanese
// calendar's run to 236; gregorian's else). The eras are tables keyed "0", "1", … that a locale
// fills sparsely, so DateFormatSymbols' sink merges them key by key down the bundle chain: he
// names the roc calendar's era 0 itself and takes era 1 from root.
func icuEraNames(valid, calType, width string) []string {
	levels := icuLocales.allItems(valid, "calendar", calType, "eras", width)
	if len(levels) == 0 && calType != "gregorian" {
		levels = icuLocales.allItems(valid, "calendar", "gregorian", "eras", width)
	}
	var out []string
	for _, r := range levels {
		if r.kind == icuArray {
			if out == nil {
				out = r.strs()
			}
			continue
		}
		for j, k := range r.keys {
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 {
				continue
			}
			for len(out) <= i {
				out = append(out, "")
			}
			if out[i] == "" {
				out[i] = r.items[j].first()
			}
		}
	}
	return out
}

// dateTimeGlue is the pattern ICU joins a date of the style to a time with: the "at" form
// (DateTimePatterns%atTime) where the locale has one, else dateTimeFormats.
func (d *dtfSymbols) dateTimeGlue(style int) string {
	if d.atTime[style] != "" {
		return d.atTime[style]
	}
	return d.glue[style]
}

// ── calendar preference (supplemental calendarPreferenceData) ────────────────────────

// cldrCalendarsOf is the calendars a locale's region uses, most preferred first (ICU's
// Calendar::getKeywordValuesForLocale with commonlyUsed): fa → persian, gregory, …; th →
// buddhist, gregory. Its first entry is the locale's default calendar.
func cldrCalendarsOf(tag string) []string {
	_, region := supplementalRegion(tag)
	if cals, ok := cldrCalendarPreference()[region]; ok {
		return cals
	}
	return cldrCalendarPreference()["001"]
}

// ── hour-cycle locale data (supplemental timeData) ───────────────────────────────────

// dtfLocaleHourCycles answers [[LocaleData]]'s hourCycle / hourCycle12 / hourCycle24 for a locale
// as V8 does. The default is the preferred cycle of CLDR supplemental timeData (ICU's
// getAllowedHourFormats): the language-region row ("fr-CA") if there is one, else the region's, the
// region being supplementalRegion's, and h23 for a region timeData does not list. hourCycle12 is the
// default when that is a 12-hour cycle, else h11 in Japan and h12 elsewhere; hourCycle24 the default
// when 24-hour, else h23.
func dtfLocaleHourCycles(locale string) (dflt, twelve, twentyFour string) {
	lang, region := supplementalRegion(locale)
	dflt = "h23"
	if hc, ok := cldrHourCycles()[lang+"-"+region]; ok {
		dflt = hc[0]
	} else if hc, ok := cldrHourCycles()[region]; ok {
		dflt = hc[0]
	}
	switch {
	case dflt == "h11" || dflt == "h12":
		twelve = dflt
	case region == "JP":
		twelve = "h11"
	default:
		twelve = "h12"
	}
	twentyFour = "h23"
	if dflt == "h23" || dflt == "h24" {
		twentyFour = dflt
	}
	return dflt, twelve, twentyFour
}

// ── pattern helpers ──────────────────────────────────────────────────────────────────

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
			for ; j < len(pat); j++ {
				if pat[j] == '\'' {
					if j+1 < len(pat) && pat[j+1] == '\'' { // '' inside quotes is an apostrophe too
						lit.WriteByte('\'')
						j++
						continue
					}
					break
				}
				lit.WriteByte(pat[j])
			}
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

// dtfRenderPattern renders a concrete pattern into parts, with the names of data, a calendar view
// (dtfCalendarView). Numbers are written in the formatter's numbering system, or the one ovr gives
// their field; names as the data spells them (fa's coptic narrow month "10" stays in Latin digits).
func (vm *VM) dtfRenderPattern(pat string, data *dtfSymbols, calendarID string, f dtfDateFields, ref uint32, ovr dtfNumOverride) []dtfPart {
	var parts []dtfPart
	widthIdx := func(n int) int { // run length → name-table index: 4 → wide(0), 5 → narrow(2), else abbr(1)
		switch {
		case n >= 5:
			return 2
		case n == 4:
			return 0
		}
		return 1
	}
	locale := vm.slotStr(ref, dtfLocale, "und")
	nu := vm.slotStr(ref, dtfNumbering, "latn")
	zpad := func(v, n int) string {
		s := strconv.Itoa(v)
		for len(s) < n {
			s = "0" + s
		}
		return s
	}
	sys := nu
	// pad2 is zeroPaddingNumber: v with at least min digits — and with max > 0 at most max, its low
	// ones — in the field's numbering system. An algorithmic system's rules neither pad nor cut.
	pad2 := func(v, min, max int) string {
		if s, ok := rbnfFormat(locale, sys, int64(v)); ok {
			return s
		}
		if max > 0 {
			m := 1
			for range max {
				m *= 10
			}
			v = (v%m + m) % m
		}
		return localizeDigits(zpad(v, min), sys)
	}
	pad := func(v, n int) string { return pad2(v, n, 0) }
	for _, tk := range dtfTokenize(pat) {
		if tk.ch == 0 {
			parts = append(parts, dtfPart{"literal", tk.lit})
			continue
		}
		sys = nu
		if s, ok := ovr.sys[tk.ch]; ok {
			sys = s
		}
		switch tk.ch {
		case 'G':
			// ICU appends the era's name, nothing for an era the calendar has no name for (chinese,
			// dangi, iso8601's).
			names := data.eras[widthIdx(tk.n)]
			if i, err := strconv.Atoi(f.eraIdx); f.eraCode != "" && err == nil && i >= 0 && i < len(names) && names[i] != "" {
				parts = append(parts, dtfPart{"era", names[i]})
			}
		case 'U':
			// The sexagenary cycle name of a lunisolar year: the cycle runs 60 years from 甲子, which
			// the Gregorian year 4 CE anchors, and the calendar's year field is already the related
			// Gregorian year. A calendar without the names writes the year as y does.
			if n := len(data.cyclicYears); n == 60 {
				parts = append(parts, dtfPart{"yearName", data.cyclicYears[((f.year-4)%60+60)%60]})
				break
			}
			fallthrough
		case 'y', 'r':
			// chinese/dangi carry the related Gregorian year in the year field (Temporal defines
			// their `year` that way); that is what r shows, while y is ICU's year of the 60-year cycle.
			typ, year := "year", f.year
			switch {
			case tk.ch == 'r':
				typ = "relatedYear"
			case dtfLunisolarCalendar(calendarID):
				year = ((f.year-4)%60+60)%60 + 1
			}
			if tk.ch == 'U' {
				typ = "yearName"
			}
			if tk.ch != 'r' && ovr.hebrewYears && year > 5000 && year < 6000 {
				year -= 5000
			}
			if tk.ch != 'r' && tk.n == 2 {
				parts = append(parts, dtfPart{typ, pad2(year, 2, 2)})
			} else {
				parts = append(parts, dtfPart{typ, pad(year, tk.n)})
			}
		case 'M', 'L':
			// A leap-month calendar's month is identified by its CODE, not by its position in the
			// year: the chinese leap month M05L sits at ordinal 6 and pushes M11 to ordinal 12.
			num, leapMonth := dtfCLDRMonthSlot(calendarID, f.month, f.monthCode)
			width := tk.n
			if width <= 2 {
				n := num
				if calendarID == "hebrew" {
					n = f.month // its place in the year: Adar is 6 in a common year, Adar II 7 in a leap one
				}
				val := pad(n, width)
				if leapMonth {
					val = dtfLeapMonth(data.leapPats[6], val)
				}
				parts = append(parts, dtfPart{"month", val})
				break
			}
			wi := widthIdx(width)
			names, ctx := data.months[wi], 0
			if tk.ch == 'L' {
				names, ctx = data.monthsSA[wi], 1
			}
			idx := num - 1
			if calendarID == "hebrew" && f.monthCode == "M06" && f.month == 7 {
				idx = 13 // a leap year's Adar is named as Adar II, the names' last entry
			}
			name := ""
			if idx >= 0 && idx < len(names) {
				name = names[idx]
			}
			if leapMonth {
				name = dtfLeapMonth(data.leapPats[ctx*3+wi], name)
			}
			parts = append(parts, dtfPart{"month", name})
		case 'd':
			parts = append(parts, dtfPart{"day", pad(f.day, tk.n)})
		case 'E', 'c', 'e':
			if tk.ch != 'E' && tk.n < 3 {
				// The local day of the week, numbered from the locale's first day; "c" is never padded.
				min := tk.n
				if tk.ch == 'c' {
					min = 1
				}
				parts = append(parts, dtfPart{"weekday", pad(icuWeekOf(locale, calendarID).localDay(f.weekday+1), min)})
				break
			}
			wi := widthIdx(tk.n)
			names := data.days[wi]
			if tk.ch == 'c' && data.daysSA[wi] != nil {
				names = data.daysSA[wi]
			}
			name := ""
			if f.weekday >= 0 && f.weekday < len(names) {
				name = names[f.weekday]
			}
			parts = append(parts, dtfPart{"weekday", name})
		case 'a', 'b', 'B':
			parts = append(parts, dtfPart{"dayPeriod", dtfDayPeriodName(data, locale, pat, tk.ch, tk.n, f)})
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
			frac := zpad(f.ms, 3)
			for len(frac) < tk.n {
				frac += "0"
			}
			parts = append(parts, dtfPart{"fractionalSecond", localizeDigits(frac[:tk.n], sys)})
		case 'z', 'Z', 'v', 'V', 'O', 'X', 'x':
			if s := icuTimeZoneFormat(locale, nu).field(tk.ch, tk.n, dtfICUZoneID(vm.slotStr(ref, dtfTimeZone, "UTC")), f.t); s != "" {
				parts = append(parts, dtfPart{"timeZoneName", s})
			}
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

// dtfLeapMonth wraps a chinese/dangi leap month in the locale's leap-month pattern ("{0}bis" in
// en, "闰{0}" in zh); a calendar without one leaves the month as it is.
func dtfLeapMonth(pat, month string) string {
	if pat == "" {
		return month
	}
	return strings.ReplaceAll(pat, "{0}", month)
}

// icuDayPeriodKeys are DayPeriodRules::DayPeriod's periods in its order, which a rule set's hours
// index; the first ten name the dayPeriod table entries DateFormatSymbols loads.
var icuDayPeriodKeys = [...]string{"midnight", "noon", "morning1", "afternoon1", "evening1", "night1",
	"morning2", "afternoon2", "evening2", "night2", "am", "pm"}

type icuDayPeriodRuleSet struct {
	hours          [24]uint8
	midnight, noon bool
}

// icuDayPeriodRulesOf is DayPeriodRules::getInstance: the rule set of the locale's base name or, else,
// of its nearest truncation parent that has one (es_CO's own, en_US's en's).
func icuDayPeriodRulesOf(locale string) (icuDayPeriodRuleSet, bool) {
	for name := icuLocaleName(locale); ; {
		if n, ok := icuDayPeriodLocales()[name]; ok {
			return icuDayPeriodRules()[n], true
		}
		i := strings.LastIndexByte(name, '_')
		if i < 0 {
			return icuDayPeriodRuleSet{}, false
		}
		name = name[:i]
	}
}

// dtfDayPeriodName is SimpleDateFormat's a, b and B fields (subFormat). 'a' is the AmPmMarkers of the
// width. 'b' is noon when the time is 12:00 as the pattern displays it, and 'B' the locale's flexible
// period of the hour (DayPeriodRules), noon included; each falls back to 'a' where the period has no
// name. Midnight is never written: ICU suppresses it, so 00:00 takes its hour's period.
func dtfDayPeriodName(data *dtfSymbols, locale, pat string, ch byte, n int, f dtfDateFields) string {
	ampm := func() string {
		names := data.amPm[1]
		switch n {
		case 4:
			names = data.amPm[0]
		case 5:
			names = data.amPm[2]
		}
		if i := f.hour / 12; i < len(names) {
			return names[i]
		}
		return ""
	}
	if ch == 'a' {
		return ampm()
	}
	periods := data.dayPeriods[1]
	switch {
	case n == 5:
		periods = data.dayPeriods[2]
	case n >= 4:
		periods = data.dayPeriods[0]
	}
	minute, second := 0, 0
	for i, quoted := 0, false; i < len(pat); i++ {
		switch c := pat[i]; {
		case c == '\'':
			quoted = !quoted
		case !quoted && c == 'm':
			minute = f.minute
		case !quoted && c == 's':
			second = f.second
		}
	}
	exact := minute == 0 && second == 0
	if ch == 'b' {
		if name, ok := periods["noon"]; ok && f.hour == 12 && exact {
			return name
		}
		return ampm()
	}
	rules, ok := icuDayPeriodRulesOf(locale)
	if !ok {
		return ampm()
	}
	period := rules.hours[f.hour]
	if f.hour == 12 && exact && rules.noon {
		if name, ok := periods["noon"]; ok {
			return name
		}
	}
	if key := icuDayPeriodKeys[period]; key != "am" && key != "pm" {
		if name, ok := periods[key]; ok {
			return name
		}
	}
	return ampm()
}

// dtfICUZoneID is the ID V8 creates a formatter's ICU time zone with (JSDateTimeFormat::
// CanonicalizeTimeZoneID): UTC for every spelling of UTC or GMT, else the zone's own.
func dtfICUZoneID(id string) string {
	for _, utc := range [...]string{"UTC", "GMT", "Etc/UTC", "Etc/GMT"} {
		if strings.EqualFold(id, utc) {
			return "UTC"
		}
	}
	return id
}

