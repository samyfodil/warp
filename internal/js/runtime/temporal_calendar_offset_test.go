package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// The year-offset calendars, which relabel the ISO year by a constant and leave the month/day structure
// alone. Each case fails without the behavior it pins:
//   - identity: "unsupported calendar identifier" at the CanonicalizeCalendar choke point;
//   - leap years: the ISO rule applied to the OFFSET year number (see offsetCalendar);
//   - month-day: 02-30 constrains to 02-28 if the reference year is the raw ISO 1972 in the calendar's
//     own field space (see monthDayRefCalYear).
func TestCalendarOffsetCalendars(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// ── buddhist: BE == ISO + 543 ───────────────────────────────────────────────
		{"a buddhist date keeps its calendar id",
			eq(`new Temporal.PlainDate(2000, 1, 1, "buddhist").calendarId`, `"buddhist"`), value.Number(1)},
		{"ISO 2000 is buddhist 2543",
			`new Temporal.PlainDate(2000, 1, 1, "buddhist").year`, value.Number(2543)},
		{"ISO 0001 is buddhist 544",
			`new Temporal.PlainDate(1, 1, 1, "buddhist").year`, value.Number(544)},
		{"the month and day are untouched",
			eq(`new Temporal.PlainDate(2000, 3, 6, "buddhist").monthCode + " " + new Temporal.PlainDate(2000, 3, 6, "buddhist").day`,
				`"M03 6"`), value.Number(1)},
		{"a buddhist date reports the be era",
			eq(`new Temporal.PlainDate(2000, 1, 1, "buddhist").era`, `"be"`), value.Number(1)},
		{"the be era year is the arithmetic year",
			`new Temporal.PlainDate(2000, 1, 1, "buddhist").eraYear`, value.Number(2543)},
		// "be" is the ONLY era, so a non-positive era year is not remapped to a backward-counting partner.
		{"be era year 0 is not remapped",
			`Temporal.PlainDate.from({ calendar:"buddhist", era:"be", eraYear:0, monthCode:"M01", day:1 }).year`,
			value.Number(0)},
		{"be era year -1 is not remapped",
			`Temporal.PlainDate.from({ calendar:"buddhist", era:"be", eraYear:-1, monthCode:"M01", day:1 }).eraYear`,
			value.Number(-1)},
		{"an unknown era is a RangeError",
			`(function(){ try { Temporal.PlainDate.from({ calendar:"buddhist", era:"xyz", eraYear:1, month:1, day:1 }); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},

		// Leap trap: ISO 1972 is a leap year; its buddhist label 2515 is not divisible by 4.
		{"buddhist 2515 is a leap year (ISO 1972)",
			`Temporal.PlainDate.from({ calendar:"buddhist", year:2515, month:1, day:1 }).inLeapYear ? 1 : 0`,
			value.Number(1)},
		{"February of buddhist 2515 has 29 days",
			`Temporal.PlainDate.from({ calendar:"buddhist", year:2515, month:2, day:1 }).daysInMonth`,
			value.Number(29)},
		{"buddhist 2514 is a common year (ISO 1971)",
			`Temporal.PlainDate.from({ calendar:"buddhist", year:2514, month:1, day:1 }).inLeapYear ? 1 : 0`,
			value.Number(0)},
		{"a buddhist year is 366 days when its ISO year is leap",
			`Temporal.PlainDate.from({ calendar:"buddhist", year:2515, month:1, day:1 }).daysInYear`,
			value.Number(366)},
		{"a buddhist year has 12 months",
			`new Temporal.PlainDate(2000, 1, 1, "buddhist").monthsInYear`, value.Number(12)},
		{"dayOfYear counts from the calendar year's first day",
			`Temporal.PlainDate.from({ calendar:"buddhist", year:2543, month:3, day:1 }).dayOfYear`,
			value.Number(61)},

		// ── PlainMonthDay: the reference year lives in the CALENDAR's field space ───
		// The stored reference year is ISO 1972, a LEAP year, so 02-30 must constrain to 02-29; taking 1972 as
		// the buddhist year (ISO 1429) would give 02-28.
		{"a buddhist month-day constrains 02-30 to the leap day",
			`Temporal.PlainMonthDay.from({ calendar:"buddhist", monthCode:"M02", day:30 }, { overflow:"constrain" }).day`,
			value.Number(29)},
		{"M13 is not a valid month code for a 12-month calendar",
			`(function(){ try { Temporal.PlainMonthDay.from({ calendar:"buddhist", monthCode:"M13", day:1 }); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},
		// A month-day discards the year, so an absurd one is rejected BEFORE the month is constrained.
		{"an out-of-range year bails out before constraining",
			`(function(){ try { Temporal.PlainMonthDay.from({ calendar:"buddhist", year:999999, monthCode:"M02", day:29 }); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},

		// ── string forms ───────────────────────────────────────────────────────────
		{"a full annotated date string carries the calendar",
			eq(`Temporal.PlainDate.from("2000-01-01[u-ca=buddhist]").year + " " + Temporal.PlainDate.from("2000-01-01[u-ca=buddhist]").era`,
				`"2543 be"`), value.Number(1)},
		// The day-less short form is ISO-ONLY, so an annotation naming another calendar is a RangeError.
		{"a year-month short string may not carry a calendar",
			`(function(){ try { Temporal.PlainYearMonth.from("1976-11[u-ca=buddhist]"); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},

		// ── weekOfYear/yearOfWeek are ISO-ONLY ────────────────────────────────────
		{"weekOfYear is undefined for a non-ISO calendar",
			`(function(){ return new Temporal.PlainDate(2000,1,1,"buddhist").weekOfYear === undefined ? 1 : 0 })()`,
			value.Number(1)},
		{"yearOfWeek is undefined for a non-ISO calendar",
			`(function(){ return new Temporal.PlainDate(2000,1,1,"buddhist").yearOfWeek === undefined ? 1 : 0 })()`,
			value.Number(1)},

		// ── roc: ROC == ISO - 1911, a forward/backward era pair with no year zero ──
		{"ISO 2000 is roc 89",
			`new Temporal.PlainDate(2000, 1, 1, "roc").year`, value.Number(89)},
		{"roc 89 reports the roc era",
			eq(`new Temporal.PlainDate(2000, 1, 1, "roc").era`, `"roc"`), value.Number(1)},
		// ISO 0001 is ROC year -1910, which the backward-counting "broc" era numbers 1911.
		{"ISO 0001 is roc -1910",
			`new Temporal.PlainDate(1, 1, 1, "roc").year`, value.Number(-1910)},
		{"ISO 0001 is 1911 broc",
			eq(`new Temporal.PlainDate(1, 1, 1, "roc").era + " " + new Temporal.PlainDate(1, 1, 1, "roc").eraYear`,
				`"broc 1911"`), value.Number(1)},
		// The roc/broc boundary is the arithmetic year boundary — the Republic was founded 1912-01-01 —
		// and there is no year zero: 1 broc is the year before 1 roc.
		{"roc year 1 is ISO 1912",
			`Temporal.PlainDate.from({ calendar:"roc", era:"roc", eraYear:1, monthCode:"M06", day:15 }).year`,
			value.Number(1)},
		{"broc 1 is roc year 0",
			`Temporal.PlainDate.from({ calendar:"roc", era:"broc", eraYear:1, monthCode:"M06", day:15 }).year`,
			value.Number(0)},
		{"roc year 0 reports 1 broc",
			eq(`Temporal.PlainDate.from({ calendar:"roc", year:0, monthCode:"M06", day:15 }).era`, `"broc"`),
			value.Number(1)},
		{"subtracting a year across the era boundary lands in 1 roc",
			eq(`(function(){ const d = Temporal.PlainDate.from({ calendar:"roc", era:"broc", eraYear:1, monthCode:"M06", day:15 })
					.subtract(new Temporal.Duration(-1));
				return d.year + " " + d.era + " " + d.eraYear })()`, `"1 roc 1"`), value.Number(1)},
		// Leap trap again: ISO 1972 is roc 61, not divisible by 4.
		{"roc 61 is a leap year (ISO 1972)",
			`Temporal.PlainDate.from({ calendar:"roc", year:61, month:1, day:1 }).inLeapYear ? 1 : 0`,
			value.Number(1)},
		{"February of roc 61 has 29 days",
			`Temporal.PlainDate.from({ calendar:"roc", year:61, month:2, day:1 }).daysInMonth`,
			value.Number(29)},
		{"a roc month-day constrains 02-30 to the leap day",
			`Temporal.PlainMonthDay.from({ calendar:"roc", monthCode:"M02", day:30 }, { overflow:"constrain" }).day`,
			value.Number(29)},
		{"a roc year-month short string is still rejected",
			`(function(){ try { Temporal.PlainYearMonth.from("1976-11[u-ca=roc]"); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},

		// ── japanese: the ISO year, relabelled by regnal era ──────────────────────
		{"a japanese date keeps the ISO year",
			`new Temporal.PlainDate(2000, 1, 1, "japanese").year`, value.Number(2000)},
		{"ISO 2000 is heisei 12",
			eq(`new Temporal.PlainDate(2000, 1, 1, "japanese").era + " " + new Temporal.PlainDate(2000, 1, 1, "japanese").eraYear`,
				`"heisei 12"`), value.Number(1)},

		// Arithmetic year 2019 is SPLIT: 04-30 is Heisei 31 and 05-01 is Reiwa 1.
		{"2019-04-30 is heisei 31",
			eq(`new Temporal.PlainDate(2019, 4, 30, "japanese").era + " " + new Temporal.PlainDate(2019, 4, 30, "japanese").eraYear`,
				`"heisei 31"`), value.Number(1)},
		{"2019-05-01 is reiwa 1",
			eq(`new Temporal.PlainDate(2019, 5, 1, "japanese").era + " " + new Temporal.PlainDate(2019, 5, 1, "japanese").eraYear`,
				`"reiwa 1"`), value.Number(1)},
		// The other three modern transitions, each also mid-year.
		{"1989-01-07 is showa 64",
			eq(`new Temporal.PlainDate(1989, 1, 7, "japanese").era + " " + new Temporal.PlainDate(1989, 1, 7, "japanese").eraYear`,
				`"showa 64"`), value.Number(1)},
		{"1989-01-08 is heisei 1",
			eq(`new Temporal.PlainDate(1989, 1, 8, "japanese").era + " " + new Temporal.PlainDate(1989, 1, 8, "japanese").eraYear`,
				`"heisei 1"`), value.Number(1)},
		{"1926-12-24 is taisho 15",
			eq(`new Temporal.PlainDate(1926, 12, 24, "japanese").era + " " + new Temporal.PlainDate(1926, 12, 24, "japanese").eraYear`,
				`"taisho 15"`), value.Number(1)},
		{"1926-12-25 is showa 1",
			eq(`new Temporal.PlainDate(1926, 12, 25, "japanese").era + " " + new Temporal.PlainDate(1926, 12, 25, "japanese").eraYear`,
				`"showa 1"`), value.Number(1)},
		{"1912-07-29 is meiji 45",
			eq(`new Temporal.PlainDate(1912, 7, 29, "japanese").era + " " + new Temporal.PlainDate(1912, 7, 29, "japanese").eraYear`,
				`"meiji 45"`), value.Number(1)},
		{"1912-07-30 is taisho 1",
			eq(`new Temporal.PlainDate(1912, 7, 30, "japanese").era + " " + new Temporal.PlainDate(1912, 7, 30, "japanese").eraYear`,
				`"taisho 1"`), value.Number(1)},

		// meiji's label starts at the Gregorian adoption (1873-01-01 == Meiji 6), not the 1868 proclamation;
		// earlier dates fall back to ce.
		{"1872-12-31 is ce 1872, not meiji",
			eq(`new Temporal.PlainDate(1872, 12, 31, "japanese").era + " " + new Temporal.PlainDate(1872, 12, 31, "japanese").eraYear`,
				`"ce 1872"`), value.Number(1)},
		{"1873-01-01 is meiji 6",
			eq(`new Temporal.PlainDate(1873, 1, 1, "japanese").era + " " + new Temporal.PlainDate(1873, 1, 1, "japanese").eraYear`,
				`"meiji 6"`), value.Number(1)},
		{"1868-10-23, after the historical proclamation, is still ce 1868",
			eq(`new Temporal.PlainDate(1868, 10, 23, "japanese").era + " " + new Temporal.PlainDate(1868, 10, 23, "japanese").eraYear`,
				`"ce 1868"`), value.Number(1)},

		// Era-based construction is a TOTAL affine map, then relabelled by the resulting date.
		{"reiwa 1 with an April month-day resolves to heisei 31",
			eq(`(function(){ const d = Temporal.PlainDate.from({ calendar:"japanese", era:"reiwa", eraYear:1, monthCode:"M04", day:30 });
				return d.year + " " + d.era + " " + d.eraYear })()`, `"2019 heisei 31"`), value.Number(1)},
		{"heisei 31 with a May month-day resolves to reiwa 1",
			eq(`(function(){ const d = Temporal.PlainDate.from({ calendar:"japanese", era:"heisei", eraYear:31, monthCode:"M05", day:1 });
				return d.year + " " + d.era + " " + d.eraYear })()`, `"2019 reiwa 1"`), value.Number(1)},
		{"heisei 100 resolves to reiwa 70",
			eq(`(function(){ const d = Temporal.PlainDate.from({ calendar:"japanese", era:"heisei", eraYear:100, monthCode:"M12", day:31 });
				return d.year + " " + d.era + " " + d.eraYear })()`, `"2088 reiwa 70"`), value.Number(1)},
		{"showa 100 resolves to reiwa 7",
			eq(`(function(){ const d = Temporal.PlainDate.from({ calendar:"japanese", era:"showa", eraYear:100, monthCode:"M12", day:31 });
				return d.year + " " + d.era + " " + d.eraYear })()`, `"2025 reiwa 7"`), value.Number(1)},
		{"japanese falls back to the gregorian pair below meiji",
			eq(`(function(){ const d = Temporal.PlainDate.from({ calendar:"japanese", era:"bce", eraYear:1, monthCode:"M01", day:1 });
				return d.year + " " + d.era + " " + d.eraYear })()`, `"0 bce 1"`), value.Number(1)},
		{"the japanese ce era accepts the ad alias",
			eq(`Temporal.PlainDate.from({ calendar:"japanese", era:"ad", eraYear:1000, monthCode:"M01", day:1 }).era`,
				`"ce"`), value.Number(1)},
		{"a japanese month-day constrains 02-30 to the leap day",
			`Temporal.PlainMonthDay.from({ calendar:"japanese", monthCode:"M02", day:30 }, { overflow:"constrain" }).day`,
			value.Number(29)},

		// ── the ASCII-only case fold still holds for the new identifier ───────────
		{"a calendar id is matched case-insensitively",
			eq(`new Temporal.PlainDate(2000, 1, 1, "BUDDHIST").calendarId`, `"buddhist"`), value.Number(1)},
		// U+0130 must NOT fold to "i": the spec lowercases ASCII only.
		{"a dotted capital I is not an ASCII i",
			`(function(){ try { new Temporal.PlainDate(2000,1,1,"İSO8601"); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}
