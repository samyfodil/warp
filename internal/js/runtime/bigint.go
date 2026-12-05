package runtime

// BigInt: an arbitrary-precision integer primitive (KindBigInt). The digits live in a TagBigInt cell
// in the arena (sign + big-endian magnitude, big.Int.Bytes()); each operation reconstructs a transient
// Go *big.Int, computes, and writes the result into a fresh cell — the big.Int is a compute helper,
// never persistent state. BigInt arithmetic/bitwise mixed with another type throws a TypeError;
// comparisons and == may cross to Number/String by mathematical value. Operands stay on the bytecode
// VM tier (a heap-ref primitive is not lowerable, like strings/objects).

import (
	"fmt"
	"math"
	"math/big"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// readBigInt reconstructs a transient *big.Int from a TagBigInt cell.
func (vm *VM) readBigInt(ref uint32) *big.Int { return vm.heap.ReadBigInt(ref) }

func (vm *VM) bigIntOf(v value.Value) *big.Int { return vm.readBigInt(v.Ref()) }

// newBigInt allocates a TagBigInt cell holding z and returns its value.
func (vm *VM) newBigInt(z *big.Int) (value.Value, error) {
	cell, err := vm.heap.NewBigInt(z)
	if err != nil {
		return value.Undefined, err
	}
	return value.NewBigInt(cell), nil
}

// bigIntString renders a BigInt as its decimal string.
func (vm *VM) bigIntString(v value.Value) string { return vm.bigIntOf(v).String() }

func (vm *VM) throwRange(msg string) error {
	return &ThrownError{Value: mustError(vm, "RangeError", msg)}
}

func (vm *VM) bigIntMixErr() error {
	return vm.throwType("Cannot mix BigInt and other types, use explicit conversions")
}

// numericBinop computes Sub/Mul/Div/Mod/Pow over two values: BigInt when either is a BigInt (mixing
// with a Number throws), else Number arithmetic — the shared path the VM dispatch uses.
// numericOpValue is the value→value core behind the lowered SvcNum* exits: the exact non-inline
// tails of the bytecode arithmetic/bitwise/unary arms — ToNumeric first (ToPrimitive hooks fire
// in operand order), BigInt math where both sides are BigInts, the mixed-type and >>>-on-BigInt
// TypeErrors — shared code, so the tiers cannot diverge. Unary ops ignore rhs.
func (vm *VM) numericOpValue(op bytecode.Op, lhs, rhs value.Value) (value.Value, error) {
	switch op {
	case bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpMod, bytecode.OpPow:
		return vm.numericBinop(op, lhs, rhs)
	case bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr:
		return vm.bitBinop(op, lhs, rhs)
	case bytecode.OpUShr:
		lnum, err := vm.toNumeric(lhs)
		if err != nil {
			return value.Undefined, err
		}
		rnum, err := vm.toNumeric(rhs)
		if err != nil {
			return value.Undefined, err
		}
		if lnum.IsBigInt() || rnum.IsBigInt() { // BigInts have no unsigned right shift
			return value.Undefined, vm.throwType("BigInts have no unsigned right shift, use >> instead")
		}
		return value.Number(float64(vm.toUint32(lnum) >> (vm.toUint32(rnum) & 31))), nil
	case bytecode.OpBitNot:
		nv, err := vm.toNumeric(lhs)
		if err != nil {
			return value.Undefined, err
		}
		if nv.IsBigInt() {
			return vm.bigIntNot(nv)
		}
		return value.Number(float64(^vm.toInt32(nv))), nil
	case bytecode.OpNeg:
		nv, err := vm.toNumeric(lhs)
		if err != nil {
			return value.Undefined, err
		}
		if nv.IsBigInt() {
			return vm.bigIntNeg(nv)
		}
		return value.Number(-nv.Number()), nil
	}
	return value.Undefined, fmt.Errorf("vm: numericOpValue: unexpected op %s", op)
}

func (vm *VM) numericBinop(op bytecode.Op, lhs, rhs value.Value) (value.Value, error) {
	// Fast path: both operands already numbers; skip ToPrimitive, the Symbol check and the BigInt branch.
	if lhs.IsNumber() && rhs.IsNumber() {
		x, y := lhs.Number(), rhs.Number()
		switch op {
		case bytecode.OpSub:
			return value.Number(x - y), nil
		case bytecode.OpMul:
			return value.Number(x * y), nil
		case bytecode.OpDiv:
			return value.Number(x / y), nil
		case bytecode.OpMod:
			return value.Number(value.Mod(x, y)), nil
		default: // OpPow
			return value.Number(value.Pow(x, y)), nil
		}
	}
	var err error
	// ToNumeric(lhs) completes — ToPrimitive AND the Symbol→TypeError — BEFORE ToNumeric(rhs) runs, so a
	// throwing left operand is not preceded by the right operand's coercion (operand evaluation order).
	if lhs, err = vm.toPrimitiveErr(lhs, hintNumber); err != nil {
		return value.Undefined, err
	}
	if lhs.IsSymbol() {
		return value.Undefined, vm.throwType("Cannot convert a Symbol value to a number")
	}
	if rhs, err = vm.toPrimitiveErr(rhs, hintNumber); err != nil {
		return value.Undefined, err
	}
	if rhs.IsSymbol() {
		return value.Undefined, vm.throwType("Cannot convert a Symbol value to a number")
	}
	if lhs.IsBigInt() || rhs.IsBigInt() {
		return vm.bigIntArith(op, lhs, rhs)
	}
	x, y := vm.toNumber(lhs), vm.toNumber(rhs)
	switch op {
	case bytecode.OpSub:
		return value.Number(x - y), nil
	case bytecode.OpMul:
		return value.Number(x * y), nil
	case bytecode.OpDiv:
		return value.Number(x / y), nil
	case bytecode.OpMod:
		return value.Number(value.Mod(x, y)), nil
	default: // OpPow
		return value.Number(value.Pow(x, y)), nil
	}
}

// bitBinop computes And/Or/Xor/Shl/Shr over two values: BigInt when either is a BigInt, else int32/uint32.
func (vm *VM) bitBinop(op bytecode.Op, lhs, rhs value.Value) (value.Value, error) {
	var err error
	// ToNumeric(lhs) completes (ToPrimitive + Symbol→TypeError) BEFORE ToNumeric(rhs) — see numericBinop.
	if lhs, err = vm.toPrimitiveErr(lhs, hintNumber); err != nil {
		return value.Undefined, err
	}
	if lhs.IsSymbol() {
		return value.Undefined, vm.throwType("Cannot convert a Symbol value to a number")
	}
	if rhs, err = vm.toPrimitiveErr(rhs, hintNumber); err != nil {
		return value.Undefined, err
	}
	if rhs.IsSymbol() {
		return value.Undefined, vm.throwType("Cannot convert a Symbol value to a number")
	}
	if lhs.IsBigInt() || rhs.IsBigInt() {
		return vm.bigIntBitwise(op, lhs, rhs)
	}
	switch op {
	case bytecode.OpBitAnd:
		return value.Number(float64(vm.toInt32(lhs) & vm.toInt32(rhs))), nil
	case bytecode.OpBitOr:
		return value.Number(float64(vm.toInt32(lhs) | vm.toInt32(rhs))), nil
	case bytecode.OpBitXor:
		return value.Number(float64(vm.toInt32(lhs) ^ vm.toInt32(rhs))), nil
	case bytecode.OpShl:
		return value.Number(float64(vm.toInt32(lhs) << (vm.toUint32(rhs) & 31))), nil
	default: // OpShr
		return value.Number(float64(vm.toInt32(lhs) >> (vm.toUint32(rhs) & 31))), nil
	}
}

// toNumeric implements ToNumeric: ToPrimitive(number) then keep a BigInt as-is, else coerce to Number.
// Unlike ToNumber it does not throw on a BigInt — used by ++/-- which operate on the operand's own type.
func (vm *VM) toNumeric(v value.Value) (value.Value, error) {
	p, err := vm.toPrimitiveErr(v, hintNumber)
	if err != nil {
		return value.Undefined, err
	}
	if p.IsSymbol() {
		return value.Undefined, vm.throwType("Cannot convert a Symbol value to a number")
	}
	if p.IsBigInt() {
		return p, nil
	}
	return value.Number(vm.toNumber(p)), nil
}

// incDec returns ToNumeric(v) ± 1, keeping the operand's numeric type (the ++/-- semantics).
func (vm *VM) incDec(v value.Value, dec bool) (value.Value, error) {
	if v.IsNumber() { // fast path: ++/-- on a number, no ToNumeric
		if dec {
			return value.Number(v.Number() - 1), nil
		}
		return value.Number(v.Number() + 1), nil
	}
	n, err := vm.toNumeric(v)
	if err != nil {
		return value.Undefined, err
	}
	if n.IsBigInt() {
		z := new(big.Int)
		if dec {
			z.Sub(vm.bigIntOf(n), big.NewInt(1))
		} else {
			z.Add(vm.bigIntOf(n), big.NewInt(1))
		}
		return vm.newBigInt(z)
	}
	if dec {
		return value.Number(n.Number() - 1), nil
	}
	return value.Number(n.Number() + 1), nil
}

// bigIntArith computes a BigInt arithmetic op (Add/Sub/Mul/Div/Mod/Pow); both operands must be BigInt.
func (vm *VM) bigIntArith(op bytecode.Op, lhs, rhs value.Value) (value.Value, error) {
	if !lhs.IsBigInt() || !rhs.IsBigInt() {
		return value.Undefined, vm.bigIntMixErr()
	}
	x, y := vm.bigIntOf(lhs), vm.bigIntOf(rhs)
	if lhs == rhs {
		y = x
	}
	var z *big.Int
	var err error
	switch op {
	case bytecode.OpAdd:
		z = new(big.Int).Add(x, y)
	case bytecode.OpSub:
		z = new(big.Int).Sub(x, y)
	case bytecode.OpMul:
		if x.Sign() != 0 && y.Sign() != 0 && x.BitLen()+y.BitLen()-1 > maxBigIntBits {
			return value.Undefined, vm.bigIntTooBig()
		}
		z, err = vm.bigMul(x, y)
	case bytecode.OpDiv:
		if y.Sign() == 0 {
			return value.Undefined, vm.throwRange("Division by zero")
		}
		z, _, err = vm.bigQuoRem(x, y) // truncated toward zero
	case bytecode.OpMod:
		if y.Sign() == 0 {
			return value.Undefined, vm.throwRange("Division by zero")
		}
		_, z, err = vm.bigQuoRem(x, y) // truncated, sign of the dividend
	case bytecode.OpPow:
		if y.Sign() < 0 {
			return value.Undefined, vm.throwRange("Exponent must be non-negative")
		}
		if x.CmpAbs(bigOne) <= 0 {
			z = new(big.Int).Exp(x, y, nil)
			break
		}
		if !y.IsInt64() || y.Int64() > maxBigIntBits || int64(x.BitLen()-1)*y.Int64() >= maxBigIntBits {
			return value.Undefined, vm.bigIntTooBig()
		}
		z, err = vm.bigExp(x, y.Int64())
	}
	if err != nil {
		return value.Undefined, err
	}
	if z.BitLen() > maxBigIntBits {
		return value.Undefined, vm.bigIntTooBig()
	}
	return vm.newBigInt(z)
}

// maxBigIntBits is V8's BigInt::kMaxLengthBits: a BigInt wider is a RangeError.
const maxBigIntBits = 1 << 30

var bigOne = big.NewInt(1)

func (vm *VM) bigIntTooBig() error { return vm.throwRange("Maximum BigInt size exceeded") }

// bigIntBitwise computes a BigInt bitwise op (And/Or/Xor/Shl/Shr); both operands must be BigInt. big.Int
// And/Or/Xor are two's-complement, matching JS BigInt bitwise on negatives.
func (vm *VM) bigIntBitwise(op bytecode.Op, lhs, rhs value.Value) (value.Value, error) {
	if !lhs.IsBigInt() || !rhs.IsBigInt() {
		return value.Undefined, vm.bigIntMixErr()
	}
	x, y := vm.bigIntOf(lhs), vm.bigIntOf(rhs)
	z := new(big.Int)
	switch op {
	case bytecode.OpBitAnd:
		z.And(x, y)
	case bytecode.OpBitOr:
		z.Or(x, y)
	case bytecode.OpBitXor:
		z.Xor(x, y)
	case bytecode.OpShl:
		if !bigShift(z, x, y, false) {
			return value.Undefined, vm.bigIntTooBig()
		}
	case bytecode.OpShr:
		if !bigShift(z, x, y, true) {
			return value.Undefined, vm.bigIntTooBig()
		}
	}
	return vm.newBigInt(z)
}

// bigShift sets z = x<<y (right=false) / x>>y (right=true), a negative count shifting the other way;
// false when the result would be wider than maxBigIntBits.
func bigShift(z, x, y *big.Int, right bool) bool {
	n := y
	if y.Sign() < 0 {
		n = new(big.Int).Neg(y)
		right = !right
	}
	if right {
		if !n.IsUint64() || n.Uint64() >= uint64(x.BitLen()) {
			z.SetInt64(0) // all bits shifted out: 0, or -1 for a negative x
			if x.Sign() < 0 {
				z.SetInt64(-1)
			}
			return true
		}
		z.Rsh(x, uint(n.Uint64()))
		return true
	}
	if x.Sign() == 0 {
		z.SetInt64(0)
		return true
	}
	if !n.IsUint64() || n.Uint64() > maxBigIntBits-uint64(x.BitLen()) {
		return false
	}
	z.Lsh(x, uint(n.Uint64()))
	return true
}

// bigIntNeg / bigIntNot are the unary `-x` / `~x` on a BigInt (big.Int.Not(x) = -(x+1), two's-complement).
func (vm *VM) bigIntNeg(v value.Value) (value.Value, error) {
	return vm.newBigInt(new(big.Int).Neg(vm.bigIntOf(v)))
}

func (vm *VM) bigIntNot(v value.Value) (value.Value, error) {
	return vm.newBigInt(new(big.Int).Not(vm.bigIntOf(v)))
}

// bigIntEquals reports BigInt == other by mathematical value (== with a Number / numeric String, or
// === / == with another BigInt). A non-numeric other (NaN, a non-numeric string) is unequal.
func (vm *VM) bigIntEquals(a, b value.Value) (bool, error) {
	cmp, ok, err := vm.bigIntCmp(a, b)
	return ok && cmp == 0, err
}

// bigIntCmp compares two values where at least one is a BigInt, by exact mathematical value, returning
// (-1/0/1, comparable). The other side may be a BigInt, Number, or numeric String; NaN is incomparable.
func (vm *VM) bigIntCmp(a, b value.Value) (int, bool, error) {
	af, bf := new(big.Float), new(big.Float)
	if ok, err := vm.bigFloatOf(a, af); !ok || err != nil {
		return 0, false, err
	}
	if ok, err := vm.bigFloatOf(b, bf); !ok || err != nil {
		return 0, false, err
	}
	return af.Cmp(bf), true, nil
}

// bigFloatOf sets dst to the exact big.Float value of v (a BigInt, Number, or other primitive coerced
// via ToNumber), returning false when v is not comparable as a number (NaN).
func (vm *VM) bigFloatOf(v value.Value, dst *big.Float) (bool, error) {
	if v.IsBigInt() {
		dst.SetInt(vm.bigIntOf(v))
		return true, nil
	}
	if v.IsString() {
		// A BigInt compared to a String uses StringToBigInt (exact integer parse), NOT ToNumber: a
		// non-integer string ("1.", "0.", "1e3") is incomparable, and a long integer string compares
		// exactly (no float rounding). Empty/whitespace is 0n.
		z, ok, err := vm.stringToBigInt(vm.strContentBE(v.Ref()))
		if !ok || err != nil {
			return false, err
		}
		dst.SetInt(z)
		return true, nil
	}
	f := vm.toNumber(v)
	if math.IsNaN(f) {
		return false, nil
	}
	dst.SetFloat64(f)
	return true, nil
}

// toBigInt is the ToBigInt coercion used by the BigInt() function: a BigInt is returned as-is; a
// boolean → 0n/1n; an integral Number → that value (a non-integral Number is a RangeError); a string
// → its parsed integer value (a SyntaxError on a bad literal). Symbol/undefined/null throw a TypeError.
func (vm *VM) toBigInt(v value.Value) (value.Value, error) {
	switch {
	case v.IsBigInt():
		return v, nil
	case v.IsBool():
		n := int64(0)
		if v == value.True {
			n = 1
		}
		return vm.newBigInt(big.NewInt(n))
	case v.IsNumber():
		f := v.Number()
		if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
			return value.Undefined, vm.throwRange("The number " + vm.toString(v) + " cannot be converted to a BigInt because it is not an integer")
		}
		bf := new(big.Float).SetFloat64(f)
		z, _ := bf.Int(nil)
		return vm.newBigInt(z)
	case v.IsString():
		s := vm.strContentBE(v.Ref())
		return vm.parseBigInt(s)
	case v.IsObjectLike():
		// ToBigInt(object): ToPrimitive(object, number) (valueOf/@@toPrimitive — also unwraps a boxed
		// primitive), then convert the resulting primitive.
		prim, err := vm.toPrimitiveErr(v, hintNumber)
		if err != nil {
			return value.Undefined, err
		}
		if prim.IsObjectLike() {
			return value.Undefined, vm.throwType("Cannot convert object to a BigInt")
		}
		return vm.toBigInt(prim)
	default:
		return value.Undefined, vm.throwType("Cannot convert " + vm.bigIntSource(v) + " to a BigInt")
	}
}

