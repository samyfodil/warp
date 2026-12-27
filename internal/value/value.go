// Package value defines the warp runtime value: an explicit (kind, payload) pair
// held as two 64-bit words.
//
//	word[0] : kind tag  (KindNumber, KindBool, KindString, …)
//	word[1] : payload   (a float64's bits, a heap ref, a boolean's 0/1, or a
//	                      compile-time Strings-pool index)
//
// The type is carried in word[0] rather than hidden in NaN-box bit patterns, so a
// boolean is literally 0/1 and every kind is distinguishable without bit tests —
// the register VM, the visa emulator, and the amd64 backend all read the same two
// fields. Value is `[2]uint64` (not a struct) on purpose: an array of uint64 is
// always exactly 16 bytes with word 0 at offset 0 and word 1 at offset 8 on every
// architecture (no alignment padding to depend on), so the register window, the
// constant pool, and native machine code address the fields identically and
// portably. Because Value is still comparable it remains usable directly as a map
// key (the compiler dedups its constant pool on it).
package value

import (
	"bytes"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode"

	"github.com/samyfodil/warp/internal/fdlibm"
)

// PlainCap is the direct capacity a plain object is born with when it is known to gain n
// properties: the smallest size class of 2, 4 and DirectProps entries that holds them, exactly n
// past DirectProps up to PlainExactMax, and DirectProps when nothing is known (0) or n is larger.
func PlainCap(n int) int {
	switch {
	case n <= 0 || n > PlainExactMax:
		return DirectProps
	case n <= 2:
		return 2
	case n <= 4:
		return 4
	}
	return max(n, DirectProps)
}

// PlainBodySize is the body size of a plain object cell of direct capacity cap.
func PlainBodySize(cap int) uint32 { return uint32(ObjEntriesOff + cap*PropEntrySize) }

// IsJSWhiteSpace reports whether r is ECMAScript WhiteSpace or LineTerminator — the set
// StringNumericLiteral, String.prototype.trim, parseInt and parseFloat all strip.
//
// It is NOT unicode.IsSpace, and the difference is two real characters in both directions:
// unicode.IsSpace omits U+FEFF (ZWNBSP, which IS WhiteSpace, so ToNumber of U+FEFF followed by "1" is 1) and
// includes U+0085 (NEL, which is NOT, so ToNumber of U+0085 followed by "1" is NaN).
func IsJSWhiteSpace(r rune) bool {
	switch r {
	case 0x0009, 0x000A, 0x000B, 0x000C, 0x000D, 0x0020, 0x00A0, 0xFEFF, 0x2028, 0x2029:
		return true
	}
	return r >= 0x1680 && unicode.Is(unicode.Zs, r)
}

// TrimJSSpace is strings.TrimSpace over IsJSWhiteSpace.
func TrimJSSpace(s string) string { return strings.TrimFunc(s, IsJSWhiteSpace) }

// Value is a JS value as a (kind, payload) pair. Always construct number values via
// Number so genuine NaNs are canonicalized to one bit pattern. It is a struct rather than a
// [2]uint64 because Go's register ABI passes an array of more than one element through the
// stack, arguments and results alike, and a two-field struct in two registers.
type Value struct{ Kind, Payload uint64 }

// FromPair is the Value of a (kind, payload) word pair as the arena stores it.
func FromPair(p [2]uint64) Value { return Value{p[0], p[1]} }

// Pair is v's (kind, payload) words as the arena stores them.
func (v Value) Pair() [2]uint64 { return [2]uint64{v.Kind, v.Payload} }

// Kind tags occupy word[0]. Append-only. KindNumber is 0 so a zeroed slot (a freshly
// cleared frame) reads as Number(+0), matching the original NaN-boxed behavior.
const (
	KindNumber    = iota // word[1] = float64 bits
	KindBool             // word[1] = 0 (false) or 1 (true)
	KindString           // word[1] = heap ref (mem offset of the string cell)
	KindUndefined        // word[1] = 0
	KindNull             // word[1] = 0
	// KindStringConst marks a compile-time string-literal placeholder (see
	// StringConst): word[1] is a Strings-pool index, not a live heap ref. The loader
	// resolves it to a KindString value once the program is in a Memory.
	KindStringConst
	// KindObject is a heap object: word[1] is a mem ref to an object cell (see the
	// object heap layout below). Objects compare by identity (same ref).
	KindObject
	// KindFunction is a callable: word[1] identifies the callable. Host (Go) builtins —
	// the only kind for now — store an index into the VM's host-function table; user
	// (JS) functions are added later. Compares by identity (same id).
	KindFunction
	// KindMissing is an INTERNAL sentinel, never a real JS value. A native/emulator
	// global-read scan returns it for an unbound name (word[1] = the name's heap-string
	// ref) instead of throwing — those tiers cannot express a throw inline — and the
	// runtime post-checks the result and raises the ReferenceError, so every tier agrees
	// with the register VM's direct throw. It must never flow into another operation or
	// be observed as a program value; only GetGlobal's not-found arm produces it and only
	// the sentinel post-check consumes it.
	KindMissing
	// KindSymbol is a unique primitive symbol: word[1] is a mem ref to a TagSymbol cell holding the
	// description. Identity is the ref (each Symbol() allocates a fresh cell), so two symbols are ===
	// iff the same ref. typeof is "symbol"; it has no string/number coercion (those throw).
	KindSymbol
	// KindBigInt is an arbitrary-precision integer: word[1] is a mem ref to a TagBigInt cell holding
	// the sign + magnitude bytes (big.Int.Bytes()). typeof is "bigint"; it compares by value. The Go
	// big.Int reconstructed for an operation is a transient compute helper — the digits live in mem.
	KindBigInt
	// KindBigIntConst marks a compile-time BigInt-literal placeholder (like StringConst): word[1] is
	// a BigInts-pool index. The loader resolves it to a live KindBigInt once the program is in a Memory.
	KindBigIntConst
	// KindBox is an INTERNAL value, never observable by JS: word[1] is a mem ref to a TagBox cell. A
	// captured local variable (one an inner function closes over) is held boxed in its register so the
	// closure can share it; every read/write in the body dereferences the box (OpGetBox/OpSetBox), so a
	// KindBox never flows into a normal operation. The GC traces the box and its contained value.
	KindBox
	// KindElemDesc is an INTERNAL value that only ever lives inside a dense array element slot
	// (a TagElements vector): word[1] is a mem ref to a TagElemDesc cell holding the element's
	// value + attribute flags. A slot is promoted to this form the moment an index gains non-default
	// attributes (Object.defineProperty(arr, i, …)); a plain slot holds the value inline. It never
	// flows out as a JS value — elemAt dereferences it. The GC traces the cell and its value.
	KindElemDesc
	// KindEnv is an INTERNAL value, never observable by JS: word[1] is a mem ref to a TagEnv cell
	// (an Environment Record — see the env heap layout below). It exists so a frame slot / function
	// cell field holding an env ref is GC-visible (a raw u32 would decode as a Number and be swept).
	// Used by the direct-eval environment-record subsystem; never flows into a normal operation.
	KindEnv
	// KindSmi is a SMALL-INTEGER fast-path representation of a JS number: word[1] holds an int32 value
	// sign-extended into the 64-bit word (uint64(int64(n))). It is SEMANTICALLY IDENTICAL to the
	// KindNumber float64 of the same value — Smi(1) and Number(1) denote the same JS number 1 — but
	// arithmetic on two Smis uses the integer ALU (add, ~1 cyc) instead of addsd (~4 cyc); every int32 is
	// exactly representable as a float64, so SmiToNumber is always lossless. It is currently a TRANSIENT,
	// register/frame-window-LOCAL representation confined to lowered (native/emulator) code: a live
	// KindSmi is canonicalized back to KindNumber (SmiToNumber / the lowering's OpI32ToF widen) at every
	// edge where it could become observable to code that does not yet special-case it (any heap store,
	// service call, or bytecode-tier deopt) — so no property, box, array slot, Map key, coercion, or ===
	// outside the Smi domain ever sees one. Heap residency (a KindSmi stored in an object/array) is not
	// supported. GC-inert: a numeric payload, never a
	// ref (markOne's ref-kind switch has no default, so a non-ref kind is a correct no-op).
	KindSmi
	// KindInt is Python's small int: word[1] holds an int64 in [model.MinSmall, model.MaxSmall].
	KindInt
	// KindFloat is Python's float: word[1] holds the f64 bits. Not KindNumber, because a zeroed slot
	// is an unbound local to Python.
	KindFloat
	// KindContext is an INTERNAL value, never observable by JS: word[1] is a mem ref to a TagContext
	// cell (a closure context, docs/72). A register holding one is a scope's context; only the
	// context ops read it. The GC traces the context, its parent chain and its slots.
	KindContext
)

// NewBox wraps a box-cell ref as the internal KindBox value stored in a captured local's register.
func NewBox(ref uint32) Value { return Value{KindBox, uint64(ref)} }

// NewEnv wraps a TagEnv cell ref as the internal KindEnv value (an Environment Record reference).
func NewEnv(ref uint32) Value { return Value{KindEnv, uint64(ref)} }

// IsEnv reports whether v is an internal Environment Record reference.
func (v Value) IsEnv() bool { return v.Kind == KindEnv }

// NewContext wraps a TagContext cell ref as the internal KindContext value a scope's context register
// holds.
func NewContext(ref uint32) Value { return Value{KindContext, uint64(ref)} }

// IsContext reports whether v is an internal closure context reference.
func (v Value) IsContext() bool { return v.Kind == KindContext }

// NewElemDesc wraps a TagElemDesc cell ref as the internal KindElemDesc value stored in a promoted
// array element slot. IsElemDesc reports whether a raw slot is promoted.
func NewElemDesc(ref uint32) Value { return Value{KindElemDesc, uint64(ref)} }

func (v Value) IsElemDesc() bool { return v.Kind == KindElemDesc }

// IsBox reports whether v is an internal captured-local box reference.
func (v Value) IsBox() bool { return v.Kind == KindBox }

// canonicalNaN is the single payload bit pattern stored for any NaN, so two NaNs
// always compare equal as Values (bit-for-bit, the oracle's currency) and never
// split the constant pool.
const canonicalNaN = 0x7ff8000000000000

// Singletons. Immutable in practice; they are var (not const) only because Go has no
// array constants.
var (
	Undefined = Value{KindUndefined, 0}
	Null      = Value{KindNull, 0}
	False     = Value{KindBool, 0}
	True      = Value{KindBool, 1}
)

// Type names returned by the JS `typeof` operator for the value kinds that exist.
// Single-sourced here so the register VM, the compiler (which interns them), and the
// lowering (which resolves `typeof x` to a constant name) cannot drift.
const (
	TypeNameNumber    = "number"
	TypeNameString    = "string"
	TypeNameBoolean   = "boolean"
	TypeNameUndefined = "undefined"
	TypeNameObject    = "object" // null and objects
	TypeNameFunction  = "function"
	TypeNameSymbol    = "symbol"
	TypeNameBigInt    = "bigint"
)

// TypeNames is the full set of typeof result strings, for a caller that must intern
// them all (the compiler, which does not know which a typeof will select).
func TypeNames() []string {
	return []string{TypeNameNumber, TypeNameString, TypeNameBoolean, TypeNameUndefined, TypeNameObject, TypeNameFunction, TypeNameSymbol, TypeNameBigInt}
}

// TypeofSlots sizes the kind→typeof-name table (TagTypeofTable): a power of two covering every
// kind above, so a lowered `typeof` masks its kind index (kind & (TypeofSlots-1)) and the table
// load is in-bounds by construction — no bounds check, the IC probe's argument.
const TypeofSlots = 16

// CharTableSlots sizes the single-character string cache (TagCharTable): one entry per ASCII code
// point (0..127). value.StrAsciiYes means "every byte < 0x80", so a byte read off an ASCII-flagged
// flat cell is always in [0, CharTableSlots) by construction — the lowered `s[i]` fast path
// (compile.lowerGetIndexString) needs no bounds mask on the table index, only on the string itself.
const CharTableSlots = 128

// EnumCacheSlots sizes the for-in enum cache (bytecode.Artifact.EnumCacheConst): a VM-wide pinned
// TagInlineCache-class cell of EnumCacheSlots u32 refs, each 0 or a key array a previous ENUMKEYS
// produced. A lowered for-in site owns slot (compile-time hash of its function and pc) mod this size;
// two sites that collide only evict each other, because the lowered arm re-proves the whole array
// against the object on every use. The cell is untraced; vm.markRoots marks each held array.
const EnumCacheSlots = 64

// KindBitUndetectable is the bit an undetectable object (ObjUndetectableAux) tests as in a kind-set mask
// (OpNullishTest, OpTypeofIs): KindElemDesc's, a kind no tested value has, whose typeof name is
// "undefined" (docs/81).
const KindBitUndetectable = KindElemDesc

// UndetectableMatters reports whether kind-set mask answers an undetectable object otherwise than an
// object or a function, so that a test of it reads the mark.
func UndetectableMatters(mask uint64) bool {
	u := mask >> KindBitUndetectable & 1
	return mask>>KindObject&1 != u || mask>>KindFunction&1 != u
}

// TypeofNameForKind maps a value kind (word[0]) to its JS typeof result — the single source of
// truth behind the lowered tiers' TagTypeofTable and, transitively, vm.typeOf (both intern the
// same names, so results are ref-identical across tiers). typeof is a function of the kind but for an
// undetectable object (ObjUndetectableAux), whose typeof is "undefined": null is "object", and a
// callable Proxy is already KindFunction at creation (proxy.go). INTERNAL kinds (Missing/Box/ElemDesc/Env and the
// load-time Const placeholders) never flow into a typeof operand; they map to "undefined"
// defensively so a masked table index still reads a sane entry.
func TypeofNameForKind(kind uint64) string {
	switch kind {
	case KindNumber, KindSmi:
		return TypeNameNumber
	case KindBool:
		return TypeNameBoolean
	case KindString:
		return TypeNameString
	case KindNull, KindObject:
		return TypeNameObject
	case KindFunction:
		return TypeNameFunction
	case KindSymbol:
		return TypeNameSymbol
	case KindBigInt:
		return TypeNameBigInt
	default: // KindUndefined + every internal/placeholder kind
		return TypeNameUndefined
	}
}

// TagString is the mem cell tag for a heap string (the cell-header GC tag, distinct
// from the value KindString above). The value layer owns the value kinds, so it (not
// mem, which is JS-agnostic) defines the cell tag; every path that allocates a string
// cell passes it, and the collector reads it to know a string holds no outgoing Refs.
// Non-zero so it never collides with mem.TagFree.
const TagString uint8 = 1

// String-cell Aux flag (mem.CellHeader.Aux, at cell offset 2): a LAZY tri-state cache of whether a flat
// string's WTF-8 bytes are all-ASCII — the case where a UTF-16 code unit at index i is exactly the byte
// at content[i], so `s.charCodeAt(i)` is one byte load. Born StrAsciiUnknown (0) at every cell birth
// (mem.alloc / the lowered inline string births zero the whole header), computed once on the first
// charCodeAt (hostStringCharCodeAt runs wtf8.IsASCII and writes Yes/No), and thereafter read by the
// inline `s.charCodeAt(i)` fold's guard: only StrAsciiYes takes the O(1) byte-load arm. The low 2 bits of
// Aux hold the state (StrAsciiMask). The write is a non-ref store (metadata, the collector never traces
// it) — no write barrier.
//
// AUX IS NAMESPACED BY TAG, and that is a CONTRACT, not a coincidence. mem hands out 16
// caller-defined bits per cell and the layer above owns their meaning; this layer partitions that
// meaning BY CELL TAG. StrAscii* describes a TagString cell and nothing else; ElemFmt* (see the
// elements layout) describes a TagElements cell and nothing else. Two different tags can therefore claim
// overlapping Aux bits without interference, because no cell has two tags. Anyone adding a third Aux
// user must state which tag it belongs to and must not read Aux without first proving that tag.
const (
	StrAsciiMask    uint16 = 3 // the 2 low Aux bits carrying the tri-state
	StrAsciiUnknown uint16 = 0 // not yet computed (the birth default)
	StrAsciiYes     uint16 = 1 // every byte < 0x80 → byte index == UTF-16 unit index
	StrAsciiNo      uint16 = 2 // has a byte >= 0x80 → needs WTF-8 decode for code units
	// StrCanonNumeric marks an interned property key that is a CanonicalNumericIndexString ("-0", or
	// a string ToString(ToNumber(s)) gives back): the keys a typed array answers itself, as V8's
	// string hash field records whether a key is an array index. Set when the key is interned.
	StrCanonNumeric uint16 = 1 << 2
	// StrInterned marks the one canonical ref of a name (heap.InternPropKey), V8's internalized
	// string: a key with it compares to an entry's name by ref.
	StrInterned uint16 = 1 << 3
	// StrSlot marks a frozen flat cell made with mem's StringSlot word, where Python keeps the str's
	// hash (0 until computed).
	StrSlot uint16 = 1 << 4
)

