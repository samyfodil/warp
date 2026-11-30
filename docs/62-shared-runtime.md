# 62. internal/js/runtime, internal/py/runtime and the shared internal/vm (design)

Both languages run machine code made by the same lowering, visa passes and backends (docs/60), but
each drives that code with its own copy of the machinery around it: when a function compiles, how a
call, a service exit, a loop yield or an interrupt is performed, how a frame moves from the
interpreter onto machine code and back, and how the collector sees a frame parked in machine code.
The JS copy lives in `internal/vm` and is the full one; the Python copy, `internal/py/runtime/native.go`,
is a smaller second implementation of the same jobs. This note gives each language its runtime,
`internal/js/runtime` and `internal/py/runtime`, and puts what both need in `internal/vm`, the one
driver both use, so Python gets everything JS's driver has and nothing is written twice.

docs/56 section 2 kept the driver in `internal/vm` "until the Python runtime needs the same thing".
Python needed it at docs/60 increment 1, and a copy was written instead of the extraction. This note
is that extraction.

## 1. Where things stand

| Job | JS (`internal/vm`) | Python (`internal/py/runtime`) |
| --- | --- | --- |
| When to compile | One budget per function spent by calls (1/TierCalls each) and back edges (loop length), docs/54's ski-rental rule (`tierup.go`) | Two counters: compile at call `HotCalls` (2), enter a loop at back edge `HotLoops` (1000), retried every 1024 (`native.go` `enter`, `backEdge`) |
| Compiling | On the VM goroutine or a background worker (`jit.go`, docs/54) | On the running goroutine only |
| Machine code | Process-wide code cache keyed by prog identity (`codecache.go`, docs/53) | `load.Compile` per runtime, no cache |
| Calls between compiled functions | Direct, in machine code: a native fn table in the arena (`HdrFnTable`) and the call and return stubs | Every call exits to Go (`native.go` `call`), which pushes the callee's frame and enters it again |
| Which function is running | `HdrCurrent` in the arena, kept by the stubs | Go-side `activeFrame.native/nprog` |
| A parked frame for the collector | The arena exit stack (`exit_stack.go`) and `gc_lowered.go`'s walk through the exit's map | Go-side `activeFrame.nsite`, `collectable` and `markNative` |
| Frame size limits | `nativeFrameFits`: half the stack, an eighth past 64 KB, unmapped frames bounded | `fit` only |
| Entry zeroing | `UninitReads` on the entry and in the call stub | `UninitReads` in `call` |
| Loop entry (OSR) | `osr.go`: combined prog, contract with repr conversion, refusal reasons and counters | `backEdge`: combined prog, value-repr entries only |
| Leaving machine code for the interpreter | Driver-local catch (`lowered_try.go`): the rest of the activation on the bytecode tier | `handOff` when a debugger sets `f_trace` |
| Loop yield, interrupt | `driveNativeExits` | `run` |

The same `load.RunAt` loop, the same exit decoding (`IsYieldExit`, `IsInterruptExit`, `IsCallExit`,
`ServiceAt`, `CallAt`), the same call-record sentinel and the same exit-map walk are written twice.
What Python lacks is the expensive part: direct calls, the cache, background compile and the
budget. Python functions already use the shared function cell (`value.FuncTargetOff`, kind
`FuncKindJS`), which is what the direct-call stub reads.

## 2. Goals

- One driver: compile policy, the code cache, background compile, the native fn table and direct
  calls, the exit loop, loop entry, the exit stack and the collector's walk of parked frames, frame
  limits and entry zeroing exist once and serve both languages.
- Python runs on all of it: a call from compiled Python to compiled Python stays in machine code.
- What stays per language is what docs/56 says is per language: the object model, the service
  handlers, the slow call path, the frame's metadata slots, the interpreter it hands frames to.
- `internal/js/runtime` and `internal/py/runtime` hold only their language; `internal/vm` holds only
  what both use, and imports neither.
- A change to the shared stack is tested by a suite that runs both languages, not only by the JS
  gate.

Not goals: calls between languages (docs/56 decision 6), a shared interpreter loop (docs/56 keeps it
per language on purpose).

## 3. Design

### 3.1 The package

`internal/vm`, imported by both runtimes and importing neither. It owns:

- per-function state indexed by flat function id: the budget, the prog, the compiled code and its
  cache reference, the fn table entry, the refusal cache with reasons;
