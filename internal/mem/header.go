package mem

import "unsafe"

// The reserved zone [0, nullZone) doubles as a machine-visible header: a block of
// fixed-offset words shared between Go and generated native code, which addresses
// them as [arenaBase + offset]. Offset 0 stays zero forever — Ref 0 is the null Ref.
//
// Word ownership:
//
//	HdrStackSP     mem (Go and native both push/pop through it — THE stack pointer)
//	HdrStackLimit  mem (written once by New)
//	HdrCurrent     the VM's native driver + generated code (current frame|funcIdx<<32)
//	HdrFnTable     the VM (native fn table bodyOff|count<<32)
//	HdrRealmTab    the VM (the realm table cell's ref (u32), 0 until a second realm exists: per realm
//	               number below 255, the header words that are that realm's while it runs, which the
//	               call kernel switches realms with)
//	HdrGlobalThisPayload the VM (the running realm's global object's ref, the this the call kernels
//	               bind a sloppy callee's undefined or null this to)
//	HdrScratch0-2  generated code (spill slots; the VM is single-threaded)
//	HdrCoreOut     a jitcore builtin's machine code, for the builtin's Go entry (internal/coreout)
//	HdrHeapNext    mem (Go and lowered code both bump through it — THE allocation-buffer cursor)
//	HdrHeapLimit   mem (the allocation buffer's end: len(mem) for the tail buffer, which New and
//	               grow keep current, or an interior buffer's block end — see Memory.labEnd)
//	HdrObjectProto the VM (Object.prototype ref, 0 until builtins install — inline alloc's proto)
//	HdrObjectRootShape the VM (the high half of HdrObjectProto's word: the shape root of the objects
//	               whose prototype that is, 0 until one is made — docs/45)
//	HdrArrayProto  the VM (Array.prototype ref, 0 until builtins install — inline array alloc)
//	HdrFunctionProto   the VM (Function.prototype ref, 0 until builtins install — inline fn birth)
//	HdrAsyncFunctionProto the VM (the high half of HdrFunctionProto's word: AsyncFunction.prototype's
//	               ref, 0 until the function families install — inline async fn birth)
//	HdrLegacyCallerAcc the VM (shared caller-accessor cell for sloppy fns, 0 until lazily built)
//	HdrLegacyArgsAcc   the VM (shared arguments-accessor cell, written together with the above)
//	HdrHandlerSP       the VM + generated code (try-handler stack {sp u32, cap u32})
//	HdrHandlerStack    the VM + generated code (TagHandlers records cell ref)
//	HdrSpareHandlers   the VM + generated code (the spare handler stacks' list, see below)
//	HdrSweepMirror     the VM (its sweep-generation mirror cell ref, 0 until made)
//	HdrJitCore       the native driver (the jitcore entry table's address, docs/63)
//	HdrIdxFreeProto    the VM (the prototype whose chain holds no indexed property, vm.protoChainIndexed)
//	HdrLabEnd .. HdrLabEntries mem and the inline allocators' refill (jitcore labRefill), which
//	               moves the buffer on to the batch's next block as Go does (Memory.advanceLAB)
//	HdrRemSet      mem and the write barrier's machine code (the remembered set's cursor, docs/95)
//	HdrShapeMeta   the heap (its shape metadata bytes and limit; kernels that make a shape add to it)
//	HdrMegaIC      the VM (the megamorphic cache's body offset, 0 until made)
//	HdrShapeRoots  the heap (the shape root table; kernels that make a root put it there)
//	HdrRealmID         the VM (the running realm's number, published by loadRealm)
//	HdrHostCall        the call kernel sets it, the native driver clears it (a handoff's host callee)
//	HdrRealmProtos     the VM (the wrapper-prototype table cell's ref, written when it is made)
//	HdrCharTable       the VM (the one-character string table's cell ref, 0 until made)
//	HdrHasInstanceSym  the VM (Symbol.hasInstance's ref, 0 until made)
//	HdrPrototypeKey    the VM (the interned "prototype" key's ref, written with the above)
//	HdrInternHash      the heap (the intern table's hash index cell ref, 0 while there is none)
//	HdrKeyedIC         the VM (the keyed inline cache's cell ref, 0 until made)
const (
	HdrStackSP           = 8
	HdrStackLimit        = 16
	HdrCurrent           = 24
	HdrFnTable           = 32
	HdrRealmTab          = 40
	HdrGlobalThisPayload = 48
	HdrScratch0          = 56
	HdrScratch1          = 64
	HdrScratch2          = 72
	HdrScratch3          = 80
	HdrHeapNext          = 88
	HdrHeapLimit         = 96
	HdrObjectProto       = 104
	HdrObjectRootShape   = 108
	HdrArrayProto        = 112
	HdrFunctionProto     = 120
	HdrLegacyCallerAcc   = 128
	HdrLegacyArgsAcc     = 136
	// The high half of HdrFunctionProto's word.
	HdrAsyncFunctionProto = 124
	// The try-handler stack's control words: HdrHandlerSP packs the
	// live depth (u32 @ +0) and record capacity (u32 @ +4); HdrHandlerStack is the pinned
	// TagHandlers records cell ref. Go (vm accessors) and generated code share them — a lowered
	// push bounds-checks sp < cap, writes the 16-byte record, and bumps sp with plain stores;
	// only the grow path is a service.
	HdrHandlerSP    = 144
	HdrHandlerStack = 152
	// HdrPyDepth is a Python arena's native call depth word, over HdrHandlerSP (a Python arena has no
	// JavaScript handler stack): the u32 at +0 counts the frames Python's call template pushed above
	// the frame its driver entered the code in, the u32 at +4 is the most of them the recursion limit
	// allows. The driver writes both before each entry; a call past the limit, and a return with no
	// pushed frame, exit to it.
	HdrPyDepth = HdrHandlerSP
	// The interrupt word (docs/08 "Bounded execution"): written from any goroutine (atomically, as a
	// u32) by an embedder's interrupt or an expired deadline, read by every native loop back edge and
	// the bytecode tier's safe point. Nonzero aborts the run with an uncatchable error.
	HdrInterrupt = 160
	// The attention bits (attention.go): a u32 set atomically from any goroutine (a compile worker's
	// published code, a thread switch) or by the owner (heap pressure, the young generation) for the
	// owner to service at its next safe point. It shares HdrInterrupt's 8-byte word, so a poll can read
	// both with one load, but it is a separate u32 so an attention bit is never mistaken for an abort.
	HdrAttention = 164
	// The running goroutine's preemption word (docs/55): a pointer to its g.stackguard0, written by the
	// backend's RunAt before a native entry when it changes. Native back edges read g.stackguard0
	// through the goroutine register (R14, X28), not through this word; RequestInterrupt uses it to
	// store the runtime's preemption value there (SetPreemptValue), so the same test sees an interrupt.
	HdrGPreempt = 168
	// The sweep-generation mirror cell's ref (u32): the cell lowered code reaches through its constant
	// pool, published here for code that has no constant pool, the jitcore primitives (docs/63). The
	// word's other half is HdrCharTable.
	HdrSweepMirror = 176
	// The jitcore entry table's absolute address (u64, docs/63): a jitcore call loads it through
	// the arena base, so compiled code holds no absolute address.
	HdrJitCore = 184
	// The prototype whose chain holds no indexed property (u32, 0 none): the bytecode tier's memo
	// (vm.protoChainIndexed), mirrored, so an array of that prototype takes an element past its
	// length in native code. The memo's every invalidation clears it.
	HdrIdxFreeProto = 192
	// HdrPyBuiltinKernels is a Python arena's builtin kernel table, over HdrIdxFreeProto's word (a
	// Python arena has no JavaScript prototypes): the u32 at +0 is the table's entries, the u32 at +4
	// their count, one per builtin id (PyBK*) and then one per builtin type id (a call of the type),
	// the builtins' count in the u32 8 bytes before them. A call template runs the kernel an entry
	// names in place of handing the call of that builtin or type to Go.
	HdrPyBuiltinKernels = HdrIdxFreeProto
	// The running realm's number (u8 in a u64; 0 the main realm's): the call stub enters only a callee
	// of the same realm (FnTabRealmShift), the driver switching realms for the rest.
	HdrRealmID = 200
	// The host-call mark (u8, the byte after HdrRealmID): 1 while a handoff of the call kernel names a
	// host callee it does not finish, whose function cell's ref it leaves in HdrScratch0 and the call's
	// operands (jitcore.Ops) in HdrScratch1; HostCallAsync while a call instruction's handoff hands Go
	// the end of an async function's call machine code made that it did not finish (jitcore.AsyncCall*),
	// the frame that charges the call in HdrScratch0. The driver clears it as it takes the call.
	HdrHostCall = 201
	// HostCallAsync is HdrHostCall's mark for an async function's call (jitcore's handAsyncCall).
	HostCallAsync = 2
	// HostCallGen is HdrHostCall's mark for the end of a generator's resume machine code made that it
	// did not finish (jitcore's handGenResume), the frame that charges the resume in HdrScratch0.
	HostCallGen = 3
	// HdrLegacyPow is 1 (u8) in the arena of a VM whose Math.pow is V8's own pow (fdlibm.LegacyPow,
	// V8's --no-use-std-math-pow), 0 in one whose is the C library's.
	HdrLegacyPow = 202
	// HdrRejectCallback is 1 (u8) while the VM has a promise reject callback: native code then leaves
	// a resolving function called after its promise was resolved to Go, which reports the call.
	HdrRejectCallback = 203
	// The running realm's %Promise.prototype% (u32, the other half of HdrRealmID's word) while the
	// promise protector holds, so that native code may do Promise.prototype.then; 0 when it does not.
	HdrPromiseProto = 204
	// The one-character string table's cell ref (u32, value.TagCharTable), V8's
	// single_character_string_table root: what a jitcore primitive answers s[i] from.
	HdrCharTable = 180
	// The microtask job queue's first and last TagReaction refs (u32 each, 0 when empty), V8's
	// microtask queue: the reactions native code enqueues as Go does.
	HdrJobHead = 208
	HdrJobTail = 212
	// Symbol.hasInstance's ref and the interned "prototype" key's (u32 each, one word), V8's
	// has_instance_symbol and prototype_string roots: the keys the instanceof primitive looks up.
	HdrHasInstanceSym = 216
	HdrPrototypeKey   = 220
	// The realm's wrapper-prototype table cell's ref (u32, value.TagRealmProtos): a primitive's
	// prototype by its value kind, which the running realm's switch keeps current; and in the same
	// word the interned "length" key's ref (u32), which an index read compares a computed key against.
	HdrRealmProtos = 224
	HdrLengthKey   = 228
	// The intern table's hash index cell ref (u32, value.TagInternHash), V8's string_table root:
	// where native code finds the canonical ref of a name.
	HdrInternHash = 232
	// The keyed inline cache's cell ref (u32, value.KeyedICEntries): the per-name cache's entries for
	// computed keys, which machine code's index reads claim by the key's ref.
	HdrKeyedIC = 236
	// HdrPyMegaIC is a Python arena's megamorphic cache's body offset (u32, value.PyMegaSlot), over
	// HdrKeyedIC's (a Python arena has no keyed cache): 0 before its first megamorphic site.
	HdrPyMegaIC = HdrKeyedIC
	// The embedder's continuation-preserved data (V8's ContinuationPreservedEmbedderData), a value
	// as its kind then its payload: what the native async-context builtins read and write.
	HdrContinuation = 240
	// A Python memory's owed value, over the continuation no Python memory has: the old value a slot
	// write's machine code leaves for Go to let go of at its instruction's owed exit (docs/75).
	HdrPyOwed = HdrContinuation

	// What a jitcore builtin's path that neither answers nor declines leaves its caller (docs/80,
	// internal/coreout): the outcome word (u64), then coreout.MaxRaiseArgs argument words. Only a
	// builtin's Go entry reads them, after it runs the machine code itself.
	HdrCoreOut  = 256
	HdrCoreArgs = 264
	// The owed log of a run from a builtin's Go entry (docs/80): the u64 at HdrCoreOwed is its body's
	// address in the low half and its entries in the high half, each a value's kind and payload the
	// Go entry lets go of after the run; HdrCoreOwedCap is the u64 entries it holds. 0 before the first
	// run that asks for one.
	HdrCoreOwed    = 288
	HdrCoreOwedCap = 296
	// HdrUniTab is the arena offset (u64) of the Unicode table (unicodedb.Table) a builtin's machine
	// code reads, in a pinned cell a builtin's Go entry makes when the machine code asks for it
	// (coreout.OutTable): 0 before.
	HdrUniTab = 304
	// HdrJSNormTab is HdrUniTab's word for JavaScript's normalization table (unicodedb.JSNormTable,
	// coreout.TableJSNorm).
	HdrJSNormTab = 312
	// A callback a builtin's machine code asks for (coreout.OutCall): its operands, a value each (kind
	// then payload) at HdrCoreCallX and HdrCoreCallY; the run after it finds the call's answer at
	// HdrCoreCallX, the call's first operand at HdrCoreCallY, and the state it resumes at in
	// HdrCoreResume (0 for a run that resumes nothing) and HdrCoreResumeAux.
	HdrCoreCallX     = 320
	HdrCoreCallY     = 336
	HdrCoreResume    = 352
	HdrCoreResumeAux = 360
	// The argument count of a run from a builtin's Go entry of more arguments than the ops register's
	// 16 bits count (coreout.ArgcSaturated).
	HdrCoreArgc = 368
	// HdrJSCaseTab is HdrUniTab's word for JavaScript's case table (unicodedb.JSTable,
	// coreout.TableJSCase).
	HdrJSCaseTab = 376
	// HdrKernelSpill is the first of KernelSpillWords u64 words a builtin kernel of either language
	// keeps the values its registers do not hold in; a kernel runs to its end before another starts.
	HdrKernelSpill   = 384
	KernelSpillWords = 64
	// HdrMathTab is HdrUniTab's word for the math functions' table (fdlibm.Table,
	// coreout.TableMath).
	HdrMathTab = HdrKernelSpill + 8*KernelSpillWords
	// HdrSymbolRegistry is the Symbol.for registry's ref (u32, 0 before it is made): an object of no
	// prototype keyed by the registered strings, shared by every realm. In the same word, the interned
	// "name" key's ref (u32).
	HdrSymbolRegistry = HdrMathTab + 8
	HdrNameKey        = HdrSymbolRegistry + 4
	// HdrArrayIterKeys is three u32 words: the interned refs of the private keys an Array Iterator's
	// entries are named by, in the order newArrayIterator adds them (array, index, kind).
	HdrArrayIterKeys = HdrNameKey + 4
	// HdrErrorDataKey is the interned ref of the private key an Error instance's [[ErrorData]] slot
	// is named by (u32, 0 before the realm's Error is installed).
	HdrErrorDataKey = HdrArrayIterKeys + 12
	// HdrToStringTagSym is Symbol.toStringTag's ref (u32, 0 until made).
	HdrToStringTagSym = HdrErrorDataKey + 4
	// HdrMessageKey is the interned "message" key's ref (u32, written with HdrErrorDataKey).
	HdrMessageKey = HdrToStringTagSym + 4
	// HdrCollIterKeys is six u32 words: the interned refs of the private keys a Map Iterator's entries
	// are named by, in the order collectionIterator adds them (map, index, kind), then a Set
	// Iterator's.
	HdrCollIterKeys = HdrMessageKey + 4
	// HdrStringIterKeys is two u32 words: the interned refs of the private keys a String Iterator's
	// entries are named by, in the order newStringIterator adds them (string, index).
	HdrStringIterKeys = HdrCollIterKeys + 24
	// HdrRawJSONKey is the interned ref of the private key an object JSON.rawJSON makes has its
	// [[IsRawJSON]] slot under (u32).
	HdrRawJSONKey = HdrStringIterKeys + 8
	// HdrCorePending is the jitcore builtin (u32, its function cell's native field: its HandKernel one
	// more) whose run machine code made again past a CallJS (docs/94) declined: its Go entry runs the
	// kernel with the header words that run found, as the next run of its loop, and does not start the
	// builtin again. 0 for none.
	HdrCorePending = HdrRawJSONKey + 4
	// HdrMathRandom is the two u64 words of Math.random's xorshift128+ state, seeded with the realm's
	// Math.
	HdrMathRandom = HdrRawJSONKey + 8
	// HdrKernelScratch is the first of KernelScratchWords u64 words a builtin kernel of either
	// language keeps a working array in, as a C builtin keeps one on its stack (math.fsum's partials,
	// a typed array sort's ranges); like the spill words, a kernel runs to its end before another
	// starts, and what it leaves at a poll is the run made again's, nothing running between.
	HdrKernelScratch   = HdrMathRandom + 16
	KernelScratchWords = 32

	// HdrStrCursor is where the last long string not all ASCII was read by UTF-16 index (StrCursor):
	// the u32 cell and its u32 byte length, then the u32 unit and u32 byte offset of the code point
	// last read there, then the u32 count of its units, 0 until counted. Sweep and Free clear it, as
	// they may give the cell to another string.
	HdrStrCursor = HdrKernelScratch + 8*KernelScratchWords

	// HdrPyCounted is a byte per kind below 256, which a Python runtime fills with its kinds' bits
	// (model.KindBits), so machine code tests a kind with one load.
	HdrPyCounted   = HdrStrCursor + 24
	PyCountedBytes = 256
	// HdrGoCallee is the address of the runtime's jitcore.GoCallee holder, which jitcore's handGoCall
	// calls host functions' fast variants through, written by the runtime when it makes the arena.
	HdrGoCallee = HdrPyCounted + PyCountedBytes
	// HdrGoCall is handGoCall's address, which arm64's handCall jumps to from wherever its code runs:
	// a copy of the kernels' code (execmem.Carry) reaches nothing past itself by a relative branch.
	HdrGoCall = HdrGoCallee + 8
	// HdrSpareHandlers is the first of the spare try-handler stacks (u32, 0 when there is none): the
	// empty TagHandlers cells an activation with no stack of its own takes, and gives back when it
	// parks or ends with none of its handlers live. A cell's first body word links the next.
	HdrSpareHandlers = HdrGoCall + 8
	// HdrLabEnd is an interior allocation buffer's end (u64, 0 in the tail state; Memory.labEnd).
	// HdrLabFlags is the free-block flags of the block the buffer was made from (u8), then at +2 the
	// offset of the ceiling word its inline allocators read (u16: HdrHeapLimit, or HdrPrefixLimit in
	// a memory with cell prefixes).
	HdrLabEnd   = HdrSpareHandlers + 8
	HdrLabFlags = HdrLabEnd + 8
	// HdrLabBatch is the refill batch: the u32 offset of its next entry and the u32 end of its
	// entries, both 0 when there is none. The entries, from HdrLabEntries, are free blocks Go took off
	// the free lists (Memory.fillLABBatch) for the buffer to move on to when it runs out, which the
	// inline allocators do without Go (jitcore labRefill). Each is LabEntrySize bytes: the block's u32
	// start and u32 size, the u32 bytes the buffer had left when it moved on to the block, which
	// became a free block, and the block's u8 free-block flags.
	HdrLabBatch = HdrLabFlags + 8
	// HdrLabSave is LabSaveWords u64 words where arm64's labRefill keeps the registers it uses and
	// its caller's R30.
	HdrLabSave   = HdrLabBatch + 8
	LabSaveWords = 6
	// HdrLabCall is labRefill's address, which templates call it through from wherever they are
	// placed (jitcore.SetLabCall).
	HdrLabCall    = HdrLabSave + 8*LabSaveWords
	HdrLabEntries = HdrLabCall + 8
	LabBatchMax   = 8
	LabEntrySize  = 16
	// HdrRemSet is the remembered set's buffer (docs/95): the u32 offset where the next cell's ref
	// goes and the u32 offset where the buffer ends, then at HdrRemBase the u32 offset of its first
	// ref (0 before the first) and a u32 of 0. A barrier that finds the cursor at the end takes Go's,
	// which grows the buffer.
	HdrRemSet  = HdrLabEntries + LabBatchMax*LabEntrySize
	HdrRemBase = HdrRemSet + 8
	// HdrShapeMeta is the heap's shape metadata budget (docs/45): the u32 bytes live trees hold, then
	// the u32 limit, both the heap's, which a kernel that makes a shape counts it against.
	HdrShapeMeta = HdrRemSet + 16
	// HdrMegaIC is the JavaScript megamorphic cache's body offset (u32, value.MegaSet), 0 for none.
	HdrMegaIC = HdrShapeMeta + 8
	// HdrShapeRoots is the heap's shape root table's cell ref (u32, value.TagShapeRoots), 0 until made,
	// where a kernel finds the root of a prototype and layout or puts the one it makes.
	HdrShapeRoots = HdrMegaIC + 4
	// HdrKernelCont is one more than the flat id of the function a kernel's continuation frame is a
	// frame of (u32, docs/94): while it is 0, machine code leaves a kernel's CallJS to Go.
	HdrKernelCont = HdrShapeMeta + 16
	// HdrIteratorSym is @@iterator's ref (u32), as HdrToStringTagSym is @@toStringTag's.
	HdrIteratorSym = HdrKernelCont + 4
	// HeaderSize is the machine-visible header's size, where the reserved zone ends.
	HeaderSize = HdrKernelCont + 16
	// StrCursorMin is the bytes of the shortest string the string cursor is kept for: a shorter one
	// is walked from its start.
	StrCursorMin = 64

	// A memory with cell prefixes (SetCellPrefix) has no legacy accessor cells, and its inline
	// allocators read these words in their place. HdrPrefixLimit is their ceiling, HdrHeapLimit's for
	// cells that write their prefix word, 0 without a births log or while allocation is black.
	// HdrBirthLog is the births log (SetBirthLog): its body's address in the low half and the cells
	// logged in the high half, which Go moves into the births list.
	HdrPrefixLimit = HdrLegacyCallerAcc
	HdrBirthLog    = HdrLegacyArgsAcc
)

