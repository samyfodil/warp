package runtime

// Temporal.PlainDate — a calendar date (year/month/day), no time or zone. Stored in a TagTemporalDate
// leaf cell as an ISO 8601 date plus a calendar id ENUM; the calendar is a mapping applied at the field
// and arithmetic boundary (temporal_calendar.go), never at rest. The ISO arithmetic is temporal_iso.go.

import (
	"math/big"

	"github.com/samyfodil/warp/internal/value"
)

func (vm *VM) readDate(cell uint32) isoDate {
	return isoDate{vm.readI32(cell, value.DateYearOff), vm.readI32(cell, value.DateMonthOff), vm.readI32(cell, value.DateDayOff)}
}

func (vm *VM) dateCal(cell uint32) calID { return calID(vm.readI32(cell, value.DateCalOff)) }

func (vm *VM) writeDate(cell uint32, d isoDate, cal calID) {
	vm.writeI32(cell, value.DateYearOff, d.year)
	vm.writeI32(cell, value.DateMonthOff, d.month)
	vm.writeI32(cell, value.DateDayOff, d.day)
	vm.writeI32(cell, value.DateCalOff, int(cal))
}

func (vm *VM) createPlainDate(d isoDate, cal calID) (value.Value, error) {
	if !isValidISODate(d) || !isoDateWithinLimits(d) {
		return value.Undefined, vm.throwRange("date out of range")
	}
	obj, cell, err := vm.newTemporal(tkDate, value.TagTemporalDate, value.PlainDateBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeDate(cell, d, cal)
	return obj, nil
}

// ── construction ─────────────────────────────────────────────────────────────────────

func hostPlainDateCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNew("PlainDate"); err != nil {
		return value.Undefined, err
	}
	parts := [3]int{}
	for i := 0; i < 3; i++ {
		n, err := vm.toIntegerWithTruncation(arg(args, i))
		if err != nil {
			return value.Undefined, err
		}
		parts[i] = int(n)
	}
	cal, err := vm.toTemporalCalendar(arg(args, 3))
	if err != nil {
		return value.Undefined, err
	}
	d := isoDate{parts[0], parts[1], parts[2]}
	if !isValidISODate(d) || !isoDateWithinLimits(d) {
		return value.Undefined, vm.throwRange("date out of range")
	}
	cell, err := vm.attachTemporal(this, value.TagTemporalDate, value.PlainDateBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeDate(cell, d, cal)
	return value.Undefined, nil
}

func hostPlainDateFrom(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.toTemporalDate(arg(args, 0), arg(args, 1))
}

func (vm *VM) toTemporalDate(item, options value.Value) (value.Value, error) {
	if cell, ok := vm.temporalCell(item, value.TagTemporalDate); ok {
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createPlainDate(vm.readDate(cell), vm.dateCal(cell))
	}
	if cell, ok := vm.temporalCell(item, value.TagTemporalDateTime); ok {
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createPlainDate(vm.readDateTime(cell).isoDate, vm.dtCal(cell))
	}
	if cell, ok := vm.temporalCell(item, value.TagTemporalZonedDateTime); ok {
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createPlainDate(vm.zdtToDateTime(cell).isoDate, vm.zdtCal(cell))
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
		opts, err := vm.getOptionsObject(options)
		if err != nil {
			return value.Undefined, err
		}
		overflow, err := vm.toTemporalOverflow(opts)
		if err != nil {
			return value.Undefined, err
		}
		d, err := vm.calDateFromFields(c, f, isoDate{}, false, false, overflow)
		if err != nil {
			return value.Undefined, err
		}
		return vm.createPlainDate(d, cal)
	}
	if item.IsString() || item.IsStringConst() {
		p, err := vm.parseISODateTime(vm.toString(item))
		if err != nil {
			return value.Undefined, err
		}
		if p.hasZ {
			return value.Undefined, vm.throwRange("a PlainDate string may not have a UTC (Z) designator")
		}
		cal, err := vm.toTemporalCalendarString(p.calendar)
		if err != nil {
			return value.Undefined, err
		}
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createPlainDate(p.date, cal)
	}
	return value.Undefined, vm.throwType("cannot convert value to a Temporal.PlainDate")
}

// ── calendar field reading ────────────────────────────────────────────────────────────

type calFields struct {
	year, month, day                        int
	monthCode                               string
	era                                     string
	eraYear                                 int
	hasYear, hasMonth, hasMonthCode, hasDay bool
	hasEra, hasEraYear                      bool
}

// calFieldKeys is Table 19's Property Key column in the ONE order PrepareCalendarFields visits it in:
// lexicographic code-unit order over the whole field set, calendar and non-calendar fields interleaved.
var calFieldKeys = [...]string{
	"day", "era", "eraYear", "hour", "microsecond", "millisecond", "minute",
	"month", "monthCode", "nanosecond", "offset", "second", "timeZone", "year",
}

// calExtras selects the non-calendar rows of Table 19 that join a type's calendar date fields. A
// PlainDate has none; a PlainDateTime adds the time-of-day; a ZonedDateTime adds the offset and the
// time zone.
type calExtras struct {
	// noDay drops DAY from the calendar field names. A PlainYearMonth's field set is
	// « YEAR, MONTH, MONTH-CODE » — it never reads `day` at all, so a bag carrying one is ignored
	// rather than rejected, and a `day` getter must not run.
	noDay bool
	// yearOnly narrows the calendar field names to « YEAR » — plus the era/eraYear a calendar with eras
	// expands YEAR to. PlainMonthDay.prototype.toPlainDate is the one caller: its PrepareCalendarFields
	// asks for the year alone (the month and day come from the receiver, through CalendarMergeFields), so
	// a `day`/`month`/`monthCode` getter on the argument must not run.
	yearOnly bool
	time     bool // HOUR, MINUTE, SECOND, MILLISECOND, MICROSECOND, NANOSECOND
	offset   bool // OFFSET
	timeZone bool // TIME-ZONE
	// timeZoneRequired puts TIME-ZONE in requiredFieldNames: an absent one is a TypeError raised at the
	// timeZone SLOT of the pass — after `second` has been read and coerced, before `year` is touched.
	timeZoneRequired bool
}

type preparedFields struct {
	calFields
	time      wallTime
	hasTime   bool // at least one of hour..nanosecond was present
	offset    string
	hasOffset bool
	timeZone  value.Value // the RAW value: TIME-ZONE's conversion in Table 19 is "none"
}

// readCalendarDateFields is the date-only PrepareCalendarFields — {day, era, eraYear, month, monthCode,
// year} — for the types that have no time, offset or zone of their own.
func (vm *VM) readCalendarDateFields(obj uint32, c *calendar) (calFields, error) {
	f, err := vm.prepareCalendarFields(obj, c, calExtras{}, wallTime{})
	return f.calFields, err
}

// prepareCalendarFields is PrepareCalendarFields: ONE pass over the union of the calendar's date fields
// and the caller's extra fields, in lexicographic code-unit order, applying each key's Table 19
// conversion as it is read.
//
// The interleaving is observable: it fixes the sequence of Gets and valueOf/toString calls and which
// error a bag with two problems reports ({monthCode:"L99M", year:Symbol()} is a monthCode RangeError;
// {monthCode:"M99L", year:Symbol()} is the year's TypeError, as "M99L" is only judged later).
// era and eraYear are read only for calendars that have eras.
func (vm *VM) prepareCalendarFields(obj uint32, c *calendar, extra calExtras, base wallTime) (preparedFields, error) {
	f := preparedFields{time: base, timeZone: value.Undefined}
	for _, key := range calFieldKeys {
		switch key {
		case "day":
			if extra.noDay || extra.yearOnly {
				continue
			}
		case "month", "monthCode":
			if extra.yearOnly {
				continue
			}
		case "era", "eraYear":
			if len(c.eras) == 0 {
				continue
			}
		case "hour", "microsecond", "millisecond", "minute", "nanosecond", "second":
			if !extra.time {
				continue
			}
		case "offset":
			if !extra.offset {
				continue
			}
		case "timeZone":
			if !extra.timeZone {
				continue
			}
		}
		v, err := vm.getMember(obj, key)
		if err != nil {
			return f, err
		}
		if v == value.Undefined {
			if key == "timeZone" && extra.timeZoneRequired {
				return f, vm.throwType("ZonedDateTime requires a timeZone")
			}
			continue
		}
		if err := vm.applyCalendarField(&f, key, v); err != nil {
			return f, err
		}
	}
	return f, nil
}

// applyCalendarField converts one present field per its Table 19 Conversion column and stores it.
func (vm *VM) applyCalendarField(f *preparedFields, key string, v value.Value) error {
	intField := func(dst *int) error {
		n, err := vm.toIntegerWithTruncation(v)
		if err != nil {
			return err
		}
		*dst = int(n)
		return nil
	}
	posField := func(dst *int, name string) error {
		n, err := vm.toPositiveIntegerWithTruncation(v, name)
		if err != nil {
			return err
		}
		*dst = int(n)
		return nil
	}
	switch key {
	case "day":
		f.hasDay = true
		return posField(&f.day, "day")
	case "era":
		s, err := vm.toRequiredString(v, "era")
		if err != nil {
			return err
		}
		f.era, f.hasEra = s, true
	case "eraYear":
		f.hasEraYear = true
		return intField(&f.eraYear)
	case "month":
		f.hasMonth = true
		return posField(&f.month, "month")
	case "monthCode":
		s, err := vm.toMonthCode(v)
		if err != nil {
			return err
		}
		f.monthCode, f.hasMonthCode = s, true
	case "year":
		f.hasYear = true
		return intField(&f.year)
	case "offset":
		s, err := vm.toOffsetString(v)
		if err != nil {
			return err
		}
		f.offset, f.hasOffset = s, true
	case "timeZone":
		f.timeZone = v // Conversion "none": ToTemporalTimeZoneIdentifier runs later, not here
	case "hour":
		f.hasTime = true
		return intField(&f.time.hour)
	case "minute":
		f.hasTime = true
		return intField(&f.time.minute)
	case "second":
		f.hasTime = true
		return intField(&f.time.second)
	case "millisecond":
		f.hasTime = true
		return intField(&f.time.ms)
	case "microsecond":
		f.hasTime = true
		return intField(&f.time.us)
	case "nanosecond":
		f.hasTime = true
		return intField(&f.time.ns)
	}
	return nil
}

// toRequiredString is ToPrimitiveAndRequireString: the ToPrimitive result must be a String, not ToString-ed.
func (vm *VM) toRequiredString(v value.Value, what string) (string, error) {
	p, err := vm.toPrimitiveErr(v, hintString)
	if err != nil {
		return "", err
	}
	if !p.IsString() && !p.IsStringConst() {
		return "", vm.throwType(what + " must be a string")
	}
	return vm.toString(p), nil
}

// toMonthCode is ToMonthCode: ToPrimitiveAndRequireString, then a syntax check ("M" + two digits + an
// optional "L", "M00" rejected). Whether the code names a real month is decided later, by
// CalendarDateFromFields.
func (vm *VM) toMonthCode(v value.Value) (string, error) {
	s, err := vm.toRequiredString(v, "monthCode")
	if err != nil {
		return "", err
	}
	bad := func() error { return vm.throwRange("invalid monthCode '" + s + "'") }
	if len(s) != 3 && len(s) != 4 {
		return "", bad()
	}
	if s[0] != 'M' || s[1] < '0' || s[1] > '9' || s[2] < '0' || s[2] > '9' {
		return "", bad()
	}
	if len(s) == 4 && s[3] != 'L' {
		return "", bad()
	}
	if s[1] == '0' && s[2] == '0' && len(s) != 4 { // "M00" is not a month; "M00L" is left to the calendar
		return "", bad()
	}
	return s, nil
}

// toTemporalCalendarField reads a property bag's obj.calendar (default iso8601) and validates it — a
// String here may be an ISO date/time string whose [u-ca=…] calendar is used (field=true).
func (vm *VM) toTemporalCalendarField(obj uint32) (calID, error) {
	v, err := vm.getMember(obj, "calendar")
	if err != nil {
		return 0, err
	}
	return vm.toTemporalCalendarValue(v, true)
}

// toTemporalCalendarIdentifier is ToTemporalCalendarIdentifier, used by withCalendar(): a Temporal
// object contributes its [[Calendar]], a String goes through ParseTemporalCalendarString. Anything
// else, including undefined, is a TypeError (no iso8601 default here).
func (vm *VM) toTemporalCalendarIdentifier(v value.Value) (calID, error) {
	if v.IsObjectLike() {
		if cell, tag, ok := vm.anyTemporalCalendarHolder(v); ok {
			return vm.cellCalendar(cell, tag), nil
		}
		return 0, vm.throwType("calendar must be a string or a Temporal object")
	}
	if !v.IsString() && !v.IsStringConst() {
		return 0, vm.throwType("calendar must be a string or a Temporal object")
	}
	return vm.parseCalendarFieldString(vm.toString(v))
}

// toTemporalCalendarString is CanonicalizeCalendar: a bare calendar identifier, matched
// case-insensitively and through the BCP-47 aliases (temporal_calendar.go). Used by constructors and to
// validate a calendar annotation already extracted from a parsed string. A calendar FIELD value (which
// may itself be an ISO string) goes through parseCalendarFieldString.
func (vm *VM) toTemporalCalendarString(s string) (calID, error) {
	if s == "" {
		return value.CalISO8601, nil // an absent annotation (parse-default callers); an explicit "" is rejected upstream
	}
	id, ok := canonicalCalendarID(s)
	if !ok {
		return 0, vm.throwRange("unsupported calendar identifier '" + s + "'")
	}
	return id, nil
}

// parseCalendarFieldString is ParseTemporalCalendarString for a property-bag calendar field: a bare
// calendar identifier OR an ISO date/time string whose [u-ca=…] calendar (default iso8601) is used.
func (vm *VM) parseCalendarFieldString(s string) (calID, error) {
	if id, ok := canonicalCalendarID(s); ok {
		return id, nil
	}
	// A string that MATCHED a grammar and failed its semantic checks is rejected there, not retried
	// against the remaining grammars — so propagate that error rather than flattening it to "invalid".
	cal, err := vm.calendarFromISOString(s)
	if err != nil {
		return 0, err
	}
	return vm.toTemporalCalendarString(cal)
}

// calendarFromISOString extracts the [u-ca=…] calendar (default iso8601) from an ISO temporal string in
// any of the forms ParseTemporalCalendarString accepts: DateTime, YearMonth, MonthDay or Time.
//
// ParseISODateTime stops at the FIRST goal symbol that parses; semantic checks run afterwards on that
// parse, so a string matching a grammar but semantically invalid must not be retried against the rest:
// "-000000-10-31" is rejected as a DateTime, not re-read as a YearMonth.
func (vm *VM) calendarFromISOString(s string) (string, error) {
	if isoDateTimeSyntaxRe.MatchString(s) {
		p, err := vm.parseISODateTime(s)
		if err != nil {
			return "", err
		}
		return p.calendar, nil
	}
	if m := isoYearMonthRe.FindStringSubmatch(s); m != nil {
		return vm.parseAnnotationCalendar(m[4])
	}
	if m := isoMonthDayRe.FindStringSubmatch(s); m != nil {
		return vm.parseAnnotationCalendar(m[3])
	}
	if m := isoTimeRe.FindStringSubmatch(s); m != nil {
		return vm.parseAnnotationCalendar(m[10])
	}
	return "", vm.throwRange("invalid calendar identifier '" + s + "'")
}

// ── getters ──────────────────────────────────────────────────────────────────────────

// dateFieldGetter adapts a shared calendar-date getter to a PlainDate receiver.
func dateFieldGetter(f calGetter) HostFunc {
	return func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
		cell, err := vm.requireTemporal(this, value.TagTemporalDate, "get PlainDate field")
		if err != nil {
			return value.Undefined, err
		}
		return f(vm, calendarOf(vm.dateCal(cell)), vm.readDate(cell))
	}
}