- the code cache (moved from `codecache.go` unchanged) and the background compile queue (`jit.go`);
- the native fn table cell and its growth (`installNativeTable`, `fillNativeTabEntry`);
- the exit loop (`driveNative`, `driveNativeExits`' language-neutral part): `RunAt`, `HdrCurrent`,
  yield and interrupt exits, return delivery through the call record, re-deriving the running
  function after a direct transfer;
- the exit stack and the precise walk of parked frames (`exit_stack.go`, `gc_lowered.go`): the
  walk reads the exit map and hands each ref and pair to the language's marker;
- frame limits (`nativeFrameFits`), entry zeroing, loop entry: building the combined prog, checking
  the contract, converting reprs, the refusal counters;
- stats and the `jit:` trace.

### 3.2 What a language supplies

```go
type Lang interface {
	Lowering(fid int) Lowerer                  // the unit's lazy lowering of fid
	Service(d *Driver, frame mem.Ref, fid int, svc visa.Service, a, b value.Value) (value.Value, error)
	Call(d *Driver, frame mem.Ref, fid int, site CallSite) (value.Value, error) // the slow path
	Callee(fn value.Value, argc int, flags CallFlags) (fid int, ok bool)       // may it enter natively
	BindFrame(callee mem.Ref, fid int, fn, this value.Value)                   // metadata slots
	Eligible(fid int) bool                     // tracing, unbound globals, a unit's module body
	Resume(frame mem.Ref, fid, pc int, err error) (value.Value, error)        // hand a frame to the interpreter
	Mark(v value.Value)
}
```

The names are a sketch; increment 1 settles them against both callers. JS's construct, map/reduce
fuse, call spread, handler records and module switching stay in JS's `Call`, `Service` and
`Resume`; Python's tracing hand-off and globals binding stay in Python's.

### 3.3 Direct calls for Python

The call stub guards kind function, `TagFuncCell`, the function kind and the table, then binds the
JS `this` and the JS metadata slots. Python needs the same guards and its own binding: exact
positional arity, not a generator or coroutine, the globals, builtins and closure the interpreter's
`pushFrame` writes. The stub takes the binding as a per-language variant chosen at emit time
(amd64 and arm64), and a Python function that cannot enter directly gets no table entry, which is
the stub's existing fallback to a call exit. The function kind `FuncKindJS` is the kind of any
bytecode function and is renamed `FuncKindCode`.

### 3.4 Threads

JS runs one thread per VM; Python runs many over one arena under the GIL. A thread looping in
machine code must give the GIL to a waiting one, as CPython's forced switching does (a thread
spinning on a flag another thread sets would otherwise never see it), and machine code reaches Go
only at an exit, so a switch happens with native frames parked. Each thread already has its own
arena stack, which `mem.SwitchStack` swaps with the stack pointer and `HdrStackLimit`. `HdrCurrent`
and the exit stack's top join that per-thread state and swap with it: a waiting thread's parked
frames are in its own exit stack, and the collector walks every thread's.

Every exit a switch can happen at has a map. Today the loop yield's exit has none (docs/55: JS
collects nothing while it is parked), and Python switches there, so while one thread is parked at a
yield no thread collects; two threads looping natively never collect at all. The lowering gives
the yield exit a map from the liveness at its back edge, as a call exit has.

### 3.5 Compile policy

One policy for both: the budget of `tierup.go`. Python's counters become the budget's weights, so
the eager leg (`-X tier=eager`) remains "every call and every back edge trips". Python's default
thresholds change from 2 calls and 1000 back edges to the budget's; increment 2 measures both
settings on the Python benchmarks before picking Python's weights.

## 4. Increments

0. **The Python gate gets its default-tier leg.** `scripts/pycorpus/gate.sh` runs a third leg,
   `-X tier=native`: compiled at the real thresholds, mid-run, which neither the bytecode nor the
   eager leg exercises. About 40 minutes on an amd64 server.
1. **The JS runtime moves.** `internal/vm` → `internal/js/runtime`, package `runtime`, as it is:
   imports in `js`, `cmd/warp`, `cmd/warpbench`, `internal/test262`, the `internal/compile` and
   `internal/warpfile` tests, the gate scripts and the docs. Nothing else changes: `TestZZCodeFP`
   byte-identical, the JS suite passes.
2. **The shared driver.** The pieces of 3.1 move from `internal/js/runtime` into a new
   `internal/vm` behind 3.2, with JS its only user. A move, not a rewrite: `TestZZCodeFP`
   byte-identical, the JS gate and suite pass, no benchmark moves.