// Object heap cell tags. Like TagString these are the mem cell-header GC tags the value
// layer owns (mem stays JS-agnostic); the runtime's collector reads them to know each
// cell's outgoing refs. Non-zero, append-only, never colliding with TagFree/TagString.
const (
	TagObject       uint8 = 2  // an object cell: { count, flags, nextRef, protoRef, internalRef, DirectProps entries }
	TagPropExt      uint8 = 3  // a property extension cell: { nextRef, ExtProps entries }
	TagValueBox     uint8 = 4  // a value box: one tagged Value (a property's storage)
	TagFuncCell     uint8 = 5  // a function cell: { kind, target } (see function heap layout)
	TagElements     uint8 = 6  // an array's dense element vector (see array elements layout)
	TagHandlers     uint8 = 7  // the VM's try/catch handler stack (internal control state, no JS refs)
	TagPrimitive    uint8 = 8  // a boxed primitive's [[PrimitiveValue]]: one tagged Value (box-shaped)
	TagConsts       uint8 = 9  // the per-VM resolved constant pool: N tagged Values (string/obj/box refs)
	TagInternTable  uint8 = 10 // the property-name intern table: { count, cap, cap×stringRef }
	TagInlineCache  uint8 = 11 // the property-read inline cache: NumICSites u32 cached entry indices
	TagBound        uint8 = 12 // a bound function: { target, thisBox, argsElements } (Function.prototype.bind)
	TagAccessor     uint8 = 13 // an accessor property's { getter, setter } pair (two tagged Values)
	TagGenerator    uint8 = 14 // a generator's saved state: { state, pc, yieldDst, fnIdx, frameRef }
	TagFrame        uint8 = 15 // a generator's parked frame: a heap-resident register window (stack-frame shaped)
	TagSymbol       uint8 = 16 // a unique primitive symbol: { description } (a KindSymbol value's ref)
	TagPromise      uint8 = 17 // a Promise's internal slots: { state, reactionHead, reactionTail, result } (see promise layout)
	TagReaction     uint8 = 18 // a queued promise reaction / microtask job: { kind, source, next, derived, gen, onFulfill, onReject }
	TagBigInt       uint8 = 19 // an arbitrary-precision integer: { sign, len, magnitude bytes } (a KindBigInt value's ref)
	TagUpvals       uint8 = 20 // a closure's captured environment: a dense array of N value-box (TagBox) refs (u32 each)
	TagMapTable     uint8 = 21 // a Map's deterministic-hash-table internal cell (see Map/Set hash-table layout)
	TagSetTable     uint8 = 22 // a Set's deterministic-hash-table internal cell (same layout, key-only entries)
	TagWeakMapTable uint8 = 23 // a WeakMap's internal cell — same layout as TagMapTable; a distinct tag for the brand check
	TagWeakSetTable uint8 = 24 // a WeakSet's internal cell — same layout as TagSetTable; a distinct tag for the brand check
	TagElemDesc     uint8 = 25 // a promoted array element: { value, flags } — the dense-store analogue of a named property's value+attrs
	TagProxy        uint8 = 26 // a Proxy's internal slots: { target, handler } (handler 0 == revoked)
	TagDisposeStack uint8 = 27 // a (Async)DisposableStack's internal slots: { state, async, resources } (see DisposableStack layout)
	TagArrayBuffer  uint8 = 28 // an ArrayBuffer: { byteLength, flags, maxByteLength, inline bytes | off-arena handle } — a GC leaf (no outgoing refs)
	TagTypedArray   uint8 = 29 // a TypedArray view's slots: { byteOffset, length, bufferObjRef, elemKind } (see TypedArray layout)
	TagDataView     uint8 = 30 // a DataView's slots: { byteOffset, byteLength, bufferObjRef } (see DataView layout)
	TagDate         uint8 = 31 // a Date's [[DateValue]]: one raw float64 (ms since epoch, NaN = invalid); a GC leaf
	TagRegExp       uint8 = 32 // a RegExp's slots: { sourceRef, flagBits } — the compiled program is cached Go-side
	TagWrappedFunc  uint8 = 33 // a ShadowRealm wrapped function: { target, homeGlobal, targetGlobal } (cross-realm callable boundary)
	TagConsString   uint8 = 34 // a lazy string concatenation node: { totalLen, leftRef, rightRef } — flattened on first byte read

	// Temporal types (proposal). Each is an exotic OBJECT (proto = %Temporal.<Type>.prototype%) whose
	// ObjInternalOff points to one of these cells. Time-zone is a spec *ID string* (a traced ref), but the
	// calendar is stored as an int32 ENUM (Cal* below), never a string ref: a calendar-carrying cell keeps
	// exactly the outgoing refs it had before the non-ISO calendars landed, so every Plain* / Duration /
	// Instant cell is still a GC LEAF like TagDate and ZonedDateTime's tz-id ref is still the only Temporal
	// trace case. CalISO8601 == 0, so a zero-initialised cell is an ISO-calendar cell. See the layout block
	// below for field offsets.
	TagTemporalDuration      uint8 = 35 // { years..nanoseconds } as 10 raw float64 (ℝ fields); leaf
	TagTemporalTime          uint8 = 36 // PlainTime { hour, minute, second, ms, us, ns } as 6 int32; leaf (no calendar)
	TagTemporalDate          uint8 = 37 // PlainDate { isoYear int32, isoMonth, isoDay, calID int32 }; leaf
	TagTemporalDateTime      uint8 = 38 // PlainDateTime { isoYear, isoMonth, isoDay, hour..ns, calID } = 10 int32; leaf
	TagTemporalYearMonth     uint8 = 39 // PlainYearMonth { isoYear, isoMonth, refISODay, calID int32 }; leaf
	TagTemporalMonthDay      uint8 = 40 // PlainMonthDay { isoMonth, isoDay, refISOYear, calID int32 }; leaf
	TagTemporalInstant       uint8 = 41 // Instant { epochNs as i128: hi int64, lo uint64 }; leaf (no calendar)
	TagTemporalZonedDateTime uint8 = 42 // ZonedDateTime { epochNs i128, tzIdRef stringRef, calID int32 }; tzId is a traced ref
	TagEnv                   uint8 = 43 // an Environment Record: { parent, shape, obj, dict, kind, nSlots, slots[] } (see env layout)
	TagArguments             uint8 = 44 // an Arguments object's brand + [[ParameterMap]]: { mapCount, paramBox[mapCount] } (see Arguments layout)
	TagArrayDict             uint8 = 45 // an array's sparse dictionary element store (open-addressing hash; see AD*/TagArrayDict layout)
	TagPropHash              uint8 = 46 // an object's property-name→entry hash index (open-addressing; see PH*/TagPropHash layout)
	TagInternHash            uint8 = 47 // the intern table's content-hash→ref index (open-addressing; see IH*/TagInternHash layout)
	TagNativeFnTable         uint8 = 48 // the per-load native fn table (mem.FnTab* entries, raw code addresses); pinned GC leaf
	TagTypeofTable           uint8 = 49 // kind→typeof-name string refs: TypeofSlots u32 entries (see TypeofNameForKind); pinned, refs are pinned interned strings so the collector skips it
	TagGlobalCache           uint8 = 50 // per-module free-global box cache: {liveGen u32, forward ref u32} + numConsts×{boxRef u32, genSeen u32} (see GCache* below); pinned, untraced (a stale boxRef is guard-dead before its box or accessor cell can be freed)
	TagFnMeta                uint8 = 51 // per-module function-meta table: 6 fixed key refs + numFuncs×u32 interned .name refs (see FnMeta* below); pinned, untraced (every ref is a pinned interned string)
	TagExitStack             uint8 = 52 // the parked-exit registry: {top u32, cap u32} + LIFO entries word0=frame|funcIdx<<32 (frame 0xFFFFFFFF = emulator), word1=siteIdx|nVals<<32, + nVals {kind,payload} carried values (emulator entries); pinned, GC reads it at C3's precise walk
	TagSiteProfile           uint8 = 53 // PGO-lite call-site profile (2-way polymorphic): NumCallSites × 12 B = {c1 u32, c2 u32, flags u32}, each cN = observed callee idx+1 (0 = empty), flags bit0 = megamorphic (≥3 distinct callees seen → no bet); pinned, untraced (holds func indices, never refs)
	TagHotCount              uint8 = 54 // PGO-lite per-function hotness counter: NumFuncs × u32, incremented by the codegen prologue on every native entry; gates the relower to genuinely hot callees; pinned, untraced (holds call counts, never refs)
	TagPollCounter           uint8 = 55 // mid-hot-loop OSR: NumFuncs × u32, decremented by the codegen back-edge poll on every inner call-loop iteration; a slot reaching 0 traps to pgoPoll for an on-stack relower+OSR; pinned, untraced (holds a countdown, never refs)
	TagMathMethods           uint8 = 56 // the %Math% intrinsic unary-method ref table (Artifact.IntrinsicMathTableConst): MathTableSlots u32 method refs indexed by method id (see MathTable* below); pinned, untraced (the refs are immortal builtins kept alive by the Math global itself)
	TagPredMethods           uint8 = 57 // the intrinsic predicate-method ref table (Artifact.IntrinsicPredTableConst): PredTableSlots u32 method refs (isArray=0, isInteger=1; see PredTable* below); pinned, untraced (the refs are immortal builtins kept alive by the Array/Number globals themselves)
	TagPushMethods           uint8 = 58 // the intrinsic array-push + string-charCodeAt fold ref table (Artifact.IntrinsicPushTableConst): PushTableSlots u32 refs (push fn=0, Array.prototype=1, Object.prototype=2, charCodeAt=3; see PushTable* below); pinned, untraced (the refs are immortal builtins kept alive by the Array/Object/String globals themselves)
	TagForOfMethods          uint8 = 59 // the intrinsic for-of ref table (Artifact.IntrinsicForOfTableConst): ForOfTableSlots u32 words — the dense-STEP fast path's identities (%ArrayIteratorPrototype%.next=0, the 3 unforgeable private key string refs newArrayIterator installs in fixed construction order=1..3) plus the ENTRY guard's probe block (4..12; see ForOfTable* below); pinned, untraced (the refs are immortal builtins/interned strings kept alive by the array-iterator prototype and the intern table themselves, and the two probe words are entry ADDRESSES inside those immortal objects, never traced or relocated)
	TagRealmProtos           uint8 = 60 // the CURRENT realm's primitive wrapper-prototype mirror (Artifact.RealmProtoTableConst): RealmProtoSlots u32 object refs indexed BY VALUE KIND (see RealmProtoSlot* below); pinned, untraced (every slot verbatim-mirrors a VM field that markRoots already enumerates -- numberProto/stringProto/boolProto/symbolProto/bigintProto -- and publishRealmHeader rewrites the whole table on every realm switch, so it can never hold a ref from a DEAD realm)
	TagFoldMethods           uint8 = 61 // the BUILTIN FOLD TABLE's shared intrinsic-ref table (Artifact.IntrinsicFoldTableConst): bytecode.FoldTableSlots() u32 refs, one block per fold row at bytecode.FoldRefSlot(id, i) (see internal/bytecode/builtinfold.go); pinned, untraced (every ref is an immortal builtin kept alive by its own global, exactly as TagMathMethods/TagPushMethods are)
	TagMethodGuards          uint8 = 62 // the METHOD-GUARD REGISTRY's shared table (Artifact.MethodGuardTableConst): bytecode.MethodGuardTableSlots() u32 words, four per row at bytecode.MethodGuardSlot(id, i) — {holder object ref, the holder's own entry for the method as cellRef+entryOff, the method's interned key ref, the intrinsic function ref}. Pinned, untraced: the holder and the method are immortal builtins kept alive by their own globals (exactly as TagMathMethods/TagPushMethods are) and the probe word is an entry ADDRESS inside one of them, never traced or relocated — the same discipline TagForOfMethods's two probe words already use.
	TagCharTable             uint8 = 63 // the single-character string cache (Artifact.CharTableConst): CharTableSlots u32 refs, one per ASCII code point, each an interned one-character string built by internPropKey at buildConsts (mirrors TagTypeofTable exactly, and unlike TagFoldMethods/TagPushMethods needs no InstallBuiltins step — every entry exists before any script runs); pinned, untraced (every ref is itself pinned by internPropKey, so the collector skips both the table and its entries)
	TagFinRegistry           uint8 = 64 // a FinalizationRegistry's internal slots: { cleanup callback, weak-list next, records{target, held, token} } (see FinalizationRegistry layout); target and token are WEAK (not traced), held and the callback are
	TagTierBudget            uint8 = 65 // the per-VM tier-up budget: one int32 per flat function id, spent by bytecode calls and back-edges until the function lowers; pinned, untraced (holds counters, never refs)
	TagShape                 uint8 = 66 // a hidden class (docs/45): one edge of a transition tree, which proves an object's keys, their order and attributes, and its prototype (see shape layout); traced
	TagShapeTrans            uint8 = 67 // a shape's outgoing transitions past the first: an open-addressed table keyed by (key, attributes) (see shape layout); traced
	TagShapeLookup           uint8 = 68 // a shape's key→entry table (ShapeLookupOff), built lazily; a leaf: its keys are its tree's edges'
	TagShapeIC               uint8 = 70 // shape-keyed inline cache ways (ShapeICWaySize each); untraced, its refs weak (heap.Tracer.ClearDeadShapes)
	TagLiteralShapes         uint8 = 72 // reserved (docs/45): an object-literal site's precomputed shapes
	TagStack                 uint8 = 74 // a thread's frame stack (mem.CellStack): frames pushed and popped LIFO in the body; a leaf, its owner marks the frames it knows are live (docs/56 §7.46)
	TagProbeTable            uint8 = 73 // an open-addressed hash set (see probe-table layout): CPython's set table, iterated in slot order; traced (66-72 are taken by the shape tags)
	TagContext               uint8 = 75 // a closure context: { parent, nSlots, nSlots tagged Values } (see context layout); traced
	TagReLitTable            uint8 = 76 // the VM's regexp literals by their pattern and flags constants (see regexp-literal table layout); pinned, untraced (every ref in it is pinned)
	TagReScan                uint8 = 77 // a regexp matcher's byte-scan program (see RegExp byte-scan program layout); pinned, a leaf
)

// NamedOrdinaryCells has bit t set for each internal-cell tag t whose object is ordinary for a named
// key: the cell holds internal slots only, so the object's own named properties are its entries, as a
// plain object's are (a RegExp's own lastIndex among them). An array's elements (its own "length"), a
// boxed string, a typed array (its canonical numeric keys), an arguments object, a proxy and every
// function cell own keys their cells answer for, and stay out.
const NamedOrdinaryCells uint64 = 1<<TagRegExp | 1<<TagGenerator | 1<<TagPromise | 1<<TagMapTable | 1<<TagSetTable |
	1<<TagWeakMapTable | 1<<TagWeakSetTable | 1<<TagDisposeStack | 1<<TagArrayBuffer | 1<<TagDataView |
	1<<TagDate | 1<<TagTemporalDuration | 1<<TagTemporalTime | 1<<TagTemporalDate | 1<<TagTemporalDateTime |
	1<<TagTemporalYearMonth | 1<<TagTemporalMonthDay | 1<<TagTemporalInstant | 1<<TagTemporalZonedDateTime

// PlainKeyOrdinaryCells adds to NamedOrdinaryCells the cells whose objects answer only index keys and
// "length" themselves: an array's elements, dense or a dictionary, a primitive wrapper and an
// arguments object. For a key that is neither (not empty, not led by a digit, not "length") they are
// ordinary too. A typed array is not: it answers every canonical numeric string, NaN and -1 among them.
const PlainKeyOrdinaryCells = NamedOrdinaryCells | 1<<TagElements | 1<<TagArrayDict | 1<<TagPrimitive | 1<<TagArguments

// NamedOrdinary reports whether an object whose internal cell has tag looks up a named key as a plain
// object does (NamedOrdinaryCells).
func NamedOrdinary(tag uint8) bool { return tag < 64 && NamedOrdinaryCells&(1<<tag) != 0 }

// ── regexp-literal table layout (TagReLitTable) ───────────────────────────────────
// The regexp literals whose shared cell a VM has made (reLitLookup), open-addressed by
// ReLitHash(pattern, flags) with linear probing: a header, then mask+1 slots of the literal's pattern
// and flags constants (pinned strings) and its TagRegExp cell. A slot whose pattern is 0 is free; the
// table is at most half full, and slots are never changed once written. A larger table replaces a full
// one, which stays (pinned) as it was: a realm's cell that still names it finds what it holds.
const (
	ReLitMaskOff      = 0 // u32: slot count minus one (a power of two minus one)
	ReLitCountOff     = 4 // u32: slots in use
	ReLitLastIndexOff = 8 // u32: the interned "lastIndex", a literal's object's own first key
	ReLitSlotsOff     = 16
	ReLitSlotSize     = 12 // pattern u32 | flags u32 | cell u32
	ReLitCellOff      = 8
	ReLitHashMul      = 0x9E3779B1 // ReLitHash's multiplier
)

// ReLitHash is the probe start of a literal of pattern and flags constants src and flags.
func ReLitHash(src, flags uint32) uint32 {
	h := src*ReLitHashMul ^ flags
	return h ^ h>>15
}

// ── probe-table layout (TagProbeTable) ────────────────────────────────────────────
// An open-addressed hash set, CPython's setobject table: a header, then mask+1 entries of a stored
// 64-bit hash and a key. A key of KindMissing marks a free entry: never used when its hash is 0, a
// deleted one (a dummy, which probing passes over) when its hash is PTDummyHash. Iteration order is
// slot order, which is what a Python set's printed order is. The owner (an object whose internal
// cell this is) is repointed at a larger table on resize.
const (
	PTUsedOff    = 0  // u32: live keys
	PTFillOff    = 4  // u32: live keys plus dummies
	PTMaskOff    = 8  // u32: entry count minus one (a power of two minus one)
	PTFingerOff  = 12 // u32: where the next pop() starts its search
	PTEntriesOff = 16
	PTEntrySize  = 24 // hash u64 | key Value
	PTKeyOff     = 8

	PTDummyHash = ^uint64(0)

	// PTMinSize is the entries of a new set's table, PTMaxNew the most keys it takes with no
	// resize (py/runtime setAddEntry resizes past 3/5 full): a new set machine code makes holds so
	// many at most.
	PTMinSize = 8
	PTMaxNew  = 4
)

// TagMathMethods cell body — the %Math% intrinsic method ref table, published at
// Artifact.IntrinsicMathTableConst and populated by installMath. Seven u32 function refs indexed by
// method id (5 unary floor/ceil/trunc/abs/sqrt + the 2-arg max/min), read by the lowered `Math.<m>(…)`
// folds (OpMath<M>) as a ref-compare against the resolved method. A zero slot (module 0 before
// installMath) never matches a real ref → the safe real-call path.
const (
	MathFloorID = 0
	MathCeilID  = 1
	MathTruncID = 2
	MathAbsID   = 3
	MathSqrtID  = 4
	MathRoundID = 7 // appended after max/min: the ids below 5 are OpMathFloor..OpMathSqrt's opcode order
	MathMaxID   = 5 // 2-arg: Math.max(a,b)
	MathMinID   = 6 // 2-arg: Math.min(a,b)

	MathTableSlots    = 8
	MathTableBodySize = MathTableSlots * 4 // 8 × u32 method refs (5 unary + max/min + round)
)

// TagPredMethods cell body — the intrinsic predicate-method ref table, published at
// Artifact.IntrinsicPredTableConst and populated by InstallBuiltins. Two u32 function refs indexed by
// predicate id, read by the lowered `Array.isArray(x)` / `Number.isInteger(x)` folds (OpIsArray /
// OpIsInteger) as a ref-compare against the resolved method. A zero slot (module 0 before InstallBuiltins)
// never matches a real ref → the safe real-call path.
const (
	PredIsArrayID   = 0
	PredIsIntegerID = 1
	PredIsFiniteID  = 2
	PredIsNaNID     = 3

	PredTableSlots    = 4
	PredTableBodySize = PredTableSlots * 4 // u32 method refs
)

// TagPushMethods cell body — the intrinsic array-push fold ref table, published at
// Artifact.IntrinsicPushTableConst and populated by InstallBuiltins. Three immutable u32 refs the
// lowered `arr.push(x)` fold ref-compares against: slot 0 = %Array.prototype.push% (the guarded fn
// identity), slot 1 = %Array.prototype% (the receiver's expected [[Prototype]]), slot 2 =
// %Object.prototype% (Array.prototype's [[Prototype]] — its ObjHasIndexedEntry bit is the fold's
// inherited-index protector), slot 3 = %String.prototype.charCodeAt% (the `s.charCodeAt(i)` fold's
// guarded fn identity — an unrelated intrinsic sharing this one pinned table cell rather than minting a
// second), slot 4 = %Function.prototype.apply% (OpIntrinsicIs, the `f.apply(t, arr)` fold's guard, the
// same kind of tenant). A zero slot (module 0 before InstallBuiltins) never matches → the safe real-call
// path.
const (
	PushMethodID       = 0 // %Array.prototype.push%
	PushArrayProtoID   = 1 // %Array.prototype%
	PushObjectProtoID  = 2 // %Object.prototype%
	CharCodeAtMethodID = 3 // %String.prototype.charCodeAt% — shares this intrinsic ref table (fold guard 1)
	ApplyMethodID      = 4 // %Function.prototype.apply% — likewise (OpIntrinsicIs)
	ArrayCtorID        = 5 // %Array% — likewise (OpIntrinsicIs: the scalar-replaced `new Array(n)` guard)

	PushTableSlots    = 6
	PushTableBodySize = PushTableSlots * 4 // 6 × u32 refs (push fn, Array.prototype, Object.prototype, charCodeAt, apply, Array)
)

// TagForOfMethods cell body — the intrinsic for-of ref table, published at
// Artifact.IntrinsicForOfTableConst and populated by InstallBuiltins. Slots 0-3 are the immutable
// u32 refs the lowered for-of dense-iterator fast step
// ref-compares/probes against: slot 0 = %ArrayIteratorPrototype%.next (the cached-next identity
// guard, shared with arrayIterNextFast), slots 1-3 = the interned refs of the three unforgeable
// private key strings newArrayIterator installs, in its FIXED construction order (array, index,
// kind) — the fast step's fixed-offset entry probe compares an array iterator's first three direct
// entries' name refs against these, at ObjEntriesOff+{0,1,2}*PropEntrySize, DirectProps(8) safely
// clear of the extension-chain spill point for 3 entries. A zero slot (module 0 before
// InstallBuiltins) never matches a real ref → the safe SvcIterNextCached fallback always runs.
const (
	ForOfNextFnID   = 0 // %ArrayIteratorPrototype%.next
	ForOfArrayKeyID = 1 // the "\x00ArrayIterator.array" private key's interned ref
	ForOfIndexKeyID = 2 // the "\x00ArrayIterator.index" private key's interned ref
	ForOfKindKeyID  = 3 // the "\x00ArrayIterator.kind" private key's interned ref

	// ── the for-of ENTRY guard's inline probe block (slots 4..12) ──────────────────────────────
	// lowerForOfFastGuard reproduces vm.forOfArrayFastEligible's predicate INLINE (a host-call exit
	// per loop entry costs far more), and these slots are everything it compares against.
	//
	// ALL-OR-NOTHING: installForOfGuardTable writes this whole block, or writes it all zero.
	// The inline chain therefore proves the WHOLE block live by testing ONE slot
	// (ForOfAPIterProbeID != 0) before it dereferences any other — see lower_iterator.go.
	ForOfArrayProtoID     = 4  // %Array.prototype% (the receiver's required [[Prototype]])
	ForOfArrayIterProtoID = 5  // %ArrayIteratorPrototype% (the ObjIterReturnDefined latch + chain root)
	ForOfIteratorProtoID  = 6  // %Iterator.prototype% (%ArrayIteratorPrototype%'s [[Prototype]])
	ForOfObjectProtoID    = 7  // %Object.prototype% (%Iterator.prototype%'s [[Prototype]])
	ForOfValuesFnID       = 8  // %Array.prototype.values% — what %Array.prototype%[@@iterator] must still be
	ForOfSymIterKeyID     = 9  // the @@iterator symbol cell ref (the probed entry's expected name)
	ForOfNextKeyID        = 10 // the interned "next" ref (the probed entry's expected name)
	// The two ENTRY PROBES. Each is `cellRef + entryOff` — the recorded property entry's address
	// FOLDED into one word, so the inline chain reads name/flags/value at CONSTANT displacements
	// (CellHeaderSize+PropNameOff/…) off it with no index arithmetic and no interior-pointer
	// register. Recorded once by installForOfGuardTable from vm.ownEntry; a delete/redefine/
	// compaction that moves or invalidates the entry is caught by the chain's name+flags+value
	// recheck (the entry-storage invariant is that a slot is a LIVE entry, a tombstone, or ZEROED —
	// never stale bytes: see vm.compactEntries and vm.deleteProp), which then misses to the service.
	ForOfAPIterProbeID   = 11 // &%Array.prototype%[@@iterator]'s entry
	ForOfIterNextProbeID = 12 // &%ArrayIteratorPrototype%.next's entry

	// ── OpArrayMethodGuard's inline probe (slots 13..): per bytecode.ArrayMethod* id, ArrayMethodFields
	// words at ArrayMethodSlot(id, field) -- the recorded %Array.prototype% entry's address (folded
	// like the probes above), the method's interned key ref, and the intrinsic function ref. Written by
	// installArrayMethodTable, a method's words all or none (a zero probe word means unarmed).
	arrayMethodSlot0      = 13
	ArrayMethodFields     = 3
	ArrayMethodProbe      = 0
	ArrayMethodKey        = 1
	ArrayMethodFn         = 2
	ArrayMethodTableCount = 8 // == bytecode.NumArrayMethods (TestArrayMethodTableMatchesOps)

	// ── OpForOfMapGuard's inline block: the Map for-of entry guard's four intrinsic refs, RECORDED ONCE
	// for the first realm installed (installForOfGuardTable) and written all-or-nothing, so the chain
	// proves the block live by testing ONE word (ForOfMapProtoID != 0) before dereferencing another.
	// The Map protocol's two sticky latches are mirrored on ForOfMapIterProtoID's ObjFlags word, the
	// same two bits (ObjForOfProtoPatched, ObjIterReturnDefined) the array guard reads on
	// %ArrayIteratorPrototype%.
	forOfMapSlot0         = arrayMethodSlot0 + ArrayMethodTableCount*ArrayMethodFields
	ForOfMapProtoID       = forOfMapSlot0 + 0 // %Map.prototype% (the receiver's required [[Prototype]])
	ForOfMapIterProtoID   = forOfMapSlot0 + 1 // %MapIteratorPrototype% (the latch mirror + chain root)
	ForOfMapIterUpID      = forOfMapSlot0 + 2 // %Iterator.prototype% (%MapIteratorPrototype%'s [[Prototype]])
	ForOfMapObjectProtoID = forOfMapSlot0 + 3 // %Object.prototype% (%Iterator.prototype%'s [[Prototype]])

	// ── the built-in iterator step's block (the baseline's ITERNEXT kernel): the realm's
	// %MapIteratorPrototype%.next and %SetIteratorPrototype%.next, each brand's three slot keys in
	// construction order (target, index, kind) and the %Array.prototype% an entries step's pair takes.
	// Written all or none (installIterStepBlock).
	forOfIterSlot0        = forOfMapSlot0 + 4
	ForOfMapIterNextID    = forOfIterSlot0 + 0
	ForOfSetIterNextID    = forOfIterSlot0 + 1
	ForOfMapIterKeysID    = forOfIterSlot0 + 2
	ForOfSetIterKeysID    = forOfIterSlot0 + 5
	ForOfIterArrayProtoID = forOfIterSlot0 + 8

	// ── the Set protocol's block (installForOfSetBlock), written all or none: the receiver's required
	// [[Prototype]], and %SetIteratorPrototype%, whose ObjForOfProtoPatched mirrors the latch on
	// %Set.prototype%[@@iterator] and %SetIteratorPrototype%.next (markForOfSetProtoPatched).
	forOfSetSlot0       = forOfIterSlot0 + 9
	ForOfSetProtoID     = forOfSetSlot0 + 0 // %Set.prototype%
	ForOfSetIterProtoID = forOfSetSlot0 + 1 // %SetIteratorPrototype%

	// %GeneratorPrototype%.next, the next whose step the ITERNEXT kernel makes a resume of the
	// generator in machine code (jitcore's handGenResume); pinned (installIterStepBlock).
	ForOfGenNextID = forOfSetSlot0 + 2

	ForOfTableSlots    = forOfSetSlot0 + 3
	ForOfTableBodySize = ForOfTableSlots * 4 // × u32 refs
)

