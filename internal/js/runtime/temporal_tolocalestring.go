package runtime

import "github.com/samyfodil/warp/internal/value"

// Temporal.<Type>.prototype.toLocaleString for the seven date/time types. As with Duration's
// (hostDurationToLocaleString), ECMA-402 makes each a thin wrapper over %Intl.DateTimeFormat%: construct
// one from « locales, options » with the type's own CreateDateTimeFormat (required, defaults) pair and
// return FormatDateTime of the value.
//
// The pairs are the spec's, one per type; PlainYearMonth and PlainMonthDay pass plain (date, date), their
// field selection living in the formatter's per-type format slots (dtfKindFields):
//
//	Instant       (any,  all)   PlainTime      (time, time)   PlainYearMonth (date, date)
//	PlainDate     (date, date)  PlainDateTime  (any,  all)    PlainMonthDay  (date, date)
//	ZonedDateTime (any,  all)   + the instance's zone as toLocaleStringTimeZone
//
// Formatting goes through dtfHandleDateTimeValue, the same operation Intl.DateTimeFormat's format
// methods run on a Temporal argument. The toString fallback exists only for a realm built without Intl.
func (vm *VM) temporalToLocaleString(this value.Value, args []value.Value, required, defaults, method string) (value.Value, error) {
	obj, err := vm.ordinaryCreateFromConstructor(vm.dateTimeFormatCtor, vm.dateTimeFormatCtor)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.createDateTimeFormat(obj.Ref(), arg(args, 0), arg(args, 1), required, defaults, "", "Temporal."+method); err != nil {
		return value.Undefined, err
	}
	t, k, err := vm.dtfHandleDateTimeValue(obj.Ref(), this)
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(vm.dtfFormat(obj.Ref(), t, k))
}

func hostInstantToLocaleString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if _, err := vm.requireTemporal(this, value.TagTemporalInstant, "Instant.prototype.toLocaleString"); err != nil {
		return value.Undefined, err
	}
	if !vm.dateTimeFormatCtor.IsFunction() {
		return hostInstantToString(vm, this, nil)
	}
	return vm.temporalToLocaleString(this, args, "any", "all", "Instant.prototype.toLocaleString")
}

func hostPlainDateToLocaleString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if _, err := vm.requireTemporal(this, value.TagTemporalDate, "PlainDate.prototype.toLocaleString"); err != nil {
		return value.Undefined, err
	}
	if !vm.dateTimeFormatCtor.IsFunction() {
		return hostPlainDateToString(vm, this, nil)
	}
	return vm.temporalToLocaleString(this, args, "date", "date", "PlainDate.prototype.toLocaleString")
}

func hostPlainDateTimeToLocaleString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if _, err := vm.requireTemporal(this, value.TagTemporalDateTime, "PlainDateTime.prototype.toLocaleString"); err != nil {
		return value.Undefined, err
	}
	if !vm.dateTimeFormatCtor.IsFunction() {
		return hostPlainDateTimeToString(vm, this, nil)
	}
	return vm.temporalToLocaleString(this, args, "any", "all", "PlainDateTime.prototype.toLocaleString")
}

func hostPlainTimeToLocaleString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if _, err := vm.requireTemporal(this, value.TagTemporalTime, "PlainTime.prototype.toLocaleString"); err != nil {
		return value.Undefined, err
	}
	if !vm.dateTimeFormatCtor.IsFunction() {
		return hostPlainTimeToString(vm, this, nil)
	}
	return vm.temporalToLocaleString(this, args, "time", "time", "PlainTime.prototype.toLocaleString")
}

func hostYearMonthToLocaleString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if _, err := vm.requireTemporal(this, value.TagTemporalYearMonth, "PlainYearMonth.prototype.toLocaleString"); err != nil {
		return value.Undefined, err
	}
	if !vm.dateTimeFormatCtor.IsFunction() {
		return hostYearMonthToString(vm, this, nil)
	}
	return vm.temporalToLocaleString(this, args, "date", "date", "PlainYearMonth.prototype.toLocaleString")
}

func hostMonthDayToLocaleString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if _, err := vm.requireTemporal(this, value.TagTemporalMonthDay, "PlainMonthDay.prototype.toLocaleString"); err != nil {
		return value.Undefined, err
	}
	if !vm.dateTimeFormatCtor.IsFunction() {
		return hostMonthDayToString(vm, this, nil)
	}
	return vm.temporalToLocaleString(this, args, "date", "date", "PlainMonthDay.prototype.toLocaleString")
}

// hostZDTToLocaleString cannot share temporalToLocaleString's tail: HandleDateTimeValue refuses a
// ZonedDateTime, so its wrapper hands the instance's own zone to CreateDateTimeFormat (which then
// refuses any timeZone option) and formats the exact instant like an Instant.
func hostZDTToLocaleString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, err := vm.requireTemporal(this, value.TagTemporalZonedDateTime, "ZonedDateTime.prototype.toLocaleString")
	if err != nil {
		return value.Undefined, err
	}
	if !vm.dateTimeFormatCtor.IsFunction() {
		return hostZDTToString(vm, this, nil)
	}
	// The instance zone is canonicalized first (Asia/Calcutta → Asia/Kolkata): the observable contract
	// is that two ZonedDateTimes naming the same zone format identically.
	tz := vm.zdtTimeZone(cell)
	if canon, ok := canonicalTimeZone(tz); ok {
		tz = canon
	}
	obj, err := vm.ordinaryCreateFromConstructor(vm.dateTimeFormatCtor, vm.dateTimeFormatCtor)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.createDateTimeFormat(obj.Ref(), arg(args, 0), arg(args, 1), "any", "all", tz, "Temporal.ZonedDateTime.prototype.toLocaleString"); err != nil {
		return value.Undefined, err
	}
	// Temporal.ZonedDateTime.prototype.toLocaleString step 6: the calendar check the plain types get
	// from HandleDateTimeTemporal* — iso8601 or the formatter's own, else RangeError.
	if err := vm.dtfRequireCalendar(obj.Ref(), vm.zdtCal(cell)); err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(vm.dtfFormat(obj.Ref(), epochNsToMsFloat(vm.zdtEpochNs(cell)), dtfKindInstant))
}
