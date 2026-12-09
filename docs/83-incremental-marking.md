# 83. Incremental marking for JavaScript and Python

Status: done (12-08), with lazy sweeping (§8), and on by default (§7, stage 5): JavaScript in
generational mode, Python in its generational mode. JavaScript marks incrementally in its other mode
too, behind its option.

## 1. Why

A full collection stops the program for its whole mark and sweep. On a Next.js server with ten
requests in flight (M4, 12-08):

| mode | full collection | minor collection |
|---|---|---|
| default | 9.4 ms: mark 5.6, sweep 3.7 | |
| generational | 9.9 ms: mark 4.8, sweep 4.8 | 4.6 ms: mark 0.95, sweep 3.5 |

Incremental marking spreads the full mark over steps between allocations, on the program's own
thread, and leaves a final pause of a rescan and the sweep. Marking on another thread is out: a
value is two words (kind, payload), and a reader racing a store can pair a new kind with an old
payload. With the mark in steps the sweep is most of the final pause (Next.js, M4, mean ms: 4.0 =
mark 0.6 + sweep 3.4; generational 5.4 = 0.5 + 4.8), so the sweep is lazy too (§8): only both
bring the pause near a minor collection's mark.

## 2. The scheme: incremental update over the old bit

- **Start.** At a safe point where a collection could run, when the live heap passes the marking
  start (§6): mark the roots and the remembered cells into the tracer's work stack, and return.
- **Steps.** At the same safe points, each time the program has allocated markStepAlloc since the
  last step, scan the work stack for a budget. No minor collection runs while marking.
- **Barrier.** Marking a cell sets FlagOld in its header, so a store into a marked cell takes the
  barrier docs/82 §3 built: Go's mem.Barrier and machine code's header test remember it once. A
  step is a minor collection that promoted what it marked, so docs/82 §4's contract and §9's
  audit hold unchanged, as long as steps run only where a collection can, and FlagOld is set when
  the mark bit is, not when the cell is scanned.
- **Allocation stays white.** The inline allocators do not change. A cell born while marking is
  found at the final pause if it is reachable: the roots are marked again, and a marked cell that
  came to hold it was remembered.
- **Final pause.** Mark the roots and the remembered cells, drain, then what a collection does
  today: ephemerons, weak references, Python's cycle collector, the sweep. It resets no state the
  steps built (the weak tables reached, the SharedArrayBuffer census).

## 3. The tracer: mark at push

The work stack holds values, and the drain marks a cell when it pops it (MarkOne's tryMark). A
value pushed and then freed by the program (mem.Free, Python's counts, machine code's inline free)
would be traced in a layout it no longer has, or at an address now inside a larger cell. So:

- **Mark at push.** MarkPush marks the cell and pushes only a value it marked. Only marked cells
  are on the stack (grey), and only object-like, environment, context and box values and bare cells
  ever wait there: strings, symbols, ext chains, hash and internal cells, accessors and env boxes
  are marked and scanned at once.
- **Check at pop.** The scan skips a value whose cell is no longer marked (it was freed: Free
  clears the mark, in both modes while marking) or whose tag is not the value kind's. A cell born
  at the same start is white or was pushed for itself; a mark bit is never inside a cell.
- **No drain inside a scan.** MarkReachable drains (MarkEnv, MarkReaction, MarkPromiseCell,
  MarkWrappedFunc, MarkObjRef call it), so the first function a step scans would finish the mark.
  While marking incrementally it only pushes.
- **Budget by bytes marked.** A step stops after its budget of cell bytes: the scanned cells' and
  those of the cells their scans marked whole, the units of the collector's measured speed. One
  large cell can overshoot it once. Counting only the scanned cells let a step that met an object
  with large extension blocks or elements run 7 to 10 ms on Next.js for a 0.5 ms budget.
- **Stepping mode** (`SetStepping`, the start and each step). A pushed cell is marked with
  `TryMarkOld`. A cell marked whole (`Tracer.Mark`: strings, extension blocks, hash indexes,
  internal cells, frames) is logged instead, and after each scan of a step (`makeOld`) and at
  `EndStep` is made old, or a free block unmarked, and its bytes counted: a call to `MarkOld` would
  cost `Tracer.Mark` its inlining (cost 69 of 80). `Step` checks each popped cell (`scheduled`): still marked, not free, and of
  its kind's tag (TagObject, TagValueBox, TagEnv, TagContext; any live tag for a rule's bare cell).

