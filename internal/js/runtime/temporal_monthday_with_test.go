package runtime

import "testing"

// Temporal.PlainMonthDay.prototype.with reads « YEAR, MONTH, MONTH-CODE, DAY » and hands the merged
// record to CalendarMonthDayFromFields (CalendarResolveFields + CalendarMonthDayToISOReferenceDate):
//
//   - CalendarResolveFields: a month that disagrees with the monthCode is a RangeError
//     (built-ins/Temporal/PlainMonthDay/prototype/with/basic.js).
//   - The YEAR is read, so `md.with({year})` is a complete partial, and reaches RegulateISODate only as
//     an overflow input: the result's ISO year is always 1972, so an absurd year is never a range error
//     (with/iso-year-used-only-for-overflow.js).
//
// Node v23.11 has no Temporal, so the expected values are the spec's, read off
// CalendarMonthDayToISOReferenceDate and the two test262 files above.
//
// Ablation: drop `!f.hasYear` from the "at least one field" test in hostMonthDayWith and rows Y1-Y6 fail
// with a TypeError; drop the month/monthCode agreement check in monthDayISORef and D3 returns "M11".
func TestPlainMonthDayWithMergesTheFullFieldSet(t *testing.T) {
	const md = `var md = Temporal.PlainMonthDay.from("01-15"); `
	const leap = `var leap = new Temporal.PlainMonthDay(2, 29, "iso8601", 1972); `
	show := func(expr string) string {
		return `(function(){ try { var r = ` + expr +
			`; return r.monthCode + "/" + r.day } catch (e) { return "ERR:" + e.name } })()`
	}
	runTierStringCases(t, []tierStringCase{
		// ── the month/monthCode agreement check ─────────────────────────────────────────────────
		{"D1 monthCode alone", md + show(`md.with({monthCode: "M12"})`), "M12/15"},
		{"D2 month and monthCode agree", md + show(`md.with({month: 12, monthCode: "M12"})`), "M12/15"},
		{"D3 month and monthCode disagree", md + show(`md.with({month: 12, monthCode: "M11"})`), "ERR:RangeError"},
		// CalendarFieldKeysToIgnore groups MONTH with MONTH-CODE: a partial `month` REPLACES the receiver's
		// monthCode, so this is December, not a conflict.
		{"D4 a bare month overrides the receiver's code", md + show(`md.with({month: 12})`), "M12/15"},

		// ── the year ────────────────────────────────────────────────────────────────────────────
		{"Y1 year alone is a complete partial", md + show(`md.with({year: 2000})`), "M01/15"},
		{"Y2 year with a month", md + show(`md.with({year: 2000, month: 12})`), "M12/15"},
		// The ISO year is an overflow input only: -999999 is far outside Temporal's representable
		// range and must NOT be range-checked.
		{"Y3 out-of-range year is not checked", md + show(`md.with({year: -999999})`), "M01/15"},
		{"Y4 a common year constrains 02-29", leap + show(`leap.with({year: -999999})`), "M02/28"},
		{"Y5 …and rejects it under overflow:reject", leap +
			show(`leap.with({year: -999999}, {overflow: "reject"})`), "ERR:RangeError"},
		{"Y6 a leap year keeps 02-29", leap + show(`leap.with({year: -1000000})`), "M02/29"},
		// With NO year the reference year 1972 stands, so 02-29 survives on its own.
		{"Y7 no year keeps 02-29", leap + show(`leap.with({day: 29})`), "M02/29"},

		// ── what must not change ────────────────────────────────────────────────────────────────
		{"N1 day alone", md + show(`md.with({day: 22})`), "M01/22"},
		{"N2 an unrecognized field is not a field", md + show(`md.with({months: 12})`), "ERR:TypeError"},
		{"N3 an empty bag", md + show(`md.with({})`), "ERR:TypeError"},
		{"N4 a recognized field beside an unrecognized one", md +
			show(`md.with({monthCode: "M12", days: 1})`), "M12/15"},
		{"N5 calendar is still rejected", md + show(`md.with({day: 1, calendar: "iso8601"})`), "ERR:TypeError"},
		{"N6 timeZone is still rejected", md + show(`md.with({day: 1, timeZone: "UTC"})`), "ERR:TypeError"},
		// A leap month code the ISO calendar does not have is still a RangeError, and the options are
		// still read BEFORE that validation (with/options-read-before-algorithmic-validation.js).
		{"N7 a leap monthCode", md + show(`md.with({monthCode: "M08L"})`), "ERR:RangeError"},
		// Outside the ISO calendar a numeric month still needs a year, which the partial can give.
		{"N8 gregory month without a year", `var g = Temporal.PlainMonthDay.from({monthCode: "M01", day: 15, calendar: "gregory"}); ` +
			show(`g.with({month: 12})`), "ERR:TypeError"},
		{"N9 gregory month WITH a year", `var g = Temporal.PlainMonthDay.from({monthCode: "M01", day: 15, calendar: "gregory"}); ` +
			show(`g.with({year: 2000, month: 12})`), "M12/15"},
	})
}
