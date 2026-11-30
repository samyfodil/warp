package runtime

// The Ethiopic calendar ("ethiopic").
//
// Structurally it IS the Coptic calendar (see temporal_calendar_coptic.go for the 13-month Alexandrian
// year and its leap rule) with a different year 1: 29 August 8 CE (Julian) instead of 284, so an
// ethiopic year number is 276 higher than the coptic one for the same day. 276 is a multiple of 4, so
// the leap phase carries over unchanged.
//
// What is its own is the ERA pair, and it is the reason "ethiopic" and "ethioaa" are two calendars
// rather than one:
//
//	am ("Amete Mihret", the Incarnation era) numbers arithmetic years 1 and up directly;
//	aa ("Amete Alem", the era of the World) counts from 5500 years earlier, so era year == year + 5500,
//	   and it is what labels every year at or below 0.
//
// So arithmetic year 1 is 1 AM, and arithmetic year 0 — one year earlier — is 5500 AA, not "0 AM". A
// bag naming an out-of-range era year is still resolved leniently through that era's affine map and then
// RE-LABELLED with whichever era contains the result: {era: "am", eraYear: 0} is arithmetic year 0,
// which reads back as 5500 "aa".

// ethiopicEpochDays is the epoch day of ethiopic 1-01-01 (R.D. 2796, i.e. 8-08-29 Julian).
const ethiopicEpochDays = -716367

// ethiopicAmeteAlemOffset is how far Amete Alem year numbering runs ahead of the arithmetic (Amete
// Mihret) year.
const ethiopicAmeteAlemOffset = 5500

var ethiopicCalendar = calendar{
	id: "ethiopic",
	// Latest-starting first: an arithmetic year ≥ 1 is Amete Mihret, anything below it Amete Alem.
	eras: []eraSpec{
		{code: "am", sign: 1, offset: 0, from: 1},
		{code: "aa", sign: 1, offset: -ethiopicAmeteAlemOffset, from: -1 << 62},
	},
	fromISO:      func(d isoDate) calDate { return alexandrianFromISO(d, ethiopicEpochDays) },
	toISO:        func(d calDate) isoDate { return alexandrianToISO(d, ethiopicEpochDays) },
	monthsInYear: func(int) int { return 13 },
	daysInMonth:  alexandrianMonthLength,
	daysInYear:   alexandrianYearLength,
	leap:         alexandrianLeap,
}
