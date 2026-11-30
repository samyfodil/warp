package runtime

// Temporal (proposal). Each Temporal type is an exotic object whose ObjInternalOff points to a
// TagTemporal* internal cell (see value.go for layouts). We implement the ISO 8601 calendar and the
// real IANA time-zone database (Go's time/tzdata) only — non-ISO calendars throw. Calendar arithmetic
// reuses Go's time package in UTC (proleptic Gregorian, matching the Date implementation). Instant /
// ZonedDateTime epoch nanoseconds are a signed 128-bit integer stored as {hi int64, lo uint64} and
// exposed to JS as a BigInt; math/big does the transient arithmetic at that boundary.
//
// This file holds the substrate: the Temporal namespace, the per-type install helper, the object
// construction + brand-check helpers, and the shared option/number/time utilities every type uses.
// Each concrete type lives in temporal_<type>.go.

import (
	"maps"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// tempKind indexes vm.temporalProtos / vm.temporalCtors.
const (
	tkDuration = iota
	tkTime
	tkDate
	tkDateTime
	tkYearMonth
	tkMonthDay
	tkInstant
	tkZonedDateTime
)

// ── install ───────────────────────────────────────────────────────────────────────

func (vm *VM) installTemporal() error {
	ns, err := vm.newObject()
	if err != nil {
		return err
	}
	if err := vm.setToStringTag(ns.Ref(), "Temporal"); err != nil {
		return err
	}
	// Each type installs its ctor as a property of the namespace and records its proto/ctor refs.
	for _, install := range []func(value.Value) error{
		vm.installTemporalDuration,
		vm.installTemporalPlainTime,
		vm.installTemporalPlainDate,
		vm.installTemporalPlainDateTime,
		vm.installTemporalPlainYearMonth,
		vm.installTemporalPlainMonthDay,
		vm.installTemporalInstant,
		vm.installTemporalZonedDateTime,
	} {
		if err := install(ns); err != nil {
			return err
		}
	}
	if err := vm.installTemporalNow(ns); err != nil {
		return err
	}
	return vm.DefineGlobal("Temporal", ns)
}

// installTemporalCtor creates a Temporal type's constructor (NOT global — a property of the namespace),
// links it to its prototype, sets @@toStringTag, attaches statics, and records the proto/ctor refs.
func (vm *VM) installTemporalCtor(ns value.Value, name string, kind int, proto value.Value, ctor HostFunc, ctorLen int, statics map[string]HostFunc) (value.Value, error) {
	vm.temporalProtos[kind] = proto.Ref()
	fn, err := vm.DefineHostFunc(ctor)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.setFuncName(fn.Ref(), name); err != nil {
		return value.Undefined, err
	}
	if err := vm.setFuncLength(fn.Ref(), float64(ctorLen)); err != nil {
		return value.Undefined, err
	}
	protoKey, err := vm.internPropKey("prototype")
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.defineOwnProp(fn.Ref(), protoKey, proto, 0); err != nil { // .prototype: flags 0
		return value.Undefined, err
	}
	if err := vm.setHidden(proto, "constructor", fn); err != nil {
		return value.Undefined, err
	}
	if statics != nil {
		if err := vm.defineMethods(fn, statics); err != nil {
			return value.Undefined, err
		}
	}
	if err := vm.setToStringTag(proto.Ref(), "Temporal."+name); err != nil {
		return value.Undefined, err
	}
	if err := vm.setHidden(ns, name, fn); err != nil {
		return value.Undefined, err
	}
	vm.temporalCtors[kind] = fn.Ref()
	return fn, nil
}

// installGetters defines a set of non-enumerable, configurable accessor getters on proto, in sorted
// order.
func (vm *VM) installGetters(protoRef uint32, getters map[string]HostFunc) error {
	for _, name := range slices.Sorted(maps.Keys(getters)) {
		if err := vm.installGetter(protoRef, name, getters[name]); err != nil {
			return err
		}
	}
	return nil
}

// ── construction + brand checks ─────────────────────────────────────────────────────

// requireNew rejects a Temporal constructor called without `new` (its plain-call `this` is the
// namespace object, so the global ctors' !this.IsObjectLike() check does not apply here).
func (vm *VM) requireNew(name string) error {
	if !vm.hostNewTarget.IsFunction() {
		return vm.throwType("Constructor Temporal." + name + " requires 'new'")
	}
	return nil
}

// newTemporal creates a fresh exotic object (proto = the kind's prototype) with an internal cell of the
// given tag/size, returning the object value and its cell ref. Used for from()/with()/arithmetic results.
func (vm *VM) newTemporal(kind int, tag uint8, bodySize int) (value.Value, uint32, error) {
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, 0, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.temporalProtos[kind])
	c, err := vm.mem.Alloc(tag, uint32(bodySize))
	if err != nil {
		return value.Undefined, 0, err
	}
	vm.setObjInternal(obj.Ref(), uint32(c))
	return obj, uint32(c), nil
}

