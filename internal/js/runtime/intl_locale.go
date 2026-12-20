package runtime

import (
	"sort"
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

// Intl.Locale (ECMA-402). The instance is an ordinary object carrying its resolved fields in private
// slots. canonicalizeUnicodeLocale is a hand-written Unicode BCP-47 locale-id parser/canonicalizer:
// x/text/language drops variant subtags and won't do the structure-preserving -u-extension
// canonicalization the spec requires. CLDR aliases and likely subtags live in intl_canonicalize.go and
// intl_likely_subtags.go.

const (
	localeTagSlot     = "\x00Locale" // also the brand: presence ⇒ [[InitializedLocale]]
	localeLangSlot    = "\x00loc.language"
	localeScriptSlot  = "\x00loc.script"
	localeRegionSlot  = "\x00loc.region"
	localeBaseSlot    = "\x00loc.baseName"
	localeVarSlot     = "\x00loc.variants"
	localeCalSlot     = "\x00loc.calendar"
	localeCollSlot    = "\x00loc.collation"
	localeFwSlot      = "\x00loc.firstDayOfWeek"
	localeHcSlot      = "\x00loc.hourCycle"
	localeKfSlot      = "\x00loc.caseFirst"
	localeNuSlot      = "\x00loc.numberingSystem"
	localeNumericSlot = "\x00loc.numeric"
)

func (vm *VM) installLocale(intlObj value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.localeProto = proto.Ref()
	fn, err := vm.DefineHostFunc(hostLocaleCtor)
	if err != nil {
		return err
	}
	vm.localeCtor = fn
	if err := vm.setFuncName(fn.Ref(), "Locale"); err != nil {
		return err
	}
	if err := vm.setFuncLength(fn.Ref(), 1); err != nil {
		return err
	}
	protoKey, err := vm.internPropKey("prototype")
	if err != nil {
		return err
	}
	if err := vm.defineOwnProp(fn.Ref(), protoKey, proto, 0); err != nil { // .prototype flags 0
		return err
	}
	if err := vm.setProtoCtor(proto, fn); err != nil {
		return err
	}
	if err := vm.setToStringTag(proto.Ref(), "Intl.Locale"); err != nil {
		return err
	}
	if err := vm.installGetters(proto.Ref(), map[string]HostFunc{
		"baseName":        localeStringGetter(localeBaseSlot, "get Intl.Locale.prototype.baseName"),
		"language":        localeStringGetter(localeLangSlot, "get Intl.Locale.prototype.language"),
		"script":          localeStringGetter(localeScriptSlot, "get Intl.Locale.prototype.script"),
		"region":          localeStringGetter(localeRegionSlot, "get Intl.Locale.prototype.region"),
		"variants":        localeStringGetter(localeVarSlot, "get Intl.Locale.prototype.variants"),
		"calendar":        localeStringGetter(localeCalSlot, "get Intl.Locale.prototype.calendar"),
		"collation":       localeStringGetter(localeCollSlot, "get Intl.Locale.prototype.collation"),
		"firstDayOfWeek":  localeStringGetter(localeFwSlot, "get Intl.Locale.prototype.firstDayOfWeek"),
		"hourCycle":       localeStringGetter(localeHcSlot, "get Intl.Locale.prototype.hourCycle"),
		"caseFirst":       localeStringGetter(localeKfSlot, "get Intl.Locale.prototype.caseFirst"),
		"numberingSystem": localeStringGetter(localeNuSlot, "get Intl.Locale.prototype.numberingSystem"),
		"numeric":         hostLocaleNumeric,
	}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"toString": hostLocaleToString,
		"maximize": hostLocaleMaximize,
		"minimize": hostLocaleMinimize,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"toString": 0, "maximize": 0, "minimize": 0}); err != nil {
		return err
	}
	if err := vm.installLocaleInfo(proto); err != nil {
		return err
	}
	return vm.setHidden(intlObj, "Locale", fn)
}

// ── instance slot helpers ───────────────────────────────────────────────────────────

func (vm *VM) setLocaleSlot(objRef uint32, slot string, v value.Value) error {
	k, err := vm.internPropKey(slot)
	if err != nil {
		return err
	}
	return vm.addPrivate(objRef, k, v)
}

