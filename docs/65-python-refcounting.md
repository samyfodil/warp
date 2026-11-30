# 65. Reference counting for Python, on the arena collector (design)

A Python object dies when its last reference goes. CPython runs its weak reference callbacks and its
`__del__` right then, and the standard library and its tests rely on that moment. warp's Python
runtime has the arena's tracing collector only, so an object dies at the next collection, however
long after its last reference that is (docs/56 §7.52: "The difference that stays is timing").

`test_weakset.TestWeakSet.test_weak_destroy_while_iterating` shows it. For 3 hash seeds in 12, the
WeakSet's generator yields the item the test deletes first. When it resumes, `item = itemref()` drops
the last strong reference. In CPython that frees the item, its weak reference's callback queues the
removal, and the iteration guard commits it: `len(s)` is 2. In warp the item lives until a
collection, so `len(s)` is 3. With a `gc.collect()` before the `len`, warp answers 2. No timing fix
exists; only counting gives the moment.

This document gives Python CPython's model: every object has a reference count, an object whose
count reaches zero dies at once, and the tracing collector stays as the cycle collector. It is built
from the collector's pieces, not beside them.

## 1. What is observable

- Weak references: a reference to a dead object reads `None` and its callback runs (`weakref`,
  `WeakSet`, `WeakValueDictionary`, `WeakKeyDictionary`, `weakref.finalize`).
- `__del__`, including PEP 442 resurrection; a generator's or coroutine's close on its last
  reference; an async generator's finalizer hook.
- Resources closed by their finalizers: a file whose last reference goes is closed, and a
  `ResourceWarning` is raised then, not at shutdown.
- `sys.getrefcount` (absent today, docs/56 §7.64), `gc.get_referrers`, `gc.get_referents`,
  `gc.get_objects`, `gc.get_count`, `gc.callbacks`, `gc.garbage`, `gc.is_finalized`, `gc.freeze`.
- Not observable: when memory is reused. The design depends on this (§5).

## 2. What is reused

| Need | Existing piece |
| --- | --- |
| Allocation, size classes, free list | `mem.Memory`: `alloc`, `Free` (`internal/mem/mem.go`) |
| Reclaiming what counting does not | the mark-sweep collection (`mem/gc.go`, `py/runtime` `collect`), unchanged, as the cycle collector |
| An object's children (`tp_traverse`) | the shared `heap.Tracer` in Sink mode (`heap/trace.go`), one routine per shared layout; it already drives the heap graph (`js/runtime/heapgraph.go`) |
| Clearing weak references and queuing callbacks | `heap.FinRegWeakPass` and `weakPass`; Python weak references are `TagFinRegistry` records, JS's layout |
| `__del__`, generator and async generator finalization, PEP 442 once-only | `delFinList`, `agFinList`, `finalizePass`, `runAgFinalizers`, `callDel`, `genFinalize` (`py/runtime/asyncgen.go`) |
| Running callbacks at a safe point | `gc()`'s callback loop (`py/runtime/weakref.go`) |
| Native frames' references | the exit maps and `ScanParked` / `MarkFrame` (`vm/parked.go`) |
| Visited set for the cycle collector | the mark bitmap and `IsMarked` / `ClearMarks` |

What is new is the count itself, the code that keeps it at every store, and the death step that calls
the pieces above for one object instead of for everything a sweep found.

## 3. Where the count lives

The cell header has no room: `Tag | GCFlags | Aux | Size` fill its 8 bytes, `Aux` is in use for every
layout, and `GCFlags` has 7 free bits. A count does not go into the shared layouts either, since every
offset the lowering and the JIT use (`mem.CellHeaderSize + field`) would move for JS too.

The count is an 8-byte word **in front of** the cell, in a memory that asks for it
(`Memory.SetCellPrefix`, before the first allocation). A cell's ref still points at its header, so
every layout, reader and lowered offset is unchanged; the word is at `ref - 8`
(`Memory.CellPrefixWord`). Python's runtime turns it on; JS's memory does not, and pays nothing but
a predictable branch in `birth` and `Free`.

