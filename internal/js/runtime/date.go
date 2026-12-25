package runtime

// Date. A Date is an exotic object whose ObjInternalOff -> TagDate cell holds one raw float64: the time
// value in milliseconds since the Unix epoch (NaN == Invalid Date). Forward conversion uses the spec's
// float64 MakeDay/MakeTime/MakeDate/TimeClip so overflow and out-of-range -> NaN match exactly.
//
// The LOCAL time zone is the host's (VM.localZone: $TZ or /etc/localtime), with its real DST and
// historical offsets, looked up per instant. See "local time" below.

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

const msPerDay = 86400000.0

var monthNames = [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
var weekdayNames = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

// ── cell helpers ────────────────────────────────────────────────────────────────────

func (vm *VM) dateValue(cell uint32) float64 {
	lo := uint64(vm.readU32(cell, value.DateValueOff))
	hi := uint64(vm.readU32(cell, value.DateValueOff+4))
	return math.Float64frombits(lo | hi<<32)
}

func (vm *VM) setDateValue(cell uint32, t float64) {
	bits := math.Float64bits(t)
	vm.writeU32(cell, value.DateValueOff, uint32(bits))
	vm.writeU32(cell, value.DateValueOff+4, uint32(bits>>32))
}

// isDateObject reports whether objRef is a Date (has a [[DateValue]] internal slot).
func (vm *VM) isDateObject(objRef uint32) bool {
	cell := vm.objInternal(objRef)
	return cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagDate
}

// thisTimeValue brand-checks the receiver as a Date and returns its time value + internal cell.
func (vm *VM) thisTimeValue(this value.Value, method string) (float64, uint32, error) {
	if this.IsObjectLike() {
		if cell := vm.objInternal(this.Ref()); cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagDate {
			return vm.dateValue(cell), cell, nil
		}
	}
	// V8's getters (valueOf among them, not Annex B's getYear) say kNotDateObject, its other methods
	// kIncompatibleMethodReceiver.
	name := strings.TrimPrefix(method, "Date.prototype.")
	if strings.HasPrefix(name, "get") && name != "getYear" || name == "valueOf" {
		return 0, 0, vm.throwType("this is not a Date object.")
	}
	return 0, 0, vm.incompatibleReceiver("Date.prototype."+name, this)
}

// ── spec time arithmetic (float64, to match overflow/NaN exactly) ────────────────────

func timeClip(t float64) float64 {
	if math.IsInf(t, 0) || math.IsNaN(t) || math.Abs(t) > 8.64e15 {
		return math.NaN()
	}
	return math.Trunc(t) + 0 // + 0 normalizes -0 to +0
}

var daysBeforeMonth = [12]int{0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334}

// makeDay is MakeDay as V8 computes it, which node does: a year past ±1,000,000 or a month past
// ±10,000,000, before either is truncated, is NaN, and the days before the year are counted in words
// from 399,999 years before year 0, each quotient truncated (a year before -399,999 starts a day later
// than the spec's floors would).
func makeDay(year, month, date float64) float64 {
	if !(year >= -1e6 && year <= 1e6 && month >= -1e7 && month <= 1e7) || math.IsInf(date, 0) || math.IsNaN(date) {
		return math.NaN()
	}
	y, m := int(year), int(month)
	y += m / 12
	m %= 12
	if m < 0 {
		m += 12
		y--
	}
	const delta = 399999
	const base = 365*(1970+delta) + (1970+delta)/4 - (1970+delta)/100 + (1970+delta)/400
	yd := y + delta
	d := 365*yd + yd/4 - yd/100 + yd/400 - base + daysBeforeMonth[m]
	if m >= 2 && y%4 == 0 && (y%100 != 0 || y%400 == 0) {
		d++
	}
	return float64(d-1) + math.Trunc(date)
}

// makeTime (MakeTime): the within-day milliseconds for the given clock fields (may overflow).
func makeTime(hour, min, sec, ms float64) float64 {
	if math.IsInf(hour, 0) || math.IsNaN(hour) || math.IsInf(min, 0) || math.IsNaN(min) ||
		math.IsInf(sec, 0) || math.IsNaN(sec) || math.IsInf(ms, 0) || math.IsNaN(ms) {
		return math.NaN()
	}
	// The float64() conversions are LOAD-BEARING: gc fuses a*b+c into an FMA on arm64, which rounds once
	// where the spec rounds at each operator (IEEE 754-2019, as if using the ECMAScript * and +). An
	// explicit conversion prevents the fusion.
	return float64(math.Trunc(hour)*3600000) + float64(math.Trunc(min)*60000) +
		float64(math.Trunc(sec)*1000) + math.Trunc(ms)
}

// makeDate (MakeDate): `day × msPerDay + time`. The float64() conversion is the FMA barrier described
// on makeTime.
func makeDate(day, timeWithin float64) float64 { return float64(day*msPerDay) + timeWithin }

// ── component decomposition (valid time value -> calendar fields, via Go time in UTC) ─

func gtime(t float64) time.Time { return time.UnixMilli(int64(t)).UTC() }

// dateFields returns [year, month(0-11), date] for t (all NaN if t is NaN).
func dateFields(t float64) [3]float64 {
	if math.IsNaN(t) {
		return [3]float64{math.NaN(), math.NaN(), math.NaN()}
	}
	g := gtime(t)
	return [3]float64{float64(g.Year()), float64(int(g.Month()) - 1), float64(g.Day())}
}

// timeFields returns [hour, min, sec, ms] for t (all NaN if t is NaN).
func timeFields(t float64) [4]float64 {
	if math.IsNaN(t) {
		return [4]float64{math.NaN(), math.NaN(), math.NaN(), math.NaN()}
	}
	g := gtime(t)
	return [4]float64{float64(g.Hour()), float64(g.Minute()), float64(g.Second()), float64(g.Nanosecond() / 1e6)}
}

func dayNumber(t float64) float64 { return math.Floor(t / msPerDay) }
func timeWithinDay(t float64) float64 {
	r := math.Mod(t, msPerDay)
	if r < 0 {
		r += msPerDay
	}
	return r
}

// ── local time (21.4.1.7 LocalTZA, 21.4.1.8 LocalTime, 21.4.1.9 UTC) ─────────────────
//
// Two operations carry the whole local family. LocalTime(t) = t + LocalTZA(t, true) turns an INSTANT
// into the time value whose UTC fields are that instant's LOCAL calendar fields — which is why every
// local getter is its UTC twin applied to LocalTime(t). UTC(t) is the inverse, mapping a wall-clock
// reading back to the instant it names, and every local setter (and the component constructor, and an
// offsetless date-time string) ends in it.

// zoneKnown guards the int64 conversion and the zone lookup. A time value is at most ±8.64e15 ms, but
// the setters, the constructor and the parser hand raw MakeDate results in, which can be ±1e300 or
// NaN; clipping those is TimeClip's job, not the zone's. The window is one day wider than the legal
// range because a wall-clock reading just outside it can still land inside once the offset is applied.
func zoneKnown(t float64) bool {
	return !math.IsNaN(t) && math.Abs(t) <= 8.64e15+msPerDay
}

// localTZA is LocalTZA(t, true): the host zone's UTC offset in milliseconds at the instant t.
func (vm *VM) localTZA(t float64) float64 {
	if !zoneKnown(t) {
		return 0
	}
	_, off := time.UnixMilli(int64(t)).In(vm.localZone()).Zone()
	return float64(off) * 1000
}

// localTime is LocalTime(t).
func (vm *VM) localTime(t float64) float64 {
	if math.IsNaN(t) {
		return t
	}
	return t + vm.localTZA(t)
}

// utcFromLocal is UTC(t): the instant whose local time is the wall-clock reading t.
//
// The spec builds possibleInstants — every instant whose LocalTime equals t — and returns the FIRST,
// so a local time repeated by a fall-back transition means the earlier of its two occurrences. A
// candidate offset o is a real solution exactly when o is the offset actually in force at t-o,
// because that makes LocalTime(t-o) == t by definition; the test therefore admits no false positives,
// and probing several offsets can only find more genuine solutions, never invent one.
func (vm *VM) utcFromLocal(wall float64) float64 {
	if !zoneKnown(wall) {
		return wall
	}
	// The probes: the offset at the wall reading read as though it were an instant (never more than
	// a day off), then the offset actually in force at the instant that first guess names, and its
	// neighbours a day either side — enough to see both sides of any transition near it.
	guess := wall - vm.localTZA(wall)
	best, found, minOff := 0.0, false, math.Inf(1)
	for _, p := range [4]float64{wall, guess, guess - msPerDay, guess + msPerDay} {
		o := vm.localTZA(p)
		if o < minOff {
			minOff = o
		}
		if c := wall - o; vm.localTZA(c) == o && (!found || c < best) {
			best, found = c, true
		}
	}
	if found {
		return best
	}
	// A reading inside a spring-forward gap names no instant at all. The spec interprets it with the
	// offset in force BEFORE the transition, and a gap only ever opens when the offset jumps forward,
	// so that is the smallest offset in the window.
	return wall - minOff
}

// ── constructor + statics ────────────────────────────────────────────────────────────

// hostNow returns the current time in integer milliseconds since the epoch.
func hostNow() float64 { return float64(time.Now().UnixMilli()) }

func hostDateCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	// 21.4.2.1 step 1: NewTarget undefined ⇒ a plain CALL: the receiver is never consulted and the current
	// time comes back as a String. The receiver cannot stand in for that test (`Date.call([1,2,3])` has an
	// OBJECT receiver, and the construct path would overwrite its single ObjInternalOff slot);
	// construct() stages the real newTarget for exactly this question.
	if !vm.hostNewTarget.IsFunction() {
		return vm.AllocString(vm.dateToString(hostNow()))
	}
	var t float64
	switch {
	case len(args) == 0:
		t = hostNow()
	case len(args) == 1:
		a := arg(args, 0)
		if a.IsObjectLike() {
			if cell := vm.objInternal(a.Ref()); cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagDate {
				t = vm.dateValue(cell) // a Date argument copies its time value directly
				break
			}
		}
		prim, err := vm.toPrimitiveErr(a, "default")
		if err != nil {
			return value.Undefined, err
		}
		if prim.IsString() || prim.IsStringConst() {
			t = vm.parseDate(vm.toString(prim))
		} else {
			n, err := vm.toNumberErr(prim)
			if err != nil {
				return value.Undefined, err
			}
			t = timeClip(n)
		}
	default:
		comps, err := vm.dateComponentArgs(args) // year is required; missing date->1, missing time->0
		if err != nil {
			return value.Undefined, err
		}
		yr := comps[0]
		if yi := toIntegerOrInfinity(yr); !math.IsNaN(yr) && yi >= 0 && yi <= 99 {
			yr = 1900 + yi
		}
		// 21.4.2.1 step 3.h: the components are LOCAL wall-clock fields — TimeClip(UTC(finalDate)) —
		// which is the one thing that distinguishes `new Date(y,m,d,…)` from Date.UTC(y,m,d,…).
		t = timeClip(vm.utcFromLocal(makeDate(makeDay(yr, comps[1], comps[2]), makeTime(comps[3], comps[4], comps[5], comps[6]))))
	}
	cell := vm.objInternal(this.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagDate {
		c, err := vm.mem.Alloc(value.TagDate, value.DateBodySize)
		if err != nil {
			return value.Undefined, err
		}
		cell = uint32(c)
		vm.setObjInternal(this.Ref(), cell)
	}
	vm.setDateValue(cell, t)
	return value.Undefined, nil
}

// dateComponentArgs converts the component args (year,month,date,hours,minutes,seconds,ms) to numbers
// in order. year is ALWAYS converted (absent -> ToNumber(undefined) = NaN, so Date.UTC() is NaN);
// month/time default to 0 and date to 1 when absent. Returns [year,month,date,h,m,s,ms].
func (vm *VM) dateComponentArgs(args []value.Value) ([7]float64, error) {
	out := [7]float64{0, 0, 1, 0, 0, 0, 0}
	count := len(args)
	if count < 1 {
		count = 1 // year is required even when no argument was passed
	}
	for i := 0; i < 7 && i < count; i++ {
		f, err := vm.toNumberErr(arg(args, i))
		if err != nil {
			return out, err
		}
		out[i] = f
	}
	return out, nil
}

func hostDateNow(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Number(hostNow()), nil
}

func hostDateUTC(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	comps, err := vm.dateComponentArgs(args)
	if err != nil {
		return value.Undefined, err
	}
	yr := comps[0]
	if yi := toIntegerOrInfinity(yr); !math.IsNaN(yr) && yi >= 0 && yi <= 99 {
		yr = 1900 + yi
	}
	t := timeClip(makeDate(makeDay(yr, comps[1], comps[2]), makeTime(comps[3], comps[4], comps[5], comps[6])))
	return value.Number(t), nil
}

func hostDateParse(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	s, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(vm.parseDate(s)), nil
}

// ── getters ──────────────────────────────────────────────────────────────────────────

// dateGetter builds one of the getX/getUTCX pairs. They are the same field extraction; `local` is the
// only difference, and it is LocalTime(t) — 21.4.4.2 getDate is "DateFromTime(LocalTime(t))" where
// 21.4.4.12 getUTCDate is "DateFromTime(t)".
func dateGetter(method string, local bool, f func(time.Time) float64) HostFunc {
	return func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
		t, _, err := vm.thisTimeValue(this, method)
		if err != nil {
			return value.Undefined, err
		}
		if math.IsNaN(t) {
			return value.Number(math.NaN()), nil
		}
		if local {
			t = vm.localTime(t)
		}
		return value.Number(f(gtime(t))), nil
	}
}

