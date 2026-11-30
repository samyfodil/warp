package runtime

// Temporal.ZonedDateTime — an exact instant (epoch nanoseconds, i128) tied to a time zone and a calendar.
// Stored in a TagTemporalZonedDateTime cell {epochNs i128, tzId stringRef, calID int32}; the tz id is
// still the ONE traced outgoing ref (the calendar is an enum). Local date-time fields are derived on the
// fly from the zone offset, then read through the calendar.

import (
	"math/big"

	"github.com/samyfodil/warp/internal/value"
)

func (vm *VM) zdtEpochNs(cell uint32) *big.Int {
	return vm.readI128(cell, value.ZDTHiOff, value.ZDTLoOff)
}
func (vm *VM) zdtTimeZone(cell uint32) string { return vm.tzString(vm.readU32(cell, value.ZDTTzOff)) }

func (vm *VM) zdtCal(cell uint32) calID { return calID(vm.readI32(cell, value.ZDTCalOff)) }

func (vm *VM) zdtOffset(cell uint32) int64 {
	return tzOffsetNs(vm.zdtTimeZone(cell), vm.zdtEpochNs(cell))
}

func (vm *VM) zdtToDateTime(cell uint32) isoDateTime {
	local := new(big.Int).Add(vm.zdtEpochNs(cell), big.NewInt(vm.zdtOffset(cell)))
	return epochNsToISODateTime(local)
}

