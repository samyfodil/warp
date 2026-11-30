package runtime

import "testing"

// TestTotalRoundsOnce pins that Duration.prototype.total converts to a Number exactly once: the spec
// computes `wholeUnits + progress × sign` as an exact mathematical value. Rounding `progress` to a
// float64 first and then adding the whole part rounds twice, and the two roundings do not commute.
func TestTotalRoundsOnce(t *testing.T) {
	runR4(t, []r4Case{
		{"5 weeks 5 days in months from 1972-01-31",
			`String(new Temporal.Duration(0,0,5,5).total({unit:"months", relativeTo:"1972-01-31"}));`,
			"1.3548387096774193"},
		{"the negation is exactly symmetric",
			`String(new Temporal.Duration(0,0,-5,-5).negated().total({unit:"months", relativeTo:"1972-01-31"}));`,
			"1.3548387096774193"},
	})
}
