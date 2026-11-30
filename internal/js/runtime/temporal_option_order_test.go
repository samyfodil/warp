package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// Every Temporal method that takes options reads and casts ALL of them, in alphabetical order, BEFORE
// any algorithmic validation (a NOTE on each such method): `{smallestUnit: "hour", roundingIncrement: 25,
// roundingMode: "expand"}` must run roundingMode's getter before throwing. toString()'s extra options
// sort AROUND the precision ones: calendarName before fractionalSecondDigits, timeZone / timeZoneName
// after smallestUnit.
func TestTemporalOptionsReadBeforeValidation(t *testing.T) {
	const observer = `var log = [];
		function obs(props) { var o = {};
			Object.keys(props).sort().forEach(function(k){
				Object.defineProperty(o, k, { get: function(){ log.push(k); return props[k] }, enumerable: true }) });
			return o }
		function ran(src) { log.length = 0; try { src() } catch (e) {} return log.join(",") }`
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// round(): roundingIncrement, roundingMode, smallestUnit — the increment is illegal for the unit, so
		// the throw must come only after all three getters have run.
		{"Instant.round reads every option first", `(function(){ ` + observer + `
			var i = new Temporal.Instant(0n);
			return ran(function(){ i.round(obs({smallestUnit:"hour", roundingIncrement:25, roundingMode:"expand"})) })
				=== "roundingIncrement,roundingMode,smallestUnit" ? 1 : 0 })()`, value.Number(1)},
		{"PlainDateTime.round too", `(function(){ ` + observer + `
			var d = new Temporal.PlainDateTime(2025, 8, 14, 12);
			return ran(function(){ d.round(obs({smallestUnit:"hour", roundingIncrement:25, roundingMode:"expand"})) })
				=== "roundingIncrement,roundingMode,smallestUnit" ? 1 : 0 })()`, value.Number(1)},
		{"PlainTime.round too", `(function(){ ` + observer + `
			var t = new Temporal.PlainTime(12);
			return ran(function(){ t.round(obs({smallestUnit:"hour", roundingIncrement:25, roundingMode:"expand"})) })
				=== "roundingIncrement,roundingMode,smallestUnit" ? 1 : 0 })()`, value.Number(1)},
		{"ZonedDateTime.round too", `(function(){ ` + observer + `
			var z = new Temporal.ZonedDateTime(0n, "UTC");
			return ran(function(){ z.round(obs({smallestUnit:"hour", roundingIncrement:25, roundingMode:"expand"})) })
				=== "roundingIncrement,roundingMode,smallestUnit" ? 1 : 0 })()`, value.Number(1)},
		{"…and the illegal increment is still a RangeError", `(function(){
			try { new Temporal.Instant(0n).round({smallestUnit:"hour", roundingIncrement:25}) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},

		// toString(): the extra options sort around the precision ones.
		{"PlainDateTime.toString reads calendarName first", `(function(){ ` + observer + `
			var d = new Temporal.PlainDateTime(2025, 8, 14, 12);
			return ran(function(){ d.toString(obs({calendarName:"always", smallestUnit:"month",
				fractionalSecondDigits:"auto", roundingMode:"expand"})) })
				=== "calendarName,fractionalSecondDigits,roundingMode,smallestUnit" ? 1 : 0 })()`, value.Number(1)},
		{"Instant.toString reads timeZone last", `(function(){ ` + observer + `
			var i = new Temporal.Instant(0n);
			return ran(function(){ i.toString(obs({smallestUnit:"month", fractionalSecondDigits:"auto",
				roundingMode:"expand", timeZone:undefined})) })
				=== "fractionalSecondDigits,roundingMode,smallestUnit,timeZone" ? 1 : 0 })()`, value.Number(1)},
		{"ZonedDateTime.toString interleaves offset and timeZoneName", `(function(){ ` + observer + `
			var z = new Temporal.ZonedDateTime(2n, "UTC");
			return ran(function(){ z.toString(obs({calendarName:"always", timeZoneName:"always", smallestUnit:"month",
				fractionalSecondDigits:"auto", roundingMode:"expand", offset:"auto"})) })
				=== "calendarName,fractionalSecondDigits,offset,roundingMode,smallestUnit,timeZoneName" ? 1 : 0 })()`,
			value.Number(1)},
		{"…and a date smallestUnit is still a RangeError", `(function(){
			try { new Temporal.PlainDateTime(2025, 8, 14, 12).toString({smallestUnit:"month"}) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},

		// PlainYearMonth since/until: largestUnit, roundingIncrement, roundingMode, smallestUnit.
		{"PlainYearMonth.since reads every option first", `(function(){ ` + observer + `
			var a = new Temporal.PlainYearMonth(2025, 8), b = new Temporal.PlainYearMonth(2025, 3);
			return ran(function(){ a.since(b, obs({smallestUnit:"day", largestUnit:"day",
				roundingIncrement:1, roundingMode:"halfFloor"})) })
				=== "largestUnit,roundingIncrement,roundingMode,smallestUnit" ? 1 : 0 })()`, value.Number(1)},

		// The controls: a legal call still works everywhere.
		{"a legal round still rounds", `(function(){
			return new Temporal.PlainTime(12, 34, 56).round({smallestUnit:"minute"}).toString() === "12:35:00" ? 1 : 0 })()`,
			value.Number(1)},
		{"a legal toString still formats", `(function(){
			return new Temporal.ZonedDateTime(0n, "UTC").toString({smallestUnit:"minute"})
				=== "1970-01-01T00:00+00:00[UTC]" ? 1 : 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

// GetDifferenceSettings requires LargerOfTwoTemporalUnits(largestUnit, smallestUnit) to BE largestUnit
// — a difference cannot round to a unit larger than the one it balances into — for every type.
func TestTemporalDifferenceUnitOrdering(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"PlainTime rejects smallestUnit > largestUnit", `(function(){
			try { new Temporal.PlainTime(13,35,57).since(new Temporal.PlainTime(12,34,56),
				{ largestUnit: "minutes", smallestUnit: "hours" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"PlainYearMonth rejects it too", `(function(){
			try { new Temporal.PlainYearMonth(2001, 6).since(new Temporal.PlainYearMonth(2000, 5),
				{ largestUnit: "months", smallestUnit: "years" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"ZonedDateTime rejects it too", `(function(){
			try { new Temporal.ZonedDateTime(1000090061987654321n, "UTC").since(
				new Temporal.ZonedDateTime(1000000000000000000n, "UTC"),
				{ largestUnit: "minutes", smallestUnit: "hours" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"…and in the calendar-unit path as well", `(function(){
			try { new Temporal.ZonedDateTime(1000090061987654321n, "UTC").until(
				new Temporal.ZonedDateTime(1000000000000000000n, "UTC"),
				{ largestUnit: "days", smallestUnit: "years" }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		// The controls: the legal orderings still compute.
		{"equal units are legal", `(function(){
			return new Temporal.PlainTime(13,35,57).since(new Temporal.PlainTime(12,34,56),
				{ largestUnit: "hours", smallestUnit: "hours" }).toString() === "PT1H" ? 1 : 0 })()`, value.Number(1)},
		{"a larger largestUnit is legal", `(function(){
			return new Temporal.PlainYearMonth(2001, 6).since(new Temporal.PlainYearMonth(2000, 5),
				{ largestUnit: "years", smallestUnit: "months" }).toString() === "P1Y1M" ? 1 : 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

// A PlainYearMonth has no unit below month to carry into, so a duration carrying one cannot be added to
// it. The month is converted to a real PlainDate first (its first day), which must itself be
// representable: the first day of the FIRST representable year-month is 18 days before the earliest
// PlainDate.
func TestTemporalYearMonthArithmeticUnits(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"a duration with days is rejected", `(function(){
			var ok = 0;
			[{days:1},{days:30},{hours:1},{minutes:1},{seconds:1},{milliseconds:1},{microseconds:1},{nanoseconds:1}]
				.forEach(function(a){ try { Temporal.PlainYearMonth.from("2019-11").add(a) }
					catch (e) { if (e instanceof RangeError) ok++ } });
			return ok === 8 ? 1 : 0 })()`, value.Number(1)},
		{"a duration with weeks is rejected", `(function(){
			try { Temporal.PlainYearMonth.from("2019-11").add(new Temporal.Duration(0, 0, 1)) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"subtract rejects them too", `(function(){
			try { Temporal.PlainYearMonth.from("2019-11").subtract({ days: 1 }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"the first representable month has no representable first day", `(function(){
			try { new Temporal.PlainYearMonth(-271821, 4).add(new Temporal.Duration(0, 1)) }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		// Control: the negative-sign path reaches the last day of the month via "first day of the next month
		// − 1" and only ASSERTS it is in range, so 275760-09-30 must NOT be re-checked.
		{"the last representable month can still be walked backwards", `(function(){
			var last = new Temporal.PlainYearMonth(275760, 9);
			return last.add({ months: -1 }).toString() === "+275760-08"
				&& last.add({ years: -1 }).toString() === "+275759-09" ? 1 : 0 })()`, value.Number(1)},
		{"ordinary month arithmetic still works", `(function(){
			return Temporal.PlainYearMonth.from("2019-11").add({ months: 2 }).toString() === "2020-01" ? 1 : 0 })()`,
			value.Number(1)},
	}
	runTierCases(t, cases)
}
