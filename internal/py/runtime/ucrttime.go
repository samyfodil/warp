package runtime

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/samyfodil/warp/hostos"
)

// The time functions of the C runtime CPython is built with on Windows (the UCRT), which a program
// on a Windows host sees through the time module: _tzset's zone state, localtime_s, gmtime_s and
// mktime with their limits, and strftime in the C locale.

const (
	// ucrtMaxTime is _MAX__TIME64_T, 3001-01-19 07:59:59 UTC: the last time localtime and mktime
	// take; gmtime takes from _MIN_LOCAL_TIME before the epoch to _MAX_LOCAL_TIME past it.
	ucrtMaxTime  = 32536799999
	ucrtMinLocal = -12 * 3600
	ucrtMaxLocal = 14 * 3600
)

// ucrtZone is the C runtime's zone state: _timezone (seconds west of UTC), _daylight, _dstbias
// and _tzname, set from TZ where the environment has it, else from the system's settings.
type ucrtZone struct {
	timezone, dstbias int64
	daylight          bool
	names             [2]string
	// sys is the system's settings the zone was set from, whose dates decide daylight saving
	// time; nil where TZ set it, or the system said nothing, and the United States' rules do.
	sys *hostos.TimeZoneInformation
	// system are the system's names for the zone, which time.tzname shows whatever TZ says.
	system [2]string
}

// ucrt is the C runtime's zone, set when the program first asks for local time.
func (r *Runtime) ucrt() *ucrtZone {
	if r.ucrtTZ == nil {
		r.ucrtTZ = r.ucrtTzset()
	}
	return r.ucrtTZ
}

// ucrtTzset is _tzset: the zone of TZ where it is set and not empty, else the system's; where the
// system does not say, the C runtime's initial zone, the United States' Pacific time.
func (r *Runtime) ucrtTzset() *ucrtZone {
	z := &ucrtZone{timezone: 8 * 3600, dstbias: -3600, daylight: true, names: [2]string{"PST", "PDT"}}
	var sys *hostos.TimeZoneInformation
	if ti, ok := hostCap[hostos.TimeZoneInfo](r); ok {
		if s, err := ti.TimeZoneInformation(); err == nil {
			sys = &s
			z.system = [2]string{s.StandardName, s.DaylightName}
		}
	}
	if tz, _ := r.hostOS().LookupEnv("TZ"); tz != "" {
		z.fromTZ(tz)
	} else if sys != nil {
		z.fromSystem(sys)
	}
	return z
}

// fromTZ is tzset_from_environment: a three-character name, an offset of hours, minutes and
// seconds west of UTC in a C long, and a daylight saving time name if anything follows.
func (z *ucrtZone) fromTZ(tz string) {
	z.names[0] = firstRunes(tz, 3)
	p := ""
	if n := len(z.names[0]); len(tz) > n {
		p = tz[n:]
	}
	neg := strings.HasPrefix(p, "-")
	if neg {
		p = p[1:]
	}
	skipDigits := func(plus bool) {
		for p != "" && (p[0] >= '0' && p[0] <= '9' || plus && p[0] == '+') {
			p = p[1:]
		}
	}
	off := int32(cAtol(p) * 3600)
	skipDigits(true)
	if strings.HasPrefix(p, ":") {
		p = p[1:]
		off += int32(cAtol(p) * 60)
		skipDigits(false)
		if strings.HasPrefix(p, ":") {
			p = p[1:]
			off += cAtol(p)
			skipDigits(false)
		}
	}
	if neg {
		off = -off
	}
	z.timezone = int64(off)
	z.daylight = p != ""
	z.names[1] = ""
	if z.daylight {
		z.names[1] = firstRunes(p, 3)
	}
}

// fromSystem is tzset_from_system: the bias of standard time, and daylight saving time where the
// system has a date and a bias for it.
func (z *ucrtZone) fromSystem(s *hostos.TimeZoneInformation) {
	z.sys = s
	z.timezone = int64(s.Bias) * 60
	if s.StandardDate.Month != 0 {
		z.timezone += int64(s.StandardBias) * 60
	}
	z.daylight = s.DaylightDate.Month != 0 && s.DaylightBias != 0
	z.dstbias = 0
	if z.daylight {
		z.dstbias = int64(s.DaylightBias-s.StandardBias) * 60
	}
	z.names = [2]string{s.StandardName, s.DaylightName}
}

