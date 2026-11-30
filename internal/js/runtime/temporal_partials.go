package runtime

// Temporal.PlainYearMonth and Temporal.PlainMonthDay — calendar "partials" that carry a reference ISO
// day (YearMonth) or year (MonthDay) so arithmetic and ordering are well defined. Each also carries its
// calendar id enum; the stored reference date is the calendar's month start mapped back to ISO.

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

// ── PlainYearMonth ──────────────────────────────────────────────────────────────────

// a YearMonth's ISO fields: year, month, and a reference day (default 1).
func (vm *VM) readYearMonth(cell uint32) isoDate {
	return isoDate{vm.readI32(cell, value.YMYearOff), vm.readI32(cell, value.YMMonthOff), vm.readI32(cell, value.YMRefDayOff)}
}

// ymCal reads a PlainYearMonth cell's calendar id.
func (vm *VM) ymCal(cell uint32) calID { return calID(vm.readI32(cell, value.YMCalOff)) }

// A year-month is bounded by its MONTH, not by its reference day's date: the first and last
// representable months lie partly outside the PlainDate range.
func (vm *VM) createYearMonth(d isoDate, cal calID) (value.Value, error) {
	if !isValidISODate(d) || !isoYearMonthWithinLimits(d) {
		return value.Undefined, vm.throwRange("year-month out of range")
	}
	obj, cell, err := vm.newTemporal(tkYearMonth, value.TagTemporalYearMonth, value.YMBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeI32(cell, value.YMYearOff, d.year)
	vm.writeI32(cell, value.YMMonthOff, d.month)
	vm.writeI32(cell, value.YMRefDayOff, d.day)
	vm.writeI32(cell, value.YMCalOff, int(cal))
	return obj, nil
}

func hostYearMonthCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNew("PlainYearMonth"); err != nil {
		return value.Undefined, err
	}
	y, err := vm.toIntegerWithTruncation(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	m, err := vm.toIntegerWithTruncation(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	cal, err := vm.toTemporalCalendar(arg(args, 2))
	if err != nil {
		return value.Undefined, err
	}
	refDay := 1.0
	if arg(args, 3) != value.Undefined {
		refDay, err = vm.toIntegerWithTruncation(arg(args, 3))
		if err != nil {
			return value.Undefined, err
		}
	}
	d := isoDate{int(y), int(m), int(refDay)}
	if !isValidISODate(d) || !isoYearMonthWithinLimits(d) {
		return value.Undefined, vm.throwRange("year-month out of range")
	}
	cell, err := vm.attachTemporal(this, value.TagTemporalYearMonth, value.YMBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeI32(cell, value.YMYearOff, d.year)
	vm.writeI32(cell, value.YMMonthOff, d.month)
	vm.writeI32(cell, value.YMRefDayOff, d.day)
	vm.writeI32(cell, value.YMCalOff, int(cal))
	return value.Undefined, nil
}

func hostYearMonthFrom(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.toTemporalYearMonth(arg(args, 0), arg(args, 1))
}

func (vm *VM) toTemporalYearMonth(item, options value.Value) (value.Value, error) {
	if cell, ok := vm.temporalCell(item, value.TagTemporalYearMonth); ok {
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createYearMonth(vm.readYearMonth(cell), vm.ymCal(cell))
	}
	if item.IsObjectLike() {
		cal, err := vm.toTemporalCalendarField(item.Ref())
		if err != nil {
			return value.Undefined, err
		}
		c := calendarOf(cal)
		pf, err := vm.prepareCalendarFields(item.Ref(), c, calExtras{noDay: true}, wallTime{})
		if err != nil {
			return value.Undefined, err
		}
		f := pf.calFields
		opts, err := vm.getOptionsObject(options)
		if err != nil {
			return value.Undefined, err
		}
		overflow, err := vm.toTemporalOverflow(opts)
		if err != nil {
			return value.Undefined, err
		}
		f.hasDay, f.day = true, 1 // the reference day is always the calendar month's first
		d, err := vm.calDateFromFields(c, f, isoDate{day: 1}, false, false, overflow)
		if err != nil {
			return value.Undefined, err
		}
		cd := c.toCal(d)
		return vm.createYearMonth(c.yearMonthRef(cd.year, cd.month), cal)
	}
	if item.IsString() || item.IsStringConst() {
		p, cal, err := vm.parseISOYearMonth(vm.toString(item))
		if err != nil {
			return value.Undefined, err
		}
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		// ISODateToFields + CalendarYearMonthFromFields: the string names a DAY, and the calendar year-month
		// that day falls in is not the ISO one ("2024-06-08[u-ca=islamic-civil]" is AH 1445-M12). For
		// iso8601 and gregory yearMonthRef is that ISO month's first day, so nothing moves.
		c := calendarOf(cal)
		cd := c.toCal(p)
		return vm.createYearMonth(c.yearMonthRef(cd.year, cd.month), cal)
	}
	return value.Undefined, vm.throwType("cannot convert value to a Temporal.PlainYearMonth")
}

var isoYearMonthRe = regexp.MustCompile(`^([+-]\d{6}|\d{4})-?(\d{2})(?:-?(\d{2}))?((?:\[[^\]]*\])*)$`)

func (vm *VM) parseISOYearMonth(s string) (isoDate, calID, error) {
	// a full date-time string is also accepted (use its year-month, reference day 1)
	if m := isoYearMonthRe.FindStringSubmatch(s); m != nil {
		annot, err := vm.parseAnnotationCalendar(m[4])
		if err != nil {
			return isoDate{}, 0, err
		}
		// DateSpecYearMonth — the day-less short form — accepts ONLY the ISO calendar: without a day there is
		// nothing to locate in another calendar. The full annotated-date form below carries any calendar.
		if m[3] == "" && !isISOCalendarID(annot) {
			return isoDate{}, 0, vm.throwRange("a year-month string cannot name the " + annot + " calendar")
		}
		cal, err := vm.toTemporalCalendarString(annot)
		if err != nil {
			return isoDate{}, 0, err
		}
		if strings.HasPrefix(m[1], "-") && strings.Trim(m[1], "-0") == "" {
			return isoDate{}, 0, vm.throwRange("the extended year -000000 is not allowed")
		}
		y, _ := strconv.Atoi(strings.TrimPrefix(m[1], "+"))
		mo, _ := strconv.Atoi(m[2])
		// The DAY is carried out: the caller needs it to ask which CALENDAR year-month the string names.
		// The short form has none and is ISO-only, so day 1 is the answer.
		day := 1
		if m[3] != "" {
			day, _ = strconv.Atoi(m[3])
		}
		d := isoDate{y, mo, day}
		if !isValidISODate(d) {
			return isoDate{}, 0, vm.throwRange("year-month out of range")
		}
		return d, cal, nil
	}
	// A year-month's range is checked by createYearMonth with isoYearMonthWithinLimits, and the
	// spelled-out date-time may legitimately sit outside the PlainDateTime range at either end.
	p, err := vm.parseISODateTime(s)
	if err != nil {
		return isoDate{}, 0, err
	}
	if p.hasZ {
		return isoDate{}, 0, vm.throwRange("a PlainYearMonth string may not have a UTC (Z) designator")
	}
	cal, err := vm.toTemporalCalendarString(p.calendar)
	if err != nil {
		return isoDate{}, 0, err
	}
	return p.date, cal, nil
}

// ymGetter adapts a shared calendar-date getter to a PlainYearMonth receiver.
func ymGetter(f calGetter) HostFunc {
	return func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
		cell, err := vm.requireTemporal(this, value.TagTemporalYearMonth, "get PlainYearMonth field")
		if err != nil {
			return value.Undefined, err
		}
		return f(vm, calendarOf(vm.ymCal(cell)), vm.readYearMonth(cell))
	}
}

func hostYearMonthWith(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalYearMonth, "PlainYearMonth.prototype.with")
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
	cal := vm.ymCal(cell)
	c := calendarOf(cal)
	// « YEAR, MONTH, MONTH-CODE », PARTIAL — `day` is not in a year-month's field set, so it is neither
	// read nor rejected: `ym.with({year: 2019, get day(){ throw }})` must not invoke that getter.
	pf, err := vm.prepareCalendarFields(v.Ref(), c, calExtras{noDay: true}, wallTime{})
	if err != nil {
		return value.Undefined, err
	}
	f := pf.calFields
	opts, err := vm.getOptionsObject(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	overflow, err := vm.toTemporalOverflow(opts)
	if err != nil {
		return value.Undefined, err
	}
	ccur := c.toCal(vm.readYearMonth(cell))
	d, err := vm.calDateFromFields(c, f, c.yearMonthRef(ccur.year, ccur.month), true, false, overflow)
	if err != nil {
		return value.Undefined, err
	}
	cd := c.toCal(d)
	return vm.createYearMonth(c.yearMonthRef(cd.year, cd.month), cal)
}

func yearMonthAddSub(vm *VM, this value.Value, args []value.Value, subtract bool) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalYearMonth, "PlainYearMonth.prototype.add")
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
	// A year-month has no smaller unit to carry into, so a duration with any nonzero unit below month is
	// rejected (`add/argument-lower-units.js`).
	if dur.weeks != 0 || dur.days != 0 || dur.hours != 0 || dur.minutes != 0 || dur.seconds != 0 ||
		dur.ms != 0 || dur.us != 0 || dur.ns != 0 {
		return value.Undefined, vm.throwRange("a Duration with units below months cannot be added to a PlainYearMonth")
	}
	cur := vm.readYearMonth(cell)
	cal := vm.ymCal(cell)
	c := calendarOf(cal)
	// Land on the first or last day of the CALENDAR month. That intermediate is a real PlainDate, so it must
	// be REPRESENTABLE: `new Temporal.PlainYearMonth(-271821, 4).add({months: 1})` is a RangeError because
	// the month's first day is before the earliest PlainDate.
	ccur := c.toCal(cur)
	start := ccur
	start.day = 1
	if !isoDateWithinLimits(c.toISODate(start)) {
		return value.Undefined, vm.throwRange("date out of range")
	}
	// A negative duration then walks that start to the LAST day of the month (first of the next − 1),
	// which the spec only ASSERTS in range, so it is not re-checked: 275760-09 minus a month is fine.
	if durationSign(dur) < 0 {
		start.day = c.monthLength(ccur.year, ccur.month)
	}
	// The date add is CONSTRAIN, never the caller's overflow: `overflow` belongs to the year-month the
	// result is read back as, and the intermediate day is the engine's choice (a negative duration's LAST
	// day is the one most likely missing a year away: 2019-02-29). PlainYearMonth/prototype/add/overflow.js:
	// overflow has NO effect in the ISO calendar; it bites only where a calendar year can lack a month the
	// other has (a hebrew leap month), in CalendarYearMonthFromFields below.
	d, err := vm.calAddDate(c, c.toISODate(start), int(dur.years), int(dur.months), 0, 0, "constrain")
	if err != nil {
		return value.Undefined, err
	}
	// The month CODE is what overflow still governs: regulateCalDate tests the ORDINAL, which cannot see
	// the substitution a leap-month calendar makes (hebrew Adar I and Adar are both ordinal 6), so
	// 5782-M05L plus a year must still reject (add/leap-year-hebrew.js).
	if overflow == "reject" && !c.calAddYMKeepsMonth(start, int(dur.years), int(dur.months)) {
		return value.Undefined, vm.throwRange("the " + c.id + " calendar has no such month in the target year")
	}
	// CalendarYearMonthFromFields: the year+month, read back with reference day 1, under the caller's
	// overflow. Day 1 exists in every month, so this only ever rejects a MONTH the result year lacks.
	cd := c.toCal(d)
	ref, err := vm.regulateCalDate(c, calDate{cd.year, cd.month, 1}, overflow)
	if err != nil {
		return value.Undefined, err
	}
	return vm.createYearMonth(ref, cal)
}

