package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// NudgeToDayOrTime step 13 extracts whole days out of the rounded time only when
// TemporalUnitCategory(largestUnit) is DATE — year, month, week or day — so a rounded 24 hours stays
// "PT24H" for a caller that asked for hours. It only shows when the rounding CARRIES past a whole day,
// so every case here rounds up across the day boundary.
func TestNudgeExtractsDaysOnlyForADateLargestUnit(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// largestUnit resolves to "hours" (the duration's own largest unit), so the carry must stay in hours.
		{"a 24-hour carry stays in hours", `(function(){
			return new Temporal.Duration(0,0,0,0,14).round({relativeTo: new Temporal.PlainDate(2025,6,14),
				smallestUnit:"hours", roundingIncrement:12, roundingMode:"ceil"}).toString() === "PT24H" ? 1 : 0 })()`,
			value.Number(1)},
		{"…as 24 hours, not one day", `(function(){
			var r = new Temporal.Duration(0,0,0,0,14).round({relativeTo: new Temporal.PlainDate(2025,6,14),
				smallestUnit:"hours", roundingIncrement:12, roundingMode:"ceil"});
			return r.days === 0 && r.hours === 24 ? 1 : 0 })()`, value.Number(1)},
		{"a 1440-minute carry stays in minutes", `(function(){
			var r = new Temporal.Duration(0,0,0,0,0,1415).round({relativeTo: new Temporal.PlainDate(2025,6,14),
				smallestUnit:"minutes", roundingIncrement:30, roundingMode:"ceil"});
			return r.days === 0 && r.hours === 0 && r.minutes === 1440 ? 1 : 0 })()`, value.Number(1)},
		{"an 86400-second carry stays in seconds", `(function(){
			var r = new Temporal.Duration(0,0,0,0,0,0,86375).round({relativeTo: new Temporal.PlainDate(2025,6,14),
				smallestUnit:"seconds", roundingIncrement:30, roundingMode:"ceil"});
			return r.days === 0 && r.seconds === 86400 ? 1 : 0 })()`, value.Number(1)},

		// Control: with a DATE largestUnit the carry MUST become a day.
		{"a DATE largestUnit still extracts the day", `(function(){
			var r = new Temporal.Duration(0,0,0,0,14).round({relativeTo: new Temporal.PlainDate(2025,6,14),
				largestUnit:"days", smallestUnit:"hours", roundingIncrement:12, roundingMode:"ceil"});
			return r.days === 1 && r.hours === 0 ? 1 : 0 })()`, value.Number(1)},
		{"a difference at largestUnit days still balances", `(function(){
			var r = new Temporal.PlainDateTime(2000,5,5).since(new Temporal.PlainDateTime(2000,5,2), {largestUnit:"days"});
			return r.days === 3 && r.hours === 0 ? 1 : 0 })()`, value.Number(1)},
		{"a difference at largestUnit hours does not", `(function(){
			var r = new Temporal.PlainDateTime(2000,5,5).since(new Temporal.PlainDateTime(2000,5,2), {largestUnit:"hours"});
			return r.days === 0 && r.hours === 72 ? 1 : 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

// Temporal.Duration.compare step 5 returns +0 when the two durations are field-for-field equal, BEFORE
// the "years/months/weeks require a relativeTo" requirement of the later steps, so comparing a calendar
// duration with itself needs no reference point.
func TestDurationCompareIdenticalNeedsNoRelativeTo(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// years/months/weeks normally demand a relativeTo, but not against itself.
		{"a calendar duration compares equal to itself", `(function(){
			var d = new Temporal.Duration(1, 2, 3, 4);
			return Temporal.Duration.compare(d, d) })()`, value.Number(0)},
		{"…and to an equal but distinct duration", `(function(){
			return Temporal.Duration.compare(new Temporal.Duration(1,2,3,4), new Temporal.Duration(1,2,3,4)) })()`,
			value.Number(0)},

		// Control: two DIFFERENT calendar durations still require a relativeTo.
		{"two different calendar durations still need one", `(function(){ try {
			Temporal.Duration.compare(new Temporal.Duration(1), new Temporal.Duration(0,1)); return 1 }
			catch (e) { return e instanceof RangeError ? 0 : -1 } })()`, value.Number(0)},
		{"time-only durations still compare normally", `(function(){
			return Temporal.Duration.compare(new Temporal.Duration(0,0,0,0,2), new Temporal.Duration(0,0,0,0,1)) })()`,
			value.Number(1)},
	}
	runTierCases(t, cases)
}

// Temporal.PlainMonthDay.from(item [, options]) has length 1, like its sibling constructors.
func TestPlainMonthDayFromLength(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"from has an own length", `(function(){
			return Object.prototype.hasOwnProperty.call(Temporal.PlainMonthDay.from, "length") ? 1 : 0 })()`,
			value.Number(1)},
		{"and it is 1", `Temporal.PlainMonthDay.from.length`, value.Number(1)},
		{"the sibling lengths are unchanged", `(function(){
			return Temporal.PlainDate.from.length === 1 && Temporal.PlainDate.compare.length === 2 ? 1 : 0 })()`,
			value.Number(1)},
	}
	runTierCases(t, cases)
}
