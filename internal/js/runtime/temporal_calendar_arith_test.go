package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// Calendar date arithmetic: the round-trip law, the ISO-vs-generic difference rule, each calendar's
// mapping to and from ISO, and the reference date a PlainMonthDay stores.
//
// These are checked against the calendar tables directly rather than through JS because the properties
// they pin are quantified over the whole ±10^8-day Temporal range, and because the observable behaviour
// they protect is decided by ONE boolean (calSurpasses's `clamp`) that no round-trip test can see.

// THE LAW: start + start.until(end) == end, for every calendar, every largestUnit, both directions,
// over a dense window plus two wide-stride sweeps across the full representable range.
func TestCalendarUntilRoundTrips(t *testing.T) {
	windows := []struct{ base, span, step int }{
		{daysFromCivil(2019, 1, 1), 1200, 1},  // dense, and covers a leap day as both endpoints
		{daysFromCivil(1, 1, 1), 400000, 977}, // a millennium-scale stride
		{-99000000, 198000000, 999983},        // end to end of the representable range
	}
	for id, c := range calendars {
		for _, w := range windows {
			for i := 0; i < w.span; i += w.step {
				d1 := isoFromCivilDays(w.base + i)
				for j := 0; j < w.span; j += w.step * 13 {
					d2 := isoFromCivilDays(w.base + j)
					for _, lu := range []tunit{uYear, uMonth, uWeek, uDay} {
						y, m, wk, dd := calDateUntil(c, d1, d2, lu)
						if back := calAddDateRaw(c, d1, y, m, wk, dd); back != d2 {
							t.Fatalf("%s (cal %d) largest=%v: %v -> %v gave %dy%dm%dw%dd, which adds back to %v",
								c.id, id, lu, d1, d2, y, m, wk, dd, back)
						}
					}
				}
			}
		}
	}
}

// The step the difference settles on must be MAXIMAL under that calendar's own rule: one more month (or
// year) in the direction of travel has to surpass. Together with the round-trip law above this pins the
// answer completely — the law alone does not (see TestCalendarUntilRuleSplit).
func TestCalendarUntilStepIsMaximal(t *testing.T) {
	for _, c := range calendars {
		clamp := c.id == "iso8601"
		base := daysFromCivil(2019, 1, 1)
		for i := 0; i < 900; i++ {
			d1 := isoFromCivilDays(base + i)
			for j := 0; j < 900; j += 7 {
				if j == i {
					continue
				}
				d2 := isoFromCivilDays(base + j)
				sign := 1
				if j < i {
					sign = -1
				}
				f1, f2 := c.toCal(d1), c.toCal(d2)
				for _, lu := range []tunit{uYear, uMonth} {
					y, m, _, dd := calDateUntil(c, d1, d2, lu)
					if dd*sign < 0 {
						t.Fatalf("%s largest=%v %v->%v: day remainder %d runs against the direction of travel",
							c.id, lu, d1, d2, dd)
					}
					// One more month, in the calendar's own terms. hebrew's month step is not "+1 ordinal,
					// balanced against a fixed count" and its ordering is not the plain tuple, so the probe
					// has to come from its own rule or the assertion would be testing the wrong thing.
					var over bool
					if c.id == "hebrew" {
						p, _ := hebrewStepYM(f1, y, m+sign)
						over = hebrewSurpasses(sign, p, f2, hebrewCodeOrder(p.year, p.month))
					} else if mer, isLunisolar := lunisolarMeridianOf(c); isLunisolar {
						// Same reason as hebrew: the month count alternates 12/13, so a month step is not
						// "+1 ordinal balanced against a fixed count", and the ordering has a fourth level.
						p, _ := mer.stepYM(f1, y, m+sign)
						over = mer.surpasses(sign, p, f2, mer.yearTable(p.year).codeOrder(p.month))
					} else {
						ny, nm := balanceCalYearMonth(c, f1.year+y, f1.month+m+sign)
						over = c.calSurpasses(sign, ny, nm, f1.day, f2, base+j, clamp)
					}
					if !over {
						t.Fatalf("%s largest=%v %v->%v: %dy %dm is not maximal — one more month still fits",
							c.id, lu, d1, d2, y, m)
					}
				}
			}
		}
	}
}