// bigIntSource is how V8's ToBigInt TypeError names the primitive it could not convert.
func (vm *VM) bigIntSource(v value.Value) string {
	if v.IsSymbol() {
		return vm.symbolString(v)
	}
	return vm.toString(v)
}

// parseBigInt parses a string as a BigInt literal (decimal, or 0x/0o/0b prefixed), as `BigInt("…")`
// and a BigInt literal at load both require. Whitespace-only is 0n; a malformed literal is a SyntaxError.
func (vm *VM) parseBigInt(s string) (value.Value, error) {
	z, ok, err := vm.stringToBigInt(s)
	if err != nil {
		return value.Undefined, err
	}
	if !ok {
		return value.Undefined, &ThrownError{Value: mustError(vm, "SyntaxError", "Cannot convert "+s+" to a BigInt")}
	}
	return vm.newBigInt(z)
}

// installBigInt sets up BigInt (the conversion function + prototype). BigInt(x) coerces x to a BigInt;
// BigInt.prototype.toString renders it (optional radix), valueOf returns the primitive.
func (vm *VM) installBigInt() error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.bigintProto = proto.Ref()
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"toString":       bigIntPrototypeToStringFn,
		"toLocaleString": hostBigIntToLocaleString,
		"valueOf":        bigIntPrototypeValueOfFn,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"toString": 0, "toLocaleString": 0, "valueOf": 0}); err != nil {
		return err
	}
	// BigInt.prototype[@@toStringTag] = "BigInt" (non-writable, non-enumerable, configurable) — a bigint
	// has no builtin Object.prototype.toString tag, so "[object BigInt]" comes solely from this.
	if vm.symToStringTag != 0 {
		if err := vm.setToStringTag(vm.bigintProto, "BigInt"); err != nil {
			return err
		}
	}
	ctor, err := vm.installCtor("BigInt", proto, hostBigIntCtor, map[string]HostFunc{
		"asIntN":  bigIntAsIntNFn,
		"asUintN": bigIntAsUintNFn,
	})
	if err != nil {
		return err
	}
	return vm.setMethodLengths(ctor.Ref(), map[string]int{"asIntN": 2, "asUintN": 2})
}

func hostBigIntCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	// 21.2.1.1 step 1: `new BigInt(x)` throws. BigInt stays a constructor (IsConstructor must be true: it may be an `extends` value or a @@species), so [[Construct]] is rejected here instead of via markNonConstructor.
	if vm.hostNewTarget.IsFunction() {
		return value.Undefined, vm.throwType("BigInt is not a constructor")
	}
	return vm.toBigInt(arg(args, 0))
}

// bigUintN reduces x modulo 2^bits to the canonical [0, 2^bits) representative (BigInt.asUintN's core);
// x itself when it is one. Only a negative x makes a number bits wide.
func bigUintN(x *big.Int, bits int64) *big.Int {
	if x.Sign() >= 0 && int64(x.BitLen()) <= bits {
		return x
	}
	pow := new(big.Int).Lsh(bigOne, uint(bits))
	return new(big.Int).Mod(x, pow) // big.Int.Mod is Euclidean → result in [0, 2^bits)
}

// hostBigIntAsUintN is BigInt.asUintN(bits, bigint): bigint modulo 2^bits, interpreted as an unsigned
// integer (the non-negative representative).
func hostBigIntAsUintN(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	bits, err := vm.toIndexOr(arg(args, 0), vm.rangeFail("Invalid value: not (convertible to) a safe integer"))
	if err != nil {
		return value.Undefined, err
	}
	bi, err := vm.toBigIntElement(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	x := vm.bigIntOf(bi)
	if x.Sign() >= 0 && int64(x.BitLen()) <= bits {
		return bi, nil
	}
	if bits > maxBigIntBits {
		return value.Undefined, vm.bigIntTooBig()
	}
	return vm.newBigInt(bigUintN(x, bits))
}

// hostBigIntAsIntN is BigInt.asIntN(bits, bigint): bigint modulo 2^bits, interpreted as a signed
// two's-complement integer (values ≥ 2^(bits-1) wrap to the negative range).
func hostBigIntAsIntN(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	bits, err := vm.toIndexOr(arg(args, 0), vm.rangeFail("Invalid value: not (convertible to) a safe integer"))
	if err != nil {
		return value.Undefined, err
	}
	bi, err := vm.toBigIntElement(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	x := vm.bigIntOf(bi)
	if bits == 0 {
		return vm.newBigInt(new(big.Int))
	}
	if x.Sign() >= 0 && int64(x.BitLen()) < bits || x.Sign() < 0 && int64(new(big.Int).Not(x).BitLen()) < bits {
		return bi, nil // already in [-2^(bits-1), 2^(bits-1))
	}
	mod := bigUintN(x, bits)
	half := new(big.Int).Lsh(bigOne, uint(bits-1)) // mod ≥ 2^(bits-1) represents a negative value: mod - 2^bits
	if mod.Cmp(half) >= 0 {
		mod.Sub(mod, new(big.Int).Lsh(bigOne, uint(bits)))
	}
	return vm.newBigInt(mod)
}

// thisBigInt resolves the BigInt a prototype method was called on (a primitive `this`, or a boxed
// BigInt object's [[PrimitiveValue]]).
func (vm *VM) thisBigInt(this value.Value) (value.Value, bool) {
	if this.IsBigInt() {
		return this, true
	}
	if this.IsObjectLike() {
		if p, ok := vm.boxedPrimitive(this.Ref()); ok && p.IsBigInt() {
			return p, true
		}
	}
	return value.Undefined, false
}

func hostBigIntToString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	b, ok := vm.thisBigInt(this)
	if !ok {
		return value.Undefined, vm.throwType("BigInt.prototype.toString requires that 'this' be a BigInt")
	}
	radix := 10
	if r := arg(args, 0); r != value.Undefined {
		rv, err := vm.toIntegerErr(r) // ? ToIntegerOrInfinity(radix) — fallible
		if err != nil {
			return value.Undefined, err
		}
		radix = int(rv)
		if radix < 2 || radix > 36 {
			return value.Undefined, vm.throwRange("toString() radix must be between 2 and 36")
		}
	}
	text, err := vm.bigText(vm.bigIntOf(b), radix)
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(text)
}

// hostBigIntToLocaleString is BigInt.prototype.toLocaleString(locales, options): it must first coerce
// thisBigIntValue (throwing a TypeError for a non-BigInt this — otherwise it would inherit
// Object.prototype's), then Construct(%NumberFormat%, « locales, options ») and FormatNumeric. The
// BigInt reaches the formatter unrounded: ToIntlMathematicalValue takes ℝ(primValue), so
// 90071992547409910n keeps every digit a float64 would have lost.
func hostBigIntToLocaleString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	b, ok := vm.thisBigInt(this)
	if !ok {
		return value.Undefined, vm.throwType("BigInt.prototype.toLocaleString requires that 'this' be a BigInt")
	}
	if !vm.numberFormatCtor.IsFunction() { // realm without Intl: the plain decimal rendering
		text, err := vm.bigText(vm.bigIntOf(b), 10)
		if err != nil {
			return value.Undefined, err
		}
		return vm.AllocString(text)
	}
	nf, err := vm.construct(vm.numberFormatCtor, []value.Value{arg(args, 0), arg(args, 1)}, vm.numberFormatCtor)
	if err != nil {
		return value.Undefined, err
	}
	return vm.nfFormatValue(nf.Ref(), b)
}

