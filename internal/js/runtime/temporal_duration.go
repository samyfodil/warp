package runtime

// Temporal.Duration — a calendar/time span with 10 float64-integer fields in a TagTemporalDuration leaf
// cell. Arithmetic that needs no reference point is exact via math/big; calendar units (years/months/
// weeks) without a relativeTo throw RangeError.

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

type durFields struct {
	years, months, weeks, days, hours, minutes, seconds, ms, us, ns float64
}

var durOffsets = [10]int{
	value.DurYearsOff, value.DurMonthsOff, value.DurWeeksOff, value.DurDaysOff,
	value.DurHoursOff, value.DurMinutesOff, value.DurSecondsOff,
	value.DurMillisOff, value.DurMicrosOff, value.DurNanosOff,
}

func (vm *VM) readDur(cell uint32) durFields {
	return durFields{
		vm.readF64(cell, value.DurYearsOff), vm.readF64(cell, value.DurMonthsOff),
		vm.readF64(cell, value.DurWeeksOff), vm.readF64(cell, value.DurDaysOff),
		vm.readF64(cell, value.DurHoursOff), vm.readF64(cell, value.DurMinutesOff),
		vm.readF64(cell, value.DurSecondsOff), vm.readF64(cell, value.DurMillisOff),
		vm.readF64(cell, value.DurMicrosOff), vm.readF64(cell, value.DurNanosOff),
	}
}

func (vm *VM) writeDur(cell uint32, f durFields) {
	vals := [10]float64{f.years, f.months, f.weeks, f.days, f.hours, f.minutes, f.seconds, f.ms, f.us, f.ns}
	for i, off := range durOffsets {
		vm.writeF64(cell, off, vals[i]+0) // +0 normalizes -0
	}
}

func (f durFields) slice() [10]float64 {
	return [10]float64{f.years, f.months, f.weeks, f.days, f.hours, f.minutes, f.seconds, f.ms, f.us, f.ns}
}

// durationSign returns -1, 0, or +1 (the sign of the first non-zero field; validity guarantees consistency).
func durationSign(f durFields) int {
	for _, v := range f.slice() {
		if v > 0 {
			return 1
		}
		if v < 0 {
			return -1
		}
	}
	return 0
}

func (f durFields) hasCalendarUnits() bool { return f.years != 0 || f.months != 0 || f.weeks != 0 }

// isValidDuration enforces sign consistency + the spec magnitude limits.
func isValidDuration(f durFields) bool {
	vals := f.slice()
	pos, neg := false, false
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
		if v > 0 {
			pos = true
		} else if v < 0 {
			neg = true
		}
	}
	if pos && neg {
		return false
	}
	// |years|, |months|, |weeks| < 2^32
	for _, v := range []float64{f.years, f.months, f.weeks} {
		if math.Abs(v) >= 4294967296 {
			return false
		}
	}
	// |total seconds| < 2^53 (days as 24h), computed EXACTLY: a float64 sum rounds e.g.
	// seconds=2^53-1 plus a sub-second remainder up to 2^53 and would reject a valid Duration.
	totalNs := new(big.Int)
	addScaled := func(v float64, mult int64) {
		bi, _ := big.NewFloat(v).Int(nil) // each field is an integer-valued float64
		totalNs.Add(totalNs, bi.Mul(bi, big.NewInt(mult)))
	}
	addScaled(f.days, 86_400_000_000_000)
	addScaled(f.hours, 3_600_000_000_000)
	addScaled(f.minutes, 60_000_000_000)
	addScaled(f.seconds, 1_000_000_000)
	addScaled(f.ms, 1_000_000)
	addScaled(f.us, 1_000)
	addScaled(f.ns, 1)
	return totalNs.CmpAbs(durationSecondsLimitNs) < 0
}

// durationSecondsLimitNs is 2^53 seconds expressed in nanoseconds — the (exclusive) bound on a
// Duration's total time component.
var durationSecondsLimitNs = new(big.Int).Mul(big.NewInt(9007199254740992), big.NewInt(1_000_000_000))

