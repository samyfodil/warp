package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// Temporal toString option handling.
//
// (1) Instant.toString honours the `timeZone` option: with a zone the instant renders in that zone with
// its numeric offset instead of "Z", and the identifier must be validated (a bare date-time string like
// "2021-08-19T17:30" is NOT a time zone, nor is one carrying a sub-minute offset).
//
// (2) fractionalSecondDigits is read first and unconditionally, even when smallestUnit is present (its
// value is only USED when smallestUnit is absent); the order-of-operations tests observe the getter.
// This lives in timeStringPrecision, shared by every Temporal toString.
func TestTemporalToStringOptions(t *testing.T) {
	// An options object whose getters record the order they are read in.
	const observer = `var log = [];
		var o = {};
		function def(k, v) { Object.defineProperty(o, k, { get: function(){ log.push(k); return v }, enumerable: true }) }`
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// (2) THE ORDER: fractionalSecondDigits, roundingMode, smallestUnit, then timeZone.
		{"Instant reads its options in spec order", `(function(){ ` + observer + `
			def("fractionalSecondDigits", "auto"); def("roundingMode", "halfExpand");
			def("smallestUnit", "millisecond"); def("timeZone", "UTC");
			new Temporal.Instant(0n).toString(o);
			return log.join(",") === "fractionalSecondDigits,roundingMode,smallestUnit,timeZone" ? 1 : 0 })()`, value.Number(1)},
		{"PlainTime reads fractionalSecondDigits even with smallestUnit", `(function(){ ` + observer + `
			def("fractionalSecondDigits", "auto"); def("roundingMode", "trunc"); def("smallestUnit", "second");
			new Temporal.PlainTime(1, 2, 3).toString(o);
			return log.join(",") === "fractionalSecondDigits,roundingMode,smallestUnit" ? 1 : 0 })()`, value.Number(1)},
		{"PlainDateTime reads them in order too", `(function(){ ` + observer + `
			def("fractionalSecondDigits", "auto"); def("roundingMode", "trunc"); def("smallestUnit", "second");
			new Temporal.PlainDateTime(2000, 1, 1, 1, 2, 3).toString(o);
			return log.join(",") === "fractionalSecondDigits,roundingMode,smallestUnit" ? 1 : 0 })()`, value.Number(1)},
		// ...and an INVALID fractionalSecondDigits still throws even though smallestUnit would win.
		{"an invalid fractionalSecondDigits throws despite smallestUnit", `(function(){
			try { new Temporal.PlainTime(1,2,3).toString({ fractionalSecondDigits: 99, smallestUnit: "second" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},

		// (1) THE TIME ZONE OPTION.
		{"a named zone renders with its offset", `(function(){
			return new Temporal.Instant(0n).toString({ timeZone: "America/New_York" })
				=== "1969-12-31T19:00:00-05:00" ? 1 : 0 })()`, value.Number(1)},
		{"an offset zone renders with that offset", `(function(){
			return new Temporal.Instant(0n).toString({ timeZone: "-07:00" })
				=== "1969-12-31T17:00:00-07:00" ? 1 : 0 })()`, value.Number(1)},
		{"UTC renders as +00:00 not Z", `(function(){
			return new Temporal.Instant(0n).toString({ timeZone: "UTC" }).slice(-6) === "+00:00" ? 1 : 0 })()`, value.Number(1)},
		{"a date-time with Z is the UTC zone", `(function(){
			return new Temporal.Instant(0n).toString({ timeZone: "2021-08-19T17:30Z" }).slice(-6) === "+00:00" ? 1 : 0 })()`,
			value.Number(1)},
		// Validation: these are NOT time zones.
		{"a bare date-time string is not a time zone", `(function(){
			try { new Temporal.Instant(0n).toString({ timeZone: "2021-08-19T17:30" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"a sub-minute offset is not a time zone", `(function(){
			try { new Temporal.Instant(0n).toString({ timeZone: "2021-08-19T17:30-07:00:01" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},

		// Controls: no timeZone still gives Z, and precision still works.
		{"without a zone it still ends in Z", `(function(){
			return new Temporal.Instant(0n).toString() === "1970-01-01T00:00:00Z" ? 1 : 0 })()`, value.Number(1)},
		{"smallestUnit still sets precision", `(function(){
			return new Temporal.Instant(0n).toString({ smallestUnit: "millisecond" }) === "1970-01-01T00:00:00.000Z" ? 1 : 0 })()`,
			value.Number(1)},
		{"fractionalSecondDigits still sets precision", `(function(){
			return new Temporal.Instant(0n).toString({ fractionalSecondDigits: 2 }) === "1970-01-01T00:00:00.00Z" ? 1 : 0 })()`,
			value.Number(1)},
		{"a zone combines with precision", `(function(){
			return new Temporal.Instant(0n).toString({ timeZone: "UTC", fractionalSecondDigits: 3 })
				=== "1970-01-01T00:00:00.000+00:00" ? 1 : 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}
