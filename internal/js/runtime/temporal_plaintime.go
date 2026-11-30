package runtime

// Temporal.PlainTime — wall-clock time (hour..nanosecond), no date or zone. Stored in a TagTemporalTime
// leaf cell (6 int32). This file also holds the shared time-of-day helpers (validity, regulation, ns-of-day
// balancing) that PlainDateTime / ZonedDateTime reuse.

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

type wallTime struct{ hour, minute, second, ms, us, ns int }

func (vm *VM) readTime(cell uint32) wallTime {
	return wallTime{
		vm.readI32(cell, value.TimeHourOff), vm.readI32(cell, value.TimeMinuteOff),
		vm.readI32(cell, value.TimeSecondOff), vm.readI32(cell, value.TimeMilliOff),
		vm.readI32(cell, value.TimeMicroOff), vm.readI32(cell, value.TimeNanoOff),
	}
}

func (vm *VM) writeTime(cell uint32, t wallTime) {
	vm.writeI32(cell, value.TimeHourOff, t.hour)
	vm.writeI32(cell, value.TimeMinuteOff, t.minute)
	vm.writeI32(cell, value.TimeSecondOff, t.second)
	vm.writeI32(cell, value.TimeMilliOff, t.ms)
	vm.writeI32(cell, value.TimeMicroOff, t.us)
	vm.writeI32(cell, value.TimeNanoOff, t.ns)
}

func isValidTime(t wallTime) bool {
	return t.hour >= 0 && t.hour <= 23 && t.minute >= 0 && t.minute <= 59 &&
		t.second >= 0 && t.second <= 59 && t.ms >= 0 && t.ms <= 999 &&
		t.us >= 0 && t.us <= 999 && t.ns >= 0 && t.ns <= 999
}

func clampTime(t wallTime) wallTime {
	clamp := func(v, hi int) int {
		if v < 0 {
			return 0
		}
		if v > hi {
			return hi
		}
		return v
	}
	return wallTime{clamp(t.hour, 23), clamp(t.minute, 59), clamp(t.second, 59),
		clamp(t.ms, 999), clamp(t.us, 999), clamp(t.ns, 999)}
}

// regulateTime applies the overflow mode ("constrain" clamps, "reject" throws on out-of-range).
func (vm *VM) regulateTime(t wallTime, overflow string) (wallTime, error) {
	if overflow == "reject" {
		if !isValidTime(t) {
			return t, vm.throwRange("time out of range")
		}
		return t, nil
	}
	return clampTime(t), nil
}

func timeNsOfDay(t wallTime) int64 {
	return ((((int64(t.hour)*60+int64(t.minute))*60+int64(t.second))*1000+int64(t.ms))*1000+int64(t.us))*1000 + int64(t.ns)
}

// balanceTimeFromNs distributes a within-day nanosecond count (already 0..86400e9-1 expected, but any
// big.Int accepted) into time fields plus the carried whole-day count.
func balanceTimeFromNs(total *big.Int) (dayCarry int64, t wallTime) {
	dayNs := big.NewInt(86_400_000_000_000)
	q := new(big.Int)
	r := new(big.Int)
	q.DivMod(total, dayNs, r) // Euclidean: r in [0, dayNs)
	dayCarry = q.Int64()
	n := r.Int64()
	t.hour = int(n / 3_600_000_000_000)
	n %= 3_600_000_000_000
	t.minute = int(n / 60_000_000_000)
	n %= 60_000_000_000
	t.second = int(n / 1_000_000_000)
	n %= 1_000_000_000
	t.ms = int(n / 1_000_000)
	n %= 1_000_000
	t.us = int(n / 1_000)
	t.ns = int(n % 1_000)
	return
}

