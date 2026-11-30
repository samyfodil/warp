package runtime

import "testing"

// TestDateParseISOBounds pins the range rules of the Date Time String Format (21.4.1.32). DD is "01 to
// 31" and defined through MakeDay, which ROLLS OVER ("2021-02-30" is legal); HH runs 00 to 24, where 24
// names the next day; the UTC offset is range-checked ("+99:00" and "+00:99" are NaN).
//
// Every `want` is the value node 23.11 and bun 1.3.13 both produce under TZ=UTC. The out_of_range_still_*,
// year_zero, extremes and offset_in_range rows are the NEGATIVE half: a bad month/day, a "-000000"
// extended year, or a time value past ±8.64e15 must stay NaN.
func TestDateParseISOBounds(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"rollover_day",
			`''+Date.parse("2021-02-30")+'|'+Date.parse("2020-02-30")+'|'+Date.parse("2019-02-29")`,
			"1614643200000|1583020800000|1551398400000"},
		{"hour_24",
			`''+Date.parse("2020-01-01T24:00:00Z")+'|'+Date.parse("2020-01-01T24:00:00.000Z")+'|'+
			 Date.parse("2020-12-31T24:00:00Z")`,
			"1577923200000|1577923200000|1609459200000"},
		{"offset_out_of_range",
			`''+Date.parse("2020-01-01T00:00:00+99:00")+'|'+Date.parse("2020-01-01T00:00:00+00:99")+'|'+
			 Date.parse("2020-01-01T00:00:00+24:00")+'|'+Date.parse("2020-01-01T00:00:00-24:00")`,
			"NaN|NaN|NaN|NaN"},

		// NEGATIVE rows.
		{"offset_in_range", // the widest offsets, and the two spellings of zero
			`''+Date.parse("2020-01-01T00:00:00+23:59")+'|'+Date.parse("2020-01-01T00:00:00-23:59")+'|'+
			 Date.parse("2020-01-01T00:00:00+00:00")+'|'+Date.parse("2020-01-01T00:00:00-00:00")`,
			"1577750460000|1577923140000|1577836800000|1577836800000"},
		{"out_of_range_still_nan", // DD/MM/HH bounds the grammar really does impose
			`''+Date.parse("2020-01-32")+'|'+Date.parse("2020-01-00")+'|'+Date.parse("2020-13-01")+'|'+
			 Date.parse("2020-01-01T25:00:00Z")+'|'+Date.parse("2020-01-01T24:00:01Z")`,
			"NaN|NaN|NaN|NaN|NaN"},
		{"year_zero_sign", // test262 built-ins/Date/parse/year-zero.js: -000000 is not a year
			`''+Date.parse("-000000-03-31T00:45Z")+'|'+Date.parse("+000000-01-01T00:00:00Z")`,
			"NaN|-62167219200000"},
		{"time_value_extremes", // test262 built-ins/Date/parse/time-value-maximum-range.js
			`''+Date.parse("-271821-04-20T00:00:00.000Z")+'|'+Date.parse("+275760-09-13T00:00:00.000Z")+'|'+
			 Date.parse("-271821-04-19T23:59:59.999Z")+'|'+Date.parse("+275760-09-13T00:00:00.001Z")`,
			"-8640000000000000|8640000000000000|NaN|NaN"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
