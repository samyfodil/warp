package runtime

// The relativeTo / calendar-unit rounding engine — the spec's RoundRelativeDuration, NudgeToCalendarUnit,
// NudgeToDayOrTime and BubbleRelativeDuration. It rounds (and totals) durations whose units are irregular
// in length (years/months/weeks, or days in a time zone) against a reference point. Positions are exact
// nanoseconds: for a PlainDate reference each day is 24h (computed from civil days); for a ZonedDateTime
// reference, AddZonedDateTime walks the calendar then re-anchors to the instant (so DST is accounted for).

import (
	"math/big"

	"github.com/samyfodil/warp/internal/value"
)

type dateDuration struct{ years, months, weeks, days int }

const (
	relNone = iota
	relPlainDate
	relZoned
)

type relTo struct {
	kind       int
	date       isoDate
	cal        calID    // the reference point's calendar — the year/month walk below is done in ITS fields
	baseTimeNs int64    // a PlainDateTime reference's time-of-day (0 for a PlainDate)
	epochNs    *big.Int // a ZonedDateTime reference's instant
	tz         string
}

// toRelativeTo reads options.relativeTo into a reference point.
func (vm *VM) toRelativeTo(opts uint32) (relTo, error) {
	if opts == 0 {
		return relTo{kind: relNone}, nil
	}
	v, err := vm.getMember(opts, "relativeTo")
	if err != nil {
		return relTo{}, err
	}
	if v == value.Undefined {
		return relTo{kind: relNone}, nil
	}
	if cell, ok := vm.temporalCell(v, value.TagTemporalZonedDateTime); ok {
		return relTo{kind: relZoned, epochNs: vm.zdtEpochNs(cell), tz: vm.zdtTimeZone(cell), cal: vm.zdtCal(cell)}, nil
	}
	if cell, ok := vm.temporalCell(v, value.TagTemporalDate); ok {
		return relTo{kind: relPlainDate, date: vm.readDate(cell), cal: vm.dateCal(cell)}, nil
	}
	if cell, ok := vm.temporalCell(v, value.TagTemporalDateTime); ok {
		dt := vm.readDateTime(cell)
		return relTo{kind: relPlainDate, date: dt.isoDate, baseTimeNs: timeNsOfDay(dt.wallTime), cal: vm.dtCal(cell)}, nil
	}
	if v.IsObjectLike() {
		// ToRelativeTemporalObject steps 3.d-3.m: the calendar is read first, then ONE
		// PrepareCalendarFields pass over date + time + offset + timeZone.
		//
		// The time fields are read and coerced even without a timeZone (ToIntegerWithTruncation rejects a
		// non-finite value) and only then discarded, as step 3.i keeps just the ISO date. The options
		// object has no say: overflow is constrain, disambiguation compatible, offset reject.
		cal, cerr := vm.toTemporalCalendarField(v.Ref())
		if cerr != nil {
			return relTo{}, cerr
		}
		c := calendarOf(cal)
		pf, perr := vm.prepareCalendarFields(v.Ref(), c, calExtras{time: true, offset: true, timeZone: true}, wallTime{})
		if perr != nil {
			return relTo{}, perr
		}
		d, derr := vm.calDateFromFields(c, pf.calFields, isoDate{}, false, false, "constrain")
		if derr != nil {
			return relTo{}, derr
		}
		t, terr := vm.regulateTime(pf.time, "constrain")
		if terr != nil {
			return relTo{}, terr
		}
		if pf.timeZone == value.Undefined {
			if !isoDateWithinLimits(d) { // CreateTemporalDate
				return relTo{}, vm.throwRange("relativeTo date outside the representable range")
			}
			return relTo{kind: relPlainDate, date: d, cal: cal}, nil
		}
		tzId, zerr := vm.toTemporalTimeZoneId(pf.timeZone)
		if zerr != nil {
			return relTo{}, zerr
		}
		epoch, eerr := vm.resolveZonedEpoch(tzId, isoDateTime{d, t}, pf.offset, pf.hasOffset, "reject", "compatible")
		if eerr != nil {
			return relTo{}, eerr
		}
		return relTo{kind: relZoned, epochNs: epoch, tz: tzId, cal: cal}, nil
	}
	if v.IsString() || v.IsStringConst() {
		p, perr := vm.parseISODateTime(vm.toString(v))
		if perr != nil {
			return relTo{}, perr
		}
		if p.tzName != "" {
			// a [Zone] annotation makes it a ZonedDateTime (which validates any offset against the zone)
			zv, zerr := vm.toTemporalZonedDateTime(v, value.Undefined)
			if zerr != nil {
				return relTo{}, zerr
			}
			zc, _ := vm.temporalCell(zv, value.TagTemporalZonedDateTime)
			return relTo{kind: relZoned, epochNs: vm.zdtEpochNs(zc), tz: vm.zdtTimeZone(zc), cal: vm.zdtCal(zc)}, nil
		}
		if p.hasZ {
			// a UTC (Z) designator without a [Zone] annotation is neither a ZonedDateTime nor a PlainDate
			return relTo{}, vm.throwRange("a relativeTo string with a UTC (Z) designator requires a time-zone annotation")
		}
		cal, cerr := vm.toTemporalCalendarString(p.calendar)
		if cerr != nil {
			return relTo{}, cerr // a [u-ca=…] annotation naming an unsupported calendar
		}
		// Without a [Zone] annotation the spec builds a PlainDate, so the bound is ISODateWithinLimits
		// (the date at NOON), not the date-time the string spells out: "-271821-04-19T01:00" is acceptable.
		if !isoDateWithinLimits(p.date) {
			return relTo{}, vm.throwRange("relativeTo date outside the representable range")
		}
		return relTo{kind: relPlainDate, date: p.date, cal: cal}, nil
	}
	return relTo{}, vm.throwType("invalid relativeTo")
}

