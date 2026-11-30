package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// ParseISODateTime performs NO range check: every Temporal type draws the bound in a different place:
//
//	PlainDate      ISODateWithinLimits — the date at NOON
//	PlainDateTime  ISODateTimeWithinLimits — the spelled-out instant
//	PlainYearMonth ISOYearMonthWithinLimits — the MONTH
//	PlainMonthDay  ISODateWithinLimits, but ONLY for a non-ISO calendar (iso8601 discards the year)
//	relativeTo     ISODateWithinLimits (it becomes a PlainDate; the time is dropped)
//
// The same string can be a valid PlainDate and an invalid PlainDateTime, so one parser cannot answer both.
func TestParseISODateTimeHasNoRangeOfItsOwn(t *testing.T) {
	try := func(expr string) string {
		return `(function(){ try { ` + expr + `; return 1 }
			catch (e) { return e instanceof RangeError ? 0 : -1 } })()`
	}
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// One string, two answers, decided by the type being built.
		{"the min date is a valid PlainDate", try(`Temporal.PlainDate.from("-271821-04-19")`), value.Number(1)},
		{"the same string is NOT a valid PlainDateTime", try(`Temporal.PlainDateTime.from("-271821-04-19")`), value.Number(0)},
		{"the max date is a valid PlainDate", try(`Temporal.PlainDate.from("+275760-09-13")`), value.Number(1)},
		{"one past the max is not", try(`Temporal.PlainDate.from("+275760-09-14")`), value.Number(0)},
		{"one before the min is not", try(`Temporal.PlainDate.from("-271821-04-18")`), value.Number(0)},

		// relativeTo builds a PlainDate, so it accepts what a PlainDate accepts — including a string
		// whose TIME would put it out of PlainDateTime range, because the time is discarded.
		{"a min-date relativeTo is accepted", try(`new Temporal.Duration().round(
			{smallestUnit:"minutes", relativeTo:"-271821-04-19"})`), value.Number(1)},
		{"a min-date relativeTo with a time is accepted", try(`new Temporal.Duration().round(
			{smallestUnit:"minutes", relativeTo:"-271821-04-19T01:00"})`), value.Number(1)},
		{"a relativeTo a day below the min is rejected", try(`new Temporal.Duration().round(
			{smallestUnit:"minutes", relativeTo:"-271821-04-18"})`), value.Number(0)},

		// A year-bearing month-day past the range is accepted for the ISO calendar: ToTemporalMonthDay
		// short-circuits iso8601 before any limits test (reference year 1972, the spelled year DISCARDED), and
		// only the non-ISO branch builds a real date and calls ISODateWithinLimits. test262's temporalHelpers.js
		// lists "-999999-10-01" under plainMonthDayStringsValid and the same years as invalid only with
		// [u-ca=gregory] / [u-ca=chinese].
		{"a year-bearing ISO month-day past the range is ACCEPTED (the year is discarded)", try(
			`new Temporal.PlainMonthDay(11,18).equals("-999999-01-01")`), value.Number(1)},
		{"…and so is the explicit iso8601 spelling", try(
			`new Temporal.PlainMonthDay(11,18).equals("-999999-10-01[u-ca=iso8601]")`), value.Number(1)},
		{"but a NON-ISO calendar does build a date, and keeps the bound", try(
			`new Temporal.PlainMonthDay(11,18).equals("-999999-01-01[u-ca=gregory]")`), value.Number(0)},
		{"the year-less month-day form is unaffected", try(
			`new Temporal.PlainMonthDay(11,18).equals("11-18")`), value.Number(1)},

		// A PlainYearMonth is bounded by its month, so a date-time past the PlainDateTime maximum can
		// still name a representable year-month.
		{"a year-month past the date-time max still parses", try(
			`Temporal.PlainYearMonth.from("+275760-09-30T23:59:59.999999999")`), value.Number(1)},

		{"an ordinary date is unaffected", `(function(){
			return Temporal.PlainDate.from("2000-05-02").toString() === "2000-05-02" ? 1 : 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

// DifferencePlainDateTimeWithRounding and DifferencePlainDateTimeWithTotal compare their two endpoints
// BEFORE range-checking them (step 1 precedes step 2), so a zero-length difference needs no representable
// endpoint. Their ZONED counterparts have no such step: they bracket the zoned day, whose far end must be a
// real instant even for a zero duration.
//
// The discriminating shape is a reference exactly at the edge: a zero duration must succeed there while
// any nonzero duration is a RangeError.
func TestZeroDurationSkipsTheEndpointRangeCheck(t *testing.T) {
	try := func(expr string) string {
		return `(function(){ try { ` + expr + `; return 1 }
			catch (e) { return e instanceof RangeError ? 0 : -1 } })()`
	}
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// Plain reference: midnight of -271821-04-19 is not a representable PlainDateTime, yet a zero
		// duration relative to it rounds and totals fine.
		{"a zero duration rounds at an unrepresentable reference", try(`new Temporal.Duration().round(
			{smallestUnit:"minutes", relativeTo:"-271821-04-19"})`), value.Number(1)},
		{"a zero duration totals at an unrepresentable reference", try(`new Temporal.Duration().total(
			{unit:"days", relativeTo:"-271821-04-19"})`), value.Number(1)},
		{"a NONZERO duration at the same reference throws", try(`new Temporal.Duration(0,0,0,0,0,5).round(
			{smallestUnit:"minutes", relativeTo:"-271821-04-19"})`), value.Number(0)},

		// The zoned path must NOT get the early return: its day bracket still has to land on a
		// representable instant.
		{"a zero duration at a zoned reference one second past the day bracket throws", try(
			`new Temporal.Duration().total({unit:"days", relativeTo:"+275760-09-12T00:00:01+00:00[UTC]"})`), value.Number(0)},
		{"…while one second earlier is fine", try(
			`new Temporal.Duration().total({unit:"days", relativeTo:"+275760-09-12T00:00:00+00:00[UTC]"})`), value.Number(1)},

		{"an ordinary zero-duration round is unaffected", `(function(){
			return new Temporal.Duration().round({smallestUnit:"minutes", relativeTo:"2000-05-02"}).minutes })()`,
			value.Number(0)},
	}
	runTierCases(t, cases)
}
