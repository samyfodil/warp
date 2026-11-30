package runtime

import (
	"math"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

// Intl.PluralRules (ECMA-402). Category selection walks the CLDR rules gen/cldrplurals compiles
// (intl_plural_cldr_data.go). Digit-operand extraction reuses the NumberFormat rounding helpers
// (formatFraction/Significant); the resolved digit options are stored in the same nf* slots, so
// setNumberFormatDigitOptions/resolvedOptions logic is shared verbatim.
//
// For scientific/engineering notation only the `e` operand reflects the notation — the
// digit operands still come from the whole value rather than the mantissa. selectRange uses a
// same-category/other heuristic (no CLDR plural-RANGE table).

// plRelation is one comparison of a plural-rule condition: an operand, an optional modulus, and the
// integer ranges it must (or, negated, must not) fall in. UTS 35 gives "=" the "in" reading, so a
// value only matches a range when it is an integer inside it — which is what makes "n = 0..1" false
// for 0.5 while "i = 0,1" is true for it.
type plRelation struct {
	op      byte // n i v w f t c e
	mod     int  // 0 = no modulus
	negated bool
	ranges  [][2]int
}

// plRule is one category and its condition, as an OR of ANDs ("and" binds tighter than "or").
type plRule struct {
	cat string
	ors [][]plRelation
}

// plOperands are the CLDR plural operands of a rendered decimal string.
type plOperands struct {
	n    float64 // the absolute value
	i    int64   // integer digits
	v, w int     // visible fraction digit count, with / without trailing zeros
	f, t int64   // fraction digits as an integer, with / without trailing zeros
	e    int     // the exponent the notation formats with (compact/scientific); 0 for standard
}

// plDigits reads a run of decimal digits, keeping the low 18 so it fits an int64. Every modulus CLDR
// uses is a power of ten no larger than 10^6, so truncating preserves them; the substitution when
// the low 18 digits are zero but the number is not keeps "!= 0" answering truthfully.
func plDigits(s string) int64 {
	s = strings.TrimLeft(s, "0")
	if s == "" {
		return 0
	}
	if len(s) > 18 {
		s = s[len(s)-18:]
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n == 0 {
		return 1000000
	}
	return n
}

// plOperandsOf derives the operands from an "int.frac" decimal string and the notation's exponent.
func plOperandsOf(decimal string, exp int) plOperands {
	intPart, fracPart := decimal, ""
	if k := strings.IndexByte(decimal, '.'); k >= 0 {
		intPart, fracPart = decimal[:k], decimal[k+1:]
	}
	trimmed := strings.TrimRight(fracPart, "0")
	n, _ := strconv.ParseFloat(intPart+"."+fracPart+"0", 64)
	return plOperands{n: n, i: plDigits(intPart), v: len(fracPart), w: len(trimmed),
		f: plDigits(fracPart), t: plDigits(trimmed), e: exp}
}

func (r plRelation) match(o plOperands) bool {
	var x float64
	switch r.op {
	case 'n':
		x = o.n
	case 'i':
		x = float64(o.i)
	case 'v':
		x = float64(o.v)
	case 'w':
		x = float64(o.w)
	case 'f':
		x = float64(o.f)
	case 't':
		x = float64(o.t)
	case 'c', 'e':
		x = float64(o.e)
	}
	if r.mod != 0 {
		x = math.Mod(x, float64(r.mod))
	}
	in := false
	for _, rg := range r.ranges {
		if x == math.Trunc(x) && x >= float64(rg[0]) && x <= float64(rg[1]) {
			in = true
			break
		}
	}
	return in != r.negated
}

// cldrPluralSelect is PluralRuleSelect: the first category whose condition holds, else "other". The
// locale falls back by truncation to root ("und"), which CLDR states as bare "other".
func cldrPluralSelect(locale string, ordinal bool, o plOperands) string {
	table := cldrPluralCardinal()
	if ordinal {
		table = cldrPluralOrdinal()
	}
	for loc := baseLocaleName(locale); ; {
		if rules, ok := table[loc]; ok {
			for _, r := range rules {
				for _, and := range r.ors {
					all := true
					for _, rel := range and {
						if !rel.match(o) {
							all = false
							break
						}
					}
					if all {
						return r.cat
					}
				}
			}
			return "other"
		}
		i := strings.LastIndexByte(loc, '-')
		if i < 0 {
			return "other"
		}
		loc = loc[:i]
	}
}

const (
	prLocale   = "\x00pr.locale"
	prType     = "\x00pr.type"
	prNotation = "\x00pr.notation"
	prCompact  = "\x00pr.compactDisplay"
	prBrand    = "\x00pr.brand"
)

func (vm *VM) installPluralRules(intlObj value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.pluralRulesProto = proto.Ref()
	fn, err := vm.DefineHostFunc(hostPluralRulesCtor)
	if err != nil {
		return err
	}
	vm.pluralRulesCtor = fn
	if err := vm.setFuncName(fn.Ref(), "PluralRules"); err != nil {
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
	if err := vm.setToStringTag(proto.Ref(), "Intl.PluralRules"); err != nil {
		return err
	}
	if err := vm.defineMethods(fn, map[string]HostFunc{"supportedLocalesOf": hostNFSupportedLocalesOf}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(fn.Ref(), map[string]int{"supportedLocalesOf": 1}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"select":          hostPRSelect,
		"selectRange":     hostPRSelectRange,
		"resolvedOptions": hostPRResolvedOptions,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"select": 1, "selectRange": 2, "resolvedOptions": 0}); err != nil {
		return err
	}
	return vm.setHidden(intlObj, "PluralRules", fn)
}

func (vm *VM) thisPR(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if _, ok := vm.getSlot(this.Ref(), prBrand); ok {
			return this.Ref(), nil
		}
	}
	return 0, vm.throwType(method + " called on a value that is not an Intl.PluralRules")
}

func hostPluralRulesCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if !vm.hostNewTarget.IsFunction() {
		return value.Undefined, vm.throwType("Constructor Intl.PluralRules requires 'new'")
	}
	obj, err := vm.ordinaryCreateFromConstructor(vm.hostNewTarget, vm.pluralRulesCtor)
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
	// Read order: localeMatcher, type, notation, compactDisplay, then the digit options.
	if _, _, err := vm.getEnumOption(optsRef, "localeMatcher", []string{"lookup", "best fit"}, "best fit"); err != nil {
		return value.Undefined, err
	}
	typ, _, err := vm.getEnumOption(optsRef, "type", []string{"cardinal", "ordinal"}, "cardinal")
	if err != nil {
		return value.Undefined, err
	}
	notation, _, err := vm.getEnumOption(optsRef, "notation", []string{"standard", "scientific", "engineering", "compact"}, "standard")
	if err != nil {
		return value.Undefined, err
	}
	compact, _, err := vm.getEnumOption(optsRef, "compactDisplay", []string{"short", "long"}, "short")
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.setNumberFormatDigitOptions(obj.Ref(), optsRef, 0, 3, notation); err != nil {
		return value.Undefined, err
	}
	locale := vm.resolveLocale(requested)
	for k, s := range map[string]string{prLocale: locale, prType: typ, prNotation: notation, prCompact: compact} {
		sv, err := vm.AllocString(s)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.setSlot(obj.Ref(), k, sv); err != nil {
			return value.Undefined, err
		}
	}
	if err := vm.setSlot(obj.Ref(), prBrand, value.True); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// prExponent is the `e` operand: the exponent the resolved NOTATION formats x with. "standard" never
// carries one; "compact" takes the exponent its locale's compact table divides by at this magnitude,
// which is what makes fr answer "many" for 1c6 but "other" for the same value written out.
func (vm *VM) prExponent(ref uint32, x float64) int {
	notation := vm.slotStr(ref, prNotation, "standard")
	if notation == "standard" || x == 0 || math.IsInf(x, 0) || math.IsNaN(x) {
		return 0
	}
	r := ratFromFloat(math.Abs(x))
	switch notation {
	case "compact":
		view := nfLocaleView(vm.slotStr(ref, prLocale, intlDefaultLocale))
		return nfCompactExponent(view.compactTable(vm.slotStr(ref, prCompact, "short") == "long"), ratExponent(r, false))
	case "engineering":
		return ratExponent(r, true)
	}
	return ratExponent(r, false) // scientific
}

// prRoundedDecimal renders |x| to the resolved digit options (reusing the NF rounding), returning the
// "int.frac" decimal string the plural operands are read from.
func (vm *VM) prRoundedDecimal(ref uint32, x float64) string {
	getNum := func(slot string, dflt int) int {
		if v, ok := vm.getSlot(ref, slot); ok {
			return int(v.Number())
		}
		return dflt
	}
	mag := x
	if mag < 0 {
		mag = -mag
	}
	minInt := getNum(nfMinInt, 1)
	mode := vm.slotStr(ref, nfRoundMode, "halfExpand")
	if vm.slotStr(ref, nfRoundType, "fractionDigits") == "significantDigits" {
		return formatSignificant(ratFromFloat(mag), minInt, getNum(nfMinSig, 1), getNum(nfMaxSig, 21), mode)
	}
	return formatFraction(ratFromFloat(mag), minInt, getNum(nfMinFrac, 0), getNum(nfMaxFrac, 3), getNum(nfRoundInc, 1), mode)
}

// cardinalCategory is the locale's cardinal plural category name for x rendered to <=3 fraction
// digits (shared by RelativeTimeFormat), in standard notation.
func cardinalCategory(locale string, x float64) string {
	mag := x
	if mag < 0 {
		mag = -mag
	}
	return cldrPluralSelect(locale, false, plOperandsOf(formatFraction(ratFromFloat(mag), 1, 0, 3, 1, "halfExpand"), 0))
}

// pluralForm computes the CLDR plural category for x under this object's rules.
func (vm *VM) pluralForm(ref uint32, x float64) string {
	return cldrPluralSelect(vm.slotStr(ref, prLocale, intlDefaultLocale),
		vm.slotStr(ref, prType, "cardinal") == "ordinal",
		plOperandsOf(vm.prRoundedDecimal(ref, x), vm.prExponent(ref, x)))
}

// canonical category order for pluralCategories / output.
var pluralFormOrder = []string{"zero", "one", "two", "few", "many", "other"}

func hostPRSelect(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisPR(this, "Intl.PluralRules.prototype.select")
	if err != nil {
		return value.Undefined, err
	}
	x, err := vm.toNumberErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(vm.selectName(ref, x))
}

func (vm *VM) selectName(ref uint32, x float64) string {
	if math.IsNaN(x) || math.IsInf(x, 0) { // non-finite → "other"
		return "other"
	}
	return vm.pluralForm(ref, x)
}

func hostPRSelectRange(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisPR(this, "Intl.PluralRules.prototype.selectRange")
	if err != nil {
		return value.Undefined, err
	}
	if arg(args, 0) == value.Undefined || arg(args, 1) == value.Undefined {
		return value.Undefined, vm.throwType("selectRange requires two defined arguments")
	}
	start, err := vm.nfRangeValue(arg(args, 0)) // undefined→TypeError, Symbol→TypeError, NaN→RangeError
	if err != nil {
		return value.Undefined, err
	}
	end, err := vm.nfRangeValue(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	// No CLDR plural-range table — start≡end category, else "other". Correct for en/most diagonals.
	a := vm.selectName(ref, start.float()) // plural operands are read from a Number, not the exact MV
	b := vm.selectName(ref, end.float())
	if a == b {
		return vm.AllocString(a)
	}
	return vm.AllocString("other")
}

// pluralCategories is the set of categories this locale+type can produce, in canonical order: the
// categories the locale's rules NAME, since a CLDR rule set only carries a category it can select.
func (vm *VM) pluralCategories(ref uint32) []string {
	locale := baseLocaleName(vm.slotStr(ref, prLocale, intlDefaultLocale))
	table := cldrPluralCardinal()
	if vm.slotStr(ref, prType, "cardinal") == "ordinal" {
		table = cldrPluralOrdinal()
	}
	seen := map[string]bool{"other": true}
	for loc := locale; ; {
		if rules, ok := table[loc]; ok {
			for _, r := range rules {
				seen[r.cat] = true
			}
			break
		}
		i := strings.LastIndexByte(loc, '-')
		if i < 0 {
			break
		}
		loc = loc[:i]
	}
	var out []string
	for _, f := range pluralFormOrder {
		if seen[f] {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		out = []string{"other"}
	}
	return out
}

func hostPRResolvedOptions(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisPR(this, "Intl.PluralRules.prototype.resolvedOptions")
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
	rt := vm.slotStr(ref, nfRoundType, "fractionDigits")
	notation := vm.slotStr(ref, prNotation, "standard")

	if err := copySlot("locale", prLocale); err != nil {
		return value.Undefined, err
	}
	if err := copySlot("type", prType); err != nil {
		return value.Undefined, err
	}
	if err := copySlot("notation", prNotation); err != nil {
		return value.Undefined, err
	}
	if notation == "compact" {
		if err := copySlot("compactDisplay", prCompact); err != nil {
			return value.Undefined, err
		}
	}
	if err := copySlot("minimumIntegerDigits", nfMinInt); err != nil {
		return value.Undefined, err
	}
	if rt == "fractionDigits" || rt == "morePrecision" || rt == "lessPrecision" {
		if err := copySlot("minimumFractionDigits", nfMinFrac); err != nil {
			return value.Undefined, err
		}
		if err := copySlot("maximumFractionDigits", nfMaxFrac); err != nil {
			return value.Undefined, err
		}
	}
	if rt == "significantDigits" || rt == "morePrecision" || rt == "lessPrecision" {
		if err := copySlot("minimumSignificantDigits", nfMinSig); err != nil {
			return value.Undefined, err
		}
		if err := copySlot("maximumSignificantDigits", nfMaxSig); err != nil {
			return value.Undefined, err
		}
	}
	cats := vm.pluralCategories(ref)
	vals := make([]value.Value, len(cats))
	for i, c := range cats {
		sv, err := vm.AllocString(c)
		if err != nil {
			return value.Undefined, err
		}
		vals[i] = sv
	}
	arr, err := vm.arrayFromValues(vals)
	if err != nil {
		return value.Undefined, err
	}
	if err := set("pluralCategories", arr); err != nil {
		return value.Undefined, err
	}
	if err := copySlot("roundingIncrement", nfRoundInc); err != nil {
		return value.Undefined, err
	}
	if err := copySlot("roundingMode", nfRoundMode); err != nil {
		return value.Undefined, err
	}
	if err := copySlot("roundingPriority", nfRoundPri); err != nil {
		return value.Undefined, err
	}
	if err := copySlot("trailingZeroDisplay", nfTrailZero); err != nil {
		return value.Undefined, err
	}
	return out, nil
}
