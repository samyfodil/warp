package runtime

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The time module is docs/56 §7.66, CPython's Modules/timemodule.c over Go's clocks. Local time is
// the program's zone, which TZ in its environment names as glibc reads it (a zone file, else a
// POSIX rule string); without TZ it is the host's /etc/localtime. strftime is glibc's in the C
// locale. thread_time is the time the calling Python thread has held the GIL: Python threads are
// goroutines, which no OS thread clock follows.

// timeStart is the monotonic clocks' reference point.
var timeStart = time.Now()

func monotonicNow() time.Duration { return time.Since(timeStart) }

// tmFields are struct_time's sequence fields; tm_zone and tm_gmtoff follow, named only.
var tmFields = []string{"tm_year", "tm_mon", "tm_mday", "tm_hour", "tm_min", "tm_sec", "tm_wday", "tm_yday", "tm_isdst"}

func (r *Runtime) structTimeType() (Value, error) {
	return r.structSeqTypeEx("time", "struct_time", tmFields, []string{"tm_zone", "tm_gmtoff"})
}

// tm is a broken-down time as C's struct tm holds it, with Python's weekday (Monday 0) and
// one-based month and day of the year.
type tm struct {
	year, mon, mday, hour, min, sec, wday, yday, isdst int
	zone                                               string
	hasZone                                            bool
	gmtoff                                             int
}

func tmOf(t time.Time) tm {
	zone, off := t.Zone()
	dst := 0
	if t.IsDST() {
		dst = 1
	}
	return tm{t.Year(), int(t.Month()), t.Day(), t.Hour(), t.Minute(), t.Second(), int(t.Weekday()+6) % 7, t.YearDay(),
		dst, zone, true, off}
}

func (r *Runtime) structTime(b tm) (Value, error) {
	cls, err := r.structTimeType()
	if err != nil {
		return Value{}, err
	}
	zone, err := r.newStr(b.zone)
	if err != nil {
		return Value{}, err
	}
	r.hold(zone)
	return r.newStructSeq(cls, []Value{Int(int64(b.year)), Int(int64(b.mon)), Int(int64(b.mday)), Int(int64(b.hour)),
		Int(int64(b.min)), Int(int64(b.sec)), Int(int64(b.wday)), Int(int64(b.yday)), Int(int64(b.isdst)), zone, Int(int64(b.gmtoff))})
}

// timestampArg is a time function's optional seconds argument, floored as CPython's time_t
// conversion does; absent or None is now.
func (r *Runtime) timestampArg(args []Value) (time.Time, error) {
	if len(args) == 0 || args[0] == None {
		return time.Now(), nil
	}
	if isIntLike(r.unwrap(args[0])) {
		n := r.bigOf(r.unwrap(args[0]))
		if !n.IsInt64() || n.Int64() < -(1<<55) || n.Int64() > 1<<55 {
			return time.Time{}, raise("OverflowError", "timestamp out of range for platform time_t")
		}
		return time.Unix(n.Int64(), 0), nil
	}
	f, err := r.floatArg(args[0])
	if err != nil {
		return time.Time{}, err
	}
	if math.IsNaN(f) {
		return time.Time{}, raise("ValueError", "Invalid value NaN (not a number)")
	}
	f = math.Floor(f)
	if f < -(1<<55) || f > 1<<55 {
		return time.Time{}, raise("OverflowError", "timestamp out of range for platform time_t")
	}
	return time.Unix(int64(f), 0), nil
}