// The births log's cell (SetBirthLog): BirthLogCap cell refs, then the heads of the free lists the
// inline allocators take blocks from, then the bytes they took from those lists.
const (
	// BirthLogCap is the cells the births log holds: an inline allocator that finds it full (or at
	// BirthLogRoom) misses.
	BirthLogCap = 2048
	// FreeArenaMin and FreeArenaMax are the size classes, in 8-byte granules, whose free lists a
	// memory with a births log keeps in the arena: each a list linked through its blocks (the u32 at
	// FreeLinkOff names the next block, 0 ends it), its head the u32 at BirthLogFreeHeads plus 4 per
	// class above FreeArenaMin.
	FreeArenaMin = 3
	FreeArenaMax = 128
	FreeLinkOff  = CellPrefixSize + cellHeaderSize // past the free block's header and its cell's
	// BirthLogFreeHeads is the offset of the free lists' heads from the births log's body, and
	// BirthLogFreePopped of the u64 bytes the inline allocators took off them since Go last read it.
	BirthLogFreeHeads  = 4 * BirthLogCap
	BirthLogFreePopped = BirthLogFreeHeads + 4*(FreeArenaMax-FreeArenaMin+1)
	// Inline code frees a cell as Free does, onto those lists (SetInlineFree): BirthLogFreeFloor is
	// the u64 lowest cell it may free, BirthLogFreePushed the u64 bytes it put on the lists and
	// BirthLogFreed the u64 cells it freed since Go last read them, but for one whose birth it took
	// back off the log's end, which Go never lists.
	BirthLogFreeFloor  = BirthLogFreePopped + 8
	BirthLogFreePushed = BirthLogFreeFloor + 8
	BirthLogFreed      = BirthLogFreePushed + 8
	// BirthLogFreeDirty is a byte per size class, at the class's granules, that inline code sets
	// when it puts a block on that class's list, so Go reads only those lists' heads.
	BirthLogFreeDirty = BirthLogFreed + 8
	freeDirtyBytes    = (FreeArenaMax + 8) &^ 7
	// BirthLogRoom is the u64 count of cells the log may hold before the births list reaches the
	// birth mark (SetBirthMark), at most BirthLogCap: an inline allocator that finds the log's count
	// at it misses, and Go's flush raises AttnYoung where the mark is crossed.
	BirthLogRoom  = BirthLogFreeDirty + freeDirtyBytes
	birthLogBytes = BirthLogRoom + 8
)