func (vm *VM) createZonedDateTime(epochNs *big.Int, tzId string, cal calID) (value.Value, error) {
	if !isValidEpochNs(epochNs) {
		return value.Undefined, vm.throwRange("epoch nanoseconds out of range")
	}
	tzRef, err := vm.storeTimeZone(tzId)
	if err != nil {
		return value.Undefined, err
	}
	obj, cell, err := vm.newTemporal(tkZonedDateTime, value.TagTemporalZonedDateTime, value.ZDTBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeI128(cell, value.ZDTHiOff, value.ZDTLoOff, epochNs)
	vm.writeU32(cell, value.ZDTTzOff, tzRef)
	vm.writeI32(cell, value.ZDTCalOff, int(cal))
	return obj, nil
}

// ── construction ─────────────────────────────────────────────────────────────────────

func hostZonedDateTimeCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNew("ZonedDateTime"); err != nil {
		return value.Undefined, err
	}
	// "Set epochNanoseconds to ? ToBigInt(...)" is the ABSTRACT operation, which throws a TypeError on a
	// Number; vm.toBigInt is the lenient BigInt() constructor. See hostInstantCtor.
	bv, err := vm.toBigIntElement(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	ns := vm.bigIntOf(bv)
	if !isValidEpochNs(ns) {
		return value.Undefined, vm.throwRange("epoch nanoseconds out of range")
	}
	// ParseTimeZoneIdentifier, NOT ToTemporalTimeZoneIdentifier — see the note on parseTimeZoneIdentifier.
	tzId, err := vm.parseTimeZoneIdentifier(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	cal, err := vm.toTemporalCalendar(arg(args, 2))
	if err != nil {
		return value.Undefined, err
	}
	tzRef, err := vm.storeTimeZone(tzId)
	if err != nil {
		return value.Undefined, err
	}
	cell, err := vm.attachTemporal(this, value.TagTemporalZonedDateTime, value.ZDTBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeI128(cell, value.ZDTHiOff, value.ZDTLoOff, ns)
	vm.writeU32(cell, value.ZDTTzOff, tzRef)
	vm.writeI32(cell, value.ZDTCalOff, int(cal))
	return value.Undefined, nil
}

func hostZonedDateTimeFrom(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.toTemporalZonedDateTime(arg(args, 0), arg(args, 1))
}

func (vm *VM) toTemporalZonedDateTime(item, options value.Value) (value.Value, error) {
	if cell, ok := vm.temporalCell(item, value.TagTemporalZonedDateTime); ok {
		// Cloning still performs the full "independent validation in alphabetical order": all THREE
		// options are read and validated even though none of them can change the result.
		if _, _, err := vm.zdtFromOptions(options); err != nil {
			return value.Undefined, err
		}
		if _, err := vm.toTemporalOverflowValue(options); err != nil {
			return value.Undefined, err
		}
		return vm.createZonedDateTime(vm.zdtEpochNs(cell), vm.zdtTimeZone(cell), vm.zdtCal(cell))
	}
	if item.IsObjectLike() {
		// The calendar is read and validated first (GetTemporalCalendarIdentifierWithISODefault),
		// before the timeZone field is required — a bad calendar in a bag with no timeZone is a
		// RangeError, not the timeZone TypeError.
		cal, err := vm.toTemporalCalendarField(item.Ref())
		if err != nil {
			return value.Undefined, err
		}
		c := calendarOf(cal)
		// One PrepareCalendarFields pass over date + time + offset + timeZone. timeZone is REQUIRED,
		// but its TypeError fires at its own alphabetical slot: the fields before it (day…second) have
		// already been read and coerced by then, and `year` has not been touched.
		pf, err := vm.prepareCalendarFields(item.Ref(), c,
			calExtras{time: true, offset: true, timeZone: true, timeZoneRequired: true}, wallTime{})
		if err != nil {
			return value.Undefined, err
		}
		tzId, err := vm.toTemporalTimeZoneId(pf.timeZone)
		if err != nil {
			return value.Undefined, err
		}
		disamb, offOpt, err := vm.zdtFromOptions(options)
		if err != nil {
			return value.Undefined, err
		}
		overflow, err := vm.toTemporalOverflowValue(options)
		if err != nil {
			return value.Undefined, err
		}
		d, err := vm.calDateFromFields(c, pf.calFields, isoDate{}, false, false, overflow)
		if err != nil {
			return value.Undefined, err
		}
		t, err := vm.regulateTime(pf.time, overflow)
		if err != nil {
			return value.Undefined, err
		}
		local := isoDateTime{d, t}
		epoch, err := vm.resolveZonedEpoch(tzId, local, pf.offset, pf.hasOffset, offOpt, disamb)
		if err != nil {
			return value.Undefined, err
		}
		return vm.createZonedDateTime(epoch, tzId, cal)
	}
	if item.IsString() || item.IsStringConst() {
		p, err := vm.parseISODateTime(vm.toString(item))
		if err != nil {
			return value.Undefined, err
		}
		if p.tzName == "" {
			// a ZonedDateTime string needs a [Zone] annotation — a Z designator or a bare offset is not one
			return value.Undefined, vm.throwRange("a ZonedDateTime string requires a time-zone annotation")
		}
		tzId := "UTC"
		if p.tzName != "" {
			id, ok := canonicalTimeZone(p.tzName)
			if !ok {
				return value.Undefined, vm.throwRange("invalid time zone '" + p.tzName + "'")
			}
			tzId = id
		} else if p.hasOffset {
			tzId = formatOffsetNs(p.offsetNs, false)
		}
		cal, err := vm.toTemporalCalendarString(p.calendar)
		if err != nil {
			return value.Undefined, err
		}
		disamb, offOpt, err := vm.zdtFromOptions(options)
		if err != nil {
			return value.Undefined, err
		}
		// overflow is read and validated on the string path too, after disambiguation and offset,
		// even though a parsed string has no field to constrain.
		if _, err := vm.toTemporalOverflowValue(options); err != nil {
			return value.Undefined, err
		}
		local := isoDateTime{p.date, p.time}
		var epoch *big.Int
		switch {
		case p.hasZ:
			epoch = isoDateTimeToEpochNs(local)
		case p.hasOffset && (p.tzName == "" || offOpt == "use"):
			// an offset-only zone (the offset IS the zone) or offset:"use" — the offset fixes the instant
			epoch = new(big.Int).Sub(isoDateTimeToEpochNs(local), big.NewInt(p.offsetNs))
		case p.hasOffset && offOpt != "ignore":
			// a named zone with an explicit offset: the offset must match a real instant of that zone
			// (offset option default "reject"); "prefer" falls back to disambiguation when it can't.
			if err := vm.checkISODaysRange(p.date); err != nil {
				return value.Undefined, err
			}
			matchMinutes := minutePrecisionOffsetRe.MatchString(p.offsetStr)
			for _, cand := range possibleEpochNs(tzId, local) {
				candOff := tzOffsetNs(tzId, cand)
				if candOff == p.offsetNs || (matchMinutes && roundNsToMinute(candOff) == p.offsetNs) {
					epoch = cand
					break
				}
			}
			if epoch == nil {
				if offOpt == "reject" {
					return value.Undefined, vm.throwRange("the UTC offset does not match the time zone")
				}
				epoch, err = vm.disambiguate(tzId, local, disamb)
			}
		case !p.hasTime:
			// InterpretISODateTimeOffset step 1: a string with no TIME at all resolves to the start of that
			// day, which is not the same as disambiguating midnight when a DST shift crossed it.
			epoch, err = vm.getStartOfDay(tzId, p.date)
		default: // no offset, or offset with offset:"ignore"
			epoch, err = vm.disambiguate(tzId, local, disamb)
		}
		if err != nil {
			return value.Undefined, err
		}
		return vm.createZonedDateTime(epoch, tzId, cal)
	}
	return value.Undefined, vm.throwType("cannot convert value to a Temporal.ZonedDateTime")
}

// zdtFromOptions reads disambiguation + offset options (defaults compatible / reject).
func (vm *VM) zdtFromOptions(options value.Value) (disamb, offset string, err error) {
	return vm.zdtOffsetOptions(options, "reject")
}

// zdtOffsetOptions reads disambiguation + offset with a caller-supplied DEFAULT for offset:
// ToTemporalZonedDateTime passes ~reject~, ZonedDateTime.prototype.with passes ~prefer~.
//
// A default is not a rewrite: mapping a read "reject" to "prefer" afterwards would swallow an EXPLICIT
// `{offset:"reject"}`, whose whole job is to refuse an offset the zone does not have.
func (vm *VM) zdtOffsetOptions(options value.Value, offsetDefault string) (disamb, offset string, err error) {
	opts, err := vm.getOptionsObject(options)
	if err != nil {
		return "", "", err
	}
	disamb, err = vm.getStringOption(opts, "disambiguation", []string{"compatible", "earlier", "later", "reject"}, "compatible")
	if err != nil {
		return "", "", err
	}
	offset, err = vm.getStringOption(opts, "offset", []string{"prefer", "use", "ignore", "reject"}, offsetDefault)
	return disamb, offset, err
}

func (vm *VM) toTemporalOverflowValue(options value.Value) (string, error) {
	opts, err := vm.getOptionsObject(options)
	if err != nil {
		return "", err
	}
	return vm.toTemporalOverflow(opts)
}

// roundNsToMinute rounds a UTC offset to the nearest whole minute, halves away from zero — the
// RoundNumberToIncrement(candidateOffset, 60 × 10^9, halfExpand) of InterpretISODateTimeOffset step 9c.
//
// It powers `match-minutes`: a string whose offset is written in hours and minutes may name a zone whose
// real offset has SECONDS (Africa/Monrovia ran at -00:44:30 until 1972, so
// "1970-01-01T12:00-00:45[Africa/Monrovia]" is valid, "-00:45:00" is not, nor is a property bag).
func roundNsToMinute(ns int64) int64 {
	const minute = 60_000_000_000
	if ns < 0 {
		return -((-ns + minute/2) / minute * minute)
	}
	return (ns + minute/2) / minute * minute
}

// checkISODaysRange is the spec's CheckISODaysRange: the ISO date must be within 10^8 days of the epoch.
//
// It is not the IsValidEpochNanoseconds bound, and it applies to the WALL-CLOCK date. InterpretISODateTimeOffset
// reaches it only in the `option` branch (an explicit numeric offset under prefer/reject), the one branch
// that reads the local date-time AS IF UTC to enumerate candidate instants: so
// "-271821-04-19T23:00-01:00[-01:00]" is legal under use/ignore and a RangeError under prefer/reject.
func (vm *VM) checkISODaysRange(d isoDate) error {
	days := daysFromCivil(d.year, d.month, d.day)
	if days > 100_000_000 || days < -100_000_000 {
		return vm.throwRange("the wall-clock date-time is outside the representable range")
	}
	return nil
}

// resolveZonedEpoch turns a local date-time + an (optional) offset field into an epoch instant, honoring
// the offset option (use/prefer/ignore/reject) and disambiguation.
func (vm *VM) resolveZonedEpoch(tzId string, local isoDateTime, os string, hasOffset bool, offOpt, disamb string) (*big.Int, error) {
	if hasOffset {
		// The offset string was already validated by ToOffsetString at its slot in the field pass
		// (TypeError if not a string, RangeError if malformed) — that read-and-coerce is observable
		// and happens even when offOpt is "ignore".
		if offOpt != "ignore" {
			offNs := parseOffsetNs(os)
			cand := new(big.Int).Sub(isoDateTimeToEpochNs(local), big.NewInt(offNs))
			if offOpt == "use" {
				return cand, nil
			}
			if err := vm.checkISODaysRange(local.isoDate); err != nil {
				return nil, err
			}
			// prefer / reject: accept the offset if it matches a possible instant
			for _, p := range possibleEpochNs(tzId, local) {
				if tzOffsetNs(tzId, p) == offNs {
					return p, nil
				}
			}
			if offOpt == "reject" {
				return nil, vm.throwRange("offset does not match the time zone")
			}
			// prefer with no match → fall through to disambiguation
		}
	}
	return vm.disambiguate(tzId, local, disamb)
}

func hostZonedDateTimeCompare(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	aV, err := vm.toTemporalZonedDateTime(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	bV, err := vm.toTemporalZonedDateTime(arg(args, 1), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	aCell, _ := vm.temporalCell(aV, value.TagTemporalZonedDateTime)
	bCell, _ := vm.temporalCell(bV, value.TagTemporalZonedDateTime)
	return num(vm.zdtEpochNs(aCell).Cmp(vm.zdtEpochNs(bCell))), nil
}

// ── getters ──────────────────────────────────────────────────────────────────────────

// zdtCalGetter adapts a shared calendar-date getter to a ZonedDateTime's LOCAL date.
func zdtCalGetter(f calGetter) HostFunc {
	return func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
		cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "get ZonedDateTime field")
		if err != nil {
			return value.Undefined, err
		}
		return f(vm, calendarOf(vm.zdtCal(cell)), vm.zdtToDateTime(cell).isoDate)
	}
}

// zdtLocalGetter is the time-of-day half of the field surface, which no calendar touches.
func zdtLocalGetter(f func(dt isoDateTime) value.Value) HostFunc {
	return func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
		cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "get ZonedDateTime field")
		if err != nil {
			return value.Undefined, err
		}
		return f(vm.zdtToDateTime(cell)), nil
	}
}

func hostZDTEpochMilliseconds(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "get epochMilliseconds")
	if err != nil {
		return value.Undefined, err
	}
	q := new(big.Int).Div(vm.zdtEpochNs(cell), big.NewInt(1_000_000))
	ms, _ := new(big.Float).SetInt(q).Float64()
	return value.Number(ms), nil
}

