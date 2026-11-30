package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// PrepareCalendarFields reads the WHOLE field set in ONE pass, visiting the property keys in
// lexicographic code-unit order — day, era, eraYear, hour, microsecond, millisecond, minute, month,
// monthCode, nanosecond, offset, second, timeZone, year — with each key's own conversion applied as it
// is read. The order decides which of two problems in one bag is reported, and where a required-but-
// absent field's TypeError lands.
func TestPrepareCalendarFieldsIsOneAlphabeticalPass(t *testing.T) {
	// A bag whose getters record the order they are read in.
	const bag = `var log = [];
		function bagOf(o) { var b = {}; Object.keys(o).forEach(function(k){
			Object.defineProperty(b, k, { get: function(){ log.push(k); return o[k] }, enumerable: true }) });
			return b }`
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// The interleaving: day, hour, …, month, monthCode, nanosecond, second, year — time fields sit
		// BETWEEN day and month.
		{"PlainDateTime.from reads date and time fields interleaved", `(function(){ ` + bag + `
			Temporal.PlainDateTime.from(bagOf({year:2000, month:5, monthCode:"M05", day:2,
				hour:1, minute:2, second:3, millisecond:4, microsecond:5, nanosecond:6}));
			return log.join(",") === "day,hour,microsecond,millisecond,minute,month,monthCode,nanosecond,second,year" ? 1 : 0 })()`,
			value.Number(1)},
		{"PlainDateTime.prototype.with reads them the same way", `(function(){ ` + bag + `
			new Temporal.PlainDateTime(2000,5,2).with(bagOf({year:2001, month:5, monthCode:"M05", day:2,
				hour:1, minute:2, second:3, millisecond:4, microsecond:5, nanosecond:6}));
			return log.join(",") === "day,hour,microsecond,millisecond,minute,month,monthCode,nanosecond,second,year" ? 1 : 0 })()`,
			value.Number(1)},

		// offset and timeZone take their own alphabetical slots (offset between nanosecond and second,
		// timeZone between second and year).
		{"ZonedDateTime.from slots offset and timeZone alphabetically", `(function(){ ` + bag + `
			Temporal.ZonedDateTime.from(bagOf({year:2000, month:5, monthCode:"M05", day:2, hour:1, minute:2,
				second:3, millisecond:4, microsecond:5, nanosecond:6, offset:"+00:00", timeZone:"UTC"}));
			return log.join(",") === "day,hour,microsecond,millisecond,minute,month,monthCode,nanosecond,offset,second,timeZone,year" ? 1 : 0 })()`,
			value.Number(1)},

		// timeZone is REQUIRED, and its TypeError fires at its OWN slot: `second` has been read by then and
		// `year` has not (not as a pre-check, not after the pass).
		{"a missing timeZone throws after second and before year", `(function(){ ` + bag + `
			try { Temporal.ZonedDateTime.from(bagOf({year:2000, month:5, day:2, second:3})) }
			catch (e) { return (e instanceof TypeError) && log.join(",") === "day,month,second" ? 1 : 0 }
			return -1 })()`, value.Number(1)},

		// A PlainYearMonth's field set is « YEAR, MONTH, MONTH-CODE »: a day property is ignored and its
		// getter must never run.
		{"PlainYearMonth.from never reads day", `(function(){ ` + bag + `
			Temporal.PlainYearMonth.from(bagOf({year:2000, month:5, monthCode:"M05"}));
			return log.join(",") === "month,monthCode,year" ? 1 : 0 })()`, value.Number(1)},
		{"PlainYearMonth.with does not invoke a day getter", `(function(){
			var ym = new Temporal.PlainYearMonth(2000, 5);
			var r = ym.with({ year: 2019, get day() { throw new Error("day was read") } });
			return r.toString() === "2019-05" ? 1 : 0 })()`, value.Number(1)},

		// A PlainDate still reads only its own four (plus era/eraYear on an era calendar).
		{"PlainDate.from reads only the date fields", `(function(){ ` + bag + `
			Temporal.PlainDate.from(bagOf({year:2000, month:5, monthCode:"M05", day:2}));
			return log.join(",") === "day,month,monthCode,year" ? 1 : 0 })()`, value.Number(1)},

		{"the values themselves are unchanged", `(function(){
			return Temporal.PlainDateTime.from({year:2000, month:5, day:2, hour:12, minute:34}).toString() ===
				"2000-05-02T12:34:00" ? 1 : 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

// monthCode's Table 19 conversion is ToMonthCode: ToPrimitiveAndRequireString followed by a SYNTAX
// check ("M" + two digits + an optional "L", and "M00" without the leap marker is not a month).
// A Number, Boolean, or object whose toString returns 5 must be rejected, and well-formedness is judged
// at the monthCode slot (before `year` is read), while a well-formed but nonexistent code survives until
// the calendar rejects it, after `year` has had its chance to throw.
func TestMonthCodeIsToMonthCode(t *testing.T) {
	try := func(expr string) string {
		return `(function(){ try { ` + expr + `; return 0 }
			catch (e) { return e instanceof TypeError ? 1 : e instanceof RangeError ? 2 : -1 } })()`
	}
	from := func(mc string) string {
		return try(`Temporal.PlainDate.from({year:2021, monthCode:` + mc + `, day:17})`)
	}
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// ToPrimitiveAndRequireString: a non-String primitive is a TypeError, not a coercion.
		{"a Number monthCode is a TypeError", from("5"), value.Number(1)},
		{"a BigInt monthCode is a TypeError", from("5n"), value.Number(1)},
		{"a Boolean monthCode is a TypeError", from("false"), value.Number(1)},
		{"a null monthCode is a TypeError", from("null"), value.Number(1)},
		{"an object whose toString returns a Number is a TypeError", from("{toString: function(){ return 5 }}"), value.Number(1)},
		{"a Symbol monthCode is a TypeError", from("Symbol()"), value.Number(1)},
		{"an object whose toString returns a String is fine", `(function(){
			return Temporal.PlainDate.from({year:2021, monthCode:{toString:function(){return "M05"}}, day:17})
				.toString() === "2021-05-17" ? 1 : 0 })()`, value.Number(1)},

		// The syntax check, at the monthCode slot.
		{"a lowercase m is malformed", from(`"m01"`), value.Number(2)},
		{"a one-digit code is malformed", from(`"M1"`), value.Number(2)},
		{"M00 is not a month", from(`"M00"`), value.Number(2)},
		{"a stray suffix letter is malformed", from(`"M01X"`), value.Number(2)},
		{"a five-character code is malformed", from(`"M001L"`), value.Number(2)},
		{"M00L is well-formed and left to the calendar", from(`"M00L"`), value.Number(2)},
		{"a leap marker is well-formed", `(function(){ try {
			Temporal.PlainDate.from({year:2021, monthCode:"M05L", day:17}); return 0 }
			catch (e) { return e instanceof RangeError ? 2 : -1 } })()`, value.Number(2)},

		// Syntax is judged at the monthCode slot (before `year`), suitability afterwards.
		{"a malformed code beats a Symbol year", try(
			`Temporal.PlainDate.from({day:1, monthCode:"L99M", year:Symbol()})`), value.Number(2)},
		{"a well-formed but unsuitable code loses to a Symbol year", try(
			`Temporal.PlainDate.from({day:1, monthCode:"M99L", year:Symbol()})`), value.Number(1)},

		{"a good month code still works", `(function(){
			return Temporal.PlainDate.from({year:2021, monthCode:"M05", day:17}).toString() === "2021-05-17" ? 1 : 0 })()`,
			value.Number(1)},
	}
	runTierCases(t, cases)
}
