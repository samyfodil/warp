package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// The representable ISO date range is ASYMMETRIC: ISODateWithinLimits evaluates the date at NOON against
// the instant bounds, so +275760-09-13 is the last representable date and +275760-09-14 is not, while
// -271821-04-19 is the first.
func TestISODateRangeLimits(t *testing.T) {
	since := func(s string) string {
		return `(function(){ try { new Temporal.PlainDate(2000,5,2).since("` + s + `"); return 1 }
			catch (e) { return e instanceof RangeError ? 0 : -1 } })()`
	}
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// The two boundary dates that must be ACCEPTED.
		{"the earliest date is accepted", since("-271821-04-19"), value.Number(1)},
		{"the latest date is accepted", since("+275760-09-13"), value.Number(1)},
		{"the latest date with a time is accepted", since("+275760-09-13T23:00"), value.Number(1)},
		// One past the top must be REJECTED.
		{"one day past the latest is rejected", since("+275760-09-14"), value.Number(0)},
		{"one day past the latest with a time is rejected", since("+275760-09-14T01:00"), value.Number(0)},
		{"one day before the earliest is rejected", since("-271821-04-18"), value.Number(0)},

		// Control: the maximum date must still be constructible and round-trip.
		{"the max date still constructs", `(function(){
			return new Temporal.PlainDate(275760,9,13).toString() === "+275760-09-13" ? 1 : 0 })()`, value.Number(1)},
		{"the min date still constructs", `(function(){
			return new Temporal.PlainDate(-271821,4,19).toString() === "-271821-04-19" ? 1 : 0 })()`, value.Number(1)},
		{"an ordinary date is unaffected", `(function(){
			return new Temporal.PlainDate(2000,5,2).since("1999-01-01").days })()`, value.Number(487)},
	}
	runTierCases(t, cases)
}