// Native function table entry geometry. The table body is a heap cell the VM fills
// (one entry per function, indexed by function index); generated native code reaches
// it through HdrFnTable (bodyOff | count<<32) and transfers control through AddrOff.
const (
	FnTabEntrySize  = 64
	FnTabEntryShift = 6 // log2(FnTabEntrySize)
	FnTabAddrOff    = 0 // u64: absolute code entry address; 0 = no native code for this function
	FnTabFrameOff   = 8 // u32: frameBytes = frameHeaderSize + numSlots*SlotSize
	// u32: byte disp of the frame's metadata (call record slot) within the window =
	// NumRegs*SlotSize; `this` is the next slot, the running funcObj the one after.
	FnTabMetaOff   = 12
	FnTabParamsOff = 16 // u32: number of declared parameters
	FnTabFlagsOff  = 20 // u32: bit0 = strict, bit1 = window zero skippable, bit2 = no direct call
	// u32 (written as the low half of a u64; bytes 28-31 are spare): arena byte offset of this
	// function's CONSTANT POOL body — what RDX must point at while its code runs. The direct-call
	// stub loads it from the CALLEE's entry before transferring, and the return stub from the
	// CALLER's entry before jumping back, so a machine-code call that crosses compilation units
	// still resolves each side's constants through its own pool. For a single-unit program every
	// entry holds the same value and both loads are redundant-but-correct.
	FnTabConstsOff = 24
	// u32 (the high half of the FnTabConstsOff u64): how many window bytes the direct-call stub
	// zeroes when it zeroes at all (FnTabFlagNoZero clear). The whole window, or for a function with
	// handlers whose own code never reads a slot unwritten, only the BYTECODE window a caught throw's
	// continuation adopts and the GC then walks uniformly (vm.deoptFrame).
	FnTabZeroOff = 28
	// u64: the absolute address of the function's call entry (codegen's CallEntry), which the call
	// kernel enters with the frame pushed instead of writing the frame itself; 0 = none.
	FnTabCallOff = 32
	// u64: the absolute address of the function's site entry (codegen's SiteEntry), which a call site
	// whose cache names the function enters with no frame pushed; jitcore's HandSiteMiss, back to the
	// site's miss path, for a function without one or not to be entered so.
	FnTabSiteOff = 40
	// u64: the length (low half) and interned name (high half) of a JS function whose own length and
	// name are deferred (value.FuncFlagLazyMeta), which the bind kernel makes a bound function of and
	// a property read answers; 0 until Go first reads them. Bytes 56-63 are spare.
	FnTabLazyMetaOff = 48
)

