package runtime

import (
	"bytes"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"

	"github.com/samyfodil/warp/internal/value"
)

// Intl.Collator (ECMA-402). String comparison is delegated to golang.org/x/text/collate, with the
// Intl sensitivity/numeric options mapped onto collate.Option flags.
//
// caseFirst is resolved and reflected in resolvedOptions but does not alter ordering: x/text exposes
// no equivalent knob. Upgrade path: a custom Weighter.

const (
	colLocale      = "\x00col.locale"
	colUsage       = "\x00col.usage"
	colSensitivity = "\x00col.sensitivity"
	colIgnorePunct = "\x00col.ignorePunctuation"
	colCollation   = "\x00col.collation"
	colNumeric     = "\x00col.numeric"
	colCaseFirst   = "\x00col.caseFirst"
	colBound       = "\x00col.boundCompare"
	colBrand       = "\x00col.brand"
)

func (vm *VM) installCollator(intlObj value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.collatorProto = proto.Ref()
	fn, err := vm.DefineHostFunc(hostCollatorCtor)
	if err != nil {
		return err
	}
	vm.collatorCtor = fn
	if err := vm.setFuncName(fn.Ref(), "Collator"); err != nil {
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
	if err := vm.setToStringTag(proto.Ref(), "Intl.Collator"); err != nil {
		return err
	}
	if err := vm.defineMethods(fn, map[string]HostFunc{"supportedLocalesOf": intlSupportedLocalesOf(intlAvailCollation, "Intl.Collator.supportedLocalesOf")}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(fn.Ref(), map[string]int{"supportedLocalesOf": 1}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{"resolvedOptions": hostColResolvedOptions}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"resolvedOptions": 0}); err != nil {
		return err
	}
	if err := vm.installGetter(proto.Ref(), "compare", hostColCompareGetter); err != nil {
		return err
	}
	return vm.setHidden(intlObj, "Collator", fn)
}

func (vm *VM) thisCol(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if _, ok := vm.getSlot(this.Ref(), colBrand); ok {
			return this.Ref(), nil
		}
	}
	return 0, vm.incompatibleReceiver(method, this)
}

// getBoolOption reads a boolean option (GetOption type "boolean"): undefined → not set, else ToBoolean.
func (vm *VM) getBoolOption(optsRef uint32, name string) (val bool, set bool, err error) {
	v, err := vm.getMember(optsRef, name)
	if err != nil {
		return false, false, err
	}
	if v == value.Undefined {
		return false, false, nil
	}
	return vm.toBoolean(v), true, nil
}

func hostCollatorCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	nt := vm.hostNewTarget
	if !nt.IsFunction() { // Collator is legacy-callable without `new`
		nt = vm.collatorCtor
	}
	obj, err := vm.ordinaryCreateFromConstructor(nt, vm.collatorCtor)
	if err != nil {
		return value.Undefined, err
	}
	return obj, vm.initCollator(obj.Ref(), arg(args, 0), arg(args, 1), "Intl.Collator")
}

// newCollator is Construct(%Collator%, « locales, options ») on behalf of method, which names it
// in a TypeError.
func (vm *VM) newCollator(locales, options value.Value, method string) (uint32, error) {
	obj, err := vm.ordinaryCreateFromConstructor(vm.collatorCtor, vm.collatorCtor)
	if err != nil {
		return 0, err
	}
	return obj.Ref(), vm.initCollator(obj.Ref(), locales, options, method)
}

