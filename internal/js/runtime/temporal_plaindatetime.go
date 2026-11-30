package runtime

// Temporal.PlainDateTime — a calendar date plus a wall-clock time, no zone. Stored in a
// TagTemporalDateTime leaf cell (9 int32 + a calendar id enum). Combines the shared ISO calendar
// (temporal_iso.go), the calendar dispatch (temporal_calendar.go) and time-of-day (temporal_plaintime.go).

import (
	"math/big"

	"github.com/samyfodil/warp/internal/value"
)

type isoDateTime struct {
	isoDate
	wallTime
}

func (vm *VM) readDateTime(cell uint32) isoDateTime {
	return isoDateTime{
		isoDate{vm.readI32(cell, value.DTYearOff), vm.readI32(cell, value.DTMonthOff), vm.readI32(cell, value.DTDayOff)},
		wallTime{vm.readI32(cell, value.DTHourOff), vm.readI32(cell, value.DTMinuteOff), vm.readI32(cell, value.DTSecondOff),
			vm.readI32(cell, value.DTMilliOff), vm.readI32(cell, value.DTMicroOff), vm.readI32(cell, value.DTNanoOff)},
	}
}

func (vm *VM) dtCal(cell uint32) calID { return calID(vm.readI32(cell, value.DTCalOff)) }

func (vm *VM) writeDateTime(cell uint32, dt isoDateTime, cal calID) {
	vm.writeI32(cell, value.DTYearOff, dt.year)
	vm.writeI32(cell, value.DTMonthOff, dt.month)
	vm.writeI32(cell, value.DTDayOff, dt.day)
	vm.writeI32(cell, value.DTHourOff, dt.hour)
	vm.writeI32(cell, value.DTMinuteOff, dt.minute)
	vm.writeI32(cell, value.DTSecondOff, dt.second)
	vm.writeI32(cell, value.DTMilliOff, dt.ms)
	vm.writeI32(cell, value.DTMicroOff, dt.us)
	vm.writeI32(cell, value.DTNanoOff, dt.ns)
	vm.writeI32(cell, value.DTCalOff, int(cal))
}

