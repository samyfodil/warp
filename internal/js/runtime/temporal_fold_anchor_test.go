package runtime

import "testing"

// TestZonedReferenceKeepsItsOwnInstant pins AddZonedDateTime step 1: a duration with a ZERO date part
// is added to the reference INSTANT, never to a re-disambiguation of its wall clock. Inside a fall-back
// fold `compatible` answers with the EARLIER occurrence, so a reference pinned to the SECOND 01:00 must
// not move: +1 day from it is 24 hours, -1 day is 25.
func TestZonedReferenceKeepsItsOwnInstant(t *testing.T) {
	const second1AM = `Temporal.ZonedDateTime.from("2025-11-02T01:00:00-08:00[America/Vancouver]")`
	runR4(t, []r4Case{
		// These four read the SPAN directly: anchoring at the re-disambiguated wall clock swaps the two day
		// lengths, which the ratio-based cases below cannot see.
		{"totalling +1 day from the second 01:00 gives 24 hours",
			`String(Temporal.Duration.from({days:1}).total({unit:"hours", relativeTo: ` + second1AM + `}));`,
			"24"},
		{"totalling -1 day from the second 01:00 gives 25 hours",
			`String(Temporal.Duration.from({days:-1}).total({unit:"hours", relativeTo: ` + second1AM + `}));`,
			"-25"},
		{"12 hours is exactly half of the 24-hour forward day",
			`Temporal.Duration.from({hours:12}).round({largestUnit:"days", smallestUnit:"days",
			   roundingMode:"halfExpand", relativeTo: ` + second1AM + `}).toString();`,
			"P1D"},
		{"but under half of the 25-hour backward day",
			`Temporal.Duration.from({hours:-12}).round({largestUnit:"days", smallestUnit:"days",
			   roundingMode:"halfExpand", relativeTo: ` + second1AM + `}).toString();`,
			"PT0S"},
		{"+1 day from the second 01:00 spans 24 hours",
			`Temporal.Duration.from({hours:11, minutes:30}).round({largestUnit:"days", smallestUnit:"days",
			   roundingMode:"halfExpand", relativeTo: ` + second1AM + `}).toString();`,
			"PT0S"},
		{"-1 day from the second 01:00 spans 25 hours",
			`Temporal.Duration.from({hours:-12, minutes:-30}).round({largestUnit:"days", smallestUnit:"days",
			   roundingMode:"halfExpand", relativeTo: ` + second1AM + `}).toString();`,
			"-P1D"},
		{"a negative span whose WALL clock runs forwards",
			`Temporal.Duration.from({minutes:-59}).round({smallestUnit:"days",
			   relativeTo:"2025-11-02T01:00:00-08:00[America/Vancouver]"}).toString();`,
			"PT0S"},
		{"the same span, expanding",
			`Temporal.Duration.from({minutes:-59}).round({smallestUnit:"days", roundingMode:"expand",
			   relativeTo:"2025-11-02T01:00:00-08:00[America/Vancouver]"}).toString();`,
			"-P1D"},
		{"a positive span whose WALL clock runs backwards",
			`Temporal.Duration.from({minutes:59}).round({smallestUnit:"days",
			   relativeTo:"2025-11-02T01:01:00-07:00[America/Vancouver]"}).toString();`,
			"PT0S"},
		{"the same span, expanding",
			`Temporal.Duration.from({minutes:59}).round({smallestUnit:"days", roundingMode:"expand",
			   relativeTo:"2025-11-02T01:01:00-07:00[America/Vancouver]"}).toString();`,
			"P1D"},
	})
}

