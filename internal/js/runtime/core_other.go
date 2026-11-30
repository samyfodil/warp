//go:build (!amd64 && !arm64) || coreoracle

package runtime

import (
	"encoding/binary"
	"errors"
	"math"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/fdlibm"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

// The Go bodies of the builtins jitcore implements (docs/80), for the architectures it has no machine
// code for and for the tests that check its machine code against them (coreoracle).

var (
	mathAbsGo    = math1(math.Abs)
	mathFloorGo  = math1(math.Floor)
	mathCeilGo   = math1(math.Ceil)
	mathRoundGo  = math1(jsRound)
	mathTruncGo  = math1(math.Trunc)
	mathSignGo   = math1(jsSign)
	mathSqrtGo   = math1(math.Sqrt)
	mathFroundGo = math1(func(f float64) float64 { return float64(float32(f)) })

	mathLogGo   = fdlibm1(fdM.Log)
	mathLog1pGo = fdlibm1(fdM.Log1p)
	mathLog2Go  = fdlibm1(fdM.Log2)
	mathLog10Go = fdlibm1(fdM.Log10)
	mathExpGo   = fdlibm1(fdM.Exp)
	mathExpm1Go = fdlibm1(fdM.Expm1)
	mathCbrtGo  = fdlibm1(fdM.Cbrt)
	mathAsinGo  = fdlibm1(fdM.Asin)
	mathAcosGo  = fdlibm1(fdM.Acos)
	mathAtanGo  = fdlibm1(fdM.Atan)
	mathAsinhGo = fdlibm1(fdM.Asinh)
	mathAcoshGo = fdlibm1(fdM.Acosh)
	mathAtanhGo = fdlibm1(fdM.Atanh)
	mathSinhGo  = fdlibm1(fdM.Sinh)
	mathCoshGo  = fdlibm1(fdM.Cosh)
	mathTanhGo  = fdlibm1(fdM.Tanh)
	mathTanGo   = fdlibm1(fdM.Tan)
	mathSinGo   = fdlibm1(fdM.Sin)
	mathCosGo   = fdlibm1(fdM.Cos)
)

type fdM = fdlibm.M[uint64, bool, int]

// fdlibm1 is the Math function of one Number that fdlibm's f is.
func fdlibm1(f func(fdM, uint64) uint64) HostFunc {
	return math1(func(x float64) float64 { return fdlibm.Eval1(f, x) })
}

func mathPowGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	x, y, err := vm.math2Args(args)
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(value.Pow(x, y)), nil
}

func mathAtan2Go(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	y, x, err := vm.math2Args(args)
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(fdlibm.Eval2(fdM.Atan2, y, x)), nil
}

func globalThisIsNaNGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	n, err := vm.toNumberErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(math.IsNaN(n)), nil
}

func globalThisIsFiniteGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	n, err := vm.toNumberErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(!math.IsNaN(n) && !math.IsInf(n, 0)), nil
}

func arrayBufferPrototypeGetByteLengthGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ab, err := vm.thisArrayBuffer(this, "get ArrayBuffer.prototype.byteLength")
	if err != nil {
		return value.Undefined, err
	}
	if vm.readU32(ab, value.ABFlagsOff)&value.ABDetached != 0 {
		return value.Number(0), nil
	}
	return value.Number(float64(vm.abByteLen(ab))), nil
}

// arrayBufferPrototypeGetMaxByteLengthGo is the get ArrayBuffer.prototype.maxByteLength accessor: maxByteLength
// when resizable, the current byteLength otherwise, 0 when detached.
func arrayBufferPrototypeGetMaxByteLengthGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ab, err := vm.thisArrayBuffer(this, "get ArrayBuffer.prototype.maxByteLength")
	if err != nil {
		return value.Undefined, err
	}
	flags := vm.readU32(ab, value.ABFlagsOff)
	switch {
	case flags&value.ABDetached != 0:
		return value.Number(0), nil
	case flags&value.ABResizable != 0:
		return value.Number(float64(vm.readU32(ab, value.ABMaxByteLenOff))), nil
	default:
		return value.Number(float64(vm.abByteLen(ab))), nil
	}
}

// arrayBufferPrototypeGetResizableGo is the get ArrayBuffer.prototype.resizable accessor.
func arrayBufferPrototypeGetResizableGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ab, err := vm.thisArrayBuffer(this, "get ArrayBuffer.prototype.resizable")
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(vm.readU32(ab, value.ABFlagsOff)&value.ABResizable != 0), nil
}

// arrayBufferPrototypeGetDetachedGo is the get ArrayBuffer.prototype.detached accessor.
func arrayBufferPrototypeGetDetachedGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ab, err := vm.thisArrayBuffer(this, "get ArrayBuffer.prototype.detached")
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(vm.readU32(ab, value.ABFlagsOff)&value.ABDetached != 0), nil
}

// arrayBufferPrototypeGetImmutableGo is the get ArrayBuffer.prototype.immutable accessor: true when the receiver
// is an immutable ArrayBuffer (throws on a SharedArrayBuffer via thisArrayBuffer).
func arrayBufferPrototypeGetImmutableGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ab, err := vm.thisArrayBuffer(this, "get ArrayBuffer.prototype.immutable")
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(vm.readU32(ab, value.ABFlagsOff)&value.ABImmutable != 0), nil
}

func arrayBufferIsViewGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	a := arg(args, 0)
	if a.IsObjectLike() && (vm.typedArrayParts(a.Ref()) != 0 || vm.dataViewParts(a.Ref()) != 0) {
		return value.True, nil
	}
	return value.False, nil
}

func symbolPrototypeGetDescriptionGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	sym, err := vm.thisSymbolValue(this, "description")
	if err != nil {
		return value.Undefined, err
	}
	if d := vm.readU32(sym.Ref(), value.SymDescOff); d != 0 {
		return value.NewString(d), nil
	}
	return value.Undefined, nil
}

func symbolPrototypeValueOfGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.thisSymbolValue(this, "valueOf")
}

var (
	arrayPrototypeToReversedGo     = hostArrayToReversed
	symbolPrototypeToStringGo      = hostSymbolToString
	globalThisEncodeURIGo          = hostEncodeURI
	globalThisEncodeURIComponentGo = hostEncodeURIComponent
	globalThisDecodeURIGo          = hostDecodeURI
	globalThisDecodeURIComponentGo = hostDecodeURIComponent
	globalThisEscapeGo             = hostEscape
	globalThisUnescapeGo           = hostUnescape
	bigIntPrototypeToStringGo      = hostBigIntToString
	bigIntPrototypeValueOfGo       = hostBigIntValueOf
	arrayPrototypeWithGo           = hostArrayWith
	arrayPrototypeCopyWithinGo     = hostArrayCopyWithin
	arrayPrototypeToSplicedGo      = hostArrayToSpliced
)

// Number statics. isNaN/isInteger/isFinite/isSafeInteger do NOT coerce (unlike the globals): a
// non-number argument is always false.
func numberIsNaNGo(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
	a := arg(args, 0)
	return value.Bool(a.IsNumber() && math.IsNaN(a.Number())), nil
}

func numberIsFiniteGo(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
	a := arg(args, 0)
	return value.Bool(a.IsNumber() && !math.IsNaN(a.Number()) && !math.IsInf(a.Number(), 0)), nil
}

func numberIsIntegerGo(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
	a := arg(args, 0)
	return value.Bool(a.IsNumber() && isIntegerF(a.Number())), nil
}

func numberIsSafeIntegerGo(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
	a := arg(args, 0)
	return value.Bool(a.IsNumber() && isIntegerF(a.Number()) && math.Abs(a.Number()) <= 9007199254740991), nil
}

func mathMaxGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	nums, err := vm.coerceArgsToNumbers(args)
	if err != nil {
		return value.Undefined, err
	}
	res := math.Inf(-1)
	for _, n := range nums {
		if math.IsNaN(n) {
			return value.Number(math.NaN()), nil
		}
		if n > res || (n == 0 && res == 0 && !math.Signbit(n)) { // +0 beats -0
			res = n
		}
	}
	return value.Number(res), nil
}

func mathMinGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	nums, err := vm.coerceArgsToNumbers(args)
	if err != nil {
		return value.Undefined, err
	}
	res := math.Inf(1)
	for _, n := range nums {
		if math.IsNaN(n) {
			return value.Number(math.NaN()), nil
		}
		if n < res || (n == 0 && res == 0 && math.Signbit(n)) { // -0 beats +0
			res = n
		}
	}
	return value.Number(res), nil
}

func mathClz32Go(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	n, err := vm.toUint32Err(arg(args, 0)) // "? ToUint32(x)" — the ToNumber inside it can run a valueOf
	if err != nil {
		return value.Undefined, err
	}
	count := 0
	for i := 31; i >= 0; i-- {
		if n&(1<<uint(i)) != 0 {
			break
		}
		count++
	}
	return value.Number(float64(count)), nil
}

// mathImulGo is Math.imul(x, y): the C-like 32-bit integer product (ToUint32 both, multiply mod 2^32,
// interpret as a signed int32).
func mathImulGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	// ToUint32 is ToNumber-then-modulo, so both operands coerce fallibly and in order (math2Args), and
	// only then are truncated — a throwing valueOf on y must still see x's valueOf already run.
	x, y, err := vm.math2Args(args)
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(float64(int32(value.ToUint32(x) * value.ToUint32(y)))), nil
}

func stringPrototypeCharAtGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if this.IsString() {
		return vm.stringUnitAt(this, arg(args, 0), false)
	}
	sv, err := vm.stringViewOf(this, "charAt")
	if err != nil {
		return value.Undefined, err
	}
	i, err := vm.toIntegerErr(arg(args, 0)) // ToIntegerOrInfinity: undefined/NaN → 0, object → ToNumber
	if err != nil {
		return value.Undefined, err
	}
	if i < 0 || i >= int64(sv.len()) {
		return vm.AllocString("")
	}
	return vm.AllocString(sv.sub(int(i), int(i)+1))
}

func stringPrototypeCharCodeAtGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	// Fast + arming path for a primitive-string receiver: ToString(this) is identity, so flattening and
	// the lazy ASCII classification may run before ToIntegerOrInfinity(pos) without reordering any
	// observable coercion. On an all-ASCII string charCodeAt is a direct byte load. stringAsciiState
	// memoises the verdict in the cell's Aux header, which later arms the inline fold; a non-ASCII
	// string falls through to the general strView path.
	if this.IsString() {
		flat, ferr := vm.flattenStr(this.Ref())
		if ferr != nil {
			return value.Undefined, ferr
		}
		if vm.stringAsciiState(flat) == value.StrAsciiYes {
			i, err := vm.toIntegerErr(arg(args, 0))
			if err != nil {
				return value.Undefined, err
			}
			n := int64(vm.readU32(flat, 0)) // ASCII byte-len == UTF-16 unit-len
			if i < 0 || i >= n {
				return value.Number(math.NaN()), nil
			}
			return value.Number(float64(vm.mem.Body(flat)[mem.StringHeaderSize+int(i)])), nil
		}
		i, err := vm.toIntegerErr(arg(args, 0))
		if err != nil {
			return value.Undefined, err
		}
		n, err := arenastr.UnitLen(vm.mem, flat)
		if err != nil {
			return value.Undefined, err
		}
		if i < 0 || i >= int64(n) {
			return value.Number(math.NaN()), nil
		}
		u, _, err := arenastr.UnitAt(vm.mem, flat, int(i))
		return value.Number(float64(u)), err
	}
	// General path: a non-ASCII string (decode to units), or a non-string receiver (boxed String,
	// .call/.apply on another value) coerced via coerceThisString. Order matches spec: ToString then ToInteger.
	sv, err := vm.stringViewOf(this, "charCodeAt")
	if err != nil {
		return value.Undefined, err
	}
	i, err := vm.toIntegerErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	if i < 0 || i >= int64(sv.len()) {
		return value.Number(math.NaN()), nil
	}
	return value.Number(float64(sv.at(int(i)))), nil
}

func stringPrototypeSliceGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	zzBuiltinEntered("String.prototype.slice") // fold-row instrument (internal/js/runtime/builtinfold.go); nil in production
	armStringFold(vm, this)
	sv, err := vm.stringViewOf(this, "slice")
	if err != nil {
		return value.Undefined, err
	}
	n := int64(sv.len())
	start, err := relativeIndex(vm, arg(args, 0), n, 0)
	if err != nil {
		return value.Undefined, err
	}
	end, err := relativeIndex(vm, arg(args, 1), n, n)
	if err != nil {
		return value.Undefined, err
	}
	if start > end {
		start = end
	}
	return vm.AllocString(sv.sub(int(start), int(end)))
}

func stringPrototypeCodePointAtGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if this.IsString() {
		pos, err := vm.toIntegerErr(arg(args, 0))
		if err != nil {
			return value.Undefined, err
		}
		n, err := arenastr.UnitLen(vm.mem, this.Ref())
		if err != nil {
			return value.Undefined, err
		}
		if pos < 0 || pos >= int64(n) {
			return value.Undefined, nil
		}
		first, _, err := arenastr.UnitAt(vm.mem, this.Ref(), int(pos))
		if err != nil {
			return value.Undefined, err
		}
		if first >= 0xD800 && first <= 0xDBFF && int(pos)+1 < n {
			if second, _, _ := arenastr.UnitAt(vm.mem, this.Ref(), int(pos)+1); second >= 0xDC00 && second <= 0xDFFF {
				return value.Number(float64((int(first)-0xD800)*0x400 + (int(second) - 0xDC00) + 0x10000)), nil
			}
		}
		return value.Number(float64(first)), nil
	}
	sv, err := vm.stringViewOf(this, "codePointAt")
	if err != nil {
		return value.Undefined, err
	}
	pos, err := vm.toIntegerErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	if pos < 0 || pos >= int64(sv.len()) {
		return value.Undefined, nil
	}
	i := int(pos)
	first := sv.at(i)
	if first >= 0xD800 && first <= 0xDBFF && i+1 < sv.len() {
		if second := sv.at(i + 1); second >= 0xDC00 && second <= 0xDFFF {
			return value.Number(float64((int(first)-0xD800)*0x400 + (int(second) - 0xDC00) + 0x10000)), nil
		}
	}
	return value.Number(float64(first)), nil
}

func stringPrototypeAtGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if this.IsString() {
		return vm.stringUnitAt(this, arg(args, 0), true)
	}
	sv, err := vm.stringViewOf(this, "at")
	if err != nil {
		return value.Undefined, err
	}
	rel, err := vm.toIntegerErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	if rel < 0 {
		rel += int64(sv.len())
	}
	if rel < 0 || rel >= int64(sv.len()) {
		return value.Undefined, nil
	}
	return vm.AllocString(sv.sub(int(rel), int(rel)+1))
}

func stringPrototypeSubstringGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	sv, err := vm.stringViewOf(this, "substring")
	if err != nil {
		return value.Undefined, err
	}
	n := sv.len()
	startN, err := vm.toIntegerErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	start := clampIndex(int(startN), n)
	end := n
	if a := arg(args, 1); a != value.Undefined {
		endN, eerr := vm.toIntegerErr(a)
		if eerr != nil {
			return value.Undefined, eerr
		}
		end = clampIndex(int(endN), n)
	}
	if start > end {
		start, end = end, start
	}
	return vm.AllocString(sv.sub(start, end))
}

// substr is Annex B legacy: substr(start, length). A negative start counts from the end.
func stringPrototypeSubstrGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	sv, err := vm.stringViewOf(this, "substr")
	if err != nil {
		return value.Undefined, err
	}
	n := sv.len()
	startN, err := vm.toIntegerErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	start := int(startN)
	if start < 0 {
		start = max(n+start, 0)
	}
	start = min(start, n)
	length := n - start
	if a := arg(args, 1); a != value.Undefined {
		lenN, lerr := vm.toIntegerErr(a)
		if lerr != nil {
			return value.Undefined, lerr
		}
		length = int(lenN)
	}
	length = clampIndex(length, n-start) // clamps negatives to 0 and tail to remaining
	return vm.AllocString(sv.sub(start, start+length))
}

func stringPrototypeTrimGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.trimString(this, "trim", true, true)
}

func stringPrototypeTrimStartGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.trimString(this, "trimStart", true, false)
}

func stringPrototypeTrimEndGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.trimString(this, "trimEnd", false, true)
}

func stringPrototypeRepeatGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if this.IsString() {
		if r, ok, err := vm.stringRepeatASCII(this, arg(args, 0)); ok || err != nil {
			return r, err
		}
	}
	s, err := vm.coerceThisString(this, "repeat")
	if err != nil {
		return value.Undefined, err
	}
	n, err := vm.toNumberErr(arg(args, 0)) // ? ToIntegerOrInfinity(count) — fallible coercion
	if err != nil {
		return value.Undefined, err
	}
	if math.IsNaN(n) {
		n = 0
	} else {
		n = math.Trunc(n)
	}
	if n < 0 || math.IsInf(n, 1) {
		return value.Undefined, &ThrownError{Value: mustError(vm, "RangeError", "Invalid count value")}
	}
	if n == 0 || len(s) == 0 {
		return vm.AllocString("") // step 4 (n = 0), and nothing to repeat whatever the count is
	}
	// n is unbounded (up to 2^53-1) and n copies of S is the requested result length, so it must meet
	// the implementation limit before it becomes a buffer size: a count past the maximum is a
	// RangeError, never a shorter string. The product is taken in float64 so it cannot wrap.
	if n*float64(wtf8.CountUnits(s)) > maxStringLength {
		return value.Undefined, vm.throwStringLength()
	}
	return vm.AllocString(strings.Repeat(s, int(n)))
}

// stringUnitAt is charAt (at false) or at (true) on the string this: the code unit at ToIntegerOrInfinity
// of pos, counted from the end when at and negative, as a new string; out of range "" for charAt and
// undefined for at.
func (vm *VM) stringUnitAt(this, pos value.Value, at bool) (value.Value, error) {
	i, err := vm.toIntegerErr(pos)
	if err != nil {
		return value.Undefined, err
	}
	n, err := arenastr.UnitLen(vm.mem, this.Ref())
	if err != nil {
		return value.Undefined, err
	}
	if at && i < 0 {
		i += int64(n)
	}
	if i < 0 || i >= int64(n) {
		if at {
			return value.Undefined, nil
		}
		return vm.AllocString("")
	}
	u, _, err := arenastr.UnitAt(vm.mem, this.Ref(), int(i))
	if err != nil {
		return value.Undefined, err
	}
	ch, err := arenastr.FromUnit(vm.mem, u)
	return value.NewString(ch), err
}

// stringRepeatASCII is String.prototype.repeat for an all-ASCII String receiver and a Number count: the
// result is built in the arena directly (the receiver's bytes, then doubling copies) and born with the
// StrAsciiYes witness. ok false: the general path (a non-Number count, whose conversion may run user
// code, or a non-ASCII receiver). ToString of a String and ToIntegerOrInfinity of a Number run
// nothing, so taking either step first is unobservable.
func (vm *VM) stringRepeatASCII(this, count value.Value) (value.Value, bool, error) {
	if !count.IsNumber() {
		return value.Undefined, false, nil
	}
	flat, err := vm.flattenStr(this.Ref())
	if err != nil || vm.stringAsciiState(flat) != value.StrAsciiYes {
		return value.Undefined, false, nil
	}
	n := vm.toNumber(count)
	if math.IsNaN(n) {
		n = 0
	} else {
		n = math.Trunc(n)
	}
	if n < 0 || math.IsInf(n, 1) {
		return value.Undefined, true, &ThrownError{Value: mustError(vm, "RangeError", "Invalid count value")}
	}
	ln := int(vm.strLen(flat)) // bytes == units: all ASCII
	if n == 0 || ln == 0 {
		v, err := vm.AllocString("")
		return v, true, err
	}
	if n*float64(ln) > maxStringLength {
		return value.Undefined, true, vm.throwStringLength()
	}
	total := ln * int(n)
	ref, err := vm.mem.AllocStringN(tagString, uint32(total), uint32(total))
	if err != nil {
		return value.Undefined, true, err
	}
	// Both views are taken after the allocation, which may have grown the backing.
	dst := vm.mem.Body(ref)[mem.StringHeaderSize : mem.StringHeaderSize+total]
	copy(dst, vm.mem.ViewString(mem.Ref(flat)))
	if err := vm.repeatFill(dst, ln); err != nil {
		return value.Undefined, true, err
	}
	h := vm.mem.Cell(ref)
	h.Aux = (h.Aux &^ value.StrAsciiMask) | value.StrAsciiYes
	return value.NewString(uint32(ref)), true, nil
}

// isJSWhitespace is value.IsJSWhiteSpace over one UTF-16 code unit. A supplementary code point is
// never whitespace, so testing the surrogate halves independently is correct (neither is in the set).
func isJSWhitespace(r uint16) bool { return value.IsJSWhiteSpace(rune(r)) }