// attachTemporal attaches a fresh internal cell of tag/size to a constructor's pre-built `this`
// (whose [[Prototype]] the VM already set from newTarget.prototype). Returns the cell ref.
func (vm *VM) attachTemporal(this value.Value, tag uint8, bodySize int) (uint32, error) {
	c, err := vm.mem.Alloc(tag, uint32(bodySize))
	if err != nil {
		return 0, err
	}
	vm.setObjInternal(this.Ref(), uint32(c))
	return uint32(c), nil
}

// temporalCell brand-checks v as a Temporal object of the given tag and returns its internal cell.
func (vm *VM) temporalCell(v value.Value, tag uint8) (uint32, bool) {
	if !v.IsObjectLike() {
		return 0, false
	}
	cell := vm.objInternal(v.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != tag {
		return 0, false
	}
	return cell, true
}

// requireTemporal is temporalCell with a TypeError on mismatch (the receiver brand check methods use).
func (vm *VM) requireTemporal(v value.Value, tag uint8, method string) (uint32, error) {
	if cell, ok := vm.temporalCell(v, tag); ok {
		return cell, nil
	}
	return 0, vm.throwType(method + " called on incompatible receiver")
}

// ── int32 field helpers ──────────────────────────────────────────────────────────────

func (vm *VM) readI32(cell uint32, off int) int { return int(int32(vm.readU32(cell, off))) }
func (vm *VM) writeI32(cell uint32, off, v int) { vm.writeU32(cell, off, uint32(int32(v))) }

func (vm *VM) readF64(cell uint32, off int) float64 {
	lo := uint64(vm.readU32(cell, off))
	hi := uint64(vm.readU32(cell, off+4))
	return math.Float64frombits(lo | hi<<32)
}
func (vm *VM) writeF64(cell uint32, off int, f float64) {
	bits := math.Float64bits(f)
	vm.writeU32(cell, off, uint32(bits))
	vm.writeU32(cell, off+4, uint32(bits>>32))
}

func (vm *VM) readI64(cell uint32, off int) int64 {
	lo := uint64(vm.readU32(cell, off))
	hi := uint64(vm.readU32(cell, off+4))
	return int64(lo | hi<<32)
}
func (vm *VM) writeI64(cell uint32, off int, v int64) {
	vm.writeU32(cell, off, uint32(uint64(v)))
	vm.writeU32(cell, off+4, uint32(uint64(v)>>32))
}

func (vm *VM) readU64(cell uint32, off int) uint64 {
	return uint64(vm.readU32(cell, off)) | uint64(vm.readU32(cell, off+4))<<32
}
func (vm *VM) writeU64(cell uint32, off int, v uint64) {
	vm.writeU32(cell, off, uint32(v))
	vm.writeU32(cell, off+4, uint32(v>>32))
}

// read/writeI128 store a signed 128-bit integer as {hi int64, lo uint64}: value = hi·2^64 + lo, which is
// exactly two's-complement (the high word interpreted signed). Used for epoch nanoseconds.
var twoPow64 = new(big.Int).Lsh(big.NewInt(1), 64)

func (vm *VM) readI128(cell uint32, hiOff, loOff int) *big.Int {
	hi := big.NewInt(vm.readI64(cell, hiOff))
	hi.Mul(hi, twoPow64)
	lo := new(big.Int).SetUint64(vm.readU64(cell, loOff))
	return hi.Add(hi, lo)
}
func (vm *VM) writeI128(cell uint32, hiOff, loOff int, v *big.Int) {
	q := new(big.Int)
	m := new(big.Int)
	q.DivMod(v, twoPow64, m) // Euclidean: m in [0, 2^64)
	vm.writeI64(cell, hiOff, q.Int64())
	vm.writeU64(cell, loOff, m.Uint64())
}

// ── number coercions (spec abstract ops) ──────────────────────────────────────────────

// toIntegerWithTruncation: ToNumber then truncate toward zero; NaN/±0 → 0; ±∞ → ±∞.
func (vm *VM) toIntegerWithTruncation(v value.Value) (float64, error) {
	n, err := vm.toNumberErr(v)
	if err != nil {
		return 0, err
	}
	// ToIntegerWithTruncation step 2 rejects NaN and ±Infinity ALIKE: `new Temporal.PlainDate(undefined, 11, 24)`
	// is a RangeError, not a silent year 0.
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, vm.throwRange("a Temporal field must be a finite number")
	}
	return math.Trunc(n), nil
}

