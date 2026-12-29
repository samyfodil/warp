package jitcore

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The hand-written kernels (docs/71) that bytecode templates call: written per architecture in
// hand_<arch>.s, entered with the frame's registers (the window, the arena, the constant pool) as they
// are, the call's operands packed in one register (Ops) and its return address in another: the
// kernel returns there when it has finished the instruction, and to the site's handoff, the code just
// before that address, when the bytecode tier must step the instruction.
type HandKernel uint16

const (
	// HandArith is + (selector 0), - (1), * (2) or / (3) of two Numbers into slot a, or ++ (4) or --
	// (5) of the Number in slot b.
	HandArith HandKernel = iota
	// HandCompare is b < c (selector bit 0 clear) or b <= c (set) of two Numbers, or of two flat
	// strings whose first differing byte is ASCII in both (arenastr.Compare's order): into slot a, or,
	// with selector bit 1, answered 1 or 0 in the result register for a conditional jump.
	HandCompare
	// HandTruthy is ToBoolean of slot b for a Boolean, undefined, null, a Number, a string, an object,
	// a function or a symbol: answered in the result register (selector 0), or its negation stored
	// into slot a (1, NOT).
	HandTruthy
	// HandStrictEq is b === c (selector 0) or b !== c (1) into slot a.
	HandStrictEq
	// HandGetBox reads the box in slot b into slot a.
	HandGetBox
	// HandSetBox writes slot b into the box in slot a.
	HandSetBox
	// HandGetUpval reads upvalue c of the function in slot b into slot a.
	HandGetUpval
	// HandSetUpval writes slot a into upvalue c of the function in slot b.
	HandSetUpval
	// HandBoxLocal boxes slot a unless it holds a box.
	HandBoxLocal
	// HandBitwise is & (selector 0), | (1), ^ (2), << (3), >> (4) or >>> (5) of two Numbers, or ~ (6)
	// of the Number in slot b (c naming b too), into slot a.
	HandBitwise
	// HandGetProp reads the property name const c of the value in slot b into slot a, as the bytecode
	// tier's [[Get]] does, through the site's inline cache entry, whose base (the entry's fields at
	// base+CellHeaderSize) the site passes in a register; the selector says what the key is (KeyLength,
	// KeyTail).
	HandGetProp
	// HandCall calls the function in slot b+1 with this in slot b and the c arguments after it: a
	// JavaScript function with code, of the running realm, entered in machine code with a frame of its
	// own, which returns to the site with its result in the out slot (mem.OutSlot(0)), the site's
	// resume copying it into slot a. Every other callee hands off.
	HandCall
	// HandDefineProp defines slot c as the data property name const b of the plain object in slot a, an
	// object literal's key: appended to its direct block when it has room and no such key.
	HandDefineProp
	// HandGetGlobal reads the free global name const b into slot a through the module's global box
	// cache, whose cell's ref the site passes in a register.
	HandGetGlobal
	// HandNewObject births an empty plain object, whose prototype is Object.prototype, into slot a.
	HandNewObject
	// HandGetIndex reads element R[c] of the array in slot b into slot a; selector 1 asks whether it
	// is there (OpArrayHas).
	HandGetIndex
	// HandSetProp writes slot c into the own writable data property name const b of the plain object in
	// slot a, through the site's inline cache entry, whose base the site passes in a register.
	HandSetProp
	// HandMakeFunc births a JavaScript function (jitcore_amd64.s's handMakeFunc for the protocol).
	HandMakeFunc
	// HandSetIndex writes slot c into element R[b] of the array in slot a; selector 1 defines it
	// (OpDefineIndex).
	HandSetIndex
	// HandSetGlobal assigns slot b to the global name const a through the module's global box cache,
	// whose cell's ref the site passes in a register.
	HandSetGlobal
	// HandStrCharCodeAt is String.prototype.charCodeAt, a native builtin: HandCall enters a builtin
	// kernel in place of the Go builtin, with the call's ops and frame (arm64 R3 its address, amd64 R8
	// its displacement in the window), and it answers into out slot 0 or hands the call off.
	HandStrCharCodeAt
	// HandPushHandler installs a try handler: the catch or finally block at byte offset c<<16|a of the
	// function, binding slot b, a finally when the selector's bit 0 is set.
	HandPushHandler
	// HandPopHandler removes the innermost try handler.
	HandPopHandler
	// HandInstanceof is b instanceof c into slot a, for a JavaScript or host function c whose
	// Symbol.hasInstance is the intrinsic one.
	HandInstanceof
	// HandMapGet, HandMapHas, HandMapSet, HandSetHas, HandWeakMapGet, HandWeakMapHas and HandWeakMapSet
	// are those builtins, native builtins as HandStrCharCodeAt is.
	HandMapGet
	HandMapHas
	HandMapSet
	HandSetHas
	HandWeakMapGet
	HandWeakMapHas
	HandWeakMapSet
	// HandMapDelete, HandSetAdd, HandContGet and HandContSet (the continuation-preserved data's getter
	// and setter), HandIsArray, HandClz32, HandToLowerCase, HandStartsWith, HandEndsWith and
	// HandIncludes are those builtins, native builtins as HandStrCharCodeAt is.
	HandMapDelete
	HandSetAdd
	HandContGet
	HandContSet
	HandIsArray
	HandClz32
	HandToLowerCase
	HandStartsWith
	HandEndsWith
	HandIncludes
	// HandNewArray births the array literal of the c slots from b into slot a; selector 1 is
	// ArrayCreate(R[b]) (OpArrayCreate), selector 2 for-in's keys of R[b] (OpEnumKeys).
	HandNewArray
	// HandConstruct constructs the function in slot b+1 with the c arguments from b+2 into slot a: a
	// host constructor whose kernel is a constructing one (HandMapNew, HandSetNew) runs it.
	HandConstruct
	// HandMapNew and HandSetNew are new Map() and new Set() with no iterable, entered by HandConstruct.
	HandMapNew
	HandSetNew
	// HandFuncIs is Bool(slot b is a JavaScript function running flat function c|selector<<16) into
	// slot a.
	HandFuncIs
	// HandArrayPlainLen is the length of the array in slot b, -1 for anything not an array or with a
	// hole or an accessor element below its length (arrayPlainLen), into slot a.
	HandArrayPlainLen
	// HandForOfGuard is Bool(a for-of over slot b may take the indexed fast path) into slot a, the
	// module's for-of table cell's ref in a register (vm.forOfArrayFastEligible).
	HandForOfGuard
	// HandArrayMethodGuard is Bool(reading the array method whose table words start at byte c of the
	// for-of table cell, its ref in a register, off slot b gives the intrinsic) into slot a
	// (vm.arrayMethodPristine).
	HandArrayMethodGuard
	// HandPromiseThen is Promise.prototype.then on a native promise while the realm's promise
	// protector holds (mem.HdrPromiseProto).
	HandPromiseThen
	// HandFuncCall, HandFuncApply and HandReflectApply are Function.prototype.call and apply and
	// Reflect.apply calling a JavaScript function (handCallJS).
	HandFuncCall
	HandFuncApply
	HandReflectApply
	// HandArrayPush is Array.prototype.push of one element on an array.
	HandArrayPush
	// HandSetCtx writes slot b into slot c of the context in slot a (docs/72), in place for a value
	// that is not a reference or into a context born after the tenured prefix (mem.Barrier).
	HandSetCtx
	// HandNewCtx births a context of c undefined slots into slot a, its parent the context in slot b
	// (none when slot b holds no context).
	HandNewCtx
	// HandCopyCtx births a copy of the context in slot b into slot a: its parent and its slots (a
	// per-iteration binding).
	HandCopyCtx
	// HandBoolean, HandGetPrototypeOf and HandObjectCall are Boolean and Object called as functions and
	// Object.getPrototypeOf, native builtins as HandStrCharCodeAt is.
	HandBoolean
	HandGetPrototypeOf
	HandObjectCall
	// HandIn is slot b in slot c into slot a for an object or function c and an interned name b
	// (handPropWalk's walk, asking only whether the name is found), the module's function-meta cell's
	// ref in a register.
	HandIn
	// HandIndexOf is String.prototype.indexOf, a native builtin as HandIncludes is.
	HandIndexOf
	// HandSetClear and HandMapClear are Set.prototype.clear and Map.prototype.clear, native builtins as
	// HandSetHas is.
	HandSetClear
	HandMapClear
	// HandSetDelete is Set.prototype.delete, a native builtin as HandSetHas is.
	HandSetDelete
	// HandHasOwnProperty and HandObjectHasOwn are Object.prototype.hasOwnProperty and Object.hasOwn,
	// handPropWalk's walk of the object alone.
	HandHasOwnProperty
	HandObjectHasOwn
	// HandWeakMapNew and HandWeakSetNew are new WeakMap() and new WeakSet() with no iterable, as
	// HandMapNew is.
	HandWeakMapNew
	HandWeakSetNew
	// HandForOfClose is OpForOfFastClose while no `return` is reachable from an iterator: nothing, the
	// module's for-of table cell's ref in a register, whose %ArrayIteratorPrototype% carries the
	// sticky latch (value.ObjIterReturnDefined); latched, the bytecode tier closes the iterator.
	HandForOfClose
	// HandSetHome is OpSetHome: the function in slot a's [[HomeObject]] the object in slot b.
	HandSetHome
	// HandAppendElem is OpAppendElem, slot b appended to the array literal in slot a being built:
	// handAppend's push, whose pristine chain makes it the literal's CreateDataProperty.
	HandAppendElem
	// HandObjSpread is OpSpread with no excluded keys of a plain object, undefined or null into the
	// plain object a literal is making (CopyDataProperties).
	HandObjSpread
	// HandConcatTemplate is OpConcatTemplate of at most seven substitutions, its constant segments'
	// pool indices packed 16 bits each in two registers the template sets (EmitConcat).
	HandConcatTemplate
	// HandTASet is %TypedArray%.prototype.set, a native builtin as HandStrCharCodeAt is.
	HandTASet
	// HandEncodeInto and HandValidateFunction are embedder fast paths (js.FastPath), native builtins
	// of host functions, which read the function's data (value.FuncFastDataOff).
	HandEncodeInto
	HandValidateFunction
	// HandIterNext is OpIterNext whose result a sync for-of reads at once: a built-in Map, Set or Array
	// iterator's step (vm.builtinIterNextScratch) or a generator's resumed in machine code (handGenResume)
	// into the VM's scratch result in slot a, the module's for-of table cell's ref and the scratch
	// result's mirror cell's ref in registers.
	HandIterNext
	HandEncode
	// HandU8New is new Uint8Array(buffer[, byteOffset[, length]]), entered by HandConstruct.
	HandU8New
	// HandArrayIncludes is Array.prototype.includes, a native builtin as HandIncludes is.
	HandArrayIncludes
	// HandGetIter is OpGetIterator over an array whose iteration is the intrinsic one, the module's
	// for-of table cell's ref in a register.
	HandGetIter
	HandTraceSync
	// HandContExchange replaces the continuation-preserved data with the first argument and answers
	// the data it replaced, a native builtin as HandContSet is.
	HandContExchange
	// HandRealmBack is a return stub's switch back to the caller's realm from a callee the call kernel
	// entered in another realm (its record's RealmReturnBit), the record's word1 naming the caller's
	// realm in bits 48-55.
	HandRealmBack
	// HandStringCall is String called as a function, a native builtin: a String first argument is the
	// answer; everything else, and a construct, hands off.
	HandStringCall
	// HandStrCall is OpStrCall, String(b) as a value into out slot 0, the template's landing copying it
	// into slot a, while the global name const c is an intrinsic %String% (a function whose native
	// kernel is HandStringCall), read through the module's global box cache, whose cell's ref is in a
	// register: b itself for a String b, HandToString's answer for a Number, undefined, null or a Boolean.
	HandStrCall
	// HandArrayCtor is Array called or constructed, a native builtin: Array(n) of a Number n, an array
	// of n holes, or Array(...items) of no item, several, or one that is not a Number, an array of the
	// items, either of the constructor's own "prototype", answered into out slot 0.
	HandArrayCtor
	// HandSuperCall is super(R[b], ..., R[b+c-1]) into slot a, a apart from the arguments, in a derived
	// constructor whose this slot's displacement is in a register: a JavaScript base constructor its
	// construct's kernel would enter, called with an instance of new.target's own "prototype" left in
	// slot a, or a builtin base whose kernel constructs (new Map(), new Set()...) entered with new.target
	// as the constructor; the site binds this to the object returned, else to slot a.
	HandSuperCall
	// HandAppendSpread is OpAppendSpread, the elements of slot b appended to the array literal in slot
	// a: a dense copy of an array whose Array-values protocol is pristine, the module's for-of table
	// cell's ref in a register.
	HandAppendSpread
	// HandIterStep is OpIterStep, one step of an array pattern over an array iterator in slot b (its
	// cached next in b+1): the value into slot a, Bool(done) into slot c, the module's for-of table
	// cell's ref in a register.
	HandIterStep
	// HandIterClose is OpIterClose of the iterator in slot a, nothing for a done one (slot b) or an
	// array iterator no `return` can reach, the module's for-of table cell's ref in a register.
	HandIterClose
	// HandMapFor is the Map for-of fast path's ops by selector: OpForOfMapGuard (0, the module's for-of
	// table cell's ref in a register), OpMapIterNext (1) and OpMapEntryKV (2).
	HandMapFor
	// HandIterToArray is OpIterToArray, an array pattern's rest over an array iterator in slot b (its
	// cached next in b+1): a new array of the values left into slot a, true into slot c, the module's
	// for-of table cell's ref in a register.
	HandIterToArray
	// HandSetForEach and HandMapForEach are Set.prototype.forEach and Map.prototype.forEach, native
	// builtins answering a call on a table with no entry and a function callback: no call to make,
	// undefined. A table with entries, and any other call, hands off.
	HandSetForEach
	HandMapForEach
	// HandIsInteger is Number.isInteger, a native builtin: a Number's answer, false for an argument of
	// a primitive kind or an object; a Symbol or a BigInt hands off.
	HandIsInteger
	// HandStrValueOf is String.prototype.toString and valueOf, native builtins answering a String
	// this with itself; a String object hands off.
	HandStrValueOf
	// HandStrSlice and HandStrSubstring are String.prototype.slice and substring, native builtins
	// answering an ASCII string this between Number positions: this itself for the whole string, else
	// a new flat string of the range's bytes.
	HandStrSlice
	HandStrSubstring
	// HandNumToString is Number.prototype.toString, a native builtin answering an integer Number this
	// below 2^53 in magnitude with a radix from 2 to 36: a new flat string of its digits.
	HandNumToString
	// HandStrTrim, HandStrTrimStart and HandStrTrimEnd are String.prototype.trim, trimStart and
	// trimEnd, native builtins answering an ASCII string this as HandStrSlice does a range.
	HandStrTrim
	HandStrTrimStart
	HandStrTrimEnd
	// HandObjectKeys is Object.keys, a native builtin answering a plain object with no index key and
	// at most hkNewArrayMax enumerable string keys, in its own cell and its extension cells:
	// OpEnumKeys' array of them, with no walk up the chain, when the running realm is the function's.
	HandObjectKeys
	// HandParseInt is parseInt (Number.parseInt), a native builtin answering a String of an optional
	// sign and up to 15 decimal digits, radix 10 or none.
	HandParseInt
	// HandArrayJoin is Array.prototype.join, a native builtin answering an array of ASCII strings,
	// undefined and null with a string separator: a new flat string of the parts.
	HandArrayJoin
	// HandPromiseCatch is Promise.prototype.catch on a native promise while the realm's promise
	// protector holds, which keeps %Promise.prototype%.then the intrinsic: HandPromiseThen's then
	// with undefined and the argument.
	HandPromiseCatch
	// HandPromiseResolve is Promise.resolve with this the realm's %Promise% (its function's data:
	// %Promise%, %Promise.prototype%) while the realm's promise protector holds.
	HandPromiseResolve
	// HandEncodeURIComponent is encodeURIComponent, a native builtin answering a String with nothing
	// to escape with itself.
	HandEncodeURIComponent
	// HandLastIndexOf is String.prototype.lastIndexOf, handStrSearch's selector 4: one ASCII search
	// string over an ASCII this, the candidates from the last down.
	HandLastIndexOf
	// HandStrToUpper is String.prototype.toUpperCase, handStrRange's selector 5: an ASCII string with
	// no lower-case letter is itself, any other a new flat copy with a to z made upper case.
	HandStrToUpper
	// HandBoxLocals boxes slots a .. a+b-1 as HandBoxLocal boxes each, from one check of the allocation
	// buffer's room for b boxes.
	HandBoxLocals
	// HandFieldBits is an embedder fast path (js.FastFieldBits): a step on its first argument's
	// internal field of flag bits, a Number, which clears some of them, handing off when the field has
	// one of the bits its Go function acts on. The drain runs it as a react to's handler (drainStep).
	HandFieldBits
	// HandStreamStarted is an embedder fast path (js.FastStreamStarted): a readable stream
	// controller's start step, which sets its started bit when it is not to pull. The drain runs it as
	// HandFieldBits.
	HandStreamStarted
	// HandWritableStarted is an embedder fast path (js.FastWritableStarted): a writable stream
	// controller's start step, which sets its started bit when it has no write to start. The drain
	// runs it as HandFieldBits.
	HandWritableStarted
	// HandSinkWrote is an embedder fast path (js.FastSinkWrote): a writable stream controller's steps
	// when its sink's write fulfills, for a write that leaves its queue empty. The drain runs it as
	// HandFieldBits.
	HandSinkWrote
	// HandPromiseCtor is new Promise(executor), a native constructing builtin whose data its first
	// construct in Go sets: the promise, its resolving functions and the executor's call, whose
	// return comes back to the construct's landing (ConstructLanding) and whose throw rejects the
	// promise (ExecutorReturnBit).
	HandPromiseCtor
	// HandPromiseFinally is Promise.prototype.finally on a native promise while the realm's promise
	// protector holds, onFinally a function: its two thunks (its data, set at its first call in Go)
	// and HandPromiseThen's then of them.
	HandPromiseFinally
	// HandSlotGet and HandSlotSet are the getter and setter of an accessor whose value lives in the box
	// both functions close over (their upvalue 0, runtime.VM.NewSlotAccessor), native builtins: the
	// getter answers the box's value, an empty box (a lazy value not loaded) handing off; the setter
	// stores its first argument there and answers undefined. handGetterCall answers the getter with no
	// call where a property or global read calls it.
	HandSlotGet
	HandSlotSet
	// HandQueueCallback is a callback queue's enqueue (js.FastQueueCallback), a native builtin
	// appending its one function argument to the queue (its function's data slot 1, an array) with
	// undefined arguments and the continuation-preserved data, as runtime.VM.QueueCallback does.
	HandQueueCallback
	// HandPipeRead is an embedder fast path (js.FastPipeRead): a pipe's read once its writer is ready,
	// for a readable stream's empty queue, with a TransformStream's pull when it is needed. The drain
	// runs it as HandFieldBits.
	HandPipeRead
	// HandQueueJob is a callable job's enqueue (js.FastQueueJob, node's queueMicrotask), a native
	// builtin queueing its one function argument as runtime.VM.QueueJob does.
	HandQueueJob
	// HandSinkClosed is an embedder fast path (js.FastSinkClosed): a writable stream's steps when its
	// sink's close fulfills (WritableStreamFinishInFlightClose), for a writable stream. The drain runs it as
	// HandFieldBits.
	HandSinkClosed
	// HandIsInstance is an embedder fast path (js.FastInstanceOf): its first argument instanceof the
	// function in its data, as HandInstanceof answers it.
	HandIsInstance
	// HandGetLength is HandGetProp for the name "length" (KeyLength): an array's, a typed array's (as
	// handPropWalk proves its intrinsic getter answers) or a flat ASCII string's length at once,
	// anything else HandGetProp's.
	HandGetLength
	// HandMapSize and HandSetSize are the getters of Map.prototype.size and Set.prototype.size, native
	// builtins answering a Map's or a Set's live count; handGetterCall answers them with no call where
	// a property read calls them.
	HandMapSize
	HandSetSize
	// HandSetProtoObj is OpSetProtoObj of an object literal's `__proto__: v`, on the literal's plain
	// object: its [[Prototype]] v for an object or a function, null for null, unchanged for anything
	// else.
	HandSetProtoObj
	// HandGetPrivate is OpGetPrivate, slot a the value of slot b's own private data element keyed by
	// the private key in slot c, among the object's first hkPrivScanMax entries.
	HandGetPrivate
	// HandSetPrivate is OpSetPrivate, slot c into the box of slot a's own private data element keyed
	// by the private key in slot b, found as HandGetPrivate finds it.
	HandSetPrivate
	// HandFieldGetter is an embedder's field-test getter (js.FastFieldTest): a native builtin whose
	// getter call, where a property read calls it, answers a Boolean computed from a flag Number in the
	// internal fields of an own property's object, with no call. Called as a function it hands off.
	HandFieldGetter
	// HandFieldRead is an embedder's cached-field getter (js.FastFieldRead): a native builtin whose
	// getter call, where a property read calls it, answers the receiver's internal field, with no call,
	// once the field holds a value. Called as a function it hands off.
	HandFieldRead
	// HandClosureUpvalBox is OpClosureUpvalBox, slot a the box of upvalue c of the JavaScript function in
	// slot b.
	HandClosureUpvalBox
	// HandListAppend is list.append(x) on a Python list with room: the element counted one reference
	// more (the template's own), the answer None.
	HandListAppend
	// HandPyNewInstance makes an instance of a Python class from its construct plan (mem.PyCtor*) for
	// a call template that calls its __init__: R10 (X10) the plan's body, then the instance.
	HandPyNewInstance
	// HandPyStrLower and HandPyStrUpper are str.lower() and str.upper() of an ASCII str: the str
	// itself when no letter changes, else a new str made inline as Python's allocator makes one.
	HandPyStrLower
	HandPyStrUpper
	// HandSiteMiss is the call-site entry (mem.FnTabSiteOff) of a function with none of its own: back
	// to the call site's miss path, whose address the site's jump leaves in the return register.
	HandSiteMiss
	// HandAddPrivate is OpAddPrivate, slot c installed as the new private element of the object in
	// slot a keyed by the private key in slot b: its entry appended, holding a new box of the value.
	HandAddPrivate
	// HandHasPrivate is OpHasPrivate and OpHasPrivateMethod, slot a whether the object in slot b has an
	// own private element keyed by the private key in slot c, found as HandGetPrivate finds one;
	// HandGetPrivateMethod is OpGetPrivateMethod, slot a the function of its private method or what its
	// private getter returns.
	HandHasPrivate
	HandGetPrivateMethod
	// HandNewRegExp is OpNewRegExp, slot a a new RegExp object of the literal whose pattern and flags
	// are constants b and c.
	HandNewRegExp
	// HandDeleteIndex is OpDeleteIndex, slot a whether deleting the own property keyed by slot c from
	// the plain object in slot b succeeded: the entry shifted out of its cell or extension cell.
	// Selector 1 is OpDeleteProp, the key name constant c.
	HandDeleteIndex
	// HandToString is OpToString of a Number, undefined, null or a Boolean into out slot 0, the
	// template's landing copying it into slot a: a Number goes to GenNumberToString, the others to the
	// realm's interned strings.
	HandToString
	// HandAsyncEnd is the end of an async function's first segment that the call kernel entered
	// (handAsyncCall: its frame's record names the call's charge frame, AsyncCall*), from its return
	// stub (code 0) or an await's park (the park's code): the code in AX (arm64 R0), the record's
	// word1 in R10 (arm64 R6).
	HandAsyncEnd
	// HandCallSpread is OpCallSpread, R[a] = R[b+1](...R[b+2]) with this R[b], R[b+2] an array of at most c
	// elements in 16-byte slots, none a hole or an accessor: this, the function and the elements
	// copied into the frame from slot b+3 on (the compiler keeps c+2 slots free there), then HandCall
	// of that region. Anything else hands off, slots b to b+2 as they were.
	HandCallSpread
	// HandSuperCallSpread is OpSuperCallSpread, super(...R[b]) into slot a, R[b] an array as HandCallSpread
	// takes one: its elements copied into the frame from slot a+1 on (the compiler keeps c slots free
	// there), then HandSuperCall of them. Anything else hands off, slot b as it was.
	HandSuperCallSpread
	// HandPow is OpPow of two Numbers into out slot 0, the template's landing copying it into slot a:
	// the MathPow kernel over a copy of the two past the stack pointer, so the answer is Math.pow's.
	// Anything else, a full stack too, hands off.
	HandPow
	// HandGenEnd is the end of a generator's resume machine code made (handGenResume: its frame's
	// record names the resume's charge frame, AsyncCall* with GenCallFlag), from its return stub (code
	// 0) or a yield's park (the park's code): the code in AX (arm64 R0), the record's word1 in R10
	// (arm64 R6).
	HandGenEnd
	// HandGenNext is %GeneratorPrototype%.next(v) called (handCall's host arm): a generator's step
	// resumed in machine code (handGenResume) with v, its result a new iterator result object.
	HandGenNext
	// HandYieldStarResume is OpYieldStarResume's next step of a yield* over a generator whose next is
	// %GeneratorPrototype%.next: the inner generator resumed in machine code with R[c], its result a
	// new iterator result object in slot a and status 0 in slot a+1, the module's for-of table cell's
	// ref in a register.
	HandYieldStarResume
	// HandPyGenResume is a Python for loop's step of a plain generator parked at a yield machine code
	// can resume (value.GenNativeOff): its frame pushed as a call template pushes a callee's, its
	// registers moved in from its parked window, its call record naming the generator
	// (mem.PyRecGenOff), and its code entered at the park; its yield's or return's template pops it
	// back to the continuation in R11 (arm64 R17, a decline returning 4 bytes past it). R13 (arm64 R4)
	// holds the generator, R10 (arm64 R6) the consumer's instruction.
	HandPyGenResume
	// HandPyPackArgs is a call template's tuple of the arguments past a Python callee's parameters,
	// for its *args register (mem.FnTabFlagPyVarArgs): R9 (X4) the callee's entry, R10 (X10) the
	// window offset of the call's first argument and R12 (X11) the argument count.
	HandPyPackArgs
	// HandPyCountedSwap is a Python slot write's counts, entered by a call (amd64) or with its return in R17
	// (arm64): the new value (amd64 R12, R13; arm64 R13, R15) counted one more, the old one (RBX, R8; R7,
	// R8) one fewer. It answers with the zero flag set, or clear with nothing changed when the old value's
	// count would reach zero or the new value is dead (codegen pyWriteCounted).
	HandPyCountedSwap
	// HandPyIncRef counts one more reference to the value of kind R12 and payload R13 (arm64 R13, R15),
	// entered as HandPyCountedSwap: the zero flag clear, with nothing changed, for a dead object.
	HandPyIncRef
	// HandPyAlloc is codegen's pyAllocCells, entered as HandPyCountedSwap: blocks of R10's and R11's
	// bytes (arm64 R13, R14; the second 0 for none, the two of different sizes) into those registers,
	// the births log's word in AX (R9) and the cells logged in CX (R11), the zero flag set; clear,
	// with nothing taken, for a full births log or allocation off or out. Uses R9, R12 and R13 (R12,
	// R15 and R16).
	HandPyAlloc
	// HandPyAliveRange checks the R13 (arm64 R10) values from window displacement R12 on, entered as
	// HandPyCountedSwap: the zero flag clear when one is a dead object, which one more reference
	// would revive (codegen pyIncRefCheck). Uses R9, R12 and R13 (R7, R8, R10 and R12).
	HandPyAliveRange
	// HandPyFillElems copies the R13 (arm64 R10) values from window displacement R12 on into the
	// slots of the elements cell R11 names (arm64: whose block starts at address R15), each counted one
	// more, or, for a set bit of the mask in R9 (arm64 R11), its source slot emptied instead (a
	// move). The values must be live. Entered as HandPyCountedSwap; uses AX, CX, R8, R9 and R11 to
	// R13 (R7 to R12, R15 and R16).
	HandPyFillElems
	// HandPyDeathAlive checks the value at window displacement R12 (arm64 R12) as codegen pyAlive does, the
	// bound in R13 (arm64 R10), entered as HandPyCountedSwap: the zero flag clear when it is a mortal
	// object counted below the bound. Uses R11 (R7, R8 and R12).
	HandPyDeathAlive
	// HandPyDeathRelease lets go of the value at window displacement R12 (arm64 R12), which
	// HandPyDeathAlive found stays alive: a mortal object counted one fewer, the slot unbound. Entered
	// as HandPyCountedSwap; uses R11 and R13 (R7, R8, R10 and R12).
	HandPyDeathRelease
	// HandGetIC and HandSetIC are a property site's inline cache past the template's way 0 (docs/96),
	// jumped to with no ops: R12 the shaped receiver's ref, the site's entry's base in R8 (arm64 R15),
	// and BX (arm64 R13) the key's ref for a read, the value's slot offset for a write. A miss returns
	// to R11 (arm64 R17), a hit ICReturn bytes past it, a read's value in X0 (arm64 R14 and R15).
	HandGetIC
	HandSetIC
	NumHand
)

