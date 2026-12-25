package runtime

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/value"
)

// ratFromFloat builds an exact rational from x's SHORTEST round-tripping decimal (what ECMAScript
// Number::toString yields), NOT x's exact binary value: 1.075 is stored as 1.07499…, but the spec
// rounds the decimal "1.075" — so 1.075 to 2 frac digits with increment 0.05 is 1.10, not 1.05.
func ratFromFloat(x float64) *big.Rat {
	if r, ok := new(big.Rat).SetString(strconv.FormatFloat(x, 'g', -1, 64)); ok {
		return r
	}
	return new(big.Rat).SetFloat64(x)
}

// ── ToIntlMathematicalValue (ECMA-402 6.9.1) ─────────────────────────────────────────
//
// The value handed to format/formatToParts/formatRange is NOT a Number: the spec reads a String
// argument with the StringNumericValue of its StringNumericLiteral, i.e. an exact MATHEMATICAL
// value, and a BigInt argument as ℝ(primValue). Routing either through a float64 silently rounds
// to 17 significant digits — format("1234567890123456789012") then prints
// 1,234,567,890,123,456,800,000 instead of the exact digits. intlMV carries the exact rational
// plus the four non-rational results the spec distinguishes (not-a-number, ±∞, negative-zero).
type mvKind uint8

const (
	mvFinite mvKind = iota // r holds the exact value (r == 0 means +0)
	mvNaN
	mvPosInf
	mvNegInf
	mvNegZero
)

type intlMV struct {
	kind mvKind
	r    *big.Rat // set only when kind == mvFinite
}

// mvDigitBudget bounds the decimal exponent an exact rational is allowed to carry. It is an
// IMPLEMENTATION resource limit, not a spec rule: "1e100000000" has a perfectly well-defined
// mathematical value that no engine can materialize. Past the bound the magnitude saturates to ±∞
// (large side) or to a clamped-but-still-NONZERO tiny value (small side, so that a directed
// rounding mode still rounds it away from zero, as the true value would).
const mvDigitBudget = 100000

func mvFromRat(r *big.Rat) intlMV { return intlMV{kind: mvFinite, r: r} }

// mvFromFloat is ToIntlMathematicalValue's Number branch.
func mvFromFloat(x float64) intlMV {
	switch {
	case math.IsNaN(x):
		return intlMV{kind: mvNaN}
	case math.IsInf(x, 1):
		return intlMV{kind: mvPosInf}
	case math.IsInf(x, -1):
		return intlMV{kind: mvNegInf}
	case x == 0 && math.Signbit(x):
		return intlMV{kind: mvNegZero, r: new(big.Rat)}
	}
	return mvFromRat(ratFromFloat(x))
}

// negative reports whether the value carries a minus sign for signDisplay purposes (the signbit
// sense: -0 is negative, NaN is not).
func (m intlMV) negative() bool {
	switch m.kind {
	case mvNegInf, mvNegZero:
		return true
	case mvFinite:
		return m.r.Sign() < 0
	}
	return false
}

// abs is the non-negative magnitude as an exact rational (zero for the non-finite kinds).
func (m intlMV) abs() *big.Rat {
	if m.kind == mvFinite || m.kind == mvNegZero {
		return new(big.Rat).Abs(m.r)
	}
	return new(big.Rat)
}

func (m intlMV) isNaN() bool { return m.kind == mvNaN }
func (m intlMV) isInf() bool { return m.kind == mvPosInf || m.kind == mvNegInf }

// float collapses the value to the nearest float64. Only for the consumers that genuinely work on
// Numbers (the CLDR plural operand sampler) — the format pipeline must stay on the exact rational.
func (m intlMV) float() float64 {
	switch m.kind {
	case mvNaN:
		return math.NaN()
	case mvPosInf:
		return math.Inf(1)
	case mvNegInf:
		return math.Inf(-1)
	case mvNegZero:
		return math.Copysign(0, -1)
	}
	f, _ := m.r.Float64()
	return f
}

// mvFromString evaluates str as a StringNumericLiteral and returns its StringNumericValue EXACTLY.
// It deliberately does not go through value.ParseNumber: that returns a float64, which both rounds
// the digits and saturates "1e400" to +∞ even though its mathematical value is finite.
func mvFromString(str string) intlMV {
	t := strings.TrimSpace(str)
	switch t {
	case "": // StrNumericLiteral is optional — whitespace alone is 0
		return mvFromRat(new(big.Rat))
	case "Infinity", "+Infinity":
		return intlMV{kind: mvPosInf}
	case "-Infinity":
		return intlMV{kind: mvNegInf}
	}
	// NonDecimalIntegerLiteral (0x/0o/0b): unsigned integers, exact by construction.
	if len(t) >= 3 && t[0] == '0' {
		base := 0
		switch t[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			i, ok := new(big.Int).SetString(t[2:], base)
			if !ok || i.Sign() < 0 { // SetString would accept a leading '-', the grammar does not
				return intlMV{kind: mvNaN}
			}
			return mvFromRat(new(big.Rat).SetInt(i))
		}
	}
	neg := false
	if t[0] == '+' || t[0] == '-' {
		neg = t[0] == '-'
		t = t[1:]
	}
	digits, exp, ok := splitStrDecimal(t)
	if !ok {
		return intlMV{kind: mvNaN}
	}
	if digits == "" { // all-zero mantissa: the sign still decides +0 vs -0
		if neg {
			return intlMV{kind: mvNegZero, r: new(big.Rat)}
		}
		return mvFromRat(new(big.Rat))
	}
	// value = digits × 10^exp. Saturate rather than allocate an unbounded integer.
	if exp+len(digits) > mvDigitBudget {
		if neg {
			return intlMV{kind: mvNegInf}
		}
		return intlMV{kind: mvPosInf}
	}
	if exp < -mvDigitBudget {
		exp = -mvDigitBudget
	}
	num, _ := new(big.Int).SetString(digits, 10)
	r := new(big.Rat).SetInt(num)
	pow := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(absInt(exp))), nil)
	if exp >= 0 {
		r.Mul(r, new(big.Rat).SetInt(pow))
	} else {
		r.Quo(r, new(big.Rat).SetInt(pow))
	}
	if neg {
		r.Neg(r)
	}
	return mvFromRat(r)
}

// splitStrDecimal validates t (already sign-stripped) against StrUnsignedDecimalLiteral and returns
// the significant digits with the base-10 exponent to apply to them, so the caller can build the
// value exactly. `digits` is "" when the mantissa is all zeros. ok is false when t is not a
// StrDecimalLiteral at all (→ NaN); notably JS rejects the underscores, hex floats and "Inf"/"NaN"
// spellings that strconv would accept.
func splitStrDecimal(t string) (digits string, exp int, ok bool) {
	i, intPart, fracPart := 0, "", ""
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
	}
	intPart = t[:i]
	if i < len(t) && t[i] == '.' {
		i++
		start := i
		for i < len(t) && t[i] >= '0' && t[i] <= '9' {
			i++
		}
		fracPart = t[start:i]
	}
	if intPart == "" && fracPart == "" {
		return "", 0, false
	}
	e := 0
	if i < len(t) && (t[i] == 'e' || t[i] == 'E') {
		i++
		esign := 1
		if i < len(t) && (t[i] == '+' || t[i] == '-') {
			if t[i] == '-' {
				esign = -1
			}
			i++
		}
		start := i
		for i < len(t) && t[i] >= '0' && t[i] <= '9' {
			i++
		}
		if i == start {
			return "", 0, false
		}
		ds := strings.TrimLeft(t[start:i], "0")
		if len(ds) > 9 { // beyond any budget; clamp so strconv can't overflow
			e = esign * (mvDigitBudget + 1)
		} else if ds != "" {
			n, cerr := strconv.Atoi(ds)
			if cerr != nil {
				return "", 0, false
			}
			e = esign * n
		}
	}
	if i != len(t) {
		return "", 0, false
	}
	// The literal's value is exactly (intPart‖fracPart) × 10^(e − len(fracPart)); dropping leading
	// zeros from the digit string does not change it, and makes the budget check meaningful.
	all := strings.TrimLeft(intPart+fracPart, "0")
	if all == "" {
		return "", 0, true
	}
	return all, e - len(fracPart), true
}

// toIntlMathematicalValue implements ECMA-402 ToIntlMathematicalValue: ToPrimitive(number), then a
// BigInt is ℝ(primValue), a String is its exact StringNumericValue, and anything else goes through
// ToNumber. A Symbol is a TypeError (ToNumber's).
func (vm *VM) toIntlMathematicalValue(v value.Value) (intlMV, error) {
	p, err := vm.toPrimitiveErr(v, hintNumber)
	if err != nil {
		return intlMV{}, err
	}
	if p.IsSymbol() {
		return intlMV{}, vm.throwType("Cannot convert a Symbol value to a number")
	}
	if p.IsBigInt() {
		return mvFromRat(new(big.Rat).SetInt(vm.bigIntOf(p))), nil
	}
	if p.IsString() {
		return mvFromString(vm.strContentBE(p.Ref())), nil
	}
	return mvFromFloat(vm.toNumber(p)), nil
}

// Intl.NumberFormat (ECMA-402). Constructor + full option resolution + resolvedOptions +
// supportedLocalesOf + the format family (big.Rat exact rounding). Instance = ordinary object with
// resolved options in private slots (no new heap cell). Locale material is committed CLDR codegen
// (intl_nf_cldr_data.go, gen/cldrnumbers): the symbols of each numbering system, compact-notation
// tables, currency and unit patterns, per-currency symbols, the formatRange misc patterns; the
// currency names of currencyDisplay "name" are gen/cldrcurrencies' (intl_curnames_cldr_data.go).

