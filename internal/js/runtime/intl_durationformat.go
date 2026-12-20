package runtime

import (
	"math/big"
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

// Intl.DurationFormat (ECMA-402). PartitionDurationFormatPattern is written literally: every unit is
// rendered by an %Intl.NumberFormat% built from the spec's nfOpts, and the strings are assembled by
// %Intl.ListFormat% with type "unit"; no CLDR pattern data lives here. The duration argument goes
// through Temporal's ToTemporalDuration.

const (
	dfLocale    = "\x00df.locale"
	dfNumbering = "\x00df.numberingSystem"
	dfStyle     = "\x00df.style"
	dfFrac      = "\x00df.fractionalDigits"
	dfBrand     = "\x00df.brand"
)

// dfUnitRow is one row of the Duration Format Units table: the option name, the singular form
// %Intl.NumberFormat% wants, the accepted style values, and the style the "digital" base style uses.
type dfUnitRow struct {
	name     string
	singular string
	values   []string
	digital  string
}

var (
	dfDateStyles   = []string{"long", "short", "narrow"}
	dfTimeStyles   = []string{"long", "short", "narrow", "numeric", "2-digit"}
	dfSubSecStyles = []string{"long", "short", "narrow", "numeric"}
)

var dfUnitTable = [10]dfUnitRow{
	{"years", "year", dfDateStyles, "short"},
	{"months", "month", dfDateStyles, "short"},
	{"weeks", "week", dfDateStyles, "short"},
	{"days", "day", dfDateStyles, "short"},
	{"hours", "hour", dfTimeStyles, "numeric"},
	{"minutes", "minute", dfTimeStyles, "numeric"},
	{"seconds", "second", dfTimeStyles, "numeric"},
	{"milliseconds", "millisecond", dfSubSecStyles, "numeric"},
	{"microseconds", "microsecond", dfSubSecStyles, "numeric"},
	{"nanoseconds", "nanosecond", dfSubSecStyles, "numeric"},
}

// dfTimeSeparator is the locale's numeric time separator; ":" everywhere CLDR data reaches here.
const dfTimeSeparator = ":"

func dfStyleSlot(unit string) string   { return "\x00df.s." + unit }
func dfDisplaySlot(unit string) string { return "\x00df.d." + unit }

func (vm *VM) installDurationFormat(intlObj value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.durationFormatProto = proto.Ref()
	fn, err := vm.DefineHostFunc(hostDurationFormatCtor)
	if err != nil {
		return err
	}
	vm.durationFormatCtor = fn
	if err := vm.setFuncName(fn.Ref(), "DurationFormat"); err != nil {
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
	if err := vm.setToStringTag(proto.Ref(), "Intl.DurationFormat"); err != nil {
		return err
	}
	if err := vm.defineMethods(fn, map[string]HostFunc{"supportedLocalesOf": intlSupportedLocalesOf(intlAvailNumbers, "Intl.DurationFormat.supportedLocalesOf")}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(fn.Ref(), map[string]int{"supportedLocalesOf": 1}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"format":          hostDFFormat,
		"formatToParts":   hostDFFormatToParts,
		"resolvedOptions": hostDFResolvedOptions,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"format": 1, "formatToParts": 1, "resolvedOptions": 0}); err != nil {
		return err
	}
	return vm.setHidden(intlObj, "DurationFormat", fn)
}

func (vm *VM) thisDF(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if _, ok := vm.getSlot(this.Ref(), dfBrand); ok {
			return this.Ref(), nil
		}
	}
	return 0, vm.incompatibleReceiver(method, this)
}

// ── constructor ──────────────────────────────────────────────────────────────────────

func hostDurationFormatCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if !vm.hostNewTarget.IsFunction() { // DurationFormat is not legacy-callable — requires `new`
		return value.Undefined, vm.throwType("Constructor Intl.DurationFormat requires 'new'")
	}
	obj, err := vm.ordinaryCreateFromConstructor(vm.hostNewTarget, vm.durationFormatCtor)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.createDurationFormat(obj.Ref(), arg(args, 0), arg(args, 1)); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// createDurationFormat is InitializeDurationFormat, split from the constructor because
// Temporal.Duration.prototype.toLocaleString shares the SAME initialization (every option read,
// RangeError and the read ORDER).
func (vm *VM) createDurationFormat(ref uint32, locales, options value.Value) error {
	requested, err := vm.canonicalizeLocaleList(locales)
	if err != nil {
		return err
	}
	optsRef, err := vm.coerceOptions(options) // GetOptionsObject: a primitive other than undefined is a TypeError
	if err != nil {
		return err
	}
	// Read order (observable): localeMatcher, numberingSystem, style, then each unit with its
	// <unit>Display, then fractionalDigits.
	if _, _, err := vm.getEnumOption(optsRef, "localeMatcher", []string{"lookup", "best fit"}, "best fit"); err != nil {
		return err
	}
	nuOpt, nuSet, err := vm.nfGetStringOption(optsRef, "numberingSystem")
	if err != nil {
		return err
	}
	if nuSet {
		if !isUnicodeType(nuOpt) {
			return vm.throwRange("invalid numberingSystem: " + nuOpt)
		}
		nuOpt = strings.ToLower(nuOpt)
	}
	// [[RelevantExtensionKeys]] = « "nu" ».
	locale, resolved := vm.resolveLocaleKeys(requested, intlAvailNumbers, []intlExtKey{
		{key: "nu", dflt: vm.localeDefaultNu(requested, intlAvailNumbers), opt: nuOpt, optSet: nuSet, supports: isSupportedNumberingSystem},
	})
	style, _, err := vm.getEnumOption(optsRef, "style", []string{"long", "short", "narrow", "digital"}, "short")
	if err != nil {
		return err
	}
	put := func(key, s string) error {
		sv, e := vm.AllocString(s)
		if e != nil {
			return e
		}
		return vm.setSlot(ref, key, sv)
	}
	if err := put(dfLocale, locale); err != nil {
		return err
	}
	if err := put(dfNumbering, resolved["nu"]); err != nil {
		return err
	}
	if err := put(dfStyle, style); err != nil {
		return err
	}
	prevStyle := ""
	for i, row := range dfUnitTable {
		unitStyle, display, err := vm.getDurationUnitOptions(optsRef, row, style, prevStyle)
		if err != nil {
			return err
		}
		if err := put(dfStyleSlot(row.name), unitStyle); err != nil {
			return err
		}
		if err := put(dfDisplaySlot(row.name), display); err != nil {
			return err
		}
		if i >= 4 && i <= 8 { // hours … microseconds carry the style forward
			prevStyle = unitStyle
		}
	}
	frac, fracSet, err := vm.getNumberOptionRaw(optsRef, "fractionalDigits", 0, 9)
	if err != nil {
		return err
	}
	if fracSet {
		if err := vm.setSlot(ref, dfFrac, value.Number(frac)); err != nil {
			return err
		}
	}
	if err := vm.setSlot(ref, dfBrand, value.True); err != nil {
		return err
	}
	return nil
}

// getDurationUnitOptions is GetDurationUnitOptions: resolve one unit's style and display, defaulting
// from the base style, the digital table column, and the style the PRECEDING time unit resolved to.
// A numeric-like predecessor forces every following time unit numeric-like — mixing a word style in
// after one is a RangeError.
func (vm *VM) getDurationUnitOptions(optsRef uint32, row dfUnitRow, baseStyle, prevStyle string) (string, string, error) {
	unitStyle, set, err := vm.getEnumOption(optsRef, row.name, row.values, "")
	if err != nil {
		return "", "", err
	}
	displayDefault := "always"
	if !set {
		switch {
		case baseStyle == "digital":
			if row.name != "hours" && row.name != "minutes" && row.name != "seconds" {
				displayDefault = "auto"
			}
			unitStyle = row.digital
		case prevStyle == "numeric" || prevStyle == "2-digit":
			if row.name != "minutes" && row.name != "seconds" {
				displayDefault = "auto"
			}
			unitStyle = "numeric"
		default:
			displayDefault = "auto"
			unitStyle = baseStyle
		}
	}
	display, _, err := vm.getEnumOption(optsRef, row.name+"Display", []string{"auto", "always"}, displayDefault)
	if err != nil {
		return "", "", err
	}
	if prevStyle == "numeric" || prevStyle == "2-digit" {
		if unitStyle != "numeric" && unitStyle != "2-digit" {
			return "", "", vm.throwRange(row.name + " cannot use the " + unitStyle + " style after a numeric unit")
		}
		if row.name == "minutes" || row.name == "seconds" {
			unitStyle = "2-digit"
		}
	}
	return unitStyle, display, nil
}

// ── formatting ───────────────────────────────────────────────────────────────────────

// dfPart is one typed segment of a formatted duration. unit is the singular unit identifier for the
// segments a unit's number contributed, and empty for the separators the pattern itself adds.
type dfPart struct{ typ, val, unit string }

// dfNFOpts is the nfOpts bag PartitionDurationFormatPattern hands to %Intl.NumberFormat%.
type dfNFOpts struct {
	numberingSystem  string
	style            string // "unit" when the unit is spelled out
	unit             string
	unitDisplay      string
	signDisplay      string // "never" for every unit after the first displayed one
	minInt           int    // minimumIntegerDigits, for the "2-digit" style
	minFrac, maxFrac int
	fracSet          bool
	roundingMode     string
	noGrouping       bool
}

// dfNumberFormat builds the %Intl.NumberFormat% the spec constructs for one unit. It goes through the
// real InitializeNumberFormat over a null-prototype options object, so the resolved formatter is
// indistinguishable from one user code could build with the same options.
func (vm *VM) dfNumberFormat(locale string, o dfNFOpts) (uint32, error) {
	opts, err := vm.nullProtoObject()
	if err != nil {
		return 0, err
	}
	attrs := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
	put := func(name string, v value.Value) error {
		k, e := vm.internPropKey(name)
		if e != nil {
			return e
		}
		return vm.defineOwnProp(opts.Ref(), k, v, attrs)
	}
	putStr := func(name, s string) error {
		sv, e := vm.AllocString(s)
		if e != nil {
			return e
		}
		return put(name, sv)
	}
	for _, kv := range [][2]string{
		{"numberingSystem", o.numberingSystem}, {"style", o.style}, {"unit", o.unit},
		{"unitDisplay", o.unitDisplay}, {"signDisplay", o.signDisplay}, {"roundingMode", o.roundingMode},
	} {
		if kv[1] == "" {
			continue
		}
		if err := putStr(kv[0], kv[1]); err != nil {
			return 0, err
		}
	}
	if o.minInt != 0 {
		if err := put("minimumIntegerDigits", value.Number(float64(o.minInt))); err != nil {
			return 0, err
		}
	}
	if o.fracSet {
		if err := put("minimumFractionDigits", value.Number(float64(o.minFrac))); err != nil {
			return 0, err
		}
		if err := put("maximumFractionDigits", value.Number(float64(o.maxFrac))); err != nil {
			return 0, err
		}
	}
	if o.noGrouping {
		if err := put("useGrouping", value.False); err != nil {
			return 0, err
		}
	}
	nf, err := vm.newObject()
	if err != nil {
		return 0, err
	}
	lv, err := vm.AllocString(locale)
	if err != nil {
		return 0, err
	}
	if err := vm.initNumberFormat(nf.Ref(), lv, opts, "Intl.DurationFormat"); err != nil {
		return 0, err
	}
	return nf.Ref(), nil
}

// dfFractionalValue is the combined sub-second value: the amount of `unit` plus every smaller unit
// expressed as its fraction. exponent is 9 for seconds, 6 for milliseconds, 3 for microseconds. The
// sum is EXACT — the smaller units are scaled into an integer count of 10^-exponent and only then
// divided, so a duration whose float64 fields are individually unrepresentable as a sum still lands
// on the mathematically correct value.
func dfFractionalValue(f durFields, exponent int) (intlMV, bool) {
	switch exponent {
	case 9:
		if f.ms == 0 && f.us == 0 && f.ns == 0 {
			return mvFromFloat(f.seconds), f.seconds == 0
		}
	case 6:
		if f.us == 0 && f.ns == 0 {
			return mvFromFloat(f.ms), f.ms == 0
		}
	case 3:
		if f.ns == 0 {
			return mvFromFloat(f.us), f.us == 0
		}
	}
	total := new(big.Int)
	add := func(v float64, mult int64) {
		bi, _ := big.NewFloat(v).Int(nil) // every duration field is an integer-valued float64
		total.Add(total, bi.Mul(bi, big.NewInt(mult)))
	}
	add(f.ns, 1)
	if exponent >= 6 {
		add(f.ms, 1_000_000)
	}
	add(f.us, 1_000)
	if exponent == 9 {
		add(f.seconds, 1_000_000_000)
	}
	if total.Sign() == 0 {
		return mvFromRat(new(big.Rat)), true
	}
	den := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exponent)), nil)
	return mvFromRat(new(big.Rat).SetFrac(total, den)), false
}