// THE RULE SPLIT. iso8601's difference compares a REGULATED probe; every other calendar compares the
// raw (year, month, day) tuple. Both satisfy the round-trip law, so ONLY these vectors decide it — and
// gregory, whose months are ISO's exactly, is on the generic side. Each is transcribed from the test262
// file named beside it. Flip the rule either way and one block or the other fails.
func TestCalendarUntilRuleSplit(t *testing.T) {
	cases := []struct {
		cal        calID
		y1, m1, d1 int // in the CALENDAR's own field space
		y2, m2, d2 int
		largest    tunit
		wy, wm, wd int
		src        string
	}{
		// ── iso8601 REGULATES: built-ins/.../Duration/prototype/round/rounding-window.js
		// 2020-02-29 plus 2345 years and 12 hours must re-difference to P2345Y (which expands to 2346);
		// the generic rule gives 2344y 11m 30d 12h, which expands to 2345.
		{value.CalISO8601, 2020, 2, 29, 4365, 2, 28, uYear, 2345, 0, 0, "rounding-window"},
		{value.CalISO8601, 2020, 2, 29, 2021, 2, 28, uYear, 1, 0, 0, "02-29 -> 02-28 is P1Y"},
		{value.CalISO8601, 2023, 5, 31, 2024, 4, 30, uMonth, 0, 11, 0, "05-31 -> 04-30 is P11M"},
		// controls: where the two rules agree, built-ins/.../PlainDate/prototype/until/rounding-relative.js
		{value.CalISO8601, 2019, 1, 31, 2019, 3, 30, uMonth, 0, 1, 30, "rounding-relative"},
		{value.CalGregory, 2019, 1, 31, 2019, 3, 30, uMonth, 0, 1, 30, "rounding-relative, gregory"},

		// ── gregory does NOT regulate: intl402/.../until/wrapping-at-end-of-month-gregory.js
		{value.CalGregory, 1970, 1, 28, 1970, 2, 28, uMonth, 0, 1, 0, "Jan28 -> Feb28 is P1M"},
		{value.CalGregory, 1970, 1, 29, 1970, 2, 28, uMonth, 0, 0, 30, "Jan29 -> Feb28 is 30d, not P1M"},
		{value.CalGregory, 1970, 1, 31, 1970, 2, 28, uMonth, 0, 0, 28, "Jan31 -> Feb28 is 28d"},
		{value.CalGregory, 1972, 1, 31, 1972, 2, 29, uMonth, 0, 0, 29, "Jan31 -> Feb29 is 29d"},
		{value.CalGregory, 1970, 8, 31, 1970, 11, 30, uMonth, 0, 2, 30, "Aug31 -> Nov30 is 2m30d"},
		{value.CalGregory, 1970, 12, 31, 1973, 4, 30, uMonth, 0, 27, 30, "Dec31/70 -> Apr30/73 is 27m30d"},
		{value.CalGregory, 1970, 12, 31, 1973, 4, 30, uYear, 2, 3, 30, "the same, largestUnit year"},
		{value.CalGregory, 1970, 1, 31, 1971, 5, 30, uYear, 1, 3, 30, "Jan31/70 -> May30/71"},
		// intl402/.../until/leap-year-gregory.js
		{value.CalGregory, 1960, 2, 16, 2021, 3, 15, uYear, 61, 0, 27, "61y 27d, common year"},
		{value.CalGregory, 1960, 2, 16, 2020, 3, 15, uYear, 60, 0, 28, "60y 28d, leap year"},
		{value.CalGregory, 2021, 3, 15, 1960, 2, 16, uYear, -61, 0, -28, "negative 61y 28d"},

		// ── the 13-month case: intl402/.../until/intercalary-month-coptic.js
		{value.CalCoptic, 1738, 13, 5, 1739, 13, 6, uYear, 1, 0, 1, "common last day -> leap last day"},
		{value.CalCoptic, 1738, 13, 5, 1739, 13, 6, uMonth, 0, 13, 1, "the same, largestUnit month"},
		{value.CalCoptic, 1738, 13, 5, 1739, 13, 5, uYear, 1, 0, 0, "common last -> leap penultimate"},
		{value.CalCoptic, 1739, 13, 6, 1740, 13, 5, uYear, 0, 12, 29, "leap last -> common last is NOT P1Y"},
		{value.CalCoptic, 1738, 12, 1, 1739, 1, 1, uYear, 0, 2, 0, "2 months through the intercalary month"},
		{value.CalCoptic, 1740, 13, 5, 1739, 13, 6, uYear, 0, -12, -5, "backwards"},

		// intl402/.../until/wrapping-at-end-of-month-ethioaa.js
		{value.CalEthioaa, 1970, 12, 5, 1970, 13, 5, uMonth, 0, 1, 0, "M12-5 -> M13-5 is P1M"},
		{value.CalEthioaa, 1970, 12, 28, 1970, 13, 5, uMonth, 0, 0, 7, "M12-28 -> M13-5 is 7d, not P1M"},
		{value.CalEthioaa, 1970, 12, 30, 1970, 13, 5, uMonth, 0, 0, 5, "M12-30 -> M13-5 is 5d"},
		{value.CalEthioaa, 1971, 12, 30, 1971, 13, 6, uMonth, 0, 0, 6, "leap M12-30 -> M13-6 is 6d"},
		{value.CalEthioaa, 1970, 10, 6, 1970, 13, 5, uMonth, 0, 2, 29, "M10-6 -> M13-5 is 2m29d"},
		{value.CalEthioaa, 1970, 12, 5, 1973, 13, 5, uMonth, 0, 40, 0, "40 months"},
		{value.CalEthioaa, 1970, 12, 5, 1973, 13, 5, uYear, 3, 1, 0, "3y 1m"},
		{value.CalEthioaa, 1970, 12, 6, 1973, 13, 5, uMonth, 0, 39, 29, "39m 29d, not 40 months"},
		{value.CalEthioaa, 1970, 12, 7, 1973, 13, 5, uYear, 3, 0, 28, "3y 28d"},
		{value.CalEthioaa, 1970, 1, 29, 1970, 3, 28, uMonth, 0, 1, 29, "M01-29 -> M03-28 is 1m29d, not 59d"},
		{value.CalEthioaa, 1970, 1, 30, 1971, 5, 29, uYear, 1, 3, 29, "1y 3m 29d, not 1y 2m 59d"},

		// ── the lunar case: intl402/.../until/wrapping-at-end-of-month-islamic-civil.js. A 30-day month
		// is followed by a 29-day one all year, so day 30 is the day that exists in no NEXT month and the
		// generic rule is what refuses to call it a whole month.
		{value.CalIslamicCivil, 1400, 1, 29, 1400, 2, 29, uMonth, 0, 1, 0, "M01-29 -> M02-29 is P1M"},
		{value.CalIslamicCivil, 1400, 1, 30, 1400, 2, 29, uMonth, 0, 0, 29, "M01-30 -> M02-29 is 29d, not P1M"},
		{value.CalIslamicCivil, 1400, 1, 29, 1400, 4, 29, uMonth, 0, 3, 0, "M01-29 -> M04-29 is 3 months"},
		{value.CalIslamicCivil, 1400, 1, 30, 1400, 4, 29, uMonth, 0, 2, 29, "M01-30 -> M04-29 is 2m29d"},
		{value.CalIslamicCivil, 1400, 11, 29, 1403, 2, 29, uMonth, 0, 27, 0, "27 months across three years"},
		{value.CalIslamicCivil, 1400, 11, 29, 1403, 2, 29, uYear, 2, 3, 0, "the same, largestUnit year"},
		{value.CalIslamicCivil, 1400, 11, 30, 1403, 2, 29, uMonth, 0, 26, 29, "26m29d, not 27 months"},
		{value.CalIslamicCivil, 1400, 11, 30, 1403, 2, 29, uYear, 2, 2, 29, "2y 2m 29d, not 2y 3m"},

		// intl402/.../until/wrapping-at-end-of-month-islamic-tbla.js — the same shapes, and identical
		// answers, because tbla differs from civil only in the ISO date its fields map to.
		{value.CalIslamicTbla, 1970, 1, 29, 1970, 2, 29, uMonth, 0, 1, 0, "M01-29 -> M02-29 is P1M"},
		{value.CalIslamicTbla, 1970, 1, 30, 1970, 2, 29, uMonth, 0, 0, 29, "M01-30 -> M02-29 is 29d, not P1M"},
		{value.CalIslamicTbla, 1970, 11, 30, 1973, 2, 29, uYear, 2, 2, 29, "2y 2m 29d, not 2y 3m"},

		// intl402/.../until/wrapping-at-end-of-month-islamic-umalqura.js — AH 1970 is past the published
		// Umm al-Qura table, so these run through the islamic-civil fallback.
		{value.CalIslamicUmalqura, 1970, 1, 30, 1970, 2, 29, uMonth, 0, 0, 29, "M01-30 -> M02-29 is 29d"},
		{value.CalIslamicUmalqura, 1970, 11, 30, 1973, 2, 29, uYear, 2, 2, 29, "2y 2m 29d, not 2y 3m"},

		// intl402/.../until/basic-islamic-umalqura.js — INSIDE the table, where the month lengths are the
		// published ones rather than the alternating tabular pattern.
		{value.CalIslamicUmalqura, 1437, 12, 30, 1439, 7, 16, uYear, 1, 6, 16, "1437-M12-30 -> 1439-M07-16"},
		// the test file writes this start as 1438-M12-30 with the default overflow, and Dhu al-Hijjah
		// AH 1438 is a 29-day month in the table, so the date it actually names is the 29th. The
		// neighbouring year's is 30 — which is exactly the kind of pair only the data can tell apart.
		{value.CalIslamicUmalqura, 1438, 12, 29, 1439, 7, 16, uYear, 0, 6, 16, "1438-M12-30 -> 1439-M07-16"},
		{value.CalIslamicUmalqura, 1415, 7, 16, 1439, 7, 16, uYear, 24, 0, 0, "24 years"},
		{value.CalIslamicUmalqura, 1415, 6, 16, 1439, 6, 15, uYear, 23, 11, 29, "23y 11m 29d, one day short"},
		{value.CalIslamicUmalqura, 1439, 7, 16, 1437, 12, 30, uYear, -1, -6, -16, "backwards"},
		{value.CalIslamicUmalqura, 1439, 3, 5, 1437, 12, 30, uYear, -1, -2, -5, "backwards, 1y 2m 5d"},
		{value.CalIslamicUmalqura, 1439, 5, 16, 1439, 6, 17, uMonth, 0, 1, 1, "1m 1d over a 30-day month"},
		{value.CalIslamicUmalqura, 1439, 3, 16, 1439, 5, 16, uMonth, 0, 2, 0, "two 30-day months"},

		// ── the LUNISOLAR case: intl402/.../until/leap-months-chinese.js. Months are ORDINALS here, so
		// note that 2001 carries a leap month at ordinal 5 (code "M04L") while 2000 and 2002 have none:
		// 2001's ordinals 5..13 are the codes M04L, M05..M12, and the other two years' 5..12 are M05..M12.
		//
		// These are what pin the FOUR-WAY ordering in meridian.surpasses, and the two halves pull
		// opposite ways. The pair marked below both have a year probe that constrains M04L onto M04 and
		// lands exactly on the end date, so year/ordinal/day are all tied and only the CODE separates
		// them — forward it has gone past (M04L sorts after M04) and backward it has not.
		{value.CalChinese, 2000, 4, 1, 2001, 4, 1, uYear, 1, 0, 0, "M04->M04 common-leap is 1y"},
		{value.CalChinese, 2000, 4, 1, 2001, 4, 1, uMonth, 0, 12, 0, "M04->M04 common-leap is 12mo"},
		{value.CalChinese, 2001, 4, 1, 2002, 4, 1, uYear, 1, 0, 0, "M04->M04 leap-common is 1y"},
		{value.CalChinese, 2001, 4, 1, 2002, 4, 1, uMonth, 0, 13, 0, "M04->M04 leap-common is 13mo not 12"},
		{value.CalChinese, 2000, 4, 1, 2002, 4, 1, uMonth, 0, 25, 0, "M04->M04 over two years is 25mo not 24"},
		{value.CalChinese, 2000, 5, 1, 2001, 6, 1, uMonth, 0, 13, 0, "M05->M05 common-leap is 13mo not 12"},
		{value.CalChinese, 2001, 6, 1, 2002, 5, 1, uMonth, 0, 12, 0, "M05->M05 leap-common is 12mo"},
		{value.CalChinese, 2000, 4, 1, 2001, 5, 1, uYear, 1, 1, 0, "M04->M04L is 1y 1mo"},
		{value.CalChinese, 2000, 4, 1, 2001, 5, 1, uMonth, 0, 13, 0, "M04->M04L is 13mo"},
		{value.CalChinese, 2001, 5, 1, 2002, 4, 1, uYear, 0, 12, 0, "M04L->M04 is 12mo, NOT 1y (code breaks the tie)"},
		{value.CalChinese, 2000, 5, 1, 2001, 5, 1, uYear, 0, 12, 0, "M05->M04L is 12mo not 1y"},
		{value.CalChinese, 2001, 5, 1, 2002, 5, 1, uYear, 1, 1, 0, "M04L->M05 is 1y 1mo"},
		{value.CalChinese, 2000, 6, 1, 2001, 6, 1, uMonth, 0, 12, 0, "M06->M05 common-leap is 12mo not 11"},
		{value.CalChinese, 2002, 4, 1, 2001, 4, 1, uMonth, 0, -13, 0, "backwards: -13mo not -12"},
		{value.CalChinese, 2001, 4, 1, 2000, 4, 1, uMonth, 0, -12, 0, "backwards: -12mo not -13"},
		{value.CalChinese, 2002, 4, 1, 2001, 5, 1, uYear, 0, -12, 0, "M04->M04L backwards is -12mo not -1y"},
		{value.CalChinese, 2001, 5, 1, 2000, 4, 1, uYear, -1, 0, 0, "M04L->M04 backwards IS -1y, not -1y -1mo"},
		{value.CalChinese, 2002, 5, 1, 2001, 5, 1, uYear, -1, -1, 0, "M05->M04L backwards is -1y -1mo"},
		{value.CalChinese, 2001, 5, 1, 2000, 5, 1, uYear, 0, -12, 0, "M04L->M05 backwards is -12mo not -1y"},

		// intl402/.../until/wrapping-at-end-of-month-chinese.js — the day the NEXT month does not have is
		// what refuses a whole month, and it outranks the code. 2017's ordinal 7 is the 30-day leap month
		// "M06L"; 2018's ordinal 6 is a 29-day "M06".
		{value.CalChinese, 2017, 7, 29, 2018, 6, 29, uYear, 0, 12, 0, "M06L-29 -> M06-29 is 12mo, NOT 1y"},
		{value.CalChinese, 2017, 7, 30, 2018, 6, 29, uYear, 0, 11, 29, "M06L-30 -> M06-29 is 11mo 29d"},
		{value.CalChinese, 2018, 2, 29, 2019, 2, 29, uYear, 1, 0, 0, "M02-29 -> M02-29 is 1y"},
		{value.CalChinese, 2018, 2, 30, 2019, 2, 29, uYear, 0, 11, 29, "M02-30 -> M02-29 is 11mo 29d, not 1y"},

		// dangi is the same algorithm at Korea's meridian, so the same shapes hold there — on ITS leap
		// months. 2017 dangi carries "M05L" at ordinal 6 where chinese carries "M06L" at ordinal 7.
		{value.CalDangi, 2000, 4, 1, 2001, 4, 1, uMonth, 0, 12, 0, "dangi M04->M04 common-leap is 12mo"},
		{value.CalDangi, 2001, 5, 1, 2002, 4, 1, uYear, 0, 12, 0, "dangi M04L->M04 is 12mo, NOT 1y"},
		{value.CalDangi, 2001, 5, 1, 2000, 4, 1, uYear, -1, 0, 0, "dangi M04L->M04 backwards IS -1y"},
	}
	for _, tc := range cases {
		c := calendars[tc.cal]
		d1 := c.toISODate(calDate{tc.y1, tc.m1, tc.d1})
		d2 := c.toISODate(calDate{tc.y2, tc.m2, tc.d2})
		y, m, _, d := calDateUntil(c, d1, d2, tc.largest)
		if y != tc.wy || m != tc.wm || d != tc.wd {
			t.Errorf("%s %s: %v -> %v gave %dy %dm %dd, want %dy %dm %dd",
				c.id, tc.src, d1, d2, y, m, d, tc.wy, tc.wm, tc.wd)
		}
	}
}