// trimString finds the trimmed bounds on a view of the receiver; a String with nothing to trim is
// returned as itself, anything else allocates only the result.
func (vm *VM) trimString(this value.Value, method string, start, end bool) (value.Value, error) {
	sv, err := vm.stringViewOf(this, method)
	if err != nil {
		return value.Undefined, err
	}
	i, j := 0, sv.len()
	if start {
		for i < j && isJSWhitespace(sv.at(i)) {
			i++
		}
	}
	if end {
		for j > i && isJSWhitespace(sv.at(j-1)) {
			j--
		}
	}
	if i == 0 && j == sv.len() && (this.IsString() || this.IsStringConst()) {
		return this, nil
	}
	return vm.AllocString(sv.sub(i, j))
}

func isIntegerF(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) && f == math.Trunc(f) }

func jsSign(x float64) float64 {
	switch {
	case math.IsNaN(x):
		return math.NaN()
	case x > 0:
		return 1
	case x < 0:
		return -1
	default:
		return x // ±0 preserved
	}
}

// repeatBlock is the largest single copy repeatFill makes between polls, in bytes.
const repeatBlock = 1 << 16

// repeatFill fills dst by repeating its first w bytes: doubling copies, each cut into repeatBlock
// pieces with a poll after every one. A fill of at most one piece is a single memmove and does not poll.
func (vm *VM) repeatFill(dst []byte, w int) error {
	long := len(dst) > repeatBlock
	for w < len(dst) {
		end := min(2*w, len(dst))
		for off := w; off < end; off += repeatBlock {
			hi := min(off+repeatBlock, end)
			copy(dst[off:hi], dst[off-w:hi-w]) // hi <= 2w, so the source ends before the destination starts
			if long {
				if err := vm.pollBy(hi - off); err != nil {
					return err
				}
			}
		}
		w = end
	}
	return nil
}

func stringPad(vm *VM, this value.Value, args []value.Value, atStart bool, method string) (value.Value, error) {
	s, err := vm.coerceThisString(this, method)
	if err != nil {
		return value.Undefined, err
	}
	maxN, err := vm.toIntegerErr(arg(args, 0)) // ToLength via ToIntegerOrInfinity; negative → no padding below
	if err != nil {
		return value.Undefined, err
	}
	length := int64(wtf8.CountUnits(s))
	if maxN <= length {
		return vm.AllocString(s) // step 4: no padding needed, S unchanged
	}
	fill := " "
	if a := arg(args, 1); a != value.Undefined {
		fs, ferr := vm.toStringErr(a)
		if ferr != nil {
			return value.Undefined, ferr
		}
		fill = fs
	}
	if len(fill) == 0 {
		return vm.AllocString(s) // StringPad step 3: an empty filler pads nothing
	}
	// The requested length is unbounded (up to 2^53-1) and both buffers below are sized from it, so
	// it is checked here, after the step 6 filler coercion, which is observable (node and bun run a
	// fill's toString before throwing).
	if maxN > maxStringLength {
		return value.Undefined, vm.throwStringLength()
	}
	padLen := int(maxN - length) // bounded by maxStringLength, so the conversion cannot truncate
	// The cell is allocated before anything is built, as the machine code allocates it: the exact
	// bytes for an ASCII filler, else room for this and one copy more than fit whole.
	if wtf8.IsASCII(fill) {
		total := len(s) + padLen
		ref, err := vm.mem.AllocStringN(tagString, uint32(total), uint32(total))
		if err != nil {
			return value.Undefined, err
		}
		buf := vm.mem.Body(ref)[mem.StringHeaderSize : mem.StringHeaderSize+total]
		pad := buf[:padLen]
		if atStart {
			copy(buf[padLen:], s)
		} else {
			copy(buf, s)
			pad = buf[len(s):]
		}
		copy(pad, fill)
		if err := vm.repeatFill(pad, min(len(fill), padLen)); err != nil {
			return value.Undefined, err
		}
		if wtf8.IsASCII(s) {
			h := vm.mem.Cell(ref)
			h.Aux = (h.Aux &^ value.StrAsciiMask) | value.StrAsciiYes
		}
		return value.NewString(uint32(ref)), nil
	}
	ub := len(s) + (padLen/wtf8.CountUnits(fill)+1)*len(fill)
	ref, err := vm.mem.AllocStringN(tagString, uint32(ub), uint32(ub))
	if err != nil {
		return value.Undefined, err
	}
	units := wtf8.Decode(s)
	fillUnits := wtf8.Decode(fill)
	out := make([]uint16, 0, int(maxN))
	pad := make([]uint16, padLen)
	for lo := 0; lo < padLen; {
		hi, err := vm.pollBlockAt(lo, padLen)
		if err != nil {
			return value.Undefined, err
		}
		for i := lo; i < hi; i++ {
			pad[i] = fillUnits[i%len(fillUnits)]
		}
		lo = hi
	}
	if atStart {
		out = append(append(out, pad...), units...)
	} else {
		out = append(append(out, units...), pad...)
	}
	enc, err := vm.encodeUnits(out)
	if err != nil {
		return value.Undefined, err
	}
	body := vm.mem.Body(ref)
	copy(body[mem.StringHeaderSize:], enc)
	binary.LittleEndian.PutUint32(body[0:4], uint32(len(enc)))
	binary.LittleEndian.PutUint32(body[4:8], uint32(len(enc)))
	return value.NewString(uint32(ref)), nil
}

// encodeUnits is wtf8.Encode polling the deadline between blocks, none ending inside a surrogate pair:
// encoding a long result is as much of a builtin's time as building it.
func (vm *VM) encodeUnits(units []uint16) ([]byte, error) {
	b := make([]byte, 0, len(units))
	for lo := 0; lo < len(units); {
		hi, err := vm.pollBlockAt(lo, len(units))
		if err != nil {
			return nil, err
		}
		if hi < len(units) && units[hi-1] >= 0xD800 && units[hi-1] <= 0xDBFF {
			hi++
		}
		b = wtf8.AppendEncode(b, units[lo:hi])
		lo = hi
	}
	return b, nil
}

func stringPrototypePadStartGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return stringPad(vm, this, args, true, "padStart")
}

func stringPrototypePadEndGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return stringPad(vm, this, args, false, "padEnd")
}

func stringPrototypeLastIndexOfGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	sv, err := vm.stringViewOf(this, "lastIndexOf")
	if err != nil {
		return value.Undefined, err
	}
	needleStr, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	pos, err := vm.toNumberErr(arg(args, 1)) // NaN (incl. undefined) => search from the end
	if err != nil {
		return value.Undefined, err
	}
	needle := viewStr(needleStr)
	start := sv.len() - needle.len() // max valid start
	if !math.IsNaN(pos) && !math.IsInf(pos, 1) {
		if p := intOrZero(pos); p < start {
			start = max(p, 0)
		}
	}
	if needle.len() > sv.len() || sv.units == nil && needle.units != nil {
		return value.Number(-1), nil
	}
	// The loops poll by the compares they make: a long needle that nearly matches at every position is
	// quadratic.
	work := 0
	if sv.units == nil {
		for i := start; i >= 0; i-- {
			if sv.s[i:i+len(needle.s)] == needle.s {
				return value.Number(float64(i)), nil
			}
			if work += len(needle.s) + 1; work >= pollBlock {
				if err := vm.pollBy(work); err != nil {
					return value.Undefined, err
				}
				work = 0
			}
		}
		return value.Number(-1), nil
	}
	nu := needle.asUnits()
	for i := start; i >= 0; i-- {
		j := 0
		for j < len(nu) && sv.units[i+j] == nu[j] {
			j++
		}
		if j == len(nu) {
			return value.Number(float64(i)), nil
		}
		if work += j + 1; work >= pollBlock {
			if err := vm.pollBy(work); err != nil {
				return value.Undefined, err
			}
			work = 0
		}
	}
	return value.Number(-1), nil
}

func stringPrototypeIncludesGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	sv, err := vm.stringViewOf(this, "includes")
	if err != nil {
		return value.Undefined, err
	}
	needleStr, err := vm.stringSearchArg("includes", arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	fromN, err := vm.toIntegerErr(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	i, err := vm.strIndexOf(sv, viewStr(needleStr), clampIndex(int(fromN), sv.len()))
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(i >= 0), nil
}

func stringPrototypeStartsWithGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	sv, err := vm.stringViewOf(this, "startsWith")
	if err != nil {
		return value.Undefined, err
	}
	needleStr, err := vm.stringSearchArg("startsWith", arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	posN, err := vm.toIntegerErr(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(sv.hasAt(viewStr(needleStr), clampIndex(int(posN), sv.len()))), nil
}

func stringPrototypeEndsWithGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	sv, err := vm.stringViewOf(this, "endsWith")
	if err != nil {
		return value.Undefined, err
	}
	needleStr, err := vm.stringSearchArg("endsWith", arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	end := sv.len()
	if a := arg(args, 1); a != value.Undefined {
		endN, eerr := vm.toIntegerErr(a)
		if eerr != nil {
			return value.Undefined, eerr
		}
		end = clampIndex(int(endN), sv.len())
	}
	needle := viewStr(needleStr)
	return value.Bool(sv.hasAt(needle, end-needle.len())), nil
}

func stringPrototypeIndexOfGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	zzBuiltinEntered("String.prototype.indexOf") // fold-row instrument (internal/js/runtime/builtinfold.go); nil in production
	armStringFold(vm, this)
	if len(args) > 0 {
		armStringFold(vm, args[0]) // the NEEDLE too: the row's byte scan needs both sides classified
	}
	sv, err := vm.stringViewOf(this, "indexOf")
	if err != nil {
		return value.Undefined, err
	}
	needleStr, err := vm.stringArgView(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	fromN, err := vm.toIntegerErr(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	from := clampIndex(int(fromN), sv.len())
	i, err := vm.strIndexOf(sv, viewStr(needleStr), from)
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(float64(i)), nil
}

// intOrZero is ToIntegerOrInfinity clamped to int range: NaN→0, ±Inf→±MaxInt32 (callers clamp again).
func intOrZero(f float64) int {
	switch {
	case math.IsNaN(f):
		return 0
	case f >= float64(math.MaxInt32):
		return math.MaxInt32
	case f <= float64(math.MinInt32):
		return math.MinInt32
	}
	return int(f)
}

// hasAt reports whether needle occurs starting exactly at unit index i.
func (v strView) hasAt(needle strView, i int) bool {
	if v.units == nil {
		if needle.units != nil {
			return false
		}
		return i >= 0 && i+len(needle.s) <= len(v.s) && v.s[i:i+len(needle.s)] == needle.s
	}
	return unitsHasAt(v.units, needle.asUnits(), i)
}

// stringViewOf is coerceThisView viewed as a strView. Every caller only scans it or copies pieces
// out through AllocString (coerceThisView's contract).
func (vm *VM) stringViewOf(this value.Value, method string) (strView, error) {
	s, err := vm.coerceThisView(this, method)
	if err != nil {
		return strView{}, err
	}
	return viewStr(s), nil
}

// unitsHasAt reports whether needle occurs in hay starting exactly at i.
func unitsHasAt(hay, needle []uint16, i int) bool {
	if i < 0 || i+len(needle) > len(hay) {
		return false
	}
	for j := range needle {
		if hay[i+j] != needle[j] {
			return false
		}
	}
	return true
}

// stringSearchArg is the shared head of includes/startsWith/endsWith: a RegExp searchString is a
// TypeError (IsRegExp), otherwise ToString(searchString). Both reads are observable / can throw.
func (vm *VM) stringSearchArg(method string, v value.Value) (string, error) {
	if err := vm.rejectRegExp(method, v); err != nil {
		return "", err
	}
	return vm.toStringErr(v)
}

// stringPrototypeIsWellFormedGo is String.prototype.isWellFormed(): true iff the string contains no lone
// surrogate (every high surrogate is immediately followed by a low surrogate, and there is no
// unpaired low surrogate).
func stringPrototypeIsWellFormedGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	units, err := vm.stringUnits(this, "isWellFormed")
	if err != nil {
		return value.Undefined, err
	}
	for i := 0; i < len(units); {
		hi, err := vm.pollBlockAt(i, len(units))
		if err != nil {
			return value.Undefined, err
		}
		for ; i < hi; i++ {
			switch {
			case isHighSurrogate(units[i]):
				if i+1 >= len(units) || !isLowSurrogate(units[i+1]) {
					return value.False, nil
				}
				i++ // a valid surrogate pair
			case isLowSurrogate(units[i]):
				return value.False, nil
			}
		}
	}
	return value.True, nil
}

// stringPrototypeToWellFormedGo is String.prototype.toWellFormed(): a copy with every lone surrogate replaced
// by U+FFFD (the replacement character).
func stringPrototypeToWellFormedGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	s, err := vm.coerceThisString(this, "toWellFormed")
	if err != nil {
		return value.Undefined, err
	}
	units := wtf8.Decode(s)
	changed := false
	for i := 0; i < len(units); {
		hi, err := vm.pollBlockAt(i, len(units))
		if err != nil {
			return value.Undefined, err
		}
		for ; i < hi; i++ {
			switch {
			case isHighSurrogate(units[i]):
				if i+1 < len(units) && isLowSurrogate(units[i+1]) {
					i++ // a valid surrogate pair, leave both
				} else {
					units[i] = 0xFFFD
					changed = true
				}
			case isLowSurrogate(units[i]):
				units[i] = 0xFFFD
				changed = true
			}
		}
	}
	if !changed {
		// Already well-formed: preserve the original bytes. Re-encoding the units would re-canonicalize
		// a concat-formed surrogate pair (two 3-byte sequences ↔ one 4-byte) and diverge from the input.
		return vm.AllocString(s)
	}
	return vm.AllocString(wtf8.Encode(units))
}

func stringPrototypeToStringGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	s, ok := vm.thisStringValue(this)
	if !ok {
		return value.Undefined, wrapTypeError(vm, "String.prototype.toString is not generic")
	}
	return s, nil
}

func stringPrototypeValueOfGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return stringPrototypeToStringGo(vm, this, args)
}

// toUpperCase/toLowerCase use the Unicode DEFAULT (locale-independent) full case mapping, including
// the SpecialCasing.txt 1:many mappings (ß→SS) and the Final_Sigma conditional, not Go's simple 1:1
// strings.ToUpper/ToLower. x/text/cases with language.Und implements that and passes WTF-8 lone
// surrogates through uncased. A fresh Caser per call keeps it safe across goroutines (a Caser is
// stateful).
func stringPrototypeToUpperCaseGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	s, err := vm.coerceThisView(this, "toUpperCase") // only scanned, or copied out through AllocString
	if err != nil {
		return value.Undefined, err
	}
	if v, ok, err := vm.asciiCase(this, s, 'a', 'z'); ok {
		return v, err
	}
	return vm.caseString(cases.Upper(language.Und).String(s))
}

func stringPrototypeToLowerCaseGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	s, err := vm.coerceThisView(this, "toLowerCase") // only scanned, or copied out through AllocString
	if err != nil {
		return value.Undefined, err
	}
	if v, ok, err := vm.asciiCase(this, s, 'A', 'Z'); ok {
		return v, err
	}
	return vm.caseString(lowerFullCase(s, language.Und))
}

// caseString is the string of a full case mapping: a RangeError past the longest string.
func (vm *VM) caseString(s string) (value.Value, error) {
	if wtf8.CountUnits(s) > maxStringLength {
		return value.Undefined, vm.throwStringLength()
	}
	return vm.AllocString(s)
}

// asciiCase is toLowerCase/toUpperCase for an all-ASCII string: every letter in [lo, hi] flips case by
// 0x20 and nothing else changes, which is the Unicode default full mapping restricted to ASCII.
// ok=false on any non-ASCII byte: the caller then takes the full mapping. The receiver itself comes
// back when it is a String and nothing changed; otherwise the result is written straight into a fresh
// cell.
func (vm *VM) asciiCase(this value.Value, s string, lo, hi byte) (value.Value, bool, error) {
	first := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			return value.Undefined, false, nil
		}
		if first < 0 && c >= lo && c <= hi {
			first = i
		}
	}
	if first < 0 {
		if this.IsString() || this.IsStringConst() {
			return this, true, nil
		}
		v, err := vm.AllocString(s)
		return v, true, err
	}
	ref, err := vm.mem.AllocStringN(tagString, uint32(len(s)), uint32(len(s)))
	if err != nil {
		return value.Undefined, true, err
	}
	// Taken after the allocation, which may have grown the backing (s stays valid: see coerceThisView).
	dst := vm.mem.Body(ref)[mem.StringHeaderSize : mem.StringHeaderSize+len(s)]
	copy(dst, s)
	for i := first; i < len(dst); i++ {
		if c := dst[i]; c >= lo && c <= hi {
			dst[i] = c ^ 0x20
		}
	}
	h := vm.mem.Cell(ref)
	h.Aux = (h.Aux &^ value.StrAsciiMask) | value.StrAsciiYes
	return value.NewString(uint32(ref)), true, nil
}

func stringPrototypeConcatGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	s, err := vm.coerceThisString(this, "concat")
	if err != nil {
		return value.Undefined, err
	}
	var b strings.Builder
	b.WriteString(s)
	for _, a := range args {
		as, err := vm.toStringErr(a) // ? ToString(next) — propagates a throwing toString/valueOf
		if err != nil {
			return value.Undefined, err
		}
		b.WriteString(as)
	}
	if wtf8.CountUnits(b.String()) > maxStringLength {
		return value.Undefined, vm.throwStringLength()
	}
	return vm.AllocString(b.String())
}

func stringFromCharCodeGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if len(args) > maxStringLength {
		return value.Undefined, vm.throwStringLength()
	}
	units := make([]uint16, len(args))
	for i, a := range args {
		n, err := vm.toNumberErr(a) // ToUint16 begins with a fallible ToNumber (Symbol/BigInt throw)
		if err != nil {
			return value.Undefined, err
		}
		units[i] = uint16(value.ToUint32(n)) // ToUint16 = low 16 bits
	}
	return vm.AllocString(wtf8.Encode(units))
}

func stringFromCodePointGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	var units []uint16
	for _, a := range args {
		n, err := vm.toNumberErr(a)
		if err != nil {
			return value.Undefined, err
		}
		if math.IsNaN(n) || n < 0 || n > 0x10FFFF || n != math.Trunc(n) {
			return value.Undefined, &ThrownError{Value: mustError(vm, "RangeError", "Invalid code point "+value.NumberToString(n))}
		}
		cp := int(n)
		if cp <= 0xFFFF {
			units = append(units, uint16(cp))
			continue
		}
		cp -= 0x10000
		units = append(units, uint16(0xD800+(cp>>10)), uint16(0xDC00+(cp&0x3FF)))
	}
	if len(units) > maxStringLength {
		return value.Undefined, vm.throwStringLength()
	}
	return vm.AllocString(wtf8.Encode(units))
}

// stringPrototypeSplitGo implements String.prototype.split: a separator with a @@split method (a RegExp)
// delegates to it; otherwise a string separator splits directly.
func stringPrototypeSplitGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if this == value.Undefined || this == value.Null {
		return value.Undefined, vm.throwType("String.prototype.split called on null or undefined")
	}
	if sep := arg(args, 0); sep != value.Undefined && sep != value.Null {
		if _, ok := vm.rePristine(sep, 1<<reGuardSplit); ok { // GetMethod would return the intrinsic: call it
			pair := [2]value.Value{this, arg(args, 1)}
			return hostRegExpSplit(vm, sep, pair[:])
		}
		if m, err := vm.getMethod(sep, vm.symSplit); err != nil {
			return value.Undefined, err
		} else if m != value.Undefined {
			return vm.call2(m, sep, this, arg(args, 1))
		}
	}
	hayStr, err := vm.coerceThisView(this, "split") // every piece is copied out by AllocString
	if err != nil {
		return value.Undefined, err
	}
	sv := viewStr(hayStr)
	lim := int64(1)<<32 - 1
	if a := arg(args, 1); a != value.Undefined {
		n, nerr := vm.toNumberErr(a) // lim = ℝ(? ToUint32(limit)) — fallible
		if nerr != nil {
			return value.Undefined, nerr
		}
		lim = int64(value.ToUint32(n))
	}
	sep := arg(args, 0)
	rStr, err := vm.stringArgView(sep) // R = ? ToString(separator) — spec step 7, before the lim/undefined short-circuits
	if err != nil {
		return value.Undefined, err
	}
	if lim == 0 {
		return vm.newArrayLen(0)
	}
	if sep == value.Undefined {
		return vm.splitArray(sv, []int{0, sv.len()})
	}
	// The pieces are found first, as unit extents, and the result is built in one go: the array at
	// its final length, each string written into its slot (CreateArrayFromList), so no index key is
	// interned and no per-piece [[DefineOwnProperty]] runs.
	var buf [32]int
	pieces := buf[:0]
	nv := viewStr(rStr)
	n := sv.len()
	intr := vm.mem.InterruptFlag()
	switch {
	case n == 0:
		if nv.len() != 0 { // "" splits to [""] unless separator also matches the empty string
			pieces = append(pieces, 0, 0)
		}
	case nv.len() == 0: // empty separator: one piece per UTF-16 unit
		for i := 0; i < n && int64(len(pieces)/2) < lim; i++ {
			if atomic.LoadUint32(intr) != 0 {
				return value.Undefined, vm.interruptErr()
			}
			pieces = append(pieces, i, i+1)
		}
	default:
		p := 0
		for {
			if atomic.LoadUint32(intr) != 0 {
				return value.Undefined, vm.interruptErr()
			}
			m, err := vm.strIndexOf(sv, nv, p)
			if err != nil {
				return value.Undefined, err
			}
			if m < 0 {
				pieces = append(pieces, p, n)
				break
			}
			pieces = append(pieces, p, m)
			if int64(len(pieces)/2) >= lim {
				break
			}
			p = m + nv.len()
		}
	}
	return vm.splitArray(sv, pieces)
}