func hostDateGetTimezoneOffset(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	t, _, err := vm.thisTimeValue(this, "Date.prototype.getTimezoneOffset")
	if err != nil {
		return value.Undefined, err
	}
	if math.IsNaN(t) {
		return value.Number(math.NaN()), nil
	}
	// 21.4.4.7: (t - LocalTime(t)) / msPerMinute, minutes behind UTC. TRUNCATED to a whole minute: a
	// pre-standard-time LMT offset is whole seconds (America/Chicago is -05:50:36) and every engine reports
	// an integer, as TimeZoneString does. Truncation cannot give -0: the only sub-minute IANA offset
	// (Africa/Accra LMT, -52 s) is westward and truncates to +0.
	return value.Number(math.Trunc((t - vm.localTime(t)) / 60000)), nil
}

func hostDateSetTime(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	_, cell, err := vm.thisTimeValue(this, "Date.prototype.setTime")
	if err != nil {
		return value.Undefined, err
	}
	n, err := vm.toNumberErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	t := timeClip(n)
	vm.setDateValue(cell, t)
	return value.Number(t), nil
}

// ── setters ───────────────────────────────────────────────────────────────────────────

// dateSetTimeFields handles setHours/setMinutes/setSeconds/setMilliseconds and their UTC twins. start
// indexes into [hour,min,sec,ms]: the field at `start` is always converted (absent -> NaN); later
// fields only if the argument is present, else kept from the current value. `local` picks which
// wall-clock the fields are read from and written back to — LocalTime(t)/UTC(…) or the instant itself.
func (vm *VM) dateSetTimeFields(method string, this value.Value, args []value.Value, start int, local bool) (value.Value, error) {
	t, cell, err := vm.thisTimeValue(this, method)
	if err != nil {
		return value.Undefined, err
	}
	// The wall-clock reading is taken from the time value captured at step 1, BEFORE any ToNumber
	// below runs user code that could setTime this very Date.
	base := t
	if local {
		base = vm.localTime(t)
	}
	fields := timeFields(base)
	day := dayNumber(base)
	for i := start; i < 4; i++ {
		idx := i - start
		if idx == 0 || idx < len(args) {
			f, err := vm.toNumberErr(arg(args, idx)) // may run user code that mutates this Date
			if err != nil {
				return value.Undefined, err
			}
			fields[i] = f
		}
	}
	if math.IsNaN(t) { // original time was invalid: return NaN, leaving any valueOf-side-effect value intact
		return value.Number(math.NaN()), nil
	}
	wall := makeDate(day, makeTime(fields[0], fields[1], fields[2], fields[3]))
	if local {
		wall = vm.utcFromLocal(wall)
	}
	nt := timeClip(wall)
	vm.setDateValue(cell, nt)
	return value.Number(nt), nil
}

