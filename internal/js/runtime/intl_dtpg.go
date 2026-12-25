package runtime

import (
	"math"
	"slices"
	"strings"
)

// A port of ICU's DateTimePatternGenerator (icu4c i18n/dtptngen.cpp), the pattern selection behind
// V8's Intl.DateTimeFormat: the skeleton V8 builds from the resolved options is matched against the
// locale's patterns by ICU's own field-type distance, and the winning pattern's fields are adjusted
// to the request. Where the closest pattern lacks some requested field, the date and time halves
// are matched separately and glued with dateTimeFormats, and a field no pattern of its half covers
// is appended through the locale's appendItems ("2024 (day: 4)").
//
// The candidates and their order are ICU's: a single-letter pattern per canonical field, then the
// locale's timeFormats and dateFormats, then its availableFormats level by level (the locale's own
// before its parents', root's last), each level in key order. Ties go to the first candidate in
// ICU's PatternMap order, which groups candidates by the first letter of their base skeleton.
//
// The one approximation is where a level starts: the data is resolved, so a base locale's entry
// that spells a key the way root does counts as root's.

// The pattern generator's fields, in UDateTimePatternField order: a field's bit in a mask is 1<<field.
const (
	dtpgEra = iota
	dtpgYear
	dtpgQuarter
	dtpgMonth
	dtpgWeekOfYear
	dtpgWeekOfMonth
	dtpgWeekday
	dtpgDayOfYear
	dtpgDayOfWeekInMonth
	dtpgDay
	dtpgDayPeriod
	dtpgHour
	dtpgMinute
	dtpgSecond
	dtpgFracSecond
	dtpgZone
	dtpgFieldCount
)

const (
	dtpgNumeric = 0x100
	dtpgNarrow  = -0x101
	dtpgShorter = -0x102
	dtpgShort   = -0x103
	dtpgLong    = -0x104
	dtpgDelta   = 0x10

	dtpgExtraField   = 0x10000
	dtpgMissingField = 0x1000

	dtpgDateMask       = 1<<dtpgDayPeriod - 1
	dtpgTimeMask       = 1<<dtpgFieldCount - 1 - dtpgDateMask
	dtpgSecondFracMask = 1<<dtpgSecond | 1<<dtpgFracSecond
)

// dtpgRow is a row of ICU's dtTypes: a pattern letter from length minLen on, the field it writes, and
// the type distances are measured in (a numeric type adds the field's length).
type dtpgRow struct {
	ch     byte
	field  int8
	typ    int16
	minLen int8
}