// calGetters turns a name→calGetter table into the installable host getters for one Temporal type.
func calGetters(adapt func(calGetter) HostFunc, table map[string]calGetter) map[string]HostFunc {
	out := make(map[string]HostFunc, len(table))
	for name, g := range table {
		out[name] = adapt(g)
	}
	return out
}

func num(n int) value.Value    { return value.Number(float64(n)) }
func boolv(b bool) value.Value { return value.Bool(b) }

// ── methods ────────────────────────────────────────────────────────────────────────

func hostPlainDateWith(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDate, "PlainDate.prototype.with")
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
	cal := vm.dateCal(cell)
	c := calendarOf(cal)
	f, err := vm.readCalendarDateFields(v.Ref(), c)
	if err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	overflow, err := vm.toTemporalOverflow(opts)
	if err != nil {
		return value.Undefined, err
	}
	d, err := vm.calDateFromFields(c, f, vm.readDate(cell), true, false, overflow)
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainDate(d, cal)
}

func hostPlainDateWithCalendar(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDate, "PlainDate.prototype.withCalendar")
	if err != nil {
		return value.Undefined, err
	}
	cal, err := vm.toTemporalCalendarIdentifier(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainDate(vm.readDate(cell), cal)
}

func plainDateAddSub(vm *VM, this value.Value, args []value.Value, subtract bool) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDate, "PlainDate.prototype.add")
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
	// PlainDate add: only the date portion of the duration applies; days include the time as 24h-days.
	totalDays := int64(dur.days) + balanceDurTimeToDays(dur)
	cal := vm.dateCal(cell)
	out, err := vm.calAddDate(calendarOf(cal), vm.readDate(cell), int(dur.years), int(dur.months), int(dur.weeks), int(totalDays), overflow)
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainDate(out, cal)
}