## 4. mem

- `BeginMarking`: BeginCollection's clearing (in generational mode the second bitmap's, below), and
  `marking` on. The start and the steps mark with
  `MarkOld` and `TryMarkOld`, which set FlagOld and refuse a TagFree block (a stale root would make
  the cell born there black). Mark and TryMark stay as they are: they must inline, and the final
  pause, which the sweep follows, needs neither.
- `Free` clears the mark and forgets the remembered cell while marking, in the default mode too, and
  forgets a sealed cell it frees in every mode.
- In the default mode FlagOld means the sealed prefix: the sweep's live arm clears FlagOld and
  FlagRemembered above it, and the remembered set keeps only the prefix's cells.
- In generational mode the mark bits say which cells are old, and Python reads them while its
  program runs (forgetDead, rememberRun, the young cells' passes), so a mark keeps its marks in a
  second bitmap, `spareBits`, in the same side reservation, committed from the first mark on
  (`MarkDue`). The two trade places (slice headers, no copy) for each step (`BeginStep`,
  `EndStep`) and at the final pause (`BeginCollection`), from which on the mark's bitmap is the
  old generation's the sweep leaves. Mark, TryMark and IsMarked are unchanged. Invariants: what
  the mark marked is old (`markOld` sets the old generation's bit too while the mark's bitmap is
  in), so FlagOld is exactly the old bit between steps (`OldFlagMismatch` holds); `clearMark`
  clears both bitmaps while marking (`Free`, `Unmark`); `MakeOld` makes a cell old but not marked.
  The remembered set stays: the final pause traces only the remembered cells that are marked or
  sealed (another old cell is traced if the mark reaches it), and the sweep empties the set but for
  the prefix's before it frees anything. `DropMarking` in generational mode only ends the
  mark: the old generation's bitmap is in, and the full collection that follows clears it as any.
- No minor collection runs while marking (BeginMinor panics); the runtimes begin a mark only where
  a full collection would run.
- Pacing: `gcSpeed` is fed the steps' time (`BeginStep`, `EndStep`) and the final pause's, not the
  cycle's wall time.
- Pacing in generational mode: `paceMarking` moves the trigger only when the next collection is a
  full one (`fullDue`), or any under the stress option, whose runtime picks it.
- Tests: the generational random world (young_test.go) marks a full collection in steps between its
  mutations, in both modes, with and without cell and sealed prefixes, and excuses only the cells
  marked that cycle (floating garbage) from dying in it. Its deaths keep their cell half the time
  in generational mode (`Forget`, `Unmark`), and a store may bring one back (`MakeOld`); between
  steps it checks FlagOld against the old bit. Without the old generation's bit in `markOld`, or
  without `clearMark` clearing the spare bitmap, it fails.

## 5. The runtimes

- **JS** (incremental.go, `WithIncrementalMarking`; package js and `warp` on unless
  `js.WithIncrementalMarking(false)`, `warp -incremental=false`). The pressure that asks for
  a collection asks, while incremental marking is on, for the mark's start (`MarkDue`), then for a
  step every markStepAlloc, until the work is done or the collection's own trigger comes
  (`MarkEndDue`): then `collect` is the final pause. Steps run only where a collection could,
  never in mem's allocation paths, where a cell Go still treats as fresh (docs/82 §4) could turn
  black. The start needs `ScanParked` to succeed, as a collection does, and runs the GC prologue;
  the SharedArrayBuffer and external-buffer censuses and the weak tables start with it, and the
  final pause keeps what the steps added. A step skips the frame of a generator being driven: its
  slots may be stale and change without the barrier; `popGenRoot` remembers the generator when the
  driving ends, and a final pause that finds it driven walks it from `genRoots`. The final pause
  first scans what the steps left (`Tracer.Finish`: the cells a step would skip are dropped before
  the drain, whose nested drains check nothing), then marks the roots and the remembered cells and
  does what a collection does. A collection asked for in full (`gcFull`) or reducing memory drops
  the mark (`DropMarking`: its marks, the remembered cells past the prefix, the work stack and the
  censuses) and marks afresh in one pause, so what died since the mark began dies in it. The direct
  `mem.Mark` calls of the root walk go through `Tracer.Mark`. A heap walk (`HeapGraph`:
  `v8.queryObjects`, heap snapshots) between steps drains a work stack of its own
  (`Tracer.SetAside`), as its drain hands what it pops to its `Sink` unscanned, and puts the mark
  bitmap back as it found it, the root list's marks included.
- **JS embedding** (package js). A host that makes Values from Go runs Go's collector when a
  collection leaves the arena past half its cap, as only Go's can find the pins of the Values it
  dropped (`collectPressured`). It waits for a finished collection (`VM.Collecting`): a step or a
  lazy sweep's chunk leaves the arena holding what its collection has yet to free, and a Go
  collection at each of them took 13% of a Next.js server's CPU, 137 of them in 8000 requests.
- **JS, generational.** A mark begins where a full collection would (no minor collection due and
  `MarkDue`); until its final pause none runs, so the young memory grows through the mark. The
  final pause rescans only the remembered cells that are tenured or marked (`markRemembered`).
- **JS tests.** `TestIncrementalMarking` (a program rewiring a graph, a generator, closures, a Map
  and a WeakMap, in 512-byte steps every 8 KB, against a one-pause collector's result).
  `ZZ_INC=1` runs a package's tests with incremental marking; `ZZ_INC=verify` marks in 4 KB steps
  every 16 KB from any heap size, checks every final pause (`verifyMarking`: a fresh mark from the
  roots must find only marked or pinned cells) and poisons what the sweep frees. The runtime
  package, test262 and the node tests take both; with `ZZ_GEN=1` the generational mode. `ZZ_GC=eager`
  runs the js and nodejs packages' tests with one-pause collections and no generations, the old
  default.
- **Python** (incremental.go, `Options.IncrementalMarking`; package python and `warp py` on unless
  `python.WithIncrementalMarking(false)`, `-X incremental=0`; `ZZ_GC=eager` for the python
  package's tests), generational mode only: the stress option's full mode keeps its one-pause
  collections. `autoGC` under pressure begins a mark where a full collection would, steps while
  marking, and runs the final pause (`collectGen(2)`) when the work is done or `MarkEndDue`. The
  generations' collections by counts (`collectYoung`) run between steps, and the stress option, which
  collects at every safe point, collects generation 0 at each step. The root walk is methods (`markValue`, `markRoots`, `markFrames`) whose marks go through the tracer;
  the unit pass is decided at the start. `collect` finishes a mark, or drops it for a `gc.collect()`
  the program asked for or one reducing memory. The final pause rescans the remembered cells the
  mark marked (`markYoungRemembered`); the others are traced if it reaches them. The counted-value
  exemption (docs/82 §4) stays sound: a counted object stored into a marked cell without the
  barrier ends unmarked, and the cycle collector finds the outside reference in its count
  (`garbageOf`) and marks it, so the verifier runs after the counts' marks.
- **Python tests.** `TestIncrementalMarking` (a graph rewired with dicts and strings, cycles and
  weak references, a generator, closures, in 512-byte steps every 2 KB, every final pause
  verified, against a run without). `ZZ_INC=1` and `ZZ_INC=verify` as in JavaScript. Without the
  rescan of the marked remembered cells, the test's verifier panics.

## 6. Pacing

A step takes markStepNs (0.5 ms) of scanning at the measured marking speed (`baseStepBudget`),
after each markStepAlloc (256 KB) allocated. The marking speed (`markSpeed`) is a full
collection's live bytes over its marking time, from its start (and the steps) to its sweep. The
collector's speed the heap controller paces by, the heap before over the mark and the sweep,
overstated it 2.5 times: Next.js's 0.5 ms steps took 1.3 ms. Marking starts early enough to finish in half the room
before the full trigger: at the trigger less twice the allocation its steps take to scan what the
last sweep left live, at least a quarter of the way from the live heap to the trigger
(`paceMarking`). A heap one step scans is marked in one pause. A step scans more when what is left
of the work (what the sweep left live, less the steps' budgets so far), spread over the steps left
before the trigger, is more (`StepBudget`): the marking keeps up with the allocation, as V8's does,
so the final pause has little left. When the stack empties the final pause runs at once; when the
trigger arrives first, the final pause finishes the mark. `TestMarkPacing` checks the rule.

## 7. Stages

1. **Tracer mark at push**, for the stop-the-world collections first: same marks, a smaller work
   stack. Gate: the shared tracer's tests, both runtimes' suites, Next.js and Django A/Bs (neutral).
2. **mem marking mode**: BeginMarking, FlagOld at mark, Free while marking, the sweep's cleanup,
   pacing by step time. Gate: mem tests, oracle on.
3. **JS steps and final pause**, behind an option. A stress leg: a one-cell budget, a step at
   every safe point, sweep poison, and the verifier (docs/82 §5) at each final pause: every cell a
   fresh mark reaches must be marked. Done.
4. **Python steps and final pause**, with the same leg, and generational mode in both runtimes (the
   second bitmap, §4). Done.
5. Pacing, Next.js and Django pauses and throughput on both arches; the default. Done: on by
   default since 12-08, for JavaScript with generational mode (docs/82 §7 has the Next.js
   numbers: 1.7% fewer cycles a request and a 3.0 ms longest pause against 12.1 on arm64, of
   which incremental marking costs 0.8% over generational mode alone; on amd64, a 4-core Atom
   C3558 with no L3 cache, 0.4% fewer cycles and 2.8% fewer instructions a request, incremental
   marking free over generational mode alone, and a 22 ms longest pause against 137). The
   Django server's longest pause on arm64 goes from 5.2-5.7 ms, a full collection in one pause, to
   2.3-2.4 ms, a minor collection (a final pause is at most 2.2 ms), with 19% less time collecting
   and throughput within 1% (1616 against 1631 requests a second, mean of 3 rounds). On amd64 (the
   Atom) its longest pause goes from 31 ms, a full collection, to 14.5-17 ms, a minor collection
   (a final pause is at most 13.8 ms), at the same throughput (87.8 against 87.5 requests a
   second, 2 rounds).
6. A lazy sweep (§8). Done.

## 8. Lazy sweep

With incremental collection on (`SetIncremental` turns on both), a full collection's sweep is lazy
(lazysweep.go), as V8's sweeper is, on the program's thread:

- **Pause** (`beginLazySweep`). What an eager sweep does before it frees anything (in generational
  mode `markPinned` and `promoteYoung`), then `copyLive`: the mark and pin bitmaps over the
  collected heap, copied into the spare bitmap, are the cells the sweep keeps. The run past the last
  live cell goes back to the frontier at once, a first chunk (`sweepChunk`, 64 KB) is swept for the
  allocation buffer, and the program runs. No free list is rebuilt.
- **Chunks.** The sweep walks the copy behind a cursor, from the sealed prefix to the last live
  cell, as `sweepBitmap` walks the marks: the allocator's slow path sweeps up to
  `allocSweepChunks` chunks for a cell before the frontier serves it, and the whole sweep when the
  frontier has no room, and `Room` does the same for the inline allocators' bytes (a kernel's large
  string ran out of memory in a 16 MB arena whose sweep had covered a fifth of its span, test
  `TestLazySweepRoom`); the runtimes' safe points step it where the pressure asks for a collection
  (`SweepStep`, `markStepNs` at the measured sweeping speed, the next step `markStepAlloc` later). A
  chunk never moves the frontier: an inline allocator parked at a service exit may own cells past it.
  A chunk gives back the pages of the large runs it frees (`releasePages`) as it ends, before the
  program can take the blocks: left to the sweep's end, as an eager sweep leaves them, they zeroed
  the cells the program had made there meanwhile (Linux's `MADV_DONTNEED`; a Python dict lost a key
  under incremental marking on amd64, test `TestLazySweepReleasesBeforeReuse`).
- **Steps by allocation.** What a chunk frees lowers the trigger as much, so a step comes every
  `markStepAlloc` the program allocates. The allocator takes the blocks a chunk frees for it, and
  the heap does not grow: paced by the heap's growth, a sweep the allocator alone drove ended only
  once the program had allocated as much as the garbage.
- **A budget.** The program may allocate only so much before the sweep ends (`sweepBudget`): as
  much past the heap the pause left as an eager sweep's trigger lets it allocate past what it left
  live. That means the controller's growth, at most half the distance to the cap, and no more than
  7/8 of the room. A step sweeps more than `markStepNs` when what is left of the sweep, spread over
  the steps left in the budget, is more (`sweepStepSpan`, as `StepBudget` keeps a mark up). The step
  after the budget runs out sweeps the rest. The trigger is not checked until the sweep ends, and
  the inline allocators drive no chunks. Stepped only every `markStepAlloc`, a 16 MB arena with
  13 MB live grew to 15.3 MB during one sweep on amd64. That was past the trigger its end set, and
  an array's 2 MB of storage ran out of memory before a collection could run
  (`TestLazySweepEndsWithinTrigger`).
- **The program meanwhile.** The copy keeps what the program does to the bitmaps from changing
  what the sweep frees: an old cell a runtime keeps although it died (`Unmark`) and a cell only a
  pin kept, unpinned since, survive this sweep as they would an eager one. `Free` leaves a cell the
  cursor has not reached to the sweep (`freeUnswept`), which frees it with the dead cells around it:
  it goes on no free list. No such cell is young: the pause made old every cell it kept, the ones
  only a pin kept too (docs/82), so the young memory never holds a block the sweep is about to make.
  The inline frees stop below the sweep's end (`freeFloor`).
- **End** (`endLazySweep`). The pacing waits for it: the trigger is set from what the collection
  left live, the heap the pause left less what the sweep freed, as V8's limit from the bytes its mark
  found live; what the program allocated during the sweep is the next collection's to free. Counted
  in, it made each collection look as if it had freed less, the next trigger higher, and one that
  freed most of the heap futile, whose back-off set the next mark's end past the arena's room: a
  32 MB JavaScript heap with 20 MB live ran out of memory under a host making objects from Go
  (`TestLazySweepTriggerFromLive`; `TestLazySweepStepsByAllocation` for the steps). The collection's
  time is its pause and its chunks. A collection, a mark, a minor
  collection, `Walk`, `WalkYoung` and `Tenure` finish a sweep under way first (`FinishSweep`); a
  sweep that reduces memory, or that the header-walk oracle checks, is eager.
- **Tests.** `TestLazySweepRandom` runs the generational random world with lazy sweeps in both
  modes, with cell and sealed prefixes and incremental marks, sweeping in random chunks between its
  mutations, which free cells ahead of the cursor, unmark, unpin and pin; each sweep's end checks
  that the cells it should free are gone, the free lists and the shadow graph.
  `TestLazySweepMatchesEager` checks that a lazy sweep, finished at once, leaves the heap and free
  lists an eager one does. Without the pin bits in the copy or without `freeUnswept`, they fail.
- **Measured** (Next.js, M4, 12-08, mean). The final pause of an incremental mark: 4.0 → 1.1 ms in
  the default mode; 5.4 → 3.4 ms in generational mode, where the promotion was then most of it
  (`promoteYoung` 1.9 ms, `markPinnedOld` 0.6), as it read the 50000 cells only a pin kept young at
  every collection. With those cells old (docs/82, pinned cells) the generational final pause is
  1.45 ms (mark 0.62, `markPinned` 0.12, `promoteYoung` 0.54, the copy 0.15) and the minor
  collection 2.05 ms (4.2 before). A sweep chunk: mean 10 µs, p99 0.3 ms, max 0.8-1.1 ms.