// dtpgTypes is ICU's dtTypes table. Rows of one letter are adjacent, by ascending minLen.
var dtpgTypes = [...]dtpgRow{
	{'G', dtpgEra, dtpgShort, 1}, {'G', dtpgEra, dtpgLong, 4}, {'G', dtpgEra, dtpgNarrow, 5},

	{'y', dtpgYear, dtpgNumeric, 1},
	{'Y', dtpgYear, dtpgNumeric + dtpgDelta, 1},
	{'u', dtpgYear, dtpgNumeric + 2*dtpgDelta, 1},
	{'r', dtpgYear, dtpgNumeric + 3*dtpgDelta, 1},
	{'U', dtpgYear, dtpgShort, 1}, {'U', dtpgYear, dtpgLong, 4}, {'U', dtpgYear, dtpgNarrow, 5},

	{'Q', dtpgQuarter, dtpgNumeric, 1}, {'Q', dtpgQuarter, dtpgShort, 3}, {'Q', dtpgQuarter, dtpgLong, 4}, {'Q', dtpgQuarter, dtpgNarrow, 5},
	{'q', dtpgQuarter, dtpgNumeric + dtpgDelta, 1}, {'q', dtpgQuarter, dtpgShort - dtpgDelta, 3},
	{'q', dtpgQuarter, dtpgLong - dtpgDelta, 4}, {'q', dtpgQuarter, dtpgNarrow - dtpgDelta, 5},

	{'M', dtpgMonth, dtpgNumeric, 1}, {'M', dtpgMonth, dtpgShort, 3}, {'M', dtpgMonth, dtpgLong, 4}, {'M', dtpgMonth, dtpgNarrow, 5},
	{'L', dtpgMonth, dtpgNumeric + dtpgDelta, 1}, {'L', dtpgMonth, dtpgShort - dtpgDelta, 3},
	{'L', dtpgMonth, dtpgLong - dtpgDelta, 4}, {'L', dtpgMonth, dtpgNarrow - dtpgDelta, 5},
	{'l', dtpgMonth, dtpgNumeric + dtpgDelta, 1},

	{'w', dtpgWeekOfYear, dtpgNumeric, 1},
	{'W', dtpgWeekOfMonth, dtpgNumeric, 1},

	{'E', dtpgWeekday, dtpgShort, 1}, {'E', dtpgWeekday, dtpgLong, 4}, {'E', dtpgWeekday, dtpgNarrow, 5}, {'E', dtpgWeekday, dtpgShorter, 6},
	{'c', dtpgWeekday, dtpgNumeric + 2*dtpgDelta, 1}, {'c', dtpgWeekday, dtpgShort - 2*dtpgDelta, 3},
	{'c', dtpgWeekday, dtpgLong - 2*dtpgDelta, 4}, {'c', dtpgWeekday, dtpgNarrow - 2*dtpgDelta, 5},
	{'c', dtpgWeekday, dtpgShorter - 2*dtpgDelta, 6},
	{'e', dtpgWeekday, dtpgNumeric + dtpgDelta, 1}, {'e', dtpgWeekday, dtpgShort - dtpgDelta, 3},
	{'e', dtpgWeekday, dtpgLong - dtpgDelta, 4}, {'e', dtpgWeekday, dtpgNarrow - dtpgDelta, 5},
	{'e', dtpgWeekday, dtpgShorter - dtpgDelta, 6},

	{'d', dtpgDay, dtpgNumeric, 1},
	{'g', dtpgDay, dtpgNumeric + dtpgDelta, 1},
	{'D', dtpgDayOfYear, dtpgNumeric, 1},
	{'F', dtpgDayOfWeekInMonth, dtpgNumeric, 1},

	{'a', dtpgDayPeriod, dtpgShort, 1}, {'a', dtpgDayPeriod, dtpgLong, 4}, {'a', dtpgDayPeriod, dtpgNarrow, 5},
	{'b', dtpgDayPeriod, dtpgShort - dtpgDelta, 1}, {'b', dtpgDayPeriod, dtpgLong - dtpgDelta, 4},
	{'b', dtpgDayPeriod, dtpgNarrow - dtpgDelta, 5},
	{'B', dtpgDayPeriod, dtpgShort - 3*dtpgDelta, 1}, {'B', dtpgDayPeriod, dtpgLong - 3*dtpgDelta, 4},
	{'B', dtpgDayPeriod, dtpgNarrow - 3*dtpgDelta, 5},

	{'H', dtpgHour, dtpgNumeric + 10*dtpgDelta, 1},
	{'k', dtpgHour, dtpgNumeric + 11*dtpgDelta, 1},
	{'h', dtpgHour, dtpgNumeric, 1},
	{'K', dtpgHour, dtpgNumeric + dtpgDelta, 1},
	{'J', dtpgHour, dtpgNumeric + 5*dtpgDelta, 1},
	{'j', dtpgHour, dtpgNumeric + 6*dtpgDelta, 1},
	{'C', dtpgHour, dtpgNumeric + 7*dtpgDelta, 1},

	{'m', dtpgMinute, dtpgNumeric, 1},
	{'s', dtpgSecond, dtpgNumeric, 1},
	{'A', dtpgSecond, dtpgNumeric + dtpgDelta, 1},
	{'S', dtpgFracSecond, dtpgNumeric, 1},

	{'v', dtpgZone, dtpgShort - 2*dtpgDelta, 1}, {'v', dtpgZone, dtpgLong - 2*dtpgDelta, 4},
	{'z', dtpgZone, dtpgShort, 1}, {'z', dtpgZone, dtpgLong, 4},
	{'Z', dtpgZone, dtpgNarrow - dtpgDelta, 1}, {'Z', dtpgZone, dtpgLong - dtpgDelta, 4}, {'Z', dtpgZone, dtpgShort - dtpgDelta, 5},
	{'O', dtpgZone, dtpgShort - dtpgDelta, 1}, {'O', dtpgZone, dtpgLong - dtpgDelta, 4},
	{'V', dtpgZone, dtpgShort - dtpgDelta, 1}, {'V', dtpgZone, dtpgLong - dtpgDelta, 2},
	{'V', dtpgZone, dtpgLong - 1 - dtpgDelta, 3}, {'V', dtpgZone, dtpgLong - 2 - dtpgDelta, 4},
	{'X', dtpgZone, dtpgNarrow - dtpgDelta, 1}, {'X', dtpgZone, dtpgShort - dtpgDelta, 2}, {'X', dtpgZone, dtpgLong - dtpgDelta, 4},
	{'x', dtpgZone, dtpgNarrow - dtpgDelta, 1}, {'x', dtpgZone, dtpgShort - dtpgDelta, 2}, {'x', dtpgZone, dtpgLong - dtpgDelta, 4},
}