// tmArg is gettmarg: a struct_time or a tuple of nine integers, the struct_time's zone fields too
// where the platform's struct tm has them (Windows' has neither tm_zone nor tm_gmtoff).
func (r *Runtime) tmArg(v Value, fn string) (tm, error) {
	tup := r.unwrap(v)
	if tup.Kind != model.KTuple {
		return tm{}, raise("TypeError", "Tuple or struct_time argument required")
	}
	items := r.tupleItems(tup)
	if len(items) != 9 {
		return tm{}, raise("TypeError", "%s(): illegal time tuple argument", fn)
	}
	var f [9]int
	for i, it := range items {
		n, err := r.cIntArg(it)
		if err != nil {
			return tm{}, err
		}
		f[i] = n
	}
	b := tm{year: f[0], mon: f[1], mday: f[2], hour: f[3], min: f[4], sec: f[5], wday: f[6], yday: f[7], isdst: f[8]}
	if st, err := r.structTimeType(); err == nil && r.classOf(v) == st && r.platform() != "windows" {
		if z, err := r.getAttr(v, "tm_zone"); err == nil && z.Kind == value.KindString {
			b.zone, b.hasZone = r.m.ReadString(mem.Ref(z.Payload)), true
		}
		if o, err := r.getAttr(v, "tm_gmtoff"); err == nil && isIntLike(r.unwrap(o)) {
			n, ok := r.int64Of(r.unwrap(o))
			if !ok {
				return tm{}, raise("OverflowError", "Python int too large to convert to C long")
			}
			b.gmtoff = int(n)
		}
	}
	return b, nil
}

// cIntArg is PyArg_Parse's "i": a C long that fits a C int.
func (r *Runtime) cIntArg(v Value) (int, error) {
	n, err := r.clinicLong(v)
	if err != nil {
		return 0, err
	}
	if n > math.MaxInt32 {
		return 0, raise("OverflowError", "signed integer is greater than maximum")
	}
	if n < math.MinInt32 {
		return 0, raise("OverflowError", "signed integer is less than minimum")
	}
	return int(n), nil
}

// checkTm is checktm over gettmarg's conversion: zero month, day and day of the year mean the
// first, and a field a textual conversion indexes must be in range. Its weekday is C's (Sunday 0).
func checkTm(b *tm) error {
	b.wday = (b.wday + 1) % 7
	switch {
	case b.mon == 0:
		b.mon = 1
	case b.mon < 1 || b.mon > 12:
		return raise("ValueError", "month out of range")
	}
	switch {
	case b.mday == 0:
		b.mday = 1
	case b.mday < 0 || b.mday > 31:
		return raise("ValueError", "day of month out of range")
	}
	if b.hour < 0 || b.hour > 23 {
		return raise("ValueError", "hour out of range")
	}
	if b.min < 0 || b.min > 59 {
		return raise("ValueError", "minute out of range")
	}
	if b.sec < 0 || b.sec > 61 {
		return raise("ValueError", "seconds out of range")
	}
	if b.wday < 0 {
		return raise("ValueError", "day of week out of range")
	}
	switch {
	case b.yday == 0:
		b.yday = 1
	case b.yday < 0 || b.yday > 366:
		return raise("ValueError", "day of year out of range")
	}
	return nil
}

// localTm is the local time at t: on Windows the C runtime's, which refuses a time before the
// epoch or past its range with EINVAL.
func (r *Runtime) localTm(t time.Time) (tm, error) {
	if r.platform() != "windows" {
		return tmOf(t.In(r.zone())), nil
	}
	b, ok := r.ucrt().localtime(t.Unix())
	if !ok {
		return tm{}, r.einval()
	}
	return r.ucrtStructTm(b, t.Unix(), true), nil
}

// einval is the OSError a C library call that sets errno to EINVAL raises.
func (r *Runtime) einval() error {
	no, _ := r.errnoValue("EINVAL")
	return r.errnoErr(no)
}

// ucrtTimeStrftime is time_strftime's Windows half over a checked tm: %y before 1900 refused as
// its own check finds one (a % then y, or %#y), then the C runtime's strftime, which refuses a
// format it does not know.
func (r *Runtime) ucrtTimeStrftime(format string, b tm) (Value, error) {
	if b.year < 1900 {
		for i := strings.IndexByte(format, '%'); i >= 0; {
			if i+1 < len(format) && format[i+1] == '#' {
				i++
			}
			if i+1 >= len(format) {
				break
			}
			if format[i+1] == 'y' {
				return Value{}, raise("ValueError", "format %%y requires year >= 1900 on Windows")
			}
			next := strings.IndexByte(format[i+2:], '%')
			if next < 0 {
				break
			}
			i += 2 + next
		}
	}
	s, ok := ucrtStrftime(format, b, r.ucrt())
	if !ok {
		return Value{}, raise("ValueError", "Invalid format string")
	}
	// The buffer grows from 1024 bytes by doubling until the result fits or it is 256 times the
	// format's length, when an empty result is taken.
	size := 1024
	for size < 256*len(format) {
		size += size
	}
	if len(s) >= size {
		s = ""
	}
	return r.newStr(s)
}