func (vm *VM) createPlainTime(t wallTime) (value.Value, error) {
	obj, cell, err := vm.newTemporal(tkTime, value.TagTemporalTime, value.TimeBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeTime(cell, t)
	return obj, nil
}

// ── construction ─────────────────────────────────────────────────────────────────────

func hostPlainTimeCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNew("PlainTime"); err != nil {
		return value.Undefined, err
	}
	var t wallTime
	dst := []*int{&t.hour, &t.minute, &t.second, &t.ms, &t.us, &t.ns}
	for i, p := range dst {
		if i < len(args) && args[i] != value.Undefined {
			n, err := vm.toIntegerWithTruncation(args[i])
			if err != nil {
				return value.Undefined, err
			}
			*p = int(n)
		}
	}
	if !isValidTime(t) {
		return value.Undefined, vm.throwRange("time out of range")
	}
	cell, err := vm.attachTemporal(this, value.TagTemporalTime, value.TimeBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeTime(cell, t)
	return value.Undefined, nil
}

func hostPlainTimeFrom(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.toTemporalTime(arg(args, 0), arg(args, 1))
}

// toTemporalTime coerces item to a PlainTime, honoring options.overflow for objects/strings.
func (vm *VM) toTemporalTime(item, options value.Value) (value.Value, error) {
	if cell, ok := vm.temporalCell(item, value.TagTemporalTime); ok {
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createPlainTime(vm.readTime(cell))
	}
	if cell, ok := vm.temporalCell(item, value.TagTemporalDateTime); ok {
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createPlainTime(vm.readDateTime(cell).wallTime)
	}
	if cell, ok := vm.temporalCell(item, value.TagTemporalZonedDateTime); ok {
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createPlainTime(vm.zdtToDateTime(cell).wallTime)
	}
	if item.IsObjectLike() {
		t, any, err := vm.toTimeRecord(item.Ref(), wallTime{})
		if err != nil {
			return value.Undefined, err
		}
		if !any {
			return value.Undefined, vm.throwType("object has no time fields")
		}
		opts, err := vm.getOptionsObject(options)
		if err != nil {
			return value.Undefined, err
		}
		overflow, err := vm.toTemporalOverflow(opts)
		if err != nil {
			return value.Undefined, err
		}
		t, err = vm.regulateTime(t, overflow)
		if err != nil {
			return value.Undefined, err
		}
		return vm.createPlainTime(t)
	}
	if item.IsString() || item.IsStringConst() {
		t, err := vm.parseISOTime(vm.toString(item))
		if err != nil {
			return value.Undefined, err
		}
		if _, err := vm.getOverflowFromOptions(options); err != nil {
			return value.Undefined, err
		}
		return vm.createPlainTime(t)
	}
	return value.Undefined, vm.throwType("cannot convert value to a Temporal.PlainTime")
}

// getOverflowFromOptions validates+reads options.overflow even when the value is otherwise ignored
// (the spec still observes the Get + validity).
func (vm *VM) getOverflowFromOptions(options value.Value) (string, error) {
	opts, err := vm.getOptionsObject(options)
	if err != nil {
		return "", err
	}
	return vm.toTemporalOverflow(opts)
}

// toTimeRecord reads the (partial) time fields from obj. Returns merged fields, whether any was present,
// and any coercion error. Each field is ToIntegerWithTruncation. Reads alphabetical Get order.
func (vm *VM) toTimeRecord(obj uint32, base wallTime) (wallTime, bool, error) {
	t := base
	any := false
	type fld struct {
		name string
		p    *int
	}
	order := []fld{
		{"hour", &t.hour}, {"microsecond", &t.us}, {"millisecond", &t.ms},
		{"minute", &t.minute}, {"nanosecond", &t.ns}, {"second", &t.second},
	}
	for _, o := range order {
		v, err := vm.getMember(obj, o.name)
		if err != nil {
			return t, any, err
		}
		if v == value.Undefined {
			continue
		}
		any = true
		n, err := vm.toIntegerWithTruncation(v)
		if err != nil {
			return t, any, err
		}
		*o.p = int(n)
	}
	return t, any, nil
}

// ── getters ──────────────────────────────────────────────────────────────────────────

func timeGetter(off int) HostFunc {
	return func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
		cell, err := vm.requireTemporal(this, value.TagTemporalTime, "get PlainTime field")
		if err != nil {
			return value.Undefined, err
		}
		return value.Number(float64(vm.readI32(cell, off))), nil
	}
}

