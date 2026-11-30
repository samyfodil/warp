package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// Two Temporal rounding behaviours.
//
// (1) Duration.prototype.round normalizes first: the whole duration is added to relativeTo, relativeTo →
// target is re-differenced at largestUnit (DifferenceRelativeDateTime), and THAT is rounded, not the
// authored fields.
//
// (2) The calendar difference must round-trip. differenceISODate must not carry each CONSTRAINED month
// result forward: 2023-05-31 → 2024-04-30 must report 11 months 30 days, not 11 months 1 day (which
// adds back to 2024-05-01).
func TestTemporalRoundNormalizesAgainstRelativeTo(t *testing.T) {
	// The spec's own worked example: 5y6m7w8d40h30m20.123987500s from 2020-04-01.
	const dur = `new Temporal.Duration(5, 6, 7, 8, 40, 30, 20, 123, 987, 500)`
	const rel = `new Temporal.PlainDate(2020, 4, 1)`
	round := func(unit string) string {
		return `(function(){ var d = ` + dur + `.round({ smallestUnit: "` + unit + `",
			relativeTo: ` + rel + `, roundingMode: "trunc" });
			return d.years * 1000000 + d.months * 10000 + d.weeks * 100 + d.days })()`
	}
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// (1): y/m/w/d encoded as y*1e6 + m*1e4 + w*1e2 + d.
		{"round to years", round("years"), value.Number(5000000)},   // 5y
		{"round to months", round("months"), value.Number(5070000)}, // 5y 7m  (authored 6m re-derives to 7m)
		{"round to weeks", round("weeks"), value.Number(5070300)},   // 5y 7m 3w
		{"round to days", round("days"), value.Number(5070027)},     // 5y 7m 0w 27d
		{"round to hours keeps the date part", round("hours"), value.Number(5070027)},

		// (2) THE ROUND-TRIP LAW: a calendar difference must satisfy start + result == end.
		{"end-of-month difference round-trips", `(function(){
			var s = new Temporal.PlainDate(2023, 5, 31), e = new Temporal.PlainDate(2024, 4, 30);
			var d = s.until(e, { largestUnit: "month" });
			return s.add({ months: d.months, days: d.days }).equals(e) && d.months === 11 && d.days === 0 ? 1 : 0 })()`,
			value.Number(1)},
		// With a 1-day phantom remainder, ceil would round 11 months up to 12.
		{"an exact month duration does not round up", `(function(){
			var r = new Temporal.Duration(0, 11).round({ relativeTo: new Temporal.PlainDate(2023, 5, 31),
				smallestUnit: "months", roundingMode: "ceil" });
			return r.years * 100 + r.months })()`, value.Number(11)},
		// The same clamp in the other direction (a long month into a short one) and backwards.
		{"Jan 31 to Feb 28 is one month", `(function(){
			var s = new Temporal.PlainDate(2023, 1, 31), e = new Temporal.PlainDate(2023, 2, 28);
			var d = s.until(e, { largestUnit: "month" });
			return s.add({ months: d.months, days: d.days }).equals(e) ? 1 : 0 })()`, value.Number(1)},
		{"a backwards end-of-month difference round-trips", `(function(){
			var s = new Temporal.PlainDate(2024, 4, 30), e = new Temporal.PlainDate(2023, 5, 31);
			var d = s.until(e, { largestUnit: "month" });
			return s.add({ months: d.months, days: d.days }).equals(e) ? 1 : 0 })()`, value.Number(1)},

		// The controls — ordinary differences and rounding are unchanged.
		{"a plain difference is unchanged", `(function(){
			var d = new Temporal.PlainDate(2000,1,1).until(new Temporal.PlainDate(2001,3,5), { largestUnit: "year" });
			return d.years * 10000 + d.months * 100 + d.days })()`, value.Number(10204)}, // 1y 2m 4d
		{"a day-unit difference is unchanged", `(function(){
			return new Temporal.PlainDate(2000,1,1).until(new Temporal.PlainDate(2001,3,5)).days })()`, value.Number(429)},
		{"a time-only duration still rounds without relativeTo", `(function(){
			return new Temporal.Duration(0,0,0,0,1,120).round({ largestUnit: "hours" }).hours })()`, value.Number(3)},
		{"rounding to years is still exact", `(function(){
			var r = new Temporal.Duration(1, 0, 0, 0).round({ smallestUnit: "years",
				relativeTo: new Temporal.PlainDate(2020, 1, 1) });
			return r.years })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}