The word's low byte is `mem.TagPrefix` (0xFF). A walk that reaches a block reads that byte where a
free block keeps its header's tag (`TagFree`, 0), so it can tell a prefixed cell from a free block
and step over both (`blockAt`: `Walk`, the header-walk sweep). The rest is the counting's: flags in
bits 8-15 (**immortal**: what the runtime's Go tables hold forever, never counted; **dead**: died by
count, reclaimed by the next sweep; **in the zero table**, §4; **weakly referenced**; **has a
finalizer**; **finalized**, PEP 442; **frozen**, `gc.freeze`), the generation in bits 16-17 (§5.1)
and the count in bits 18-63, so an increment is one add of `1 << 18`.

`mem` places the word in every allocation path (`birth`, which the bump, free-list and split paths
share), frees the block from `ref - 8` (`Free` also leaves the cell's own header `TagFree`, for a
stale mark), ends a sweep gap at the next live cell's word, and gives each cell of an `AllocCells`
block its own. The mark and pin bits stay at the ref's granule. The inline allocators, which write a
header and no word, get no room in a prefixed memory: its published ceiling is 0, so each inline bump
misses into `Alloc`. Python's lowering emits no inline allocation today; when it does, it writes the
word and the ceiling returns.

Small ints, floats, `None` and bools are immediates in warp and have no cell, so they need no count;
CPython 3.12 makes them immortal too.

## 4. What is counted, and where

Every strong reference held in the arena counts: an object's properties and internal slots, elements,
map and set tables, boxes, function cells and closure arrays, class MRO arrays, generator frames, and
the interpreter's registers. A store reads the old value, increments the new one and decrements the
old one. The choke points exist:

- Interpreter registers: `Runtime.set` (`r.set`, 103 callers) and the three direct `WriteSlot`s.
- Containers: `setElem`, `setSlot`, the bulk `elemSlots` copies.
- Shared heap writers: `heap.WriteCellValue`, `WriteBox`, `HtSetKey` / `HtSetValue`. They are shared
  with JS, so they count only when the memory has the prefix (one predictable branch on a field of
  the `Memory`).
- Births: a cell born holding references (a tuple from its elements, a bound method) counts each
  one as it is written.
- Frames: returning from a function (`PopFrame`) and a generator finishing decrement every live
  register of the window.

Strings, bytes and big ints are not counted: they hold no references, take no weak references and
run no finalizer, so nothing observes when they die, and the sweep reclaims them.

**Temporaries die where CPython pops them.** CPython's value stack frees a temporary when an
instruction pops it; warp's register machine leaves it in a register until something overwrites it,
which can be much later. `compile.TempDeaths` is the shared bytecode liveness, per instruction: the
temporaries (registers no name binds) an instruction is the last to touch, on every path, the
exceptional edges to the frame's handlers included. The interpreter lets go of them right after that
instruction, where CPython pops them. Without liveness (a handler stack that is not static) it falls
back to the compiler's live bound, `PyFunc.LiveRegs`.

**Go code holds.** A builtin written in Go keeps the `Value`s it must not lose in `r.roots` (`hold`,
`held`), which count; the exec loop lets go of a builtin's roots when its instruction ends. A Go
local holds a value borrowed, the way C code does: death is not immediate within an instruction, a
decrement to zero puts the object in a **zero table**, and the interpreter runs deaths between
instructions (and at the safe points builtins already have: `loopPoint`, calls into Python). An
object in the table whose count went back up is dropped from the table, not killed, and one that
died can be revived by an increment before the sweep (a builtin storing a value it borrowed). A
`__del__` or callback therefore runs after the instruction whose decrement killed the object, where
CPython runs it inside that decrement; nothing in the instruction observes the difference except code
running in the finalizer itself. An instruction that raises lets go of its roots where the exception is
caught, once the handler's register holds it, as one that completes does where it ends.

**Unwound frames.** A traceback owns the frames it passes through, and they their locals: CPython's
frame object takes the frame's locals over when an exception pops it. warp builds a traceback's
frame objects lazily, at the catch, so a frame an exception pops keeps a snapshot of what it held
(`keepUnwound`: its named registers, the closure, the inlined comprehensions' targets, its globals,
builtins and frame object), counted, in the thread's pending snapshots. The catch makes the snapshot
the traceback frame's `f_locals` and lets it go; an exception Go code drops (`hasattr`, `next` with a
default, a `StopIteration` ending a loop) lets it go where the instruction that dropped it ends, the
point the exec loop and the native driver already let go of roots at. The frame the exception is
caught in runs on: the traceback's frame object becomes its own, which keeps its locals when it
stops, so a `finally` or `with` that re-raises keeps them too.

