package runtime

// Temporal.Instant — an exact point in time as epoch nanoseconds, a signed 128-bit integer stored in a
// TagTemporalInstant leaf cell and exposed to JS as a BigInt. All arithmetic is exact via math/big.

import (
	"math/big"

	"github.com/samyfodil/warp/internal/value"
)

// maxInstantNs is 8.64e21 — the largest |epoch nanoseconds| Temporal represents (±10^8 days).
var maxInstantNs, _ = new(big.Int).SetString("8640000000000000000000", 10)
var nsPerDay = big.NewInt(86_400_000_000_000)

func isValidEpochNs(ns *big.Int) bool { return ns.CmpAbs(maxInstantNs) <= 0 }

func (vm *VM) readInstant(cell uint32) *big.Int {
	return vm.readI128(cell, value.InstHiOff, value.InstLoOff)
}

func (vm *VM) createInstant(ns *big.Int) (value.Value, error) {
	if !isValidEpochNs(ns) {
		return value.Undefined, vm.throwRange("epoch nanoseconds out of range")
	}
	obj, cell, err := vm.newTemporal(tkInstant, value.TagTemporalInstant, value.InstBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeI128(cell, value.InstHiOff, value.InstLoOff, ns)
	return obj, nil
}

// ── construction ─────────────────────────────────────────────────────────────────────

func hostInstantCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNew("Instant"); err != nil {
		return value.Undefined, err
	}
	// "? ToBigInt" is the ABSTRACT ToBigInt, whose Number row throws a TypeError; vm.toBigInt is the lenient
	// BigInt() constructor. vm.toBigIntElement is the abstract operation (as BigInt typed-array stores use).
	bv, err := vm.toBigIntElement(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	ns := vm.bigIntOf(bv)
	if !isValidEpochNs(ns) {
		return value.Undefined, vm.throwRange("epoch nanoseconds out of range")
	}
	cell, err := vm.attachTemporal(this, value.TagTemporalInstant, value.InstBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeI128(cell, value.InstHiOff, value.InstLoOff, ns)
	return value.Undefined, nil
}

func hostInstantFrom(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.toTemporalInstant(arg(args, 0))
}

func (vm *VM) toTemporalInstant(item value.Value) (value.Value, error) {
	if cell, ok := vm.temporalCell(item, value.TagTemporalInstant); ok {
		return vm.createInstant(vm.readInstant(cell))
	}
	if cell, ok := vm.temporalCell(item, value.TagTemporalZonedDateTime); ok {
		return vm.createInstant(vm.readI128(cell, value.ZDTHiOff, value.ZDTLoOff))
	}
	if item.IsObjectLike() {
		// ToTemporalInstant "Set item to ? ToPrimitive(item, string)": any other object is stringified, so a
		// plain object becomes "[object Object]" and fails as an ISO string with a RangeError, never a TypeError.
		prim, err := vm.toPrimitiveErr(item, hintString)
		if err != nil {
			return value.Undefined, err
		}
		item = prim
	}
	if item.IsString() || item.IsStringConst() {
		ns, err := vm.parseInstantString(vm.toString(item))
		if err != nil {
			return value.Undefined, err
		}
		return vm.createInstant(ns)
	}
	return value.Undefined, vm.throwType("cannot convert value to a Temporal.Instant")
}

// parseInstantString parses an ISO date-time that carries a UTC (Z) designator or numeric offset, and
// returns the epoch nanoseconds.
func (vm *VM) parseInstantString(s string) (*big.Int, error) {
	p, err := vm.parseISODateTime(s)
	if err != nil {
		return nil, err
	}
	if !p.hasZ && !p.hasOffset {
		return nil, vm.throwRange("an Instant string requires a UTC designator or offset")
	}
	if !p.hasTime {
		return nil, vm.throwRange("an Instant string requires a time")
	}
	ns := isoDateTimeToEpochNs(isoDateTime{p.date, p.time})
	if p.hasOffset {
		ns = new(big.Int).Sub(ns, big.NewInt(p.offsetNs)) // local = utc + offset → utc = local - offset
	}
	if !isValidEpochNs(ns) {
		return nil, vm.throwRange("epoch nanoseconds out of range")
	}
	return ns, nil
}

// isoDateTimeToEpochNs converts a (UTC) ISO date-time to epoch nanoseconds.
func isoDateTimeToEpochNs(dt isoDateTime) *big.Int {
	days := big.NewInt(int64(daysFromCivil(dt.year, dt.month, dt.day)))
	ns := new(big.Int).Mul(days, nsPerDay)
	return ns.Add(ns, big.NewInt(timeNsOfDay(dt.wallTime)))
}

// epochNsToISODateTime is the inverse (UTC).
func epochNsToISODateTime(ns *big.Int) isoDateTime {
	q := new(big.Int)
	r := new(big.Int)
	q.DivMod(ns, nsPerDay, r) // Euclidean: r in [0, nsPerDay)
	_, t := balanceTimeFromNs(r)
	return isoDateTime{isoFromCivilDays(int(q.Int64())), t}
}

func hostInstantFromEpochMilliseconds(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	ms, err := vm.toNumberErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	if ms != float64(int64(ms)) || ms != ms {
		return value.Undefined, vm.throwRange("epoch milliseconds must be an integer")
	}
	ns := new(big.Int).Mul(big.NewInt(int64(ms)), big.NewInt(1_000_000))
	return vm.createInstant(ns)
}

func hostInstantFromEpochNanoseconds(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	// "Set epochNanoseconds to ? ToBigInt(epochNanoseconds)" — abstract, not the BigInt() constructor.
	bv, err := vm.toBigIntElement(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.createInstant(vm.bigIntOf(bv))
}

func hostInstantCompare(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	aV, err := vm.toTemporalInstant(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	bV, err := vm.toTemporalInstant(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	aCell, _ := vm.temporalCell(aV, value.TagTemporalInstant)
	bCell, _ := vm.temporalCell(bV, value.TagTemporalInstant)
	return num(vm.readInstant(aCell).Cmp(vm.readInstant(bCell))), nil
}

// ── getters ──────────────────────────────────────────────────────────────────────────

func hostInstantEpochMilliseconds(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalInstant, "get Temporal.Instant.prototype.epochMilliseconds")
	if err != nil {
		return value.Undefined, err
	}
	q := new(big.Int)
	q.Div(vm.readInstant(cell), big.NewInt(1_000_000)) // floor toward -inf for ms (Div is Euclidean)
	f := new(big.Float).SetInt(q)
	ms, _ := f.Float64()
	return value.Number(ms), nil
}

func hostInstantEpochNanoseconds(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalInstant, "get Temporal.Instant.prototype.epochNanoseconds")
	if err != nil {
		return value.Undefined, err
	}
	return vm.newBigInt(vm.readInstant(cell))
}

// ── arithmetic ────────────────────────────────────────────────────────────────────────

func instantAddSub(vm *VM, this value.Value, args []value.Value, subtract bool) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalInstant, "Temporal.Instant.prototype.add")
	if err != nil {
		return value.Undefined, err
	}
	durV, err := vm.toTemporalDuration(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	dCell, _ := vm.temporalCell(durV, value.TagTemporalDuration)
	d := vm.readDur(dCell)
	if d.years != 0 || d.months != 0 || d.weeks != 0 || d.days != 0 {
		return value.Undefined, vm.throwRange("Instant arithmetic does not allow calendar or day units")
	}
	delta := durTimeNanos(durFields{hours: d.hours, minutes: d.minutes, seconds: d.seconds, ms: d.ms, us: d.us, ns: d.ns})
	if subtract {
		delta.Neg(delta)
	}
	return vm.createInstant(new(big.Int).Add(vm.readInstant(cell), delta))
}

func hostInstantAdd(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return instantAddSub(vm, this, args, false)
}
func hostInstantSubtract(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return instantAddSub(vm, this, args, true)
}

func instantDiff(vm *VM, this value.Value, args []value.Value, since bool) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalInstant, "Temporal.Instant.prototype.until")
	if err != nil {
		return value.Undefined, err
	}
	otherV, err := vm.toTemporalInstant(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(otherV, value.TagTemporalInstant)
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
	if largest == uAuto {
		largest = largerUnit(uSecond, smallest)
	}
	if smallest > uHour || largest > uHour {
		return value.Undefined, vm.throwRange("Instant difference units must be hours or smaller")
	}
	if smallest > largest {
		return value.Undefined, vm.throwRange("smallestUnit is larger than largestUnit")
	}
	if err := vm.validateRoundingIncrement(smallest, inc); err != nil {
		return value.Undefined, err
	}
	// DifferenceInstant(this, other) is other - this; `since` negates the RESULT duration
	// (CreateNegatedTemporalDuration, step 5) and rounds with the NEGATED rounding mode (step 2).
	diff := new(big.Int).Sub(vm.readInstant(oCell), vm.readInstant(cell))
	if since {
		mode = negateRoundingMode(mode)
	}
	rounded := roundToIncrement(diff, incrementNanos(smallest, inc), mode)
	f := balanceTimeToFields(rounded, largest)
	if since {
		f = negateDur(f)
	}
	return vm.createDuration(f)
}

func hostInstantUntil(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return instantDiff(vm, this, args, false)
}
func hostInstantSince(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return instantDiff(vm, this, args, true)
}

func hostInstantRound(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalInstant, "Temporal.Instant.prototype.round")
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
	// The spec reads roundingIncrement, roundingMode and smallestUnit in that alphabetical order and does
	// "independent validation" only afterwards, so every getter must run before an illegal increment fails.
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
	if smallest == uNone || smallest > uHour {
		return value.Undefined, vm.throwRange("invalid smallestUnit for Instant.round")
	}
	if err := vm.validateInstantRoundIncrement(smallest, inc); err != nil {
		return value.Undefined, err
	}
	// RoundTemporalInstant is RoundNumberToIncrementAsIfPositive: "down" is earlier in time.
	rounded := roundToIncrementAsIfPositive(vm.readInstant(cell), incrementNanos(smallest, inc), mode)
	return vm.createInstant(rounded)
}

