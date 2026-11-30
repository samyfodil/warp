package runtime

import "testing"

// TestDurationCompareZonedAndRange pins Temporal.Duration.compare steps 12-14. Step 12 keys on a zoned
// reference plus a DATE-category largest unit — `day` included — so a bare {days:1} is measured as a
// real zoned span whose endpoint must be representable. Steps 13/14 resolve calendar units through
// CalendarDateAdd (which range-checks) and then range-check the flattened time duration.
func TestDurationCompareZonedAndRange(t *testing.T) {
	runR4(t, []r4Case{
		{"one day past the maximum instant is a RangeError, not a comparison",
			`Temporal.Duration.compare(new Temporal.Duration(0,0,0,1), new Temporal.Duration(),
			   {relativeTo: new Temporal.ZonedDateTime(8640000000000000000000n, "UTC")});`,
			"throws:RangeError"},
		{"and symmetrically as the second argument",
			`Temporal.Duration.compare(new Temporal.Duration(), new Temporal.Duration(0,0,0,1),
			   {relativeTo: new Temporal.ZonedDateTime(8640000000000000000000n, "UTC")});`,
			"throws:RangeError"},
		{"weeks plus days beyond the maximum time duration",
			`Temporal.Duration.compare(new Temporal.Duration(0,0,1,Math.trunc(Math.pow(2,53)/86400)),
			   new Temporal.Duration(), {relativeTo: new Temporal.PlainDate(2000,1,1)});`,
			"throws:RangeError"},
		{"a year's days added to the maximum seconds overflows",
			`Temporal.Duration.compare(Temporal.Duration.from({years:1, seconds: Math.pow(2,53)-1}),
			   Temporal.Duration.from({years:2}), {relativeTo: new Temporal.PlainDate(2000,1,1)});`,
			"throws:RangeError"},
		{"an ordinary zoned day comparison still works",
			`Temporal.Duration.compare(new Temporal.Duration(0,0,0,1), new Temporal.Duration(0,0,0,0,23),
			   {relativeTo: new Temporal.ZonedDateTime(0n, "UTC")}).toString();`,
			"1"},
		{"a DST-shortened day is shorter than 24 hours",
			`Temporal.Duration.compare(new Temporal.Duration(0,0,0,1), new Temporal.Duration(0,0,0,0,24),
			   {relativeTo: Temporal.ZonedDateTime.from("2024-03-10T00:00[America/New_York]")}).toString();`,
			"-1"},
	})
}
