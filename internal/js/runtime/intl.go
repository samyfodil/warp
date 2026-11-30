package runtime

import (
	"sort"
	"strconv"
	"strings"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/samyfodil/warp/internal/value"
)

// Identifier lists for Intl.supportedValuesOf: valid, canonical, representative sets (test262 checks
// format only). init() sorts them so sortedness can't break on a typo.
var (
	// intlCalendars is AvailableCalendars() in canonical form. "islamic" and "islamic-rgsa" are
	// deprecated: DateTimeFormat substitutes a fallback (isAvailableCalendar / dtfResolvedCalendar),
	// so supportedValuesOf must not report them.
	intlCalendars = []string{"buddhist", "chinese", "coptic", "dangi", "ethioaa", "ethiopic", "gregory", "hebrew", "indian", "islamic-civil", "islamic-tbla", "islamic-umalqura", "iso8601", "japanese", "persian", "roc"}
	// intlCollations is AvailableCollations(), derived from the tailorings x/text ships (intl_collator.go).
	intlCollations = availableCollations
	// intlNumberingSystems is AvailableNumberingSystems(): the Table 4 set the formatters can render.
	intlNumberingSystems = numberingSystemNames
	intlUnits            = []string{"acre", "bit", "byte", "celsius", "centimeter", "day", "degree", "fahrenheit", "fluid-ounce", "foot", "gallon", "gigabit", "gigabyte", "gram", "hectare", "hour", "inch", "kilobit", "kilobyte", "kilogram", "kilometer", "liter", "megabit", "megabyte", "meter", "microsecond", "mile", "mile-scandinavian", "milliliter", "millimeter", "millisecond", "minute", "month", "nanosecond", "ounce", "percent", "petabyte", "pound", "second", "stone", "terabit", "terabyte", "week", "yard", "year"}
	// intlCurrencies is AvailableCurrencies(): the codes CLDR gives a display name, the same set
	// Intl.DisplayNames can name (gen/cldrdisplay emits both from one table).
	intlCurrencies = dnCurrencyCodes
	intlTimeZones  = []string{"Africa/Cairo", "Africa/Johannesburg", "Africa/Lagos", "Africa/Nairobi", "America/Argentina/Buenos_Aires", "America/Chicago", "America/Denver", "America/Los_Angeles", "America/Mexico_City", "America/New_York", "America/Sao_Paulo", "America/Toronto", "Asia/Dubai", "Asia/Hong_Kong", "Asia/Kolkata", "Asia/Shanghai", "Asia/Singapore", "Asia/Tokyo", "Atlantic/Azores", "Atlantic/Reykjavik", "Australia/Sydney", "Europe/Berlin", "Europe/London", "Europe/Madrid", "Europe/Moscow", "Europe/Paris", "Indian/Maldives", "Pacific/Auckland", "Pacific/Honolulu", "UTC"}
)

// sanctionedUnitSet is the set of simple unit identifiers Intl.NumberFormat accepts (IsWellFormedUnit).
var sanctionedUnitSet = map[string]bool{}

func init() {
	for _, l := range [][]string{intlCalendars, intlCollations, intlNumberingSystems, intlUnits, intlCurrencies, intlTimeZones} {
		sort.Strings(l)
	}
	for _, u := range intlUnits {
		sanctionedUnitSet[u] = true
	}
}

// The Intl namespace (ECMA-402): host builtins over the existing object machinery; Intl objects are
// ordinary objects with PropPrivate internal slots. Locale handling is backed by
// golang.org/x/text/language (BCP-47 parsing + canonicalization).