// dtpgRowOf is FormatParser::getCanonicalIndex: the row of the last minLen a run of n letters c
// reaches, -1 for a letter no row has.
func dtpgRowOf(c byte, n int) int {
	best := -1
	for i, r := range dtpgTypes {
		if r.ch != c {
			if best >= 0 {
				break
			}
			continue
		}
		if best >= 0 && int(r.minLen) > n {
			break
		}
		best = i
	}
	return best
}

// dtpgSkeleton is ICU's PtnSkeleton: per field, the letter and length as written, the letter and
// minimum length of its row (the BASE skeleton, which keeps only number-or-name widths), and the type
// distances compare.
type dtpgSkeleton struct {
	typ    [dtpgFieldCount]int16
	ch     [dtpgFieldCount]byte
	n      [dtpgFieldCount]int8
	baseCh [dtpgFieldCount]byte
	baseN  [dtpgFieldCount]int8
	// addedDayPeriod: a 12-hour skeleton without a day period was given the default 'a'.
	addedDayPeriod bool
}

// dtpgParse is DateTimeMatcher::set over a skeleton or a pattern: quoted text is skipped, minutes
// with fractional seconds imply seconds, a 12-hour hour implies a day period, and a 24-hour hour
// drops one.
func dtpgParse(s string) dtpgSkeleton {
	var sk dtpgSkeleton
	for _, tk := range dtfTokenize(s) {
		if tk.ch == 0 {
			continue
		}
		if ri := dtpgRowOf(tk.ch, tk.n); ri >= 0 {
			sk.set(tk.ch, tk.n, dtpgTypes[ri])
		}
	}
	if sk.typ[dtpgMinute] != 0 && sk.typ[dtpgFracSecond] != 0 && sk.typ[dtpgSecond] == 0 {
		sk.set('s', 1, dtpgTypes[dtpgRowOf('s', 1)])
	}
	if sk.typ[dtpgHour] != 0 {
		if h := sk.ch[dtpgHour]; h == 'h' || h == 'K' {
			if sk.typ[dtpgDayPeriod] == 0 {
				sk.set('a', 1, dtpgTypes[dtpgRowOf('a', 1)])
				sk.addedDayPeriod = true
			}
		} else {
			sk.typ[dtpgDayPeriod], sk.ch[dtpgDayPeriod], sk.n[dtpgDayPeriod] = 0, 0, 0
			sk.baseCh[dtpgDayPeriod], sk.baseN[dtpgDayPeriod] = 0, 0
		}
	}
	return sk
}

func (sk *dtpgSkeleton) set(c byte, n int, r dtpgRow) {
	f := r.field
	sk.ch[f], sk.n[f] = c, int8(min(n, math.MaxInt8))
	sk.baseCh[f], sk.baseN[f] = r.ch, r.minLen
	t := r.typ
	if t > 0 {
		t += int16(min(n, math.MaxInt8))
	}
	sk.typ[f] = t
}