// Native function table flag bits (FnTabFlagsOff).
const (
	FnTabFlagStrict   = 1 // the callee is strict: the this-binding fast path takes the raw value
	FnTabFlagNoZero   = 2 // the callee never reads a slot it has not written — skip the window zero
	FnTabFlagNoDirect = 4 // the call stub must NOT direct-call this callee; exit to the driver
	// FnTabFlagArgc: an `arguments.length`-only callee (FuncProto.ArgsLengthOnly), whose arguments
	// register holds the ARGUMENT COUNT as a Number, not an object. The call stub writes it -- the
	// register's slot index is the flags word's high 16 bits -- so such a callee needs no NoDirect.
	FnTabFlagArgc = 8
	// FnTabFlagPlainCtor: the owner's statement that a [[Call]] of this function with a fresh object
	// as `this` behaves exactly as its [[Construct]] does: a base constructor with no instance fields
	// and no use of new.target, which construct's kernel enters with the object it allocates.
	FnTabFlagPlainCtor = 16
	// FnTabFlagPy: a Python function's entry (the Python function table), which JavaScript's call
	// stubs never enter.
	FnTabFlagPy = 32
	// FnTabFlagPyDicts: a Python callee whose code was linked for the globals dict at PyTabGlobalsOff
	// and the builtins module's dict, entered only through a function cell naming the same globals
	// and no builtins of its own (0).
	FnTabFlagPyDicts = 64
	// FnTabFlagRest: a callee with a rest parameter (FuncProto.HasRest) and no arguments object, whose
	// rest register's slot index is the flags word's high 16 bits: the call stub builds the array of
	// the arguments past the parameters there.
	FnTabFlagRest = 128
	// FnTabRealmShift places the callee's realm number (HdrRealmID) in the flags word's bits 8-15:
	// the call stub enters it only from code of the same realm.
	FnTabRealmShift = 8
	// FnTabFlagPyVarArgs: a Python entry (which has no realm) with FnTabFlagNoDirect for its *args
	// parameter alone (no **kwargs, no keyword-only parameter, neither a generator nor a coroutine).
	// A plain call template enters it with more arguments than its parameters: those past them make
	// the tuple in the register after the parameters (jitcore's HandPyPackArgs).
	FnTabFlagPyVarArgs = 1 << 8
	// FnTabUpvalShift: for a callee with neither FnTabFlagArgc nor FnTabFlagRest, the flags word's
	// high 16 bits are 1 + the upvalue whose value is all its code returns (get() { return v; }), 0
	// for any other: a getter call answers that upvalue's value without a frame.
	FnTabUpvalShift = 16
	// FnTabFlagAsync: with FnTabFlagNoDirect, and neither FnTabFlagArgc nor FnTabFlagRest, a JavaScript
	// async function the call kernel calls as makeAsync does (jitcore's handAsyncCall): its frame,
	// generator, result promise and first await's reaction made in machine code, its body entered.
	// FnTabFlagAsyncTry with it: its code pushes a handler, so the call makes its handler stack ahead.
	// Such an entry's high half holds no upvalue (FnTabUpvalShift) or register.
	FnTabFlagAsync    = 1 << 30
	FnTabFlagAsyncTry = 1 << 31
	// FnTabFlagGen: with FnTabFlagNoDirect, a JavaScript sync generator of no environment, whose
	// parked heap frame machine code may resume (jitcore's handGenResume). Such an entry's high half
	// holds no upvalue or register but this bit.
	FnTabFlagGen = 1 << 29
	// FnTabPyClosureShift: a Python entry's flags word's high 16 bits are 1 + the register a closure's
	// call puts the running function in (PyFunc.ClosureReg), 0 for a function with no free variables.
	FnTabPyClosureShift = 16
)

