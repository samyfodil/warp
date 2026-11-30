package runtime

// The lunisolar calendars — chinese and dangi.
//
// They are the same calendar at a different meridian: the only difference is the time zone in which
// "the day the new moon falls on" is read, so the algorithm is written once against a `meridian`.
//
//  1. A month begins on the day of the true new moon, in local standard time (monthStartOnOrAfter).
//  2. The month containing the winter solstice is month 11. The span from one such month to the next
//     is a SUI holding 12 lunar months, or 13 (suiOf).
//  3. A 13-month sui gains a leap month: the FIRST month containing no major solar term (zhongqi, a
//     multiple of 30° of solar longitude). It takes no number and is named after the month it follows,
//     so the leap month after month 4 is "M04L" (suiLeapMonth).
//
// The calendar year runs from month 1 to the next and straddles two sui (months 1–10 in one, 11–12 in
// the next), so a leap month at "M11L"/"M12L" belongs to the year BEFORE the one its sui starts in.
// lunisolarYear does that assembly once.

import (
	"math"
	"sync/atomic"
)

// ── the meridian ────────────────────────────────────────────────────────────────────

// meridian is the one parameter separating chinese from dangi: the standard-time offset, in hours, at
// which local midnight is read. It is a function of the moment because both zones changed (China
// standardised on UTC+8 in 1929, Korea moved between +8:30 and +9 four times), and a month boundary near
// local midnight lands on a different day across a change.
type meridian struct {
	id    string
	zone  func(t float64) float64 // standard-time offset in hours at universal moment t
	cache *lunisolarCache
}

// lunisolarCache memoises yearTable, which costs ~18,000 trigonometric evaluations and is needed
// several times per Temporal operation, clustered on a few years.
//
// It is not engine state: a year table is a pure function of the year and the meridian. Entries are
// immutable and published by a single atomic store, so a racing pair can only compute the SAME table
// and needs no locking. Direct-mapped and fixed-size, so it cannot grow without bound.
type lunisolarCache struct {
	slots [512]atomic.Pointer[lunisolarEntry]
}

type lunisolarEntry struct {
	year int
	tab  lunisolarYear
}

func (c *lunisolarCache) get(y int) (lunisolarYear, bool) {
	if e := c.slots[mod(y, len(c.slots))].Load(); e != nil && e.year == y {
		return e.tab, true
	}
	return lunisolarYear{}, false
}

func (c *lunisolarCache) put(y int, t lunisolarYear) {
	c.slots[mod(y, len(c.slots))].Store(&lunisolarEntry{year: y, tab: t})
}

// chineseZone: Beijing local mean time until China standardised on UTC+8 in 1929.
func chineseZone(t float64) float64 {
	if gregYearAtRD(t) < 1929 {
		return 1397.0 / 180.0 // 7h45m40s — longitude 116°25′E
	}
	return 8
}

// koreanZone: Seoul local mean time (126°58′E = 8h27m52s) until 1908, then legal offsets — +8:30 to
// 1912, +9 to 1954, +8:30 to 1961, +9 since. No test262 vector needs the history; it is justified by
// agreement with ICU's dangi month starts over 1901–2099.
func koreanZone(t float64) float64 {
	y := gregYearAtRD(t)
	switch {
	case y < 1908:
		return 3809.0 / 450.0 // 8h27m52s
	case y < 1912:
		return 8.5
	case y < 1954:
		return 9
	case y < 1961:
		return 8.5
	}
	return 9
}

var (
	chineseMeridian = meridian{id: "chinese", zone: chineseZone, cache: &lunisolarCache{}}
	dangiMeridian   = meridian{id: "dangi", zone: koreanZone, cache: &lunisolarCache{}}
)

// ── local time ──────────────────────────────────────────────────────────────────────

// midnight is the universal moment at which local standard midnight begins on epoch day `day` — the
// instant every "which day does this event fall on" question is measured against.
func (m meridian) midnight(day int) float64 {
	t := rdFromEpochDay(day)
	return t - m.zone(t)/24
}

// dayOf is the local civil day (on the epoch-day scale) containing universal moment t.
func (m meridian) dayOf(t float64) int {
	return epochDayFromRD(t + m.zone(t)/24)
}

// ── months ──────────────────────────────────────────────────────────────────────────

