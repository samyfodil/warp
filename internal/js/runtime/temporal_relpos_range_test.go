package runtime

import "testing"

// TestRelativePositionPropagatesRangeError pins that GetEpochNanosecondsFor is a `?` everywhere the
// rounding engine reaches it. NudgeToZonedTime asks for the NEXT day's boundary; at the top of the
// representable range there is none, and the spec's answer is a RangeError.
func TestRelativePositionPropagatesRangeError(t *testing.T) {
	runR4(t, []r4Case{
		{"no next-day boundary at the maximum instant",
			`new Temporal.Duration().round({largestUnit:"days", smallestUnit:"minutes",
			   relativeTo: new Temporal.ZonedDateTime(8640000000000000000000n, "UTC")});`,
			"throws:RangeError"},
		{"a day boundary well inside the range is fine",
			`new Temporal.Duration(0,0,0,0,25).round({largestUnit:"days", smallestUnit:"minutes",
			   relativeTo: new Temporal.ZonedDateTime(0n, "UTC")}).toString();`,
			"P1DT1H"},
	})
}