// A Python entry has no window bytes to zero: its last word is the globals dict its code was linked
// for (FnTabFlagPyDicts).
const PyTabGlobalsOff = FnTabZeroOff

// A Python entry's positional defaults, as a call template fills the parameters a call leaves: at
// PyTabDefaultsOff the arena offset of their values, slots of immortal or uncounted values, and at
// PyTabDefaultsNOff how many there are, 0 when the function's objects may hold defaults of their own.
const (
	PyTabDefaultsOff  = 40
	PyTabDefaultsNOff = 44
)

// PyTabCodeOff is a Python entry's u64 start address of its code (FnTabCallOff, which Python entries
// have no other use for): the offsets a plain generator's park leaves (value.GenNativeOff) count from
// it, which machine code resumes the generator at.
const PyTabCodeOff = FnTabCallOff

// PyTabSlotsOff is a Python entry's u32 frame slot count, its registers and call record, as
// PushFrameNoZero writes it in the frame's header.
const PyTabSlotsOff = 48

// PyTabKwOnlyOff is a Python entry's u32 count of keyword-only parameters, the last of its parameters
// (FnTabParamsOff), which no positional argument binds: a call template fills them from the linked
// defaults.
const PyTabKwOnlyOff = 52

// A Python call record is the two slots after the callee's registers (at FnTabMetaOff in its window),
// written by the call template: the caller's HdrCurrent word, the address the return jumps to, the
// call instruction, the caller's constant pool offset and, for a class call, the __init__ function
// object the callee is (0 for any other call: the caller's slot b holds the callee).
const (
	PyRecCallerOff = 0
	PyRecResumeOff = 8
	PyRecPCOff     = 16
	PyRecConstsOff = 20
	PyRecFuncOff   = 24
	// PyRecGenOff is the u32 ref of the generator object a resume in machine code runs the frame for
	// (jitcore's HandPyGenResume), 0 for a call's frame.
	PyRecGenOff = 28
	PyRecSlots  = 2
)

