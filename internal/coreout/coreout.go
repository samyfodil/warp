// Package coreout is the protocol between a jitcore builtin's machine code and its callers (docs/80):
// what a kernel path that neither answers nor declines leaves for the caller to do.
package coreout

import (
	"fmt"
	"strings"
)

// A path that neither answers nor declines leaves its outcome in the arena's header, then declines
// (docs/80): the word at mem.HdrCoreOut is an Out in its low half and the outcome's operand in its
// high half, the words from mem.HdrCoreArgs hold its arguments. A compiled call site hands such a
// decline to Go as any other; the builtin's Go entry runs the kernel itself (jitcore.Call), clearing
// the word first, and acts on what it finds there. A path must take no step a second run would not
// repeat before it raises, asks for room or asks for a coercion: the caller runs the kernel again.
type Out uint32

const (
	// OutNone is a decline: the kernel leaves the call to the builtin's language-callback path.
	OutNone Out = iota
	// OutRaise raises the kernel's raise the operand names (its raises in the order it built them),
	// formatted with the argument words.
	OutRaise
	// OutRoom asks for an allocation buffer of the bytes in the first argument word: the caller
	// makes room (mem.Room) and runs the kernel again.
	OutRoom
	// OutCoerce asks for the conversion of the argument the operand numbers by the Coerce in the
	// first argument word: the caller converts it in the operand region and runs the kernel again.
	OutCoerce
	// OutOwe asks for an owed log (mem.HdrCoreOwed) of at least the entries in the first argument
	// word: the caller makes one and runs the kernel again.
	OutOwe
	// OutCall asks for the Call the operand names on the values at mem.HdrCoreCallX and
	// mem.HdrCoreCallY: the caller makes it (language code may run), leaves its answer at
	// mem.HdrCoreCallX and the first two argument words at mem.HdrCoreResume and
	// mem.HdrCoreResumeAux, and runs the kernel again, which resumes where they say. The first word
	// is never 0, which reads as a fresh run.
	OutCall
	// OutTable asks for the table the operand names (a Table): the caller makes it (a pinned cell
	// whose address it leaves in the table's header word) and runs the kernel again.
	OutTable
	// OutPoll asks the caller to poll: an interrupt request ends the call with its error, as it
	// ends a builtin in Go; with none the caller runs the kernel again as it ran it, so a path
	// polls, as it asks for room, before it writes what that run would see. An operand of 1 makes
	// the run resume where it says, as after OutCall (the two words at mem.HdrCoreArgs). An operand
	// of 2 does that and gives the run made again the pair at mem.HdrCoreCallX as its first operand,
	// as after an OutCall whose x it was.
	OutPoll
	// OutCallJS asks for the call of a function laid out in the out slots (the window of a frame past
	// the stack pointer, mem.OutSlot): the state and aux words in slots 1 and 2, the first operand in 3,
	// this in 5, the function in 6 and the operand's count of arguments from 7. The caller makes it and
	// runs the kernel again as after OutCall, the answer at mem.HdrCoreCallX and the first operand at
	// mem.HdrCoreCallY. Machine code makes it in a frame of its own (docs/94).
	OutCallJS

	// InGo is the outcome word a builtin's Go entry writes before it runs the kernel: a path that
	// would decline for want of Go's help (a reference that may be its object's last) takes it
	// instead, and a plain decline leaves it, which reads as OutNone.
	InGo Out = 1<<32 - 1
	// InResume is the outcome word machine code writes before it runs a kernel again past an OutCallJS
	// it made (docs/94): the header words hold what a run from Go would find there.
	InResume Out = 1<<32 - 2
)

// The slots of the window OutCallJS lays its call out in (docs/94): CallJSAnswer is where machine
// code finds the answer of a return through Go, CallJSOps the builtin call's operands it keeps.
const (
	CallJSAnswer = iota
	CallJSState
	CallJSAux
	CallJSFirst
	CallJSOps
	CallJSThis
	CallJSFn
	CallJSArgs
)