// toIntegerIfIntegral: ToNumber; must be an integral Number (else RangeError); returns ℝ(number).
// Duration field coercion uses this.
func (vm *VM) toIntegerIfIntegral(v value.Value, what string) (float64, error) {
	n, err := vm.toNumberErr(v)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) {
		return 0, vm.throwRange(what + " must be an integer")
	}
	return n + 0, nil // +0 normalizes -0
}

// toPositiveIntegerWithTruncation: toIntegerWithTruncation then require > 0.
func (vm *VM) toPositiveIntegerWithTruncation(v value.Value, what string) (float64, error) {
	n, err := vm.toIntegerWithTruncation(v)
	if err != nil {
		return 0, err
	}
	if n <= 0 {
		return 0, vm.throwRange(what + " must be positive")
	}
	return n, nil
}

// ── options object handling ────────────────────────────────────────────────────────

// getOptionsObject: undefined → 0 (treated as an empty options object); an object → its ref;
// anything else → TypeError.
func (vm *VM) getOptionsObject(v value.Value) (uint32, error) {
	if v == value.Undefined {
		return 0, nil
	}
	if v.IsObjectLike() {
		return v.Ref(), nil
	}
	return 0, vm.throwType("options must be an object or undefined")
}

// getStringOption reads options[prop] as a string; undefined → def; validates against allowed (when
// non-nil). opts==0 means no options object (returns def).
func (vm *VM) getStringOption(opts uint32, prop string, allowed []string, def string) (string, error) {
	if opts == 0 {
		return def, nil
	}
	v, err := vm.getMember(opts, prop)
	if err != nil {
		return "", err
	}
	if v == value.Undefined {
		return def, nil
	}
	s, err := vm.toStringErr(v)
	if err != nil {
		return "", err
	}
	if allowed != nil {
		ok := false
		for _, a := range allowed {
			if a == s {
				ok = true
				break
			}
		}
		if !ok {
			return "", vm.throwRange("invalid value '" + s + "' for option " + prop)
		}
	}
	return s, nil
}

// toTemporalOverflow reads options.overflow ∈ {constrain, reject}, default constrain.
func (vm *VM) toTemporalOverflow(opts uint32) (string, error) {
	return vm.getStringOption(opts, "overflow", []string{"constrain", "reject"}, "constrain")
}

// toRoundingMode reads options.roundingMode (the full set), default def.
func (vm *VM) toRoundingMode(opts uint32, def string) (string, error) {
	return vm.getStringOption(opts, "roundingMode",
		[]string{"ceil", "floor", "expand", "trunc", "halfCeil", "halfFloor", "halfExpand", "halfTrunc", "halfEven"}, def)
}

// getRoundingIncrement reads options.roundingIncrement as a positive integer ≤ 1e9, default 1.
func (vm *VM) getRoundingIncrement(opts uint32) (int, error) {
	if opts == 0 {
		return 1, nil
	}
	v, err := vm.getMember(opts, "roundingIncrement")
	if err != nil {
		return 0, err
	}
	if v == value.Undefined {
		return 1, nil
	}
	n, err := vm.toIntegerWithTruncation(v)
	if err != nil {
		return 0, err
	}
	if n < 1 || n > 1e9 {
		return 0, vm.throwRange("roundingIncrement out of range")
	}
	return int(n), nil
}