// Each calendar's ISO mapping must be a bijection over the whole representable range, and its
// monthsInYear/daysInMonth/daysInYear/leap must agree with it and with each other.
func TestCalendarMappingIsConsistent(t *testing.T) {
	for _, c := range calendars {
		for _, w := range []struct{ base, span, step int }{
			{daysFromCivil(2019, 1, 1), 1500, 1},
			{-100000001, 200000002, 99991},
		} {
			for i := 0; i < w.span; i += w.step {
				iso := isoFromCivilDays(w.base + i)
				cd := c.toCal(iso)
				if cd.month < 1 || cd.month > c.monthCount(cd.year) {
					t.Fatalf("%s: %v maps to month %d, outside 1..%d", c.id, iso, cd.month, c.monthCount(cd.year))
				}
				if cd.day < 1 || cd.day > c.monthLength(cd.year, cd.month) {
					t.Fatalf("%s: %v maps to %v, day outside 1..%d", c.id, iso, cd, c.monthLength(cd.year, cd.month))
				}
				if back := c.toISODate(cd); back != iso {
					t.Fatalf("%s: %v -> %v -> %v", c.id, iso, cd, back)
				}
			}
		}
		// A leap year is the one the calendar INTERCALATES into, and neither "year %% 4" nor "more than
		// 365 days" identifies it. For an offset calendar the leap years are not the ones divisible by 4
		// (buddhist 2515 is ISO 1972); for a LUNAR calendar no year is ever longer than 355 days, so a
		// 365 threshold would demand that islamic-civil never report a leap year at all. So the threshold
		// is the calendar's own common year: an extra MONTH where the month count varies (a lunisolar
		// calendar), an extra DAY where it does not.
		minMonths, minDays := 1<<30, 1<<30
		lengths := map[int][2]int{} // year -> {months, days}
		for y := -400; y <= 2400; y++ {
			sum := 0
			for m := 1; m <= c.monthCount(y); m++ {
				sum += c.monthLength(y, m)
			}
			if sum != c.yearLength(y) {
				t.Fatalf("%s year %d: months sum to %d but daysInYear is %d", c.id, y, sum, c.yearLength(y))
			}
			if gap := c.calEpochDays(calDate{y + 1, 1, 1}) - c.calEpochDays(calDate{y, 1, 1}); gap != sum {
				t.Fatalf("%s year %d: spans %d days but its months sum to %d", c.id, y, gap, sum)
			}
			lengths[y] = [2]int{c.monthCount(y), sum}
			if c.monthCount(y) < minMonths {
				minMonths = c.monthCount(y)
			}
			if sum < minDays {
				minDays = sum
			}
		}
		varyingMonths := false
		for _, l := range lengths {
			if l[0] != minMonths {
				varyingMonths = true
			}
		}
		for y := -400; y <= 2400; y++ {
			want := lengths[y][1] > minDays
			if varyingMonths {
				want = lengths[y][0] > minMonths
			}
			if c.isLeap(y) != want {
				t.Fatalf("%s year %d: leap reports %v but the year is %d months / %d days (common: %d / %d)",
					c.id, y, c.isLeap(y), lengths[y][0], lengths[y][1], minMonths, minDays)
			}
		}
	}
}