const (
	nfLocale     = "\x00nf.locale"
	nfNumbering  = "\x00nf.numberingSystem"
	nfStyle      = "\x00nf.style"
	nfCurrency   = "\x00nf.currency"
	nfCurDisplay = "\x00nf.currencyDisplay"
	nfCurSign    = "\x00nf.currencySign"
	nfUnit       = "\x00nf.unit"
	nfUnitDisp   = "\x00nf.unitDisplay"
	nfNotation   = "\x00nf.notation"
	nfCompact    = "\x00nf.compactDisplay"
	nfGrouping   = "\x00nf.useGrouping"
	nfSignDisp   = "\x00nf.signDisplay"
	nfMinInt     = "\x00nf.minimumIntegerDigits"
	nfMinFrac    = "\x00nf.minimumFractionDigits"
	nfMaxFrac    = "\x00nf.maximumFractionDigits"
	nfMinSig     = "\x00nf.minimumSignificantDigits"
	nfMaxSig     = "\x00nf.maximumSignificantDigits"
	nfRoundInc   = "\x00nf.roundingIncrement"
	nfRoundMode  = "\x00nf.roundingMode"
	nfRoundPri   = "\x00nf.roundingPriority"
	nfTrailZero  = "\x00nf.trailingZeroDisplay"
	nfRoundType  = "\x00nf.roundingType" // "fractionDigits" | "significantDigits" | "morePrecision" | "lessPrecision"
	nfBound      = "\x00nf.boundFormat"
	nfBrand      = "\x00nf.brand"
)

// validRoundingIncrements is the spec-allowed set for the roundingIncrement option.
var validRoundingIncrements = map[int]bool{
	1: true, 2: true, 5: true, 10: true, 20: true, 25: true, 50: true, 100: true,
	200: true, 250: true, 500: true, 1000: true, 2000: true, 2500: true, 5000: true,
}

func (vm *VM) installNumberFormat(intlObj value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.numberFormatProto = proto.Ref()
	fn, err := vm.DefineHostFunc(hostNumberFormatCtor)
	if err != nil {
		return err
	}
	vm.numberFormatCtor = fn
	if err := vm.setFuncName(fn.Ref(), "NumberFormat"); err != nil {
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
	if err := vm.setToStringTag(proto.Ref(), "Intl.NumberFormat"); err != nil {
		return err
	}
	if err := vm.defineMethods(fn, map[string]HostFunc{"supportedLocalesOf": intlSupportedLocalesOf(intlAvailNumbers, "Intl.NumberFormat.supportedLocalesOf")}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(fn.Ref(), map[string]int{"supportedLocalesOf": 1}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"formatToParts":      hostNFFormatToParts,
		"formatRange":        hostNFFormatRange,
		"formatRangeToParts": hostNFFormatRangeToParts,
		"resolvedOptions":    hostNFResolvedOptions,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"formatToParts": 1, "formatRange": 2, "formatRangeToParts": 2, "resolvedOptions": 0}); err != nil {
		return err
	}
	if err := vm.installGetter(proto.Ref(), "format", hostNFFormatGetter); err != nil {
		return err
	}
	return vm.setHidden(intlObj, "NumberFormat", fn)
}

// ── slot helpers (generic private-slot get/set; shared idiom) ────────────────────────

func (vm *VM) setSlot(objRef uint32, key string, v value.Value) error {
	k, err := vm.internPropKey(key)
	if err != nil {
		return err
	}
	return vm.addPrivate(objRef, k, v)
}

// setStrSlots sets string slots from key, value pairs, in order, so every instance gets one layout.
func (vm *VM) setStrSlots(objRef uint32, kv ...string) error {
	for i := 0; i+1 < len(kv); i += 2 {
		sv, err := vm.AllocString(kv[i+1])
		if err != nil {
			return err
		}
		if err := vm.setSlot(objRef, kv[i], sv); err != nil {
			return err
		}
	}
	return nil
}

func (vm *VM) getSlot(objRef uint32, key string) (value.Value, bool) {
	k, err := vm.internPropKey(key)
	if err != nil {
		return value.Undefined, false
	}
	if box, ok := vm.privateEntry(objRef, k); ok {
		return vm.readBox(box), true
	}
	return value.Undefined, false
}

// slotStr reads a string-valued slot, returning dflt when absent or non-string (never derefs ref 0).
func (vm *VM) slotStr(objRef uint32, key, dflt string) string {
	if v, ok := vm.getSlot(objRef, key); ok && (v.IsString() || v.IsStringConst()) {
		return vm.strContentBE(v.Ref())
	}
	return dflt
}

func (vm *VM) thisNF(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if _, ok := vm.getSlot(this.Ref(), nfBrand); ok {
			return this.Ref(), nil
		}
	}
	return 0, vm.incompatibleReceiver(method, this)
}

// thisNFUnwrapped is UnwrapNumberFormat followed by RequireInternalSlot — the receiver handling of
// the format getter and resolvedOptions ONLY. formatToParts/formatRange/formatRangeToParts require
// the internal slot directly and must not unwrap.
func (vm *VM) thisNFUnwrapped(this value.Value, method string) (value.Value, uint32, error) {
	o, err := vm.unwrapIntlLegacy(this, vm.numberFormatCtor, nfBrand)
	if err != nil {
		return value.Undefined, 0, err
	}
	if this.IsObjectLike() {
		if o.IsObjectLike() {
			if _, ok := vm.getSlot(o.Ref(), nfBrand); ok {
				return o, o.Ref(), nil
			}
		}
		// V8's UnwrapNumberFormat refuses an object, and names no receiver
		return value.Undefined, 0, vm.incompatibleReceiver("UnwrapNumberFormat", value.Undefined)
	}
	ref, err := vm.thisNF(o, method)
	return o, ref, err
}

// ── constructor ──────────────────────────────────────────────────────────────────────

func hostNumberFormatCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	nt := vm.hostNewTarget
	if !nt.IsFunction() { // legacy: callable without `new` — newTarget is the active function object
		nt = vm.numberFormatCtor
	}
	obj, err := vm.ordinaryCreateFromConstructor(nt, vm.numberFormatCtor)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.initNumberFormat(obj.Ref(), arg(args, 0), arg(args, 1), "Intl.NumberFormat"); err != nil {
		return value.Undefined, err
	}
	return vm.chainIntlLegacy(obj, this, vm.numberFormatCtor)
}

// newNumberFormat is Construct(%NumberFormat%, « locales, options ») on behalf of method, which
// names it in a TypeError.
func (vm *VM) newNumberFormat(locales, options value.Value, method string) (uint32, error) {
	obj, err := vm.ordinaryCreateFromConstructor(vm.numberFormatCtor, vm.numberFormatCtor)
	if err != nil {
		return 0, err
	}
	return obj.Ref(), vm.initNumberFormat(obj.Ref(), locales, options, method)
}

func (vm *VM) initNumberFormat(objRef uint32, localesArg, optionsArg value.Value, method string) error {
	requested, err := vm.canonicalizeLocaleList(localesArg)
	if err != nil {
		return err
	}
	optsRef, err := vm.coerceOptionsToObject(optionsArg, method)
	if err != nil {
		return err
	}

	// localeMatcher (validated, value unused — we have no locale data to match against).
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
	numbering := resolved["nu"]

	style, _, err := vm.getEnumOption(optsRef, "style", []string{"decimal", "percent", "currency", "unit"}, "decimal")
	if err != nil {
		return err
	}

	currency, curSet, err := vm.nfGetStringOption(optsRef, "currency")
	if err != nil {
		return err
	}
	if curSet && !isWellFormedCurrency(currency) {
		return vm.throwRange("invalid currency code: " + currency)
	}
	curDisplay, _, err := vm.getEnumOption(optsRef, "currencyDisplay", []string{"code", "symbol", "narrowSymbol", "name"}, "symbol")
	if err != nil {
		return err
	}
	// SetNumberFormatUnitOptions steps 5-12: a MISSING currency for style "currency" is a TypeError,
	// and it is raised BEFORE "unit" is even read — so { style: "currency", unit: "test" } throws
	// TypeError, not the RangeError the malformed unit would have produced.
	if style == "currency" && !curSet {
		return vm.throwType("currency style requires a currency option")
	}
	curSign, _, err := vm.getEnumOption(optsRef, "currencySign", []string{"standard", "accounting"}, "standard")
	if err != nil {
		return err
	}
	unit, unitSet, err := vm.nfGetStringOption(optsRef, "unit")
	if err != nil {
		return err
	}
	if unitSet && !isWellFormedUnit(unit) {
		return vm.throwRange("invalid unit: " + unit)
	}
	if style == "unit" && !unitSet {
		return vm.throwType("unit style requires a unit option")
	}
	unitDisplay, _, err := vm.getEnumOption(optsRef, "unitDisplay", []string{"short", "narrow", "long"}, "short")
	if err != nil {
		return err
	}

	notation, _, err := vm.getEnumOption(optsRef, "notation", []string{"standard", "scientific", "engineering", "compact"}, "standard")
	if err != nil {
		return err
	}

	// digit options (SetNumberFormatDigitOptions). A currency's own number of fraction digits is the
	// default only in "standard" notation: compact/engineering/scientific reshape the number, so
	// insisting on JPY's 0 or KWD's 3 there makes no sense and the plain 0..3 defaults apply.
	mnfdDefault, mxfdDefault := 0, 3
	if style == "currency" && notation == "standard" {
		d := currencyDigits(currency)
		mnfdDefault, mxfdDefault = d, d
	} else if style == "percent" {
		mnfdDefault, mxfdDefault = 0, 0
	}
	if err := vm.setNumberFormatDigitOptions(objRef, optsRef, mnfdDefault, mxfdDefault, notation); err != nil {
		return err
	}

	compactDisplay, _, err := vm.getEnumOption(optsRef, "compactDisplay", []string{"short", "long"}, "short")
	if err != nil {
		return err
	}
	useGrouping, err := vm.getUseGrouping(optsRef, notation)
	if err != nil {
		return err
	}
	signDisplay, _, err := vm.getEnumOption(optsRef, "signDisplay", []string{"auto", "never", "always", "exceptZero", "negative"}, "auto")
	if err != nil {
		return err
	}

	// persist
	put := func(key, s string) error {
		if s == "" {
			return nil
		}
		sv, e := vm.AllocString(s)
		if e != nil {
			return e
		}
		return vm.setSlot(objRef, key, sv)
	}
	if err := vm.setSlot(objRef, nfBrand, value.True); err != nil {
		return err
	}
	if err := put(nfLocale, locale); err != nil {
		return err
	}
	if err := put(nfNumbering, numbering); err != nil {
		return err
	}
	if err := put(nfStyle, style); err != nil {
		return err
	}
	if style == "currency" {
		if err := put(nfCurrency, strings.ToUpper(currency)); err != nil {
			return err
		}
		if err := put(nfCurDisplay, curDisplay); err != nil {
			return err
		}
		if err := put(nfCurSign, curSign); err != nil {
			return err
		}
	}
	if style == "unit" {
		if err := put(nfUnit, unit); err != nil {
			return err
		}
		if err := put(nfUnitDisp, unitDisplay); err != nil {
			return err
		}
	}
	if err := put(nfNotation, notation); err != nil {
		return err
	}
	if notation == "compact" {
		if err := put(nfCompact, compactDisplay); err != nil {
			return err
		}
	}
	if err := vm.setSlot(objRef, nfGrouping, useGrouping); err != nil {
		return err
	}
	return put(nfSignDisp, signDisplay)
}