func hostZDTEpochNanoseconds(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "get epochNanoseconds")
	if err != nil {
		return value.Undefined, err
	}
	return vm.newBigInt(vm.zdtEpochNs(cell))
}

func hostZDTOffsetNanoseconds(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "get offsetNanoseconds")
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(float64(vm.zdtOffset(cell))), nil
}

func hostZDTOffset(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "get offset")
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(formatOffsetNs(vm.zdtOffset(cell), true))
}

func hostZDTTimeZoneId(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "get timeZoneId")
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(vm.zdtTimeZone(cell))
}

func hostZDTCalendarId(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "get calendarId")
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(calendarIDString(vm.zdtCal(cell)))
}

func hostZDTHoursInDay(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "get hoursInDay")
	if err != nil {
		return value.Undefined, err
	}
	tz := vm.zdtTimeZone(cell)
	local := vm.zdtToDateTime(cell)
	today, err := vm.getStartOfDay(tz, local.isoDate)
	if err != nil {
		return value.Undefined, err
	}
	tomorrowDate := isoFromCivilDays(daysFromCivil(local.year, local.month, local.day) + 1)
	tomorrow, err := vm.getStartOfDay(tz, tomorrowDate)
	if err != nil {
		return value.Undefined, err
	}
	diff := new(big.Int).Sub(tomorrow, today)
	hours, _ := new(big.Float).Quo(new(big.Float).SetInt(diff), big.NewFloat(3_600_000_000_000)).Float64()
	return value.Number(hours), nil
}