// balanceDurTimeToDays returns the whole-day component of a duration's sub-day time fields (24h days).
//
// The division stays in big.Int: a time duration reaches ~9e24 ns, and big.Int.Int64() wraps past
// int64. Quo truncates toward zero, as the spec's truncate() does.
func balanceDurTimeToDays(d durFields) int64 {
	ns := durTimeNanos(durFields{days: 0, hours: d.hours, minutes: d.minutes, seconds: d.seconds, ms: d.ms, us: d.us, ns: d.ns})
	return new(big.Int).Quo(ns, big.NewInt(86_400_000_000_000)).Int64()
}

func hostPlainDateAdd(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return plainDateAddSub(vm, this, args, false)
}
func hostPlainDateSubtract(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return plainDateAddSub(vm, this, args, true)
}

func plainDateDiff(vm *VM, this value.Value, args []value.Value, since bool) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDate, "PlainDate.prototype.until")
	if err != nil {
		return value.Undefined, err
	}
	otherV, err := vm.toTemporalDate(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(otherV, value.TagTemporalDate)
	cal := vm.dateCal(cell)
	if err := vm.requireSameCalendar(cal, vm.dateCal(oCell)); err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	// GetDifferenceSettings reads all four options — largestUnit, roundingIncrement, roundingMode,
	// smallestUnit — BEFORE any algorithmic validation (see temporal_plaindatetime.go for the full note).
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
	smallest, err := vm.getTemporalUnit(opts, "smallestUnit", uDay, false)
	if err != nil {
		return value.Undefined, err
	}
	if smallest < uDay || largest < uDay {
		return value.Undefined, vm.throwRange("PlainDate difference units must be days or larger")
	}
	if largest == uAuto {
		largest = largerUnit(uDay, smallest)
	}
	if smallest > largest {
		return value.Undefined, vm.throwRange("smallestUnit is larger than largestUnit")
	}
	d1, d2 := vm.readDate(cell), vm.readDate(oCell)
	y, mo, w, dd := calDateUntil(calendarOf(cal), d1, d2, largest)
	f := durFields{years: float64(y), months: float64(mo), weeks: float64(w), days: float64(dd)}
	if smallest != uDay || inc != 1 {
		rel := relTo{kind: relPlainDate, date: d1, cal: cal}
		if since {
			mode = negateRoundingMode(mode)
		}
		var rerr error
		f, rerr = vm.roundRelativeDuration(rel, f, largest, smallest, inc, mode)
		if rerr != nil {
			return value.Undefined, rerr
		}
	}
	if since {
		f = negateDur(f)
	}
	return vm.createDuration(f)
}

