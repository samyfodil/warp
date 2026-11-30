package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

// Intl.ListFormat (ECMA-402). Locale list data is a small hand-curated table (separators per
// type×style); add a locale to listSepTable when needed, the format algorithm is locale-agnostic.

const (
	lfLocale = "\x00lf.locale"
	lfType   = "\x00lf.type"
	lfStyle  = "\x00lf.style"
	lfBrand  = "\x00lf.brand"
)

// listSeps are the four list-assembly separators. A list of n items is item[0] + start + item[1] +
// middle×(n-3) + … + end + item[n-1]; a 2-item list uses pair. Every CLDR list pattern has the form
// "{0}<sep>{1}", so the separator alone captures it.
type listSeps struct{ pair, start, middle, end string }

// listSepTable[lang][type/style]. en is fully populated; es covers the unit combos test262 checks;
// unknown locales fall back to en.
var listSepTable = map[string]map[string]listSeps{
	"en": {
		"conjunction/long":   {" and ", ", ", ", ", ", and "},
		"conjunction/short":  {" & ", ", ", ", ", ", & "},
		"conjunction/narrow": {" ", " ", " ", " "},
		"disjunction/long":   {" or ", ", ", ", ", ", or "},
		"disjunction/short":  {" or ", ", ", ", ", ", or "},
		"disjunction/narrow": {" ", " ", " ", " "},
		"unit/long":          {", ", ", ", ", ", ", "},
		"unit/short":         {", ", ", ", ", ", ", "},
		"unit/narrow":        {" ", " ", " ", " "},
	},
	"es": {
		"unit/long":   {" y ", ", ", ", ", " y "},
		"unit/short":  {" y ", ", ", ", ", ", "},
		"unit/narrow": {" ", " ", " ", " "},
	},
}

func listSepsFor(locale, typ, style string) listSeps {
	lang := locale
	if i := strings.IndexByte(lang, '-'); i >= 0 {
		lang = lang[:i]
	}
	key := typ + "/" + style
	if t, ok := listSepTable[lang]; ok {
		if s, ok := t[key]; ok {
			return s
		}
	}
	return listSepTable["en"][key]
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
	if err := vm.setHidden(proto, "constructor", fn); err != nil {
		return err
	}
	if err := vm.setToStringTag(proto.Ref(), "Intl.ListFormat"); err != nil {
		return err
	}
	if err := vm.defineMethods(fn, map[string]HostFunc{"supportedLocalesOf": hostNFSupportedLocalesOf}); err != nil {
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
	return 0, vm.throwType(method + " called on a value that is not an Intl.ListFormat")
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
	locale := vm.resolveLocale(requested)
	for k, s := range map[string]string{lfLocale: locale, lfType: typ, lfStyle: style} {
		sv, err := vm.AllocString(s)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.setSlot(obj.Ref(), k, sv); err != nil {
			return value.Undefined, err
		}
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

// lfAssemble builds the parts ("element"/"literal") for a list under the given separators.
func lfAssemble(items []string, s listSeps) []nfPart {
	n := len(items)
	if n == 0 {
		return nil
	}
	parts := []nfPart{{"element", items[0]}}
	for i := 1; i < n; i++ {
		var sep string
		switch {
		case n == 2:
			sep = s.pair
		case i == 1:
			sep = s.start
		case i == n-1:
			sep = s.end
		default:
			sep = s.middle
		}
		parts = append(parts, nfPart{"literal", sep}, nfPart{"element", items[i]})
	}
	return parts
}

func (vm *VM) lfParts(ref uint32, list value.Value) ([]nfPart, error) {
	items, err := vm.stringListFromIterable(list)
	if err != nil {
		return nil, err
	}
	seps := listSepsFor(vm.slotStr(ref, lfLocale, "en-US"), vm.slotStr(ref, lfType, "conjunction"), vm.slotStr(ref, lfStyle, "long"))
	return lfAssemble(items, seps), nil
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
