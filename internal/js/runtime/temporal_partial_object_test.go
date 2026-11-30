package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// IsPartialTemporalObject step 2 rejects a value that already HAS a Temporal internal slot: a Temporal
// object carries its calendar in a slot, not as a `calendar` property, so the property test alone
// cannot catch it. Every `with` must apply the check.
func TestWithRejectsATemporalObject(t *testing.T) {
	try := func(expr string) string {
		return `(function(){ try { ` + expr + `; return 1 }
			catch (e) { return e instanceof TypeError ? 0 : -1 } })()`
	}
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// A same-type argument is the one that silently "works", so it proves the slot check rather than some
		// incidental field mismatch.
		{"PlainDate.with rejects a PlainDate", try(
			`new Temporal.PlainDate(1976,11,18).with(Temporal.PlainDate.from("2019-05-17"))`), value.Number(0)},
		{"PlainDate.with rejects a PlainDateTime", try(
			`new Temporal.PlainDate(1976,11,18).with(Temporal.PlainDateTime.from("2019-05-17T12:34"))`), value.Number(0)},
		{"PlainTime.with rejects a PlainTime", try(
			`new Temporal.PlainTime(12,34).with(Temporal.PlainTime.from("12:34"))`), value.Number(0)},
		{"PlainTime.with rejects a PlainDateTime", try(
			`new Temporal.PlainTime(12,34).with(Temporal.PlainDateTime.from("2019-05-17T12:34"))`), value.Number(0)},
		{"PlainYearMonth.with rejects a PlainYearMonth", try(
			`new Temporal.PlainYearMonth(2000,5).with(Temporal.PlainYearMonth.from("2019-05"))`), value.Number(0)},
		{"PlainMonthDay.with rejects a PlainMonthDay", try(
			`new Temporal.PlainMonthDay(11,18).with(Temporal.PlainMonthDay.from("05-17"))`), value.Number(0)},
		{"PlainDateTime.with rejects a ZonedDateTime", try(
			`new Temporal.PlainDateTime(2000,5,2).with(Temporal.ZonedDateTime.from("2019-05-17T12:34Z[UTC]"))`), value.Number(0)},

		// The property-based half of IsPartialTemporalObject must still work.
		{"a bag with a calendar property is still rejected", try(
			`new Temporal.PlainDate(1976,11,18).with({year: 2021, calendar: "iso8601"})`), value.Number(0)},
		{"a bag with a timeZone property is still rejected", try(
			`new Temporal.PlainDate(1976,11,18).with({year: 2021, timeZone: "UTC"})`), value.Number(0)},

		// Control: an ordinary bag must still be accepted.
		{"a plain bag still works", `(function(){
			return new Temporal.PlainDate(1976,11,18).with({year: 2021}).toString() === "2021-11-18" ? 1 : 0 })()`,
			value.Number(1)},
	}
	runTierCases(t, cases)
}

// ToIntegerWithTruncation step 2 rejects NaN and ±Infinity alike, so `new Temporal.PlainDate(undefined,
// 11, 24)` and `new Temporal.PlainTime("invalid")` throw.
//
// A constructor's OPTIONAL arguments are "if undefined, let it be 0", checked BEFORE the coercion, so an
// omitted millisecond must not be coerced at all (`new Temporal.PlainDateTime(2000, 5, 2, 12)` is valid).
func TestToIntegerWithTruncationRejectsNaN(t *testing.T) {
	try := func(expr string) string {
		return `(function(){ try { ` + expr + `; return 1 }
			catch (e) { return e instanceof RangeError ? 0 : e instanceof TypeError ? 2 : -1 } })()`
	}
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// A REQUIRED argument that coerces to NaN is a RangeError.
		{"an undefined year is a RangeError", try(`new Temporal.PlainDate(undefined, 11, 24)`), value.Number(0)},
		{"an undefined month is a RangeError", try(`new Temporal.PlainDate(2020, undefined, 24)`), value.Number(0)},
		{"an undefined day is a RangeError", try(`new Temporal.PlainDate(2020, 11, undefined)`), value.Number(0)},
		{"a non-numeric string year is a RangeError", try(`new Temporal.PlainDate("invalid", 11, 24)`), value.Number(0)},
		{"a non-numeric string hour is a RangeError", try(`new Temporal.PlainTime("invalid", 2, 3)`), value.Number(0)},
		{"a non-numeric string minute is a RangeError", try(`new Temporal.PlainTime(1, "invalid", 3)`), value.Number(0)},
		{"an undefined year-month year is a RangeError", try(`new Temporal.PlainYearMonth(undefined, 5)`), value.Number(0)},

		// OMITTED optional components still default to 0.
		{"an omitted millisecond still defaults to 0", `(function(){
			return new Temporal.PlainDateTime(2000,5,2,12).toString() === "2000-05-02T12:00:00" ? 1 : 0 })()`,
			value.Number(1)},
		{"an explicitly undefined second still defaults to 0", `(function(){
			return new Temporal.PlainTime(11, 24, undefined).toString() === "11:24:00" ? 1 : 0 })()`, value.Number(1)},
		{"a PlainDateTime near the low edge constructs", `(function(){
			return new Temporal.PlainDateTime(-271821,4,19,0,0,0,1).millisecond })()`, value.Number(1)},

		// A Symbol/BigInt stays a TypeError (ToNumber's own error, ahead of the NaN check).
		{"a Symbol year is a TypeError", try(`new Temporal.PlainDate(Symbol(), 11, 24)`), value.Number(2)},
		{"a BigInt year is a TypeError", try(`new Temporal.PlainDate(1n, 11, 24)`), value.Number(2)},

		// Controls: the ordinary coercions are untouched.
		{"a fractional year truncates", `(function(){
			return new Temporal.PlainDate(2020.6, 11.7, 24.1).toString() === "2020-11-24" ? 1 : 0 })()`, value.Number(1)},
		{"null coerces to 0", `(function(){
			return new Temporal.PlainDate(null, 11, 24).year })()`, value.Number(0)},
		{"a numeric string coerces", `(function(){
			return new Temporal.PlainDate("2020.6", "11.7", "24.1").toString() === "2020-11-24" ? 1 : 0 })()`,
			value.Number(1)},
	}
	runTierCases(t, cases)
}