// ── methods ────────────────────────────────────────────────────────────────────────

func hostPlainTimeWith(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalTime, "PlainTime.prototype.with")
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
	t, any, err := vm.toTimeRecord(v.Ref(), vm.readTime(cell))
	if err != nil {
		return value.Undefined, err
	}
	if !any {
		return value.Undefined, vm.throwType("with() requires at least one time field")
	}
	opts, err := vm.getOptionsObject(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	overflow, err := vm.toTemporalOverflow(opts)
	if err != nil {
		return value.Undefined, err
	}
	t, err = vm.regulateTime(t, overflow)
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainTime(t)
}

// rejectCalendarOrTimeZone is IsPartialTemporalObject's failure half, shared by every `with`: the
// argument must be a plain property bag. A Temporal object carries its calendar in a slot, not a
// `calendar` property, so the slot check (step 2) is the only thing that rejects it.
func (vm *VM) rejectCalendarOrTimeZone(obj uint32) error {
	if cell := vm.objInternal(obj); cell != 0 {
		switch vm.mem.Cell(mem.Ref(cell)).Tag {
		case value.TagTemporalDate, value.TagTemporalDateTime, value.TagTemporalTime,
			value.TagTemporalYearMonth, value.TagTemporalMonthDay, value.TagTemporalZonedDateTime:
			return vm.throwType("with() does not accept a Temporal object")
		}
	}
	for _, name := range []string{"calendar", "timeZone"} {
		v, err := vm.getMember(obj, name)
		if err != nil {
			return err
		}
		if v != value.Undefined {
			return vm.throwType("object must not have a " + name + " property")
		}
	}
	return nil
}

func plainTimeAddSub(vm *VM, this value.Value, args []value.Value, subtract bool) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalTime, "PlainTime.prototype.add")
	if err != nil {
		return value.Undefined, err
	}
	durV, err := vm.toTemporalDuration(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	dCell, _ := vm.temporalCell(durV, value.TagTemporalDuration)
	d := vm.readDur(dCell)
	if subtract {
		d = negateDur(d)
	}
	total := new(big.Int).Add(big.NewInt(timeNsOfDay(vm.readTime(cell))), durTimeNanos(d))
	_, t := balanceTimeFromNs(total) // discard the day carry (wall-clock wraps)
	return vm.createPlainTime(t)
}

func hostPlainTimeAdd(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return plainTimeAddSub(vm, this, args, false)
}
func hostPlainTimeSubtract(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return plainTimeAddSub(vm, this, args, true)
}

