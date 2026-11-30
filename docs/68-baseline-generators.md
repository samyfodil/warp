# 68. Generators and async functions on baseline code (design)

Status: increments 1 and 2 built (sync generators, async functions and async generators, which share
stepFrame), both arches; approved 2026-11-12. It is docs/67's increment 3 for the functions that
suspend. docs/63 (branch `native-gen`) is the optimizing tier's design for the same functions; this
one keeps its contract and differs where baseline code makes the problem smaller.

## 1. Why

On a Next.js server with the tiering policy on, a fifth of the CPU in the steady state is the
interpreter running async functions (`advanceAsync` → `stepFrame` → `dispatchSteps`, 24% of the
samples on the M4 at 70 requests a second). The baseline tier refuses them, as the optimizing tier
does, so every request's async handlers, `await` continuations and generator-driven iteration run
interpreted. In the Next corpus they are 196 functions and 22,359 instructions: few functions, the
hottest code.

## 2. What already holds

- **A suspended generator lives in a heap frame** (`value.GenFrameOff`), allocated with a stack
  frame's layout: the window in the interpreter's register form, the metadata (this, the function,
  new.target), a call record. The interpreter runs it **in place**: `stepFrame` calls
  `dispatch(frame, target, pc, 0)` on the heap cell and the yield or await returns from it with
  `vm.suspendKind` set. The collector (`markGen`), frame objects and `throw`/`return` injection read
  that frame.
- **Baseline code is in the interpreter's register form at every instruction boundary**: every
  register in its slot, every temporary dead. That is what lets the driver hand one instruction to
  the interpreter and resume the code at the next one (`SvcBaselineOp`, `resumeAt(idx, ip)` through
  `Linked.Offsets`).

So a baseline generator needs no resume entries, no suspension maps and no copies: its frame at a
yield is already the canonical parked state, and any instruction is a resume point.

## 3. Design

### 3.1 Run the heap frame in place

`stepFrame` (and the async path through it) asks `baselineFn(target)`; when the function has baseline
code it enters that code at `Offsets[pc]` on the heap frame, through the driver's existing entry for a
resumed activation (the one `SvcBaselineOp` uses after a stepped instruction), instead of `dispatch`.
Native code addresses the window through its register (x0 / RDI) wherever the window is; its exits put
their operands at the stack pointer, and the callees it calls push their frames there, as today. A
return reaches the return stub with the zero call record `stepFrame` writes, which exits to Go as a
Go-entered frame does.

The heap frame must hold baseline code's frame: the window, the metadata, then the stencil temporaries
(`Linked.FrameSlots`, about 24 slots past the window on the corpus). A generator of a baseline-owned
function is allocated at that size; its temporaries are dead at every suspension, so the collector's
walk of a parked frame (`markGen`) reads only the window and the metadata, as now.

### 3.2 Suspension is a step

`yield`, `await` and the `yield*` park have no stencil. Today an instruction with no stencil is stepped
by the interpreter unless it leaves the frame (`baseline.Unstepped`: `return`). A suspension does leave
the frame, but only as far as `stepFrame`: the driver steps the instruction, sees `vm.suspendKind` set,
and ends the native activation with the instruction's value, leaving the frame parked with `GenPcOff`
at its continuation, exactly where the interpreter's own yield leaves it. The next resume, from either
tier, starts there.

### 3.3 throw(), return() and handlers

`throw()` injects through `catchThrow` and `return()` through `returnThroughFinally`; both find a
handler and continue at its pc. With baseline code they enter the code at that pc's offset, as a resume
does; without a handler the frame completes as today. A throw caught inside the body already resumes
the frame's baseline code at the handler (docs/67 §6), which serves generators as it is.

### 3.4 What changes

| Piece | Change |
| --- | --- |
| `baselineOwns` | admits generator, async and async-generator functions (not env-mode ones) |
| generator birth | allocates the heap frame at the baseline frame size when the function is baseline-owned |
| `stepFrame` | enters baseline code at `Offsets[pc]` on the heap frame when the function has it (`genRun` → `genRunBaseline` → `driveNativeFrom`, handler floor 0) |
| driver, `SvcBaselineOp` | a step that suspends ends the activation with its value |
| `baseline.Unstepped` | unchanged (`return` only); suspension ops step |
| collector | a running heap frame is a native frame at its exits (the shell prog's maps, as for any baseline frame); a parked one is walked as now |
| tier-up | a generator body is never optimized (docs/63 is that work): `baselineHot` queues no suspendable function, whose optimized prog would cover its entry alone |

Nothing changes in the stencils, the linker or the generated table: the suspending ops already link as
steps of the bytecode tier.

## 4. What stays on the bytecode tier

| Situation | Path |
| --- | --- |
| env-mode generators (direct eval, `with`) | interpreted, as all env-mode functions |
| a generator born before its function linked | interpreted for its whole life: its heap frame has no room for baseline's temporaries (generators born after the link run baseline code) |
| a derived constructor's async work, class field initializers | as today |
| Python generators and coroutines | Python's lowering is its own increment (docs/67 §6) |

## 5. Increments

Each gated as docs/67's: the test262 legs on both architectures with baseline forced (0 diffs against
bytecode), the runtime suite and the baseline-on suite, gcstress, and the Next server measured off and
on on both architectures.

1. **Sync generators.** Birth size, `stepFrame`'s entry, the suspending step, `throw`/`return`
   injection. Tests: a generator's body runs baseline code across yields (a counter of native resumes);
   resumes alternate with interpreted ones (a forced bytecode resume between two `next`s); a
   collection at every yield; `yield*` delegation; `return()` through a `finally`.
2. **Async functions and async generators,** under the microtask queue: `await` parks, `advanceAsync`
   resumes into baseline code. Test: the Next server's async handlers run baseline code (the share of
   `dispatchSteps` in its profile).
3. **Native consumers** (for-of over a baseline generator, `yield*` chains) without a Go transition per
   item: docs/63 §4.5's consumer work, against baseline steps. Measured first: if the Go transition per
   resume is small beside the body, it waits.

## 6. Risks

- **A value live across a suspension that is not in the window.** Baseline stencils keep nothing past an
  instruction, by construction (docs/67 §2); the gcstress leg collects at every yield to prove it.
- **Frame size.** A generator born before its function linked has the bytecode frame size; entering
  baseline code on it would overrun. The entry checks the frame's size (the heap cell's) and leaves that
  generator to the bytecode tier.
- **The return stub on a heap frame.** It reads the frame's call record; `stepFrame` writes the zero
  record, the Go-entered return. A test returns from a generator body both from native and from
  interpreted resumes.
- **Handlers across a suspension.** The handler stack is saved and restored by `stepFrame` around every
  resume (`GenHandlerSPOff`), whichever tier runs the body.

## 7. Relation to docs/63

docs/63 compiles a generator body with the optimizing tier: resume entries per yield, suspension maps,
a step function entered by the direct-call stub, and `GenFnOff` to say which suspensions native code may
resume without checks, because optimized code keeps values in registers and types it speculated. Baseline
code needs none of that: the heap frame is its frame. The two compose: a generator whose function is
optimized later runs docs/63's step; until then, and for the many that never get hot, baseline code runs
its body. docs/63's consumers (§4.5) then apply to either.
