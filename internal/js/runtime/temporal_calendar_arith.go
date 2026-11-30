package runtime

// Generic date arithmetic in a calendar's OWN field space.
//
// A stored Temporal date is always ISO, but `PlainDate.add({months: 1})` means one CALENDAR month, and
// `until({largestUnit: "month"})` counts CALENDAR months. Walking ISO months instead is right only for a
// calendar whose month boundaries coincide with the ISO ones (iso8601, gregory) — for coptic, ethiopic,
// indian or persian it is simply a different unit. So both operations map the operands into the
// calendar's field space, do the year/month step there, and map back.
//
// THE LAW both halves must satisfy:  start + (start.until(end)) == end.
//
// It holds by construction: the difference reports whatever year/month step it settled on and then
// measures the LEFTOVER DAYS from where that step lands, so adding the parts back retraces it. What the
// law does NOT determine is which year/month step to settle on — several satisfy it — and that is the
// one place where calendars genuinely disagree. See calDateUntilCore's `clamp` parameter.
//
// The other rule, shared by every calendar: a year/month span is added to the ORIGINAL start in ONE step
// with a SINGLE constrain (calAddYM). Stepping month by month and carrying each constrained result
// forward loses a day permanently at the first short month — coptic 1744-M12-30 stepping to M13 clamps
// 30 → 5 and never recovers — and the difference's probes must therefore also carry the START's day
// every time, never a running intermediate's, or the two stop agreeing.

// calConstrain clamps a day into a calendar month. The month must already be in [1, monthsInYear] —
// balanceCalYearMonth is what puts it there.
func (c *calendar) calConstrain(year, month, day int) calDate {
	if dim := c.monthLength(year, month); day > dim {
		day = dim
	}
	return calDate{year: year, month: month, day: day}
}

// calEpochDays is a calendar-space date's epoch day number, via its stored ISO form.
func (c *calendar) calEpochDays(d calDate) int {
	iso := c.toISODate(d)
	return daysFromCivil(iso.year, iso.month, iso.day)
}

// calAddYM adds a year+month span in the calendar's field space: balance the month into the year, then
// constrain the ORIGINAL day once. This is the single definition of "+ P<n>Y<m>M" that calAddDate,
// calDateUntil AND the rounding engine's calAddDateRaw are all built from, so they cannot drift apart —
// which is why a calendar that needs its own step (hebrew) overrides it HERE and not only in dateAdd.
func (c *calendar) calAddYM(cd calDate, years, months int) calDate {
	if c.addYM != nil {
		out, _ := c.addYM(cd, years, months)
		return out
	}
	y, m := balanceCalYearMonth(c, cd.year+years, cd.month+months)
	return c.calConstrain(y, m, cd.day)
}

// calAddYMKeepsMonth reports whether a year+month step lands on the month the start NAMES rather than a
// substitute the target year had to supply. Always true for a calendar without leap months.
func (c *calendar) calAddYMKeepsMonth(cd calDate, years, months int) bool {
	if c.addYM == nil {
		return true
	}
	_, exact := c.addYM(cd, years, months)
	return exact
}