// relPosNs is the exact epoch-nanosecond position of (reference + dateDuration + timeNs).
//
// The zoned branch is AddZonedDateTime, whose GetEpochNanosecondsFor is a `?` in every spec caller;
// its error must propagate rather than fall back to reading the wall clock as UTC.
func (vm *VM) relPosNs(r relTo, d dateDuration, timeNs *big.Int) (*big.Int, error) {
	switch r.kind {
	case relZoned:
		// AddZonedDateTime step 1: a ZERO date duration keeps the reference instant ITSELF. Re-deriving
		// it does not round-trip inside a DST fold (`compatible` picks the earlier occurrence).
		if d.years == 0 && d.months == 0 && d.weeks == 0 && d.days == 0 {
			return new(big.Int).Add(r.epochNs, timeNs), nil
		}
		local := epochNsToISODateTime(new(big.Int).Add(r.epochNs, big.NewInt(tzOffsetNs(r.tz, r.epochNs))))
		nd := calAddDateRaw(calendarOf(r.cal), local.isoDate, d.years, d.months, d.weeks, d.days)
		epoch, err := vm.disambiguate(r.tz, isoDateTime{nd, local.wallTime}, "compatible")
		if err != nil {
			return nil, err
		}
		return new(big.Int).Add(epoch, timeNs), nil
	default: // relPlainDate / relNone
		nd := calAddDateRaw(calendarOf(r.cal), r.date, d.years, d.months, d.weeks, d.days)
		base := new(big.Int).Mul(big.NewInt(int64(daysFromCivil(nd.year, nd.month, nd.day))), nsPerDay)
		base.Add(base, big.NewInt(r.baseTimeNs))
		return base.Add(base, timeNs), nil
	}
}

func isCalendarUnit(u tunit) bool { return u == uYear || u == uMonth || u == uWeek }

// relPosInRange reports whether a reference position is representable. A zoned position is an instant
// (±8.64e21 ns); a plain position is a PlainDateTime, which the spec allows up to one day beyond that
// (the wall time can pull it back into range).
func (vm *VM) relPosInRange(r relTo, pos *big.Int) bool {
	if r.kind == relZoned {
		return isValidEpochNs(pos)
	}
	return isoDateTimeWithinLimits(epochNsToISODateTime(pos))
}