// mktime is C's mktime in the program's zone: out-of-range fields normalize, and a known isdst
// says which side of a DST change the wall time is on.
func (r *Runtime) mktime(b tm) time.Time {
	loc := r.zone()
	t := time.Date(b.year, time.Month(b.mon), b.mday, b.hour, b.min, b.sec, 0, loc)
	if b.isdst < 0 {
		return t
	}
	_, off := t.Zone()
	if want := b.isdst > 0; want != t.IsDST() {
		// The wall time read with the other side's offset.
		other := r.tzInfo().stdOffset
		if want {
			other = r.tzInfo().dstOffset
		}
		t = t.Add(time.Duration(off-other) * time.Second)
	}
	return t
}

// zoneInfo is the module's timezone, altzone, daylight and tzname, as init_timezone derives them
// from two local times half a year apart.
type zoneInfo struct {
	timezone, altzone, daylight int
	names                       [2]string
	stdOffset, dstOffset        int
}

func (r *Runtime) tzInfo() zoneInfo {
	const year = (365*24 + 6) * 3600
	t := time.Now().Unix() / year * year
	janName, janOff := time.Unix(t, 0).In(r.zone()).Zone()
	julName, julOff := time.Unix(t+year/2, 0).In(r.zone()).Zone()
	jan, jul := -janOff, -julOff
	z := zoneInfo{timezone: jan, altzone: jul, names: [2]string{janName, julName}, stdOffset: janOff, dstOffset: julOff}
	if jan < jul {
		z = zoneInfo{timezone: jul, altzone: jan, names: [2]string{julName, janName}, stdOffset: julOff, dstOffset: janOff}
	}
	if jan != jul {
		z.daylight = 1
	}
	return z
}

func (r *Runtime) zone() *time.Location {
	if r.tz == nil {
		r.tz = r.hostOS().LocalZone()
	}
	return r.tz
}

// zoneConsts are the module's timezone, altzone, daylight and tzname, which tzset rewrites.
func (r *Runtime) zoneConsts() ([]moduleConst, error) {
	z := r.tzInfo()
	if r.platform() == "windows" {
		// init_timezone's Windows names are the system's, whatever TZ says; altzone is an hour
		// east of standard time.
		u := r.ucrt()
		z = zoneInfo{timezone: int(u.timezone), altzone: int(int32(u.timezone - 3600)), daylight: boolInt(u.daylight), names: u.system}
	}
	n0, err := r.newStr(z.names[0])
	if err != nil {
		return nil, err
	}
	r.hold(n0)
	n1, err := r.newStr(z.names[1])
	if err != nil {
		return nil, err
	}
	r.hold(n1)
	names, err := r.newTuple([]Value{n0, n1})
	if err != nil {
		return nil, err
	}
	r.hold(names)
	return []moduleConst{{"timezone", Int(int64(z.timezone))}, {"altzone", Int(int64(z.altzone))},
		{"daylight", Int(int64(z.daylight))}, {"tzname", names}}, nil
}

var cDays = [7]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
var cMonths = [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September",
	"October", "November", "December"}

// asctime is C's asctime over a checked tm (weekday Sunday 0).
func asctime(b tm) string {
	return cDays[b.wday][:3] + " " + cMonths[b.mon-1][:3] + zpad(strconv.Itoa(b.mday), 3, ' ') + " " +
		zpad(strconv.Itoa(b.hour), 2, '0') + ":" + zpad(strconv.Itoa(b.min), 2, '0') + ":" + zpad(strconv.Itoa(b.sec), 2, '0') +
		" " + strconv.Itoa(b.year)
}

func zpad(s string, width int, c byte) string {
	neg := strings.HasPrefix(s, "-") && c == '0'
	if neg {
		s = s[1:]
		width--
	}
	if len(s) < width {
		s = strings.Repeat(string(c), width-len(s)) + s
	}
	if neg {
		s = "-" + s
	}
	return s
}

