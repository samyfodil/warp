# 08 — Safety model

A runtime running untrusted JavaScript or Python must not corrupt host memory, grow past its memory
budget, or run past the deadline its host sets. This document states each guarantee, the mechanism
behind it, and where it currently stops. Other docs link here instead of restating them.

## Trust boundary

- **Untrusted:** guest source, JavaScript or Python, and everything it does.
- **Trusted:** the embedder, the host it grants (`hostos`), host modules (`hostmod`), and compiled files
  (`.wjs`, `.wpy`, archives — [09-serialization.md](09-serialization.md)), which are treated like any
  compiled binary. Decoding one is hardened: every length is checked before use, a malformed file is an
  error, and `bytecode.Verify` checks every instruction's operands (below).

**What `bytecode.Verify` guarantees.** `warpfile.DecodeCode` runs it on every artifact read from bytes,
whatever the route (`.wjs`/`.wpy`, archives, `marshal.loads`, `cachedData`, a unit cache without a
secret). The one exception is a unit the unit cache sealed: its HMAC-SHA256, under a secret only the
cache directory's owner reads, proves this build's compiler wrote it, so it loads through
`warpfile.DecodeCompiled` with no Verify ([09-serialization.md](09-serialization.md), "Compile cache").
It is
driven by a per-opcode operand table (`internal/bytecode/verify.go`) that gives each of the A, B and C
fields of every JS, core and Python op its kind, derived from the interpreters and the liveness model
the native tiers share, and checks, for every instruction of every function:

- each op is defined and belongs to the core set or the artifact's language;
- every register it reads or writes, register ranges included (a call's callee, receiver and
  arguments, a build's items, a fixed method-call frame, the registers a handler, an iterator step or a
  yield writes), lies inside the function's frame; counts that live in the artifact (a template site's
  substitutions, a closure's captured registers, an intrinsic's or builtin fold's arity) are read from it;
- every constant, name (a string constant in JS, a string-pool index in Python), string, function,
  upvalue, template site, environment shape and fixed-table row it names exists;
- every branch and handler target lies inside the function, and no body falls off its end;
- no instruction of a Python function with free variables writes its closure register, which the
  upvalue ops read as the cells tuple the binder put there;
- each function header fits: the body lies on instruction boundaries inside Code, the parameters and
  the arguments, rest, this-box, mapped-parameter, for-of, closure and environment registers lie in the
  frame, and a Python signature matches its parameter counts;
- each constant is an immediate of the artifact's language or an index into one of its pools (a
  string, BigInt, bytes, complex or collection constant, a function), never a heap reference, and an op
  that needs a string constant (`NEWREGEXP`, the `REGEXPLIT` ops) gets one; a Python live constant
  (an object a tree built from node objects gave) indexes the objects that come with the unit, and
  `marshal.loads` and the runtime's loader bound it where they attach them;
- a register an op uses as a box (`GETBOX`, `SETBOX`, a closure's or Python function's captured
  parent local) or as the list, set or dict a Python comprehension or display builds into holds one on
  every path to the op, exception edges included: a forward must-dataflow over the function's blocks
  (`internal/bytecode/verify_kinds.go`) where only the ops that make one (`BOXLOCAL`, `BOXLOCALS`,
  `LOADUPVALBOX`, `CLOSUREUPVALBOX`, `PYBUILDLIST`/`SET`/`DICT`, a `MOV` of one) establish it and
  every other write ends it;
- a function made without captures (`MAKEFUNC`, a Python function constant, a module function) has no
  upvalues, and a Python function's free-variable count equals its upvalue descriptors;
- the Python side tables stay in the frame and the body: `locals()` names, loop, handler, comprehension
  and statement instructions, and the live-register bounds; a function's module (`ModuleOf`, which
  tracebacks index) is one of the artifact's module functions;
- no op that no compiler emits appears: the closure-context ops (`NEWCTX`, `COPYCTX`, `CTXPARENT`,
  `LOADCLOSURECTX`, `GETCTX`, `SETCTX`) and a `MAKECLOSURE` born in a context
  ([72-closure-contexts.md](72-closure-contexts.md)), whose context kind and slot count it does not
  prove; and the top-level JavaScript function, which runs with no closure, takes no upvalues.