// roundRelativeDuration rounds a duration against a reference point and returns the result fields.
func (vm *VM) roundRelativeDuration(r relTo, dur durFields, largest, smallest tunit, inc int, mode string) (durFields, error) {
	date := dateDuration{int(dur.years), int(dur.months), int(dur.weeks), int(dur.days)}
	timeNs := durTimeNanos(durFields{hours: dur.hours, minutes: dur.minutes, seconds: dur.seconds, ms: dur.ms, us: dur.us, ns: dur.ns})
	sign := internalSign(date, timeNs)
	dest, err := vm.relPosNs(r, date, timeNs)
	if err != nil {
		return durFields{}, err
	}
	// DifferencePlainDateTimeWithRounding compares the endpoints FIRST and returns zero when they
	// coincide, only THEN range-checks BOTH. A zero duration from an unrepresentable reference rounds to
	// zero, while any nonzero one is a RangeError from the origin. The zoned counterpart has no
	// equality step and must not get one.
	origin, err := vm.relPosNs(r, dateDuration{}, big.NewInt(0))
	if err != nil {
		return durFields{}, err
	}
	if r.kind != relZoned && dest.Cmp(origin) == 0 {
		return internalToDuration(dateDuration{}, big.NewInt(0), largest), nil
	}
	if !vm.relPosInRange(r, dest) || !vm.relPosInRange(r, origin) {
		return durFields{}, vm.throwRange("rounding reference date-time is outside the supported range")
	}
	// DifferenceZonedDateTimeWithRounding step 1: when largestUnit is a TIME unit, a zoned difference is
	// a pure INSTANT difference from the reference's own [[EpochNanoseconds]]; the day-aware nudge would
	// carry 13h rounded to a 12h increment into 1 day.
	//
	// ns1 is the reference instant ITSELF, not relPosNs(r, {}, 0), which does not round-trip in a DST fold.
	if r.kind == relZoned && largest < uDay {
		diff := new(big.Int).Sub(dest, r.epochNs)
		return balanceTimeToFields(roundToIncrement(diff, incrementNanos(smallest, inc), mode), largest), nil
	}

	irregular := isCalendarUnit(smallest) || (r.kind == relZoned && smallest == uDay)
	var resDate dateDuration
	var resTime *big.Int
	didExpand := false
	bubbleAnchor := dest
	switch {
	case irregular:
		var nerr error
		resDate, didExpand, nerr = vm.nudgeCalendarUnit(r, date, dest, sign, inc, smallest, mode)
		if nerr != nil {
			return durFields{}, nerr
		}
		resTime = big.NewInt(0)
		// Bubble against the NUDGED endpoint, not the original destination: a mode like `expand`
		// overshoots dest, so anchoring at dest refuses the carry exactly when rounding just created a
		// full larger unit (1y11m24d expanded to months is 1y12m, which must bubble to 2y).
		bubbleAnchor, err = vm.relPosNs(r, resDate, big.NewInt(0))
		if err != nil {
			return durFields{}, err
		}
	case r.kind == relZoned: // a sub-day unit within a DST-aware zoned day
		signNZ := sign
		if signNZ == 0 {
			signNZ = 1
		}
		var nerr error
		resDate, resTime, didExpand, bubbleAnchor, nerr = vm.nudgeToZonedTime(r, date, timeNs, signNZ, inc, smallest, mode)
		if nerr != nil {
			return durFields{}, nerr
		}
	default:
		resDate, resTime, didExpand, bubbleAnchor = nudgeDayOrTime(date, timeNs, dest, inc, smallest, largest, mode)
	}
	if didExpand && smallest != uWeek {
		before := resDate
		var berr error
		resDate, berr = vm.bubbleRelativeDuration(r, resDate, bubbleAnchor, sign, smallest, largest)
		if berr != nil {
			return durFields{}, berr
		}
		// bubbling a day-carry up into weeks/months/years zeros the sub-day leftover (spec
		// BubbleRelativeDuration sets time to zero on each carry). Only the zoned-time path carries
		// a non-zero leftover here; the calendar path already zeroed resTime.
		if r.kind == relZoned && resDate != before {
			resTime = big.NewInt(0)
		}
	}
	// TemporalDurationFromInternal is handed ~hour~ on EVERY zoned path, never a date-category
	// largestUnit (Duration.prototype.round step 27.h, DifferenceTemporalZonedDateTime step 7). A zoned
	// day is not 24 hours, so only the DST-aware nudge may create one.
	convLargest := largest
	if r.kind == relZoned && convLargest >= uDay {
		convLargest = uHour
	}
	return internalToDuration(resDate, resTime, convLargest), nil
}

// internalSign returns the sign of an internal duration (date part first, then time).
func internalSign(d dateDuration, timeNs *big.Int) int {
	for _, v := range []int{d.years, d.months, d.weeks, d.days} {
		if v > 0 {
			return 1
		}
		if v < 0 {
			return -1
		}
	}
	return timeNs.Sign()
}

