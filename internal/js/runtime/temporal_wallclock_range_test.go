package runtime

import "testing"

// TestWallClockDaysRangeForOffsetOption pins CheckISODaysRange, reached from InterpretISODateTimeOffset
// step 6 — the `option` branch only. An explicit numeric offset under offset:"prefer"/"reject" has to
// read the local date-time as if it were UTC to enumerate the zone's candidates, so THAT date must be
// representable; offset:"use", a Z designator and offset:"ignore" never do, so the same string is legal
// for them. Both spellings name the very same (valid) minimum instant.
func TestWallClockDaysRangeForOffsetOption(t *testing.T) {
	runR4(t, []r4Case{
		{"offset use accepts a wall clock one day past the limit",
			`Temporal.ZonedDateTime.from("-271821-04-19T23:00-01:00[-01:00]", {offset:"use"}).epochNanoseconds.toString();`,
			"-8640000000000000000000"},
		{"offset ignore accepts it too",
			`Temporal.ZonedDateTime.from("-271821-04-19T23:00-01:00[-01:00]", {offset:"ignore"}).epochNanoseconds.toString();`,
			"-8640000000000000000000"},
		{"offset reject refuses it",
			`Temporal.ZonedDateTime.from("-271821-04-19T23:00-01:00[-01:00]", {offset:"reject"});`,
			"throws:RangeError"},
		{"offset prefer refuses it",
			`Temporal.ZonedDateTime.from("-271821-04-19T23:00-01:00[-01:00]", {offset:"prefer"});`,
			"throws:RangeError"},
		{"a relativeTo string uses offset reject",
			`Temporal.Duration.compare(new Temporal.Duration(0,0,0,0,0,5), new Temporal.Duration(),
			   {relativeTo:"-271821-04-19T00:01-23:59[-23:59]"});`,
			"throws:RangeError"},
		{"the in-range spelling of the same instant is still accepted",
			`Temporal.Duration.compare(new Temporal.Duration(0,0,0,0,0,5), new Temporal.Duration(),
			   {relativeTo:"-271821-04-20T00:00Z[UTC]"}).toString();`,
			"1"},
		{"the maximum wall clock is exactly in range",
			`Temporal.ZonedDateTime.from("+275760-09-13T23:59+23:59[+23:59]", {offset:"reject"}).epochNanoseconds.toString();`,
			"8640000000000000000000"},
	})
}