func firstRunes(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

// cAtol is the C runtime's atol: blanks, a sign and digits, saturating at a 32-bit long's limits.
func cAtol(s string) int32 {
	s = strings.TrimLeft(s, " \t\n\v\f\r")
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	var n int64
	for ; s != "" && s[0] >= '0' && s[0] <= '9'; s = s[1:] {
		n = min(n*10+int64(s[0]-'0'), math.MaxInt32+1)
	}
	if neg {
		return int32(max(-n, math.MinInt32))
	}
	return int32(min(n, math.MaxInt32))
}

// ucrtTm is a C struct tm: the year in full, the month from 1, the day of the year from 0, the
// weekday from Sunday 0.
type ucrtTm struct {
	year, mon, mday, hour, min, sec, wday, yday int
	isdst                                       bool
}

func ucrtFields(t int64) ucrtTm {
	u := time.Unix(t, 0).UTC()
	return ucrtTm{u.Year(), int(u.Month()), u.Day(), u.Hour(), u.Minute(), u.Second(), int(u.Weekday()), u.YearDay() - 1, false}
}

// gmtime is _gmtime64_s: EINVAL outside its range. Its weekday counts whole days from the epoch's
// Thursday, truncated, so a time before the epoch is a Thursday.
func ucrtGmtime(t int64) (ucrtTm, bool) {
	if t < ucrtMinLocal || t > ucrtMaxTime+ucrtMaxLocal {
		return ucrtTm{}, false
	}
	b := ucrtFields(t)
	b.wday = int((t/86400 + 4) % 7)
	return b, true
}

// localtime is _localtime64_s. Within three days of its limits it adjusts gmtime's fields by the
// offset, testing daylight saving time on the UTC ones.
func (z *ucrtZone) localtime(t int64) (ucrtTm, bool) {
	if t < 0 || t > ucrtMaxTime {
		return ucrtTm{}, false
	}
	if t > 3*86400 && t < ucrtMaxTime-3*86400 {
		lt := t - z.timezone
		b, ok := ucrtGmtime(lt)
		if !ok {
			return ucrtTm{}, false
		}
		if z.daylight && z.isindst(b) {
			if b, ok = ucrtGmtime(lt - z.dstbias); !ok {
				return ucrtTm{}, false
			}
			b.isdst = true
		}
		return b, true
	}
	off := z.timezone
	dst := z.daylight && z.isindst(ucrtFields(t))
	if dst {
		off += z.dstbias
	}
	b := ucrtFields(t - off)
	b.isdst = dst
	return b, true
}

// mktime is _mktime64 over a tm whose year is within a year of the C runtime's range before and
// after its month is brought into a year: false where the time is not one localtime takes.
func (z *ucrtZone) mktime(year, mon, mday, hour, min, sec, isdst int) (int64, bool) {
	y, m := int64(year)-1900, int64(mon)-1
	inRange := func() bool { return y >= 69 && y <= 1102 }
	if !inRange() {
		return 0, false
	}
	if m < 0 || m > 11 {
		y += m / 12
		if m %= 12; m < 0 {
			m += 12
			y--
		}
		if !inRange() {
			return 0, false
		}
	}
	t := time.Date(int(y)+1900, time.Month(m+1), 1, 0, 0, 0, 0, time.UTC).Unix() + (int64(mday)-1)*86400 +
		int64(hour)*3600 + int64(min)*60 + int64(sec) + z.timezone
	b, ok := z.localtime(t)
	if !ok {
		return 0, false
	}
	if isdst > 0 || isdst < 0 && b.isdst {
		t += z.dstbias
		if _, ok := z.localtime(t); !ok {
			return 0, false
		}
	}
	return t, true
}

// dstDate is cvtdate's transition: a day of the year from 0 and a millisecond of that day.
type dstDate struct{ yd, ms int }

// isindst is _isindst over a standard local time: the system's transition dates, or the United
// States' rules (the first Sunday of April to the last of October before 2007, the second of
// March to the first of November since), the end read in daylight saving time.
func (z *ucrtZone) isindst(b ucrtTm) bool {
	if !z.daylight {
		return false
	}
	var start, end dstDate
	if z.sys != nil {
		start = cvtdate(b.year, z.sys.DaylightDate, 0)
		end = cvtdate(b.year, z.sys.StandardDate, z.dstbias)
	} else {
		sm, sw, em, ew := 4, 1, 10, 5
		if b.year >= 2007 {
			sm, sw, em, ew = 3, 2, 11, 1
		}
		start = cvtdate(b.year, hostos.SystemTime{Month: uint16(sm), Day: uint16(sw), Hour: 2}, 0)
		end = cvtdate(b.year, hostos.SystemTime{Month: uint16(em), Day: uint16(ew), Hour: 2}, z.dstbias)
	}
	if start.yd < end.yd {
		if b.yday < start.yd || b.yday > end.yd {
			return false
		}
		if b.yday > start.yd && b.yday < end.yd {
			return true
		}
	} else {
		if b.yday < end.yd || b.yday > start.yd {
			return true
		}
		if b.yday > end.yd && b.yday < start.yd {
			return false
		}
	}
	ms := 1000 * (b.sec + 60*b.min + 3600*b.hour)
	if b.yday == start.yd {
		return ms >= start.ms
	}
	return ms < end.ms
}

// ucrtDays are, by leap year, the day of the year (from 0) each month ends on, from the month
// before January.
var ucrtDays = [2][13]int{
	{-1, 30, 58, 89, 119, 150, 180, 211, 242, 272, 303, 333, 364},
	{-1, 30, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334, 365},
}

// cvtdate is the day and time in year of a transition: the Day'th DayOfWeek of Month (5 the
// last) where Year is 0, else Day of Month. An end, given in daylight saving time, moves by bias
// to standard time.
func cvtdate(year int, d hostos.SystemTime, bias int64) dstDate {
	leap := year%4 == 0 && year%100 != 0 || year%400 == 0
	days := &ucrtDays[boolInt(leap)]
	month := min(max(int(d.Month), 1), 12)
	var yd int
	if d.Year == 0 {
		yd = 1 + days[month-1]
		dow := int(time.Date(year, 1, 1+yd, 0, 0, 0, 0, time.UTC).Weekday())
		week, want := int(d.Day), int(d.DayOfWeek)
		if dow <= want {
			yd += want - dow + (week-1)*7
		} else {
			yd += want - dow + week*7
		}
		if week == 5 && yd > days[month] {
			yd -= 7
		}
	} else {
		yd = days[month-1] + int(d.Day)
	}
	ms := 1000*(int(d.Second)+60*(int(d.Minute)+60*int(d.Hour))) + int(d.Milliseconds)
	if bias != 0 {
		ms += int(bias) * 1000
		switch {
		case ms < 0:
			ms += 86400 * 1000
			yd--
		case ms >= 86400*1000:
			ms -= 86400 * 1000
			yd++
		}
	}
	return dstDate{yd, ms}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ucrtStrftime is strftime in the C locale over a checked tm: false for a format it refuses
// (a conversion it lacks, a flag or width, a lone % at the end, a second past 60 a conversion
// shows). # drops numbers' leading zeros and makes %c and %x the long date; E and O do nothing.
func ucrtStrftime(format string, b tm, z *ucrtZone) (string, bool) {
	var out strings.Builder
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			out.WriteByte(format[i])
			continue
		}
		i++
		alt := i < len(format) && format[i] == '#'
		if alt {
			i++
		}
		if i < len(format) && (format[i] == 'E' || format[i] == 'O') {
			i++
		}
		if i >= len(format) || !ucrtConversion(&out, format[i], alt, b, z) {
			return "", false
		}
	}
	return out.String(), true
}