// createDuration validates and builds a Temporal.Duration object.
func (vm *VM) createDuration(f durFields) (value.Value, error) {
	if !isValidDuration(f) {
		return value.Undefined, vm.throwRange("invalid Duration")
	}
	obj, cell, err := vm.newTemporal(tkDuration, value.TagTemporalDuration, value.DurBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeDur(cell, f)
	return obj, nil
}

// ── construction ─────────────────────────────────────────────────────────────────────

func hostDurationCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNew("Duration"); err != nil {
		return value.Undefined, err
	}
	var f durFields
	dst := []*float64{&f.years, &f.months, &f.weeks, &f.days, &f.hours, &f.minutes, &f.seconds, &f.ms, &f.us, &f.ns}
	names := []string{"years", "months", "weeks", "days", "hours", "minutes", "seconds", "milliseconds", "microseconds", "nanoseconds"}
	for i := range dst {
		if i < len(args) && args[i] != value.Undefined {
			n, err := vm.toIntegerIfIntegral(args[i], names[i])
			if err != nil {
				return value.Undefined, err
			}
			*dst[i] = n
		}
	}
	if !isValidDuration(f) {
		return value.Undefined, vm.throwRange("invalid Duration")
	}
	cell, err := vm.attachTemporal(this, value.TagTemporalDuration, value.DurBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeDur(cell, f)
	return value.Undefined, nil
}

func hostDurationFrom(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.toTemporalDuration(arg(args, 0))
}

func hostDurationCompare(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	oneV, err := vm.toTemporalDuration(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	twoV, err := vm.toTemporalDuration(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 2))
	if err != nil {
		return value.Undefined, err
	}
	rel, err := vm.toRelativeTo(opts)
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(oneV, value.TagTemporalDuration)
	tCell, _ := vm.temporalCell(twoV, value.TagTemporalDuration)
	one, two := vm.readDur(oCell), vm.readDur(tCell)
	// Step 5: field-for-field equal durations compare equal WITHOUT a reference point, before the
	// "needs a relativeTo" requirement, so Duration.compare(d, d) is 0 for every d.
	if one == two {
		return value.Number(0), nil
	}
	// Step 12 keys on a ZONED reference plus a DATE-category largest unit, which includes `day`: a pure
	// `days` duration against a zoned reference is a real zoned span (AddZonedDateTime), so a day can be
	// 23 or 25 hours and the add must land on a representable instant.
	if rel.kind == relZoned && (defaultLargestUnit(one) >= uDay || defaultLargestUnit(two) >= uDay) {
		posOne, oerr := vm.addZonedRelative(rel, one)
		if oerr != nil {
			return value.Undefined, oerr
		}
		posTwo, terr := vm.addZonedRelative(rel, two)
		if terr != nil {
			return value.Undefined, terr
		}
		return value.Number(float64(posOne.Cmp(posTwo))), nil
	}
	if one.hasCalendarUnits() || two.hasCalendarUnits() {
		if rel.kind == relNone {
			return value.Undefined, vm.throwRange("a relativeTo is required to compare durations with years, months, or weeks")
		}
	}
	nsOne, oerr := vm.durationCompareNs(rel, one)
	if oerr != nil {
		return value.Undefined, oerr
	}
	nsTwo, terr := vm.durationCompareNs(rel, two)
	if terr != nil {
		return value.Undefined, terr
	}
	return value.Number(float64(nsOne.Cmp(nsTwo))), nil
}

// addZonedRelative is Temporal.Duration.compare step 12c/d — AddZonedDateTime, whose result must be a
// representable instant (AddInstant throws otherwise).
func (vm *VM) addZonedRelative(r relTo, f durFields) (*big.Int, error) {
	pos, err := vm.relPosNs(r, dateDuration{int(f.years), int(f.months), int(f.weeks), int(f.days)},
		durTimeNanos(durFields{hours: f.hours, minutes: f.minutes, seconds: f.seconds, ms: f.ms, us: f.us, ns: f.ns}))
	if err != nil {
		return nil, err
	}
	if !isValidEpochNs(pos) {
		return nil, vm.throwRange("adding the duration to relativeTo is outside the representable range")
	}
	return pos, nil
}

// maxTimeDurationNs is the spec's maxTimeDuration: 2^53 × 10^9 − 1 nanoseconds. A time duration beyond
// it is not representable, and Add24HourDaysToTimeDuration is a `?` precisely so that folding a huge
// day count into nanoseconds reports that instead of overflowing quietly.
var maxTimeDurationNs = new(big.Int).Sub(new(big.Int).Mul(big.NewInt(1<<53), big.NewInt(1_000_000_000)), big.NewInt(1))

// durationCompareNs is Temporal.Duration.compare steps 13-14: reduce a duration to a flat nanosecond
// count. Years/months/weeks are resolved into real days against the PLAIN reference (DateDurationDays →
// CalendarDateAdd, which throws when the resulting date leaves the representable range); every other
// unit counts as a 24-hour day. The total is then range-checked as a time duration.
func (vm *VM) durationCompareNs(r relTo, f durFields) (*big.Int, error) {
	days := f.days
	if f.hasCalendarUnits() {
		// DateDurationDays: add ONLY years/months/weeks to the reference, measure the whole days that
		// spans, and add the duration's own days back on top.
		later := calAddDateRaw(calendarOf(r.cal), r.date, int(f.years), int(f.months), int(f.weeks), 0)
		if !isoDateWithinLimits(later) {
			return nil, vm.throwRange("adding the duration to relativeTo is outside the representable range")
		}
		span := daysFromCivil(later.year, later.month, later.day) - daysFromCivil(r.date.year, r.date.month, r.date.day)
		days += float64(span)
	}
	total := durTimeNanos(durFields{days: days, hours: f.hours, minutes: f.minutes,
		seconds: f.seconds, ms: f.ms, us: f.us, ns: f.ns})
	if new(big.Int).Abs(total).Cmp(maxTimeDurationNs) > 0 {
		return nil, vm.throwRange("the duration is too large to compare")
	}
	return total, nil
}

// toTemporalDuration coerces item to a Duration: a Duration is copied, a string is parsed, an object's
// recognized fields are read (each via ToIntegerIfIntegral), else TypeError.
func (vm *VM) toTemporalDuration(item value.Value) (value.Value, error) {
	if cell, ok := vm.temporalCell(item, value.TagTemporalDuration); ok {
		return vm.createDuration(vm.readDur(cell))
	}
	if item.IsObjectLike() {
		f, any, err := vm.toDurationRecord(item.Ref(), durFields{})
		if err != nil {
			return value.Undefined, err
		}
		if !any {
			return value.Undefined, vm.throwType("invalid duration-like object")
		}
		return vm.createDuration(f)
	}
	if item.IsString() || item.IsStringConst() {
		f, err := vm.parseDurationString(vm.toString(item))
		if err != nil {
			return value.Undefined, err
		}
		return vm.createDuration(f)
	}
	return value.Undefined, vm.throwType("cannot convert value to a Temporal.Duration")
}

// toDurationRecord reads the (partial) duration fields from obj, starting from base. Returns the merged
// fields, whether at least one recognized field was present, and any coercion error. Reads in spec order.
func (vm *VM) toDurationRecord(obj uint32, base durFields) (durFields, bool, error) {
	f := base
	any := false
	// (days, hours, microseconds, milliseconds, minutes, months, nanoseconds, seconds, weeks, years) — alphabetical Get order
	type fld struct {
		name string
		p    *float64
	}
	order := []fld{
		{"days", &f.days}, {"hours", &f.hours}, {"microseconds", &f.us}, {"milliseconds", &f.ms},
		{"minutes", &f.minutes}, {"months", &f.months}, {"nanoseconds", &f.ns}, {"seconds", &f.seconds},
		{"weeks", &f.weeks}, {"years", &f.years},
	}
	for _, o := range order {
		v, err := vm.getMember(obj, o.name)
		if err != nil {
			return f, any, err
		}
		if v == value.Undefined {
			continue
		}
		any = true
		n, err := vm.toIntegerIfIntegral(v, o.name)
		if err != nil {
			return f, any, err
		}
		*o.p = n
	}
	return f, any, nil
}

// ── getters ──────────────────────────────────────────────────────────────────────────

func durGetter(off int) HostFunc {
	return func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
		cell, err := vm.requireTemporal(this, value.TagTemporalDuration, "get Duration field")
		if err != nil {
			return value.Undefined, err
		}
		return value.Number(vm.readF64(cell, off)), nil
	}
}