The ops whose operand kind the compiler guarantees but Verify does not prove test it where they run,
in the interpreter and in their kernels, and refuse a value of another kind (`ErrUnknownOpcode`) or
leave it: `SETHOME` stamps a home only when it is an object, `DEFINEINDEX`, `FINISHNAMESPACE` and
`REEXPORTSTAR` take only objects, `CLOSUREUPVALBOX` takes only a JavaScript closure and an upvalue
below its array's count (kept in the array cell's header), and a Python `POPHANDLER` with no handler
pushed pops nothing. `NSRAWGET`, `RESTORELEXENV` and `EXITPARAMSCOPE` need nothing: every reader of
the value they take or leave tests its kind. `TestRuntimeChecksKinds`, `TestRuntimeChecksUpvalIndex`
and `TestRuntimeChecksPyPop` run each with a value no compiler gives it, on both tiers.

`TestVerifyAcceptsCompilerOutput` proves it accepts what the compilers produce (the JS and Python
testdata, the node lib, every embedded stdlib module, all of test262); `TestVerifyMutants` runs every
mutant of compiled artifacts it accepts, on the interpreter and as eager native code, and
`TestVerifyRefusesCrafted` holds hand-edited artifacts that ran unsafely before these checks.

**Guest-supplied bytecode.** Two guest APIs turn bytes into bytecode: Python's `marshal.loads`
(`internal/py/runtime/marshal.go`) and node's `vm.Script` with `cachedData`
(`nodejs/internal/builtin/contextify.go`). Both decode through `warpfile.DecodeCode`, so what they run
is what Verify and the run-time kind tests above accept.

## Hard memory cap

Each runtime owns one arena (`internal/mem`): a single `[]byte` with a cap fixed at construction
(`js.WithMemoryLimit`, 256 MiB by default). On Unix the whole cap is reserved as an anonymous mapping up
front, so the arena grows by reslicing a region that never moves and resident memory follows only the
pages written. Elsewhere it grows by copying.

All guest state lives in the arena, addressed by 32-bit offsets: objects, arrays and their elements,
strings, closures and boxes, Python objects, inline caches, frames and the call stack.

Go and machine code allocate from the same **allocation buffer**, `[HdrHeapNext, HdrHeapLimit)` in the
arena header. Go's allocator carves the buffer out of free blocks or the frontier, under the cap.
Templates and kernels bump it inline. When a request does not fit, they hand off to Go, which refills
the buffer, collects, or fails. A request past the cap fails: the call returns an error matching
`js.ErrOutOfMemory`, and the runtime stays usable once its garbage is collectable. An **OOM reserve**
under the cap stays closed until the first failure, so the unwinding run and the embedder's next call
still find room.

Outside the cap, on the Go heap, is the engine's own state: machine code (`internal/execmem`),
compiled regular expressions, per-function Go tables, and the Go objects of the embedding API. It grows
with the amount of code and handles, not with guest data. Moving the remaining guest-sized Go allocations
into the arena is ongoing work. An OS limit (cgroup, container) is defense in depth on top.

## Bounded execution

- **Interrupt and deadline.** The arena header's interrupt word (`mem.HdrInterrupt`) is set atomically,
  from any goroutine, by `Runtime.Interrupt`, a cancelled `RunContext`, or a `WithTimeout` deadline's
  timer. Baseline code reads it at every function entry and every loop back edge. Tier-2 code does too.
  The bytecode tier reads it at its safe points. Native code never reads the clock. The run stops with an
  error matching `ErrInterrupted` or `ErrTimeout`, which no `try`/`catch` or promise handler can
  intercept. Back edges also test the goroutine's preemption word, so Go can stop the goroutine there
  ([55-loop-yield.md](55-loop-yield.md)).
