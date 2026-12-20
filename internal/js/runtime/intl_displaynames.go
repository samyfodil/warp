package runtime

import (
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/samyfodil/warp/internal/value"
)

// Intl.DisplayNames (ECMA-402). language/region/script names come from golang.org/x/text/language/display;
// currency and calendar names from the tables gen/cldrdisplay emits (intl_display_cldr_data.go), which
// also back AvailableCurrencies.
//
// dateTimeField names are the date-field names gen/cldrfields emits (intl_rtf_cldr_data.go), read as
// ICU's DateTimePatternGenerator::getFieldDisplayName does. languageDisplay (dialect/standard) is
// resolved but not applied.

const (
	dnLocale      = "\x00dn.locale"
	dnStyle       = "\x00dn.style"
	dnType        = "\x00dn.type"
	dnFallback    = "\x00dn.fallback"
	dnLangDisplay = "\x00dn.languageDisplay"
	dnBrand       = "\x00dn.brand"
)

// dnDateTimeFields maps a dateTimeField code to the CLDR date field V8 names it by.
var dnDateTimeFields = map[string]string{
	"era": "era", "year": "year", "quarter": "quarter", "month": "month", "weekOfYear": "week",
	"weekday": "weekday", "day": "day", "dayPeriod": "dayperiod", "hour": "hour", "minute": "minute",
	"second": "second", "timeZoneName": "zone",
}

// cldrFieldNames is one locale's date-field display names: field → [long, short, narrow], an empty
// narrower name being the wider one.
type cldrFieldNames map[string][3]string

// cldrFieldDisplayName is the CLDR date field's display name at width (0 long, 1 short, 2 narrow):
// the first locale of the lookup chain that names the field, a narrower name falling back to the
// wider one.
func cldrFieldDisplayName(locale, field string, width int) string {
	for _, t := range cldrLookupTags(locale) {
		names, ok := cldrFieldDisplayNames.get(t)
		if !ok {
			continue
		}
		if n, ok := (*names)[field]; ok {
			for w := width; w >= 0; w-- {
				if n[w] != "" {
					return n[w]
				}
			}
		}
	}
	return ""
}

func (vm *VM) installDisplayNames(intlObj value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.displayNamesProto = proto.Ref()
	fn, err := vm.DefineHostFunc(hostDisplayNamesCtor)
	if err != nil {
		return err
	}
	vm.displayNamesCtor = fn
	if err := vm.setFuncName(fn.Ref(), "DisplayNames"); err != nil {
		return err
	}
	if err := vm.setFuncLength(fn.Ref(), 2); err != nil {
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
	if err := vm.setToStringTag(proto.Ref(), "Intl.DisplayNames"); err != nil {
		return err
	}
	if err := vm.defineMethods(fn, map[string]HostFunc{"supportedLocalesOf": hostNFSupportedLocalesOf}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(fn.Ref(), map[string]int{"supportedLocalesOf": 1}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"of":              hostDNOf,
		"resolvedOptions": hostDNResolvedOptions,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"of": 1, "resolvedOptions": 0}); err != nil {
		return err
	}
	return vm.setHidden(intlObj, "DisplayNames", fn)
}

func (vm *VM) thisDN(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if _, ok := vm.getSlot(this.Ref(), dnBrand); ok {
			return this.Ref(), nil
		}
	}
	return 0, vm.incompatibleReceiver(method, this)
}

func hostDisplayNamesCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if !vm.hostNewTarget.IsFunction() {
		return value.Undefined, vm.throwType("Constructor Intl.DisplayNames requires 'new'")
	}
	obj, err := vm.ordinaryCreateFromConstructor(vm.hostNewTarget, vm.displayNamesCtor)
	if err != nil {
		return value.Undefined, err
	}
	requested, err := vm.canonicalizeLocaleList(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	optsRef, err := vm.coerceOptions(arg(args, 1)) // GetOptionsObject: undefined→null-proto, primitive/null→TypeError
	if err != nil {
		return value.Undefined, err
	}
	// Read order: localeMatcher, style, type, fallback, languageDisplay.
	if _, _, err := vm.getEnumOption(optsRef, "localeMatcher", []string{"lookup", "best fit"}, "best fit"); err != nil {
		return value.Undefined, err
	}
	style, _, err := vm.getEnumOption(optsRef, "style", []string{"narrow", "short", "long"}, "long")
	if err != nil {
		return value.Undefined, err
	}
	typ, typSet, err := vm.getEnumOptionNoDefault(optsRef, "type", []string{"language", "region", "script", "currency", "calendar", "dateTimeField"})
	if err != nil {
		return value.Undefined, err
	}
	if !typSet {
		return value.Undefined, vm.throwType("Intl.DisplayNames: options.type is required")
	}
	fallback, _, err := vm.getEnumOption(optsRef, "fallback", []string{"code", "none"}, "code")
	if err != nil {
		return value.Undefined, err
	}
	langDisplay, _, err := vm.getEnumOption(optsRef, "languageDisplay", []string{"dialect", "standard"}, "dialect")
	if err != nil {
		return value.Undefined, err
	}
	locale := vm.resolveLocale(requested)

	strs := map[string]string{dnLocale: locale, dnStyle: style, dnType: typ, dnFallback: fallback, dnLangDisplay: langDisplay}
	for k, s := range strs {
		sv, e := vm.AllocString(s)
		if e != nil {
			return value.Undefined, e
		}
		if e := vm.setSlot(obj.Ref(), k, sv); e != nil {
			return value.Undefined, e
		}
	}
	if err := vm.setSlot(obj.Ref(), dnBrand, value.True); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// getEnumOptionNoDefault is GetOption(type "string") with no default: reports whether the option was
// present, validating membership when it is.
func (vm *VM) getEnumOptionNoDefault(optsRef uint32, name string, allowed []string) (string, bool, error) {
	s, set, err := vm.nfGetStringOption(optsRef, name)
	if err != nil {
		return "", false, err
	}
	if !set {
		return "", false, nil
	}
	if !contains(allowed, s) {
		return "", false, vm.throwRange("invalid value for option " + name + ": " + s)
	}
	return s, true, nil
}

// canonicalCodeForDisplay validates code against the structural grammar for type and returns its
// canonical form, or a RangeError when malformed.
func (vm *VM) canonicalCodeForDisplay(typ, code string) (string, error) {
	switch typ {
	case "language":
		// CanonicalCodeForDisplayNames(language) matches unicode_language_id (lang-script-region-variants,
		// NO extensions) — stricter than language.Parse, which accepts -u-/-x- and reshapes odd subtags.
		if !isStructurallyValidLanguageId(code) {
			return "", vm.throwRange("invalid language code: " + code)
		}
		if canon, ok := canonicalizeLangTag(code); ok {
			return canon, nil
		}
		return strings.ToLower(code), nil
	case "region":
		if len(code) == 2 && isAlphaStr(code) || len(code) == 3 && isDigitStr(code) {
			return strings.ToUpper(code), nil
		}
		return "", vm.throwRange("invalid region code: " + code)
	case "script":
		if len(code) == 4 && isAlphaStr(code) {
			return strings.ToUpper(code[:1]) + strings.ToLower(code[1:]), nil
		}
		return "", vm.throwRange("invalid script code: " + code)
	case "currency":
		if isWellFormedCurrency(code) {
			return strings.ToUpper(code), nil
		}
		return "", vm.throwRange("invalid currency code: " + code)
	case "calendar":
		if isWellFormedCollation(code) { // same 3–8 alphanum type-value grammar
			return strings.ToLower(code), nil
		}
		return "", vm.throwRange("invalid calendar code: " + code)
	case "dateTimeField":
		if _, ok := dnDateTimeFields[code]; ok {
			return code, nil
		}
		return "", vm.throwRange("invalid dateTimeField: " + code)
	}
	return code, nil
}

// dnLookup returns the CLDR display name for canon, or "" when no data (→ caller applies fallback).
func dnLookup(locale, typ, canon string) string {
	loc := language.Make(locale)
	switch typ {
	case "language":
		if n := display.Languages(loc); n != nil {
			return n.Name(language.Make(canon))
		}
	case "region":
		if r, err := language.ParseRegion(canon); err == nil {
			if n := display.Regions(loc); n != nil {
				return n.Name(r)
			}
		}
	case "script":
		if s, err := language.ParseScript(canon); err == nil {
			if n := display.Scripts(loc); n != nil {
				return n.Name(s)
			}
		}
	case "currency":
		return dnCLDRName(dnCurrencyNames(), locale, canon)
	case "calendar":
		return dnCLDRName(dnCalendarNames(), locale, canon)
	}
	return ""
}

// dnCLDRName reads one of the generated display-name tables through the locale fallback chain; the
// tables are sparse (an entry equal to the parent's is not repeated).
func dnCLDRName(table map[string]map[string]string, locale, key string) string {
	if j := strings.Index(locale, "-u-"); j >= 0 {
		locale = locale[:j]
	}
	for {
		if n, ok := table[locale][key]; ok {
			return n
		}
		i := strings.LastIndexByte(locale, '-')
		if i < 0 {
			break
		}
		locale = locale[:i]
	}
	return table["und"][key]
}

func hostDNOf(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisDN(this, "Intl.DisplayNames.prototype.of")
	if err != nil {
		return value.Undefined, err
	}
	code, err := vm.toStringErr(arg(args, 0)) // ToString; a Symbol throws TypeError
	if err != nil {
		return value.Undefined, err
	}
	typ := vm.slotStr(ref, dnType, "language")
	canon, err := vm.canonicalCodeForDisplay(typ, code)
	if err != nil {
		return value.Undefined, err
	}
	locale := vm.slotStr(ref, dnLocale, "en-US")
	name := dnLookup(locale, typ, canon)
	if typ == "dateTimeField" {
		width := map[string]int{"long": 0, "short": 1, "narrow": 2}[vm.slotStr(ref, dnStyle, "long")]
		name = cldrFieldDisplayName(locale, dnDateTimeFields[canon], width)
	}
	if name != "" {
		return vm.AllocString(name)
	}
	if vm.slotStr(ref, dnFallback, "code") == "none" {
		return value.Undefined, nil
	}
	return vm.AllocString(canon) // fallback: "code"
}

func hostDNResolvedOptions(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisDN(this, "Intl.DisplayNames.prototype.resolvedOptions")
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	da := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
	set := func(name, slot string) error {
		if v, ok := vm.getSlot(ref, slot); ok {
			k, e := vm.internPropKey(name)
			if e != nil {
				return e
			}
			return vm.defineOwnProp(out.Ref(), k, v, da)
		}
		return nil
	}
	// Order: locale, style, type, fallback, languageDisplay (the last only when type === "language").
	for _, p := range [][2]string{{"locale", dnLocale}, {"style", dnStyle}, {"type", dnType}, {"fallback", dnFallback}} {
		if err := set(p[0], p[1]); err != nil {
			return value.Undefined, err
		}
	}
	if vm.slotStr(ref, dnType, "") == "language" {
		if err := set("languageDisplay", dnLangDisplay); err != nil {
			return value.Undefined, err
		}
	}
	return out, nil
}

// isStructurallyValidLanguageId reports whether code matches the unicode_language_id production:
// language[-script][-region][-variant…], with no extensions. (UTS-35 grammar, not semantic validity.)
func isStructurallyValidLanguageId(code string) bool {
	parts := strings.Split(code, "-")
	i := 0
	isAlnumStr := func(s string) bool {
		for k := 0; k < len(s); k++ {
			c := s[k]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
				return false
			}
		}
		return s != ""
	}
	// language: alpha{2,3} | alpha{5,8}
	if i >= len(parts) || !isAlphaStr(parts[i]) {
		return false
	}
	if n := len(parts[i]); !(n >= 2 && n <= 3 || n >= 5 && n <= 8) {
		return false
	}
	i++
	if i < len(parts) && len(parts[i]) == 4 && isAlphaStr(parts[i]) { // script
		i++
	}
	if i < len(parts) && (len(parts[i]) == 2 && isAlphaStr(parts[i]) || len(parts[i]) == 3 && isDigitStr(parts[i])) { // region
		i++
	}
	seen := map[string]bool{}
	for i < len(parts) { // variants: alphanum{5,8} | digit alphanum{3}; must be unique
		p := strings.ToLower(parts[i])
		ok := len(p) >= 5 && len(p) <= 8 && isAlnumStr(p) ||
			len(p) == 4 && p[0] >= '0' && p[0] <= '9' && isAlnumStr(p)
		if !ok || seen[p] {
			return false
		}
		seen[p] = true
		i++
	}
	return i == len(parts)
}