func hostYearMonthAdd(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return yearMonthAddSub(vm, this, args, false)
}
func hostYearMonthSubtract(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return yearMonthAddSub(vm, this, args, true)
}

func yearMonthDiff(vm *VM, this value.Value, args []value.Value, since bool) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalYearMonth, "PlainYearMonth.prototype.until")
	if err != nil {
		return value.Undefined, err
	}
	otherV, err := vm.toTemporalYearMonth(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(otherV, value.TagTemporalYearMonth)
	cal := vm.ymCal(cell)
	if err := vm.requireSameCalendar(cal, vm.ymCal(oCell)); err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	// GetDifferenceSettings reads all four options — largestUnit, roundingIncrement, roundingMode,
	// smallestUnit, alphabetical — BEFORE any algorithmic validation.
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
	smallest, err := vm.getTemporalUnit(opts, "smallestUnit", uMonth, false)
	if err != nil {
		return value.Undefined, err
	}
	if largest == uAuto {
		largest = largerUnit(uYear, smallest)
	}
	if smallest < uMonth || largest < uMonth {
		return value.Undefined, vm.throwRange("PlainYearMonth difference units must be months or years")
	}
	// LargerOfTwoTemporalUnits(largestUnit, smallestUnit) must BE largestUnit.
	if smallest > largest {
		return value.Undefined, vm.throwRange("smallestUnit is larger than largestUnit")
	}
	c := calendarOf(cal)
	a, b := vm.readYearMonth(cell), vm.readYearMonth(oCell)
	// ORDER IS LOAD-BEARING. DifferenceTemporalPlainYearMonth returns the zero duration on equal
	// [[ISODate]]s (reference day included, hence compareISO on the whole record) BEFORE building the
	// day-1 dates, which CalendarDateFromFields range-checks: minYearMonth.since(itself) must be PT0S
	// while minYearMonth.since(anything else) must be a RangeError.
	if compareISO(a, b) == 0 {
		return vm.createDuration(durFields{})
	}
	ca, cb := c.toCal(a), c.toCal(b)
	sa, sb := c.yearMonthRef(ca.year, ca.month), c.yearMonthRef(cb.year, cb.month)
	if !isoDateWithinLimits(sa) || !isoDateWithinLimits(sb) {
		return value.Undefined, vm.throwRange("a year-month difference is taken between the first days of the two months, which are outside the representable range")
	}
	y, mo, _, _ := calDateUntil(c, sa, sb, largest)
	f := durFields{years: float64(y), months: float64(mo)}
	if smallest != uMonth || inc != 1 {
		rel := relTo{kind: relPlainDate, date: sa, cal: cal}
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

func hostYearMonthUntil(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return yearMonthDiff(vm, this, args, false)
}
func hostYearMonthSince(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return yearMonthDiff(vm, this, args, true)
}

func hostYearMonthEquals(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalYearMonth, "PlainYearMonth.prototype.equals")
	if err != nil {
		return value.Undefined, err
	}
	otherV, err := vm.toTemporalYearMonth(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(otherV, value.TagTemporalYearMonth)
	return boolv(vm.readYearMonth(cell) == vm.readYearMonth(oCell) && vm.ymCal(cell) == vm.ymCal(oCell)), nil
}

func hostYearMonthCompare(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	aV, err := vm.toTemporalYearMonth(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	bV, err := vm.toTemporalYearMonth(arg(args, 1), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	aCell, _ := vm.temporalCell(aV, value.TagTemporalYearMonth)
	bCell, _ := vm.temporalCell(bV, value.TagTemporalYearMonth)
	// "Return 𝔽(CompareISODate(one.[[ISODate]], two.[[ISODate]]))" — the WHOLE record, as equals() does.
	return num(compareISO(vm.readYearMonth(aCell), vm.readYearMonth(bCell))), nil
}

func hostYearMonthToPlainDate(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalYearMonth, "PlainYearMonth.prototype.toPlainDate")
	if err != nil {
		return value.Undefined, err
	}
	v := arg(args, 0)
	if !v.IsObjectLike() {
		return value.Undefined, vm.throwType("toPlainDate() requires an object with a day")
	}
	dayV, err := vm.getMember(v.Ref(), "day")
	if err != nil {
		return value.Undefined, err
	}
	// PrepareCalendarFields treats an ABSENT (or undefined) key as ~unset~, and CalendarResolveFields
	// reports the missing field as a TypeError, not the numeric coercion.
	if dayV == value.Undefined {
		return value.Undefined, vm.throwType("day is required")
	}
	day, err := vm.toPositiveIntegerWithTruncation(dayV, "day")
	if err != nil {
		return value.Undefined, err
	}
	cal := vm.ymCal(cell)
	c := calendarOf(cal)
	ccur := c.toCal(vm.readYearMonth(cell))
	d, err := vm.regulateCalDate(c, calDate{ccur.year, ccur.month, int(day)}, "constrain")
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainDate(d, cal)
}

// yearMonthString is TemporalYearMonthToString for the given show-calendar mode.
// yearMonthString is TemporalYearMonthToString for the given show-calendar mode.
//
// Step 4's condition is "showCalendar is always or critical, OR the calendar is not iso8601", not "the
// annotation is non-empty": calendarName:"never" on a non-ISO calendar must still print the reference
// DAY, since the year-month is stored as a whole ISO date.
func (vm *VM) yearMonthString(cell uint32, cal calID, show string) (value.Value, error) {
	d := vm.readYearMonth(cell)
	s := formatISOYear(d.year) + "-" + padInt(d.month, 2)
	if show == "always" || show == "critical" || cal != value.CalISO8601 {
		s += "-" + padInt(d.day, 2)
	}
	return vm.AllocString(s + formatCalendarAnnotation(cal, show))
}

func hostYearMonthToString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalYearMonth, "PlainYearMonth.prototype.toString")
	if err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	show, err := vm.calendarNameMode(opts)
	if err != nil {
		return value.Undefined, err
	}
	return vm.yearMonthString(cell, vm.ymCal(cell), show)
}

// toJSON takes NO options: "Return TemporalYearMonthToString(plainYearMonth, ~auto~)", no
// GetOptionsObject step.
func hostYearMonthToJSON(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalYearMonth, "PlainYearMonth.prototype.toJSON")
	if err != nil {
		return value.Undefined, err
	}
	return vm.yearMonthString(cell, vm.ymCal(cell), "auto")
}