// ArrayMethodSlot is the for-of table slot of method id's field (ArrayMethodProbe / Key / Fn).
func ArrayMethodSlot(id, field int) int { return arrayMethodSlot0 + id*ArrayMethodFields + field }

// ── realm wrapper-prototype mirror (TagRealmProtos) ──────────────────────────────────────────────
// The CURRENT realm's primitive wrapper prototypes, indexed BY VALUE KIND so the lowered
// primitive-holder IC (lowerGetProp's P arm) resolves `"abc".m` / `(5).m` / `true.m` to the holder
// with ONE mask and ONE load instead of a kind branch:
//
//	slot = kind & (RealmProtoSlots-1)   →   u32 object ref, or 0 for every kind with no wrapper
//
// This is the TagTypeofTable idiom (TypeofNameForKind above), and it borrows its in-bounds
// argument: the table is a power of two at least as wide as the kind space, so a masked index is
// in-bounds BY CONSTRUCTION with no bounds check. That argument holds only while the LAST kind is
// KindSmi — RealmProtoSlots == KindSmi+1 — because a 17th kind would wrap to slot 0 and read
// %Number.prototype% for an unrelated kind. The guard below breaks the build if one is ever added;
// widening both this table and TypeofSlots to 32 is the fix, never a silent alias.
//
// Slots KindNumber/KindSmi hold %Number.prototype% (value.IsNumber covers both representations),
// KindBool %Boolean.prototype%, KindString %String.prototype%, KindSymbol %Symbol.prototype%,
// KindBigInt %BigInt.prototype%. Every other slot — object/function/nullish/internal kinds — is 0,
// which the lowered probe reads as "no inline holder", so it takes the service (which throws the
// nullish TypeError for undefined/null). Written by vm.publishRealmProtos, which runs at every
// loadRealm (via publishRealmHeader) and once at the end of InstallBuiltins.
const (
	RealmProtoSlots    = TypeofSlots // power of two ≥ the kind space; see the masking argument above
	RealmProtoBodySize = RealmProtoSlots * 4
)

// The arguments object birth's words past the kind-indexed slots (the call kernel's, for a callee
// whose native table entry carries both FnTabFlagArgc and FnTabFlagRest): the realm's
// %Array.prototype.values% and %ThrowTypeError%, the interned "callee" and @@iterator, and the
// interned keys of the first RealmArgsIndexKeys indexes. Written all or none (publishRealmProtos),
// %ThrowTypeError% apart, which a realm may lack.
const (
	RealmArgsValuesSlot  = RealmProtoSlots + 0
	RealmArgsThrowerSlot = RealmProtoSlots + 1
	RealmArgsCalleeSlot  = RealmProtoSlots + 2
	RealmArgsIterSlot    = RealmProtoSlots + 3
	RealmArgsIndexSlot   = RealmProtoSlots + 4
	RealmArgsIndexKeys   = DirectProps - 3
)

// The typed array allocation's words past those (a jitcore builtin's new ArrayBuffer and typed
// array): %ArrayBuffer.prototype%, each kind's prototype and then constructor by its TA* kind,
// %TypedArray%, and RealmTASpeciesSlot, nonzero while the realm's species protector stands, so that
// TypedArraySpeciesCreate of a typed array whose prototype is its kind's, with no own properties, and
// whose kind's constructor's prototype is %TypedArray%, runs no code and makes one of that kind.
// publishRealmProtos writes all but the last, which the protector's arming and tripping write in the
// realm's own cell. RealmABSpeciesSlot is the same for ArrayBuffer's slice: nonzero while an ArrayBuffer
// with no own properties over %ArrayBuffer.prototype% has %ArrayBuffer% for species constructor.
// RealmIterProtoSlot starts the realm's iterator words, by IterProto*: the
// prototypes of the iterators a jitcore builtin makes, then %Iterator%. A regexp literal's birth reads
// the realm's %RegExp.prototype% at RealmReProtoSlot and the VM's regexp-literal table at
// RealmReLitSlot (0 until the first literal is cached). RealmCollSlot starts the realm's collection
// copy blocks, CollFields words for Map and then for Set, RealmPrimStrSlot the interned strings
// ToString gives undefined, null, false and true (PrimUndefined and the rest), and RealmCollArrSlot the
// array words that follow them. A jitcore builtin's match of a regexp reads RealmReWatchSlot, nonzero
// while the realm's regexp protector stands, and the interned "lastIndex" at RealmReLastIndexSlot, and
// notes the match it makes at RealmReLastSlot, ReLastWords words (ReLast*).
// RealmArraySpeciesSlot is nonzero while an Array with no own properties over %Array.prototype% has
// %Array% for species constructor. RealmArrayCtorSlot is the realm's %Array%.
const (
	RealmABProtoSlot      = RealmArgsIndexSlot + RealmArgsIndexKeys
	RealmTAProtoSlot      = RealmABProtoSlot + 1
	RealmTACtorSlot       = RealmTAProtoSlot + TAKindCount
	RealmTypedArraySlot   = RealmTACtorSlot + TAKindCount
	RealmTASpeciesSlot    = RealmTypedArraySlot + 1
	RealmABSpeciesSlot    = RealmTASpeciesSlot + 1
	RealmIterProtoSlot    = RealmABSpeciesSlot + 1
	RealmResultSlot       = RealmIterProtoSlot + RealmIterWords
	RealmReProtoSlot      = RealmResultSlot + ResultLayouts*ResultStride
	RealmReLitSlot        = RealmReProtoSlot + 1
	RealmCollSlot         = RealmReLitSlot + 1
	RealmPrimStrSlot      = RealmCollSlot + 2*CollFields
	RealmCollArrSlot      = RealmPrimStrSlot + PrimStrs
	RealmReWatchSlot      = RealmCollArrSlot + CollArrFields
	RealmReLastIndexSlot  = RealmReWatchSlot + 1
	RealmReLastSlot       = RealmReLastIndexSlot + 1
	RealmArraySpeciesSlot = RealmReLastSlot + ReLastWords
	RealmArrayCtorSlot    = RealmArraySpeciesSlot + 1
	RealmProtoCellSize    = (RealmArrayCtorSlot + 1) * 4
)

// The words of the realm's last match a jitcore builtin made (RealmReLastSlot), which the legacy
// RegExp properties read once Go has taken it over: the subject's flat string cell (0 when Go's record
// is the newer), the matcher's slot (value.ReProgOff's), the flag bits, the UTF-16 unit the match
// starts at or was searched for from, and whether it starts there.
const (
	ReLastSubj = iota
	ReLastProg
	ReLastBits
	ReLastStart
	ReLastAnchored
	ReLastWords
)

// The words of the realm's primitive string block (RealmPrimStrSlot): the interned refs of "undefined",
// "null", "false" and "true", 0 until published.
const (
	PrimUndefined = iota
	PrimNull
	PrimFalse
	PrimTrue
	PrimStrs
)

// A collection copy block's words: what `new Map(m)` (`new Set(s)`) checks to copy the table of m (s)
// instead of iterating it. The realm's %Map.prototype%, its %MapIteratorPrototype%, whose
// ObjForOfProtoPatched mirrors the latch on %Map.prototype%[@@iterator] and
// %MapIteratorPrototype%.next, and the address of %Map.prototype%'s "set" entry (cellRef +
// entryOff, as the for-of probes), the "set" key and the intrinsic the entry held when published.
// All zero when the realm's for-of Map block is unarmed or the entry held no intrinsic adder.
const (
	CollProto = iota
	CollIterProto
	CollAdderProbe
	CollAdderKey
	CollAdderFn
	CollFields
)

// The collection array words: what `new Map(a)` (`new Set(a)`) checks to read the elements of the array a
// instead of iterating it. The realm's %Array.prototype%, %ArrayIteratorPrototype%, whose
// ObjForOfProtoPatched and ObjIterReturnDefined mirror the latches of the Array-values protocol,
// %Iterator.prototype% and %Object.prototype%, the chain above it. All zero when the realm's for-of
// block is unarmed.
const (
	CollArrProto = iota
	CollArrIterProto
	CollArrIteratorProto
	CollArrObjectProto
	CollArrFields
)

// The iterator words from RealmIterProtoSlot.
const (
	IterProtoArray = iota
	IterProtoString
	IterProtoMap
	IterProtoSet
	IterCtor
	RealmIterWords
)

// The table is indexed by `kind & (RealmProtoSlots-1)`; that is sound ONLY because KindSmi, the
// highest kind, is RealmProtoSlots-1. A 17th kind would alias into slot 0 (%Number.prototype%) for
// a value that is not a number — so this fails the build (a negative constant will not convert to
// uint) the moment one is appended.
const _ = uint(0 - (KindSmi-(RealmProtoSlots-1))*(KindSmi-(RealmProtoSlots-1)))

// Global box cache cell layout (TagGlobalCache): the lowered tiers' fast path for global-object
// reads and assignments — script-declared vars (seeded at load) and undeclared names alike, which
// covers every builtin reference (Math, Array, …) — and, sharing the cell, global-lexical ones.
// Scope-object properties are always boxed (ObjBoxedProps), so a global that exists has a
// stable value-box cell; the cache maps a name-const index to that box, guarded by a generation:
//
//	liveGen   (GCacheGenOff)     the cell's current generation, starts at 1 (so Alloc-zeroed
//	                             entries — genSeen 0 — are born invalid). Bumped by
//	                             vm.bumpGlobalGen on the RARE structural ops that can change a
//	                             name's meaning: a delete or flags-repurpose (accessor conversion,
//	                             writable flip, freeze) on the global object, or a new binding on
//	                             the global LEXICAL record (which shadows the object record).
//	entry     (GCacheEntriesOff + nameConst×GCacheEntrySize):
//	  boxRef  the name's globalObj value-box ref (own, plain-data, not lexically shadowed —
//	          the recache conditions in vm.maybeCacheGlobal), or its accessor cell's ref
//	  genSeen liveGen at recache time, with GCacheWritableBit set iff the entry was writable and
//	          GCacheAccessorBit set iff it is an accessor
//
// Probe: read hit = (genSeen & GCacheDataMask) == liveGen → load the box's {kind, payload}; an
// accessor entry never hits it, its bit surviving the mask. Accessor hit = genSeen ==
// liveGen|GCacheAccessorBit exactly → call the cell's getter. Write hit requires the writable bit
// (genSeen == liveGen|GCacheWritableBit exactly). Value writes go through the box and need no
// invalidation; an accessor cell is never changed in place (a redefinition makes a new one and bumps
// liveGen). GC: boxRef IS dereferenced on a hit, but a box or accessor cell can only be freed after
// its entry is deleted or replaced, and both bump liveGen first — a stale ref is permanently
// guard-dead before it can dangle, so the collector skips the cell.
//
// A realm whose global object forwards its reads (runtime.ForwardingInterceptor: a vm context's
// sandbox, then the realm's own global) caches a name with both bits set, genSeen == liveGen|
// GCacheForwardBits, which neither probe above takes. boxRef then names a {kind, payload} at
// CellHeaderSize past it: a box of the realm's own global object, or the forward object's own entry's
// value slot (an entry address less PropValueOff's base, read in place). The forward object itself,
// GCacheForwardOff's ref, reads as the global. Every object such an entry rests on is watched (vm.
// watchForGlobals): a new entry or prototype there, a delete or a repurpose bumps liveGen, and an
// entry moves only on a delete.
const (
	GCacheGenOff      = 0 // u32 liveGen
	GCacheForwardOff  = 4 // u32: the forward object of the realm the module runs in, 0 for none
	GCacheEntriesOff  = 8
	GCacheEntrySize   = 8         // {boxRef u32, genSeen u32}
	GCacheWritableBit = 1 << 31   // genSeen top bit: the cached entry is a writable data prop
	GCacheAccessorBit = 1 << 30   // genSeen: the cached entry is an accessor, boxRef its cell
	GCacheDataMask    = 1<<31 - 1 // a data read's probe clears only the writable bit
	GCacheGenMask     = 1<<30 - 1 // liveGen wraps within the low 30 bits
	GCacheForwardBits = GCacheWritableBit | GCacheAccessorBit
)

// ── Environment Record heap layout (TagEnv) ────────────────────────────────────────
// A per-activation declarative/object environment record for the direct-eval subsystem. The fixed
// header holds the unforgeable parent link (an EnvRef, NOT a [[Prototype]]), the immutable shape id,
// an optional backing object (Object/Global kinds: a `with` target or the global object), a lazy
// dict ref for eval-introduced names, the kind, and the static slot count. The trailing slots[] are
// nSlots box refs (TagValueBox), allocated per activation; a slot box holding the Missing sentinel is
// in its temporal dead zone (TDZ), reusing the existing sentinel rather than a separate init bitset.
// The collector traces parent, obj, dict, and every slot box (+ each box's value).
const (
	EnvParentOff  = 0  // u32: enclosing environment ref (0 = none)
	EnvShapeOff   = 4  // u32: per-VM resolved EnvShape id (0 = pure Object env, no static slots)
	EnvObjOff     = 8  // u32: backing object ref (Object/Global kinds; else 0)
	EnvDictOff    = 12 // u32: lazy nameRef->box map for eval-introduced names (0 until first use)
	EnvKindOff    = 16 // u32: EnvDeclarative | EnvFunction | EnvObject | EnvGlobal
	EnvNSlotsOff  = 20 // u32: static slot count (slots[] length)
	EnvSlotsOff   = 24 // trailing: nSlots × u32 box refs
	EnvHeaderSize = 24

	EnvDeclarative uint32 = 0 // a block/catch/function body declarative record
	EnvFunction    uint32 = 1 // a function var environment (the VarEnv target)
	EnvObject      uint32 = 2 // a `with` object environment (obj = the with target)
	EnvGlobal      uint32 = 3 // the global environment (obj = globalObj; lexical record handled separately)
)

// ── cons-string heap layout ────────────────────────────────────────────────────────
// A cons string is the O(1) result of `a + b`: left/right point at the operand string cells (flat or
// themselves cons), so building a long string by repeated concatenation is O(n) instead of O(n²). The
// bytes are materialised lazily by flattenStr on the first read, which rewrites the node in place to the
// flat result (left = flat ref, right = ConsFlattened) so repeat reads are O(1). A KindString value's ref
// may point at a TagString OR a TagConsString cell; left/right are outgoing refs the collector traces.
const (
	ConsLenOff   = 0 // u32: total byte length of the concatenation (O(1) length, sizes the flatten buffer)
	ConsLeftOff  = 4 // u32: left operand string cell ref
	ConsRightOff = 8 // u32: right operand string cell ref (ConsFlattened once left holds the flat result)
	ConsBodySize = 12

	// ConsFlattened is the right-ref sentinel meaning "left is the flat materialisation of this node".
	// Ref 0 is never a valid cell, so it is unambiguous; flattenStr returns left directly when it sees it.
	ConsFlattened = 0

	// ConsThreshold is the minimum total byte length at which `a + b` builds a lazy cons node instead
	// of eagerly copying to a flat cell (below it the node + later flatten costs more than one copy).
	// Shared by the VM (concatStrRefs) and the lowering (emitConcat's inline cons fast path) so both
	// tiers pick the same representation for the same inputs.
	ConsThreshold = 32
)

// A CONS cell's Aux low 2 bits (StrAsciiMask) are the second tag-namespaced user of the StrAscii*
// states, with a narrower contract than a flat cell's: a cons node is born StrAsciiYes when BOTH
// children are StrAsciiYes at the moment it is built (flat or cons alike), and StrAsciiUnknown
// otherwise; it never says StrAsciiNo and is never updated afterwards. The claim is the same one —
// every byte of the concatenation is < 0x80 — so ConsLenOff, the byte length, IS the UTF-16 length and
// `.length` of a rope is one load with no flatten. It also makes ConsLen exact: the only thing that
// can shorten a flattened rope below ConsLen is a surrogate-half fusion, and that needs non-ASCII
// bytes. Both births (vm.makeCons and the lowering's inline cons, compile.emitConcat) set it.

// ── ShadowRealm wrapped-function heap layout ───────────────────────────────────────
// A WrappedFunction is a callable exotic created at a realm boundary (ShadowRealm.evaluate or
// argument/return wrapping). It holds the target callable plus the two realms' globals: home is the
// realm the wrapper lives in (return values wrap back into it), targetRealm is the target's realm
// (arguments wrap into it, and the target runs there). All refs are mem-resident so the GC traces them.
const (
	WFTargetOff      = 0 // u32: the wrapped target function's object ref
	WFHomeOff        = 4 // u32: global object ref of the realm the wrapper lives in
	WFTargetRealmOff = 8 // u32: global object ref of the target's realm
	WFBodySize       = 12
)

// RegExp internal cell (TagRegExp). A RegExp is an exotic OBJECT (proto = %RegExp.prototype%) whose
// ObjInternalOff points to a TagRegExp cell holding the interned [[OriginalSource]] string ref and the
// [[OriginalFlags]] bit set. lastIndex is an ordinary writable own property of the object (not stored
// here). The compiled matcher lives in a process-global Go cache keyed by source+flags (derived data),
// so the cell carries one outgoing ref (the source string) for the collector.
const (
	ReSourceOff = 0  // u32: interned source-pattern string ref
	ReFlagsOff  = 4  // u32: flag bits (ReGlobal|ReIgnoreCase|…)
	ReProgOff   = 8  // u32: 1 + index of the compiled matcher in the owning VM's table, 0 = none (NOT a ref)
	ReScanOff   = 12 // u32: the matcher's byte-scan program (TagReScan, pinned, untraced), 0 = none known
	ReBodySize  = 16
)

