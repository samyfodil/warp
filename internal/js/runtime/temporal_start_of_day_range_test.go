package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// GetPossibleEpochNanoseconds step 4 range-checks EVERY candidate instant for a wall time before
// disambiguation picks one, so an unrepresentable instant raises a RangeError instead of being carried
// forward.
//
// It shows up through GetStartOfDay, which ZonedDateTime.round(smallestUnit "day") and hoursInDay both
// call: at the edges of the range, midnight of the first or last ISO day lands beyond +/-8.64e21 ns in
// any zone with a nonzero offset, and the *next* day's start is out of range even from a zone-less
// instant at the maximum. Only an explicit "must throw" case sees it.
func TestZonedDayBoundaryRangeChecksItsCandidates(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// The next day's boundary is past the maximum instant.
		{"hoursInDay at the maximum instant throws", `(function(){
			var z = new Temporal.ZonedDateTime(86400_0000_0000_000_000_000n, "UTC");
			try { z.hoursInDay; return -1 } catch (e) { return e instanceof RangeError ? 1 : 0 } })()`,
			value.Number(1)},
		{"rounding to days at the minimum instant throws", `(function(){
			var z = new Temporal.ZonedDateTime(-864n * 10n**19n, "-01");
			try { z.round({smallestUnit: "days"}); return -1 }
			catch (e) { return e instanceof RangeError ? 1 : 0 } })()`, value.Number(1)},
		{"…and at the maximum instant", `(function(){
			var z = new Temporal.ZonedDateTime(864n * 10n**19n, "+01");
			try { z.round({smallestUnit: "days"}); return -1 }
			catch (e) { return e instanceof RangeError ? 1 : 0 } })()`, value.Number(1)},
		{"…including a zero-offset zone whose day END overflows", `(function(){
			var z = new Temporal.ZonedDateTime(864n * 10n**19n, "+00");
			try { z.round({smallestUnit: "days"}); return -1 }
			catch (e) { return e instanceof RangeError ? 1 : 0 } })()`, value.Number(1)},

		// Controls: an ordinary instant is nowhere near the limit, so this is a boundary check.
		{"an ordinary hoursInDay is unaffected", `(function(){
			return new Temporal.ZonedDateTime(0n, "UTC").hoursInDay })()`, value.Number(24)},
		{"a DST day still measures 23 hours", `(function(){
			return Temporal.ZonedDateTime.from("2026-03-08T12:00[America/Los_Angeles]").hoursInDay })()`,
			value.Number(23)},
		{"an ordinary day rounding is unaffected", `(function(){
			var z = Temporal.ZonedDateTime.from("2026-03-08T02:00[UTC]");
			return z.round({smallestUnit: "days"}).epochNanoseconds ===
				Temporal.ZonedDateTime.from("2026-03-08T00:00[UTC]").epochNanoseconds ? 1 : 0 })()`,
			value.Number(1)},
		{"startOfDay near but inside the limit still works", `(function(){
			var z = Temporal.ZonedDateTime.from("+275760-09-12T12:00[UTC]");
			return typeof z.startOfDay().epochNanoseconds === "bigint" ? 1 : 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}