func (vm *VM) installIntl() error {
	intlObj, err := vm.newObject()
	if err != nil {
		return err
	}
	if err := vm.defineMethods(intlObj, map[string]HostFunc{
		"getCanonicalLocales": hostIntlGetCanonicalLocales,
		"supportedValuesOf":   hostIntlSupportedValuesOf,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(intlObj.Ref(), map[string]int{"getCanonicalLocales": 1, "supportedValuesOf": 1}); err != nil {
		return err
	}
	// Intl[Symbol.toStringTag] = "Intl" {writable:false, enumerable:false, configurable:true}.
	if vm.symToStringTag != 0 {
		tag, err := vm.AllocString("Intl")
		if err != nil {
			return err
		}
		if err := vm.appendProp(intlObj.Ref(), vm.symToStringTag, tag, value.PropConfigurable); err != nil {
			return err
		}
	}
	// %Intl%.[[FallbackSymbol]]: a fresh symbol PER REALM, described "IntlLegacyConstructedSymbol", the
	// key the legacy constructor mode hides a formatter under.
	fbDesc, err := vm.AllocString("IntlLegacyConstructedSymbol")
	if err != nil {
		return err
	}
	fallback, err := vm.newSymbol(fbDesc)
	if err != nil {
		return err
	}
	vm.intlFallbackSym = fallback.Ref()
	if err := vm.installLocale(intlObj); err != nil {
		return err
	}
	if err := vm.installNumberFormat(intlObj); err != nil {
		return err
	}
	if err := vm.installDateTimeFormat(intlObj); err != nil {
		return err
	}
	if err := vm.installListFormat(intlObj); err != nil {
		return err
	}
	if err := vm.installPluralRules(intlObj); err != nil {
		return err
	}
	if err := vm.installCollator(intlObj); err != nil {
		return err
	}
	if err := vm.installRelativeTimeFormat(intlObj); err != nil {
		return err
	}
	if err := vm.installDisplayNames(intlObj); err != nil {
		return err
	}
	if err := vm.installDurationFormat(intlObj); err != nil {
		return err
	}
	if err := vm.installSegmenter(intlObj); err != nil {
		return err
	}
	return vm.DefineGlobal("Intl", intlObj)
}

func hostIntlGetCanonicalLocales(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	tags, err := vm.canonicalizeLocaleList(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	vals := make([]value.Value, len(tags))
	for i, t := range tags {
		s, err := vm.AllocString(t)
		if err != nil {
			return value.Undefined, err
		}
		vals[i] = s
	}
	return vm.arrayFromValues(vals)
}

func hostIntlSupportedValuesOf(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	key, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	var list []string
	switch key {
	case "calendar":
		list = intlCalendars
	case "collation":
		list = intlCollations
	case "currency":
		list = intlCurrencies
	case "numberingSystem":
		list = intlNumberingSystems
	case "timeZone":
		// AvailablePrimaryTimeZoneIdentifiers(): every primary identifier from the pinned IANA release
		// (gen/tzdata), not a representative subset: the list is observable.
		list = ianaTZPrimaryIdentifiers
	case "unit":
		list = intlUnits
	default:
		return value.Undefined, vm.throwRange("invalid key for Intl.supportedValuesOf: " + key)
	}
	vals := make([]value.Value, len(list))
	for i, s := range list {
		sv, err := vm.AllocString(s)
		if err != nil {
			return value.Undefined, err
		}
		vals[i] = sv
	}
	return vm.arrayFromValues(vals)
}

// ── legacy constructor mode (ECMA-402 normative optional) ────────────────────────────
//
// Intl.NumberFormat and Intl.DateTimeFormat CALLED with a `this` that already inherits from them hide
// the new formatter on `this` under %Intl%.[[FallbackSymbol]] and return `this`; the format getter /
// resolvedOptions unwrap through that symbol.

// chainIntlLegacy is ChainNumberFormat/ChainDateTimeFormat: for a plain call whose this value is an
// instance of ctor, define the fallback-symbol property (non-writable, non-enumerable,
// non-configurable) and return this; otherwise return the formatter itself.
func (vm *VM) chainIntlLegacy(formatter, this, ctor value.Value) (value.Value, error) {
	if vm.hostNewTarget.IsFunction() || vm.intlFallbackSym == 0 || !this.IsObjectLike() {
		return formatter, nil
	}
	has, err := vm.ordinaryHasInstance(ctor, this)
	if err != nil || !has {
		return formatter, err
	}
	if err := vm.defineOwnProp(this.Ref(), vm.intlFallbackSym, formatter, 0); err != nil {
		return value.Undefined, err
	}
	return this, nil
}

// unwrapIntlLegacy is UnwrapNumberFormat/UnwrapDateTimeFormat: an object that is not itself a
// formatter but does inherit from ctor answers with ? Get(o, [[FallbackSymbol]]) — a Get, so a Proxy
// in the way sees the symbol come through its trap.
func (vm *VM) unwrapIntlLegacy(o, ctor value.Value, brand string) (value.Value, error) {
	if vm.intlFallbackSym == 0 || !o.IsObjectLike() {
		return o, nil
	}
	if _, ok := vm.getSlot(o.Ref(), brand); ok {
		return o, nil // already has the internal slot
	}
	has, err := vm.ordinaryHasInstance(ctor, o)
	if err != nil || !has {
		return o, err
	}
	return vm.getMemberValue(o, vm.intlFallbackSym)
}

// intlDefaultLocale is DefaultLocale(): the locale every constructor falls back to when none of the
// requested locales has data.
const intlDefaultLocale = "en-US"

// cldrDataLanguages is the set of language subtags our locale data covers. It is DERIVED from
// display.Supported, which enumerates the CLDR tables golang.org/x/text ships.
var cldrDataLanguages = func() map[string]bool {
	langs := map[string]bool{}
	for _, t := range display.Supported.Tags() {
		if b, c := t.Base(); c > language.No {
			langs[strings.ToLower(b.String())] = true
		}
	}
	for _, t := range collate.Supported() {
		if b, c := t.Base(); c > language.No {
			langs[strings.ToLower(b.String())] = true
		}
	}
	return langs
}()

// intlAvailableLocale is BestAvailableLocale ≠ undefined for a canonical, extension-free tag: we have
// data iff CLDR has data for its language (per-locale tables are selected by x/text's own matcher
// from the full tag, so "de-AT" is served like "de"). Absent: "zxx", private-use and unregistered subtags.
func intlAvailableLocale(tag string) bool {
	lang := tag
	if i := strings.IndexByte(lang, '-'); i >= 0 {
		lang = lang[:i]
	}
	return cldrDataLanguages[strings.ToLower(lang)]
}

// intlLookupMatcher picks the first requested locale we have data for and returns its extension-free
// base tag together with its parsed form (so -u- keywords can be read). None available → the default
// locale and a nil extension.
func intlLookupMatcher(requested []string) (string, *uLocale) {
	for _, req := range requested {
		lc, ok := canonicalizeUnicodeLocale(req)
		if !ok {
			continue
		}
		if base := lc.baseName(); intlAvailableLocale(base) {
			return base, lc
		}
	}
	return intlDefaultLocale, nil
}

// intlExtKey describes one element of a service's [[RelevantExtensionKeys]] for resolveLocaleKeys:
// the -u- key itself, the locale-data default (keyLocaleData[0]), the option value the constructor
// read, and the keyLocaleData membership test.
type intlExtKey struct {
	key      string              // "nu", "ca", "hc", "co", "kn", "kf"
	dflt     string              // keyLocaleData[0] — the value used when neither source supplies one
	opt      string              // options.[[<key>]]; meaningful only when optSet
	optSet   bool                // whether options has a field for this key
	supports func(v string) bool // keyLocaleData contains v
}

// resolveLocaleKeys is ResolveLocale (ECMA-402 9.2.7) over the LookupMatcher: it resolves each relevant
// extension key from the -u- extension of the matched locale and the option bag, and rebuilds the
// resolved locale carrying ONLY the keys that were actually APPLIED.
//
// The two rules that make the resolved locale honest, both observable:
//   - a -u- value the implementation cannot honour is DROPPED, not echoed (en-u-nu-invalid → "en");
//   - an option that OVERRIDES the extension clears the extension's contribution (en-u-nu-latn with
//     {numberingSystem:"arab"} → "en"), while an option that AGREES with it leaves it in place.
func (vm *VM) resolveLocaleKeys(requested []string, keys []intlExtKey) (string, map[string]string) {
	base, lc := intlLookupMatcher(requested)
	out := make(map[string]string, len(keys))
	var ext strings.Builder
	for _, k := range keys {
		v, addition := k.dflt, ""
		if lc != nil {
			if req, has := lc.lookup(k.key); has {
				// A keyword written without a value ("-u-kn") requests the boolean "true".
				if req == "" {
					req = "true"
				}
				if k.supports(req) {
					v, addition = req, intlExtAddition(k.key, req)
				}
			}
		}
		// An option only wins when we can honour it; a DIFFERENT honoured option drops the extension.
		if k.optSet && k.supports(k.opt) && k.opt != v {
			v, addition = k.opt, ""
		}
		out[k.key] = v
		ext.WriteString(addition)
	}
	if ext.Len() > 0 {
		return base + "-u" + ext.String(), out
	}
	return base, out
}

// intlExtAddition renders one honored key as its canonical -u- subtag run. A value of "true"
// canonicalizes to the bare key (-u-kn, never -u-kn-true).
func intlExtAddition(key, v string) string {
	if v == "true" {
		return "-" + key
	}
	return "-" + key + "-" + v
}

// canonicalizeLocaleList implements the CanonicalizeLocaleList abstract operation (ECMA-402): coerce
// the argument to a list of structurally-valid, canonicalized, de-duplicated BCP-47 language tags.
func (vm *VM) canonicalizeLocaleList(locales value.Value) ([]string, error) {
	if locales == value.Undefined {
		return nil, nil
	}
	seen := []string{}
	seenSet := map[string]bool{}
	// addOne is steps 7.c.ii-vii: type check, ToString (or a Locale's [[Locale]]), structural
	// validation, canonicalization, de-duplication.
	addOne := func(kv value.Value) error {
		// Type(kValue) must be String or Object, else TypeError.
		if !kv.IsString() && !kv.IsStringConst() && !kv.IsObjectLike() {
			return vm.throwType("locale must be a string or object")
		}
		var tag string
		if t, ok := vm.localeTagOf(kv); ok { // a Locale instance contributes its [[Locale]] verbatim
			tag = t
		} else {
			s, err := vm.toStringErr(kv)
			if err != nil {
				return err
			}
			tag = s
		}
		canon, ok := canonicalizeLangTag(tag)
		if !ok {
			return vm.throwRange("Incorrect locale information provided: " + tag)
		}
		if !seenSet[canon] {
			seenSet[canon] = true
			seen = append(seen, canon)
		}
		return nil
	}
	if locales.IsString() || locales.IsStringConst() || vm.isLocaleObject(locales) {
		if err := addOne(locales); err != nil {
			return nil, err
		}
		return seen, nil
	}
	o, err := vm.toObject(locales) // ToObject(null) → TypeError, per spec
	if err != nil {
		return nil, err
	}
	lv, err := vm.getMember(o.Ref(), "length") // array/proxy-aware Get(O, "length")
	if err != nil {
		return nil, err
	}
	n, err := vm.toLengthErr(lv)
	if err != nil {
		return nil, err
	}
	// Each element is fully processed — INCLUDING its ToString — before the next index is probed.
	// Collecting every element first and coercing afterwards is observably different: an element's
	// own toString may install a later index, and step 7.b's HasProperty must see it.
	for i := int64(0); i < n; i++ {
		name := strconv.FormatInt(i, 10)
		k, err := vm.internPropKey(name)
		if err != nil {
			return nil, err
		}
		has, err := vm.hasPropertyRef(o.Ref(), k, name)
		if err != nil {
			return nil, err
		}
		if !has {
			continue
		}
		v, err := vm.getMember(o.Ref(), name)
		if err != nil {
			return nil, err
		}
		if err := addOne(v); err != nil {
			return nil, err
		}
	}
	return seen, nil
}