// calendarUnitField reads the duration field for a calendar (or day) unit.
func calendarUnitField(d dateDuration, unit tunit) int {
	switch unit {
	case uYear:
		return d.years
	case uMonth:
		return d.months
	case uWeek:
		return d.weeks
	default: // uDay
		return d.days
	}
}

// withCalendarUnit sets the duration's `unit` field to k, keeping the larger fields and zeroing the
// smaller ones (the smaller units' contribution already lives in `dest`). Matches bubbleEnd's shape.
func withCalendarUnit(d dateDuration, unit tunit, k int) dateDuration {
	switch unit {
	case uYear:
		return dateDuration{k, 0, 0, 0}
	case uMonth:
		return dateDuration{d.years, k, 0, 0}
	case uWeek:
		return dateDuration{d.years, d.months, k, 0}
	default: // uDay
		return dateDuration{d.years, d.months, d.weeks, k}
	}
}

// avgUnitNs is the mean length of a calendar unit in nanoseconds, used only to seed calendarBracket's
// search. The Gregorian mean year is 365.2425 days, which matches the calendar exactly over each
// 400-year cycle — so seeding with it leaves only a small (bounded) residual to refine.
func avgUnitNs(unit tunit) float64 {
	const day = 86_400_000_000_000.0
	switch unit {
	case uYear:
		return 365.2425 * day
	case uMonth:
		return 365.2425 / 12 * day
	case uWeek:
		return 7 * day
	default: // uDay
		return day
	}
}

// calendarBracket finds the two consecutive `inc`-multiples of `unit` that bracket `dest`, returning
// the integer multiple r1 (the one toward zero) plus the start/end date durations. `base` supplies the
// fields LARGER than `unit` that the bracket holds fixed (the duration's date for rounding, which keeps
// e.g. the years when rounding to months; the empty duration for totalling, which counts the whole
// span in `unit` from the reference origin). The count is not read from a field — a duration's smaller
// units (e.g. 40 days) can span more than one of the larger unit, so only `dest` (which already folds
// in every smaller unit and the time) determines it. We SEED the count from the average unit length —
// O(1), instead of a linear scan that would take millions of steps for a near-limit duration — then
// refine by the small residual.
func (vm *VM) calendarBracket(r relTo, base dateDuration, dest *big.Int, sign, inc int, unit tunit) (int, dateDuration, dateDuration, error) {
	zero := big.NewInt(0)
	// A zero-length duration still has a unit "ahead" of it whose boundary fixes the unit length (and
	// must be in range): bracket toward +unit when the sign is 0.
	dir := sign
	if dir == 0 {
		dir = 1
	}
	anchor, aerr := vm.relPosNs(r, withCalendarUnit(base, unit, 0), zero)
	if aerr != nil {
		return 0, base, base, aerr
	}
	diff := new(big.Float).SetInt(new(big.Int).Sub(dest, anchor))
	est, _ := new(big.Float).Quo(diff, big.NewFloat(avgUnitNs(unit))).Float64()
	r1 := truncToInc(int(est), inc)
	// Cap the refine loop — relPosNs is monotonic so the seed converges in a handful of
	// steps; the cap only guards against a pathological non-monotonic reference and never fires.
	for i := 0; i < 1000; i++ {
		start := withCalendarUnit(base, unit, r1)
		end := withCalendarUnit(base, unit, r1+inc*dir)
		startNs, serr := vm.relPosNs(r, start, zero)
		if serr != nil {
			return 0, base, base, serr
		}
		endNs, eerr := vm.relPosNs(r, end, zero)
		if eerr != nil {
			return 0, base, base, eerr
		}
		// dest at or past `end` (in the sign direction) → step the bracket one increment outward.
		if (dir > 0 && dest.Cmp(endNs) >= 0) || (dir < 0 && dest.Cmp(endNs) <= 0) {
			r1 += inc * dir
			continue
		}
		// dest short of `start` → step the bracket one increment inward.
		if (dir > 0 && dest.Cmp(startNs) < 0) || (dir < 0 && dest.Cmp(startNs) > 0) {
			r1 -= inc * dir
			continue
		}
		// The bracket endpoints are themselves calendar adds — if the next unit boundary falls outside
		// the representable range, the operation is out of range (e.g. totalling days at the max instant).
		if !vm.relPosInRange(r, startNs) || !vm.relPosInRange(r, endNs) {
			return 0, base, base, vm.throwRange("a unit boundary falls outside the supported range")
		}
		return r1, start, end, nil
	}
	return r1, withCalendarUnit(base, unit, r1), withCalendarUnit(base, unit, r1+inc*dir), nil
}