// base is the base skeleton string, by which candidates conflict and are bucketed.
func (sk *dtpgSkeleton) base() string {
	var b strings.Builder
	for f := range dtpgFieldCount {
		for range sk.baseN[f] {
			b.WriteByte(sk.baseCh[f])
		}
	}
	return b.String()
}

// String is PtnSkeleton::getSkeleton: the fields as written, in field order, without a day period
// the parse added.
func (sk *dtpgSkeleton) String() string {
	var b strings.Builder
	for f := range dtpgFieldCount {
		if f == dtpgDayPeriod && sk.addedDayPeriod {
			continue
		}
		for range sk.n[f] {
			b.WriteByte(sk.ch[f])
		}
	}
	return b.String()
}

// dtpgStaticSkeleton is DateTimePatternGenerator::staticGetSkeleton: a pattern's skeleton.
func dtpgStaticSkeleton(pattern string) string {
	sk := dtpgParse(pattern)
	return sk.String()
}

func (sk *dtpgSkeleton) sameOriginal(o *dtpgSkeleton) bool { return sk.ch == o.ch && sk.n == o.n }

func (sk *dtpgSkeleton) mask() int {
	m := 0
	for f := range dtpgFieldCount {
		if sk.typ[f] != 0 {
			m |= 1 << f
		}
	}
	return m
}

// distance is DateTimeMatcher::getDistance: how far candidate o is from the request sk over the
// fields of include, and which of those fields o lacks (missing) or adds (extra).
func (sk *dtpgSkeleton) distance(o *dtpgSkeleton, include int) (d, missing, extra int) {
	for f := range dtpgFieldCount {
		my := int(sk.typ[f])
		if include&(1<<f) == 0 {
			my = 0
		}
		other := int(o.typ[f])
		switch {
		case my == other:
		case my == 0:
			d += dtpgExtraField
			extra |= 1 << f
		case other == 0:
			d += dtpgMissingField
			missing |= 1 << f
		default:
			d += max(my-other, other-my)
		}
	}
	return d, missing, extra
}

type dtpgEntry struct {
	sk        dtpgSkeleton
	base      string
	pattern   string
	specified bool // added with an explicit (availableFormats) skeleton
}

func (e *dtpgEntry) specifiedSkeleton() *dtpgSkeleton {
	if e.specified {
		return &e.sk
	}
	return nil
}

// dtpgGen is one locale's (and calendar's) pattern generator.
type dtpgGen struct {
	entries     []*dtpgEntry // in ICU's PatternMap iteration order once built
	glue        [4]string    // the date-time glue per style (dateTimeGlue)
	appendItems [dtpgFieldCount]string
	appendNames [dtpgFieldCount]string
}

// dtpgAppendKeys and dtpgNameKeys are the CLDR appendItems keys and date-field names of the fields
// ("" where ICU reads none).
var (
	dtpgAppendKeys = [dtpgFieldCount]string{"Era", "Year", "Quarter", "Month", "Week", "", "Day-Of-Week", "", "",
		"Day", "", "Hour", "Minute", "Second", "", "Timezone"}
	dtpgNameKeys = [dtpgFieldCount]string{"era", "year", "quarter", "month", "week", "weekOfMonth", "weekday",
		"dayOfYear", "weekdayOfMonth", "day", "dayperiod", "hour", "minute", "second", "", "zone"}
)

// dtpgDefaultAppendItem is ICU's appendItems pattern for a field CLDR gives none.
const dtpgDefaultAppendItem = "{0} ├{2}: {1}┤"

var dtpgGenCache cldrCache[*dtpgGen]

// dtpgFor is the pattern generator of a resolved locale and calendar.
func dtpgFor(locale, calendarID string) *dtpgGen {
	return dtpgGenCache.get(locale+"\x00"+icuCalendarType(calendarID), func() *dtpgGen { return dtpgBuild(locale, calendarID) })
}

