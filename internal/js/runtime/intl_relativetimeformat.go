package runtime

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

// Intl.RelativeTimeFormat (ECMA-402). The number is rendered with the NumberFormat helpers and the
// surrounding words come from the CLDR relative-time patterns gen/cldrfields emits
// (intl_rtf_cldr_data.go): the pattern for the resolved (locale, style, unit, past/future, plural
// category) is split at its {0} placeholder into the prefix and suffix around the number.
//
// The patterns are the whole locale-dependent part of the algorithm — an en-only table could not
// express Polish, where "za {0} sekundę / sekundy / sekund" varies the noun by plural category and
// the past tense moves the marker to the end ("{0} sekundę temu"), not just the noun.

const (
	rtfLocale    = "\x00rtf.locale"
	rtfStyle     = "\x00rtf.style"
	rtfNumeric   = "\x00rtf.numeric"
	rtfNumbering = "\x00rtf.numberingSystem"
	rtfBrand     = "\x00rtf.brand"
)

// rtfSingular maps an accepted unit argument (singular or plural) to its canonical singular form.
var rtfSingular = map[string]string{
	"second": "second", "seconds": "second", "minute": "minute", "minutes": "minute",
	"hour": "hour", "hours": "hour", "day": "day", "days": "day", "week": "week", "weeks": "week",
	"month": "month", "months": "month", "quarter": "quarter", "quarters": "quarter",
	"year": "year", "years": "year",
}

// rtfCLDRUnit is one (locale, style, unit) cell of the emitted CLDR relative-time data.
type rtfCLDRUnit struct {
	future, past map[string]string // CLDR plural category → pattern ("in {0} days", "{0} dni temu")
	auto         map[int]string    // integer offset → literal ("yesterday"), for numeric:"auto"
}

// rtfCLDRLocale is one locale's three style tables, in the order long, short, narrow.
type rtfCLDRLocale struct {
	styles [3]map[string]*rtfCLDRUnit
}

func rtfStyleIndex(style string) int {
	switch style {
	case "short":
		return 1
	case "narrow":
		return 2
	}
	return 0 // long (the default)
}

// rtfUnitData resolves (locale, style, unit) through the CLDR fallback chain. Within a locale a
// narrower style falls back to the wider ones — gen/cldrfields drops a width that repeats the next
// wider one, so an absent narrow cell means "spelled the same as short/long", not "no data". Across
// locales it is the truncation fallback the other CLDR-backed services use, bottoming out at root.
func rtfUnitData(locale, style, unit string) *rtfCLDRUnit {
	if j := strings.Index(locale, "-u-"); j >= 0 {
		locale = locale[:j]
	}
	top := rtfStyleIndex(style)
	pick := func(ld *rtfCLDRLocale) *rtfCLDRUnit {
		for si := top; si >= 0; si-- {
			if u, ok := ld.styles[si][unit]; ok {
				return u
			}
		}
		return nil
	}
	for {
		if ld, ok := rtfCLDRLocales()[locale]; ok {
			if u := pick(ld); u != nil {
				return u
			}
		}
		i := strings.LastIndexByte(locale, '-')
		if i < 0 {
			break
		}
		locale = locale[:i]
	}
	if ld, ok := rtfCLDRLocales()["und"]; ok {
		return pick(ld)
	}
	return nil
}

func (vm *VM) installRelativeTimeFormat(intlObj value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.relativeTimeFormatProto = proto.Ref()
	fn, err := vm.DefineHostFunc(hostRTFCtor)
	if err != nil {
		return err
	}
	vm.relativeTimeFormatCtor = fn
	if err := vm.setFuncName(fn.Ref(), "RelativeTimeFormat"); err != nil {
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
	if err := vm.setToStringTag(proto.Ref(), "Intl.RelativeTimeFormat"); err != nil {
		return err
	}
	if err := vm.defineMethods(fn, map[string]HostFunc{"supportedLocalesOf": intlSupportedLocalesOf(intlAvailCalendar, "Intl.RelativeTimeFormat.supportedLocalesOf")}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(fn.Ref(), map[string]int{"supportedLocalesOf": 1}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"format":          hostRTFFormat,
		"formatToParts":   hostRTFFormatToParts,
		"resolvedOptions": hostRTFResolvedOptions,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"format": 2, "formatToParts": 2, "resolvedOptions": 0}); err != nil {
		return err
	}
	return vm.setHidden(intlObj, "RelativeTimeFormat", fn)
}

func (vm *VM) thisRTF(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if _, ok := vm.getSlot(this.Ref(), rtfBrand); ok {
			return this.Ref(), nil
		}
	}
	return 0, vm.incompatibleReceiver(method, this)
}

func hostRTFCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if !vm.hostNewTarget.IsFunction() {
		return value.Undefined, vm.throwType("Constructor Intl.RelativeTimeFormat requires 'new'")
	}
	obj, err := vm.ordinaryCreateFromConstructor(vm.hostNewTarget, vm.relativeTimeFormatCtor)
	if err != nil {
		return value.Undefined, err
	}
	requested, err := vm.canonicalizeLocaleList(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	optsRef, err := vm.coerceOptionsToObject(arg(args, 1), "Intl.RelativeTimeFormat")
	if err != nil {
		return value.Undefined, err
	}
	// Read order: localeMatcher, numberingSystem, style, numeric.
	if _, _, err := vm.getEnumOption(optsRef, "localeMatcher", []string{"lookup", "best fit"}, "best fit"); err != nil {
		return value.Undefined, err
	}
	nuOpt, nuSet, err := vm.nfGetStringOption(optsRef, "numberingSystem")
	if err != nil {
		return value.Undefined, err
	}
	if nuSet && !isWellFormedCollation(nuOpt) { // same 3–8 alphanum type-value grammar
		return value.Undefined, vm.throwRange("invalid numberingSystem: " + nuOpt)
	}
	style, _, err := vm.getEnumOption(optsRef, "style", []string{"long", "short", "narrow"}, "long")
	if err != nil {
		return value.Undefined, err
	}
	numeric, _, err := vm.getEnumOption(optsRef, "numeric", []string{"always", "auto"}, "always")
	if err != nil {
		return value.Undefined, err
	}
	// [[RelevantExtensionKeys]] = « "nu" ».
	locale, resolved := vm.resolveLocaleKeys(requested, intlAvailCalendar, []intlExtKey{
		{key: "nu", dflt: vm.localeDefaultNu(requested, intlAvailCalendar), opt: strings.ToLower(nuOpt), optSet: nuSet, supports: isSupportedNumberingSystem},
	})
	numbering := resolved["nu"]
	if err := vm.setStrSlots(obj.Ref(), rtfLocale, locale, rtfStyle, style, rtfNumeric, numeric, rtfNumbering, numbering); err != nil {
		return value.Undefined, err
	}
	if err := vm.setSlot(obj.Ref(), rtfBrand, value.True); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// rtfResolve validates the (value, unit) args and returns either a special auto word, or the pattern
// pieces (prefix, suffix) around the formatted number.
func (vm *VM) rtfResolve(ref uint32, valueArg, unitArg value.Value) (special string, isSpecial bool, prefix, suffix string, n float64, err error) {
	x, e := vm.toNumberErr(valueArg)
	if e != nil {
		return "", false, "", "", 0, e
	}
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return "", false, "", "", 0, vm.throwRange("RelativeTimeFormat value must be finite")
	}
	us, e := vm.toStringErr(unitArg)
	if e != nil {
		return "", false, "", "", 0, e
	}
	unit, ok := rtfSingular[us]
	if !ok {
		return "", false, "", "", 0, vm.throwRange("invalid unit: " + us)
	}
	locale := vm.slotStr(ref, rtfLocale, vm.defaultLocale())
	cell := rtfUnitData(locale, vm.slotStr(ref, rtfStyle, "long"), unit)
	if cell == nil { // root carries every unit, so this is unreachable in practice
		return "", false, "", "", 0, vm.throwRange("no relative-time data for unit " + unit)
	}

	past := x < 0 || (x == 0 && math.Signbit(x)) // -0 is past

	// numeric:"auto" prefers the locale's literal for this exact integer offset ("yesterday"). The
	// magnitude guard keeps the float→int conversion exact; CLDR's offsets never leave -3..3.
	if vm.slotStr(ref, rtfNumeric, "always") == "auto" && x == math.Trunc(x) && math.Abs(x) < 1e9 {
		if w, ok := cell.auto[int(x)]; ok {
			return w, true, "", "", 0, nil
		}
	}

	pats := cell.future
	if past {
		pats = cell.past
	}
	pat, ok := pats[cardinalCategory(locale, x)]
	if !ok { // a category the locale does not distinguish for this unit falls back to "other"
		pat = pats["other"]
	}
	prefix, suffix, found := strings.Cut(pat, "{0}")
	if !found { // no placeholder: the pattern is the whole result, one literal ("قبل يوم واحد")
		return pat, true, "", "", 0, nil
	}
	return "", false, prefix, suffix, math.Abs(x), nil
}