// isoWeek is the ISO 8601 year and week of a checked tm.
func isoWeek(b tm) (int, int) {
	weeks := func(y int) int {
		p := func(x int) int { return ((x+x/4-x/100+x/400)%7 + 7) % 7 }
		if p(y) == 4 || p(y-1) == 3 {
			return 53
		}
		return 52
	}
	wday := (b.wday + 6) % 7
	w := (b.yday - (wday + 1) + 10) / 7
	if w < 1 {
		return b.year - 1, weeks(b.year - 1)
	}
	if w > weeks(b.year) {
		return b.year + 1, 1
	}
	return b.year, w
}

// strftime is glibc's strftime in the C locale over a checked tm: flags _ - 0 ^ #, a width, the
// E and O modifiers, and an unknown conversion copied as it is.
func (r *Runtime) strftime(format string, b tm, z zoneInfo) string {
	s, _ := r.strftimeIn(format, b, z, math.MaxInt)
	return s
}

// strftimeIn is C's wcsftime into a buffer of size characters: false when the result does not fit,
// as glibc's 0.
func (r *Runtime) strftimeIn(format string, b tm, z zoneInfo, size int) (string, bool) {
	var out strings.Builder
	over := false
	for i := 0; i < len(format); i++ {
		c := format[i]
		if c != '%' {
			out.WriteByte(c)
			continue
		}
		start := i
		i++
		padc, upper, swap := byte(0), false, false
	flags:
		for ; i < len(format); i++ {
			switch format[i] {
			case '_', '-', '0':
				padc = format[i]
			case '^':
				upper = true
			case '#':
				swap = true
			default:
				break flags
			}
		}
		width := -1
		for ; i < len(format) && format[i] >= '0' && format[i] <= '9'; i++ {
			if width < 0 {
				width = 0
			}
			// glibc saturates a width that overflows an int.
			width = min(width*10+int(format[i]-'0'), math.MaxInt32)
		}
		if i < len(format) && (format[i] == 'E' || format[i] == 'O') {
			i++
		}
		if i >= len(format) {
			out.WriteString(format[start:])
			break
		}
		num := func(n, digits int, defPad byte) {
			p := defPad
			if padc == '_' {
				p = ' '
			} else if padc == '0' {
				p = '0'
			}
			w := digits
			if width >= 0 {
				w = width
			}
			if padc == '-' {
				w = 1
			}
			if w >= size {
				over = true
				return
			}
			out.WriteString(zpad(strconv.Itoa(n), w, p))
		}
		str := func(s string, swapUpper bool) {
			if upper || swap && swapUpper {
				s = strings.ToUpper(s)
			} else if swap {
				s = strings.ToLower(s)
			}
			p := byte(' ')
			if padc == '0' {
				p = '0'
			}
			if width >= size {
				over = true
				return
			}
			if width > len(s) {
				s = strings.Repeat(string(p), width-len(s)) + s
			}
			out.WriteString(s)
		}
		hour12 := (b.hour+11)%12 + 1
		ampm := "AM"
		if b.hour >= 12 {
			ampm = "PM"
		}
		switch f := format[i]; f {
		case 'a':
			str(cDays[b.wday][:3], true)
		case 'A':
			str(cDays[b.wday], true)
		case 'b', 'h':
			str(cMonths[b.mon-1][:3], true)
		case 'B':
			str(cMonths[b.mon-1], true)
		case 'c':
			str(r.strftime("%a %b %e %H:%M:%S %Y", b, z), true)
		case 'C':
			y := b.year / 100
			if b.year < 0 && b.year%100 != 0 {
				y--
			}
			num(y, 1, '0')
		case 'd':
			num(b.mday, 2, '0')
		case 'D':
			str(r.strftime("%m/%d/%y", b, z), true)
		case 'e':
			num(b.mday, 2, ' ')
		case 'F':
			str(r.strftime("%Y-%m-%d", b, z), true)
		case 'G':
			y, _ := isoWeek(b)
			num(y, 1, '0')
		case 'g':
			y, _ := isoWeek(b)
			num((y%100+100)%100, 2, '0')
		case 'H':
			num(b.hour, 2, '0')
		case 'I':
			num(hour12, 2, '0')
		case 'j':
			num(b.yday, 3, '0')
		case 'k':
			num(b.hour, 2, ' ')
		case 'l':
			num(hour12, 2, ' ')
		case 'm':
			num(b.mon, 2, '0')
		case 'M':
			num(b.min, 2, '0')
		case 'n':
			str("\n", false)
		case 'p':
			if swap {
				str(strings.ToLower(ampm), false)
				break
			}
			str(ampm, false)
		case 'P':
			str(strings.ToLower(ampm), false)
		case 'r':
			str(r.strftime("%I:%M:%S %p", b, z), true)
		case 'R':
			str(r.strftime("%H:%M", b, z), true)
		case 's':
			num(int(r.mktime(tm{year: b.year, mon: b.mon, mday: b.mday, hour: b.hour, min: b.min, sec: b.sec, isdst: b.isdst}).Unix()), 1, '0')
		case 'S':
			num(b.sec, 2, '0')
		case 't':
			str("\t", false)
		case 'T':
			str(r.strftime("%H:%M:%S", b, z), true)
		case 'u':
			num((b.wday+6)%7+1, 1, '0')
		case 'U':
			num((b.yday-1+7-b.wday)/7, 2, '0')
		case 'V':
			_, w := isoWeek(b)
			num(w, 2, '0')
		case 'w':
			num(b.wday, 1, '0')
		case 'W':
			num((b.yday-1+7-(b.wday+6)%7)/7, 2, '0')
		case 'x':
			str(r.strftime("%m/%d/%y", b, z), true)
		case 'X':
			str(r.strftime("%H:%M:%S", b, z), true)
		case 'y':
			num((b.year%100+100)%100, 2, '0')
		case 'Y':
			num(b.year, 1, '0')
		case 'z':
			if b.isdst < 0 && !b.hasZone {
				break
			}
			off, sign := b.gmtoff, "+"
			if off < 0 {
				off, sign = -off, "-"
			}
			str(sign+zpad(strconv.Itoa(off/3600*100+off/60%60), 4, '0'), false)
		case 'Z':
			name := b.zone
			if !b.hasZone {
				switch {
				case b.isdst > 0:
					name = z.names[1]
				case b.isdst == 0:
					name = z.names[0]
				}
			}
			// glibc's # leaves a zone name's case alone.
			swap = false
			str(name, false)
		case '%':
			str("%", false)
		default:
			out.WriteString(format[start : i+1])
		}
		if over || out.Len() >= 4*min(size, math.MaxInt/4) {
			return "", false
		}
	}
	// wcsftime's size counts characters.
	if runeCount(out.String()) >= size {
		return "", false
	}
	return out.String(), true
}

