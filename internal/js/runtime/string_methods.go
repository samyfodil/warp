package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// String.prototype methods. Receivers are decoded to UTF-16 code units (or viewed as WTF-8 when all
// ASCII) so indices follow JS semantics.

// coerceThisString is RequireObjectCoercible(this) + ToString(this): the generic receiver handling
// shared by every String.prototype method EXCEPT toString/valueOf (which require an actual String via
// thisStringValue). null/undefined throw TypeError; any other value is coerced (which may run a user
// toString/valueOf/@@toPrimitive and throw). The conversion is inline but for the methods V8 writes in
// C++ (fullStringCoercion).
func (vm *VM) coerceThisString(this value.Value, method string) (string, error) {
	if this == value.Undefined || this == value.Null {
		return "", wrapTypeError(vm, "String.prototype."+method+" called on null or undefined")
	}
	if fullStringCoercion(method) {
		return vm.toStringErr(this)
	}
	return vm.toStringInline(this)
}

// stringUnits is coerceThisString decoded to UTF-16 code units.
func (vm *VM) stringUnits(this value.Value, method string) ([]uint16, error) {
	s, err := vm.coerceThisString(this, method)
	if err != nil {
		return nil, err
	}
	return wtf8.Decode(s), nil
}

// isHighSurrogate / isLowSurrogate classify a UTF-16 code unit.
func isHighSurrogate(u uint16) bool { return u >= 0xD800 && u <= 0xDBFF }
func isLowSurrogate(u uint16) bool  { return u >= 0xDC00 && u <= 0xDFFF }

// maxStringLength is warp's implementation-defined maximum String length (6.1.4): the largest number
// of UTF-16 code units a String value may hold (V8/node's 2^29-24). The limit is required:
//   - a string cell records its byte length in a u32 (mem.AllocStringN), so a longer string would
//     truncate its own header; and
//   - producers size a Go buffer from the REQUESTED length before any unit exists, so an unchecked
//     request ("a".padEnd(2**40)) is an uncatchable out-of-memory kill. Every engine reports a request
//     past the limit as a catchable RangeError.
const maxStringLength = value.MaxStringLength

// throwStringLength is the RangeError raised when a String operation is asked to build a result longer
// than maxStringLength. Named to match the message every engine uses, since programs match on it.
func (vm *VM) throwStringLength() error {
	return vm.throwRange("Invalid string length")
}

func clampIndex(i, n int) int {
	if i < 0 {
		return 0
	}
	if i > n {
		return n
	}
	return i
}

// strView is a string receiver (or search argument) viewed as UTF-16 code units without paying
// the whole-string []uint16 decode for the common case: an all-ASCII string stays as its WTF-8
// bytes (byte offset == unit index, and Go's optimized strings.Index applies), anything else
// decodes once. All indices are UTF-16 code units.
type strView struct {
	s     string   // the WTF-8 bytes (always set)
	units []uint16 // decoded units; nil iff s is all-ASCII
}

func viewStr(s string) strView {
	if wtf8.IsASCII(s) {
		return strView{s: s}
	}
	return strView{s: s, units: wtf8.Decode(s)}
}

func (v strView) len() int {
	if v.units == nil {
		return len(v.s)
	}
	return len(v.units)
}

func (v strView) at(i int) uint16 {
	if v.units == nil {
		return uint16(v.s[i])
	}
	return v.units[i]
}

// sub returns the units [lo,hi) re-encoded as WTF-8 (a plain byte slice for ASCII).
func (v strView) sub(lo, hi int) string {
	if v.units == nil {
		return v.s[lo:hi]
	}
	return wtf8.Encode(v.units[lo:hi])
}

// asUnits returns the decoded units, decoding on demand (the ASCII-hay × non-ASCII-needle case).
func (v strView) asUnits() []uint16 {
	if v.units == nil {
		return wtf8.Decode(v.s)
	}
	return v.units
}

// strIndexOf returns the first unit index >= from at which needle occurs in v, or -1. A non-ASCII v is
// searched unit by unit (indexOfUnits), which polls.
func (vm *VM) strIndexOf(v, needle strView, from int) (int, error) {
	if v.units != nil {
		return vm.indexOfUnits(v.units, needle.asUnits(), from)
	}
	if needle.units != nil {
		return -1, nil // a non-ASCII needle has a non-ASCII byte; it cannot occur in an ASCII haystack
	}
	if from < 0 {
		from = 0
	}
	if len(needle.s) == 0 {
		return min(from, len(v.s)), nil
	}
	if from > len(v.s) {
		return -1, nil
	}
	if i := strings.Index(v.s[from:], needle.s); i >= 0 {
		return from + i, nil
	}
	return -1, nil
}

