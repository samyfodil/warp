package runtime

import "strconv"

// The Hebrew ("hebrew") calendar — arithmetic (molad plus four postponements), not observational.
//
// Lunisolar: a 19-year Metonic cycle with 7 leap years that gain ADAR I before Adar (hebrewLeap,
// hebrewMonthsElapsed). A year's length is the gap between two Rosh Hashanahs after the dechiyot
// (hebrewNewYear): six lengths, the variation absorbed by Cheshvan and Kislev.
// Temporal names months by CODE: Adar I is "M05L", Adar / Adar II is "M06", so in a leap year ordinals
// past 6 are one past their code number (hebrewMonthCodeAt / hebrewMonthIndex).
//
// The month count alternates 12/13 and the ordinal is not stable across a year step, so this calendar
// cannot use the generic arithmetic in temporal_calendar_arith.go: years step on the month CODE, months
// on a running absolute month index.

// ── the Metonic cycle ───────────────────────────────────────────────────────────────
//
// Leap years are the positions in the 19-year cycle at which 7y+1 wraps, i.e. mod(7y+1, 19) < 7 — the
// standard closed form of "insert a 13th month whenever the accumulated lunar shortfall exceeds a
// month". mod (not %) so it holds for year 0 and below, which the calendar is defined for.
func hebrewLeap(year int) bool { return mod(7*year+1, 19) < 7 }

// hebrewMonthsElapsed is the number of months from the molad of Tishri of year 1 to that of `year`:
// 235 per complete cycle, then 12 per elapsed year of the current cycle plus one for each leap year
// already passed in it. floorDiv/mod throughout so it stays exact for negative years.
func hebrewMonthsElapsed(year int) int {
	c, y := floorDiv(year-1, 19), mod(year-1, 19)
	return 235*c + 12*y + floorDiv(7*y+1, 19)
}

// ── the molad and the four dechiyot ─────────────────────────────────────────────────

// A halakim ("part") is 1/1080 of an hour, the unit the molad is defined in.
const (
	hebrewPartsPerHour = 1080
	hebrewPartsPerDay  = 24 * hebrewPartsPerHour // 25920
	// The mean lunation, 29d 12h 793p — the value Hillel II's calendar is built on.
	hebrewLunation = 29*hebrewPartsPerDay + 12*hebrewPartsPerHour + 793
	// BaHaRaD: the molad of Tishri of year 1 fell on day 2 (Monday) at 5h 204p. Counted from the start
	// of the Sunday that begins that week, so day/hebrewPartsPerDay mod 7 IS the weekday, 0 == Sunday.
	hebrewMoladEpoch = 1*hebrewPartsPerDay + 5*hebrewPartsPerHour + 204
	// hebrewEpochDays is the epoch day of the Sunday day 0 above (≡ 3 mod 7; epoch day 0 is a Thursday).
	hebrewEpochDays = -2092591
)

// hebrewMolad returns the mean conjunction that opens hebrew `year`, split into whole days since the
// epoch Sunday and halakim into that day.
func hebrewMolad(year int) (day, parts int) {
	t := hebrewMoladEpoch + hebrewLunation*hebrewMonthsElapsed(year)
	return floorDiv(t, hebrewPartsPerDay), mod(t, hebrewPartsPerDay)
}

// hebrewNewYear is the epoch day of 1 Tishri (Rosh Hashanah): the molad moved by the four dechiyot.
//
//  1. MOLAD ZAKEIN — a molad at or after midday (18h == 19440p) belongs to the next day.
//  2. GaTaRaD — in a COMMON year a molad on Tuesday at or after 9h 204p would force the FOLLOWING year
//     to start on a forbidden day, so this one moves instead.
//  3. BeTuTaKaPoT — a molad on Monday at or after 15h 589p, in the year AFTER a leap year, would make
//     the year just ended too short; move it.
//  4. LO ADU ROSH — Rosh Hashanah never falls on Sunday, Wednesday or Friday; if it would, add a day.
//
// Rules 1–3 are exclusive and checked against the molad; rule 4 against the result.
func hebrewNewYear(year int) int {
	day, parts := hebrewMolad(year)
	switch {
	case parts >= 19440: // 1. molad zakein — at or after midday
		day++
	case mod(day, 7) == 2 && parts >= 9924 && !hebrewLeap(year): // 2. GaTaRaD — Tuesday, common year
		day++
	case mod(day, 7) == 1 && parts >= 16789 && hebrewLeap(year-1): // 3. BeTuTaKaPoT — Monday after a leap year
		day++
	}
	if w := mod(day, 7); w == 0 || w == 3 || w == 5 { // 4. lo ADU rosh — not Sunday, Wednesday, Friday
		day++
	}
	return hebrewEpochDays + day
}

