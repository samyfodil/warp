package runtime

import (
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
)

// TestUCRTSystemZone holds the C runtime's local time over a system's time zone settings to the
// tz database's for zones whose rules have not changed in the years tested: north and south of
// the equator, a transition on the Nth and on the last Sunday of a month.
func TestUCRTSystemZone(t *testing.T) {
	for _, c := range []struct {
		zone string
		sys  hostos.TimeZoneInformation
	}{
		{"America/Chicago", hostos.TimeZoneInformation{Bias: 360, DaylightBias: -60,
			StandardName: "Central Standard Time", DaylightName: "Central Daylight Time",
			StandardDate: hostos.SystemTime{Month: 11, Day: 1, Hour: 2}, DaylightDate: hostos.SystemTime{Month: 3, Day: 2, Hour: 2}}},
		{"Europe/Berlin", hostos.TimeZoneInformation{Bias: -60, DaylightBias: -60,
			StandardName: "W. Europe Standard Time", DaylightName: "W. Europe Daylight Time",
			StandardDate: hostos.SystemTime{Month: 10, Day: 5, Hour: 3}, DaylightDate: hostos.SystemTime{Month: 3, Day: 5, Hour: 2}}},
		{"Australia/Sydney", hostos.TimeZoneInformation{Bias: -600, DaylightBias: -60,
			StandardName: "AUS Eastern Standard Time", DaylightName: "AUS Eastern Daylight Time",
			StandardDate: hostos.SystemTime{Month: 4, Day: 1, Hour: 3}, DaylightDate: hostos.SystemTime{Month: 10, Day: 1, Hour: 2}}},
	} {
		loc, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Skip(err)
		}
		z := &ucrtZone{}
		z.fromSystem(&c.sys)
		start := time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
		end := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
		for ts := start; ts < end; ts += 900 {
			b, ok := z.localtime(ts)
			want := time.Unix(ts, 0).In(loc)
			if !ok || b.year != want.Year() || b.mon != int(want.Month()) || b.mday != want.Day() || b.hour != want.Hour() ||
				b.min != want.Minute() || b.isdst != want.IsDST() || b.yday != want.YearDay()-1 || b.wday != int(want.Weekday()) {
				t.Fatalf("%s: localtime(%d) = %+v, %v; the tz database's is %v", c.zone, ts, b, ok, want)
			}
			if !b.isdst {
				continue
			}
			got, ok := z.mktime(b.year, b.mon, b.mday, b.hour, b.min, b.sec, 1)
			if !ok || got != ts {
				t.Fatalf("%s: mktime of %+v = %d, %v; want %d", c.zone, b, got, ok, ts)
			}
		}
	}
}