// maxDurationRoundingIncrement is MaximumTemporalDurationRoundingIncrement: how many of `unit` fit in
// the next larger one. Returns 0 for UNSET — the calendar units (day and larger) have no maximum.
func maxDurationRoundingIncrement(unit tunit) int64 {
	switch unit {
	case uHour:
		return 24
	case uMinute, uSecond:
		return 60
	case uMillisecond, uMicrosecond, uNanosecond:
		return 1000
	}
	return 0
}

// validateTemporalRoundingIncrement is ValidateTemporalRoundingIncrement(increment, dividend,
// inclusive): the increment may not exceed the maximum — `dividend` when inclusive, `dividend - 1`
// otherwise — and must divide the dividend evenly.
//
// `inclusive` separates "24 hours is a legal increment because it names a whole day" from "24 hours
// cannot be a sub-day rounding step"; callers differ on it for the SAME unit.
func (vm *VM) validateTemporalRoundingIncrement(inc int, dividend int64, inclusive bool) error {
	maximum := dividend
	if !inclusive {
		maximum = dividend - 1
	}
	if int64(inc) > maximum {
		return vm.throwRange("roundingIncrement is too large for the smallestUnit")
	}
	if dividend%int64(inc) != 0 {
		return vm.throwRange("roundingIncrement does not divide evenly into the next unit")
	}
	return nil
}

// validateRoundingIncrement is the DIFFERENCE form (GetDifferenceSettings): the maximum is the next
// larger unit, EXCLUSIVE, and a calendar unit has no maximum at all — `since`/`until` at
// smallestUnit "day" accept any increment up to 1e9.
func (vm *VM) validateRoundingIncrement(unit tunit, inc int) error {
	div := maxDurationRoundingIncrement(unit)
	if div == 0 {
		return nil
	}
	return vm.validateTemporalRoundingIncrement(inc, div, false)
}

// validateRoundIncrement is the ROUND form (PlainDateTime/ZonedDateTime.prototype.round): smallestUnit
// "day" has maximum 1, INCLUSIVE, so rounding to days admits an increment of exactly 1 and nothing else.
func (vm *VM) validateRoundIncrement(unit tunit, inc int) error {
	if unit == uDay {
		return vm.validateTemporalRoundingIncrement(inc, 1, true)
	}
	return vm.validateRoundingIncrement(unit, inc)
}

// validateInstantRoundIncrement is Temporal.Instant.prototype.round's form: an Instant has no calendar,
// so its increment is bounded by the SOLAR DAY (inclusive) rather than by the next larger unit —
// {smallestUnit:"hour", roundingIncrement:24} rounds to whole days and is legal, as are 1440 minutes
// and 86400 seconds.
func (vm *VM) validateInstantRoundIncrement(unit tunit, inc int) error {
	return vm.validateTemporalRoundingIncrement(inc, unitNanos(uDay)/unitNanos(unit), true)
}

// ── time-unit vocabulary ─────────────────────────────────────────────────────────────
// Units, smallest→largest, with plural acceptance. Index doubles as a magnitude ordering.

type tunit int

const (
	uNanosecond tunit = iota
	uMicrosecond
	uMillisecond
	uSecond
	uMinute
	uHour
	uDay
	uWeek
	uMonth
	uYear
	uAuto // sentinel for "auto" largestUnit / smallestUnit defaults
	uNone // not provided
)

var unitNames = map[string]tunit{
	"nanosecond": uNanosecond, "nanoseconds": uNanosecond,
	"microsecond": uMicrosecond, "microseconds": uMicrosecond,
	"millisecond": uMillisecond, "milliseconds": uMillisecond,
	"second": uSecond, "seconds": uSecond,
	"minute": uMinute, "minutes": uMinute,
	"hour": uHour, "hours": uHour,
	"day": uDay, "days": uDay,
	"week": uWeek, "weeks": uWeek,
	"month": uMonth, "months": uMonth,
	"year": uYear, "years": uYear,
	"auto": uAuto,
}