func hebrewYearLength(year int) int { return hebrewNewYear(year+1) - hebrewNewYear(year) }

// hebrewMonthCount is 13 in a leap year (Adar I is the extra), 12 otherwise.
func hebrewMonthCount(year int) int {
	if hebrewLeap(year) {
		return 13
	}
	return 12
}

// hebrewYearKind is -1 for a deficient year, 0 for a regular one and +1 for a complete one. A regular
// year alternates 30/29 from Tishri and runs 354 days (384 with Adar I); the dechiyot can move the next
// Rosh Hashanah one day either way, and that single day is what Cheshvan and Kislev absorb.
func hebrewYearKind(year int) int {
	regular := 354
	if hebrewLeap(year) {
		regular = 384
	}
	return hebrewYearLength(year) - regular
}

// hebrewMonthLength gives the length of an ORDINAL month. Every month is fixed at 29 or 30 days except
// Cheshvan (2) and Kislev (3), which between them absorb the ±1 day a year's dechiyot can cost: a
// deficient year shortens Kislev, a complete year lengthens Cheshvan. That variation is independent of
// the leap month, so it is the same test in a 12- and a 13-month year.
func hebrewMonthLength(year, month int) int {
	switch month {
	case 1: // Tishri
		return 30
	case 2: // Cheshvan — 30 only in a complete year
		if hebrewYearKind(year) > 0 {
			return 30
		}
		return 29
	case 3: // Kislev — 29 only in a deficient year
		if hebrewYearKind(year) < 0 {
			return 29
		}
		return 30
	case 4: // Tevet
		return 29
	case 5: // Shevat
		return 30
	}
	if hebrewLeap(year) {
		switch month {
		case 6: // Adar I — the leap month, always 30
			return 30
		case 7: // Adar II
			return 29
		}
		month-- // ordinals past Adar II line up with a common year's
	}
	// Adar 29, Nisan 30, Iyar 29, Sivan 30, Tamuz 29, Av 30, Elul 29 — alternating from month 6.
	if month%2 == 0 {
		return 29
	}
	return 30
}

// hebrewDaysBeforeMonth is the day-of-year offset of the first of an ordinal month.
func hebrewDaysBeforeMonth(year, month int) int {
	n := 0
	for m := 1; m < month; m++ {
		n += hebrewMonthLength(year, m)
	}
	return n
}

// ── conversion ──────────────────────────────────────────────────────────────────────

func hebrewToISO(d calDate) isoDate {
	return isoFromCivilDays(hebrewNewYear(d.year) + hebrewDaysBeforeMonth(d.year, d.month) + d.day - 1)
}

func hebrewFromISO(d isoDate) calDate {
	e := daysFromCivil(d.year, d.month, d.day)
	// The estimate is exact up to the jitter of the leap distribution (a few weeks); the corrections are
	// loops so the bound is a property of the code.
	y := floorDiv((e-hebrewEpochDays)*19*hebrewPartsPerDay, 235*hebrewLunation) + 1
	for hebrewNewYear(y) > e {
		y--
	}
	for hebrewNewYear(y+1) <= e {
		y++
	}
	doy, m := e-hebrewNewYear(y), 1
	for m < hebrewMonthCount(y) && doy >= hebrewDaysBeforeMonth(y, m+1) {
		m++
	}
	return calDate{year: y, month: m, day: doy - hebrewDaysBeforeMonth(y, m) + 1}
}

// ── month codes ─────────────────────────────────────────────────────────────────────

// hebrewMonthCodeAt maps an ordinal month to its code. In a leap year ordinal 6 is Adar I ("M05L") and
// every ordinal past it names the month one number lower than itself.
func hebrewMonthCodeAt(year, month int) string {
	if hebrewLeap(year) {
		switch {
		case month == 6:
			return "M05L"
		case month > 6:
			return "M" + padInt(month-1, 2)
		}
	}
	return "M" + padInt(month, 2)
}

// hebrewMonthIndex is the inverse: a parsed month code to the ordinal it has in `year`.
//
// `exact` is false when the code names a month that year does not have — only ever "M05L" in a common
// year — and the ordinal returned is then the CONSTRAINED substitute, Adar (which is ordinal 6, the same
// ordinal Adar I would have had). `ok` is false when the code is not one this calendar ever has: only
// M05 takes a leap marker, and the codes stop at M12 even though a leap year has THIRTEEN months
// (test262's invalid-month-codes-hebrew.js checks M13 in a leap year specifically).
func hebrewMonthIndex(year, n int, leap bool) (month int, exact, ok bool) {
	if leap {
		if n != 5 {
			return 0, false, false
		}
		return 6, hebrewLeap(year), true
	}
	if n < 1 || n > 12 {
		return 0, false, false
	}
	if hebrewLeap(year) && n >= 6 {
		return n + 1, true, true
	}
	return n, true, true
}