// RealmReturnBit marks a callee's call record (word1) when the call kernel switched realms to enter
// it: its return stub switches back (HandRealmBack).
const RealmReturnBit = 1 << 63

// ExecutorReturnBit marks the call record (word1) of a promise executor HandPromiseCtor entered: its
// return comes back to the construct's landing, which takes the promise from the construct's slot b,
// and a throw out of it rejects the promise with the reject function the call kernel left in slot
// b+1 (the driver's executor catch).
const ExecutorReturnBit = 1 << 62

// The realm table (mem.HdrRealmTab): an entry of 1<<hkRealmTabShift bytes per realm number, the header
// words hkObjectProto, hkArrayProto, hkFunctionProto, hkLegacyCallerAcc, hkLegacyArgsAcc, hkGlobalVal
// and hkRealmProtos in that order, then at hkRealmTabValid a word that is 1 once they are stored,
// with hkPromiseProto in its high half.
const (
	hkRealmTab        = mem.HdrRealmTab
	hkRealmTabShift   = 6
	hkRealmTabValid   = 56
	hkLegacyCallerAcc = mem.HdrLegacyCallerAcc
	hkLegacyArgsAcc   = mem.HdrLegacyArgsAcc
)

// A Unit is where a compilation unit's constant pool holds the runtime cells templates read.
type Unit struct {
	NameIC      uint32 // the per-name property inline cache (bytecode.Artifact.NameICConst)
	GlobalCache uint32 // the global box cache (bytecode.Artifact.GlobalCacheConst)
	FnMeta      uint32 // the function-meta cell (bytecode.Artifact.FnMetaConst)
	ForOfTable  uint32 // the for-of guard table (bytecode.Artifact.IntrinsicForOfTableConst)
	IterScratch uint32 // the scratch iterator result's mirror (bytecode.Artifact.IterScratchMirrorConst)
	TypeofTable uint32 // the kind→typeof-name table (bytecode.Artifact.TypeofTableConst)
	FoldTable   uint32 // the builtin fold table (bytecode.Artifact.IntrinsicFoldTableConst)
	PushTable   uint32 // the intrinsic ref table (bytecode.Artifact.IntrinsicPushTableConst)
	WideConsts  uint32 // the first wide constant (bytecode.Artifact.WideConstBase)
}

