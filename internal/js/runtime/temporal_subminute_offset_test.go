package runtime

import "testing"

// TestSubMinuteOffsetMatchMinutes pins InterpretISODateTimeOffset's match-minutes behaviour: an ISO
// string offset written with only hours and minutes may name a zone whose true offset carries seconds.
// Africa/Monrovia ran at -00:44:30 until 1972. A string that DOES spell out its seconds is matched
// exactly, and a property bag is never fuzzy-matched at all.
func TestSubMinuteOffsetMatchMinutes(t *testing.T) {
	runR4(t, []r4Case{
		{"the rounded HH:MM offset is accepted",
			`Temporal.ZonedDateTime.from("1970-01-01T12:00-00:45[Africa/Monrovia]").epochNanoseconds.toString();`,
			"45870000000000"},
		{"and the wall time is preserved, not shifted",
			`Temporal.ZonedDateTime.from("1970-01-01T12:00-00:45[Africa/Monrovia]").toPlainDateTime().toString();`,
			"1970-01-01T12:00:00"},
		{"the exact sub-minute offset is accepted too",
			`Temporal.ZonedDateTime.from("1970-01-01T12:00-00:44:30[Africa/Monrovia]").epochNanoseconds.toString();`,
			"45870000000000"},
		{"a spelled-out :SS that rounds to the same minute is NOT fuzzy-matched",
			`Temporal.ZonedDateTime.from("1970-01-01T12-00:45:00[Africa/Monrovia]", {offset:"reject"});`,
			"throws:RangeError"},
		{"a wrong :SS is refused",
			`Temporal.ZonedDateTime.from("1970-01-01T12-00:44:40[Africa/Monrovia]", {offset:"reject"});`,
			"throws:RangeError"},
		{"offset use takes the string offset verbatim",
			`Temporal.ZonedDateTime.from("1970-01-01T12:00-00:45[Africa/Monrovia]", {offset:"use"}).epochNanoseconds.toString();`,
			"45900000000000"},
		{"a property bag is never fuzzy-matched",
			`Temporal.ZonedDateTime.from({year:1970,month:1,day:1,hour:12,offset:"-00:45",
			   timeZone:"Africa/Monrovia"}, {offset:"reject"});`,
			"throws:RangeError"},
		{"Pacific/Niue: -11:20 matches the -11:19:40 candidate",
			`Temporal.ZonedDateTime.from("1952-10-15T23:59:59-11:20[Pacific/Niue]").epochNanoseconds.toString();`,
			"-543069621000000000"},
		{"Pacific/Niue: -11:20:00 is its own exact candidate",
			`Temporal.ZonedDateTime.from("1952-10-15T23:59:59-11:20:00[Pacific/Niue]").epochNanoseconds.toString();`,
			"-543069601000000000"},
		{"Pacific/Niue: a wrong :SS is refused",
			`Temporal.ZonedDateTime.from("1952-10-15T23:59:59-11:19:50[Pacific/Niue]");`,
			"throws:RangeError"},
	})
}
