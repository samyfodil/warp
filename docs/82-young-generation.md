# 82. A young generation for JavaScript and Python

Status: done. Python collects by generations; JavaScript does by default since 12-08, with
incremental marking (§7, docs/83).

## 1. Why

Both runtimes collect with a full mark of everything above the start-up prefix. The cost of a
collection follows the live heap, not what was allocated since the last one. On the Next.js page
(34 rps against node's 71 on .12) `VM.collect` is 3.0% of CPU (mark 2.2%, sweep 0.8%). That share
grows with every optimization that makes the mutator faster and allocates the same.

Python frees most garbage by count. Its generation-0 and generation-1 collections are CPython's,
over the young objects' counts (collectYoung), and need no arena marking. What marks the whole
arena is a heap-pressure collection or a generation-2 one. Those are what a young generation makes
cheap. Under the stress option, the gcstress legs (v17dicts: 17 MB live, 533k safe points) already
run generational, but with machine code off (NoNative, and kernels decline every container). That
makes them run past their CI budget. The header barrier (§3) lets machine code run there.

A young generation makes a collection cost what was allocated since the last one. It also builds the
write barrier that incremental marking needs later. The arena, the tracer and the jitcore kernels
are shared, so this is designed once and wired into both runtimes.

## 2. What exists

- **mem generational mode** (internal/mem/young.go). A cell a collection marked stays marked, and a
  marked cell is old. A minor collection (BeginMinor, SweepMinor) marks from the roots and the
  remembered set and stops at old cells (TryMark). It then sweeps only the blocks handed out since the
  last collection: the recorded LABs and Go takes, and the frontier's advance. Go's takes are noted
  as packed words (start, size), each merged into the last when it follows it, and sorted by a radix
  sort of the starts at each collection: an allocating program notes one per Go allocation. A full
  collection clears the marks first. The arena's free lists hold only blocks of the young memory,
  so inline allocation and inline free run in this mode too: a free block Go lists there from
  elsewhere (an old cell it frees, or blocks it moves from its own lists when the arena's list of a
  class runs dry) becomes young memory. A minor sweep rebuilds the arena's lists: it joins each free
  block of their classes to the dead cells beside it, so the young memory does not stay cut into
  small blocks, which made small allocation buffers and an inline allocation exit for each.
- **The tenured prefix.** JS seals the start-up heap as immortal (mem.Tenure), and so does Python
  under GCStressFull. A store into a sealed cell goes through mem.Barrier, which remembers the cell.
  Each collection re-traces the remembered cells.
- **Python** runs generational mode (stage 3): the heap's pressure starts minor collections until
  mem.FullDue (§7), gc.collect() and generation 2's threshold collect in full, and GCStress makes
  every stressGenFullEvery-th collection full and checks a sample of the minor ones (verifyMinor).
  Machine code takes containers, and a container kernel declines an old one the remembered set does
  not hold (§3). A baseline template's store hands off only when Go's store would remember the cell:
  it is old and not remembered, and the value is a str, bytes or bigint or an immortal object
  (pyStoreBarrier, the kind table's KindBarrier). Go's store tests the cell before the value.
- **JS** collects by generations by default since 12-08, with incremental marking (docs/83);
  `js.WithGenerational(false)` and `warp -gen=false` keep only the tenured prefix, and
  jsruntime.WithGenerational turns it on below package js. Machine code guards a store into a
  possibly old target with the header test (§3) and hands off or calls back for mem.Barrier.

## 3. The old bit

Machine code cannot test "marked" cheaply: the mark bitmap is a Go-side array. It can test the cell
it is about to store into. So the old state gets a copy in the cell header:

    FlagOld uint8 = 1 << 0   // in CellHeader.GCFlags, live cells only

**Invariant.** Outside a collection, a live cell has FlagOld exactly when it is old. In generational
mode, old means marked. Otherwise, old means it lies in the sealed prefix.

Where the invariant is kept:

- **Collection end, both kinds.** After the marking and before the sweep, FlagOld is set on each
  marked cell of the young spans. A minor sweep already visits those cells (sweepYoung's marked
  arm). A full collection finds them once before mem.Sweep (`promoteYoung`), by the mark bitmap as
  the minor sweep does: walking every young block's header made a Next.js server's full sweeps in
  generational mode take twice as long as in the default mode (7.3 against 3.7 ms). Old cells that
  survive already carry the bit. Old cells that die are freed: a free block's header is rewritten,
  and every birth writes a whole header with GCFlags 0.
- **Pinned cells.** A cell kept by its pin alone is old from the collection that keeps it, as a
  marked one: the minor sweep marks it (sweepYoung), and a full collection marks every pinned cell
  by the bitmaps before it promotes (`markPinned`). A pin keeps no children (mem.Pin), so its slots
  name only cells the runtime keeps by other roots, which the collection made old too, and the
  barrier sees every store after it. Kept young, as they were until 12-08, they were walked again
  by every collection: a Next.js server kept 50000 of them (compiled code's tables and strings),
  each its own span, 70% of the cells a full collection's promotion read. A cell pinned across a
  collection and unpinned after it lives until the next full collection.
- **Tenure.** It walks the sealed prefix once and sets FlagOld on every live cell.
- **Outside a collection.** mem.Unmark clears the bit (Python's forgetDead). A runtime that makes
  a cell old outside a collection does it through `mem.MakeOld`, which sets the mark and the bit
  (Python's revive). Mark and TryMark inside a collection do not touch the header.

**The barrier, one form for both modes and both runtimes:**

    Go:       if h.GCFlags&(FlagOld|FlagRemembered) == FlagOld { remember(ref) }
    machine:  ldrb/movzx flags,[to+1]; and flags,#(Old|Rem); cmp flags,#Old; b.eq slow

This is one dependent load (the target's header line, which the store touches anyway) where
today's guard takes three: the mirror pointer, word 2, and the flags. Mirror word 2 and
HdrPyTenureBase stop being barrier inputs. The barrier no longer needs to know which mode the arena
runs.

## 4. The barrier contract

A store needs the barrier when it writes a reference into a cell that may be old: a cell that
existed at the last safe point that could collect.

Exempt:

- a cell born since the last safe point, in the same machine-code activation or Go function
  (a fresh object, a fresh elements block before it is published);
- frame slots, registers, the operand region, and the Go-side root lists (they are roots);
- **Python counted values.** A counted object stored into an old cell is counted by that cell, and
  the cycle collector keeps a young object whose count shows an outside reference
  (collectCycles). Python's barrier covers what has no count: str, bytes, big int, storage cells an
  object comes to own, and immortal objects (needsBarrier).

Everything else needs it. JS: object entries and ext blocks, elements, value boxes, environments
and contexts, map/set/weak tables, promise and reaction cells, generator frames, a flattened cons
string's left, closures' upvalue boxes. The machine-code audit (§9) lists every store site and
its guard.

A store takes the barrier for what it names, not for the cell it writes: a hash table's buckets,
chains and counts are indices and sizes and take none (heap.HtSetChain, HtSetBucket), and Python's
Go stores take it by value (barrier). Otherwise an int stored into an old dict or global has the
next minor collection trace the whole cell again; Stats.Remembered counts what they trace.

**Granularity.** A cell is remembered whole, once per cycle (FlagRemembered dedups). A big old
container appended to between collections is re-traced whole at each minor collection. Python's
counted-value exemption removes the case 12-04 review found quadratic (v17dicts' log list). For JS,
slot-level dirty cards inside large cells are the upgrade if a profile shows remembered re-tracing.

## 5. The verifier (shared, internal/heap)

Python's verifyMinor moves into heap.Tracer, so both runtimes run the same checks under their stress
options at every minor collection, before the sweep:

1. **Reachability.** Save the marks and clear them. Mark from the roots and drain. Every cell reached
   must have been marked or pinned (mem.Unkept), else the sweep would free a cell an old one still
   names. The report names up to four marked holders (Tracer.Children), with their remembered
   state. Then restore the marks.
2. **Old bits.** Every live cell's FlagOld equals its old state (§3).
3. **Weak entries.** After weak clearing, every key in a reached weak table and every live
   WeakRef/FinalizationRegistry target is marked or tenured, so no weak entry dangles.

Each runtime supplies its root function and keeps its own extras. Python's extras are the RC
rescue ordering and the dead-prefix skips. JS's are the generator-frame hook and lowered parked
frames; its root function is markRoots itself (the root set, the remembered cells, ephemerons).

Each check marks the whole live heap above the tenured prefix, so checking every minor collection
costs the square of a large heap. JS checks every one while that heap is small, as in most tests,
and otherwise one in as many as it holds 256 KB (verifyDue), which keeps the checks' cost a
multiple of the allocation; the memory poisons what each sweep frees, so a cell an unchecked minor
collection freed although it was reachable is read as garbage rather than as its old contents.

## 6. Minor collections

### Shared

- BeginMinor → roots → remembered cells (each runtime's markRemembered) → ephemerons → weak
  passes → promoteYoung → SweepMinor.
- A remembered weak table is re-traced as weak: markInternalCell appends it to Tracer.Weak, so its
  entries take part in MarkEphemerons and ClearDeadWeak. An old weak container can hold a young
  target only through a store since the last collection, and that store remembered it.
- SweepMinor bumps the sweep generation. That invalidates the ext-slot ICs (extGen guard) and the
  for-of and chain epochs at every minor collection. If minor collections are frequent, the guard
  moves to a young-only epoch: a minor sweep frees only young cells, and an IC caches only old
  holders after promotion.

### JS

- Roots: markRootSet unchanged. Remembered: markRemembered unchanged (tag dispatch).
- finRegWeakPass, pruneMapIters and reclaimHostFuncs read "marked or tenured or pinned" as live. In
  a minor collection that keeps every old cell, which is correct.
- **SharedArrayBuffer / external buffer census.** The census is taken during the marking, and a
  minor marking does not visit old buffers. A store held only by an old cell would be released.
  Reconcile (sabReconcile, extReconcile) therefore runs only after a full collection. A buffer
  that dies young gives its store back only at the next full collection, and its cell is small, so
  the memory held outside the arena counts toward a full collection as V8's external memory does
  (mem/external.go): once it has grown by 64 MB since the last full collection (V8's
  kExternalAllocationSoftLimit), the next collection is a whole one and due at once. Without it a
  loop of SharedArrayBuffers held all of them, in the default mode too, whose arena barely grew
  (TestExternalMemoryCollects).
- The startup tenure is kept in generational mode for JS. Its prefix carries FlagOld, the marker
  skips it (IsTenured), and the young spans all lie above it. A full collection then never re-marks
  the builtin graph. mem lifts the "incompatible with Tenure" panic: Tenure after a full sweep in
  generational mode also clears the marks, empties the young spans and resets frontierAtGC.
- No marking reaches a prefix cell, so what one comes to hold is found only through the remembered
  set: the set keeps the prefix's cells across collections (clearRemembered), as it does without
  generations, and drops only the others, which every collection leaves marked.
- A generator's heap frame takes its stores as a stack frame does, without the barrier, while Go or
  machine code runs it, and a collection meanwhile (at an exit, or an in-place host call's) may make
  it old. Go remembers the generator when it stops driving the frame (popGenRoot) and when it
  finishes a body machine code ran (finishDrainedAwait). The end of an async call's first segment
  (handAsyncEnd) and of a resume in the drain hand off to that Go when the generator went old while
  the body ran; the drain already declined to resume an old generator outside the remembered set.

### Python

Generational mode leaves the stress option. A heap-pressure collection becomes a minor one, and a
generation-2 collection (gc.collect(), or its threshold) stays full. collectYoung is unchanged: it
already collects young cycles from counts, and it frees by count, which the minor sweep's ledger
already takes (Free clears the mark and the old bit).

Baseline code and the container kernels run in generational mode. A kernel declines an old
container (FlagOld) instead of a sealed one: a young container takes uncounted young values with no
barrier, and an old one goes to Go, which remembers it (rememberRun). Baseline stores take the
header test. Under the stress option this removes NoNative, which is what makes the gcstress legs
slow today.

The 12-04 review's list, item by item:

- remember before each jitcore.Call, not once outside the retry loop;
- generators (remember the generator cell), PyIterNext and pyChainNext (KIter);
- native inline stores (template_py.go, template_pyattr.go, template_py_box.go): the FlagOld test
  for uncounted values, which lets machine code take containers again in generational mode
  (HdrPyTenureBase retires as a barrier input);
- weak lists stay weak; detached list storage is never traced; pins don't keep children;
- storage a container leaves behind for a larger one (a list's growth, a dict's or set's resize or
  clear, a sort's restore) leaves the remembered set (leftBehind; machine code clears its flag): its
  slots are stale copies, and a counted value among them that dies may have its cell reused by an
  immortal object, which the minor marking would mark under the stale kind without tracing it;
- the unit pass is full-only; Births is not the allocation ledger; young-only CountPrefixed keeps
  longTotal;
- a separate minor sweep oracle; verify after the minor marking, before the RC rescue.

## 7. Scheduling

The heap controller (heapcontrol.go) paces full collections from measured GC and mutator speeds. In
generational mode:

- **Minor** when the bytes handed out since the last collection pass the young budget: a minor
  collection sets the next trigger at what it left live plus the budget. Its cost follows the
  survivors, the remembered cells and the young memory's spans, not the budget, so the budget
  adapts (adaptYoung): from 8 MB (youngBudget) it doubles, up to 64 MB or a quarter of the cap,
  while the last eight minor collections took over 3% of the time (the heap controller's share for
  full ones), and halves back while they took under a quarter of that. A Next.js server with ten
  requests in flight kept 15000 cells of each 8 MB, and its minor collections took a fifth of its
  time; the Django server's take about 2.5%.
- **Full** when a minor collection leaves more live than the trigger the last full collection set
  (mem.FullDue): the old cells' growth, which only a full collection reclaims, is what fills the
  heap. The full collection's trigger is the controller's limit from its live bytes, with the
  futility back-off, as without generations; past a grown young budget the limit also leaves room
  for that budget and the old cells' allowance (nextLimit), or every collection would be full. Only
  full collections feed the collector's measured speed: a minor one marks and sweeps a part of the
  heap.
- **Full** when the memory reducer asks for a collection (JS), and when a test asks for one (gcFull).
- Not yet: a full collection when a minor one promoted more than half of what it scanned (the young
  generation is not dying young).
- Python's stress option keeps a full every stressGenFullEvery-th, and a full-only setting for the
  strongest root check.

### Measured on Next.js (12-07)

The Next.js server of the A/Bs (`warp -gen` against the default), user instructions per request:

| young budget | none (full only) | 8 MB | 32 MB | 48 MB | 64 MB | 96 MB |
|---|---|---|---|---|---|---|
| arm64 (M4) | 22.57M | 30.34M | 25.61M | 24.96M | 24.61M | 23.77M |
| amd64 | 27.19M | 34.61M | | | | |

Without generations the collector is about 3% of the server's CPU (VM.collect in a CPU profile):
the controller lets the program allocate about 84 MB between collections, and a collection marks a
live set of about 45 MB. That 3% is the most generational mode could save there, and it costs
more:

- **The barrier.** Every collection leaves its survivors old, so the first store into each one
  afterwards hands off to Go, which remembers the cell. Remembering in machine code, into a buffer
  in the arena (V8's store buffer), removes the handoff. At 96 MB almost no minor collection runs
  (none at 128 MB), and the server still runs 5% more instructions, but a census of the handoffs
  there puts most of that in the allocators, not the barrier: NEWOBJECT's handoffs rose from 58K to
  132K a run, with BOXLOCALS, MAKECLOSURE and NEWARRAY next, each a buffer that ran out in a hole
  (promotion in place, below).
- **The minor sweep.** It read the header of every young cell, so its cost followed the bytes
  allocated, not the survivors: 8% of the CPU at 8 MB. Since 12-08 it finds the survivors in the
  mark and pin bitmaps, as the full sweep does (sweepYoung), and reads only their headers. What is
  left follows the number of young spans: the holes full collections left between old cells, each
  one span and one run (about 20000 a minor collection on the Django server). At 64 MB the Next.js
  server's minor collection keeps 20000 cells and frees 16000 runs over 27000 spans: 4.6 ms on M4,
  0.95 of it marking and 3.5 sweeping (0.5 sorting the spans, 0.5 the Go-listed blocks). A run no
  longer reads its first header, a dead cell's that nothing read since its birth, unless it may
  give pages back (12-08, 0.37 ms less).
- **Promotion in place.** Survivors stay where they were allocated, and the holes between them are
  what the allocation buffer refills from. At 8 MB the buffers averaged 2.2 KB, against 19 KB
  between full collections, so the inline allocators missed into Go ten times as often (2.7M
  refills against 0.26M in the same run). The holes grow with the budget, and the survivors that
  die afterwards stay until a full collection (the peak heap grew 40%).

The refill batch (12-08) takes most of those misses off Go: a buffer that is a free block and runs
out moves on, in machine code, to the next of up to eight free blocks Go took behind it
([07-runtime-layer.md](07-runtime-layer.md)). In the lab tests NEWOBJECT and PYBUILDTUPLE hand off
about 9x less. The Next.js server runs 1.0% fewer instructions a request on amd64 (1.5% less CPU)
and 0.5-0.7% fewer on arm64 in the default mode, and 2.6% (amd64) and 2.9% (arm64) fewer in
generational mode.

The adaptive budget (12-08) takes the server to 64 MB; on amd64 since 12-09, when it grows while
minor collections take over 1.5% of the time, half of what the heap controller lets collections
take. With all 3% it stopped at 32 MB on a 4-core Atom, whose minor collections took 1.9%: a minor
collection costs more than its own time, as the full collections mark and free what it promotes,
and that server ran 1.5% fewer cycles a request at 64 MB with a 17 MB lower peak. There
generational mode runs 1% more
instructions and 3% more cycles a request than full-only on arm64 (22.63M against 22.40M, peak
memory 426 against 424 MB), and 2.5% fewer instructions on amd64 (26.85M against 27.53M, 1.5% less
CPU, 26 MB more resident). The barrier is not what is left: at 64 MB fewer than one store a request
hands off to remember a cell, and the Django server remembers one cell every three requests, Go's
stores and machine code's together (12-08: 654 over 2000 requests, 15 minor collections), so
remembering in machine code would save nothing measurable in either runtime, and the handoffs
generational mode adds are the allocators' misses in the holes. What is left is the minor
sweep, which waits on memory for each survivor's header (half its time on amd64).

Generational mode with incremental marking and the lazy sweep (docs/83) is the default since
12-08. Taking any block of a large free class above the request's own (`bestFitTake`), where a
refill scanned 180 blocks for the class's smallest, cut 2.3% of the instructions in generational
mode. Then on arm64 the server runs 1.7% fewer cycles a request than with full collections in one
pause (7.51M against 7.64M; generational mode alone 7.46M), with the same peak memory, and its
longest pause is 3.0 ms against 12.1. On amd64, a 4-core Atom C3558 with no L3 cache, it runs
0.4% fewer cycles a request (58.0M against 58.3M) on 2.8% fewer instructions, its longest pause is
22 ms against 137 (v8.GCProfiler: the minor collections and final pauses against the full
collections, 4000 requests), its time in those pauses is 2.3 s against 5.0, and its peak memory
is 5% more (573 against 543 MB). `warp -gen=false -incremental=false` and the js options give the
old mode back, and ZZ_GC=eager runs the js and nodejs packages' tests in it.

## 8. Stages and gates

1. **FlagOld + barrier form.** mem: FlagOld, promoteYoung, MakeOld, Tenure sets the prefix,
   Barrier tests the header. Machine code (jitcore hand_*.s, kbuild defs, codegen templates, hot
   tier, both arches) switches every guard to the header test (§9 list). Arena goldens and stencils
   regenerate per arch. Gate: both arches' core and nodejs packages; Next differential on the Mac
   (expect neutral to slightly better).
2. **Shared verifier.** It moves from Python into heap. Python's stress legs keep passing with it.
3. **Python production generational mode.** The hazard list in §6. Machine code takes containers
   again with the header test. Gate: gcstress legs under budget, the CPython parity run, threads,
   and the genminor leg (machine code with a minor collection every 64 KB, each one checked).
4. **JS generational mode behind an option.** The minor path in §6, plus a JS verify leg
   (ZZ_GEN=verify in the runtime package, test262 and nodetest: a minor collection every 64 KB
   allocated, checked within verifyDue's budget, sweep poison on), as Python's genminor leg. A
   collection at every safe point is not the leg: it promotes a fresh cell while a register still
   holds it, which hides the stores the verifier is for. The verifier finds missed barriers, and
   each one is fixed where found. Gate: test262 and the nodejs package under the leg on both
   arches. Tests that bound what machine code hands off skip the bound under the leg
   (boundsHold): the first store into each old cell after a collection hands off, and a check
   marks the whole heap, which bounds on how long a stop takes do not allow for.
5. **JS scheduling + Next A/B**, then the default flips when Next wins on both arches. Measured
   (§7): with the adaptive budget it wins on amd64, not yet on arm64; with incremental marking and
   the lazy sweep on both arches, and it is the default (§7, end).
6. Incremental marking on the same barrier, for both runtimes (docs/83). A bump young buffer
   (contiguous young space, so LABs stay large after minor sweeps) was measured on 12-08 and
   dropped: on a heap that does not move, the holes it skips are reused by nobody (the Django
   server's peak memory doubled over 20000 requests), and the softer form, which only stops
   refilling from small holes, cut 17% off a minor collection and nothing off the server's time.

## 9. Machine-code store audit

Every guarded store in jitcore (hand_*.s, the drain kernels, asynccall and drain_await), the kbuild
kernels (assignBarrier, arrBarrierCell, collection.remember), the baseline templates (barrierFree,
the hot-site store, arm64's literal birth) and the second tier (StoreBoxVec) tests the target's
header, on both arches. None reads the sweep mirror's tenure word.

Stores that skip the barrier, each to fix on both arches:

| # | site | target | when it bites |
|---|------|--------|---------------|
| U1 | handSetHome | a function's home word | fixed: an old function cell outside the remembered set hands off |
| U2 | handSetProtoObj | an object literal's prototype | fixed: an old object outside the remembered set hands off |
| U3-U6 | handAsyncEnd (asynccall_*.h) | the generator's handler stack, the derived promise's String/Symbol/BigInt result, the reaction's source and continuation | fixed: a generator a collection made old while the body ran hands the end to Go, which remembers it |
| U7 | drain_await awgive | the generator's handler stack, its guard taken before the body runs | fixed: the same after the body, where an in-place host call may have collected |
| F1 | the Go-driven generator path (genRoots push and pop) | a parked heap frame written after a collection | fixed: popGenRoot remembers the generator |
| U8 | handListAppend, the PyListAppend template | a list's elements cell | fixed: a store Go would remember the cell for hands off |
| U9 | pySetBox | a box | fixed: a store Go would remember the box for hands off |
| U10 | pySetAttr, pyAppendEntry, pySetItem | an instance's entry or extension cell, a list's elements, a dict's table | fixed: a store Go would remember the cell for hands off |

The leg also found cells nothing rooted, and contracts generations break. A minor collection every
64 KB with the sweep poisoning what it frees makes them fault at once; GC stress without generations
reaches some of them too.

| site | what was lost | fix |
|------|---------------|-----|
| drainJobs | machine code ran outside loweredDepth, so a collection a host call made in place skipped the parked frames and the charges of the async calls they made, and freed the callee's heap frame | the drain counts in loweredDepth, as the driver does |
| drain_await, finishDrainedAwait | the handler stack running when an await's resume began, which the resume sets aside in DrainState.HStack, and Go in a local after the body exits to it: an async function's first step nested in a resumed body's in-place host call sets the body's stack aside | the drain's roots mark it until the resume puts it back, which clears it; finishDrainedAwait holds it |
| evaluateImportCall | import()'s promise, held only in Go while the specifier's ToString or a host hook runs JS | livePromCells holds it until the call returns it |
| HeapGraph, QueryObjects | the walk cleared the marks, which in generational mode are the old cells | it saves the marks and restores them |
| the test262 harness's `$262.IsHTMLDDA` | the call handler's host-table entry, freed with the handler's cell | a host root |

## 10. Open questions

- Whether the sweep mirror keeps its tenure word: nothing in machine code reads it now.
- Whether the sweep-generation guard needs a young-only epoch before the JS default flips (§6).
- LAB fragmentation after minor sweeps on the Next heap, measured before the bump buffer is built.