// monthStartOnOrAfter is the first day at or after `day` on which a month begins, and
// monthStartBefore the last one strictly before it. A month begins on the local day of a conjunction.
func (m meridian) monthStartOnOrAfter(day int) int {
	return m.dayOf(newMoonAtOrAfter(m.midnight(day)))
}

func (m meridian) monthStartBefore(day int) int {
	return m.dayOf(newMoonBefore(m.midnight(day)))
}

// majorSolarTerm is the index (1–12) of the last zhongqi at or before local midnight of `day`: the
// solar longitude at that moment, in 30° steps, offset so that the term at 270° (the winter solstice,
// which defines month 11) comes out as 11.
func (m meridian) majorSolarTerm(day int) int {
	l := solarLongitude(m.midnight(day))
	return amod(2+int(math.Floor(l/30)), 12)
}

// noMajorSolarTerm reports whether the month beginning on `day` contains no zhongqi — the property
// that makes a month a leap month. A month spans [day, next month start); it contains a term exactly
// when the term index differs at its two ends, since terms are ~30.44 days apart and a month is at
// most 30, so it can gain at most one.
func (m meridian) noMajorSolarTerm(day int) bool {
	return m.majorSolarTerm(day) == m.majorSolarTerm(m.monthStartOnOrAfter(day+1))
}

// ── the sui ─────────────────────────────────────────────────────────────────────────

// solsticeOnOrBefore is the day of the last winter solstice at or before `day`. The estimate seeds a
// forward scan for the first day whose FOLLOWING midnight has passed 270°, so the answer is verified
// against the series rather than trusted from the approximation.
func (m meridian) solsticeOnOrBefore(day int) int {
	approx := estimatePriorSolarLongitude(solsticeWinter, m.midnight(day+1))
	d := epochDayFromRD(approx) - 1
	for solarLongitude(m.midnight(d+1)) <= solsticeWinter {
		d++
	}
	return d
}

// sui is the span between two consecutive month-11s (the months containing successive winter
// solstices). `afterM11` is the start of the month FOLLOWING the first month 11, and `nextM11` the
// start of the second — so the sui holds round((nextM11-afterM11)/lunation)+1 months, and `leapSui`
// records whether that is 13.
type sui struct {
	afterM11 int
	nextM11  int
	leapSui  bool
}

// suiOf builds the sui whose opening month 11 contains the winter solstice `s1`.
func (m meridian) suiOf(s1 int) sui {
	afterM11 := m.monthStartOnOrAfter(s1 + 1)
	s2 := m.solsticeOnOrBefore(s1 + 370)
	nextM11 := m.monthStartBefore(s2 + 1)
	// 12 whole lunations between them means 13 months in the sui counting month 11 itself.
	n := int(math.Round(float64(nextM11-afterM11) / meanSynodicMonth))
	return sui{afterM11: afterM11, nextM11: nextM11, leapSui: n == 12}
}

// suiLeapMonth is the day the sui's leap month begins, if it has one: the first month at or after
// afterM11 with no major solar term.
//
// "First" is load-bearing: near perihelion the zhongqi close to under a lunation apart, so a month
// can hold TWO and a second month of the sui can then lack one. Only the first is leap.
func (m meridian) suiLeapMonth(s sui) (int, bool) {
	if !s.leapSui {
		return 0, false
	}
	for d := s.afterM11; d < s.nextM11; d = m.monthStartOnOrAfter(d + 1) {
		if m.noMajorSolarTerm(d) {
			return d, true
		}
	}
	return 0, false
}

// newYearInSui is the day month 1 begins in the sui opened by the solstice on or before `day`.
//
// Normally that is the second month start after the solstice (month 11 → 12 → 1). But when the sui's
// leap month falls at either of those two positions the whole run shifts one month later, because a
// leap month takes no number: 11 → 11L → 12 → 1, or 11 → 12 → 12L → 1.
func (m meridian) newYearInSui(day int) int {
	s1 := m.solsticeOnOrBefore(day)
	s := m.suiOf(s1)
	m13 := m.monthStartOnOrAfter(s.afterM11 + 1)
	if s.leapSui && (m.noMajorSolarTerm(s.afterM11) || m.noMajorSolarTerm(m13)) {
		return m.monthStartOnOrAfter(m13 + 1)
	}
	return m13
}

