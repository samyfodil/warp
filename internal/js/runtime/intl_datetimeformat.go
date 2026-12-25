package runtime

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/samyfodil/warp/internal/value"
)

// Intl.DateTimeFormat (ECMA-402): constructor, option resolution, resolvedOptions, supportedLocalesOf.
// Exact CLDR per-locale patterns are only partly modelled (intl_dtf_pattern.go).

const (
	dtfLocale     = "\x00dtf.locale"
	dtfCalendar   = "\x00dtf.calendar"
	dtfNumbering  = "\x00dtf.numberingSystem"
	dtfTimeZone   = "\x00dtf.timeZone"
	dtfHourCycle  = "\x00dtf.hourCycle"
	dtfHour12     = "\x00dtf.hour12" // "true"/"false" when hour present, else absent
	dtfWeekday    = "\x00dtf.weekday"
	dtfEra        = "\x00dtf.era"
	dtfYear       = "\x00dtf.year"
	dtfMonth      = "\x00dtf.month"
	dtfDay        = "\x00dtf.day"
	dtfDayPeriod  = "\x00dtf.dayPeriod"
	dtfHour       = "\x00dtf.hour"
	dtfMinute     = "\x00dtf.minute"
	dtfSecond     = "\x00dtf.second"
	dtfFracSecond = "\x00dtf.fractionalSecondDigits"
	dtfTZName     = "\x00dtf.timeZoneName"
	dtfDateStyle  = "\x00dtf.dateStyle"
	dtfTimeStyle  = "\x00dtf.timeStyle"
	dtfBound      = "\x00dtf.boundFormat"
	dtfBrand      = "\x00dtf.brand"
	// dtfGiven records which format components the CALLER gave (comma-joined option names), as opposed
	// to the ones `defaults` filled in: the per-Temporal-type formats select from the USER's components
	// (inherit *relevant*) and re-apply their own type defaults.
	dtfGiven = "\x00dtf.givenComponents"
	// dtfTLSZone marks a formatter created BY Temporal.ZonedDateTime.prototype.toLocaleString; its
	// [[TemporalInstantFormat]] uses defaults *zoned-date-time* (the implicit timeZoneName "short").
	dtfTLSZone = "\x00dtf.toLocaleStringTimeZone"
)

// dtfComponent describes one enum date/time component option, read in spec order.
type dtfComponent struct {
	opt, slot string
	allowed   []string
}

var dtfEnumComponents = []dtfComponent{
	{"weekday", dtfWeekday, []string{"narrow", "short", "long"}},
	{"era", dtfEra, []string{"narrow", "short", "long"}},
	{"year", dtfYear, []string{"2-digit", "numeric"}},
	{"month", dtfMonth, []string{"2-digit", "numeric", "narrow", "short", "long"}},
	{"day", dtfDay, []string{"2-digit", "numeric"}},
	{"dayPeriod", dtfDayPeriod, []string{"narrow", "short", "long"}},
	{"hour", dtfHour, []string{"2-digit", "numeric"}},
	{"minute", dtfMinute, []string{"2-digit", "numeric"}},
	{"second", dtfSecond, []string{"2-digit", "numeric"}},
}

func (vm *VM) installDateTimeFormat(intlObj value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.dateTimeFormatProto = proto.Ref()
	fn, err := vm.DefineHostFunc(hostDTFCtor)
	if err != nil {
		return err
	}
	vm.dateTimeFormatCtor = fn
	if err := vm.setFuncName(fn.Ref(), "DateTimeFormat"); err != nil {
		return err
	}
	if err := vm.setFuncLength(fn.Ref(), 0); err != nil {
		return err
	}
	protoKey, err := vm.internPropKey("prototype")
	if err != nil {
		return err
	}
	if err := vm.defineOwnProp(fn.Ref(), protoKey, proto, 0); err != nil {
		return err
	}
	if err := vm.setProtoCtor(proto, fn); err != nil {
		return err
	}
	if err := vm.setToStringTag(proto.Ref(), "Intl.DateTimeFormat"); err != nil {
		return err
	}
	if err := vm.defineMethods(fn, map[string]HostFunc{"supportedLocalesOf": intlSupportedLocalesOf(intlAvailCalendar, "Intl.DateTimeFormat.supportedLocalesOf")}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(fn.Ref(), map[string]int{"supportedLocalesOf": 1}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"formatToParts":      hostDTFFormatToParts,
		"formatRange":        hostDTFFormatRange,
		"formatRangeToParts": hostDTFFormatRangeToParts,
		"resolvedOptions":    hostDTFResolvedOptions,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"formatToParts": 1, "formatRange": 2, "formatRangeToParts": 2, "resolvedOptions": 0}); err != nil {
		return err
	}
	if err := vm.installGetter(proto.Ref(), "format", hostDTFFormatGetter); err != nil {
		return err
	}
	return vm.setHidden(intlObj, "DateTimeFormat", fn)
}