// threadTime is how long thread t has held the GIL since the first read of a thread's time.
func (r *Runtime) threadTime(t *pyThread) time.Duration {
	if !r.cpuClock {
		r.cpuClock = true
		r.cur.since = time.Now()
	}
	d := t.cpu
	if t == r.cur {
		d += time.Since(t.since)
	}
	return d
}

// osClock reads one of the host's other clocks (hostos.Clocks); ENOSYS when it has none.
func (r *Runtime) osClock(id int64) (time.Duration, error) {
	c, ok := hostCap[hostos.Clocks](r)
	if !ok {
		return 0, syscall.ENOSYS
	}
	ts, err := c.ClockGettime(int(id))
	if err != nil {
		return 0, err
	}
	return time.Duration(ts.Sec)*time.Second + time.Duration(ts.Nsec), nil
}

// processCPUTime is the process's user and system CPU time, the user time alone for user; ENOSYS
// when the host has no clocks.
func (r *Runtime) processCPUTime(user bool) (time.Duration, error) {
	c, ok := hostCap[hostos.Clocks](r)
	if !ok {
		return 0, syscall.ENOSYS
	}
	u, s, err := c.CPUTime()
	if err != nil {
		return 0, err
	}
	if user {
		return u, nil
	}
	return u + s, nil
}

// clockNow reads clock id as clock_gettime does: EINVAL for a clock there is none of.
func (r *Runtime) clockNow(id int64) (time.Duration, error) {
	c := r.clocks()
	switch {
	case id == c.realtime:
		return time.Duration(time.Now().UnixNano()), nil
	case id == c.monotonic:
		return monotonicNow(), nil
	case id == c.processCPU:
		return r.processCPUTime(false)
	case id == c.threadCPU:
		return r.threadTime(r.cur), nil
	case r.platform() == "linux" && id < 0 && id&7 == 6:
		if t, ok := r.threads[int64(^(id >> 3))]; ok {
			return r.threadTime(t), nil
		}
		return 0, syscall.EINVAL
	}
	return r.osClock(id)
}

