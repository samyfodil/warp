package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// ToRelativeTemporalObject step 3.e reads a relativeTo property bag with ONE PrepareCalendarFields
// pass over the date fields plus hour…nanosecond, offset and timeZone. Step 3.i then keeps only the ISO
// date when no timeZone was supplied, so the time fields are read and coerced and THEN discarded.
//
// Which branch is taken must not decide which fields are read.
func TestRelativeToBagReadsEveryFieldOnce(t *testing.T) {
	base := `var base = {year: 2000, month: 5, day: 2, hour: 15, minute: 30, second: 45,
		millisecond: 987, microsecond: 654, nanosecond: 321};`
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// A non-finite TIME field in a relativeTo bag is a RangeError, as a non-finite date field is.
		{"an Infinity hour in relativeTo is a RangeError", `(function(){` + base + `
			var d = new Temporal.Duration(1, 2, 3, 4, 5);
			try { d.round({smallestUnit: "seconds", relativeTo: Object.assign({}, base, {hour: Infinity})}); return -1 }
			catch (e) { return e instanceof RangeError ? 1 : 0 } })()`, value.Number(1)},
		{"…for every time field, and for -Infinity", `(function(){` + base + `
			var d = new Temporal.Duration(1, 2, 3, 4, 5);
			var n = 0;
			["hour","minute","second","millisecond","microsecond","nanosecond"].forEach(function(p){
				[Infinity, -Infinity].forEach(function(inf){
					var bag = Object.assign({}, base); bag[p] = inf;
					try { d.round({smallestUnit: "seconds", relativeTo: bag}) }
					catch (e) { if (e instanceof RangeError) n++ } }) });
			return n })()`, value.Number(12)},
		{"…from total as well", `(function(){` + base + `
			var d = new Temporal.Duration(1, 2, 3, 4, 5);
			try { d.total({unit: "seconds", relativeTo: Object.assign({}, base, {minute: Infinity})}); return -1 }
			catch (e) { return e instanceof RangeError ? 1 : 0 } })()`, value.Number(1)},
		{"…and from compare", `(function(){` + base + `
			try { Temporal.Duration.compare(new Temporal.Duration(1), new Temporal.Duration(2),
				{relativeTo: Object.assign({}, base, {second: Infinity})}); return -1 }
			catch (e) { return e instanceof RangeError ? 1 : 0 } })()`, value.Number(1)},

		// The read ORDER: one pass in lexicographic key order, so `day` is read before `year` and the
		// time fields are interleaved among them.
		{"the fields are read once each, in key order", `(function(){
			var seen = [];
			function spy(v) { return {valueOf: function(){ return v }} }
			var bag = {};
			["year","month","day","hour","minute","second","millisecond","microsecond","nanosecond"]
				.forEach(function(k){ Object.defineProperty(bag, k, {
					get: function(){ seen.push(k); return spy({year:2000,month:5,day:2,hour:15,minute:30,
						second:45,millisecond:987,microsecond:654,nanosecond:321}[k]) }, enumerable: true }) });
			new Temporal.Duration(0,0,0,1).round({smallestUnit: "seconds", relativeTo: bag});
			return seen.join(",") === "day,hour,microsecond,millisecond,minute,month,nanosecond,second,year" ? 1 : 0 })()`,
			value.Number(1)},

		// Controls: values still come out right, and the time is discarded (step 3.i), so it must not
		// move the reference point.
		{"a plain bag relativeTo still works", `(function(){` + base + `
			return new Temporal.Duration(0,0,0,40).round({largestUnit: "months", smallestUnit: "days",
				relativeTo: base}).months })()`, value.Number(1)},
		{"the time fields do not move the reference", `(function(){
			var a = new Temporal.Duration(0,0,0,40).round({largestUnit:"months", smallestUnit:"days",
				relativeTo: {year:2000, month:5, day:2}});
			var b = new Temporal.Duration(0,0,0,40).round({largestUnit:"months", smallestUnit:"days",
				relativeTo: {year:2000, month:5, day:2, hour:23, minute:59, second:59}});
			return a.months === b.months && a.days === b.days ? 1 : 0 })()`, value.Number(1)},
		{"a bag WITH a timeZone is still zoned", `(function(){` + base + `
			var r = new Temporal.Duration(0,0,0,0,13).round({relativeTo: Object.assign({}, base, {timeZone: "UTC"}),
				largestUnit:"hours", smallestUnit:"hours", roundingIncrement:12, roundingMode:"ceil"});
			return r.days === 0 && r.hours === 24 ? 1 : 0 })()`, value.Number(1)},
		{"a Temporal object relativeTo is untouched", `(function(){
			return new Temporal.Duration(0,0,0,40).round({largestUnit:"months", smallestUnit:"days",
				relativeTo: new Temporal.PlainDate(2000,5,2)}).months })()`, value.Number(1)},
		{"a missing day is still a TypeError", `(function(){
			try { new Temporal.Duration(0,0,0,1).round({smallestUnit:"days", relativeTo: {year:2000, month:5}}); return -1 }
			catch (e) { return e instanceof TypeError ? 1 : 0 } })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}