// dtpgBuild is DateTimePatternGenerator::initData: the canonical items, the calendar's
// DateTimePatterns (addICUPatterns), then its appendItems and availableFormats as ICU's resource
// sinks take them (addCLDRData) — level by level down the bundle chain, the first value met for a
// key kept — and the date-time glue (setDateTimeFromCalendar).
func dtpgBuild(locale, calendarID string) *dtpgGen {
	data := dtfCalendarView(locale, calendarID)
	valid, typ := icuOpen(locale), icuCalendarType(calendarID)
	g := &dtpgGen{}
	for i := range g.glue {
		g.glue[i] = data.dateTimeGlue(i)
	}
	for _, c := range "GyQMwWEDFdaHmsSv" {
		g.add(string(c), "", false)
	}
	for _, p := range data.timeFmt {
		g.add(p, "", false)
	}
	for _, p := range data.dateFmt {
		g.add(p, "", false)
	}
	set := map[string]bool{}
	for _, level := range icuLocales.allItems(valid, "calendar", typ, "availableFormats") {
		for i, k := range level.keys {
			// A count-keyed entry ("MMMMW": one/other week patterns) is not a pattern.
			if v := icuLocales.resolve(valid, level.items[i]); v != nil && v.kind == icuString && !set[k] {
				set[k] = true
				g.add(v.str, k, true)
			}
		}
	}
	slices.SortStableFunc(g.entries, func(a, b *dtpgEntry) int { return dtpgBootIndex(a.base) - dtpgBootIndex(b.base) })

	appendItems := map[string]string{}
	for _, level := range icuLocales.allItems(valid, "calendar", typ, "appendItems") {
		for i, k := range level.keys {
			if v := icuLocales.resolve(valid, level.items[i]); v != nil && v.kind == icuString && appendItems[k] == "" {
				appendItems[k] = v.str
			}
		}
	}
	for f := range dtpgFieldCount {
		if k := dtpgAppendKeys[f]; k != "" {
			g.appendItems[f] = appendItems[k]
		}
		if g.appendItems[f] == "" {
			g.appendItems[f] = dtpgDefaultAppendItem
		}
		if k := dtpgNameKeys[f]; k != "" {
			g.appendNames[f] = cldrFieldDisplayName(locale, k, 0)
		}
		if g.appendNames[f] == "" {
			g.appendNames[f] = "F" + itoa(uint32(f))
		}
	}
	return g
}

// dtpgBootIndex is the PatternMap bucket of a base skeleton: its first letter, 'A'-'Z' then 'a'-'z'.
func dtpgBootIndex(base string) int {
	c := base[0]
	if c >= 'a' {
		return 26 + int(c-'a')
	}
	return int(c - 'A')
}

// add is addPatternWithOptionalSkeleton: key is the explicit skeleton ("" derives it from the
// pattern), and override lets the pattern replace an earlier one of the same skeleton.
func (g *dtpgGen) add(pattern, key string, override bool) {
	if pattern == "" {
		return
	}
	src := pattern
	if key != "" {
		src = key
	}
	sk := dtpgParse(src)
	base := sk.base()
	if base == "" {
		return
	}
	for _, e := range g.entries {
		if e.base == base {
			if !override && (!e.specified || key != "") {
				return
			}
			break
		}
	}
	for _, e := range g.entries {
		if e.sk.sameOriginal(&sk) {
			if !override || (key != "" && e.specified) {
				return
			}
			break
		}
	}
	for _, e := range g.entries {
		if e.base == base && e.sk.typ == sk.typ {
			e.pattern, e.specified = pattern, key != ""
			return
		}
	}
	g.entries = append(g.entries, &dtpgEntry{sk: sk, base: base, pattern: pattern, specified: key != ""})
}