// The array slice fold's recorded refs (bytecode.FoldArraySlice), from its row's first slot of the
// fold table cell, which map's species proof reads, and an accessor cell's getter.
const (
	hkSliceArrayProto = mem.CellHeaderSize + 4*bytecode.SliceRefArrayProto
	hkSliceArrayCtor  = mem.CellHeaderSize + 4*bytecode.SliceRefArrayCtor
	hkSliceCtorEntry  = mem.CellHeaderSize + 4*bytecode.SliceRefCtorEntry
	hkSliceCtorKey    = mem.CellHeaderSize + 4*bytecode.SliceRefCtorKey
	hkSliceSpecEntry  = mem.CellHeaderSize + 4*bytecode.SliceRefSpecEntry
	hkSliceSpecKey    = mem.CellHeaderSize + 4*bytecode.SliceRefSpecKey
	hkSliceSpecGetter = mem.CellHeaderSize + 4*bytecode.SliceRefSpecGetter
	hkSpeciesBad      = value.PropAccessor | value.PropDeleted | value.PropPrivate
	hkAccGetter       = mem.CellHeaderSize + value.AccessorGetterOff
	// The buckets in use of an object's property hash index (hkPHCap's).
	hkPHUsed = mem.CellHeaderSize + value.PHUsedOff
)

// Ops packs a call's slot operands and selector.
func Ops(a, b, c uint16, sel uint8) uint64 {
	return uint64(a) | uint64(b)<<16 | uint64(c)<<32 | uint64(sel)<<48
}

// PropOps packs a property site's slot operands and its key's selector, which takes 16 bits (KeyMeta).
func PropOps(a, b, c, key uint16) uint64 {
	return uint64(a) | uint64(b)<<16 | uint64(c)<<32 | uint64(key)<<48
}

