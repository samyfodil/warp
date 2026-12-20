package runtime

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/value"
)

// Intl.ListFormat (ECMA-402). The list patterns are the pinned CLDR's (intl_lf_cldr_data.go,
// gen/cldrlists).

const (
	lfLocale = "\x00lf.locale"
	lfType   = "\x00lf.type"
	lfStyle  = "\x00lf.style"
	lfBrand  = "\x00lf.brand"
)

// listPatterns are a type and style's four CLDR list patterns, each holding {0} and {1} once: a
// two-item list is pair(a, b), a longer one end(…middle(start(a, b), c)…, z), as ICU's
// ListFormatter nests them ("{0}ን {1}ን" puts text after the item, not only between).
type listPatterns struct{ pair, start, middle, end string }

// lfCLDRLocale is one locale's list patterns per type and style, slot lfSlot; a slot whose bit is
// clear in has is not given (a regional locale holds only what differs from its base).
type lfCLDRLocale struct {
	has      uint16
	patterns [9]listPatterns
}

// lfSlot is the slot of a type and style: type major (conjunction, disjunction, unit), then long,
// short, narrow.
func lfSlot(typ, style string) int {
	slot := 0
	switch typ {
	case "disjunction":
		slot = 3
	case "unit":
		slot = 6
	}
	switch style {
	case "short":
		slot++
	case "narrow":
		slot += 2
	}
	return slot
}

// listPatternsFor is the patterns the resolved locale lists with, the first of its lookup chain's
// that gives them; root gives every slot.
func listPatternsFor(locale, typ, style string) listPatterns {
	slot := lfSlot(typ, style)
	for _, t := range cldrLookupTags(locale) {
		if d, ok := lfCLDRLocales.get(t); ok && d.has&(1<<slot) != 0 {
			return d.patterns[slot]
		}
	}
	d, _ := lfCLDRLocales.get("und")
	return d.patterns[slot]
}

// lfContextual is ICU's contextual list patterns (listformatter.cpp), which apply to the two-item and
// end patterns: Spanish "y" is "e" before an "i" sound and "o" is "u" before an "o" sound, and Hebrew
// "ו" takes a hyphen before a word not in Hebrew script; next is the pattern's {1}.
func lfContextual(lang, pattern, next string) string {
	switch {
	case lang == "es" && pattern == "{0} y {1}" && lfBeforeI(next):
		return "{0} e {1}"
	case lang == "es" && pattern == "{0} o {1}" && lfBeforeO(next):
		return "{0} u {1}"
	case (lang == "he" || lang == "iw") && pattern == "{0} ו{1}" && next != "":
		if r, _ := utf8.DecodeRuneInString(next); !unicode.Is(unicode.Hebrew, r) {
			return "{0} ו-{1}"
		}
	}
	return pattern
}

// lfBeforeI is ICU's shouldChangeToE: next starts with "i", or with "hi" not followed by "a" or "e".
func lfBeforeI(s string) bool {
	lower := func(i int) byte {
		if i >= len(s) {
			return 0
		}
		return s[i] | 0x20
	}
	return lower(0) == 'i' || lower(0) == 'h' && lower(1) == 'i' && (len(s) == 2 || lower(2) != 'a' && lower(2) != 'e')
}

// lfBeforeO is ICU's shouldChangeToU: next starts with "o", "ho" or "8", or is "11" or starts "11 ".
func lfBeforeO(s string) bool {
	if s == "" {
		return false
	}
	c0 := s[0] | 0x20
	if c0 == 'o' || s[0] == '8' || c0 == 'h' && len(s) > 1 && s[1]|0x20 == 'o' {
		return true
	}
	return strings.HasPrefix(s, "11") && (len(s) == 2 || s[2] == ' ')
}

func (vm *VM) installListFormat(intlObj value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.listFormatProto = proto.Ref()
	fn, err := vm.DefineHostFunc(hostListFormatCtor)
	if err != nil {
		return err
	}
	vm.listFormatCtor = fn
	if err := vm.setFuncName(fn.Ref(), "ListFormat"); err != nil {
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
	if err := vm.setToStringTag(proto.Ref(), "Intl.ListFormat"); err != nil {
		return err
	}
	if err := vm.defineMethods(fn, map[string]HostFunc{"supportedLocalesOf": intlSupportedLocalesOf(intlAvailLists, "Intl.ListFormat.supportedLocalesOf")}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(fn.Ref(), map[string]int{"supportedLocalesOf": 1}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"format":          hostLFFormat,
		"formatToParts":   hostLFFormatToParts,
		"resolvedOptions": hostLFResolvedOptions,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"format": 1, "formatToParts": 1, "resolvedOptions": 0}); err != nil {
		return err
	}
	return vm.setHidden(intlObj, "ListFormat", fn)
}

func (vm *VM) thisLF(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if _, ok := vm.getSlot(this.Ref(), lfBrand); ok {
			return this.Ref(), nil
		}
	}
	return 0, vm.incompatibleReceiver(method, this)
}

func hostListFormatCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if !vm.hostNewTarget.IsFunction() { // ListFormat is not legacy-callable — requires `new`
		return value.Undefined, vm.throwType("Constructor Intl.ListFormat requires 'new'")
	}
	obj, err := vm.ordinaryCreateFromConstructor(vm.hostNewTarget, vm.listFormatCtor)
	if err != nil {
		return value.Undefined, err
	}
	requested, err := vm.canonicalizeLocaleList(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	optsRef, err := vm.coerceOptions(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	// Read order per spec: localeMatcher, type, style.
	if _, _, err := vm.getEnumOption(optsRef, "localeMatcher", []string{"lookup", "best fit"}, "best fit"); err != nil {
		return value.Undefined, err
	}
	typ, _, err := vm.getEnumOption(optsRef, "type", []string{"conjunction", "disjunction", "unit"}, "conjunction")
	if err != nil {
		return value.Undefined, err
	}
	style, _, err := vm.getEnumOption(optsRef, "style", []string{"long", "short", "narrow"}, "long")
	if err != nil {
		return value.Undefined, err
	}
	locale := vm.resolveLocale(requested, intlAvailLists)
	if err := vm.setStrSlots(obj.Ref(), lfLocale, locale, lfType, typ, lfStyle, style); err != nil {
		return value.Undefined, err
	}
	if err := vm.setSlot(obj.Ref(), lfBrand, value.True); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// stringListFromIterable drains list per the spec: each yielded value must be a String (else the
// iterator is closed and a TypeError thrown). undefined → empty list.
func (vm *VM) stringListFromIterable(list value.Value) ([]string, error) {
	if list == value.Undefined {
		return nil, nil
	}
	iter, next, err := vm.getIteratorRecord(list)
	if err != nil {
		return nil, err
	}
	var out []string
	for {
		if err := vm.poll(); err != nil {
			return nil, err
		}
		v, done, serr := vm.iterBindStep(iter, next, false)
		if serr != nil {
			return nil, serr
		}
		if done {
			return out, nil
		}
		if !v.IsString() && !v.IsStringConst() {
			_ = vm.iterClose(iter)
			return nil, vm.throwType("Intl.ListFormat: list element must be a string")
		}
		out = append(out, vm.toString(v))
	}
}

// lfAssemble builds the parts ("element"/"literal") for a list under the locale's patterns.
func lfAssemble(items []string, locale string, p listPatterns) []nfPart {
	lang, _, _ := strings.Cut(locale, "-")
	n := len(items)
	if n == 0 {
		return nil
	}
	parts := []nfPart{{"element", items[0]}}
	for i := 1; i < n; i++ {
		var pattern string
		switch {
		case n == 2:
			pattern = lfContextual(lang, p.pair, items[i])
		case i == 1:
			pattern = p.start
		case i == n-1:
			pattern = lfContextual(lang, p.end, items[i])
		default:
			pattern = p.middle
		}
		parts = lfApply(pattern, parts, items[i])
	}
	return parts
}

// lfApply substitutes the list so far for a pattern's {0} and next for its {1}; the pattern's text
// is literal parts, adjacent literals one.
func lfApply(pattern string, sofar []nfPart, next string) []nfPart {
	out := make([]nfPart, 0, len(sofar)+4)
	literal := func(s string) {
		if s == "" {
			return
		}
		if k := len(out); k > 0 && out[k-1].typ == "literal" {
			out[k-1].val += s
			return
		}
		out = append(out, nfPart{"literal", s})
	}
	add := func(parts []nfPart) {
		for _, q := range parts {
			if q.typ == "literal" {
				literal(q.val)
			} else {
				out = append(out, q)
			}
		}
	}
	for rest := pattern; rest != ""; {
		i := strings.IndexByte(rest, '{')
		if i < 0 || len(rest) < i+3 {
			literal(rest)
			break
		}
		literal(rest[:i])
		switch rest[i : i+3] {
		case "{0}":
			add(sofar)
		case "{1}":
			out = append(out, nfPart{"element", next})
		default:
			literal(rest[i : i+3])
		}
		rest = rest[i+3:]
	}
	return out
}

func (vm *VM) lfParts(ref uint32, list value.Value) ([]nfPart, error) {
	items, err := vm.stringListFromIterable(list)
	if err != nil {
		return nil, err
	}
	locale := vm.slotStr(ref, lfLocale, vm.defaultLocale())
	patterns := listPatternsFor(locale, vm.slotStr(ref, lfType, "conjunction"), vm.slotStr(ref, lfStyle, "long"))
	return lfAssemble(items, locale, patterns), nil
}

func hostLFFormat(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisLF(this, "Intl.ListFormat.prototype.format")
	if err != nil {
		return value.Undefined, err
	}
	parts, err := vm.lfParts(ref, arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.val)
	}
	return vm.AllocString(b.String())
}

func hostLFFormatToParts(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisLF(this, "Intl.ListFormat.prototype.formatToParts")
	if err != nil {
		return value.Undefined, err
	}
	parts, err := vm.lfParts(ref, arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	tk, err := vm.internPropKey("type")
	if err != nil {
		return value.Undefined, err
	}
	vk, err := vm.internPropKey("value")
	if err != nil {
		return value.Undefined, err
	}
	da := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
	vals := make([]value.Value, 0, len(parts))
	for _, p := range parts {
		obj, err := vm.newObject()
		if err != nil {
			return value.Undefined, err
		}
		tv, err := vm.AllocString(p.typ)
		if err != nil {
			return value.Undefined, err
		}
		sv, err := vm.AllocString(p.val)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.defineOwnProp(obj.Ref(), tk, tv, da); err != nil {
			return value.Undefined, err
		}
		if err := vm.defineOwnProp(obj.Ref(), vk, sv, da); err != nil {
			return value.Undefined, err
		}
		vals = append(vals, obj)
	}
	return vm.arrayFromValues(vals)
}

func hostLFResolvedOptions(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisLF(this, "Intl.ListFormat.prototype.resolvedOptions")
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	da := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
	for _, p := range [][2]string{{"locale", lfLocale}, {"type", lfType}, {"style", lfStyle}} {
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