// getTemporalUnit reads options[prop] as a unit name (singular or plural). undefined → def. "auto"
// is accepted only when allowAuto. Returns uNone when default is uNone and absent.
func (vm *VM) getTemporalUnit(opts uint32, prop string, def tunit, allowAuto bool) (tunit, error) {
	if opts == 0 {
		return def, nil
	}
	v, err := vm.getMember(opts, prop)
	if err != nil {
		return uNone, err
	}
	if v == value.Undefined {
		return def, nil
	}
	s, err := vm.toStringErr(v)
	if err != nil {
		return uNone, err
	}
	u, ok := unitNames[s]
	if !ok || (u == uAuto && !allowAuto) {
		return uNone, vm.throwRange("invalid unit '" + s + "' for option " + prop)
	}
	return u, nil
}

// ── rounding ──────────────────────────────────────────────────────────────────────────

// incrementNanos is the rounding step for `inc` units of `u`, in nanoseconds.
//
// It returns a big.Int because the product does NOT fit in an int64: roundingIncrement goes up to
// 1e9 and a day is 8.64e13 ns, so the largest legal step is 8.64e22.
func incrementNanos(u tunit, inc int) *big.Int {
	return new(big.Int).Mul(big.NewInt(unitNanos(u)), big.NewInt(int64(inc)))
}

// roundNumberToIncrement rounds x (a quotient numerator over increment) per a rounding mode.
// Implemented on big.Int to keep nanosecond-scale exactness. Returns the rounded multiple of
// increment as a *big.Int.
func roundToIncrement(x *big.Int, inc *big.Int, mode string) *big.Int {
	if inc.Sign() <= 0 { // defensive: a non-positive increment is always an upstream bug — never divide by it
		return new(big.Int).Set(x)
	}
	q := new(big.Int)
	r := new(big.Int)
	q.QuoRem(x, inc, r) // truncated quotient, remainder has sign of x
	if r.Sign() == 0 {
		return new(big.Int).Mul(q, inc)
	}
	// rounding decision on the remainder
	neg := x.Sign() < 0
	r2 := new(big.Int).Abs(r)
	r2.Lsh(r2, 1) // 2*|r|
	cmp := r2.CmpAbs(inc)
	up := false
	switch mode {
	case "trunc":
		up = false
	case "ceil":
		up = !neg
	case "floor":
		up = neg
	case "expand":
		up = true
	case "halfTrunc":
		up = cmp > 0
	case "halfCeil":
		if cmp == 0 {
			up = !neg
		} else {
			up = cmp > 0
		}
	case "halfFloor":
		if cmp == 0 {
			up = neg
		} else {
			up = cmp > 0
		}
	case "halfExpand":
		up = cmp >= 0
	case "halfEven":
		if cmp > 0 {
			up = true
		} else if cmp == 0 {
			up = q.Bit(0) == 1
		}
	default: // halfExpand default
		up = cmp >= 0
	}
	out := new(big.Int).Mul(q, inc)
	if up {
		if neg {
			out.Sub(out, inc)
		} else {
			out.Add(out, inc)
		}
	}
	return out
}

// ── small shared helpers ───────────────────────────────────────────────────────────

// padInt formats n as a zero-padded decimal of at least width digits (n ≥ 0).
func padInt(n, width int) string {
	s := strconv.Itoa(n)
	for len(s) < width {
		s = "0" + s
	}
	return s
}

// fractionString renders the sub-second fields as a fractional-second suffix (".xxx") honoring a
// fractionalDigits setting: -1 = auto (trim trailing zeros, omit if zero), 0 = omit, n = exactly n.
func fractionString(ms, us, ns, digits int) string {
	total := ms*1_000_000 + us*1_000 + ns // nanoseconds within the second
	if digits == 0 {
		return ""
	}
	full := padInt(total, 9)
	if digits > 0 {
		if digits > 9 {
			digits = 9
		}
		return "." + full[:digits]
	}
	// auto
	full = strings.TrimRight(full, "0")
	if full == "" {
		return ""
	}
	return "." + full
}
