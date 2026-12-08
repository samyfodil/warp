# 83. Incremental marking for JavaScript and Python

Status: stages 1 to 3 done (12-08), JavaScript's default mode behind an option; stage 4
(Python) is next.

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
payload. The sweep stays in the final pause; a lazy sweep is the next item, and only both bring the
pause near a minor collection's mark.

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
- **Budget by bytes scanned.** A step stops after its budget of cell bytes; one large elements
  cell can overshoot it once.
- **Stepping mode** (`SetStepping`, the start and each step). A pushed cell is marked with
  `TryMarkOld`. A cell marked whole (`Tracer.Mark`: strings, extension blocks, hash indexes,
  internal cells, frames) is logged instead, and `EndStep` makes each old, or unmarks a free block:
  a call to `MarkOld` would cost `Tracer.Mark` its inlining (cost 69 of 80), and the program runs
  only after the step. `Step` checks each popped cell (`scheduled`): still marked, not free, and of
  its kind's tag (TagObject, TagValueBox, TagEnv, TagContext; any live tag for a rule's bare cell).

## 4. mem

- `BeginMarking`: BeginCollection's clearing, and `marking` on. The start and the steps mark with
  `MarkOld` and `TryMarkOld`, which set FlagOld and refuse a TagFree block (a stale root would make
  the cell born there black). Mark and TryMark stay as they are: they must inline, and the final
  pause, which the sweep follows, needs neither.
- `Free` clears the mark and forgets the remembered cell while marking, in the default mode too, and
  forgets a sealed cell it frees in every mode.
- In the default mode FlagOld means the sealed prefix: the sweep's live arm clears FlagOld and
  FlagRemembered above it, and the remembered set keeps only the prefix's cells.
- In generational mode the old cells keep FlagOld with their marks cleared, so the barrier
  remembers old white cells, which may die. The final pause traces only the remembered cells that
  are marked or sealed, and the sweep empties the set but for the prefix's before it frees anything.
- No minor collection runs while marking (BeginMinor panics).
- Pacing: `gcSpeed` is fed the steps' time (`BeginStep`, `EndStep`) and the final pause's, not the
  cycle's wall time.
- Tests: the generational random world (young_test.go) marks a full collection in steps between its
  mutations, in both modes, with and without cell and sealed prefixes, and excuses only the cells
  marked that cycle (floating garbage) from dying in it.

## 5. The runtimes

- **JS** (incremental.go, `WithIncrementalMarking`, `warp -incremental`). The pressure that asks for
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
  `mem.Mark` calls of the root walk go through `Tracer.Mark`.
- **JS tests.** `TestIncrementalMarking` (a program rewiring a graph, a generator, closures, a Map
  and a WeakMap, in 512-byte steps every 8 KB, against a one-pause collector's result).
  `ZZ_INC=1` runs a package's tests with incremental marking; `ZZ_INC=verify` marks in 4 KB steps
  every 16 KB from any heap size, checks every final pause (`verifyMarking`: a fresh mark from the
  roots must find only marked or pinned cells) and poisons what the sweep frees. The runtime
  package, test262 and the node tests take both.
- **Python.** Steps from `autoGC`. The collector's `mark` and `roots` closures become methods. A
  minor collection by counts (`collectYoung`) may run between steps: its frees clear marks. The
  counted-value exemption (docs/82 §4) stays sound: a counted object stored into a marked cell
  without the barrier ends unmarked, and the cycle collector finds the outside reference in its
  count (`garbageOf`) and marks it. The unit pass is decided at the start. `forgetDead` and
  `MakeOld` act while marking as in generational mode.

## 6. Pacing

A step takes markStepNs (0.5 ms) of scanning at the measured marking speed, after each
markStepAlloc (256 KB) allocated. Marking starts early enough to finish in half the room before
the full trigger: at the trigger less twice the allocation its steps take, at least a quarter of
the way from the live heap to the trigger. When the stack empties the final pause runs at once.
When the trigger arrives first, the final pause finishes the mark.

Stage 3 starts halfway from the live heap to the trigger (`paceMarking`), and a heap under
markMinLive (4 MB) live is collected in one pause; stage 5 replaces both with the rule above.

## 7. Stages

1. **Tracer mark at push**, for the stop-the-world collections first: same marks, a smaller work
   stack. Gate: the shared tracer's tests, both runtimes' suites, Next.js and Django A/Bs (neutral).
2. **mem marking mode**: BeginMarking, FlagOld at mark, Free while marking, the sweep's cleanup,
   pacing by step time. Gate: mem tests, oracle on.
3. **JS steps and final pause**, behind an option. A stress leg: a one-cell budget, a step at
   every safe point, sweep poison, and the verifier (docs/82 §5) at each final pause: every cell a
   fresh mark reaches must be marked. Done for the default mode; generational mode's full
   collections need their own start (no minor collection runs while marking, so the young memory
   grows through the mark) and come after Python's.
4. **Python steps and final pause**, with the same leg.
5. Pacing, Next.js and Django pauses and throughput on both arches; the default.
6. A lazy sweep.