// RegExp byte-scan program (TagReScan): a pattern's syntax.Simple, which a jitcore builtin runs over an
// all-ASCII subject. Its flags (ReScanLit and the anchors), the class run's bounds (ReScanUnbounded: no
// upper one), the literal's length, the class over ASCII as one byte per code (nonzero: a member), and
// the literal's bytes.
const (
	ReScanFlagsOff  = 0
	ReScanMinOff    = 4
	ReScanMaxOff    = 8
	ReScanLenOff    = 12
	ReScanClassOff  = 16
	ReScanLitOff    = ReScanClassOff + 128
	ReScanUnbounded = 1<<32 - 1

	ReScanLit   = 1 // a literal, not a class run
	ReScanBegin = 2 // anchored at the start of the subject
	ReScanEnd   = 4 // anchored at the end
)

// RegExp flag bits ([[OriginalFlags]]), in the canonical `flags` getter order d,g,i,m,s,u,v,y.
const (
	ReHasIndices  uint32 = 1 << iota // d
	ReGlobal                         // g
	ReIgnoreCase                     // i
	ReMultiline                      // m
	ReDotAll                         // s
	ReUnicode                        // u
	ReUnicodeSets                    // v
	ReSticky                         // y
)

// Date internal cell (TagDate). A Date is an exotic OBJECT (proto = %Date.prototype%) whose
// ObjInternalOff points to a TagDate cell holding only the time value as a raw float64 — no outgoing
// refs, so the collector treats it as a leaf (like TagArrayBuffer's byte store).
const (
	DateValueOff = 0 // float64: milliseconds since the Unix epoch (NaN == Invalid Date)
	DateBodySize = 8
)

// ── Temporal internal-cell layouts (TagTemporal*) ────────────────────────────────
// Field offsets within each Temporal cell. Plain* / Duration / Instant are GC leaves (no refs); only
// ZonedDateTime traces its time-zone id string. Duration fields are float64 (the spec's ℝ values, with
// |field| ≤ 2^53 enforced at construction). All date/time fields are int32 (ISO ranges are small).
//
// The five calendar-carrying types (Date, DateTime, YearMonth, MonthDay, ZonedDateTime) each end with a
// calID int32 — a Cal* ENUM, not a string ref, so no calendar-carrying cell gains an outgoing reference
// and the GC contract is unchanged. Stored date fields are always ISO 8601 (proleptic Gregorian); the
// calendar is a bidirectional mapping applied at the field/arithmetic boundary, never at rest.
const (
	// Duration: 10 float64 fields.
	DurYearsOff   = 0
	DurMonthsOff  = 8
	DurWeeksOff   = 16
	DurDaysOff    = 24
	DurHoursOff   = 32
	DurMinutesOff = 40
	DurSecondsOff = 48
	DurMillisOff  = 56
	DurMicrosOff  = 64
	DurNanosOff   = 72
	DurBodySize   = 80

	// PlainTime: 6 int32 fields (hour, minute, second, millisecond, microsecond, nanosecond).
	TimeHourOff   = 0
	TimeMinuteOff = 4
	TimeSecondOff = 8
	TimeMilliOff  = 12
	TimeMicroOff  = 16
	TimeNanoOff   = 20
	TimeBodySize  = 24

	// PlainDate: isoYear/isoMonth/isoDay + calendar id enum.
	DateYearOff       = 0
	DateMonthOff      = 4
	DateDayOff        = 8
	DateCalOff        = 12 // int32: a Cal* enum (0 == iso8601), NOT a ref — the cell stays a leaf
	PlainDateBodySize = 16

	// PlainDateTime: date (3) + time (6) int32 + calendar id enum.
	DTYearOff   = 0
	DTMonthOff  = 4
	DTDayOff    = 8
	DTHourOff   = 12
	DTMinuteOff = 16
	DTSecondOff = 20
	DTMilliOff  = 24
	DTMicroOff  = 28
	DTNanoOff   = 32
	DTCalOff    = 36 // int32: a Cal* enum (0 == iso8601)
	DTBodySize  = 40

	// PlainYearMonth: isoYear/isoMonth + reference isoDay + calendar id enum.
	YMYearOff   = 0
	YMMonthOff  = 4
	YMRefDayOff = 8
	YMCalOff    = 12 // int32: a Cal* enum (0 == iso8601)
	YMBodySize  = 16

	// PlainMonthDay: isoMonth/isoDay + reference isoYear + calendar id enum.
	MDMonthOff   = 0
	MDDayOff     = 4
	MDRefYearOff = 8
	MDCalOff     = 12 // int32: a Cal* enum (0 == iso8601)
	MDBodySize   = 16

	// Instant: epoch nanoseconds as a signed 128-bit integer (hi int64, lo uint64).
	InstHiOff    = 0
	InstLoOff    = 8
	InstBodySize = 16

	// ZonedDateTime: epoch nanoseconds (i128) + time-zone id string ref + calendar id enum.
	ZDTHiOff    = 0
	ZDTLoOff    = 8
	ZDTTzOff    = 16 // u32: time-zone id string ref (a traced outgoing ref)
	ZDTCalOff   = 20 // int32: a Cal* enum (0 == iso8601) — an enum, so ZDT gains no second traced ref
	ZDTBodySize = 24
)

// Calendar ids stored in a Temporal cell's calID field. An append-only int32 enum, never a string ref:
// the canonical id string, the era table and all calendar arithmetic live in the vm package, keyed by
// this value. CalISO8601 is 0 so a zero-initialised (or pre-calendar) cell reads as the ISO calendar.
//
// Only the ISO 8601 and Gregorian calendars are implemented today; the remaining ids are declared so the
// enum is stable as each arithmetic calendar lands. An id with no registered implementation is rejected
// at the CanonicalizeCalendar choke point, so an unimplemented constant can never reach a cell.
const (
	CalISO8601 int32 = iota
	CalGregory
	CalBuddhist
	CalRoc
	CalJapanese
	CalCoptic
	CalEthiopic
	CalEthioaa
	CalIndian
	CalIslamicCivil
	CalIslamicTbla
	CalPersian
	CalHebrew
	CalChinese
	CalDangi
	CalIslamicUmalqura
)

// ── ArrayBuffer / TypedArray layout (TagArrayBuffer / TagTypedArray) ──────────────
// An ArrayBuffer is an exotic OBJECT (proto = %ArrayBuffer.prototype%) whose ObjInternalOff points to a
// TagArrayBuffer cell. Where that cell's BYTES live depends on ABShared:
//
//   - NON-SHARED: the raw bytes sit INLINE right after the header (like a string cell, but a byte
//     buffer the collector treats as a leaf with no outgoing Refs), starting at ABDataOff. Detaching
//     sets the detached flag and byteLength 0. A resizable buffer reserves ABMaxByteLenOff bytes inline
//     up front (mem cells are fixed-size, so resize only moves byteLength and zeroes any newly-grown
//     region); maxByteLength is meaningless for a non-resizable buffer (the getter returns byteLength).
//
//   - SHARED (a SharedArrayBuffer): NO bytes in the arena at all. The 16-byte body ends in a u32
//     ABHandleOff naming an off-arena backing store in a process-global registry (internal/js/runtime/sabstore.go).
//     A mem.Ref is arena-relative and a Memory is single-threaded, so a second agent's reference to
//     bytes in THIS arena would be unrepresentable in this VM's root set — its sweep would free bytes
//     the other agent still reads. A handle is not a Ref, so the cell stays a GC leaf either way, and
//     the per-cell ABByteLenOff word is DEAD for a shared buffer: a growable SAB's byteLength is shared
//     mutable state and lives in the store, as an atomic (see vm.abByteLen).
const (
	ABByteLenOff    = 0  // u32: current byteLength (resize moves this) — DEAD when ABShared but not ABExternal: see vm.abByteLen
	ABFlagsOff      = 4  // u32: bit0 = detached, bit1 = resizable, bit2 = shared, bit3 = immutable
	ABMaxByteLenOff = 8  // u32: max byteLength (== the capacity reserved up front when resizable)
	ABDataOff       = 12 // NON-SHARED: raw bytes begin here, inline
	ABHandleOff     = 12 // SHARED: u32 off-arena backing-store handle (never a Ref; never recycled)
	ABHeaderSize    = 12 // non-shared body size = ABHeaderSize + (resizable ? maxByteLength : byteLength)
	ABSharedSize    = 16 // shared body size: header + handle, and not one byte of payload

	ABDetached  uint32 = 1 // ABFlagsOff bit0 (never set on a shared buffer)
	ABResizable uint32 = 2 // ABFlagsOff bit1 (== growable for a shared buffer)
	ABShared    uint32 = 4 // ABFlagsOff bit2: a SharedArrayBuffer (proto = %SharedArrayBuffer.prototype%)
	// ABExportShift places, in ABFlagsOff's high half, the count of buffer exports a Python
	// bytearray's memoryviews hold: while it is not zero the buffer may not change size.
	ABExportShift        = 16
	ABImmutable   uint32 = 8 // ABFlagsOff bit3: an immutable ArrayBuffer (never resizable/detachable; views can't write)
	// ABExternal (bit4): a buffer whose bytes are an embedder's, outside the arena, laid out as a shared
	// one (ABSharedSize, its handle at ABHandleOff) but with a live ABByteLenOff. Without ABShared the
	// handle names the VM's external store; with it, a shared store over the embedder's bytes, of which
	// this buffer views the first ABByteLenOff, fixed when it was made.
	ABExternal uint32 = 16
)

// A TypedArray is an exotic OBJECT (proto = <Type>.prototype → %TypedArray%.prototype) whose
// ObjInternalOff points to a TagTypedArray cell. Element bytes live in the backing ArrayBuffer at
// [byteOffset, byteOffset + length*BYTES_PER_ELEMENT). TABufferOff stores the ArrayBuffer OBJECT ref (so
// .buffer is direct and the GC traces it); read its TagArrayBuffer cell via ObjInternalOff for the bytes.
const (
	TAOffsetOff = 0  // u32: byteOffset into the buffer
	TALengthOff = 4  // u32: element count (ignored when length-tracking — length is computed live)
	TABufferOff = 8  // u32: ArrayBuffer object ref (GC-traced)
	TAKindOff   = 12 // u32: element-kind enum (TAInt8 … TABigUint64)
	TAFlagsOff  = 16 // u32: bit0 = length-tracking (auto length over a resizable buffer)
	TABodySize  = 20

	TALengthTracking uint32 = 1 // TAFlagsOff bit0
)

// TypedArray element kinds (the value at TAKindOff). Runtime-only (never serialized), so the ordering is
// free; it indexes the codec table in internal/js/runtime/typedarray.go.
const (
	TAInt8 uint32 = iota
	TAUint8
	TAUint8Clamped
	TAInt16
	TAUint16
	TAInt32
	TAUint32
	TAFloat32
	TAFloat64
	TAFloat16
	TABigInt64
	TABigUint64
	TAKindCount
)

// A DataView is an exotic OBJECT (proto = %DataView.prototype%) whose ObjInternalOff points to a
// TagDataView cell: a typed-array-kind-agnostic window {byteOffset, byteLength, bufferObjRef} onto an
// ArrayBuffer. Its get/set<Type> methods read/write elements at an explicit byte offset and endianness.
const (
	DVOffsetOff = 0  // u32: byteOffset into the buffer
	DVLengthOff = 4  // u32: the view's byteLength (ignored when length-tracking — computed live)
	DVBufferOff = 8  // u32: ArrayBuffer object ref (GC-traced)
	DVFlagsOff  = 12 // u32: bit0 = length-tracking (auto byteLength over a resizable buffer)
	DVBodySize  = 16

	DVLengthTracking uint32 = 1 // DVFlagsOff bit0
)

// ── DisposableStack / AsyncDisposableStack layout (TagDisposeStack) ───────────────
// A (Async)DisposableStack is an exotic OBJECT (proto = %DisposableStack.prototype% / %Async…%) whose
// ObjInternalOff points to this cell. The disposal registry ([[DisposeCapability]]) is just a JS Array
// of entries held in `resources` (so the GC traces it via the array, and the everything-in-vm.mem rule
// holds — no Go-side list). Each entry is itself a dense array: [target, thisArg] is called as
// target.call(thisArg) (a `using` resource's @@dispose with this=value, or a bare `defer` callback with
// this=undefined); [target, thisArg, arg] is called as target.call(thisArg, arg) (an `adopt` callback
// invoked with its captured value). `async` is the brand discriminator (sync vs async stack), checked
// alongside the tag so a cross-brand method call throws.
const (
	DSStateOff     = 0 // u32: DSPending | DSDisposed
	DSAsyncOff     = 4 // u32: 0 = DisposableStack, 1 = AsyncDisposableStack
	DSResourcesOff = 8 // u32: ref to the JS Array of dispose entries
	DSBodySize     = 12

	DSPending  uint32 = 0
	DSDisposed uint32 = 1
)

// ── FinalizationRegistry layout (TagFinRegistry) ─────────────────────────────────
// A FinalizationRegistry is an exotic OBJECT (proto = %FinalizationRegistry.prototype%) whose
// ObjInternalOff points to this cell: the [[CleanupCallback]] and the [[Cells]] list, one record per
// register() call. A record's target and unregister token are held WEAKLY — the collector marks the
// callback and each held value but never follows a target or a token — and every registry cell is on
// the VM's weak list (FRNextOff links, headed by vm.finRegHead, not traced either), which the collector
// walks after marking: a record whose target went unmarked has it replaced by Undefined (collected;
// its cleanup is due) and bumps FRPendingOff, a dead token becomes Undefined, and an unmarked registry
// leaves the list. The cleanup job (CleanupFinalizationRegistry) removes each collected record and
// calls the callback with its held value. The cell is reallocated to grow (FRCapOff records).
const (
	FRCallbackOff = 0  // Value (16B): [[CleanupCallback]] (traced)
	FRNextOff     = 16 // u32: next registry cell on the VM's weak list (NOT traced)
	FRCountOff    = 20 // u32: records in use
	FRCapOff      = 24 // u32: record capacity
	FRPendingOff  = 28 // u32: records whose target was collected, awaiting the cleanup job
	FRRecordsOff  = 32 // records[cap], FRRecordSize each

	FRRecordSize = 48
	FRTargetOff  = 0  // Value: [[WeakRefTarget]] (weak); Undefined once collected
	FRHeldOff    = 16 // Value: [[HeldValue]] (traced)
	FRTokenOff   = 32 // Value: [[UnregisterToken]] (weak); Undefined = none (or collected)
)

// ── Map/Set deterministic-hash-table layout (TagMapTable / TagSetTable) ───────────
// A Map/Set is an exotic OBJECT (proto = %Map.prototype%/%Set.prototype%) whose ObjInternalOff points
// to one of these cells: a Tyler-Close deterministic hash table giving O(1) average get/set/has/delete
// AND O(1) deterministic insertion-order iteration. One cell, three regions after the header:
//
//	buckets[BucketCount]  u32 : head data-index of each hash chain, or HTEmpty (no entry)
//	data[DataCap]              : entries in insertion order; stride 32B for a Map (key Value | value
//	                             Value), 16B for a Set (key Value only). 8-byte aligned (Values).
//	chains[DataCap]       u32 : next data-index in the same bucket's collision chain, or HTEmpty
//
// Lookup hashes the key (consistent with SameValueZero), masks to a bucket, walks the chain. Delete
// tombstones the entry in place (key = KindMissing), so a data index stays valid until the table
// grows. Growth (Used == DataCap) reallocates, drops the tombstones (packing the live entries in
// order, into the same capacity when at most half are live, as V8's OrderedHashTable rehashes) and
// moves every walk holding a data index with them (vm/mapset.go, remapMapCursors) -- except for a
// table with HTFastIterated, which grows bigger and copies its entries verbatim.
const (
	HTSizeOff      = 0  // u32: live entries, excludes tombstones (-> Map/Set .size)
	HTUsedOff      = 4  // u32: used data slots — only grows; the iteration bound and append cursor
	HTDataCapOff   = 8  // u32: data-region capacity in entries
	HTBucketCntOff = 12 // u32: bucket count (power of two; mask = count-1)
	HTStrideOff    = 16 // u32: data entry stride in bytes (32 = key+value Map, 16 = key-only Set)
	HTHeaderSize   = 20 // the buckets region begins here

	HTEmpty uint32 = 0xFFFFFFFF // "no entry" sentinel for a bucket head or a chain link

	// HTFastIterated is a Map table cell's Aux bit (mem.CellHeader.Aux): the for-of fast path ran over
	// the Map, and its loops keep a bare data index in a register no fix-up can reach, so the table
	// keeps its indices when it grows. The guard's service sets it; the inline guard misses without it.
	HTFastIterated uint16 = 1 << 14

	// HTMapStride is a Map data entry's stride in bytes (key Value + value Value): the ONE place
	// vm/mapset.go's mapStride and the Map.prototype.get/has fold's lowering (internal/compile,
	// which cannot import vm) both get it, so the two can never drift apart.
	HTMapStride uint32 = 32

	// The stride also says what an entry holds after its key: a value at +16 when the stride is at
	// least HTMapStride, and a stored 64-bit hash in its last 8 bytes when the stride is 8 past a
	// multiple of 16. A table whose keys hash by user code stores the hash, because rebuilding the
	// buckets must not run that code again (Python's dict).
	HTSetStride       uint32 = 16
	HTHashedSetStride uint32 = 24
	HTHashedMapStride uint32 = 40

	// HTInitCap is a new table's data capacity and bucket count (a power of two), for vm/mapset.go and
	// the native `new Map()` (internal/compile) alike.
	HTInitCap uint32 = 4
)

// A Python dict table (py/runtime) keeps CPython's key-table state in the u32 alignment pad after
// its buckets, at body offset HTHeaderSize+4*BucketCount, which every even bucket count leaves. Bit
// PyKeysGeneral: general keys (dk_kind GENERAL; clear, UNICODE). Bit PyKeysEmpty: the shared empty
// keys (Py_EMPTY_KEYS). The bits from PyKeysLostShift up: the entry slots popitem took without giving
// dk_usable back.
const (
	PyKeysGeneral   uint32 = 1
	PyKeysEmpty     uint32 = 2
	PyKeysLostShift        = 2
)

// BigInt cell layout (TagBigInt): the sign and the absolute value's big-endian bytes (big.Int.Bytes()).
// A zero BigInt has sign BigZero and no magnitude bytes.
const (
	BigSignOff  = 0 // u32: BigZero | BigPos | BigNeg
	BigLenOff   = 4 // u32: number of magnitude bytes
	BigBytesOff = 8 // the magnitude bytes (big-endian), len = BigLenOff
	BigHeadSize = 8 // body size = BigHeadSize + len

	BigZero uint32 = 0
	BigPos  uint32 = 1
	BigNeg  uint32 = 2
)

// Symbol cell layout (TagSymbol): the description (a heap-string ref, or 0 for an undefined
// description). The cell's identity (its ref) is the symbol's identity.
const (
	SymDescOff  = 0 // u32: description string ref (0 = undefined description)
	SymBodySize = 4

	// SymPrivateAux is a TagSymbol cell's Aux bit for a private symbol (v8::Private, vm.NewPrivateSymbol):
	// its properties are hidden own elements, which only the VM creates.
	SymPrivateAux = 1 << 0
	// SymRegisteredAux is the Aux bit of a symbol Symbol.for made and put in the global registry, which
	// a weak collection cannot hold.
	SymRegisteredAux = 1 << 1
)

// ── generator heap layout ───────────────────────────────────────────────────────
// A generator is an exotic OBJECT (proto = %GeneratorPrototype%) whose ObjInternalOff points to a
// TagGenerator state cell. Because the register VM is parameterized on (frame, func, pc) and a heap
// cell's body is a valid register window (regBase == CellHeaderSize), the generator's frame lives in
// a TagFrame heap cell — the SAME shape as a stack frame — that the dispatch loop runs over directly.
// `yield` parks it (saving pc + the resume-destination register); .next() resumes it. No goroutine.
const (
	GenStateOff = 0  // u32: GenStart | GenSuspended | GenRunning | GenCompleted
	GenPcOff    = 4  // u32: resume byte offset (relative to the function entry)
	GenYieldOff = 8  // u32: the register the resume value is written into (the `yield` expression's dst)
	GenFuncOff  = 12 // u32: the FuncProto index of the generator's code
	GenFrameOff = 16 // u32: the TagFrame cell ref (the parked register window)
	// The suspendable frame's OWN try/catch handler stack, so a `yield`/`await` parked inside a try
	// keeps its handlers across the suspend (the shared VM handler stack would lose them). stepFrame
	// swaps this in while the frame runs. Both 0 for a frame that never installs a handler.
	GenHandlersOff  = 20 // u32: the frame's own TagHandlers cell ref (0 = none)
	GenHandlerSPOff = 24 // u32: that handler stack's depth when parked
	// The baseline code offset a park by machine code resumes at (OpYield's template writes it, with
	// GenPcOff), 0 when the park was any other's: what the job queue's machine-code drain and a
	// generator's resume in machine code (jitcore's handGenResume) enter the frame at.
	GenNativeOff = 28 // u32
	GenBodySize  = 32
	// GenYieldStar marks a GenYieldOff word as a delegating (yield*) park's: a resume delivers its
	// value and its mode to the register and the one after it.
	GenYieldStar uint32 = 1 << 31

	GenStart     uint32 = 0 // not yet started (first .next runs from the entry)
	GenSuspended uint32 = 1 // suspended at a yield
	GenRunning   uint32 = 2 // currently executing (re-entrant .next is a TypeError)
	GenCompleted uint32 = 3 // finished (returned or threw)
	// GenSuspendedFrom is suspended inside a delegation (Python's yield from), whose instruction
	// runs again at resume.
	GenSuspendedFrom uint32 = 4
	// GenSuspendedJump is suspended at a yield a debugger then moved it from (Python's frame
	// f_lineno): it resumes at its pc with no resume value.
	GenSuspendedJump uint32 = 5
)

