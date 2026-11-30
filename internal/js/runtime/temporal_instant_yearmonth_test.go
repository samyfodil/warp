package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// ToTemporalInstant converts an Object that is not already an Instant or ZonedDateTime with
// ToPrimitive(item, string), so an Instant-like object with a toString works. The ERROR TYPE for an
// object argument is a RangeError ("[object Object]" fails as an ISO string); a non-object non-string
// (null, a number, a bigint) is the TypeError.
func TestTemporalInstantObjectCoercion(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"a plain object is a RangeError, not a TypeError", `(function(){
			try { Temporal.Instant.from({}) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"a function (an object) is a RangeError too", `(function(){
			try { Temporal.Instant.from(Temporal.Instant) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"an object's toString is used", `(function(){
			var o = { toString: function(){ return "1970-01-01T00:00Z" } };
			return Temporal.Instant.from(o).epochNanoseconds === 0n ? 1 : 0 })()`, value.Number(1)},
		{"Symbol.toPrimitive wins", `(function(){
			var o = {}; o[Symbol.toPrimitive] = function(){ return "1970-01-01T00:00:01Z" };
			return Temporal.Instant.from(o).epochNanoseconds === 1000000000n ? 1 : 0 })()`, value.Number(1)},
		{"a throwing toString propagates", `(function(){
			var o = { toString: function(){ throw new EvalError("x") } };
			try { Temporal.Instant.from(o) }
			catch (e) { return e instanceof EvalError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		// The controls: primitives keep the TypeError, and compare() coerces both arguments.
		{"null is still a TypeError", `(function(){
			try { Temporal.Instant.from(null) }
			catch (e) { return e instanceof TypeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"a number is still a TypeError", `(function(){
			try { Temporal.Instant.from(19761118) }
			catch (e) { return e instanceof TypeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"compare coerces its second argument too", `(function(){
			try { Temporal.Instant.compare(new Temporal.Instant(0n), {}) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

// ISOYearMonthWithinLimits bounds a PlainYearMonth by its MONTH — -271821-04 through 275760-09 — not
// by the date its reference day lands on (-271821-04-01 is 18 days before the earliest PlainDate). The
// string forms are separated likewise: "+275760-09-30T23:59:59.999999999" as a year-month must not fail
// a PlainDateTime range check.
func TestTemporalYearMonthLimits(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// The boundary months are representable.
		{"the first representable month", `(function(){
			return new Temporal.PlainYearMonth(-271821, 4).toString() === "-271821-04" ? 1 : 0 })()`, value.Number(1)},
		{"the last representable month", `(function(){
			return new Temporal.PlainYearMonth(275760, 9).toString() === "+275760-09" ? 1 : 0 })()`, value.Number(1)},
		{"a reference day outside the PlainDate range is still fine", `(function(){
			return new Temporal.PlainYearMonth(-271821, 4, "iso8601", 18).toString() === "-271821-04" ? 1 : 0 })()`,
			value.Number(1)},
		// One month past either end is not.
		{"one month before the first is rejected", `(function(){
			try { new Temporal.PlainYearMonth(-271821, 3) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"one month after the last is rejected", `(function(){
			try { new Temporal.PlainYearMonth(275760, 10) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},

		// The same bounds through the string forms.
		{"a boundary year-month string", `(function(){
			return Temporal.PlainYearMonth.from("-271821-04").toString() === "-271821-04" ? 1 : 0 })()`, value.Number(1)},
		{"a boundary date string", `(function(){
			return Temporal.PlainYearMonth.from("-271821-04-01").toString() === "-271821-04" ? 1 : 0 })()`, value.Number(1)},
		{"a boundary date-time string past the PlainDateTime max", `(function(){
			return Temporal.PlainYearMonth.from("+275760-09-30T23:59:59.999999999").toString() === "+275760-09" ? 1 : 0 })()`,
			value.Number(1)},
		{"a date-time string before the PlainDateTime min", `(function(){
			return Temporal.PlainYearMonth.from("-271821-04-01T00:00").toString() === "-271821-04" ? 1 : 0 })()`,
			value.Number(1)},
		{"a string one month out is rejected", `(function(){
			try { Temporal.PlainYearMonth.from("-271821-03-31") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"…at the other end too", `(function(){
			try { Temporal.PlainYearMonth.from("+275760-10-01T00:00") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},

		// The control: a PlainDate keeps the DATE limits, which are one month tighter at each end.
		{"a PlainDate still rejects -271821-04-18", `(function(){
			try { Temporal.PlainDate.from("-271821-04-18") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"a PlainDate still accepts -271821-04-19", `(function(){
			return Temporal.PlainDate.from("-271821-04-19").toString() === "-271821-04-19" ? 1 : 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}
