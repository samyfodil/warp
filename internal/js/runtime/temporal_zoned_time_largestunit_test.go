package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// DifferenceZonedDateTimeWithRounding step 1: when TemporalUnitCategory(largestUnit) is TIME, a zoned
// difference is a pure INSTANT difference — DifferenceInstant between the two epoch nanosecond values.
// The calendar and the zone's irregular days never enter it, so no result can carry into a day.
//
// Duration.prototype.round with a ZONED relativeTo must not go into the day-aware nudge whatever
// largestUnit says: 13 hours rounded up to a 12-hour increment is 24 hours, not 1 day.
//
// This only shows when the rounding CARRIES ACROSS A WHOLE DAY, so every positive case here rounds up
// over 24 hours. It needs a ZONED relativeTo: the PlainDate-relative form goes through nudgeDayOrTime,
// which honours largestUnit (TestNudgeExtractsDaysOnlyForADateLargestUnit).
func TestZonedRoundKeepsATimeLargestUnitOutOfDays(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// As intl402/.../round/rounding-with-largestunit.js spells it.
		{"a 24-hour carry stays in hours under a zoned relativeTo", `(function(){
			var r = new Temporal.Duration(0,0,0,0,13).round({relativeTo: new Temporal.ZonedDateTime(0n, "UTC"),
				largestUnit:"hours", smallestUnit:"hours", roundingIncrement:12, roundingMode:"ceil"});
			return r.days === 0 && r.hours === 24 ? 1 : 0 })()`, value.Number(1)},
		{"…and reads back as PT24H", `(function(){
			return new Temporal.Duration(0,0,0,0,13).round({relativeTo: new Temporal.ZonedDateTime(0n, "UTC"),
				largestUnit:"hours", smallestUnit:"hours", roundingIncrement:12, roundingMode:"ceil"}).toString()
				=== "PT24H" ? 1 : 0 })()`, value.Number(1)},
		{"a 1440-minute carry stays in minutes", `(function(){
			var r = new Temporal.Duration(0,0,0,0,0,1415).round({relativeTo: new Temporal.ZonedDateTime(0n, "UTC"),
				largestUnit:"minutes", smallestUnit:"minutes", roundingIncrement:30, roundingMode:"ceil"});
			return r.days === 0 && r.hours === 0 && r.minutes === 1440 ? 1 : 0 })()`, value.Number(1)},
		{"an 86400-second carry stays in seconds", `(function(){
			var r = new Temporal.Duration(0,0,0,0,0,0,86375).round({relativeTo: new Temporal.ZonedDateTime(0n, "UTC"),
				largestUnit:"seconds", smallestUnit:"seconds", roundingIncrement:30, roundingMode:"ceil"});
			return r.days === 0 && r.hours === 0 && r.seconds === 86400 ? 1 : 0 })()`, value.Number(1)},

		// A DST day is 23 hours long, but a TIME largestUnit measures the real elapsed instant span, so
		// the zone's irregular day length must not change the hour count either.
		{"an irregular DST day does not shrink the hour count", `(function(){
			var r = new Temporal.Duration(0,0,0,1).round({
				relativeTo: Temporal.ZonedDateTime.from("2026-03-08T00:00[America/Los_Angeles]"),
				largestUnit:"hours", smallestUnit:"hours"});
			return r.days === 0 && r.hours === 23 ? 1 : 0 })()`, value.Number(1)},

		// CONTROLS: with a DATE largestUnit the very same rounding MUST still carry into a day.
		{"a DATE largestUnit still extracts the day", `(function(){
			var r = new Temporal.Duration(0,0,0,0,13).round({relativeTo: new Temporal.ZonedDateTime(0n, "UTC"),
				largestUnit:"days", smallestUnit:"hours", roundingIncrement:12, roundingMode:"ceil"});
			return r.days === 1 && r.hours === 0 ? 1 : 0 })()`, value.Number(1)},
		{"a calendar largestUnit still keeps its date fields", `(function(){
			var r = new Temporal.Duration(0,1,0,9).round({relativeTo: new Temporal.ZonedDateTime(0n, "UTC"),
				largestUnit:"months", smallestUnit:"days"});
			return r.months === 1 && r.days === 9 ? 1 : 0 })()`, value.Number(1)},
		{"a zoned smallestUnit days still rounds through the zoned day", `(function(){
			var r = new Temporal.Duration(0,0,0,1,12).round({relativeTo: new Temporal.ZonedDateTime(0n, "UTC"),
				largestUnit:"days", smallestUnit:"days", roundingMode:"ceil"});
			return r.days === 2 && r.hours === 0 ? 1 : 0 })()`, value.Number(1)},
		// The PlainDate-relative path is unaffected.
		{"a plain relativeTo is unchanged", `(function(){
			var r = new Temporal.Duration(0,0,0,0,14).round({relativeTo: new Temporal.PlainDate(2025,6,14),
				smallestUnit:"hours", roundingIncrement:12, roundingMode:"ceil"});
			return r.days === 0 && r.hours === 24 ? 1 : 0 })()`, value.Number(1)},
		// Duration.total already took the flat-ratio path for a time unit; keep the two in step.
		{"total agrees with round on the same span", `(function(){
			return new Temporal.Duration(0,0,0,0,13).total({relativeTo: new Temporal.ZonedDateTime(0n, "UTC"),
				unit:"hours"}) })()`, value.Number(13)},
	}
	runTierCases(t, cases)
}