// armStringFold arms a primitive-string receiver for the inline String.prototype fold rows: it
// flattens a rope and runs the lazy ASCII classification so value.StrAsciiYes is present from the
// second call onward. A cell is born StrAsciiUnknown and the native arm refuses on Unknown, so
// without this a fold that requires StrAsciiYes never fires.
//
// It does not reorder an observable step: for a primitive string RequireObjectCoercible and ToString
// are the identity, so doing this before the arguments are coerced cannot be observed. A non-string
// receiver is left alone because its ToString may run user code that must happen in spec order.
//
// A flatten failure (a full heap) is dropped: the caller's own read re-runs the flatten and reports it.
func armStringFold(vm *VM, this value.Value) {
	if !this.IsString() {
		return
	}
	if flat, err := vm.flattenStr(this.Ref()); err == nil {
		vm.stringAsciiState(flat)
	}
}

// coerceThisView is coerceThisString without the copy for a String receiver: the result aliases the
// arena. It stays valid for the rest of the host builtin -- no collection runs while hostCallDepth > 0
// (gc.go), and growing the arena never moves or frees memory a view points into (a reserved backing
// grows in place; a copied one stays alive through the view) -- and NO LONGER: it must not be kept
// past the call, stored in a cache or memo, or handed to anything that might. Outside a builtin it
// falls back to the copy.
func (vm *VM) coerceThisView(this value.Value, method string) (string, error) {
	if this.IsString() && vm.hostCallDepth > 0 {
		flat, err := vm.flattenStr(this.Ref())
		if err != nil {
			return "", err
		}
		return vm.mem.ViewString(flat), nil
	}
	return vm.coerceThisString(this, method)
}

// stringArgView is ToString(v) as a view under coerceThisView's contract, for an argument (no
// RequireObjectCoercible).
func (vm *VM) stringArgView(v value.Value) (string, error) {
	if v.IsString() && vm.hostCallDepth > 0 {
		flat, err := vm.flattenStr(v.Ref())
		if err != nil {
			return "", err
		}
		return vm.mem.ViewString(flat), nil
	}
	return vm.toStringErr(v)
}

// stringArgViewInline is stringArgView converting inline (arraytostring.go).
func (vm *VM) stringArgViewInline(v value.Value) (string, error) {
	if v.IsString() {
		return vm.stringArgView(v)
	}
	return vm.toStringInline(v)
}

// localeCompare is CompareStrings(Construct(%Collator%, « locales, options »), a, b).
func (vm *VM) localeCompare(a, b string, locales, options value.Value) (value.Value, error) {
	if !vm.collatorCtor.IsFunction() { // realm without Intl: code point order
		switch {
		case a < b:
			return value.Number(-1), nil
		case a > b:
			return value.Number(1), nil
		}
		return value.Number(0), nil
	}
	col, err := vm.construct(vm.collatorCtor, []value.Value{locales, options}, vm.collatorCtor)
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(float64(vm.colCompareStrings(col.Ref(), a, b))), nil
}

// splitArray is CreateArrayFromList of sv's substrings at the unit extents pieces[2k], pieces[2k+1].
func (vm *VM) splitArray(sv strView, pieces []int) (value.Value, error) {
	if sv.units == nil {
		return vm.reArrayOfPieces(sv.s, pieces)
	}
	vals := make([]value.Value, len(pieces)/2)
	for k := range vals {
		v, err := vm.AllocString(sv.sub(pieces[2*k], pieces[2*k+1]))
		if err != nil {
			return value.Undefined, err
		}
		vals[k] = v
	}
	return vm.reArrayOf(vals)
}

// requireGlobal is replaceAll's check of an object search value: a RegExp-like one (IsRegExp) must
// carry the "g" flag, read as the observable "flags" property (a getter), then RequireObjectCoercible.
func (vm *VM) requireGlobal(sv value.Value) error {
	isRE, err := vm.isRegExp(sv)
	if err != nil || !isRE {
		return err
	}
	flags, err := vm.getMember(sv.Ref(), "flags")
	if err != nil {
		return err
	}
	if flags == value.Undefined || flags == value.Null {
		return vm.throwType("replaceAll: RegExp flags is not object-coercible")
	}
	flagsStr, err := vm.toStringInline(flags)
	if err != nil {
		return err
	}
	if !strings.Contains(flagsStr, "g") {
		return vm.throwType("replaceAll must be called with a global RegExp")
	}
	return nil
}

// regExpFromArg builds a RegExp from a non-@@match/@@search/@@split argument: ToString it (undefined →
// "") and create a fresh RegExp with the given flags. Used by match/search/matchAll when the argument
// isn't already a regex-protocol object.
func (vm *VM) regExpFromArg(a value.Value, flags string) (value.Value, error) {
	source := ""
	if a != value.Undefined {
		s, err := vm.toStringInline(a)
		if err != nil {
			return value.Undefined, err
		}
		source = s
	}
	return vm.newRegExp(source, flags)
}

// invokeRegExpProtocol is Invoke(rx, @@sym, args) = Call(? GetV(rx, @@sym), rx, args) — the final step
// of String.prototype.match/matchAll/search after creating a fresh RegExp from the argument. It uses
// GetV (not GetMethod), so a missing / non-callable @@-method throws a TypeError per spec (e.g. a
// deleted RegExp.prototype[@@matchAll]).
func (vm *VM) invokeRegExpProtocol(rx value.Value, sym uint32, args []value.Value) (value.Value, error) {
	m, err := vm.readMember(rx, rx.Ref(), sym)
	if err != nil {
		return value.Undefined, err
	}
	return vm.Call(m, rx, args)
}

