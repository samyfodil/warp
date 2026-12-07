// Package model holds the Python object model's layout constants: the value kinds every tier writes
// into a window slot's kind word, and the arena cell tags (docs/56 §7). None, bool, int and float
// share JavaScript's kind space (docs/60), so both languages' lowerings and the OSR contract test
// them alike; Python's other kinds sit in a range of their own.
package model

import (
	"math"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

// Kinds. Kind 0 is an unbound local.
const (
	KUnbound uint64 = 0
	KNone    uint64 = value.KindNull
	KBool    uint64 = value.KindBool
	KInt     uint64 = value.KindInt   // payload: int64 in [MinSmall, MaxSmall]
	KFloat   uint64 = value.KindFloat // payload: f64 bits
	KFunc    uint64 = 0x87            // payload: function index
	KBuiltin uint64 = 0x88            // payload: builtin id

	KTuple          uint64 = 0x8B // payload: Ref of a value.TagElements cell
	KList           uint64 = 0x8C // payload: Ref of a value.TagObject cell whose internal cell is its elements
	KDict           uint64 = 0x8D // payload: Ref of a value.TagObject cell whose internal cell is its value.TagMapTable
	KIter           uint64 = 0x8E // payload: Ref of a TagIter cell
	KRange          uint64 = 0x8F // payload: Ref of a TagRange cell
	KSet            uint64 = 0x90 // payload: Ref of a value.TagObject cell whose internal cell is its value.TagProbeTable
	KType           uint64 = 0x91 // payload: index into the runtime's builtin type table
	KExc            uint64 = 0x92 // payload: Ref of a value.TagObject cell (an exception)
	KClass          uint64 = 0x93 // payload: Ref of a value.TagObject cell (a class)
	KObj            uint64 = 0x94 // payload: Ref of a value.TagObject cell (an instance)
	KMeth           uint64 = 0x95 // payload: Ref of a TagMethod cell
	KSuper          uint64 = 0x96 // payload: Ref of a TagMethod cell: the class to search after, and self
	KNotImplemented uint64 = 0x97
	KDesc           uint64 = 0x9A // payload: Ref of a TagDesc cell (staticmethod, classmethod, property)
	KGen            uint64 = 0x9B // payload: Ref of a value.TagObject cell whose internal cell is its value.TagGenerator
	KModule         uint64 = 0x9C // payload: Ref of a value.TagObject cell (a module)
	KPartial        uint64 = 0x9D // payload: Ref of a TagCallable cell: functools.partial
	KCached         uint64 = 0x9E // payload: Ref of a TagCallable cell: an lru_cache wrapper
	KCmpKey         uint64 = 0x9F // payload: Ref of a TagCallable cell: cmp_to_key's factory or key
	KGetter         uint64 = 0xA0 // payload: Ref of a TagCallable cell: itemgetter, attrgetter, methodcaller
	KSlice          uint64 = 0xA1 // payload: Ref of a TagSlice cell
	KFrozenSet      uint64 = 0xA2 // payload: as KSet, never mutated after it is built
	KBytes          uint64 = 0xA3 // payload: Ref of a value.TagString cell holding raw bytes
	KByteArray      uint64 = 0xA4 // payload: Ref of a value.TagObject cell whose internal cell is its value.TagArrayBuffer
	KCoro           uint64 = 0xA6 // payload: as KGen: the state of an async function's call
	KEllipsis       uint64 = 0xA7 // no payload: the one Ellipsis
	KGlobals        uint64 = 0xA8 // no payload: the module's globals() view
	KComplex        uint64 = 0xA9 // payload: Ref of a TagComplex cell
	KAlias          uint64 = 0xAB // payload: Ref of a TagAlias cell: a types.GenericAlias
	KUnion          uint64 = 0xAC // payload: Ref of a TagAlias cell: a types.UnionType
	KDictView       uint64 = 0xAD // payload: Ref of a TagDictView cell: dict_keys, dict_values or dict_items
	KProxy          uint64 = 0xAE // payload: Ref of a value.TagValueBox cell holding the mapping: a mappingproxy
	KWeakRef        uint64 = 0xAF // payload: Ref of a value.TagFinRegistry cell with one record: a weak reference
	KLock           uint64 = 0xB0 // payload: Ref of a RecLock record: a _thread.lock
	KRLock          uint64 = 0xB1 // payload: Ref of a RecRLock record: a _thread.RLock
	KAsyncGen       uint64 = 0xB2 // payload: as KGen: an async generator
	KAGenAwait      uint64 = 0xB3 // payload: Ref of a RecASend, RecAThrow or RecANext record: an async generator's awaitable
	KMemView        uint64 = 0xB4 // payload: Ref of a RecMemView record: a memoryview

	// Constant-pool kinds, resolved to cells when a runtime loads the artifact.
	KBytesConst uint64 = 0xA5 // payload: index into Artifact.Strings, the bytes
	KImagConst  uint64 = 0xAA // payload: f64 bits of the imaginary part of a 0+xj literal
	// KComplexConst is a complex constant with a real part, which only a tree built from node objects
	// holds: its payload indexes Artifact.Strings, the real and imaginary parts' f64 bits, little-endian.
	KComplexConst uint64 = 0xB5
	// KLiveConst is a constant of a tree built from node objects, kept as its object: its payload
	// indexes the unit's live constants.
	KLiveConst uint64 = 0xB6
	// KTupleConst and KFrozenSetConst are a tuple and a frozenset of constants: the payload indexes
	// Artifact.Strings, the pool indexes of the items as little-endian u32s, each before the
	// constant itself.
	KTupleConst     uint64 = 0xB7
	KFrozenSetConst uint64 = 0xB8
)

// MethodSelf marks a native LoadMethod's result (visa.CallImmPyOp) whose method takes the object as
// self: the top bit of its kind word, which the lowering clears straight after the exit.
const MethodSelf uint64 = 1 << 63

// Record variants (docs/56 §7.44 step 9b): a record is a shared elements cell whose element 0 is
// one of these and whose other elements are the fields listed.
const (
	RecIter    uint8 = 0x8A // seq, pos
	RecRange   uint8 = 0x8B // start, stop, step
	RecRevIter uint8 = 0x8C // seq, pos (counting down)

	// Iterator variants, all of kind KIter (docs/56 §7.2).
	RecEnumerate uint8 = 0x8D // inner iterator, count
	RecZip       uint8 = 0x8E // the iterators
	RecMap       uint8 = 0x98 // function, the iterators
	RecFilter    uint8 = 0x99 // function, iterator
	RecTool      uint8 = 0x9D // kind, integer, slots (an itertools iterator)
	RecCallable  uint8 = 0x9E // sub-kind, hit count, integer, three slots
	RecSlice     uint8 = 0x9F // start, stop, step
	RecComplex   uint8 = 0xA1 // real, imag
	RecAlias     uint8 = 0xA2 // origin, args
	RecDictView  uint8 = 0xA3 // dict, mode (0 keys, 1 values, 2 items)[, the dict subclass instance]
	RecMethod    uint8 = 0x94 // function (class, for super), self
	RecDesc      uint8 = 0x97 // kind, three functions, doc, doc-from-getter
	RecLock      uint8 = 0xA4 // locked (0 or 1)
	RecRLock     uint8 = 0xA5 // owner ident (0 when free), count
	RecASend     uint8 = 0xA6 // async generator, value to send, state
	RecAThrow    uint8 = 0xA7 // async generator, exception arguments (None for aclose), state
	RecANext     uint8 = 0xA8 // awaitable, its iterator (None before the first step), default
	RecAGen      uint8 = 0xA9 // an async generator's running_async, closed, hooks_inited, finalizer
	RecMemView   uint8 = 0xAA // exporter, byte offset, format, itemsize, readonly, released, shape, strides
	RecIO        uint8 = 0xAB // an _io object's state: its kind, then the kind's fields (runtime/io_core.go)
)

// ToolTeeData is the kind (field 0 of a model.RecTool record) of a tee's shared data object, the one
// itertools iterator iter() refuses.
const ToolTeeData = 22

// ToolChain is the kind of an itertools.chain, whose record's fields after its kind and integer
// are its source of iterables and the iterator of the current one (None between two).
const ToolChain = 4

// Small ints are 63-bit signed, so a sum or difference of two never overflows int64.
const (
	MinSmall = -(1 << 62)
	MaxSmall = 1<<62 - 1
)

func IsSmall(v int64) bool { return v >= MinSmall && v <= MaxSmall }

// UncountedKinds is the kinds below 64 whose values hold no counted reference (docs/65), each a mask of
// 1<<kind: writing one into a slot counts nothing, and writing over one lets go of nothing, so machine
// code writes them without the runtime's counts. The hole (value.KindMissing) is what a list's slots
// past its length hold.
const UncountedKinds = 1<<KUnbound | 1<<KNone | 1<<KBool | 1<<KInt | 1<<KFloat | 1<<value.KindString |
	1<<value.KindBigInt | 1<<value.KindMissing

// CountedLow and CountedHigh are the kinds whose values, with a payload other than 0, hold a counted
// reference (docs/65): CountedLow the kinds below 64 as 1<<kind, CountedHigh the kinds from 0x80 to
// 0xBF as 1<<(kind-0x80). No other kind is counted.
const (
	CountedLow  = 1<<value.KindObject | 1<<value.KindFunction | 1<<value.KindBox
	CountedHigh = 1<<(KTuple-0x80) | 1<<(KList-0x80) | 1<<(KDict-0x80) | 1<<(KIter-0x80) | 1<<(KRange-0x80) |
		1<<(KSet-0x80) | 1<<(KExc-0x80) | 1<<(KClass-0x80) | 1<<(KObj-0x80) | 1<<(KMeth-0x80) | 1<<(KSuper-0x80) |
		1<<(KDesc-0x80) | 1<<(KGen-0x80) | 1<<(KModule-0x80) | 1<<(KPartial-0x80) | 1<<(KCached-0x80) |
		1<<(KCmpKey-0x80) | 1<<(KGetter-0x80) | 1<<(KSlice-0x80) | 1<<(KFrozenSet-0x80) | 1<<(KByteArray-0x80) |
		1<<(KCoro-0x80) | 1<<(KComplex-0x80) | 1<<(KAlias-0x80) | 1<<(KUnion-0x80) | 1<<(KDictView-0x80) |
		1<<(KProxy-0x80) | 1<<(KWeakRef-0x80) | 1<<(KLock-0x80) | 1<<(KRLock-0x80) | 1<<(KAsyncGen-0x80) |
		1<<(KAGenAwait-0x80) | 1<<(KMemView-0x80)
)

// BarrierLow and BarrierHigh are the kinds whose values, with a payload other than 0, name a cell no
// count keeps (str, bigint, bytes), laid out as CountedLow and CountedHigh are: in generational mode a
// store of one into an old cell takes the write barrier, as a store of an immortal object does
// (py/runtime needsBarrier).
const (
	BarrierLow  = 1<<value.KindString | 1<<value.KindBigInt
	BarrierHigh = 1 << (KBytes - 0x80)
)

// KindCounted, KindUncounted and KindBarrier are the bits of a kind's byte in the arena's kind table
// (mem.HdrPyCounted): KindCounted for a kind of CountedLow or CountedHigh, KindUncounted for one of
// UncountedKinds, KindBarrier for one of BarrierLow or BarrierHigh.
const (
	KindCounted   = 1
	KindUncounted = 2
	KindBarrier   = 4
)

// KindBits is kind k's byte in the arena's kind table.
func KindBits(k uint64) byte {
	var b byte
	switch {
	case k < 64:
		if CountedLow>>k&1 != 0 {
			b |= KindCounted
		}
		if UncountedKinds>>k&1 != 0 {
			b |= KindUncounted
		}
		if BarrierLow>>k&1 != 0 {
			b |= KindBarrier
		}
	case k >= 0x80 && k < 0xC0:
		if CountedHigh>>(k-0x80)&1 != 0 {
			b |= KindCounted
		}
		if BarrierHigh>>(k-0x80)&1 != 0 {
			b |= KindBarrier
		}
	}
	return b
}

// FloatRepr is Python's repr of a float: the shortest digits that round-trip, in exponent form outside
// [1e-4, 1e16) with at least two exponent digits.
func FloatRepr(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	case math.IsNaN(f):
		return "nan"
	}
	if a := math.Abs(f); a != 0 && (a < 1e-4 || a >= 1e16) {
		return strconv.FormatFloat(f, 'e', -1, 64)
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}