// setNumberFormatDigitOptions resolves the integer/fraction/significant digit options + rounding.
func (vm *VM) setNumberFormatDigitOptions(objRef, optsRef uint32, mnfdDefault, mxfdDefault int, notation string) error {
	mnid, _, err := vm.getNumberOption(optsRef, "minimumIntegerDigits", 1, 21, 1)
	if err != nil {
		return err
	}
	mnfd, mnfdSet, err := vm.getNumberOptionRaw(optsRef, "minimumFractionDigits", 0, 100)
	if err != nil {
		return err
	}
	mxfd, mxfdSet, err := vm.getNumberOptionRaw(optsRef, "maximumFractionDigits", 0, 100)
	if err != nil {
		return err
	}
	mnsd, mnsdSet, err := vm.getNumberOptionRaw(optsRef, "minimumSignificantDigits", 1, 21)
	if err != nil {
		return err
	}
	mxsd, mxsdSet, err := vm.getNumberOptionRaw(optsRef, "maximumSignificantDigits", 1, 21)
	if err != nil {
		return err
	}
	roundingIncrement, _, err := vm.getNumberOption(optsRef, "roundingIncrement", 1, 5000, 1)
	if err != nil {
		return err
	}
	if !validRoundingIncrements[int(roundingIncrement)] {
		return vm.throwRange("invalid roundingIncrement value")
	}
	roundingMode, _, err := vm.getEnumOption(optsRef, "roundingMode",
		[]string{"ceil", "floor", "expand", "trunc", "halfCeil", "halfFloor", "halfExpand", "halfTrunc", "halfEven"}, "halfExpand")
	if err != nil {
		return err
	}
	roundingPriority, _, err := vm.getEnumOption(optsRef, "roundingPriority", []string{"auto", "morePrecision", "lessPrecision"}, "auto")
	if err != nil {
		return err
	}
	trailingZero, _, err := vm.getEnumOption(optsRef, "trailingZeroDisplay", []string{"auto", "stripIfInteger"}, "auto")
	if err != nil {
		return err
	}

	hasSig := mnsdSet || mxsdSet
	hasFrac := mnfdSet || mxfdSet
	// needSd / needFd (SetNumberFormatDigitOptions steps 18-20). An explicit roundingPriority needs
	// BOTH so it has two precisions to choose between; under "auto" the significant digits are needed
	// only when they were asked for, and the fraction digits are dropped both when significant digits
	// won and — the case that makes compact notation special — when NEITHER kind was given and the
	// notation is "compact", which then rounds to 2 significant digits instead of a fraction width.
	needSd, needFd := true, true
	if roundingPriority == "auto" {
		needSd = hasSig
		if hasSig || (!hasFrac && notation == "compact") {
			needFd = false
		}
	}

	store := func(key string, n int) error {
		return vm.setSlot(objRef, key, value.Number(float64(n)))
	}
	if err := store(nfMinInt, int(mnid)); err != nil {
		return err
	}
	if needSd {
		if !mnsdSet {
			mnsd = 1
		}
		if !mxsdSet {
			mxsd = 21
		}
		if err := store(nfMinSig, int(mnsd)); err != nil {
			return err
		}
		if err := store(nfMaxSig, int(mxsd)); err != nil {
			return err
		}
	}
	if needFd {
		// One of the two ends supplies the other: an unset minimum is capped by the maximum that WAS
		// given (min(mnfdDefault, mxfd), so a currency's 3-digit default under maximumFractionDigits:1
		// resolves to 1 rather than throwing), and an unset maximum is widened by the minimum
		// (max(mxfdDefault, mnfd)). Only two values that were BOTH given can be out of order.
		switch {
		case !hasFrac:
			mnfd, mxfd = float64(mnfdDefault), float64(mxfdDefault)
		case !mnfdSet:
			mnfd = math.Min(float64(mnfdDefault), mxfd)
		case !mxfdSet:
			mxfd = math.Max(float64(mxfdDefault), mnfd)
		case mnfd > mxfd:
			return vm.throwRange("minimumFractionDigits is greater than maximumFractionDigits")
		}
		if err := store(nfMinFrac, int(mnfd)); err != nil {
			return err
		}
		if err := store(nfMaxFrac, int(mxfd)); err != nil {
			return err
		}
	}
	// Step 23: neither kind of precision was needed — compact notation with no digit options at all.
	// It rounds to at most 2 significant digits and no fraction digits, and a roundingIncrement can no
	// longer apply (the rounding type is not fractionDigits).
	roundType := "fractionDigits"
	switch {
	case !needSd && !needFd:
		roundType = "morePrecision"
		roundingIncrement = 1
		mnfd, mxfd = 0, 0
		if err := store(nfMinFrac, 0); err != nil {
			return err
		}
		if err := store(nfMaxFrac, 0); err != nil {
			return err
		}
		if err := store(nfMinSig, 1); err != nil {
			return err
		}
		if err := store(nfMaxSig, 2); err != nil {
			return err
		}
	case roundingPriority == "morePrecision":
		roundType = "morePrecision"
	case roundingPriority == "lessPrecision":
		roundType = "lessPrecision"
	case hasSig:
		roundType = "significantDigits"
	}
	// roundingIncrement != 1 requires fractionDigits rounding with a fixed fraction width (mnfd==mxfd).
	if roundingIncrement != 1 {
		if roundType != "fractionDigits" {
			return vm.throwType("roundingIncrement may only be used with fractionDigits rounding")
		}
		if mnfd != mxfd {
			return vm.throwRange("roundingIncrement requires minimumFractionDigits == maximumFractionDigits")
		}
	}
	if err := store(nfRoundInc, int(roundingIncrement)); err != nil {
		return err
	}
	if rm, e := vm.AllocString(roundingMode); e != nil {
		return e
	} else if e := vm.setSlot(objRef, nfRoundMode, rm); e != nil {
		return e
	}
	// resolvedOptions reports "roundingPriority" from the ROUNDING TYPE, not from the option that was
	// read: it is "morePrecision"/"lessPrecision" exactly when the resolved rounding is one of those,
	// which compact notation with no digit options selects even though the option said "auto".
	resolvedPriority := "auto"
	if roundType == "morePrecision" || roundType == "lessPrecision" {
		resolvedPriority = roundType
	}
	if rp, e := vm.AllocString(resolvedPriority); e != nil {
		return e
	} else if e := vm.setSlot(objRef, nfRoundPri, rp); e != nil {
		return e
	}
	if tz, e := vm.AllocString(trailingZero); e != nil {
		return e
	} else if e := vm.setSlot(objRef, nfTrailZero, tz); e != nil {
		return e
	}
	rt, e := vm.AllocString(roundType)
	if e != nil {
		return e
	}
	return vm.setSlot(objRef, nfRoundType, rt)
}

// ── resolvedOptions ──────────────────────────────────────────────────────────────────