// MaxCallJSArgs is the most arguments a CallJS passes, CallJSSlots the slots its window takes.
const (
	MaxCallJSArgs = 3
	CallJSSlots   = CallJSArgs + MaxCallJSArgs
)

// ArgcSaturated is the argument count a kernel's ops register holds for a run of more arguments than
// its 16 bits count: a core builtin's Go entry leaves the count at mem.HdrCoreArgc.
const ArgcSaturated = 1<<16 - 1

// A Table is a constant table a kernel reads from the arena.
type Table uint32

const (
	// TableUnicode is unicodedb.Table, at mem.HdrUniTab.
	TableUnicode Table = iota + 1
	// TableJSCase is unicodedb.JSTable, at mem.HdrJSCaseTab.
	TableJSCase
	// TableJSNorm is unicodedb.JSNormTable, at mem.HdrJSNormTab.
	TableJSNorm
	// TableMath is fdlibm.Table, at mem.HdrMathTab.
	TableMath
)

// MaxRaiseArgs is the argument words a raise carries.
const MaxRaiseArgs = 3

// A Coerce is a conversion a kernel asks the caller for, which may run language code.
type Coerce uint64

const (
	// CoerceIndex is Python's operator.index (__index__).
	CoerceIndex Coerce = iota + 1
	// CoerceSliceIndex is a slice bound's conversion (_PyEval_SliceIndexNotNone): __index__, with
	// TypeError "slice indices must be integers or have an __index__ method" for a value without one.
	CoerceSliceIndex
	// CoerceSliceBound is a bound's conversion where None means the default (_PyEval_SliceIndex):
	// __index__ saturated to the int64 range, with TypeError "slice indices must be integers or None
	// or have an __index__ method".
	CoerceSliceBound
	// CoerceSeq is PySequence_Fast of join's argument: a list of the items of an iterable, or
	// join's TypeError for a value that is not one.
	CoerceSeq
	// CoerceBytes turns a bytes-like object (a memoryview, an array, an instance of a bytes
	// subclass) into bytes; anything else is TypeError.
	CoerceBytes
	// CoerceNeedle is CoerceBytes for the needle of a search, where an int is one byte.
	CoerceNeedle
	// CoercePrefix and CoerceSuffix turn the first item of a startswith (endswith) argument that
	// is no bytes or bytearray into bytes, or the argument itself when it is no tuple.
	CoercePrefix
	CoerceSuffix
	// CoerceLjust, CoerceRjust and CoerceCenter turn a pad character that is an instance of a bytes
	// or bytearray subclass into bytes of length one, or raise the method's TypeError.
	CoerceLjust
	CoerceRjust
	CoerceCenter
	// CoerceResize lets go of the exports of a bytearray's buffer that are dead (a collection), or
	// raises BufferError when some remain, before the bytearray changes its length.
	CoerceResize
	// CoerceExtend is the bytes bytearray.extend(x) appends: a bytes-like object's, or the ints of an
	// iterable.
	CoerceExtend
	// CoerceJoin turns the items of bytes.join's argument, any iterable, into a tuple of bytes
	// objects, raising TypeError for an item that is no bytes-like object.
	CoerceJoin

	// JavaScript's conversions. The operand of a JavaScript coercion numbers the call's operands:
	// 0 is this, n the argument n-1 (JSCoerceThis, JSCoerceArg).

	// CoerceNumber is ToNumber: a Number comes back (valueOf and toString run in Go).
	CoerceNumber
	// CoerceString is ToString, then the string flat and classified (ASCII or not), so a kernel
	// reads its bytes.
	CoerceString
	// CoerceThisString is RequireObjectCoercible then CoerceString, the receiver of a String method
	// (its message names the method).
	CoerceThisString
	// CoerceInteger is ToIntegerOrInfinity: a Number holding an integer, or an infinity.
	CoerceInteger
	// CoerceSearchString is CoerceString of a String method's search string, which must not be a
	// RegExp (IsRegExp, a TypeError naming the method).
	CoerceSearchString
	// CoerceThisStringValue is thisStringValue: a String object's string, any other non-String a
	// TypeError.
	CoerceThisStringValue

	// CoerceItems is a tuple of the items of an iterable (min, max and sum of anything but a tuple,
	// and of a list a callback may change), or the TypeError iterating it raises.
	CoerceItems

	// CoerceTruth is a bool of the truth of the value (a keyword flag that is any object).
	CoerceTruth
	// CoerceThisNumberValue is thisNumberValue: a Number object's Number, any other non-Number a
	// TypeError naming the method.
	CoerceThisNumberValue
	// CoerceObject is ToObject: an object stays itself, null and undefined are a TypeError, any other
	// value its wrapper object.
	CoerceObject
	// CoerceBigInt is ToBigInt of a typed element: a BigInt comes back, a Number is a TypeError.
	CoerceBigInt
)