// dateSetDateFields handles setFullYear/setMonth/setDate and their UTC twins. start indexes into
// [year,month,date]. setFullYear (start 0) treats a NaN time value as +0 (so month/date default to
// Jan 1) — and that +0 is a raw time value, NOT LocalTime(+0): 21.4.4.21 step 3 reads "If t is NaN,
// set t to +0𝔽; otherwise, set t to LocalTime(t)".
func (vm *VM) dateSetDateFields(method string, this value.Value, args []value.Value, start int, local bool) (value.Value, error) {
	t, cell, err := vm.thisTimeValue(this, method)
	if err != nil {
		return value.Undefined, err
	}
	tWasNaN := math.IsNaN(t)
	base := t
	switch {
	case tWasNaN:
		base = 0 // setFullYear uses a +0 base when the date is invalid (and always writes)
	case local:
		base = vm.localTime(t)
	}
	within := timeWithinDay(base)
	fields := dateFields(base)
	for i := start; i < 3; i++ {
		idx := i - start
		if idx == 0 || idx < len(args) {
			f, err := vm.toNumberErr(arg(args, idx)) // may run user code that mutates this Date
			if err != nil {
				return value.Undefined, err
			}
			fields[i] = f
		}
	}
	if start != 0 && tWasNaN { // setMonth/setDate on an invalid date: NaN, leaving side effects intact
		return value.Number(math.NaN()), nil
	}
	wall := makeDate(makeDay(fields[0], fields[1], fields[2]), within)
	if local {
		wall = vm.utcFromLocal(wall)
	}
	nt := timeClip(wall)
	vm.setDateValue(cell, nt)
	return value.Number(nt), nil
}