func hostNFResolvedOptions(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	_, ref, err := vm.thisNFUnwrapped(this, "Intl.NumberFormat.prototype.resolvedOptions")
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	set := func(name string, v value.Value) error {
		k, e := vm.internPropKey(name)
		if e != nil {
			return e
		}
		return vm.defineOwnProp(out.Ref(), k, v, value.PropWritable|value.PropEnumerable|value.PropConfigurable)
	}
	copySlot := func(name, slot string) error {
		if v, ok := vm.getSlot(ref, slot); ok {
			return set(name, v)
		}
		return nil
	}
	styleStr := vm.slotStr(ref, nfStyle, "decimal")
	rt := vm.slotStr(ref, nfRoundType, "fractionDigits")

	if err := copySlot("locale", nfLocale); err != nil {
		return value.Undefined, err
	}
	if err := copySlot("numberingSystem", nfNumbering); err != nil {
		return value.Undefined, err
	}
	if err := copySlot("style", nfStyle); err != nil {
		return value.Undefined, err
	}
	if styleStr == "currency" {
		for _, p := range [][2]string{{"currency", nfCurrency}, {"currencyDisplay", nfCurDisplay}, {"currencySign", nfCurSign}} {
			if err := copySlot(p[0], p[1]); err != nil {
				return value.Undefined, err
			}
		}
	}
	if styleStr == "unit" {
		for _, p := range [][2]string{{"unit", nfUnit}, {"unitDisplay", nfUnitDisp}} {
			if err := copySlot(p[0], p[1]); err != nil {
				return value.Undefined, err
			}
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
	if err := copySlot("useGrouping", nfGrouping); err != nil {
		return value.Undefined, err
	}
	if err := copySlot("notation", nfNotation); err != nil {
		return value.Undefined, err
	}
	if err := copySlot("compactDisplay", nfCompact); err != nil {
		return value.Undefined, err
	}
	if err := copySlot("signDisplay", nfSignDisp); err != nil {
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

// ── format ───────────────────────────────────────────────────────────────────────────

func hostNFFormatGetter(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	nfObj, ref, err := vm.thisNFUnwrapped(this, "get Intl.NumberFormat.prototype.format")
	if err != nil {
		return value.Undefined, err
	}
	if bf, ok := vm.getSlot(ref, nfBound); ok {
		return bf, nil
	}
	// The bound format function (16.5.3.1): an anonymous length-1 built-in bound over the realm's shared
	// hostNFBoundFormat, its [[NumberFormat]] the bound argument (boundhost.go). No brand slot on it: it
	// is not a NumberFormat.
	bound, err := vm.newBoundHost(bhNumberFormatFormat, 1, nfObj)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.setSlot(ref, nfBound, bound); err != nil {
		return value.Undefined, err
	}
	return bound, nil
}

// hostNFBoundFormat is the bound format function's body. Bound argument: the NumberFormat; the
// caller's value follows it.
func hostNFBoundFormat(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.nfFormatValue(arg(args, 0).Ref(), arg(args, 1))
}

func hostNFFormatToParts(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisNF(this, "Intl.NumberFormat.prototype.formatToParts")
	if err != nil {
		return value.Undefined, err
	}
	x, err := vm.toIntlMathematicalValue(arg(args, 0))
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
	parts := vm.nfPartition(ref, x)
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
		da := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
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

// nfRangeValue is ToIntlMathematicalValue for a formatRange endpoint: undefined is a TypeError and a
// not-a-number result is a RangeError (the extra checks formatRange layers on top of the conversion).
func (vm *VM) nfRangeValue(v value.Value) (intlMV, error) {
	if v == value.Undefined {
		return intlMV{}, vm.throwType("formatRange argument cannot be undefined")
	}
	m, err := vm.toIntlMathematicalValue(v)
	if err != nil {
		return intlMV{}, err
	}
	if m.isNaN() {
		return intlMV{}, vm.throwRange("formatRange argument is NaN")
	}
	return m, nil
}

// nfRangePart is one part of a formatted range with its source attribution.
type nfRangePart struct {
	typ, val, source string
}

// nfRangeParts is PartitionNumberRangePattern. Equal renderings collapse to FormatApproximately
// (the misc "approximately" affix outermost, every part "shared"); otherwise the two renderings
// join through the locale's misc "range" pattern with ICU's collapse/spacing model
// (numrange_impl.cpp, the behavior test262 pins):
//
//   - the OUTER modifier (unit words) always collapses — the two endpoints came from the same
//     formatter, so it can differ only by plural inflection, and the END endpoint's form is kept
//     (TR35's default resolution for a plural range with no explicit rule);
//   - the MIDDLE modifier (sign + currency/percent/compact affixes) collapses only when the two
//     sides' affixes are identical AND longer than one code point — ICU 63's heuristic, which is
//     why "$3 – $5" repeats the bare "$" but "+$2.90–3.10" shares its "+$";
//   - when a non-empty middle modifier is repeated, a plain space is inserted on each side of the
//     range separator unless the pattern already ends/starts with (pattern) whitespace.
func (vm *VM) nfRangeParts(ref uint32, x, y intlMV) []nfRangePart {
	nu := vm.slotStr(ref, nfNumbering, "latn")
	lx := vm.nfPartitionLayered(ref, x)
	ly := vm.nfPartitionLayered(ref, y)
	nfLocalizeDigits(lx.parts, nu)
	nfLocalizeDigits(ly.parts, nu)
	view := nfLocaleView(vm.slotStr(ref, nfLocale, vm.defaultLocale()), nu)
	rangePat, approxPat := view.rangePatterns()

	var out []nfRangePart
	add := func(parts []nfPart, source string) {
		for _, p := range nfFieldParts(parts) {
			out = append(out, nfRangePart{p.typ, p.val, source})
		}
	}
	addLit := func(s, typ string) {
		if s != "" {
			out = append(out, nfRangePart{typ, s, "shared"})
		}
	}

	if partsConcat(lx.parts) == partsConcat(ly.parts) {
		aPre, aSuf := cutPlaceholder(approxPat, "{0}")
		addLit(aPre, "approximatelySign")
		add(lx.parts, "shared")
		addLit(aSuf, "approximatelySign")
		return out
	}

	midX := append(append([]nfPart{}, lx.parts[lx.outStart:lx.numStart]...), lx.parts[lx.numEnd:lx.outEnd]...)
	midY := append(append([]nfPart{}, ly.parts[ly.outStart:ly.numStart]...), ly.parts[ly.numEnd:ly.outEnd]...)
	midCP := 0
	for _, p := range midX {
		midCP += utf8.RuneCountInString(p.val)
	}
	collapseMid := partsEqual(midX, midY) && midCP > 1
	repeatMid := !collapseMid && midCP > 0

	rPre, rInfix, rSuf := nfSplitRangePattern(rangePat)
	if repeatMid && rInfix != "" {
		if r, _ := utf8.DecodeRuneInString(rInfix); !nfPatternWhitespace(r) {
			rInfix = " " + rInfix
		}
		if r, _ := utf8.DecodeLastRuneInString(rInfix); !nfPatternWhitespace(r) {
			rInfix += " "
		}
	}

	addLit(rPre, "literal")
	add(ly.parts[:ly.outStart], "shared") // collapsed outer: the END endpoint's plural form
	if collapseMid {
		add(lx.parts[lx.outStart:lx.numStart], "shared")
		add(lx.parts[lx.numStart:lx.numEnd], "startRange")
		addLit(rInfix, "literal")
		add(ly.parts[ly.numStart:ly.numEnd], "endRange")
		add(lx.parts[lx.numEnd:lx.outEnd], "shared")
	} else {
		add(lx.parts[lx.outStart:lx.outEnd], "startRange")
		addLit(rInfix, "literal")
		add(ly.parts[ly.outStart:ly.outEnd], "endRange")
	}
	add(ly.parts[ly.outEnd:], "shared")
	addLit(rSuf, "literal")
	return out
}

// nfIgnorable is ICU's number DEFAULT_IGNORABLES: horizontal whitespace (Zs, tab) and the bidi marks
// LRM, RLM and ALM (numparse_unisets.cpp).
func nfIgnorable(r rune) bool {
	return r == '\t' || r == '‎' || r == '‏' || r == '؜' || unicode.Is(unicode.Zs, r)
}

// nfFieldParts is the parts as ICU reports its fields: each field but a group separator is trimmed of
// ignorables at both ends, the trimmed text a literal (ar's minus sign "؜-" is a literal mark
// and a minusSign "-"), and adjacent literals are one.
func nfFieldParts(parts []nfPart) []nfPart {
	out := make([]nfPart, 0, len(parts))
	literal := func(s string) {
		if s == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].typ == "literal" {
			out[n-1].val += s
			return
		}
		out = append(out, nfPart{"literal", s})
	}
	for _, p := range parts {
		if p.typ == "literal" {
			literal(p.val)
			continue
		}
		core := p.val
		if p.typ != "group" {
			core = strings.TrimFunc(core, nfIgnorable)
		}
		if core == "" {
			literal(p.val)
			continue
		}
		lead := strings.Index(p.val, core)
		literal(p.val[:lead])
		out = append(out, nfPart{p.typ, core})
		literal(p.val[lead+len(core):])
	}
	return out
}

func partsConcat(parts []nfPart) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.val)
	}
	return b.String()
}

func partsEqual(a, b []nfPart) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func nfSplitRangePattern(pat string) (pre, infix, suf string) {
	i := strings.Index(pat, "{0}")
	j := strings.Index(pat, "{1}")
	if i < 0 || j < i {
		return "", "–", ""
	}
	return pat[:i], pat[i+len("{0}") : j], pat[j+len("{1}"):]
}

// nfPatternWhitespace is ICU PatternProps white space, the set the range spacing heuristic tests:
// TAB..CR, SPACE, NEL, LRM/RLM, LS/PS. NBSP is deliberately NOT in it — a pattern-supplied NBSP
// still receives ICU's extra plain space.
func nfPatternWhitespace(r rune) bool {
	switch r {
	case 0x09, 0x0A, 0x0B, 0x0C, 0x0D, 0x20, 0x85, 0x200E, 0x200F, 0x2028, 0x2029:
		return true
	}
	return false
}

func hostNFFormatRange(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisNF(this, "Intl.NumberFormat.prototype.formatRange")
	if err != nil {
		return value.Undefined, err
	}
	x, err := vm.nfRangeValue(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	y, err := vm.nfRangeValue(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	var b strings.Builder
	for _, p := range vm.nfRangeParts(ref, x, y) {
		b.WriteString(p.val)
	}
	return vm.AllocString(b.String())
}

func hostNFFormatRangeToParts(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ref, err := vm.thisNF(this, "Intl.NumberFormat.prototype.formatRangeToParts")
	if err != nil {
		return value.Undefined, err
	}
	x, err := vm.nfRangeValue(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	y, err := vm.nfRangeValue(arg(args, 1))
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
	sk, err := vm.internPropKey("source")
	if err != nil {
		return value.Undefined, err
	}
	da := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
	parts := vm.nfRangeParts(ref, x, y)
	vals := make([]value.Value, 0, len(parts))
	for _, p := range parts {
		obj, err := vm.newObject()
		if err != nil {
			return value.Undefined, err
		}
		for _, kv := range [3]struct {
			k uint32
			s string
		}{{tk, p.typ}, {vk, p.val}, {sk, p.source}} {
			sv, err := vm.AllocString(kv.s)
			if err != nil {
				return value.Undefined, err
			}
			if err := vm.defineOwnProp(obj.Ref(), kv.k, sv, da); err != nil {
				return value.Undefined, err
			}
		}
		vals = append(vals, obj)
	}
	return vm.arrayFromValues(vals)
}

func (vm *VM) nfFormatValue(ref uint32, v value.Value) (value.Value, error) {
	x, err := vm.toIntlMathematicalValue(v)
	if err != nil {
		return value.Undefined, err
	}
	s, err := vm.nfFormatString(ref, x)
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(s)
}

// nfPart is one typed segment of a formatted number (the formatToParts unit).
type nfPart struct{ typ, val string }

// nfFormatString renders x per the resolved options — the concatenation of its parts.
func (vm *VM) nfFormatString(ref uint32, x intlMV) (string, error) {
	var b strings.Builder
	for _, p := range vm.nfPartition(ref, x) {
		b.WriteString(p.val)
	}
	return b.String(), nil
}

// nfPartition is PartitionNumberPattern: produce the typed parts (sign / integer / group / decimal /
// fraction / percentSign / nan / infinity) for x under the resolved options, with the digits of the
// resolved numbering system. en-US grouping — locale-specific separators/symbols and currency/unit/
// compact are not modelled yet.
func (vm *VM) nfPartition(ref uint32, x intlMV) []nfPart {
	return nfFieldParts(nfLocalizeDigits(vm.nfPartitionLayered(ref, x).parts, vm.slotStr(ref, nfNumbering, "latn")))
}

// nfLocalizeDigits is PartitionNotationSubPattern's digit substitution: the digit-bearing parts (the
// integer/fraction runs and the exponent) are rewritten into the resolved numbering system. Separators,
// signs and literals are pattern text, not digits, and are left alone.
func nfLocalizeDigits(parts []nfPart, nu string) []nfPart {
	if nu == "latn" || nu == "" {
		return parts
	}
	for i, p := range parts {
		switch p.typ {
		case "integer", "fraction", "exponentInteger":
			parts[i].val = localizeDigits(p.val, nu)
		}
	}
	return parts
}

// nfLayered is one formatted value's parts plus the modifier-layer boundaries the range formatter
// needs (ICU's micros model, numrange_impl.cpp): parts[:outStart] and parts[outEnd:] are the OUTER
// modifier (the unit words), parts[outStart:numStart] and parts[numEnd:outEnd] the MIDDLE modifier
// (sign + currency/percent/compact affixes), parts[numStart:numEnd] the numeric core.
type nfLayered struct {
	parts              []nfPart
	outStart, numStart int
	numEnd, outEnd     int
}

func (vm *VM) nfPartitionLayered(ref uint32, x intlMV) nfLayered {
	getNum := func(slot string, dflt int) int {
		if v, ok := vm.getSlot(ref, slot); ok {
			return int(v.Number())
		}
		return dflt
	}
	getStr := func(slot, dflt string) string { return vm.slotStr(ref, slot, dflt) }
	style := getStr(nfStyle, "decimal")
	signDisplay := getStr(nfSignDisp, "auto")
	roundMode := getStr(nfRoundMode, "halfExpand")
	roundType := getStr(nfRoundType, "fractionDigits")
	notation := getStr(nfNotation, "standard")
	locale := getStr(nfLocale, vm.defaultLocale())

	neg := x.negative()
	// Rounding is applied to the non-negative magnitude, so fold the sign into the mode first
	// (GetUnsignedRoundingMode): e.g. "ceil" of a negative rounds the magnitude toward zero.
	roundMode = unsignedRoundingMode(roundMode, neg)
	nu := getStr(nfNumbering, "latn")
	sym := localeNumberSymbols(locale, nu)
	view := nfLocaleView(locale, nu)

	mag := x.abs()
	if style == "percent" {
		mag.Mul(mag, new(big.Rat).SetInt64(100))
	}

	// Round first (finite case): the sign for exceptZero/negative depends on whether the DISPLAYED
	// value is zero, not the pre-rounding magnitude (e.g. -0.0001 rounds to "0"). NaN counts as zero
	// for exceptZero/negative (no sign) but "always" still forces "+"; ∞ is never zero.
	sci := notation == "scientific" || notation == "engineering"
	minInt := getNum(nfMinInt, 1)
	formatMag := func(m *big.Rat) (string, string) {
		var combined string
		switch roundType {
		case "significantDigits":
			combined = formatSignificant(m, minInt, getNum(nfMinSig, 1), getNum(nfMaxSig, 21), roundMode)
		case "morePrecision", "lessPrecision":
			combined = formatByPriority(m, minInt,
				getNum(nfMinSig, 1), getNum(nfMaxSig, 21),
				getNum(nfMinFrac, 0), getNum(nfMaxFrac, 3), getNum(nfRoundInc, 1),
				roundMode, roundType == "morePrecision")
		default:
			combined = formatFraction(m, minInt, getNum(nfMinFrac, 0), getNum(nfMaxFrac, 3), getNum(nfRoundInc, 1), roundMode)
		}
		if i := strings.IndexByte(combined, '.'); i >= 0 {
			return combined[:i], combined[i+1:]
		}
		return combined, ""
	}

	exponent := 0
	special := ""
	intStr, fracStr := "", ""
	compactPre, compactSuf := "", "" // compact annotation affix text ("" both when not abbreviated)
	compactCurrency := false         // the annotation came from the compact-CURRENCY table (¤ inside)
	switch {
	case x.isNaN():
		special = "nan"
	case x.isInf():
		special = "infinity"
	default:
		switch {
		case sci && mag.Sign() != 0:
			// scientific/engineering: divide the magnitude by 10^exponent so the formatted value is
			// the mantissa, then emit the exponent parts below. Engineering exponents are multiples of 3.
			engineering := notation == "engineering"
			exponent = ratExponent(mag, engineering)
			intStr, fracStr = formatMag(ratShift(mag, -exponent))
			// Rounding can carry the mantissa to 10 (scientific) / 1000 (engineering): bump the exponent.
			limit := 1
			if engineering {
				limit = 3
			}
			if len(intStr) > limit {
				if engineering {
					exponent += 3
				} else {
					exponent += len(intStr) - 1
				}
				intStr, fracStr = formatMag(ratShift(mag, -exponent))
			}
		case notation == "compact" && mag.Sign() != 0:
			// ComputeExponent: the compact table at the value's magnitude fixes the divisor, re-picked
			// ONCE if rounding carried the mantissa into the next magnitude (999,999 must render "1M",
			// not "1000K"). The currency style prefers the compact-currency table, whose patterns embed
			// the ¤ placeholder, unless the currency is named (ICU: a full-name unit width compacts as a
			// decimal); when the value is not abbreviated (below the table, or a bare-"0" magnitude like
			// de's thousands) the standard currency affixes apply instead.
			table := view.compactTable(getStr(nfCompact, "short") == "long")
			if style == "currency" && getStr(nfCurDisplay, "symbol") != "name" {
				if ct := view.currencyShortTable(); ct != nil {
					table, compactCurrency = ct, true
				}
			}
			m0 := ratExponent(mag, false)
			cexp := nfCompactExponent(table, m0)
			intStr, fracStr = formatMag(ratShift(mag, -cexp))
			if decimalExponent(joinNumStr(intStr, fracStr)) != m0-cexp {
				m0++
				cexp = nfCompactExponent(table, m0)
				intStr, fracStr = formatMag(ratShift(mag, -cexp))
			}
			// The annotation is selected by the plural category of the SCALED, ROUNDED value
			// (de long: 988 → "Millionen", 1 → "Million").
			count := nfPluralCount(locale, joinNumStr(intStr, fracStr))
			compactPre, compactSuf = nfCompactAnnotation(table, m0, count)
			if compactPre == "" && compactSuf == "" {
				compactCurrency = false
			}
		default:
			intStr, fracStr = formatMag(mag)
		}
	}
	roundedIsZero := special == "nan" ||
		(special == "" && strings.Trim(intStr, "0") == "" && strings.Trim(fracStr, "0") == "")

	sign := ""
	switch signDisplay {
	case "always":
		if neg {
			sign = "-"
		} else {
			sign = "+"
		}
	case "exceptZero":
		if !roundedIsZero {
			if neg {
				sign = "-"
			} else {
				sign = "+"
			}
		}
	case "negative":
		if neg && !roundedIsZero {
			sign = "-"
		}
	case "never":
	default: // auto: '-' for any negative (signbit), including -0 and values that round to 0
		if neg {
			sign = "-"
		}
	}

	// The style's pattern fixes the grouping sizes, as ICU's Grouper reads the pattern it formats
	// with: the percent pattern, the currency pattern (the decimal one under currencyDisplay "name"),
	// else the decimal pattern.
	primary, secondary := sym.primary, sym.secondary
	var symbol, curPat string
	switch {
	case style == "percent":
		primary, secondary = sym.percentPrimary, sym.percentSecondary
	case style == "currency" && getStr(nfCurDisplay, "symbol") != "name":
		symbol = vm.nfResolvedCurrencySymbol(ref, view)
		std, acc := view.currencyPatterns(nfCurrencyAlphaAbuts(view, symbol))
		curPat = std
		if getStr(nfCurSign, "standard") == "accounting" {
			curPat = acc
		}
		primary, secondary = nfPatternGrouping(curPat)
	}

	// numeric core
	var core []nfPart
	if special != "" {
		v := sym.nan
		if special == "infinity" {
			v = sym.infinity
		}
		core = []nfPart{{special, v}}
	} else {
		grouping := "auto"
		if v, ok := vm.getSlot(ref, nfGrouping); ok {
			switch {
			case v == value.False:
				grouping = "false"
			case v == value.True:
				grouping = "always"
			case v.IsString() || v.IsStringConst():
				grouping = vm.strContentBE(v.Ref())
			}
		}
		// "min2" demands two digits before the first separator; "auto" demands the locale's own
		// minimumGroupingDigits (pt-PT and es say 2 — 1000 does not group, 10000 does).
		minGroupDigits := 1
		switch grouping {
		case "min2":
			minGroupDigits = 2
		case "auto":
			minGroupDigits = view.minGrouping()
		}
		decimal, group := sym.decimal, sym.group
		if style == "currency" { // ICU's monetary separators, for every currencyDisplay
			if sym.currencyDecimal != "" {
				decimal = sym.currencyDecimal
			}
			if sym.currencyGroup != "" {
				group = sym.currencyGroup
			}
		}
		core = groupIntegerParts(intStr, grouping, group, primary, secondary, minGroupDigits)
		if fracStr != "" {
			core = append(core, nfPart{"decimal", decimal}, nfPart{"fraction", fracStr})
		}
		if sci { // scientific/engineering: "E" then the (signed) exponent digits
			core = append(core, nfPart{"exponentSeparator", sym.exponential})
			if exponent < 0 {
				core = append(core, nfPart{"exponentMinusSign", sym.minus})
				exponent = -exponent
			}
			core = append(core, nfPart{"exponentInteger", strconv.Itoa(exponent)})
		}
	}

	// Plural category of the ROUNDED rendering, selecting the unit / currency-name pattern.
	pluralCount := "other"
	if special == "" {
		pluralCount = nfPluralCount(locale, joinNumStr(intStr, fracStr))
	}

	// Modifier layers around the core. The compact annotation rides INSIDE the style affixes for
	// percent/currency (ICU applies the compact pattern to the number, then the style pattern),
	// and the sign stays attached to the number for the unit style (ja renders 時速 -987 キロメートル)
	// but precedes the currency prefix ("+$987.00").
	var outPre, midPre, midSuf, outSuf []nfPart
	compactPreParts := nfAnnotationParts(compactPre, "compact", true)
	compactSufParts := nfAnnotationParts(compactSuf, "compact", false)
	switch {
	case style == "percent":
		midPre = append(signParts(sign, sym), affixParts(sym.percentPrefix, sym.percent)...)
		midPre = append(midPre, compactPreParts...)
		midSuf = append(compactSufParts, affixParts(sym.percentSuffix, sym.percent)...)
	case style == "currency" && getStr(nfCurDisplay, "symbol") == "name":
		// currencyDisplay "name": the plain number wrapped in currencyFormats' unitPattern
		// ("{0} {1}"), {1} being the currency's name for the plural category.
		midPre = append(signParts(sign, sym), compactPreParts...)
		midSuf = compactSufParts
		outPre, outSuf = nfNamePatternParts(view.currencyNamePattern(pluralCount), currencyName(locale, getStr(nfCurrency, ""), pluralCount))
	case style == "currency" && compactCurrency:
		midPre = append(signParts(sign, sym), nfCompactCurrencyParts(compactPre, symbol, true)...)
		midSuf = nfCompactCurrencyParts(compactSuf, symbol, false)
	case style == "currency":
		posPre, posSuf, negPre, negSuf := nfSplitCurrencyPattern(curPat)
		switch sign {
		case "-":
			// The negative affix pair carries the sign itself: an explicit accounting subpattern
			// contributes its parentheses, a defaulted one the prepended minus.
			midPre = nfAffixParts(negPre, symbol, sym)
			midSuf = nfAffixParts(negSuf, symbol, sym)
		case "+":
			midPre = append([]nfPart{{"plusSign", sym.plus}}, nfAffixParts(posPre, symbol, sym)...)
			midSuf = nfAffixParts(posSuf, symbol, sym)
		default:
			midPre = nfAffixParts(posPre, symbol, sym)
			midSuf = nfAffixParts(posSuf, symbol, sym)
		}
		midPre = append(midPre, compactPreParts...)
		midSuf = append(compactSufParts, midSuf...)
	case style == "unit":
		midPre = append(signParts(sign, sym), compactPreParts...)
		midSuf = compactSufParts
		pre, suf := view.unitAffixes(getStr(nfUnit, ""), nfWidthIndex(getStr(nfUnitDisp, "short")), pluralCount)
		outPre = nfAnnotationParts(pre, "unit", true)
		outSuf = nfAnnotationParts(suf, "unit", false)
	default: // decimal
		midPre = append(signParts(sign, sym), compactPreParts...)
		midSuf = compactSufParts
	}

	var l nfLayered
	l.parts = append(l.parts, outPre...)
	l.outStart = len(l.parts)
	l.parts = append(l.parts, midPre...)
	l.numStart = len(l.parts)
	l.parts = append(l.parts, core...)
	l.numEnd = len(l.parts)
	l.parts = append(l.parts, midSuf...)
	l.outEnd = len(l.parts)
	l.parts = append(l.parts, outSuf...)
	return l
}

// signParts renders the resolved sign as parts ("" → none) in the locale's sign symbols (sv's minus
// is U+2212, ar's carry a bidi mark).
func signParts(sign string, sym *nfSymbols) []nfPart {
	switch sign {
	case "-":
		return []nfPart{{"minusSign", sym.minus}}
	case "+":
		return []nfPart{{"plusSign", sym.plus}}
	}
	return nil
}

// joinNumStr rebuilds the "int.frac" decimal string the rounding helpers produce, for the
// consumers (plural operands, magnitude checks) that want it whole.
func joinNumStr(intStr, fracStr string) string {
	if fracStr == "" {
		return intStr
	}
	return intStr + "." + fracStr
}

// nfResolvedCurrencySymbol answers the text the ¤ placeholder substitutes for this formatter:
// the ISO code for currencyDisplay "code" (and "name", whose pattern path never reaches here),
// else the CLDR symbol with the narrow → symbol → code fallback chain.
func (vm *VM) nfResolvedCurrencySymbol(ref uint32, view nfCLDRView) string {
	code := vm.slotStr(ref, nfCurrency, "")
	switch vm.slotStr(ref, nfCurDisplay, "symbol") {
	case "code":
		return code
	case "narrowSymbol":
		return view.currencySymbol(code, true)
	}
	return view.currencySymbol(code, false)
}

// nfCurrencyAlphaAbuts reports whether the symbol character that would abut the digits is
// alphanumeric — the condition under which CLDR's -alphaNextToNumber pattern variants (with their
// separating space) apply: en renders currencyDisplay:"code" as "USD 987.00" but keeps "$987.00".
// The abutting side comes from the standard pattern: a prefix ¤ abuts with its LAST character, a
// suffix ¤ with its first.
func nfCurrencyAlphaAbuts(view nfCLDRView, symbol string) bool {
	if symbol == "" {
		return false
	}
	std, _ := view.currencyPatterns(false)
	pre, _, _ := nfSplitPattern(strings.SplitN(std, ";", 2)[0])
	var r rune
	if strings.ContainsRune(pre, '¤') {
		for _, c := range symbol { // last rune
			r = c
		}
	} else {
		for _, c := range symbol {
			r = c
			break
		}
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// nfCompactCurrencyParts types a compact-currency affix ("¤0K" split around its zeros): the ¤
// placeholder becomes the currency part, the abbreviation text "compact", and the whitespace
// adjacent to the number a literal. `prefix` says which side of the number the affix sits on.
func nfCompactCurrencyParts(affix, symbol string, prefix bool) []nfPart {
	var parts []nfPart
	rest := affix
	for {
		i := strings.IndexRune(rest, '¤')
		if i < 0 {
			break
		}
		parts = append(parts, nfAnnotationParts(rest[:i], "compact", prefix)...)
		parts = append(parts, nfPart{"currency", symbol})
		rest = rest[i+len("¤"):]
	}
	return append(parts, nfAnnotationParts(rest, "compact", prefix)...)
}

// nfNamePatternParts renders currencyFormats' unitPattern around the number: pattern text becomes
// literals and {1} the "currency" part ({1} may precede or follow {0}).
func nfNamePatternParts(pat, name string) (pre, suf []nfPart) {
	side := func(text string) []nfPart {
		var out []nfPart
		for text != "" {
			j := strings.Index(text, "{1}")
			if j < 0 {
				out = append(out, nfPart{"literal", text})
				break
			}
			if j > 0 {
				out = append(out, nfPart{"literal", text[:j]})
			}
			out = append(out, nfPart{"currency", name})
			text = text[j+3:]
		}
		return out
	}
	i := strings.Index(pat, "{0}")
	if i < 0 {
		return nil, side(" " + strings.ReplaceAll(pat, "{1}", name))
	}
	return side(pat[:i]), side(pat[i+3:])
}

// affixParts splits a percent affix into its typed parts: the percent sign itself, and the literal
// text (a space, a bidi mark) CLDR puts around it.
func affixParts(affix, percent string) []nfPart {
	i := strings.IndexByte(affix, '%')
	if i < 0 {
		if affix == "" {
			return nil
		}
		return []nfPart{{"literal", affix}}
	}
	var parts []nfPart
	if i > 0 {
		parts = append(parts, nfPart{"literal", affix[:i]})
	}
	parts = append(parts, nfPart{"percentSign", percent})
	if rest := affix[i+1:]; rest != "" {
		parts = append(parts, nfPart{"literal", rest})
	}
	return parts
}

// groupIntegerParts splits an integer digit string into integer/group parts using the locale's
// grouping sizes and separator. The primary group (least significant) may be wider than the rest —
// the Indic lakh grouping is 3 then 2s, so 100000 is "1,00,000" in en-IN but "100,000" in en-US.
//
// `grouping` is [[UseGrouping]]: "false" never groups, "always" always does. `minDigits` is the
// CLDR minimumGroupingDigits rule the caller resolved: how many digits must stand before the FIRST
// (least significant) separator for grouping to happen at all — 2 under "min2" (1000 stays "1000"
// but 10000 becomes "10,000"), the locale's own value under "auto" (1 for en, 2 for pt-PT/es), 1
// under "always". en-IN 100000 still groups under min2 ("1,00,000") because three digits precede
// the first separator, even though the leading group itself is one digit wide.
func groupIntegerParts(intStr, grouping, separator string, primary, secondary, minDigits int) []nfPart {
	n := len(intStr)
	if primary <= 0 { // the pattern does not group: only "always" does, by threes (ICU's Grouper)
		if grouping != "always" {
			return []nfPart{{"integer", intStr}}
		}
		primary, secondary = 3, 3
	}
	if grouping == "false" || n <= primary {
		return []nfPart{{"integer", intStr}}
	}
	// Cut points from the right: primary digits, then secondary digits each.
	cuts := []int{n - primary}
	for c := cuts[0] - secondary; c > 0; c -= secondary {
		cuts = append(cuts, c)
	}
	if cuts[0] < minDigits {
		return []nfPart{{"integer", intStr}}
	}
	var parts []nfPart
	prev := 0
	for i := len(cuts) - 1; i >= 0; i-- {
		parts = append(parts, nfPart{"integer", intStr[prev:cuts[i]]}, nfPart{"group", separator})
		prev = cuts[i]
	}
	return append(parts, nfPart{"integer", intStr[prev:]})
}

// ── number rendering (big.Rat exact decimal rounding) ────────────────────────────────

func nfPadInt(intStr string, minInt int) string {
	for len(intStr) < minInt {
		intStr = "0" + intStr
	}
	return intStr
}

// formatFraction renders x with [minFrac, maxFrac] fraction digits (ToRawFixed): round to maxFrac
// places (rounding to a multiple of `increment` when >1), strip trailing zeros down to minFrac, and
// left-pad the integer part to minInt digits.
func formatFraction(r *big.Rat, minInt, minFrac, maxFrac, increment int, mode string) string {
	if r == nil {
		return nfPadInt("0", minInt)
	}
	intStr, fracStr := roundRatToDecimal(r, maxFrac, increment, mode)
	for len(fracStr) > minFrac && fracStr[len(fracStr)-1] == '0' {
		fracStr = fracStr[:len(fracStr)-1]
	}
	intStr = nfPadInt(intStr, minInt)
	if fracStr == "" {
		return intStr
	}
	return intStr + "." + fracStr
}

// formatByPriority is FormatNumericToString step 5, the roundingPriority "morePrecision"/"lessPrecision"
// rounding types: BOTH ToRawPrecision and ToRawFixed are computed and one is chosen by rounding
// magnitude — the base-10 exponent of the last digit each would round at. ToRawPrecision reports
// e − maxSig + 1, where e is the exponent of its ROUNDED result (a carry moves it: 9.99 → 10);
// ToRawFixed reports −maxFrac. A smaller magnitude means more places kept, i.e. the more precise result,
// and the tie goes to ToRawPrecision for morePrecision / ToRawFixed for lessPrecision.
func formatByPriority(r *big.Rat, minInt, minSig, maxSig, minFrac, maxFrac, increment int, mode string, more bool) string {
	sResult := formatSignificant(r, minInt, minSig, maxSig, mode)
	fResult := formatFraction(r, minInt, minFrac, maxFrac, increment, mode)
	sMag := decimalExponent(sResult) - maxSig + 1
	fMag := -maxFrac
	if more == (sMag <= fMag) {
		return sResult
	}
	return fResult
}

// decimalExponent recovers ⌊log10(v)⌋ from an already-rendered non-negative decimal string. A value of
// zero has exponent 0, matching ToRawPrecision's x = 0 branch.
func decimalExponent(s string) int {
	intStr, fracStr := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intStr, fracStr = s[:i], s[i+1:]
	}
	if t := strings.TrimLeft(intStr, "0"); t != "" {
		return len(t) - 1
	}
	for i := 0; i < len(fracStr); i++ {
		if fracStr[i] != '0' {
			return -(i + 1)
		}
	}
	return 0
}

// formatSignificant renders x with [minSig, maxSig] significant digits (ToRawPrecision): round to maxSig
// significant digits, then strip trailing zeros down to minSig.
func formatSignificant(r *big.Rat, minInt, minSig, maxSig int, mode string) string {
	if r == nil || r.Sign() == 0 {
		s := nfPadInt("0", minInt)
		if minSig > 1 {
			s += "." + strings.Repeat("0", minSig-1)
		}
		return s
	}
	// Fraction digits to render maxSig significant digits = maxSig-1-floor(log10(x)). This handles x<1
	// (leading fraction zeros are NOT significant: 0.001234 to 5 sig needs 7 fraction digits) and x>=1
	// (negative → round off low integer digits) uniformly.
	fracDigits := maxSig - 1 - ratExponent(r, false)
	intStr, fracStr := roundRatToDecimal(r, fracDigits, 1, mode)
	// Rounding can carry into a new integer digit (e.g. 9.99 → 10); recompute significant count from
	// the rendered digits. Significant digits = all digits from the first non-zero one.
	sig := significantCount(intStr, fracStr)
	// strip trailing fraction zeros while we stay at or above minSig
	for len(fracStr) > 0 && fracStr[len(fracStr)-1] == '0' && sig > minSig {
		fracStr = fracStr[:len(fracStr)-1]
		sig--
	}
	// pad trailing fraction zeros up to minSig
	for sig < minSig {
		fracStr += "0"
		sig++
	}
	intStr = nfPadInt(intStr, minInt)
	if fracStr == "" {
		return intStr
	}
	return intStr + "." + fracStr
}

// significantCount counts significant digits across the integer+fraction rendering: for a non-zero
// integer part, every integer digit plus every fraction digit; for "0", the fraction digits after
// the leading zeros.
func significantCount(intStr, fracStr string) int {
	if strings.Trim(intStr, "0") != "" {
		return len(strings.TrimLeft(intStr, "0")) + len(fracStr)
	}
	return len(fracStr) - leadingZeros(fracStr)
}

func leadingZeros(s string) int {
	n := 0
	for _, c := range s {
		if c == '0' {
			n++
		} else {
			break
		}
	}
	return n
}

// roundRatToDecimal rounds r to `frac` decimal places (frac may be negative — round off low integer
// digits, e.g. to maxSig significant digits) using the rounding mode, rounding to a multiple of
// `increment` (>=1) of the last kept place. Returns the integer and fraction digit strings.
func roundRatToDecimal(r *big.Rat, frac, increment int, mode string) (intStr, fracStr string) {
	scaled := new(big.Rat).Set(r)
	if frac >= 0 {
		scaled.Mul(scaled, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(frac)), nil)))
	} else {
		scaled.Quo(scaled, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(-frac)), nil)))
	}
	var n *big.Int
	if increment > 1 {
		incr := big.NewInt(int64(increment))
		n = roundRatToInt(new(big.Rat).Quo(scaled, new(big.Rat).SetInt(incr)), mode)
		n.Mul(n, incr)
	} else {
		n = roundRatToInt(scaled, mode)
	}
	if frac < 0 { // re-append the rounded-off integer zeros
		digits := n.String() + strings.Repeat("0", -frac)
		return digits, ""
	}
	digits := n.String()
	if frac == 0 {
		return digits, ""
	}
	for len(digits) <= frac {
		digits = "0" + digits
	}
	cut := len(digits) - frac
	return digits[:cut], digits[cut:]
}