// A Call is a callback a kernel asks the caller for.
type Call uint64

const (
	// CallEq is x == y as a bool, Python's PyObject_RichCompareBool(x, y, Py_EQ).
	CallEq Call = iota + 1
	// CallLt is x < y as a bool.
	CallLt
	// CallHash is hash(x), an int.
	CallHash
	// CallCall is x(y).
	CallCall
	// CallIter is iter(x).
	CallIter
	// CallNext is next(x) of iterator x, a value of kind value.KindMissing once x is exhausted.
	CallNext
	// CallAtSymbol is JavaScript's MaybeCallFunctionAtSymbol: the method of object x at the
	// well-known symbol y's payload names (a Sym), called on x with the call's receiver and its
	// second argument; a value of kind value.KindMissing when x has none.
	CallAtSymbol
	// CallReplace is replace's function x called with the search string, the match's position y and
	// the string (the call's first argument and receiver), its answer converted to a string.
	CallReplace
	// CallCollect is CallReplace for replaceAll: the strings so far, in chunks of 2^20, its answer.
	CallCollect
	// CallArrayOf is a JavaScript Array of the y.Payload string cells that follow one another in the
	// heap from cell x.Payload on: an array past the dense ceiling, which only Go makes.
	CallArrayOf
	// CallGt is x > y as a bool, Python's PyObject_RichCompareBool(x, y, Py_GT).
	CallGt
	// CallAbs is abs(x).
	CallAbs
	// CallDivmod is divmod(x, y).
	CallDivmod
	// CallRound is round(x, y), y None for no ndigits.
	CallRound
	// CallPow is pow(x, y); CallPow3 is pow(x, y, m) of the call's third argument.
	CallPow
	CallPow3
	// CallSumRest is the sum of accumulator x and the items of the call's first argument from index
	// y.Payload on, which the machine code does not add itself (other types, an int past the word);
	// the aux word is the float64 compensation of a float x.
	CallSumRest
	// CallArrays makes each bytes in the list or tuple x a fresh bytearray of the same bytes, in
	// place, and answers x.
	CallArrays
	// CallPartition and CallRPartition are bytes.partition and rpartition of receiver x by the
	// separator y, whatever type it is.
	CallPartition
	CallRPartition
	// CallDecode is bytes.decode of the call's receiver and arguments, the encoding and errors it
	// names whatever they are.
	CallDecode
	// CallDictGet is dict x's value under key y, a value of kind value.KindMissing when it has
	// none: the lookup of a dict whose entries are not a hash table.
	CallDictGet
	// CallDictPop is CallDictGet removing the entry, for dict.pop.
	CallDictPop
	// CallDictSetdefault is dict.setdefault(y, default) of dict x, whole: the default is the call's
	// third argument, or None.
	CallDictSetdefault
	// CallDictInsert adds key y of hash aux to dict x, which has no entry under it after a lookup
	// that ran no __eq__, with the call's third argument (None without) as its value, growing its
	// table; the value is the answer.
	CallDictInsert
	// CallKeyError is the KeyError of key x.
	CallKeyError
	// CallSetResize resizes set x, which holds y.Payload keys, as set.add does past 3/5 full.
	CallSetResize
	// CallSortBegin takes the items of x into a scratch list (list.sort's list, emptied meanwhile, when
	// y is 0; any iterable of sorted(), when y is 1), which it answers.
	CallSortBegin
	// CallSortEnd puts the sorted items of scratch list x where they go: back into the list (a
	// ValueError if the list changed meanwhile), or into the new list sorted() answers.
	CallSortEnd
	// CallTableGrow grows the table of the Map, Set, WeakMap or WeakSet x, whose data region is full,
	// moving the cursors of the walks over it.
	CallTableGrow
	// CallRawObject is String.raw's template x made an object, its raw property an object: that object.
	CallRawObject
	// CallRawLength is ToLength of the length of object x, a Number.
	CallRawLength
	// CallRawSegment is ToString of element y (a Number) of object x, flat, collected as CallCollect does:
	// the strings so far, in chunks of 2^20, its answer.
	CallRawSegment
	// CallLocaleCompare is String.prototype.localeCompare of string x and y (a string, or undefined for
	// "undefined") under the call's locales and options arguments: a Number.
	CallLocaleCompare
	// CallLocaleUpper is x's string upper-cased for the locales y, which may be any value
	// (CanonicalizeLocaleList): a string.
	CallLocaleUpper
	// CallLocaleLower is CallLocaleUpper lower-cased.
	CallLocaleLower
	// CallRawBatch is, for object x that is an Array of strings with no holes (a template's raw
	// strings), x itself when its strings are all flat, else the strings collected as CallCollect
	// does: the strings, in chunks of 2^20; any other x, or an empty Array, a value of kind
	// value.KindMissing.
	CallRawBatch
	// The Array builtins' callbacks work on the receiver, which CoerceObject made an object. y.Payload
	// is an index as an integer word, never a Number's bits.
	// CallArrayLength is LengthOfArrayLike of the receiver, a Number: a typed array's length, a
	// length property's ToLength (a getter or a proxy runs).
	CallArrayLength
	// CallArrayHas is HasProperty(receiver, y.Payload) as a bool.
	CallArrayHas
	// CallArrayGet is Get(receiver, y.Payload).
	CallArrayGet
	// CallStrictEq is x === y of two values the machine code cannot compare itself (a rope, two
	// BigInts), a bool.
	CallStrictEq
	// CallSameValueZero is SameValueZero of x and y for the same values, a bool.
	CallSameValueZero
	// CallArraySet is Set(receiver, y.Payload, x, true), CallArrayDelete DeletePropertyOrThrow(receiver,
	// y.Payload) and CallArraySetLength Set(receiver, "length", y.Payload, true): a failed one is the
	// TypeError the builtin throws. Each answers undefined.
	CallArraySet
	CallArrayDelete
	CallArraySetLength
	// CallBarrier is mem.Barrier of the cell at y.Payload: a store of a reference into a cell that
	// outlived a collection is to be traced.
	CallBarrier
	// CallArrayMove is the step of shift and unshift that moves element y.Payload to index y.Kind: when
	// the receiver has the one, Set(receiver, to, Get(receiver, from)), else DeletePropertyOrThrow(to).
	CallArrayMove
	// CallArraySwap is the step of reverse on the elements at indexes y.Payload (lower) and y.Kind
	// (upper): each HasProperty and Get, then the Sets and Deletes that exchange them.
	CallArraySwap
	// CallArraySpecies is whether the receiver's ArraySpeciesCreate is the plain array of a given
	// length, read from data only: a bool.
	CallArraySpecies
	// CallArraySliceGeneric is the rest of slice of the indexes y.Payload up to y.Kind (start and end):
	// ArraySpeciesCreate, then each index the receiver has CreateDataPropertyOrThrow'd and the length
	// Set; it answers the new array.
	CallArraySliceGeneric
	// CallConcatPlain is whether concat of the receiver may copy the elements of its plain arrays
	// itself: its species is the plain array and no @@isConcatSpreadable is defined on Array.prototype
	// or Object.prototype; a bool.
	CallConcatPlain
	// CallArraySpeciesNew is ArraySpeciesCreate(receiver, y.Payload), the array a builtin makes.
	CallArraySpeciesNew
	// CallConcatItem is concat's step for item y.Payload (0 is the receiver, n the argument n-1) with
	// the new array x holding y.Kind elements; it answers how many it holds then, a Number.
	CallConcatItem
	// CallArraySetLengthOf is Set(x, "length", y.Payload) for the new array x; y.Kind 1 throws the
	// TypeError of a failed Set, 0 does not.
	CallArraySetLengthOf
	// CallArrayJoin is the elements of the receiver of length y.Payload joined by the string x, a
	// string.
	CallArrayJoin
	// CallArrayOfCreate is the array Array.of makes of y.Payload items: Construct(receiver, «n») when it
	// is a constructor, else an array of that length.
	CallArrayOfCreate
	// CallArrayCreateData is CreateDataPropertyOrThrow(x, y.Payload, the argument that number).
	CallArrayCreateData
	// CallFromGet is Get(the first argument, y.Payload): Array.from's Get of an array-like's element.
	CallFromGet
	// CallArraySortBack is the write-back of sort: Set(receiver, i, x[y.Kind+i], true) for each i below
	// the low word of y.Payload, then Set(receiver, i, undefined, true) up to its high word.
	CallArraySortBack
	// CallArrayFlatGeneric is the rest of flat to depth y.Payload (a signed word) over the receiver of
	// length y.Kind: ArraySpeciesCreate and FlattenIntoArray; it answers the new array.
	CallArrayFlatGeneric
	// CallWhole is all of the builtin y.Payload names (a Whole) over the call, in Go, which a kernel
	// asks for before any step that could be seen; it answers what the builtin answers.
	CallWhole
	// CallFlatten makes rope x flat, the flat cell cached in it (its right side 0); it answers
	// undefined.
	CallFlatten
	// CallU8Options is the options object x of toBase64 (y.Payload 0) or of fromBase64 and setFromBase64
	// (1) read, its getters run: the alphabet, omitPadding or lastChunkHandling packed in a Number.
	CallU8Options
	// CallUint8ArrayFromBase64 is the new Uint8Array of string x decoded as base64 with the options
	// packed in Number y as CallU8Options packs them.
	CallUint8ArrayFromBase64
	// A typed array method's callbacks are made on the receiver and the call's callback and thisArg;
	// the call's state is the index plus two (low word) and, for CallTANumeric, the bit
	// TACoerceState. y is the element, as the callback sees it (undefined past the end of a typed
	// array a callback shrank).
	// CallTAEach is callback(y, index, receiver), its answer whatever it returns.
	CallTAEach
	// CallTAPred is CallTAEach answering ToBoolean of what it returns, a bool.
	CallTAPred
	// CallTAFilter is CallTAPred answering y when the callback's answer is true, else a value of kind
	// value.KindMissing.
	CallTAFilter
	// CallTAReduce is callback(x, y, index, receiver), the accumulator x.
	CallTAReduce
	// CallTANumeric is ToNumber of y, a Number.
	CallTANumeric
	// CallTAFilterTail is the rest of filter from index y: the callbacks on the elements from y up to
	// the length at the start (the low word of the call's aux), then TypedArraySpeciesCreate of the
	// receiver and, copied into it, the first aux>>32 elements of the typed array x and those the
	// rest kept; it answers the new array.
	CallTAFilterTail
	// CallMath is all of math's function the aux word names (a MathFn) over the call, in Go, which a
	// kernel asks for when an argument is not an int or a float or the call is not the one it answers;
	// it answers what the function answers.
	CallMath
	// CallDictInsertLooked is CallDictInsert after a lookup in which an __eq__ ran: the dict is as that
	// code left it, so insertdict's steps before its lookup are not taken again.
	CallDictInsertLooked
	// CallBigIntText is the digits of BigInt x in radix y.Payload, an integer word from 2 to 36, a "-"
	// before a negative x: a string.
	CallBigIntText
)

