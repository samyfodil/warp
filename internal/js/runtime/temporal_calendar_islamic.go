package runtime

// The tabular ("arithmetic") Hijri calendars — islamic-civil and islamic-tbla — and the lunar year
// structure the whole islamic family is built on.
//
// Twelve months alternating 30 and 29 days (354), the last (Dhu al-Hijjah) taking one extra day in a
// leap year. Leap years follow a 30-year cycle holding 11 of them; both halves come from one expression,
// so they cannot disagree:
//
//	leap years strictly before year y ......... floor((11y + 3) / 30)
//	y itself is leap .......................... (11y + 14) mod 30 < 11
//
// The leap years of a cycle are 2, 5, 7, 10, 13, 16, 18, 21, 24, 26 and 29 — the "Kuwaiti" set CLDR and
// ICU define for both calendar ids.
//
// islamic-civil and islamic-tbla differ ONLY in where year 1 starts: the civil epoch is Friday 16 July
// 622 (Julian), the astronomical ("tbla") epoch the day before, so tbla reads one day further into a
// month.
//
// Two eras, like gregory's ce/bce: "ah" counts forward from arithmetic year 1, "bh" backwards below it
// (AH 0 is BH 1).

// The epoch day of 1 Muharram AH 1 in each variant. JDN 1948440 (= 622-07-16 Julian) is the civil
// epoch and JDN 1948439 the astronomical one; epoch days are JDN − 2440588.
const (
	islamicCivilEpochDays = -492148
	islamicTblaEpochDays  = -492149
)

// islamicCycleDays is one 30-year leap cycle: 30×354 common days plus its 11 leap days. The year is an
// exactly linear function of the day count because of it.
const islamicCycleDays = 30*354 + 11

// islamicMonthStart[m] is the number of days in an islamic year before month m begins. Dhu al-Hijjah
// is the only month whose length varies and it is last, so one table serves common and leap years.
var islamicMonthStart = [13]int{0, 0, 30, 59, 89, 118, 148, 177, 207, 236, 266, 295, 325}

func islamicLeap(year int) bool { return mod(11*year+14, 30) < 11 }

func islamicYearLength(year int) int {
	if islamicLeap(year) {
		return 355
	}
	return 354
}

func islamicMonthLength(year, month int) int {
	switch {
	case month%2 == 1:
		return 30
	case month == 12 && islamicLeap(year):
		return 30
	}
	return 29
}

// islamicYearStart is the number of days from the calendar's epoch to 1 Muharram of a year. It is
// epoch-RELATIVE so both variants share it; each adds its own epoch constant.
func islamicYearStart(year int) int { return 354*(year-1) + floorDiv(11*year+3, 30) }

// islamicYearOf inverts it. 1 + floor(30n/10631) lands on the year or the one before it, so one
// correcting step each way is enough; the steps are loops so that bound is a property of the code.
func islamicYearOf(n int) int {
	y := 1 + floorDiv(30*n, islamicCycleDays)
	for n < islamicYearStart(y) {
		y--
	}
	for n >= islamicYearStart(y+1) {
		y++
	}
	return y
}

func islamicToISO(d calDate, epoch int) isoDate {
	return isoFromCivilDays(epoch + islamicYearStart(d.year) + islamicMonthStart[d.month] + d.day - 1)
}

func islamicFromISO(d isoDate, epoch int) calDate {
	n := daysFromCivil(d.year, d.month, d.day) - epoch
	y := islamicYearOf(n)
	// Dhu al-Hijjah absorbs the leap day and is last, so the walk stops at 12 rather than consulting a
	// 13th entry that would have to differ between common and leap years.
	doy, m := n-islamicYearStart(y), 1
	for m < 12 && doy >= islamicMonthStart[m+1] {
		m++
	}
	return calDate{year: y, month: m, day: doy - islamicMonthStart[m] + 1}
}

// islamicEras is shared by all three islamic calendars: they disagree about month lengths, never about
// how a year is numbered.
var islamicEras = []eraSpec{
	{code: "ah", sign: 1, offset: 0, from: 1},
	{code: "bh", sign: -1, offset: 1, from: -1 << 62},
}

var islamicCivilCalendar = calendar{
	id:          "islamic-civil",
	eras:        islamicEras,
	fromISO:     func(d isoDate) calDate { return islamicFromISO(d, islamicCivilEpochDays) },
	toISO:       func(d calDate) isoDate { return islamicToISO(d, islamicCivilEpochDays) },
	daysInMonth: islamicMonthLength,
	daysInYear:  islamicYearLength,
	leap:        islamicLeap,
}

var islamicTblaCalendar = calendar{
	id:          "islamic-tbla",
	eras:        islamicEras,
	fromISO:     func(d isoDate) calDate { return islamicFromISO(d, islamicTblaEpochDays) },
	toISO:       func(d calDate) isoDate { return islamicToISO(d, islamicTblaEpochDays) },
	daysInMonth: islamicMonthLength,
	daysInYear:  islamicYearLength,
	leap:        islamicLeap,
}