// bestRaw is getBestRaw: the candidate closest to req over the fields of include. On a tie the
// candidate missing the higher fields wins.
func (g *dtpgGen) bestRaw(req *dtpgSkeleton, include int) (best *dtpgEntry, missing, extra int) {
	bestD, bestMissing := math.MaxInt, -1
	for _, e := range g.entries {
		d, m, x := req.distance(&e.sk, include)
		if d < bestD || (d == bestD && bestMissing < m) {
			bestD, bestMissing = d, m
			best, missing, extra = e, m, x
			if d == 0 {
				break
			}
		}
	}
	return best, missing, extra
}

// dtpgMatch is how a request's fields are fitted: matchHour adjusts the hour's length too
// (UDATPG_MATCH_HOUR_FIELD_LENGTH, which V8 asks for; DateFormat::getBestPattern does not), decimal
// is the separator fractional seconds follow the seconds with.
type dtpgMatch struct {
	matchHour bool
	decimal   string
}

// bestPattern is getBestPattern.
func (g *dtpgGen) bestPattern(skeleton string, o dtpgMatch) string {
	req := dtpgParse(skeleton)
	if req.mask() == 0 {
		return ""
	}
	e, missing, extra := g.bestRaw(&req, -1)
	if missing == 0 && extra == 0 {
		return g.adjust(e.pattern, e.specifiedSkeleton(), &req, false, o)
	}
	needed := req.mask()
	date := g.bestAppending(&req, needed&dtpgDateMask, o)
	time := g.bestAppending(&req, needed&dtpgTimeMask, o)
	switch {
	case date == "":
		return time
	case time == "":
		return date
	}
	style := 3
	switch req.baseN[dtpgMonth] {
	case 4:
		style = 1
		if req.baseN[dtpgWeekday] > 0 {
			style = 0
		}
	case 3:
		style = 2
	}
	return dtpgFormat(g.glue[style], time, date)
}

// bestAppending is getBestAppending: the pattern for the fields of `fields`, built from the closest
// candidate and, for each field it lacks, the closest candidate for the rest joined on through the
// appendItems pattern of the highest field that candidate supplies.
func (g *dtpgGen) bestAppending(req *dtpgSkeleton, fields int, o dtpgMatch) string {
	if fields == 0 {
		return ""
	}
	e, missing, _ := g.bestRaw(req, fields)
	result := g.adjust(e.pattern, e.specifiedSkeleton(), req, false, o)
	last := 0
	for missing != 0 && missing != last {
		if missing&dtpgSecondFracMask == 1<<dtpgFracSecond && fields&dtpgSecondFracMask == dtpgSecondFracMask {
			result = g.adjust(result, e.specifiedSkeleton(), req, true, o)
			missing &^= 1 << dtpgFracSecond
			continue
		}
		starting := missing
		e, missing, _ = g.bestRaw(req, missing)
		temp := g.adjust(e.pattern, e.specifiedSkeleton(), req, false, o)
		top := dtpgTopBit(starting &^ missing)
		result = dtpgFormat(g.appendItems[top], result, temp, "'"+g.appendNames[top]+"'")
		last = missing
	}
	return result
}

func dtpgTopBit(m int) int {
	top := -1
	for m != 0 {
		m >>= 1
		top++
	}
	return min(max(top, 0), dtpgZone)
}

// dtpgFormat substitutes {0}, {1}, {2} in a CLDR glue or appendItems pattern; the apostrophes it
// carries stay, quoting for the date pattern the result is.
func dtpgFormat(pat string, args ...string) string {
	var b strings.Builder
	for i := 0; i < len(pat); i++ {
		if pat[i] == '{' && i+2 < len(pat) && pat[i+2] == '}' && pat[i+1] >= '0' && int(pat[i+1]-'0') < len(args) {
			b.WriteString(args[pat[i+1]-'0'])
			i += 2
			continue
		}
		b.WriteByte(pat[i])
	}
	return b.String()
}