// nudgeCalendarUnit brackets the duration between the two nearest multiples of `inc` of the given
// calendar unit, then rounds to one of them based on where `dest` falls.
func (vm *VM) nudgeCalendarUnit(r relTo, date dateDuration, dest *big.Int, sign, inc int, unit tunit, mode string) (dateDuration, bool, error) {
	r1, startDur, endDur, err := vm.calendarBracket(r, date, dest, sign, inc, unit)
	if err != nil {
		return dateDuration{}, false, err
	}
	startNs, serr := vm.relPosNs(r, startDur, big.NewInt(0))
	if serr != nil {
		return dateDuration{}, false, serr
	}
	endNs, eerr := vm.relPosNs(r, endDur, big.NewInt(0))
	if eerr != nil {
		return dateDuration{}, false, eerr
	}
	an := new(big.Int).Abs(new(big.Int).Sub(dest, startNs))
	ad := new(big.Int).Abs(new(big.Int).Sub(endNs, startNs))
	kEven := (r1/inc)%2 == 0
	if decideExpand(an, ad, mode, sign < 0, kEven) {
		return endDur, true, nil
	}
	return startDur, false, nil
}

// truncToInc truncates v toward zero to a multiple of inc.
func truncToInc(v, inc int) int { return (v / inc) * inc }

// nudgeDayOrTime rounds the time portion (with 24h-days folded in) to a day-or-time smallest unit. It
// also returns [[NudgedEpochNs]] (step 10). RoundRelativeDuration step 9b bubbles against the NUDGED
// epoch from whichever nudge ran, not against dest: 6d20h rounded to days is one week, but from dest the
// week boundary still reads as future and the carry would be refused.
func nudgeDayOrTime(date dateDuration, timeNs, dest *big.Int, inc int, smallest, largest tunit, mode string) (dateDuration, *big.Int, bool, *big.Int) {
	withDays := new(big.Int).Add(timeNs, new(big.Int).Mul(big.NewInt(int64(date.days)), nsPerDay))
	rounded := roundToIncrement(withDays, incrementNanos(smallest, inc), mode)
	nudged := new(big.Int).Add(dest, new(big.Int).Sub(rounded, withDays))
	wholeBefore := new(big.Int).Quo(withDays, nsPerDay)
	wholeAfter := new(big.Int).Quo(rounded, nsPerDay)
	didExpand := wholeAfter.Cmp(wholeBefore) != 0
	res := dateDuration{date.years, date.months, date.weeks, 0}
	// NudgeToDayOrTime step 13 extracts whole days only when TemporalUnitCategory(largestUnit) is DATE
	// (uDay = 6 < uWeek < uMonth < uYear); a TIME largestUnit keeps rounded 24 hours as hours.
	if largest >= uDay { // year..day: extract whole days, keep the remainder as time
		res.days = int(wholeAfter.Int64())
		return res, new(big.Int).Sub(rounded, new(big.Int).Mul(wholeAfter, nsPerDay)), didExpand, nudged
	}
	return res, rounded, didExpand, nudged // time largestUnit: everything stays in the time part
}

// nudgeToZonedTime rounds the duration's time part within the ACTUAL length of the zoned day — which a
// DST transition can make 23h or 25h, not a flat 24h. The day runs from (reference + date duration) at
// the reference's wall time-of-day to one calendar day later; the time part is rounded to the increment
// and, if it reaches that real day-end, rolls over into the next day (re-rounding the leftover there).
// Returns the result date/time, whether it expanded a day, and the nudged epoch (for bubbling). The
// caller passes a nonzero sign (the spec treats a zero duration as +1). Spec: NudgeToZonedTime.
func (vm *VM) nudgeToZonedTime(r relTo, date dateDuration, timeNs *big.Int, sign, inc int, unit tunit, mode string) (dateDuration, *big.Int, bool, *big.Int, error) {
	startNs, serr := vm.relPosNs(r, date, big.NewInt(0))
	if serr != nil {
		return dateDuration{}, nil, false, nil, serr
	}
	// GetStartOfDay for the NEXT day is a `?` in NudgeToZonedTime: at the top of the representable range
	// there is no next-day boundary to measure this day's real length against, and that is a RangeError.
	endNs, eerr := vm.relPosNs(r, dateDuration{date.years, date.months, date.weeks, date.days + sign}, big.NewInt(0))
	if eerr != nil {
		return dateDuration{}, nil, false, nil, eerr
	}
	daySpan := new(big.Int).Sub(endNs, startNs)

	step := incrementNanos(unit, inc)
	rounded := roundToIncrement(timeNs, step, mode)
	beyond := new(big.Int).Sub(rounded, daySpan)
	if beyond.Sign() != -sign { // the rounded time reached/passed the day's real end → roll into the next day
		rounded = roundToIncrement(beyond, step, mode)
		res := dateDuration{date.years, date.months, date.weeks, date.days + sign}
		return res, rounded, true, new(big.Int).Add(endNs, rounded), nil
	}
	res := dateDuration{date.years, date.months, date.weeks, date.days}
	return res, rounded, false, new(big.Int).Add(startNs, rounded), nil
}