func hostPlainDateUntil(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return plainDateDiff(vm, this, args, false)
}
func hostPlainDateSince(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return plainDateDiff(vm, this, args, true)
}

func hostPlainDateEquals(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDate, "PlainDate.prototype.equals")
	if err != nil {
		return value.Undefined, err
	}
	otherV, err := vm.toTemporalDate(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(otherV, value.TagTemporalDate)
	// equals compares the calendar too (compare does not — it orders by instant alone).
	return boolv(vm.readDate(cell) == vm.readDate(oCell) && vm.dateCal(cell) == vm.dateCal(oCell)), nil
}

func hostPlainDateCompare(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	aV, err := vm.toTemporalDate(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	bV, err := vm.toTemporalDate(arg(args, 1), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	aCell, _ := vm.temporalCell(aV, value.TagTemporalDate)
	bCell, _ := vm.temporalCell(bV, value.TagTemporalDate)
	return num(compareISO(vm.readDate(aCell), vm.readDate(bCell))), nil
}

func hostPlainDateToPlainDateTime(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDate, "PlainDate.prototype.toPlainDateTime")
	if err != nil {
		return value.Undefined, err
	}
	d := vm.readDate(cell)
	t := wallTime{}
	if a := arg(args, 0); a != value.Undefined {
		tv, terr := vm.toTemporalTime(a, value.Undefined)
		if terr != nil {
			return value.Undefined, terr
		}
		tc, _ := vm.temporalCell(tv, value.TagTemporalTime)
		t = vm.readTime(tc)
	}
	return vm.createPlainDateTime(isoDateTime{d, t}, vm.dateCal(cell))
}

// hostPlainDateToZonedDateTime implements PlainDate.prototype.toZonedDateTime(item): item is either a
// time-zone (string/object), or { timeZone, plainTime }. With no plainTime the result is the start of
// the day in that zone; otherwise the date+time is resolved through the zone (compatible disambiguation).
func hostPlainDateToZonedDateTime(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDate, "PlainDate.prototype.toZonedDateTime")
	if err != nil {
		return value.Undefined, err
	}
	d := vm.readDate(cell)
	item := arg(args, 0)
	var tzId string
	timeArg := value.Undefined
	if item.IsObjectLike() {
		tzLike, gerr := vm.getMember(item.Ref(), "timeZone")
		if gerr != nil {
			return value.Undefined, gerr
		}
		if tzLike == value.Undefined {
			tzId, err = vm.toTemporalTimeZoneId(item)
		} else {
			if tzId, err = vm.toTemporalTimeZoneId(tzLike); err == nil {
				timeArg, err = vm.getMember(item.Ref(), "plainTime")
			}
		}
	} else {
		tzId, err = vm.toTemporalTimeZoneId(item)
	}
	if err != nil {
		return value.Undefined, err
	}
	// No plainTime means START OF DAY, which a DST shift across midnight can move off 00:00 entirely —
	// not "midnight, disambiguated".
	if timeArg == value.Undefined {
		epochNs, serr := vm.getStartOfDay(tzId, d)
		if serr != nil {
			return value.Undefined, serr
		}
		return vm.createZonedDateTime(epochNs, tzId, vm.dateCal(cell))
	}
	tv, terr := vm.toTemporalTime(timeArg, value.Undefined)
	if terr != nil {
		return value.Undefined, terr
	}
	tc, _ := vm.temporalCell(tv, value.TagTemporalTime)
	dt := isoDateTime{d, vm.readTime(tc)}
	if !isoDateTimeWithinLimits(dt) {
		return value.Undefined, vm.throwRange("date-time outside the representable range")
	}
	epochNs, derr := vm.disambiguate(tzId, dt, "compatible")
	if derr != nil {
		return value.Undefined, derr
	}
	return vm.createZonedDateTime(epochNs, tzId, vm.dateCal(cell))
}