func hostInstantEquals(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalInstant, "Temporal.Instant.prototype.equals")
	if err != nil {
		return value.Undefined, err
	}
	otherV, err := vm.toTemporalInstant(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(otherV, value.TagTemporalInstant)
	return boolv(vm.readInstant(cell).Cmp(vm.readInstant(oCell)) == 0), nil
}

func hostInstantToString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalInstant, "Temporal.Instant.prototype.toString")
	if err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	// fractionalSecondDigits, roundingMode, smallestUnit, timeZone — alphabetical, with the
	// smallestUnit validation held until AFTER timeZone has been read.
	digits, mode, err := vm.readTimeStringOptions(opts)
	if err != nil {
		return value.Undefined, err
	}
	su, err := vm.getTemporalUnit(opts, "smallestUnit", uNone, false)
	if err != nil {
		return value.Undefined, err
	}
	// The timeZone option renders the instant in that zone with its numeric offset instead of "Z". It is
	// read AFTER the precision options (steps 5-8 before step 9). toTemporalTimeZoneId rejects a bare
	// date-time and a sub-minute offset, as ParseTemporalTimeZoneString requires.
	tzID := ""
	if opts != 0 {
		tz, terr := vm.getMember(opts, "timeZone")
		if terr != nil {
			return value.Undefined, terr
		}
		if tz != value.Undefined {
			tzID, terr = vm.toTemporalTimeZoneId(tz)
			if terr != nil {
				return value.Undefined, terr
			}
		}
	}
	if digits, err = vm.resolveTimePrecision(su, digits); err != nil {
		return value.Undefined, err
	}
	ns := vm.readInstant(cell)
	if digits >= 0 || mode != "trunc" {
		ns = roundToIncrementAsIfPositive(ns, timePrecisionIncrement(digits), mode)
	}
	if tzID == "" {
		dt := epochNsToISODateTime(ns)
		return vm.AllocString(formatISODate(dt.isoDate) + "T" + formatPlainTime(dt.wallTime, digits) + "Z")
	}
	off := tzOffsetNs(tzID, ns)
	dt := epochNsToISODateTime(new(big.Int).Add(ns, big.NewInt(off)))
	return vm.AllocString(formatISODate(dt.isoDate) + "T" + formatPlainTime(dt.wallTime, digits) + formatOffsetNsRounded(off))
}