// dateSetter is the UTC setter method of the date fields (setUTCFullYear, setUTCMonth, setUTCDate)
// or the time fields (setUTCHours, setUTCMinutes, setUTCSeconds, setUTCMilliseconds) from start.
func dateSetter(method string, date bool, start int) HostFunc {
	return func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		if date {
			return vm.dateSetDateFields(method, this, args, start, false)
		}
		return vm.dateSetTimeFields(method, this, args, start, false)
	}
}

// hostDateSetYear is the Annex B setYear: like setFullYear (so LOCAL) but a 0..99 year maps to
// 1900+year.
func hostDateSetYear(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	t, cell, err := vm.thisTimeValue(this, "Date.prototype.setYear")
	if err != nil {
		return value.Undefined, err
	}
	if math.IsNaN(t) {
		t = 0 // B.2.3.4 step 3, again a raw +0 rather than LocalTime(+0)
	} else {
		t = vm.localTime(t)
	}
	y, err := vm.toNumberErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	yr := y
	if math.IsNaN(y) {
		vm.setDateValue(cell, math.NaN())
		return value.Number(math.NaN()), nil
	}
	if yi := math.Trunc(y); yi >= 0 && yi <= 99 {
		yr = 1900 + yi
	}
	fields := dateFields(t)
	nt := timeClip(vm.utcFromLocal(makeDate(makeDay(yr, fields[1], fields[2]), timeWithinDay(t))))
	vm.setDateValue(cell, nt)
	return value.Number(nt), nil
}

// ── formatting ────────────────────────────────────────────────────────────────────────

func yearString(year int) string {
	if year < 0 {
		return "-" + fmt.Sprintf("%04d", -year)
	}
	return fmt.Sprintf("%04d", year)
}

func dateStringPart(g time.Time) string {
	return fmt.Sprintf("%s %s %02d %s", weekdayNames[int(g.Weekday())], monthNames[int(g.Month())-1], g.Day(), yearString(g.Year()))
}

