package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// ParseTemporalCalendarString tries its goal symbols in order and stops at the FIRST that PARSES; the
// semantic checks then run on that one parse and their failure IS the answer. "-000000-10-31" is
// rejected as a date-time (extended year -000000) and must not be re-read as a year-month.
func TestTemporalCalendarStringPropagatesSemanticErrors(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// Each of these matches the DateTime grammar and is invalid there.
		{"a bag calendar of -000000 is rejected", `(function(){
			try { Temporal.PlainDate.from({ year: 1976, month: 11, day: 18, calendar: "-000000-10-31" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"…with a time too", `(function(){
			try { new Temporal.PlainDate(2000,5,2).since({ year: 1976, month: 11, day: 18, calendar: "-000000-10-31T17:45" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"…and with a zone annotation", `(function(){
			try { Temporal.PlainYearMonth.from({ year: 1976, month: 11, calendar: "-000000-10-31T17:45+00:00[UTC]" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"an impossible calendar date is rejected, not re-read as a year-month", `(function(){
			try { Temporal.PlainDate.from({ year: 1976, month: 11, day: 18, calendar: "2020-02-30" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},

		// Controls: strings that DO parse must still be accepted, in every grammar.
		{"a date string is a calendar", `(function(){
			return Temporal.PlainDate.from({ year: 1976, month: 11, day: 18, calendar: "2020-01-01" }).calendarId
				=== "iso8601" ? 1 : 0 })()`, value.Number(1)},
		{"a leap second is a valid calendar string", `(function(){
			return Temporal.PlainDate.from({ year: 1976, month: 11, day: 18, calendar: "2016-12-31T23:59:60" }).calendarId
				=== "iso8601" ? 1 : 0 })()`, value.Number(1)},
		{"a month-day is a calendar", `(function(){
			return Temporal.PlainDate.from({ year: 1976, month: 11, day: 18, calendar: "01-01" }).calendarId
				=== "iso8601" ? 1 : 0 })()`, value.Number(1)},
		{"a year-month is a calendar", `(function(){
			return Temporal.PlainDate.from({ year: 1976, month: 11, day: 18, calendar: "2020-01" }).calendarId
				=== "iso8601" ? 1 : 0 })()`, value.Number(1)},
		// A basic-format TIME with a numeric offset: the loose date-time regex reads "152330-08" as the date
		// 1523-30-08; the strict grammar regex (DateMonth 01-12) keeps them apart.
		{"a basic-format time with an offset is a calendar", `(function(){
			return Temporal.PlainDate.from({ year: 1976, month: 11, day: 18, calendar: "152330-08" }).calendarId
				=== "iso8601" ? 1 : 0 })()`, value.Number(1)},
		{"an unknown calendar is still a RangeError", `(function(){
			try { Temporal.PlainDate.from({ year: 1976, month: 11, day: 18, calendar: "1997-12-04[u-ca=notacal]" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

// ToTemporalCalendarIdentifier — the coercion withCalendar() uses — accepts a Temporal object's
// [[Calendar]] or a String that goes through ParseTemporalCalendarString, so an ISO date/time/
// year-month/month-day string names a calendar. It has NO "absent means iso8601" default, so
// withCalendar() with no argument is a TypeError.
func TestTemporalWithCalendarAcceptsISOStrings(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"a date string", `(function(){
			return new Temporal.PlainDate(1976,11,18).withCalendar("2020-01-01").calendarId === "iso8601" ? 1 : 0 })()`,
			value.Number(1)},
		{"a date-time string with an annotation", `(function(){
			return new Temporal.PlainDate(1976,11,18).withCalendar("2020-01-01T00:00:00.000000000[u-ca=iso8601]").calendarId
				=== "iso8601" ? 1 : 0 })()`, value.Number(1)},
		{"a month-day string", `(function(){
			return new Temporal.PlainDateTime(1976,11,18).withCalendar("01-01").calendarId === "iso8601" ? 1 : 0 })()`,
			value.Number(1)},
		{"a year-month string", `(function(){
			return new Temporal.PlainDateTime(1976,11,18).withCalendar("2020-01").calendarId === "iso8601" ? 1 : 0 })()`,
			value.Number(1)},
		{"a bare time string", `(function(){
			return new Temporal.PlainDate(1976,11,18).withCalendar("T15:23:30").calendarId === "iso8601" ? 1 : 0 })()`,
			value.Number(1)},
		{"a leap-second string", `(function(){
			return new Temporal.PlainDate(1976,11,18).withCalendar("2016-12-31T23:59:60").calendarId === "iso8601" ? 1 : 0 })()`,
			value.Number(1)},
		{"a ZonedDateTime takes one too", `(function(){
			return new Temporal.ZonedDateTime(0n, "UTC").withCalendar("2020-01-01").calendarId === "iso8601" ? 1 : 0 })()`,
			value.Number(1)},
		// undefined is NOT a default here.
		{"no argument is a TypeError", `(function(){
			try { new Temporal.PlainDate(1976,11,18).withCalendar() }
			catch (e) { return e instanceof TypeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"an unknown calendar is still a RangeError", `(function(){
			try { new Temporal.PlainDate(1976,11,18).withCalendar("notacal") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		// ...and the CONSTRUCTOR still takes only a bare identifier.
		{"the constructor does not take an ISO string", `(function(){
			try { new Temporal.PlainDate(1976,11,18,"2020-01-01") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}