// computeReplacement resolves the replacement []uint16 for one match: a function replacer is called
// with (matched, position, whole); otherwise the $-substitution template is expanded.
func (vm *VM) computeReplacement(units, matched []uint16, pos int, replacement value.Value) ([]uint16, error) {
	if replacement.IsFunction() {
		matchedStr, err := vm.AllocString(wtf8.Encode(matched))
		if err != nil {
			return nil, err
		}
		whole, err := vm.AllocString(wtf8.Encode(units))
		if err != nil {
			return nil, err
		}
		res, err := vm.call3(replacement, value.Undefined, matchedStr, value.Number(float64(pos)), whole)
		if err != nil {
			return nil, err
		}
		s, err := vm.toStringErr(res)
		if err != nil {
			return nil, err
		}
		return wtf8.Decode(s), nil
	}
	replStr, err := vm.toStringErr(replacement) // ToString(replaceValue) — propagates a throwing toString/valueOf
	if err != nil {
		return nil, err
	}
	return substituteUnits(units, matched, pos, wtf8.Decode(replStr)), nil
}

// substituteUnits expands $$, $&, $` and $' in a string-replacement template. $n is left literal
// (a string pattern has no capture groups).
func substituteUnits(s, matched []uint16, pos int, tmpl []uint16) []uint16 {
	out := make([]uint16, 0, len(tmpl))
	for i := 0; i < len(tmpl); i++ {
		c := tmpl[i]
		if c != '$' || i+1 >= len(tmpl) {
			out = append(out, c)
			continue
		}
		switch tmpl[i+1] {
		case '$':
			out, i = append(out, '$'), i+1
		case '&':
			out, i = append(out, matched...), i+1
		case '`':
			out, i = append(out, s[:pos]...), i+1
		case '\'':
			out, i = append(out, s[pos+len(matched):]...), i+1
		default:
			out = append(out, c)
		}
	}
	return out
}

func stringPrototypeReplaceGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if this == value.Undefined || this == value.Null {
		return value.Undefined, vm.throwType("String.prototype.replace called on null or undefined")
	}
	if sv := arg(args, 0); sv != value.Undefined && sv != value.Null {
		if _, ok := vm.rePristine(sv, 1<<reGuardReplace); ok { // GetMethod would return the intrinsic: call it
			pair := [2]value.Value{this, arg(args, 1)}
			return hostRegExpReplace(vm, sv, pair[:])
		}
		if m, err := vm.getMethod(sv, vm.symReplace); err != nil {
			return value.Undefined, err
		} else if m != value.Undefined {
			return vm.call2(m, sv, this, arg(args, 1))
		}
	}
	if v, ok, err := vm.replaceStrings(this, arg(args, 0), arg(args, 1)); ok || err != nil {
		return v, err
	}
	hayStr, err := vm.coerceThisString(this, "replace")
	if err != nil {
		return value.Undefined, err
	}
	searchStr, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	// A non-callable replaceValue is ToString'd ONCE, here — before searching the string — so the
	// coercion (and any throwing toString/valueOf) is observable even when there is no match.
	replaceVal := arg(args, 1)
	funcReplace := replaceVal.IsFunction()
	var replStr string
	if !funcReplace {
		rs, rerr := vm.toStringErr(replaceVal)
		if rerr != nil {
			return value.Undefined, rerr
		}
		replStr = rs
	}
	sv, nv := viewStr(hayStr), viewStr(searchStr)
	m, ierr := vm.strIndexOf(sv, nv, 0)
	if ierr != nil {
		return value.Undefined, ierr
	}
	if m < 0 {
		return vm.allocResult(hayStr)
	}
	if !funcReplace && !strings.ContainsRune(replStr, '$') {
		return vm.allocResult(sv.sub(0, m) + replStr + sv.sub(m+nv.len(), sv.len()))
	}
	units := sv.asUnits()
	search := nv.asUnits()
	replTmpl := wtf8.Decode(replStr)
	pos := m // strView.indexOf returns UTF-16 unit indices in both arms (ASCII byte offset == unit offset)
	var rep []uint16
	if funcReplace {
		rep, err = vm.computeReplacement(units, search, pos, replaceVal)
		if err != nil {
			return value.Undefined, err
		}
	} else {
		rep = substituteUnits(units, search, pos, replTmpl)
	}
	out := make([]uint16, 0, len(units)-len(search)+len(rep))
	out = append(out, units[:pos]...)
	out = append(out, rep...)
	out = append(out, units[pos+len(search):]...)
	return vm.allocResult(wtf8.Encode(out))
}

// replaceStrings is String.prototype.replace when the receiver, the search and the replacement are
// strings and the replacement has no $ pattern, done on the arena's strings: ok false otherwise. No
// coercion runs user code then, so nothing observable moves.
func (vm *VM) replaceStrings(this, search, repl value.Value) (value.Value, bool, error) {
	if !this.IsString() || !search.IsString() || !repl.IsString() {
		return value.Undefined, false, nil
	}
	rv, err := arenastr.View(vm.mem, repl.Ref())
	if err != nil || strings.IndexByte(rv, '$') >= 0 {
		return value.Undefined, false, err
	}
	at, err := arenastr.IndexOf(vm.mem, this.Ref(), search.Ref(), 0)
	if err != nil || at < 0 {
		return this, true, err
	}
	n, err := arenastr.UnitLen(vm.mem, search.Ref())
	if err != nil {
		return value.Undefined, true, err
	}
	hn, err := arenastr.UnitLen(vm.mem, this.Ref())
	if err != nil {
		return value.Undefined, true, err
	}
	rn, err := arenastr.UnitLen(vm.mem, repl.Ref())
	if err != nil || hn-n+rn > maxStringLength {
		return value.Undefined, err != nil, err
	}
	var b arenastr.Builder
	b.Init(vm.mem)
	if err := b.WriteSlice(this.Ref(), 0, at); err != nil {
		return value.Undefined, true, err
	}
	if err := b.WriteRef(repl.Ref()); err != nil {
		return value.Undefined, true, err
	}
	if err := b.WriteSlice(this.Ref(), at+n, math.MaxInt); err != nil {
		return value.Undefined, true, err
	}
	out, err := b.Finish()
	return value.NewString(out), true, err
}

func stringPrototypeReplaceAllGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if this == value.Undefined || this == value.Null {
		return value.Undefined, vm.throwType("String.prototype.replaceAll called on null or undefined")
	}
	if sv := arg(args, 0); sv != value.Undefined && sv != value.Null {
		if err := vm.requireGlobal(sv); err != nil {
			return value.Undefined, err
		}
		if m, err := vm.getMethod(sv, vm.symReplace); err != nil {
			return value.Undefined, err
		} else if m != value.Undefined {
			return vm.call2(m, sv, this, arg(args, 1))
		}
	}
	hayStr, err := vm.coerceThisString(this, "replaceAll")
	if err != nil {
		return value.Undefined, err
	}
	searchStr, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	// A non-callable replaceValue is ToString'd ONCE, before the loop — not re-coerced per match.
	repl := arg(args, 1)
	funcReplace := repl.IsFunction()
	var replStr string
	if !funcReplace {
		rs, rerr := vm.toStringErr(repl)
		if rerr != nil {
			return value.Undefined, rerr
		}
		replStr = rs
	}
	if !funcReplace && !strings.ContainsRune(replStr, '$') {
		// Plain-template splice on the views; an empty search puts the replacement between units ("abc" -> "-a-b-c-").
		sv, nv := viewStr(hayStr), viewStr(searchStr)
		var b strings.Builder
		intr := vm.mem.InterruptFlag()
		if nv.len() == 0 {
			b.WriteString(replStr)
			for i := 0; i < sv.len(); i++ {
				if atomic.LoadUint32(intr) != 0 {
					return value.Undefined, vm.interruptErr()
				}
				b.WriteString(sv.sub(i, i+1))
				b.WriteString(replStr)
			}
			return vm.allocResult(b.String())
		}
		p := 0
		for {
			if atomic.LoadUint32(intr) != 0 {
				return value.Undefined, vm.interruptErr()
			}
			m, err := vm.strIndexOf(sv, nv, p)
			if err != nil {
				return value.Undefined, err
			}
			if m < 0 {
				b.WriteString(sv.sub(p, sv.len()))
				break
			}
			b.WriteString(sv.sub(p, m))
			b.WriteString(replStr)
			p = m + nv.len()
		}
		return vm.allocResult(b.String())
	}
	units := wtf8.Decode(hayStr)
	search := wtf8.Decode(searchStr)
	replTmpl := wtf8.Decode(replStr)
	out := make([]uint16, 0, len(units))
	intr := vm.mem.InterruptFlag()
	for pos := 0; ; {
		if atomic.LoadUint32(intr) != 0 {
			return value.Undefined, vm.interruptErr()
		}
		idx, ierr := vm.indexOfUnits(units, search, pos)
		if ierr != nil {
			return value.Undefined, ierr
		}
		if idx < 0 {
			out = append(out, units[pos:]...)
			break
		}
		out = append(out, units[pos:idx]...)
		var rep []uint16
		if funcReplace {
			r, err := vm.computeReplacement(units, search, idx, repl)
			if err != nil {
				return value.Undefined, err
			}
			rep = r
		} else {
			rep = substituteUnits(units, search, idx, replTmpl)
		}
		out = append(out, rep...)
		if len(search) == 0 { // empty search: emit one unit and advance, so "abc"→"-a-b-c-"
			if idx < len(units) {
				out = append(out, units[idx])
			}
			pos = idx + 1
		} else {
			pos = idx + len(search)
		}
		if pos > len(units) {
			break
		}
	}
	return vm.allocResult(wtf8.Encode(out))
}

// allocResult is AllocString of a builtin's answer s, a RangeError past the longest string.
func (vm *VM) allocResult(s string) (value.Value, error) {
	if wtf8.CountUnits(s) > maxStringLength {
		return value.Undefined, vm.throwStringLength()
	}
	return vm.AllocString(s)
}

func objectIsGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return value.Bool(vm.sameValue(arg(args, 0), arg(args, 1))), nil
}

func booleanPrototypeToStringGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	b, ok := vm.thisBoolValue(this)
	if !ok {
		return value.Undefined, wrapTypeError(vm, "Boolean.prototype.toString is not generic")
	}
	if b {
		return vm.AllocString("true")
	}
	return vm.AllocString("false")
}

func booleanPrototypeValueOfGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	b, ok := vm.thisBoolValue(this)
	if !ok {
		return value.Undefined, wrapTypeError(vm, "Boolean.prototype.valueOf is not generic")
	}
	return value.Bool(b), nil
}

func datePrototypeGetTimeGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	t, _, err := vm.thisTimeValue(this, "Date.prototype.getTime")
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(t), nil
}

func datePrototypeValueOfGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return datePrototypeGetTimeGo(vm, this, args)
}

func datePrototypeGetUTCFullYearGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return dateGetter("getUTCFullYear", false, func(g time.Time) float64 { return float64(g.Year()) })(vm, this, args)
}

func datePrototypeGetUTCMonthGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return dateGetter("getUTCMonth", false, func(g time.Time) float64 { return float64(int(g.Month()) - 1) })(vm, this, args)
}

func datePrototypeGetUTCDateGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return dateGetter("getUTCDate", false, func(g time.Time) float64 { return float64(g.Day()) })(vm, this, args)
}

func datePrototypeGetUTCDayGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return dateGetter("getUTCDay", false, func(g time.Time) float64 { return float64(int(g.Weekday())) })(vm, this, args)
}

func datePrototypeGetUTCHoursGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return dateGetter("getUTCHours", false, func(g time.Time) float64 { return float64(g.Hour()) })(vm, this, args)
}

func datePrototypeGetUTCMinutesGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return dateGetter("getUTCMinutes", false, func(g time.Time) float64 { return float64(g.Minute()) })(vm, this, args)
}

func datePrototypeGetUTCSecondsGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return dateGetter("getUTCSeconds", false, func(g time.Time) float64 { return float64(g.Second()) })(vm, this, args)
}

func datePrototypeGetUTCMillisecondsGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return dateGetter("getUTCMilliseconds", false, func(g time.Time) float64 { return float64(g.Nanosecond() / 1e6) })(vm, this, args)
}

func numberPrototypeToStringGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	n, ok := vm.thisNumberValue(this)
	if !ok {
		return value.Undefined, wrapTypeError(vm, "Number.prototype.toString is not generic")
	}
	radix := 10
	if a := arg(args, 0); a != value.Undefined {
		r, err := vm.toIntegerErr(a) // ? ToIntegerOrInfinity(radix) — fallible
		if err != nil {
			return value.Undefined, err
		}
		if r < 2 || r > 36 {
			return value.Undefined, vm.throwRange("toString() radix must be between 2 and 36")
		}
		radix = int(r)
	}
	if radix != 10 {
		if n >= 0 && n < 1<<53 && n == math.Trunc(n) { // numberToRadixString's integer case, on the stack
			var buf [53]byte
			b := strconv.AppendUint(buf[:0], uint64(n), radix)
			return vm.AllocString(unsafe.String(unsafe.SliceData(b), len(b)))
		}
		return vm.AllocString(numberToRadixString(n, radix))
	}
	var buf [32]byte // formatted on the stack and copied straight into the cell
	b := value.AppendNumber(buf[:0], n)
	return vm.AllocString(unsafe.String(unsafe.SliceData(b), len(b)))
}

func numberPrototypeValueOfGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	n, ok := vm.thisNumberValue(this)
	if !ok {
		return value.Undefined, wrapTypeError(vm, "Number.prototype.valueOf is not generic")
	}
	return value.Number(n), nil
}

// numberPrototypeToFixedGo is Number.prototype.toFixed(fractionDigits): fixed-point notation with f digits
// after the decimal point (f in 0..100). x ≥ 1e21 falls back to ToString(x).
func numberPrototypeToFixedGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	x, ok := vm.thisNumberValue(this)
	if !ok {
		return value.Undefined, wrapTypeError(vm, "Number.prototype.toFixed is not generic")
	}
	d, err := vm.toNumberErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	f := toIntegerOrInfinity(d)
	if f < 0 || f > 100 {
		return value.Undefined, vm.throwRange("toFixed() digits argument must be between 0 and 100")
	}
	if math.IsNaN(x) {
		return vm.AllocString("NaN")
	}
	if math.Abs(x) >= 1e21 {
		return vm.AllocString(vm.toString(value.Number(x)))
	}
	return vm.AllocString(formatFixed(x, int(f)))
}

// numberPrototypeToExponentialGo is Number.prototype.toExponential(fractionDigits): exponential notation with
// f digits after the point (f in 0..100), or — when fractionDigits is undefined — as many digits as
// needed to represent the value uniquely.
func numberPrototypeToExponentialGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	x, ok := vm.thisNumberValue(this)
	if !ok {
		return value.Undefined, wrapTypeError(vm, "Number.prototype.toExponential is not generic")
	}
	a := arg(args, 0)
	d, err := vm.toNumberErr(a)
	if err != nil {
		return value.Undefined, err
	}
	if math.IsNaN(x) {
		return vm.AllocString("NaN")
	}
	if math.IsInf(x, 0) {
		if x < 0 {
			return vm.AllocString("-Infinity")
		}
		return vm.AllocString("Infinity")
	}
	if x == 0 {
		x = 0 // normalize -0 → +0: zero carries no sign in exponential notation
	}
	prec := -1 // fractionDigits undefined → shortest unique representation
	if a != value.Undefined {
		f := toIntegerOrInfinity(d)
		if f < 0 || f > 100 {
			return value.Undefined, vm.throwRange("toExponential() argument must be between 0 and 100")
		}
		prec = int(f)
	}
	if prec < 0 { // fractionDigits undefined → shortest round-trip representation
		return vm.AllocString(jsExponent(strconv.FormatFloat(x, 'e', -1, 64)))
	}
	return vm.AllocString(formatExponential(x, prec))
}

// numberPrototypeToPrecisionGo is Number.prototype.toPrecision(precision): p significant digits (p in 1..100),
// choosing fixed or exponential notation per the spec exponent rule (e < -6 or e ≥ p ⇒ exponential).
// Undefined precision is ToString(x).
func numberPrototypeToPrecisionGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	x, ok := vm.thisNumberValue(this)
	if !ok {
		return value.Undefined, wrapTypeError(vm, "Number.prototype.toPrecision is not generic")
	}
	a := arg(args, 0)
	if a == value.Undefined {
		return vm.AllocString(vm.toString(value.Number(x)))
	}
	d, err := vm.toNumberErr(a)
	if err != nil {
		return value.Undefined, err
	}
	if math.IsNaN(x) {
		return vm.AllocString("NaN")
	}
	if math.IsInf(x, 0) {
		if x < 0 {
			return vm.AllocString("-Infinity")
		}
		return vm.AllocString("Infinity")
	}
	p := toIntegerOrInfinity(d)
	if p < 1 || p > 100 {
		return value.Undefined, vm.throwRange("toPrecision() argument must be between 1 and 100")
	}
	return vm.AllocString(formatPrecision(x, int(p)))
}

// parseInt(string, radix) — ECMAScript §19.2.5. ToString the input, skip leading whitespace, an
// optional sign, and (for radix 16 or unspecified) an optional "0x"/"0X" prefix, then read the
// longest run of digits valid in the radix. An empty digit run → NaN; trailing junk is ignored.
func numberParseIntGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	str, err := vm.toStringErr(arg(args, 0)) // ToString uses the string hint (toString before valueOf)
	if err != nil {
		return value.Undefined, err
	}
	s := strings.TrimLeftFunc(str, value.IsJSWhiteSpace)
	r, err := vm.toNumberErr(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	radix := int(value.ToInt32(r))
	sign := 1.0
	if len(s) > 0 && (s[0] == '+' || s[0] == '-') {
		if s[0] == '-' {
			sign = -1
		}
		s = s[1:]
	}
	stripPrefix := true
	if radix != 0 {
		if radix < 2 || radix > 36 {
			return value.Number(math.NaN()), nil
		}
		stripPrefix = radix == 16
	} else {
		radix = 10
	}
	if stripPrefix && len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		s, radix = s[2:], 16
	}
	end := 0
	for end < len(s) {
		if d := digitVal(s[end]); d < 0 || d >= radix {
			break
		}
		end++
	}
	if end == 0 {
		return value.Number(math.NaN()), nil
	}
	return value.Number(sign * radixDigitsToFloat(s[:end], radix)), nil
}

// parseFloat(string) — ECMAScript §19.2.4. ToString, skip leading whitespace, then take the longest
// prefix that is a valid decimal literal (or [+-]Infinity) and return its Number value; no valid
// prefix → NaN. Trailing characters after the number are ignored.
func numberParseFloatGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	str, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	s := strings.TrimLeftFunc(str, value.IsJSWhiteSpace)
	rest, neg := s, false
	if len(rest) > 0 && (rest[0] == '+' || rest[0] == '-') {
		neg, rest = rest[0] == '-', rest[1:]
	}
	if strings.HasPrefix(rest, "Infinity") {
		if neg {
			return value.Number(math.Inf(-1)), nil
		}
		return value.Number(math.Inf(1)), nil
	}
	end := floatPrefixLen(s)
	if end == 0 {
		return value.Number(math.NaN()), nil
	}
	f, perr := value.ParseFloat(s[:end])
	// A literal whose mathematical value is out of the double range is NOT unparsable: StringNumericValue
	// (7.1.4.1.1) rounds it ("1e1000" is +∞, "1e-1000" is +0). Go reports that rounding as ErrRange while
	// still returning the correctly rounded ±Inf / ±0 in f, so the error is not a failure.
	if perr != nil && !errors.Is(perr, strconv.ErrRange) {
		return value.Number(math.NaN()), nil
	}
	return value.Number(f), nil
}

// createHTML is the Annex B CreateHTML abstract operation: this string between <tag> and </tag>, with
// attribute set to ToString of the first argument, each double quote written as &quot;.
func (vm *VM) createHTML(this value.Value, method, tag, attribute string, args []value.Value) (value.Value, error) {
	s, err := vm.coerceThisString(this, method)
	if err != nil {
		return value.Undefined, err
	}
	var b strings.Builder
	b.WriteByte('<')
	b.WriteString(tag)
	if attribute != "" {
		v, verr := vm.toStringErr(arg(args, 0))
		if verr != nil {
			return value.Undefined, verr
		}
		b.WriteByte(' ')
		b.WriteString(attribute)
		b.WriteString(`="`)
		b.WriteString(strings.ReplaceAll(v, `"`, "&quot;"))
		b.WriteByte('"')
	}
	b.WriteByte('>')
	b.WriteString(s)
	b.WriteString("</")
	b.WriteString(tag)
	b.WriteByte('>')
	if wtf8.CountUnits(b.String()) > maxStringLength {
		return value.Undefined, vm.throwStringLength()
	}
	return vm.AllocString(b.String())
}

func stringPrototypeAnchorGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createHTML(this, "anchor", "a", "name", args)
}

func stringPrototypeBigGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createHTML(this, "big", "big", "", args)
}

func stringPrototypeBlinkGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createHTML(this, "blink", "blink", "", args)
}

func stringPrototypeBoldGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createHTML(this, "bold", "b", "", args)
}

func stringPrototypeFixedGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createHTML(this, "fixed", "tt", "", args)
}

func stringPrototypeFontcolorGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createHTML(this, "fontcolor", "font", "color", args)
}

func stringPrototypeFontsizeGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createHTML(this, "fontsize", "font", "size", args)
}

func stringPrototypeItalicsGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createHTML(this, "italics", "i", "", args)
}

func stringPrototypeLinkGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createHTML(this, "link", "a", "href", args)
}

func stringPrototypeSmallGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createHTML(this, "small", "small", "", args)
}

func stringPrototypeStrikeGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createHTML(this, "strike", "strike", "", args)
}

func stringPrototypeSubGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createHTML(this, "sub", "sub", "", args)
}

func stringPrototypeSupGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createHTML(this, "sup", "sup", "", args)
}

// stringRawGo is String.raw(template, ...substitutions).
func stringRawGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	cooked, err := vm.toObject(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	raw, err := vm.getMember(cooked.Ref(), "raw")
	if err != nil {
		return value.Undefined, err
	}
	rawObj, err := vm.toObject(raw)
	if err != nil {
		return value.Undefined, err
	}
	lv, err := vm.getMember(rawObj.Ref(), "length")
	if err != nil {
		return value.Undefined, err
	}
	n, err := vm.toLengthErr(lv)
	if err != nil {
		return value.Undefined, err
	}
	var b strings.Builder
	for i := int64(0); i < n; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		seg, err := vm.idxGet(rawObj.Ref(), i)
		if err != nil {
			return value.Undefined, err
		}
		segS, err := vm.toStringErr(seg) // ToString(Get(raw, i)) — a Symbol / throwing toString propagates
		if err != nil {
			return value.Undefined, err
		}
		b.WriteString(segS)
		if i+1 < n && int(i)+1 < len(args) { // a substitution exists for this gap (else the spec uses "")
			subS, err := vm.toStringErr(args[i+1]) // ToString(substitution) — fallible (Symbol → TypeError)
			if err != nil {
				return value.Undefined, err
			}
			b.WriteString(subS)
		}
	}
	return vm.AllocString(b.String())
}

// stringPrototypeLocaleCompareGo is String.prototype.localeCompare(that, locales, options): ToString both
// operands, then Construct(%Collator%, « locales, options ») and CompareStrings. It DELEGATES rather
// than comparing code points, because the spec ties it to Intl.Collator: it must throw exactly what
// the Collator constructor throws for bad locales/options, and order exactly the way its compare does.
func stringPrototypeLocaleCompareGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	a, err := vm.coerceThisString(this, "localeCompare")
	if err != nil {
		return value.Undefined, err
	}
	b, err := vm.toStringErr(arg(args, 0)) // ? ToString(that) — a user toString runs, and may throw
	if err != nil {
		return value.Undefined, err
	}
	return vm.localeCompare(a, b, arg(args, 1), arg(args, 2))
}

func stringPrototypeToLocaleUpperCaseGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	s, err := vm.coerceThisString(this, "toLocaleUpperCase")
	if err != nil {
		return value.Undefined, err
	}
	return vm.localeCase(s, arg(args, 0), true)
}

func stringPrototypeToLocaleLowerCaseGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	s, err := vm.coerceThisString(this, "toLocaleLowerCase")
	if err != nil {
		return value.Undefined, err
	}
	return vm.localeCase(s, arg(args, 0), false)
}

func stringPrototypeNormalizeGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	s, err := vm.coerceThisString(this, "normalize")
	if err != nil {
		return value.Undefined, err
	}
	form := "NFC"
	if a := arg(args, 0); a != value.Undefined {
		fs, ferr := vm.toStringErr(a) // ? ToString(form) — a Symbol / throwing toString propagates before the validity check
		if ferr != nil {
			return value.Undefined, ferr
		}
		form = fs
	}
	var f norm.Form
	switch form {
	case "NFC":
		f = norm.NFC
	case "NFD":
		f = norm.NFD
	case "NFKC":
		f = norm.NFKC
	case "NFKD":
		f = norm.NFKD
	default:
		return value.Undefined, &ThrownError{Value: mustError(vm, "RangeError", "Invalid normalization form")}
	}
	out, err := vm.jsNormalize(f, s) // NOT f.String: see string_normalize.go (Stream-Safe Text)
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(out)
}

// The Array.prototype builtins' Go bodies are the generic ones typed arrays share (stdlib_methods.go).

func arrayPrototypeIndexOfGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayIndexOf(vm, this, args)
}

func arrayPrototypeLastIndexOfGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayLastIndexOf(vm, this, args)
}

func arrayPrototypeIncludesGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayIncludes(vm, this, args)
}

func arrayPrototypeAtGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayAt(vm, this, args)
}

func arrayPrototypePushGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayPush(vm, this, args)
}

func arrayPrototypePopGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayPop(vm, this, args)
}

func arrayPrototypeShiftGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayShift(vm, this, args)
}

func arrayPrototypeUnshiftGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayUnshift(vm, this, args)
}

func arrayPrototypeFillGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayFill(vm, this, args)
}

func arrayPrototypeReverseGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayReverse(vm, this, args)
}

func arrayPrototypeSliceGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArraySlice(vm, this, args)
}

func arrayPrototypeConcatGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayConcat(vm, this, args)
}

func arrayPrototypeJoinGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayJoin(vm, this, args)
}

func arrayOfGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayOf(vm, this, args)
}

func arrayPrototypeFlatGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return hostArrayFlat(vm, this, args)
}

func mathHypotGo(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	nums, err := vm.coerceArgsToNumbers(args)
	if err != nil {
		return value.Undefined, err
	}
	max, nan := 0.0, false
	for _, n := range nums {
		if math.IsNaN(n) {
			nan = true
		} else if a := math.Abs(n); a > max {
			max = a
		}
	}
	switch {
	case math.IsInf(max, 1):
		return value.Number(max), nil
	case nan:
		return value.Number(math.NaN()), nil
	case max == 0:
		return value.Number(0), nil
	}
	sum, comp := 0.0, 0.0
	for _, n := range nums {
		x := math.Abs(n) / max
		// float64() keeps the product rounded on its own: a fused multiply-subtract would differ.
		summand := float64(x*x) - comp
		pre := sum + summand
		comp = (pre - sum) - summand
		sum = pre
	}
	return value.Number(math.Sqrt(sum) * max), nil
}

var (
	dataViewPrototypeGetInt8Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvGet(value.TAInt8, this, args)
	}
	dataViewPrototypeSetInt8Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvSet(value.TAInt8, this, args)
	}
	dataViewPrototypeGetUint8Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvGet(value.TAUint8, this, args)
	}
	dataViewPrototypeSetUint8Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvSet(value.TAUint8, this, args)
	}
	dataViewPrototypeGetInt16Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvGet(value.TAInt16, this, args)
	}
	dataViewPrototypeSetInt16Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvSet(value.TAInt16, this, args)
	}
	dataViewPrototypeGetUint16Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvGet(value.TAUint16, this, args)
	}
	dataViewPrototypeSetUint16Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvSet(value.TAUint16, this, args)
	}
	dataViewPrototypeGetInt32Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvGet(value.TAInt32, this, args)
	}
	dataViewPrototypeSetInt32Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvSet(value.TAInt32, this, args)
	}
	dataViewPrototypeGetUint32Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvGet(value.TAUint32, this, args)
	}
	dataViewPrototypeSetUint32Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvSet(value.TAUint32, this, args)
	}
	dataViewPrototypeGetFloat32Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvGet(value.TAFloat32, this, args)
	}
	dataViewPrototypeSetFloat32Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvSet(value.TAFloat32, this, args)
	}
	dataViewPrototypeGetFloat64Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvGet(value.TAFloat64, this, args)
	}
	dataViewPrototypeSetFloat64Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvSet(value.TAFloat64, this, args)
	}
	dataViewPrototypeGetFloat16Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvGet(value.TAFloat16, this, args)
	}
	dataViewPrototypeSetFloat16Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvSet(value.TAFloat16, this, args)
	}
	dataViewPrototypeGetBigInt64Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvGet(value.TABigInt64, this, args)
	}
	dataViewPrototypeSetBigInt64Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvSet(value.TABigInt64, this, args)
	}
	dataViewPrototypeGetBigUint64Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvGet(value.TABigUint64, this, args)
	}
	dataViewPrototypeSetBigUint64Go = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.dvSet(value.TABigUint64, this, args)
	}
)