func timeStringPart(g time.Time) string {
	return fmt.Sprintf("%02d:%02d:%02d GMT", g.Hour(), g.Minute(), g.Second())
}

// timeZoneString is TimeZoneString(tv) (21.4.4.41.1): the local offset as ±HHMM (sub-minute parts of
// a historical LMT offset truncate away, per the spec's truncate()), then the zone's name in
// parentheses. Step 6 lets that name be any implementation-defined string, even empty; both oracles
// print CLDR's English long specific name and the DateTimeFormat tables already carry it, so it is
// read from there rather than reprinting Go's abbreviation.
func (vm *VM) timeZoneString(tv float64) string {
	off := vm.localTZA(tv)
	sign := "+"
	if off < 0 {
		sign, off = "-", -off
	}
	mins := int(off / 60000)
	s := fmt.Sprintf("%s%02d%02d", sign, mins/60, mins%60)
	if name := vm.localZoneName(tv); name != "" {
		s += " (" + name + ")"
	}
	return s
}

// localZoneName is the parenthesised name above: V8's, the host zone's long standard or daylight
// name in the default locale, as of now, by whether the instant is on daylight time.
func (vm *VM) localZoneName(tv float64) string {
	if !zoneKnown(tv) {
		return ""
	}
	loc := vm.localZone()
	_, dst := icuZoneOffsets(time.UnixMilli(int64(tv)).In(loc))
	locale := vm.defaultLocale()
	f := icuTimeZoneFormat(locale, vm.localeDefaultNu([]string{locale}, intlAvailCalendar))
	return f.localZoneName(vm.systemTimeZoneId(), dst != 0, time.Now().In(loc))
}

// ToDateString(tv) is DateString(t) + " " + TimeString(t) + TimeZoneString(tv) where t is
// LocalTime(tv) — the date and clock read locally, the zone named for the instant.
func (vm *VM) dateToString(tv float64) string {
	if math.IsNaN(tv) {
		return "Invalid Date"
	}
	g := gtime(vm.localTime(tv))
	return dateStringPart(g) + " " + timeStringPart(g) + vm.timeZoneString(tv)
}

func (vm *VM) dateToDateString(tv float64) string {
	if math.IsNaN(tv) {
		return "Invalid Date"
	}
	return dateStringPart(gtime(vm.localTime(tv)))
}

func (vm *VM) dateToTimeString(tv float64) string {
	if math.IsNaN(tv) {
		return "Invalid Date"
	}
	return timeStringPart(gtime(vm.localTime(tv))) + vm.timeZoneString(tv)
}

func dateToUTCString(t float64) string {
	if math.IsNaN(t) {
		return "Invalid Date"
	}
	g := gtime(t)
	return fmt.Sprintf("%s, %02d %s %s %02d:%02d:%02d GMT",
		weekdayNames[int(g.Weekday())], g.Day(), monthNames[int(g.Month())-1], yearString(g.Year()),
		g.Hour(), g.Minute(), g.Second())
}

func dateToISOString(t float64) (string, bool) {
	if math.IsNaN(t) {
		return "", false
	}
	g := gtime(t)
	y := g.Year()
	var ys string
	if y < 0 || y > 9999 {
		ys = fmt.Sprintf("%+07d", y)
	} else {
		ys = fmt.Sprintf("%04d", y)
	}
	return fmt.Sprintf("%s-%02d-%02dT%02d:%02d:%02d.%03dZ", ys, int(g.Month()), g.Day(),
		g.Hour(), g.Minute(), g.Second(), g.Nanosecond()/1e6), true
}

// dateStringFn wraps a formatter as a Date.prototype method. The formatter takes the VM because the
// three LOCAL ones name the host zone, which needs the realm's CLDR lookup; toUTCString does not, and
// says so by ignoring the receiver.
func dateStringFn(method string, f func(*VM, float64) string) HostFunc {
	return func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
		t, _, err := vm.thisTimeValue(this, method)
		if err != nil {
			return value.Undefined, err
		}
		return vm.AllocString(f(vm, t))
	}
}

// dateToLocaleFn builds Date.prototype.toLocaleString / toLocaleDateString / toLocaleTimeString.
// ECMA-402 REPLACES all three with thin wrappers over Intl.DateTimeFormat — they are not
// locale-flavoured spellings of toString, they build a DateTimeFormat from « locales, options » with
// their own CreateDateTimeFormat `required`/`defaults` and format through it. That is what makes
// toLocaleString show a date AND a time (defaults "all") where the constructor shows only a date, and
// what makes these methods throw exactly what Intl.DateTimeFormat throws for a bad locale or option.
// `fallback` is used only in a realm built without Intl.
func dateToLocaleFn(method, required, defaults string, fallback func(*VM, float64) string) HostFunc {
	return func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		t, _, err := vm.thisTimeValue(this, method)
		if err != nil {
			return value.Undefined, err
		}
		if !vm.dateTimeFormatCtor.IsFunction() {
			return vm.AllocString(fallback(vm, t))
		}
		if math.IsNaN(t) { // step 4: an invalid date never reaches the formatter
			return vm.AllocString("Invalid Date")
		}
		obj, err := vm.ordinaryCreateFromConstructor(vm.dateTimeFormatCtor, vm.dateTimeFormatCtor)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.createDateTimeFormat(obj.Ref(), arg(args, 0), arg(args, 1), required, defaults, "", method); err != nil {
			return value.Undefined, err
		}
		// A Date is an exact instant, so the formatter's time zone applies — dtfKindOthers is the
		// [[DateTimeFormat]] slot; the plain kinds are for the wall-clock Temporal types.
		return vm.AllocString(vm.dtfFormat(obj.Ref(), t, dtfKindOthers))
	}
}