// bubbleRelativeDuration carries the rounded unit up toward largestUnit (e.g. 12 months → 1 year).
func (vm *VM) bubbleRelativeDuration(r relTo, date dateDuration, dest *big.Int, sign int, smallest, largest tunit) (dateDuration, error) {
	if largest <= smallest {
		return date, nil
	}
	order := []tunit{uDay, uWeek, uMonth, uYear}
	for _, unit := range order {
		if unit <= smallest || unit > largest {
			continue
		}
		if unit == uWeek && largest != uWeek {
			continue
		}
		for {
			end := bubbleEnd(date, unit, sign)
			endNs, eerr := vm.relPosNs(r, end, big.NewInt(0))
			if eerr != nil {
				return dateDuration{}, eerr
			}
			beyond := (sign > 0 && dest.Cmp(endNs) >= 0) || (sign < 0 && dest.Cmp(endNs) <= 0)
			if !beyond {
				break
			}
			date = end
		}
	}
	return date, nil
}

// bubbleEnd increments the given unit by sign and resets all smaller calendar units.
func bubbleEnd(d dateDuration, unit tunit, sign int) dateDuration {
	switch unit {
	case uYear:
		return dateDuration{d.years + sign, 0, 0, 0}
	case uMonth:
		return dateDuration{d.years, d.months + sign, 0, 0}
	case uWeek:
		return dateDuration{d.years, d.months, d.weeks + sign, 0}
	default: // day
		return dateDuration{d.years, d.months, d.weeks, d.days + sign}
	}
}

// internalToDuration converts an internal (date + time-ns) duration back to the 10 fields, balancing the
// time part up to largestUnit (or day when largestUnit is a calendar unit).
func internalToDuration(date dateDuration, timeNs *big.Int, largest tunit) durFields {
	balanceUnit := largest
	if balanceUnit > uDay {
		balanceUnit = uDay
	}
	tf := balanceTimeToFields(timeNs, balanceUnit)
	tf.years = float64(date.years)
	tf.months = float64(date.months)
	tf.weeks = float64(date.weeks)
	tf.days += float64(date.days)
	return tf
}

// ── rounding-mode decision ────────────────────────────────────────────────────────────

// decideExpand reports whether to round up to the farther bracket. an=|dest-start|, ad=|end-start|.
func decideExpand(an, ad *big.Int, mode string, negative, kEven bool) bool {
	if an.Sign() == 0 {
		return false // exact: already on the lower bracket
	}
	switch unsignedRoundingMode(mode, negative) {
	case "zero":
		return false
	case "infinity":
		return true
	case "half-zero":
		return new(big.Int).Lsh(an, 1).Cmp(ad) > 0
	case "half-infinity":
		return new(big.Int).Lsh(an, 1).Cmp(ad) >= 0
	default: // half-even
		c := new(big.Int).Lsh(an, 1).Cmp(ad)
		if c > 0 {
			return true
		}
		if c < 0 {
			return false
		}
		return !kEven
	}
}

func unsignedRoundingMode(mode string, negative bool) string {
	switch mode {
	case "ceil":
		if negative {
			return "zero"
		}
		return "infinity"
	case "floor":
		if negative {
			return "infinity"
		}
		return "zero"
	case "expand":
		return "infinity"
	case "trunc":
		return "zero"
	case "halfCeil":
		if negative {
			return "half-zero"
		}
		return "half-infinity"
	case "halfFloor":
		if negative {
			return "half-infinity"
		}
		return "half-zero"
	case "halfExpand":
		return "half-infinity"
	case "halfTrunc":
		return "half-zero"
	default: // halfEven
		return "half-even"
	}
}