// A Python class's plan (value.PyClsPlanOff) is a pinned raw cell the templates read to make an
// instance in machine code and to call its special methods: the class's version tag it holds for, the
// __init__ function object a construct calls (0: the class is not constructed so), the class, the
// bytes of an instance's block (prefix included; its slot values' too), the offset of the free list of such blocks' head
// from the births log's body (0: none), the __getitem__ and __setitem__ functions a subscript and a
// store to one call (0: none such), how a call with no __init__ to call constructs (PyCtorKind*), the
// __getattribute__ function an attribute load calls (0: none such), the instance's slot values (0: none;
// else the offset from the instance of its entry's payload word in the low half and the offset from
// the instance of the slot values' tuple in the high half), then the instance's cell as one is born,
// from its header on, uncounted, and, with slot values, the tuple's block, its prefix counted once.
// The plan holds a count of each function it names.
const (
	PyCtorVersionOff = 0
	PyCtorInitOff    = 4
	PyCtorClassOff   = 8
	PyCtorTotalOff   = 12
	PyCtorFreeOff    = 16
	PyCtorGetItemOff = 20
	PyCtorSetItemOff = 24
	PyCtorKindOff    = 28
	PyCtorGetAttrOff = 32
	PyCtorSlotsOff   = 36
	PyCtorMoldOff    = 40
)

