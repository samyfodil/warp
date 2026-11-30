package runtime

import "testing"

// TestDurationRoundZonedRenormalizes pins Duration.prototype.round step 26: a ZONED relativeTo is
// re-differenced (AddZonedDateTime then DifferenceZonedDateTimeWithRounding), exactly as a plain
// relativeTo is under step 27. Rounding the AUTHORED fields instead leaves 40 days as P40D where the
// calendar re-expresses them as P1M9D.
func TestDurationRoundZonedRenormalizes(t *testing.T) {
	runR4(t, []r4Case{
		{"40 days at largestUnit months, zoned",
			`Temporal.Duration.from({days:40}).round(
			   {relativeTo: new Temporal.ZonedDateTime(0n,"UTC"), largestUnit:"months", smallestUnit:"days"}).toString();`,
			"P1M9D"},
		{"the plain reference agrees",
			`Temporal.Duration.from({days:40}).round(
			   {relativeTo: Temporal.PlainDate.from("1970-01-01"), largestUnit:"months", smallestUnit:"days"}).toString();`,
			"P1M9D"},
		{"an exact multiple of the larger unit does not gain a spurious remainder",
			`new Temporal.Duration(0,0,0,31).round({smallestUnit:"days", largestUnit:"months", roundingMode:"ceil",
			   relativeTo: Temporal.ZonedDateTime.from("2012-01-01T12:00:00+00:00[UTC]")}).toString();`,
			"P1M"},
		{"negative, weeks from a zoned reference",
			`new Temporal.Duration(0,0,0,-7).round({smallestUnit:"days", largestUnit:"weeks", roundingMode:"floor",
			   relativeTo: Temporal.ZonedDateTime.from("2012-01-01T12:00:00+00:00[UTC]")}).toString();`,
			"-P1W"},
		{"a DST day still round-trips: the remainder is an INSTANT difference, not a wall-clock one",
			`Temporal.Duration.from({hours:23, minutes:45}).round({largestUnit:"day", smallestUnit:"hour",
			   roundingMode:"halfExpand",
			   relativeTo: Temporal.ZonedDateTime.from("2024-03-10T00:00:00[America/New_York]")}).toString();`,
			"P1DT1H"},
	})
}