func hostDurationSign(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDuration, "get Duration.prototype.sign")
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(float64(durationSign(vm.readDur(cell)))), nil
}

func hostDurationBlank(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDuration, "get Duration.prototype.blank")
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(durationSign(vm.readDur(cell)) == 0), nil
}

// ── methods ────────────────────────────────────────────────────────────────────────

func hostDurationWith(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDuration, "Duration.prototype.with")
	if err != nil {
		return value.Undefined, err
	}
	v := arg(args, 0)
	if !v.IsObjectLike() {
		return value.Undefined, vm.throwType("with() requires an object")
	}
	f, any, err := vm.toDurationRecord(v.Ref(), vm.readDur(cell))
	if err != nil {
		return value.Undefined, err
	}
	if !any {
		return value.Undefined, vm.throwType("with() requires at least one duration field")
	}
	return vm.createDuration(f)
}

func hostDurationNegated(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDuration, "Duration.prototype.negated")
	if err != nil {
		return value.Undefined, err
	}
	f := vm.readDur(cell)
	return vm.createDuration(negateDur(f))
}

func negateDur(f durFields) durFields {
	s := f.slice()
	for i := range s {
		s[i] = -s[i] + 0
	}
	return durFields{s[0], s[1], s[2], s[3], s[4], s[5], s[6], s[7], s[8], s[9]}
}

func hostDurationAbs(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDuration, "Duration.prototype.abs")
	if err != nil {
		return value.Undefined, err
	}
	s := vm.readDur(cell).slice()
	for i := range s {
		s[i] = math.Abs(s[i])
	}
	return vm.createDuration(durFields{s[0], s[1], s[2], s[3], s[4], s[5], s[6], s[7], s[8], s[9]})
}

func durationAddSub(vm *VM, this value.Value, args []value.Value, subtract bool) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDuration, "Duration.prototype.add")
	if err != nil {
		return value.Undefined, err
	}
	a := vm.readDur(cell)
	otherV, err := vm.toTemporalDuration(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	bCell, _ := vm.temporalCell(otherV, value.TagTemporalDuration)
	b := vm.readDur(bCell)
	if subtract {
		b = negateDur(b)
	}
	if a.hasCalendarUnits() || b.hasCalendarUnits() {
		return value.Undefined, vm.throwRange("a relativeTo is required to add durations with years, months, or weeks")
	}
	largest := largerUnit(defaultLargestUnit(a), defaultLargestUnit(b))
	total := new(big.Int).Add(durTimeNanos(a), durTimeNanos(b))
	return vm.createDuration(balanceTimeToFields(total, largest))
}

func hostDurationAdd(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return durationAddSub(vm, this, args, false)
}
func hostDurationSubtract(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return durationAddSub(vm, this, args, true)
}

func hostDurationValueOf(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, vm.throwType("Temporal.Duration.prototype.valueOf is not supported; use compare or a field instead")
}