func plainTimeDiff(vm *VM, this value.Value, args []value.Value, since bool) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalTime, "PlainTime.prototype.until")
	if err != nil {
		return value.Undefined, err
	}
	otherV, err := vm.toTemporalTime(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(otherV, value.TagTemporalTime)
	opts, err := vm.getOptionsObject(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	// GetDifferenceSettings reads all four options — largestUnit, roundingIncrement, roundingMode,
	// smallestUnit — BEFORE any algorithmic validation (see temporal_plaindatetime.go for the note).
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
	// Resolve `auto` BEFORE the unit-category guard: uAuto is a sentinel numerically above uHour.
	if largest == uAuto {
		largest = largerUnit(uHour, smallest)
	}
	if smallest > uHour || largest > uHour {
		return value.Undefined, vm.throwRange("PlainTime difference units must be hours or smaller")
	}
	// LargerOfTwoTemporalUnits(largestUnit, smallestUnit) must be largestUnit.
	if smallest > largest {
		return value.Undefined, vm.throwRange("smallestUnit is larger than largestUnit")
	}
	if err := vm.validateRoundingIncrement(smallest, inc); err != nil {
		return value.Undefined, err
	}

	// other - this; `since` negates the RESULT duration below and rounds with the negated MODE, so the
	// numeric difference must not be negated here too.
	diff := timeNsOfDay(vm.readTime(oCell)) - timeNsOfDay(vm.readTime(cell))
	if since {
		mode = negateRoundingMode(mode)
	}
	rounded := roundToIncrement(big.NewInt(diff), incrementNanos(smallest, inc), mode)
	f := balanceTimeToFields(rounded, largest)
	if since {
		f = negateDur(f)
	}
	return vm.createDuration(f)
}

func negateRoundingMode(mode string) string {
	switch mode {
	case "ceil":
		return "floor"
	case "floor":
		return "ceil"
	case "halfCeil":
		return "halfFloor"
	case "halfFloor":
		return "halfCeil"
	}
	return mode
}

func hostPlainTimeUntil(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return plainTimeDiff(vm, this, args, false)
}
func hostPlainTimeSince(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return plainTimeDiff(vm, this, args, true)
}

func hostPlainTimeRound(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalTime, "PlainTime.prototype.round")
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
	if smallest == uNone {
		return value.Undefined, vm.throwRange("smallestUnit is required")
	}
	if smallest > uHour {
		// GetTemporalUnitValuedOption(roundTo, "smallestUnit", TIME, REQUIRED): a PlainTime has no date,
		// so "day" is not one of its units — round({smallestUnit:"day"}) is a RangeError, not a no-op.
		return value.Undefined, vm.throwRange("invalid smallestUnit for PlainTime.round")
	}
	if err := vm.validateRoundingIncrement(smallest, inc); err != nil {
		return value.Undefined, err
	}
	rounded := roundToIncrement(big.NewInt(timeNsOfDay(vm.readTime(cell))), incrementNanos(smallest, inc), mode)
	_, t := balanceTimeFromNs(rounded)
	return vm.createPlainTime(t)
}

func hostPlainTimeEquals(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalTime, "PlainTime.prototype.equals")
	if err != nil {
		return value.Undefined, err
	}
	otherV, err := vm.toTemporalTime(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(otherV, value.TagTemporalTime)
	return value.Bool(timeNsOfDay(vm.readTime(cell)) == timeNsOfDay(vm.readTime(oCell))), nil
}

func hostPlainTimeCompare(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	aV, err := vm.toTemporalTime(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	bV, err := vm.toTemporalTime(arg(args, 1), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	aCell, _ := vm.temporalCell(aV, value.TagTemporalTime)
	bCell, _ := vm.temporalCell(bV, value.TagTemporalTime)
	a, b := timeNsOfDay(vm.readTime(aCell)), timeNsOfDay(vm.readTime(bCell))
	switch {
	case a < b:
		return value.Number(-1), nil
	case a > b:
		return value.Number(1), nil
	}
	return value.Number(0), nil
}

func hostPlainTimeValueOf(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, vm.throwType("Temporal.PlainTime.prototype.valueOf is not supported; use compare or equals")
}

func hostPlainTimeToString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalTime, "PlainTime.prototype.toString")
	if err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	digits, mode, err := vm.timeStringPrecision(opts)
	if err != nil {
		return value.Undefined, err
	}
	t := vm.readTime(cell)
	if digits >= 0 || mode != "trunc" {
		inc := timePrecisionIncrement(digits)
		rounded := roundToIncrement(big.NewInt(timeNsOfDay(t)), inc, mode)
		_, t = balanceTimeFromNs(rounded)
	}
	return vm.AllocString(formatPlainTime(t, digits))
}

func hostPlainTimeToJSON(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalTime, "PlainTime.prototype.toJSON")
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(formatPlainTime(vm.readTime(cell), -1))
}

