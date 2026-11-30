package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// GetDifferenceSettings reads ALL FOUR options — largestUnit, roundingIncrement, roundingMode,
// smallestUnit, in that order — BEFORE any algorithmic validation, so a validation RangeError cannot fire
// before the later getters run. ZonedDateTime must read them identically in both largestUnit branches.
func TestTemporalDifferenceOptionOrder(t *testing.T) {
	// observer records each option access in order.
	const obs = `var log = [];
		var o = {};
		function def(k, v) { Object.defineProperty(o, k, { get: function(){ log.push(k); return v }, enumerable: true }) }
		def("largestUnit", "auto"); def("roundingIncrement", 1); def("roundingMode", "trunc");`
	const want = `log.join(",") === "largestUnit,roundingIncrement,roundingMode,smallestUnit" ? 1 : 0`
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"PlainDate.since", `(function(){ ` + obs + ` def("smallestUnit", "day");
			new Temporal.PlainDate(2000,1,1).since(new Temporal.PlainDate(2001,1,1), o); return ` + want + ` })()`, value.Number(1)},
		{"PlainDate.until", `(function(){ ` + obs + ` def("smallestUnit", "day");
			new Temporal.PlainDate(2000,1,1).until(new Temporal.PlainDate(2001,1,1), o); return ` + want + ` })()`, value.Number(1)},
		{"PlainDateTime.since", `(function(){ ` + obs + ` def("smallestUnit", "day");
			new Temporal.PlainDateTime(2000,1,1).since(new Temporal.PlainDateTime(2001,1,1), o); return ` + want + ` })()`, value.Number(1)},
		// PlainTime uses an explicit largestUnit: an explicit "auto" is rejected because the units guard runs
		// while largest is still the uAuto sentinel.
		{"PlainTime.since", `(function(){ var log = [];
			var o = {};
			function def(k, v) { Object.defineProperty(o, k, { get: function(){ log.push(k); return v }, enumerable: true }) }
			def("largestUnit", "hour"); def("roundingIncrement", 1); def("roundingMode", "trunc"); def("smallestUnit", "hour");
			new Temporal.PlainTime(1,0).since(new Temporal.PlainTime(2,0), o);
			return log.join(",") === "largestUnit,roundingIncrement,roundingMode,smallestUnit" ? 1 : 0 })()`, value.Number(1)},
		{"Instant.since", `(function(){ ` + obs + ` def("smallestUnit", "second");
			new Temporal.Instant(0n).since(new Temporal.Instant(1n), o); return ` + want + ` })()`, value.Number(1)},
		{"ZonedDateTime.since", `(function(){ ` + obs + ` def("smallestUnit", "day");
			new Temporal.ZonedDateTime(0n,"UTC").since(new Temporal.ZonedDateTime(1n,"UTC"), o); return ` + want + ` })()`, value.Number(1)},
		// ZonedDateTime must read inc/mode in BOTH the TIME and DATE largestUnit paths.
		{"ZonedDateTime with a time largestUnit reads all four", `(function(){ var log = [];
			var o = {};
			function def(k, v) { Object.defineProperty(o, k, { get: function(){ log.push(k); return v }, enumerable: true }) }
			def("largestUnit", "hour"); def("roundingIncrement", 1); def("roundingMode", "trunc"); def("smallestUnit", "second");
			new Temporal.ZonedDateTime(0n,"UTC").since(new Temporal.ZonedDateTime(1000000000n,"UTC"), o);
			return log.join(",") === "largestUnit,roundingIncrement,roundingMode,smallestUnit" ? 1 : 0 })()`, value.Number(1)},

		// Every option is read BEFORE validation rejects the combination: smallestUnit larger than
		// largestUnit is a RangeError, but roundingMode must already have been fetched.
		{"all options are read before validation throws", `(function(){ var log = [];
			var o = {};
			function def(k, v) { Object.defineProperty(o, k, { get: function(){ log.push(k); return v }, enumerable: true }) }
			def("largestUnit", "day"); def("roundingIncrement", 1); def("roundingMode", "trunc"); def("smallestUnit", "year");
			try { new Temporal.PlainDate(2000,1,1).since(new Temporal.PlainDate(2001,1,1), o) } catch (e) {
				return e instanceof RangeError && log.length === 4 ? 1 : 0 }
			return -1 })()`, value.Number(1)},

		// Controls: the differences themselves are unchanged.
		{"the difference is still correct", `(function(){
			return new Temporal.PlainDate(2000,1,1).until(new Temporal.PlainDate(2001,3,5)).days })()`, value.Number(429)},
		{"rounding still applies", `(function(){
			return new Temporal.PlainDate(2000,1,1).until(new Temporal.PlainDate(2001,3,5),
				{ smallestUnit: "month", roundingMode: "trunc", largestUnit: "month" }).months })()`, value.Number(14)},
	}
	runTierCases(t, cases)
}
