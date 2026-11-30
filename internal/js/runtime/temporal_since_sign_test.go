package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// `since` must be negated exactly once.
//
// DifferenceTemporalInstant / DifferenceTemporalZonedDateTime compute other - this, and `since` then
// negates the RESULT duration (CreateNegatedTemporalDuration, step 5) while rounding with a NEGATED
// rounding mode (step 2); negating the numeric difference as well cancels the duration negation, so
// later.since(earlier) must be positive. `until` does not negate at all.
func TestTemporalSinceSign(t *testing.T) {
	// 1_000_090_061_987_654_321 - 1_000_000_000_000_000_000 = 90061.987654321 s = 25h 1m 1s.
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// Instant, whose default largestUnit is second.
		{"Instant since is positive for a later receiver",
			`(function(){ var e = new Temporal.Instant(1000000000000000000n),
				l = new Temporal.Instant(1000090061987654321n); return l.since(e).seconds })()`, value.Number(90061)},
		{"Instant since is negative for an earlier receiver",
			`(function(){ var e = new Temporal.Instant(1000000000000000000n),
				l = new Temporal.Instant(1000090061987654321n); return e.since(l).seconds })()`, value.Number(-90061)},
		{"Instant since carries sub-second fields with the same sign",
			`(function(){ var e = new Temporal.Instant(1000000000000000000n),
				l = new Temporal.Instant(1000090061987654321n); var d = l.since(e);
				return d.milliseconds * 1000000 + d.microseconds * 1000 + d.nanoseconds })()`, value.Number(987654321)},
		// The ZonedDateTime sub-day path (default largestUnit is hour).
		{"ZonedDateTime since is positive for a later receiver",
			`(function(){ var e = new Temporal.ZonedDateTime(1000000000000000000n, "UTC"),
				l = new Temporal.ZonedDateTime(1000090061987654321n, "UTC"); var d = l.since(e);
				return d.hours * 10000 + d.minutes * 100 + d.seconds })()`, value.Number(250101)},
		{"ZonedDateTime since is negative for an earlier receiver",
			`(function(){ var e = new Temporal.ZonedDateTime(1000000000000000000n, "UTC"),
				l = new Temporal.ZonedDateTime(1000090061987654321n, "UTC"); var d = e.since(l);
				return d.hours * 10000 + d.minutes * 100 + d.seconds })()`, value.Number(-250101)},

		// since(a, b) and until(b, a) are the same difference.
		{"Instant since and until agree",
			`(function(){ var e = new Temporal.Instant(1000000000000000000n),
				l = new Temporal.Instant(1000090061987654321n);
				return l.since(e).seconds === e.until(l).seconds ? 1 : 0 })()`, value.Number(1)},
		{"ZonedDateTime since and until agree",
			`(function(){ var e = new Temporal.ZonedDateTime(1000000000000000000n, "UTC"),
				l = new Temporal.ZonedDateTime(1000090061987654321n, "UTC");
				return l.since(e).hours === e.until(l).hours ? 1 : 0 })()`, value.Number(1)},

		// The rounding MODE must still be negated for `since`: truncating a positive `since` result
		// rounds toward zero (down), not away from it.
		{"since truncates toward zero",
			`(function(){ var e = new Temporal.Instant(0n), l = new Temporal.Instant(90061987654321n);
				return l.since(e, { smallestUnit: "second" }).seconds })()`, value.Number(90061)},
		{"since with ceil rounds away from zero",
			`(function(){ var e = new Temporal.Instant(0n), l = new Temporal.Instant(90061987654321n);
				return l.since(e, { smallestUnit: "second", roundingMode: "ceil" }).seconds })()`, value.Number(90062)},
		{"a negative since with ceil rounds toward zero",
			`(function(){ var e = new Temporal.Instant(0n), l = new Temporal.Instant(90061987654321n);
				return e.since(l, { smallestUnit: "second", roundingMode: "ceil" }).seconds })()`, value.Number(-90061)},

		// Controls: `until` never negates.
		{"until stays positive", `(function(){ var e = new Temporal.Instant(1000000000000000000n),
			l = new Temporal.Instant(1000090061987654321n); return e.until(l).seconds })()`, value.Number(90061)},
		{"until stays negative in reverse", `(function(){ var e = new Temporal.Instant(1000000000000000000n),
			l = new Temporal.Instant(1000090061987654321n); return l.until(e).seconds })()`, value.Number(-90061)},
		{"an equal pair is zero either way", `(function(){ var a = new Temporal.Instant(5n),
			b = new Temporal.Instant(5n); return a.since(b).nanoseconds * 10 + a.until(b).nanoseconds })()`, value.Number(0)},
		// PlainDate goes through the calendar path, which negates once.
		{"PlainDate since is unchanged", `(function(){ var a = new Temporal.PlainDate(2000,1,1),
			b = new Temporal.PlainDate(2001,3,5); return b.since(a).days })()`, value.Number(429)},
	}
	runTierCases(t, cases)
}