// ── Promise heap layout ─────────────────────────────────────────────────────────
// A Promise is an exotic OBJECT (proto = %Promise.prototype%) whose ObjInternalOff points to a
// TagPromise cell. While pending it holds a FIFO list of TagReaction nodes (head..tail); when it
// settles, that list is spliced onto the VM's microtask job queue and `result` holds the
// fulfillment value or rejection reason. Single-goroutine: reactions run when the queue is drained.
const (
	PromStateOff     = 0  // u32: PromisePending | PromiseFulfilled | PromiseRejected
	PromReactHeadOff = 4  // u32: head of the pending-reaction list (a TagReaction ref, 0 = empty)
	PromReactTailOff = 8  // u32: tail of that list (for O(1) FIFO append)
	PromObjOff       = 12 // u32: back-ref to the promise OBJECT (so resolvePromise can build its resolve/reject capabilities for thenable adoption)
	PromResultOff    = 16 // tagged Value (16 B, 8-aligned): fulfillment value or rejection reason
	PromBodySize     = 32

	PromisePending   uint32 = 0
	PromiseFulfilled uint32 = 1
	PromiseRejected  uint32 = 2

	// PromHandledAux is the promise's [[PromiseIsHandled]], a bit of the TagPromise cell header's Aux.
	PromHandledAux uint16 = 1
	// PromPlainAux marks a promise that a resolution fulfills as it is, reading no then: an async
	// module body's, which V8 settles with undefined where this engine's carries the module's exports.
	PromPlainAux uint16 = 4
)

// ── Promise reaction / microtask job (TagReaction) ──────────────────────────────
// One node serves double duty: it lives on a promise's pending-reaction list, then on the VM's
// microtask job queue (the `next` link is reused for both — a promise's list is spliced whole onto
// the queue at settle time). `source` is the promise it reacts to; the job reads source's state +
// result when it runs. Kind selects how the job is handled:
//
//	ReactNormal — a `.then(onFulfill, onReject)`: call the matching handler and resolve `derived`.
//	ReactAsync  — an async function awaiting: resume `gen` on fulfillment, or reject `derived`
//	              (the async result promise) on rejection. onFulfill holds the await's throwaway
//	              promise, made while promise hooks are on and resolved by the job; onReject is unused.
const (
	ReactKindOff    = 0  // u32: ReactNormal | ReactAsync
	ReactSourceOff  = 4  // u32: the source promise this reaction is registered on
	ReactNextOff    = 8  // u32: next node (in the promise list, then the job queue)
	ReactDerivedOff = 12 // u32: derived promise to settle (ReactNormal) / async result promise (ReactAsync)
	ReactGenOff     = 16 // u32: the suspended async frame's TagGenerator cell (ReactAsync), the bound arguments' Array (ReactBound, 0 for none), the one bound object (ReactBoundOne)
	ReactCapOff     = 20 // u32: 0 ⇒ settle ReactDerived directly; else a [[Capability]] holder object
	//	{resolve, reject} settled instead (a non-%Promise% species then). Reuses former padding at 20.
	ReactFulfillOff = 24 // tagged Value (16 B): the onFulfill handler (ReactNormal), the await's throwaway promise (ReactAsync)
	ReactRejectOff  = 40 // tagged Value (16 B): the onReject handler (ReactNormal only)
	ReactCtxOff     = 56 // tagged Value (16 B): the continuation data current when the reaction was made
	ReactBodySize   = 72

	ReactNormal   uint32 = 0
	ReactAsync    uint32 = 1
	ReactAsyncGen uint32 = 2 // an async generator awaiting; ReactDerivedOff holds the async-gen OBJECT ref
	// ReactAsyncGenReturn: AsyncGeneratorAwaitReturn — `.return(value)` awaits/unwraps value before
	// settling the request {unwrapped, done:true} (fulfill) or rejecting it (reject). Same layout as
	// ReactAsyncGen (ReactDerivedOff = the async-gen object); the front request is read at fire time.
	ReactAsyncGenReturn uint32 = 3
	// ReactResolveThenable: a PromiseResolveThenableJob, queued with no source: ReactDerivedOff the
	// promise being resolved, ReactFulfillOff the `then` read from the resolution, ReactRejectOff the
	// resolution (the thenable).
	ReactResolveThenable uint32 = 4
	// ReactBound: WebIDL's "react to", PerformPromiseThen with no result capability: the matching
	// handler is called with ReactGenOff's bound arguments, then the settled value, and its outcome
	// goes nowhere. ReactDerivedOff is 0, or under promise hooks the %Promise% a then would derive,
	// settled with that outcome so the hooks see what they would.
	ReactBound uint32 = 5
	// ReactBoundOne: ReactBound with one bound value, an object, whose ref ReactGenOff holds in place
	// of an Array of it.
	ReactBoundOne uint32 = 6
	// ReactAggElement: a Promise.all element's then done natively, with no element function: the
	// settled value is element ReactFulfillOff (a Number) of the values of the combinator state object
	// ReactGenOff holds; a rejection calls ReactRejectOff, the result capability's reject.
	ReactAggElement uint32 = 7
	// ReactCallback: a callable job (V8's EnqueueMicrotask of a function), queued with no source:
	// ReactFulfillOff the function, called with no arguments and this undefined; its result goes
	// nowhere and a throw is the job error handler's (runtime.VM.SetJobErrorHandler).
	ReactCallback uint32 = 8
	// ReactCallbackArg: ReactCallback with one argument, ReactRejectOff (V8's EnqueueMicrotask of a
	// callback with its data). Machine code does not run it.
	ReactCallbackArg uint32 = 9
)

// Inline-cache cell layout (TagInlineCache). ONE entry format serves both cells — the lowered
// tiers' per-SITE cell (indexed by a dense read-site id, addressed at CellHeaderSize +
// siteId*ICEntrySize) and the bytecode VM's per-NAME-const cell (one per module, indexed by a
// property name's const-pool index). Each entry is 3×u32:
//
//	ownIdx     (+0) the last own direct-block hit's entry index. Cold = 0, the Alloc-zeroed
//	           default: the fast path just probes entry[0] and the name guard re-validates every
//	           read, so a cold/stale index cleanly misses. The recache caps it < DirectProps and
//	           every object cell carries DirectProps zeroed entry slots, so the probe is always
//	           in-bounds — no bounds check. (opSetProp's write probe reads only this word.)
//	protoToken (+4) the receiver's proto ref at the last PROTO-slot recache — an IDENTITY TOKEN
//	           ONLY: it is compared against the receiver's live ObjProtoOff and never dereferenced
//	           itself, so a freed/reused ref can only "hit" when it genuinely IS the live proto
//	           again, and the name+flags recheck at protoIdx validates the entry on every probe.
//	protoIdx   (+8) the proto's direct-block entry index for that hit (< DirectProps by write
//	           discipline; cold protoToken=0 never matches a live proto, so 0 here is inert).
//	extObjRef  (+12) the RECEIVER object ref at the last EXT-slot hit. The ext cache stores
//	           an absolute cell ref (unlike ownIdx, which is re-derived from the live receiver every
//	           probe), so it MUST verify the receiver is the same object before trusting it: the fast
//	           probe requires extObjRef == the live receiver ref. A cross-object read at this site (B
//	           has the same-named prop) then misses cleanly instead of returning object A's value.
//	extCellRef (+16) the extension cell holding that hit's entry. A raw cell ref, trusted ONLY when
//	           extObjRef == the live receiver AND extGen == the live sweepGen mirror (no Sweep since
//	           recache — cells never move, and Sweep is safepoint-only so the ref is stable within an
//	           activation) AND the entry name at extEOff still equals the key (a delete/compact that
//	           shifts entries on the SAME object changes the name → clean miss).
//	extEOff    (+20) FULL byte displacement from extCellRef to the entry (CellHeaderSize +
//	           ExtEntriesOff + slot*PropEntrySize), so the probe is one add + name compare.
//	extGen     (+24) the u32 sweepGen mirror value at recache time (follows the GCacheGen u32
//	           wrap-tolerant precedent). Guards extObjRef/extCellRef against a freed+reused cell
//	           across a Sweep (a reused ref could re-match extObjRef, but its gen differs).
//
// A SECOND proto arm {protoToken2, protoIdx2} (+28/+32) makes the proto cache 2-WAY (the 2-way proto cache): a
// site whose receiver alternates between two classes (`a.m()` where a is class A then class B —
// 2-class polymorphic method/getter/proto-data dispatch) caches BOTH protos, so neither class
// thrashes the single token to a service exit. The arm is APPENDED (every existing reader's offset
// is preserved): the lowered probe tries token1, then token2
// on an arm-1 miss, and both arms revalidate proto identity + name+flags at the slot LIVE, so a
// stale token2 only ever costs a miss to the service — no new deopt surface.
//
// In the per-NAME-const cell the quartet at +12..+24 is two SHAPE WAYS (docs/45): {shape, entry
// index} pairs, way 0 the newest. A receiver whose shape word equals a way's shape holds the name as
// a plain data property in that direct-block entry (the shape proves the layout; the fill takes only
// a non-shared data entry), so the read loads it with no other check. A way's shape lives as long as
// its tree, which its realm's root holds for the VM's life (transitions are strong, docs/45 D5), so
// the collector need not mark the ways; weak transitions will have to.
//
// The CHAIN arm {chainTok, chainHolder, chainIdx, chainEpoch} (+36..+48) caches a lookup that goes
// past the receiver's prototype: from the prototype chainTok, the name is first found in chainHolder's
// entry at chainIdx (its direct block, then its extension cells), or nowhere when chainHolder is 0.
// The fill marks every link from chainTok to the holder (or the chain's end) ObjAppendProto, and a link
// so marked that gains a property or a new prototype bumps the chain epoch, as every Sweep does, so
// the arm holds while chainEpoch equals the live epoch (word 4 of the sweep mirror cell). The holder's
// entry is still checked by name and flags on every probe, so a value written, an entry deleted or
// turned into an accessor in place needs no bump.
//
// A second own index ownIdx2 (+52) makes the own cache 2-WAY: a direct-block hit at an index other
// than ownIdx moves ownIdx there, and the old one here, so reads alternating between two layouts of
// the name (one site's receivers, or two sites sharing the name's entry) each find theirs; the
// kernel probes it after the inline probe of ownIdx missed, and checks it by name as ownIdx is.
const ICEntrySize = 56 // {ownIdx, protoToken, protoIdx, shape0, slot0, shape1, slot1, protoToken2, protoIdx2, chainTok, chainHolder, chainIdx, chainEpoch, ownIdx2} 14×u32

// The keyed inline cache (mem.HdrKeyedIC) is one VM-wide TagInlineCache cell of KeyedICEntries entries
// in the per-name format, then a u32 key per entry: a computed key (an interned name or a symbol) owns
// the entry its ref hashes to (the multiplicative hash's top KeyedICBits bits) while the entry's key is
// its ref, and a key that finds another there claims it, cold, by zeroing it. Every arm revalidates as
// the per-name cell's do, so the cell is ref-free.
const (
	KeyedICBits    = 9
	KeyedICEntries = 1 << KeyedICBits
	KeyedICKeysOff = KeyedICEntries * ICEntrySize
	KeyedICSize    = KeyedICKeysOff + KeyedICEntries*4
)

// PyInstClassOff and PyInstBaseOff are the body offsets of a Python instance's class and builtin base
// value, the values of its first two direct entries, which are private.
const (
	PyInstClassOff = ObjEntriesOff + PropValueOff
	PyInstBaseOff  = ObjEntriesOff + PropEntrySize + PropValueOff
)

// IC entry field byte offsets (the ext arm and the second proto arm). The first three are
// addressed inline in the lowering by cacheDisp+field literals; named here for the ext arm, the
// recache, and the 2-way proto fill.
const (
	ICOwnIdxOff      = 0
	ICProtoTokOff    = 4
	ICProtoIdxOff    = 8
	ICShape0Off      = 12
	ICSlot0Off       = 16
	ICShape1Off      = 20
	ICSlot1Off       = 24
	ICProtoTok2Off   = 28
	ICProtoIdx2Off   = 32
	ICChainTokOff    = 36
	ICChainHolderOff = 40
	ICChainIdxOff    = 44
	ICChainEpochOff  = 48
	ICOwnIdx2Off     = 52
)

// SvcGetMemberIC's operand-B kind slot carries the read SITE id — and, in its top bit, whether the
// site's lowered code contains a HOLDER probe (the primitive/function prototype IC) that the
// service-side refill may fill the ext quartet for. A site WITHOUT that probe must not be filled:
// its quartet is the own-ext cache, and a holder entry parked there would miss the own-ext guard
// (extObjRef == the receiver) on every read and thrash the site between the fill and the scan's
// recache. The lowering sets the bit only on the arms that emit the probe, so every pre-existing
// site's emitted immediate is unchanged.
const (
	ICSiteIdxMask   = 1<<31 - 1
	ICSiteHolderBit = 1 << 31
)