func (vm *VM) localeSlot(objRef uint32, slot string) (value.Value, bool) {
	k, err := vm.internPropKey(slot)
	if err != nil {
		return value.Undefined, false
	}
	if box, ok := vm.privateEntry(objRef, k); ok {
		return vm.readBox(box), true
	}
	return value.Undefined, false
}

// isLocaleObject reports whether v is an Intl.Locale instance ([[InitializedLocale]]).
func (vm *VM) isLocaleObject(v value.Value) bool {
	if !v.IsObjectLike() {
		return false
	}
	_, ok := vm.localeSlot(v.Ref(), localeTagSlot)
	return ok
}

// localeTagOf returns the (already-canonical) [[Locale]] tag of a Locale instance.
func (vm *VM) localeTagOf(v value.Value) (string, bool) {
	if !v.IsObjectLike() {
		return "", false
	}
	if t, ok := vm.localeSlot(v.Ref(), localeTagSlot); ok {
		return vm.strContentBE(t.Ref()), true
	}
	return "", false
}

func (vm *VM) thisLocale(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if _, ok := vm.localeSlot(this.Ref(), localeTagSlot); ok {
			return this.Ref(), nil
		}
	}
	return 0, vm.incompatibleReceiver(strings.TrimPrefix(method, "get "), this) // V8 names a getter without "get"
}

func localeStringGetter(slot, method string) HostFunc {
	return func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
		ref, err := vm.thisLocale(this, method)
		if err != nil {
			return value.Undefined, err
		}
		if v, ok := vm.localeSlot(ref, slot); ok {
			return v, nil
		}
		return value.Undefined, nil
	}
}

func hostLocaleNumeric(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisLocale(this, "get Intl.Locale.prototype.numeric")
	if err != nil {
		return value.Undefined, err
	}
	if v, ok := vm.localeSlot(ref, localeNumericSlot); ok {
		return v, nil
	}
	return value.False, nil
}

func hostLocaleToString(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisLocale(this, "Intl.Locale.prototype.toString")
	if err != nil {
		return value.Undefined, err
	}
	v, _ := vm.localeSlot(ref, localeTagSlot)
	return v, nil
}

// maximize/minimize run the CLDR likely-subtags algorithms (intl_likely_subtags.go) over the parsed
// language id and rebuild the Locale from the result; variants and extensions ride along untouched.
func hostLocaleMaximize(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.localeLikely(this, "Intl.Locale.prototype.maximize", (*uLocale).maximize)
}
func hostLocaleMinimize(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.localeLikely(this, "Intl.Locale.prototype.minimize", (*uLocale).minimize)
}

func (vm *VM) localeLikely(this value.Value, method string, apply func(*uLocale)) (value.Value, error) {
	ref, err := vm.thisLocale(this, method)
	if err != nil {
		return value.Undefined, err
	}
	tag, _ := vm.localeSlot(ref, localeTagSlot)
	src := vm.strContentBE(tag.Ref())
	l, ok := canonicalizeUnicodeLocale(src)
	if !ok {
		// The stored tag is already canonical, so this cannot normally fail; fall back to re-wrapping it
		// rather than inventing an error the spec does not have.
		return vm.newLocaleFromTag(src)
	}
	apply(l)
	return vm.newLocaleFromTag(l.compose())
}
func (vm *VM) localeFromThis(this value.Value, method string) (value.Value, error) {
	ref, err := vm.thisLocale(this, method)
	if err != nil {
		return value.Undefined, err
	}
	tag, _ := vm.localeSlot(ref, localeTagSlot)
	return vm.newLocaleFromTag(vm.strContentBE(tag.Ref()))
}

// ── constructor ─────────────────────────────────────────────────────────────────────

func hostLocaleCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	nt := vm.hostNewTarget
	if !nt.IsFunction() {
		return value.Undefined, vm.throwType("Constructor Intl.Locale requires 'new'")
	}
	obj, err := vm.ordinaryCreateFromConstructor(nt, vm.localeCtor)
	if err != nil {
		return value.Undefined, err
	}
	tagArg := arg(args, 0)

	// tag must be a String or Object (Locale instance ⇒ its [[Locale]]; else ? ToString).
	var tagStr string
	switch {
	case tagArg.IsObjectLike():
		if t, ok := vm.localeSlot(tagArg.Ref(), localeTagSlot); ok {
			tagStr = vm.strContentBE(t.Ref())
		} else {
			s, err := vm.toStringErr(tagArg)
			if err != nil {
				return value.Undefined, err
			}
			tagStr = s
		}
	case tagArg.IsString() || tagArg.IsStringConst():
		s, err := vm.toStringErr(tagArg)
		if err != nil {
			return value.Undefined, err
		}
		tagStr = s
	default:
		return value.Undefined, vm.throwType(localeNotEmpty)
	}

	optsRef, err := vm.coerceOptionsToObject(arg(args, 1), "Intl.Locale")
	if err != nil {
		return value.Undefined, err
	}
	if tagStr == "" {
		return value.Undefined, vm.throwRange(localeNotEmpty)
	}
	lc, ok := canonicalizeUnicodeLocale(tagStr)
	if !ok {
		return value.Undefined, vm.throwRange(localeBadParameters)
	}
	lc.canonicalizeAliases() // ApplyOptionsToTag step 5: CanonicalizeUnicodeLocaleId(tag) before the options

	// ApplyOptionsToTag — language/script/region/variants overrides (read in spec order).
	if s, set, err := vm.localeStringOption(optsRef, "language"); err != nil {
		return value.Undefined, err
	} else if set {
		if !isLangSubtag(s) {
			return value.Undefined, vm.throwRange(localeBadParameters)
		}
		lc.lang = strings.ToLower(s)
	}
	if s, set, err := vm.localeStringOption(optsRef, "script"); err != nil {
		return value.Undefined, err
	} else if set {
		if !isScript(s) {
			return value.Undefined, vm.throwRange(localeBadParameters)
		}
		lc.script = titleCase(s)
	}
	if s, set, err := vm.localeStringOption(optsRef, "region"); err != nil {
		return value.Undefined, err
	} else if set {
		if !isRegion(s) {
			return value.Undefined, vm.throwRange(localeBadParameters)
		}
		lc.region = strings.ToUpper(s)
	}
	// ECMA-402 reads variants here; V8 ships it behind --js-intl-locale-variants, so node ignores the
	// option, test262 does not.
	if s, set, err := vm.localeStringOption(optsRef, "variants"); err != nil {
		return value.Undefined, err
	} else if set {
		vs, vok := parseVariants(s)
		if !vok {
			return value.Undefined, vm.throwRange(localeBadParameters)
		}
		lc.variants = vs
	}

	lc.canonicalizeAliases() // ApplyOptionsToTag step 10: canonicalize AGAIN, now over the overrides

	// ApplyUnicodeExtensionToTag — the relevant -u- keyword overrides.
	if err := vm.localeTypeOption(optsRef, "calendar", "ca", lc); err != nil {
		return value.Undefined, err
	}
	if err := vm.localeTypeOption(optsRef, "collation", "co", lc); err != nil {
		return value.Undefined, err
	}
	// firstDayOfWeek is read HERE — after "collation", before "hourCycle" (Intl.Locale steps 21-23).
	// The value is ToString'd like any other string option, then WeekdayToString maps the weekday
	// NUMBERS onto the -u-fw- type spelling; anything else is passed through and only has to be a
	// well-formed `type` (so "primidi" is accepted and "mo" is a RangeError).
	if s, set, err := vm.localeStringOption(optsRef, "firstDayOfWeek"); err != nil {
		return value.Undefined, err
	} else if set {
		s = weekdayToString(s)
		if !isUnicodeType(s) {
			return value.Undefined, vm.throwRange(localeBadParameters)
		}
		lc.setKeyword("fw", strings.ToLower(s))
	}
	if s, set, err := vm.localeEnumOption(optsRef, "hourCycle", []string{"h11", "h12", "h23", "h24"}); err != nil {
		return value.Undefined, err
	} else if set {
		lc.setKeyword("hc", s)
	}
	if s, set, err := vm.localeEnumOption(optsRef, "caseFirst", []string{"upper", "lower", "false"}); err != nil {
		return value.Undefined, err
	} else if set {
		lc.setKeyword("kf", s)
	}
	if v, err := vm.getMember(optsRef, "numeric"); err != nil {
		return value.Undefined, err
	} else if v != value.Undefined {
		if vm.toBoolean(v) {
			lc.setKeyword("kn", "")
		} else {
			lc.setKeyword("kn", "false")
		}
	}
	if err := vm.localeTypeOption(optsRef, "numberingSystem", "nu", lc); err != nil {
		return value.Undefined, err
	}
	// InsertUnicodeExtensionAndCanonicalize: the keyword values that came from the options bag still
	// have to go through the -u- type aliases (calendar "islamicc" is stored as "islamic-civil").
	lc.canonicalizeAliases()

	if err := vm.storeLocale(obj.Ref(), lc); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// V8's Intl.Locale messages (kLocaleNotEmpty, kLocaleBadParameters).