func hostDurationToJSON(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return hostDurationToString(vm, this, nil)
}

// hostDurationToLocaleString is Temporal.Duration.prototype.toLocaleString. ECMA-402 replaces it with a
// wrapper over Intl.DurationFormat (construct from « locales, options », return FormatDurationToString);
// it is not a locale-flavoured toString. The `fallback` is only for a realm built without Intl.
func hostDurationToLocaleString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDuration, "Duration.prototype.toLocaleString")
	if err != nil {
		return value.Undefined, err
	}
	if !vm.durationFormatCtor.IsFunction() {
		return hostDurationToString(vm, this, nil)
	}
	obj, err := vm.ordinaryCreateFromConstructor(vm.durationFormatCtor, vm.durationFormatCtor)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.createDurationFormat(obj.Ref(), arg(args, 0), arg(args, 1)); err != nil {
		return value.Undefined, err
	}
	parts, err := vm.dfPartition(obj.Ref(), vm.readDur(cell))
	if err != nil {
		return value.Undefined, err
	}
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.val)
	}
	return vm.AllocString(b.String())
}

func hostDurationToString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDuration, "Duration.prototype.toString")
	if err != nil {
		return value.Undefined, err
	}
	f := vm.readDur(cell)
	opts, err := vm.getOptionsObject(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	// Spec read order (toString steps 5-7): fractionalSecondDigits, roundingMode, smallestUnit;
	// fractionalSecondDigits is read and validated unconditionally, even when smallestUnit overrides it,
	// and every option is read before ANY algorithmic validation.
	digits := -1 // auto
	if opts != 0 {
		fv, ferr := vm.getMember(opts, "fractionalSecondDigits")
		if ferr != nil {
			return value.Undefined, ferr
		}
		d, derr := vm.fractionalSecondDigits(fv)
		if derr != nil {
			return value.Undefined, derr
		}
		digits = d
	}
	mode, err := vm.toRoundingMode(opts, "trunc")
	if err != nil {
		return value.Undefined, err
	}
	su, err := vm.getTemporalUnit(opts, "smallestUnit", uNone, false)
	if err != nil {
		return value.Undefined, err
	}
	switch su {
	case uSecond:
		digits = 0
	case uMillisecond:
		digits = 3
	case uMicrosecond:
		digits = 6
	case uNanosecond:
		digits = 9
	case uNone:
		// keep the fractionalSecondDigits precision read above
	default: // minute/hour/day/… are not valid smallestUnit values for Duration.toString
		return value.Undefined, vm.throwRange("invalid smallestUnit for Duration.toString")
	}
	rounded, err := vm.roundDurationForString(f, digits, mode)
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(durationToString(rounded, digits))
}

// secondsStringPrecision is ToSecondsStringPrecisionRecord for an already-resolved fractional digit
// count (smallestUnit having been folded into it): the unit the time part is rounded to and the
// increment of that unit. `auto` (-1) and 9 digits both mean "1 nanosecond", i.e. no rounding.
func secondsStringPrecision(digits int) (tunit, int64) {
	switch {
	case digits < 0:
		return uNanosecond, 1
	case digits == 0:
		return uSecond, 1
	case digits <= 3:
		return uMillisecond, pow10(3 - digits)
	case digits <= 6:
		return uMicrosecond, pow10(6 - digits)
	default:
		return uNanosecond, pow10(9 - digits)
	}
}

func pow10(n int) int64 {
	p := int64(1)
	for ; n > 0; n-- {
		p *= 10
	}
	return p
}

// roundDurationForString implements Temporal.Duration.prototype.toString steps 11-16: the TIME portion
// is rounded to the string precision with roundingMode, then re-balanced up to the duration's own
// largest unit (but never past DAY — the date part's years/months/weeks are untouched, so a carry out
// of the hours lands in days and stops there). The re-balanced duration must still be a valid Duration.
func (vm *VM) roundDurationForString(f durFields, digits int, mode string) (durFields, error) {
	unit, inc := secondsStringPrecision(digits)
	// Rounding to a single nanosecond cannot change anything, and the spec returns the duration
	// unbalanced in that case (step 10) — "PT90S" must not become "PT1M30S".
	if unit == uNanosecond && inc == 1 {
		return f, nil
	}
	largest := largerUnit(defaultLargestUnit(f), uSecond)
	if largest > uDay {
		largest = uDay
	}
	// ToInternalDurationRecord keeps days in the DATE part, so the time total excludes them.
	timeOnly := f
	timeOnly.days = 0
	rounded := roundToIncrement(durTimeNanos(timeOnly), incrementNanos(unit, int(inc)), mode)
	out := balanceTimeToFields(rounded, largest)
	out.years, out.months, out.weeks = f.years, f.months, f.weeks
	out.days += f.days
	if !isValidDuration(out) {
		return durFields{}, vm.throwRange("rounded Duration is out of range")
	}
	return out, nil
}