// GetPropKernel is the kernel of a property read whose key the selector key describes: HandGetLength
// for "length", HandGetProp for any other name.
func GetPropKernel(key uint16) HandKernel {
	if key&KeyLength != 0 {
		return HandGetLength
	}
	return HandGetProp
}

// What a property read's kernel is told of its key, in the selector.
const (
	KeyLength = 1 << 0 // "length"
	KeyTail   = 1 << 1 // a key a lazy function's tail defers (FuncFlagLazyTail): "prototype", "caller", "arguments"
	// keyComputed is an index read's key, which no inline cache entry names; keySymbol a symbol key,
	// never a canonical numeric string.
	keyComputed = 1 << 2
	keySymbol   = 1 << 3
	// KeyNoAppend is a property write's key that an append must leave to the bytecode tier, whose
	// choke point watches it: an index-like name, "length", "return".
	KeyNoAppend = 1 << 4
	// KeyByteLength, KeyByteOffset and KeyBuffer are the TypedArray getters' other keys, which a read
	// answers from the view's slots under the same protector as "length".
	KeyByteLength = 1 << 5
	KeyByteOffset = 1 << 6
	KeyBuffer     = 1 << 7
	// KeyExotic is the keys whose reads are mostly of exotic receivers (arrays, views), which a site's
	// shaped read would only miss.
	KeyExotic = KeyLength | KeyByteLength | KeyByteOffset | KeyBuffer
	// keyHas is an in operator's walk, past the selector Ops packs: whether the key is found, never
	// its value, and no getter called (handIn). keyOwn stops it at the receiver (hasOwnProperty), and
	// keyOut puts the answer in the out slot, a native builtin's, rather than slot a.
	keyHas = 1 << 8
	keyOwn = 1 << 9
	keyOut = 1 << 10
	// KeyMeta is a key a lazy function's meta defers (FuncFlagLazyMeta): "length", "name".
	KeyMeta = 1 << 11
	// KeyX0 is a read whose site stores a data property's value itself: the kernel leaves it in
	// registers (X0; R14 and R15 on arm64) and returns X0Return bytes past its return. A load right
	// after a store the kernel addressed through a register restarts Zen 4's pipeline (CALL's of the
	// method a GETPROP just read).
	KeyX0 = 1 << 12
)

// IdentityKinds are the kinds whose values are === exactly when their payloads are equal, and
// PlainKinds the kinds a value of another kind is never === to, each a mask of 1<<kind.
const (
	IdentityKinds = 1<<value.KindBool | 1<<value.KindUndefined | 1<<value.KindNull |
		1<<value.KindObject | 1<<value.KindFunction | 1<<value.KindSymbol
	PlainKinds = IdentityKinds | 1<<value.KindNumber | 1<<value.KindString | 1<<value.KindBigInt
)

// HandIndex is kernel k's entry's index in the table Table publishes.
func HandIndex(k HandKernel) int { return int(k) }

// The Python values the kernels read: the kinds, those whose values hold no counted reference
// (model.UncountedKinds) and those that do, and a counted cell's prefix word (py/runtime rc.go): the
// immortal and dead flags, and one reference.
const (
	hkPyKNone          = model.KNone
	hkPyKList          = model.KList
	hkPyUncounted      = model.UncountedKinds
	hkPyCountedLow     = model.CountedLow
	hkPyCountedHigh    = model.CountedHigh
	hkPyRCImmortal     = 1 << 8
	hkPyRCImmortalDead = 1<<8 | 1<<9
	hkPyRCDead         = 1 << 9
	hkPyElemKind       = mem.CellHeaderSize + value.ElemSlotsOff
	hkPyRCOne          = 1 << 16
	hkCellPrefix       = mem.CellPrefixSize
	hkHdrPyCounted     = mem.HdrPyCounted
	hkPyKindCounted    = model.KindCounted
	hkPyKObj           = model.KObj
	hkPyKClass         = model.KClass
	hkPyKType          = model.KType
	hkPyKBool          = model.KBool

	// A construct plan, and the words the inline allocators read: the births log, the ceiling, a free
	// block's link and the bytes taken off the free lists. A new instance holds two references.
	hkCtorInit     = mem.PyCtorInitOff
	hkCtorClass    = mem.PyCtorClassOff
	hkCtorTotal    = mem.PyCtorTotalOff
	hkCtorFree     = mem.PyCtorFreeOff
	hkCtorMold     = mem.PyCtorMoldOff
	hkCtorSlots    = mem.PyCtorSlotsOff
	hkBirthLog     = mem.HdrBirthLog
	hkBirthLogRoom = mem.BirthLogRoom
	hkPrefixLimit  = mem.HdrPrefixLimit
	hkFreeLink     = mem.FreeLinkOff
	hkFreePopped   = mem.BirthLogFreePopped
	hkPyPrefixTwo  = uint64(mem.TagPrefix) | 2*hkPyRCOne

	// A Python str cell (mem.AllocStringSlotN): its header with a StringSlot and ASCII bytes, the bytes
	// besides the text a block takes (prefix, header, length words and slot word), and a newborn's
	// prefix, counted by the template that takes it. The free lists' heads, from the births log's body.
	hkPyPrefixZero  = uint64(mem.TagPrefix)
	hkPyStrHeader   = uint64(value.TagString) | uint64(value.StrSlot|value.StrAsciiYes)<<16
	hkPyStrFixed    = mem.CellPrefixSize + mem.CellHeaderSize + mem.StringHeaderSize + 8
	hkFreeArenaMin  = mem.FreeArenaMin
	hkFreeArenaMax  = mem.FreeArenaMax
	hkFreeHeadsBase = mem.BirthLogFreeHeads - 4*mem.FreeArenaMin

	// A tuple (an elements cell of holey format), as a call template's: its block's bytes but its
	// slots', its header word but the size, and a newborn's prefix, the one reference of its slot.
	hkPyKTuple      = model.KTuple
	hkPyElemsBase   = mem.CellPrefixSize + mem.CellHeaderSize + value.ElemSlotsOff
	hkPyElemsHeader = uint64(value.TagElements) | uint64(value.ElemFmtHoley)<<value.ElemFmtAuxShift<<16
	hkPyPrefixOne   = uint64(mem.TagPrefix) | hkPyRCOne
)

// PyPlanBits is the log of the attribute plan table's entries, and of the method plan table's, whose
// entries are 1<<PyMethodPlanShift bytes; PyPlanHash is the multiplier both tables hash with.
const (
	PyPlanBits        = 12
	PyMethodPlanShift = 6
	PyPlanHash        = 0x9E3779B97F4A7C15
)