func (vm *VM) thisDTF(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if _, ok := vm.getSlot(this.Ref(), dtfBrand); ok {
			return this.Ref(), nil
		}
	}
	return 0, vm.incompatibleReceiver(method, this)
}

// thisDTFUnwrapped is UnwrapDateTimeFormat followed by RequireInternalSlot — the receiver handling of
// the format getter and resolvedOptions ONLY; formatToParts and the range methods must not unwrap.
func (vm *VM) thisDTFUnwrapped(this value.Value, method string) (value.Value, uint32, error) {
	o, err := vm.unwrapIntlLegacy(this, vm.dateTimeFormatCtor, dtfBrand)
	if err != nil {
		return value.Undefined, 0, err
	}
	if this.IsObjectLike() { // V8's UnwrapDateTimeFormat refuses an object
		method = "UnwrapDateTimeFormat"
	}
	ref, err := vm.thisDTF(o, method)
	return o, ref, err
}

// ── constructor ──────────────────────────────────────────────────────────────────────

func hostDTFCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	nt := vm.hostNewTarget
	if !nt.IsFunction() { // legacy: callable without `new` — newTarget is the active function object
		nt = vm.dateTimeFormatCtor
	}
	obj, err := vm.ordinaryCreateFromConstructor(nt, vm.dateTimeFormatCtor)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.initDateTimeFormat(obj.Ref(), arg(args, 0), arg(args, 1)); err != nil {
		return value.Undefined, err
	}
	return vm.chainIntlLegacy(obj, this, vm.dateTimeFormatCtor)
}

// initDateTimeFormat is CreateDateTimeFormat(…, required, defaults) with the arguments
// Intl.DateTimeFormat itself passes: "any" / "date".
func (vm *VM) initDateTimeFormat(objRef uint32, localesArg, optionsArg value.Value) error {
	return vm.createDateTimeFormat(objRef, localesArg, optionsArg, "any", "date", "", "Intl.DateTimeFormat")
}