func hostPlainDateToPlainYearMonth(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDate, "PlainDate.prototype.toPlainYearMonth")
	if err != nil {
		return value.Undefined, err
	}
	cal := vm.dateCal(cell)
	c := calendarOf(cal)
	cd := c.toCal(vm.readDate(cell))
	return vm.createYearMonth(c.yearMonthRef(cd.year, cd.month), cal)
}

func hostPlainDateToPlainMonthDay(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDate, "PlainDate.prototype.toPlainMonthDay")
	if err != nil {
		return value.Undefined, err
	}
	cal := vm.dateCal(cell)
	ref, err := vm.calMonthDayOf(calendarOf(cal), vm.readDate(cell))
	if err != nil {
		return value.Undefined, err
	}
	return vm.createMonthDay(ref, cal)
}

func hostPlainDateToString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDate, "PlainDate.prototype.toString")
	if err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	cal, err := vm.calendarNameOption(opts, vm.dateCal(cell))
	if err != nil {
		return value.Undefined, err
	}
	d := vm.readDate(cell)
	return vm.AllocString(formatISODate(d) + cal)
}

func hostPlainDateToJSON(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDate, "PlainDate.prototype.toJSON")
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(formatISODate(vm.readDate(cell)))
}

func formatISODate(d isoDate) string {
	return formatISOYear(d.year) + "-" + padInt(d.month, 2) + "-" + padInt(d.day, 2)
}