The runtime's Go tables count what they hold (`own`, `disown`), or hold it immortal (`forever`) when
the table lives as long as the runtime. Embedder pins (`Pin`, `r.pins`) count, so a host `Value`
keeps its object alive and a release can kill it. Before each sweep the unreachable objects let go of
what they reference among the survivors (`releaseGarbage`), so a survivor's count never names a freed
cell.

## 5. Death

At a death point the runtime takes each object in the zero table whose count is still zero and,
in the order the decrements happened:

1. clears its weak references and queues their callbacks (the per-object form of `FinRegWeakPass`);
2. if it has a finalizer (`__del__`, a suspended generator or coroutine, an async generator with a
   hook) and has not been finalized (PEP 442), runs it; a finalizer that stores the object somewhere
   raises its count, and the object lives on, finalized;
3. otherwise marks it dead and decrements every child (the Tracer's Sink over its layout), which can
   put more objects in the table; the loop runs until the table is empty;
4. runs the queued callbacks.

A dead object's memory is **not** freed by the count in the first increments. The next sweep
reclaims it like any garbage, since nothing references it. That makes a counting bug a *timing* bug
(an object dies early or late) and never a memory-safety one: a missed increment kills an object
that is still referenced, its weak references clear too early, and the sweep still sees it as
reachable and keeps it. Once the oracle of §8 proves the counts exact over the corpus, a dead
object's cell goes straight back with `mem.Free`, which is CPython's memory behaviour and halves the
work left to the sweep.

**Cycles.** Objects in a reference cycle never reach zero; the collector finds them (§5.1).

## 5.1 The cycle collector

CPython's collector (`gc_collect_main`) runs its whole sequence inside one collection, Python code
included, and `test_gc` observes the order. warp's collection marks from the roots as it always has;
the counted objects left unmarked and not dead are the unreachable set U. Then, at a safe point
(`gc()`, where Python can run):

1. What a finalizer could take out of U uncounted (a string, bytes, a big int, which have no count)
   is marked now, so the sweep never frees what Python code holds.
2. The memory allocates black (`Memory.SetAllocBlack`, V8's allocation during marking): every cell
   Python code allocates from here on is marked.
3. Weak references to U clear; the callbacks of those that are themselves reachable run (CPython's
   `handle_weakrefs`, before any finalizer).
4. Each object of U with a finalizer that has not run (PEP 442) is finalized, in heap order.
5. Resurrection, by counts: an object of U whose count exceeds what the other members of U hold is
   referenced from outside U, by what a finalizer stored; it and what it reaches are marked.
6. Each object of U left is cleared, as CPython's `tp_clear` of its type does (a function keeps its
   code, and its name and qualname become empty): it lets go of its references, and the deaths that
   causes run at once, their finalizers too. An object of U that one of those took back, through a
   weak reference made in step 4, lives on, cleared; it is marked with what it reaches.
7. The sweep frees the rest. `gc.collect()` returns how many objects U held, counting objects as
   CPython does: a list's storage, a dict's table or a function's cell is part of its object.

A collection that cannot run Python (`collect` called inside a builtin: `array`, `memoryview`)
keeps U whole, marking it, and sweeps what died by count; the cycles wait for the next `gc()`.

**Generations and the trigger.** The prefix word carries a generation (0, 1, 2) beside the flags. A
counted cell is born in generation 0 and the memory lists it (`Memory.TrackBirths`); a death or a
sweep takes it out. When the generation 0 list outgrows `threshold[0]`, a collection of generation
0 runs at the next safe point; each `threshold[1]` of those, generation 1; each `threshold[2]` of
those, and when the objects that would move to generation 2 are a quarter of those already there
(CPython's `long_lived_pending`), a full collection. A young collection is CPython's algorithm over
the generation's list: each member's count less the references other members hold says whether
anything outside the generation references it; what nothing outside reaches is U, and steps 3-6 run
on it. It marks nothing and sweeps nothing: what it clears dies by count, and the next full
collection reclaims it. Survivors move one generation up. `gc.disable()` stops these collections;
the full collections the heap's pressure asks for then keep U whole, as `collect` does.

## 6. Compiled code

Python's native tier (shared lowering, docs/60) stores into the heap inline only where no count
changes: an attribute cache hit stores a value holding no reference over one holding none. Every
other store is an exit to Go, which counts. A counted inline store (load the old value, increment,
store, decrement, the decrement a jitcore primitive appending to the zero table, docs/63) is the
upgrade when the lowering stores references inline.

Native frames keep values in machine registers and frame slots that are not counted (the kind lanes
of lowered frames are not even current). A frame that goes native lets go of its window's counts and
is marked uncounted; its references are **deferred**: an object in the zero table that a native
frame still references must not die. At a death point every native frame is parked at an exit, so
its exit map says which slots hold references (`ScanParked`). The death step first collects the
zero-table entries those slots name and skips them (`uncountedHolds`); such an entry stays in the
table and dies at the first death point after the frame lets go. Deaths caused by native code
therefore happen at its next exit, call or return, rather than at the exact store.

## 7. The gc and sys modules

- `sys.getrefcount(x)`: the count plus the argument's own reference, as CPython reports it; an
  immortal object reports CPython 3.12's immortal value.
- `gc.get_referents`: what the type's `tp_traverse` visits: a list's, tuple's or set's items, a
  dict's values (its keys too unless all are str), an instance's dict, slots and class. Atomic
  objects have none. `gc.get_referrers`: one walk of the heap with the Tracer.
- `gc.get_objects(generation)`: the tracked objects of that generation, all of them for None.
  `gc.is_tracked`: CPython's answer for the type (atomic builtins and their instances, `bytearray`,
  `object()`, the builtin types: untracked).
- `gc.get_count()`: the generation 0 list's length, then the collections of generation 0 since the
  last of generation 1, then those of 1 since the last of 2. Thresholds, `gc.callbacks` (`start` and
  `stop` around a collection, with its generation and counts), `gc.garbage` under `DEBUG_SAVEALL`,
  `gc.is_finalized` (the PEP 442 flag), `gc.freeze` (a flag the collector treats as a root).

## 8. Proving the counts

A test-only oracle walks every root and every live cell with the Tracer and computes each cell's
in-degree. After each instruction of a test program, every count must equal its in-degree, plus the
deferred references of §4 and §6, which the oracle counts separately. It runs over the Python unit
tests and a Lib/test subset under `GCStress`, the way the collector's own stress runs do. A count
above the in-degree is a missed decrement (a late death); one below it is a missed increment (an
early death).

Lib/test is the parity check: `test_weakset`, `test_weakref`, `test_gc`, `test_finalization`,
`test_generators`, `test_coroutines`, `test_asyncgen` and the `ResourceWarning` tests across `test_io`
and `test_socket`, each run under many hash seeds. A test that passes only with some seeds is the bug
this design removes.

## 9. Cost

Every store of a reference reads the old value and adds two read-modify-writes: CPython's cost. A
store of an immediate (an int, a float, `None`) skips both from the kind alone. The count word adds 8
bytes per cell; CPython's object header is 16. The sweep has less to do once counting frees.
pyperformance and the Python shapes of the gap map are measured on arm64 before and after each
increment, interpreter and native.

## 10. Increments

1. `Memory.SetCellPrefix`: alloc, `Free`, sweep, `Walk`, `AllocCells`, the inline ceiling; Python's
   memory turns it on. JS unchanged.
2. Counting in the interpreter and the Go runtime: the choke points of §4, births, frames, the
   LiveRegs pops, pins; the zero table; the death step with weak references and finalizers; dead
   cells left to the sweep. The oracle of §8. test_weakset passes on every seed.
3. Native tier: counted heap stores and the DecRef primitive; deferred native frames.
4. `sys.getrefcount` and the `gc` module of §7.
5. The cycle collector of §5.1: finalizers, resurrection and clearing inside the collection,
   allocation black; then generations, the young collection and CPython's trigger.
6. Freeing by count (`mem.Free` at death) once the oracle is clean over the corpus.

## 11. Risks

- A missed choke point shows as a wrong count; the oracle finds it, and until increment 5 it is a
  timing bug, not memory corruption.
- Finalizers run between instructions in code that has never seen them there (the Go builtins'
  loops). They already run at collection safe points, which are the same places.
- The shared heap writers' branch on the prefix costs JS a predictable branch per store; measured in
  increment 1, and if visible the writers take the count as a function value the memory supplies.