// dfPartition is PartitionDurationFormatPattern. Each displayed unit becomes a NumberFormat rendering;
// consecutive numeric-like units are joined by the time separator into ONE list element, and the list
// elements are then assembled by ListFormat with type "unit".
func (vm *VM) dfPartition(ref uint32, f durFields) ([]dfPart, error) {
	locale := vm.slotStr(ref, dfLocale, vm.defaultLocale())
	numbering := vm.slotStr(ref, dfNumbering, "latn")
	fracDigits, fracSet := 0, false
	if v, ok := vm.getSlot(ref, dfFrac); ok {
		fracDigits, fracSet = int(v.Number()), true
	}
	negative := durationSign(f) < 0
	values := f.slice()

	var elements [][]dfPart
	needSeparator := false
	displayNegativeSign := true

	for i, row := range dfUnitTable {
		unitStyle := vm.slotStr(ref, dfStyleSlot(row.name), "short")
		display := vm.slotStr(ref, dfDisplaySlot(row.name), "auto")
		var o dfNFOpts
		mv, isZero := mvFromFloat(values[i]), values[i] == 0
		done := false
		// seconds/milliseconds/microseconds absorb every smaller unit as a fraction once the NEXT
		// unit is numeric — that unit is then the last one formatted.
		if i >= 6 && i <= 8 && vm.slotStr(ref, dfStyleSlot(dfUnitTable[i+1].name), "short") == "numeric" {
			mv, isZero = dfFractionalValue(f, 9-3*(i-6))
			o.fracSet = true
			if fracSet {
				o.minFrac, o.maxFrac = fracDigits, fracDigits
			} else {
				o.minFrac, o.maxFrac = 0, 9
			}
			o.roundingMode = "trunc"
			done = true
		}
		// A zero numeric minutes is still shown when seconds will follow it after a separator.
		displayRequired := false
		if row.name == "minutes" && needSeparator {
			displayRequired = vm.slotStr(ref, dfDisplaySlot("seconds"), "auto") == "always" ||
				f.seconds != 0 || f.ms != 0 || f.us != 0 || f.ns != 0
		}
		if isZero && display == "auto" && !displayRequired {
			if done {
				break
			}
			continue
		}
		if displayNegativeSign {
			displayNegativeSign = false
			// The whole duration's sign rides on the first displayed unit, so a zero there still
			// has to carry it.
			if isZero && negative {
				mv = intlMV{kind: mvNegZero, r: new(big.Rat)}
			}
		} else {
			o.signDisplay = "never"
		}
		o.numberingSystem = numbering
		if unitStyle == "2-digit" {
			o.minInt = 2
		}
		if unitStyle != "numeric" && unitStyle != "2-digit" {
			o.style, o.unit, o.unitDisplay = "unit", row.singular, unitStyle
		} else {
			o.noGrouping = true
		}
		nfRef, err := vm.dfNumberFormat(locale, o)
		if err != nil {
			return nil, err
		}
		var list []dfPart
		if needSeparator {
			list = append(elements[len(elements)-1], dfPart{"literal", dfTimeSeparator, ""})
		}
		for _, p := range vm.nfPartition(nfRef, mv) {
			list = append(list, dfPart{p.typ, p.val, row.singular})
		}
		if needSeparator {
			elements[len(elements)-1] = list
		} else {
			if unitStyle == "2-digit" || unitStyle == "numeric" {
				needSeparator = true
			}
			elements = append(elements, list)
		}
		if done {
			break
		}
	}

	listStyle := vm.slotStr(ref, dfStyle, "short")
	if listStyle == "digital" {
		listStyle = "short"
	}
	strs := make([]string, len(elements))
	for i, el := range elements {
		var b strings.Builder
		for _, p := range el {
			b.WriteString(p.val)
		}
		strs[i] = b.String()
	}
	var out []dfPart
	next := 0
	for _, p := range lfAssemble(strs, locale, listPatternsFor(locale, "unit", listStyle)) {
		if p.typ == "element" {
			out = append(out, elements[next]...)
			next++
			continue
		}
		out = append(out, dfPart{p.typ, p.val, ""})
	}
	return out, nil
}