// createDateTimeFormat is CreateDateTimeFormat. `required` names which format components count as
// "the caller already said what to show" and `defaults` which ones are filled in otherwise. The
// Temporal-only values (year-month, month-day, zoned-date-time) live in dtfKindFields.
// toLocaleStringTimeZone is present ONLY for Temporal.ZonedDateTime.prototype.toLocaleString: the
// instance's zone becomes the formatter's, and any timeZone option is a TypeError. method names
// the caller in a TypeError.
func (vm *VM) createDateTimeFormat(objRef uint32, localesArg, optionsArg value.Value, required, defaults, toLocaleStringTimeZone, method string) error {
	requested, err := vm.canonicalizeLocaleList(localesArg)
	if err != nil {
		return err
	}
	optsRef, err := vm.coerceOptionsToObject(optionsArg, method)
	if err != nil {
		return err
	}
	put := func(slot, s string) error {
		if s == "" {
			return nil
		}
		sv, e := vm.AllocString(s)
		if e != nil {
			return e
		}
		return vm.setSlot(objRef, slot, sv)
	}

	if _, _, err := vm.getEnumOption(optsRef, "localeMatcher", []string{"lookup", "best fit"}, "best fit"); err != nil {
		return err
	}
	calendar, calSet, err := vm.nfGetStringOption(optsRef, "calendar")
	if err != nil {
		return err
	}
	if calSet && !isUnicodeType(calendar) {
		return vm.throwRange("invalid calendar: " + calendar)
	}
	numbering, numSet, err := vm.nfGetStringOption(optsRef, "numberingSystem")
	if err != nil {
		return err
	}
	if numSet && !isUnicodeType(numbering) {
		return vm.throwRange("invalid numberingSystem: " + numbering)
	}
	// hour12 (boolean, presence matters) then hourCycle.
	hour12v, err := vm.getMember(optsRef, "hour12")
	if err != nil {
		return err
	}
	hour12Set := hour12v != value.Undefined
	hour12 := hour12Set && vm.toBoolean(hour12v)
	hourCycle, hcSet, err := vm.getEnumOption(optsRef, "hourCycle", []string{"h11", "h12", "h23", "h24"}, "")
	if err != nil {
		return err
	}
	tz, tzSet, err := vm.nfGetStringOption(optsRef, "timeZone")
	if err != nil {
		return err
	}
	// CreateDateTimeFormat step 29: an absent timeZone means SystemTimeZoneIdentifier(), the same host
	// zone Date's local get*/set* read.
	timeZone := vm.systemTimeZoneId()
	if tzSet {
		// The TypeError comes BEFORE validating the option's value.
		if toLocaleStringTimeZone != "" {
			return vm.throwType("timeZone option is not allowed when formatting a Temporal.ZonedDateTime")
		}
		canon, ok := canonicalTimeZone(tz)
		if !ok {
			return vm.throwRange("invalid time zone: " + tz)
		}
		timeZone = canon
	} else if toLocaleStringTimeZone != "" {
		timeZone = toLocaleStringTimeZone
	}
	if toLocaleStringTimeZone != "" {
		if err := vm.setSlot(objRef, dtfTLSZone, value.True); err != nil {
			return err
		}
	}

	// enum components, in order. hasExplicit is "was ANY format component given" (forbids
	// dateStyle/timeStyle); needDefaults asks only about the components `required` names (era and
	// timeZoneName do not say what date or time to show).
	hasExplicit := false
	given := map[string]bool{}
	for _, c := range dtfEnumComponents {
		v, set, err := vm.getEnumOption(optsRef, c.opt, c.allowed, "")
		if err != nil {
			return err
		}
		if set {
			hasExplicit, given[c.opt] = true, true
			if err := put(c.slot, v); err != nil {
				return err
			}
		}
	}
	// fractionalSecondDigits (number 1..3)
	if fsd, set, err := vm.getNumberOption(optsRef, "fractionalSecondDigits", 1, 3, 0); err != nil {
		return err
	} else if set {
		hasExplicit, given["fractionalSecondDigits"] = true, true
		if err := vm.setSlot(objRef, dtfFracSecond, value.Number(fsd)); err != nil {
			return err
		}
	}
	tzName, tzNameSet, err := vm.getEnumOption(optsRef, "timeZoneName",
		[]string{"short", "long", "shortOffset", "longOffset", "shortGeneric", "longGeneric"}, "")
	if err != nil {
		return err
	}
	if tzNameSet {
		hasExplicit = true
	}
	if _, _, err := vm.getEnumOption(optsRef, "formatMatcher", []string{"basic", "best fit"}, "best fit"); err != nil {
		return err
	}
	dateStyle, dsSet, err := vm.getEnumOption(optsRef, "dateStyle", []string{"full", "long", "medium", "short"}, "")
	if err != nil {
		return err
	}
	timeStyle, tsSet, err := vm.getEnumOption(optsRef, "timeStyle", []string{"full", "long", "medium", "short"}, "")
	if err != nil {
		return err
	}
	needDefaults := true
	if required == "date" || required == "any" {
		for _, p := range []string{"weekday", "year", "month", "day"} {
			if given[p] {
				needDefaults = false
			}
		}
	}
	if required == "time" || required == "any" {
		for _, p := range []string{"dayPeriod", "hour", "minute", "second", "fractionalSecondDigits"} {
			if given[p] {
				needDefaults = false
			}
		}
	}
	if dsSet || tsSet {
		if hasExplicit {
			return vm.throwType("dateStyle/timeStyle cannot be combined with explicit date-time component options")
		}
		if required == "date" && tsSet {
			return vm.throwType("timeStyle is not allowed here")
		}
		if required == "time" && dsSet {
			return vm.throwType("dateStyle is not allowed here")
		}
		needDefaults = false
	}

	// brand + base resolved fields
	if err := vm.setSlot(objRef, dtfBrand, value.True); err != nil {
		return err
	}
	// Record the user-given components (Table-16 order) for the per-Temporal-type format selection.
	givenList := ""
	for _, name := range []string{"weekday", "era", "year", "month", "day", "dayPeriod", "hour",
		"minute", "second", "fractionalSecondDigits"} {
		if given[name] {
			if givenList != "" {
				givenList += ","
			}
			givenList += name
		}
	}
	if givenList != "" {
		if err := put(dtfGiven, givenList); err != nil {
			return err
		}
	}
	// ResolveLocale over [[RelevantExtensionKeys]] = « "ca", "hc", "nu" ». An explicit hour12 sets the
	// hc option to NULL (step 15), a member of the hc locale data, so it overrides an -u-hc- extension
	// and drops it from the resolved locale.
	hcOpt := hourCycle
	if hour12Set {
		hcOpt, hcSet = dtfHourCycleNull, true
	}
	nuDflt := vm.localeDefaultNu(requested, intlAvailCalendar)
	matched, _ := vm.intlLookupMatcher(requested, intlAvailCalendar)
	locale, resolved := vm.resolveLocaleKeys(requested, intlAvailCalendar, []intlExtKey{
		{key: "ca", dflt: cldrCalendarsOf(matched)[0], opt: canonicalizeCalendar(calendar), optSet: calSet, supports: isAvailableCalendar},
		{key: "hc", dflt: dtfHourCycleNull, opt: hcOpt, optSet: hcSet, supports: isDTFHourCycle},
		{key: "nu", dflt: nuDflt, opt: strings.ToLower(numbering), optSet: numSet, supports: isSupportedNumberingSystem},
	})
	if err := put(dtfLocale, locale); err != nil {
		return err
	}
	if err := put(dtfCalendar, dtfResolvedCalendar(resolved["ca"])); err != nil {
		return err
	}
	if err := put(dtfNumbering, resolved["nu"]); err != nil {
		return err
	}
	hourCycle, hcSet = resolved["hc"], resolved["hc"] != dtfHourCycleNull
	if err := put(dtfTimeZone, timeZone); err != nil {
		return err
	}
	if err := put(dtfTZName, tzName); err != nil {
		return err
	}

	if dsSet || tsSet {
		if err := put(dtfDateStyle, dateStyle); err != nil {
			return err
		}
		if err := put(dtfTimeStyle, timeStyle); err != nil {
			return err
		}
		// Resolved unconditionally, as on the component path below.
		return vm.resolveDTFHourCycle(objRef, hcSet, hourCycle, hour12Set, hour12)
	}

	// Nothing the caller asked for said what to show, so `defaults` fills it in.
	if needDefaults {
		var slots []string
		if defaults == "date" || defaults == "all" {
			slots = append(slots, dtfYear, dtfMonth, dtfDay)
		}
		if defaults == "time" || defaults == "all" {
			slots = append(slots, dtfHour, dtfMinute, dtfSecond)
		}
		for _, slot := range slots {
			if err := put(slot, "numeric"); err != nil {
				return err
			}
		}
	}
	// The hour cycle is resolved UNCONDITIONALLY: the per-Temporal-type formats can have an hour even
	// when the main format has none. resolvedOptions reports it only when the main format has one.
	return vm.resolveDTFHourCycle(objRef, hcSet, hourCycle, hour12Set, hour12)
}