// timeStringPrecision reads {smallestUnit, fractionalDigits, roundingMode} → (digits, mode). digits:
// -1 auto, 0..9 fixed. smallestUnit overrides fractionalDigits.
func (vm *VM) timeStringPrecision(opts uint32) (int, string, error) {
	digits, mode, err := vm.readTimeStringOptions(opts)
	if err != nil {
		return 0, "", err
	}
	su, err := vm.getTemporalUnit(opts, "smallestUnit", uNone, false)
	if err != nil {
		return 0, "", err
	}
	digits, err = vm.resolveTimePrecision(su, digits)
	return digits, mode, err
}

// readTimeStringOptions reads the two toString precision options that precede smallestUnit
// alphabetically — fractionalSecondDigits, then roundingMode.
//
// fractionalSecondDigits is read (and validated) unconditionally, before roundingMode and smallestUnit,
// though only used when smallestUnit is absent; the getter is observable.
func (vm *VM) readTimeStringOptions(opts uint32) (int, string, error) {
	digits := -1
	if opts != 0 {
		fv, ferr := vm.getMember(opts, "fractionalSecondDigits")
		if ferr != nil {
			return 0, "", ferr
		}
		if digits, ferr = vm.fractionalSecondDigits(fv); ferr != nil {
			return 0, "", ferr
		}
	}
	mode, err := vm.toRoundingMode(opts, "trunc")
	return digits, mode, err
}

// resolveTimePrecision is ToSecondsStringPrecisionRecord's smallestUnit half: it maps a smallestUnit
// onto a fixed digit count, keeps the fractionalSecondDigits value when smallestUnit is absent, and
// REJECTS a unit that is not a time unit. It is split from the reading so a caller whose options
// interleave alphabetically — ZonedDateTime.toString reads timeZoneName AFTER smallestUnit — can read
// every option first and validate afterwards, which is what the spec's "all options are read and cast
// before any algorithmic validation" note requires.
func (vm *VM) resolveTimePrecision(su tunit, digits int) (int, error) {
	switch su {
	case uMinute:
		return -3, nil // omit seconds
	case uSecond:
		return 0, nil
	case uMillisecond:
		return 3, nil
	case uMicrosecond:
		return 6, nil
	case uNanosecond:
		return 9, nil
	case uNone:
		// smallestUnit was absent: the fractionalSecondDigits value decides the precision.
		return digits, nil
	}
	return 0, vm.throwRange("invalid smallestUnit")
}

// fractionalSecondDigits implements GetTemporalFractionalSecondDigitsOption on an already-read option
// value: undefined → -1 (auto); a Number → floor(n), rejecting NaN/±Infinity or n outside 0..9; a
// non-Number is accepted only if it stringifies to "auto" (else RangeError). Shared by the time-type
// and Duration toStrings.
func (vm *VM) fractionalSecondDigits(fv value.Value) (int, error) {
	if fv == value.Undefined {
		return -1, nil
	}
	if fv.IsNumber() {
		f := fv.Number()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, vm.throwRange("fractionalSecondDigits out of range")
		}
		n := math.Floor(f)
		if n < 0 || n > 9 {
			return 0, vm.throwRange("fractionalSecondDigits out of range")
		}
		return int(n), nil
	}
	s, err := vm.toStringErr(fv)
	if err != nil {
		return 0, err
	}
	if s != "auto" {
		return 0, vm.throwRange("invalid fractionalSecondDigits")
	}
	return -1, nil
}

// timePrecisionIncrement returns the ns rounding increment for a fixed-digit precision (auto → 1).
func timePrecisionIncrement(digits int) *big.Int {
	switch {
	case digits == -3: // minute
		return big.NewInt(60_000_000_000)
	case digits <= 0:
		if digits == 0 {
			return big.NewInt(1_000_000_000)
		}
		return big.NewInt(1)
	}
	inc := int64(1_000_000_000)
	for i := 0; i < digits; i++ {
		inc /= 10
	}
	return big.NewInt(inc)
}