// ── object heap layout ──────────────────────────────────────────────────────────
// An object value's payload is a mem Ref to an object cell. A property is a 24-byte entry:
// nameRef is an interned heap-string property name, flags the attribute word, and the
// property's tagged Value sits INLINE — no per-property value-box
// cell, so a data read is one load pair and a create is zero allocations. Aliasing survives
// as a per-entry capability: a SHARED slot (a global whose box the global box cache holds, a
// mapped-arguments index, a module namespace live binding) stores the internal KindBox{boxRef}
// inline and indirects through that box; a PropAccessor entry stores its TagAccessor cell ref
// in the value's payload word (word[0] = 0). The object cell inlines DirectProps entries;
// further properties live in a chain of constant-size extension cells linked by a trailing
// nextRef — an ext2-inode-style direct+indirect scheme. Growth links a fresh block; it never
// copies, so the object Ref is stable.
//
// These consts are the single source of truth for the layout — the VM reads them today,
// the native codegen will read the same ones — so offsets are stated once here. All
// offsets are relative to a cell's BODY (after mem's 8-byte CellHeader).
const (
	DirectProps   = 8  // property entries inlined in an object cell (tunable; 8×24 keeps ObjBodySize at its pre-inline 216)
	ExtProps      = 8  // entries per extension cell, constant-size chain (tunable)
	PropEntrySize = 24 // bytes per entry: [nameRef:u32 | flags:u32 | value:Value(16B)]

	// Entry field offsets (relative to an entry's start). The 16-byte value needs 8-byte
	// alignment (ObjEntriesOff/ExtEntriesOff and the 24-byte stride keep every value slot
	// 8-aligned), so flags packs beside the name and the value sits at +8.
	PropNameOff  = 0 // u32: interned property-name ref
	PropFlagsOff = 4 // u32: property attribute flags (PropWritable|PropEnumerable|… below)
	PropValueOff = 8 // 16B tagged Value: the value inline; KindBox{boxRef} for a shared slot; {0, accessorCellRef} for an accessor

	// Object cell body. ObjCountOff and ObjFlagsOff are deliberately ADJACENT: the cell body begins
	// 8-byte aligned, so the two u32s together form one aligned u64 and the property-append path —
	// which needs the count to place the new entry and the extensible flag to decide whether it may —
	// fetches both in a single load (objCountAndExtensible). The native tier reads only ObjCountOff
	// (as a u32 loop bound in emitScan) and ObjEntriesOff, both via these constants, so it never
	// touches the flags word and the entries offset tracks automatically; the remaining fields' order
	// is immaterial.
	ObjCountOff    = 0  // u32: live property count across the whole chain
	ObjFlagsOff    = 4  // u32: object-level flags (ObjNonExtensible below) and a function's id (ObjFuncIDShift)
	ObjNextOff     = 8  // u32: first extension cell ref (0 = none)
	ObjProtoOff    = 12 // u32: prototype ref (0 = no prototype)
	ObjInternalOff = 16 // u32: internal-data cell ref, 0 = plain object (see function/exotic layout)
	ObjShapeOff    = 20 // u32: the object's shape (docs/45), 0 = unshaped: a claim of nothing
	ObjEntriesOff  = 24 // first direct entry
	ObjBodySize    = ObjEntriesOff + DirectProps*PropEntrySize

	// FuncDirectProps is the inline entry capacity of a FUNCTION object cell — smaller than a plain
	// object's DirectProps because a function is born with only [length, name] (an ordinary closure's
	// [prototype, caller, arguments] tail is lazy) or [length, name, prototype] (a class ctor /
	// generator, born eager). A script function born with neither defers its length and name too, in
	// a LazyFuncObjBodySize cell. 3 covers every born shape with no birth-time extension cell; the rare
	// ordinary-function tail materialization ([+prototype,caller,arguments] → 5 props on first `new` /
	// reflection) spills the overflow to one TagPropExt block. The direct capacity is NOT a global
	// constant: the machinery recovers it per-cell from the header Size (see vm.directCap), so a
	// function cell and a plain object cell coexist — only the birth site (newFunction / lowerMakeFunc)
	// and the size-derived capacity readers know the difference. Saves (DirectProps−FuncDirectProps)×
	// PropEntrySize = 120 B per function birth.
	FuncDirectProps = 3
	FuncObjBodySize = ObjEntriesOff + FuncDirectProps*PropEntrySize

	// LazyFuncDirectProps is the inline entry capacity of a function born with no own property, its
	// length and name deferred (FuncFlagLazyMeta): one slot, which a property a script gives it takes;
	// the materialized length and name and the rest spill to TagPropExt blocks, as V8 keeps a closure's
	// length and name on its map until a script redefines them.
	LazyFuncDirectProps = 1
	LazyFuncObjBodySize = ObjEntriesOff + LazyFuncDirectProps*PropEntrySize

	// ExoDirectProps is the inline entry capacity of an exotic object cell (an array, a promise, ...)
	// that seldom gains an own property: one slot, its first own property; the rest spill to
	// TagPropExt blocks. A plain object (no internal cell) is never born smaller than DirectProps, so
	// the plain-gated probes keep reading below DirectProps with no bounds check.
	ExoDirectProps = 1
	ExoObjBodySize = ObjEntriesOff + ExoDirectProps*PropEntrySize

	// MinDirectProps is the smallest direct capacity of any object cell: an entry below it is
	// direct whatever the cell's size, and no block a scan visits is empty.
	MinDirectProps = ExoDirectProps

	// PlainExactMax is the most known properties a plain object is born holding all of in its
	// direct block (PlainCap); past it the hash index of the extension cells serves the lookups.
	PlainExactMax = 16

	// EmptyLitProps is the properties an empty object literal ({}) is sized for: most gain a few,
	// appended right after.
	EmptyLitProps = 4

	// ObjCapExtraByteOff is the CELL offset (not body offset) of an object cell's capacity byte: the
	// high byte of mem.CellHeader.Aux, which for a TagObject cell (Aux is namespaced by tag)
	// holds how many direct entries the cell has PAST DirectProps -- k-DirectProps for the exact-fit
	// cell a template literal of k > DirectProps keys is born in, 0 for every other object
	// cell (mem births every cell with Aux 0; a function cell's smaller capacity is told by its Size,
	// never by this byte). Written once, at the cell's birth (the template image's header word,
	// vm.newObjectLit), so the lowered readers take a plain object's capacity as DirectProps plus one
	// byte load. vm.directCap derives the same number from the header Size.
	ObjCapExtraByteOff  = 3
	ObjCapExtraAuxShift = 8 // the byte's position within the u16 Aux

	// ObjUndetectableAux, in an object cell's Aux (its low byte, cell offset ObjUndetectableByteOff),
	// marks an object with ECMAScript's [[IsHTMLDDA]] slot (docs/81): ToBoolean false, typeof
	// "undefined", == to null and undefined. Set once, by an embedder's object template.
	ObjUndetectableAux     = 1
	ObjUndetectableByteOff = 2
	// ObjCodeLikeAux, in the same byte, marks a code-like object (V8's ObjectTemplate::SetCodeLike,
	// the TC39 dynamic code brand checks): eval compiles it as the code generation callback says
	// rather than return it. Set once, by an object template.
	ObjCodeLikeAux = 2

	// Object-level flags (the u32 at ObjFlagsOff). Stored with INVERTED polarity vs the per-property
	// PropFlags below: a freshly Alloc-zeroed object body reads as extensible, so default-zero is the
	// common case and neither newObject nor the native object-literal append writes the word — only
	// Object.preventExtensions/seal/freeze ever set a bit. Bits 7..31 are reserved (must be zero).
	ObjNonExtensible   = 1 << 0 // [[Extensible]] is false: no new own property may be added
	ObjModuleNamespace = 1 << 1 // a Module Namespace exotic object (import() result): [[Set]]/[[DefineOwnProperty]] fail, etc.
	// ObjBoxedProps marks a SCOPE object (the global object, the global lexical record, a module
	// scope): its data properties are always created as shared KindBox slots, so a binding's box
	// ref is stable for the global box cache (TagGlobalCache) and import aliasing.
	ObjBoxedProps = 1 << 2
	// ObjHasIndexedEntry marks an object that has EVER gained a NAMED own property whose key is a
	// canonical array-index string ("0".."4294967294"). It is a CONSERVATIVE protector for the lowered
	// `arr.push(x)` dense-append fold: the fold must not fire when a proto on the array's chain carries an
	// inherited indexed property (an inherited setter / non-writable index / data shadow would change
	// push's meaning), and no other in-mem bit records a named indexed entry. Set at the single append
	// choke point (objHashAfterAppend) whenever the appended key is an index string; NEVER cleared on
	// delete (a stale-set bit only costs the fold a real call — always sound). The fold's proto-chain
	// guard reads it on %Object.prototype% (the dense-element/length check covers %Array.prototype%).
	ObjHasIndexedEntry = 1 << 3
	// ObjDeferredNamespace marks a DEFERRED Module Namespace exotic — the object `import defer * as ns
	// from "m"` binds. It is always set together with ObjModuleNamespace (a deferred namespace is a
	// namespace), and it never clears: it records the spec's [[Deferred]] slot, which stays true for the
	// object's whole life. It has two effects, both in the namespace MOP: any operation naming a key
	// that is not "symbol-like" (a Symbol, or the string "then") first evaluates the module
	// synchronously (EnsureDeferredNamespaceEvaluation), and the object's own entries stay EMPTY —
	// except for its @@toStringTag "Deferred Module" — until that evaluation happens.
	ObjDeferredNamespace = 1 << 4
	// ObjIterReturnDefined is the in-mem MIRROR of vm.iterReturnDefined, parked on
	// %ArrayIteratorPrototype% (the anchor object the for-of entry guard already loads). It is set —
	// on %ArrayIteratorPrototype%, whichever of the three watched protos actually gained the
	// property — the moment a `return` property is defined on %ArrayIteratorPrototype%,
	// %Iterator.prototype% or %Object.prototype%, at the same single append choke point
	// (objHashAfterAppend) that latches the Go bool, and it is NEVER cleared (a stale-set bit only
	// costs the guard a service call — always sound). It exists because the lowered for-of ENTRY
	// guard reproduces forOfArrayFastEligible inline and cannot read a Go field: a reachable
	// `return` is the one thing that revokes the fast path's right to skip IteratorClose.
	// Set together with the bool, so bit-clear ⇒ !vm.iterReturnDefined.
	ObjIterReturnDefined = 1 << 5
	// ObjForOfProtoPatched is the in-mem MIRROR of vm.forOfProtoPatched, parked on
	// %ArrayIteratorPrototype% alongside ObjIterReturnDefined (the same anchor object the for-of entry
	// guard already loads). It is set the moment ANYTHING could have made %Array.prototype%[@@iterator]
	// or %ArrayIteratorPrototype%.next no longer the pristine intrinsic function — a value write
	// landing on either watched entry, an accessor conversion (defineAccessor), or a delete anywhere on
	// %Array.prototype%/%ArrayIteratorPrototype% (which can tombstone/shift the watched entry directly,
	// or trigger a compaction that silently slides an unrelated survivor into the watched storage
	// offset) — and it is NEVER cleared: a later restore to the intrinsic value just leaves the guard on
	// the (correct) slow path forever, the same one-way-conservative shape as ObjHasIndexedEntry. It
	// exists because the lowered for-of ENTRY guard reproduces forOfArrayFastEligible inline and cannot
	// read a Go field, or re-run the two intrinsicDataEntryIs probes it replaces.
	// Set together with the bool, so bit-clear ⇒ !vm.forOfProtoPatched.
	//
	// The Map for-of guard uses the SAME two bits on its own anchor, the recorded
	// %MapIteratorPrototype% (ForOfMapIterProtoID): ObjForOfProtoPatched there mirrors
	// vm.forOfMapProtoPatched (%Map.prototype%[@@iterator] / %MapIteratorPrototype%.next, the same
	// invalidation list over those two objects), and ObjIterReturnDefined the shared iterReturnDefined.
	ObjForOfProtoPatched = 1 << 6

	// The TypedArray getter protector: native code reads a fixed-length view's `length`, `byteLength`,
	// `byteOffset` and `buffer` from its slots only while the lookup provably ends at the intrinsic
	// %TypedArray%.prototype getter. ObjTAKindProto
	// marks each Int8Array.prototype … BigUint64Array.prototype and ObjTAProto each %TypedArray%.prototype
	// (set once installed, never cleared). ObjTALengthShadowed is set-only, on a typed array or either kind
	// of prototype, when an own one of those keys appears, changes or goes away there -- or a kind prototype is
	// reparented (vm.noteTALength). The read requires the instance and its prototype unshadowed, that
	// prototype a kind prototype, and ITS prototype -- which reparenting would have shadowed -- unshadowed.
	ObjTALengthShadowed = 1 << 7
	ObjTAKindProto      = 1 << 8
	ObjTAProto          = 1 << 9
	// ObjWatched marks an intrinsic object whose own entries a protector latch watches (%Array.prototype%,
	// %ArrayIteratorPrototype% -- the for-of fast path's probes): set once at install, never cleared. The
	// lowered in-place store refuses such a receiver and takes the service, so every write there reaches
	// the Go choke point (setEntryValue) that latches the protector. Without it a Number stored inline
	// into a possibly-tenured receiver -- `%ArrayIteratorPrototype%.next = 5` -- bypassed the latch, and
	// the for-of fast path ran where the protocol throws.
	ObjWatched = 1 << 10
	// ObjAppendProto marks an object that some cache has recorded as a link of a receiver's prototype
	// chain: a [[Get]] chain arm (ICChainTokOff) or a forwarded global read (vm.watchForGlobals); never
	// cleared. While it is set, giving the object any new property or a new prototype bumps the chain
	// epoch, which retires every chain arm that could have read the name as absent there.
	ObjAppendProto = 1 << 11
	// ObjFuncIDShift: a JavaScript function object's flags carry, from this bit up, its flat function id
	// plus one (0 = not recorded: an id past ObjFuncIDMax, or a function made elsewhere), set at birth and
	// never changed, so a call reaches the callee's native function table entry from the function
	// object alone, without the FuncCell. No flag mask covers these bits.
	ObjFuncIDShift = 12
	ObjFuncIDMax   = 1<<(32-ObjFuncIDShift) - 2
	// ObjNamesShift: a plain object's flags (ObjInternalOff 0, so never a function id) may carry, from
	// this bit up, a summary of its own names: the count it was taken at in the ObjNamesStampBits bits,
	// then a bit per name (ObjNamesBit). A [[Get]] walk that misses a key on an object of fewer than
	// ObjNamesMax entries takes it, and a later walk skips the object's entries for a key whose bit it
	// lacks while the count still matches. An append changes the count; every path that lowers the count
	// or renames entries (heap.ForgetNames) clears the summary first, so a stale one never matches.
	ObjNamesShift     = ObjFuncIDShift
	ObjNamesStampBits = 4
	ObjNamesMax       = 1 << ObjNamesStampBits
	ObjNamesBitsShift = ObjNamesShift + ObjNamesStampBits
	ObjNamesMask      = ^uint32(1<<ObjNamesShift - 1)

	// Extension cell body.
	ExtNextOff    = 0 // u32: next extension cell ref (0 = end of chain)
	ExtHashOff    = 4 // u32: in an object's FIRST extension cell, its property hash index (TagPropHash), 0 = none
	ExtEntriesOff = 8 // first entry
	ExtBodySize   = ExtEntriesOff + ExtProps*PropEntrySize

	// Property attribute flags (the u32 at PropFlagsOff) — the JS property descriptor's boolean
	// attributes. With these every entry carries its own writable/enumerable/configurable, so
	// `delete` can honor non-configurable and Object.defineProperty can set them. The accessor
	// bit marks a getter/setter property (its value box holds the accessor functions). The private
	// bit marks a class private element (`#x`): it shares the entry chain but is invisible to every
	// public operation and is keyed by an unforgeable compile-time name (see vm/private.go). 27 bits spare.
	PropWritable     = 1 << 0 // the value may be reassigned
	PropEnumerable   = 1 << 1 // the property shows up in for-in / Object.keys
	PropConfigurable = 1 << 2 // the property may be deleted or redefined
	PropAccessor     = 1 << 3 // an accessor (get/set) property, not a data property
	PropPrivate      = 1 << 4 // a class private element (`#x`): not a normal property, never enumerated
	// PropDeleted marks a TOMBSTONED entry of a hash-indexed object: deleteProp on a big object
	// clears the value and sets this bit instead of shifting every later entry down (and rebuilding
	// the index). The name stays intact so the lowered tiers' content-compare scans still terminate
	// on it — their found-arms route a deleted match to the value-service, whose VM lookup skips
	// tombstones (forEachEntry). Small (index-less) objects never tombstone; they keep the bounded
	// order-preserving shift, so a tombstone only ever exists alongside a property index (or after
	// one was dropped/rebuilt). Compaction rewrites the entries densely when tombstones pile up.
	PropDeleted = 1 << 5

	// DefaultDataAttrs is the attribute set of an ordinary property created by assignment or an
	// object literal: writable, enumerable, configurable (a plain data property).
	DefaultDataAttrs = PropWritable | PropEnumerable | PropConfigurable

	// Value-box cell body: one tagged Value ([2]uint64).
	BoxBodySize = 16
)

// ── closure context layout (docs/72) ────────────────────────────────────────────
// A TagContext cell holds the captured bindings of one scope activation: the enclosing context
// (0 at the outermost), the slot count, then one tagged Value per slot. A closure keeps the context
// it was born in at FuncUpvalsOff.
const (
	CtxParentOff = 0 // u32: the enclosing context's ref (0 = none)
	CtxLenOff    = 4 // u32: the slot count
	CtxSlotsOff  = 8 // slot i is the 16-byte tagged Value at CtxSlotsOff + 16i
)

// CtxSlotOff is slot i's offset in a context cell's body.
func CtxSlotOff(i uint16) int { return CtxSlotsOff + 16*int(i) }

// CtxBodySize is the body size of a context of n slots.
func CtxBodySize(n uint16) uint32 { return CtxSlotsOff + 16*uint32(n) }

// ── function heap layout ────────────────────────────────────────────────────────
// A function is an exotic OBJECT: its value payload is a Ref to an ordinary object cell
// (so it has property storage — a callable object) whose ObjInternalOff points to a
// function cell. The function cell carries the [[Call]] data — a kind tag and a target:
// for a host function the target indexes the VM's host-function table, for a JS function
// the artifact's FuncProto table (the code). The same internal-cell mechanism serves every
// exotic (array elements, boxed primitives, …); a function is the [[Call]] case.
const (
	FuncKindHost uint32 = 0 // target → VM host-function table index
	FuncKindJS   uint32 = 1 // target → artifact FuncProto index

	FuncKindOff   = 0 // u32: FuncKindHost | FuncKindJS
	FuncTargetOff = 4 // u32: host-func index or FuncProto index
	// FuncHomeOff is the [[HomeObject]] — the object a class method/constructor was defined on
	// (the class prototype for instance members, the constructor object for static members). 0 =
	// none (plain functions). `super.x` resolves on HomeObject.[[Prototype]]; it must travel with
	// the function value because the engine has no closures to capture it. Alloc zeroes the body,
	// so non-class functions get 0 for free.
	FuncHomeOff = 8 // u32: [[HomeObject]] object ref (0 = none)
	// FuncFastDataOff is, in a host function's cell, which runs no script and so has no home object,
	// the data its native kernel reads (an embedder's fast path, js.FastPath): an array's ref, traced
	// as the home object is.
	FuncFastDataOff = FuncHomeOff
	// FuncUpvalsOff is the closure's captured environment — a ref to a dense array of value-box refs
	// (TagBox cells), one per upvalue, in the FuncProto's Upvalues order. 0 = a non-closure (a function
	// that captures nothing). A free-variable read/write in the body dereferences upvalues[i]; the boxes
	// are shared with the defining frame, so a captured variable's mutations are visible across the
	// closure. Alloc zeroes the body, so a non-closure gets 0 for free. A closure whose proto
	// UsesContext holds its creation context (a TagContext) here instead (docs/72).
	FuncUpvalsOff = 12 // u32: ref to the upvalue box-ref array or the context (0 = none)
	// FuncFlagsOff holds host-function flags (no outgoing refs, so the collector ignores it). Default 0
	// preserves the legacy "every host function is constructable" behavior; FuncFlagNonCtor marks the
	// builtins that are NOT constructors (methods, statics, getters, global functions) so `new` on them
	// throws. JS functions take a separate construct path and leave this 0.
	FuncFlagsOff = 16 // u32: host-function flag bits (FuncFlagNonCtor)
	// FuncEnvOff / FuncPrivEnvOff are the captured environments for the direct-eval subsystem (direct eval): the defining LexEnv (a TagEnv ref) and PrivateEnvironment, recorded when
	// an env-participating closure is built so an escaping closure keeps its lexical state alive. 0 =
	// none unless the closure participates. The collector traces both.
	FuncEnvOff     = 20 // u32: captured defining-LexEnv ref (TagEnv; 0 = none)
	FuncPrivEnvOff = 24 // u32: captured PrivateEnvironment ref (0 = none)
	// FuncBuiltinsOff is a Python function's builtins, taken when it was made (docs/56 §7.96): the
	// dict's ref, 0 for the builtins module's. JS functions leave it 0. 8+32 bytes round to the same
	// 40-byte cell as 8+28 did.
	FuncBuiltinsOff = 28 // u32: captured builtins dict ref (0 = the builtins module's)
	FuncBodySize    = 32

	FuncFlagNonCtor uint32 = 1 // bit 0: this host function has no [[Construct]] — `new` on it throws
	// FuncFlagNativeShift is where a host function's native builtin sits in its flags (docs/69): the
	// top 12 bits hold its kernel (jitcore.HandKernel) plus one, which the call kernel enters in place
	// of the Go builtin; 0 is none. FuncFlagNativeMask is those bits shifted down.
	FuncFlagNativeShift = 20
	FuncFlagNativeMask  = 1<<(32-FuncFlagNativeShift) - 1
	// FuncFlagCtorCapShift is where a JS function's instance capacity sits in its flags (the byte a
	// host function keeps its native builtin in): the direct capacity a construct gives its instances
	// (PlainCap of the properties its body stores into this), 0 until the first construct takes it.
	FuncFlagCtorCapShift = 24
	// FuncFlagRealmShift is where a host function's realm sits in its flags: bits 12 to 19 hold the
	// number of the realm it was made in (its [[Realm]]) plus one, 0 when that realm has no number of
	// its own (realmNoDirect), so the call path tells a same-realm call without walking.
	FuncFlagRealmShift = 12
	// FuncFlagLazyTail (JS functions, and host constructors a FunctionTemplate makes): the
	// own-property tail [prototype, (caller, arguments)] has
	// NOT been materialized yet — the object carries only [length, name], or nothing while those are
	// lazy too (FuncFlagLazyMeta). The property machinery
	// (ownEntry / forEachEntry) materializes it on first observation. Lets an ordinary closure that is
	// never `new`'d or reflected skip its ~224-byte .prototype object at birth (V8's lazy .prototype).
	FuncFlagLazyTail uint32 = 4 // bit 2
	// FuncFlagLazyMeta (JS functions only, bit 9): the own length and name, which lead its own
	// properties, have NOT been made yet — its FuncProto's ArgCount and Name say what they are. Set at the
	// birth of a function born with nothing else own (one neither a generator nor a class constructor),
	// in a LazyFuncObjBodySize cell; ownEntry materializes them on a lookup of either, and the paths
	// that list every own key before they do. A lazy tail comes after them, so it materializes them first.
	FuncFlagLazyMeta uint32 = 512
	// FuncFlagNotCtorMarked (bit 3) is never set: the private non-constructor marker (vm.notCtorKey) only
	// goes on bound functions, whose TagBound cell has no flags word. lowerConstructOrdinary still tests it.
	FuncFlagNotCtorMarked uint32 = 8
	// FuncFlagPromiseResolve and FuncFlagPromiseReject (bits 4 and 5) mark a realm's promise resolve and
	// reject host functions, the targets its promise resolving functions are bound over, as V8's
	// builtin ids name them: machine code runs those functions whatever realm made them.
	FuncFlagPromiseResolve uint32 = 16
	FuncFlagPromiseReject  uint32 = 32
	// FuncFlagFinallyValue (bit 6) marks a realm's Promise.prototype.finally value thunk host function
	// (the bound valueThunk / thrower), which machine code runs as a reaction's handler.
	FuncFlagFinallyValue uint32 = 64
	// FuncFlagDerivedChecked and FuncFlagDerivedEnter (JS derived constructors only, bits 7 and 8): its
	// first construct asked whether its baseline returns give the [[Construct]] result themselves
	// (markDerivedEnter), and the answer, which lets handConstruct enter it in machine code.
	FuncFlagDerivedChecked uint32 = 128
	FuncFlagDerivedEnter   uint32 = 256
	FuncFlagSelfThis       uint32 = 2 // bit 1: this host ctor creates its own `this` (OrdinaryCreateFromConstructor
	// after argument validation) — construct() must NOT pre-create it, so a throwing newTarget.prototype
	// getter runs only at the ctor's spec-correct step (DataView/Promise: after the offset / executor check).
	// FuncFlagBuiltinFrame (host functions only, bit 10): an engine builtin whose activation a stack trace
	// shows, as V8 shows a native builtin's frame ("at Array.map (<anonymous>)").
	FuncFlagBuiltinFrame uint32 = 1024
	// FuncFlagExitFrame (host functions only, bit 11): a builtin V8 runs as C++ or with no frame of its
	// own, which a legacy caller walk looks through to the JS frame below. V8 runs every other builtin
	// with a frame as a JS function, a strict one.
	FuncFlagExitFrame uint32 = 2048
)

// ── bound-function heap layout ─────────────────────────────────────────────────────
// A Function.prototype.bind result is a callable object whose internal cell (TagBound) holds
// the bound target, `this`, and leading arguments — the in-mem form of [[BoundTargetFunction]]
// / [[BoundThis]] / [[BoundArguments]]. A call reads them, prepends the bound args, and invokes
// the target with the bound this (no Go-side closure state). The this is a value box; the bound
// args are a dense elements cell with no array object around it (nothing can see it as one) —
// both ordinary mem cells, so the GC traces them.
const (
	BoundTargetOff = 0 // u32: the bound target function's object ref
	BoundThisOff   = 4 // u32: value-box ref holding the bound `this`
	BoundArgsOff   = 8 // u32: the bound arguments' TagElements cell ref
	BoundBodySize  = 12
)

// ── Arguments object heap layout ────────────────────────────────────────────────────
// An Arguments object is an ORDINARY object (proto = %Object.prototype%, NOT an array) whose
// ObjInternalOff points to a TagArguments cell. The cell brands it for Object.prototype.toString
// ("Arguments") and carries the [[ParameterMap]]: for a MAPPED (sloppy, simple-param) arguments
// object, paramBox[i] is the box ref that arguments[i] shares with the i-th formal parameter's
// binding — so reads/writes alias automatically through the shared box. paramBox[i] == 0 means
// index i is unmapped (a duplicate name shadowed later, or a delete/non-writable-redefine broke
// the link). mapCount == 0 is an UNMAPPED arguments object (strict, or a non-simple param list):
// the cell is a pure brand. The box refs are traced by the GC.
const (
	ArgsMapCountOff = 0 // u32: number of mapped index slots (0 = unmapped; cell is a pure brand)
	ArgsSlotsOff    = 4 // u32[mapCount]: paramBox[i] — shared box ref for mapped arguments[i] (0 = unmapped index)
)

// ArgsBodySize returns the TagArguments cell size for a given mapped-index count.
func ArgsBodySize(mapCount uint32) uint32 { return ArgsSlotsOff + mapCount*4 }

// ── accessor-property heap layout ──────────────────────────────────────────────────
// A getter/setter property's storage. When a property entry's flags include PropAccessor, its
// value ref points to a TagAccessor cell (not a value box) holding the getter and setter as two
// inline tagged Values (undefined when absent). A read invokes the getter with the receiver as
// this; a write invokes the setter.
const (
	AccessorGetterOff = 0  // tagged Value: the getter function (or undefined)
	AccessorSetterOff = 16 // tagged Value: the setter function (or undefined)
	AccessorBodySize  = 32
)