const (
	localeNotEmpty      = "First argument to Intl.Locale constructor can't be empty or missing"
	localeBadParameters = "Incorrect locale information provided"
)

// newLocaleFromTag builds a fresh Locale instance (proto = %Locale.prototype%) from a tag string —
// used by maximize/minimize.
func (vm *VM) newLocaleFromTag(tag string) (value.Value, error) {
	lc, ok := canonicalizeUnicodeLocale(tag)
	if !ok {
		return value.Undefined, vm.throwRange(localeBadParameters)
	}
	lc.canonicalizeAliases()
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.localeProto)
	if err := vm.storeLocale(obj.Ref(), lc); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// storeLocale writes the resolved fields of lc into obj's private slots.
func (vm *VM) storeLocale(objRef uint32, lc *uLocale) error {
	put := func(slot, s string) error {
		if s == "" {
			return nil
		}
		sv, err := vm.AllocString(s)
		if err != nil {
			return err
		}
		return vm.setLocaleSlot(objRef, slot, sv)
	}
	tag := lc.compose()
	if err := put(localeTagSlot, tag); err != nil {
		return err
	}
	if err := put(localeLangSlot, lc.lang); err != nil {
		return err
	}
	if err := put(localeScriptSlot, lc.script); err != nil {
		return err
	}
	if err := put(localeRegionSlot, lc.region); err != nil {
		return err
	}
	if err := put(localeBaseSlot, lc.baseName()); err != nil {
		return err
	}
	if err := put(localeVarSlot, strings.Join(lc.variants, "-")); err != nil {
		return err
	}
	// A relevant -u- keyword resolves to the substring UnicodeExtensionValue reads after the key, which
	// for a keyword with no type ("de-u-kf") is the EMPTY STRING: PRESENCE decides whether the slot exists.
	putKeyword := func(slot, key string) error {
		v, ok := lc.lookup(key)
		if !ok {
			return nil
		}
		sv, err := vm.AllocString(v)
		if err != nil {
			return err
		}
		return vm.setLocaleSlot(objRef, slot, sv)
	}
	if err := putKeyword(localeCalSlot, "ca"); err != nil {
		return err
	}
	if err := putKeyword(localeCollSlot, "co"); err != nil {
		return err
	}
	if err := putKeyword(localeFwSlot, "fw"); err != nil {
		return err
	}
	if err := putKeyword(localeHcSlot, "hc"); err != nil {
		return err
	}
	if err := putKeyword(localeKfSlot, "kf"); err != nil {
		return err
	}
	if err := putKeyword(localeNuSlot, "nu"); err != nil {
		return err
	}
	numeric := value.False
	if kn, ok := lc.lookup("kn"); ok && kn != "false" {
		numeric = value.True
	}
	return vm.setLocaleSlot(objRef, localeNumericSlot, numeric)
}

// ── option readers ──────────────────────────────────────────────────────────────────

func (vm *VM) localeStringOption(optsRef uint32, name string) (string, bool, error) {
	v, err := vm.getMember(optsRef, name)
	if err != nil {
		return "", false, err
	}
	if v == value.Undefined {
		return "", false, nil
	}
	s, err := vm.toStringErr(v)
	if err != nil {
		return "", false, err
	}
	return s, true, nil
}

func (vm *VM) localeEnumOption(optsRef uint32, name string, allowed []string) (string, bool, error) {
	s, set, err := vm.localeStringOption(optsRef, name)
	if err != nil || !set {
		return "", set, err
	}
	for _, a := range allowed {
		if s == a {
			return s, true, nil
		}
	}
	return "", false, vm.throwRange("Value " + s + " out of range for locale options property " + name)
}

func (vm *VM) localeTypeOption(optsRef uint32, name, key string, lc *uLocale) error {
	s, set, err := vm.localeStringOption(optsRef, name)
	if err != nil || !set {
		return err
	}
	if !isUnicodeType(s) {
		return vm.throwRange(localeBadParameters)
	}
	lc.setKeyword(key, strings.ToLower(s))
	return nil
}

