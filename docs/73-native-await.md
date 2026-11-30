# 73. Await and the microtask loop in machine code

Status: design (2026-11-16), held. Measured after it was written (arm64, an await microbenchmark): an await of a
fulfilled native promise, suspend and resume, costs 114 ns against node's 16 ns, so the whole round
trip this design removes is ~100 ns, ~18 us of a Next request's ~4,050 us (0.4%). The profile share in
§1 also counted reaction dispatch of every kind, async function calls and the collections that run at
the await's exit. With the promise protector armed (it had tripped in every node realm at startup,
fixed 2026-11-16), 94% of Next's awaits would take the fast path: a native promise of the running
realm, 65% pending and 29% fulfilled. A pending promise made, resolved from a microtask and awaited
costs 1,201 ns against 53 ns: the cost is the Promise constructor, its executor and the resolving
call, not the await.

## 1. Why

On the Next.js server nearly every suspension is an `await`: a counting build saw about 177 per
request, all `OpYield` with c=1 in async functions (handleRequestImpl, resolveRoutes, the render
pipeline, the web streams' pull steps). Each one today is two round trips between machine code and Go:

1. the await exits to Go (the census's YIELD, ~516 ns): baselineOp records the resume pc and register,
   the driver returns, stepFrame's epilogue restores the VM's generator state, and advanceAsync makes
   the ReactAsync reaction (PromiseResolve of the operand, newReaction, addReaction);
2. the resumption is Go's microtask drain (drainMicrotasks, runReaction, advanceAsync, stepFrame,
   genRunBaseline, driveNativeFrom, RunAt): a Go→machine-code entry with its bookkeeping.

The Linux profile of the server charges the await machinery itself (no body work under it) about 2.4%
of samples and the reaction dispatch about 1.6%: ~0.9 us per await, ~140 us per request, ~3.5% of CPU.
V8 does both halves in builtins: Await (PerformPromiseThen with the generator as the handler's
context, then SuspendGenerator) and RunMicrotasks (PromiseReactionJob, ResumeGeneratorTrampoline).

## 2. What is already native

- The job queue lives in the arena header (HdrJobHead/HdrJobTail); native `then` (handPromiseThen)
  bump-allocates TagReaction cells and appends them as Go does.
- An async function's frame is a TagFrame heap cell; genRunBaseline runs it on its baseline code from
  any resume offset (driveNativeFrom), and HdrCurrent lets the driver follow an activation across
  frames the call kernel switches.
- The continuation-preserved data (AsyncContextFrame) is in the header (HdrContinuation).
- The promise protector is published (HdrPromiseProto), so native code knows when a native promise's
  `then` and `constructor` are the intrinsics.

## 3. Increments

1. **Await in machine code.** The OpYield(c=1) template calls a primitive with the operand, the
   generator cell and the result promise (both published in the header by whoever resumes the frame).
   For a native promise of the running realm under the protector (PromiseResolve returns it as is,
   with no observable `constructor` read), with no promise hooks: it writes GenPc and GenYield, makes
   the ReactAsync reaction with the current continuation data, registers it (marks the promise
   handled; appends to its list, or enqueues it when the promise is settled), marks the generator
   suspended and returns to the resumer with a parked code. Anything else hands off to today's path.
   Go then only runs stepFrame's epilogue.
2. **The microtask loop in machine code.** drainMicrotasks enters a primitive that pops jobs while the
   front one is a ReactAsync over a frame it can resume: same realm, no promise hooks, a fulfilled
   source (a rejection injects a throw, which stays in Go), handler stack depth as parked. It sets the
   frame's state, writes the resume value into R[GenYield], restores the reaction's continuation
   data, publishes the generator and result promise, and jumps to the frame's code at GenPc. The
   body's next await (increment 1) or its return (the result promise resolved with a non-thenable:
   settle, splice its reactions onto the queue) comes back to the loop. The first job it cannot run
   goes back to Go.
3. **Async function calls in machine code** (the census's CALL js async, ~22 per request): makeAsync's
   heap frame, generator cell and result promise made by a primitive, and the first segment entered.

## 4. Open questions

- How a body resumed by the native loop exits to Go mid-way (a host call, a handoff) and comes back:
  the driver's termFrame, the parked-exit stack and stepFrame's Go-side state (curGen, genRoots,
  handler stacks, the activation's stack charge) all assume one Go caller per resumption.
- Which of stepFrame's bookkeeping must move into the arena (the running generator, its roots) so the
  collector and an exit see the same state either way.
- Both arches, from the first increment.

## 5. Measure

The await count and Go time per await from the census (YIELD, runNextTicks), CPU per request on the
Next A/B, and a micro benchmark of a chain of awaits against node.