func hostYearMonthValueOf(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, vm.throwType("Temporal.PlainYearMonth.prototype.valueOf is not supported")
}

func (vm *VM) installTemporalPlainYearMonth(ns value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	ctor, err := vm.installTemporalCtor(ns, "PlainYearMonth", tkYearMonth, proto, hostYearMonthCtor, 2,
		map[string]HostFunc{"from": hostYearMonthFrom, "compare": hostYearMonthCompare})
	if err != nil {
		return err
	}
	if err := vm.setMethodLengths(ctor.Ref(), map[string]int{"from": 1, "compare": 2}); err != nil {
		return err
	}
	// PlainYearMonth's field list is the year-month subset: no day, dayOf*, or week fields.
	if err := vm.installGetters(proto.Ref(), calGetters(ymGetter, calGetterSubset(
		"era", "eraYear", "year", "month", "monthCode",
		"daysInMonth", "daysInYear", "monthsInYear", "inLeapYear", "calendarId",
	))); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"with": hostYearMonthWith, "add": hostYearMonthAdd, "subtract": hostYearMonthSubtract,
		"until": hostYearMonthUntil, "since": hostYearMonthSince, "equals": hostYearMonthEquals,
		"toPlainDate": hostYearMonthToPlainDate, "toString": hostYearMonthToString,
		"toJSON": hostYearMonthToJSON, "toLocaleString": hostYearMonthToLocaleString, "valueOf": hostYearMonthValueOf,
	}); err != nil {
		return err
	}
	return vm.setMethodLengths(proto.Ref(), map[string]int{
		"with": 1, "add": 1, "subtract": 1, "until": 1, "since": 1, "equals": 1,
		"toPlainDate": 1, "toString": 0, "toJSON": 0, "toLocaleString": 0, "valueOf": 0,
	})
}