func (vm *VM) initCollator(objRef uint32, localesArg, optionsArg value.Value, method string) error {
	requested, err := vm.canonicalizeLocaleList(localesArg)
	if err != nil {
		return err
	}
	optsRef, err := vm.coerceOptionsToObject(optionsArg, method)
	if err != nil {
		return err
	}
	// Read order: usage, localeMatcher, collation, numeric, caseFirst, sensitivity, ignorePunctuation.
	usage, _, err := vm.getEnumOption(optsRef, "usage", []string{"sort", "search"}, "sort")
	if err != nil {
		return err
	}
	if _, _, err := vm.getEnumOption(optsRef, "localeMatcher", []string{"lookup", "best fit"}, "best fit"); err != nil {
		return err
	}
	collationOpt, collationSet, err := vm.nfGetStringOption(optsRef, "collation")
	if err != nil {
		return err
	}
	if collationSet && !isWellFormedCollation(collationOpt) {
		return vm.throwRange("invalid collation: " + collationOpt)
	}
	numeric, numericSet, err := vm.getBoolOption(optsRef, "numeric")
	if err != nil {
		return err
	}
	caseFirst, caseFirstSet, err := vm.getEnumOption(optsRef, "caseFirst", []string{"upper", "lower", "false"}, "false")
	if err != nil {
		return err
	}
	sensitivity, _, err := vm.getEnumOption(optsRef, "sensitivity", []string{"base", "accent", "case", "variant"}, "variant")
	if err != nil {
		return err
	}
	ignorePunct, ignorePunctSet, err := vm.getBoolOption(optsRef, "ignorePunctuation")
	if err != nil {
		return err
	}

	// ResolveLocale over [[RelevantExtensionKeys]] = « "co", "kf", "kn" »: the resolved locale carries a
	// key only when it was APPLIED.
	base, _ := vm.intlLookupMatcher(requested, intlAvailCollation)
	numericOpt := "false"
	if numeric {
		numericOpt = "true"
	}
	locale, resolved := vm.resolveLocaleKeys(requested, intlAvailCollation, []intlExtKey{
		{key: "co", dflt: "", opt: collationOpt, optSet: collationSet,
			supports: func(co string) bool { return usage == "sort" && localeSupportsCollation(base, co) }},
		{key: "kf", dflt: "false", opt: caseFirst, optSet: caseFirstSet,
			supports: func(v string) bool { return v == "false" || v == "lower" || v == "upper" }},
		{key: "kn", dflt: "false", opt: numericOpt, optSet: numericSet,
			supports: func(v string) bool { return v == "false" || v == "true" }},
	})
	collation := resolved["co"]
	if collation == "" { // r.[[co]] is null ⇒ the locale's default collation
		collation = "default"
	}
	caseFirst = resolved["kf"]
	numeric = resolved["kn"] == "true"
	if !ignorePunctSet && strings.HasPrefix(base, "th") { // CLDR: Thai defaults ignorePunctuation to true
		ignorePunct = true
	}

	strs := map[string]string{colLocale: locale, colUsage: usage, colSensitivity: sensitivity, colCollation: collation, colCaseFirst: caseFirst}
	for k, s := range strs {
		sv, e := vm.AllocString(s)
		if e != nil {
			return e
		}
		if e := vm.setSlot(objRef, k, sv); e != nil {
			return e
		}
	}
	if err := vm.setSlot(objRef, colNumeric, boolValue(numeric)); err != nil {
		return err
	}
	if err := vm.setSlot(objRef, colIgnorePunct, boolValue(ignorePunct)); err != nil {
		return err
	}
	return vm.setSlot(objRef, colBrand, value.True)
}

func boolValue(b bool) value.Value {
	if b {
		return value.True
	}
	return value.False
}

// cldrCollations maps a CLDR locale to the alternate collations x/text ships a tailoring for. It is
// read off collate.Supported(), which lists those tailorings as "-u-co-…" tags (de-u-co-phonebk,
// zh-u-co-stroke, zh-Hant-u-co-pinyin, ln-u-co-phonetic, fi/sv-u-co-standard) — real data, so an
// unsupported collation identifier can be told apart from a supported one without a hand-written list.
var cldrCollations = func() map[string]map[string]bool {
	m := map[string]map[string]bool{}
	add := func(loc, co string) {
		if m[loc] == nil {
			m[loc] = map[string]bool{}
		}
		m[loc][co] = true
	}
	for _, t := range collate.Supported() {
		s := t.String()
		i := strings.Index(s, "-u-co-")
		if i < 0 {
			continue
		}
		loc, co := s[:i], s[i+len("-u-co-"):]
		add(loc, co)
		// A tailoring listed under a refined tag also belongs to the bare language: the per-locale
		// collation table x/text uses is selected by its OWN matcher from the whole tag, so "zh" and
		// "zh-Hant" draw on the same data set (the same argument intlAvailableLocale rests on).
		// Without this, "zh" would report no pinyin tailoring even though asking for it works.
		if j := strings.IndexByte(loc, '-'); j > 0 {
			add(loc[:j], co)
		}
	}
	return m
}()