func hostDurationRound(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDuration, "Duration.prototype.round")
	if err != nil {
		return value.Undefined, err
	}
	f := vm.readDur(cell)
	ro := arg(args, 0)
	var opts uint32
	smallest := uNone
	if ro.IsString() || ro.IsStringConst() {
		u, ok := unitNames[vm.toString(ro)]
		if !ok || u == uAuto {
			return value.Undefined, vm.throwRange("invalid smallestUnit")
		}
		smallest = u
	} else {
		opts, err = vm.getOptionsObject(ro)
		if err != nil {
			return value.Undefined, err
		}
		if opts == 0 {
			return value.Undefined, vm.throwType("round() requires an options object or unit string")
		}
	}
	// Spec read order (Duration.prototype.round): largestUnit, relativeTo, roundingIncrement,
	// roundingMode, smallestUnit — relativeTo is validated BEFORE the "a unit is required" check.
	largest, err := vm.getTemporalUnit(opts, "largestUnit", uNone, true)
	if err != nil {
		return value.Undefined, err
	}
	rel, err := vm.toRelativeTo(opts)
	if err != nil {
		return value.Undefined, err
	}
	inc, err := vm.getRoundingIncrement(opts)
	if err != nil {
		return value.Undefined, err
	}
	mode, err := vm.toRoundingMode(opts, "halfExpand")
	if err != nil {
		return value.Undefined, err
	}
	if opts != 0 {
		smallest, err = vm.getTemporalUnit(opts, "smallestUnit", uNone, false)
		if err != nil {
			return value.Undefined, err
		}
	}
	if smallest == uNone && largest == uNone {
		return value.Undefined, vm.throwRange("either smallestUnit or largestUnit is required")
	}
	if smallest == uNone {
		smallest = uNanosecond
	}
	if largest == uNone || largest == uAuto {
		largest = largerUnit(defaultLargestUnit(f), smallest)
	}
	if smallest > largest {
		return value.Undefined, vm.throwRange("smallestUnit is larger than largestUnit")
	}
	if err := vm.validateRoundingIncrement(smallest, inc); err != nil {
		return value.Undefined, err
	}
	// Rounding a DATE-category unit to an increment greater than 1 and balancing in the same call are
	// mutually exclusive: the spec refuses the combination. The test is against largestUnit AFTER it
	// defaults: `{smallestUnit:"days", roundingIncrement:30}` is fine, adding `largestUnit:"weeks"` is a
	// RangeError.
	if inc > 1 && smallest >= uDay && largest != smallest {
		return value.Undefined, vm.throwRange("cannot round a calendar unit to an increment greater than 1 while also balancing to a larger unit")
	}
	// With a relativeTo present, always go through the relative engine (step 26 branches on
	// "plainRelativeTo is not undefined", not on the units): even a pure minutes rounding is a DIFFERENCE
	// from the reference, so both must be representable. The flat 24h path is only for a time-unit
	// rounding with NO reference, as in Duration.prototype.total.
	needsRel := f.hasCalendarUnits() || isCalendarUnit(smallest) || isCalendarUnit(largest) ||
		rel.kind != relNone
	if !needsRel {
		total := durTimeNanos(f)
		rounded := roundToIncrement(total, incrementNanos(smallest, inc), mode)
		return vm.createDuration(balanceTimeToFields(rounded, largest))
	}
	if rel.kind == relNone {
		return value.Undefined, vm.throwRange("a relativeTo is required to round durations with years, months, or weeks")
	}
	// Duration.prototype.round NORMALIZES before it rounds: it adds the whole duration to relativeTo and
	// RE-DIFFERENCES relativeTo → target at largestUnit (DifferenceRelativeDateTime), rounding that, not the
	// authored fields (5y6m7w8d relative to 2020-04-01 re-derives as 5y7m…, so weeks give 5y7m3w, not
	// 5y6m8w). Only Duration.round needs this: the since/until callers of roundRelativeDuration already hand
	// it a difference-derived duration, so normalizing inside it would apply it twice.
	//
	// The ZONED case re-differences too (step 26 AddZonedDateTime, then DifferenceZonedDateTimeWithRounding
	// from the reference): 40 days at largestUnit "months" is P1M9D as against a PlainDate. A time
	// largestUnit is exempt: DifferenceZonedDateTimeWithRounding step 1 makes it a pure instant difference,
	// which roundRelativeDuration already short-circuits.
	if rel.kind == relPlainDate {
		f = vm.normalizeDurationRelative(rel, f, largest)
	} else if rel.kind == relZoned && largest >= uDay {
		target, terr := vm.relPosNs(rel, dateDuration{int(f.years), int(f.months), int(f.weeks), int(f.days)},
			durTimeNanos(durFields{hours: f.hours, minutes: f.minutes, seconds: f.seconds, ms: f.ms, us: f.us, ns: f.ns}))
		if terr != nil {
			return value.Undefined, terr
		}
		if !isValidEpochNs(target) {
			return value.Undefined, vm.throwRange("rounding reference date-time is outside the supported range")
		}
		f, err = vm.differenceZonedDateTime(rel, target, largest)
		if err != nil {
			return value.Undefined, err
		}
		// DifferenceZonedDateTimeWithRounding step 3: at nanosecond precision with an increment of 1 the
		// spec RETURNS the difference without entering RoundRelativeDuration; the nudge it skips asks the
		// zone for the NEXT day's boundary, which a reference on the last representable instant lacks.
		//
		// It belongs INSIDE this branch: a TIME largestUnit takes step 1 (a pure DifferenceInstant), and
		// short-circuiting there would return the AUTHORED fields instead of measuring a 25-hour day.
		if smallest == uNanosecond && inc == 1 {
			return vm.createDuration(f)
		}
	}
	out, err := vm.roundRelativeDuration(rel, f, largest, smallest, inc, mode)
	if err != nil {
		return value.Undefined, err
	}
	return vm.createDuration(out)
}

