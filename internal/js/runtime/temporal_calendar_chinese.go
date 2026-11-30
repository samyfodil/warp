package runtime

// The chinese and dangi calendars — the Temporal surface over the lunisolar machinery in
// temporal_calendar_lunisolar.go.
//
// Neither has ERAS: the year Temporal reports is the arithmetic year, which for these calendars is
// simply the ISO year the calendar year begins in (2025 is 2025). The 60-year sexagenary cycle and
// the 2637 BCE epoch that ICU counts from are naming conventions, not part of this field space —
// arithmetic-year.js pins "we just test that we get back the same arithmetic year we gave", and
// calendar-invalid-era.js requires a bogus `era` to be IGNORED rather than rejected.
//
// Structurally this is hebrew: 12 or 13 months, a leap month with an "L" code, ordinals that shift
// when it is inserted. So the arithmetic has hebrew's shape — a year step carries the month CODE, a
// month step runs on an absolute month index, and the difference needs a FOUR-WAY ordering whose last
// tiebreak is the code. Two things differ, and both are load-bearing:
//
//  1. THE LEAP MONTH CAN FOLLOW ANY MONTH. hebrew's is always Adar I; here "M04L" and "M09L" are both
//     real, so the code→ordinal map is parameterised by the year's leap position rather than fixed.
//  2. A LEAP CODE CONSTRAINS BACKWARD. hebrew's M05L falls back to M06, the month AFTER it; here M04L
//     falls back to M04, the month it FOLLOWS. See lunisolarYear.monthIndex.

import "strconv"

// ── month-code plumbing ─────────────────────────────────────────────────────────────

func (m meridian) monthCodeAt(year, month int) string {
	return m.yearTable(year).monthCodeAt(month)
}

func (m meridian) monthIndex(year, n int, leap bool) (month int, exact, ok bool) {
	return m.yearTable(year).monthIndex(n, leap)
}

// carryMonth re-resolves an ordinal month of `from` into the year `to`, BY CODE — what a year step
// means in a leap-month calendar. `exact` is false when `to` has no such month and the ordinary month
// of the same number was substituted.
func (m meridian) carryMonth(from, month, to int) (int, bool) {
	n, leap, _ := parseCalMonthCode(m.monthCodeAt(from, month))
	mo, exact, _ := m.monthIndex(to, n, leap)
	return mo, exact
}

// ── arithmetic ──────────────────────────────────────────────────────────────────────

// stepYM is the year+month step both halves of the arithmetic share: years move the month CODE into
// the new year, then months move the absolute month index. The day is carried untouched — the caller
// constrains it once, at the end, exactly as calAddYM does for every other calendar.
func (m meridian) stepYM(cd calDate, years, months int) (calDate, bool) {
	y := cd.year + years
	mo, exact := m.carryMonth(cd.year, cd.month, y)
	if months != 0 {
		y, mo = m.yearMonthOf(m.absMonth(y, mo) + months)
	}
	return calDate{year: y, month: mo, day: cd.day}, exact
}

// regulate clamps a day into its month. stepYM always lands on a real month, so unlike
// regulateCalDate there is no ordinal to bring into range here.
func (m meridian) regulate(d calDate) calDate {
	t := m.yearTable(d.year)
	if d.month < 1 {
		d.month = 1
	} else if d.month > t.count {
		d.month = t.count
	}
	switch dim := t.starts[d.month+1] - t.starts[d.month]; {
	case d.day < 1:
		d.day = 1
	case d.day > dim:
		d.day = dim
	}
	return d
}

// addYM is the calendar's calAddYM: stepYM with the day constrained, ignoring whether the year step
// had to substitute a month. It is the ONE definition of "+ P<n>Y<m>M" that dateAdd, dateUntil and
// the rounding engine's calAddDateRaw all reach, so they cannot disagree.
func (m meridian) addYM(cd calDate, years, months int) (calDate, bool) {
	s, exact := m.stepYM(cd, years, months)
	return m.regulate(s), exact
}

// dateAdd is CalendarDateAdd. It differs from the generic one in exactly one observable way: the YEAR
// step can land on a month that does not exist, and "reject" must report that. 2012-M04L is ordinal
// 5; a year later 2013 has no leap month at all, so `.add({years: 1}, {overflow: "reject"})` throws
// even though ordinal 5 is a perfectly good month of 2013 — leap-month-chinese-numerical-months.js
// exists for implementations that check the ordinal instead.
func (m meridian) dateAdd(vm *VM, d isoDate, years, months, weeks, days int, overflow string) (isoDate, error) {
	e := daysFromCivil(d.year, d.month, d.day)
	step, exact := m.stepYM(m.fromEpochDay(e), years, months)
	if !exact && overflow == "reject" {
		return isoDate{}, vm.throwRange("the " + m.id + " calendar has no such month in year " + strconv.Itoa(step.year))
	}
	t := m.yearTable(step.year)
	if overflow == "reject" && step.month >= 1 && step.month <= t.count &&
		step.day > t.starts[step.month+1]-t.starts[step.month] {
		return isoDate{}, vm.throwRange("date out of range")
	}
	out := isoFromCivilDays(m.epochDayOf(m.regulate(step)) + days + weeks*7)
	if !isoDateWithinLimits(out) {
		return isoDate{}, vm.throwRange("date out of range")
	}
	return out, nil
}