// calendarNameOption reads options.calendarName (auto|always|never|critical) and returns the annotation
// suffix to append (FormatCalendarAnnotation): "never" never shows it, "auto" shows it for every calendar
// but iso8601, "always"/"critical" always show it.
func (vm *VM) calendarNameOption(opts uint32, cal calID) (string, error) {
	name, err := vm.calendarNameMode(opts)
	if err != nil {
		return "", err
	}
	return formatCalendarAnnotation(cal, name), nil
}

// calendarNameMode reads options.calendarName and returns the SHOW-CALENDAR MODE itself.
//
// TemporalMonthDayToString and TemporalYearMonthToString need the mode, not the annotation: "never"
// and "auto on iso8601" both yield an empty annotation, yet only the first may still print the
// reference field.
func (vm *VM) calendarNameMode(opts uint32) (string, error) {
	return vm.getStringOption(opts, "calendarName", []string{"auto", "always", "never", "critical"}, "auto")
}

func hostPlainDateValueOf(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, vm.throwType("Temporal.PlainDate.prototype.valueOf is not supported; use compare or equals")
}

// ── install ────────────────────────────────────────────────────────────────────────

func (vm *VM) installTemporalPlainDate(ns value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	ctor, err := vm.installTemporalCtor(ns, "PlainDate", tkDate, proto, hostPlainDateCtor, 3,
		map[string]HostFunc{"from": hostPlainDateFrom, "compare": hostPlainDateCompare})
	if err != nil {
		return err
	}
	if err := vm.setMethodLengths(ctor.Ref(), map[string]int{"from": 1, "compare": 2}); err != nil {
		return err
	}
	if err := vm.installGetters(proto.Ref(), calGetters(dateFieldGetter, calDateGetters)); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"with": hostPlainDateWith, "withCalendar": hostPlainDateWithCalendar,
		"add": hostPlainDateAdd, "subtract": hostPlainDateSubtract,
		"until": hostPlainDateUntil, "since": hostPlainDateSince,
		"equals": hostPlainDateEquals, "toPlainDateTime": hostPlainDateToPlainDateTime,
		"toZonedDateTime":  hostPlainDateToZonedDateTime,
		"toPlainYearMonth": hostPlainDateToPlainYearMonth, "toPlainMonthDay": hostPlainDateToPlainMonthDay,
		"toString": hostPlainDateToString, "toJSON": hostPlainDateToJSON,
		"toLocaleString": hostPlainDateToLocaleString, "valueOf": hostPlainDateValueOf,
	}); err != nil {
		return err
	}
	return vm.setMethodLengths(proto.Ref(), map[string]int{
		"with": 1, "withCalendar": 1, "add": 1, "subtract": 1, "until": 1, "since": 1,
		"equals": 1, "toPlainDateTime": 0, "toZonedDateTime": 1, "toPlainYearMonth": 0, "toPlainMonthDay": 0,
		"toString": 0, "toJSON": 0, "toLocaleString": 0, "valueOf": 0,
	})
}
