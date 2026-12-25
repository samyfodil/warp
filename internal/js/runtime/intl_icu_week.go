package runtime

// icuWeek is the week an ICU Calendar for a locale keeps (Calendar::setWeekData, icu4c
// i18n/calendar.cpp): the supplementalData weekData of the locale's region for supplemental data
// (supplementalRegion), the world's ("001") when that region has none, with the first day a
// -u-fw- key names. An iso8601 calendar starts its weeks on Monday and wants four days in the
// first one, unless the locale has an fw or rg key (ISO8601Calendar). Days are numbered from
// Sunday = 1.
type icuWeek struct {
	firstDay, minDays int
	onset, cease      int
	onsetMs, ceaseMs  int32
}

var icuWeekdayNumbers = map[string]int{"sun": 1, "mon": 2, "tue": 3, "wed": 4, "thu": 5, "fri": 6, "sat": 7}

var icuWeekCache cldrCache[icuWeek]

// icuWeekOf is the week of a Calendar of the given type for the locale tag.
func icuWeekOf(tag, calendar string) icuWeek {
	return icuWeekCache.get(tag+"\x00"+calendar, func() icuWeek {
		_, region := supplementalRegion(tag)
		row, ok := icuWeekData()[region]
		if !ok {
			row = icuWeekData()["001"]
		}
		w := icuWeek{firstDay: int(row[0]), minDays: int(row[1]), onset: int(row[2]), onsetMs: row[3], cease: int(row[4]), ceaseMs: row[5]}
		var fw string
		hasFw, hasRg := false, false
		if l, ok := canonicalizeUnicodeLocale(tag); ok {
			fw, hasFw = l.lookup("fw")
			_, hasRg = l.lookup("rg")
		}
		if d, ok := icuWeekdayNumbers[fw]; ok {
			w.firstDay = d
		}
		if calendar == "iso8601" {
			if !hasFw && !hasRg {
				w.firstDay = 2
			}
			w.minDays = 4
		}
		return w
	})
}

// weekend reports whether the day (Sunday = 1) is not a plain weekday: Calendar::getDayOfWeekType
// is UCAL_WEEKEND, or the weekend's onset or cease, for the days from onset through cease.
func (w icuWeek) weekend(day int) bool {
	if w.onset == w.cease {
		return day == w.onset
	}
	if w.onset < w.cease {
		return day >= w.onset && day <= w.cease
	}
	return day >= w.onset || day <= w.cease
}

// localDay is the UCAL_DOW_LOCAL field of a weekday (Sunday = 1): its place in the week, from 1
// for the first day.
func (w icuWeek) localDay(day int) int {
	d := day - w.firstDay + 1
	if d < 1 {
		d += 7
	}
	return d
}
