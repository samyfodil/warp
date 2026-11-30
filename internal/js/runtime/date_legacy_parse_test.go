package runtime

import "testing"

// TestDateParseLegacyFormats covers the implementation-defined half of Date.parse (21.4.3.2: "the
// function may fall back to any implementation-specific heuristics or implementation-specific date
// formats"). There is no spec to check against, so every `want` below is the value node 23.11 and
// bun 1.3.13 BOTH return under TZ=America/Chicago — the two engines agree on every shape here, which
// is what makes them an oracle at all.
//
// The zone_is_local rows are the load-bearing NEGATIVE half: a legacy string with NO offset anywhere
// is a LOCAL wall clock, not UTC, and every row here is checked under two zones to prove the results
// actually move with the zone rather than being baked in.
func TestDateParseLegacyFormats(t *testing.T) {
	withZone(t, "America/Chicago", func() {
		for _, c := range []struct{ name, src, want string }{
			{"sql_style",
				`''+Date.parse("2020-01-01 00:00:00")+'|'+Date.parse("2020-01-01 00:00")`,
				"1577858400000|1577858400000"},
			{"lowercase_iso",
				`''+Date.parse("2020-01-01t00:00:00z")+'|'+Date.parse("2020-01-01T00:00:00z")+'|'+
				 Date.parse("2020-01-01Z")`,
				"1577836800000|1577836800000|1577836800000"},
			{"fraction_digits", // any length; the first three digits are the milliseconds
				`''+Date.parse("2020-01-01T00:00:00.1Z")+'|'+Date.parse("2020-01-01T00:00:00.12Z")+'|'+
				 Date.parse("2020-01-01T00:00:00.1234Z")+'|'+Date.parse("2020-01-01T00:00:00.123456Z")`,
				"1577836800100|1577836800120|1577836800123|1577836800123"},
			// Whitespace makes the ISO prefix pass bail on its first token, so these go through the
			// legacy loop and are LOCAL — the bare "2020-01-01" a line above is UTC. Both oracles
			// draw the line in exactly that place.
			{"surrounding_whitespace",
				`''+Date.parse(" 2020-01-01")+'|'+Date.parse("2020-01-01\n")+'|'+Date.parse("\n2020-01-01")`,
				"1577858400000|1577858400000|1577858400000"},
			{"month_names",
				`''+Date.parse("Jan 1, 2020 UTC")+'|'+Date.parse("January 1, 2020 UTC")+'|'+
				 Date.parse("1 Jan 2020 UTC")+'|'+Date.parse("Jan 2 2020")`,
				"1577836800000|1577836800000|1577836800000|1577944800000"},
			{"slash_and_loose_dates", // Y/M/D vs M/D/Y is decided by whether the first field can be a day
				`''+Date.parse("2020/01/02")+'|'+Date.parse("01/02/2020")+'|'+Date.parse("2020-1-1")`,
				"1577944800000|1577944800000|1577858400000"},
			{"day_rolls_over", // MakeDay is not asked whether February has 30 days
				`''+Date.parse("Feb 30 2020")`, "1583042400000"},
			{"leading_garbage_word", // decoration is allowed BEFORE the first number
				`''+Date.parse("Xyz Jan 01 2020")+'|'+Date.parse("Wed Jan 01 2020")`,
				"1577858400000|1577858400000"},
			{"hhmm_offset",
				`''+Date.parse("2020-01-01T00:00:00+0000")+'|'+Date.parse("1 Jan 2020 00:00:00 GMT+0530")`,
				"1577836800000|1577817000000"},
			{"named_zone_offset", // the name sets the zone, the sign after it adjusts it
				`''+Date.parse("Jan 1 2020 GMT-8")+'|'+Date.parse("Jan 1 2020 GMT-0600")+'|'+
				 Date.parse("Jan 1 2020 EST")+'|'+Date.parse("Jan 1 2020 PDT")`,
				"1577865600000|1577858400000|1577854800000|1577862000000"},
			{"am_pm",
				`''+Date.parse("2020-01-01 12:30 PM")+'|'+Date.parse("2020-01-01 12:30 AM")+'|'+
				 Date.parse("2020-01-01 1:30 pm")`,
				"1577903400000|1577860200000|1577907000000"},
			{"two_digit_year_folds", // 0..49 → 20xx, 50..99 → 19xx — legacy only, never for an ISO date
				`''+Date.parse("Dec 25 49")+'|'+Date.parse("Dec 25 50")+'|'+
				 Date.parse("Wed Jan 01 20 00:00:00 GMT+0000")`,
				"2524024800000|-600199200000|1577836800000"},
			{"expanded_and_signed_years",
				`''+Date.parse("20200-01-01")+'|'+Date.parse("+2020-01-01")`,
				"575283276000000|1577858400000"},
			{"round_trip_own_output", // 21.4.3.2's round-trip requirement, at the extremes
				`var out=[]; var ts=[0, 8.64e15, 1577836800000, 1583656200000];
				 for (var i=0;i<ts.length;i++){ var d=new Date(ts[i]);
				   out.push((Date.parse(d.toString())===ts[i])+","+(Date.parse(d.toUTCString())===ts[i])+","+
				            (Date.parse(d.toISOString())===ts[i])); }
				 out.join("|")`,
				"true,true,true|true,true,true|true,true,true|true,true,true"},

			// NEGATIVE: nonsense must still be NaN.
			{"garbage_is_nan",
				`''+Date.parse("")+'|'+Date.parse("x")+'|'+Date.parse("2020-13-01")+'|'+
				 Date.parse("Jan 32 2020")+'|'+Date.parse("2020 Jan 2 xyz")+'|'+Date.parse("Mon Mon")+'|'+
				 Date.parse("1:2:3:4")+'|'+Date.parse("Jan 1 2020 GMT-")+'|'+Date.parse("Jan 1 2020 EST-5")`,
				"NaN|NaN|NaN|NaN|NaN|NaN|NaN|NaN|NaN"},
			{"iso_path_still_owns_its_strings", // the strict parser runs first and its rules are unchanged
				`''+Date.parse("2020-01-01T00:00:00+99:00")+'|'+Date.parse("-000000-03-31T00:45Z")+'|'+
				 Date.parse("+275760-09-13T00:00:00.001Z")+'|'+Date.parse("2020-01-01T24:00:00Z")`,
				"NaN|NaN|NaN|1577923200000"},
		} {
			if got := evalStr(t, c.src); got != c.want {
				t.Errorf("Chicago/%s: got %q, want %q", c.name, got, c.want)
			}
		}
	})

	// A legacy string carrying no offset is a LOCAL wall clock. Same sources, two zones, different
	// answers — which is the part a UTC-only implementation cannot fake.
	const srcLocal = `''+Date.parse("2020-01-01 00:00:00")+'|'+Date.parse("Jan 2 2020")+'|'+
		Date.parse("2020/01/02")+'|'+Date.parse("2020-01-01 12:30 PM")`
	const srcOffset = `''+Date.parse("Jan 1, 2020 UTC")+'|'+Date.parse("2020-01-01T00:00:00+0000")+'|'+
		Date.parse("Jan 1 2020 GMT-0600")`
	for _, z := range []struct{ zone, local, offset string }{
		{"America/Chicago", "1577858400000|1577944800000|1577944800000|1577903400000",
			"1577836800000|1577836800000|1577858400000"},
		{"Asia/Kolkata", "1577817000000|1577903400000|1577903400000|1577862000000",
			"1577836800000|1577836800000|1577858400000"},
		{"UTC", "1577836800000|1577923200000|1577923200000|1577881800000",
			"1577836800000|1577836800000|1577858400000"},
	} {
		withZone(t, z.zone, func() {
			if got := evalStr(t, srcLocal); got != z.local {
				t.Errorf("%s/zone_is_local: got %q, want %q", z.zone, got, z.local)
			}
			if got := evalStr(t, srcOffset); got != z.offset {
				t.Errorf("%s/explicit_offset_wins: got %q, want %q", z.zone, got, z.offset)
			}
		})
	}
}
