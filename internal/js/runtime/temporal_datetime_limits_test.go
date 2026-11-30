package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// ISODateTimeWithinLimits bounds the INSTANT, not the date, and both ends are EXCLUSIVE:
//
//	nsMinInstant - nsPerDay  <  epochNs(dateTime)  <  nsMaxInstant + nsPerDay
//
// The discriminating shape is a midnight one nanosecond apart: -271821-04-19T00:00:00 must throw while
// -271821-04-19T00:00:00.000000001 must construct; a day-granular bound would not notice.
func TestISODateTimeRangeLimits(t *testing.T) {
	from := func(s string) string {
		return `(function(){ try { Temporal.PlainDateTime.from("` + s + `"); return 1 }
			catch (e) { return e instanceof RangeError ? 0 : -1 } })()`
	}
	ctor := func(args string) string {
		return `(function(){ try { new Temporal.PlainDateTime(` + args + `); return 1 }
			catch (e) { return e instanceof RangeError ? 0 : -1 } })()`
	}
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// Low end: midnight sits EXACTLY on nsMinInstant - nsPerDay, so it is out of range; one nanosecond
		// later is in range.
		{"the low endpoint itself is rejected", from("-271821-04-19T00:00"), value.Number(0)},
		{"one ns past the low endpoint is accepted", from("-271821-04-19T00:00:00.000000001"), value.Number(1)},
		{"the low endpoint is rejected by the constructor too", ctor("-271821, 4, 19, 0, 0, 0, 0, 0, 0"), value.Number(0)},
		{"one ns past it constructs", ctor("-271821, 4, 19, 0, 0, 0, 0, 0, 1"), value.Number(1)},

		// High end: +275760-09-14T00:00 sits EXACTLY on nsMaxInstant + nsPerDay.
		{"the high endpoint itself is rejected", from("+275760-09-14T00:00"), value.Number(0)},
		{"the last representable ns is accepted", from("+275760-09-13T23:59:59.999999999"), value.Number(1)},
		{"the high endpoint is rejected by the constructor too", ctor("275760, 9, 14, 0, 0, 0, 0, 0, 0"), value.Number(0)},

		// A whole day beyond each end stays rejected.
		{"a day below the low endpoint is rejected", from("-271821-04-18T12:00"), value.Number(0)},
		{"a day above the high endpoint is rejected", from("+275760-09-15T00:00"), value.Number(0)},

		// Controls: the interior boundary days must still work.
		{"the min date-time round-trips", `(function(){
			return new Temporal.PlainDateTime(-271821,4,19,0,0,0,0,0,1).toString() ===
				"-271821-04-19T00:00:00.000000001" ? 1 : 0 })()`, value.Number(1)},
		{"the max date-time round-trips", `(function(){
			return new Temporal.PlainDateTime(275760,9,13,23,59,59,999,999,999).toString() ===
				"+275760-09-13T23:59:59.999999999" ? 1 : 0 })()`, value.Number(1)},
		{"-271821-04-20 midnight is still fine", from("-271821-04-20"), value.Number(1)},
		{"an ordinary date-time is unaffected", `(function(){
			return new Temporal.PlainDateTime(2000,5,2,12,34,56).toString() === "2000-05-02T12:34:56" ? 1 : 0 })()`, value.Number(1)},

		// Adding across the boundary must throw rather than silently produce an unrepresentable value.
		{"adding 1ns past the max throws", `(function(){ try {
			new Temporal.PlainDateTime(275760,9,13,23,59,59,999,999,999).add({nanoseconds:1}); return 1 }
			catch (e) { return e instanceof RangeError ? 0 : -1 } })()`, value.Number(0)},
		{"subtracting 1ns past the min throws", `(function(){ try {
			new Temporal.PlainDateTime(-271821,4,19,0,0,0,0,0,1).add({nanoseconds:-1}); return 1 }
			catch (e) { return e instanceof RangeError ? 0 : -1 } })()`, value.Number(0)},
	}
	runTierCases(t, cases)
}