// adjust is adjustFieldTypes: each field of pat the request has takes the request's letter (the
// pattern's for an hour, month, weekday or year) and the request's length, except that minutes and
// seconds keep the pattern's length (and the hour too unless o.matchHour), and so does any field
// whose length in spec, the explicit skeleton pat was found by, is the requested one, or whose
// number-or-name kind differs between the pattern and the request. fixFrac appends the requested
// fractional seconds to the seconds field.
func (g *dtpgGen) adjust(pat string, spec, req *dtpgSkeleton, fixFrac bool, o dtpgMatch) string {
	var b strings.Builder
	for _, tk := range dtfTokenize(pat) {
		if tk.ch == 0 {
			b.WriteString(dtfQuoteLiteral(tk.lit))
			continue
		}
		run := strings.Repeat(string(tk.ch), tk.n)
		ri := dtpgRowOf(tk.ch, tk.n)
		if ri < 0 {
			b.WriteString(run)
			continue
		}
		r := dtpgTypes[ri]
		f := int(r.field)
		switch {
		case fixFrac && f == dtpgSecond:
			b.WriteString(run)
			b.WriteString(o.decimal)
			b.WriteString(strings.Repeat(string(req.ch[dtpgFracSecond]), int(req.n[dtpgFracSecond])))
			continue
		case req.typ[f] == 0:
			b.WriteString(run)
			continue
		}
		reqCh, reqLen := req.ch[f], int(req.n[f])
		if reqCh == 'E' && reqLen < 3 {
			reqLen = 3
		}
		n := reqLen
		switch {
		case f == dtpgHour && !o.matchHour, f == dtpgMinute, f == dtpgSecond:
			n = tk.n
		case spec != nil && reqCh != 'c' && reqCh != 'e':
			if int(spec.n[f]) == reqLen || (r.typ > 0) != (req.typ[f] > 0) {
				n = tk.n
			}
		}
		c := reqCh
		if f == dtpgHour || f == dtpgMonth || f == dtpgWeekday || (f == dtpgYear && reqCh != 'Y') {
			c = tk.ch
		}
		if c == 'E' && n < 3 {
			c = 'e'
		}
		b.WriteString(strings.Repeat(string(c), n))
	}
	return b.String()
}

// dtpgSetHourChar rewrites every hour letter outside quotes to the cycle's letter — what ICU's
// adjustFieldTypes does for a generator whose locale carries the cycle as its "hc" keyword.
func dtpgSetHourChar(pat, hc string) string {
	to := dtfHourChar(hc)[0]
	b := []byte(pat)
	quoted := false
	for i, c := range b {
		switch {
		case c == '\'':
			quoted = !quoted
		case !quoted && (c == 'h' || c == 'H' || c == 'k' || c == 'K'):
			b[i] = to
		}
	}
	return string(b)
}

// dtpgReplaceHourCycle is V8's ReplaceHourCycleInPattern: every hour letter outside quotes becomes
// the resolved cycle's, and an hour letter right after a day letter gets a space before it.
func dtpgReplaceHourCycle(pat, hc string) string {
	to := dtfHourChar(hc)[0]
	var b strings.Builder
	quoted := false
	var last byte
	for i := 0; i < len(pat); i++ {
		c := pat[i]
		switch {
		case c == '\'':
			quoted = !quoted
			b.WriteByte(c)
		case c == 'h' || c == 'H' || c == 'k' || c == 'K':
			if quoted {
				b.WriteByte(c)
				break
			}
			if last == 'd' {
				b.WriteByte(' ')
			}
			b.WriteByte(to)
		default:
			b.WriteByte(c)
		}
		last = c
	}
	return b.String()
}

// dtpgPatternHourCycle is V8's HourCycleFromPattern: the cycle of the pattern's first hour letter
// outside quotes, "" when it has none.
func dtpgPatternHourCycle(pat string) string {
	quoted := false
	for i := 0; i < len(pat); i++ {
		switch c := pat[i]; {
		case c == '\'':
			quoted = !quoted
		case quoted:
		case c == 'K':
			return "h11"
		case c == 'h':
			return "h12"
		case c == 'H':
			return "h23"
		case c == 'k':
			return "h24"
		}
	}
	return ""
}

