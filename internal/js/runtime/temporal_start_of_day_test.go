package runtime

import "testing"

// TestStartOfDayIsNotDisambiguatedMidnight pins GetStartOfDay: the first instant of a local calendar
// day, which is NOT "midnight, disambiguated". America/Toronto sprang forward from 1919-03-30T23:30 to
// 1919-03-31T00:30, so 1919-03-31 begins at 00:30 (earlier than the 01:00 `compatible` gives) and the
// day before is 23.5 hours long. Every start-of-day entry point must agree: a date-only string,
// startOfDay(), withPlainTime() with no argument, PlainDate.toZonedDateTime() with no time, hoursInDay,
// and the day bracket that round({smallestUnit:"day"}) measures against.
func TestStartOfDayIsNotDisambiguatedMidnight(t *testing.T) {
	const startOfDay = `"1919-03-31T00:30:00-04:00[America/Toronto]"`
	runR4(t, []r4Case{
		{"a date-only string resolves to the start of the day",
			`Temporal.ZonedDateTime.from("1919-03-31[America/Toronto]").toString();`,
			"1919-03-31T00:30:00-04:00[America/Toronto]"},
		{"which is 30 minutes before the disambiguated midnight",
			`Temporal.ZonedDateTime.from("1919-03-31[America/Toronto]")
			   .until(Temporal.ZonedDateTime.from("1919-03-31T00[America/Toronto]")).toString();`,
			"PT30M"},
		{"a property bag has no start-of-day magic — its missing fields are zero",
			`String(Temporal.ZonedDateTime.from("1919-03-31T00[America/Toronto]").epochNanoseconds ===
			   Temporal.ZonedDateTime.from({year:1919, month:3, day:31, timeZone:"America/Toronto"}).epochNanoseconds);`,
			"true"},
		{"startOfDay()",
			`Temporal.ZonedDateTime.from("1919-03-31T12:00[America/Toronto]").startOfDay().toString();`,
			"1919-03-31T00:30:00-04:00[America/Toronto]"},
		{"withPlainTime() with no argument",
			`Temporal.ZonedDateTime.from("1919-03-31T12:00[America/Toronto]").withPlainTime().toString();`,
			"1919-03-31T00:30:00-04:00[America/Toronto]"},
		{"but an explicit PlainTime 00:00 is disambiguated, not start-of-day",
			`Temporal.ZonedDateTime.from("1919-03-31T12:00[America/Toronto]")
			   .withPlainTime(Temporal.PlainTime.from("00:00")).toString();`,
			"1919-03-31T01:00:00-04:00[America/Toronto]"},
		{"PlainDate.toZonedDateTime() with no time",
			`Temporal.PlainDate.from("1919-03-31").toZonedDateTime("America/Toronto").toString();`,
			"1919-03-31T00:30:00-04:00[America/Toronto]"},
		{"hoursInDay measures the real 23.5-hour day",
			`String(Temporal.ZonedDateTime.from({year:1919, month:3, day:30, timeZone:"America/Toronto"}).hoursInDay);`,
			"23.5"},
		{"round to day brackets the 23.5-hour day, so 11:45 is exactly half",
			`Temporal.ZonedDateTime.from({year:1919, month:3, day:30, hour:11, minute:45,
			   timeZone:"America/Toronto"}).round({smallestUnit:"day"}).toPlainDateTime().toString();`,
			"1919-03-31T00:30:00"},
		{"and halfTrunc takes the other side of that same halfway point",
			`Temporal.ZonedDateTime.from({year:1919, month:3, day:30, hour:11, minute:45,
			   timeZone:"America/Toronto"}).round({smallestUnit:"day", roundingMode:"halfTrunc"})
			   .toPlainDateTime().toString();`,
			"1919-03-30T00:00:00"},
		{"an ordinary day is unaffected",
			`Temporal.ZonedDateTime.from("2024-06-15[America/Toronto]").toString();`,
			"2024-06-15T00:00:00-04:00[America/Toronto]"},
	})
}
