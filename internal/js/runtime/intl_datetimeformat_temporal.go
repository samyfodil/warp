package runtime

import (
	"math"
	"math/big"
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

// ECMA-402 HandleDateTimeValue: the step every Intl.DateTimeFormat format entry point runs on its
// argument. A Temporal object is NOT coerced with ToNumber: each type routes to its own
// HandleDateTimeTemporal* operation, and only a non-Temporal argument reaches HandleDateTimeOthers
// (the ToNumber + TimeClip path dtfTimeValue implements).
//
//   - the CALENDAR check (HandleDateTimeTemporalDate step 2 and siblings) is a RangeError;
//   - the [[Format]] identity check (PartitionDateTimeRangePattern step 3) is a TypeError.
//
// The per-type [[<Type>Format]] slots are modelled WITHOUT per-type patterns: each type carries a
// fixed supported-fields row (relevantSlot below), the renderer draws only on the components in that
// row, and `format is null → TypeError` is "none of the formatter's components, or neither style,
// lands in the row" (dtfCheckTemporalFormat). Only the CLDR pattern STRINGS are approximated.

// dtfFormatKind models the Date Time Format Record's [[Format]] slot by WHICH per-type format slot the
// argument selects. PartitionDateTimeRangePattern compares the endpoints' [[Format]] for identity, so
// comparing the kind is the same test; a legacy Date and an Instant differ (TypeError in formatRange).
type dtfFormatKind int

const (
	dtfKindOthers         dtfFormatKind = iota // [[DateTimeFormat]] — a Number or a legacy Date
	dtfKindInstant                             // [[InstantFormat]]
	dtfKindPlainDate                           // [[TemporalPlainDateFormat]]
	dtfKindPlainDateTime                       // [[TemporalPlainDateTimeFormat]]
	dtfKindPlainYearMonth                      // [[TemporalPlainYearMonthFormat]]
	dtfKindPlainMonthDay                       // [[TemporalPlainMonthDayFormat]]
	dtfKindPlainTime                           // [[TemporalPlainTimeFormat]]
)

// dtfHandleDateTimeValue is HandleDateTimeValue(dateTimeFormat, x): it resolves x to a time value (ms)
// and reports which format slot it selected. ref is the DateTimeFormat's internal-slot holder.
func (vm *VM) dtfHandleDateTimeValue(ref uint32, v value.Value) (float64, dtfFormatKind, error) {
	if v.IsObjectLike() {
		// HandleDateTimeTemporalDate: the ISO date is placed at NOON before it is mapped into the
		// formatter's zone, so the mapping cannot move it across a day boundary.
		if cell, ok := vm.temporalCell(v, value.TagTemporalDate); ok {
			if err := vm.dtfRequireCalendar(ref, vm.dateCal(cell)); err != nil {
				return 0, 0, err
			}
			if err := vm.dtfCheckTemporalFormat(ref, dtfKindPlainDate); err != nil {
				return 0, 0, err
			}
			return dtfPlainEpochMs(isoDateTime{vm.readDate(cell), wallTime{hour: 12}}), dtfKindPlainDate, nil
		}
		// YearMonth and MonthDay take the STRICT calendar check, no iso8601 escape (spec asymmetry,
		// HandleDateTimeTemporalYearMonth/MonthDay step 1 vs HandleDateTimeTemporalDate).
		if cell, ok := vm.temporalCell(v, value.TagTemporalYearMonth); ok {
			if err := vm.dtfRequireCalendarStrict(ref, vm.ymCal(cell)); err != nil {
				return 0, 0, err
			}
			if err := vm.dtfCheckTemporalFormat(ref, dtfKindPlainYearMonth); err != nil {
				return 0, 0, err
			}
			return dtfPlainEpochMs(isoDateTime{vm.readYearMonth(cell), wallTime{hour: 12}}), dtfKindPlainYearMonth, nil
		}
		if cell, ok := vm.temporalCell(v, value.TagTemporalMonthDay); ok {
			if err := vm.dtfRequireCalendarStrict(ref, vm.mdCal(cell)); err != nil {
				return 0, 0, err
			}
			if err := vm.dtfCheckTemporalFormat(ref, dtfKindPlainMonthDay); err != nil {
				return 0, 0, err
			}
			return dtfPlainEpochMs(isoDateTime{vm.readMonthDay(cell), wallTime{hour: 12}}), dtfKindPlainMonthDay, nil
		}
		// HandleDateTimeTemporalTime: a PlainTime has no calendar to check, and is anchored on the
		// epoch date so only its time-of-day can show through.
		if cell, ok := vm.temporalCell(v, value.TagTemporalTime); ok {
			if err := vm.dtfCheckTemporalFormat(ref, dtfKindPlainTime); err != nil {
				return 0, 0, err
			}
			return dtfPlainEpochMs(isoDateTime{isoDate{1970, 1, 1}, vm.readTime(cell)}), dtfKindPlainTime, nil
		}
		if cell, ok := vm.temporalCell(v, value.TagTemporalDateTime); ok {
			if err := vm.dtfRequireCalendar(ref, vm.dtCal(cell)); err != nil {
				return 0, 0, err
			}
			if err := vm.dtfCheckTemporalFormat(ref, dtfKindPlainDateTime); err != nil {
				return 0, 0, err
			}
			return dtfPlainEpochMs(vm.readDateTime(cell)), dtfKindPlainDateTime, nil
		}
		// HandleDateTimeTemporalInstant: already an exact instant, nothing to check.
		if cell, ok := vm.temporalCell(v, value.TagTemporalInstant); ok {
			return epochNsToMsFloat(vm.readInstant(cell)), dtfKindInstant, nil
		}
		// HandleDateTimeValue step 1.g. A ZonedDateTime carries a zone that would contradict the formatter's.
		if _, ok := vm.temporalCell(v, value.TagTemporalZonedDateTime); ok {
			return 0, 0, vm.throwType("Temporal.ZonedDateTime is not supported by Intl.DateTimeFormat; use toLocaleString or toInstant")
		}
	}
	t, err := vm.dtfTimeValue(v) // HandleDateTimeOthers
	return t, dtfKindOthers, err
}

// dtfRangeValues is formatRange/formatRangeToParts' argument handling in the spec's exact order:
//
//  1. ToDateTimeFormattable runs per argument, start THEN end: a non-Temporal endpoint is coerced
//     with ToNumber even when the pair is about to be refused.
//  2. The SameTemporalType TypeError comes NEXT, before TimeClip and before either endpoint's
//     calendar is examined (fails-on-distinct-temporal-types.js hands an ISO PlainMonthDay to a
//     gregory formatter and still demands the TypeError).
//  3. Only then is each endpoint handled in order: TimeClip's RangeError for numbers, the calendar /
//     null-format checks for Temporal objects.
func (vm *VM) dtfRangeValues(ref uint32, a, b value.Value) (float64, float64, dtfFormatKind, error) {
	ka, kb := vm.dtfTemporalKindOf(a), vm.dtfTemporalKindOf(b)
	var na, nb float64
	var err error
	if ka == 0 {
		if na, err = vm.toNumberErr(a); err != nil {
			return 0, 0, 0, err
		}
	}
	if kb == 0 {
		if nb, err = vm.toNumberErr(b); err != nil {
			return 0, 0, 0, err
		}
	}
	if ka != kb {
		return 0, 0, 0, vm.throwType("formatRange requires both arguments to be the same type of date-time value")
	}
	if ka == 0 {
		for _, n := range [2]float64{na, nb} {
			if math.IsNaN(n) || math.IsInf(n, 0) || math.Abs(n) > 8.64e15 {
				return 0, 0, 0, vm.throwRange("invalid time value")
			}
		}
		return na, nb, dtfKindOthers, nil
	}
	ta, k, err := vm.dtfHandleDateTimeValue(ref, a)
	if err != nil {
		return 0, 0, 0, err
	}
	tb, _, err := vm.dtfHandleDateTimeValue(ref, b)
	if err != nil {
		return 0, 0, 0, err
	}
	return ta, tb, k, nil
}

// dtfTemporalKindOf is SameTemporalType's classifier: which format slot a value WOULD select, without
// HandleDateTimeValue's checks. A ZonedDateTime gets its own answer so that (zdt, zdt) passes here and
// fails inside HandleDateTimeValue with the dedicated TypeError.
func (vm *VM) dtfTemporalKindOf(v value.Value) int {
	if v.IsObjectLike() {
		for i, tag := range []uint8{value.TagTemporalDate, value.TagTemporalYearMonth, value.TagTemporalMonthDay,
			value.TagTemporalTime, value.TagTemporalDateTime, value.TagTemporalInstant, value.TagTemporalZonedDateTime} {
			if _, ok := vm.temporalCell(v, tag); ok {
				return i + 1
			}
		}
	}
	return 0
}

// dtfRequireCalendar is the calendar check of HandleDateTimeTemporalDate/DateTime (and of
// Temporal.ZonedDateTime.prototype.toLocaleString): "iso8601" or the formatter's own calendar.
// YearMonth/MonthDay use dtfRequireCalendarStrict.
func (vm *VM) dtfRequireCalendar(ref uint32, cal calID) error {
	if calendarIDString(cal) == "iso8601" {
		return nil
	}
	return vm.dtfRequireCalendarStrict(ref, cal)
}

// dtfRequireCalendarStrict is the equality-only form: no iso8601 escape.
func (vm *VM) dtfRequireCalendarStrict(ref uint32, cal calID) error {
	id := calendarIDString(cal)
	want := vm.slotStr(ref, dtfCalendar, "")
	if id == want {
		return nil
	}
	return vm.throwRange("cannot format a Temporal object with calendar " + id +
		" using a DateTimeFormat with calendar " + want)
}

// dtfPlainEpochMs is GetUTCEpochNanoseconds(isoDateTime), NOT a mapping through the formatter's zone:
// a plain Temporal object has no instant, so its wall fields are read AS IF UTC and the record is
// [[IsPlain]]: true. The formatter's zone is ignored for it (temporal-objects-ignore-timezone.js),
// and the extremes stay formattable (temporal-objects-no-time-clip.js), since a zone mapping would
// push them past the instant limit with no TimeClip to pull them back.
func dtfPlainEpochMs(dt isoDateTime) float64 { return epochNsToMsFloat(isoDateTimeToEpochNs(dt)) }

// isPlain marks the format kinds whose record carries [[IsPlain]]: true — every Temporal type except
// Instant, which is a real instant and so is rendered in the formatter's zone like a legacy Date.
func (k dtfFormatKind) isPlain() bool { return k != dtfKindOthers && k != dtfKindInstant }

// dtfKindRequired is GetDateTimeFormat's requiredOptions row for a plain kind: the components the
// per-type format may COPY from the user's options (inherit *relevant*). era rides along separately.
func (k dtfFormatKind) dtfKindRequired() []string {
	switch k {
	case dtfKindPlainDate:
		return []string{dtfWeekday, dtfYear, dtfMonth, dtfDay}
	case dtfKindPlainYearMonth:
		return []string{dtfYear, dtfMonth}
	case dtfKindPlainMonthDay:
		return []string{dtfMonth, dtfDay}
	case dtfKindPlainTime:
		return []string{dtfDayPeriod, dtfHour, dtfMinute, dtfSecond, dtfFracSecond}
	}
	return []string{dtfWeekday, dtfYear, dtfMonth, dtfDay, dtfDayPeriod, dtfHour, dtfMinute, dtfSecond, dtfFracSecond} // any
}

// dtfKindDefaults is GetDateTimeFormat's defaultOptions row: what the per-type format shows when the
// user gave none of its required components.
func (k dtfFormatKind) dtfKindDefaults() []string {
	switch k {
	case dtfKindPlainDate:
		return []string{dtfYear, dtfMonth, dtfDay}
	case dtfKindPlainYearMonth:
		return []string{dtfYear, dtfMonth}
	case dtfKindPlainMonthDay:
		return []string{dtfMonth, dtfDay}
	case dtfKindPlainTime:
		return []string{dtfHour, dtfMinute, dtfSecond}
	}
	return []string{dtfYear, dtfMonth, dtfDay, dtfHour, dtfMinute, dtfSecond} // PlainDateTime, Instant
}

// dtfKindCarriesEra: GetDateTimeFormat copies [[era]] through for required date, year-month, or any.
func (k dtfFormatKind) dtfKindCarriesEra() bool {
	return k == dtfKindPlainDate || k == dtfKindPlainYearMonth || k == dtfKindPlainDateTime
}

// dtfGivenSet parses the dtfGiven slot back into the set of user-given component option names.
func (vm *VM) dtfGivenSet(ref uint32) map[string]bool {
	s := vm.slotStr(ref, dtfGiven, "")
	if s == "" {
		return nil
	}
	out := map[string]bool{}
	for _, name := range strings.Split(s, ",") {
		out[name] = true
	}
	return out
}

// dtfGivenSlots maps option names (as stored in dtfGiven) to their format-component slots.
var dtfGivenSlots = map[string]string{
	"weekday": dtfWeekday, "era": dtfEra, "year": dtfYear, "month": dtfMonth, "day": dtfDay,
	"dayPeriod": dtfDayPeriod, "hour": dtfHour, "minute": dtfMinute, "second": dtfSecond,
	"fractionalSecondDigits": dtfFracSecond,
}

// dtfKindFields is the field set of the kind's format record under the COMPONENT path, as slot → width.
//
//   - Others (a legacy Date or a Number) uses the MAIN format's slots.
//   - Instant re-runs GetDateTimeFormat with inherit *all* and its own (any, all) pair, or
//     (any, zoned-date-time) for a ZonedDateTime-toLocaleString formatter (implicit timeZoneName
//     "short"), so it shows BOTH date and time even if the main format defaulted to date only.
//   - The plain kinds re-run it with inherit *relevant*: user components restricted to the kind's
//     required row, or the kind's OWN defaults when the user gave none.
func (vm *VM) dtfKindFields(ref uint32, k dtfFormatKind) map[string]string {
	fields := map[string]string{}
	// Under dateStyle/timeStyle no component selection happens for ANY kind: the style patterns govern.
	if _, ds := vm.getSlot(ref, dtfDateStyle); ds {
		return fields
	}
	if _, ts := vm.getSlot(ref, dtfTimeStyle); ts {
		return fields
	}
	if k == dtfKindOthers {
		for _, slot := range []string{dtfWeekday, dtfEra, dtfYear, dtfMonth, dtfDay,
			dtfDayPeriod, dtfHour, dtfMinute, dtfSecond, dtfFracSecond, dtfTZName} {
			if _, ok := vm.getSlot(ref, slot); ok {
				fields[slot] = vm.slotStr(ref, slot, "numeric") // dtfFracSecond stores a number; its width is unused
			}
		}
		return fields
	}
	given := vm.dtfGivenSet(ref)
	if k == dtfKindInstant {
		needDefaults := true
		for name, slot := range dtfGivenSlots {
			if given[name] {
				fields[slot] = vm.slotStr(ref, slot, "numeric")
				if name != "era" { // era never flips needDefaults (it is outside the required rows)
					needDefaults = false
				}
			}
		}
		if _, ok := vm.getSlot(ref, dtfTZName); ok { // inherit all copies timeZoneName through
			fields[dtfTZName] = vm.slotStr(ref, dtfTZName, "short")
		}
		if needDefaults {
			for _, slot := range k.dtfKindDefaults() {
				fields[slot] = "numeric"
			}
			if _, zoned := vm.getSlot(ref, dtfTLSZone); zoned {
				if _, ok := fields[dtfTZName]; !ok {
					fields[dtfTZName] = "short"
				}
			}
		}
		return fields
	}
	needDefaults := true
	for _, slot := range k.dtfKindRequired() {
		for name, s := range dtfGivenSlots {
			if s == slot && given[name] {
				fields[slot] = vm.slotStr(ref, slot, "numeric")
				needDefaults = false
			}
		}
	}
	if needDefaults {
		for _, slot := range k.dtfKindDefaults() {
			fields[slot] = "numeric"
		}
	}
	if given["era"] && k.dtfKindCarriesEra() {
		fields[dtfEra] = vm.slotStr(ref, dtfEra, "short")
	}
	return fields
}

// styleHasDate / styleHasTime: which half of a dateStyle/timeStyle pair a type's style-based
// [[<Type>Format]] renders (AdjustDateTimeStyleFormat keeps only the type's own fields).
func (k dtfFormatKind) styleHasDate() bool { return k != dtfKindPlainTime }
func (k dtfFormatKind) styleHasTime() bool {
	return k == dtfKindOthers || k == dtfKindInstant || k == dtfKindPlainDateTime || k == dtfKindPlainTime
}

// dtfCheckTemporalFormat is the `format is null → TypeError` half of HandleDateTimeTemporal*.
// Component path: null exactly when the user gave SOME component but none in the kind's required row
// (era is excluded from "some component", so {era:"narrow"} alone formats every type).
// Styles path: null when no style covering the kind's half was given.
func (vm *VM) dtfCheckTemporalFormat(ref uint32, k dtfFormatKind) error {
	_, dsSet := vm.getSlot(ref, dtfDateStyle)
	_, tsSet := vm.getSlot(ref, dtfTimeStyle)
	if dsSet || tsSet {
		if dsSet && k.styleHasDate() || tsSet && k.styleHasTime() {
			return nil
		}
	} else {
		given := vm.dtfGivenSet(ref)
		anyPresent := false
		for name := range given {
			if name != "era" {
				anyPresent = true
			}
		}
		if !anyPresent {
			return nil // the kind's own defaults apply
		}
		for _, slot := range k.dtfKindRequired() {
			for name, s := range dtfGivenSlots {
				if s == slot && given[name] {
					return nil
				}
			}
		}
	}
	return vm.throwType("no overlap between the DateTimeFormat's options and the fields of this Temporal type")
}

// epochNsToMsFloat converts epoch nanoseconds to epoch milliseconds, flooring, through big.Float so an
// out-of-range magnitude overflows instead of truncating.
func epochNsToMsFloat(ns *big.Int) float64 {
	ms := new(big.Int).Div(ns, big.NewInt(1_000_000)) // Div floors for a positive divisor
	f, _ := new(big.Float).SetInt(ms).Float64()
	return f
}