3. **Python on the driver.** `native.go`'s driver goes; Python gets the cache, background compile,
   the budget, the exit stack, the frame limits and the shared loop entry and hand-off. Python gate
   with three legs on amd64 and arm64.
4. **Direct calls for Python.** The stub's Python binding (3.3) on amd64 and arm64. Measured on
   call-heavy Python (fib, a method-call loop, the lepy programs) on arm64 (Apple M4) and amd64 (Xeon), before
   and after.
5. **One suite for the shared stack.** The tests of `internal/vm`, `visa`, `compile` and the
   backends run programs of both languages, so a change there (liveness, register allocation) is
   proven without the full JS gate. The full gates stay for merges.

## 5. Risks

- The JS driver's hot path was tuned instruction by instruction (`driveNative`'s inline return
  boxing, the open-coded defer). An interface call there costs; the extraction keeps the hot path
  in the shared package with the language calls only on exits, and increment 1 is held to
  byte-identical code and an unchanged gap map.
- The stubs assume one running frame chain; with `HdrCurrent` per thread (3.4) they see one per
  switch. Increment 2's thread tests run under GC stress, with two threads looping natively and
  allocating.
- The budget changes when Python code compiles. A program that ran native at its second call may
  stay interpreted longer; increment 2 decides with numbers.

## 6. Decisions

1. `internal/js/runtime` and `internal/py/runtime` are the runtimes; the shared driver is
   `internal/vm`.
2. The JS runtime moves first, whole, so the driver is extracted into an empty `internal/vm` and
   Python never depends on anything under `internal/js`.
3. One compile policy, with per-language weights only where a measurement asks for them.

## 7. As built

- **Increment 0.** `scripts/pycorpus/gate.sh` runs bytecode, eager and native legs.
- **Increment 1.** `internal/js/runtime`, package `runtime`; its importers name it `jsruntime`, and inside
  it the shared package is `shared` (every method's receiver there is `vm`).
- **Increment 2.** `internal/vm` holds the code cache (`AcquireCode`), each runtime's `Native` (progs,
  code and cache references by flat function id, the native fn table, the exit registry, the parked
  frame walk and its mark, `FrameFits`), `Budget`, `JIT` (queue, workers, results), `YieldPoint` and
  `SentinelFunc`. JS keeps its policies: the fn table entry's language flags and header words, the
  budget's weights, the JIT's jobs and install, its marker.
- **Increment 3.** Python's native tier runs on all of it: code by flat function index, one combined
  prog per function as JS's OSR installs (swapped only while no activation of it runs), a per-thread
  exit registry the thread switch swaps, the collector's scan and mark from `Native`, the budget
  (HotCalls × HotLoops, a call or back edge spending its share) and `Options.JITCompile`.
- **Increment 5.** `internal/vm`'s tests, and `TestZZProgFP` with `scripts/partialgate.sh`: a change
  whose fingerprints match its base's moves no code in either language's corpus.
- **Beside the plan.** A Python thread gives up the GIL only at a mapped exit; the back edge's stop is
  `OpPollReq`, which both backends emit as their masked loop poll branching to `SvcPySwitch`. Liveness
  answers sorted lists (`visa.LiveSet`), so long functions get exit maps and the shared frame policy
  admits them.

- **Increment 4.** Python functions call each other in machine code through the call stub JS uses:
  Python publishes its functions in the native fn table (`vm.Native.Fill`), and an entry flagged
  `FnTabFlagPy` takes its own guards in the stub in place of the this-binding: exactly the parameter
  count, no preemption or interrupt pending (the loop poll's test, so a thread that only recurses
  still gives up the GIL), and the recursion limit, carried as each frame's `this` payload (the calls
  it still allows; the driver writes it before every resume). A function of the program, whose code
  reads the program's globals inline, is entered only through a function object that captured no
  other globals or builtins (`FnTabFlagPyProgGlobals`). The frames native code entered get their
  Go-side records at the first exit that finds them (`nativeTier.adopt`): each caller is parked at
  its call in the exit registry, as at a call exit, and each such frame returns through the driver
  from then on, its call record made the sentinel, so a record never outlives its activation; an
  exception unwinds them with their traceback lines. Direct calls stop while anything traces. A
  closure is never entered directly (its register holds its function, which the stub does not write;
  no closure lowers yet), and a callee only native code calls now tiers up at its call exits.
- **The lowering's wiring.** Both runtimes call `compile.Lowerer` themselves; JS's `DefaultLowerer`
  hook existed only because a test of `internal/compile` used the JS runtime as an oracle from inside
  the package, and that test is external now.
