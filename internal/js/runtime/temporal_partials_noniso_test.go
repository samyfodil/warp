package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// PlainYearMonth and PlainMonthDay are the two types whose stored ISO date is a REFERENCE rather than
// the date the caller named, and both reference rules are calendar-dependent (invisible in the ISO and
// Gregorian calendars).

// ToTemporalYearMonth from a STRING runs the parsed ISO date through the calendar (ISODateToFields +
// CalendarYearMonthFromFields), because the calendar year-month holding that day is not the ISO one
// (intl402/.../PlainYearMonth/prototype/equals,since,until/canonicalize-calendar.js).
func TestYearMonthFromStringUsesTheCalendarsMonth(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// ISO 2024-06-08 is the FIRST day of AH 1445-M12, so that is the year-month the string names —
		// not the AH 1445-M11 that ISO 2024-06-01 falls in.
		{"islamic-civil", `(function(){
			const b = Temporal.PlainYearMonth.from("2024-06-08[u-ca=islamic-civil]");
			return b.year === 1445 && b.month === 12 && b.toString() === "2024-06-08[u-ca=islamic-civil]" ? 1 : 0 })()`,
			value.Number(1)},
		{"…and it equals the same year-month built from fields", `(function(){
			const i = new Temporal.PlainYearMonth(2024, 6, "islamic-civil", 8);
			return i.equals("2024-06-08[u-ca=islamicc]") && i.equals({ year: 1445, month: 12, calendar: "islamicc" }) ? 1 : 0 })()`,
			value.Number(1)},
		{"coptic, whose months are not ISO's either", `(function(){
			const b = Temporal.PlainYearMonth.from("2024-06-08[u-ca=coptic]");
			const c = Temporal.PlainDate.from("2024-06-08[u-ca=coptic]");
			return b.year === c.year && b.month === c.month ? 1 : 0 })()`, value.Number(1)},
		// Control: in the ISO calendar the reference day IS the ISO month's first, so a day in the string
		// must still be discarded.
		{"iso8601 keeps the ISO month's first day", `(function(){
			const b = Temporal.PlainYearMonth.from("2024-06-08");
			return b.toString() === "2024-06" && Temporal.PlainDate.from(b.toString() + "-01").equals("2024-06-01") ? 1 : 0 })()`,
			value.Number(1)},
		{"gregory too", `(function(){
			const b = Temporal.PlainYearMonth.from("2024-06-08[u-ca=gregory]");
			return b.year === 2024 && b.month === 6 && b.toString() === "2024-06-01[u-ca=gregory]" ? 1 : 0 })()`,
			value.Number(1)},
		{"the day-less short form is still ISO-only", `(function(){
			try { Temporal.PlainYearMonth.from("2024-06[u-ca=islamic-civil]") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		// The day reaches isValidISODate rather than being replaced by 1 before the check.
		{"an impossible day is rejected, not silently replaced", `(function(){
			try { Temporal.PlainYearMonth.from("2024-02-30") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

// CalendarResolveFields for a month-day: outside the ISO calendar a NUMERIC month needs a year to mean
// anything, so a bag carrying `month` without one is a TypeError — and, being a missing-field
// TypeError, it fires before any RangeError the same bag would also earn.
// intl402/.../PlainMonthDay/from/{fields-underspecified,calendarresolvefields-error-ordering-islamic}.js
func TestMonthDayNumericMonthNeedsAYearOutsideISO(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"gregory month without a year", `(function(){
			try { Temporal.PlainMonthDay.from({ month: 8, day: 1, calendar: "gregory" }) }
			catch (e) { return e instanceof TypeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"islamic-civil month without a year", `(function(){
			try { Temporal.PlainMonthDay.from({ month: 8, day: 1, calendar: "islamic-civil" }) }
			catch (e) { return e instanceof TypeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		// The ordering: this bag also has a month/monthCode conflict (a RangeError); the missing year must win.
		{"the TypeError beats the month/monthCode RangeError", `(function(){
			try { Temporal.PlainMonthDay.from({ monthCode: "M04", month: 5, day: 1, calendar: "islamic-civil" }) }
			catch (e) { return e instanceof TypeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"…and with the year present the RangeError is reached", `(function(){
			try { Temporal.PlainMonthDay.from({ year: 1445, monthCode: "M04", month: 5, day: 1, calendar: "islamic-civil" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"an era pair counts as the year", `(function(){
			return Temporal.PlainMonthDay.from({ era: "ah", eraYear: 1445, month: 5, day: 1, calendar: "islamic-civil" })
				.monthCode === "M05" ? 1 : 0 })()`, value.Number(1)},
		// A monthCode is year-independent, so it needs nothing — every month code of every islamic
		// calendar is a valid month-day on its own.
		{"a monthCode alone is enough", `(function(){
			return Temporal.PlainMonthDay.from({ monthCode: "M04", day: 1, calendar: "islamic-umalqura" })
				.monthCode === "M04" ? 1 : 0 })()`, value.Number(1)},
		// Control: the ISO calendar has no leap months, so month 8 names Aug without a year.
		{"iso8601 still takes a bare month", `(function(){
			return Temporal.PlainMonthDay.from({ month: 8, day: 1 }).toString() === "08-01" ? 1 : 0 })()`,
			value.Number(1)},
	}
	runTierCases(t, cases)
}