// formatPlainTime renders "HH:MM:SS.fff"; digits: -1 auto, -3 omit seconds, 0 no fraction, n fixed.
func formatPlainTime(t wallTime, digits int) string {
	var b strings.Builder
	b.WriteString(padInt(t.hour, 2))
	b.WriteByte(':')
	b.WriteString(padInt(t.minute, 2))
	if digits == -3 {
		return b.String()
	}
	b.WriteByte(':')
	b.WriteString(padInt(t.second, 2))
	b.WriteString(fractionString(t.ms, t.us, t.ns, digits))
	return b.String()
}

// ── ISO time string parse ──────────────────────────────────────────────────────────

// The AnnotatedTime production of TemporalTimeString:
//
//	AnnotatedTime ::: TimeDesignator TimeSpec DateTimeUTCOffset? TimeZoneAnnotation? Annotations?
//	                | TimeSpecWithOptionalOffsetNotAmbiguous TimeZoneAnnotation? Annotations?
//
// A leading "T"/"t" designator is part of the grammar (group 1). TimeSpec's separators are
// all-or-nothing, which is why minute/second/fraction appear twice: groups 3-5 are the extended form,
// 6-8 the basic one; a single ":?" per field would accept the mixed "00:0000".
var isoTimeRe = regexp.MustCompile(`^([Tt])?(\d{2})(?::(\d{2})(?::(\d{2})(?:[.,](\d{1,9}))?)?|(\d{2})(?:(\d{2})(?:[.,](\d{1,9}))?)?)?` +
	`([+-]\d{2}(?::?\d{2}(?::?\d{2}(?:[.,]\d{1,9})?)?)?)?((?:\[[^\]]*\])*)$`)

// timeStringDateHeadRe matches the DATE head of the AnnotatedDateTime form of a TemporalTimeString,
// including its date/time separator. It is what routes a string to the full date-time parser; matching
// on "contains a T" instead misroutes "152330-08" (a basic-format time with a -08 offset).
var timeStringDateHeadRe = regexp.MustCompile(`^(?:[+-]\d{6}|\d{4})-?\d{2}-?\d{2}[Tt ]`)

// dateSpecYearMonthRe / validMonthDayRe implement the "[but not one of ValidMonthDay or
// DateSpecYearMonth]" restriction on TimeSpecWithOptionalOffsetNotAmbiguous.
var (
	dateSpecYearMonthRe = regexp.MustCompile(`^(?:[+-]\d{6}|\d{4})-?(\d{2})$`)
	validMonthDayRe     = regexp.MustCompile(`^(?:--)?(\d{2})-?(\d{2})$`)
)

// ambiguousTimeSpec reports whether a bare time spec (plus its optional offset, annotations already
// stripped) also reads as a year-month or a month-day — "2021-12" and "1214" are such strings, and the
// grammar makes them invalid as times unless a "T" designator disambiguates them.
func ambiguousTimeSpec(body string) bool {
	atoi := func(s string) int { n, _ := strconv.Atoi(s); return n }
	if m := dateSpecYearMonthRe.FindStringSubmatch(body); m != nil {
		if mo := atoi(m[1]); mo >= 1 && mo <= 12 {
			return true
		}
	}
	if m := validMonthDayRe.FindStringSubmatch(body); m != nil {
		mo, d := atoi(m[1]), atoi(m[2])
		// A month-day carries no year, so February is judged by a leap year: "0229" IS ambiguous.
		if mo >= 1 && mo <= 12 && d >= 1 && d <= daysInISOMonth(1972, mo) {
			return true
		}
	}
	return false
}