// dtfRequestSkeleton is the skeleton V8's JSDateTimeFormat builds from resolved components: each
// component's letters for its width, the hour in the resolved cycle's letter.
func dtfRequestSkeleton(fields map[string]string, hc string, fracDigits int) string {
	var b strings.Builder
	name := func(w, short, long, narrow string) {
		switch w {
		case "long":
			b.WriteString(long)
		case "narrow":
			b.WriteString(narrow)
		default:
			b.WriteString(short)
		}
	}
	num := func(w, one string) {
		b.WriteString(one)
		if w == "2-digit" {
			b.WriteString(one)
		}
	}
	if w, ok := fields[dtfWeekday]; ok {
		name(w, "EEE", "EEEE", "EEEEE")
	}
	if w, ok := fields[dtfEra]; ok {
		name(w, "GGG", "GGGG", "GGGGG")
	}
	if w, ok := fields[dtfYear]; ok {
		num(w, "y")
	}
	if w, ok := fields[dtfMonth]; ok {
		switch w {
		case "numeric", "2-digit":
			num(w, "M")
		default:
			name(w, "MMM", "MMMM", "MMMMM")
		}
	}
	if w, ok := fields[dtfDay]; ok {
		num(w, "d")
	}
	if w, ok := fields[dtfDayPeriod]; ok {
		name(w, "B", "BBBB", "BBBBB")
	}
	if w, ok := fields[dtfHour]; ok {
		num(w, dtfHourChar(hc))
	}
	if w, ok := fields[dtfMinute]; ok {
		num(w, "m")
	}
	if w, ok := fields[dtfSecond]; ok {
		num(w, "s")
	}
	if _, ok := fields[dtfFracSecond]; ok && fracDigits > 0 {
		b.WriteString(strings.Repeat("S", fracDigits))
	}
	if w, ok := fields[dtfTZName]; ok {
		b.WriteString(map[string]string{"short": "z", "long": "zzzz", "shortOffset": "O", "longOffset": "OOOO",
			"shortGeneric": "v", "longGeneric": "vvvv"}[w])
	}
	return b.String()
}

var dtpgPatternCache cldrCache[string]

// dtfSkeletonPattern is V8's CreateICUDateFormat: the skeleton through the locale's pattern
// generator, its hour letters then set to the resolved cycle.
func dtfSkeletonPattern(locale, calendarID, skeleton, hc, decimal string) string {
	return dtpgPatternCache.get(locale+"\x00"+calendarID+"\x00"+skeleton+"\x00"+hc+"\x00"+decimal, func() string {
		pat := dtpgFor(locale, calendarID).bestPattern(skeleton, dtpgMatch{matchHour: true, decimal: decimal})
		return dtpgReplaceHourCycle(pat, hc)
	})
}

// dtfStyleHourCycle is the end of V8's DateTimeStylePattern: a style pattern whose hour cycle is not
// the resolved one is regenerated from its skeleton with the hour letters replaced and the day
// periods dropped (a 12-hour skeleton gets its 'a' back from the generator).
func dtfStyleHourCycle(locale, calendarID, pat, hc string) string {
	if dtpgPatternHourCycle(pat) == hc {
		return pat
	}
	var b strings.Builder
	for _, c := range []byte(dtpgStaticSkeleton(pat)) {
		switch c {
		case 'a', 'b', 'B':
		case 'h', 'H', 'k', 'K':
			b.WriteString(dtfHourChar(hc))
		default:
			b.WriteByte(c)
		}
	}
	return dtfSkeletonPattern(locale, calendarID, b.String(), hc, ".")
}

// dtfBestPattern is DateFormat::getBestPattern for a locale carrying the cycle hc ("" = none): the
// generator's pattern with the hour length as the locale writes it.
func dtfBestPattern(locale, calendarID, skeleton, hc, decimal string) string {
	return dtpgPatternCache.get("best\x00"+locale+"\x00"+calendarID+"\x00"+skeleton+"\x00"+hc+"\x00"+decimal, func() string {
		pat := dtpgFor(locale, calendarID).bestPattern(skeleton, dtpgMatch{decimal: decimal})
		if hc == "" {
			return pat
		}
		return dtpgSetHourChar(pat, hc)
	})
}