// surpasses asks whether a probe — date1 carried `years` years forward — lies PAST date2 in the
// direction of travel, which is what stops the year step. Like hebrewSurpasses it compares a RAW
// tuple: the probe's day is date1's own, unclamped, so a day that does not exist in the probed month
// already counts as past the last day that does.
//
// The ordering is (year, ORDINAL, day, CODE) — the code breaks a tie the day did not, and NOT the
// other way round. Both halves are pinned by until/leap-months-chinese.js and they pull in opposite
// directions:
//
//   - 2001-M04L-01 → 2002-M04-01 is 12 months, "not 1y", while 2001-M04L-01 → 2000-M04-01 IS -1y.
//     Both probes constrain M04L onto M04 and land exactly on the end date, so an ordering stopping
//     at the ordinal would call them both a whole year. The code breaks the tie ASYMMETRICALLY:
//     M04L sorts AFTER M04, so the forward probe has already gone past the end while the backward
//     one has not.
//   - 2001-M04L-01 → 2002-M05-01 is 1y 1mo: the probe lands on 2002-M04, an ordinal short of the end,
//     so the year step stands and one month is left over.
//
// `probeOrder` is the probe's month CODE position, which is NOT the code order of the ordinal it
// landed on: the probe's ordinal is the one its code takes in the year it landed in, while the code
// itself came from the year it started in.
func (m meridian) surpasses(sign int, probe, end calDate, probeOrder int) bool {
	cmp := 0
	switch {
	case probe.year != end.year:
		cmp = sgn(probe.year - end.year)
	case probe.month != end.month:
		cmp = sgn(probe.month - end.month)
	case probe.day != end.day:
		cmp = sgn(probe.day - end.day)
	default:
		cmp = sgn(probeOrder - m.yearTable(end.year).codeOrder(end.month))
	}
	return cmp == sign
}

// dateUntil is CalendarDateUntil. Same shape as calDateUntilCore — one exact year move, one exact
// month move, each corrected by at most one unit, then the leftover days — but both moves are
// re-derived for a variable month count: the year move carries the month CODE and the month delta is
// a difference of absolute month indices rather than a multiple of a fixed count.
func (m meridian) dateUntil(d1, d2 isoDate, largest tunit) (years, months, weeks, days int) {
	e1 := daysFromCivil(d1.year, d1.month, d1.day)
	e2 := daysFromCivil(d2.year, d2.month, d2.day)

	if largest == uDay || largest == uWeek {
		total := e2 - e1
		if largest == uWeek {
			weeks, days = total/7, total%7
		} else {
			days = total
		}
		return
	}
	sign := sgn(e2 - e1)
	if sign == 0 {
		return
	}
	f1, f2 := m.fromEpochDay(e1), m.fromEpochDay(e2)

	if largest == uYear {
		years = f2.year - f1.year
		py := f1.year + years
		pm, _ := m.carryMonth(f1.year, f1.month, py)
		if m.surpasses(sign, calDate{py, pm, f1.day}, f2, m.yearTable(f1.year).codeOrder(f1.month)) {
			years -= sign
		}
	}

	// months: from the year step's landing month to date2's own, on the absolute index, still
	// carrying date1's ORIGINAL day — never a constrained intermediate's.
	iy := f1.year + years
	im, _ := m.carryMonth(f1.year, f1.month, iy)
	months = m.absMonth(f2.year, f2.month) - m.absMonth(iy, im)
	if sgn(f1.day-f2.day) == sign {
		months -= sign
	}

	land, _ := m.addYM(f1, years, months)
	days = e2 - m.epochDayOf(land)
	return
}

// ── the PlainMonthDay reference date ────────────────────────────────────────────────