// How a plan with no __init__ constructs, in the jitcore's object() kernel: not at all
// (PyCtorKindNone), an instance of no arguments (PyCtorKindBare: object's __init__), or a str
// subclass's instance of one str argument, its base (PyCtorKindStr).
const (
	PyCtorKindNone = 0
	PyCtorKindBare = 1
	PyCtorKindStr  = 2
)

// A Python builtin kernel table entry (HdrPyBuiltinKernels) is a u32 that names the kernel, then a u32
// counting the calls it answered. The kernel is its jitcore id plus one (0 for none). With
// PyBKReceiver the builtin's first argument, self for a method of a builtin type, is the kernel's
// receiver and the rest its arguments; otherwise every argument is. The call must pass exactly the
// arguments the entry's count says, unless that is PyBKAnyArgc: the kernel checks them itself.
// PyBKHost marks the builtin host functions are bound methods of, which has no kernel: the call
// template makes such a call in place (jitcore's handGoCall).
const (
	PyBKEntrySize  = 8
	PyBKEntryShift = 3
	PyBKHitsOff    = 4
	PyBKKernelMask = 0xFFFF
	PyBKArgcShift  = 16
	PyBKReceiver   = 1 << 24
	PyBKHost       = 1 << 25
	PyBKAnyArgc    = 0xFF
)

// FrameHeaderSize is the stack frame header size, re-exported for the backend (the
// inline frame push writes {prevSP, numSlots} exactly as PushFrame does).
const FrameHeaderSize = frameHeaderSize

// hdrU64 returns a pointer to the header word at off (one of the Hdr* offsets). The
// pointer is invalidated by a grow — read/write immediately, never hold it.
func (m *Memory) hdrU64(off uintptr) *uint64 {
	return (*uint64)(unsafe.Pointer(&m.mem[off]))
}

// StrCursor is the words at HdrStrCursor. The pointer is invalidated by a grow, as hdrU64's.
func (m *Memory) StrCursor() *[3]uint64 {
	return (*[3]uint64)(unsafe.Pointer(&m.mem[HdrStrCursor]))
}

// sp reads the stack pointer from its arena-resident header word. The SP lives in the
// backing (not a Go field) so generated native code can push and pop frames with plain
// stores; grow() relocates it with everything else.
func (m *Memory) sp() uintptr { return uintptr(*m.hdrU64(HdrStackSP)) }

func (m *Memory) setSP(v uintptr) { *m.hdrU64(HdrStackSP) = uint64(v) }

