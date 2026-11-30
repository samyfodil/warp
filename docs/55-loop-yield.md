# 55 — Loop yield: native loops give Go a safe point

## Problem

Go cannot preempt machine code: async preemption declines a non-Go PC. A native loop that runs
long therefore stalls every Go stop-the-world until it ends, and with it every goroutine in the
process. Under a timeout an infinite loop deadlocks: the background JIT worker starts a GC, the
stop-the-world waits for the loop, and the timer or context goroutine that would interrupt the
loop never runs. wazy solves the same problem with a resumable exit to Go at loop
back edges (`ExitCodeCheckModuleExitCode`); this is that design, with one difference that is
samyfodil's: wazy cannot read the loop it runs, so it checks on every back edge or makes the user
set a count, while the JIT reads each loop and places and budgets its check itself (below), and the
check reads only words Go writes.

## Mechanism

- **Trigger.** Go asks a goroutine to stop (a stop-the-world, sysmon's preemption) by setting its
  `g.stackguard0` to `stackPreempt` (`uintptrMask & -1314`); compiled Go notices at its next function
  prologue. Native code reads the same word.
- **Header word.** `mem.HdrGPreempt` (8 bytes at 168; `nullZone` grows from 168 to 176) holds the
  address of the running goroutine's `g.stackguard0`. The backend's `RunAt` writes it before a
  native entry when it differs (`getg()` from a two-line assembly helper, plus the field offset 16).
  A grow moves the arena only during an exit, and the re-entry rewrites the word.
- **Interrupts take the same test.** `mem.RequestInterrupt` sets `HdrInterrupt` and then stores
  `stackPreempt` (`mem.SetPreemptValue`) into the word `HdrGPreempt` points at: the running
  goroutine's `g.stackguard0`, the plain store the runtime's own preemption makes. Go code may reset
  that word (a preemption it serves, a syscall exit), so every native entry checks `HdrInterrupt`
  first, in `callNative`, which as assembly cannot be preempted: an interrupt either shows there or
  arrives while the body runs, when no Go code runs to reset it. `RunAt` records the goroutine before
  that check and the interrupter reads it after storing the word, so one always sees the other. A
  context's cancel, a deadline and `Interrupt` cost the back edge nothing beyond the preemption test.
- **Poll.** The back-edge poll (`osrplan.InterruptPollAt`, unchanged placement) is the preemption
  test alone, one load through the goroutine register, as Go's own function prologues read it:
  amd64 `cmp qword [r14+16],-1314; je stub` (R14 holds g in the body; `callNative` loads it);
  arm64 `ldr x7,[x28,#16]; add x7,x7,#1314; cbz x7, stub` (X28 is Go's g; no flags written).
  The stub first reads `HdrInterrupt` and takes the interrupt abort when it is set.
  No store and no loop-carried memory dependency: a first try that counted down a header word
  with a read-modify-write per back edge cost up to +171% on Skylake (store forwarding).
- **Stub.** Out of line, one per poll: spill the promoted registers live just before the poll
  (`osrplan.YieldLive`; all non-shared ones when liveness is unavailable) to their window homes and
  return `YieldExitFlag|j`. The resume landing reloads the same set, restores amd64's RCX base cache,
  and jumps back past the poll.
- **Driver.** `driveNative` sees `load.IsYieldExit`: an interrupt request aborts as an interrupt
  exit would; otherwise it calls `yieldPoint`, a function with a stack check, whose prologue sees
  `stackPreempt` and hands the goroutine to the scheduler. Then it re-enters at the site's resume
  offset.
- **Pinned internals.** `TestGStackguard0Layout` (both backends) fails if `runtime.g` moves
  `stackguard0` or `runtime/stack.go` changes `stackPreempt`.

## Why no exit-stack entry or exit map

The yield handler runs no JS, allocates nothing in the arena and never collects, so nothing can
observe the parked frame: the window homes it spills are read back only by its own resume. If a
future handler collects or deopts at a yield, it must push an exit entry as service exits do; the
site would then be unmapped, which makes the collector defer, never unsound.

## Budget: how often a loop checks

Always on, decided per loop by the JIT; no option. The policy is `osrplan.PollBudget`, 65536 visa
instructions: a loop may skip its check for at most that many of its instructions (~65 us at 1 ns
each). `osrplan.MaskedPoll` sorts each back-edge poll:

- **masked** — the loop body (every block of the natural loop, an upper bound on one iteration)
  is shorter than the budget and the poll's block steps an induction variable `r = r ± odd` that
  nothing else in the loop writes. The poll becomes `test r, mask; jz check` (amd64; arm64
  `lsl w7, wR, #(32-k); cbz w7, check`) with the check out of line, so the loop falls through a
  never-taken branch; a taken `jnz past` around an inline check cost obj_len +102%. On amd64 an f64
  counter stepped by an odd integer constant qualifies too: its int32 truncation is tested
  (`cvttsd2si`; an out-of-range value truncates to 0x80000000, which checks every iteration). The
  test and its `je` macro-fuse, so they go through `alignBranch`: unpadded they landed on 32-byte
  boundaries on Skylake (JCC erratum) and cost obj_len, reg_bound and forof_sum 9-33%. mask+1 is the
  largest power of two with
  (mask+1) * body <= budget. An odd step visits every residue mod mask+1, so the check runs exactly
  once per mask+1 arrivals from any start value. Worst-case latency: the budget, plus the inner
  loops' own.
- **heavy** — the body is the budget or longer: the check runs every iteration, one per >= 65536
  instructions.
- **noivar** / **nonnatural** — no usable induction variable, or an irreducible cycle: the check
  runs every iteration, as before.

A masked poll replaces master's per-iteration interrupt load with one register test.

## Measured

Xeon (Skylake-SP), live-V8 gap map, 20 paired rounds against master f48f7b63: median 1.225x ->
1.095x of V8, max gap 1.96x -> 1.99x (push8_call, within noise); new_array_n -27%, forin_sum -16%,
str_indexof -14%; re_test_class +4.1%, pop_refill_alen +3.6%, alen_sum +2.3% are the worst.

## Knobs

`osrplan.SetLoopYieldForTest(false)` restores the plain interrupt compare byte for byte; that is the
ablation `TestNativeLoopYieldsToGC` uses (`ZZ_LOOPYIELD_ABLATE=1`).