func hostStringMatch(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if this == value.Undefined || this == value.Null {
		return value.Undefined, vm.throwType("String.prototype.match called on null or undefined")
	}
	regexp := arg(args, 0)
	if regexp != value.Undefined && regexp != value.Null {
		if _, ok := vm.rePristine(regexp, 1<<reGuardMatch); ok { // GetMethod would return the intrinsic: call it
			return hostRegExpMatch(vm, regexp, []value.Value{this})
		}
		if m, err := vm.getMethod(regexp, vm.symMatch); err != nil {
			return value.Undefined, err
		} else if m != value.Undefined {
			return vm.call1(m, regexp, this)
		}
	}
	s, err := vm.coerceThisString(this, "match")
	if err != nil {
		return value.Undefined, err
	}
	rx, err := vm.regExpFromArg(regexp, "")
	if err != nil {
		return value.Undefined, err
	}
	sv, err := vm.AllocString(s)
	if err != nil {
		return value.Undefined, err
	}
	return vm.invokeRegExpProtocol(rx, vm.symMatch, []value.Value{sv}) // Invoke(rx, @@match, S)
}

func hostStringMatchAll(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if this == value.Undefined || this == value.Null {
		return value.Undefined, vm.throwType("String.prototype.matchAll called on null or undefined")
	}
	regexp := arg(args, 0)
	if regexp != value.Undefined && regexp != value.Null {
		// IsRegExp → the OBSERVABLE "flags" must contain "g": Get(flags) (a getter), RequireObjectCoercible,
		// ToString, then the "g" test — not the internal flag bit (a user may override the flags accessor).
		isRE, rerr := vm.isRegExp(regexp)
		if rerr != nil {
			return value.Undefined, rerr
		}
		if isRE {
			flags, ferr := vm.getMember(regexp.Ref(), "flags")
			if ferr != nil {
				return value.Undefined, ferr
			}
			if flags == value.Undefined || flags == value.Null {
				return value.Undefined, vm.throwType("String.prototype.matchAll: RegExp flags is not object-coercible")
			}
			flagsStr, serr := vm.toStringInline(flags)
			if serr != nil {
				return value.Undefined, serr
			}
			if !strings.Contains(flagsStr, "g") {
				return value.Undefined, vm.throwType("String.prototype.matchAll called with a non-global RegExp")
			}
		}
		if m, err := vm.getMethod(regexp, vm.symMatchAll); err != nil {
			return value.Undefined, err
		} else if m != value.Undefined {
			return vm.call1(m, regexp, this)
		}
	}
	s, err := vm.coerceThisString(this, "matchAll")
	if err != nil {
		return value.Undefined, err
	}
	rx, err := vm.regExpFromArg(regexp, "g")
	if err != nil {
		return value.Undefined, err
	}
	sv, err := vm.AllocString(s)
	if err != nil {
		return value.Undefined, err
	}
	return vm.invokeRegExpProtocol(rx, vm.symMatchAll, []value.Value{sv}) // Invoke(rx, @@matchAll, S)
}

func hostStringSearch(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if this == value.Undefined || this == value.Null {
		return value.Undefined, vm.throwType("String.prototype.search called on null or undefined")
	}
	regexp := arg(args, 0)
	if regexp != value.Undefined && regexp != value.Null {
		if m, err := vm.getMethod(regexp, vm.symSearch); err != nil {
			return value.Undefined, err
		} else if m != value.Undefined {
			return vm.call1(m, regexp, this)
		}
	}
	s, err := vm.coerceThisString(this, "search")
	if err != nil {
		return value.Undefined, err
	}
	rx, err := vm.regExpFromArg(regexp, "")
	if err != nil {
		return value.Undefined, err
	}
	sv, err := vm.AllocString(s)
	if err != nil {
		return value.Undefined, err
	}
	return vm.invokeRegExpProtocol(rx, vm.symSearch, []value.Value{sv}) // Invoke(rx, @@search, S)
}

// ── String statics ────────────────────────────────────────────────────────────────

// rejectRegExp is the TypeError a String search method raises for a RegExp search string (IsRegExp,
// which may run a Symbol.match getter).
func (vm *VM) rejectRegExp(method string, v value.Value) error {
	isRx, err := vm.isRegExp(v)
	if err != nil {
		return err
	}
	if isRx {
		return vm.throwType("String.prototype." + method + " argument must not be a RegExp")
	}
	return nil
}

// fullStringCoercion reports whether the core builtin method is one V8 writes in C++, whose string
// conversions run an Array's toString and join as calls; the rest convert inline (arraytostring.go).
func fullStringCoercion(method string) bool {
	switch method {
	case "lastIndexOf", "localeCompare", "normalize", "toUpperCase", "toLocaleUpperCase", "parseInt", "escape",
		"unescape", "encodeURI", "encodeURIComponent", "decodeURI", "decodeURIComponent", "raw":
		return true
	}
	return false
}