// ── conversions ────────────────────────────────────────────────────────────────────

func hostZDTToInstant(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.toInstant")
	if err != nil {
		return value.Undefined, err
	}
	return vm.createInstant(vm.zdtEpochNs(cell))
}

func hostZDTToPlainDate(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.toPlainDate")
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainDate(vm.zdtToDateTime(cell).isoDate, vm.zdtCal(cell))
}

func hostZDTToPlainTime(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.toPlainTime")
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainTime(vm.zdtToDateTime(cell).wallTime)
}

func hostZDTToPlainDateTime(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.toPlainDateTime")
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainDateTime(vm.zdtToDateTime(cell), vm.zdtCal(cell))
}

// hostZDTGetTimeZoneTransition implements ZonedDateTime.prototype.getTimeZoneTransition(direction):
// the next/previous instant at which this zone's UTC offset changes, or null when there is none.
func hostZDTGetTimeZoneTransition(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.getTimeZoneTransition")
	if err != nil {
		return value.Undefined, err
	}
	dp := arg(args, 0)
	if dp == value.Undefined {
		return value.Undefined, vm.throwType("direction is required")
	}
	var dir string
	if dp.IsString() || dp.IsStringConst() {
		dir = vm.toString(dp)
		if dir != "next" && dir != "previous" {
			return value.Undefined, vm.throwRange("direction must be 'next' or 'previous'")
		}
	} else {
		opts, oerr := vm.getOptionsObject(dp)
		if oerr != nil {
			return value.Undefined, oerr
		}
		dir, err = vm.getStringOption(opts, "direction", []string{"next", "previous"}, "")
		if err != nil {
			return value.Undefined, err
		}
		if dir == "" {
			return value.Undefined, vm.throwRange("direction is required")
		}
	}
	trans := vm.timeZoneTransition(vm.zdtTimeZone(cell), vm.zdtEpochNs(cell), dir == "previous")
	if trans == nil {
		return value.Null, nil
	}
	return vm.createZonedDateTime(trans, vm.zdtTimeZone(cell), vm.zdtCal(cell))
}

func hostZDTStartOfDay(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.startOfDay")
	if err != nil {
		return value.Undefined, err
	}
	tz := vm.zdtTimeZone(cell)
	local := vm.zdtToDateTime(cell)
	epoch, err := vm.getStartOfDay(tz, local.isoDate)
	if err != nil {
		return value.Undefined, err
	}
	return vm.createZonedDateTime(epoch, tz, vm.zdtCal(cell))
}

