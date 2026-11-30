package runtime

import "testing"

// TestDateGetTimezoneOffsetIsWholeMinutes: getTimezoneOffset() reports a WHOLE number of minutes in
// every zone and at every instant, including the pre-standard-time LMT era where the host zone's
// offset is a whole number of seconds that is not a whole number of minutes.
//
// 21.4.4.7 is (t - LocalTime(t)) / msPerMinute and LocalTZA is in MILLISECONDS, so America/Chicago's LMT
// of -05:50:36 gives a raw quotient of 350.6. Both oracles report 350 (V8 truncates via integer
// division); math.Trunc makes it agree with TimeZoneString, which prints "GMT-0550" for that instant.
//
// Every `want` is what node 23.11 and bun 1.3.13 both produce under that TZ, except the Africa/Accra
// row — that zone's LMT is the only sub-minute offset in the IANA database, and Go's tzdata puts it at
// -00:00:52 where node's newer one has linked Accra to Africa/Abidjan (-00:16:08); the row therefore
// pins the two properties that do not depend on the database vintage, integrality and the SIGN of the
// zero, because a westward sub-minute offset is the only way truncation could have produced -0.
func TestDateGetTimezoneOffsetIsWholeMinutes(t *testing.T) {
	const (
		// Three LMT-era instants: the 1850 the toString rows use, and two raw time values.
		srcLMT = `var f=function(t){var o=new Date(t).getTimezoneOffset(); return o+":"+Number.isInteger(o)};
			[f(Date.UTC(1850,0,1)), f(-3e12), f(-4e12)].join("|")`
		// The whole point of the fix: the number and the printed offset name the same shift.
		srcAgree = `var d=new Date(Date.UTC(1850,0,1)); var s=d.toString();
			[d.getTimezoneOffset(), s.slice(s.indexOf("GMT"), s.indexOf("GMT")+8)].join("|")`
		// NEGATIVE half: a modern instant is already a whole number of minutes and must not move.
		srcModern = `[new Date(Date.UTC(2024,0,15)).getTimezoneOffset(),
			new Date(Date.UTC(2024,6,15)).getTimezoneOffset()].join("|")`
	)
	for _, z := range []struct{ zone, lmt, agree, modern string }{
		{"America/Chicago", "350:true|350:true|350:true", "350|GMT-0550", "360|300"},
		{"Pacific/Apia", "-753:true|-753:true|-753:true", "-753|GMT+1233", "-780|-780"},
		{"Australia/Lord_Howe", "-636:true|-636:true|-636:true", "-636|GMT+1036", "-660|-630"},
		{"Asia/Kathmandu", "-341:true|-341:true|-341:true", "-341|GMT+0541", "-345|-345"},
		{"Pacific/Kiritimati", "629:true|629:true|629:true", "629|GMT-1029", "-840|-840"},
		{"UTC", "0:true|0:true|0:true", "0|GMT+0000", "0|0"},
	} {
		withZone(t, z.zone, func() {
			for _, c := range []struct{ name, src, want string }{
				{"lmt_era_is_integral", srcLMT, z.lmt},
				{"offset_agrees_with_toString", srcAgree, z.agree},
				{"modern_offset_unchanged", srcModern, z.modern},
			} {
				if got := evalStr(t, c.src); got != c.want {
					t.Errorf("%s/%s: got %q, want %q", z.zone, c.name, got, c.want)
				}
			}
		})
	}
	withZone(t, "Africa/Accra", func() {
		const src = `var o=new Date(Date.UTC(1850,0,1)).getTimezoneOffset();
			[Number.isInteger(o), Object.is(o,-0)].join("|")`
		if got := evalStr(t, src); got != "true|false" {
			t.Errorf("Africa/Accra/sub_minute_offset_has_no_negative_zero: got %q, want %q", got, "true|false")
		}
	})
}