func hostDateToISOString(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	t, _, err := vm.thisTimeValue(this, "Date.prototype.toISOString")
	if err != nil {
		return value.Undefined, err
	}
	s, ok := dateToISOString(t)
	if !ok {
		return value.Undefined, vm.throwRange("Invalid time value")
	}
	return vm.AllocString(s)
}

// hostDateToJSON: ToPrimitive(this, number); a non-finite number -> null; else this.toISOString().
func hostDateToJSON(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	o, err := vm.toObject(this) // ToObject — throws TypeError for null/undefined, boxes a primitive
	if err != nil {
		return value.Undefined, err
	}
	prim, err := vm.toPrimitiveErr(o, "number")
	if err != nil {
		return value.Undefined, err
	}
	if prim.IsNumber() && (math.IsNaN(prim.Number()) || math.IsInf(prim.Number(), 0)) {
		return value.Null, nil
	}
	fn, err := vm.getMember(o.Ref(), "toISOString")
	if err != nil {
		return value.Undefined, err
	}
	if !fn.IsFunction() {
		return value.Undefined, vm.throwType("toISOString is not a function")
	}
	return vm.Call(fn, o, nil)
}

// hostDateToTemporalInstant is Date.prototype.toTemporalInstant(): the receiver's [[DateValue]],
// which is a count of MILLIseconds, as the Temporal.Instant at the same point in time.
//
//  1. Let dateObject be the this value.
//  2. Perform ? RequireInternalSlot(dateObject, [[DateValue]]).
//  3. Let t be dateObject.[[DateValue]].
//  4. Let ns be ? NumberToBigInt(t) × ℤ(10**6).
//  5. Return ! CreateTemporalInstant(ns).
//
// Step 2 makes a receiver without the slot a TypeError (thisTimeValue); step 4's NumberToBigInt is
// where an Invalid Date fails — NaN is not an integral Number, so it is a RangeError, not a
// Temporal.Instant holding NaN. A valid time value is integral and within ±8.64e15 ms, so the int64
// conversion is exact and the ×10^6 product is always inside Instant's ±8.64e21 ns range.
func hostDateToTemporalInstant(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	t, _, err := vm.thisTimeValue(this, "Date.prototype.toTemporalInstant")
	if err != nil {
		return value.Undefined, err
	}
	if math.IsNaN(t) {
		return value.Undefined, vm.throwRange("Invalid Date has no Temporal.Instant")
	}
	ns := big.NewInt(int64(t))
	return vm.createInstant(ns.Mul(ns, big.NewInt(1_000_000)))
}

// hostDateToPrimitive is Date.prototype[@@toPrimitive]: hint "string"/"default" -> string ordering,
// "number" -> number ordering, anything else -> TypeError.
func hostDateToPrimitive(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("Date.prototype [ @@toPrimitive ]", this)
	}
	// The hint must be the primitive string "string"/"number"/"default" — a String object or any other
	// value (compared by identity, not coerced) is invalid.
	hint := ""
	if h := arg(args, 0); h.IsString() || h.IsStringConst() {
		hint = vm.toString(h)
	}
	switch hint {
	case "string", "default":
		return vm.ordinaryToPrimitive(this, "string")
	case "number":
		return vm.ordinaryToPrimitive(this, "number")
	default:
		return value.Undefined, vm.throwType("Invalid hint: " + vm.NoSideEffectsToString(arg(args, 0)))
	}
}

// ── parsing ───────────────────────────────────────────────────────────────────────────

// ECMAScript Date Time String Format: a date (YYYY | ±YYYYYY, optionally -MM, -DD) optionally followed
// by T and a time (HH:mm[:ss[.sss]]) with an optional zone (Z | ±HH:mm).
var isoDateRe = regexp.MustCompile(`^([+-]\d{6}|\d{4})(?:-(\d{2})(?:-(\d{2}))?)?(?:T(\d{2}):(\d{2})(?::(\d{2})(?:\.(\d{3}))?)?(Z|[+-]\d{2}:\d{2})?)?$`)

func (vm *VM) parseDate(s string) float64 {
	if t, ok := vm.parseISODate(s); ok {
		return t
	}
	return vm.parseLegacyDate(s)
}