// ── PlainMonthDay ────────────────────────────────────────────────────────────────────

const monthDayRefYear = 1972 // a leap year, so 02-29 is representable

// monthDayRefCalYear is the reference year in the CALENDAR's own field space: the calendar year that ISO
// year monthDayRefYear falls in. A PlainMonthDay STORES ISO monthDayRefYear but applies overflow in the
// calendar's field space, so both must use the same year.
//
// For iso8601 and gregory this IS monthDayRefYear. For a year-offset calendar it is not: buddhist 1972 is
// ISO 1429, a common year, so M02/30 would constrain to 28 while the stored ISO 1972 is leap
// (constrain-to-leap-day.js: "should constrain to 29, not 28").
func (c *calendar) monthDayRefCalYear() int { return c.toCal(isoDate{monthDayRefYear, 1, 1}).year }

func (vm *VM) readMonthDay(cell uint32) isoDate {
	return isoDate{vm.readI32(cell, value.MDRefYearOff), vm.readI32(cell, value.MDMonthOff), vm.readI32(cell, value.MDDayOff)}
}

// mdCal reads a PlainMonthDay cell's calendar id.
func (vm *VM) mdCal(cell uint32) calID { return calID(vm.readI32(cell, value.MDCalOff)) }

// createMonthDay is CreateTemporalMonthDay, whose step 1 is the ISODateWithinLimits check. It bites only
// through the 4-argument constructor's referenceISOYear: `new Temporal.PlainMonthDay(9, 14, "iso8601",
// 275760)` is one day past the last representable date.
func (vm *VM) createMonthDay(d isoDate, cal calID) (value.Value, error) {
	if !isValidISODate(d) || !isoDateWithinLimits(d) {
		return value.Undefined, vm.throwRange("month-day out of range")
	}
	obj, cell, err := vm.newTemporal(tkMonthDay, value.TagTemporalMonthDay, value.MDBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeI32(cell, value.MDMonthOff, d.month)
	vm.writeI32(cell, value.MDDayOff, d.day)
	vm.writeI32(cell, value.MDRefYearOff, d.year)
	vm.writeI32(cell, value.MDCalOff, int(cal))
	return obj, nil
}

func hostMonthDayCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNew("PlainMonthDay"); err != nil {
		return value.Undefined, err
	}
	m, err := vm.toIntegerWithTruncation(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	d, err := vm.toIntegerWithTruncation(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	cal, err := vm.toTemporalCalendar(arg(args, 2))
	if err != nil {
		return value.Undefined, err
	}
	refYear := float64(monthDayRefYear)
	if arg(args, 3) != value.Undefined {
		refYear, err = vm.toIntegerWithTruncation(arg(args, 3))
		if err != nil {
			return value.Undefined, err
		}
	}
	// IsValidISODate is step 9; the ISODateWithinLimits bound comes from CreateTemporalMonthDay, which
	// this path open-codes rather than calling (it must attach to `this`, not allocate).
	date := isoDate{int(refYear), int(m), int(d)}
	if !isValidISODate(date) || !isoDateWithinLimits(date) {
		return value.Undefined, vm.throwRange("month-day out of range")
	}
	cell, err := vm.attachTemporal(this, value.TagTemporalMonthDay, value.MDBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeI32(cell, value.MDMonthOff, date.month)
	vm.writeI32(cell, value.MDDayOff, date.day)
	vm.writeI32(cell, value.MDRefYearOff, date.year)
	vm.writeI32(cell, value.MDCalOff, int(cal))
	return value.Undefined, nil
}

func hostMonthDayFrom(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.toTemporalMonthDay(arg(args, 0), arg(args, 1))
}

// monthDayISORef is CalendarMonthDayFromFields + CalendarMonthDayToISOReferenceDate over a COMPLETE
// month-day field record: the stored ISO reference date for the (month, day) `f` names in `c`.
//
// The required-field TypeErrors are the CALLER's (`from` and `with` have different field sets and
// sequence their missing-field checks differently); everything from the year resolution down is shared.
func (vm *VM) monthDayISORef(cal calID, c *calendar, f calFields, hasEraPair bool, overflow string) (isoDate, error) {
	// When no year is given, use the reference leap year so 02-29 is valid; an era+eraYear pair
	// resolves to a year exactly as it does for a full date, and must agree with any bare `year`.
	year, err := vm.resolveCalYear(c, f, hasEraPair, c.monthDayRefCalYear())
	if err != nil {
		return isoDate{}, err
	}
	hasYear := hasEraPair || f.hasYear
	// Bail out on an unrepresentable year BEFORE constraining the month/day.
	//
	// The ISO calendar is a stated special case: CalendarMonthDayToISOReferenceDate feeds the year to
	// RegulateISODate and nothing else, so the year only applies the overflow option (whether M02/29
	// exists), never a range check: {year: -999999, monthCode: "M02", day: 29} constrains to 02-28.
	if cal != value.CalISO8601 && !c.yearRepresentable(year) {
		return isoDate{}, vm.throwRange("year out of range")
	}
	// A month-day is carried as a CODE from here on: a number names different months depending on the
	// year it is read in, so it is resolved against `year` (given or reference) and travels as the code
	// ({year: 5784, monthCode: "M06"} is hebrew ordinal 7).
	month, code := f.month, f.monthCode
	if f.hasMonthCode {
		mc, exact, ok := c.monthFromCode(year, code)
		if !ok {
			return isoDate{}, vm.throwRange("invalid monthCode")
		}
		// CalendarResolveFields: "If fields.[[Month]] is not unset and fields.[[Month]] ≠ month, throw a
		// RangeError" — the two spellings of the month must name the SAME month.
		if f.hasMonth && f.month != mc {
			return isoDate{}, vm.throwRange("month and monthCode disagree")
		}
		month = mc
		// A code that year does not have is the caller's problem only when a year was GIVEN; with no year the
		// code must survive so the reference search can walk back to a year that has it (hebrew M05L is ISO 1970).
		if hasYear && !exact {
			if overflow == "reject" {
				return isoDate{}, vm.throwRange("monthCode '" + code + "' does not occur in that year")
			}
			code = c.calMonthCode(year, month)
		}
	} else {
		if n := c.monthCount(year); month < 1 || month > n {
			if overflow == "reject" {
				return isoDate{}, vm.throwRange("month-day out of range")
			}
			if month < 1 {
				month = 1
			} else {
				month = n
			}
		}
		code = c.calMonthCode(year, month)
	}
	// A GIVEN year decides whether the pair exists and overflow applies against THAT year (gregory
	// {year: 2021, monthCode: "M02", day: 29} constrains to M02-28, rejects under "reject"); the year is
	// then discarded and the reference date is picked from the month-day alone. With no year the pair
	// stands as authored (coptic M13-06 is a real month-day).
	day := f.day
	if hasYear {
		reg, rerr := vm.regulateCalDate(c, calDate{year, month, day}, overflow)
		if rerr != nil {
			return isoDate{}, rerr
		}
		rc := c.toCal(reg)
		month, day = rc.month, rc.day
		code = c.calMonthCode(year, month)
	}
	return vm.calMonthDayRef(c, code, day, overflow)
}

func (vm *VM) toTemporalMonthDay(item, options value.Value) (value.Value, error) {
	if cell, ok := vm.temporalCell(item, value.TagTemporalMonthDay); ok {
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createMonthDay(vm.readMonthDay(cell), vm.mdCal(cell))
	}
	if item.IsObjectLike() {
		cal, err := vm.toTemporalCalendarField(item.Ref())
		if err != nil {
			return value.Undefined, err
		}
		c := calendarOf(cal)
		f, err := vm.readCalendarDateFields(item.Ref(), c)
		if err != nil {
			return value.Undefined, err
		}
		hasEraPair, err := vm.checkEraFields(c, f)
		if err != nil {
			return value.Undefined, err
		}
		if !f.hasDay {
			return value.Undefined, vm.throwType("day is required")
		}
		if !f.hasMonth && !f.hasMonthCode {
			return value.Undefined, vm.throwType("month or monthCode is required")
		}
		// Outside the ISO calendar a month NUMBER names nothing without a year (hebrew 6 is Adar I or Adar),
		// and a monthCode alongside it does not rescue it. It is a TypeError in this phase, since every
		// missing-field TypeError fires before any RangeError.
		if cal != value.CalISO8601 && f.hasMonth && !f.hasYear && !hasEraPair {
			return value.Undefined, vm.throwType("a month-day in the " + c.id +
				" calendar needs a year to interpret `month`; use monthCode instead")
		}
		opts, err := vm.getOptionsObject(options)
		if err != nil {
			return value.Undefined, err
		}
		overflow, err := vm.toTemporalOverflow(opts)
		if err != nil {
			return value.Undefined, err
		}
		ref, err := vm.monthDayISORef(cal, c, f, hasEraPair, overflow)
		if err != nil {
			return value.Undefined, err
		}
		return vm.createMonthDay(ref, cal)
	}
	if item.IsString() || item.IsStringConst() {
		d, cal, err := vm.parseISOMonthDay(vm.toString(item))
		if err != nil {
			return value.Undefined, err
		}
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createMonthDay(d, cal)
	}
	return value.Undefined, vm.throwType("cannot convert value to a Temporal.PlainMonthDay")
}

var isoMonthDayRe = regexp.MustCompile(`^(?:--)?(\d{2})-?(\d{2})((?:\[[^\]]*\])*)$`)

func (vm *VM) parseISOMonthDay(s string) (isoDate, calID, error) {
	if m := isoMonthDayRe.FindStringSubmatch(s); m != nil {
		annot, err := vm.parseAnnotationCalendar(m[3])
		if err != nil {
			return isoDate{}, 0, err
		}
		// DateSpecMonthDay — the year-less short form — accepts ONLY the ISO calendar, as DateSpecYearMonth
		// does; a full annotated date ("2023-01-01[u-ca=hebrew]") is parsed below with any calendar.
		if !isISOCalendarID(annot) {
			return isoDate{}, 0, vm.throwRange("a month-day string cannot name the " + annot + " calendar")
		}
		cal, err := vm.toTemporalCalendarString(annot)
		if err != nil {
			return isoDate{}, 0, err
		}
		mo, _ := strconv.Atoi(m[1])
		d, _ := strconv.Atoi(m[2])
		date := isoDate{monthDayRefYear, mo, d}
		if !isValidISODate(date) {
			return isoDate{}, 0, vm.throwRange("month-day out of range")
		}
		return date, cal, nil
	}
	p, err := vm.parseISODateTime(s)
	if err != nil {
		return isoDate{}, 0, err
	}
	if p.hasZ {
		return isoDate{}, 0, vm.throwRange("a PlainMonthDay string may not have a UTC (Z) designator")
	}
	cal, err := vm.toTemporalCalendarString(p.calendar)
	if err != nil {
		return isoDate{}, 0, err
	}
	c := calendarOf(cal)
	// The ISO calendar is a stated special case in ToTemporalMonthDay: it returns
	// CreateISODateRecord(1972, month, day) straight from the parse, so the year is neither used nor
	// bounded ("-999999-10-01" is valid). Only the NON-ISO branch builds a real ISO date from the spelled
	// year and applies ISODateWithinLimits ("-999999-01-01[u-ca=gregory]" is invalid).
	if cal == value.CalISO8601 {
		return isoDate{monthDayRefYear, p.date.month, p.date.day}, cal, nil
	}
	if !isoDateWithinLimits(p.date) {
		return isoDate{}, 0, vm.throwRange("month-day date outside the representable range")
	}
	// The string's YEAR is discarded, but not before it is used: the month-day kept is the one the
	// CALENDAR sees on that date, and the stored reference is then that pair's own reference date.
	cd := c.toCal(p.date)
	ref, err := vm.calMonthDayRef(c, c.calMonthCode(cd.year, cd.month), cd.day, "constrain")
	if err != nil {
		return isoDate{}, 0, err
	}
	return ref, cal, nil
}

// mdGetter adapts a shared calendar-date getter to a PlainMonthDay receiver.
func mdGetter(f calGetter) HostFunc {
	return func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
		cell, err := vm.requireTemporal(this, value.TagTemporalMonthDay, "get PlainMonthDay field")
		if err != nil {
			return value.Undefined, err
		}
		return f(vm, calendarOf(vm.mdCal(cell)), vm.readMonthDay(cell))
	}
}

func hostMonthDayWith(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalMonthDay, "PlainMonthDay.prototype.with")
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
	cal := vm.mdCal(cell)
	c := calendarOf(cal)
	f, err := vm.readCalendarDateFields(v.Ref(), c)
	if err != nil {
		return value.Undefined, err
	}
	// PrepareCalendarFields(…, « YEAR, MONTH, MONTH-CODE, DAY », PARTIAL): a month-day's `with` field set
	// includes the YEAR, so `md.with({year})` is a complete partial. The check stays FIRST: it is raised
	// before CalendarResolveFields, so an empty bag reports this and not the era/eraYear pairing.
	if !f.hasDay && !f.hasMonth && !f.hasMonthCode && !f.hasYear && !f.hasEra && !f.hasEraYear {
		return value.Undefined, vm.throwType("with() requires at least one field")
	}
	hasEraPair, err := vm.checkEraFields(c, f)
	if err != nil {
		return value.Undefined, err
	}
	// As in ToTemporalMonthDay: outside the ISO calendar a month NUMBER needs a year, which the partial
	// may supply.
	if cal != value.CalISO8601 && f.hasMonth && !f.hasYear && !hasEraPair {
		return value.Undefined, vm.throwType("a month-day in the " + c.id +
			" calendar needs a year to interpret `month`; use monthCode instead")
	}
	opts, err := vm.getOptionsObject(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	overflow, err := vm.toTemporalOverflow(opts)
	if err != nil {
		return value.Undefined, err
	}
	// CalendarMergeFields over ISODateToFields(calendar, receiver.[[ISODate]], ~month-day~), which is
	// « MONTH-CODE, DAY »: no year and no month ORDINAL — the receiver's month travels as its CODE.
	//
	// CalendarFieldKeysToIgnore groups MONTH with MONTH-CODE, so a partial supplying EITHER drops the
	// receiver's monthCode: `md.with({month: 12})` is December, not a conflict.
	cur := c.toCal(vm.readMonthDay(cell))
	merged := f
	if !f.hasMonth && !f.hasMonthCode {
		merged.monthCode, merged.hasMonthCode = c.calMonthCode(cur.year, cur.month), true
	}
	if !f.hasDay {
		merged.day, merged.hasDay = cur.day, true
	}
	ref, err := vm.monthDayISORef(cal, c, merged, hasEraPair, overflow)
	if err != nil {
		return value.Undefined, err
	}
	return vm.createMonthDay(ref, cal)
}

func hostMonthDayEquals(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalMonthDay, "PlainMonthDay.prototype.equals")
	if err != nil {
		return value.Undefined, err
	}
	otherV, err := vm.toTemporalMonthDay(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(otherV, value.TagTemporalMonthDay)
	return boolv(vm.readMonthDay(cell) == vm.readMonthDay(oCell) && vm.mdCal(cell) == vm.mdCal(oCell)), nil
}

func hostMonthDayToPlainDate(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalMonthDay, "PlainMonthDay.prototype.toPlainDate")
	if err != nil {
		return value.Undefined, err
	}
	v := arg(args, 0)
	if !v.IsObjectLike() {
		return value.Undefined, vm.throwType("toPlainDate() requires an object with a year")
	}
	cal := vm.mdCal(cell)
	c := calendarOf(cal)
	// PrepareCalendarFields(calendar, item, « ~year~ », « », « »), and CalendarExtraFields expands ~year~
	// to « ~era~, ~eraYear~ » on a calendar with eras, so `md.toPlainDate({era, eraYear})` supplies the
	// year on a gregory month-day (an eraYear of Infinity is a RangeError at its own slot).
	//
	// The month and day come from the receiver through CalendarMergeFields, so their getters must not
	// run (calExtras.yearOnly).
	pf, err := vm.prepareCalendarFields(v.Ref(), c, calExtras{yearOnly: true}, wallTime{})
	if err != nil {
		return value.Undefined, err
	}
	hasEraPair, err := vm.checkEraFields(c, pf.calFields)
	if err != nil {
		return value.Undefined, err
	}
	// As in PlainYearMonth.prototype.toPlainDate: with neither a year nor an era pair the year is ~unset~,
	// reported as a TypeError by CalendarResolveFields after the pass above.
	if !pf.hasYear && !hasEraPair {
		return value.Undefined, vm.throwType("year is required")
	}
	year, err := vm.resolveCalYear(c, pf.calFields, hasEraPair, 0)
	if err != nil {
		return value.Undefined, err
	}
	cur := c.toCal(vm.readMonthDay(cell))
	d, err := vm.regulateCalDate(c, calDate{year, cur.month, cur.day}, "constrain")
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainDate(d, cal)
}

// monthDayString is TemporalMonthDayToString for the given show-calendar mode. As in yearMonthString,
// step 4's condition is the MODE plus the calendar, so calendarName:"never" on a non-ISO calendar still
// prints the reference YEAR.
func (vm *VM) monthDayString(cell uint32, cal calID, show string) (value.Value, error) {
	d := vm.readMonthDay(cell)
	s := padInt(d.month, 2) + "-" + padInt(d.day, 2)
	if show == "always" || show == "critical" || cal != value.CalISO8601 {
		s = formatISOYear(d.year) + "-" + s
	}
	return vm.AllocString(s + formatCalendarAnnotation(cal, show))
}

func hostMonthDayToString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalMonthDay, "PlainMonthDay.prototype.toString")
	if err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	show, err := vm.calendarNameMode(opts)
	if err != nil {
		return value.Undefined, err
	}
	return vm.monthDayString(cell, vm.mdCal(cell), show)
}