// ── Unicode locale id parse + canonicalize ──────────────────────────────────────────

type ukv struct{ key, val string }

type uLocale struct {
	lang     string
	script   string
	region   string
	variants []string // lowercase, sorted, unique
	uAttrs   []string // lowercase, sorted, unique
	uKeys    []ukv    // first-wins on duplicate key
	tLang    *uLocale // -t- transformed extension's tlang (a unicode_language_id), nil when absent
	tFields  []ukv    // -t- tfields: tkey → tvalue, sorted by key
	others   map[byte]string
	private  string // private-use tokens after -x- (lowercased)
}

func (l *uLocale) setKeyword(key, val string) {
	for i := range l.uKeys {
		if l.uKeys[i].key == key {
			l.uKeys[i].val = val
			return
		}
	}
	l.uKeys = append(l.uKeys, ukv{key, val})
}

func (l *uLocale) lookup(key string) (string, bool) {
	for _, k := range l.uKeys {
		if k.key == key {
			return k.val, true
		}
	}
	return "", false
}

func (l *uLocale) baseName() string {
	parts := []string{l.lang}
	if l.script != "" {
		parts = append(parts, l.script)
	}
	if l.region != "" {
		parts = append(parts, l.region)
	}
	parts = append(parts, l.variants...)
	return strings.Join(parts, "-")
}

func (l *uLocale) compose() string {
	parts := []string{l.baseName()}
	// Extensions sorted by singleton in US-ASCII order; -x- private use always last.
	type ext struct {
		letter byte
		text   string
	}
	var exts []ext
	for letter, text := range l.others {
		exts = append(exts, ext{letter, string(letter) + "-" + text})
	}
	if t := l.composeTransformExt(); t != "" {
		exts = append(exts, ext{'t', t})
	}
	if u := l.composeUnicodeExt(); u != "" {
		exts = append(exts, ext{'u', u})
	}
	sort.Slice(exts, func(i, j int) bool { return exts[i].letter < exts[j].letter })
	for _, e := range exts {
		parts = append(parts, e.text)
	}
	if l.private != "" {
		parts = append(parts, "x-"+l.private)
	}
	return strings.Join(parts, "-")
}

func (l *uLocale) composeUnicodeExt() string {
	if len(l.uAttrs) == 0 && len(l.uKeys) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("u")
	for _, a := range l.uAttrs {
		b.WriteString("-")
		b.WriteString(a)
	}
	keys := append([]ukv(nil), l.uKeys...)
	sort.Slice(keys, func(i, j int) bool { return keys[i].key < keys[j].key })
	for _, k := range keys {
		b.WriteString("-")
		b.WriteString(k.key)
		v := k.val
		if v == "true" { // a keyword value of "true" canonicalizes to empty
			v = ""
		}
		if v != "" {
			b.WriteString("-")
			b.WriteString(v)
		}
	}
	return b.String()
}

// composeTransformExt renders the -t- extension: the tlang (a full unicode_language_id, lowercase in
// this position) followed by the tfields in tkey order. Unlike a -u- keyword, a tvalue of "true" is
// NOT elided — tkey must be followed by tvalue, so "-t-m0-true" has no shorter spelling.
func (l *uLocale) composeTransformExt() string {
	if l.tLang == nil && len(l.tFields) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("t")
	if l.tLang != nil {
		b.WriteString("-")
		b.WriteString(strings.ToLower(l.tLang.baseName()))
	}
	fields := append([]ukv(nil), l.tFields...)
	sort.Slice(fields, func(i, j int) bool { return fields[i].key < fields[j].key })
	for _, f := range fields {
		b.WriteString("-")
		b.WriteString(f.key)
		b.WriteString("-")
		b.WriteString(f.val)
	}
	return b.String()
}