// totalRelativeDuration returns the exact fractional total of a duration in `unit` against a reference.
func (vm *VM) totalRelativeDuration(r relTo, dur durFields, unit tunit) (float64, error) {
	date := dateDuration{int(dur.years), int(dur.months), int(dur.weeks), int(dur.days)}
	timeNs := durTimeNanos(durFields{hours: dur.hours, minutes: dur.minutes, seconds: dur.seconds, ms: dur.ms, us: dur.us, ns: dur.ns})
	sign := internalSign(date, timeNs)
	dest, derr := vm.relPosNs(r, date, timeNs)
	if derr != nil {
		return 0, derr
	}
	// Same endpoints-first ordering as the rounding path: DifferencePlainDateTimeWithTotal returns 0 for
	// coincident endpoints before range-checking; DifferenceZonedDateTimeWithTotal has no equivalent and
	// its bracket's far end must be representable even for a zero duration.
	origin, oerr := vm.relPosNs(r, dateDuration{}, big.NewInt(0))
	if oerr != nil {
		return 0, oerr
	}
	if r.kind != relZoned && dest.Cmp(origin) == 0 {
		return 0, nil
	}
	if !vm.relPosInRange(r, dest) || !vm.relPosInRange(r, origin) {
		return 0, vm.throwRange("total reference date-time is outside the supported range")
	}
	if !isCalendarUnit(unit) && !(r.kind == relZoned && unit == uDay) {
		// regular unit: a flat nanosecond ratio from the reference origin
		totalNs := new(big.Int).Sub(dest, origin)
		q := new(big.Rat).SetFrac(totalNs, big.NewInt(unitNanos(unit)))
		f, _ := q.Float64()
		return f, nil
	}
	// calendar (or zoned-day) unit: integer count + fractional progress to the next unit. Total counts
	// the WHOLE duration in `unit` from the reference origin (empty base) — so e.g. total("days") of a
	// {years:1} duration counts the year's days, not just the days field.
	r1, startDur, endDur, berr := vm.calendarBracket(r, dateDuration{}, dest, sign, 1, unit)
	if berr != nil {
		return 0, berr
	}
	startNs, serr := vm.relPosNs(r, startDur, big.NewInt(0))
	if serr != nil {
		return 0, serr
	}
	endNs, eerr := vm.relPosNs(r, endDur, big.NewInt(0))
	if eerr != nil {
		return 0, eerr
	}
	num := new(big.Int).Sub(dest, startNs)
	den := new(big.Int).Sub(endNs, startNs)
	// ONE rounding, at the very end: the spec computes `r1 + progress × sign` exactly and converts to a
	// Number once; rounding progress first and then adding r1 rounds twice.
	total := new(big.Rat).SetInt64(int64(r1))
	if den.Sign() != 0 {
		progress := new(big.Rat).SetFrac(num, den)
		if sign < 0 {
			progress.Neg(progress)
		}
		total.Add(total, progress)
	}
	res, _ := total.Float64()
	return res, nil
}

// normalizeDurationRelative is DifferenceRelativeDateTime for a PLAIN relativeTo: add the whole
// duration to the reference, then re-difference reference → target at largestUnit. Duration.round
// rounds THAT, not the authored fields (5y6m7w8d from 2020-04-01 becomes 5y7m…).
//
// The time part is folded in first (AddTime from midnight): its whole-day overflow joins the date
// duration and the leftover becomes the target's time of day.
func (vm *VM) normalizeDurationRelative(r relTo, f durFields, largest tunit) durFields {
	timeNs := durTimeNanos(durFields{hours: f.hours, minutes: f.minutes, seconds: f.seconds, ms: f.ms, us: f.us, ns: f.ns})
	timeNs.Add(timeNs, big.NewInt(r.baseTimeNs)) // the reference's own time of day is the start point
	dayNs := new(big.Int).Set(nsPerDay)
	q, rem := new(big.Int), new(big.Int)
	q.DivMod(timeNs, dayNs, rem) // Euclidean: rem in [0, nsPerDay)
	target := calAddDateRaw(calendarOf(r.cal), r.date, int(f.years), int(f.months), int(f.weeks), int(f.days)+int(q.Int64()))
	_, targetTime := balanceTimeFromNs(rem)
	_, startTime := balanceTimeFromNs(big.NewInt(r.baseTimeNs))
	start := isoDateTime{r.date, startTime}
	return vm.differenceISODateTime(start, isoDateTime{target, targetTime}, r.cal, largest)
}