func hostInstantToJSON(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalInstant, "Temporal.Instant.prototype.toJSON")
	if err != nil {
		return value.Undefined, err
	}
	dt := epochNsToISODateTime(vm.readInstant(cell))
	return vm.AllocString(formatISODate(dt.isoDate) + "T" + formatPlainTime(dt.wallTime, -1) + "Z")
}

func hostInstantValueOf(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, vm.throwType("Temporal.Instant.prototype.valueOf is not supported; use compare or equals")
}

func (vm *VM) installTemporalInstant(ns value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	ctor, err := vm.installTemporalCtor(ns, "Instant", tkInstant, proto, hostInstantCtor, 1,
		map[string]HostFunc{
			"from":                  hostInstantFrom,
			"fromEpochMilliseconds": hostInstantFromEpochMilliseconds,
			"fromEpochNanoseconds":  hostInstantFromEpochNanoseconds,
			"compare":               hostInstantCompare,
		})
	if err != nil {
		return err
	}
	if err := vm.setMethodLengths(ctor.Ref(), map[string]int{
		"from": 1, "fromEpochMilliseconds": 1, "fromEpochNanoseconds": 1, "compare": 2,
	}); err != nil {
		return err
	}
	if err := vm.installGetters(proto.Ref(), map[string]HostFunc{
		"epochMilliseconds": hostInstantEpochMilliseconds,
		"epochNanoseconds":  hostInstantEpochNanoseconds,
	}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"add": hostInstantAdd, "subtract": hostInstantSubtract,
		"until": hostInstantUntil, "since": hostInstantSince, "round": hostInstantRound,
		"equals": hostInstantEquals, "toString": hostInstantToString,
		"toZonedDateTimeISO": hostInstantToZonedDateTimeISO,
		"toJSON":             hostInstantToJSON, "toLocaleString": hostInstantToLocaleString, "valueOf": hostInstantValueOf,
	}); err != nil {
		return err
	}
	return vm.setMethodLengths(proto.Ref(), map[string]int{
		"add": 1, "subtract": 1, "until": 1, "since": 1, "round": 1, "equals": 1,
		"toZonedDateTimeISO": 1,
		"toString":           0, "toJSON": 0, "toLocaleString": 0, "valueOf": 0,
	})
}

// hostInstantToZonedDateTimeISO implements Instant.prototype.toZonedDateTimeISO(timeZone): the same
// instant in the given zone with the ISO calendar (the instant is exact, so no disambiguation).
func hostInstantToZonedDateTimeISO(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalInstant, "Temporal.Instant.prototype.toZonedDateTimeISO")
	if err != nil {
		return value.Undefined, err
	}
	tzId, err := vm.toTemporalTimeZoneId(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.createZonedDateTime(vm.readInstant(cell), tzId, value.CalISO8601)
}