// ratShift returns r × 10^n exactly.
func ratShift(r *big.Rat, n int) *big.Rat {
	if n == 0 {
		return new(big.Rat).Set(r)
	}
	pow := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(absInt(n))), nil))
	if n > 0 {
		return new(big.Rat).Mul(r, pow)
	}
	return new(big.Rat).Quo(r, pow)
}

// ratExponent returns the base-10 exponent of |r|: floor(log10(|r|)) for scientific, floored to a
// multiple of 3 for engineering. It is computed EXACTLY (digit counts of numerator/denominator, then
// corrected by comparing against the exact powers of ten) rather than through math.Log10, because r
// can carry more precision — and more magnitude — than a float64 holds.
func ratExponent(r *big.Rat, engineering bool) int {
	if r == nil || r.Sign() == 0 {
		return 0
	}
	m := new(big.Rat).Abs(r)
	// len(digits(num)) - len(digits(denom)) is within 1 of floor(log10) + 1; the loops below fix it up.
	e := len(m.Num().String()) - len(m.Denom().String())
	for ratShift(oneRat, e).Cmp(m) > 0 { // ensure 10^e <= |r|
		e--
	}
	for ratShift(oneRat, e+1).Cmp(m) <= 0 { // ... and |r| < 10^(e+1)
		e++
	}
	if engineering {
		e = int(math.Floor(float64(e)/3.0)) * 3
	}
	return e
}