func (vm *VM) parseISOTime(s string) (wallTime, error) {
	// A string carrying a DATE part is a full DateTime, validated as one before taking the time, so
	// the date must still be legal (e.g. the extended year -000000 is invalid).
	if timeStringDateHeadRe.MatchString(s) {
		p, err := vm.parseISODateTime(s)
		if err != nil {
			return wallTime{}, err
		}
		if p.hasZ {
			return wallTime{}, vm.throwRange("a PlainTime string may not have a UTC designator")
		}
		if !p.hasTime {
			return wallTime{}, vm.throwRange("invalid ISO 8601 time string")
		}
		return p.time, nil
	}
	m := isoTimeRe.FindStringSubmatch(s)
	if m == nil {
		return wallTime{}, vm.throwRange("invalid ISO 8601 time string")
	}
	if off := m[9]; off != "" && !utcOffsetRe.MatchString(off) {
		return wallTime{}, vm.throwRange("invalid UTC offset '" + off + "'")
	}
	if _, err := vm.parseAnnotationCalendar(m[10]); err != nil { // RFC 9557 annotation validation
		return wallTime{}, err
	}
	if m[1] == "" { // no T designator ⇒ the spec's not-ambiguous restriction applies
		body := s
		if i := strings.IndexByte(body, '['); i >= 0 {
			body = body[:i]
		}
		if ambiguousTimeSpec(body) {
			return wallTime{}, vm.throwRange("'" + body + "' is ambiguous; a time needs a T designator")
		}
	}
	atoi := func(s string) int { n, _ := strconv.Atoi(s); return n }
	pick := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	t := wallTime{hour: atoi(m[2])}
	if v := pick(m[3], m[6]); v != "" {
		t.minute = atoi(v)
	}
	if v := pick(m[4], m[7]); v != "" {
		t.second = atoi(v)
	}
	if v := pick(m[5], m[8]); v != "" {
		frac := v + strings.Repeat("0", 9-len(v))
		t.ms = atoi(frac[0:3])
		t.us = atoi(frac[3:6])
		t.ns = atoi(frac[6:9])
	}
	if t.second == 60 {
		t.second = 59 // leap second → clamp
	}
	if !isValidTime(t) {
		return wallTime{}, vm.throwRange("time out of range")
	}
	return t, nil
}

// ── install ────────────────────────────────────────────────────────────────────────

func (vm *VM) installTemporalPlainTime(ns value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	ctor, err := vm.installTemporalCtor(ns, "PlainTime", tkTime, proto, hostPlainTimeCtor, 0,
		map[string]HostFunc{"from": hostPlainTimeFrom, "compare": hostPlainTimeCompare})
	if err != nil {
		return err
	}
	if err := vm.setMethodLengths(ctor.Ref(), map[string]int{"from": 1, "compare": 2}); err != nil {
		return err
	}
	if err := vm.installGetters(proto.Ref(), map[string]HostFunc{
		"hour": timeGetter(value.TimeHourOff), "minute": timeGetter(value.TimeMinuteOff),
		"second": timeGetter(value.TimeSecondOff), "millisecond": timeGetter(value.TimeMilliOff),
		"microsecond": timeGetter(value.TimeMicroOff), "nanosecond": timeGetter(value.TimeNanoOff),
	}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"with": hostPlainTimeWith, "add": hostPlainTimeAdd, "subtract": hostPlainTimeSubtract,
		"until": hostPlainTimeUntil, "since": hostPlainTimeSince, "round": hostPlainTimeRound,
		"equals": hostPlainTimeEquals, "toString": hostPlainTimeToString,
		"toJSON": hostPlainTimeToJSON, "toLocaleString": hostPlainTimeToLocaleString, "valueOf": hostPlainTimeValueOf,
	}); err != nil {
		return err
	}
	return vm.setMethodLengths(proto.Ref(), map[string]int{
		"with": 1, "add": 1, "subtract": 1, "until": 1, "since": 1, "round": 1,
		"equals": 1, "toString": 0, "toJSON": 0, "toLocaleString": 0, "valueOf": 0,
	})
}