func (vm *VM) parseISODate(s string) (float64, bool) {
	m := isoDateRe.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	if m[1] == "-000000" { // negative zero year is not valid
		return 0, false
	}
	atoi := func(s string, def int) int {
		if s == "" {
			return def
		}
		n, _ := strconv.Atoi(strings.TrimPrefix(s, "+"))
		return n
	}
	year := atoi(m[1], 0)
	month := atoi(m[2], 1)
	day := atoi(m[3], 1)
	hasTime := m[4] != ""
	hour := atoi(m[4], 0)
	min := atoi(m[5], 0)
	sec := atoi(m[6], 0)
	ms := atoi(m[7], 0)
	// Range validation. "Illegal values (out-of-bounds as well as syntax errors) in a format string
	// means that the format string is not a valid instance of this format" (21.4.1.32), and the
	// regexp above only bounds digit COUNTS. DD is deliberately NOT checked against the month's real
	// length: the format defines it as "the day of the month from 01 to 31", so 2021-02-30 is a
	// well-formed string, and MakeDay — which the format is defined in terms of — rolls it over to
	// 2021-03-02. HH runs 00 to 24, where 24 is exact midnight naming the end of the day.
	if month < 1 || month > 12 || day < 1 || day > 31 || hour > 24 || min > 59 || sec > 59 {
		return 0, false
	}
	if hour == 24 && (min != 0 || sec != 0 || ms != 0) {
		return 0, false
	}
	// The UTC offset is bounded like a time expression: an offset hour of 24 has no end-of-day reading and
	// the widest offsets any zone has used are inside ±23:59.
	offsetMinutes := 0.0
	if z := m[8]; z != "" && z != "Z" {
		oh, _ := strconv.Atoi(z[1:3])
		om, _ := strconv.Atoi(z[4:6])
		if oh > 23 || om > 59 {
			return 0, false
		}
		offsetMinutes = float64(oh*60 + om)
		if z[0] == '-' {
			offsetMinutes = -offsetMinutes
		}
	}
	wall := makeDate(makeDay(float64(year), float64(month-1), float64(day)), makeTime(float64(hour), float64(min), float64(sec), float64(ms)))
	if m[8] != "" { // an explicit ±offset (or Z) makes the fields UTC-relative
		return timeClip(wall - offsetMinutes*60000), true
	}
	// 21.4.1.32, and test262 built-ins/Date/parse/without-utc-offset.js: "When the time zone offset
	// is absent, date-only forms are interpreted as a UTC time and date-time forms are interpreted as
	// a local time." That distinction is the ONLY thing hasTime exists for.
	if hasTime {
		return timeClip(vm.utcFromLocal(wall)), true
	}
	return timeClip(wall), true
}

// parseLegacyDate — the implementation-defined fallback — lives in date_legacy_parse.go.

// ── install ──────────────────────────────────────────────────────────────────────────