// The first and last representable ISO date in each calendar's own fields, era included —
// intl402/Temporal/PlainDateTime/from/extreme-dates.js. These pin every epoch constant at once.
func TestCalendarExtremeAnchors(t *testing.T) {
	cases := []struct {
		cal                    calID
		minY, minM, minD       int
		maxY, maxM, maxD       int
		minEra, maxEra         string
		minEraYear, maxEraYear int
	}{
		{value.CalGregory, -271821, 4, 19, 275760, 9, 13, "bce", "ce", 271822, 275760},
		{value.CalCoptic, -272099, 3, 23, 275471, 5, 22, "am", "am", -272099, 275471},
		{value.CalEthiopic, -271823, 3, 23, 275747, 5, 22, "aa", "am", -266323, 275747},
		{value.CalEthioaa, -266323, 3, 23, 281247, 5, 22, "aa", "aa", -266323, 281247},
		{value.CalIndian, -271899, 1, 29, 275682, 6, 22, "shaka", "shaka", -271899, 275682},
		{value.CalPersian, -272442, 1, 9, 275139, 7, 12, "ap", "ap", -272442, 275139},
		// hebrew's ends land in a common year (ordinal 11 == M11) and a LEAP one (ordinal 10 == M09),
		// so between them they pin the molad epoch, the dechiyot and the Metonic phase at once.
		{value.CalHebrew, -268058, 11, 4, 279517, 10, 11, "am", "am", -268058, 279517},
		// islamic-tbla's epoch is one day BEFORE islamic-civil's, and that day is the entire difference
		// between the two calendars: every ISO date reads one further into the tbla month. These two rows
		// are what pin it — flip the two epoch constants and both ends move together.
		{value.CalIslamicCivil, -280804, 3, 21, 283583, 5, 23, "bh", "ah", 280805, 283583},
		{value.CalIslamicTbla, -280804, 3, 22, 283583, 5, 24, "bh", "ah", 280805, 283583},
		// islamic-umalqura's extremes are islamic-civil's, because both ends are far outside the
		// published table and fall back to it.
		{value.CalIslamicUmalqura, -280804, 3, 21, 283583, 5, 23, "bh", "ah", 280805, 283583},
	}
	for _, tc := range cases {
		c, ok := calendars[tc.cal]
		if !ok {
			continue // not yet registered
		}
		for _, k := range []struct {
			epoch, y, m, d int
			era            string
			eraYear        int
		}{
			{-100000001, tc.minY, tc.minM, tc.minD, tc.minEra, tc.minEraYear},
			{100000000, tc.maxY, tc.maxM, tc.maxD, tc.maxEra, tc.maxEraYear},
		} {
			got := c.isoToDate(isoFromCivilDays(k.epoch))
			if got.year != k.y || got.month != k.m || got.day != k.d {
				t.Errorf("%s epoch day %d -> %d-%02d-%02d, want %d-%02d-%02d",
					c.id, k.epoch, got.year, got.month, got.day, k.y, k.m, k.d)
			}
			if got.hasEra && (got.era != k.era || got.eraYear != k.eraYear) {
				t.Errorf("%s epoch day %d -> era %s %d, want %s %d",
					c.id, k.epoch, got.era, got.eraYear, k.era, k.eraYear)
			}
		}
	}
}

// The Iranian calendar authority's published Nowruz (1 Farvardin) dates for AP 1206-1498, the data
// intl402/Temporal/PlainDate/from/persian-new-year-dates.js checks. Nowruz always falls in March of ISO
// year AP+621; one character per year, '0'/'1'/'2' for the 20th/21st/22nd. If the 33-year leap cycle is
// off by even one year this table catches it — the arithmetic rule has to reproduce all 293.
const persianNowruzDays = "" +
	"211111111111111111111111111111111111101110111011101110111011" +
	"101110111001111221122112211221122112211221112111211121112111" +
	"211121112111211111111111111111111111111111111111101110111011" +
	"101110111011101110111001100110011001100110011001100110001000" +
	"10001000100010001000100010000000011111111111111111111"

func TestPersianNowruzMatchesPublishedTable(t *testing.T) {
	for i := 0; i < len(persianNowruzDays); i++ {
		year := 1206 + i
		want := isoDate{year + 621, 3, 20 + int(persianNowruzDays[i]-'0')}
		if got := persianToISO(calDate{year, 1, 1}); got != want {
			t.Errorf("Nowruz of AP %d is %v, want %v", year, got, want)
		}
	}
}