// newYearOnOrBefore is the day the calendar year containing `day` began. The sui containing `day`
// may have started after it (the days between a new year and the following winter solstice belong to
// the PREVIOUS sui's year), so a too-late answer is retried half a year earlier.
func (m meridian) newYearOnOrBefore(day int) int {
	ny := m.newYearInSui(day)
	if day >= ny {
		return ny
	}
	return m.newYearInSui(day - 180)
}

// ── the year table ──────────────────────────────────────────────────────────────────

// lunisolarYear is one calendar year's whole month structure: where each ordinal month begins, how
// many there are, and which ordinal (if any) is the leap month. Everything the calendar exposes —
// lengths, codes, conversion, arithmetic — is read off this.
type lunisolarYear struct {
	starts [15]int // starts[i] = the day ordinal month i begins, 1-based; starts[count+1] = next new year
	count  int     // 12 or 13
	leap   int     // the leap month's ordinal, or 0
}

// yearTable builds the table for arithmetic year `y` — the year whose month 1 begins in ISO year y.
//
// The calendar year is bounded by two new years and the months between are successive conjunctions.
// The leap ordinal needs the sui only for a 13-month year: a calendar year straddles two sui, so both
// are asked and the one whose leap month falls inside the year answers.
//
// newYearOf is the day arithmetic year y begins on: the last new year at or before the middle of ISO
// year y (a new year falls between late January and late February).
//
// This is the ONLY definition of the year↔new-year correspondence. yearTable takes BOTH its bounds from
// it, so consecutive years abut exactly and ISO→calendar→ISO is a bijection.
//
// The probe tracks the season, not the civil date: events are dated in universal time, which ΔT displaces
// by up to ~2800 days at the ends of Temporal's range, and a probe pinned to July 1 would drift across
// the new year there. Inside the historical era the ΔT term is zero. Tens of thousands of years out the
// residual drift still walks the new year past the probe and the correspondence stops being one-to-one,
// but the tables still tile, so conversion round-trips. computeYearTable keeps such a year nameable.
func (m meridian) newYearOf(y int) int {
	probe := daysFromCivil(y, 7, 1)
	return m.newYearOnOrBefore(probe + int(ephemerisCorrection(rdFromEpochDay(probe))))
}

func (m meridian) yearTable(y int) lunisolarYear {
	if t, ok := m.cache.get(y); ok {
		return t
	}
	t := m.computeYearTable(y)
	m.cache.put(y, t)
	return t
}

func (m meridian) computeYearTable(y int) lunisolarYear {
	ny, next := m.newYearOf(y), m.newYearOf(y+1)
	if next <= ny { // only reachable where the drift above has collapsed two labels onto one new year
		next = m.monthStartOnOrAfter(ny + 1)
	}

	t := lunisolarYear{}
	t.starts[1] = ny
	i := 1
	for d := m.monthStartOnOrAfter(ny + 1); d < next && i < 13; d = m.monthStartOnOrAfter(d + 1) {
		i++
		t.starts[i] = d
	}
	t.count = i
	t.starts[i+1] = next

	if t.count == 13 {
		// The year's months 1–10 lie in the sui opened by the solstice before its new year; its
		// months 11–12 lie in the next. Ask both; the extra month is in exactly one of them.
		for _, s1 := range [2]int{m.solsticeOnOrBefore(ny), m.solsticeOnOrBefore(next)} {
			d, ok := m.suiLeapMonth(m.suiOf(s1))
			if !ok || d < ny || d >= next {
				continue
			}
			for k := 1; k <= t.count; k++ {
				if t.starts[k] == d {
					t.leap = k
				}
			}
		}
		// A THIRTEEN-MONTH YEAR MUST NAME ITS LEAP MONTH: codes only run M01..M12 plus leap forms, so a
		// thirteenth ordinal without one would get "M13", which monthIndex refuses and the ordinal→code→ordinal
		// round trip would break. The sui supplies one wherever the calendar means anything; the fallback names
		// the last month at the far extremes to keep the codes a bijection.
		if t.leap == 0 {
			t.leap = 13
		}
	}
	return t
}

// ── conversion ──────────────────────────────────────────────────────────────────────