// calSurpasses asks whether a probe — the start's day carried into calendar month (year, month) — lies
// PAST the end date in the direction of travel, which is what stops the year and month steps.
//
// `clamp` is the ONE place iso8601 and every other calendar disagree, and the difference is observable
// whenever the start's day does not exist in the probed month:
//
//   - clamp = true (iso8601, DifferenceISODate): the probe is REGULATED first and compared as a date, so
//     2020-02-29 → 2021-02-28 is P1Y and 2023-05-31 → 2024-04-30 is P11M — the clamped landing point IS
//     the end, so the step is taken. built-ins/.../Duration/prototype/round/rounding-window.js pins this:
//     2020-02-29 plus 2345 years and 12 hours must re-difference to 2345 years and 12 hours, and expand
//     to 2346 — not to 2344y 11m 30d 12h, which expands to 2345.
//   - clamp = false (every other calendar, CalendarDateUntil): the probe is compared as the raw
//     (year, month, day) TUPLE, so an unclamped day 29 already counts as past day 28 and the step is not
//     taken. intl402/.../until/wrapping-at-end-of-month-gregory.js pins this on a calendar with ISO's own
//     month structure: 1970-01-29 → 1970-02-28 is 30 days, "not one month".
//
// Both satisfy the round-trip law, which is exactly why the law alone cannot pick between them.
func (c *calendar) calSurpasses(sign, year, month, day int, end calDate, endEpoch int, clamp bool) bool {
	if clamp {
		e := c.calEpochDays(c.calConstrain(year, month, day))
		if sign > 0 {
			return e > endEpoch
		}
		return e < endEpoch
	}
	cmp := 0
	switch {
	case year != end.year:
		cmp = sgn(year - end.year)
	case month != end.month:
		cmp = sgn(month - end.month)
	default:
		cmp = sgn(day - end.day)
	}
	return cmp == sign
}

func sgn(n int) int {
	switch {
	case n > 0:
		return 1
	case n < 0:
		return -1
	}
	return 0
}

// calDateUntilCore is date2 - date1 as a (years, months, weeks, days) span balanced up to largestUnit,
// computed in the calendar's own field space.
//
// The year and month steps each land in ONE arithmetic move and are corrected by at most one unit,
// rather than walking (the spec's `Repeat` loops are a specification device; over Temporal's
// ±547,000-year range a walk would be millions of iterations). Both moves are exact because they target
// date2's OWN calendar year and month:
//
//   - years: start + (date2.year - date1.year) years lands in date2's calendar year. One year further is
//     wholly past date2; one year less is wholly before it. So the answer is that delta, minus one if the
//     landing point surpasses.
//   - months: from there, the remaining month delta lands in date2's calendar MONTH. One month further
//     starts after date2's month ends, so it always surpasses; one month less always fits. Again the
//     delta, minus one if the landing point surpasses.
//
// Every probe carries date1's ORIGINAL day, and the final landing point is one calAddYM of the whole
// year+month span — so `days` is a true remainder and the round-trip law holds however `clamp` decides
// the steps.
//
// The month delta assumes a constant month count per year, exactly as balanceCalYearMonth does; a
// leap-month calendar (chinese/dangi/hebrew) needs a month-index map and an ordering by month CODE here,
// and none is implemented.
func calDateUntilCore(c *calendar, d1, d2 isoDate, largest tunit, clamp bool) (years, months, weeks, days int) {
	e1 := daysFromCivil(d1.year, d1.month, d1.day)
	e2 := daysFromCivil(d2.year, d2.month, d2.day)

	// week/day differences are pure epoch-day arithmetic — the same in every calendar.
	if largest == uDay || largest == uWeek {
		total := e2 - e1
		if largest == uWeek {
			weeks, days = total/7, total%7
		} else {
			days = total
		}
		return
	}

	sign := 0
	switch {
	case e2 > e1:
		sign = 1
	case e2 < e1:
		sign = -1
	default:
		return
	}
	f1, f2 := c.toCal(d1), c.toCal(d2)

	// years (only when largestUnit is year; a month-largest difference folds them into months, which the
	// single month move below does on its own).
	if largest == uYear {
		years = f2.year - f1.year
		if c.calSurpasses(sign, f1.year+years, f1.month, f1.day, f2, e2, clamp) {
			years -= sign
		}
	}

	// months: from (start.year + years, start.month) to (end.year, end.month), still carrying the
	// START's day — never a constrained intermediate's.
	iy, im := f1.year+years, f1.month
	months = (f2.year-iy)*c.monthCount(f2.year) + (f2.month - im)
	if c.calSurpasses(sign, f2.year, f2.month, f1.day, f2, e2, clamp) {
		months -= sign
	}

	// days: whatever is left after the one-step year+month add.
	days = e2 - c.calEpochDays(c.calAddYM(f1, years, months))
	return
}