var (
	typedArrayPrototypeGetLengthGo          = hostTAlength
	typedArrayPrototypeGetByteLengthGo      = hostTAbyteLength
	typedArrayPrototypeGetByteOffsetGo      = hostTAbyteOffset
	typedArrayPrototypeGetBufferGo          = hostTAbuffer
	typedArrayPrototypeAtGo                 = hostTAat
	typedArrayPrototypeIncludesGo           = hostTAincludes
	typedArrayPrototypeIndexOfGo            = hostTAindexOf
	typedArrayPrototypeLastIndexOfGo        = hostTAlastIndexOf
	typedArrayPrototypeFillGo               = hostTAfill
	typedArrayPrototypeReverseGo            = hostTAreverse
	bigIntAsIntNGo                          = hostBigIntAsIntN
	bigIntAsUintNGo                         = hostBigIntAsUintN
	typedArrayPrototypeSetGo                = hostTAset
	typedArrayPrototypeCopyWithinGo         = hostTAcopyWithin
	uint8ArrayPrototypeToHexGo              = hostU8ToHex
	uint8ArrayPrototypeToBase64Go           = hostU8ToBase64
	uint8ArrayFromHexGo                     = hostU8FromHex
	uint8ArrayFromBase64Go                  = hostU8FromBase64
	uint8ArrayPrototypeSetFromHexGo         = hostU8SetFromHex
	uint8ArrayPrototypeSetFromBase64Go      = hostU8SetFromBase64
	atomicsLoadGo                           = hostAtomicsLoad
	atomicsStoreGo                          = hostAtomicsStore
	atomicsAddGo                            = hostAtomicsAdd
	atomicsSubGo                            = hostAtomicsSub
	atomicsAndGo                            = hostAtomicsAnd
	atomicsOrGo                             = hostAtomicsOr
	atomicsXorGo                            = hostAtomicsXor
	atomicsExchangeGo                       = hostAtomicsExchange
	atomicsCompareExchangeGo                = hostAtomicsCompareExchange
	atomicsIsLockFreeGo                     = hostAtomicsIsLockFree
	typedArrayPrototypeJoinGo               = hostTAjoin
	symbolPrototypeToPrimitiveGo            = hostSymbolValueOf
	typedArrayPrototypeSliceGo              = hostTAslice
	typedArrayPrototypeToReversedGo         = hostTAtoReversed
	typedArrayPrototypeWithGo               = hostTAwith
	typedArrayPrototypeSubarrayGo           = hostTAsubarray
	typedArrayOfGo                          = hostTAof
	int8ArrayGo                             = taConcreteCtor(value.TAInt8)
	uint8ArrayGo                            = taConcreteCtor(value.TAUint8)
	uint8ClampedArrayGo                     = taConcreteCtor(value.TAUint8Clamped)
	int16ArrayGo                            = taConcreteCtor(value.TAInt16)
	uint16ArrayGo                           = taConcreteCtor(value.TAUint16)
	int32ArrayGo                            = taConcreteCtor(value.TAInt32)
	uint32ArrayGo                           = taConcreteCtor(value.TAUint32)
	float32ArrayGo                          = taConcreteCtor(value.TAFloat32)
	float64ArrayGo                          = taConcreteCtor(value.TAFloat64)
	float16ArrayGo                          = taConcreteCtor(value.TAFloat16)
	bigInt64ArrayGo                         = taConcreteCtor(value.TABigInt64)
	bigUint64ArrayGo                        = taConcreteCtor(value.TABigUint64)
	typedArrayPrototypeMapGo                = hostTAmap
	typedArrayPrototypeFilterGo             = hostTAfilter
	typedArrayPrototypeForEachGo            = hostTAforEach
	typedArrayPrototypeSomeGo               = hostTAsome
	typedArrayPrototypeEveryGo              = hostTAevery
	typedArrayPrototypeFindGo               = hostTAfind
	typedArrayPrototypeFindIndexGo          = hostTAfindIndex
	typedArrayPrototypeFindLastGo           = hostTAfindLast
	typedArrayPrototypeFindLastIndexGo      = hostTAfindLastIndex
	typedArrayPrototypeReduceGo             = hostTAreduce
	typedArrayPrototypeReduceRightGo        = hostTAreduceRight
	dataViewPrototypeGetBufferGo            = hostDVbuffer
	dataViewPrototypeGetByteLengthGo        = hostDVbyteLength
	dataViewPrototypeGetByteOffsetGo        = hostDVbyteOffset
	mathF16roundGo                          = math1(func(f float64) float64 { return float16ToFloat64(float64ToFloat16(f)) })
	dateUTCGo                               = hostDateUTC
	objectGetOwnPropertyDescriptorGo        = hostGetOwnPropertyDescriptor
	reflectGetOwnPropertyDescriptorGo       = hostReflectGetOwnPropertyDescriptor
	objectIsExtensibleGo                    = hostObjectIsExtensible
	reflectIsExtensibleGo                   = hostReflectIsExtensible
	objectIsSealedGo                        = hostObjectIsSealed
	objectIsFrozenGo                        = hostObjectIsFrozen
	reflectGetPrototypeOfGo                 = hostReflectGetPrototypeOf
	objectPrototypeValueOfGo                = hostObjValueOf
	objectPrototypeIsPrototypeOfGo          = hostIsPrototypeOf
	objectPrototypePropertyIsEnumerableGo   = hostPropertyIsEnumerable
	objectPrototypeLookupGetterGo           = hostLookupGetter
	objectPrototypeLookupSetterGo           = hostLookupSetter
	errorIsErrorGo                          = hostErrorIsError
	functionPrototypeSetCallerGo            = hostThrowTypeError
	reflectHasGo                            = hostReflectHas
	reflectGetGo                            = hostReflectGet
	objectPrototypeGetProtoGo               = hostProtoGet
	functionPrototypeHasInstanceGo          = hostFunctionHasInstance
	objectPrototypeToStringGo               = hostObjToString
	errorPrototypeToStringGo                = hostErrorToString
	objectValuesGo                          = hostObjectValues
	objectEntriesGo                         = hostObjectEntries
	objectPreventExtensionsGo               = hostObjectPreventExtensions
	objectSealGo                            = hostObjectSeal
	objectFreezeGo                          = hostObjectFreeze
	objectGetOwnPropertyNamesGo             = hostGetOwnPropertyNames
	objectGetOwnPropertySymbolsGo           = hostGetOwnPropertySymbols
	reflectOwnKeysGo                        = hostReflectOwnKeys
	reflectPreventExtensionsGo              = hostReflectPreventExtensions
	symbolForGo                             = hostSymbolFor
	symbolKeyForGo                          = hostSymbolKeyFor
	functionPrototypeBindGo                 = hostFuncBind
	arrayGetSpeciesGo                       = hostReturnThis
	mapGetSpeciesGo                         = hostReturnThis
	setGetSpeciesGo                         = hostReturnThis
	promiseGetSpeciesGo                     = hostReturnThis
	regExpGetSpeciesGo                      = hostReturnThis
	arrayBufferGetSpeciesGo                 = hostReturnThis
	sharedArrayBufferGetSpeciesGo           = hostReturnThis
	typedArrayGetSpeciesGo                  = hostReturnThis
	iteratorPrototypeIteratorGo             = hostReturnThis
	arrayIteratorPrototypeIteratorGo        = hostReturnThis
	stringIteratorPrototypeIteratorGo       = hostReturnThis
	regExpStringIteratorPrototypeIteratorGo = hostReturnThis
	generatorPrototypeIteratorGo            = hostReturnThis
	asyncIteratorPrototypeAsyncIteratorGo   = hostReturnThis
	arrayIteratorPrototypeNextGo            = arrayIteratorNext
	arrayPrototypeValuesGo                  = hostArrayValues
	arrayPrototypeKeysGo                    = hostArrayKeys
	arrayPrototypeEntriesGo                 = hostArrayEntries
	typedArrayPrototypeValuesGo             = hostTAValues
	typedArrayPrototypeKeysGo               = hostTAKeys
	typedArrayPrototypeEntriesGo            = hostTAEntries
	mapIteratorPrototypeNextGo              = mapIteratorNext
	setIteratorPrototypeNextGo              = setIteratorNext
	stringPrototypeIteratorGo               = hostStringValues
	stringIteratorPrototypeNextGo           = stringIteratorNext
	typedArrayPrototypeGetToStringTagGo     = hostTAtoStringTag
	regExpPrototypeGetGlobalGo              = regExpFlagGetter(0)
	regExpPrototypeGetIgnoreCaseGo          = regExpFlagGetter(1)
	regExpPrototypeGetMultilineGo           = regExpFlagGetter(2)
	regExpPrototypeGetDotAllGo              = regExpFlagGetter(3)
	regExpPrototypeGetUnicodeGo             = regExpFlagGetter(4)
	regExpPrototypeGetStickyGo              = regExpFlagGetter(5)
	regExpPrototypeGetHasIndicesGo          = regExpFlagGetter(6)
	regExpPrototypeGetUnicodeSetsGo         = regExpFlagGetter(7)
	regExpPrototypeGetSourceGo              = hostRegExpSource
	atomicsPauseGo                          = hostAtomicsPause
	datePrototypeSetTimeGo                  = hostDateSetTime
	datePrototypeSetUTCMillisecondsGo       = dateSetter("Date.prototype.setUTCMilliseconds", false, 3)
	datePrototypeSetUTCSecondsGo            = dateSetter("Date.prototype.setUTCSeconds", false, 2)
	datePrototypeSetUTCMinutesGo            = dateSetter("Date.prototype.setUTCMinutes", false, 1)
	datePrototypeSetUTCHoursGo              = dateSetter("Date.prototype.setUTCHours", false, 0)
	datePrototypeSetUTCDateGo               = dateSetter("Date.prototype.setUTCDate", true, 2)
	datePrototypeSetUTCMonthGo              = dateSetter("Date.prototype.setUTCMonth", true, 1)
	datePrototypeSetUTCFullYearGo           = dateSetter("Date.prototype.setUTCFullYear", true, 0)
	datePrototypeToISOStringGo              = hostDateToISOString
	datePrototypeToUTCStringGo              = dateStringFn("toUTCString", func(_ *VM, t float64) string { return dateToUTCString(t) })
)

var (
	sharedArrayBufferPrototypeGetGrowableGo      = hostSABgrowable
	sharedArrayBufferPrototypeGetMaxByteLengthGo = hostSABmaxByteLength
	mapPrototypeGetOrInsertGo                    = hostMapGetOrInsert
	weakMapPrototypeGetOrInsertGo                = hostWeakMapGetOrInsert
	iteratorPrototypeGetConstructorGo            = hostIterConstructorGet
	iteratorPrototypeGetToStringTagGo            = hostIterToStringTagGet
	jSONIsRawJSONGo                              = hostJSONIsRawJSON
	mathRandomGo                                 = hostMathRandom
	regExpEscapeGo                               = hostRegExpEscape
	objectAssignGo                               = hostObjectAssign
	typedArrayPrototypeSortGo                    = hostTAsort
	typedArrayPrototypeToSortedGo                = hostTAtoSorted
	objectDefinePropertyGo                       = hostObjectDefineProperty
	reflectDefinePropertyGo                      = hostReflectDefineProperty
	objectPrototypeDefineGetterGo                = hostDefineGetter
	objectPrototypeDefineSetterGo                = hostDefineSetter
	objectCreateGo                               = hostObjectCreate
	objectDefinePropertiesGo                     = hostObjectDefineProperties
	objectGetOwnPropertyDescriptorsGo            = hostObjectGetOwnPropertyDescriptors
	arrayBufferPrototypeResizeGo                 = hostArrayBufferResize
	arrayBufferPrototypeTransferGo               = hostArrayBufferTransfer
	arrayBufferPrototypeTransferToFixedLengthGo  = hostArrayBufferTransferToFixedLength
	arrayBufferPrototypeTransferToImmutableGo    = hostArrayBufferTransferToImmutable
	arrayBufferPrototypeSliceToImmutableGo       = hostArrayBufferSliceToImmutable
	arrayBufferPrototypeSliceGo                  = hostArrayBufferSlice
)
