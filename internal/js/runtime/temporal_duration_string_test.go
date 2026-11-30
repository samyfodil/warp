package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// ParseTemporalDurationString cascades a fractional time unit ONE unit at a time (hours → minutes →
// seconds → ms → µs → ns), each field the floor of its stage: "P1DT0,5H" is 30 minutes, "PT0.5S" is
// 500 ms, "PT0.084000159S" is 84 ms + 159 ns (guarding the big.Int QuoRem receiver/remainder order).
// A TemporalDecimalFraction also TERMINATES the time part, so a fractional hour forbids the minutes and
// seconds components outright.
func TestTemporalDurationStringFractionCascade(t *testing.T) {
	// fields(s) renders the parsed duration's six time fields so a single comparison covers them all.
	const fields = `function f(s){ var d = Temporal.Duration.from(s);
		return [d.hours,d.minutes,d.seconds,d.milliseconds,d.microseconds,d.nanoseconds].join(",") }`
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// The QuoRem quotient/remainder order.
		{"a half second is 500 ms", `(function(){ ` + fields + `
			return f("PT0.5S") === "0,0,0,500,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"9 fraction digits split into ms/µs/ns in order", `(function(){ ` + fields + `
			return f("PT0.084000159S") === "0,0,0,84,0,159" ? 1 : 0 })()`, value.Number(1)},
		{"a whole second plus one nanosecond", `(function(){ ` + fields + `
			return f("PT1.000000001S") === "0,0,1,0,0,1" ? 1 : 0 })()`, value.Number(1)},
		{"the fraction is exact, not floating point", `(function(){ ` + fields + `
			return f("PT46H66M71.50040904S") === "46,66,71,500,409,40" ? 1 : 0 })()`, value.Number(1)},

		// The cascade: an hour's fraction is MINUTES, a minute's fraction is SECONDS.
		{"a fractional hour becomes minutes", `(function(){ ` + fields + `
			return f("P1DT0,5H") === "0,30,0,0,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"a fractional minute becomes seconds", `(function(){ ` + fields + `
			return f("P1DT0.5M") === "0,0,30,0,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"an hour fraction cascades all the way down", `(function(){ ` + fields + `
			return f("PT1.03125H") === "1,1,52,500,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"a minute fraction cascades too", `(function(){ ` + fields + `
			return f("PT3.125M") === "0,3,7,500,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"a negative duration keeps the cascade", `(function(){ ` + fields + `
			return f("-PT3,025M") === "0,-3,-1,-500,0,0" ? 1 : 0 })()`, value.Number(1)},

		// A fraction terminates the time part.
		{"a fractional hour forbids a later seconds component", `(function(){
			try { Temporal.Duration.from("P1Y1M1W1DT0.5H5S") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"a fractional minute forbids a later seconds component", `(function(){
			try { Temporal.Duration.from("PT2H3.2M3S") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"a fractional hour forbids a later minutes component", `(function(){
			try { Temporal.Duration.from("PT1.5H0,5M") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},

		// A field's digits are unbounded, so an enormous one must reach IsValidDuration as +Infinity, not a
		// truncated finite Int64.
		{"a 1000-digit field is Infinity, not a truncated int64", `(function(){
			var inf = "9".repeat(1000), ok = 0;
			["P"+inf+"Y","P"+inf+"M","P"+inf+"W","P"+inf+"D","PT"+inf+"H","PT"+inf+"M","PT"+inf+"S"].forEach(function(s){
				try { Temporal.Duration.from(s) } catch (e) { if (e instanceof RangeError) ok++ } });
			return ok === 7 ? 1 : 0 })()`, value.Number(1)},

		// Controls: the plain integer forms are untouched.
		{"an integer duration is unchanged", `(function(){ ` + fields + `
			return f("PT1H2M3S") === "1,2,3,0,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"round-trips through toString", `(function(){
			return Temporal.Duration.from("PT0.084000159S").toString() === "PT0.084000159S" ? 1 : 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

// Temporal.Duration.prototype.toString reads its options in ALPHABETICAL order — fractionalSecondDigits,
// roundingMode, smallestUnit — all before any algorithmic validation. It then ROUNDS the time portion to
// that precision with that mode and re-balances up to the duration's own largest unit, never past days.
func TestTemporalDurationToStringRounding(t *testing.T) {
	const observer = `var log = [];
		var o = {};
		function def(k, v) { Object.defineProperty(o, k, { get: function(){ log.push(k); return v }, enumerable: true }) }`
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// The read order, including with smallestUnit present.
		{"options are read in alphabetical order", `(function(){ ` + observer + `
			def("fractionalSecondDigits", "auto"); def("roundingMode", "halfExpand"); def("smallestUnit", "millisecond");
			new Temporal.Duration(1,1,1,1,1,1,1,1,1,1).toString(o);
			return log.join(",") === "fractionalSecondDigits,roundingMode,smallestUnit" ? 1 : 0 })()`, value.Number(1)},
		{"an invalid fractionalSecondDigits throws despite smallestUnit", `(function(){
			try { new Temporal.Duration(0,0,0,0,1).toString({ fractionalSecondDigits: 99, smallestUnit: "second" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},

		// The rounding mode: truncation alone would give .123987 / .123 / 7S for every mode.
		{"ceil rounds up at microsecond precision", `(function(){
			return new Temporal.Duration(1,2,3,4,5,6,7,123,987,500).toString({ smallestUnit: "microsecond", roundingMode: "ceil" })
				=== "P1Y2M3W4DT5H6M7.123988S" ? 1 : 0 })()`, value.Number(1)},
		{"ceil rounds up at second precision", `(function(){
			return new Temporal.Duration(1,2,3,4,5,6,7,123,987,500).toString({ fractionalSecondDigits: 0, roundingMode: "ceil" })
				=== "P1Y2M3W4DT5H6M8S" ? 1 : 0 })()`, value.Number(1)},
		{"halfExpand rounds the half away from zero", `(function(){
			return new Temporal.Duration(1,2,3,4,5,6,7,123,987,500).toString({ smallestUnit: "microsecond", roundingMode: "halfExpand" })
				=== "P1Y2M3W4DT5H6M7.123988S" ? 1 : 0 })()`, value.Number(1)},
		{"trunc is still the default", `(function(){
			return new Temporal.Duration(1,2,3,4,5,6,7,123,987,500).toString({ smallestUnit: "microsecond" })
				=== "P1Y2M3W4DT5H6M7.123987S" ? 1 : 0 })()`, value.Number(1)},

		// The re-balance: a carry crosses unit boundaries up to days, and no further.
		{"a carry balances into hours", `(function(){
			return new Temporal.Duration(0,0,0,0,1,59,59,900).toString({ fractionalSecondDigits: 0, roundingMode: "expand" })
				=== "PT2H0S" ? 1 : 0 })()`, value.Number(1)},
		{"a negative carry balances too", `(function(){
			return new Temporal.Duration(0,0,0,0,-1,-59,-59,-900).toString({ fractionalSecondDigits: 0, roundingMode: "expand" })
				=== "-PT2H0S" ? 1 : 0 })()`, value.Number(1)},
		{"units balance only up to days", `(function(){
			return new Temporal.Duration(1,11,0,30,23,59,59,999,999,999).toString({ fractionalSecondDigits: 8, roundingMode: "expand" })
				=== "P1Y11M31DT0.00000000S" ? 1 : 0 })()`, value.Number(1)},
		{"no balancing when the smallest unit IS the largest", `(function(){
			return new Temporal.Duration(0,0,0,0,0,0,59,900).toString({ fractionalSecondDigits: 0, roundingMode: "expand" })
				=== "PT60S" ? 1 : 0 })()`, value.Number(1)},
		{"a rounded duration out of range is a RangeError", `(function(){
			try { new Temporal.Duration(0,0,0,0,0,0,Number.MAX_SAFE_INTEGER,1).toString({ smallestUnit: "second", roundingMode: "expand" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},

		// Controls: auto precision neither rounds nor balances.
		{"auto precision leaves the duration alone", `(function(){
			return Temporal.Duration.from("PT0.084000159S").toString() === "PT0.084000159S" ? 1 : 0 })()`, value.Number(1)},
		{"auto precision does not balance 90 seconds", `(function(){
			return new Temporal.Duration(0,0,0,0,0,0,90).toString() === "PT90S" ? 1 : 0 })()`, value.Number(1)},
		{"smallestUnit millisecond truncates", `(function(){
			return Temporal.Duration.from("PT0.084000159S").toString({ smallestUnit: "milliseconds" }) === "PT0.084S" ? 1 : 0 })()`,
			value.Number(1)},
	}
	runTierCases(t, cases)
}