// hostZDTRound implements ZonedDateTime.prototype.round(roundTo). For smallestUnit "day" the rounding
// is against the ACTUAL day length in the zone (DST-aware): the instant's progress through the day is
// rounded to the start or end of the day. For time units the local wall-clock is rounded (carrying
// whole days) and re-resolved in the zone.
func hostZDTRound(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.round")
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
		if opts, err = vm.getOptionsObject(ro); err != nil {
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
		return value.Undefined, vm.throwRange("invalid smallestUnit for ZonedDateTime.round")
	}
	if err := vm.validateRoundIncrement(smallest, inc); err != nil {
		return value.Undefined, err
	}
	tz := vm.zdtTimeZone(cell)
	epochNs := vm.zdtEpochNs(cell)
	local := vm.zdtToDateTime(cell)

	if smallest == uDay {
		startNs, derr := vm.getStartOfDay(tz, local.isoDate)
		if derr != nil {
			return value.Undefined, derr
		}
		tomorrow := isoFromCivilDays(daysFromCivil(local.year, local.month, local.day) + 1)
		endNs, derr := vm.getStartOfDay(tz, tomorrow)
		if derr != nil {
			return value.Undefined, derr
		}
		dayLen := new(big.Int).Sub(endNs, startNs)
		// Step 19.f, normative (tc39/proposal-temporal#3315): clamp to one nanosecond before the day ends.
		// A backward UTC shift across midnight makes the same local date start twice, so this instant can
		// sit at or past the NEXT day's startOfDay (Antarctica/Casey, 2010-03-04T23:10+08 is 110% through
		// 03-04); without the clamp `ceil` would round 110% up to 200%, off any day boundary.
		thisNs := epochNs
		if thisNs.Cmp(endNs) >= 0 {
			thisNs = new(big.Int).Sub(endNs, big.NewInt(1))
		}
		progress := new(big.Int).Sub(thisNs, startNs)
		rounded := roundToIncrement(progress, dayLen, mode) // day increment is always 1
		return vm.createZonedDateTime(new(big.Int).Add(startNs, rounded), tz, vm.zdtCal(cell))
	}
	// time units: round the local time-of-day (carrying whole days), then re-resolve in the zone.
	rounded := roundToIncrement(big.NewInt(timeNsOfDay(local.wallTime)), incrementNanos(smallest, inc), mode)
	dayCarry, t := balanceTimeFromNs(rounded)
	d := local.isoDate
	if dayCarry != 0 {
		d = isoFromCivilDays(daysFromCivil(d.year, d.month, d.day) + int(dayCarry))
	}
	res, derr := vm.disambiguate(tz, isoDateTime{d, t}, "compatible")
	if derr != nil {
		return value.Undefined, derr
	}
	return vm.createZonedDateTime(res, tz, vm.zdtCal(cell))
}

// ── arithmetic ────────────────────────────────────────────────────────────────────────

func zdtAddSub(vm *VM, this value.Value, args []value.Value, subtract bool) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.add")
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
	overflow, err := vm.toTemporalOverflowValue(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	tz := vm.zdtTimeZone(cell)
	epoch := vm.zdtEpochNs(cell)
	// date part: add to the local calendar date, then re-anchor to an instant
	if dur.years != 0 || dur.months != 0 || dur.weeks != 0 || dur.days != 0 {
		local := epochNsToISODateTime(new(big.Int).Add(epoch, big.NewInt(tzOffsetNs(tz, epoch))))
		newDate, derr := vm.calAddDate(calendarOf(vm.zdtCal(cell)), local.isoDate, int(dur.years), int(dur.months), int(dur.weeks), int(dur.days), overflow)
		if derr != nil {
			return value.Undefined, derr
		}
		epoch, derr = vm.disambiguate(tz, isoDateTime{newDate, local.wallTime}, "compatible")
		if derr != nil {
			return value.Undefined, derr
		}
	}
	// time part: add directly to the instant
	timeNs := durTimeNanos(durFields{hours: dur.hours, minutes: dur.minutes, seconds: dur.seconds, ms: dur.ms, us: dur.us, ns: dur.ns})
	epoch = new(big.Int).Add(epoch, timeNs)
	return vm.createZonedDateTime(epoch, tz, vm.zdtCal(cell))
}

func hostZDTAdd(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return zdtAddSub(vm, this, args, false)
}
func hostZDTSubtract(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return zdtAddSub(vm, this, args, true)
}