func ucrtConversion(out *strings.Builder, c byte, alt bool, b tm, z *ucrtZone) bool {
	num := func(n, width int) {
		if alt {
			out.WriteString(strconv.Itoa(n))
			return
		}
		out.WriteString(zpad(strconv.Itoa(n), width, '0'))
	}
	sub := func(convs string, alt bool) bool {
		for i := 0; i < len(convs); i++ {
			if convs[i] != '%' {
				out.WriteByte(convs[i])
			} else if i++; !ucrtConversion(out, convs[i], alt, b, z) {
				return false
			}
		}
		return true
	}
	longDate := func() {
		out.WriteString(cDays[b.wday] + ", " + cMonths[b.mon-1] + " " + zpad(strconv.Itoa(b.mday), 2, '0') + ", " +
			zpad(strconv.Itoa(b.year), 4, '0'))
	}
	hour12 := (b.hour+11)%12 + 1
	switch c {
	case 'a':
		out.WriteString(cDays[b.wday][:3])
	case 'A':
		out.WriteString(cDays[b.wday])
	case 'b', 'h':
		out.WriteString(cMonths[b.mon-1][:3])
	case 'B':
		out.WriteString(cMonths[b.mon-1])
	case 'c':
		if b.sec > 60 {
			return false
		}
		if alt {
			longDate()
			return sub(" %H:%M:%S", false)
		}
		return sub("%a %b %e %H:%M:%S %Y", false)
	case 'C':
		num(b.year/100, 2)
	case 'd':
		num(b.mday, 2)
	case 'D':
		return sub("%m/%d/%y", alt)
	case 'e':
		if alt {
			out.WriteString(strconv.Itoa(b.mday))
		} else {
			out.WriteString(zpad(strconv.Itoa(b.mday), 2, ' '))
		}
	case 'F':
		return sub("%Y-%m-%d", alt)
	case 'g':
		y, _ := isoWeek(b)
		out.WriteString(zpad(strconv.Itoa(y%100), 2, '0'))
	case 'G':
		y, _ := isoWeek(b)
		out.WriteString(zpad(strconv.Itoa(y), 4, '0'))
	case 'H':
		num(b.hour, 2)
	case 'I':
		num(hour12, 2)
	case 'j':
		num(b.yday, 3)
	case 'm':
		num(b.mon, 2)
	case 'M':
		num(b.min, 2)
	case 'n':
		out.WriteByte('\n')
	case 'p':
		if b.hour >= 12 {
			out.WriteString("PM")
		} else {
			out.WriteString("AM")
		}
	case 'r':
		if b.sec > 60 {
			return false
		}
		return sub("%I:%M:%S %p", alt)
	case 'R':
		return sub("%H:%M", alt)
	case 'S':
		if b.sec > 60 {
			return false
		}
		num(b.sec, 2)
	case 't':
		out.WriteByte('\t')
	case 'T':
		if b.sec > 60 {
			return false
		}
		return sub("%H:%M:%S", alt)
	case 'u':
		out.WriteString(strconv.Itoa((b.wday+6)%7 + 1))
	case 'U':
		num((b.yday-1+7-b.wday)/7, 2)
	case 'V':
		_, w := isoWeek(b)
		num(w, 2)
	case 'w':
		out.WriteString(strconv.Itoa(b.wday))
	case 'W':
		num((b.yday-1+7-(b.wday+6)%7)/7, 2)
	case 'x':
		if alt {
			longDate()
			return true
		}
		return sub("%m/%d/%y", false)
	case 'X':
		if b.sec > 60 {
			return false
		}
		return sub("%H:%M:%S", false)
	case 'y':
		num(b.year%100, 2)
	case 'Y':
		num(b.year, 4)
	case 'z':
		off := z.timezone
		if b.isdst != 0 {
			off += z.dstbias
		}
		sign := "+"
		if off = -off; off < 0 {
			sign, off = "-", -off
		}
		out.WriteString(sign + zpad(strconv.FormatInt(off/3600, 10), 2, '0') + zpad(strconv.FormatInt(off/60%60, 10), 2, '0'))
	case 'Z':
		out.WriteString(z.names[boolInt(b.isdst != 0)])
	case '%':
		out.WriteByte('%')
	default:
		return false
	}
	return true
}

// ucrtStructTm is a struct_time of the C runtime's local time at t, with time_localtime's zone
// (strftime's %Z) and offset (its own timegm, in a C int, less t).
func (r *Runtime) ucrtStructTm(b ucrtTm, t int64, local bool) tm {
	out := tm{year: b.year, mon: b.mon, mday: b.mday, hour: b.hour, min: b.min, sec: b.sec, wday: (b.wday + 6) % 7,
		yday: b.yday + 1, isdst: boolInt(b.isdst), zone: "UTC", hasZone: true}
	if local {
		z := r.ucrt()
		out.zone = z.names[out.isdst]
		wall := time.Date(b.year, time.Month(b.mon), b.mday, b.hour, b.min, b.sec, 0, time.UTC).Unix()
		out.gmtoff = int(int64(int32(wall)) - t)
	}
	return out
}