// TACoerceState is the bit of a typed array method's call state that says the call is a coercion.
const TACoerceState = 1 << 32

// TATailState is the state of a typed array method's CallTAFilterTail, whose answer is the method's.
const TATailState = 1 << 33

// A Whole is a builtin CallWhole runs.
const (
	WholeArrayToReversed = iota
	WholeArrayWith
	WholeArrayCopyWithin
	WholeArrayToSpliced
	WholeTypedArrayLength
	WholeTypedArrayByteLength
	WholeTypedArrayByteOffset
	WholeTypedArrayAt
	WholeTypedArrayIncludes
	WholeTypedArrayIndexOf
	WholeTypedArrayLastIndexOf
	WholeTypedArrayFill
	WholeTypedArrayReverse
	WholeBigIntAsIntN
	WholeBigIntAsUintN
	WholeTypedArraySet
	WholeTypedArrayCopyWithin
	WholeUint8ArrayToHex
	WholeUint8ArrayToBase64
	WholeAtomicsIsLockFree
	WholeTypedArrayJoin
	WholeTypedArraySlice
	WholeTypedArrayToReversed
	WholeTypedArrayWith
	WholeTypedArraySubarray
	WholeTypedArrayOf
	WholeUint8ArrayFromHex
	WholeUint8ArrayFromBase64
	WholeUint8ArraySetFromHex
	WholeUint8ArraySetFromBase64
	WholeTypedArrayMap
	WholeTypedArrayFilter
	WholeTypedArrayForEach
	WholeTypedArraySome
	WholeTypedArrayEvery
	WholeTypedArrayFind
	WholeTypedArrayFindIndex
	WholeTypedArrayFindLast
	WholeTypedArrayFindLastIndex
	WholeTypedArrayReduce
	WholeTypedArrayReduceRight
	WholeDataViewByteLength
	WholeDataViewByteOffset
	WholeDateUTC
	WholeDateSetTime
	WholeDateSetUTCMilliseconds
	WholeDateSetUTCSeconds
	WholeDateSetUTCMinutes
	WholeDateSetUTCHours
	WholeDateSetUTCDate
	WholeDateSetUTCMonth
	WholeDateSetUTCFullYear
	WholeObjectGetOwnPropertyDescriptor
	WholeReflectGetOwnPropertyDescriptor
	WholeObjectIsExtensible
	WholeReflectIsExtensible
	WholeObjectIsSealed
	WholeObjectIsFrozen
	WholeReflectGetPrototypeOf
	WholeObjectPrototypeValueOf
	WholeObjectPrototypeIsPrototypeOf
	WholeObjectPrototypePropertyIsEnumerable
	WholeObjectPrototypeLookupGetter
	WholeObjectPrototypeLookupSetter
	WholeReflectHas
	WholeReflectGet
	WholeObjectPrototypeGetProto
	WholeFunctionPrototypeHasInstance
	WholeObjectPrototypeToString
	WholeErrorPrototypeToString
	WholeObjectValues
	WholeObjectEntries
	WholeObjectPreventExtensions
	WholeObjectSeal
	WholeObjectFreeze
	WholeObjectGetOwnPropertyNames
	WholeObjectGetOwnPropertySymbols
	WholeReflectOwnKeys
	WholeReflectPreventExtensions
	WholeSymbolFor
	WholeSymbolKeyFor
	WholeFunctionPrototypeBind
	WholeArrayIteratorNext
	WholeRegExpSource
	WholeArrayValues
	WholeArrayKeys
	WholeArrayEntries
	WholeTypedArrayValues
	WholeTypedArrayKeys
	WholeTypedArrayEntries
	WholeMapIteratorNext
	WholeSetIteratorNext
	WholeStringIterator
	WholeStringIteratorNext
	WholeSharedArrayBufferMaxByteLength
	WholeObjectAssign
	WholeTypedArraySort
	WholeTypedArrayToSorted
	WholeObjectDefineProperty
	WholeReflectDefineProperty
	WholeObjectPrototypeDefineGetter
	WholeObjectPrototypeDefineSetter
	WholeObjectCreate
	WholeObjectDefineProperties
	WholeObjectGetOwnPropertyDescriptors
	WholeArrayBufferResize
	WholeArrayBufferTransfer
	WholeArrayBufferTransferToFixedLength
	WholeArrayBufferTransferToImmutable
	WholeArrayBufferSliceToImmutable
	WholeArrayBufferSlice
	WholeRegExpTest
	WholeArrayFrom
	WholeArraySort
	// The ids above, from iota, stay below WholeAtomics.
	//
	// WholeAtomics plus an operation (load, store, add, sub, and, or, xor, exchange,
	// compareExchange, in that order) is that Atomics operation.
	WholeAtomics = 256
	// WholeDataViewGet plus an element kind (value.TA*) is DataView's get of that type,
	// WholeDataViewSet plus one its set.
	WholeDataViewGet = 272
	WholeDataViewSet = 288
	// WholeTypedArrayNew plus an element kind (value.TA*) is that kind's constructor.
	WholeTypedArrayNew = 304
	// WholeRegExpFlag plus a flag's index in RegExp.prototype's getters (global, ignoreCase,
	// multiline, dotAll, unicode, sticky, hasIndices, unicodeSets) is that getter.
	WholeRegExpFlag = 320
)

