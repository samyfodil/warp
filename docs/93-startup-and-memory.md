# 93. Startup and short-lived processes: a mapped heap image, persisted feedback and code, and RSS (design)

Proposed 2026-12-26. Nothing here is built yet. §7 lists the decisions this doc needs. Part (a)
reverses docs/00 §7 ("No snapshot / cold-start") for one narrow case, and needs a decision before
anything else.

V8 and JSC pay a full warm-up in every process. They can map a startup snapshot and read cached
bytecode, but every process starts with empty feedback and no optimized code. A CLI tool, a test
run, a serverless function or a build step therefore spends its life in the interpreter and
baseline tiers. warp has two structural advantages here:

- Its heap is one contiguous arena addressed by 32-bit offsets (internal/mem/mem.go:39).
- Its machine code reaches kernels through a header word or patched rel32 lists, not absolute
  addresses (docs/63 §4; internal/codegen/amd64/baseline.go:103-125). It already links every
  function ahead of time (`-tier aot`, docs/67).

This doc measures where warp's startup time and memory go today (§1), then plans three parts:

- (a) a mapped arena image;
- (b) persisted feedback and tier-2 code;
- (c) the RSS fixes.

## 1. Where startup and memory go today

Measured on .13 at b01ad4c4a. Each hello world is `perf stat -r 21` on cores 4-7 under `flock
~/heavy.lock`. Wall times are COMMON's medians of 21.

### 1.1 Totals

| | wall ms | CPU ms (all threads) | user instructions | page faults | max RSS MB |
| --- | --- | --- | --- | --- | --- |
| node 23 | 17.9 | 13.0 | 79M | 2,341 | 44.8 |
| Bun | 5.4 | — | — | 529 | 20.0 |
| CPython 3.12 | 11.0 | 6.3 | 37M | 891 | 10.1 |
| warp js | 13.5 | 10.8 | 54M | 2,527 | 48.8 |
| warp node | 33.5 | 35.2 | 252M | 4,977 | 70.6 |
| warp node, `GOGC=400` | | 28.8 | 168M | 5,747 | 74.1 |
| warp node, `GOMAXPROCS=1` | | 31.4 | 229M | 5,713 | 71.3 |
| warp py | 33.3 | 39.6 | 330M | 5,457 | 66.1 |

Three things stand out:

- **warp node runs 3.2× node's instructions.** `GOGC=400` removes 84M of the 252M, a third. That is
  the Go collector, which runs 4 cycles before the first line prints (gctrace: 3 → 4 → 5 → 8 → 10
  MB heap, live 8 MB at 22 ms).
- **Go's package inits take 6.3-8.5 ms before `main`** (`GODEBUG=inittrace=1`: 219 inits, 4.4 MB
  allocated). The largest is `internal/py/runtime`'s, at 2.7-3.3 ms and 2.2 MB, in a process that
  runs no Python. Bun's whole run is 5.4 ms.
- **The node bootstrap is the rest.** `warp js` is 13.5 ms. The node layer (`runNode` →
  `NewEventLoop` → `realm.require` → `compileAndRun` of each internal module's Go loader,
  nodejs/internal/builtin/realm.go:866-899) adds 20 ms. It allocates 10 MB of Go memory, led by
  host-object bookkeeping (`hostFrameUnit` 2.4 MB, `js.Runtime.pinned` 2.0 MB, `SetHostRoot` 0.6
  MB, `newHostID` 0.5 MB).

### 1.2 Where the time goes

The three warp entries run the same binary, so their package inits are the same, and the
differences between them split the time. Call-graph profiles of a 35 ms process are of little help
here: the node bootstrap's stacks run deeper than perf's 127-frame limit, so their roots are lost.

| warp node hello world | CPU ms | user instructions | How it is measured |
| --- | --- | --- | --- |
| Go package inits (219 packages) | 6.3-8.5 (wall) | | `GODEBUG=inittrace=1`; `internal/py/runtime` alone 2.7-3.3 |
| JS realm, compile and run of the script, exit | 2-4 | | `warp js` (10.8 ms) less the inits |
| the Go collector during the node bootstrap | 6.4 | 84M | warp node less warp node with `GOGC=400` |
| the node bootstrap itself | 18 | 114M | warp node less warp js, less the collector |
| **total** | **35.2** | **252M** | `perf stat -r 21` |