// rtfNumberParts renders n (grouped, up to 3 fraction digits) as NumberFormat-style parts + its string.
// The spec formats it through a NumberFormat carrying [[NumberingSystem]], so the digits are the
// resolved numbering system's.
func rtfNumberParts(n float64, locale, nu string) (string, []nfPart) {
	combined := formatFraction(ratFromFloat(n), 1, 0, 3, 1, "halfExpand")
	intStr, fracStr := combined, ""
	if k := strings.IndexByte(combined, '.'); k >= 0 {
		intStr, fracStr = combined[:k], combined[k+1:]
	}
	sym := localeNumberSymbols(locale, nu)
	// "auto" grouping honours the locale's minimumGroupingDigits, same as NumberFormat's default
	// (pt-PT and es do not group a 4-digit integer).
	parts := groupIntegerParts(intStr, "auto", sym.group, sym.primary, sym.secondary, nfLocaleView(locale, nu).minGrouping())
	if fracStr != "" {
		parts = append(parts, nfPart{"decimal", sym.decimal}, nfPart{"fraction", fracStr})
	}
	parts = nfLocalizeDigits(parts, nu)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.val)
	}
	return b.String(), parts
}

func hostRTFFormat(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisRTF(this, "Intl.RelativeTimeFormat.prototype.format")
	if err != nil {
		return value.Undefined, err
	}
	special, isSpecial, prefix, suffix, n, err := vm.rtfResolve(ref, arg(args, 0), arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	if isSpecial {
		return vm.AllocString(special)
	}
	numStr, _ := rtfNumberParts(n, vm.slotStr(ref, rtfLocale, vm.defaultLocale()), vm.slotStr(ref, rtfNumbering, "latn"))
	return vm.AllocString(prefix + numStr + suffix)
}

func hostRTFFormatToParts(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisRTF(this, "Intl.RelativeTimeFormat.prototype.formatToParts")
	if err != nil {
		return value.Undefined, err
	}
	special, isSpecial, prefix, suffix, n, err := vm.rtfResolve(ref, arg(args, 0), arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	unit, _ := vm.toStringErr(arg(args, 1)) // already validated in rtfResolve
	unit = rtfSingular[unit]

	tk, _ := vm.internPropKey("type")
	vk, _ := vm.internPropKey("value")
	uk, _ := vm.internPropKey("unit")
	da := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
	mkPart := func(typ, val, u string) (value.Value, error) {
		obj, err := vm.newObject()
		if err != nil {
			return value.Undefined, err
		}
		for _, kv := range [2]struct {
			k uint32
			s string
		}{{tk, typ}, {vk, val}} {
			sv, err := vm.AllocString(kv.s)
			if err != nil {
				return value.Undefined, err
			}
			if err := vm.defineOwnProp(obj.Ref(), kv.k, sv, da); err != nil {
				return value.Undefined, err
			}
		}
		if u != "" { // the number parts carry a `unit` field; literals do not
			uv, err := vm.AllocString(u)
			if err != nil {
				return value.Undefined, err
			}
			if err := vm.defineOwnProp(obj.Ref(), uk, uv, da); err != nil {
				return value.Undefined, err
			}
		}
		return obj, nil
	}

	var vals []value.Value
	if isSpecial {
		p, err := mkPart("literal", special, "")
		if err != nil {
			return value.Undefined, err
		}
		vals = append(vals, p)
	} else {
		if prefix != "" {
			p, err := mkPart("literal", prefix, "")
			if err != nil {
				return value.Undefined, err
			}
			vals = append(vals, p)
		}
		_, numParts := rtfNumberParts(n, vm.slotStr(ref, rtfLocale, vm.defaultLocale()), vm.slotStr(ref, rtfNumbering, "latn"))
		for _, np := range numParts {
			p, err := mkPart(np.typ, np.val, unit)
			if err != nil {
				return value.Undefined, err
			}
			vals = append(vals, p)
		}
		if suffix != "" { // a pattern that ends at {0} contributes no trailing literal
			p, err := mkPart("literal", suffix, "")
			if err != nil {
				return value.Undefined, err
			}
			vals = append(vals, p)
		}
	}
	return vm.arrayFromValues(vals)
}

func hostRTFResolvedOptions(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisRTF(this, "Intl.RelativeTimeFormat.prototype.resolvedOptions")
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	da := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
	for _, p := range [][2]string{{"locale", rtfLocale}, {"style", rtfStyle}, {"numeric", rtfNumeric}, {"numberingSystem", rtfNumbering}} {
		if v, ok := vm.getSlot(ref, p[1]); ok {
			k, err := vm.internPropKey(p[0])
			if err != nil {
				return value.Undefined, err
			}
			if err := vm.defineOwnProp(out.Ref(), k, v, da); err != nil {
				return value.Undefined, err
			}
		}
	}
	return out, nil
}