func hostDurationTotal(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalDuration, "Duration.prototype.total")
	if err != nil {
		return value.Undefined, err
	}
	f := vm.readDur(cell)
	to := arg(args, 0)
	unit := uNone
	var opts uint32
	if to.IsString() || to.IsStringConst() {
		u, ok := unitNames[vm.toString(to)]
		if !ok || u == uAuto {
			return value.Undefined, vm.throwRange("invalid unit")
		}
		unit = u
	} else {
		opts, err = vm.getOptionsObject(to)
		if err != nil {
			return value.Undefined, err
		}
		if opts == 0 {
			return value.Undefined, vm.throwType("total() requires a unit")
		}
	}
	// Spec read order (Duration.prototype.total): relativeTo is validated BEFORE the required unit.
	rel, err := vm.toRelativeTo(opts)
	if err != nil {
		return value.Undefined, err
	}
	if opts != 0 {
		unit, err = vm.getTemporalUnit(opts, "unit", uNone, false)
		if err != nil {
			return value.Undefined, err
		}
	}
	if unit == uNone {
		return value.Undefined, vm.throwRange("unit is required")
	}
	// With a relativeTo present, always go through the relative engine: even a pure time-unit total
	// computes (and range-checks) the reference + duration. The flat 24h ratio is only for NO reference.
	needsRel := f.hasCalendarUnits() || isCalendarUnit(unit) || rel.kind != relNone
	if !needsRel {
		q := new(big.Rat).SetFrac(durTimeNanos(f), big.NewInt(unitNanos(unit)))
		res, _ := q.Float64()
		return value.Number(res), nil
	}
	if rel.kind == relNone {
		return value.Undefined, vm.throwRange("a relativeTo is required to total durations with years, months, or weeks")
	}
	total, err := vm.totalRelativeDuration(rel, f, unit)
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(total), nil
}

// ── time-duration nanosecond math (big.Int, exact) ───────────────────────────────────

// unitNanos returns the number of nanoseconds in one of the given time unit (day = 24h).
func unitNanos(u tunit) int64 {
	switch u {
	case uNanosecond:
		return 1
	case uMicrosecond:
		return 1_000
	case uMillisecond:
		return 1_000_000
	case uSecond:
		return 1_000_000_000
	case uMinute:
		return 60_000_000_000
	case uHour:
		return 3_600_000_000_000
	case uDay:
		return 86_400_000_000_000
	}
	return 1
}

// durTimeNanos returns the total nanoseconds of the time portion (days as 24h) as a big.Int.
func durTimeNanos(f durFields) *big.Int {
	add := func(acc *big.Int, v float64, scale int64) {
		t := new(big.Int)
		big.NewFloat(v).Int(t) // v is an integer-valued float64
		t.Mul(t, big.NewInt(scale))
		acc.Add(acc, t)
	}
	acc := new(big.Int)
	add(acc, f.days, 86_400_000_000_000)
	add(acc, f.hours, 3_600_000_000_000)
	add(acc, f.minutes, 60_000_000_000)
	add(acc, f.seconds, 1_000_000_000)
	add(acc, f.ms, 1_000_000)
	add(acc, f.us, 1_000)
	add(acc, f.ns, 1)
	return acc
}

// balanceTimeToFields distributes total nanoseconds across time fields up to largestUnit (≤ day).
func balanceTimeToFields(total *big.Int, largest tunit) durFields {
	neg := total.Sign() < 0
	n := new(big.Int).Abs(total)
	var f durFields
	// big.Int.Int64() WRAPS once the value leaves int64, and the caller can only reject an out-of-range
	// result if it is not already wrapped; go through big.Float, which saturates to ±Inf so isValidDuration
	// sees a non-finite field.
	toF := func(v *big.Int) float64 {
		f, _ := new(big.Float).SetInt(v).Float64()
		return f
	}
	div := func(scale int64) float64 {
		q, r := new(big.Int).QuoRem(n, big.NewInt(scale), new(big.Int))
		n = r
		return toF(q)
	}
	switch {
	case largest >= uDay:
		f.days = div(86_400_000_000_000)
		fallthrough
	case largest == uHour:
		f.hours = div(3_600_000_000_000)
		fallthrough
	case largest == uMinute:
		f.minutes = div(60_000_000_000)
		fallthrough
	case largest == uSecond:
		f.seconds = div(1_000_000_000)
		fallthrough
	case largest == uMillisecond:
		f.ms = div(1_000_000)
		fallthrough
	case largest == uMicrosecond:
		f.us = div(1_000)
		fallthrough
	default:
		f.ns = toF(n)
	}
	if neg {
		f = negateDur(f)
	}
	return f
}