// ── array (elements) heap layout ──────────────────────────────────────────────────
// An array is an object whose ObjInternalOff points to an elements cell: a dense, growable
// vector of inline tagged Values indexed by array index. length is the live element count,
// capacity the allocated slots; growth reallocates a larger cell and repoints the object's
// internalRef (the array's object ref is stable, so identity is unaffected — the V8/Go-slice
// model). Slots are inline 16-byte Values, so arr[i] is a bounds-checked indexed load the
// lowered tiers can emit. An "array index" is an integer in [0, MaxArrayIndex] (2^32-1 is the
// length bound, not an index); other keys are ordinary named properties of the object.
const (
	ElemLengthOff = 0  // u32: live element count
	ElemCapOff    = 4  // u32: allocated slot count
	ElemFlagsOff  = 8  // u32: array-level flags (ArrayLengthNonWritable); [12,16) reserved
	ElemSlotsOff  = 16 // first element slot; each is a 16-byte Value
	ElemSlotSize  = 16

	// ArrayLengthNonWritable marks an array whose "length" property is non-writable (set by
	// Object.defineProperty(arr,"length",{writable:false}) / Object.freeze). Default 0 ⇒ writable.
	// This is the ONLY bit left in the flags word: the elements FORMAT moved into the cell header
	// (ElemFmt* below), and a length attribute is not a format.
	ArrayLengthNonWritable uint32 = 1 << 0

	// ElemSlot8Size is the packed slot stride: one raw f64 payload.
	ElemSlot8Size = 8
	// ElemSlots8Off — the packed payload vector starts 8 bytes into the slot region, NOT at
	// ElemSlotsOff. The 8-byte hole is deliberate and is what keeps the two formats readable by ONE
	// code path: a 16-byte slot's PAYLOAD lives at ElemSlotsOff + 16*i + 8, and with this padding a
	// packed payload lives at ElemSlotsOff + 8*i + 8 — the SAME displacement, differing only in the
	// SHIFT (4 vs 3). A reader therefore needs one address computation whose shift amount is a
	// loop-invariant read off the format code (which LICM hoists), instead of two separate arms with
	// their own guard chains, markers and clone bodies. Only the KIND differs structurally, and the
	// packed kind is a constant.
	ElemSlots8Off = ElemSlotsOff + 8

	MaxArrayIndex uint32 = 1<<32 - 2

	// MaxDenseElems bounds an array's dense backing vector (shared source of truth: internal/js/runtime's
	// array.go aliases this rather than keeping its own copy). A store at an index at or beyond this
	// ceiling is kept as an ordinary named property rather than grown into the dense cell — growing
	// to billions of slots would overflow ElemBodySize (capacity*16 wraps uint32) and corrupt memory.
	// Legitimate dense arrays never approach it; it only catches pathologically sparse indices like
	// `a[2**31] = 1`. Also the load-bearing bound behind hoist.go's packed dense-read address-proof
	// (PackedDenseReadAddrProof, internal/visa): an index a d3 seam has proven < length <= cap is
	// therefore < MaxDenseElems, so idx*8 cannot wrap 32 bits — the ONE fact that licenses an
	// absolute-base-pointer address fold instead of the general (bound-free) mod-2^32-wrapping one.
	MaxDenseElems = 1 << 24

	// MaxStringLength is the longest string in code units (V8's String::kMaxLength); a longer one is
	// a RangeError (vm/string_methods.go and the native builtins that birth strings).
	MaxStringLength = 1<<29 - 24
)

// ── the elements FORMAT discriminator ───────────────────────────────────
//
// THE FORMAT LIVES IN THE CELL HEADER, NOT IN THE BODY'S FLAGS WORD. It occupies the HIGH BYTE
// of mem.CellHeader.Aux — cell offset 3, i.e. bits 24..31 of the u32 "tag word" at cell offset 0
// (Tag | GCFlags<<8 | Aux<<16 on a little-endian target, which amd64 and arm64 both are).
//
// WHY THERE. Every consumer of an elements cell must already prove `Tag == TagElements`, and that
// proof is emitted as `load u32 [cell+0]; and 0xFF; cmp TagElements`. Widening the mask to
// ElemTagMask and the immediate to ElemTagWord(fmt) makes that SAME load, SAME and, SAME compare
// dispatch the format as well — so the format check costs nothing and, more importantly, admitting
// an Nth format costs the existing N−1 nothing. This is V8's arrangement: ElementsKind lives in the
// Map, so the map check an IC has to emit anyway validates shape and format together, and in Maglev
// the kind is a compile-time constant threaded into codegen rather than a runtime value.
//
// THE MASK EXCLUDES BYTE 1. mem.CellHeader.GCFlags (FlagRemembered) MUTATES at
// runtime, so it must never take part in an equality test. Byte 2 (Aux bits 0..7) is excluded too:
// it is the string layer's tri-state (StrAsciiMask). Aux is caller-defined per-cell scratch whose
// meaning is owned by the layer above and NAMESPACED BY TAG — StrAscii* only ever describes a
// TagString cell and ElemFmt* only ever a TagElements cell, so the two never meet on one cell. That
// is the contract, and it is why both may live in Aux at once.
//
// SINGLE SOURCE OF TRUTH: the format is NOT mirrored anywhere. There is no copy in the flags
// word (a stale header mirror has already cost this codebase a day). Every reader — the VM tier,
// both lowered tiers, and the collector — reads these bits and nothing else.
//
// ORDERING (V8's discipline, elements-kind.h): the codes are assigned so common predicates are
// MASK/RANGE tests rather than equality chains. Bit 0 is "holey", bit 1 is "unboxed 8-byte
// double". "Any 16-byte format" is therefore `code &^ ElemFmtHoleyBit == ElemFmtPacked`, i.e. one
// masked compare under ElemFmtByteFamily — which is exactly how the LICM d3 seam admits the packed
// and holey tagged populations with ONE test instead of two.
const (
	// ElemFmtPacked — 16-byte {kind,payload} slots, and every slot in [0, length) is a plain
	// KindNumber. V8's PACKED_ELEMENTS. This is the ZERO code, so a fresh Alloc-zeroed cell reads
	// packed (vacuously true when empty) — the same polarity the old ArrayElemsNotPacked bit had.
	ElemFmtPacked uint16 = 0
	// ElemFmtHoley — 16-byte slots that may hold something OTHER than a plain KindNumber somewhere
	// in [0, length): a hole (KindMissing), a promoted/attributed slot (KindElemDesc), or any other
	// kind. V8's HOLEY_ELEMENTS, and the TERMINAL code of the tagged family. NOTE the range: slots
	// in [length, cap) are uninitialized holes and say nothing about the code, so a reader keyed on
	// idx<cap (which the dense-read guard chain is, deliberately — INV-READ) must additionally prove
	// idx<length before trusting it.
	//
	// The holey bit is SET-ONLY, NEVER CLEARED, exactly like ObjHasIndexedEntry: any write that
	// cannot PROVE it stores a plain KindNumber in range sets it permanently. A stale SET only costs
	// a fast path its fire (always sound); a MISSED set would let a fast path read a heap ref as a
	// double, so every writer must set it — vm.setElemAt (the sole raw dense writer, which covers
	// holes / ElemDesc promotion / delete / length growth by construction), the lowered
	// array-literal fill, the lowered arr.push fold, and the lowered a[i]=x store. growElements
	// copies the code, so a realloc propagates it.
	ElemFmtHoley uint16 = 1
	// ElemFmtDouble — slots are 8-BYTE RAW f64 PAYLOADS with no kind word for indices [0, length).
	// V8's PACKED_DOUBLE_ELEMENTS. The kind is implied KindNumber for the whole live range, which is
	// what lets a reader address an element with a single scale-8 SIB byte (`movsd xmm,
	// [base+idx*8]`) where the 16-byte stride needs an explicit shl+add.
	// This is THE representation for an all-number array; the tagged codes are the fallback for
	// anything mixed or holey. There is no HOLEY_DOUBLE: a hole is not representable in it, so the
	// transition out is a widen (vm.unpack8), never a mark.
	//
	// THE CELL IS STILL ALLOCATED WITH 16-BYTE-PER-SLOT CAPACITY (ElemBodySize is unchanged), so
	// only the first cap*8 bytes are in use while packed and the rest is slack. That is deliberate
	// and load-bearing: UNPACKING IS THEN AN IN-PLACE, TOP-DOWN EXPANSION — no realloc, no new cell,
	// and no need to repoint the object's internalRef. vm.setElemAt gets an elements ref and no
	// object ref, so a transition that had to reallocate could not be performed at the one choke
	// point every VM-tier write goes through. It gives up halving the footprint but keeps the
	// cache-traffic win (8 bytes touched per element) and the addressing win.
	//
	// GC-LOAD-BEARING, unlike the holey bit: a double cell holds NO refs, so marking must NOT scan
	// it (f64 bits read as refs is catastrophic) and must still scan a 16-byte cell (missing one
	// drops live roots). The single dispatch site is vm.markInternalCell.
	ElemFmtDouble uint16 = 2

	// ElemFmtInt32 — slots are 8-BYTE payloads holding a SIGN-EXTENDED int32, no kind word, for
	// indices [0, length). V8's PACKED_SMI_ELEMENTS. Same stride and same in-place-widen story as
	// ElemFmtDouble; what differs is the DOMAIN of the payload bits, and that is the entire point.
	//
	// WHY THE PAYLOAD IS RAW INTEGER BITS AND NOT AN INT-EXACT f64: a reader of this format loads an
	// INTEGER, so the accumulator of a reduction over it can be an integer and the additions become
	// ASSOCIATIVE, which lets multiple accumulators be used (an f64 reduction is bound by serial FADD
	// latency, and no peephole can close that: the gap is REPRESENTATIONAL). An "int-exact f64"
	// variant would still load f64 bits, so every use would pay a convert first.
	//
	// NOT YET PRODUCED OR CONSUMED. No cell is ever stamped with this code, so every existing
	// format gate is unreachable for it and this constant is inert by construction — deliberately,
	// mirroring how KindSmi landed. Before a producer exists, the ~42 sites that test
	// ElemFmtDoubleBit / packed8 / ElemTagMaskStride / ElemFmtByteFamily must each decide whether
	// they mean "8-byte stride" (which this shares) or "f64 payload" (which it does NOT) — the two
	// have been the same thing so far, and every one of them is a cross-domain miscompile if it
	// guesses. ElemTagMaskStride in particular keeps only ElemFmtDoubleBit today, so an int cell
	// would NOT match the 8-byte arm and would be read at the 16-byte stride.
	ElemFmtInt32 uint16 = 4

	ElemFmtHoleyBit  uint16 = 1 // bit 0: may hold a non-plain-number in [0, length)
	ElemFmtDoubleBit uint16 = 2 // bit 1: the unboxed 8-byte double family
	ElemFmtIntBit    uint16 = 4 // bit 2: the unboxed 8-byte INTEGER family (payload is an int32)
	// ElemFmtStrideBits — the family bits that mean "8-BYTE payloads" rather than 16-byte slots.
	// A gate asking about STRIDE must test against this; a gate asking about the payload's DOMAIN
	// must test the individual bit. Unused until a producer exists; named now so the audit above
	// has something to convert each site TO.
	ElemFmtStrideBits uint16 = ElemFmtDoubleBit | ElemFmtIntBit
	ElemFmtCount             = 5 // codes assigned so far; 3 ("holey double") and 5-7 are unused

	ElemFmtAuxShift        = 8      // bit position of the code inside CellHeader.Aux
	ElemFmtAuxMask  uint16 = 0xFF00 // the Aux bits the format owns (the high byte)
	ElemFmtByteOff         = 3      // CELL offset (not body offset) of the format byte
	ElemFmtTagShift        = 24     // bit position of the code inside the u32 tag word at cell offset 0
)

// The format gate comes in TWO shapes, and which one is cheaper depends on whether the consumer
// already had to prove the TAG at that point. Both were emitted:
//
//   - TAG-WORD gate, `loadU32(cell,0) & ElemTagMaskStride == ElemTagWord(fmt)`. For a consumer that
//     must prove `Tag == TagElements` anyway, this is FREE: the load, the AND and the compare were
//     already there and only the two immediates change, so the separate elements-flags load and bit
//     test disappear outright.
//   - FORMAT-BYTE gate, `loadU8(cell, ElemFmtByteOff) & <mask> == <want>`. For a consumer that has
//     ALREADY proven the tag — the LICM d3 seam, which is only reachable after a clean original
//     iteration and whose kill-class gate bars any inline writer — masking the tag back in is pure
//     cost: the mask has to be materialized and round-tripped through a window slot. Reading the one
//     byte instead is the same instruction count as the flags-word equality it replaces, AND it
//     makes the family predicate a `test r/m32, 0xFE; jz` (V8's IsFastElementsKind range check),
//     which is what makes admitting the Nth format cost the existing N−1 exactly zero.
//
// Byte 1 (GCFlags) is out of the tag-word mask on purpose: those bits MUTATE at runtime and cannot
// take part in an equality test. Byte 2 (Aux low) is the string layer's and is masked out too.
const (
	// ElemTagMaskStride keeps the tag byte and the FAMILY bit: one compare answers the two-way
	// stride question ("8-byte payloads or 16-byte slots?") every unspecialized dense path asks, and
	// a cell that is not TagElements at all matches neither arm's constant.
	// The mask keeps BOTH stride bits, not just ElemFmtDoubleBit, and that is load-bearing rather
	// than tidy. The gate is THREE-way: match the double want -> 8-byte arm; else match the packed
	// want -> 16-byte arm; else fall to the service. With only DoubleBit masked in, an
	// ElemFmtInt32 cell (code 4, bit 1 CLEAR) masks to exactly TagElements|0 == the PACKED want, so
	// it would match the 16-byte arm and be read at the wrong stride — a silent miscompile the
	// moment anything produces that format. Keeping IntBit makes it mask to TagElements|(4<<24),
	// which matches NEITHER want, so it falls to the service: slow, correct, and the state an
	// unrecognised format is supposed to land in. Inert until a producer exists, since bit 2 is
	// clear in every code assigned today.
	ElemTagMaskStride uint32 = 0xFF | uint32(ElemFmtStrideBits)<<ElemFmtTagShift
	// ElemTagMaskCode keeps the tag byte and the WHOLE format code, HOLEY BIT INCLUDED — the
	// strictest tag-word gate, for a consumer that needs the PACKED codes' content invariant and not
	// just their stride. `& ElemTagMaskCode == ElemTagWord(ElemFmtPacked)` is true only of code 0,
	// which says "every slot in [0, length) is a plain KindNumber": no hole, no KindElemDesc, no ref.
	// `== ElemTagWord(ElemFmtDouble)` is true only of code 2, which says the same by construction.
	//
	// THE HOLEY BIT IS THE DIFFERENCE BETWEEN A LEGAL BULK MOVE AND A MISCOMPILE, which is why this
	// mask exists next to the stride one rather than instead of it. A reader (lowerGetIndex,
	// arrayPopFold) only needs the stride, and re-examines the one slot it touches. A BULK operation
	// — Array.prototype.shift's move-down — touches every slot in [0, length) and cannot afford a
	// per-slot test, so it needs the invariant up front: a hole among them would be a
	// HasProperty(O, i) that consults the PROTOTYPE (`Array.prototype[1]="P"` makes the shifted value
	// "P", not a hole), and a KindElemDesc among them would be a getter to invoke or a
	// non-configurable slot whose delete THROWS. Code 0 and code 2 rule both out by definition; code
	// 1 (holey tagged) rules out neither, and ElemTagMaskStride admits it.
	ElemTagMaskCode uint32 = 0xFF | 0xFF<<ElemFmtTagShift
	// ElemFmtByteExact — no masking: the format byte must equal one code exactly. Used by a clone
	// body specialized to a single format, where an unknown or future code must decline.
	ElemFmtByteExact uint16 = 0xFF
	// ElemFmtByteFamily — drop the holey bit, so `& ElemFmtByteFamily == ElemFmtPacked` admits BOTH
	// 16-byte codes in ONE test. A mask against ZERO is exactly what x86's `test` reports, so this
	// folds to two instructions; an equality chain would have cost one more test per admitted code.
	// Fail-safe: any code outside {ElemFmtPacked, ElemFmtHoley} has a bit outside the mask and fails.
	ElemFmtByteFamily uint16 = 0xFF &^ ElemFmtHoleyBit
)

// ElemTagWord is the tag-word value a cell of the given format compares equal to under ElemTagMask
// (or, for a family gate, under ElemTagMaskFamily with the family's base code).
func ElemTagWord(fmt uint16) uint32 { return uint32(TagElements) | uint32(fmt)<<ElemFmtTagShift }

// ElemAux is the CellHeader.Aux value carrying the given format code.
func ElemAux(fmt uint16) uint16 { return fmt << ElemFmtAuxShift }

// ElemFmtOf extracts the format code from a CellHeader.Aux word.
func ElemFmtOf(aux uint16) uint16 { return aux >> ElemFmtAuxShift }

// ElemBodySize is the elements-cell body size for capacity slots.
func ElemBodySize(capacity uint32) uint32 { return uint32(ElemSlotsOff) + capacity*ElemSlotSize }

// TagFnMeta cell body — the per-module function-meta table (published at Artifact.FnMetaConst,
// built by vm.buildConsts): the canonical interned refs an inline function birth (lowerMakeFunc)
// stamps into a fresh function object. A fixed head of 6 property-key refs, then one .name ref
// per artifact function, indexed by function index. Every ref is a pinned interned string
// (internPropKey), identical to the VM tier's memoized key refs, so cross-tier ref-equality
// property scans agree. The cell is pinned and untraced.
const (
	FnMetaKeyLength      = 0  // u32: interned "length"
	FnMetaKeyName        = 4  // u32: interned "name"
	FnMetaKeyPrototype   = 8  // u32: interned "prototype"
	FnMetaKeyConstructor = 12 // u32: interned "constructor"
	FnMetaKeyCaller      = 16 // u32: interned "caller"
	FnMetaKeyArguments   = 20 // u32: interned "arguments"
	FnMetaNamesOff       = 24 // numFuncs × u32: fn i's interned .name ref
)

// FnMetaBodySize is the fn-meta cell body size for numFuncs functions.
func FnMetaBodySize(numFuncs int) uint32 { return uint32(FnMetaNamesOff) + uint32(numFuncs)*4 }

// TagArrayDict is an array's DICTIONARY (sparse) element store — a NumberDictionary (open-addressing hash
// table index→value), used when an array is too sparse for the dense TagElements vector (V8's dictionary
// elements). The object's internal ref points at EITHER a TagElements (dense) or a TagArrayDict (sparse).
// The header deliberately overlays TagElements's `length` (offset 0) and array-level `flags` (offset 8) so
// arrayLength / length-writability reads work from either tag; the other two words are dict-specific. Each
// bucket is 32 bytes: key(u32) + state(u32: empty/live/tombstone) + value(16B Value) + attr flags(u32) + pad.
const (
	ADLengthOff  = 0  // u32: array logical length (SHARED offset with ElemLengthOff)
	ADUsedOff    = 4  // u32: live (non-tombstone) entry count
	ADFlagsOff   = 8  // u32: array-level flags (SHARED offset with ElemFlagsOff — ArrayLengthNonWritable)
	ADCapOff     = 12 // u32: bucket count (a power of two)
	ADBucketsOff = 16 // first bucket
	ADBucketSize = 32

	ADKeyOff   = 0  // within a bucket: u32 array index
	ADStateOff = 4  // within a bucket: u32 slot state
	ADValueOff = 8  // within a bucket: 16-byte Value
	ADFlagOff  = 24 // within a bucket: u32 element attribute flags; [28,32) pad

	ADStateEmpty uint32 = 0
	ADStateLive  uint32 = 1
	ADStateTomb  uint32 = 2
)

// ADBodySize is the dictionary-cell body size for cap buckets.
func ADBodySize(cap uint32) uint32 { return uint32(ADBucketsOff) + cap*uint32(ADBucketSize) }

// TagPropHash is an object's property-name→entry hash INDEX: an open-addressing (linear-probe) table
// that maps an interned name ref to the (cell ref, body offset) location of that property's entry
// ({name, value, flags}) in the object's direct block / extension chain. It accelerates ownEntry for large objects
// (the global object, big prototypes) — the entries themselves stay in place, so the lowered fast
// paths are untouched; only the VM-tier scan consults the index. The object's first extension cell points
// at it via ExtHashOff (0 = none); an object holds an index only past PropHashThreshold entries, more
// than any direct block, so it always has that cell. A property delete SHIFTS entries (compacting), invalidating the stored offsets, so delete
// rebuilds the index — which means the table never holds tombstones between rebuilds: a bucket is either
// empty (nameRef == 0, the null ref, never a valid interned name) or live. All storage is in vm.mem.
const (
	PHCapOff     = 0  // u32: bucket count (a power of two)
	PHUsedOff    = 4  // u32: occupied bucket count (incl. stale slots of re-added names; reset on rehash)
	PHTombsOff   = 8  // u32: tombstoned (PropDeleted) entries in the object's chain — the compaction trigger
	PHBucketsOff = 12 // first bucket
	PHBucketSize = 12 // per bucket: nameRef(u32) + entryCell(u32) + entryBodyOff(u32)

	PHNameOff = 0 // within a bucket: u32 interned name ref (0 = empty bucket)
	PHCellOff = 4 // within a bucket: u32 ref of the cell (object or extension) holding the entry
	PHEOff    = 8 // within a bucket: u32 body offset of the entry within that cell
)

// PHBodySize is the property-hash cell body size for cap buckets.
func PHBodySize(cap uint32) uint32 { return uint32(PHBucketsOff) + cap*uint32(PHBucketSize) }