// A Sym is a well-known JavaScript symbol a CallAtSymbol names.
type Sym uint64

const (
	SymSplit Sym = iota
	SymReplace
	SymReplaceAll
)

// A Raise is an exception a kernel raises: Exc names its type (a Python exception class, a
// JavaScript error constructor), Msg its message, whose verbs take the raise's argument words in
// order: %d a signed word, %u an unsigned one, %t the type name and %r the repr of the call's argument
// the word numbers (0 is the first, a method's self), %v the type name of the value whose kind and
// payload the next two words are (any value, not only a call's argument), %% a percent sign.
type Raise struct{ Exc, Msg string }

// CountVerbs is the argument words msg takes.
func CountVerbs(msg string) int {
	n := 0
	for i := 0; i < len(msg); i++ {
		if msg[i] != '%' {
			continue
		}
		i++
		if i < len(msg) && strings.IndexByte("dutr", msg[i]) >= 0 {
			n++
		} else if i < len(msg) && msg[i] == 'v' {
			n += 2
		}
	}
	return n
}

// Format is r's message with args: the type names (verb 't') and reprs (verb 'r') of the call's
// arguments come from arg, the type names of the values %v names from typeOf.
func (r Raise) Format(args [MaxRaiseArgs]uint64, arg func(verb byte, i int) string, typeOf func(kind, payload uint64) string) string {
	var s strings.Builder
	n := 0
	for i := 0; i < len(r.Msg); i++ {
		c := r.Msg[i]
		if c != '%' || i+1 == len(r.Msg) {
			s.WriteByte(c)
			continue
		}
		i++
		switch r.Msg[i] {
		case '%':
			s.WriteByte('%')
			continue
		case 'd':
			fmt.Fprint(&s, int64(args[n]))
		case 'u':
			fmt.Fprint(&s, args[n])
		case 't', 'r':
			s.WriteString(arg(r.Msg[i], int(args[n])))
		case 'v':
			s.WriteString(typeOf(args[n], args[n+1]))
			n++
		default:
			s.WriteByte('%')
			s.WriteByte(r.Msg[i])
			continue
		}
		n++
	}
	return s.String()
}
