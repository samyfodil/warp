package runtime

// The Coptic calendar ("coptic") — and the shared Alexandrian year structure it is the archetype of.
//
// An Alexandrian year is 13 months: twelve of exactly 30 days, then a short intercalary ("epagomenal")
// month of 5 days, 6 in a leap year. A leap year is every year ≡ 3 (mod 4) — the Julian rule, one year
// out of phase with it, so the leap day is added at the END of the year that PRECEDES a Julian leap year.
// Nothing about that structure varies between the three calendars built on it (coptic, ethiopic,
// ethioaa); they differ only in where year 1 starts and in how their eras number years, so all three
// share the conversion below, parameterised by the epoch day of their own 1-01-01.
//
// Coptic year 1 begins on 29 August 284 (Julian), the accession of Diocletian — the "Era of Martyrs",
// era code "am", the calendar's only era and open-ended in both directions (era year == arithmetic year,
// including zero and negative ones).

// copticEpochDays is the epoch day of coptic 1-01-01 (R.D. 103605, i.e. 284-08-29 Julian).
const copticEpochDays = -615558

// alexandrianLeap is the Julian-style leap rule, phase-shifted: the leap day lands at the end of a year
// ≡ 3 (mod 4). mod (not %) so it holds for negative years too.
func alexandrianLeap(year int) bool { return mod(year, 4) == 3 }

func alexandrianYearLength(year int) int {
	if alexandrianLeap(year) {
		return 366
	}
	return 365
}

// alexandrianMonthLength: 30 days for months 1–12, and 5 (6 in a leap year) for the epagomenal 13th.
func alexandrianMonthLength(year, month int) int {
	if month <= 12 {
		return 30
	}
	if alexandrianLeap(year) {
		return 6
	}
	return 5
}

// alexandrianToISO maps an Alexandrian date to its epoch day and back out as ISO. Days from year 1 to
// year y is 365*(y-1) + floor(y/4): floor (not truncation) so the count of intervening leap years stays
// right below year 1.
func alexandrianToISO(d calDate, epoch int) isoDate {
	return isoFromCivilDays(epoch + 365*(d.year-1) + floorDiv(d.year, 4) + 30*(d.month-1) + d.day - 1)
}

// alexandrianFromISO inverts it. The 4-year cycle is a fixed 1461 days laid out 365/365/366/365 (the
// leap year is the THIRD of the cycle, since year 1 ≡ 1 mod 4 and leap years are ≡ 3), so the year is a
// division plus a table lookup rather than a search — exact for the whole ±10^8-day Temporal range.
func alexandrianFromISO(d isoDate, epoch int) calDate {
	n := daysFromCivil(d.year, d.month, d.day) - epoch
	cycle, rem := floorDiv(n, 1461), mod(n, 1461)
	var slot, doy int
	switch {
	case rem < 365:
		slot, doy = 0, rem
	case rem < 730:
		slot, doy = 1, rem-365
	case rem < 1096:
		slot, doy = 2, rem-730
	default:
		slot, doy = 3, rem-1096
	}
	// Every month but the last is exactly 30 days, so the day-of-year splits by plain division; the
	// epagomenal days (doy 360..365) fall out as month 13 on their own.
	return calDate{year: 4*cycle + slot + 1, month: doy/30 + 1, day: doy%30 + 1}
}

var copticCalendar = calendar{
	id:           "coptic",
	eras:         []eraSpec{{code: "am", sign: 1, offset: 0, from: -1 << 62}},
	fromISO:      func(d isoDate) calDate { return alexandrianFromISO(d, copticEpochDays) },
	toISO:        func(d calDate) isoDate { return alexandrianToISO(d, copticEpochDays) },
	monthsInYear: func(int) int { return 13 },
	daysInMonth:  alexandrianMonthLength,
	daysInYear:   alexandrianYearLength,
	leap:         alexandrianLeap,
}
