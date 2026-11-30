# 74. A second tier for hot functions: feedback, specialized relink, then maybe SSA (design)

Proposed 2026-11-17. Needs a decision before the second half (§0).

The Next.js server on an M4: warp serves 426 requests/s at 2,363 µs of CPU per request, node 1,672
requests/s at ~680 µs (3.9×). The optimization rounds of 11-16 and 11-17 took warp from 292 to 426
requests/s, each returning less than the one before (−18.7%, −13.6%, −3.9% of CPU per request): what is
left is spread thin. (Estimates in this doc have the same caveat: the last round's came in at a third of
the estimate.) One part is not thin. Machine code is ~36% of warp's CPU (Linux perf at 8a935f40: the
templates' code 18.8%, the kernels ~16%: handPropWalk 3.8, handCall 3.3, handGetProp 1.6, handPropSet
1.2, handGetIndex 1.05, handDefineProp 0.8, handGetterCall 0.7), about 850 µs per request, more than
node's whole request. node runs the same hot code on Maglev and Turbofan; warp runs every function, hot
or not, on one template per bytecode op (docs/71), each loading its operands from frame slots, checking
kinds and calling a kernel for anything past a few bytes.

This doc proposes a second tier that compiles only hot functions, in the background, from what the
baseline code has observed, and leaves the baseline tier, the frame, the collector and startup as they
are.

## 0. The decision: does the runtime compile path get an IR again?

docs/71 decided that machine code comes from bytecode through hand-written templates and kernels with
no intermediate representation, because visa's IR made compiling slow (24.7 s for the Next corpus,
superlinear) and it refused functions. Its order of work ends with "a bytecode-level optimizer chooses
kernels and fused ops from facts". Two ways to build a second tier follow from that:

| | A. Specialized relink (no IR) | B. SSA tier (a small IR, hot code only) |
|---|---|---|
| What it compiles | A hot function's bytecode again, each op from a template specialized by that site's feedback | A hot function's bytecode into SSA, optimized, register-allocated |
| Fits docs/71 | Yes: templates and kernels, linear link | No: reverses docs/71 for hot functions only |
| Inlining | No | Yes, small monomorphic callees |
| Values in registers | Within an op, plus the last result into the next op | Across the function |
| Unboxed numbers | Inside an op | Across the function |
| A failed guard | Falls into the site's baseline template (no deopt) | Deoptimizes into the baseline code at that op |
| Compile cost | ~baseline link per op, background | Bounded per function, background, size-capped |
| Estimated gain on Next | −5 to −10% of CPU | −15 to −30% of CPU |
| Effort | Days | 1-2 weeks after A |

Recommendation: build §2 and A now (A is within docs/71, and everything in §2 is what B needs too),
measure, then decide B with A's numbers in hand. B is not visa: no lowering of every op, no refusal to
the interpreter (a function B will not take keeps its baseline code), never on the startup path. It is
still an IR, which docs/71 ruled out, so B needs its own decision.

## 1. Where machine-code time goes

Before building anything, a map of which JavaScript functions hold the machine-code samples. Today
perf shows baseline code as anonymous addresses in `memfd:warp-code`. The linker writes a perf map
(`/tmp/perf-PID.map`: start, size, function name) when asked, and a census ranks functions by samples,
with each one's op mix and its sites' feedback (§2.2). Everything below is chosen and gated on that
list, not on guesses.

## 2. Shared foundation (both options)

### 2.1 Hotness

Each flat function already counts calls and loop back edges under JIT mode (`jitThreshold`, 1000;
docs/71). The same counter runs under AOT for the second tier with two thresholds: **warm** (a few
hundred: start recording feedback, §2.2) and **hot** (a few thousand: queue a tier-2 compile). A loop
that gets hot moves its running activation onto tier-2 code at a back edge, as osrEnter does for
baseline (docs/64): the frames share one layout. Generators and async functions, which tier 2 does not
take, are linked without counting.

### 2.2 Per-site feedback

Property sites in baseline code share a per-module, per-NAME inline-cache cell; tier 2 needs to know
what one site saw. A warm function is relinked with recording templates that write a small per-site
feedback cell. TagInlineCache's entry format was built to serve a per-site cell as well
(`CellHeaderSize + siteId*ICEntrySize`, value.go; its user, the lowered tier, is gone), so the format exists:

| Site | Feedback |
|---|---|
| GETPROP / SETPROP / GETINDEX / IN | up to 4 (receiver token, holder, entry index) or megamorphic; absent names |
| CALL / CONSTRUCT | the callee function ref, or megamorphic; whether it was a builtin with a kernel |
| + - * / compare | operand kinds seen (int32, double, string, other) |
| for-of, spread | array / Map / Set / generic |