// rootCollations are the collation types CLDR defines in ROOT ("emoji", "eor"), so every locale has
// them; collate.Supported() lists only per-locale tailorings and omits them. Collator's
// localeSupportsCollation, AvailableCollations and collationsOfLocale must agree on this baseline
// (intl402/Intl/supportedValuesOf/collations-accepted-by-Collator.js checks both directions).
var rootCollations = map[string]bool{"emoji": true, "eor": true}

// availableCollations is AvailableCollations( ) backing supportedValuesOf("collation"): the root
// collations plus every collation type some locale has a tailoring for, minus the two the "co" key
// can never take.
var availableCollations = func() []string {
	seen := map[string]bool{}
	var out []string
	add := func(co string) {
		if co == "standard" || co == "search" || seen[co] {
			return
		}
		seen[co] = true
		out = append(out, co)
	}
	for co := range rootCollations {
		add(co)
	}
	for _, m := range cldrCollations {
		for co := range m {
			add(co)
		}
	}
	sort.Strings(out)
	return out
}()

// localeSupportsCollation walks base and its truncations the way BestAvailableLocale does, looking
// for a tailoring of collation `co`. "standard" and "search" are never selectable values of the "co"
// key even though x/text lists fi-u-co-standard / sv-u-co-standard as tailorings.
func localeSupportsCollation(base, co string) bool {
	if co == "" || co == "standard" || co == "search" {
		return false
	}
	if rootCollations[co] { // defined in root: available in every locale
		return true
	}
	for t := base; ; {
		if cldrCollations[t][co] {
			return true
		}
		i := strings.LastIndexByte(t, '-')
		if i < 0 {
			return false
		}
		t = t[:i]
	}
}

// colAltShifted is UTS-35 alternate=shifted: the variable collation elements (whitespace and
// punctuation, CLDR's default maxVariable) become ignorable at levels one through three, which is
// exactly what Intl's ignorePunctuation asks for. x/text reaches that handling only through the
// -u-ka- keyword, so the knob is an OptionsFromTag on a keyword-only tag rather than a named Option.
var colAltShifted = collate.OptionsFromTag(language.MustParse("und-u-ka-shifted"))