// The layout the kernels read, through go_asm.h.
const (
	hkKindBool     = value.KindBool
	hkKindString   = value.KindString
	hkKindUndef    = value.KindUndefined
	hkKindNull     = value.KindNull
	hkKindObject   = value.KindObject
	hkKindFunction = value.KindFunction

	// An undetectable object's mark (docs/81): ToBoolean is false.
	hkUndetectableAux     = value.ObjUndetectableAux
	hkUndetectableByteOff = value.ObjUndetectableByteOff
	hkKindMissing         = value.KindMissing
	hkKindSymbol          = value.KindSymbol
	hkKindBox             = value.KindBox
	hkKindContext         = value.KindContext

	// A context's parent, slot count and first slot, from the cell, and its header's tag.
	hkCtxParent = mem.CellHeaderSize + value.CtxParentOff
	hkCtxLen    = mem.CellHeaderSize + value.CtxLenOff
	hkCtxSlots  = mem.CellHeaderSize + value.CtxSlotsOff
	hkCtxTag    = value.TagContext

	hkIdentityKinds = IdentityKinds
	hkPlainKinds    = PlainKinds

	hkBody       = mem.CellHeaderSize // a cell's body: a box's value, a string's length
	hkObjInt     = mem.CellHeaderSize + value.ObjInternalOff
	hkFuncUpvals = mem.CellHeaderSize + value.FuncUpvalsOff

	// hkStrCursorMin is the bytes of a string not all ASCII past which Go counts its length, keeping
	// the count at the string cursor (mem.HdrStrCursor).
	hkStrCursorMin = mem.StrCursorMin

	// hkTenure is the tenure boundary in the sweep mirror cell (its word 2): a cell below it is
	// tenured, and a reference stored into one takes mem.Barrier.
	hkTenure = mem.CellHeaderSize + 8
	// hkOld marks an old cell (mem.FlagOld, in its header's GC flags byte at hkGCFlags): a reference
	// stored into one takes mem.Barrier unless hkRemembered says it already did. Bit hkOldBit.
	hkOld    = mem.FlagOld
	hkOldBit = 0
	// hkRemembered marks an old cell already in the remembered set (mem.FlagRemembered), where
	// mem.Barrier has nothing left to do: bit hkRememberedBit.
	hkRemembered    = mem.FlagRemembered
	hkRememberedBit = 2
	hkGCFlags       = 1
	hkSweepMirror   = mem.HdrSweepMirror
	hkHeapNext      = mem.HdrHeapNext
	hkHeapLimit     = mem.HdrHeapLimit
	// The allocation buffer's end and flags, the refill batch and its entries (labRefill).
	hkLabEnd       = mem.HdrLabEnd
	hkLabFlags     = mem.HdrLabFlags
	hkLabBatch     = mem.HdrLabBatch
	hkLabSave      = mem.HdrLabSave
	hkLabEntrySize = mem.LabEntrySize
	// The remembered set's cursor and end (u32 each), where REMEMBER pushes a cell (docs/95).
	hkRemSet = mem.HdrRemSet
	// An object's count, prototype and direct entries, and an entry's name, flags and value, from
	// the cell; an inline cache entry's fields, from the entry's base.
	hkObjCount = mem.CellHeaderSize + value.ObjCountOff
	// An append's shape step (docs/45): the object's shape word; the realm's root; a shape's trans
	// word, key, attributes and flags with the closed bit; a transition table's capacity and ways; the
	// flags no shaped object carries; the hash's attributes term for a data entry.
	hkObjShape       = mem.CellHeaderSize + value.ObjShapeOff
	hkObjectRoot     = mem.HdrObjectRootShape
	hkMirrorRoots    = mem.CellHeaderSize + value.MirrorPlainRootsOff
	hkPlainExactMax  = value.PlainExactMax
	hkTagShape       = value.TagShape
	hkShapeTrans     = mem.CellHeaderSize + value.ShapeTransOff
	hkShapeKey       = mem.CellHeaderSize + value.ShapeKeyOff
	hkShapeAttrs     = mem.CellHeaderSize + value.ShapeAttrsOff
	hkShapeFlags     = mem.CellHeaderSize + value.ShapeFlagsOff
	hkShapeProto     = mem.CellHeaderSize + value.ShapeProtoOff
	hkShapeClosed    = value.ShapeClosed
	hkShapeClosedBit = value.ShapeClosedBit
	hkSTCap          = mem.CellHeaderSize + value.ShapeTransCapOff
	hkSTUsed         = mem.CellHeaderSize + value.ShapeTransUsedOff
	hkSTEntries      = mem.CellHeaderSize + value.ShapeTransEntriesOff
	hkUnshapedFlags  = 0x7FFFFFFF &^ value.ShapedObjFlags
	hkDataAttrsHi    = value.DefaultDataAttrs << 24
	hkObjProto       = mem.CellHeaderSize + value.ObjProtoOff
	hkEntName        = mem.CellHeaderSize + value.ObjEntriesOff + value.PropNameOff
	hkEntFlags       = mem.CellHeaderSize + value.ObjEntriesOff + value.PropFlagsOff
	hkEntValue       = mem.CellHeaderSize + value.ObjEntriesOff + value.PropValueOff
	hkPropEntry      = value.PropEntrySize
	hkPropNotData    = value.PropAccessor | value.PropDeleted
	hkDirectProps    = value.DirectProps
	hkICEntry        = value.ICEntrySize
	// A transition SHAPESTEP makes (heap.Heap.ShapeChild): a shape's other words, its cell (a shape's
	// bytes of the budget, its root's count's), the tree's bound, the budget's header words, the
	// direct entry's value displacement, and what an edge of a data or a private entry adds to the
	// flags (heap.Heap.ShapeEdgeFlags) but for a symbol key's bit.
	hkShapeNProps    = mem.CellHeaderSize + value.ShapeNPropsOff
	hkShapeCount     = mem.CellHeaderSize + value.ShapeCountOff
	hkShapeRoot      = mem.CellHeaderSize + value.ShapeRootOff
	hkShapeLayout    = mem.CellHeaderSize + value.ShapeLayoutOff
	hkShapeLookup    = mem.CellHeaderSize + value.ShapeLookupOff
	hkShapeValueDisp = mem.CellHeaderSize + value.ShapeValueDispOff
	hkShapeTotal     = mem.CellHeaderSize + value.ShapeBodySize
	hkShapeHeader    = uint64(value.TagShape) | hkShapeTotal<<32
	// The tables SHAPEMAKE births beside a shape (heap.Heap.shapeTransAdd): one of 4 ways for a second
	// child, its cell, header and capacity and count words holding two ways; a table's head, before its
	// ways, and tag; the root's word for its tables' bytes.
	hkTrans4Total     = mem.CellHeaderSize + value.ShapeTransEntriesOff + 4*value.ShapeTransEntrySize
	hkTrans4Header    = uint64(value.TagShapeTrans) | hkTrans4Total<<32
	hkTrans4Words     = 4 | 2<<32
	hkShapePairTotal  = hkShapeTotal + hkTrans4Total
	hkShapeTableBytes = mem.CellHeaderSize + value.ShapeTableBytesOff
	hkTransHead       = mem.CellHeaderSize + value.ShapeTransEntriesOff
	hkTagShapeTrans   = value.TagShapeTrans
	hkShapeTreeBudget = value.ShapeTreeBudget
	hkShapeMetaUsed   = mem.HdrShapeMeta
	hkShapeMetaLimit  = mem.HdrShapeMeta + 4
	hkMaxShapedProps  = value.MaxShapedProps
	hkShapeDispBase   = mem.CellHeaderSize + value.ObjEntriesOff + value.PropValueOff
	hkShapeHasSymbol  = value.ShapeHasSymbol
	hkShapeHasShared  = value.ShapeHasShared
	hkShapeInherited  = value.ShapeClosed - 1
	hkDataEdge        = 0
	hkPrivEdge        = value.ShapeHasPrivate | value.ShapeHasShared
	hkTagSymbol       = value.TagSymbol
	// The megamorphic cache (value.MegaSet): its header word, a set's hash, a slot's size and words
	hkMegaIC       = mem.HdrMegaIC
	hkMegaSetBits  = value.MegaSetBits
	hkMegaSetShift = value.MegaSetShift
	hkMegaSlot     = value.MegaSlotSize
	hkMegaKey      = value.MegaKeyOff
	hkMegaHandler  = value.MegaHandlerOff
	hkMegaData     = value.MegaDataOff
	hkMegaGuard    = value.MegaGuardOff
	// An inline cache entry's words and its four ways' (value.ICEntrySize), past a cell header from
	// the entry's base.
	hkICGuard   = mem.CellHeaderSize + value.ICGuardOff
	hkICIndex   = mem.CellHeaderSize + value.ICIndexOff
	hkICShape0  = mem.CellHeaderSize + value.ICWayShapeOff
	hkICHand0   = hkICShape0 + 4
	hkICData0   = hkICShape0 + 8
	hkICShape1  = hkICShape0 + value.ICWaySize
	hkICHand1   = hkICShape1 + 4
	hkICData1   = hkICShape1 + 8
	hkICShape2  = hkICShape1 + value.ICWaySize
	hkICHand2   = hkICShape2 + 4
	hkICData2   = hkICShape2 + 8
	hkICShape3  = hkICShape2 + value.ICWaySize
	hkICHand3   = hkICShape3 + 4
	hkICData3   = hkICShape3 + 8
	hkICKindS   = value.ICKindShift
	hkICIndexM  = value.ICHandlerIndex
	hkICKindM   = 0xFFFFFFFF &^ value.ICHandlerIndex
	hkICProto   = value.ICLoadProto
	hkICDeep    = value.ICLoadProtoDeep
	hkICAbsent  = value.ICLoadAbsent
	hkICByProto = value.ICLoadProtoByProto
	hkICAbsentH = value.ICLoadAbsent << value.ICKindShift
	// The chain epoch the deep and absent ways hold under (value.ICGuardOff), the sweep mirror cell's
	// word 4; a chain link a walk recorded (value.ObjAppendProto), which gains an entry only on the
	// bytecode tier (heap.Heap.AppendSlot bumps the epoch).
	hkChainEpoch = mem.CellHeaderSize + 16
	hkChainLink  = value.ObjAppendProto
	// The function cell, the native function table, the frame and the call's header words.
	hkTagFuncCell = value.TagFuncCell
	hkTagBound    = value.TagBound
	hkTagWrapped  = value.TagWrappedFunc
	hkFuncKind    = mem.CellHeaderSize + value.FuncKindOff
	hkFuncTarget  = mem.CellHeaderSize + value.FuncTargetOff
	hkFuncHome    = mem.CellHeaderSize + value.FuncHomeOff
	// A spread's copied entry: writable, enumerable and configurable.
	hkPropEnumerable  = value.PropEnumerable
	hkPropDefaultData = value.DefaultDataAttrs
	hkObjBoxedProps   = value.ObjBoxedProps
	hkFuncKindJS      = value.FuncKindJS
	hkFuncIDShift     = value.ObjFuncIDShift
	hkFuncIDMax       = value.ObjFuncIDMax
	hkFnTab           = mem.HdrFnTable
	hkFnTabShift      = mem.FnTabEntryShift
	hkFnTabFrame      = mem.FnTabFrameOff
	hkFnTabMeta       = mem.FnTabMetaOff
	hkFnTabParams     = mem.FnTabParamsOff
	hkFnTabSite       = mem.FnTabSiteOff
	hkFnTabFlags      = mem.FnTabFlagsOff
	hkFnTabConsts     = mem.FnTabConstsOff
	hkFnTabLazyMeta   = mem.FnTabLazyMetaOff
	hkFnTabZero       = mem.FnTabZeroOff
	hkFnTabCall       = mem.FnTabCallOff
	hkFnNoDirect      = mem.FnTabFlagNoDirect | mem.FnTabFlagPy
	hkFnPlainCtor     = mem.FnTabFlagPlainCtor
	hkFnStrict        = mem.FnTabFlagStrict
	hkFnNoZero        = mem.FnTabFlagNoZero
	hkFnUpvalShift    = mem.FnTabUpvalShift
	hkFnArgc          = mem.FnTabFlagArgc
	hkFnRest          = mem.FnTabFlagRest
	// A getter takes no argument count or rest array: its call needs neither.
	hkGetterNoCall = hkFnNoDirect | hkFnArgc | hkFnRest
	hkInternHash   = mem.HdrInternHash
	hkIHCap        = mem.CellHeaderSize + value.IHCapOff
	hkIHBuckets    = mem.CellHeaderSize + value.IHBucketsOff
	hkFrameHeader  = mem.FrameHeaderSize
	hkStackSP      = mem.HdrStackSP
	hkStackLimit   = mem.HdrStackLimit
	hkCurrent      = mem.HdrCurrent
	hkRealm        = mem.HdrRealmID
	hkHostCall     = mem.HdrHostCall
	hkGlobalVal    = mem.HdrGlobalThisPayload
	hkScratch0     = mem.HdrScratch0
	hkScratch1     = mem.HdrScratch1
	hkScratch2     = mem.HdrScratch2
	hkScratch3     = mem.HdrScratch3
	// handPropWalk's way key past the receiver: its shape, or its prototype's ref (docs/91 §8).
	hkWayKey = mem.HdrScratch3 + 4
	// A builtin kernel's call of a JavaScript function machine code makes (docs/94): the core header
	// words, the outcome and the run's word, and the byte displacements of the continuation frame's
	// window slots.
	hkCoreOut       = mem.HdrCoreOut
	hkCoreResume    = mem.HdrCoreResume
	hkCoreResumeAux = mem.HdrCoreResumeAux
	hkCoreCallX     = mem.HdrCoreCallX
	hkCoreCallY     = mem.HdrCoreCallY
	hkCorePending   = mem.HdrCorePending
	hkKernelCont    = mem.HdrKernelCont
	hkOutCallJS     = uint32(coreout.OutCallJS)
	hkInResume      = uint32(coreout.InResume)
	hkCJState       = coreout.CallJSState * mem.SlotSize
	hkCJAux         = coreout.CallJSAux * mem.SlotSize
	hkCJFirst       = coreout.CallJSFirst * mem.SlotSize
	hkCJOps         = coreout.CallJSOps * mem.SlotSize
	hkCJThis        = coreout.CallJSThis * mem.SlotSize
	hkCJFn          = coreout.CallJSFn * mem.SlotSize
	hkCJArgs        = coreout.CallJSArgs * mem.SlotSize
	// An object's flags; the flags under which a define takes the bytecode tier
	// (defineOwnProp's non-extensible refusal, a scope object's shared slots, a typed array's length, an
	// object a protector watches); a literal's attributes.
	hkObjFlags    = mem.CellHeaderSize + value.ObjFlagsOff
	hkDefineFlags = value.ObjNonExtensible | value.ObjBoxedProps | value.ObjTAKindProto | value.ObjTAProto | value.ObjWatched
	hkDataAttrs   = value.DefaultDataAttrs
	// A private element's entry flags, and what its shape edge records of it (heap.Heap.entryAttrs of
	// a boxed private entry) with the hash's attributes term.
	hkPrivFlags   = value.PropPrivate | value.PropWritable | value.PropConfigurable
	hkPrivAttrs   = hkPrivFlags&value.ShapeAttrMask | value.ShapeAttrShared
	hkPrivAttrsHi = hkPrivAttrs << 24 & 0xFFFFFFFF
	// A plain object's summary of its names: the count it was taken at, at hkNamesShift, the names' bits
	// from hkNamesBits.
	hkNamesShift     = value.ObjNamesShift
	hkNamesStampBits = value.ObjNamesStampBits
	hkNamesMax       = value.ObjNamesMax
	hkNamesBits      = value.ObjNamesBitsShift
	// The global box cache: its live generation, and an entry's box and generation seen.
	hkGCacheGen      = mem.CellHeaderSize + value.GCacheGenOff
	hkGCacheBox      = mem.CellHeaderSize + value.GCacheEntriesOff
	hkGCacheSeen     = mem.CellHeaderSize + value.GCacheEntriesOff + 4
	hkGCacheDataMask = value.GCacheDataMask
	// The forward object of a realm whose global forwards its reads, which reads as the global.
	hkGCacheForward = mem.CellHeaderSize + value.GCacheForwardOff
	// A writable data binding's entry: its generation seen with the writable bit; an accessor's, with
	// the accessor bit; a forwarded read's, with both.
	hkGCacheWritable    = value.GCacheWritableBit
	hkGCacheAccessor    = value.GCacheAccessorBit
	hkGCacheForwardBits = value.GCacheForwardBits
	// The operands' top bit handGetGlobal sets for handGetterCall: a global's getter, this the global
	// object (no operation's selector reaches it).
	hkOpsGlobal = 63
	// A plain object's cell and its birth header; Object.prototype's header word.
	hkObjTotal     = (mem.CellHeaderSize + value.ObjBodySize + 7) &^ 7
	hkObjHeader    = uint64(value.TagObject) | hkObjTotal<<32
	hkObjectProto  = mem.HdrObjectProto
	hkEntriesStart = mem.CellHeaderSize + value.ObjEntriesOff
	// A plain object's cell of four direct entries (an array iterator's three private slots) and of two
	// (encodeInto's answer), and their birth headers.
	hkObj4Total  = hkEntriesStart + 4*value.PropEntrySize
	hkObj4Header = uint64(value.TagObject) | hkObj4Total<<32
	hkObj2Total  = hkEntriesStart + 2*value.PropEntrySize
	hkObj2Header = uint64(value.TagObject) | hkObj2Total<<32
	// An exotic object's cell (an array's, a promise's), one direct entry, and its birth header.
	hkExoObjTotal  = (mem.CellHeaderSize + value.ExoObjBodySize + 7) &^ 7
	hkExoObjHeader = uint64(value.TagObject) | hkExoObjTotal<<32
	hkExoDirect    = value.ExoDirectProps
	// An elements cell: its tag, its format (the tag word's top byte), its length, capacity and slots.
	hkTagElements = value.TagElements
	hkElemFmt     = value.ElemFmtTagShift / 8
	hkElemStride8 = value.ElemFmtStrideBits
	hkElemDouble  = value.ElemFmtDoubleBit
	hkElemHoley   = value.ElemFmtHoleyBit
	// An append's conditions: the array extensible, its length writable, its prototype the one whose
	// chain holds no indexed property (mem.HdrIdxFreeProto).
	hkElemFlags    = mem.CellHeaderSize + value.ElemFlagsOff
	hkArrayLenRO   = value.ArrayLengthNonWritable
	hkObjNonExt    = value.ObjNonExtensible
	hkIdxFreeProto = mem.HdrIdxFreeProto
	hkElemLength   = mem.CellHeaderSize + value.ElemLengthOff
	hkElemCap      = mem.CellHeaderSize + value.ElemCapOff
	hkElemSlots    = mem.CellHeaderSize + value.ElemSlotsOff
	hkElemSlots8   = mem.CellHeaderSize + value.ElemSlots8Off
	hkKindElemDesc = value.KindElemDesc
	hkKindSmi      = value.KindSmi
	// A property write's refusals: an accessor, a tombstone, a non-writable property, a module namespace,
	// an object a protector watches (whose writes latch in setEntryValue).
	hkPropWritable = value.PropWritable
	hkSetFlags     = value.ObjModuleNamespace | value.ObjWatched
	hkObjWatched   = value.ObjWatched
	// The internal cells whose objects' named properties are their own entries, as a plain object's.
	hkNamedOrdinary = value.NamedOrdinaryCells
	// A function's birth: a function object's and FuncCell's sizes and headers (the object of one the
	// birth kernel makes, its length and name deferred, is a LazyFuncObjBodySize one), Function.prototype,
	// the function-meta cell's name key, the lazy-tail and lazy-meta flags.
	hkFnObjTotal      = (mem.CellHeaderSize + value.FuncObjBodySize + 7) &^ 7
	hkFnObjHeader     = uint64(value.TagObject) | hkFnObjTotal<<32
	hkLazyFnObjTotal  = (mem.CellHeaderSize + value.LazyFuncObjBodySize + 7) &^ 7
	hkLazyFnObjHeader = uint64(value.TagObject) | hkLazyFnObjTotal<<32
	hkFnCellTotal     = (mem.CellHeaderSize + value.FuncBodySize + 7) &^ 7
	hkFnCellHeader    = uint64(value.TagFuncCell) | hkFnCellTotal<<32
	hkFunctionProto   = mem.HdrFunctionProto
	hkAsyncFnProto    = mem.HdrAsyncFunctionProto
	hkObjNext         = mem.CellHeaderSize + value.ObjNextOff
	hkFnMetaName      = mem.CellHeaderSize + value.FnMetaKeyName
	hkLazyTail        = value.FuncFlagLazyTail
	hkLazyMeta        = value.FuncFlagLazyMeta
	hkBoxTotal        = (mem.CellHeaderSize + value.BoxBodySize + 7) &^ 7
	hkBoxHeader       = uint64(value.TagValueBox) | hkBoxTotal<<32
	hkInt64Invalid    = -1 << 63
	hkNumMinusOne     = -0x4010000000000000 // math.Float64bits(-1) as an int64
	// The for-of table cell's words (value.ForOf*ID): its armed probe, the realm's Array.prototype and
	// the chain %ArrayIteratorPrototype% may have; the latches mirrored on its flags; an array method's
	// words from its start; and a recorded entry's name, flags and value from the probe word.
	hkForOfArmed      = mem.CellHeaderSize + 4*value.ForOfAPIterProbeID
	hkForOfArrayProto = mem.CellHeaderSize + 4*value.ForOfArrayProtoID
	hkForOfIterProto  = mem.CellHeaderSize + 4*value.ForOfArrayIterProtoID
	hkForOfIteratorP  = mem.CellHeaderSize + 4*value.ForOfIteratorProtoID
	hkForOfObjectP    = mem.CellHeaderSize + 4*value.ForOfObjectProtoID
	hkForOfLatches    = value.ObjForOfProtoPatched | value.ObjIterReturnDefined
	hkIterReturnDef   = value.ObjIterReturnDefined
	hkMethodProbe     = mem.CellHeaderSize + 4*value.ArrayMethodProbe
	hkMethodKey       = mem.CellHeaderSize + 4*value.ArrayMethodKey
	hkMethodFn        = mem.CellHeaderSize + 4*value.ArrayMethodFn
	hkProbeName       = mem.CellHeaderSize + value.PropNameOff
	hkProbeFlags      = mem.CellHeaderSize + value.PropFlagsOff
	hkProbeValue      = mem.CellHeaderSize + value.PropValueOff
	// A property read's walk: the key's selector bits; a primitive's wrapper prototype by kind; a string's
	// tag, length and ASCII state, and a key's canonical-numeric mark; the exotics a level can be and
	// their facts (a typed array's length protector and view, its buffer's flags); an object's cell size,
	// direct capacities and extension cells; the entry flags a read stops at or skips; the hash index.
	hkKeyLength   = KeyLength
	hkKeyTail     = KeyTail
	hkKeyTailBit  = 48 + 1
	hkKeyLenBit   = 48 + 0
	hkKeyMeta     = KeyMeta
	hkKeyMetaBit  = 48 + 11
	hkKeyNoAppend = KeyNoAppend
	hkKeyComputed = keyComputed
	hkKeyHas      = keyHas
	hkKeyHasBit   = 48 + 8
	hkKeyOwn      = keyOwn
	hkKeyOwnBit   = 48 + 9
	hkKeyOut      = keyOut
	hkKeyOutBit   = 48 + 10
	hkKeyX0Bit    = 48 + 12
	hkX0Return    = X0Return
	hkICReturn    = ICReturn
	// The function-meta cell's interned tail key names (value.FnMeta*).
	hkFnMetaPrototype = mem.CellHeaderSize + value.FnMetaKeyPrototype
	hkFnMetaCaller    = mem.CellHeaderSize + value.FnMetaKeyCaller
	hkFnMetaArguments = mem.CellHeaderSize + value.FnMetaKeyArguments
	hkKeySymbol       = keySymbol
	hkKeyComputedBit  = 2
	hkABNoWrite       = hkABNotInline | value.ABImmutable
	hkHandMapNew      = HandMapNew
	hkGenMathPow      = GenMathPow
	hkHandFuncCall    = HandFuncCall
	hkHandGenNext     = HandGenNext
	hkHandFuncApply   = HandFuncApply
	hkHandReflect     = HandReflectApply
	hkHandStringCall  = HandStringCall
	// A bound function's cell (value.Bound*): its target, its this's box, its arguments' array.
	hkBoundTarget     = mem.CellHeaderSize + value.BoundTargetOff
	hkBoundThis       = mem.CellHeaderSize + value.BoundThisOff
	hkBoundArgs       = mem.CellHeaderSize + value.BoundArgsOff
	hkHandSetNew      = HandSetNew
	hkHandSlotGet     = HandSlotGet
	hkHandMapSize     = HandMapSize
	hkHandSetSize     = HandSetSize
	hkNumHand         = NumHand
	hkHandWeakMapNew  = HandWeakMapNew
	hkHandWeakSetNew  = HandWeakSetNew
	hkHTInitCap       = value.HTInitCap
	hkMapTableTotal   = (mem.CellHeaderSize + (value.HTHeaderSize+value.HTInitCap*4+7)&^7 + value.HTInitCap*value.HTMapStride + value.HTInitCap*4 + 7) &^ 7
	hkSetTableTotal   = (mem.CellHeaderSize + (value.HTHeaderSize+value.HTInitCap*4+7)&^7 + value.HTInitCap*value.HTSetStride + value.HTInitCap*4 + 7) &^ 7
	hkKeySymbolBit    = 3
	hkLengthKey       = mem.HdrLengthKey
	hkNameKey         = mem.HdrNameKey
	hkStrInterned     = value.StrInterned
	hkTAKind          = mem.CellHeaderSize + value.TAKindOff
	hkTAOffset        = mem.CellHeaderSize + value.TAOffsetOff
	hkABData          = mem.CellHeaderSize + value.ABDataOff
	hkCharTable       = mem.HdrCharTable
	hkHasIndexed      = value.ObjHasIndexedEntry
	hkSymPrivate      = value.SymPrivateAux
	hkTAInt8          = value.TAInt8
	hkTAUint8         = value.TAUint8
	hkTAUint8Clamped  = value.TAUint8Clamped
	hkTAInt16         = value.TAInt16
	hkTAUint16        = value.TAUint16
	hkTAInt32         = value.TAInt32
	hkTAUint32        = value.TAUint32
	hkTAFloat32       = value.TAFloat32
	hkTAFloat64       = value.TAFloat64
	hkKindNumber      = value.KindNumber
	hkRealmProtos     = mem.HdrRealmProtos
	hkTagString       = value.TagString
	hkTagConsString   = value.TagConsString
	hkConsLen         = mem.CellHeaderSize + value.ConsLenOff
	hkConsLeft        = mem.CellHeaderSize + value.ConsLeftOff
	hkConsRight       = mem.CellHeaderSize + value.ConsRightOff
	hkKindBigInt      = value.KindBigInt
	hkBigHead         = mem.CellHeaderSize + value.BigSignOff
	hkBigBytes        = mem.CellHeaderSize + value.BigBytesOff
	hkStrAux          = 2
	hkAsciiMask       = value.StrAsciiMask
	hkAsciiYes        = value.StrAsciiYes
	hkAsciiNo         = value.StrAsciiNo
	hkStrBytes        = mem.CellHeaderSize + mem.StringHeaderSize
	hkStrCanonNumeric = value.StrCanonNumeric
	hkTagArrayDict    = value.TagArrayDict
	hkTagTypedArray   = value.TagTypedArray
	hkTagProxy        = value.TagProxy
	hkTagPrimitive    = value.TagPrimitive
	hkTagArguments    = value.TagArguments
	hkObjNamespace    = value.ObjModuleNamespace
	hkTAShadowed      = value.ObjTALengthShadowed
	hkTAKindProto     = value.ObjTAKindProto
	hkTAProto         = value.ObjTAProto
	hkTALen           = mem.CellHeaderSize + value.TALengthOff
	hkTAFlags         = mem.CellHeaderSize + value.TAFlagsOff
	hkTABuffer        = mem.CellHeaderSize + value.TABufferOff
	hkABFlags         = mem.CellHeaderSize + value.ABFlagsOff
	hkABDetached      = value.ABDetached
	hkABNotFixed      = value.ABResizable | value.ABShared
	hkABNotInline     = hkABNotFixed | value.ABExternal
	hkCellSize        = 4
	hkCellAux         = 2 // the header's Aux: an upvalue array's box count
	hkFnDirect        = value.FuncDirectProps
	hkExtEntries      = mem.CellHeaderSize + value.ExtEntriesOff
	// hkWalkArms marks handPropWalk's depth register for a walk that starts at a primitive's
	// prototype, depth 1, whose proto arms it probes before the level's own entries.
	hkWalkArmsBit        = 8
	hkWalkArms           = 1 << hkWalkArmsBit
	hkExtNext            = mem.CellHeaderSize + value.ExtNextOff
	hkExtHash            = mem.CellHeaderSize + value.ExtHashOff
	hkExtProps           = value.ExtProps
	hkPropAccessor       = value.PropAccessor
	hkPropValue          = value.PropValueOff
	hkFuncFlags          = mem.CellHeaderSize + value.FuncFlagsOff
	hkFuncCtorShape      = mem.CellHeaderSize + value.FuncCtorShapeOff
	hkNativeShift        = value.FuncFlagNativeShift
	hkGoCallee           = mem.HdrGoCallee
	hkGoCall             = mem.HdrGoCall
	hkGoCallConstructBit = GoCallConstructBit
	hkGoCallForwardBit   = GoCallForwardBit
	hkGoCallGetterBit    = GoCallGetterBit
	hkGoCallProxyBit     = GoCallProxyBit
	hkGoCallLayouts      = GoCallLayouts >> 56
	hkCtorCapShift       = value.FuncFlagCtorCapShift
	hkNoAppendBit        = 4
	hkTAKeys             = KeyLength | KeyByteLength | KeyByteOffset | KeyBuffer
	hkByteLengthBit      = 5
	hkByteOffsetBit      = 6
	hkBufferBit          = 7
	// hkTAShifts is log2 of each element kind's size, a nibble per kind.
	hkTAShifts = 1<<(4*value.TAInt16) | 1<<(4*value.TAUint16) | 2<<(4*value.TAInt32) | 2<<(4*value.TAUint32) |
		2<<(4*value.TAFloat32) | uint64(3)<<(4*value.TAFloat64) | uint64(1)<<(4*value.TAFloat16) |
		uint64(3)<<(4*value.TABigInt64) | uint64(3)<<(4*value.TABigUint64)
	hkTagMapTable     = value.TagMapTable
	hkTagSetTable     = value.TagSetTable
	hkTagWeakMapTable = value.TagWeakMapTable
	hkTagWeakSetTable = value.TagWeakSetTable
	hkHTSize          = mem.CellHeaderSize + value.HTSizeOff
	hkHTUsed          = mem.CellHeaderSize + value.HTUsedOff
	hkHTDataCap       = mem.CellHeaderSize + value.HTDataCapOff
	hkHTBucketCnt     = mem.CellHeaderSize + value.HTBucketCntOff
	hkHTStride        = mem.CellHeaderSize + value.HTStrideOff
	hkHTBuckets       = mem.CellHeaderSize + value.HTHeaderSize
	hkHTHeaderSize    = value.HTHeaderSize
	hkHTMapStride     = value.HTMapStride
	hkHTSetStride     = value.HTSetStride
	hkHTEmpty         = value.HTEmpty
	hkMix64           = 0xff51afd7ed558ccd
	hkFNVBasis        = 2166136261
	hkFNVPrime        = 16777619
	hkContinuation    = mem.HdrContinuation
	hkArrayProto      = mem.HdrArrayProto
	hkElemFmtDouble   = value.ElemFmtDouble
	hkElemFmtHoley    = value.ElemFmtHoley
	hkElemFmtInt32    = value.ElemFmtInt32
	hkElemCellBase    = mem.CellHeaderSize + value.ElemSlotsOff
	hkNewArrayMax     = 64
	hkTagPropExt      = value.TagPropExt
	hkExtTotal        = mem.CellHeaderSize + value.ExtBodySize
	hkExtHeader       = uint64(value.TagPropExt) | hkExtTotal<<32
	// hkAppendMax is the property count past which an append leaves the hash index to the bytecode
	// tier (heap.PropHashThreshold less one).
	hkAppendMax       = 31
	hkConsThreshold   = value.ConsThreshold
	hkConsTotal       = (mem.CellHeaderSize + value.ConsBodySize + 7) &^ 7
	hkConsHeader      = uint64(value.TagConsString) | hkConsTotal<<32
	hkStrHeader       = uint64(value.TagString) | uint64(value.StrAsciiYes)<<16
	hkStrCellBase     = mem.CellHeaderSize + mem.StringHeaderSize
	hkHandlerSP       = mem.HdrHandlerSP
	hkHasInstanceSym  = mem.HdrHasInstanceSym
	hkPrototypeKey    = mem.HdrPrototypeKey
	hkHandlerStack    = mem.HdrHandlerStack
	hkSpareHandlers   = mem.HdrSpareHandlers
	hkFinallyBit      = value.HandlerFinallyBit
	hkHdlrFrame       = mem.CellHeaderSize + value.HdlrFrameOff
	hkHdlrFunc        = mem.CellHeaderSize + value.HdlrFuncOff
	hkHdlrCatchPC     = mem.CellHeaderSize + value.HdlrCatchPCOff
	hkHdlrCatchReg    = mem.CellHeaderSize + value.HdlrCatchRegOff
	hkFuncKindHost    = value.FuncKindHost
	hkJitCore         = mem.HdrJitCore
	hkPropHidden      = value.PropDeleted | value.PropPrivate
	hkPrivScanMax     = 64 // the most entries handGetPrivate scans for a private element
	hkPropPrivate     = value.PropPrivate
	hkPropNotPlain    = value.PropAccessor | value.PropDeleted | value.PropPrivate
	hkHandFieldGetter = HandFieldGetter
	hkHandFieldRead   = HandFieldRead
	hkTagObject       = value.TagObject
	hkFastData        = mem.CellHeaderSize + value.FuncFastDataOff
	// A typed array's and an ArrayBuffer's birth (handEncode): the view cell's size and header, the
	// buffer cell's tag and fields, and the most bytes a birth in machine code takes.
	hkTATotal        = (mem.CellHeaderSize + value.TABodySize + 7) &^ 7
	hkTAHeader       = uint64(value.TagTypedArray) | hkTATotal<<32
	hkTagArrayBuffer = value.TagArrayBuffer
	hkABByteLen      = mem.CellHeaderSize + value.ABByteLenOff
	hkABMax          = mem.CellHeaderSize + value.ABMaxByteLenOff
	hkEncodeMax      = 4096
	hkU8LenMax       = 1 << 16 // the most bytes new Uint8Array(n) zeroes in machine code
	hkPHCap          = mem.CellHeaderSize + value.PHCapOff
	hkPHBuckets      = mem.CellHeaderSize + value.PHBucketsOff
	hkPHBucket       = value.PHBucketSize
	hkPHMul          = 2654435761
	// A promise's cell and a reaction's, as hostPromiseThen's %Promise% path makes them; the realm's
	// promise protector and the job queue's tail word (its head word 4 bytes before it, as a pending
	// promise's head word is before its tail word).
	hkTagPromise   = value.TagPromise
	hkPromState    = mem.CellHeaderSize + value.PromStateOff
	hkPromTail     = mem.CellHeaderSize + value.PromReactTailOff
	hkPromHandled  = uint32(value.PromHandledAux) << 16
	hkPromRejected = value.PromiseRejected
	hkPromTotal    = (mem.CellHeaderSize + value.PromBodySize + 7) &^ 7
	hkPromHeader   = uint64(value.TagPromise) | hkPromTotal<<32
	hkReactNext    = mem.CellHeaderSize + value.ReactNextOff
	hkReactFulfill = mem.CellHeaderSize + value.ReactFulfillOff
	hkReactReject  = mem.CellHeaderSize + value.ReactRejectOff
	hkReactCtx     = mem.CellHeaderSize + value.ReactCtxOff
	hkReactTotal   = (mem.CellHeaderSize + value.ReactBodySize + 7) &^ 7
	hkReactHeader  = uint64(value.TagReaction) | hkReactTotal<<32
	hkPromiseProto = mem.HdrPromiseProto
	hkJobTail      = mem.HdrJobTail
	hkMaxDense     = value.MaxDenseElems
	// hkRejectCallback is the VM's promise reject callback byte: a resolving function called after its
	// promise was resolved is left to Go while it is set.
	hkRejectCallback = mem.HdrRejectCallback
	// hkSpreadMax bounds the elements a spread copies in machine code, which has no poll.
	hkSpreadMax = 1 << 16
	// The Set protocol's words (value.ForOfSetProtoID..): %Set.prototype% and %SetIteratorPrototype%; a
	// spread's source format word for a Set's keys (bit 0: they may be references).
	hkForOfSetProto = mem.CellHeaderSize + 4*value.ForOfSetProtoID
	hkForOfSetIterP = mem.CellHeaderSize + 4*value.ForOfSetIterProtoID
	hkSpreadSetKeys = 8 | value.ElemFmtHoleyBit
	// The Map protocol's words (value.ForOfMapProtoID..): %Map.prototype%, %MapIteratorPrototype% and
	// the chain above it; the table bit a guarded loop sets (its indices stay put).
	hkForOfMapProto  = mem.CellHeaderSize + 4*value.ForOfMapProtoID
	hkForOfMapIterP  = mem.CellHeaderSize + 4*value.ForOfMapIterProtoID
	hkForOfMapUp     = mem.CellHeaderSize + 4*value.ForOfMapIterUpID
	hkForOfMapObjP   = mem.CellHeaderSize + 4*value.ForOfMapObjectProtoID
	hkHTFastIterated = value.HTFastIterated
	// A template literal joins flat below this many bytes; a longer one is the bytecode tier's rope.
	hkTemplateFlat = 1024

	// The built-in iterator step's words (value.ForOfMapIterNextID..): an array iterator's next and its
	// three slot keys, the Map and Set iterators' next and keys, the Array.prototype of a pair; a
	// private slot's flags.
	hkForOfNextFn    = mem.CellHeaderSize + 4*value.ForOfNextFnID
	hkForOfArrayKeys = mem.CellHeaderSize + 4*value.ForOfArrayKeyID
	hkForOfMapNext   = mem.CellHeaderSize + 4*value.ForOfMapIterNextID
	hkForOfSetNext   = mem.CellHeaderSize + 4*value.ForOfSetIterNextID
	hkForOfMapKeys   = mem.CellHeaderSize + 4*value.ForOfMapIterKeysID
	hkForOfSetKeys   = mem.CellHeaderSize + 4*value.ForOfSetIterKeysID
	hkForOfPairProto = mem.CellHeaderSize + 4*value.ForOfIterArrayProtoID
	// An entries step's pair: an elements cell of two 16-byte slots, which may hold any value.
	hkPairElemTotal  = mem.CellHeaderSize + value.ElemSlotsOff + 32
	hkPairElemHeader = uint64(value.TagElements) | uint64(value.ElemFmtHoley)<<24 | hkPairElemTotal<<32

	// An arguments object's birth (handCall, for a callee whose entry carries hkFnArgc and hkFnRest):
	// the realm protos cell's words, the brand cell and a strict callee's accessor cell, the attributes
	// of length, @@iterator and a sloppy callee's callee.
	hkFnArgsObj   = hkFnArgc | hkFnRest
	hkArgsValues  = mem.CellHeaderSize + 4*value.RealmArgsValuesSlot
	hkArgsThrower = mem.CellHeaderSize + 4*value.RealmArgsThrowerSlot
	hkArgsCallee  = mem.CellHeaderSize + 4*value.RealmArgsCalleeSlot
	hkArgsIter    = mem.CellHeaderSize + 4*value.RealmArgsIterSlot
	hkArgsIdx     = mem.CellHeaderSize + 4*value.RealmArgsIndexSlot
	hkArgsMax     = value.RealmArgsIndexKeys
	hkArgsTotal   = (mem.CellHeaderSize + value.ArgsSlotsOff + 7) &^ 7
	hkArgsHeader  = uint64(value.TagArguments) | hkArgsTotal<<32
	hkAccTotal    = (mem.CellHeaderSize + value.AccessorBodySize + 7) &^ 7
	hkAccHeader   = uint64(value.TagAccessor) | hkAccTotal<<32
	hkWCAttrs     = value.PropWritable | value.PropConfigurable

	// A Uint8Array view's birth (handU8New): the kernel's id, the buffer's tag and byte length, the
	// view cell's size and header.
	hkHandU8New = HandU8New
	// Array's own kernel (handArrayCtor), which handConstruct enters too.
	hkHandArrayCtor = HandArrayCtor
	// A derived constructor handConstruct enters (value.FuncFlagDerivedEnter): its flag's bit, and
	// the selector bit (50) that tells handCallJS the construct's this is unbound.
	hkDerivedEnterBit = 8
	hkDerivedEnter    = value.FuncFlagDerivedEnter
	hkDerivedChecked  = value.FuncFlagDerivedChecked
	// The instance super() births for a JavaScript base constructor (handSuperCall): a plain object of
	// new.target's direct capacity when it is a derived constructor (derivedInstanceCap), else the
	// default one, and its root's layout (noteDerived), the default capacity's plus the difference.
	hkSuperCap    = value.DirectProps
	hkSuperLayout = value.ShapePlainLayout

	// An array iterator's birth (handGetIter): the for-of table's Array.prototype[@@iterator] and
	// %ArrayIteratorPrototype%.next latch, and a private slot's flags.
	hkForOfPatched = value.ObjForOfProtoPatched
	hkPrivSlot     = value.PropPrivate | value.PropWritable
)