func (vm *VM) installDate() error {
	dateProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.dateProto = dateProto.Ref()
	ctor, err := vm.installCtor("Date", dateProto, hostDateCtor, map[string]HostFunc{
		"now":   hostDateNow,
		"parse": hostDateParse,
		"UTC":   dateUTCFn,
	})
	if err != nil {
		return err
	}
	if err := vm.setFuncLength(ctor.Ref(), 7); err != nil {
		return err
	}
	if err := vm.setMethodLengths(ctor.Ref(), map[string]int{"now": 0, "parse": 1, "UTC": 7}); err != nil {
		return err
	}

	methods := map[string]HostFunc{
		"getTime":           datePrototypeGetTimeFn,
		"valueOf":           datePrototypeValueOfFn,
		"setTime":           datePrototypeSetTimeFn,
		"getTimezoneOffset": hostDateGetTimezoneOffset,
		// Each getX/getUTCX pair reads the same field; the `true` is LocalTime(t). getYear (Annex B)
		// and getDay have no UTC-only twin spelling but are still the local ones.
		"getFullYear":        dateGetter("getFullYear", true, func(g time.Time) float64 { return float64(g.Year()) }),
		"getUTCFullYear":     datePrototypeGetUTCFullYearFn,
		"getMonth":           dateGetter("getMonth", true, func(g time.Time) float64 { return float64(int(g.Month()) - 1) }),
		"getUTCMonth":        datePrototypeGetUTCMonthFn,
		"getDate":            dateGetter("getDate", true, func(g time.Time) float64 { return float64(g.Day()) }),
		"getUTCDate":         datePrototypeGetUTCDateFn,
		"getDay":             dateGetter("getDay", true, func(g time.Time) float64 { return float64(int(g.Weekday())) }),
		"getUTCDay":          datePrototypeGetUTCDayFn,
		"getHours":           dateGetter("getHours", true, func(g time.Time) float64 { return float64(g.Hour()) }),
		"getUTCHours":        datePrototypeGetUTCHoursFn,
		"getMinutes":         dateGetter("getMinutes", true, func(g time.Time) float64 { return float64(g.Minute()) }),
		"getUTCMinutes":      datePrototypeGetUTCMinutesFn,
		"getSeconds":         dateGetter("getSeconds", true, func(g time.Time) float64 { return float64(g.Second()) }),
		"getUTCSeconds":      datePrototypeGetUTCSecondsFn,
		"getMilliseconds":    dateGetter("getMilliseconds", true, func(g time.Time) float64 { return float64(g.Nanosecond() / 1e6) }),
		"getUTCMilliseconds": datePrototypeGetUTCMillisecondsFn,
		"getYear":            dateGetter("getYear", true, func(g time.Time) float64 { return float64(g.Year() - 1900) }),
		"setMilliseconds": func(vm *VM, t value.Value, a []value.Value) (value.Value, error) {
			return vm.dateSetTimeFields("Date.prototype.setMilliseconds", t, a, 3, true)
		},
		"setUTCMilliseconds": datePrototypeSetUTCMillisecondsFn,
		"setSeconds": func(vm *VM, t value.Value, a []value.Value) (value.Value, error) {
			return vm.dateSetTimeFields("Date.prototype.setSeconds", t, a, 2, true)
		},
		"setUTCSeconds": datePrototypeSetUTCSecondsFn,
		"setMinutes": func(vm *VM, t value.Value, a []value.Value) (value.Value, error) {
			return vm.dateSetTimeFields("Date.prototype.setMinutes", t, a, 1, true)
		},
		"setUTCMinutes": datePrototypeSetUTCMinutesFn,
		"setHours": func(vm *VM, t value.Value, a []value.Value) (value.Value, error) {
			return vm.dateSetTimeFields("Date.prototype.setHours", t, a, 0, true)
		},
		"setUTCHours": datePrototypeSetUTCHoursFn,
		"setDate": func(vm *VM, t value.Value, a []value.Value) (value.Value, error) {
			return vm.dateSetDateFields("Date.prototype.setDate", t, a, 2, true)
		},
		"setUTCDate": datePrototypeSetUTCDateFn,
		"setMonth": func(vm *VM, t value.Value, a []value.Value) (value.Value, error) {
			return vm.dateSetDateFields("Date.prototype.setMonth", t, a, 1, true)
		},
		"setUTCMonth": datePrototypeSetUTCMonthFn,
		"setFullYear": func(vm *VM, t value.Value, a []value.Value) (value.Value, error) {
			return vm.dateSetDateFields("Date.prototype.setFullYear", t, a, 0, true)
		},
		"setUTCFullYear":     datePrototypeSetUTCFullYearFn,
		"setYear":            hostDateSetYear,
		"toString":           dateStringFn("toString", (*VM).dateToString),
		"toDateString":       dateStringFn("toDateString", (*VM).dateToDateString),
		"toTimeString":       dateStringFn("toTimeString", (*VM).dateToTimeString),
		"toLocaleString":     dateToLocaleFn("Date.prototype.toLocaleString", "any", "all", (*VM).dateToString),
		"toLocaleDateString": dateToLocaleFn("Date.prototype.toLocaleDateString", "date", "date", (*VM).dateToDateString),
		"toLocaleTimeString": dateToLocaleFn("Date.prototype.toLocaleTimeString", "time", "time", (*VM).dateToTimeString),
		"toUTCString":        datePrototypeToUTCStringFn,
		"toISOString":        datePrototypeToISOStringFn,
		"toJSON":             hostDateToJSON,
		"toTemporalInstant":  hostDateToTemporalInstant,
	}
	if err := vm.defineMethods(dateProto, methods); err != nil {
		return err
	}
	lengths := map[string]int{
		"setMilliseconds": 1, "setUTCMilliseconds": 1, "setSeconds": 2, "setUTCSeconds": 2,
		"setMinutes": 3, "setUTCMinutes": 3, "setHours": 4, "setUTCHours": 4,
		"setDate": 1, "setUTCDate": 1, "setMonth": 2, "setUTCMonth": 2,
		"setFullYear": 3, "setUTCFullYear": 3, "setTime": 1, "setYear": 1, "toJSON": 1,
	}
	for name := range methods { // every other Date method (all getters + the to*String family) has length 0
		if _, ok := lengths[name]; !ok {
			lengths[name] = 0
		}
	}
	if err := vm.setMethodLengths(dateProto.Ref(), lengths); err != nil {
		return err
	}

	// Annex B B.2.3.3: toGMTString is the very same function object as %Date.prototype.toUTCString%, not
	// a second one.
	toUTC, err := vm.getMember(dateProto.Ref(), "toUTCString")
	if err != nil {
		return err
	}
	if err := vm.setHidden(dateProto, "toGMTString", toUTC); err != nil {
		return err
	}

	// Date.prototype[@@toPrimitive] (non-writable, non-enumerable, configurable).
	if vm.symToPrimitive != 0 {
		fn, err := vm.DefineHostFunc(hostDateToPrimitive)
		if err != nil {
			return err
		}
		if err := vm.setFuncName(fn.Ref(), "[Symbol.toPrimitive]"); err != nil {
			return err
		}
		if err := vm.setFuncLength(fn.Ref(), 1); err != nil {
			return err
		}
		if err := vm.appendProp(dateProto.Ref(), vm.symToPrimitive, fn, value.PropConfigurable); err != nil {
			return err
		}
	}
	return nil
}