// dtfHourCycleNull is the "null" member of the hc locale data (ECMA-402 [[LocaleData]].[[hc]] =
// « null, "h11", "h12", "h23", "h24" »), represented by the empty string.
const dtfHourCycleNull = ""

func isDTFHourCycle(v string) bool {
	return v == dtfHourCycleNull || v == "h11" || v == "h12" || v == "h23" || v == "h24"
}

// resolveDTFHourCycle stores the resolved hourCycle + hour12 (CreateDateTimeFormat steps 24-27):
// hour12 selects the LOCALE's 12- or 24-hour cycle (ja answers {hour12: true} with h11), otherwise the
// ResolveLocale result, and a null result falls back to the locale default (CLDR timeData by region,
// dtfLocaleHourCycles, emitted by gen/cldrdates).
func (vm *VM) resolveDTFHourCycle(objRef uint32, hcSet bool, hourCycle string, hour12Set, hour12 bool) error {
	dflt, twelve, twentyFour := dtfLocaleHourCycles(vm.slotStr(objRef, dtfLocale, ""))
	hc := dflt
	if hcSet {
		hc = hourCycle
	}
	if hour12Set {
		if hour12 {
			hc = twelve
		} else {
			hc = twentyFour
		}
	}
	if err := vm.setSlot(objRef, dtfHourCycle, mustStr(vm, hc)); err != nil {
		return err
	}
	h12 := hc == "h11" || hc == "h12"
	return vm.setSlot(objRef, dtfHour12, value.Bool(h12))
}