// A megamorphic cache slot stands for the inline cache entry a deep or an absent way's guard is read
// from (handPropWalk's chain): their guards are at one offset.
var _ = [1]struct{}{}[hkICGuard-hkMegaGuard]

// The realm's %String.prototype% (its protos cell's word for the String kind), which a string's index
// past its length reads through (handGetIndex).
const hkRealmStringProto = mem.CellHeaderSize + 4*value.KindString

// A regexp literal's birth (handNewRegExp): the realm protos cell's words and the literal table's.
const (
	hkReProto    = mem.CellHeaderSize + 4*value.RealmReProtoSlot
	hkReLit      = mem.CellHeaderSize + 4*value.RealmReLitSlot
	hkReLitMask  = mem.CellHeaderSize + value.ReLitMaskOff
	hkReLitLast  = mem.CellHeaderSize + value.ReLitLastIndexOff
	hkReLitSlots = mem.CellHeaderSize + value.ReLitSlotsOff
	hkReLitCell  = value.ReLitCellOff
	hkReLitHashK = value.ReLitHashMul - 1<<32 // as a signed 32-bit immediate
)

// The realm's primitive strings (value.RealmPrimStrSlot) and the kernel a Number's string comes from.
const (
	hkPrimStr           = mem.CellHeaderSize + 4*value.RealmPrimStrSlot
	hkPrimFalse         = value.PrimFalse
	hkGenNumberToString = GenNumberToString
)