// toJSON takes NO options — "Return TemporalMonthDayToString(plainMonthDay, ~auto~)". See
// hostYearMonthToJSON.
func hostMonthDayToJSON(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalMonthDay, "PlainMonthDay.prototype.toJSON")
	if err != nil {
		return value.Undefined, err
	}
	return vm.monthDayString(cell, vm.mdCal(cell), "auto")
}

func hostMonthDayValueOf(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, vm.throwType("Temporal.PlainMonthDay.prototype.valueOf is not supported")
}

func (vm *VM) installTemporalPlainMonthDay(ns value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	ctor, err := vm.installTemporalCtor(ns, "PlainMonthDay", tkMonthDay, proto, hostMonthDayCtor, 2,
		map[string]HostFunc{"from": hostMonthDayFrom})
	if err != nil {
		return err
	}
	// Temporal.PlainMonthDay.from(item [, options]) has length 1.
	if err := vm.setMethodLengths(ctor.Ref(), map[string]int{"from": 1}); err != nil {
		return err
	}
	// PlainMonthDay's field list is the month-day subset: no year, era or year-derived fields.
	if err := vm.installGetters(proto.Ref(), calGetters(mdGetter, calGetterSubset(
		"monthCode", "day", "calendarId",
	))); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"with": hostMonthDayWith, "equals": hostMonthDayEquals,
		"toPlainDate": hostMonthDayToPlainDate, "toString": hostMonthDayToString,
		"toJSON": hostMonthDayToJSON, "toLocaleString": hostMonthDayToLocaleString, "valueOf": hostMonthDayValueOf,
	}); err != nil {
		return err
	}
	return vm.setMethodLengths(proto.Ref(), map[string]int{
		"with": 1, "equals": 1, "toPlainDate": 1, "toString": 0, "toJSON": 0, "toLocaleString": 0, "valueOf": 0,
	})
}