func mustStr(vm *VM, s string) value.Value {
	v, _ := vm.AllocString(s)
	return v
}

// ── resolvedOptions ──────────────────────────────────────────────────────────────────

func hostDTFResolvedOptions(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	_, ref, err := vm.thisDTFUnwrapped(this, "Intl.DateTimeFormat.prototype.resolvedOptions")
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	da := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
	set := func(name string, v value.Value) error {
		k, e := vm.internPropKey(name)
		if e != nil {
			return e
		}
		return vm.defineOwnProp(out.Ref(), k, v, da)
	}
	copySlot := func(name, slot string) error {
		if v, ok := vm.getSlot(ref, slot); ok {
			return set(name, v)
		}
		return nil
	}
	// locale, calendar, numberingSystem, timeZone (always present)
	for _, p := range [][2]string{{"locale", dtfLocale}, {"calendar", dtfCalendar}, {"numberingSystem", dtfNumbering}, {"timeZone", dtfTimeZone}} {
		if err := copySlot(p[0], p[1]); err != nil {
			return value.Undefined, err
		}
	}
	// hourCycle, hour12 — only when the MAIN format shows an hour (an hour component or a time style).
	_, hasHour := vm.getSlot(ref, dtfHour)
	if _, hasTS := vm.getSlot(ref, dtfTimeStyle); hasHour || hasTS {
		if err := copySlot("hourCycle", dtfHourCycle); err != nil {
			return value.Undefined, err
		}
		if err := copySlot("hour12", dtfHour12); err != nil {
			return value.Undefined, err
		}
	}
	// the component fields, in spec order
	for _, p := range [][2]string{
		{"weekday", dtfWeekday}, {"era", dtfEra}, {"year", dtfYear}, {"month", dtfMonth}, {"day", dtfDay},
		{"dayPeriod", dtfDayPeriod}, {"hour", dtfHour}, {"minute", dtfMinute}, {"second", dtfSecond},
		{"fractionalSecondDigits", dtfFracSecond}, {"timeZoneName", dtfTZName},
		{"dateStyle", dtfDateStyle}, {"timeStyle", dtfTimeStyle},
	} {
		if err := copySlot(p[0], p[1]); err != nil {
			return value.Undefined, err
		}
	}
	return out, nil
}

// ── format ───────────────────────────────────────────────────────────────────────────

func hostDTFFormatGetter(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	dtfObj, ref, err := vm.thisDTFUnwrapped(this, "get Intl.DateTimeFormat.prototype.format")
	if err != nil {
		return value.Undefined, err
	}
	if bf, ok := vm.getSlot(ref, dtfBound); ok {
		return bf, nil
	}
	// The bound format function (11.3.3.1): an anonymous length-1 built-in bound over the realm's shared
	// hostDTFBoundFormat (boundhost.go). No brand slot: it is not a DateTimeFormat.
	bound, err := vm.newBoundHost(bhDateTimeFormatFormat, 1, dtfObj)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.setSlot(ref, dtfBound, bound); err != nil {
		return value.Undefined, err
	}
	return bound, nil
}

