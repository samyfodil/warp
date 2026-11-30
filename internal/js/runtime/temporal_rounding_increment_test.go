package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// The rounding STEP is `unitNanos(smallestUnit) × roundingIncrement` nanoseconds. roundingIncrement
// goes up to 1e9 and a day is 8.64e13 ns, so the largest legal step is 8.64e22, past int64's 9.2e18 and
// computed without wrapping.
//
// The discriminating shape needs a LARGE unit and a LARGE increment together: below 9.2e18 an
// overflowing implementation is identical.
func TestLargeRoundingIncrementDoesNotOverflow(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// 8.64e13 × 1e9 exceeds int64. Expanding a 5-day difference to a 1e9-day increment must give 1e9 days.
		{"a 1e9-day increment expands to 1e9 days", `(function(){
			var earlier = new Temporal.PlainDate(2000, 5, 2), later = new Temporal.PlainDate(2000, 5, 7);
			return later.since(earlier, {smallestUnit:"days", roundingIncrement:1e9, roundingMode:"expand"}).days })()`,
			value.Number(1e9)},
		{"a non-integer 1e9 increment truncates to 1e9 first", `(function(){
			var earlier = new Temporal.PlainDate(2000, 5, 2), later = new Temporal.PlainDate(2000, 5, 7);
			return later.since(earlier, {smallestUnit:"days", roundingIncrement:1e9 + 0.5, roundingMode:"expand"}).days })()`,
			value.Number(1e9)},
		{"a PlainDateTime day difference expands the same way", `(function(){
			var earlier = new Temporal.PlainDateTime(2000, 5, 2, 12, 34, 56, 0, 0, 0);
			var later = new Temporal.PlainDateTime(2000, 5, 2, 12, 34, 56, 0, 0, 5);
			return later.since(earlier, {smallestUnit:"days", roundingIncrement:1e9, roundingMode:"expand"}).days })()`,
			value.Number(1e9)},
		{"truncating with the same huge increment gives zero", `(function(){
			var earlier = new Temporal.PlainDate(2000, 5, 2), later = new Temporal.PlainDate(2000, 5, 7);
			return later.since(earlier, {smallestUnit:"days", roundingIncrement:1e9, roundingMode:"trunc"}).days })()`,
			value.Number(0)},

		// Controls: small-increment arithmetic.
		{"a 2.5 increment still truncates to 2", `(function(){
			var earlier = new Temporal.PlainDate(2000, 5, 2), later = new Temporal.PlainDate(2000, 5, 7);
			return later.since(earlier, {roundingIncrement:2.5, roundingMode:"trunc"}).days })()`, value.Number(4)},
		{"ordinary hour rounding is unaffected", `(function(){
			return new Temporal.PlainTime(13, 46).round({smallestUnit:"hour"}).hour })()`, value.Number(14)},
	}
	runTierCases(t, cases)
}

// ValidateTemporalRoundingIncrement(increment, dividend, inclusive) has THREE distinct callers that
// disagree about the same unit, which is what the `inclusive` parameter is for:
//
//	difference (since/until)         maximum = next larger unit, EXCLUSIVE; calendar units UNBOUNDED
//	round (PlainDateTime/Zoned…)     smallestUnit "day" → maximum 1, INCLUSIVE
//	Instant.prototype.round          maximum = the SOLAR DAY, INCLUSIVE
//
// So `since(…, {smallestUnit:"day", roundingIncrement:2})` is legal while `round({smallestUnit:"day",
// roundingIncrement:2})` is not, and `Instant.round({smallestUnit:"hour", roundingIncrement:24})` is
// legal while the difference form rejects 24 hours.
func TestRoundingIncrementMaximumsDifferPerOperation(t *testing.T) {
	try := func(expr string) string {
		return `(function(){ try { ` + expr + `; return 1 }
			catch (e) { return e instanceof RangeError ? 0 : -1 } })()`
	}
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// Instant.round is bounded by the DAY, inclusive: 24 hours, 1440 minutes, 86400 seconds all name a
		// whole day and are legal.
		{"Instant.round accepts a 24-hour increment", `(function(){
			return Temporal.Instant.from("1976-11-18T14:23:30.123456789Z")
				.round({smallestUnit:"hour", roundingIncrement:24}).toString() === "1976-11-19T00:00:00Z" ? 1 : 0 })()`,
			value.Number(1)},
		{"Instant.round accepts 1440 minutes", try(`Temporal.Instant.from("1976-11-18T14:23:30Z")
			.round({smallestUnit:"minute", roundingIncrement:1440})`), value.Number(1)},
		{"Instant.round accepts 86400 seconds", try(`Temporal.Instant.from("1976-11-18T14:23:30Z")
			.round({smallestUnit:"second", roundingIncrement:86400})`), value.Number(1)},
		{"Instant.round still rejects 25 hours", try(`Temporal.Instant.from("1976-11-18T14:23:30Z")
			.round({smallestUnit:"hour", roundingIncrement:25})`), value.Number(0)},

		// round with smallestUnit "day" admits exactly 1 (maximum 1, inclusive).
		{"PlainDateTime.round accepts a day increment of 1", try(
			`new Temporal.PlainDateTime(2000,5,2,12).round({smallestUnit:"day", roundingIncrement:1})`), value.Number(1)},
		{"PlainDateTime.round rejects a day increment of 2", try(
			`new Temporal.PlainDateTime(2000,5,2,12).round({smallestUnit:"day", roundingIncrement:2})`), value.Number(0)},
		{"ZonedDateTime.round rejects a day increment of 2", try(
			`new Temporal.ZonedDateTime(0n,"UTC").round({smallestUnit:"day", roundingIncrement:2})`), value.Number(0)},

		// ...while the DIFFERENCE form leaves day unbounded, so the two rules are distinguishable.
		{"since with a day increment of 2 is legal", try(`new Temporal.PlainDate(2000,5,7)
			.since(new Temporal.PlainDate(2000,5,2), {smallestUnit:"day", roundingIncrement:2})`), value.Number(1)},
		{"since still rejects a 24-hour increment", try(`new Temporal.PlainDateTime(2000,5,7,12)
			.since(new Temporal.PlainDateTime(2000,5,2,12), {smallestUnit:"hour", roundingIncrement:24})`), value.Number(0)},

		// PlainTime.round takes a TIME unit only — "day" is not one of a PlainTime's units.
		{"PlainTime.round rejects smallestUnit day", try(
			`new Temporal.PlainTime(12,34).round({smallestUnit:"day"})`), value.Number(0)},
		{"PlainTime.round rejects the string form too", try(
			`new Temporal.PlainTime(12,34).round("day")`), value.Number(0)},
		{"PlainTime.round still takes hour", try(`new Temporal.PlainTime(12,34).round("hour")`), value.Number(1)},
	}
	runTierCases(t, cases)
}
