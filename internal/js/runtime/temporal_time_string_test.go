package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// TemporalTimeString's AnnotatedTime production is
//
//	AnnotatedTime ::: TimeDesignator TimeSpec DateTimeUTCOffset? TimeZoneAnnotation? Annotations?
//	                | TimeSpecWithOptionalOffsetNotAmbiguous TimeZoneAnnotation? Annotations?
//
// The time parser's grammar points pinned here:
//
//	(1) the leading "T"/"t" designator ("T12:34");
//	(2) TimeSpec's all-or-nothing separators, so the mixed "0000:00" is rejected;
//	(3) TimeSpecWithOptionalOffsetNotAmbiguous's "[but not one of ValidMonthDay or DateSpecYearMonth]"
//	    restriction, which makes "2021-12" and "1214" invalid as times and the designator meaningful
//	    ("T2021-12" IS 20:21 with a -12 offset);
//	(4) the offset is matched, not trimmed: "152330-08" parses and "00:00-24:00" does not, as the
//	    grammar pins an offset's Hour to 00-23.
func TestTemporalPlainTimeStringGrammar(t *testing.T) {
	const hm = `function f(s){ var t = Temporal.PlainTime.from(s);
		return [t.hour,t.minute,t.second,t.millisecond,t.microsecond,t.nanosecond].join(",") }
		function bad(s){ try { Temporal.PlainTime.from(s) } catch (e) { return e instanceof RangeError } return false }`
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// (1) THE T DESIGNATOR.
		{"T with an extended-format time", `(function(){ ` + hm + `
			return f("T00:30") === "0,30,0,0,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"lowercase t with a basic-format time", `(function(){ ` + hm + `
			return f("t003000.000000000") === "0,30,0,0,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"T carries through to PlainDate.toPlainDateTime", `(function(){
			return new Temporal.PlainDate(2000,5,2).toPlainDateTime("T12:34:56.987654321").toString()
				=== "2000-05-02T12:34:56.987654321" ? 1 : 0 })()`, value.Number(1)},

		// (3) THE AMBIGUITY RESTRICTION, and how the designator lifts it.
		{"a year-month-shaped string is not a time", `(function(){ ` + hm + `
			return bad("2021-12") && bad("202112") && bad("2021-12[-12:00]") ? 1 : 0 })()`, value.Number(1)},
		{"a month-day-shaped string is not a time", `(function(){ ` + hm + `
			return bad("1214") && bad("0229") && bad("1130") && bad("12-14") ? 1 : 0 })()`, value.Number(1)},
		{"the T designator disambiguates it", `(function(){ ` + hm + `
			return f("T2021-12") === "20,21,0,0,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"a space is not a substitute for T", `(function(){ ` + hm + `
			return bad(" 2021-12") ? 1 : 0 })()`, value.Number(1)},
		{"a string that is no valid month is unambiguous", `(function(){ ` + hm + `
			return f("2021-13") === "20,21,0,0,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"a string that is no valid day is unambiguous", `(function(){ ` + hm + `
			return f("0230") === "2,30,0,0,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"but February 29 IS a valid month-day", `(function(){ ` + hm + `
			return bad("0229") ? 1 : 0 })()`, value.Number(1)},

		// (2) SEPARATORS ARE ALL-OR-NOTHING.
		{"a mixed separator is rejected", `(function(){ ` + hm + `
			return bad("0000:00") && bad("00:0000") ? 1 : 0 })()`, value.Number(1)},

		// (4) THE OFFSET is matched, not trimmed, and its hour is 00-23.
		{"a basic-format time with a short offset", `(function(){ ` + hm + `
			return f("152330-08") === "15,23,30,0,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"a basic-format time with a fraction and offset", `(function(){ ` + hm + `
			return f("152330.1-0800") === "15,23,30,100,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"a sub-minute offset is allowed on the time itself", `(function(){ ` + hm + `
			return f("12:34:56.987654321-02:30:00.000000000[America/St_Johns]") === "12,34,56,987,654,321" ? 1 : 0 })()`,
			value.Number(1)},
		{"an inconsistent offset separator is rejected", `(function(){ ` + hm + `
			return bad("00:00:00+00:0000") && bad("00:00:00+0000:00") ? 1 : 0 })()`, value.Number(1)},

		// A date part is still parsed AS a date (so its own semantics apply), and Z is still refused.
		{"a date-time string yields its time", `(function(){ ` + hm + `
			return f("1976-11-18T15:23:30.12-02:00") === "15,23,30,120,0,0" ? 1 : 0 })()`, value.Number(1)},
		{"a space-separated date-time works too", `(function(){ ` + hm + `
			return f("1976-11-18 12:34:56.987654321") === "12,34,56,987,654,321" ? 1 : 0 })()`, value.Number(1)},
		{"an invalid date in a date-time is rejected", `(function(){ ` + hm + `
			return bad("-000000-01-01T00:00") ? 1 : 0 })()`, value.Number(1)},
		{"a UTC designator is not a PlainTime", `(function(){ ` + hm + `
			return bad("00:00Z") && bad("1976-11-18T00:00Z") ? 1 : 0 })()`, value.Number(1)},
		{"a date-only string has no time", `(function(){ ` + hm + `
			return bad("2022-09-15") ? 1 : 0 })()`, value.Number(1)},
		{"a date with an offset but no time is rejected", `(function(){ ` + hm + `
			return bad("2022-09-15+00:00") ? 1 : 0 })()`, value.Number(1)},

		// Annotations: any calendar is IGNORED for a time, but its syntax is still checked.
		{"an unknown calendar annotation is ignored", `(function(){ ` + hm + `
			return f("12:34:56.987654321[u-ca=unknown]") === "12,34,56,987,654,321" ? 1 : 0 })()`, value.Number(1)},
		{"a zone annotation is accepted", `(function(){ ` + hm + `
			return f("T12:34:56.987654321[!Africa/Abidjan]") === "12,34,56,987,654,321" ? 1 : 0 })()`, value.Number(1)},
		{"more than 9 decimals is rejected", `(function(){ ` + hm + `
			return bad("00:00:00.1234567891") ? 1 : 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

// An RFC 9557 AnnotationKey's LEADING character is `LowercaseAlpha | _`; an unrecognized annotation is
// ignored, so "[_foo-bar0=…]" must parse.
func TestTemporalAnnotationKey(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"an underscore-leading annotation key is valid", `(function(){
			return Temporal.Instant.from("1970-01-01T00:00Z[foo=bar][_foo-bar0=Ignore-This-999999999999]")
				.epochNanoseconds === 0n ? 1 : 0 })()`, value.Number(1)},
		{"an underscore key on a PlainDate too", `(function(){
			return Temporal.PlainDate.from("1976-11-18[_foo-bar0=x]").toString() === "1976-11-18" ? 1 : 0 })()`,
			value.Number(1)},
		{"a capitalized key is still rejected", `(function(){
			try { Temporal.Instant.from("1970-01-01T00:00Z[FOO=bar]") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"a digit-leading key is still rejected", `(function(){
			try { Temporal.Instant.from("1970-01-01T00:00Z[0foo=bar]") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

// The grammar's `Hour ::: 0 Digit | 1 Digit | 20 | 21 | 22 | 23` bounds a UTC offset's hour, and a
// TimeZoneIdentifier that begins with a sign must be a TimeZoneUTCOffsetName (hours and minutes only),
// validated even where the zone is not used.
func TestTemporalOffsetAndZoneAnnotationRange(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// An offset's hour is 00-23.
		{"an offset hour of 24 is rejected", `(function(){
			try { Temporal.Instant.from("2020-01-01T00:00-24:00") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"…on a PlainTime too", `(function(){
			try { Temporal.PlainTime.from("00:00+24:00") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"23:59 is still a valid offset", `(function(){
			return Temporal.Instant.from("1970-01-01T23:59+23:59").epochNanoseconds === 0n ? 1 : 0 })()`,
			value.Number(1)},

		// A SIGN-LEADING zone annotation must be a minute-precision offset name.
		{"a sub-minute zone annotation is rejected", `(function(){
			try { Temporal.Instant.from("2021-08-19T17:30-07:00:01[-07:00:01]") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"…in basic format too", `(function(){
			try { Temporal.Instant.from("2021-08-19T17:30-07:00:00.5[-070000.5]") }
			catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"a minute-precision zone annotation is fine", `(function(){
			return Temporal.Instant.from("1970-01-01T00:00Z[!-02:30]").epochNanoseconds === 0n ? 1 : 0 })()`,
			value.Number(1)},
		{"a sub-minute OFFSET (not annotation) is still exact", `(function(){
			return Temporal.Instant.from("1970-01-01T00:19:32.37+00:19:32.37").epochNanoseconds === 0n ? 1 : 0 })()`,
			value.Number(1)},
		{"an IANA zone annotation is untouched", `(function(){
			return Temporal.Instant.from("1970-01-01T00:00Z[Asia/Kolkata]").epochNanoseconds === 0n ? 1 : 0 })()`,
			value.Number(1)},
	}
	runTierCases(t, cases)
}