// hebrewCodeOrder places an ordinal month on a scale that orders month CODES, with Adar I between M05
// and M06 in every year. Doubling leaves room for the leap month to sit strictly between its neighbours.
// It is the tiebreak in hebrewSurpasses — see there for why an ordering by code alone is not enough.
func hebrewCodeOrder(year, month int) int {
	if hebrewLeap(year) {
		switch {
		case month == 6:
			return 2*5 + 1
		case month > 6:
			return 2 * (month - 1)
		}
	}
	return 2 * month
}

// ── absolute month numbering ────────────────────────────────────────────────────────
//
// A month span cannot be balanced arithmetically against a constant month count, because the count
// alternates 12/13. Instead every month gets a running index from the calendar's start — the same
// hebrewMonthsElapsed the Metonic cycle is built from — and a month step is plain addition there.

func hebrewAbsMonth(year, month int) int { return hebrewMonthsElapsed(year) + month - 1 }

func hebrewYearMonthOf(abs int) (year, month int) {
	year = floorDiv(19*abs, 235) + 1
	for hebrewMonthsElapsed(year) > abs {
		year--
	}
	for hebrewMonthsElapsed(year+1) <= abs {
		year++
	}
	return year, abs - hebrewMonthsElapsed(year) + 1
}

// ── arithmetic ──────────────────────────────────────────────────────────────────────

// hebrewCarryMonth re-resolves an ordinal month of `from` into the year `to`, BY CODE. This is what a
// year step means in a leap-month calendar: `+1 year` from Adar I of a leap year is the same NAMED
// month of the next year, and if that year has no Adar I the result is constrained to Adar (exact is
// then false, which is what an overflow of "reject" reports on).
func hebrewCarryMonth(from, month, to int) (int, bool) {
	n, leap, _ := parseCalMonthCode(hebrewMonthCodeAt(from, month))
	m, exact, _ := hebrewMonthIndex(to, n, leap)
	return m, exact
}

// hebrewStepYM is the year+month step both halves of the arithmetic share: years move the month CODE
// into the new year, then months move the absolute month index. The day is carried untouched — the
// caller constrains it once, at the end, exactly as calAddYM does for every other calendar.
func hebrewStepYM(cd calDate, years, months int) (calDate, bool) {
	y := cd.year + years
	m, exact := hebrewCarryMonth(cd.year, cd.month, y)
	if months != 0 {
		y, m = hebrewYearMonthOf(hebrewAbsMonth(y, m) + months)
	}
	return calDate{year: y, month: m, day: cd.day}, exact
}

// hebrewRegulate clamps a day into its month. hebrewStepYM always lands on a real month, so unlike
// regulateCalDate there is no ordinal to bring into range here.
//
// It is spelled out rather than reached through hebrewCalendar because everything the calendar's own
// initializer names must not name the calendar back — Go would call that an initialization cycle.
func hebrewRegulate(d calDate) calDate {
	switch dim := hebrewMonthLength(d.year, d.month); {
	case d.day < 1:
		d.day = 1
	case d.day > dim:
		d.day = dim
	}
	return d
}

func hebrewEpochDaysOf(d calDate) int {
	iso := hebrewToISO(d)
	return daysFromCivil(iso.year, iso.month, iso.day)
}

// hebrewAddYM is the calendar's calAddYM: hebrewStepYM with the day constrained, ignoring whether the
// year step had to substitute a month. It is the ONE definition of "+ P<n>Y<m>M" that hebrewDateAdd,
// hebrewDateUntil and the rounding engine's calAddDateRaw all reach, so they cannot disagree.
func hebrewAddYM(cd calDate, years, months int) (calDate, bool) {
	s, exact := hebrewStepYM(cd, years, months)
	return hebrewRegulate(s), exact
}