func hostBigIntValueOf(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	b, ok := vm.thisBigInt(this)
	if !ok {
		return value.Undefined, vm.throwType("BigInt.prototype.valueOf requires that 'this' be a BigInt")
	}
	return b, nil
}

// bigIntLiteral splits a StringToBigInt string t, trimmed of white space, into its digits, their
// radix and sign: decimal with an optional sign, or 0x/0o/0b with none. ok is false when it is not
// one. An empty t is no digits.
func bigIntLiteral(t string) (digits string, radix int, neg, ok bool) {
	if t == "" {
		return "", 10, false, true
	}
	base := 10
	signed := false
	if t[0] == '+' || t[0] == '-' {
		neg, signed = t[0] == '-', true
		t = t[1:]
	}
	if t == "" {
		return "", 0, false, false
	}
	if len(t) > 2 && t[0] == '0' {
		switch t[1] {
		case 'x', 'X':
			base, t = 16, t[2:]
		case 'o', 'O':
			base, t = 8, t[2:]
		case 'b', 'B':
			base, t = 2, t[2:]
		}
		// StrIntegerLiteral is either SignedInteger — where the sign belongs to the DECIMAL production —
		// or NonDecimalIntegerLiteral, which has no sign slot at all. So the test is "was there a sign",
		// not "was it negative": `+0x10` is as illegal as `-0x10`.
		if base != 10 && signed {
			return "", 0, false, false // a radix-prefixed BigInt string (0x/0o/0b) may not carry a sign
		}
	}
	return t, base, neg, true
}

