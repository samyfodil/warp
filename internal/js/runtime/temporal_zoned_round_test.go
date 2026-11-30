package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestZonedTimeNudgeDST pins the DST-exact zoned-time rounding (spec NudgeToZonedTime). 2024-03-10 in
// America/New_York is a 23-hour day (spring forward 02:00→03:00), so a duration of 23h45m of ELAPSED
// time is 45 minutes into the NEXT zoned day — the flat 24h path would wrongly report it as still day 0.
//
// The wall clock and the elapsed time are NOT interchangeable here, and the first two cases below are
// the pair that separates them. Reaching the wall clock 23:45 on that day takes only 22h45m, 15 minutes
// SHORT of the 23-hour day, so `until` answers P1D (22h45m lands exactly on the day boundary,
// NudgeToZonedTime's beyondDaySpan is zero). Authoring a 23h45m DURATION is 45 minutes past the
// boundary and answers P1DT1H.
func TestZonedTimeNudgeDST(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{
			"until measures ELAPSED time: the wall clock 23:45 is 22h45m into a 23h day",
			`var a = Temporal.ZonedDateTime.from("2024-03-10T00:00:00[America/New_York]");
			 var b = Temporal.ZonedDateTime.from("2024-03-10T23:45:00[America/New_York]");
			 a.until(b, {largestUnit: "day", smallestUnit: "hour", roundingMode: "halfExpand"}).toString();`,
			"P1D",
		},
		{
			"but an authored 23h45m duration really is 45 minutes past that day boundary",
			`var rel = Temporal.ZonedDateTime.from("2024-03-10T00:00:00[America/New_York]");
			 Temporal.Duration.from({hours: 23, minutes: 45}).round(
			   {largestUnit: "day", smallestUnit: "hour", roundingMode: "halfExpand", relativeTo: rel}).toString();`,
			"P1DT1H",
		},
		{
			"total hours of one calendar day across the transition is 23, not 24",
			`var rel = Temporal.ZonedDateTime.from("2024-03-10T00:00:00[America/New_York]");
			 String(Temporal.Duration.from({days: 1}).total({unit: "hour", relativeTo: rel}));`,
			"23",
		},
		{
			"fall-back day is 25 hours",
			`var rel = Temporal.ZonedDateTime.from("2024-11-03T00:00:00[America/New_York]");
			 String(Temporal.Duration.from({days: 1}).total({unit: "hour", relativeTo: rel}));`,
			"25",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<22, 1<<18)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if s := v.toString(got); s != tc.want {
				t.Fatalf("got %q, want %q", s, tc.want)
			}
		})
	}
}
