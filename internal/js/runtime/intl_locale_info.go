package runtime

import (
	"sort"
	"strings"

	"golang.org/x/text/language"

	"github.com/samyfodil/warp/internal/value"
)

// Intl.Locale Info (the Intl.Locale-info proposal): Intl.Locale.prototype.getCalendars /
// getCollations / getHourCycles / getNumberingSystems / getTextInfo / getTimeZones / getWeekInfo, plus
// the "fw" relevant extension key behind Intl.Locale.prototype.firstDayOfWeek (intl_locale.go).
//
// Each getXxx is CreateArrayFromListOrRestricted(list, restricted) over a per-locale List: the
// locale's own relevant -u- keyword, when present, REPLACES the list outright. x/text does not export
// the refining CLDR data (calendar preference, timeData, week data, region→time-zone), so the
// proposal's baselines are reported (empty calendars « "gregory" », no numbering system « "latn" »,
// no collation data « "emoji", "eor" »), except where the engine already commits to an answer:
//
//   - hour cycle: DateTimeFormat formats every locale h12 (resolveDTFHourCycle), so getHourCycles
//     reports that; the two must not disagree.
//   - collations: x/text ships real per-locale tailorings (cldrCollations), added on top of root's.
//   - direction: x/text's Add Likely Subtags gives the script, and script direction is Unicode
//     script metadata (rtlScripts).

// weekdayTable is Table 1 of the proposal: each weekday's -u-fw- type, the numeric spelling the
// firstDayOfWeek option also accepts for it, and its [[FirstDay]] value (1 = Monday … 7 = Sunday).
// Both "0" and "7" spell Sunday.
var weekdayTable = []struct {
	num, str string
	val      float64
}{
	{"1", "mon", 1}, {"2", "tue", 2}, {"3", "wed", 3}, {"4", "thu", 4},
	{"5", "fri", 5}, {"6", "sat", 6}, {"7", "sun", 7}, {"0", "sun", 7},
}

// weekdayToString is WeekdayToString( fw ): a weekday number spelling ("0".."7") becomes that
// weekday's -u-fw- type; anything else is returned unchanged (and then has to be a well-formed
// `type`, so "primidi" is accepted as a first day of week and "mo" is a RangeError).
func weekdayToString(fw string) string {
	for _, w := range weekdayTable {
		if fw == w.num {
			return w.str
		}
	}
	return fw
}

// weekdayValue maps a -u-fw- type back onto its [[FirstDay]] number. ok=false for a type that names
// no weekday ("primidi"), which leaves the locale's own first day in place.
func weekdayValue(s string) (float64, bool) {
	for _, w := range weekdayTable {
		if s == w.str {
			return w.val, true
		}
	}
	return 0, false
}

// rtlScripts are the ISO 15924 scripts whose default character ordering is right-to-left (CLDR
// scriptMetadata `rtl="YES"`). LocaleDirection is defined in terms of exactly this property of the
// locale's script, so it is the whole of the data getTextInfo needs.
var rtlScripts = map[string]bool{
	"Adlm": true, "Arab": true, "Aran": true, "Armi": true, "Avst": true, "Chrs": true,
	"Cprt": true, "Egyd": true, "Elym": true, "Gara": true, "Hatr": true, "Hebr": true,
	"Hung": true, "Khar": true, "Lydi": true, "Mand": true, "Mani": true, "Mend": true,
	"Merc": true, "Mero": true, "Narb": true, "Nbat": true, "Nkoo": true, "Orkh": true,
	"Ougr": true, "Palm": true, "Phli": true, "Phlp": true, "Phnx": true, "Prti": true,
	"Rohg": true, "Samr": true, "Sarb": true, "Sogd": true, "Sogo": true, "Syrc": true,
	"Syre": true, "Syrj": true, "Syrn": true, "Thaa": true, "Todr": true, "Yezi": true,
}

// ── installation ────────────────────────────────────────────────────────────────────

