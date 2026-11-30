package runtime

import (
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
)

// testHost is the host evalStr's VMs run on: nil (hostos.None(), local time UTC) except inside
// withZone.
var testHost *hostos.Host

// withZone runs f with $TZ set to id on the real host: each VM made in f reads its local zone from the
// host's environment (VM.localZone), once. Nothing in this package calls t.Parallel(), so the setting
// is never observed by another test.
func withZone(t *testing.T, id string, f func()) {
	t.Helper()
	if _, err := time.LoadLocation(id); err != nil {
		t.Skipf("time zone %s unavailable on this host: %v", id, err)
	}
	t.Setenv("TZ", id)
	testHost = hostos.Real()
	defer func() { testHost = nil }()
	f()
}

// TestDateLocalTimeIsTheHostZone: LocalTZA comes from the host zone, so the whole local family —
// getTimezoneOffset, every get*/set* without UTC in its name, the component constructor, toString,
// and an offsetless date-TIME string — reads and writes that zone's wall clock, DST included.
//
// Every `want` is what node 23.11 and bun 1.3.13 both produce under that TZ. America/Chicago is the
// DST case, Asia/Kolkata pins a half-hour offset, and the utc_* rows are the NEGATIVE half: under TZ=UTC
// every local method must equal its UTC twin exactly.
func TestDateLocalTimeIsTheHostZone(t *testing.T) {
	const (
		srcRepro = `var d = new Date(Date.UTC(2020, 0, 1, 0, 0, 0));
			[new Date(0).getTimezoneOffset(), d.getFullYear(), d.getMonth(), d.getDate(), d.getHours()].join("|")`
		srcCtor = `[new Date(2020,0,1).getTime(), new Date(2020,6,1).getTime(), Date.UTC(2020,0,1),
			new Date(2020,0,1,12,30,45,123).getTime()].join("|")`
		srcGetters = `var d=new Date(Date.UTC(2020,6,4,3,20,5,7));
			[d.getFullYear(),d.getMonth(),d.getDate(),d.getDay(),d.getHours(),d.getMinutes(),d.getSeconds(),
			 d.getMilliseconds(),d.getTimezoneOffset(),
			 d.getUTCFullYear(),d.getUTCMonth(),d.getUTCDate(),d.getUTCDay(),d.getUTCHours()].join("|")`
		srcSetters = `var a=new Date(Date.UTC(2020,0,15,12,0,0)); a.setHours(0); var r1=a.getTime();
			var b=new Date(Date.UTC(2020,0,15,12,0,0)); b.setUTCHours(0); var r2=b.getTime();
			var c=new Date(Date.UTC(2020,0,15,12,0,0)); c.setFullYear(2021); var r3=c.getTime();
			var e=new Date(Date.UTC(2020,0,15,12,0,0)); e.setMonth(6); var r4=e.getTime();
			var f=new Date(Date.UTC(2020,0,15,12,0,0)); f.setDate(1); var r5=f.getTime();
			[r1,r2,r3,r4,r5].join("|")`
		// 2020-03-08 02:30 local does not exist in Chicago (02:00 CST jumps to 03:00 CDT) and
		// 2020-11-01 01:30 happens twice; the two boundary readings either side must not move.
		srcDST = `[new Date(2020,2,8,2,30).getTime(), new Date(2020,10,1,1,30).getTime(),
			new Date(2020,2,8,1,59).getTime(), new Date(2020,2,8,3,0).getTime()].join("|")`
		srcStrings = `[new Date(0).toString(), new Date(Date.UTC(2020,6,4,12,0,0)).toDateString(),
			new Date(Date.UTC(2020,6,4,12,0,0)).toTimeString(), new Date(0).toUTCString(),
			new Date(0).toISOString()].join("|")`
		// test262 built-ins/Date/parse/without-utc-offset.js in one line: offsetless DATE-ONLY is
		// UTC, offsetless DATE-TIME is local, and an explicit Z is neither.
		srcParse = `[Date.parse("1970-01-01T00:00:00"), Date.parse("1970-01-01"),
			Date.parse("2020-07-04T12:00:00"), Date.parse("2020-07-04T12:00:00Z")].join("|")`
		srcAnnexB = `var d=new Date(Date.UTC(2020,0,15,12,0,0)); var y=d.getYear(); d.setYear(99);
			[y,d.getTime(),d.getFullYear()].join("|")`
	)
	for _, z := range []struct {
		zone                                                       string
		repro, ctor, getters, setters, dst, strings, parse, annexB string
	}{
		{"America/Chicago",
			"360|2019|11|31|18",
			"1577858400000|1593579600000|1577836800000|1577903445123",
			"2020|6|3|5|22|20|5|7|300|2020|6|4|6|3",
			"1579068000000|1579046400000|1610712000000|1594810800000|1577880000000",
			"1583656200000|1604212200000|1583654340000|1583654400000",
			"Wed Dec 31 1969 18:00:00 GMT-0600 (Central Standard Time)|Sat Jul 04 2020|" +
				"07:00:00 GMT-0500 (Central Daylight Time)|Thu, 01 Jan 1970 00:00:00 GMT|1970-01-01T00:00:00.000Z",
			"21600000|0|1593882000000|1593864000000",
			"120|916401600000|1999"},
		{"Asia/Kolkata",
			"-330|2020|0|1|5",
			"1577817000000|1593541800000|1577836800000|1577862045123",
			"2020|6|4|6|8|50|5|7|-330|2020|6|4|6|3",
			"1579028400000|1579046400000|1610712000000|1594814400000|1577880000000",
			"1583614800000|1604174400000|1583612940000|1583616600000",
			"Thu Jan 01 1970 05:30:00 GMT+0530 (India Standard Time)|Sat Jul 04 2020|" +
				"17:30:00 GMT+0530 (India Standard Time)|Thu, 01 Jan 1970 00:00:00 GMT|1970-01-01T00:00:00.000Z",
			"-19800000|0|1593844200000|1593864000000",
			"120|916401600000|1999"},
		{"UTC", // NEGATIVE: local must collapse onto UTC exactly
			"0|2020|0|1|0",
			"1577836800000|1593561600000|1577836800000|1577881845123",
			"2020|6|4|6|3|20|5|7|0|2020|6|4|6|3",
			"1579046400000|1579046400000|1610712000000|1594814400000|1577880000000",
			"1583634600000|1604194200000|1583632740000|1583636400000",
			"Thu Jan 01 1970 00:00:00 GMT+0000 (Coordinated Universal Time)|Sat Jul 04 2020|" +
				"12:00:00 GMT+0000 (Coordinated Universal Time)|Thu, 01 Jan 1970 00:00:00 GMT|1970-01-01T00:00:00.000Z",
			"0|0|1593864000000|1593864000000",
			"120|916401600000|1999"},
	} {
		withZone(t, z.zone, func() {
			for _, c := range []struct{ name, src, want string }{
				{"repro", srcRepro, z.repro},
				{"component_ctor_is_local", srcCtor, z.ctor},
				{"local_vs_utc_getters", srcGetters, z.getters},
				{"local_vs_utc_setters", srcSetters, z.setters},
				{"dst_gap_and_repeat", srcDST, z.dst},
				{"to_string_family", srcStrings, z.strings},
				{"offsetless_parse", srcParse, z.parse},
				{"annexb_get_set_year", srcAnnexB, z.annexB},
			} {
				if got := evalStr(t, c.src); got != c.want {
					t.Errorf("%s/%s: got %q, want %q", z.zone, c.name, got, c.want)
				}
			}
		})
	}
}