// The realm's collection copy blocks (value.RealmCollSlot): Map's words, then Set's.
const (
	hkCollMap   = mem.CellHeaderSize + 4*value.RealmCollSlot
	hkCollSize  = 4 * value.CollFields
	hkCollProto = 4 * value.CollProto
	hkCollIterP = 4 * value.CollIterProto
	hkCollProbe = 4 * value.CollAdderProbe
	hkCollKey   = 4 * value.CollAdderKey
	hkCollFn    = 4 * value.CollAdderFn
)

// The realm's collection array words (value.RealmCollArrSlot), hkCollNewMax, the most elements
// new Map(a) and new Set(a) take in machine code, which has no poll, and hkCollTableBase, what a
// table of a power-of-two capacity of at least 4 takes past its entries (stride and 8 bytes of
// bucket and chain each): its cell header, 24 bytes of header and padding.
const (
	hkCollArr          = mem.CellHeaderSize + 4*value.RealmCollArrSlot
	hkCollArrProto     = hkCollArr + 4*value.CollArrProto
	hkCollArrIterP     = hkCollArr + 4*value.CollArrIterProto
	hkCollArrIteratorP = hkCollArr + 4*value.CollArrIteratorProto
	hkCollArrObjectP   = hkCollArr + 4*value.CollArrObjectProto
	hkCollNewMax       = 1 << 12
	hkCollTableBase    = mem.CellHeaderSize + 24
)