func (vm *VM) installLocaleInfo(proto value.Value) error {
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"getCalendars":        hostLocaleGetCalendars,
		"getCollations":       hostLocaleGetCollations,
		"getHourCycles":       hostLocaleGetHourCycles,
		"getNumberingSystems": hostLocaleGetNumberingSystems,
		"getTextInfo":         hostLocaleGetTextInfo,
		"getTimeZones":        hostLocaleGetTimeZones,
		"getWeekInfo":         hostLocaleGetWeekInfo,
	}); err != nil {
		return err
	}
	return vm.setMethodLengths(proto.Ref(), map[string]int{
		"getCalendars": 0, "getCollations": 0, "getHourCycles": 0, "getNumberingSystems": 0,
		"getTextInfo": 0, "getTimeZones": 0, "getWeekInfo": 0,
	})
}

// ── CreateArrayFromListOrRestricted ─────────────────────────────────────────────────

// localeInfoArray is CreateArrayFromListOrRestricted( list, restricted ): the locale's own value for
// the relevant -u- keyword in `slot`, when it has one, REPLACES the list — `new
// Intl.Locale("en-u-ca-chinese").getCalendars()` is « "chinese" », not chinese followed by the rest.
func (vm *VM) localeInfoArray(ref uint32, slot string, list []string) (value.Value, error) {
	if v, ok := vm.localeSlot(ref, slot); ok {
		list = []string{vm.strContentBE(v.Ref())}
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

// localeBaseOf returns a Locale instance's baseName (its unicode_language_id), the key every
// per-locale lookup below is made on.
func (vm *VM) localeBaseOf(ref uint32) string {
	if v, ok := vm.localeSlot(ref, localeBaseSlot); ok {
		return vm.strContentBE(v.Ref())
	}
	return ""
}

// ── the seven methods ───────────────────────────────────────────────────────────────

func hostLocaleGetCalendars(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisLocale(this, "Intl.Locale.prototype.getCalendars")
	if err != nil {
		return value.Undefined, err
	}
	// CalendarsOfLocale: no per-region calendar preference data ⇒ the proposal's own empty-list
	// result, which is also the calendar DateTimeFormat resolves for every locale.
	return vm.localeInfoArray(ref, localeCalSlot, []string{"gregory"})
}

func hostLocaleGetCollations(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisLocale(this, "Intl.Locale.prototype.getCollations")
	if err != nil {
		return value.Undefined, err
	}
	return vm.localeInfoArray(ref, localeCollSlot, collationsOfLocale(vm.localeBaseOf(ref)))
}

func hostLocaleGetHourCycles(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisLocale(this, "Intl.Locale.prototype.getHourCycles")
	if err != nil {
		return value.Undefined, err
	}
	// HourCyclesOfLocale: the region's preferred cycle from CLDR supplemental timeData — the one
	// DateTimeFormat actually formats with (resolveDTFHourCycle reads the same table).
	dflt, _, _ := dtfLocaleHourCycles(vm.localeBaseOf(ref))
	return vm.localeInfoArray(ref, localeHcSlot, []string{dflt})
}

func hostLocaleGetNumberingSystems(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisLocale(this, "Intl.Locale.prototype.getNumberingSystems")
	if err != nil {
		return value.Undefined, err
	}
	// NumberingSystemsOfLocale: the proposal's not-found result, and the numbering system
	// NumberFormat resolves for every locale (its "nu" default).
	return vm.localeInfoArray(ref, localeNuSlot, []string{nfDefaultNumberingSystem})
}

func hostLocaleGetTimeZones(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisLocale(this, "Intl.Locale.prototype.getTimeZones")
	if err != nil {
		return value.Undefined, err
	}
	// TimeZonesOfLocale is only defined for a locale that HAS a region: without one there is nothing
	// to enumerate the zones of, and the method returns undefined before ever calling it.
	if _, ok := vm.localeSlot(ref, localeRegionSlot); !ok {
		return value.Undefined, nil
	}
	// The region→time-zone mapping itself is CLDR/IANA metadata neither x/text nor Go's time/tzdata
	// exposes (tzdata ships the zone rules, not zone.tab), so the list cannot be narrowed to the
	// region: what is reported is every canonical zone identifier this implementation knows, in
	// code-unit order — the same set Intl.supportedValuesOf("timeZone") reports.
	vals := make([]value.Value, len(intlTimeZones))
	for i, s := range intlTimeZones {
		sv, err := vm.AllocString(s)
		if err != nil {
			return value.Undefined, err
		}
		vals[i] = sv
	}
	return vm.arrayFromValues(vals)
}

func hostLocaleGetTextInfo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisLocale(this, "Intl.Locale.prototype.getTextInfo")
	if err != nil {
		return value.Undefined, err
	}
	info, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	dir, ok := localeDirection(vm.localeBaseOf(ref))
	if !ok { // LocaleDirection returned undefined ⇒ the property is not created at all
		return info, nil
	}
	dv, err := vm.AllocString(dir)
	if err != nil {
		return value.Undefined, err
	}
	return info, vm.createDataPropStr(info.Ref(), "direction", dv)
}

func hostLocaleGetWeekInfo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisLocale(this, "Intl.Locale.prototype.getWeekInfo")
	if err != nil {
		return value.Undefined, err
	}
	first, weekend := weekInfoOfLocale()
	// [[FirstDayOfWeek]] overrides the locale's own first day — but only when it names a weekday:
	// "en-u-fw-primidi" is a well-formed fw with no Table 1 row, and [[FirstDay]] stays as it was.
	if v, ok := vm.localeSlot(ref, localeFwSlot); ok {
		if n, named := weekdayValue(vm.strContentBE(v.Ref())); named {
			first = n
		}
	}
	info, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	wvals := make([]value.Value, len(weekend))
	for i, d := range weekend {
		wvals[i] = value.Number(d)
	}
	warr, err := vm.arrayFromValues(wvals)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.createDataPropStr(info.Ref(), "firstDay", value.Number(first)); err != nil {
		return value.Undefined, err
	}
	return info, vm.createDataPropStr(info.Ref(), "weekend", warr)
}