// heapNext reads the allocation buffer's bump cursor from its arena-resident header word. Like the
// SP, it lives in the backing (not a Go field) so lowered code can bump-allocate a cell with plain
// loads/stores (guarded by HdrHeapLimit; a miss exits to the allocation service). It is the heap
// frontier only while the buffer is the tail (see Memory.labEnd and frontier()).
func (m *Memory) heapNext() uintptr { return uintptr(*m.hdrU64(HdrHeapNext)) }

func (m *Memory) setHeapNext(v uintptr) { *m.hdrU64(HdrHeapNext) = uint64(v) }

// labEnd is an interior allocation buffer's end, 0 in the tail state. Like the cursor it lives in the
// backing, as does the flags word (labFlags), because the inline allocators move the buffer on to the
// refill batch's next block themselves (HdrLabBatch).
func (m *Memory) labEnd() uintptr { return uintptr(*m.hdrU64(HdrLabEnd)) }

// labFlags is the free-block flags of the block an interior buffer was made from.
func (m *Memory) labFlags() uint8 { return m.mem[HdrLabFlags] }

// setLAB makes [heapNext, end) the interior buffer, made from a block with the free-block flags
// flags; end 0 makes the tail the buffer.
func (m *Memory) setLAB(end uintptr, flags uint8) {
	*m.hdrU64(HdrLabEnd) = uint64(end)
	m.mem[HdrLabFlags] = flags
}

// pacedLimit lowers the inline allocators' ceiling to the address where the heap reaches the next
// collection trigger (publishLimit). Off, the ceiling is the allocation buffer's end.
var pacedLimit = true

// SetPacedLimitForTest flips pacedLimit; it returns the restore func.
func SetPacedLimitForTest(on bool) (restore func()) {
	old := pacedLimit
	pacedLimit = on
	return func() { pacedLimit = old }
}

// bufferEnd is the allocation buffer's end: an interior buffer's block end, else the backing's.
func (m *Memory) bufferEnd() uintptr {
	if end := m.labEnd(); end != 0 {
		return end
	}
	return uintptr(len(m.mem))
}

// publishLimit publishes the inline allocators' ceiling for a buffer ending at bufEnd.
//
// The collector runs only at safe points: between bytecode instructions and at service exits. A
// lowered loop that allocates inline reaches neither until its bump misses, so with the buffer's end
// as the ceiling it walked every byte of a large reclaimed buffer between collections, writing cold
// lines all the way: the young pacing (finishSweep) never applied to native code. The ceiling is
// therefore the address at which liveHeap reaches gcNextAt. The bump that crosses it misses into the
// allocation service, whose exit collects, and the next buffer is the memory just reclaimed. Past the
// trigger, which Go's own allocations cross too (a builtin's, a kernel's Room), a memory without cell
// prefixes publishes its cursor, so the next inline allocation misses.
//
// Only the inline allocators read HdrHeapLimit; Go's alloc bounds itself by labEnd and len(mem).
func (m *Memory) publishLimit(bufEnd uintptr) {
	m.syncFree()
	lim := bufEnd
	if pacedLimit && !m.gcStress && !m.unpaced {
		// liveHeap() == gcNextAt solved for heapNext (see liveHeap's two states).
		t := m.gcNextAt + m.heapBase + m.freeBytes
		if end := m.labEnd(); end != 0 {
			t = t + end - m.top // end < top: the interior buffer's remainder is not live
		}
		switch {
		case m.prefix == 0 && m.heldHeap() >= m.gcNextAt:
			lim = m.heapNext()
		case t > m.heapNext() && t < lim:
			lim = t &^ 7
		}
	}
	m.setHeapLimit(lim)
}

// DeferPacing lifts the inline allocators' ceiling to the buffer's end: the heap is under pressure at
// a safe point that cannot collect, and every inline allocation would miss into Go until one can. The
// next collection's trigger paces them again.
func (m *Memory) DeferPacing() {
	if m.prefix == 0 && !m.unpaced {
		m.unpaced = true
		m.publishLimit(m.bufferEnd())
	}
}

// inlineLimit is the ceiling the memory's inline allocators read.
func (m *Memory) inlineLimit() uintptr {
	if m.prefix != 0 {
		return uintptr(*m.hdrU64(HdrPrefixLimit))
	}
	return uintptr(*m.hdrU64(HdrHeapLimit))
}

// setHeapLimit publishes the inline-alloc ceiling (HdrHeapLimit = len(mem)), below an allocation
// observer's next step (limBase keeps the ceiling without it). Clamped just under 2^32 so the
// lowered tiers' f64 capacity compare (built from U32ToF) can never observe a wrapped value — a
// clamped limit only sends borderline allocations to the service, never the reverse.
func (m *Memory) setHeapLimit(n uintptr) {
	m.limBase = n
	n = m.obsCap(n)
	const maxInline = 1<<32 - 8
	if n > maxInline {
		n = maxInline
	}
	if m.prefix != 0 {
		// The inline allocators write no prefix: only those that do (HdrPrefixLimit) allocate.
		p := n
		if !m.birthLog || m.allocBlack {
			p = 0
		}
		*m.hdrU64(HdrPrefixLimit) = uint64(p)
		n = 0
	}
	*m.hdrU64(HdrHeapLimit) = uint64(n)
}