var oneRat = new(big.Rat).SetInt64(1)

func roundRatToInt(r *big.Rat, mode string) *big.Int {
	q := new(big.Int)
	rem := new(big.Int)
	q.QuoRem(r.Num(), r.Denom(), rem)
	if rem.Sign() == 0 {
		return q
	}
	// fractional part magnitude vs half
	twiceRem := new(big.Int).Abs(new(big.Int).Mul(rem, big.NewInt(2)))
	cmpHalf := twiceRem.Cmp(new(big.Int).Abs(r.Denom())) // -1 below .5, 0 == .5, 1 above
	neg := r.Sign() < 0
	up := false // round magnitude away from zero?
	// The "infinity"/"zero"/"half-*" modes are the sign-folded (unsigned) modes from
	// unsignedRoundingMode — they describe the magnitude direction directly, so they ignore neg.
	switch mode {
	case "infinity":
		up = true
	case "zero":
		up = false
	case "half-infinity":
		up = cmpHalf >= 0
	case "half-zero":
		up = cmpHalf > 0
	case "half-even":
		up = cmpHalf > 0 || (cmpHalf == 0 && q.Bit(0) == 1)
	case "ceil":
		up = !neg
	case "floor":
		up = neg
	case "expand":
		up = true
	case "trunc":
		up = false
	case "halfCeil":
		up = (cmpHalf > 0) || (cmpHalf == 0 && !neg)
	case "halfFloor":
		up = (cmpHalf > 0) || (cmpHalf == 0 && neg)
	case "halfExpand":
		up = cmpHalf >= 0
	case "halfTrunc":
		up = cmpHalf > 0
	case "halfEven":
		if cmpHalf > 0 {
			up = true
		} else if cmpHalf == 0 {
			up = q.Bit(0) == 1 // round to even
		}
	default:
		up = cmpHalf >= 0
	}
	if up {
		if neg {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return q
}

// ── supportedLocalesOf ───────────────────────────────────────────────────────────────

// intlSupportedLocalesOf is a service's supportedLocalesOf: SupportedLocales over the service's
// available locales, named method in its errors.
func intlSupportedLocalesOf(svc intlService, method string) HostFunc {
	return func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		requested, err := vm.canonicalizeLocaleList(arg(args, 0))
		if err != nil {
			return value.Undefined, err
		}
		optsRef, err := vm.coerceOptionsToObject(arg(args, 1), method)
		if err != nil {
			return value.Undefined, err
		}
		if _, _, err := vm.getEnumOption(optsRef, "localeMatcher", []string{"lookup", "best fit"}, "best fit"); err != nil {
			return value.Undefined, err
		}
		// LookupSupportedLocales: keep a locale whose extension-free form has a best available
		// locale, as requested (extensions included).
		vals := make([]value.Value, 0, len(requested))
		for _, l := range requested {
			noExt := l
			if lc, ok := canonicalizeUnicodeLocale(l); ok {
				noExt = lc.baseName()
			}
			if svc.bestAvailableLocale(noExt) == "" {
				continue
			}
			s, err := vm.AllocString(l)
			if err != nil {
				return value.Undefined, err
			}
			vals = append(vals, s)
		}
		return vm.arrayFromValues(vals)
	}
}

// ── option-reading helpers (shared by NumberFormat) ──────────────────────────────────

// coerceOptions is GetOptionsObject: undefined → a null-prototype object, any other non-object
// rejected.
func (vm *VM) coerceOptions(v value.Value) (uint32, error) {
	if v == value.Undefined {
		o, err := vm.nullProtoObject()
		if err != nil {
			return 0, err
		}
		return o.Ref(), nil
	}
	if !v.IsObjectLike() {
		return 0, vm.throwType("invalid_argument")
	}
	return v.Ref(), nil
}

// coerceOptionsToObject is CoerceOptionsToObject: undefined → a null-prototype object, a primitive
// boxed, null rejected in method's name.
func (vm *VM) coerceOptionsToObject(v value.Value, method string) (uint32, error) {
	switch v {
	case value.Undefined:
		o, err := vm.nullProtoObject()
		if err != nil {
			return 0, err
		}
		return o.Ref(), nil
	case value.Null:
		return 0, vm.throwType(method + " called on null or undefined")
	}
	o, err := vm.toObject(v)
	if err != nil {
		return 0, err
	}
	return o.Ref(), nil
}

func (vm *VM) nfGetStringOption(optsRef uint32, name string) (string, bool, error) {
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

func (vm *VM) getEnumOption(optsRef uint32, name string, allowed []string, dflt string) (string, bool, error) {
	s, set, err := vm.nfGetStringOption(optsRef, name)
	if err != nil {
		return "", false, err
	}
	if !set {
		return dflt, false, nil
	}
	if !contains(allowed, s) {
		return "", false, vm.throwRange("invalid value for option " + name + ": " + s)
	}
	return s, true, nil
}

// getNumberOptionRaw is DefaultNumberOption with no fallback (reports whether present): reads name,
// ToNumber, and throws RangeError if non-finite or outside [min, max]. Returns floor(value).
func (vm *VM) getNumberOptionRaw(optsRef uint32, name string, min, max float64) (float64, bool, error) {
	v, err := vm.getMember(optsRef, name)
	if err != nil {
		return 0, false, err
	}
	if v == value.Undefined {
		return 0, false, nil
	}
	n, err := vm.toNumberErr(v)
	if err != nil {
		return 0, false, err
	}
	if math.IsNaN(n) || math.IsInf(n, 0) || n < min || n > max {
		return 0, false, vm.throwRange(name + " value is out of range")
	}
	return math.Floor(n), true, nil
}

func (vm *VM) getNumberOption(optsRef uint32, name string, min, max, dflt float64) (float64, bool, error) {
	v, err := vm.getMember(optsRef, name)
	if err != nil {
		return 0, false, err
	}
	if v == value.Undefined {
		return dflt, false, nil
	}
	n, err := vm.toNumberErr(v)
	if err != nil {
		return 0, false, err
	}
	if math.IsNaN(n) || n < min || n > max {
		return 0, false, vm.throwRange(name + " value is out of range")
	}
	return math.Floor(n), true, nil
}

// getUseGrouping resolves the useGrouping option with GetStringOrBooleanOption's semantics
// (boolean | "auto"|"always"|"min2"), which differ from a plain enum read in three observable
// ways: EVERY falsy value (false, 0, null, "") answers false, the strings "true"/"false" answer
// the FALLBACK rather than throwing, and the fallback itself is "min2" — not "auto" — when the
// notation is compact.
func (vm *VM) getUseGrouping(optsRef uint32, notation string) (value.Value, error) {
	fallback := "auto"
	if notation == "compact" {
		fallback = "min2"
	}
	v, err := vm.getMember(optsRef, "useGrouping")
	if err != nil {
		return value.Undefined, err
	}
	if v == value.Undefined {
		return vm.AllocString(fallback)
	}
	if v == value.True {
		return vm.AllocString("always")
	}
	if !vm.toBoolean(v) {
		return value.False, nil
	}
	s, err := vm.toStringErr(v)
	if err != nil {
		return value.Undefined, err
	}
	if s == "true" || s == "false" {
		return vm.AllocString(fallback)
	}
	if !contains([]string{"min2", "auto", "always"}, s) {
		return value.Undefined, vm.throwRange("invalid useGrouping: " + s)
	}
	return vm.AllocString(s)
}

// resolveLocale is ResolveLocale for a service with NO relevant extension keys (PluralRules,
// ListFormat, DisplayNames, Segmenter): the first requested locale the service has data for wins,
// else the default locale, and every -u- keyword but va-posix is dropped because none of them is
// applied. A requested locale with NO data must fall through, or supportedLocalesOf and
// resolvedOptions disagree about it (the ECMA-402 consistency invariant).
func (vm *VM) resolveLocale(requested []string, svc intlService) string {
	locale, _ := vm.resolveLocaleKeys(requested, svc, nil)
	return locale
}

// currencyDigits is CurrencyDigits: CLDR's fraction digits for the currency, 2 for one CLDR has no
// count for.
func currencyDigits(code string) int {
	if d, ok := nfCurrencyDigits()[strings.ToUpper(code)]; ok {
		return d
	}
	return 2
}

func isWellFormedCurrency(s string) bool { return len(s) == 3 && isAlphaStr(s) }

// isWellFormedUnit: a sanctioned single unit, or "<num>-per-<den>" of two sanctioned single units.
func isWellFormedUnit(s string) bool {
	if s == "" {
		return false
	}
	parts := strings.SplitN(s, "-per-", 2)
	for _, p := range parts {
		if !sanctionedUnitSet[p] {
			return false
		}
	}
	return true
}