// differenceZonedDateTime is the spec's DifferenceZonedDateTime for the span r.epochNs → ns2 in r's own
// zone: the CALENDAR difference between the two local dates, plus a remainder measured as an EXACT
// INSTANT difference from that intermediate date, not a wall-clock difference. Across a DST shift the two
// disagree, and every later step (nudge, bubble) re-derives its endpoints with relPosNs, which adds the
// time part as an exact instant offset. Steps 8-10's day-correction loop pulls the intermediate date back
// whenever the wall-clock time-of-day difference runs against the overall sign.
func (vm *VM) differenceZonedDateTime(r relTo, ns2 *big.Int, largest tunit) (durFields, error) {
	if r.epochNs.Cmp(ns2) == 0 {
		return durFields{}, nil
	}
	start := epochNsToISODateTime(new(big.Int).Add(r.epochNs, big.NewInt(tzOffsetNs(r.tz, r.epochNs))))
	end := epochNsToISODateTime(new(big.Int).Add(ns2, big.NewInt(tzOffsetNs(r.tz, ns2))))
	sign := 1
	if ns2.Cmp(r.epochNs) < 0 {
		sign = -1
	}
	dateLargest := largest
	if dateLargest < uDay { // LargerOfTwoTemporalUnits(largestUnit, day)
		dateLargest = uDay
	}
	endDays := daysFromCivil(end.year, end.month, end.day)
	// The day correction is a SEARCH ORDER, not a starting point. The spec's seed from the raw wall-clock
	// time-of-day difference is load-bearing across a SKIPPED hour (2000-05-02T02:00 → 2000-04-02T03:00 in
	// America/Vancouver is -P29DT23H, not -P1M) but wrong across a FOLD, where it lands on an intermediate
	// whose date and time parts carry opposite signs. So try the seeded correction FIRST, fall back
	// through the others, and reject any candidate whose halves disagree in sign.
	seed := 0
	if wall := timeNsOfDay(end.wallTime) - timeNsOfDay(start.wallTime); wall != 0 && (wall < 0) == (sign > 0) {
		seed = 1
	}
	tried := map[int]bool{}
	for _, correction := range []int{seed, 0, 1, 2} {
		if tried[correction] {
			continue
		}
		tried[correction] = true
		inter := isoFromCivilDays(endDays - correction*sign)
		// As in relPosNs, at the reference's own local date the intermediate IS ns1.
		interNs := r.epochNs
		if inter != start.isoDate {
			var err error
			// An unrepresentable intermediate is a failure of this candidate only (the time-of-day carried
			// onto the last representable DATE can pass the instant limit, and the next correction pulls it
			// back); only running out of corrections is a RangeError.
			if interNs, err = vm.disambiguate(r.tz, isoDateTime{inter, start.wallTime}, "compatible"); err != nil {
				continue
			}
		}
		timeNs := new(big.Int).Sub(ns2, interNs)
		if timeNs.Sign() == -sign { // the leftover runs backwards — pull the intermediate in one more day
			continue
		}
		y, mo, w, d := calDateUntil(calendarOf(r.cal), start.isoDate, inter, dateLargest)
		dateSign := internalSign(dateDuration{y, mo, w, d}, big.NewInt(0))
		if dateSign != 0 && timeNs.Sign() != 0 && dateSign != timeNs.Sign() {
			continue // the halves disagree — this intermediate overshot the reference
		}
		f := balanceTimeToFields(timeNs, uHour)
		f.years, f.months, f.weeks, f.days = float64(y), float64(mo), float64(w), float64(d)
		return f, nil
	}
	return durFields{}, vm.throwRange("cannot express this zoned span as a duration")
}

// roundToIncrementAsIfPositive is RoundNumberToIncrementAsIfPositive: the mode is applied as though x
// were POSITIVE (`trunc` acts like floor, `expand` like ceil). Used where the value is an epoch instant,
// since "down" there means earlier in time.
//
// The mapping is unconditional: for positive x it changes nothing.
func roundToIncrementAsIfPositive(x *big.Int, inc *big.Int, mode string) *big.Int {
	switch mode {
	case "trunc":
		mode = "floor"
	case "expand":
		mode = "ceil"
	case "halfTrunc":
		mode = "halfFloor"
	case "halfExpand":
		mode = "halfCeil"
	}
	return roundToIncrement(x, inc, mode)
}