func fromNanos(d time.Duration) Value { return Float(float64(d) / 1e9) }

func (r *Runtime) nanosValue(d time.Duration) (Value, error) {
	return r.newBig(big.NewInt(int64(d)))
}

func lazyInit100() {
	clock := func(name string, read func(r *Runtime) (time.Duration, error)) {
		modFn("time", name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, 0, 0); err != nil {
				return Value{}, err
			}
			d, err := read(r)
			if err != nil {
				return Value{}, r.osErr(err)
			}
			return fromNanos(d), nil
		})
		modFn("time", name+"_ns", func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name+"_ns", args, 0, 0); err != nil {
				return Value{}, err
			}
			d, err := read(r)
			if err != nil {
				return Value{}, r.osErr(err)
			}
			return r.nanosValue(d)
		})
	}
	clock("time", func(r *Runtime) (time.Duration, error) {
		if c, ok := hostCap[hostos.WinClocks](r); ok {
			return time.Duration(c.SystemTime()), nil
		}
		return time.Duration(time.Now().UnixNano()), nil
	})
	clock("monotonic", func(r *Runtime) (time.Duration, error) {
		if c, ok := hostCap[hostos.WinClocks](r); ok {
			return time.Duration(c.TickCount()) * time.Millisecond, nil
		}
		return monotonicNow(), nil
	})
	clock("perf_counter", func(r *Runtime) (time.Duration, error) {
		if c, ok := hostCap[hostos.WinClocks](r); ok {
			ticks, perSecond := c.PerformanceCounter()
			// _PyTime_MulDiv: ticks * 1e9 / perSecond without overflowing.
			return time.Duration(ticks/perSecond*int64(time.Second) + ticks%perSecond*int64(time.Second)/perSecond), nil
		}
		return monotonicNow(), nil
	})
	clock("process_time", func(r *Runtime) (time.Duration, error) { return r.processCPUTime(false) })
	clock("thread_time", func(r *Runtime) (time.Duration, error) { return r.threadTime(r.cur), nil })

	modFn("time", "sleep", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("sleep", args, 1, 1); err != nil {
			return Value{}, err
		}
		v := r.unwrap(args[0])
		if !isIntLike(v) && v.Kind != model.KFloat {
			if _, ok := r.special(args[0], "__float__"); !ok {
				if _, ok := r.special(args[0], "__index__"); !ok {
					return Value{}, raise("TypeError", "'%s' object cannot be interpreted as an integer", r.typeName(args[0]))
				}
			}
		}
		s, err := r.floatArg(args[0])
		if err != nil {
			return Value{}, err
		}
		if math.IsNaN(s) {
			return Value{}, raise("ValueError", "Invalid value NaN (not a number)")
		}
		if s < 0 {
			return Value{}, raise("ValueError", "sleep length must be non-negative")
		}
		if s > float64(math.MaxInt64)/1e9 {
			return Value{}, raise("OverflowError", "sleep length is too large")
		}
		// Other threads run meanwhile; an interrupt ends the sleep (docs/56 §7.46).
		_, err = r.block(nil, time.Now().Add(time.Duration(s*float64(time.Second))))
		return None, err
	})
	modFn("time", "gmtime", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("gmtime", args, 0, 1); err != nil {
			return Value{}, err
		}
		t, err := r.timestampArg(args)
		if err != nil {
			return Value{}, err
		}
		if r.platform() == "windows" {
			b, ok := ucrtGmtime(t.Unix())
			if !ok {
				return Value{}, r.einval()
			}
			return r.structTime(r.ucrtStructTm(b, t.Unix(), false))
		}
		b := tmOf(t.UTC())
		// glibc's gmtime names the zone GMT.
		b.zone = "GMT"
		return r.structTime(b)
	})
	modFn("time", "localtime", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("localtime", args, 0, 1); err != nil {
			return Value{}, err
		}
		t, err := r.timestampArg(args)
		if err != nil {
			return Value{}, err
		}
		b, err := r.localTm(t)
		if err != nil {
			return Value{}, err
		}
		return r.structTime(b)
	})
	modFn("time", "mktime", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("mktime", args, 1, 1); err != nil {
			return Value{}, err
		}
		b, err := r.tmArg(args[0], "mktime")
		if err != nil {
			return Value{}, err
		}
		if r.platform() == "windows" {
			t, ok := r.ucrt().mktime(b.year, b.mon, b.mday, b.hour, b.min, b.sec, b.isdst)
			if !ok {
				return Value{}, raise("OverflowError", "mktime argument out of range")
			}
			return Float(float64(t)), nil
		}
		return Float(float64(r.mktime(b).Unix())), nil
	})
	// localTm is the optional time tuple of asctime and strftime: now when absent.
	localTm := func(r *Runtime, args []Value, fn string) (tm, error) {
		if len(args) == 0 {
			return r.localTm(time.Now())
		}
		return r.tmArg(args[0], fn)
	}
	modFn("time", "asctime", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("asctime", args, 0, 1); err != nil {
			return Value{}, err
		}
		b, err := localTm(r, args, "asctime")
		if err != nil {
			return Value{}, err
		}
		if err := checkTm(&b); err != nil {
			return Value{}, err
		}
		return r.newStr(asctime(b))
	})
	modFn("time", "ctime", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("ctime", args, 0, 1); err != nil {
			return Value{}, err
		}
		t, err := r.timestampArg(args)
		if err != nil {
			return Value{}, err
		}
		b, err := r.localTm(t)
		if err != nil {
			return Value{}, err
		}
		b.wday = (b.wday + 1) % 7
		return r.newStr(asctime(b))
	})
	modFn("time", "strftime", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("strftime", args, 1, 2); err != nil {
			return Value{}, err
		}
		if r.unwrap(args[0]).Kind != value.KindString {
			return Value{}, raise("TypeError", "strftime() argument 1 must be str, not %s", r.typeName(args[0]))
		}
		b, err := localTm(r, args[1:], "strftime")
		if err != nil {
			return Value{}, err
		}
		if err := checkTm(&b); err != nil {
			return Value{}, err
		}
		windows := r.platform() == "windows"
		if windows && (b.year < 1 || b.year > 9999) {
			return Value{}, raise("ValueError", "strftime() requires year in [1; 9999]")
		}
		b.isdst = max(-1, min(1, b.isdst))
		format, _ := r.strValue(args[0])
		if windows {
			return r.ucrtTimeStrftime(format, b)
		}
		// time_strftime grows its buffer from 1024 by doubling until the result fits or the buffer
		// is 256 times the format's length, then takes an empty result.
		size := 1024
		for size < 256*runeCount(format) {
			size += size
		}
		s, _ := r.strftimeIn(format, b, r.tzInfo(), size)
		return r.newStr(s)
	})
	modFn("time", "strptime", func(r *Runtime, args []Value) (Value, error) {
		m, err := r.importModule("_strptime")
		if err != nil {
			return Value{}, err
		}
		fn, err := r.getAttr(m, "_strptime_time")
		if err != nil {
			return Value{}, err
		}
		return r.call(fn, args)
	})
	notOn("time", "tzset", "windows")
	modFn("time", "tzset", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("tzset", args, 0, 0); err != nil {
			return Value{}, err
		}
		r.tz = r.hostOS().LocalZone()
		consts, err := r.zoneConsts()
		if err != nil {
			return Value{}, err
		}
		m, ok := r.modules["time"]
		if !ok {
			return None, nil
		}
		for _, c := range consts {
			if err := r.dictSetStr(r.moduleDict(m), c.name, c.v); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})
	modFn("time", "get_clock_info", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("get_clock_info", args, 1, 1); err != nil {
			return Value{}, err
		}
		clock, ok := r.strValue(args[0])
		if !ok {
			return Value{}, raise("TypeError", "get_clock_info() argument 1 must be str, not %s", r.typeName(args[0]))
		}
		var impl string
		mono, adjustable, res := true, false, 1e-9
		wc, win := hostCap[hostos.WinClocks](r)
		// A Windows host's clocks are CPython's there (Python/pytime.c): the time and the tick count
		// change at each clock interrupt, GetProcessTimes counts 100-nanosecond units.
		increment := func() error {
			inc, err := wc.ClockIncrement()
			if err != nil {
				return r.osErr(err)
			}
			res = float64(inc) * 1e-7
			return nil
		}
		switch clock {
		case "time":
			impl, mono, adjustable = "time.Now()", false, true
			if win {
				impl = "GetSystemTimeAsFileTime()"
				if err := increment(); err != nil {
					return Value{}, err
				}
			}
		case "monotonic":
			impl = "time.Since()"
			if win {
				impl = "GetTickCount64()"
				if err := increment(); err != nil {
					return Value{}, err
				}
			}
		case "perf_counter":
			impl = "time.Since()"
			if win {
				_, perSecond := wc.PerformanceCounter()
				impl, res = "QueryPerformanceCounter()", 1/float64(perSecond)
			}
		case "process_time":
			impl = r.clocks().processCPUName
			if win {
				res = 1e-7
			}
		case "thread_time":
			impl = "GIL hold time"
		default:
			return Value{}, raise("ValueError", "unknown clock")
		}
		iv, err := r.newStr(impl)
		if err != nil {
			return Value{}, err
		}
		r.hold(iv)
		return r.newNamespace(moduleConst{"implementation", iv}, moduleConst{"monotonic", Bool(mono)},
			moduleConst{"adjustable", Bool(adjustable)}, moduleConst{"resolution", Float(res)})
	})
	{
		clockID := func(r *Runtime, v Value) (int64, error) {
			id, err := r.clinicInt(v)
			return int64(id), err
		}
		for _, ns := range []bool{false, true} {
			name := "clock_gettime"
			if ns {
				name += "_ns"
			}
			modFn("time", name, func(r *Runtime, args []Value) (Value, error) {
				if err := arity(name, args, 1, 1); err != nil {
					return Value{}, err
				}
				id, err := clockID(r, args[0])
				if err != nil {
					return Value{}, err
				}
				d, err := r.clockNow(id)
				if err != nil {
					return Value{}, r.osErr(err)
				}
				if ns {
					return r.nanosValue(d)
				}
				return fromNanos(d), nil
			})
			// The host's clock is not the program's to set.
			set := "clock_settime"
			if ns {
				set += "_ns"
			}
			modFn("time", set, func(r *Runtime, args []Value) (Value, error) {
				if err := arity(set, args, 2, 2); err != nil {
					return Value{}, err
				}
				if _, err := clockID(r, args[0]); err != nil {
					return Value{}, err
				}
				return Value{}, r.osErr(syscall.EPERM)
			})
		}
		modFn("time", "clock_getres", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("clock_getres", args, 1, 1); err != nil {
				return Value{}, err
			}
			id, err := clockID(r, args[0])
			if err != nil {
				return Value{}, err
			}
			if _, err := r.clockNow(id); err != nil {
				return Value{}, r.osErr(err)
			}
			return Float(1e-9), nil
		})
	}
	for _, name := range []string{"clock_gettime", "clock_gettime_ns", "clock_settime", "clock_settime_ns", "clock_getres"} {
		onlyOn("time", name, "linux", "darwin")
	}
	onlyOn("time", "pthread_getcpuclockid", "linux")
	{
		modFn("time", "pthread_getcpuclockid", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("pthread_getcpuclockid", args, 1, 1); err != nil {
				return Value{}, err
			}
			id, err := r.ulongMaskArg(args[0], "pthread_getcpuclockid", 1)
			if err != nil {
				return Value{}, err
			}
			if _, ok := r.threads[int64(id)]; !ok {
				return Value{}, r.osErr(syscall.ESRCH)
			}
			// Linux's per-thread CPU clock encoding, which clock_gettime reads back.
			return Int(int64(^id<<3 | 6)), nil
		})
	}
	spec("time").consts = func(r *Runtime) ([]moduleConst, error) {
		st, err := r.structTimeType()
		if err != nil {
			return nil, err
		}
		consts, err := r.zoneConsts()
		if err != nil {
			return nil, err
		}
		consts = append(consts, moduleConst{"struct_time", st}, moduleConst{"_STRUCT_TM_ITEMS", Int(11)})
		for _, c := range r.clocks().ids {
			consts = append(consts, moduleConst{c.name, Int(c.id)})
		}
		return consts, nil
	}
}

func init() { lazyInits = append(lazyInits, lazyInit100) }
