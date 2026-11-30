package runtime

import "testing"

// TestRoundIncrementForbidsBalancing pins Duration.prototype.round's rule that an increment greater
// than 1 on a DATE-category smallestUnit cannot be combined with balancing to a larger largestUnit.
// The check is against largestUnit AFTER it defaults, which is why the same increment is legal when
// largestUnit is left out.
func TestRoundIncrementForbidsBalancing(t *testing.T) {
	runR4(t, []r4Case{
		{"days to an increment of 30 with no largestUnit",
			`Temporal.Duration.from({days:31}).round({relativeTo:new Temporal.PlainDate(2024,1,1),
			   smallestUnit:"days", roundingIncrement:30, roundingMode:"ceil"}).toString();`,
			"P60D"},
		{"the same increment while balancing to weeks",
			`Temporal.Duration.from({days:31}).round({relativeTo:new Temporal.PlainDate(2024,1,1),
			   largestUnit:"weeks", smallestUnit:"days", roundingIncrement:30, roundingMode:"ceil"});`,
			"throws:RangeError"},
		{"balancing with an increment of 1 is fine",
			`Temporal.Duration.from({days:31}).round({relativeTo:new Temporal.PlainDate(2024,1,1),
			   largestUnit:"weeks", smallestUnit:"days"}).toString();`,
			"P4W3D"},
		{"months while balancing to years",
			`Temporal.Duration.from({months:9}).round({relativeTo:new Temporal.PlainDate(2024,1,1),
			   largestUnit:"years", smallestUnit:"months", roundingIncrement:8, roundingMode:"ceil"});`,
			"throws:RangeError"},
		{"an omitted largestUnit defaults to a LARGER unit and still refuses",
			`new Temporal.Duration(0,1,0,1).round({relativeTo:new Temporal.PlainDate(2024,1,1),
			   smallestUnit:"weeks", roundingIncrement:99, roundingMode:"ceil"});`,
			"throws:RangeError"},
		{"time units are unaffected",
			`Temporal.Duration.from({hours:5}).round({largestUnit:"hours", smallestUnit:"minutes",
			   roundingIncrement:30}).toString();`,
			"PT5H"},
	})
}