// defaultLargestUnit returns the largest non-zero unit of f (nanosecond if empty).
func defaultLargestUnit(f durFields) tunit {
	switch {
	case f.years != 0:
		return uYear
	case f.months != 0:
		return uMonth
	case f.weeks != 0:
		return uWeek
	case f.days != 0:
		return uDay
	case f.hours != 0:
		return uHour
	case f.minutes != 0:
		return uMinute
	case f.seconds != 0:
		return uSecond
	case f.ms != 0:
		return uMillisecond
	case f.us != 0:
		return uMicrosecond
	default:
		return uNanosecond
	}
}

func largerUnit(a, b tunit) tunit {
	if a > b {
		return a
	}
	return b
}

// ── ISO 8601 serialization + parse ───────────────────────────────────────────────────

// durationToString is TemporalDurationToString: pure serialization at the given precision. Any
// rounding (and the roundingMode it needs) has already been applied to f by roundDurationForString.
func durationToString(f durFields, digits int) string {
	sign := durationSign(f)
	abs := func(v float64) string { return strconv.FormatFloat(math.Abs(v), 'f', -1, 64) }
	var b strings.Builder
	if sign < 0 {
		b.WriteByte('-')
	}
	b.WriteByte('P')
	if f.years != 0 {
		b.WriteString(abs(f.years) + "Y")
	}
	if f.months != 0 {
		b.WriteString(abs(f.months) + "M")
	}
	if f.weeks != 0 {
		b.WriteString(abs(f.weeks) + "W")
	}
	if f.days != 0 {
		b.WriteString(abs(f.days) + "D")
	}
	// combined sub-minute nanoseconds, then optional rounding to `digits` fractional places
	subNs := new(big.Int)
	{
		add := func(v float64, scale int64) {
			t := new(big.Int)
			big.NewFloat(math.Abs(v)).Int(t)
			t.Mul(t, big.NewInt(scale))
			subNs.Add(subNs, t)
		}
		add(f.seconds, 1_000_000_000)
		add(f.ms, 1_000_000)
		add(f.us, 1_000)
		add(f.ns, 1)
	}
	var timePart strings.Builder
	if f.hours != 0 {
		timePart.WriteString(abs(f.hours) + "H")
	}
	if f.minutes != 0 {
		timePart.WriteString(abs(f.minutes) + "M")
	}
	// seconds component: included if non-zero, or fractionalDigits forces it (digits >= 0), unless minute-only (digits==-2)
	emitSeconds := digits != -2 && (subNs.Sign() != 0 || digits >= 0)
	if emitSeconds {
		secInt := new(big.Int)
		frac := new(big.Int)
		secInt.QuoRem(subNs, big.NewInt(1_000_000_000), frac)
		timePart.WriteString(secInt.String())
		fracStr := fractionFromNanos(int(frac.Int64()), digits)
		timePart.WriteString(fracStr)
		timePart.WriteString("S")
	}
	if timePart.Len() > 0 {
		b.WriteByte('T')
		b.WriteString(timePart.String())
	}
	s := b.String()
	if s == "P" || s == "-P" {
		return "PT0S" // zero duration
	}
	return s
}

// fractionFromNanos renders a 0..999999999 nanosecond remainder as a ".xxx" suffix for `digits` places
// (-1 = auto: trim trailing zeros / omit if zero; 0 = omit).
func fractionFromNanos(nanos, digits int) string {
	if digits == 0 {
		return ""
	}
	full := padInt(nanos, 9)
	if digits > 0 {
		if digits > 9 {
			digits = 9
		}
		return "." + full[:digits]
	}
	full = strings.TrimRight(full, "0")
	if full == "" {
		return ""
	}
	return "." + full
}

var durationRe = regexp.MustCompile(`^([+-−])?[Pp](?:(\d+)[Yy])?(?:(\d+)[Mm])?(?:(\d+)[Ww])?(?:(\d+)[Dd])?(?:[Tt](?:(\d+)(?:[.,](\d{1,9}))?[Hh])?(?:(\d+)(?:[.,](\d{1,9}))?[Mm])?(?:(\d+)(?:[.,](\d{1,9}))?[Ss])?)?$`)

