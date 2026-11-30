package runtime

// The Indian national ("Saka") calendar — "indian".
//
// Saka year Y is leap exactly when Gregorian year Y+78 is, and its new year (1 Chaitra) is 21 March of
// that year in a leap year and 22 March otherwise. Chaitra has 30 days (31 in a leap year), Vaisakha
// through Bhadra 31, Asvina through Phalguna 30. One open-ended era, "shaka", numbering arithmetic
// years directly (including 0 and negative ones).

// indianEraStart is the Gregorian year offset: the Saka year plus this is the Gregorian year its new
// year falls in.
const indianEraStart = 78

func indianLeap(year int) bool { return isLeapISO(year + indianEraStart) }

func indianYearLength(year int) int {
	if indianLeap(year) {
		return 366
	}
	return 365
}

func indianMonthLength(year, month int) int {
	switch {
	case month == 1: // Chaitra absorbs the leap day
		if indianLeap(year) {
			return 31
		}
		return 30
	case month <= 6: // Vaisakha … Bhadra
		return 31
	}
	return 30 // Asvina … Phalguna
}

// indianNewYear is the epoch day of 1 Chaitra of a Saka year.
func indianNewYear(year int) int {
	g := year + indianEraStart
	if isLeapISO(g) {
		return daysFromCivil(g, 3, 21)
	}
	return daysFromCivil(g, 3, 22)
}

func indianToISO(d calDate) isoDate {
	e := indianNewYear(d.year) + d.day - 1
	for m := 1; m < d.month; m++ {
		e += indianMonthLength(d.year, m)
	}
	return isoFromCivilDays(e)
}

func indianFromISO(d isoDate) calDate {
	e := daysFromCivil(d.year, d.month, d.day)
	// The Saka year is the ISO year minus 78, unless the date is still before that year's new year (any
	// ISO date from 1 January to 20/21 March), in which case it is one less. Never more: 1 Chaitra always
	// falls inside ISO year Saka+78.
	y := d.year - indianEraStart
	if e < indianNewYear(y) {
		y--
	}
	doy, m := e-indianNewYear(y), 1
	for doy >= indianMonthLength(y, m) {
		doy -= indianMonthLength(y, m)
		m++
	}
	return calDate{year: y, month: m, day: doy + 1}
}

var indianCalendar = calendar{
	id:          "indian",
	eras:        []eraSpec{{code: "shaka", sign: 1, offset: 0, from: -1 << 62}},
	fromISO:     indianFromISO,
	toISO:       indianToISO,
	daysInMonth: indianMonthLength,
	daysInYear:  indianYearLength,
	leap:        indianLeap,
}