// fromEpochDay names the calendar date of an epoch day. It LOCATES the year by walking the year tables
// rather than reading it off the new year, so the date is always inside the table epochDayOf reads back.
//
// The walk starts from the ISO year, which is the answer or one off it; the bound covers the ~7 years ΔT
// displaces the seasons at the ends of the range, past which the nearest table answers.
func (m meridian) fromEpochDay(e int) calDate {
	y := isoFromCivilDays(e).year
	t := m.yearTable(y)
	for i := 0; i < 24; i++ {
		switch {
		case e < t.starts[1]:
			y--
		case e >= t.starts[t.count+1]:
			y++
		default:
			month := t.count
			for k := 1; k <= t.count; k++ {
				if t.starts[k] > e {
					month = k - 1
					break
				}
			}
			return calDate{year: y, month: month, day: e - t.starts[month] + 1}
		}
		t = m.yearTable(y)
	}
	return calDate{year: y, month: 1, day: e - t.starts[1] + 1}
}

func (m meridian) epochDayOf(d calDate) int {
	t := m.yearTable(d.year)
	month := d.month
	if month < 1 {
		month = 1
	} else if month > t.count {
		month = t.count
	}
	return t.starts[month] + d.day - 1
}

// ── month codes ─────────────────────────────────────────────────────────────────────

// monthCodeAt maps an ordinal to its code. A leap month carries the number of the month it FOLLOWS
// plus "L", and every ordinal past it names the month one number lower than itself.
func (t lunisolarYear) monthCodeAt(month int) string {
	if t.leap != 0 {
		switch {
		case month == t.leap:
			return "M" + padInt(t.leap-1, 2) + "L"
		case month > t.leap:
			return "M" + padInt(month-1, 2)
		}
	}
	return "M" + padInt(month, 2)
}

// ordinalOfPlain is the ordinal of the ordinary (non-leap) month numbered n: n itself, or one more
// when a leap month has already been inserted ahead of it.
func (t lunisolarYear) ordinalOfPlain(n int) int {
	if t.leap != 0 && t.leap <= n {
		return n + 1
	}
	return n
}

// monthIndex is the inverse of monthCodeAt: a parsed code to the ordinal it has in this year.
//
// `exact` is false when the code is one this calendar has but that YEAR does not (a leap code in a year
// lacking it). The constrained substitute is the ordinary month of the SAME number, so "M04L" constrains
// BACKWARD to "M04": pinned by PlainYearMonth/from/reference-day-chinese.js and until/leap-months-chinese.js
// (2001-M04L → 2000-M04 must be exactly -1y).
//
// `ok` is false for a code the calendar never has: any number outside 1–12, in particular M13
// (invalid-month-code-m13).
func (t lunisolarYear) monthIndex(n int, leap bool) (month int, exact, ok bool) {
	if n < 1 || n > 12 {
		return 0, false, false
	}
	if leap {
		if t.leap == n+1 {
			return t.leap, true, true
		}
		return t.ordinalOfPlain(n), false, true
	}
	return t.ordinalOfPlain(n), true, true
}

// codeOrder places an ordinal on a scale that orders month CODES, with a leap month strictly between
// its own number and the next. Doubling leaves the odd positions free for the leap months. It is the
// final tiebreak in lunisolarSurpasses — see there.
func (t lunisolarYear) codeOrder(month int) int {
	if t.leap != 0 {
		switch {
		case month == t.leap:
			return 2*(t.leap-1) + 1
		case month > t.leap:
			return 2 * (month - 1)
		}
	}
	return 2 * month
}

// ── absolute month numbering ────────────────────────────────────────────────────────
//
// A month span cannot be balanced against a constant month count, so — as in hebrew — a month step is
// plain addition on a running index: here the LUNATION NUMBER of the month's own conjunction.

func (m meridian) absMonth(y, month int) int {
	t := m.yearTable(y)
	if month < 1 {
		month = 1
	} else if month > t.count {
		month = t.count
	}
	return nearestNewMoonIndex(m.midnight(t.starts[month]) + 0.5)
}

// yearMonthOf inverts absMonth: the month with that lunation index begins on the local day of that
// conjunction, and converting that day names it.
func (m meridian) yearMonthOf(abs int) (year, month int) {
	cd := m.fromEpochDay(m.dayOf(nthNewMoon(abs)))
	return cd.year, cd.month
}

// amod is the 1-based modulus: like mod, but returns n rather than 0 for an exact multiple.
func amod(a, n int) int {
	if r := mod(a, n); r != 0 {
		return r
	}
	return n
}