// TestRoundAtNanosecondPrecisionSkipsTheNudge pins Difference…WithRounding step 3/4: with an increment
// of 1 and smallestUnit nanosecond the DIFFERENCE is returned without entering RoundRelativeDuration,
// whose nudge would ask the zone for the next day's boundary, which a reference on the last
// representable instant lacks.
func TestRoundAtNanosecondPrecisionSkipsTheNudge(t *testing.T) {
	runR4(t, []r4Case{
		{"the maximum instant as a zoned relativeTo",
			`new Temporal.Duration(0).round({largestUnit:"years",
			   relativeTo:"+275760-09-12T23:59:60+00:00[UTC]"}).toString();`,
			"PT0S"},
		{"the minimum instant as a zoned relativeTo",
			`new Temporal.Duration(0).round({largestUnit:"years",
			   relativeTo:"-271821-04-20T00:00+00:00[UTC]"}).toString();`,
			"PT0S"},
		{"the same, from a property bag",
			`new Temporal.Duration(0).round({largestUnit:"years",
			   relativeTo:{year:275760, month:9, day:12, hour:23, minute:59, second:60, timeZone:"UTC"}}).toString();`,
			"PT0S"},
		{"an actual nanosecond rounding still balances to largestUnit",
			`Temporal.Duration.from({days:40}).round({largestUnit:"months",
			   relativeTo: new Temporal.ZonedDateTime(0n,"UTC")}).toString();`,
			"P1M9D"},
		// A TIME largestUnit takes DifferenceZonedDateTimeWithRounding step 1 — a pure instant
		// difference — and must NOT take the step 3 shortcut, or the authored fields come back unmeasured.
		{"a time largestUnit measures the real span of an irregular day",
			`new Temporal.Duration(0,0,0,1).round({largestUnit:"hours",
			   relativeTo: new Temporal.ZonedDateTime(972806400000000000n, "America/Vancouver")}).toString();`,
			"PT25H"},
		{"and of a shortened one",
			`new Temporal.Duration(0,0,0,1).round({largestUnit:"hours",
			   relativeTo: Temporal.PlainDateTime.from("2000-04-01T02:30").toZonedDateTime("America/Vancouver")}).toString();`,
			"PT24H"},
		{"negatively too",
			`new Temporal.Duration(0,0,0,-1).round({largestUnit:"hours",
			   relativeTo: Temporal.PlainDateTime.from("2000-10-30T01:00").toZonedDateTime("America/Vancouver")}).toString();`,
			"-PT25H"},
	})
}

// TestZonedDifferenceIsAZonedDifference pins that ZonedDateTime.until/since takes its remainder as an
// EXACT INSTANT difference from the intermediate, not the wall clock: across a fold 01:00-08:00 is 59
// minutes AFTER 01:01-07:00 on 2025-11-02 in America/Vancouver, so the answer is -59 minutes.
//
// The day-correction search seeds from the wall-clock time-of-day difference (needed for the
// skipped-hour and range-limit cases) and rejects a sign-inconsistent candidate (needed for the fold).
func TestZonedDifferenceIsAZonedDifference(t *testing.T) {
	runR4(t, []r4Case{
		{"a fold: the wall clock runs forwards while the instants run backwards",
			`Temporal.ZonedDateTime.from("2025-11-02T01:00:00-08:00[America/Vancouver]")
			   .until("2025-11-02T01:01:00-07:00[America/Vancouver]",
			     {largestUnit:"year", smallestUnit:"nanosecond"}).toString();`,
			"-PT59M"},
		{"and symmetrically",
			`Temporal.ZonedDateTime.from("2025-11-02T01:01:00-07:00[America/Vancouver]")
			   .until("2025-11-02T01:00:00-08:00[America/Vancouver]",
			     {largestUnit:"year", smallestUnit:"nanosecond"}).toString();`,
			"PT59M"},
		{"a skipped hour at the endpoint picks the smaller of two durations, not a whole month",
			`new Temporal.ZonedDateTime(957258000000000000n, "America/Vancouver")
			   .until(new Temporal.ZonedDateTime(954669600000000000n, "America/Vancouver"),
			     {largestUnit:"months"}).toString();`,
			"-P29DT23H"},
		{"an endpoint at the maximum instant still resolves",
			`var max = new Temporal.ZonedDateTime(8640000000000000000000n, "UTC");
			 var inst = new Temporal.PlainDateTime(1970,1,1,1,1,1,1,1,1).toZonedDateTime("UTC");
			 String(max.until(inst, {largestUnit:"seconds"}).toString() ===
			        inst.until(max, {largestUnit:"seconds"}).negated().toString());`,
			"true"},
		{"and at the minimum",
			`var min = new Temporal.ZonedDateTime(-8640000000000000000000n, "UTC");
			 var inst = new Temporal.PlainDateTime(1970,9,1,15,47,32).toZonedDateTime("UTC");
			 String(min.until(inst, {largestUnit:"seconds"}).toString() ===
			        inst.until(min, {largestUnit:"seconds"}).negated().toString());`,
			"true"},
		{"a spring-forward day still balances into P1DT1H",
			`Temporal.ZonedDateTime.from("2000-04-02T01:00:00-08:00[America/Vancouver]")
			   .until(Temporal.ZonedDateTime.from("2000-04-03T02:00:00-07:00[America/Vancouver]"),
			     {largestUnit:"days"}).toString();`,
			"P1DT1H"},
		{"and an ordinary span is untouched",
			`Temporal.ZonedDateTime.from("2024-01-01T00:00[America/New_York]")
			   .until(Temporal.ZonedDateTime.from("2025-03-15T06:30[America/New_York]"),
			     {largestUnit:"years"}).toString();`,
			"P1Y2M14DT6H30M"},
	})
}
