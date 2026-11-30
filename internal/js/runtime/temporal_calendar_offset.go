package runtime

// Year-offset calendars.
//
// buddhist and roc keep the ISO year structure and only RELABEL the year by a constant, so the ISO
// mapping is `year ± k` and arithmetic is the shared ISO arithmetic.
//
// The leap rule does not survive the relabelling: isLeapISO is about the ISO year NUMBER (ISO 1972 is
// leap, its buddhist label 2515 is not divisible by 4). Questions about the year's SHAPE therefore map
// back to the ISO year; questions about its NAME stay in offset space (test262 inLeapYear/basic-buddhist.js).
//
// off is the amount added to an ISO year to get this calendar's year: +543 for buddhist, -1911 for roc.
func offsetCalendar(id string, off int, eras []eraSpec) calendar {
	return calendar{
		id:   id,
		eras: eras,
		fromISO: func(d isoDate) calDate {
			return calDate{year: d.year + off, month: d.month, day: d.day}
		},
		toISO: func(d calDate) isoDate {
			return isoDate{year: d.year - off, month: d.month, day: d.day}
		},
		daysInMonth: func(year, month int) int { return daysInISOMonth(year-off, month) },
		daysInYear:  func(year int) int { return daysInISOYear(year - off) },
		leap:        func(year int) bool { return isLeapISO(year - off) },
	}
}
