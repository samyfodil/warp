package runtime

// The Ethiopic Amete Alem calendar ("ethioaa", BCP-47 "ethiopic-amete-alem").
//
// Same 13-month Alexandrian year as coptic and ethiopic (temporal_calendar_coptic.go), and the same days
// as ethiopic — but numbered in the Amete Alem era throughout, so its ARITHMETIC year is the ethiopic one
// plus 5500 and it needs no era switch at all: "aa" is its single, open-ended era with era year ==
// arithmetic year. That is the whole difference from ethiopic, and the reason both exist: ethiopic
// switches numbering at year 1, ethioaa never does.
//
// 5500 is a multiple of 4, so shifting the year numbering by it leaves the leap phase (year ≡ 3 mod 4)
// untouched.

// ethioaaEpochDays is the epoch day of ethioaa 1-01-01 = ethiopic -5499-01-01. The 5500 years between
// them hold exactly 5500/4 = 1375 leap days.
const ethioaaEpochDays = ethiopicEpochDays - 365*ethiopicAmeteAlemOffset - ethiopicAmeteAlemOffset/4

var ethioaaCalendar = calendar{
	id:           "ethioaa",
	eras:         []eraSpec{{code: "aa", sign: 1, offset: 0, from: -1 << 62}},
	fromISO:      func(d isoDate) calDate { return alexandrianFromISO(d, ethioaaEpochDays) },
	toISO:        func(d calDate) isoDate { return alexandrianToISO(d, ethioaaEpochDays) },
	monthsInYear: func(int) int { return 13 },
	daysInMonth:  alexandrianMonthLength,
	daysInYear:   alexandrianYearLength,
	leap:         alexandrianLeap,
}