func (vm *VM) createPlainDateTime(dt isoDateTime, cal calID) (value.Value, error) {
	if !isValidISODate(dt.isoDate) || !isValidTime(dt.wallTime) || !isoDateTimeWithinLimits(dt) {
		return value.Undefined, vm.throwRange("date-time out of range")
	}
	obj, cell, err := vm.newTemporal(tkDateTime, value.TagTemporalDateTime, value.DTBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeDateTime(cell, dt, cal)
	return obj, nil
}

// isoDateTimeWithinLimits is ISODateTimeWithinLimits: the epoch nanoseconds must lie STRICTLY between
// nsMinInstant - nsPerDay and nsMaxInstant + nsPerDay. The bound is on the instant, not the date, as
// the time-of-day can pull a date one day past the PlainDate limit back; both ends are exclusive.
//
// With 0 ≤ timeOfDay < nsPerDay this reduces to a comparison on epoch days:
//   - ns > -100000001 days  ⟺  epochDays > -100000001, or epochDays = -100000001 with a nonzero time.
//   - ns <  100000001 days  ⟺  epochDays ≤ 100000000.
func isoDateTimeWithinLimits(dt isoDateTime) bool {
	ed := daysFromCivil(dt.year, dt.month, dt.day)
	switch {
	case ed > 100000000 || ed < -100000001:
		return false
	case ed == -100000001:
		return timeNsOfDay(dt.wallTime) > 0
	}
	return true
}

// ── construction ─────────────────────────────────────────────────────────────────────

func hostPlainDateTimeCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNew("PlainDateTime"); err != nil {
		return value.Undefined, err
	}
	// Only isoYear/isoMonth/isoDay are required. An OMITTED time component is 0 and must not be
	// coerced, or `new Temporal.PlainDateTime(2000, 5, 2, 12)` would be a RangeError on NaN.
	parts := [9]int{}
	for i := 0; i < 9; i++ {
		if i >= 3 && arg(args, i) == value.Undefined {
			continue
		}
		n, err := vm.toIntegerWithTruncation(arg(args, i))
		if err != nil {
			return value.Undefined, err
		}
		parts[i] = int(n)
	}
	cal, err := vm.toTemporalCalendar(arg(args, 9))
	if err != nil {
		return value.Undefined, err
	}
	dt := isoDateTime{isoDate{parts[0], parts[1], parts[2]}, wallTime{parts[3], parts[4], parts[5], parts[6], parts[7], parts[8]}}
	if !isValidISODate(dt.isoDate) || !isValidTime(dt.wallTime) || !isoDateTimeWithinLimits(dt) {
		return value.Undefined, vm.throwRange("date-time out of range")
	}
	cell, err := vm.attachTemporal(this, value.TagTemporalDateTime, value.DTBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeDateTime(cell, dt, cal)
	return value.Undefined, nil
}

func hostPlainDateTimeFrom(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.toTemporalDateTime(arg(args, 0), arg(args, 1))
}

func (vm *VM) toTemporalDateTime(item, options value.Value) (value.Value, error) {
	if cell, ok := vm.temporalCell(item, value.TagTemporalDateTime); ok {
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createPlainDateTime(vm.readDateTime(cell), vm.dtCal(cell))
	}
	if cell, ok := vm.temporalCell(item, value.TagTemporalDate); ok {
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createPlainDateTime(isoDateTime{vm.readDate(cell), wallTime{}}, vm.dateCal(cell))
	}
	if cell, ok := vm.temporalCell(item, value.TagTemporalZonedDateTime); ok {
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createPlainDateTime(vm.zdtToDateTime(cell), vm.zdtCal(cell))
	}
	if item.IsObjectLike() {
		cal, err := vm.toTemporalCalendarField(item.Ref())
		if err != nil {
			return value.Undefined, err
		}
		c := calendarOf(cal)
		pf, err := vm.prepareCalendarFields(item.Ref(), c, calExtras{time: true}, wallTime{})
		if err != nil {
			return value.Undefined, err
		}
		df, tf := pf.calFields, pf.time
		opts, err := vm.getOptionsObject(options)
		if err != nil {
			return value.Undefined, err
		}
		overflow, err := vm.toTemporalOverflow(opts)
		if err != nil {
			return value.Undefined, err
		}
		d, err := vm.calDateFromFields(c, df, isoDate{}, false, false, overflow)
		if err != nil {
			return value.Undefined, err
		}
		t, err := vm.regulateTime(tf, overflow)
		if err != nil {
			return value.Undefined, err
		}
		return vm.createPlainDateTime(isoDateTime{d, t}, cal)
	}
	if item.IsString() || item.IsStringConst() {
		p, err := vm.parseISODateTime(vm.toString(item))
		if err != nil {
			return value.Undefined, err
		}
		if p.hasZ {
			return value.Undefined, vm.throwRange("a PlainDateTime string may not have a UTC (Z) designator")
		}
		cal, err := vm.toTemporalCalendarString(p.calendar)
		if err != nil {
			return value.Undefined, err
		}
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createPlainDateTime(isoDateTime{p.date, p.time}, cal)
	}
	return value.Undefined, vm.throwType("cannot convert value to a Temporal.PlainDateTime")
}

// ── getters ──────────────────────────────────────────────────────────────────────────

// dtGetter adapts a shared calendar-date getter to a PlainDateTime receiver.
func dtGetter(f calGetter) HostFunc {
	return func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
		cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "get PlainDateTime field")
		if err != nil {
			return value.Undefined, err
		}
		return f(vm, calendarOf(vm.dtCal(cell)), vm.readDateTime(cell).isoDate)
	}
}

// dtTimeGetter is the time-of-day half of the field surface, which no calendar touches.
func dtTimeGetter(f func(dt isoDateTime) value.Value) HostFunc {
	return func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
		cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "get PlainDateTime field")
		if err != nil {
			return value.Undefined, err
		}
		return f(vm.readDateTime(cell)), nil
	}
}

// ── methods ────────────────────────────────────────────────────────────────────────