// dfDuration is ToTemporalDuration on the format argument: a Temporal.Duration is read from its cell
// (its prototype getters are never invoked), a duration-like object's own fields are read, an ISO
// duration string is parsed, and IsValidDuration is enforced.
func (vm *VM) dfDuration(v value.Value) (durFields, error) {
	dv, err := vm.toTemporalDuration(v)
	if err != nil {
		return durFields{}, err
	}
	cell, ok := vm.temporalCell(dv, value.TagTemporalDuration)
	if !ok {
		return durFields{}, vm.throwType("cannot convert value to a Temporal.Duration")
	}
	return vm.readDur(cell), nil
}

func hostDFFormat(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisDF(this, "Intl.DurationFormat.prototype.format")
	if err != nil {
		return value.Undefined, err
	}
	f, err := vm.dfDuration(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	parts, err := vm.dfPartition(ref, f)
	if err != nil {
		return value.Undefined, err
	}
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.val)
	}
	return vm.AllocString(b.String())
}

func hostDFFormatToParts(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisDF(this, "Intl.DurationFormat.prototype.formatToParts")
	if err != nil {
		return value.Undefined, err
	}
	f, err := vm.dfDuration(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	parts, err := vm.dfPartition(ref, f)
	if err != nil {
		return value.Undefined, err
	}
	attrs := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
	vals := make([]value.Value, 0, len(parts))
	for _, p := range parts {
		obj, err := vm.newObject()
		if err != nil {
			return value.Undefined, err
		}
		fields := [][2]string{{"type", p.typ}, {"value", p.val}}
		if p.unit != "" {
			fields = append(fields, [2]string{"unit", p.unit})
		}
		for _, kv := range fields {
			k, err := vm.internPropKey(kv[0])
			if err != nil {
				return value.Undefined, err
			}
			sv, err := vm.AllocString(kv[1])
			if err != nil {
				return value.Undefined, err
			}
			if err := vm.defineOwnProp(obj.Ref(), k, sv, attrs); err != nil {
				return value.Undefined, err
			}
		}
		vals = append(vals, obj)
	}
	return vm.arrayFromValues(vals)
}

func hostDFResolvedOptions(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisDF(this, "Intl.DurationFormat.prototype.resolvedOptions")
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	attrs := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
	emit := func(name string, v value.Value) error {
		k, e := vm.internPropKey(name)
		if e != nil {
			return e
		}
		return vm.defineOwnProp(out.Ref(), k, v, attrs)
	}
	keys := [][2]string{{"locale", dfLocale}, {"numberingSystem", dfNumbering}, {"style", dfStyle}}
	for _, row := range dfUnitTable {
		keys = append(keys, [2]string{row.name, dfStyleSlot(row.name)}, [2]string{row.name + "Display", dfDisplaySlot(row.name)})
	}
	for _, k := range keys {
		v, ok := vm.getSlot(ref, k[1])
		if !ok {
			continue
		}
		if err := emit(k[0], v); err != nil {
			return value.Undefined, err
		}
	}
	// fractionalDigits is absent from the result unless the option was supplied.
	if v, ok := vm.getSlot(ref, dfFrac); ok {
		if err := emit("fractionalDigits", v); err != nil {
			return value.Undefined, err
		}
	}
	return out, nil
}