// canonicalizeUnicodeLocale parses + canonicalizes a Unicode BCP-47 locale identifier. Returns ok=false
// for a structurally invalid tag (IsStructurallyValidLanguageTag failure ⇒ RangeError).
func canonicalizeUnicodeLocale(tag string) (*uLocale, bool) {
	if tag == "" {
		return nil, false
	}
	toks := strings.Split(tag, "-")
	for _, t := range toks {
		if t == "" { // empty subtag (leading/trailing/double hyphen)
			return nil, false
		}
	}
	l := &uLocale{others: map[byte]string{}}
	i := 0

	// unicode_language_id: language [script] [region] variants*
	if !isLangSubtag(toks[0]) {
		return nil, false
	}
	l.lang = strings.ToLower(toks[0])
	i++
	if i < len(toks) && isScript(toks[i]) {
		l.script = titleCase(toks[i])
		i++
	}
	if i < len(toks) && isRegion(toks[i]) {
		l.region = strings.ToUpper(toks[i])
		i++
	}
	seenVar := map[string]bool{}
	for i < len(toks) && isVariant(toks[i]) {
		v := strings.ToLower(toks[i])
		if seenVar[v] {
			return nil, false // duplicate variant
		}
		seenVar[v] = true
		l.variants = append(l.variants, v)
		i++
	}
	sort.Strings(l.variants)

	// extensions + private use
	seenSingleton := map[byte]bool{}
	for i < len(toks) {
		tok := toks[i]
		if len(tok) != 1 { // expected a singleton here
			return nil, false
		}
		s := tok[0] | 0x20 // lowercase
		if !((s >= 'a' && s <= 'z') || (s >= '0' && s <= '9')) {
			return nil, false
		}
		if seenSingleton[s] {
			return nil, false // duplicate singleton
		}
		seenSingleton[s] = true
		i++
		switch s {
		case 'x':
			var pu []string
			for i < len(toks) {
				if !isAlnum(toks[i], 1, 8) {
					return nil, false
				}
				pu = append(pu, strings.ToLower(toks[i]))
				i++
			}
			if len(pu) == 0 {
				return nil, false
			}
			l.private = strings.Join(pu, "-")
		case 'u':
			start := i
			for i < len(toks) && isAttribute(toks[i]) {
				a := strings.ToLower(toks[i])
				if !contains(l.uAttrs, a) {
					l.uAttrs = append(l.uAttrs, a)
				}
				i++
			}
			sort.Strings(l.uAttrs)
			for i < len(toks) && isUKey(toks[i]) {
				key := strings.ToLower(toks[i])
				i++
				var vals []string
				for i < len(toks) && isUnicodeTypeSubtag(toks[i]) {
					vals = append(vals, strings.ToLower(toks[i]))
					i++
				}
				val := strings.Join(vals, "-")
				if _, dup := l.lookup(key); !dup { // first occurrence wins
					l.uKeys = append(l.uKeys, ukv{key, val})
				}
			}
			if i == start { // -u- with no attributes and no keywords is invalid
				return nil, false
			}
		case 't':
			// transformed_extensions = "t" ( tlang tfield* | tfield+ ), where
			//   tlang  = unicode_language_id (no extlang)
			//   tfield = tkey tvalue, tkey = alpha digit, tvalue = (alphanum{3,8})+
			start := i
			if i < len(toks) && !isTKey(toks[i]) {
				tl := &uLocale{}
				if !isLangSubtag(toks[i]) {
					return nil, false
				}
				tl.lang = strings.ToLower(toks[i])
				i++
				if i < len(toks) && isScript(toks[i]) {
					tl.script = titleCase(toks[i])
					i++
				}
				if i < len(toks) && isRegion(toks[i]) {
					tl.region = strings.ToUpper(toks[i])
					i++
				}
				seenTVar := map[string]bool{}
				for i < len(toks) && isVariant(toks[i]) {
					v := strings.ToLower(toks[i])
					if seenTVar[v] {
						return nil, false
					}
					seenTVar[v] = true
					tl.variants = append(tl.variants, v)
					i++
				}
				sort.Strings(tl.variants)
				l.tLang = tl
			}
			seenTKey := map[string]bool{}
			for i < len(toks) && isTKey(toks[i]) {
				key := strings.ToLower(toks[i])
				i++
				var vals []string
				for i < len(toks) && isAlnum(toks[i], 3, 8) {
					vals = append(vals, strings.ToLower(toks[i]))
					i++
				}
				if len(vals) == 0 || seenTKey[key] { // tkey must be followed by tvalue, and appear once
					return nil, false
				}
				seenTKey[key] = true
				l.tFields = append(l.tFields, ukv{key, strings.Join(vals, "-")})
			}
			if i == start { // -t- with neither a tlang nor a tfield
				return nil, false
			}
			if i < len(toks) && len(toks[i]) != 1 { // leftover junk that starts no new singleton
				return nil, false
			}
		default:
			var gg []string
			for i < len(toks) && isAlnum(toks[i], 2, 8) {
				gg = append(gg, strings.ToLower(toks[i]))
				i++
			}
			if len(gg) == 0 {
				return nil, false
			}
			l.others[s] = strings.Join(gg, "-")
		}
	}
	return l, true
}