- **Go builtins.** A builtin that loops over input the script sizes (sort, a JSON walk, replace, split,
  generic array methods over a large length) polls the same word. `vm.poll` reads it every 4096 steps,
  `vm.pollBy` charges a stride or chunk at once, and a tight loop reads it once per 1024-step block
  (`vm.pollBlockAt`, first block free). Under a deadline the slow path also reads the clock. A loop
  whose step calls a script function is covered by the callee's own checks.
- **Call depth.** Frames live in the arena's stack region (`js.WithStackLimit`, by default 1/2048 of
  the arena). A push past it throws a catchable `RangeError: Maximum call stack size exceeded`.
  Native-to-native calls do not use the Go stack. Go recursion through re-entry (a builtin calling a
  getter, a proxy trap) is bounded too, because each re-entry pushes an arena frame.
- **Bounded compiling.** Baseline code is linked from templates in time linear in the function's size,
  with no intermediate representation ([71-no-visa.md](71-no-visa.md)). The second tier compiles on a
  background goroutine, only functions up to `tier2MaxOps` instructions. A compile that panics is
  dropped, and a function whose tier-2 code keeps being left goes back to its baseline code for good
  (`tier2MaxReturns`, [74-hot-tier.md](74-hot-tier.md)).

## No host-memory corruption

- **One value model, one arena.** The interpreter, baseline code and tier-2 code share the `{kind,
  payload}` value representation and the arena's cell layouts. There is no second representation to
  get out of sync.
- **Guest code cannot forge an offset.** Refs come only from the allocator. Every guest-controlled index
  (an array element, a typed array or string index, a call target) is checked against the length of its
  cell before use. The call kernel checks a function cell's target against the function table's entry
  count before it jumps through it.
- **Go code is bounds-checked.** Every arena access from Go goes through the slice, so a bad offset in
  Go is a panic, not a stray write.
- **Machine code is not.** Templates and kernels address arena base plus offset directly, relying on
  offsets being valid by construction. Two things back that up:
  - **Tests.** The conformance suites and runtime tests run on the bytecode tier and on machine code.
  - **Fault recovery.** A memory fault in machine code is recovered as a Go panic
    (`debug.SetPanicOnFault`, [59-unwindable-native-frames.md](59-unwindable-native-frames.md)) and
    returned as `js.ErrFault`. The runtime is dead afterwards; the process is not. This catches only an
    access to unmapped memory: a stray write into memory that is mapped is not caught.

## Precise collection

The arena is collected by a precise, non-moving mark-sweep. Python adds exact reference counts on top
([65-python-refcounting.md](65-python-refcounting.md)).

A collection runs only in Go: at a bytecode-tier safe point, at a handoff, or when machine code hands
off an allocation. At each of these points every frame on the arena stack is in the shared slot layout:

- **Baseline frames.** Every slot holds a valid tagged value at every instruction boundary
  ([71-no-visa.md](71-no-visa.md)).
- **Tier-2 frames.** Tier-2 code writes its live registers back to their slots before every kernel call
  that can allocate, throw or re-enter, and before every exit to Go.

So the collector walks frames with no register maps. Refs held by Go (host functions, the embedding
API) are pinned in a side bitmap or held in a handle scope ([70-arena-builtin-abi.md](70-arena-builtin-abi.md)).

## Anchored deopt

Machine code leaves only at a bytecode instruction, with the frame in the shared layout:

- **Handoff.** An instruction a template does not finish is stepped by the bytecode tier in the same
  frame, and the code resumes at the pc the step leaves.
- **Failed tier-2 guard.** The guard writes the live values back and continues in the function's
  baseline code at the same bytecode instruction.

Nothing is reconstructed, so a deopt cannot resume on a stale value.

## What tests each guarantee

- **Arena:** `internal/mem`'s fuzz test, sweep oracle, OOM-reserve and interrupt tests.
- **Machine code against the interpreter:** the conformance corpora and runtime suites on every tier.
- **Collector:** collector-stress tests (`SetGCStress`) over frames in machine code.
- **Compiled files:** `internal/warpfile`'s malformed-file tests for decoding.

Fault recovery (`ErrFault`) has no test yet.