// leapRefYear is Table 6 of the Intl.Era-monthcode proposal: the calendar year whose LEAP month of a
// given code the spec pins a PlainMonthDay's reference date to. It is normative data — the analogue
// of the ISO calendar's reference year 1972 — not a fit to observed test values, and every entry is
// checked against this file's own astronomy by TestLunisolarSpecReferenceYears.
//
// It exists because a plain "latest occurrence at or before ISO 1972" search gives the WRONG answer
// here, in both directions. M02L last fell in 1947, 25 years back — reachable, but M09L, M10L and
// M11L did not occur at all between 1900 and 1972, and searching further back leaves the window in
// which the calendar can be computed accurately at all. The spec therefore names a nearby occurrence
// instead (2014, 1984, 2033 — all AFTER 1972), and the tests explicitly refuse the backward answers
// 1832, 1870 and 1813 that a naive search would return.
//
// A "—" entry (absent here) means the pair is not known to occur in the accurately-computable range:
// the code then constrains to its ordinary month, or rejects. That is why M01L and M12L have no row
// at all, and why the day-30 column is so much sparser than the day-1-to-29 one — a 30-day M02L is
// perfectly legal in principle and simply never happens in range.
//
// The table is shared: dangi's leap months fall in the same years as chinese's for every code here,
// which is what the dangi tests mean by "these reference years happen to be identical".
var leapRefYearDays1To29 = map[string]int{
	"M02L": 1947, "M03L": 1966, "M04L": 1963, "M05L": 1971, "M06L": 1960,
	"M07L": 1968, "M08L": 1957, "M09L": 2014, "M10L": 1984, "M11L": 2033,
}

var leapRefYearDay30 = map[string]int{
	"M03L": 1955, "M04L": 1944, "M05L": 1952, "M06L": 1941, "M07L": 1938,
}

// lunisolarMonthDayRef is NonISOMonthDayToISOReferenceDate for chinese and dangi.
//
// The day is clamped to the longest a month ever is (30) first, because the table is consulted per
// DAY: a code with a 29-day-only leap month has a reference year for days 1–29 and none for day 30.
// When the table has no entry the leap marker is dropped and the ordinary month answers — so
// {monthCode: "M02L", day: 30} is M02-30, not a RangeError, unless overflow is "reject".
func lunisolarMonthDayRef(vm *VM, c *calendar, m meridian, code string, day int, overflow string) (isoDate, error) {
	n, leap, ok := parseCalMonthCode(code)
	if !ok || n < 1 || n > 12 {
		return isoDate{}, vm.throwRange("invalid monthCode '" + code + "'")
	}
	if day > 30 {
		if overflow == "reject" {
			return isoDate{}, vm.throwRange("month-day out of range")
		}
		day = 30
	}
	if leap {
		tab := leapRefYearDays1To29
		if day == 30 {
			tab = leapRefYearDay30
		}
		if y, has := tab[code]; has {
			mo, exact, valid := m.monthIndex(y, n, true)
			if valid && exact {
				return isoFromCivilDays(m.epochDayOf(calDate{y, mo, day})), nil
			}
		}
		// No tabulated year: the leap month is not known to occur with this day in the computable
		// range, so the code constrains to the ordinary month it follows.
		if overflow == "reject" {
			return isoDate{}, vm.throwRange("month-day out of range")
		}
		code = "M" + padInt(n, 2)
	}
	// An ordinary month code needs no table: it occurs every year, so the generic "latest occurrence
	// at or before ISO 1972-12-31" search finds it, walking back only as far as the last year whose
	// month was long enough (chinese M03-30 is 1966).
	return vm.calMonthDayRefSearch(c, code, day, overflow)
}

// ── the calendars ───────────────────────────────────────────────────────────────────

func lunisolarCalendar(m meridian) calendar {
	return calendar{
		id:           m.id,
		fromISO:      func(d isoDate) calDate { return m.fromEpochDay(daysFromCivil(d.year, d.month, d.day)) },
		toISO:        func(d calDate) isoDate { return isoFromCivilDays(m.epochDayOf(d)) },
		monthsInYear: func(y int) int { return m.yearTable(y).count },
		daysInMonth: func(y, mo int) int {
			t := m.yearTable(y)
			if mo < 1 || mo > t.count {
				return 0
			}
			return t.starts[mo+1] - t.starts[mo]
		},
		daysInYear: func(y int) int {
			t := m.yearTable(y)
			return t.starts[t.count+1] - t.starts[1]
		},
		leap:        func(y int) bool { return m.yearTable(y).count == 13 },
		monthCodeAt: m.monthCodeAt,
		monthIndex:  m.monthIndex,
		addYM:       m.addYM,
		dateAdd:     m.dateAdd,
		dateUntil:   m.dateUntil,
		monthDayRef: func(vm *VM, c *calendar, code string, day int, overflow string) (isoDate, error) {
			return lunisolarMonthDayRef(vm, c, m, code, day, overflow)
		},
	}
}

var (
	chineseCalendar = lunisolarCalendar(chineseMeridian)
	dangiCalendar   = lunisolarCalendar(dangiMeridian)
)