// TagInternHash is the property-name intern table's content-hash→ref INDEX: an open-addressing
// (linear-probe) table mapping a string's content hash to its canonical interned ref, so internPropKey
// is O(1) instead of an O(intern-count) linear scan that ReadString+strcmp's every entry. Each bucket
// caches the content hash (like a Go map's tophash) so a probe rejects on an int compare and only
// confirms a hash HIT with a single strcmp — two distinct texts can share a hash, so the confirm is
// required for soundness. The intern ref-list (TagInternTable) stays authoritative (GC roots +
// rehash source); this is a pure accelerator. Insert-only (interned names are never removed), so a
// bucket is either empty (ref == 0, the null ref, never a valid interned string) or live — no tombstones.
const (
	IHCapOff     = 0 // u32: bucket count (a power of two)
	IHUsedOff    = 4 // u32: live entry count
	IHBucketsOff = 8 // first bucket
	IHBucketSize = 8 // per bucket: hash(u32) + ref(u32)

	IHHashOff = 0 // within a bucket: u32 cached content hash
	IHRefOff  = 4 // within a bucket: u32 interned string ref (0 = empty bucket)
)

// IHBodySize is the intern-hash cell body size for cap buckets.
func IHBodySize(cap uint32) uint32 { return uint32(IHBucketsOff) + cap*uint32(IHBucketSize) }

// A TagProxy cell is a Proxy's [[ProxyTarget]] + [[ProxyHandler]] (both object-cell refs). A handler
// ref of 0 marks a revoked proxy (every trap then throws). The proxy object wraps as KindFunction
// when its target is callable, else KindObject — so typeof / IsFunction / call dispatch agree.
const (
	ProxyTargetOff  = 0 // u32: [[ProxyTarget]] object ref
	ProxyHandlerOff = 4 // u32: [[ProxyHandler]] object ref (0 == revoked)
	ProxyBodySize   = 8
)

// A TagElemDesc cell is a promoted array element: its value plus the property attribute flags
// (PropWritable|PropEnumerable|PropConfigurable). The dense-store counterpart of a named property's
// value box + per-entry flags. A KindElemDesc slot's word[1] points here.
const (
	ElemDescValueOff = 0  // tagged Value (16 bytes): the element's data value
	ElemDescFlagsOff = 16 // u32: attribute flags
	ElemDescBodySize = 20
)

// NewObject boxes a heap object reference: a mem offset to the object's cell.
func NewObject(ref uint32) Value { return Value{KindObject, uint64(ref)} }

// IsObject reports whether v is a heap object.
func (v Value) IsObject() bool { return v.Kind == KindObject }

// NewFunction boxes a function reference: a mem offset to its (callable) object cell, whose
// internal-data cell holds the [[Call]] target. The KindFunction tag drives fast typeof/call
// dispatch; the underlying cell is an ordinary object, so a function carries properties.
func NewFunction(ref uint32) Value { return Value{KindFunction, uint64(ref)} }

// IsFunction reports whether v is callable.
func (v Value) IsFunction() bool { return v.Kind == KindFunction }

// IsObjectLike reports whether v references an object cell — a plain object or a function
// (an exotic object). Both carry property storage and an internal-data slot, so property
// access and the GC tracer treat them the same; only the value tag (for typeof/call) differs.
func (v Value) IsObjectLike() bool { return v.Kind == KindObject || v.Kind == KindFunction }

// NewSymbol boxes a symbol reference: a mem offset to its TagSymbol cell. Identity is the ref.
func NewSymbol(ref uint32) Value { return Value{KindSymbol, uint64(ref)} }

// IsSymbol reports whether v is a symbol.
func (v Value) IsSymbol() bool { return v.Kind == KindSymbol }

// Missing builds the internal not-found-global sentinel a native/emulator global read
// returns for an unbound name: word[1] carries the name's heap-string ref so the post-check
// can name the ReferenceError. Never a real JS value — see KindMissing.
func Missing(nameRef uint32) Value { return Value{KindMissing, uint64(nameRef)} }

// IsMissing reports whether v is the internal not-found-global sentinel (KindMissing).
func (v Value) IsMissing() bool { return v.Kind == KindMissing }

// Hole is the array elision / empty-slot sentinel — a TRUE hole, distinct from a present undefined. It
// reuses KindMissing (never a real JS value): an array read converts it to undefined, while
// HasProperty and enumeration skip it (so `1 in [,,]` is false and forEach does not visit it).
var Hole = Value{KindMissing, 0}

// Number boxes a float64. Any NaN is canonicalized to a single bit pattern.
func Number(f float64) Value {
	if math.IsNaN(f) {
		return Value{KindNumber, canonicalNaN}
	}
	return Value{KindNumber, math.Float64bits(f)}
}

// NumberFromBits is Number for a value that is ALREADY in a general register as raw f64 bits — the
// shape every native return takes, where the bits arrive from a window slot.
//
// It avoids Number's two GP<->XMM domain crossings: Float64frombits moves the bits into an XMM
// register purely so math.IsNaN can run UCOMISD on them, and the result is then written back out
// through memory. A disassembly of the return path also showed the 16-byte result slot ZEROED
// TWICE and then reloaded by a 16-byte load that overlaps both a 16-byte and an 8-byte store, which
// store-to-load forwarding cannot satisfy on Skylake — so that reload stalls until both stores
// reach L1D.
//
// `b<<1 > 0xFFE0000000000000` is exactly "exponent all ones AND mantissa non-zero" for both signs,
// i.e. bit-identical to math.IsNaN, and it stays in GP registers throughout. Kept ADDITIVE:
// value.Number is untouched, so nothing that currently calls it changes behaviour.
func NumberFromBits(b uint64) Value {
	if b<<1 > 0xFFE0000000000000 {
		return Value{KindNumber, canonicalNaN}
	}
	return Value{KindNumber, b}
}

// Smi boxes an int32 as the small-integer fast-path representation of a JS number (see KindSmi). The
// value is sign-extended into word[1], so native code can read the full 64-bit word as a signed integer.
func Smi(n int32) Value { return Value{KindSmi, uint64(int64(n))} }

// IsSmi reports whether v is the small-integer representation.
func (v Value) IsSmi() bool { return v.Kind == KindSmi }

// SmiVal returns the int32 value of a KindSmi (meaningless for any other kind; callers guard with IsSmi).
func (v Value) SmiVal() int32 { return int32(v.Payload) }

// SmiToNumber canonicalizes a KindSmi to its identical KindNumber float64; a passthrough for any other
// kind. This is the value-layer form of the OpI32ToF widen the lowering inserts at every Smi-domain
// boundary — it lets any path that might receive a Smi normalize it before an operation that does not yet
// special-case KindSmi. Always lossless (every int32 is an exact float64).
func (v Value) SmiToNumber() Value {
	if v.Kind == KindSmi {
		return Number(float64(v.SmiVal()))
	}
	return v
}

// Bool boxes a Go bool as a JS boolean (payload 0/1).
func Bool(b bool) Value {
	if b {
		return True
	}
	return False
}

// IsBool reports whether v is a boolean.
func (v Value) IsBool() bool { return v.Kind == KindBool }

// IsNumber reports whether v is a JS number — either the float64 representation (KindNumber)
// or the small-integer representation (KindSmi). Both denote a JS number; callers that then
// want the float64 value use Number(), which coerces a Smi losslessly.
func (v Value) IsNumber() bool { return v.Kind == KindNumber || v.Kind == KindSmi }

// Number returns the float64 value of a JS number. For KindNumber it reinterprets word1's
// float bits; for KindSmi it widens the int32 (every int32 is an exact float64, so this is
// lossless). Only meaningful when IsNumber. The KindSmi branch is dead until a producer makes
// heap-resident Smis, and predicts perfectly (KindSmi != 0), so the float path is unaffected.
func (v Value) Number() float64 {
	if v.Kind == KindSmi {
		return float64(int32(v.Payload))
	}
	return math.Float64frombits(v.Payload)
}

// NewString boxes a heap string reference: a mem offset to the string's cell. ref is
// a mem.Ref (uint32); value does not import mem, so the bridge is by plain offset.
func NewString(ref uint32) Value { return Value{KindString, uint64(ref)} }

// IsString reports whether v is a heap string (the only heap kind today; this
// generalizes to IsObject once other object kinds exist).
func (v Value) IsString() bool { return v.Kind == KindString }

// Ref returns the heap offset of a string/object value. Only meaningful when
// IsString (or, later, IsObject).
func (v Value) Ref() uint32 { return uint32(v.Payload) }

// StringConst is a compile-time placeholder for a string literal. It carries an index
// into the artifact's Strings pool, not a live heap Ref — heap refs only exist after a
// program is loaded into a Memory. The loader resolves each StringConst to a real
// string Value (via NewString) by allocating the bytes.
// NewBigInt boxes a BigInt reference (a mem offset to its TagBigInt cell).
func NewBigInt(ref uint32) Value { return Value{KindBigInt, uint64(ref)} }

// IsBigInt reports whether v is a BigInt.
func (v Value) IsBigInt() bool { return v.Kind == KindBigInt }

// BigIntConst / IsBigIntConst / BigIntConstIndex mirror the StringConst placeholder: a compile-time
// BigInt literal carrying a BigInts-pool index until the loader materializes a heap TagBigInt cell.
func BigIntConst(idx uint32) Value { return Value{KindBigIntConst, uint64(idx)} }

// TagHandlers record format — the try-handler stack (vm/handler.go). Shared with the compile
// layer: the INLINE push writes a record with plain stores (the grow path stays a
// service), so the field offsets and the finally flag are part of the lowered ABI.
const (
	HdlrFrameOff    = 0  // u32: the frame the try lives in (the unwind target)
	HdlrFuncOff     = 4  // u32: that frame's packed (module, index) func ref
	HdlrCatchPCOff  = 8  // u32: catch/finally-block offset, entry-relative
	HdlrCatchRegOff = 12 // u32: bind register; bit 31 = finally (HandlerFinallyBit)
	HandlerRecSize  = 16

	HandlerFinallyBit uint32 = 1 << 31
)

func (v Value) IsBigIntConst() bool      { return v.Kind == KindBigIntConst }
func (v Value) BigIntConstIndex() uint32 { return uint32(v.Payload) }

func StringConst(idx uint32) Value { return Value{KindStringConst, uint64(idx)} }

// IsStringConst reports whether v is a compile-time string-literal placeholder.
func (v Value) IsStringConst() bool { return v.Kind == KindStringConst }

// StringConstIndex returns the Strings-pool index of a StringConst placeholder. Only
// meaningful when IsStringConst.
func (v Value) StringConstIndex() uint32 { return uint32(v.Payload) }

// ToNumber applies JS ToNumber to a primitive value (number, boolean, null,
// undefined): number→itself, true→1, false/null→0, undefined→NaN. It does NOT handle
// strings — those require reading the heap, so the VM resolves a string to a number
// before delegating here; a string/object reaching this returns NaN.
func ToNumber(v Value) float64 {
	switch v.Kind {
	case KindNumber, KindSmi:
		return v.Number()
	case KindBool:
		return float64(v.Payload) // false→0, true→1
	case KindNull:
		return 0
	default:
		// undefined, and (defensively) any string/object the caller did not
		// resolve: NaN.
		return math.NaN()
	}
}

// ToBoolean applies JS ToBoolean to a primitive value: undefined/null/false → false,
// +0/-0/NaN → false, every other number/true → true. Like ToNumber it does NOT handle
// strings (an empty string is false, which needs the heap length), so the VM resolves a
// string before delegating here; a string/object reaching this returns false defensively.
func ToBoolean(v Value) bool {
	switch v.Kind {
	case KindNumber, KindSmi:
		f := v.Number()
		return f != 0 && !math.IsNaN(f)
	case KindBool:
		return v.Payload != 0
	case KindObject, KindFunction:
		return true // every object/function is truthy
	default:
		// undefined, null, and (defensively) any string the caller did not resolve: false.
		return false
	}
}

// ToInt32 applies JS ToInt32 to a float64: NaN/±Inf → 0, otherwise truncate toward
// zero and reduce modulo 2^32 into the signed 32-bit range. math.Mod keeps the
// reduction exact even for magnitudes beyond int64, and the uint32→int32
// reinterpretation maps [2^31, 2^32) to the negative half exactly as the spec wants.
func ToInt32(f float64) int32 {
	return int32(ToUint32(f))
}

// ToUint32 applies JS ToUint32: like ToInt32 but the modulo-2^32 result is taken as
// unsigned (so -1 → 4294967295). Used for `>>>` and the shift counts.
func ToUint32(f float64) uint32 {
	// A value an int64 holds converts toward zero, and its low 32 bits are the reduction (false for
	// NaN, so only the rest pays the Mod).
	if f > -1<<63 && f < 1<<63 {
		return uint32(int64(f))
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return uint32(int64(math.Mod(math.Trunc(f), 4294967296)))
}

// ParseNumber applies JS ToNumber to a string's text: a trimmed-empty string is 0,
// ±Infinity its infinity, a decimal numeral its value, anything else NaN. It is shared
// by every execution path that coerces a string to a number — the register VM and the
// visa emulator/native (through a SvcStringToNumber service exit) — so the conversion
// is identical on all tiers. Hex/octal/binary forms and a few strconv.ParseFloat
// acceptances JS rejects are follow-ups.
// IsCanonicalNumericString reports whether s is a CanonicalNumericIndexString.
func IsCanonicalNumericString(s string) bool {
	if s == "-0" {
		return true
	}
	var buf [32]byte
	return string(AppendNumber(buf[:0], ParseNumber(s))) == s
}

func ParseNumber(s string) float64 {
	t := TrimJSSpace(s)
	switch t {
	case "":
		return 0
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	// NonDecimalIntegerLiteral: 0x/0o/0b prefixes (unsigned, integer only) — the mathematical value
	// rounded to the nearest float64 (so an arbitrarily large hex string saturates to +Infinity).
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
			if !ok {
				return math.NaN()
			}
			f, _ := new(big.Float).SetInt(i).Float64()
			return f
		}
	}
	// StrDecimalLiteral: validate against the JS grammar first, since strconv.ParseFloat also accepts
	// forms JS rejects (underscores, hex floats, "Inf"/"NaN" words, leading/trailing junk).
	if !validStrDecimal(t) {
		return math.NaN()
	}
	f, _ := ParseFloat(t) // only ErrRange is possible now → ±Inf / subnormal, which JS wants
	return f
}

// validStrDecimal reports whether t matches the JS StrDecimalLiteral grammar:
// [+-]? ( DecimalDigits ('.' DecimalDigits?)? | '.' DecimalDigits ) ( [eE] [+-]? DecimalDigits )?
// with at least one mantissa digit.
func validStrDecimal(t string) bool {
	i := 0
	if i < len(t) && (t[i] == '+' || t[i] == '-') {
		i++
	}
	mant := 0
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
		mant++
	}
	if i < len(t) && t[i] == '.' {
		i++
		for i < len(t) && t[i] >= '0' && t[i] <= '9' {
			i++
			mant++
		}
	}
	if mant == 0 {
		return false
	}
	if i < len(t) && (t[i] == 'e' || t[i] == 'E') {
		i++
		if i < len(t) && (t[i] == '+' || t[i] == '-') {
			i++
		}
		exp := 0
		for i < len(t) && t[i] >= '0' && t[i] <= '9' {
			i++
			exp++
		}
		if exp == 0 {
			return false
		}
	}
	return i == len(t)
}

// NumberToString implements the ECMAScript Number::toString(x) for radix 10: the shortest decimal
// that round-trips to x, formatted with JS's own exponential thresholds — exponential only when the
// decimal-point position n satisfies n > 21 or n <= -6 (Go's 'g' switches far sooner, e.g. 1e9 →
// "1e+09" instead of the spec's "1000000000"). This is the JS-observable form used by String(),
// Number.prototype.toString(), template literals, `+` concat, and numeric property keys.
func NumberToString(f float64) string {
	var buf [32]byte
	return string(AppendNumber(buf[:0], f))
}

// AppendNumber appends NumberToString(f) to dst, building it in place: a caller with a stack buffer
// formats a number without allocating.
func AppendNumber(dst []byte, f float64) []byte {
	// Fast path: an integer with magnitude < 2^53 is exactly representable and has ≤16 decimal digits
	// (well under the spec's 21-digit exponential threshold), so its shortest round-tripping form is
	// simply its integer digits — far cheaper than the float formatting + reshaping below. NaN fails
	// f == Trunc(f); ±Inf fails the magnitude test; ±0 formats to "0" (int64(-0) == 0), all spec-correct.
	if f == math.Trunc(f) && f > -9007199254740992 && f < 9007199254740992 {
		return strconv.AppendInt(dst, int64(f), 10)
	}
	switch {
	case math.IsNaN(f):
		return append(dst, "NaN"...)
	case math.IsInf(f, 1):
		return append(dst, "Infinity"...)
	case math.IsInf(f, -1):
		return append(dst, "-Infinity"...)
	}
	if f < 0 {
		dst, f = append(dst, '-'), -f
	}
	// Shortest round-tripping significant digits and the decimal exponent, via the 'e' form
	// "d[.ddd]e±XX": the digits (point removed) are spec `s` and the exponent gives `n = exp + 1`.
	var mbuf [32]byte
	mant := strconv.AppendFloat(mbuf[:0], f, 'e', -1, 64)
	ei := bytes.IndexByte(mant, 'e')
	exp := 0
	esgn := 1
	for _, c := range mant[ei+1:] {
		switch {
		case c == '-':
			esgn = -1
		case c >= '0' && c <= '9':
			exp = exp*10 + int(c-'0')
		}
	}
	exp *= esgn
	var dbuf [24]byte
	digits := append(dbuf[:0], mant[0])
	if ei > 1 { // "d.ddd"
		digits = append(digits, mant[2:ei]...)
	}
	k := len(digits) // number of significant digits
	n := exp + 1     // position of the decimal point relative to the digit string
	switch {
	case k <= n && n <= 21: // integer, trailing zeros
		dst = append(dst, digits...)
		for range n - k {
			dst = append(dst, '0')
		}
	case 0 < n && n <= 21: // decimal point inside the digits
		dst = append(append(append(dst, digits[:n]...), '.'), digits[n:]...)
	case -6 < n && n <= 0: // leading "0.000…"
		dst = append(dst, '0', '.')
		for range -n {
			dst = append(dst, '0')
		}
		dst = append(dst, digits...)
	default: // exponential form: one digit, optional fraction, "e±exp"
		e := n - 1
		dst = append(dst, digits[0])
		if k > 1 {
			dst = append(append(dst, '.'), digits[1:]...)
		}
		dst = append(dst, 'e')
		if e < 0 {
			dst, e = append(dst, '-'), -e
		} else {
			dst = append(dst, '+')
		}
		dst = strconv.AppendInt(dst, int64(e), 10)
	}
	return dst
}

// String renders v for diagnostics and disassembly. Numbers print in JS-ish shortest
// form; the other kinds render by tag so a stray value is still legible.
func (v Value) String() string {
	switch v.Kind {
	case KindNumber, KindSmi:
		return NumberToString(v.Number())
	case KindUndefined:
		return "undefined"
	case KindNull:
		return "null"
	case KindBool:
		if v.Payload != 0 {
			return "true"
		}
		return "false"
	case KindStringConst:
		return "strconst#" + strconv.FormatUint(uint64(v.StringConstIndex()), 10)
	case KindString:
		return "string@" + strconv.FormatUint(uint64(v.Ref()), 10)
	case KindObject:
		return "object@" + strconv.FormatUint(uint64(v.Ref()), 10)
	case KindFunction:
		return "function#" + strconv.FormatUint(v.Payload, 10)
	case KindMissing:
		return "<missing@" + strconv.FormatUint(v.Payload, 10) + ">"
	default:
		return "object"
	}
}

// ObjNamesBit is the bit of a plain object's names summary (ObjNamesShift) that the name ref stands for.
func ObjNamesBit(name uint32) uint32 { return 1 << (ObjNamesBitsShift + name>>3&15) }

// Mod computes the ECMAScript remainder x % y. For two integer-valued operands (the common case) it
// uses int64 remainder — exact and far faster than math.Mod, which pays frexp/ldexp for full precision.
// A zero divisor, a non-integer, or a magnitude of 2^63 or more falls back to math.Mod, which is the
// exact ECMAScript semantics (x - y*trunc(x/y)). The bound is checked first because the int64
// conversion of 2^63 saturates on arm64 and converts back to 2^63.
func Mod(x, y float64) float64 {
	if x >= 1<<63 || y >= 1<<63 {
		return math.Mod(x, y)
	}
	if xi, yi := int64(x), int64(y); yi != 0 && float64(xi) == x && float64(yi) == y {
		if r := xi % yi; r != 0 {
			return float64(r)
		}
		return math.Copysign(0, x) // a zero remainder keeps the dividend's sign (JS -7 % 7 === -0)
	}
	return math.Mod(x, y)
}

// Pow is Number::exponentiate as V8 computes it (fdlibm.JSPow).
func Pow(base, exp float64) float64 { return fdlibm.JSPow(base, exp) }