func parseVariants(s string) ([]string, bool) {
	toks := strings.Split(s, "-")
	seen := map[string]bool{}
	var out []string
	for _, t := range toks {
		if !isVariant(t) {
			return nil, false
		}
		v := strings.ToLower(t)
		if seen[v] {
			return nil, false
		}
		seen[v] = true
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil, false
	}
	sort.Strings(out)
	return out, true
}

// ── subtag productions ──────────────────────────────────────────────────────────────

func isAlphaStr(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i] | 0x20
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

func isDigitStr(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isAlnumStr(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i] | 0x20
		if !((c >= 'a' && c <= 'z') || (s[i] >= '0' && s[i] <= '9')) {
			return false
		}
	}
	return true
}

func isAlnum(s string, min, max int) bool { return len(s) >= min && len(s) <= max && isAlnumStr(s) }

func isLangSubtag(s string) bool {
	n := len(s)
	return ((n >= 2 && n <= 3) || (n >= 5 && n <= 8)) && isAlphaStr(s)
}
func isScript(s string) bool { return len(s) == 4 && isAlphaStr(s) }
func isRegion(s string) bool {
	return (len(s) == 2 && isAlphaStr(s)) || (len(s) == 3 && isDigitStr(s))
}
func isVariant(s string) bool {
	if len(s) >= 5 && len(s) <= 8 && isAlnumStr(s) {
		return true
	}
	return len(s) == 4 && s[0] >= '0' && s[0] <= '9' && isAlnumStr(s)
}

// startsWithUnicodeLanguageID is V8's IsStructurallyValidLanguageTag (JSLocale::
// StartsWithUnicodeLanguageId): a unicode_language_id up to the first singleton, where a trailing
// "-" adds no subtag.
func startsWithUnicodeLanguageID(tag string) bool {
	if tag == "" {
		return false
	}
	toks := strings.Split(strings.TrimSuffix(tag, "-"), "-")
	if !isLangSubtag(toks[0]) {
		return false
	}
	singleton := func(s string) bool { return len(s) == 1 && isAlnumStr(s) }
	if len(toks) == 1 || singleton(toks[1]) {
		return true
	}
	i := 1
	if isScript(toks[i]) {
		if i++; i == len(toks) {
			return true
		}
	}
	if isRegion(toks[i]) {
		i++
	}
	for ; i < len(toks); i++ {
		if singleton(toks[i]) {
			return true
		}
		if !isVariant(toks[i]) {
			return false
		}
	}
	return true
}

// isUKey: a Unicode extension key is `alphanum alpha` — the SECOND char must be a letter (so a key like
// "a1" or "0x" is not a key; a type subtag or invalid). The first char may be a digit.
func isUKey(s string) bool {
	if len(s) != 2 {
		return false
	}
	c0, c1 := s[0]|0x20, s[1]|0x20
	return ((c0 >= 'a' && c0 <= 'z') || (s[0] >= '0' && s[0] <= '9')) && c1 >= 'a' && c1 <= 'z'
}

// isTKey: a transformed-extension key is `alpha digit` (m0, k0, d0, …) — unlike a -u- key, whose
// letter is the SECOND character.
func isTKey(s string) bool {
	if len(s) != 2 {
		return false
	}
	c := s[0] | 0x20
	return c >= 'a' && c <= 'z' && s[1] >= '0' && s[1] <= '9'
}

func isAttribute(s string) bool { return isAlnum(s, 3, 8) }
func isUnicodeTypeSubtag(s string) bool {
	return isAlnum(s, 3, 8) && !isUKey(s) // a 2-char token starts the next keyword
}

// isUnicodeType validates a full -u- keyword value option (one or more type subtags joined by "-").
func isUnicodeType(s string) bool {
	for _, t := range strings.Split(s, "-") {
		if !isAlnum(t, 3, 8) {
			return false
		}
	}
	return s != ""
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func titleCase(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
}