func (vm *VM) parseDurationString(s string) (durFields, error) {
	m := durationRe.FindStringSubmatch(s)
	if m == nil {
		return durFields{}, vm.throwRange("invalid ISO 8601 duration string")
	}
	// at least one component required, and a 'T' must be followed by ≥1 time component
	hasDate := m[2] != "" || m[3] != "" || m[4] != "" || m[5] != ""
	hasTime := m[6] != "" || m[8] != "" || m[10] != ""
	hasTDesignator := strings.ContainsAny(s, "Tt")
	if !hasDate && !hasTime {
		return durFields{}, vm.throwRange("empty duration")
	}
	if hasTDesignator && !hasTime {
		return durFields{}, vm.throwRange("duration with T but no time component")
	}
	// A TemporalDecimalFraction terminates the time part: a fraction on hours forbids BOTH the minutes and
	// seconds components, on minutes the seconds component ("P1Y1M1W1DT0.5H5S" and "PT2H3.2M3S" are invalid).
	if m[7] != "" && (m[8] != "" || m[10] != "") {
		return durFields{}, vm.throwRange("a fractional hour must be the last time component")
	}
	if m[9] != "" && m[10] != "" {
		return durFields{}, vm.throwRange("a fractional minute must be the last time component")
	}
	pi := func(s string) float64 {
		if s == "" {
			return 0
		}
		n, _ := strconv.ParseFloat(s, 64)
		return n
	}
	var f durFields
	f.years = pi(m[2])
	f.months = pi(m[3])
	f.weeks = pi(m[4])
	f.days = pi(m[5])
	f.hours = pi(m[6])
	// ParseTemporalDurationString steps 20-28: a fraction cascades ONE unit at a time (hours → minutes →
	// seconds → ms → µs → ns), each field the FLOOR of its stage. All of it is exact integer arithmetic over
	// a fixed 1e9 denominator; float64 loses "PT46H66M71.50040904S".
	const den = 1_000_000_000
	scaled := func(frac string) *big.Int { // 0.frac as a numerator over den
		n, _ := new(big.Int).SetString(frac+strings.Repeat("0", 9-len(frac)), 10)
		return n
	}
	whole := func(s string) *big.Int { // an integer field as a numerator over den
		n, _ := new(big.Int).SetString(s, 10)
		return n.Mul(n, big.NewInt(den))
	}
	// floorRem splits a numerator-over-den into its integer part and the leftover numerator. The integer
	// part goes through big.Float, not Int64: digits are unbounded and "PT" + "9"×1000 + "M" must come out
	// as +Infinity for IsValidDuration to reject it.
	floorRem := func(num *big.Int) (float64, *big.Int) {
		q, r := new(big.Int).QuoRem(num, big.NewInt(den), new(big.Int))
		v, _ := new(big.Float).SetInt(q).Float64()
		return v, r
	}
	sixty := big.NewInt(60)
	minNum := new(big.Int)
	switch {
	case m[7] != "":
		minNum = scaled(m[7]).Mul(scaled(m[7]), sixty)
	case m[8] != "":
		minNum = whole(m[8])
	}
	f.minutes, minNum = floorRem(minNum) // minNum now holds the leftover fraction of a minute
	var secNum *big.Int
	switch {
	case m[9] != "":
		secNum = scaled(m[9]).Mul(scaled(m[9]), sixty)
	case m[10] != "":
		secNum = whole(m[10])
	default:
		secNum = minNum.Mul(minNum, sixty)
	}
	var rem *big.Int
	f.seconds, rem = floorRem(secNum)
	if m[11] != "" {
		rem = scaled(m[11])
	}
	f.ms, rem = floorRem(rem.Mul(rem, big.NewInt(1000)))
	f.us, rem = floorRem(rem.Mul(rem, big.NewInt(1000)))
	f.ns, _ = floorRem(rem.Mul(rem, big.NewInt(1000)))
	if m[1] == "-" || m[1] == "−" {
		f = negateDur(f)
	}
	if !isValidDuration(f) {
		return durFields{}, vm.throwRange("duration out of range")
	}
	return f, nil
}

// ── install ────────────────────────────────────────────────────────────────────────

func (vm *VM) installTemporalDuration(ns value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	ctor, err := vm.installTemporalCtor(ns, "Duration", tkDuration, proto, hostDurationCtor, 0,
		map[string]HostFunc{"from": hostDurationFrom, "compare": hostDurationCompare})
	if err != nil {
		return err
	}
	if err := vm.setMethodLengths(ctor.Ref(), map[string]int{"from": 1, "compare": 2}); err != nil {
		return err
	}
	if err := vm.installGetters(proto.Ref(), map[string]HostFunc{
		"years": durGetter(value.DurYearsOff), "months": durGetter(value.DurMonthsOff),
		"weeks": durGetter(value.DurWeeksOff), "days": durGetter(value.DurDaysOff),
		"hours": durGetter(value.DurHoursOff), "minutes": durGetter(value.DurMinutesOff),
		"seconds": durGetter(value.DurSecondsOff), "milliseconds": durGetter(value.DurMillisOff),
		"microseconds": durGetter(value.DurMicrosOff), "nanoseconds": durGetter(value.DurNanosOff),
		"sign": hostDurationSign, "blank": hostDurationBlank,
	}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"with": hostDurationWith, "negated": hostDurationNegated, "abs": hostDurationAbs,
		"add": hostDurationAdd, "subtract": hostDurationSubtract,
		"round": hostDurationRound, "total": hostDurationTotal,
		"toString": hostDurationToString, "toJSON": hostDurationToJSON,
		"toLocaleString": hostDurationToLocaleString, "valueOf": hostDurationValueOf,
	}); err != nil {
		return err
	}
	return vm.setMethodLengths(proto.Ref(), map[string]int{
		"with": 1, "negated": 0, "abs": 0, "add": 1, "subtract": 1,
		"round": 1, "total": 1, "toString": 0, "toJSON": 0, "toLocaleString": 0, "valueOf": 0,
	})
}