// CalendarMonthDayToISOReferenceDate: the latest ISO date at or before 1972-12-31 holding the pair.
// `longest` is the clamp target and is only consulted when the pair occurs in no year at all, so it is
// only asserted there — the search returns at the first year that holds the pair, which may be before it
// has seen that month's maximum length.
func TestCalendarMonthDayReference(t *testing.T) {
	cases := []struct {
		cal      calID
		code     string
		day      int
		wantISOY int  // expected ISO year of the reference date, when found
		wantOK   bool // whether the pair occurs at all
		longest  int  // the month's longest length, asserted only when !wantOK
	}{
		{value.CalISO8601, "M02", 29, 1972, true, 0},
		{value.CalGregory, "M02", 29, 1972, true, 0},
		{value.CalGregory, "M12", 31, 1972, true, 0},
		{value.CalGregory, "M02", 30, 0, false, 29},
		{value.CalCoptic, "M01", 1, 1972, true, 0},
		{value.CalCoptic, "M12", 30, 1972, true, 0},
		{value.CalCoptic, "M13", 5, 1972, true, 0},
		{value.CalCoptic, "M13", 6, 1971, true, 0}, // exists only in a leap year → the previous ISO year
		{value.CalCoptic, "M13", 7, 0, false, 6},
		{value.CalEthiopic, "M13", 6, 1971, true, 0},
		{value.CalEthioaa, "M13", 6, 1971, true, 0},
		{value.CalIndian, "M01", 31, 1972, true, 0},
		{value.CalIndian, "M01", 32, 0, false, 31},
		{value.CalIndian, "M07", 30, 1972, true, 0},
		{value.CalPersian, "M12", 30, 1972, true, 0},
		{value.CalPersian, "M12", 31, 0, false, 30},
		// ── hebrew, from intl402/.../PlainMonthDay/from/reference-year-1972.js and hebrew-month-codes.js.
		// A leap-month code walks back to the last LEAP year, and a day only a complete year has walks
		// back to the last complete one — neither is expressible as a search by month ORDINAL.
		{value.CalHebrew, "M01", 1, 1972, true, 0},
		{value.CalHebrew, "M02", 1, 1972, true, 0},
		{value.CalHebrew, "M02", 30, 1971, true, 0}, // Cheshvan 30 needs a complete year
		{value.CalHebrew, "M03", 30, 1971, true, 0}, // Kislev 30 needs a non-deficient year
		{value.CalHebrew, "M04", 26, 1972, true, 0}, // the test asserts this IS 1972-12-31
		{value.CalHebrew, "M05L", 1, 1970, true, 0}, // Adar I: the last leap year at or before 1972
		{value.CalHebrew, "M05L", 30, 1970, true, 0},
		{value.CalHebrew, "M12", 29, 1972, true, 0},
		{value.CalHebrew, "M04", 30, 0, false, 29},  // Tevet is always 29 days
		{value.CalHebrew, "M02", 31, 0, false, 30},  // constrain-to-leap-day.js clamps to 30, not 29
		{value.CalHebrew, "M05L", 31, 0, false, 30}, // Adar I is always 30
		// intl402/Temporal/PlainMonthDay/from/islamic-{civil,tbla}-month-codes.js: the odd months and
		{value.CalIslamicCivil, "M01", 30, 1972, true, 0},
		{value.CalIslamicCivil, "M02", 29, 1972, true, 0},
		{value.CalIslamicCivil, "M02", 30, 0, false, 29},
		{value.CalIslamicCivil, "M12", 30, 1971, true, 0},
		{value.CalIslamicCivil, "M01", 31, 0, false, 30},
		{value.CalIslamicTbla, "M01", 30, 1972, true, 0},
		{value.CalIslamicTbla, "M02", 30, 0, false, 29},
		{value.CalIslamicTbla, "M12", 30, 1971, true, 0},
		// islamic-umalqura-month-codes.js: EVERY month reaches 30 days in this calendar, because its
		{value.CalIslamicUmalqura, "M01", 30, 1972, true, 0},
		{value.CalIslamicUmalqura, "M02", 30, 1970, true, 0},
		{value.CalIslamicUmalqura, "M03", 30, 1971, true, 0},
		{value.CalIslamicUmalqura, "M04", 30, 1972, true, 0},
		{value.CalIslamicUmalqura, "M05", 30, 1971, true, 0},
		{value.CalIslamicUmalqura, "M06", 30, 1972, true, 0},
		{value.CalIslamicUmalqura, "M07", 30, 1969, true, 0},
		{value.CalIslamicUmalqura, "M08", 30, 1972, true, 0},
		{value.CalIslamicUmalqura, "M09", 30, 1972, true, 0},
		{value.CalIslamicUmalqura, "M10", 30, 1970, true, 0},
		{value.CalIslamicUmalqura, "M11", 30, 1972, true, 0},
		{value.CalIslamicUmalqura, "M12", 30, 1971, true, 0},
		{value.CalIslamicUmalqura, "M01", 31, 0, false, 30},
	}
	limit := daysFromCivil(monthDayRefYear, 12, 31)
	for _, tc := range cases {
		c, present := calendars[tc.cal]
		if !present {
			continue
		}
		ref, longest, ok := c.monthDayRefFind(tc.code, tc.day)
		if ok != tc.wantOK {
			t.Errorf("%s %s-%02d: found=%v, want %v", c.id, tc.code, tc.day, ok, tc.wantOK)
			continue
		}
		if !ok {
			if longest != tc.longest {
				t.Errorf("%s %s-%02d: longest %d, want %d", c.id, tc.code, tc.day, longest, tc.longest)
			}
			continue
		}
		if ref.year != tc.wantISOY {
			t.Errorf("%s %s-%02d: reference %v, want ISO year %d", c.id, tc.code, tc.day, ref, tc.wantISOY)
		}
		if daysFromCivil(ref.year, ref.month, ref.day) > limit {
			t.Errorf("%s %s-%02d: reference %v is after 1972-12-31", c.id, tc.code, tc.day, ref)
		}
		back := c.toCal(ref)
		if got := c.calMonthCode(back.year, back.month); got != tc.code || back.day != tc.day {
			t.Errorf("%s %s-%02d: reference %v reads back as %s-%02d", c.id, tc.code, tc.day, ref, got, back.day)
		}
	}
}

// ── hebrew ──────────────────────────────────────────────────────────────────────────
//
// The three things that define the calendar get one test each: the Metonic cycle and the dechiyot as
// PROPERTIES over thousands of years, the month-code mapping and the arithmetic as transcribed vectors.