// ── the per-locale lists ────────────────────────────────────────────────────────────

// collationsOfLocale is CollationsOfLocale's List: CLDR defines the "emoji" and "eor" collations in
// root, so every locale has them, and on top of those come the alternate tailorings x/text actually
// ships for the locale — walked the BestAvailableLocale way, so "de-DE" picks up de's phonebook.
// "standard" and "search" are never members (the "co" key cannot take them).
func collationsOfLocale(base string) []string {
	set := map[string]bool{}
	for co := range rootCollations {
		set[co] = true
	}
	for t := base; ; {
		for co := range cldrCollations[t] {
			if co != "standard" && co != "search" {
				set[co] = true
			}
		}
		i := strings.LastIndexByte(t, '-')
		if i < 0 {
			break
		}
		t = t[:i]
	}
	out := make([]string, 0, len(set))
	for co := range set {
		out = append(out, co)
	}
	sort.Strings(out)
	return out
}

// localeDirection is LocaleDirection( loc ): the locale's script decides it, and a locale with no
// script subtag gets one from Add Likely Subtags (x/text's inference — "en" ⇒ Latn, "ur" ⇒ Arab).
// ok=false when no script can be determined, which suppresses the "direction" property entirely.
func localeDirection(base string) (string, bool) {
	tag, err := language.Parse(base)
	if err != nil {
		return "", false
	}
	script, conf := tag.Script()
	if conf == language.No || script.String() == "" || script.String() == "Zzzz" {
		return "", false
	}
	if rtlScripts[script.String()] {
		return "rtl", true
	}
	return "ltr", true
}

// weekInfoOfLocale is WeekInfoOfLocale(loc) minus the per-region refinement: every locale gets the
// world ("001") default, week starting Monday, weekend Saturday + Sunday in ascending order.
func weekInfoOfLocale() (firstDay float64, weekend []float64) {
	return 1, []float64{6, 7}
}
