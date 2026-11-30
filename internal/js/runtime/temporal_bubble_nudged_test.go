package runtime

import "testing"

// TestBubbleUsesNudgedEpoch pins RoundRelativeDuration step 9b: the carry is tested against the nudge's
// own [[NudgedEpochNs]]. 6d20h rounded to days IS one week, but measured from the un-nudged destination
// (2020-01-07T20:00) the week boundary still reads as "in the future".
func TestBubbleUsesNudgedEpoch(t *testing.T) {
	runR4(t, []r4Case{
		{"6 days 20 hours rounds up into a whole week",
			`new Temporal.Duration(0,0,0,6,20).round({largestUnit:"weeks", smallestUnit:"days",
			   relativeTo: new Temporal.PlainDate(2020,1,1)}).toString();`,
			"P1W"},
		{"and does not over-carry when it rounds down",
			`new Temporal.Duration(0,0,0,6,2).round({largestUnit:"weeks", smallestUnit:"days",
			   relativeTo: new Temporal.PlainDate(2020,1,1)}).toString();`,
			"P6D"},
		{"a month carry from the day nudge",
			`new Temporal.Duration(0,0,0,30,20).round({largestUnit:"months", smallestUnit:"days",
			   relativeTo: new Temporal.PlainDate(2020,1,1)}).toString();`,
			"P1M"},
	})
}