// hebrewOf builds a hebrew date from a month CODE, which is how test262 spells every one of them.
func hebrewOf(t *testing.T, year int, code string, day int) calDate {
	t.Helper()
	m, exact, ok := hebrewCalendar.monthFromCode(year, code)
	if !ok || !exact {
		t.Fatalf("hebrew %d-%s does not exist", year, code)
	}
	return calDate{year, m, day}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// The Metonic cycle and the dechiyot, as properties rather than vectors: seven leap years in every 19,
// six possible year lengths, months that sum to the year, and a Rosh Hashanah that never falls on a
// forbidden weekday. A table lifted from expected test values would satisfy none of these.
func TestHebrewYearStructure(t *testing.T) {
	lengths := map[int]bool{353: true, 354: true, 355: true, 383: true, 384: true, 385: true}
	for y := -3000; y <= 9000; y++ {
		yl := hebrewYearLength(y)
		if !lengths[yl] {
			t.Fatalf("hebrew year %d is %d days, which is not one of the six legal lengths", y, yl)
		}
		if leap := hebrewLeap(y); leap != (yl > 365) {
			t.Fatalf("hebrew year %d: leap reports %v but the year is %d days", y, leap, yl)
		}
		if want := 12 + boolInt(hebrewLeap(y)); hebrewMonthCount(y) != want {
			t.Fatalf("hebrew year %d: %d months, want %d", y, hebrewMonthCount(y), want)
		}
		// The month count and the running month index are two statements of the same fact; the whole of
		// the month arithmetic rests on them agreeing.
		if got := hebrewMonthsElapsed(y+1) - hebrewMonthsElapsed(y); got != hebrewMonthCount(y) {
			t.Fatalf("hebrew year %d: monthsElapsed steps by %d but the year has %d months",
				y, got, hebrewMonthCount(y))
		}
		// LO ADU ROSH, the fourth dechiyah. 0 == Sunday, because hebrewEpochDays IS a Sunday.
		if w := mod(hebrewNewYear(y)-hebrewEpochDays, 7); w == 0 || w == 3 || w == 5 {
			t.Fatalf("hebrew year %d begins on weekday %d, which lo ADU rosh forbids", y, w)
		}
	}
	// The seven leap positions of the 19-year cycle, spelled out. 5700 is 0 mod 19, so 5700+p is
	// position p of a cycle.
	for p := 1; p <= 19; p++ {
		want := p == 3 || p == 6 || p == 8 || p == 11 || p == 14 || p == 17 || p == 19
		if got := hebrewLeap(5700 + p); got != want {
			t.Errorf("hebrew cycle position %d (year %d): leap=%v, want %v", p, 5700+p, got, want)
		}
	}
}

// The kevi'ah — the (weekday of Rosh Hashanah, year length, weekday of Pesach) triple — takes only
// fourteen values, and WHICH fourteen is a consequence of the dechiyot rather than an input to them.
// This is the whole of intl402/.../PlainDate/from/hebrew-keviah.js, over its own 3700..5800 range.
func TestHebrewKeviah(t *testing.T) {
	valid := map[string]bool{
		"2D3": true, "2C5": true, "2D5": true, "2C7": true,
		"3R5": true, "3R7": true,
		"5R7": true, "5C1": true, "5D1": true, "5C3": true,
		"7D1": true, "7C3": true, "7D3": true, "7C5": true,
	}
	kind := map[int]byte{353: 'D', 354: 'R', 355: 'C', 383: 'D', 384: 'R', 385: 'C'}
	for y := 3700; y <= 5800; y++ {
		newYear := hebrewToISO(hebrewOf(t, y, "M01", 1))
		pesach := hebrewToISO(hebrewOf(t, y, "M07", 15)) // 15 Nisan
		sym := string([]byte{
			byte('0' + isoDayOfWeek(newYear)%7 + 1),
			kind[hebrewYearLength(y)],
			byte('0' + isoDayOfWeek(pesach)%7 + 1),
		})
		if !valid[sym] {
			t.Fatalf("hebrew year %d has kevi'ah %q, which is not one of the fourteen", y, sym)
		}
	}
}

// The month-code mapping, in both directions and both kinds of year. Adar I is M05L at ordinal 6, and
// every ordinal past it names the month one number LOWER than itself — so ordinal 7 is M06 (Adar II),
// not M07. The codes stop at M12 even though a leap year has thirteen months.
func TestHebrewMonthCodes(t *testing.T) {
	// intl402/.../PlainDate/from/leap-year-hebrew.js — 5784, a deficient leap year.
	leapYear := []struct {
		code string
		days int
	}{{"M01", 30}, {"M02", 29}, {"M03", 29}, {"M04", 29}, {"M05", 30}, {"M05L", 30},
		{"M06", 29}, {"M07", 30}, {"M08", 29}, {"M09", 30}, {"M10", 29}, {"M11", 30}, {"M12", 29}}
	for i, want := range leapYear {
		ordinal := i + 1
		if got := hebrewMonthCodeAt(5784, ordinal); got != want.code {
			t.Errorf("hebrew 5784 ordinal %d is %s, want %s", ordinal, got, want.code)
		}
		m, exact, ok := hebrewCalendar.monthFromCode(5784, want.code)
		if !ok || !exact || m != ordinal {
			t.Errorf("hebrew 5784 %s -> ordinal %d (exact=%v ok=%v), want %d", want.code, m, exact, ok, ordinal)
		}
		if got := hebrewMonthLength(5784, ordinal); got != want.days {
			t.Errorf("hebrew 5784 %s has %d days, want %d", want.code, got, want.days)
		}
	}
	// intl402/.../PlainDate/from/basic-hebrew.js — 5783, a complete common year.
	for i, days := range []int{30, 30, 30, 29, 30, 29, 30, 29, 30, 29, 30, 29} {
		ordinal, code := i+1, "M"+padInt(i+1, 2)
		if got := hebrewMonthCodeAt(5783, ordinal); got != code {
			t.Errorf("hebrew 5783 ordinal %d is %s, want %s", ordinal, got, code)
		}
		if got := hebrewMonthLength(5783, ordinal); got != days {
			t.Errorf("hebrew 5783 %s has %d days, want %d", code, got, days)
		}
	}
	// invalid-month-codes-hebrew.js: M13 is invalid even in a leap year (which HAS thirteen months),
	// and only M05 takes a leap marker.
	for _, y := range []int{5779, 5781} {
		if _, _, ok := hebrewCalendar.monthFromCode(y, "M13"); ok {
			t.Errorf("hebrew %d accepted M13", y)
		}
	}
	for n := 1; n <= 12; n++ {
		code := "M" + padInt(n, 2) + "L"
		_, _, ok := hebrewCalendar.monthFromCode(5779, code)
		if want := n == 5; ok != want {
			t.Errorf("hebrew 5779 %s: ok=%v, want %v", code, ok, want)
		}
	}
	// M05L in a COMMON year is this calendar's code but not that year's month: inexact, and constrained
	// to Adar — which is ordinal 6, the same ordinal Adar I would have had.
	m, exact, ok := hebrewCalendar.monthFromCode(5783, "M05L")
	if !ok || exact || m != 6 {
		t.Errorf("hebrew 5783 M05L -> ordinal %d (exact=%v ok=%v), want 6 inexact", m, exact, ok)
	}
	if got := hebrewMonthCodeAt(5783, m); got != "M06" {
		t.Errorf("hebrew 5783 M05L constrains to %s, want M06", got)
	}
}

// Known correspondences, each from a named test262 file. Between them they pin the molad epoch, the
// dechiyot and the ISO mapping — a phase error anywhere shifts all of them at once.
func TestHebrewAnchors(t *testing.T) {
	for _, tc := range []struct {
		year int
		code string
		day  int
		iso  isoDate
		src  string
	}{
		// intl402/.../PlainYearMonth/from/reference-day-hebrew.js gives the reference ISO DAY of a month.
		{5782, "M04", 1, isoDate{2021, 12, 5}, "Tevet 5782 begins in ISO 2021-12"},
		{5783, "M06", 1, isoDate{2023, 2, 22}, "Adar 5783, reference day 22"},
		{5783, "M12", 1, isoDate{2023, 8, 18}, "Elul 5783, reference day 18"},
		// intl402/.../PlainMonthDay/from/reference-date-noniso-calendar.js
		{5783, "M04", 8, isoDate{2023, 1, 1}, "2023-01-01 is 8 Tevet"},
		// intl402/.../PlainMonthDay/from/reference-year-1972.js asserts this reference date outright.
		{5733, "M04", 26, isoDate{1972, 12, 31}, "M04-26 is 1972-12-31"},
	} {
		cd := hebrewOf(t, tc.year, tc.code, tc.day)
		if got := hebrewToISO(cd); got != tc.iso {
			t.Errorf("%s: hebrew %d-%s-%02d is %v, want %v", tc.src, tc.year, tc.code, tc.day, got, tc.iso)
		}
		if back := hebrewFromISO(tc.iso); back != cd {
			t.Errorf("%s: %v maps back to %v, want %v", tc.src, tc.iso, back, cd)
		}
	}
	// intl402/.../PlainDate/from/calc-epoch-year-hebrew.js — the lengths of Cheshvan and Kislev for
	// years 0..10, which is exactly where an implementation that mishandles the epoch year goes wrong.
	cheshvan := []int{29, 30, 30, 29, 29, 30, 30, 29, 29, 30, 29}
	kislev := []int{30, 30, 30, 29, 30, 30, 30, 30, 29, 30, 30}
	for y := 0; y < len(cheshvan); y++ {
		if got := hebrewMonthLength(y, 2); got != cheshvan[y] {
			t.Errorf("Cheshvan of hebrew year %d has %d days, want %d", y, got, cheshvan[y])
		}
		if got := hebrewMonthLength(y, 3); got != kislev[y] {
			t.Errorf("Kislev of hebrew year %d has %d days, want %d", y, got, kislev[y])
		}
	}
	// The years test262 names by kind: from/constrain-day-hebrew.js and until/wrapping-at-end-of-month.
	for _, tc := range []struct{ year, kind int }{
		{5778, 0}, {5779, +1}, {5781, -1}, {5782, 0}, {5783, +1}, {5784, -1},
	} {
		if got := hebrewYearKind(tc.year); got != tc.kind {
			t.Errorf("hebrew year %d is kind %d (%d days), want %d",
				tc.year, got, hebrewYearLength(tc.year), tc.kind)
		}
	}
}

// CalendarDateAdd across the leap month — intl402/.../PlainDate/prototype/add/leap-months-hebrew.js.
// The YEAR step moves the month CODE and the MONTH step moves the running month index; they are two
// different operations, and every row with a leap year on one side only separates them.
func TestHebrewAddVectors(t *testing.T) {
	for _, tc := range []struct {
		y1            int
		c1            string
		years, months int
		y2            int
		c2            string
		src           string
	}{
		{5783, "M06", 1, 0, 5784, "M06", "common Adar +1y is leap-year Adar II"},
		{5783, "M06", 2, 0, 5785, "M06", "…+2y across a leap year is common Adar"},
		{5784, "M05L", 1, 0, 5785, "M06", "Adar I +1y constrains onto Adar"},
		{5784, "M06", 1, 0, 5785, "M06", "Adar II +1y is Adar"},
		{5783, "M08", 1, 0, 5784, "M08", "+1y keeps the code across the inserted month"},
		{5782, "M05L", 2, 0, 5784, "M05L", "Adar I +2y is Adar I"},
		{5782, "M06", 2, 0, 5784, "M06", "Adar II +2y is Adar II"},
		{5785, "M06", -1, 0, 5784, "M06", "Adar -1y is Adar II"},
		{5784, "M05L", -1, 0, 5783, "M06", "Adar I -1y constrains onto Adar"},
		{5784, "M04", 0, 1, 5784, "M05", "+1mo"},
		{5784, "M04", 0, 2, 5784, "M05L", "+2mo lands IN the leap month"},
		{5784, "M04", 0, 3, 5784, "M06", "+3mo"},
		{5784, "M05L", 0, 1, 5784, "M06", "Adar I +1mo is Adar II"},
		{5783, "M04", 0, 2, 5783, "M06", "+2mo in a common year skips no month"},
		{5783, "M06", 0, 12, 5784, "M05L", "+12mo out of a 12-month year"},
		{5783, "M06", 0, 13, 5784, "M06", "+13mo"},
		{5784, "M05L", 0, 12, 5785, "M05", "+12mo out of a 13-month year falls one month short"},
		{5784, "M05L", 0, 13, 5785, "M06", "+13mo"},
		{5784, "M06", 0, 12, 5785, "M06", "+12mo"},
		{5783, "M08", 0, 13, 5784, "M08", "+13mo keeps the code across the inserted month"},
		{5783, "M08", 1, 12, 5785, "M08", "1y 12mo, the leap year crossed by the YEARS part"},
		{5784, "M07", 2, 13, 5787, "M07", "2y 13mo, the leap year crossed by the MONTHS part"},
		{5783, "M06", 0, 24, 5785, "M05", "+24mo across a leap year"},
		{5783, "M06", 0, 25, 5785, "M06", "+25mo"},
		{5782, "M05L", 0, 24, 5784, "M05", "+24mo from Adar I"},
		{5782, "M06", 0, 24, 5784, "M05L", "+24mo from Adar II lands in Adar I"},
		{5784, "M07", 0, -1, 5784, "M06", "-1mo"},
		{5784, "M07", 0, -2, 5784, "M05L", "-2mo lands in the leap month"},
		{5784, "M06", 0, -1, 5784, "M05L", "Adar II -1mo is Adar I"},
		{5784, "M05L", 0, -1, 5784, "M05", "Adar I -1mo is Shevat"},
		{5785, "M06", 0, -12, 5784, "M06", "-12mo"},
		{5785, "M06", 0, -13, 5784, "M05L", "-13mo"},
		{5784, "M05L", 0, -12, 5783, "M06", "-12mo from Adar I"},
		{5784, "M05L", 0, -13, 5783, "M05", "-13mo"},
		{5784, "M06", 0, -12, 5783, "M07", "-12mo from Adar II is Nisan"},
		{5785, "M06", 0, -24, 5783, "M07", "-24mo"},
		{5784, "M04", -2, -12, 5781, "M04", "-2y -12mo"},
		{5784, "M04", -1, -13, 5782, "M04", "-1y -13mo"},
		{5784, "M05L", 0, -24, 5782, "M06", "-24mo from Adar I"},
		{5784, "M06", 0, -24, 5782, "M07", "-24mo from Adar II"},
	} {
		got, _ := hebrewAddYM(hebrewOf(t, tc.y1, tc.c1, 1), tc.years, tc.months)
		want := hebrewOf(t, tc.y2, tc.c2, 1)
		if got != want {
			t.Errorf("%s: hebrew %d-%s-01 + %dy %dmo gave %d-%s-%02d, want %d-%s-01",
				tc.src, tc.y1, tc.c1, tc.years, tc.months,
				got.year, hebrewMonthCodeAt(got.year, got.month), got.day, tc.y2, tc.c2)
		}
	}
}

// CalendarDateUntil across the leap month.
//
// THIS is the test that decides hebrewSurpasses's ordering, and no round-trip law can: every M05L row
// below has TWO (years, months, days) splits that add back correctly, and only one is right. The first
// block is intl402/.../PlainDate/prototype/until/leap-months-hebrew.js — note that M05L→M06 FORWARD is a
// whole year while the same pair BACKWARDS is twelve months, which is why the month code has to break
// the tie and break it asymmetrically. The second block is until/wrapping-at-end-of-month-hebrew.js,
// where a day that does not exist in the probed month has to outrank that code tiebreak.
func TestHebrewUntilVectors(t *testing.T) {
	for _, tc := range []struct {
		y1         int
		c1         string
		d1         int
		y2         int
		c2         string
		d2         int
		largest    tunit
		wy, wm, wd int
		src        string
	}{
		// ── until/leap-months-hebrew.js
		{5783, "M05", 1, 5784, "M05", 1, uYear, 1, 0, 0, "M05-M05 common-leap"},
		{5783, "M05", 1, 5784, "M05", 1, uMonth, 0, 12, 0, "M05-M05 common-leap is 12mo"},
		{5784, "M05", 1, 5785, "M05", 1, uYear, 1, 0, 0, "M05-M05 leap-common"},
		{5784, "M05", 1, 5785, "M05", 1, uMonth, 0, 13, 0, "…is 13mo not 12mo"},
		{5783, "M05", 1, 5785, "M05", 1, uYear, 2, 0, 0, "M05-M05 common-common"},
		{5783, "M05", 1, 5785, "M05", 1, uMonth, 0, 25, 0, "…is 25mo not 24mo"},
		{5783, "M06", 1, 5784, "M06", 1, uYear, 1, 0, 0, "M06-M06 common-leap"},
		{5783, "M06", 1, 5784, "M06", 1, uMonth, 0, 13, 0, "…is 13mo not 12mo"},
		{5784, "M06", 1, 5785, "M06", 1, uYear, 1, 0, 0, "M06-M06 leap-common"},
		{5784, "M06", 1, 5785, "M06", 1, uMonth, 0, 12, 0, "…is 12mo"},
		{5783, "M06", 1, 5785, "M06", 1, uYear, 2, 0, 0, "M06-M06 common-common"},
		{5783, "M06", 1, 5785, "M06", 1, uMonth, 0, 25, 0, "…is 25mo not 24mo"},
		{5783, "M05", 1, 5784, "M05L", 1, uYear, 1, 1, 0, "M05-M05L is 1y 1mo"},
		{5783, "M05", 1, 5784, "M05L", 1, uMonth, 0, 13, 0, "M05-M05L is 13mo"},
		{5784, "M05L", 1, 5785, "M05", 1, uYear, 0, 12, 0, "M05L-M05 is 12mo not 1y"},
		{5783, "M06", 1, 5784, "M05L", 1, uYear, 0, 12, 0, "M06-M05L is 12mo not 1y"},
		{5784, "M05L", 1, 5785, "M06", 1, uYear, 1, 0, 0, "M05L-M06 IS 1y (calendar-specific constraining)"},
		{5784, "M05L", 1, 5785, "M06", 1, uMonth, 0, 13, 0, "M05L-M06 is 13mo"},
		{5783, "M07", 1, 5784, "M06", 1, uYear, 0, 12, 0, "M07-M06 common-leap is 12mo not 11mo"},
		// negative
		{5785, "M05", 1, 5784, "M05", 1, uYear, -1, 0, 0, "backwards M05-M05"},
		{5785, "M05", 1, 5784, "M05", 1, uMonth, 0, -13, 0, "…is -13mo not -12mo"},
		{5784, "M05", 1, 5783, "M05", 1, uMonth, 0, -12, 0, "leap-common backwards is -12mo"},
		{5785, "M06", 1, 5784, "M06", 1, uMonth, 0, -12, 0, "M06 backwards is -12mo"},
		{5784, "M06", 1, 5783, "M06", 1, uMonth, 0, -13, 0, "…is -13mo"},
		{5785, "M05", 1, 5784, "M05L", 1, uYear, 0, -12, 0, "M05-M05L backwards is -12mo not -1y"},
		{5784, "M05L", 1, 5783, "M05", 1, uYear, -1, -1, 0, "M05L-M05 backwards is -1y -1mo"},
		{5785, "M06", 1, 5784, "M05L", 1, uYear, -1, -1, 0, "M06-M05L backwards is -1y -1mo"},
		{5784, "M05L", 1, 5783, "M06", 1, uYear, 0, -12, 0, "M05L-M06 backwards is -12mo, NOT -1y"},
		{5784, "M05L", 1, 5783, "M06", 1, uMonth, 0, -12, 0, "M05L-M06 backwards is -12mo"},

		// ── until/wrapping-at-end-of-month-hebrew.js
		{5783, "M07", 29, 5783, "M08", 29, uMonth, 0, 1, 0, "Nisan 29 to Iyar 29 is one month"},
		{5783, "M07", 30, 5783, "M08", 29, uMonth, 0, 0, 29, "Nisan 30 to Iyar 29 is 29 days"},
		{5783, "M09", 29, 5783, "M12", 29, uMonth, 0, 3, 0, "Sivan 29 to Elul 29 is 3 months"},
		{5783, "M09", 30, 5783, "M12", 29, uMonth, 0, 2, 29, "Sivan 30 to Elul 29 is 2mo 29d"},
		{5783, "M11", 29, 5786, "M04", 29, uMonth, 0, 30, 0, "Av 29 5783 to Tevet 29 5786 is 30 months"},
		{5783, "M11", 29, 5786, "M04", 29, uYear, 2, 5, 0, "…or 2y 5mo"},
		{5783, "M11", 30, 5786, "M04", 29, uMonth, 0, 29, 29, "Av 30 … is 29mo 29d, not 30mo"},
		{5783, "M11", 30, 5786, "M04", 29, uYear, 2, 4, 29, "…or 2y 4mo 29d"},
		{5783, "M02", 29, 5784, "M02", 29, uMonth, 0, 12, 0, "29 Cheshvan to 29 Cheshvan is 12mo"},
		{5783, "M02", 29, 5784, "M02", 29, uYear, 1, 0, 0, "…or 1y"},
		{5783, "M02", 30, 5784, "M02", 29, uMonth, 0, 11, 29, "30 Cheshvan … is 11mo 29d, not 12mo"},
		{5783, "M02", 30, 5784, "M02", 29, uYear, 0, 11, 29, "…and NOT 1y"},
		{5783, "M03", 29, 5784, "M03", 29, uYear, 1, 0, 0, "29 Kislev to 29 Kislev is 1y"},
		{5783, "M03", 30, 5784, "M03", 29, uYear, 0, 11, 29, "30 Kislev … is 11mo 29d, not 1y"},
		{5784, "M05L", 29, 5785, "M06", 29, uMonth, 0, 13, 0, "29 Adar I to 29 Adar is 13 months"},
		{5784, "M05L", 29, 5785, "M06", 29, uYear, 1, 0, 0, "…or 1 year"},
		{5784, "M05L", 30, 5785, "M06", 29, uMonth, 0, 12, 29, "30 Adar I … is 12mo 29d, not 13mo"},
		{5784, "M05L", 30, 5785, "M06", 29, uYear, 0, 12, 29, "…and NOT 1 year"},
	} {
		d1 := hebrewToISO(hebrewOf(t, tc.y1, tc.c1, tc.d1))
		d2 := hebrewToISO(hebrewOf(t, tc.y2, tc.c2, tc.d2))
		y, m, _, d := calDateUntil(&hebrewCalendar, d1, d2, tc.largest)
		if y != tc.wy || m != tc.wm || d != tc.wd {
			t.Errorf("%s: %d-%s-%02d -> %d-%s-%02d (largest %v) gave %dy %dmo %dd, want %dy %dmo %dd",
				tc.src, tc.y1, tc.c1, tc.d1, tc.y2, tc.c2, tc.d2, tc.largest, y, m, d, tc.wy, tc.wm, tc.wd)
		}
	}
	// intl402/.../PlainDate/prototype/since/leap-year-since.js, spelled in ISO because the test is:
	// new PlainDate(1968, 3, 1, "hebrew").since(new PlainDate(1967, 2, 28, "hebrew"), {largestUnit:
	// "years"}) is P1Y13D. `since` is `until` negated, so the difference here is -1y -13d — 18 Adar I
	// 5727 to 1 Adar 5728, an M05L→M06 pair with a day remainder, backwards. The file itself cannot run
	// for us: its other three cases need the chinese calendar.
	if y, m, _, d := calDateUntil(&hebrewCalendar, isoDate{1968, 3, 1}, isoDate{1967, 2, 28}, uYear); y != -1 || m != 0 || d != -13 {
		t.Errorf("leap-year-since: 1968-03-01 -> 1967-02-28 gave %dy %dmo %dd, want -1y 0mo -13d", y, m, d)
	}
}

// TestYearRepresentableBound: every calendar's years at the ends of Temporal's range lie inside
// ±yearRepresentableBound, so the bound rejects no representable year.
func TestYearRepresentableBound(t *testing.T) {
	for id, c := range calendars {
		lo, hi := c.toCal(isoDate{-271821, 4, 19}).year, c.toCal(isoDate{275760, 9, 13}).year
		if lo <= -yearRepresentableBound || hi >= yearRepresentableBound {
			t.Errorf("%s (%d): years %d..%d reach the bound %d", c.id, id, lo, hi, yearRepresentableBound)
		}
		if c.yearRepresentable(999999) || c.yearRepresentable(-999999) {
			t.Errorf("%s: year ±999999 representable", c.id)
		}
	}
}