The collector's 6.4 ms of CPU run mostly on other cores: `GOGC=400` saves 1.9 ms of wall time.
`warp py` has the same shape. `(*Runtime).startUp` (internal/py/runtime) takes at least 46% of
its samples, and compiling the startup modules (`compileUnit`) at least 10%.

The node bootstrap (`runNode` → `NewEventLoop` → `realm.require`, then `compileAndRun` of each
internal module's Go loader, nodejs/internal/builtin/realm.go:866-899) is half of the CPU. It is
Go code that makes host functions, bindings and module objects. It allocates the 10 MB of Go memory
that keeps the collector busy (§1.1).

Page faults, by the code that took them (cumulative): package init 33%, the node bootstrap
(`runNode`) 28%, `mallocgc` 28%, and the Go collector's span bookkeeping (`spanSet.push`) 13%.

### 1.3 Where the memory goes

`/proc/PID/smaps` at the peak:

| MB | hello (warp node) | richards 300 | richards 300, `-largepages=false` | node, richards 300 |
| --- | --- | --- | --- | --- |
| binary text (r-x) | 26.2 file | 47.9 file + 47.9 anon copy | 25.7 | node binary, all segments: 41.8 |
| binary rodata (r--) | 17.6 | 18.3 | 17.1 | |
| binary data (rw-) | 2.0 | 2.0 | 2.0 | |
| Go heap (`[anon: Go:`) | 14.2 | 14.9 | 14.2 | |
| arena and other anon | 12.3 | 9.9 (excluding the copy) | 12.7 | 9.6 (V8 heap, malloc) |
| libc and the rest | 1.8 | 1.9 | 1.9 | 4.3 |
| **total** | **74** | **143** | **74** | **56** |

- **The benchmarks' 140-150 MB is mostly `-largepages`.** It is on by default and moves the text to
  huge pages after 2 s. The copy reads the whole 48 MB of text through `/proc/self/mem`
  (cmd/warp/hugetext_linux.go:58-80), which faults every file page into the process while the
  anonymous copy fills. For a moment the process holds the text twice. With `-largepages=false`,
  richards peaks at 74-75 MB, the same as a hello world. calls 30M reaches 99 MB, the arena's young
  generation growing to 36 MB.
- **A hello world's arena costs 12.3 MB for 2.5 MB used.** `process.memoryUsage().heapUsed` is 2.5
  MB, but the reservation asks for huge pages (internal/mem/hugepage_linux.go), so every first touch
  commits 2 MiB.
- **node is 56 MB on richards, and 42 MB of that is its own binary.** warp's binary costs 46 MB
  (text and rodata). The gap to node is the Go heap (14 MB) and the arena's huge pages, not code.

## 2. (a) An arena image mapped at start

### 2.1 What is already there

Most of a snapshot already exists:

- The arena is one reservation addressed by u32 offsets (internal/mem/mem.go:39, reserve at
  :396-416). Growth is a reslice that never moves (mem.go:1700-1718).
- After the builtins are installed, `tenureBuiltins` collects once and `mem.Tenure` seals the
  prefix `[heapBase, heapNext)` as immortal (internal/js/runtime/gc.go:466-486;
  internal/mem/mem.go:1592-1603). The sealed prefix is never swept or traced again, so it is what an
  image would hold.
- Machine code reaches the kernels through `HdrJitCore`, loaded relative to the arena base
  (internal/mem/header.go:101-104), so the code holds no absolute address there.

### 2.2 What an image must fix up

Absolute addresses in the arena:

| Word | Where | At map time |
| --- | --- | --- |
| `HdrJitCore` (kernel table) | header.go:101-104 | rewrite with this process's table |
| `HdrGPreempt` (the g's stackguard) | header.go:93-97 | rewrite, as RunAt does today |
| `HdrGoCallee`, `HdrGoCall` | header.go:251-256 | rewrite |
| FnTab call and site entries (code addresses) | internal/vm/native.go:191-196 | relink, or point at the lazy link stub |

Go-side state the arena refers to by index:

| State | Where | Problem |
| --- | --- | --- |
| host functions | `vm.hostFuncs[id]` (internal/js/runtime/func.go:137-150): arena function objects hold an id | each is a Go closure, often over a per-process Go object (a realm, an event loop); it cannot be serialized |
| host roots, pinned values | `SetHostRoot`, `js.Runtime.pinned` | Go slices indexed from the arena |
| module tables | `vm.moduleByPath`, `vm.hostSlot` (vm.go:1165) | Go maps |
| lazy getters | `vm.lazyFuncs` (lazydata.go) | Go closures |
| Python | the modules map and interned tracer state (internal/py/runtime/vm.go:703-735) | Go maps |

V8 has the same split: a snapshot's references to C++ functions go through an external reference
table, rebuilt by index at startup. V8's are plain function addresses. warp's are closures, so the
image needs **replay**. Every installer runs as today, but in a mode where it registers its Go
functions in the same order and writes nothing to the arena. Their ids then match the image's. The
image stores a hash of the registration sequence, and a mismatch means the image is not used.

### 2.3 Mapping

The image is `[0, tenureBase)` with the fix-up list, written next to the unit cache
(internal/unitcache/dir.go:316-385, keyed by the same `BuildID`). It is mapped `MAP_PRIVATE |
MAP_FIXED` over the start of the reservation. Pages are copy-on-write and shared in the page cache
across processes, and a page is copied only when written. Tenured cells take writes only through
`Barrier` (mem.go:1596-1600), so most pages stay shared. The side bitmaps (mem.go:437-445) start
empty, as they do after `Tenure`.

### 2.4 What it buys

The image removes the arena half of the node bootstrap: the objects it builds. It does not remove
the Go package inits (6.3-8.5 ms), the Go half of the bootstrap (replay still runs every installer
to make its closures), or the first-run link. Its ceiling is the bootstrap's 18 ms (§1.2), less
what replay keeps; the bootstrap is mostly Go code making host functions, so replay keeps a large
part. A replay mode that skips the arena writes, measured alone, gives the image's floor before
anyone builds the image. Steps 3-4 of §5 take about 9 ms of CPU (5 ms of wall) for far less work,
and step 6 measures how much of the bootstrap need not run at all.

## 3. (b) Feedback and optimized code that outlive the process

### 3.1 What exists

- The disk unit cache stores **bytecode only**: `warpfile.EncodeCode`
  (internal/unitcache/unitcache.go:56-70). It is keyed by build fingerprint, language, name, source
  and options, HMAC-sealed per user, and kept under `~/.cache/warp/units/<BuildID>`
  (dir.go:316-385). Node uses it by default (cmd/warp/main.go:261-263), and so does Python
  (cmd/warp/pycli.go:660).
- `.wjs`/`.wpy` and archives carry bytecode, never machine code (docs/09:11-17; docs/61).
- Baseline linking happens at a unit's first run, every function at once under `-tier aot`
  (internal/js/runtime/native_driver.go:28-72). It is linear and cheap, so docs/09 decided not to
  store linked code.

V8's code cache and JSC's bytecode cache (Bun's `--bytecode`) stop at bytecode. Both engines start
every process with empty feedback. The precedent for more is outside JavaScript:

- OpenJDK's Leyden AOT cache stores loaded and linked classes (JEP 483) and method profiles (JEP
  515), and is moving to stored compiled code.
- Android's ART compiles from profiles collected on earlier runs.

### 3.2 Persisted feedback

At exit (and every N seconds for a server), a unit whose functions got warm writes a **profile
record** next to its cached bytecode, under the same key:

- per function: its hotness count, and whether tier 2 compiled it, declined it or reverted it;
- per property site: the docs/91 entry in **symbolic** form. Shapes are per-process arena refs, so
  a shape is written as its root (a realm intrinsic's name, or a constructor named by unit and
  function index) plus its transition path (key names and attributes). A holder is written as a
  path from a root. A handler is position-independent already (kind, displacement);
- per call site: the callee as (unit, function index);
- per kind site: the operand masks.

At load, functions the profile calls hot are **queued for tier 2 at once** (the background
goroutine, tier2_native.go:230), with the persisted feedback in place of recorded feedback. The
symbolic shapes are made by taking their transitions from the root, which is cheap and idempotent.
The first calls run baseline code until the install, as now. Every speculation is still a guard, so
a stale profile costs deopts, never wrong results. Profiles merge across runs with decay, so a
changed workload moves them.

### 3.3 Persisted tier-2 code

One step further, the tier-2 code itself is stored. Its machine code embeds per-run values, each of
which needs a relocation entry:

| Embedded value | Relocated by |
| --- | --- |
| kernel rel32 targets | the `KernelRef{At, K}` list the linker already keeps (internal/codegen/amd64/baseline.go:103-125) |
| shape refs as immediates | the symbolic shape (§3.2), made at load |
| site-table and call-site-table addresses | the per-run tables (internal/baseline/link.go:327-336, :729-733) |
| constant-pool, function and holder refs | unit-relative indices |

A stored body is installed at the unit's load in place of the baseline code. The process then starts
in optimized code: no warm-up, and no background compile competing with the program. This is what
neither V8 nor JSC can do.

Trust: machine code read from disk is a code-injection surface that bytecode is not, because
bytecode passes `bytecode.Verify` (internal/warpfile/warpfile.go:20-44). Stored code is accepted
only from the per-user HMAC-sealed cache (unitcache.go:52-56), never from an archive, a `.wjs`, or
a directory another user can write. With an arena image (a), builtin shapes sit at fixed offsets,
so code compiled against them needs no relocation for those shapes.

## 4. (c) Memory

§1.3 splits RSS into five parts. Each has its own fix:

1. **Huge-page text.** `hugeText` reads the text through `/proc/self/mem`
   (cmd/warp/hugetext_linux.go:58-80). Every page of the file mapping is faulted into the process
   while the anonymous copy fills, so for a moment the process holds the text twice. That is
   richards' 143 MB peak against 74 MB with `-largepages=false`. The fix:
   - read the copy from the executable with `pread` (`os.Executable`, then `ReadAt`), so the file
     pages stay in the page cache and never enter the process;
   - then copy only the 2 MiB pages that are hot: the first move keeps the whole range, and a
     second step (later, on `-perf-map` data) orders the jitcore kernels and the runtime's hot Go
     functions into the head of the text.
   Peak RSS drops by about 48 MB. The steady cost stays at the anonymous text minus the touched file
   pages, about +22 MB. The flag's help text says 26 MiB, which is the steady part only.
2. **Arena huge pages.** The whole reservation asks for huge pages (internal/mem/hugepage_linux.go,
   `adviseHuge`). With `defrag` at `madvise` (.13), the first touch of a 2 MiB range commits all of
   it, so 2.5 MB of used arena costs 12.3 MB. The fix: advise huge pages only past the first 16 MiB
   of heap, or only once the heap has grown past it. A server still gets its TLB win; a hello world
   gets its 2.5 MB.
3. **The Go heap**: 12-14 MB resident. About 10 MB is allocated during a node hello world, ~8 MB of
   it live at the end of startup (gctrace). Most of it is host-object bookkeeping:
   - `hostFrameUnit` 2.4 MB, `js.Runtime.pinned` 2.0 MB, `SetHostRoot` 0.6 MB, `newHostID` 0.5 MB;
   - the Python runtime's package init, 2.2 MB, in a process that never runs Python.
   The fixes are a lazy Python init, and host frames and pins in arrays sized to the bootstrap
   instead of grown by doubling.
4. **rodata**: 17-18 MB of the binary's 54 MB read-only segment. The page-fault profile (§1.2)
   says who touches it.
5. **Text**: 26 MB of 49 MB is touched by a hello world. node's binary is 42 MB resident on richards
   too, so this part is not where the gap is.

warp does not try to match CPython's 10-17 MB. A JIT engine with a Go runtime starts with more than
an interpreter. The target is node's 45-55 MB on the benchmarks and Bun's 20 MB as the stretch.

## 5. Plan

Cheap steps first. Each is measured by `perf stat -r 21` of the hello worlds and max RSS of the
suite's runs, on .13 under the heavy lock.

| Step | What | Expected |
| --- | --- | --- |
| 1 | `hugeText` copies from the executable with `pread`, not `/proc/self/mem` (§4 item 1) | suite peak RSS 140-150 → 95-100 MB; steady +22 MB stays |
| 2 | Arena huge pages only past the first 16 MiB of heap (§4 item 2) | hello world RSS −8 MB |
| 3 | No Go collection during the bootstrap: `debug.SetGCPercent(-1)` with a memory limit, restored when the first user instruction runs | −84M instructions (a third), −6.4 ms CPU but only about −2 ms wall, since the collector runs on other cores (`GOGC=400`: 35.2 → 28.8 ms CPU, 32.2 → 30.3 ms wall); +3.5 MB RSS |
| 4 | Lazy registration of the Python runtime's modules in a process that runs no Python | −2.7 to −3.3 ms, −2.2 MB Go heap |
| 5 | Host frames, pins and host ids sized for the bootstrap, not grown by doubling | part of the 10 MB of bootstrap allocation; fewer collections |
| 6 | A census of what the bootstrap builds that a hello world never uses: internal modules required, host functions made against host functions called. What is unused becomes lazy | the bootstrap's 18 ms is the gap to node's 17.9 ms; this measures how much of it is avoidable |
| 7 | Profile records in the unit cache; tier-2 compiles queued at load (§3.2) | the second run of a short program reaches tier-2 code without warm-up: measured as time to steady state of the suite with a warm cache |
| 8 | Stored tier-2 code (§3.3), after tier 2 is the default | the second run starts in tier-2 code |
| 9 | The arena image (§2), if decided: first a replay mode that skips the arena writes, timed alone (§2.4) | at most the bootstrap's 18 ms less replay; estimated −5 to −10 ms on warp node, about −1 ms on warp js |

Steps 1-5 take warp node's hello world from 33.5 ms and 70 MB to about 28 ms wall, 25 ms CPU and
64 MB; node is at 17.9 ms and 45 MB. The suite's peak RSS falls to 95-100 MB. What remains is the
bootstrap's 18 ms of CPU, which only step 6 (doing less) or step 9 (an image) reduces. Steps 7-8 are
where warp can beat V8 and JSC rather than match them. A short process that runs the same code on
every invocation (a CLI, a test runner, a serverless handler) starts with the feedback and the
code its previous runs earned.


### 5.1 Measured after steps 1-4 and 7 (branch perf-startup)

.13, under `flock ~/heavy.lock`, 25 alternating rounds of base 84c759e36 against head 01466ec65,
each a hello world pinned to cores 4-7; medians, and the median of the per-round paired wall delta.
The box was loaded (load average 7-12), so wall times are noisy; CPU and instructions are not.

| | wall ms | paired wall delta | CPU ms | user instructions | max RSS MB |
| --- | --- | --- | --- | --- | --- |
| warp node, base → head | 39.1 → 36.3 | −2.2 (18/25 rounds faster) | 33.2 → 26.9 | 217M → 143M | 65.0 → 56.0 |
| warp py, base → head | 42.6 → 42.7 | −1.5 (14/25) | 38.4 → 30.8 | 283M → 194M | 63.7 → 58.8 |
| warp js, base → head | | | | | 48.5 → 40.8 |

Benchmark peak RSS (median of 3): node richards 300 139 → 88 MB, node calls 3M 98 → 77 MB, py
richards 100 144 → 96 MB. The text is read with `pread` and moved one 2 MiB page at a time (each
`mremap`ed over its file pages once filled), so the peak holds one page twice instead of the whole
copy beside the touched file text; `pread` alone gave 141 → 118 MB.

- Step 1: the peaks above. Checked on linux/amd64 (.13), linux/arm64 (colima on the M4) and macOS
  (no huge pages there; unchanged).
- Step 2 (arena huge pages past 16 MiB of heap): part of the hello world's −9 MB.
- Step 3: the collector is paused until node's `markBootstrapComplete` or the end of Python's
  start-up, with a 64 MiB limit as the backstop. Restoring GOGC as it was collected at once (its goal
  comes from the heap marked before the bootstrap), so the first goal counts the heap in use as
  live. Only the collection during package init, before `main`, is left.
- Step 4: the 119 init functions of `internal/py/runtime` run at the first `New`.
- Step 5: not done. With the collector paused, growth by doubling no longer starts collections; it
  costs the dead halves' RSS only.

### 5.2 The two numbers for decision 1

- **What is left of the bootstrap: about 12.5 ms of CPU** (warp node less warp js, 60-run profiles
  of each at head, 18.7K samples at 25 kHz). By where the samples land: kernel (faults, mmap) 2.2K,
  Go allocation and maps 2.8K, other Go runtime 1.4K, JS engine object work 3.6K, arena (mem, heap)
  2.4K, compile/link/unit cache 2.0K, the `js` API's pins 1.7K, JSON decoding of embedded tables
  1.3K (node's option table is a 54 KB JSON decoded at every start), nodejs installers 0.6K.
- **What a replay would keep: about 7-8 ms of it** (estimated from that split, not built). Replay
  runs every installer for its Go closures but writes nothing to the arena: it keeps the Go
  allocation, runtime, JSON, installer and kernel samples and about half of the pins (9.2K samples,
  7.3 ms). The image would remove the rest, about 5-6 ms of CPU, under half the bootstrap.

So an image buys at most ~5-6 ms of CPU for the coupling decision 1 describes. Cheaper at that
remainder: the JSON tables as generated Go tables (~1.5 ms), and step 6. warp already loads fewer
internal modules than node (41 against 66, 23 bindings against 33, `process.moduleLoadList` of
`-e 0`), so step 6's work is in what each module builds, not in which modules load.

### 5.3 Persisted feedback (step 7, first part)

A unit from the unit cache keeps a profile record beside it (`unitcache.SaveProfile` under
`ProfileKey` of its key, sealed as units are): one byte per function, whether tier 2 took it hot or
declined or reverted it, with an age. At the next load a hot function's counter starts at the tick,
a declined one's never ticks; a record no run confirms for three runs is dropped. Records are
written at `VM.Close`, only with a second tier. Not persisted yet: §3.2's site feedback and symbolic
shapes, which wait on docs/91's entry format, so a hot function still records before it compiles.

## 6. Risks

| Risk | Guard |
| --- | --- |
| An image that does not match the Go side (a registration added in a new build) | the image is keyed by `BuildID` (dir.go:344-385) and carries a hash of the replayed registration sequence; any mismatch builds from scratch |
| An image read from a writable directory is a heap-corruption vector | images only in the per-user cache, HMAC-sealed as units are (unitcache.go:52-56); never in archives |
| Persisted code is a code-injection surface | the same sealing; persisted code off for `hostos` hosts that grant no cache directory; never shipped in `.warp` archives |
| A stale profile makes the first seconds slower (deopts) | every speculation is a guard; per-guard counters (docs/92 §4.8); a profile whose functions deopt is dropped |
| `pread` text copy reads 48 MB of page cache at 2 s | as today; only the peak RSS changes |
| Arena huge pages off for small heaps cost servers TLB misses early | advise once the heap passes 16 MiB, so a server's steady state is unchanged; Next A/B |

## 7. Decisions

1. **Reverse docs/00 §7 for an arena image?** The principle was written to keep the runtime and
   serialization uncoupled, and the image couples them: every installer needs a replay mode
   (§2.2). Recommended: **not yet.** Do §5 steps 1-6 first; they are cheap and reversible. Then
   decide with two numbers in hand: what is left of the bootstrap's 18 ms after step 6, and what
   a replay that skips the arena writes costs (§2.4).
2. **Persist feedback in the unit cache** (§3.2). Recommended: yes. It is data, not code; every use
   is guarded; and it is the part neither V8 nor JSC has.
3. **Persist tier-2 machine code** (§3.3). Recommended: yes, but only once tier 2 is the default
   (docs/92) and only from the per-user sealed cache. It is the step that makes a short process
   start in optimized code, and it adds a code-loading trust boundary that bytecode does not have.
4. **`-largepages`: keep the default, change the copy.** Recommended: read the copy from the file
   (§4 item 1), and keep it on by default for long-running processes. The alternative, off by
   default, gives up the measured iTLB win on servers (hugetext_linux.go:36-38).
5. **Startup GC policy**: no Go collection until the bootstrap ends (`debug.SetGCPercent(-1)` with
   a memory limit as the backstop), then the normal percent. Recommended: yes. It is a third of
   startup's instructions (§1.1) and 6.4 ms of CPU, though only 2 ms of wall time, for 3.5 MB of
   peak RSS. A machine running many short processes at once gets the CPU back.
