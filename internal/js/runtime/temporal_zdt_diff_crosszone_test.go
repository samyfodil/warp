package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// DifferenceTemporalZonedDateTime checks that the two operands share a time zone at step 6, AFTER
// GetDifferenceSettings (step 3) and AFTER the time-unit short-circuit (step 4). Per the NOTE at step 5,
// a time-unit difference is a pure instant difference, well defined across two zones; only a
// DAY-or-larger difference needs one shared zone to count days in.
//
// Every positive case below crosses zones with a time largestUnit, including the default
// `until(other)`. The controls pin that a day-or-larger largestUnit still refuses and same-zone
// differences are untouched.
func TestZonedDiffAcrossZonesNeedsOnlyATimeLargestUnit(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// A default until() across two zones is an instant difference, not an error.
		{"until across zones with the default largestUnit", `(function(){
			var z = new Temporal.ZonedDateTime(0n, "UTC");
			return z.until("1970-01-01T00:00[+01:00]").hours })()`, value.Number(-1)},
		{"since across zones with the default largestUnit", `(function(){
			var z = new Temporal.ZonedDateTime(0n, "UTC");
			return z.since("1970-01-01T00:00[+01:00]").hours })()`, value.Number(1)},
		{"an explicit time largestUnit across zones", `(function(){
			var z = new Temporal.ZonedDateTime(0n, "UTC");
			return z.until("1970-01-01T00:00[+01:00]", {largestUnit:"minutes"}).minutes })()`, value.Number(-60)},
		// Two spellings of the SAME offset are still two different identifier strings; the short-circuit
		// is what makes them work.
		{"UTC differenced against +00:00", `(function(){
			var z = new Temporal.ZonedDateTime(0n, "UTC");
			return z.until("1970-01-01T00:00[+00:00]").hours })()`, value.Number(0)},
		{"…and against a named zone at the same instant", `(function(){
			var z = new Temporal.ZonedDateTime(0n, "UTC");
			return z.until("1970-01-01T00:00Z[America/New_York]").nanoseconds })()`, value.Number(0)},

		// CONTROL: a DAY-or-larger largestUnit across two zones is still a RangeError, because a "day" has
		// no shared meaning between them.
		{"a day largestUnit across zones still refuses", `(function(){
			var z = new Temporal.ZonedDateTime(0n, "UTC");
			try { z.until("1970-01-05T00:00[+01:00]", {largestUnit:"days"}); return -1 }
			catch (e) { return e instanceof RangeError ? 1 : 0 } })()`, value.Number(1)},
		{"a year largestUnit across zones still refuses", `(function(){
			var z = new Temporal.ZonedDateTime(0n, "UTC");
			try { z.since("1971-01-05T00:00[+01:00]", {largestUnit:"years"}); return -1 }
			catch (e) { return e instanceof RangeError ? 1 : 0 } })()`, value.Number(1)},
		// Same zone, day largestUnit: unaffected either way.
		{"a day largestUnit in one zone still works", `(function(){
			var z = new Temporal.ZonedDateTime(0n, "UTC");
			return z.until("1970-01-05T00:00[UTC]", {largestUnit:"days"}).days })()`, value.Number(4)},
		// The calendar check is step 2 and stays AHEAD of the settings, so it still wins over
		// anything the options could say.
		{"a calendar mismatch still refuses first", `(function(){
			var z = new Temporal.ZonedDateTime(0n, "UTC");
			try { z.until(new Temporal.ZonedDateTime(0n, "UTC", "japanese")); return -1 }
			catch (e) { return e instanceof RangeError ? 1 : 0 } })()`, value.Number(1)},
		// GetDifferenceSettings (step 3) precedes the zone check, so a bad option is reported even when
		// the zones also disagree.
		{"a bad option is reported before the zone mismatch", `(function(){
			var z = new Temporal.ZonedDateTime(0n, "UTC");
			try { z.until("1970-01-05T00:00[+01:00]", {largestUnit:"bogus"}); return -1 }
			catch (e) { return e instanceof RangeError ? 1 : 0 } })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}
