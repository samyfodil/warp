package runtime

// The Solar Hijri ("persian") calendar.
//
// Farvardin through Shahrivar 31 days, Mehr through Bahman 30, Esfand 29 (30 in a leap year), on a
// 33-year cycle with 8 leap years — the arithmetic approximation CLDR and ICU define. Both halves come
// from one expression, so they cannot disagree:
//
//	leap years strictly before year y ......... floor((8y + 21) / 33)
//	y itself is leap .......................... (25y + 11) mod 33 < 8
//
// One open-ended era, "ap" (Anno Persico), numbering arithmetic years directly.

// persianEpochDays is the epoch day of persian 1-01-01 = JDN 1948320 = 19 March 622 (Julian), the
// Hijra year in solar reckoning.
const persianEpochDays = -492268

// persianMonthStart[m] is the number of days in a persian year before month m begins. Esfand is the only
// month whose length varies, and it is last, so one table serves both common and leap years.
var persianMonthStart = [13]int{0, 0, 31, 62, 93, 124, 155, 186, 216, 246, 276, 306, 336}

func persianLeap(year int) bool { return mod(25*year+11, 33) < 8 }

func persianYearLength(year int) int {
	if persianLeap(year) {
		return 366
	}
	return 365
}

func persianMonthLength(year, month int) int {
	switch {
	case month <= 6:
		return 31
	case month <= 11:
		return 30
	case persianLeap(year):
		return 30
	}
	return 29
}

// persianNewYear is the epoch day of 1 Farvardin (Nowruz) of a persian year.
func persianNewYear(year int) int {
	return persianEpochDays + 365*(year-1) + floorDiv(8*year+21, 33)
}

func persianToISO(d calDate) isoDate {
	return isoFromCivilDays(persianNewYear(d.year) + persianMonthStart[d.month] + d.day - 1)
}

func persianFromISO(d isoDate) calDate {
	e := daysFromCivil(d.year, d.month, d.day)
	// Nowruz sits near 21 March, so the persian year is about the ISO year minus 621; over the Temporal
	// range the estimate drifts by up to a few weeks, corrected by a loop so the bound is a property of
	// the code.
	y := d.year - 621
	for e < persianNewYear(y) {
		y--
	}
	for e >= persianNewYear(y+1) {
		y++
	}
	// Esfand is the month that absorbs the leap day, and it is last, so the walk stops at 12 rather than
	// consulting a 13th entry that would have to differ between common and leap years.
	doy, m := e-persianNewYear(y), 1
	for m < 12 && doy >= persianMonthStart[m+1] {
		m++
	}
	return calDate{year: y, month: m, day: doy - persianMonthStart[m] + 1}
}

var persianCalendar = calendar{
	id:          "persian",
	eras:        []eraSpec{{code: "ap", sign: 1, offset: 0, from: -1 << 62}},
	fromISO:     persianFromISO,
	toISO:       persianToISO,
	daysInMonth: persianMonthLength,
	daysInYear:  persianYearLength,
	leap:        persianLeap,
}