// stringToBigInt is StringToBigInt: the BigInt s spells (bigIntLiteral) between leading and trailing
// ASCII white space (internal white space is invalid), ok false when it spells none. It trims and
// checks the digits a block at a time, polling, and reads them with bigParse.
func (vm *VM) stringToBigInt(s string) (z *big.Int, ok bool, err error) {
	i, j := 0, len(s)
	for i < j {
		hi, err := vm.pollBlockAt(i, j)
		if err != nil {
			return nil, false, err
		}
		for i < hi && isBigIntSpace(s[i]) {
			i++
		}
		if i < hi {
			break
		}
	}
	for j > i {
		lo, err := vm.pollBlockAt(len(s)-j, len(s)-i)
		if err != nil {
			return nil, false, err
		}
		stop := len(s) - lo
		for j > stop && isBigIntSpace(s[j-1]) {
			j--
		}
		if j > stop {
			break
		}
	}
	digits, radix, neg, ok := bigIntLiteral(s[i:j])
	if !ok {
		return nil, false, nil
	}
	if digits == "" {
		return new(big.Int), true, nil
	}
	for lo := 0; lo < len(digits); {
		hi, err := vm.pollBlockAt(lo, len(digits))
		if err != nil {
			return nil, false, err
		}
		for i := lo; i < hi; i++ {
			if digitValue(digits[i]) >= radix {
				return nil, false, nil
			}
		}
		lo = hi
	}
	if z, err = vm.bigParse(digits, radix); err != nil {
		return nil, false, err
	}
	if neg {
		z.Neg(z)
	}
	return z, true, nil
}

func isBigIntSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
}

// digitValue is the value of digit character c in a radix up to 36, or 36 for any other byte.
func digitValue(c byte) int {
	switch {
	case '0' <= c && c <= '9':
		return int(c - '0')
	case 'a' <= c && c <= 'z':
		return int(c-'a') + 10
	case 'A' <= c && c <= 'Z':
		return int(c-'A') + 10
	}
	return 36
}