// stripCombiningMarks decomposes s and drops its non-spacing marks. It exists for the "case"
// sensitivity: that level asks for base-letter + case comparison with accents ignored, and x/text's
// case level is computed over EVERY collation element including the ones a combining mark
// contributes — so "Aa" and "Aã" differ on the case level purely because one has an extra element,
// even with the secondary level ignored. Removing the marks first leaves x/text comparing the case
// of the base letters only, which is what the level means.
func stripCombiningMarks(s string) string {
	d := norm.NFD.String(s)
	var b strings.Builder
	b.Grow(len(d))
	for _, r := range d {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// colOptions are the resolved options a comparison depends on.
type colOptions struct {
	locale, usage, sensitivity string
	ignorePunct, numeric       bool
}

// colCache holds the collators built for each colOptions: building one parses the locale and copies
// its table, too much for every comparison of a sort. A program can make any number of option sets,
// so the cache starts over past colCacheMax.
type colCache struct {
	m    map[colOptions]*collate.Collator
	keys collate.Buffer
}

const colCacheMax = 64

func (c *colCache) collator(o colOptions) *collate.Collator {
	if col, ok := c.m[o]; ok {
		return col
	}
	tag, err := language.Parse(o.locale)
	if err != nil {
		tag = language.English
	}
	// usage:"search" asks for the locale's CLDR search collation. x/text ships none, so German, whose
	// search tailoring equates ä/ö/ü/ß with ae/oe/ue/ss like the phonebook tailoring, is special-cased;
	// other locales fall back to sort order. Widening this needs CLDR's collation XML.
	if o.usage == "search" {
		if b, c := tag.Base(); c > language.No && b.String() == "de" {
			if t, terr := tag.SetTypeForKey("co", "phonebk"); terr == nil {
				tag = t
			}
		}
	}
	var opts []collate.Option
	switch o.sensitivity {
	case "base":
		opts = append(opts, collate.IgnoreCase, collate.IgnoreDiacritics, collate.IgnoreWidth)
	case "accent":
		opts = append(opts, collate.IgnoreCase, collate.IgnoreWidth)
	case "case":
		opts = append(opts, collate.IgnoreDiacritics, collate.IgnoreWidth)
	}
	if o.ignorePunct {
		opts = append(opts, colAltShifted)
	}
	if o.numeric {
		opts = append(opts, collate.Numeric)
	}
	if c.m == nil || len(c.m) >= colCacheMax {
		c.m = map[colOptions]*collate.Collator{}
	}
	col := collate.New(tag, opts...)
	c.m[o] = col
	return col
}

// colCompareStrings returns -1/0/1 for the two strings under this collator's resolved options.
func (vm *VM) colCompareStrings(ref uint32, x, y string) int {
	o := colOptions{
		locale:      vm.slotStr(ref, colLocale, "en-US"),
		usage:       vm.slotStr(ref, colUsage, "sort"),
		sensitivity: vm.slotStr(ref, colSensitivity, "variant"),
	}
	if v, ok := vm.getSlot(ref, colIgnorePunct); ok && v == value.True {
		o.ignorePunct = true
	}
	if v, ok := vm.getSlot(ref, colNumeric); ok && v == value.True {
		o.numeric = true
	}
	if o.sensitivity == "case" {
		x, y = stripCombiningMarks(x), stripCombiningMarks(y)
	}
	col := vm.collators.collator(o)
	if !o.ignorePunct {
		return col.CompareString(x, y)
	}
	// x/text's Compare skips the primary level under alternate=shifted (its "TODO: handle shifted"),
	// so every pair of letters compares equal there; the sort keys it builds do apply the primaries.
	c := &vm.collators
	c.keys.Reset()
	return bytes.Compare(col.KeyFromString(&c.keys, x), col.KeyFromString(&c.keys, y))
}

func hostColCompareGetter(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisCol(this, "get Intl.Collator.prototype.compare")
	if err != nil {
		return value.Undefined, err
	}
	if bf, ok := vm.getSlot(ref, colBound); ok {
		return bf, nil
	}
	// The bound compare function (10.3.3.1): an anonymous length-2 built-in bound over the realm's shared
	// hostColBoundCompare, its [[Collator]] the bound argument (boundhost.go). It carries no brand slot:
	// it is not a Collator, and Intl.Collator.prototype methods must refuse it.
	bound, err := vm.newBoundHost(bhCollatorCompare, 2, this)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.setSlot(ref, colBound, bound); err != nil {
		return value.Undefined, err
	}
	return bound, nil
}

// hostColBoundCompare is the bound compare function's body: ToString both arguments and compare them
// under the Collator's options. Bound argument: the Collator; the caller's (x, y) follow it.
func hostColBoundCompare(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	col := arg(args, 0)
	x, err := vm.toStringErr(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	y, err := vm.toStringErr(arg(args, 2))
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(float64(vm.colCompareStrings(col.Ref(), x, y))), nil
}

func hostColResolvedOptions(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisCol(this, "Intl.Collator.prototype.resolvedOptions")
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
	// Order: locale, usage, sensitivity, ignorePunctuation, collation, numeric, caseFirst.
	for _, p := range [][2]string{{"locale", colLocale}, {"usage", colUsage}, {"sensitivity", colSensitivity},
		{"ignorePunctuation", colIgnorePunct}, {"collation", colCollation}, {"numeric", colNumeric}, {"caseFirst", colCaseFirst}} {
		if v, ok := vm.getSlot(ref, p[1]); ok {
			if err := set(p[0], v); err != nil {
				return value.Undefined, err
			}
		}
	}
	return out, nil
}

// isWellFormedCollation reports whether s is a UTS-35 type identifier: one or more 3–8 alphanumeric
// subtags joined by '-'. "standard"/"search" are syntactically valid but rejected by the caller.
func isWellFormedCollation(s string) bool {
	if s == "" {
		return false
	}
	for _, sub := range strings.Split(s, "-") {
		if len(sub) < 3 || len(sub) > 8 {
			return false
		}
		for i := 0; i < len(sub); i++ {
			c := sub[i]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
				return false
			}
		}
	}
	return true
}