func zdtDiff(vm *VM, this value.Value, args []value.Value, since bool) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.until")
	if err != nil {
		return value.Undefined, err
	}
	otherV, err := vm.toTemporalZonedDateTime(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(otherV, value.TagTemporalZonedDateTime)
	cal := vm.zdtCal(cell)
	if err := vm.requireSameCalendar(cal, vm.zdtCal(oCell)); err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	// GetDifferenceSettings reads all four options (largestUnit, roundingIncrement, roundingMode,
	// smallestUnit) BEFORE any algorithmic validation, and UNCONDITIONALLY.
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
		largest = largerUnit(uHour, smallest)
	}
	// GetDifferenceSettings: LargerOfTwoTemporalUnits(largestUnit, smallestUnit) must BE largestUnit.
	if smallest > largest {
		return value.Undefined, vm.throwRange("smallestUnit is larger than largestUnit")
	}
	// time-unit difference (largestUnit ≤ hour): exact epoch arithmetic
	if largest <= uHour {
		if verr := vm.validateRoundingIncrement(smallest, inc); verr != nil {
			return value.Undefined, verr
		}
		// other - this; `since` negates the RESULT duration below and rounds with the negated mode.
		diff := new(big.Int).Sub(vm.zdtEpochNs(oCell), vm.zdtEpochNs(cell))
		if since {
			mode = negateRoundingMode(mode)
		}
		diff = roundToIncrement(diff, incrementNanos(smallest, inc), mode)
		f := balanceTimeToFields(diff, largest)
		if since {
			f = negateDur(f)
		}
		return vm.createDuration(f)
	}
	// DifferenceTemporalZonedDateTime step 6, after GetDifferenceSettings (step 3). A time-unit
	// difference is a pure INSTANT difference and returns above; only a DAY-or-larger difference needs
	// one shared zone. TimeZoneEquals compares PRIMARY identifiers, so "Asia/Calcutta" and
	// "Asia/Kolkata" are the same zone here.
	if primaryTimeZone(vm.zdtTimeZone(cell)) != primaryTimeZone(vm.zdtTimeZone(oCell)) {
		return value.Undefined, vm.throwRange("cannot compute the difference between ZonedDateTimes in different time zones")
	}
	// A day-and-larger difference is DifferenceZonedDateTime, not a wall-clock DifferenceISODateTime:
	// the remainder is an EXACT INSTANT difference from the intermediate. Across a fold the wall clock and
	// the instants run in opposite directions (01:00-08:00 is 59 minutes AFTER 01:01-07:00 on 2025-11-02 in
	// America/Vancouver).
	rel := relTo{kind: relZoned, epochNs: vm.zdtEpochNs(cell), tz: vm.zdtTimeZone(cell), cal: cal}
	f, err := vm.differenceZonedDateTime(rel, vm.zdtEpochNs(oCell), largest)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.validateRoundingIncrement(smallest, inc); err != nil {
		return value.Undefined, err
	}
	if smallest != uNanosecond || inc != 1 {
		mode := mode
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

func hostZDTUntil(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return zdtDiff(vm, this, args, false)
}
func hostZDTSince(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return zdtDiff(vm, this, args, true)
}

func hostZDTEquals(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.equals")
	if err != nil {
		return value.Undefined, err
	}
	otherV, err := vm.toTemporalZonedDateTime(arg(args, 0), value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	oCell, _ := vm.temporalCell(otherV, value.TagTemporalZonedDateTime)
	// Step 5 is TimeZoneEquals, which compares PRIMARY identifiers: a Link and the Zone it points at
	// name the same zone, so `zdt("Asia/Calcutta").equals(zdt("Asia/Kolkata"))` is true.
	eq := vm.zdtEpochNs(cell).Cmp(vm.zdtEpochNs(oCell)) == 0 &&
		primaryTimeZone(vm.zdtTimeZone(cell)) == primaryTimeZone(vm.zdtTimeZone(oCell)) &&
		vm.zdtCal(cell) == vm.zdtCal(oCell)
	return boolv(eq), nil
}

func hostZDTWithTimeZone(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.withTimeZone")
	if err != nil {
		return value.Undefined, err
	}
	tzId, err := vm.toTemporalTimeZoneId(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.createZonedDateTime(vm.zdtEpochNs(cell), tzId, vm.zdtCal(cell))
}

func hostZDTWithCalendar(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.withCalendar")
	if err != nil {
		return value.Undefined, err
	}
	cal, err := vm.toTemporalCalendarIdentifier(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.createZonedDateTime(vm.zdtEpochNs(cell), vm.zdtTimeZone(cell), cal)
}

func hostZDTWithPlainTime(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.withPlainTime")
	if err != nil {
		return value.Undefined, err
	}
	tz := vm.zdtTimeZone(cell)
	local := vm.zdtToDateTime(cell)
	// An ABSENT argument means start-of-day (which a DST shift across midnight can move), not midnight:
	// the spec branches on `time is start-of-day` before it ever disambiguates. Passing PlainTime 00:00
	// explicitly is the other branch and still disambiguates.
	a := arg(args, 0)
	if a == value.Undefined {
		epoch, serr := vm.getStartOfDay(tz, local.isoDate)
		if serr != nil {
			return value.Undefined, serr
		}
		return vm.createZonedDateTime(epoch, tz, vm.zdtCal(cell))
	}
	tv, terr := vm.toTemporalTime(a, value.Undefined)
	if terr != nil {
		return value.Undefined, terr
	}
	tc, _ := vm.temporalCell(tv, value.TagTemporalTime)
	t := vm.readTime(tc)
	epoch, err := vm.disambiguate(tz, isoDateTime{local.isoDate, t}, "compatible")
	if err != nil {
		return value.Undefined, err
	}
	return vm.createZonedDateTime(epoch, tz, vm.zdtCal(cell))
}

func hostZDTWith(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.with")
	if err != nil {
		return value.Undefined, err
	}
	v := arg(args, 0)
	if !v.IsObjectLike() {
		return value.Undefined, vm.throwType("with() requires an object")
	}
	// IsPartialTemporalObject: the argument must be a plain property bag — not a Temporal date/time
	// object, and without `calendar` or `timeZone` properties.
	for _, tag := range []uint8{value.TagTemporalDate, value.TagTemporalDateTime, value.TagTemporalTime,
		value.TagTemporalYearMonth, value.TagTemporalMonthDay, value.TagTemporalZonedDateTime} {
		if _, ok := vm.temporalCell(v, tag); ok {
			return value.Undefined, vm.throwType("with() does not accept a Temporal object")
		}
	}
	if cv, _ := vm.getMember(v.Ref(), "calendar"); cv != value.Undefined {
		return value.Undefined, vm.throwType("with() must not include a calendar")
	}
	if tzv, _ := vm.getMember(v.Ref(), "timeZone"); tzv != value.Undefined {
		return value.Undefined, vm.throwType("with() must not include a timeZone")
	}
	tz := vm.zdtTimeZone(cell)
	cal := vm.zdtCal(cell)
	c := calendarOf(cal)
	cur := vm.zdtToDateTime(cell)
	pf, err := vm.prepareCalendarFields(v.Ref(), c, calExtras{time: true, offset: true}, cur.wallTime)
	if err != nil {
		return value.Undefined, err
	}
	disamb, offOpt, err := vm.zdtOffsetOptions(arg(args, 1), "prefer") // with() defaults offset to "prefer"
	if err != nil {
		return value.Undefined, err
	}
	overflow, err := vm.toTemporalOverflowValue(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	// A time field or an offset satisfies the "at least one field" requirement (no date field needed).
	d, err := vm.calDateFromFields(c, pf.calFields, cur.isoDate, true, pf.hasTime || pf.hasOffset, overflow)
	if err != nil {
		return value.Undefined, err
	}
	t, err := vm.regulateTime(pf.time, overflow)
	if err != nil {
		return value.Undefined, err
	}
	off := pf.offset
	if !pf.hasOffset { // default: keep the current offset as the preference
		off = formatOffsetNs(vm.zdtOffset(cell), true)
	}
	epoch, err := vm.resolveZonedEpoch(tz, isoDateTime{d, t}, off, true, offOpt, disamb)
	if err != nil {
		return value.Undefined, err
	}
	return vm.createZonedDateTime(epoch, tz, cal)
}

func hostZDTValueOf(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, vm.throwType("Temporal.ZonedDateTime.prototype.valueOf is not supported; use compare or equals")
}

func (vm *VM) zdtString(cell uint32, digits int, mode string, showOffset, showTz, showCal string) (string, error) {
	ns := vm.zdtEpochNs(cell)
	tz := vm.zdtTimeZone(cell)
	if digits >= 0 || mode != "trunc" {
		// TemporalZonedDateTimeToString rounds through RoundTemporalInstant, i.e.
		// RoundNumberToIncrementAsIfPositive: "down" on an EPOCH instant means earlier in time. (round()
		// below uses the sign-aware helper: it rounds a wall-clock time-of-day, never negative.)
		ns = roundToIncrementAsIfPositive(ns, timePrecisionIncrement(digits), mode)
	}
	off := tzOffsetNs(tz, ns)
	local := epochNsToISODateTime(new(big.Int).Add(ns, big.NewInt(off)))
	s := formatISODate(local.isoDate) + "T" + formatPlainTime(local.wallTime, digits)
	if showOffset != "never" {
		s += formatOffsetNsRounded(off)
	}
	if showTz != "never" {
		bang := ""
		if showTz == "critical" {
			bang = "!"
		}
		s += "[" + bang + tz + "]"
	}
	s += formatCalendarAnnotation(vm.zdtCal(cell), showCal)
	return s, nil
}

func hostZDTToString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.toString")
	if err != nil {
		return value.Undefined, err
	}
	opts, err := vm.getOptionsObject(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	// calendarName, fractionalSecondDigits, offset, roundingMode, smallestUnit, timeZoneName —
	// alphabetical, with the smallestUnit validation only after timeZoneName has also been read.
	// timeStringPrecision reads three of these back to back, so the interleaved ones need its halves.
	showCal, err := vm.getStringOption(opts, "calendarName", []string{"auto", "always", "never", "critical"}, "auto")
	if err != nil {
		return value.Undefined, err
	}
	digits := -1
	if opts != 0 {
		fv, ferr := vm.getMember(opts, "fractionalSecondDigits")
		if ferr != nil {
			return value.Undefined, ferr
		}
		if digits, ferr = vm.fractionalSecondDigits(fv); ferr != nil {
			return value.Undefined, ferr
		}
	}
	showOffset, err := vm.getStringOption(opts, "offset", []string{"auto", "never"}, "auto")
	if err != nil {
		return value.Undefined, err
	}
	mode, err := vm.toRoundingMode(opts, "trunc")
	if err != nil {
		return value.Undefined, err
	}
	su, err := vm.getTemporalUnit(opts, "smallestUnit", uNone, false)
	if err != nil {
		return value.Undefined, err
	}
	showTz, err := vm.getStringOption(opts, "timeZoneName", []string{"auto", "never", "critical"}, "auto")
	if err != nil {
		return value.Undefined, err
	}
	if digits, err = vm.resolveTimePrecision(su, digits); err != nil {
		return value.Undefined, err
	}
	s, err := vm.zdtString(cell, digits, mode, showOffset, showTz, showCal)
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(s)
}

func hostZDTToJSON(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.toJSON")
	if err != nil {
		return value.Undefined, err
	}
	s, err := vm.zdtString(cell, -1, "trunc", "auto", "auto", "auto")
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(s)
}

func (vm *VM) installTemporalZonedDateTime(ns value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	ctor, err := vm.installTemporalCtor(ns, "ZonedDateTime", tkZonedDateTime, proto, hostZonedDateTimeCtor, 2,
		map[string]HostFunc{"from": hostZonedDateTimeFrom, "compare": hostZonedDateTimeCompare})
	if err != nil {
		return err
	}
	if err := vm.setMethodLengths(ctor.Ref(), map[string]int{"from": 1, "compare": 2}); err != nil {
		return err
	}
	getters := calGetters(zdtCalGetter, calDateGetters) // the shared calendar-date surface, over the LOCAL date
	for name, f := range map[string]func(dt isoDateTime) value.Value{
		"hour":        func(dt isoDateTime) value.Value { return num(dt.hour) },
		"minute":      func(dt isoDateTime) value.Value { return num(dt.minute) },
		"second":      func(dt isoDateTime) value.Value { return num(dt.second) },
		"millisecond": func(dt isoDateTime) value.Value { return num(dt.ms) },
		"microsecond": func(dt isoDateTime) value.Value { return num(dt.us) },
		"nanosecond":  func(dt isoDateTime) value.Value { return num(dt.ns) },
	} {
		getters[name] = zdtLocalGetter(f)
	}
	for name, f := range map[string]HostFunc{
		"epochMilliseconds": hostZDTEpochMilliseconds,
		"epochNanoseconds":  hostZDTEpochNanoseconds,
		"offsetNanoseconds": hostZDTOffsetNanoseconds,
		"offset":            hostZDTOffset,
		"timeZoneId":        hostZDTTimeZoneId,
		"calendarId":        hostZDTCalendarId,
		"hoursInDay":        hostZDTHoursInDay,
	} {
		getters[name] = f
	}
	if err := vm.installGetters(proto.Ref(), getters); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"with": hostZDTWith, "withPlainTime": hostZDTWithPlainTime, "withTimeZone": hostZDTWithTimeZone,
		"withCalendar": hostZDTWithCalendar, "add": hostZDTAdd, "subtract": hostZDTSubtract,
		"until": hostZDTUntil, "since": hostZDTSince, "equals": hostZDTEquals, "round": hostZDTRound,
		"startOfDay": hostZDTStartOfDay, "toInstant": hostZDTToInstant, "getTimeZoneTransition": hostZDTGetTimeZoneTransition,
		"toPlainDate": hostZDTToPlainDate, "toPlainTime": hostZDTToPlainTime, "toPlainDateTime": hostZDTToPlainDateTime,
		"toString": hostZDTToString, "toJSON": hostZDTToJSON, "toLocaleString": hostZDTToLocaleString, "valueOf": hostZDTValueOf,
	}); err != nil {
		return err
	}
	return vm.setMethodLengths(proto.Ref(), map[string]int{
		"with": 1, "withPlainTime": 0, "withTimeZone": 1, "withCalendar": 1, "add": 1, "subtract": 1,
		"until": 1, "since": 1, "equals": 1, "round": 1, "startOfDay": 0, "toInstant": 0, "getTimeZoneTransition": 1,
		"toPlainDate": 0, "toPlainTime": 0, "toPlainDateTime": 0,
		"toString": 0, "toJSON": 0, "toLocaleString": 0, "valueOf": 0,
	})
}