// The keyed inline cache (mem.HdrKeyedIC, value.KeyedICEntries) that index reads of an interned name
// or a symbol take: the cell's ref, where its keys start, and the shift that leaves a key's entry
// from its multiplicative hash (hkPHMul).
const (
	hkKeyedIC    = mem.HdrKeyedIC
	hkKeyedKeys  = mem.CellHeaderSize + value.KeyedICKeysOff
	hkKeyedShift = 32 - value.KeyedICBits
)

// hkFuncRealmShift is where a host function's flags hold its realm's number plus one
// (value.FuncFlagRealmShift).
const hkFuncRealmShift = value.FuncFlagRealmShift

// hkScanMax is the most bytes a builtin kernel scans, compares or moves in one call: past it the
// call is left to the Go builtin, which polls the interrupt word (a deadline or an interrupt stops
// it), where a kernel would run to its end.
const hkScanMax = 1 << 22

// The cells a new Promise bumps in one block (handPromiseCtor), at these offsets from its start: the
// promise's object and cell, the [[AlreadyResolved]] box, the bound arguments (the promise, the box)
// both resolving functions share, then resolve's object and bound cell and reject's. Its data:
// %Promise.prototype%, the realm's resolve and reject targets, a resolving function whose object
// the new ones copy, the shared undefined this box.
const (
	hkPctorProm         = hkExoObjTotal
	hkPctorBox          = hkPctorProm + hkPromTotal
	hkPctorArgs         = hkPctorBox + hkBoxTotal
	hkPctorArgsTotal    = hkElemCellBase + 32
	hkPctorArgsHeader   = uint64(value.TagElements) | hkPctorArgsTotal<<32
	hkPctorResolve      = hkPctorArgs + hkPctorArgsTotal
	hkPctorResolveBound = hkPctorResolve + hkFnObjTotal
	hkPctorBoundTotal   = (mem.CellHeaderSize + value.BoundBodySize + 7) &^ 7
	hkPctorBoundHeader  = uint64(value.TagBound) | hkPctorBoundTotal<<32
	hkPctorReject       = hkPctorResolveBound + hkPctorBoundTotal
	hkPctorRejectBound  = hkPctorReject + hkFnObjTotal
	hkPctorTotal        = hkPctorRejectBound + hkPctorBoundTotal
	hkPctorData         = 5
	hkExecutorReturnBit = ExecutorReturnBit
	hkHandPromiseCtor   = HandPromiseCtor
)

// The cells a finally bumps in one block (handPromiseFinally), at these offsets from its start:
// thenFinally's object, bound cell and bound arguments (onFinally, %Promise%, false), then
// catchFinally's (true). Its data: %Promise.prototype%, %Promise%, the realm's finally thunk target, a
// thunk whose object the new ones copy, the shared undefined this box.
const (
	hkPfinThen       = 0
	hkPfinThenBound  = hkPfinThen + hkFnObjTotal
	hkPfinThenArgs   = hkPfinThenBound + hkPctorBoundTotal
	hkPfinArgsTotal  = hkElemCellBase + 48
	hkPfinArgsHeader = uint64(value.TagElements) | hkPfinArgsTotal<<32
	hkPfinCatch      = hkPfinThenArgs + hkPfinArgsTotal
	hkPfinCatchBound = hkPfinCatch + hkFnObjTotal
	hkPfinCatchArgs  = hkPfinCatchBound + hkPctorBoundTotal
	hkPfinTotal      = hkPfinCatchArgs + hkPfinArgsTotal
	hkPfinData       = 5
)

// What handDeleteIndex reads of an entry and its object: the flag that lets the entry go, the shape's
// parent, and a plain object's flags without the summary of its names (heap.Heap.ForgetNames).
const (
	hkPropConfigurable = value.PropConfigurable
	hkShapeParent      = mem.CellHeaderSize + value.ShapeParentOff
	hkNamesKeep        = 1<<value.ObjNamesShift - 1
)
