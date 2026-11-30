package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// Rounding must bubble a carry against the NUDGED endpoint, not the original destination.
//
// BubbleRelativeDuration asks "does one more of the larger unit still not pass the target?". For a mode
// that overshoots by design (`expand` turns 1y11m24d into 1y12m), anchoring at the ORIGINAL destination
// refuses the carry to 2y. `since` differences positively and negates, so the symptom is -1y-12m where the
// spec says -2y.
func TestRoundingBubblesAgainstNudgedEndpoint(t *testing.T) {
	const pair = `new Temporal.PlainDate(2022,1,1).since(new Temporal.PlainDate(2023,12,25), `
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// expand creates a full year's worth of months, which must carry.
		{"expand carries months into years", `(function(){ var d = ` + pair + `
			{ largestUnit: "years", smallestUnit: "months", roundingMode: "expand" });
			return d.years * 100 + d.months })()`, value.Number(-200)}, // -2y 0m
		{"ceil carries the same way", `(function(){ var d = ` + pair + `
			{ largestUnit: "years", smallestUnit: "months", roundingMode: "halfExpand" });
			return d.years * 100 + d.months })()`, value.Number(-200)},

		// The discriminating control: a mode that does NOT overshoot must NOT carry. If the fix
		// bubbled unconditionally, this would wrongly become -2y.
		{"trunc does not carry", `(function(){ var d = ` + pair + `
			{ largestUnit: "years", smallestUnit: "months", roundingMode: "trunc" });
			return d.years * 100 + d.months })()`, value.Number(-111)}, // -1y -11m
		{"floor does not carry", `(function(){ var d = ` + pair + `
			{ largestUnit: "years", smallestUnit: "months", roundingMode: "floor" });
			return d.years * 100 + d.months })()`, value.Number(-200)}, // floor of a negative expands

		// Controls: unrounded differences and day-unit rounding are untouched.
		{"a plain difference is unchanged", `(function(){
			var d = new Temporal.PlainDate(2000,1,1).until(new Temporal.PlainDate(2001,3,5), { largestUnit: "year" });
			return d.years * 10000 + d.months * 100 + d.days })()`, value.Number(10204)},
		{"day rounding is unchanged", `(function(){
			return new Temporal.PlainDate(2000,1,1).until(new Temporal.PlainDate(2001,3,5)).days })()`, value.Number(429)},
		{"month rounding without a carry is unchanged", `(function(){
			var d = new Temporal.PlainDate(2000,1,1).until(new Temporal.PlainDate(2000,3,5),
				{ largestUnit: "months", smallestUnit: "months", roundingMode: "trunc" });
			return d.months })()`, value.Number(2)},
	}
	runTierCases(t, cases)
}