// hostDTFBoundFormat is the bound format function's body. Bound argument: the DateTimeFormat; the
// caller's date follows it.
func hostDTFBoundFormat(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	dtf := arg(args, 0).Ref()
	t, k, err := vm.dtfHandleDateTimeValue(dtf, arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(vm.dtfFormat(dtf, t, k))
}

// dtfTimeValue resolves a format/formatToParts argument to a time value (ms): undefined → now, else
// ToNumber + TimeClip (non-finite → RangeError).
func (vm *VM) dtfTimeValue(v value.Value) (float64, error) {
	if v == value.Undefined {
		return hostNow(), nil
	}
	t, err := vm.toNumberErr(v)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(t) || math.IsInf(t, 0) || math.Abs(t) > 8.64e15 {
		return 0, vm.throwRange("invalid time value")
	}
	return t, nil
}

func hostDTFFormatToParts(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisDTF(this, "Intl.DateTimeFormat.prototype.formatToParts")
	if err != nil {
		return value.Undefined, err
	}
	t, k, err := vm.dtfHandleDateTimeValue(ref, arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.dtfPartsArray(vm.dtfPartition(ref, t, k), nil)
}

// dtfPartsArray materializes a part list as the array of { type, value [, source ] } objects
// FormatDateTimeToParts / FormatDateTimeRangeToParts return. sources is either nil (no source
// property — the non-range methods) or aligned with parts.
func (vm *VM) dtfPartsArray(parts []dtfPart, sources []string) (value.Value, error) {
	da := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
	vals := make([]value.Value, 0, len(parts))
	for i, p := range parts {
		obj, err := vm.newObject()
		if err != nil {
			return value.Undefined, err
		}
		fields := [][2]string{{"type", p.typ}, {"value", p.val}}
		if sources != nil {
			fields = append(fields, [2]string{"source", sources[i]})
		}
		for _, f := range fields {
			k, e := vm.internPropKey(f[0])
			if e != nil {
				return value.Undefined, e
			}
			sv, e := vm.AllocString(f[1])
			if e != nil {
				return value.Undefined, e
			}
			if err := vm.defineOwnProp(obj.Ref(), k, sv, da); err != nil {
				return value.Undefined, err
			}
		}
		vals = append(vals, obj)
	}
	return vm.arrayFromValues(vals)
}

func hostDTFFormatRange(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisDTF(this, "Intl.DateTimeFormat.prototype.formatRange")
	if err != nil {
		return value.Undefined, err
	}
	a := arg(args, 0)
	b := arg(args, 1)
	if a == value.Undefined || b == value.Undefined {
		return value.Undefined, vm.throwType("formatRange requires two defined arguments")
	}
	ta, tb, k, err := vm.dtfRangeValues(ref, a, b)
	if err != nil {
		return value.Undefined, err
	}
	parts, _ := vm.dtfPartitionRange(ref, ta, tb, k)
	var sb strings.Builder
	for _, p := range parts {
		sb.WriteString(p.val)
	}
	return vm.AllocString(sb.String())
}

func hostDTFFormatRangeToParts(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisDTF(this, "Intl.DateTimeFormat.prototype.formatRangeToParts")
	if err != nil {
		return value.Undefined, err
	}
	a := arg(args, 0)
	b := arg(args, 1)
	if a == value.Undefined || b == value.Undefined {
		return value.Undefined, vm.throwType("formatRangeToParts requires two defined arguments")
	}
	ta, tb, k, err := vm.dtfRangeValues(ref, a, b)
	if err != nil {
		return value.Undefined, err
	}
	parts, sources := vm.dtfPartitionRange(ref, ta, tb, k)
	return vm.dtfPartsArray(parts, sources)
}

func dtfSameSources(n int, s string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = s
	}
	return out
}

// dtfPart is one Record { [[Type]], [[Value]] } of PartitionDateTimePattern's output list.
type dtfPart struct{ typ, val string }

// dtfFormat is FormatDateTime: the concatenation of PartitionDateTimePattern's part values.
func (vm *VM) dtfFormat(ref uint32, ms float64, kind dtfFormatKind) string {
	var b strings.Builder
	for _, p := range vm.dtfPartition(ref, ms, kind) {
		b.WriteString(p.val)
	}
	return b.String()
}

// dtfPartition is PartitionDateTimePattern: select the pattern the resolved options and kind imply
// (intl_dtf_pattern.go — CLDR skeleton matching for components, the style patterns for
// dateStyle/timeStyle) and render it against the moment, read in the formatter's calendar.
//
// kind selects the per-type format record (dtfKindFields): only that type's fields render.
// kind.isPlain() is [[IsPlain]]: a plain Temporal object's fields were read AS IF UTC
// (GetUTCEpochNanoseconds), so they are read back the same way, not shifted through the zone.
func (vm *VM) dtfPartition(ref uint32, ms float64, kind dtfFormatKind) []dtfPart {
	loc := time.UTC
	if !kind.isPlain() {
		if l, err := dtfLoadZone(vm.slotStr(ref, dtfTimeZone, "UTC")); err == nil {
			loc = l
		}
	}
	locale := vm.slotStr(ref, dtfLocale, "und")
	calID := vm.slotStr(ref, dtfCalendar, "gregory")
	data := dtfCalendarView(locale, calID)
	f := dtfComputeFields(time.UnixMilli(int64(ms)).In(loc), calID)
	pat, ovr := vm.dtfPattern(ref, kind)
	return vm.dtfFinishParts(ref, vm.dtfRenderPattern(pat, data, calID, f, ref, ovr))
}

// dtfFinishParts is what every formatted part goes through last: V8's ReplaceUnicodeSpaces, which
// turns the U+202F CLDR puts before a day period back into a space.
func (vm *VM) dtfFinishParts(ref uint32, parts []dtfPart) []dtfPart {
	for i := range parts {
		parts[i].val = strings.ReplaceAll(parts[i].val, " ", " ")
	}
	return parts
}

// dtfPattern is the pattern the formatter renders a value of kind with — the style pattern under
// dateStyle/timeStyle, else the skeleton V8 builds from the components through the locale's pattern
// generator — and the numbering overrides of the SimpleDateFormat V8 formats it with.
func (vm *VM) dtfPattern(ref uint32, kind dtfFormatKind) (string, dtfNumOverride) {
	locale := vm.slotStr(ref, dtfLocale, "und")
	calID := vm.slotStr(ref, dtfCalendar, "gregory")
	hc := vm.slotStr(ref, dtfHourCycle, "h23")
	_, ds := vm.getSlot(ref, dtfDateStyle)
	_, ts := vm.getSlot(ref, dtfTimeStyle)
	if ds || ts {
		pat, dateOvr, timeOvr := vm.dtfStylePattern(locale, calID, ref, kind, hc)
		return pat, dtfOverrides(locale, calID, pat, dateOvr, timeOvr)
	}
	fields := vm.dtfKindFields(ref, kind)
	digits := 0
	if _, ok := fields[dtfFracSecond]; ok {
		if fv, ok := vm.getSlot(ref, dtfFracSecond); ok {
			digits = int(fv.Number())
		}
	}
	pat := dtfSkeletonPattern(locale, calID, dtfRequestSkeleton(fields, hc, digits), hc, vm.dtfDecimal(ref, locale))
	return pat, dtfOverrides(locale, calID, pat, "", "")
}

// dtfDecimal is the decimal separator fractional seconds follow the seconds with: the pattern
// generator's, DecimalFormatSymbols' for the locale in the formatter's numbering system
// (en-u-nu-arab writes "٫").
func (vm *VM) dtfDecimal(ref uint32, locale string) string {
	if sep := nfLocaleView(locale, vm.slotStr(ref, dtfNumbering, "latn")).symbols().decimal; sep != "" {
		return sep
	}
	return "."
}

// dtfStylePattern is V8's DateTimeStylePattern with the per-kind AdjustDateTimeStyleFormat: the
// locale's dateFormats/timeFormats patterns for the requested styles, restricted to the kind's
// fields, glued as ICU's createDateTimeInstance glues them (the "at" form for a full or long date),
// and regenerated from its skeleton when its hour cycle is not the resolved one. It also returns
// the date and time numbering overrides of those patterns, which only the formatter ICU built from
// the styles carries: one regenerated for the hour cycle, or for a plain Temporal kind, has none.
func (vm *VM) dtfStylePattern(locale, calID string, ref uint32, kind dtfFormatKind, hc string) (pat, dateOvr, timeOvr string) {
	data := dtfCalendarView(locale, calID)
	styleIdx := func(s string) int {
		switch s {
		case "full":
			return 0
		case "long":
			return 1
		case "medium":
			return 2
		}
		return 3
	}
	ds := vm.slotStr(ref, dtfDateStyle, "")
	ts := vm.slotStr(ref, dtfTimeStyle, "")
	var datePat, timePat string
	if ds != "" && kind.styleHasDate() {
		datePat, dateOvr = data.dateFmt[styleIdx(ds)], data.dateOvr[styleIdx(ds)]
		switch kind {
		case dtfKindPlainYearMonth:
			datePat = dtfFilterPattern(datePat, func(c byte) bool { return c == 'G' || c == 'y' || c == 'M' })
		case dtfKindPlainMonthDay:
			datePat = dtfFilterPattern(datePat, func(c byte) bool { return c == 'M' || c == 'd' })
		}
	}
	if ts != "" && kind.styleHasTime() {
		timePat, timeOvr = data.timeFmt[styleIdx(ts)], data.timeOvr[styleIdx(ts)]
		if kind.isPlain() { // a wall-clock type shows no zone name
			timePat = dtfFilterPattern(timePat, func(c byte) bool { return c != 'z' && c != 'v' && c != 'O' && c != 'Z' })
		}
	}
	if kind.isPlain() {
		dateOvr, timeOvr = "", ""
	}
	switch {
	case timePat == "":
		return datePat, dateOvr, ""
	case datePat == "":
		pat, dateOvr = timePat, ""
	default:
		pat = dtpgFormat(data.dateTimeGlue(styleIdx(ds)), timePat, datePat)
	}
	if dtpgPatternHourCycle(pat) != hc {
		return dtfStyleHourCycle(locale, calID, pat, hc), "", ""
	}
	return pat, dateOvr, timeOvr
}

// dtfCycleHour maps a 0-23 wall hour into an hour cycle's range: h23 0-23, h24 1-24, h12 1-12,
// h11 0-11.
func dtfCycleHour(h int, hc string) int {
	switch hc {
	case "h11":
		return h % 12
	case "h12":
		if r := h % 12; r != 0 {
			return r
		}
		return 12
	case "h24":
		if h == 0 {
			return 24
		}
		return h
	}
	return h // h23
}

// dtfLoadZone resolves the formatter's [[TimeZone]] to a Go location. An offset time zone ("+03:01",
// canonical form from canonicalTimeZone) has no IANA entry, so it becomes a fixed zone directly.
func dtfLoadZone(id string) (*time.Location, error) {
	if offsetZoneRe.MatchString(id) {
		ns := parseOffsetNs(id)
		return time.FixedZone(id, int(ns/1_000_000_000)), nil
	}
	return loadLocation(id)
}

// canonicalizeCalendar is CanonicalizeUValue("ca", …): lowercase, then the CLDR type aliases.
func canonicalizeCalendar(cal string) string {
	cal = strings.ToLower(cal)
	switch cal {
	case "islamicc":
		return "islamic-civil"
	case "ethiopic-amete-alem":
		return "ethioaa"
	case "gregorian":
		return "gregory"
	}
	return cal
}

// isAvailableCalendar is the "ca" keyLocaleData membership test. The two DEPRECATED calendar types are
// members (mapped to a fallback by dtfResolvedCalendar) but not in AvailableCalendars(); an unknown
// calendar type is unsupported and the locale default applies.
func isAvailableCalendar(cal string) bool {
	return contains(intlCalendars, cal) || cal == "islamic" || cal == "islamic-rgsa"
}

// dtfResolvedCalendar is CreateDateTimeFormat step 9: "islamic" and "islamic-rgsa" are deprecated and
// replaced by islamic-civil, the closest available Hijri variant.
func dtfResolvedCalendar(cal string) string {
	if cal == "islamic" || cal == "islamic-rgsa" {
		return "islamic-civil"
	}
	return cal
}

func twoDigitStr(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}