func hostPlainDateTimeWith(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.with")
	if err != nil {
		return value.Undefined, err
	}
	v := arg(args, 0)
	if !v.IsObjectLike() {
		return value.Undefined, vm.throwType("with() requires an object")
	}
	if err := vm.rejectCalendarOrTimeZone(v.Ref()); err != nil {
		return value.Undefined, err
	}
	cur := vm.readDateTime(cell)
	cal := vm.dtCal(cell)
	c := calendarOf(cal)
	pf, err := vm.prepareCalendarFields(v.Ref(), c, calExtras{time: true}, cur.wallTime)
	if err != nil {
		return value.Undefined, err
	}
	df, tf, anyTime := pf.calFields, pf.time, pf.hasTime
	anyDate := df.hasYear || df.hasMonth || df.hasMonthCode || df.hasDay || df.hasEra || df.hasEraYear
	if !anyDate && !anyTime {
		return value.Undefined, vm.throwType("with() requires at least one field")
	}
	opts, err := vm.getOptionsObject(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	overflow, err := vm.toTemporalOverflow(opts)
	if err != nil {
		return value.Undefined, err
	}
	d, err := vm.calDateFromFields(c, df, cur.isoDate, true, anyTime, overflow) // time fields already counted above
	if err != nil {
		return value.Undefined, err
	}
	t, err := vm.regulateTime(tf, overflow)
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainDateTime(isoDateTime{d, t}, cal)
}

func hostPlainDateTimeWithPlainTime(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.withPlainTime")
	if err != nil {
		return value.Undefined, err
	}
	dt := vm.readDateTime(cell)
	t := wallTime{}
	if a := arg(args, 0); a != value.Undefined {
		tv, terr := vm.toTemporalTime(a, value.Undefined)
		if terr != nil {
			return value.Undefined, terr
		}
		tc, _ := vm.temporalCell(tv, value.TagTemporalTime)
		t = vm.readTime(tc)
	}
	return vm.createPlainDateTime(isoDateTime{dt.isoDate, t}, vm.dtCal(cell))
}

func hostPlainDateTimeWithCalendar(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.withCalendar")
	if err != nil {
		return value.Undefined, err
	}
	cal, err := vm.toTemporalCalendarIdentifier(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainDateTime(vm.readDateTime(cell), cal)
}

func plainDateTimeAddSub(vm *VM, this value.Value, args []value.Value, subtract bool) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.add")
	if err != nil {
		return value.Undefined, err
	}
	durV, err := vm.toTemporalDuration(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	dCell, _ := vm.temporalCell(durV, value.TagTemporalDuration)
	dur := vm.readDur(dCell)
	if subtract {
		dur = negateDur(dur)
	}
	opts, err := vm.getOptionsObject(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	overflow, err := vm.toTemporalOverflow(opts)
	if err != nil {
		return value.Undefined, err
	}
	dt := vm.readDateTime(cell)
	cal := vm.dtCal(cell)
	out, err := vm.addDateTime(dt, dur, cal, overflow)
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainDateTime(out, cal)
}

// addDateTime adds a duration: add the time portion (with whole-day carry), then add the calendar+day part.
func (vm *VM) addDateTime(dt isoDateTime, dur durFields, cal calID, overflow string) (isoDateTime, error) {
	timeNs := new(big.Int).Add(big.NewInt(timeNsOfDay(dt.wallTime)),
		durTimeNanos(durFields{hours: dur.hours, minutes: dur.minutes, seconds: dur.seconds, ms: dur.ms, us: dur.us, ns: dur.ns}))
	dayCarry, t := balanceTimeFromNs(timeNs)
	d, err := vm.calAddDate(calendarOf(cal), dt.isoDate, int(dur.years), int(dur.months), int(dur.weeks), int(dur.days)+int(dayCarry), overflow)
	if err != nil {
		return isoDateTime{}, err
	}
	return isoDateTime{d, t}, nil
}

func hostPlainDateTimeAdd(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return plainDateTimeAddSub(vm, this, args, false)
}
func hostPlainDateTimeSubtract(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return plainDateTimeAddSub(vm, this, args, true)
}

func plainDateTimeDiff(vm *VM, this value.Value, args []value.Value, since bool) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.until")
	if err != nil {
		return value.Undefined, err
	}
	otherV, err := vm.toTemporalDateTime(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(otherV, value.TagTemporalDateTime)
	cal := vm.dtCal(cell)
	if err := vm.requireSameCalendar(cal, vm.dtCal(oCell)); err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	// GetDifferenceSettings reads ALL FOUR options (largestUnit, roundingIncrement, roundingMode,
	// smallestUnit) BEFORE any algorithmic validation.
	largest, err := vm.getTemporalUnit(opts, "largestUnit", uAuto, true)
	if err != nil {
		return value.Undefined, err
	}
	inc, err := vm.getRoundingIncrement(opts)
	if err != nil {
		return value.Undefined, err
	}
	mode, err := vm.toRoundingMode(opts, "trunc")
	if err != nil {
		return value.Undefined, err
	}
	smallest, err := vm.getTemporalUnit(opts, "smallestUnit", uNanosecond, false)
	if err != nil {
		return value.Undefined, err
	}
	if largest == uAuto {
		largest = largerUnit(uDay, smallest)
	}
	if smallest > largest {
		return value.Undefined, vm.throwRange("smallestUnit is larger than largestUnit")
	}
	if err := vm.validateRoundingIncrement(smallest, inc); err != nil {
		return value.Undefined, err
	}
	dt1, dt2 := vm.readDateTime(cell), vm.readDateTime(oCell)
	f := vm.differenceISODateTime(dt1, dt2, cal, largest)
	if smallest != uNanosecond || inc != 1 {
		rel := relTo{kind: relPlainDate, date: dt1.isoDate, baseTimeNs: timeNsOfDay(dt1.wallTime), cal: cal}
		if since {
			mode = negateRoundingMode(mode)
		}
		f, err = vm.roundRelativeDuration(rel, f, largest, smallest, inc, mode)
		if err != nil {
			return value.Undefined, err
		}
	}
	if since {
		f = negateDur(f)
	}
	return vm.createDuration(f)
}

// differenceISODateTime computes dt2 - dt1 as a duration up to largestUnit, borrowing a day when the
// time-of-day difference opposes the date direction.
func (vm *VM) differenceISODateTime(dt1, dt2 isoDateTime, cal calID, largest tunit) durFields {
	t := timeNsOfDay(dt2.wallTime) - timeNsOfDay(dt1.wallTime)
	dateCmp := compareISO(dt1.isoDate, dt2.isoDate)
	adj := dt2.isoDate
	switch {
	case t < 0 && dateCmp < 0: // dt2 date after dt1 but earlier time → borrow one day
		adj = isoFromCivilDays(daysFromCivil(dt2.year, dt2.month, dt2.day) - 1)
		t += 86_400_000_000_000
	case t > 0 && dateCmp > 0: // dt2 date before dt1 but later time → borrow forward
		adj = isoFromCivilDays(daysFromCivil(dt2.year, dt2.month, dt2.day) + 1)
		t -= 86_400_000_000_000
	}
	if largest >= uDay {
		y, mo, w, dd := calDateUntil(calendarOf(cal), dt1.isoDate, adj, largest)
		tf := balanceTimeToFields(big.NewInt(t), uHour)
		tf.years, tf.months, tf.weeks, tf.days = float64(y), float64(mo), float64(w), float64(dd)
		return tf
	}
	// largestUnit is a time unit: roll the whole date difference into nanoseconds.
	//
	// The day→nanosecond product must be formed in big.Int: int64 overflows past 106752 days, silently.
	dayDiff := daysFromCivil(adj.year, adj.month, adj.day) - daysFromCivil(dt1.year, dt1.month, dt1.day)
	total := new(big.Int).Mul(big.NewInt(int64(dayDiff)), big.NewInt(86_400_000_000_000))
	total.Add(total, big.NewInt(t))
	return balanceTimeToFields(total, largest)
}

func hostPlainDateTimeUntil(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return plainDateTimeDiff(vm, this, args, false)
}
func hostPlainDateTimeSince(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return plainDateTimeDiff(vm, this, args, true)
}

func hostPlainDateTimeRound(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.round")
	if err != nil {
		return value.Undefined, err
	}
	ro := arg(args, 0)
	if ro == value.Undefined {
		return value.Undefined, vm.throwType("round() requires a smallestUnit")
	}
	var opts uint32
	var smallest tunit
	if ro.IsString() || ro.IsStringConst() {
		u, ok := unitNames[vm.toString(ro)]
		if !ok {
			return value.Undefined, vm.throwRange("invalid smallestUnit")
		}
		smallest = u
	} else {
		opts, err = vm.getOptionsObject(ro)
		if err != nil {
			return value.Undefined, err
		}
	}
	// roundingIncrement, roundingMode, smallestUnit — alphabetical, all read before any validation.
	inc, err := vm.getRoundingIncrement(opts)
	if err != nil {
		return value.Undefined, err
	}
	mode, err := vm.toRoundingMode(opts, "halfExpand")
	if err != nil {
		return value.Undefined, err
	}
	if opts != 0 {
		if smallest, err = vm.getTemporalUnit(opts, "smallestUnit", uNone, false); err != nil {
			return value.Undefined, err
		}
	}
	if smallest == uNone || smallest > uDay {
		return value.Undefined, vm.throwRange("invalid smallestUnit for PlainDateTime.round")
	}
	if err := vm.validateRoundIncrement(smallest, inc); err != nil {
		return value.Undefined, err
	}
	dt := vm.readDateTime(cell)
	dayNs := big.NewInt(int64(daysFromCivil(dt.year, dt.month, dt.day))*0 + 0) // placeholder
	_ = dayNs
	// round the time-of-day, carrying whole days into the date
	total := big.NewInt(timeNsOfDay(dt.wallTime))
	scale := incrementNanos(smallest, inc)
	rounded := roundToIncrement(total, scale, mode)
	dayCarry, t := balanceTimeFromNs(rounded)
	d := dt.isoDate
	if dayCarry != 0 {
		d = isoFromCivilDays(daysFromCivil(d.year, d.month, d.day) + int(dayCarry))
	}
	return vm.createPlainDateTime(isoDateTime{d, t}, vm.dtCal(cell))
}

func hostPlainDateTimeEquals(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.equals")
	if err != nil {
		return value.Undefined, err
	}
	otherV, err := vm.toTemporalDateTime(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(otherV, value.TagTemporalDateTime)
	return boolv(vm.readDateTime(cell) == vm.readDateTime(oCell) && vm.dtCal(cell) == vm.dtCal(oCell)), nil
}

func compareDateTime(a, b isoDateTime) int {
	if c := compareISO(a.isoDate, b.isoDate); c != 0 {
		return c
	}
	ta, tb := timeNsOfDay(a.wallTime), timeNsOfDay(b.wallTime)
	switch {
	case ta < tb:
		return -1
	case ta > tb:
		return 1
	}
	return 0
}

func hostPlainDateTimeCompare(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	aV, err := vm.toTemporalDateTime(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	bV, err := vm.toTemporalDateTime(arg(args, 1), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	aCell, _ := vm.temporalCell(aV, value.TagTemporalDateTime)
	bCell, _ := vm.temporalCell(bV, value.TagTemporalDateTime)
	return num(compareDateTime(vm.readDateTime(aCell), vm.readDateTime(bCell))), nil
}

func hostPlainDateTimeToPlainDate(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.toPlainDate")
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainDate(vm.readDateTime(cell).isoDate, vm.dtCal(cell))
}

// hostPlainDateTimeToZonedDateTime implements PlainDateTime.prototype.toZonedDateTime(timeZone, options):
// the wall-clock date-time is resolved in the given zone (disambiguation option, default compatible).
func hostPlainDateTimeToZonedDateTime(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.toZonedDateTime")
	if err != nil {
		return value.Undefined, err
	}
	tzId, err := vm.toTemporalTimeZoneId(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	disamb, err := vm.getStringOption(opts, "disambiguation", []string{"compatible", "earlier", "later", "reject"}, "compatible")
	if err != nil {
		return value.Undefined, err
	}
	epochNs, derr := vm.disambiguate(tzId, vm.readDateTime(cell), disamb)
	if derr != nil {
		return value.Undefined, derr
	}
	return vm.createZonedDateTime(epochNs, tzId, vm.dtCal(cell))
}

func hostPlainDateTimeToPlainTime(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.toPlainTime")
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainTime(vm.readDateTime(cell).wallTime)
}

func hostPlainDateTimeToPlainYearMonth(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.toPlainYearMonth")
	if err != nil {
		return value.Undefined, err
	}
	cal := vm.dtCal(cell)
	c := calendarOf(cal)
	cd := c.toCal(vm.readDateTime(cell).isoDate)
	return vm.createYearMonth(c.yearMonthRef(cd.year, cd.month), cal)
}

func hostPlainDateTimeToPlainMonthDay(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.toPlainMonthDay")
	if err != nil {
		return value.Undefined, err
	}
	cal := vm.dtCal(cell)
	ref, err := vm.calMonthDayOf(calendarOf(cal), vm.readDateTime(cell).isoDate)
	if err != nil {
		return value.Undefined, err
	}
	return vm.createMonthDay(ref, cal)
}

func hostPlainDateTimeToString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.toString")
	if err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	// calendarName, fractionalSecondDigits, roundingMode, smallestUnit — alphabetical, and the
	// smallestUnit validation (a date unit is illegal here) comes only after all four have been read.
	cal, err := vm.calendarNameOption(opts, vm.dtCal(cell))
	if err != nil {
		return value.Undefined, err
	}
	digits, mode, err := vm.readTimeStringOptions(opts)
	if err != nil {
		return value.Undefined, err
	}
	su, err := vm.getTemporalUnit(opts, "smallestUnit", uNone, false)
	if err != nil {
		return value.Undefined, err
	}
	if digits, err = vm.resolveTimePrecision(su, digits); err != nil {
		return value.Undefined, err
	}
	dt := vm.readDateTime(cell)
	if digits >= 0 || mode != "trunc" {
		total := roundToIncrement(big.NewInt(timeNsOfDay(dt.wallTime)), timePrecisionIncrement(digits), mode)
		dayCarry, t := balanceTimeFromNs(total)
		dt.wallTime = t
		if dayCarry != 0 {
			dt.isoDate = isoFromCivilDays(daysFromCivil(dt.year, dt.month, dt.day) + int(dayCarry))
		}
		// "If ISODateTimeWithinLimits(result) is false, throw a RangeError" — rounding is the one
		// operation that can move a REPRESENTABLE date-time off either end of the range without any
		// arithmetic: -271821-04-19T00:00:00.001 truncates down to a midnight that is out of range, and
		// 275760-09-13T23:59:59.999 half-expands up into 275760-09-14.
		if !isoDateTimeWithinLimits(dt) {
			return value.Undefined, vm.throwRange("date-time out of range after rounding")
		}
	}
	return vm.AllocString(formatISODate(dt.isoDate) + "T" + formatPlainTime(dt.wallTime, digits) + cal)
}

func hostPlainDateTimeToJSON(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.toJSON")
	if err != nil {
		return value.Undefined, err
	}
	dt := vm.readDateTime(cell)
	return vm.AllocString(formatISODate(dt.isoDate) + "T" + formatPlainTime(dt.wallTime, -1))
}

func hostPlainDateTimeValueOf(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, vm.throwType("Temporal.PlainDateTime.prototype.valueOf is not supported; use compare or equals")
}

// ── install ────────────────────────────────────────────────────────────────────────

func (vm *VM) installTemporalPlainDateTime(ns value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	ctor, err := vm.installTemporalCtor(ns, "PlainDateTime", tkDateTime, proto, hostPlainDateTimeCtor, 3,
		map[string]HostFunc{"from": hostPlainDateTimeFrom, "compare": hostPlainDateTimeCompare})
	if err != nil {
		return err
	}
	if err := vm.setMethodLengths(ctor.Ref(), map[string]int{"from": 1, "compare": 2}); err != nil {
		return err
	}
	getters := calGetters(dtGetter, calDateGetters) // the shared calendar-date surface
	for name, f := range map[string]func(dt isoDateTime) value.Value{
		"hour":        func(dt isoDateTime) value.Value { return num(dt.hour) },
		"minute":      func(dt isoDateTime) value.Value { return num(dt.minute) },
		"second":      func(dt isoDateTime) value.Value { return num(dt.second) },
		"millisecond": func(dt isoDateTime) value.Value { return num(dt.ms) },
		"microsecond": func(dt isoDateTime) value.Value { return num(dt.us) },
		"nanosecond":  func(dt isoDateTime) value.Value { return num(dt.ns) },
	} {
		getters[name] = dtTimeGetter(f)
	}
	if err := vm.installGetters(proto.Ref(), getters); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"with": hostPlainDateTimeWith, "withPlainTime": hostPlainDateTimeWithPlainTime,
		"withCalendar": hostPlainDateTimeWithCalendar,
		"add":          hostPlainDateTimeAdd, "subtract": hostPlainDateTimeSubtract,
		"until": hostPlainDateTimeUntil, "since": hostPlainDateTimeSince, "round": hostPlainDateTimeRound,
		"equals": hostPlainDateTimeEquals, "toPlainDate": hostPlainDateTimeToPlainDate,
		"toZonedDateTime": hostPlainDateTimeToZonedDateTime,
		"toPlainTime":     hostPlainDateTimeToPlainTime, "toString": hostPlainDateTimeToString,
		"toPlainYearMonth": hostPlainDateTimeToPlainYearMonth, "toPlainMonthDay": hostPlainDateTimeToPlainMonthDay,
		"toJSON": hostPlainDateTimeToJSON, "toLocaleString": hostPlainDateTimeToLocaleString,
		"valueOf": hostPlainDateTimeValueOf,
	}); err != nil {
		return err
	}
	return vm.setMethodLengths(proto.Ref(), map[string]int{
		"with": 1, "withPlainTime": 0, "withCalendar": 1, "add": 1, "subtract": 1,
		"until": 1, "since": 1, "round": 1, "equals": 1, "toPlainDate": 0, "toPlainTime": 0,
		"toZonedDateTime": 1, "toPlainYearMonth": 0, "toPlainMonthDay": 0,
		"toString": 0, "toJSON": 0, "toLocaleString": 0, "valueOf": 0,
	})
}