// hebrewDateAdd is CalendarDateAdd. It differs from the generic one in exactly one observable way: the
// YEAR step can land on a month that does not exist, and "reject" must report that. `{year: 5000,
// month: 6}` is Adar I; a year later there is no Adar I, so `.add({years: 1}, {overflow: "reject"})`
// throws even though ordinal 6 is a perfectly good month of the target year — test262's
// leap-month-hebrew-numerical-months.js exists for implementations that check the ordinal instead.
func hebrewDateAdd(vm *VM, d isoDate, years, months, weeks, days int, overflow string) (isoDate, error) {
	step, exact := hebrewStepYM(hebrewFromISO(d), years, months)
	if !exact && overflow == "reject" {
		return isoDate{}, vm.throwRange("the hebrew calendar has no leap month in year " + strconv.Itoa(step.year))
	}
	if overflow == "reject" && step.day > hebrewMonthLength(step.year, step.month) {
		return isoDate{}, vm.throwRange("date out of range")
	}
	out := isoFromCivilDays(hebrewEpochDaysOf(hebrewRegulate(step)) + days + weeks*7)
	if !isoDateWithinLimits(out) {
		return isoDate{}, vm.throwRange("date out of range")
	}
	return out, nil
}

// hebrewSurpasses asks whether a probe — date1 carried `years` years forward — lies PAST date2 in the
// direction of travel, which stops the year step. Like calSurpasses's `clamp = false` branch it compares
// a RAW tuple: the probe's day is date1's own, unclamped.
//
// The ordering is (year, ORDINAL, day, CODE): the code breaks a tie the day did not, and M05L sorts
// before M06. Pinned by test262:
//   - 5784-M05L-01 → 5783-M06-01 is -12 months, not -1y, while → 5785-M06-01 is +1y
//     (until/leap-months-hebrew.js)
//   - 5784-M05L-30 → 5785-M06-29 is 12 months 29 days: day 30 does not exist in Adar, and that
//     overshoot outranks the code's -1 (until/wrapping-at-end-of-month-hebrew.js)
//
// `probeOrder` is the probe's month CODE position, not hebrewCodeOrder(probe.year, probe.month): the
// ordinal is the one its code takes in the landing year, the code came from the starting year.
func hebrewSurpasses(sign int, probe, end calDate, probeOrder int) bool {
	cmp := 0
	switch {
	case probe.year != end.year:
		cmp = sgn(probe.year - end.year)
	case probe.month != end.month:
		cmp = sgn(probe.month - end.month)
	case probe.day != end.day:
		cmp = sgn(probe.day - end.day)
	default:
		cmp = sgn(probeOrder - hebrewCodeOrder(end.year, end.month))
	}
	return cmp == sign
}

// hebrewDateUntil is CalendarDateUntil. Same shape as calDateUntilCore — one exact year move, one exact
// month move, each corrected by at most one unit, then the leftover days — but both moves are re-derived
// for a variable month count: the year move carries the month CODE (hebrewCarryMonth) and the month
// delta is a difference of absolute month indices rather than a multiple of a fixed count.
func hebrewDateUntil(d1, d2 isoDate, largest tunit) (years, months, weeks, days int) {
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
	f1, f2 := hebrewFromISO(d1), hebrewFromISO(d2)

	if largest == uYear {
		years = f2.year - f1.year
		py := f1.year + years
		pm, _ := hebrewCarryMonth(f1.year, f1.month, py)
		if hebrewSurpasses(sign, calDate{py, pm, f1.day}, f2, hebrewCodeOrder(f1.year, f1.month)) {
			years -= sign
		}
	}

	// months: from the year step's landing month to date2's own, on the absolute index, still carrying
	// date1's ORIGINAL day — never a constrained intermediate's.
	iy := f1.year + years
	im, _ := hebrewCarryMonth(f1.year, f1.month, iy)
	months = hebrewAbsMonth(f2.year, f2.month) - hebrewAbsMonth(iy, im)
	if sgn(f1.day-f2.day) == sign {
		months -= sign
	}

	land, _ := hebrewAddYM(f1, years, months)
	days = e2 - hebrewEpochDaysOf(land)
	return
}

// ── the calendar ────────────────────────────────────────────────────────────────────
//
// One era, "am" (anno mundi), open-ended in both directions: the era year IS the arithmetic year,
// including zero and negative ones (test262's non-positive-single-era-year.js checks exactly that).
var hebrewCalendar = calendar{
	id:           "hebrew",
	eras:         []eraSpec{{code: "am", sign: 1, offset: 0, from: -1 << 62}},
	fromISO:      hebrewFromISO,
	toISO:        hebrewToISO,
	monthsInYear: hebrewMonthCount,
	daysInMonth:  hebrewMonthLength,
	daysInYear:   hebrewYearLength,
	leap:         hebrewLeap,
	monthCodeAt:  hebrewMonthCodeAt,
	monthIndex:   hebrewMonthIndex,
	addYM:        hebrewAddYM,
	dateAdd:      hebrewDateAdd,
	dateUntil:    hebrewDateUntil,
}