Only warm functions pay the recording cost, as V8 allocates feedback vectors lazily. Kind and callee
sites record one run in eight (RecordEvery, a count in the site's entry): recording every run was most of
a recording body's cost. The hot back end translates the masks into the builder's kinds
(hot.siteFeedback). A function the back end declines goes back to its baseline code and records no more.

### 2.3 Safe points keep the baseline frame

Tier-2 code keeps values in registers between safe points only. Before any kernel call that can
allocate, throw or reenter, and before any exit to Go, it writes every live value back to its window
slot. At every safe point the frame is therefore a valid baseline frame: the collector's frame walk
(gc.go, WalkFrames over the window) is unchanged, a throw unwinds as today, and stack traces read the
same records. No GC maps for registers are needed.

### 2.4 Deoptimization (B only; A never deoptimizes)

A failed guard writes the live values back to their slots (the frame becomes the baseline frame at that
bytecode pc) and jumps into the function's baseline code at `Offsets[pc]`, which every baseline function
already has. With inlining, each inlined callee's frame is materialized as a baseline frame with its call
record before the jump. A function that deoptimizes too often is marked not to retry. Baseline code
linked to count forwards results in registers as other baseline code does; a deoptimization into an
instruction linked to read the forward registers loads them from the slot first (Linked.FwdIns).

### 2.5 Installation and invalidation

Tier-2 compiles run on a background goroutine on a snapshot of the bytecode and feedback, and install by
swapping the function's FnTab entry, so the next call (handCall reads the entry) runs the new code and
running activations finish on baseline unless a back edge moves them. Assumptions are checked by inline
guards on what already exists (the chain epoch in sweep-mirror word 4, prototype tokens, the
protectors in the header), so no running frame needs to be invalidated from outside.

## 3. Option A: specialized relink

A hot function links again, op by op, from templates chosen by each site's feedback. Every specialized
op carries its baseline template as its slow path, linked out of line: a guard that fails runs the
generic op, so A has no deoptimization at all.

| Op | Specialized form |
|---|---|
| GETPROP / SETPROP (mono/poly ≤ 4) | receiver token compare against immediates, load or store at the immediate index, no cache cell and no kernel call |
| CALL (monomorphic JS callee) | compare the callee ref, then a direct call to its code with the argument setup inline (no handCall lookup); a builtin with a kernel calls its kernel directly |
| + - * / compare (int32 seen) | int32 paths inline with overflow to the generic op |
| compare + conditional jump | one fused template |
| GETPROP + CALL (method call) | one fused template: method load and direct call |
| adjacent ops | the last result stays in a register when the next op reads it (a linear peephole at link time) |

Link cost stays linear: one pass over the ops with a feedback lookup per site, in the background.

## 4. Option B: SSA tier for hot functions

If §0 says yes. Input: a hot function's bytecode and its sites' feedback. Built in one pass (the bytecode
is register-based, so SSA construction is the on-the-fly kind), then only cheap passes:

- inlining of monomorphic callees under a budget (callee ≤ ~60 ops, depth ≤ 2, total growth ≤ 2×);
- representation selection: int32 / float64 / tagged per value from the kind feedback;
- guard elimination (a value checked once stays checked), load forwarding within a block, constant
  folding, dead code removal;
- linear-scan register allocation;
- emission through the existing amd64 and arm64 encoders, kernels for every slow path, safe points as §2.3.

A per-function compile budget (op count and time) bounds the cost. A function over it keeps its baseline
code: there is no refusal path to the interpreter.

## 5. Increments

1. Perf map from the linker and the hot-function census on Next (§1).
2. Warm and hot counters under AOT; per-site feedback cells filled by recording templates (§2.1, §2.2).
3. Background tier-2 relink with FnTab swap; specialized GETPROP / SETPROP / CALL first, both arches (§3).
4. Arithmetic and compare specializations, fused pairs, result-in-register peephole.
5. Gate, then the decision on B.

Each increment: both architectures; the runtime suite and a test262 slice with tier 2 forced on every
function at its first calls (as `ZZ_TIER=jit ZZ_JIT_THRESHOLD=2` does for JIT mode); differential runs of
the test programs on bytecode, baseline and tier 2; the Next gate (instructions per request on an amd64 server, a
quiet Mac A/B).

## 6. Rules

- No visa: no visa IR, no lowering of every op, no visa optimizer, emulator or osrplan, nothing restored
  from 1f56e40d. A uses templates and kernels; B is a new, small SSA for hot functions only.
- No slower compile: the baseline link is untouched and still covers every function at load; tier 2
  runs in the background on hot functions only. Gates: Next startup (first answer with an empty
  compile cache) and the baseline link's ns per op must not grow.
- amd64 and arm64 together.

## 7. Risks

| Risk | Guard |
|---|---|
| A specialized op or a tier-2 function computes a different result | Forced tier-2 runs of the suites and test262; differential runs against the bytecode tier |
| A value lives only in a register when the collector runs | §2.3: write-back before every safe point; gcstress legs with tier 2 forced |
| Feedback recording slows warm code | Recording only on warm functions; measured per increment |
| Background compiles compete with the JS thread for CPU | Compile time per request reported next to the gate; a budget per function |
| B's deopt across inlined frames is subtle | B starts without inlining; inlining comes with frame materialization tests |

## 8. Measure

- Instructions per Next request on an amd64 server, a quiet arm64 A/B against main, node on the same machine.
- Machine-code share of CPU and tier-2 coverage of it (samples in tier-2 code / all machine-code samples).
- Startup and baseline link ns per op, unchanged.
- Tier-2 compiles per minute under load, compile ms per function, code bytes.
