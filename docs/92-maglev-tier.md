# 92. A Maglev-style second tier on shape feedback (design)

Proposed 2026-12-26. Builds on docs/74, whose option B (an SSA tier for hot functions) exists as
`-tier2 b`, and on docs/91, whose per-site entries are the feedback this tier reads. §8 lists the
decisions this doc needs.

Target: V8's Maglev runs the benchmark suite at 1.7× full V8's time (geomean, .13). warp's baseline
runs at 11.0×, Sparkplug at 5.3×. `-shapes -tier2 b` runs at about warp's baseline speed today, and
slower on several benchmarks (§2). This doc explains why, and lays out the tier that reaches Maglev:
SSA from feedback, inlining, real register allocation, unboxed numbers, escape analysis, and deopt to
baseline.

## 1. What exists

`-tier2 b` is wired end to end:

| Part | Where | State |
| --- | --- | --- |
| Hotness | internal/js/runtime/tier2.go:3-6; countdown cells tier2_native.go:133-155 | warm 500, hot 5000 calls (one per 16 instructions) + back edges |
| Feedback | recording relink of a warm function (tier2_native.go:287-340; internal/baseline/tier2.go:132-156) | operand kind masks, one callee per call site, the 56-byte IC entry copy; call and kind sites record 1 run in 8 (internal/codegen/amd64/record.go:27-30) |
| Compile | one background goroutine (tier2_native.go:230, :282) | functions over 20,000 ops, generators and async functions are declined |
| SSA | internal/tier2: one pass with sealed blocks and on-the-fly phis (build.go:328-440); 118 ops, 51 of them kernel ops (ir.go) | budgets 4000 instructions, 50 ms (build.go:36-39) |
| Passes | passes.go:15-29: selectReps (unbox phis), fold, gvn, hoist (LICM), forwardLoads, cleanup, floatCompares | no escape analysis, no bounds-check elimination |
| Inlining | inline.go:12-30 (≤ 60 instructions, depth ≤ 2, growth ≤ 2×) | **off**: internal/hot/compile.go:60 sets `opt.Inline = false`, and the back end rejects inlined frame states (internal/hot/emit.go:207-217) |
| Back end | internal/hot/emit.go | int32, bool, float64 and box refs in registers; every other tagged value in its window slot (emit.go:25-38) |
| Registers | amd64: 7 GP (RBX, R8-R13) and 13 XMM (internal/codegen/amd64/hot.go:13-26); arm64: 12 GP and 30 FP | one scan in reverse postorder; all registers forgotten at each safe point (emit.go:1896-1898) |
| Unmodelled ops | `OpGeneric`: the instruction's baseline template pasted in, preceded by a frame-state write-back (emit.go:1892-1935) | calls, SETPROP, GETINDEX, allocation, all generic |
| Properties | GETPROP of an own direct entry of a plain object, at up to two indices, as CheckPlain + LoadField with a name check (internal/hot/props.go; build.go:950-972) | no shape, prototype or chain hits |
| Deopt | a failed guard writes its frame state and jumps to the baseline code at `Offsets[pc]` (emit.go:721-797) | no inlined frames; no per-guard counts; a function whose activations leave its body more than 32 times reverts for good (tier2_native.go:72-80, :208-220) |
| Install | FnTab swap; the code is the baseline code with the tier-2 body appended (compile.go:122-130); OSR at back edges (tier2_native.go:162-188) | |
| Python | ABSENT: non-JS ops decline the function (build.go:242-243) | |

The front end is close to Maglev's: a single-pass graph builder from bytecode and feedback, with
cheap passes. The back end is not. Only numbers and booleans leave their slots, and any instruction
that touches an object is a pasted baseline template behind a write-back.

## 2. Why `-shapes -tier2 b` does not help

Measured on .13 at b01ad4c4a under `flock ~/heavy.lock`, one run each, pinned, `-largepages=false`,
`perf record -e cycles:u` with `-perf-map`. Samples are bucketed by code section through
`/tmp/perf-PID.pcs`: baseline code, tier-2 body (`t2`), kernels and Go (docs/91 §2 has the method).
"t2" is `-shapes -tier2 b`; "t2ns" is `-tier2 b` alone.

| Benchmark (size) | base s | t2 s | t2ns s | t2: tier-2 body | baseline code | kernels | Go | handCall base → t2 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| calls (3M) | 0.562 | 0.567 | 0.488 | 58.8% | 8.0% | 24.8% | 8.3% | 0.2% → 20.5% |
| richards (100) | 1.935 | 2.227 | 2.116 | 26.6% | 22.3% | 48.6% | 1.5% | 0.5% → 21.1% |
| deltablue (100) | 1.918 | 1.910 | 1.893 | 13.7% | 16.2% | 34.0% | 35.5% | 0.7% → 20.5% |
| chaos (2M) | 0.919 | 1.030 | 0.885 | 37.2% | 7.4% | 48.3% | 6.3% | → 7.9% |
| nbody (200K) | 0.758 | 0.891 | 0.849 | 44.4% | 0.3% | 20.6% | 34.5% | |
| float (300K) | 0.367 | 0.386 | 0.372 | ~2% | 15.6% | 30.6% | 51.5% | |

Five things explain the result:

1. **Calls into tier-2 code lose the direct call.** A tier-2 function's `CompiledFn` is made with no
   call entry and no site entry: `newTier2Fn` passes 0 and never calls `SetSiteEntry`
   (internal/js/runtime/baseline_fn_amd64.go:27-29, against newBaselineFn at :12-17). Its native
   table entry therefore takes `SiteMiss` as its site entry (internal/vm/native.go:192-194). The
   share in `handCall`, the generic call kernel, goes from under 1% to about 21% on calls,
   richards and deltablue. That alone is more than the tier-2 bodies save. It is a bug, fixable in
   days (§5 step 0), and the first thing to do.
2. **Objects stay in their slots, and every property op is a pasted template behind a write-back.**
   Tagged non-numbers are never in registers (internal/hot/emit.go:25-38). GETPROP is native only for
   own direct entries of plain objects (internal/hot/props.go:32-50), and SETPROP, calls and
   allocation are always `OpGeneric`. Each generic op is a safe point that writes back the live
   registers and forgets them all (emit.go:1892-1898). On richards the tier-2 body's top ops are CALL
   5.6%, JUMPIFFALSE 5.1%, GETPROP 4.7%, LOADTHIS 4.0% and SETPROP 3.4%, the same ops as the
   baseline's in about the same time. The kernels behind them (handPropSet 12.3%, handPropWalk 7.4%,
   handGetProp 5.4%) are unchanged.
3. **What the tier does remove is store-forwarding failures.** Store-forwarding failures per 1,000
   instructions drop from 52 to 23.5 on calls, 23 to 16 on richards, and 26 to 22 on chaos, because
   int32 and float64 values stay in registers. That is why calls without shapes (t2ns) is 13%
   faster even while paying item 1.
4. **Coverage.** Functions are declined by back-end gaps, not by the front end: "v38 CheckI32 i32 to
   load, no slot holds it" (richards fn:185), "edge b2->b3: v3 Truthy no slot holds" (richards
   qpkt, release), "a value to store that no slot or register holds: Phi" (deltablue makePlan).
   Others revert after their activations keep leaving the body (richards :163, deltablue
   incrementalAdd). 22% of richards' cycles stay in baseline code.
5. **Shapes make it worse.** t2 is slower than t2ns on all six benchmarks, by 1-16%. `withProps` skips a
   GETPROP site that filled a shape, prototype or chain arm unless its own index is nonzero
   (hot/props.go:44-49). A cold entry's index is 0, so a site whose receivers hit a shape way in the
   template, and never reached the kernel's own-index fill, compiles generic. The slowdown is
   consistent with that: the tier reads the old feedback and throws away the new.

What is left after the tier, in kernels and Go (deltablue's derived constructors and
`pushStackSeg`, chaos's `handConstruct` at 9.8%, float's Math kernels and `setElemAt`, nbody's
`LegacyPow`), no tier-2 body touches. Inline allocation, direct calls and inlining (§4.3-§4.5) take
some of it. The handoff and generator work takes the rest.

## 3. What Maglev does that warp's tier 2 does not

Maglev (V8 since 2023) builds its graph in one pass over the bytecode, with each node chosen from the
FeedbackVector. It allocates registers in one forward pass, spills to stack slots, and deoptimizes
eagerly at checks or lazily after calls. What carries its speed is:

1. **Property access from map feedback.** `CheckMaps` plus `LoadField` inline. A polymorphic site
   becomes a map switch, a prototype load becomes a constant holder under a stability dependency,
   and a store with a transition becomes an inline store plus a map store.
2. **Calls.** A monomorphic call becomes a direct call to the known target's code with the
   arguments in place. Small callees are inlined. Builtins with fast paths (Math, array push, string
   length) are reduced to nodes.
3. **Allocation.** Inline bump allocation from the young generation's linear area. Since 2024, an
   object that does not escape is never allocated; deopt materializes it.
4. **Representations.** Int32 and Float64 values live untagged in registers across the function.
   Phis are untagged when all their inputs are numbers. V8 has to unbox HeapNumbers; warp does not
   (§4.6).
5. **Deopts.** Frame states at every check. Inlined frames are rebuilt as interpreter frames, and a
   deopting function is reoptimized with its new feedback.

JSC's DFG plays the same role: it reads each StructureStubInfo into a GetByStatus and emits
`CheckStructure` and `GetByOffset`. FTL, the LLVM-class tier, is out of scope. Maglev's level is the
target.

## 4. The plan

### 4.1 Feedback in

docs/91 §3.5. Property sites read their entry (state, ways, guard). Calls read the call-site callee
table (internal/baseline/link.go:340-345). Arithmetic reads the recorded kind masks. The 56-byte
copy and `withProps` go away.

### 4.2 Objects leave the window slots

Today a tagged value that is not a number lives in its window slot (emit.go:25-38). The first change
is representational: a value whose type the graph proves (a shape-checked object, a string, a
function) is a register holding its 32-bit ref, with its kind known statically. Its 16-byte slot is
written only at a safe point or a deopt.

| Value | Register | Written back as |
| --- | --- | --- |
| int32, bool | GP | {Number or Bool kind, payload} |
| float64 | XMM | {Number, bits} |
| object of a known shape, string, function | GP (32-bit ref) | {Object/String/Function kind, ref} |
| unknown tagged | its slot, or a GP pair (kind, payload) once the register budget allows | itself |

### 4.3 Typed nodes for the common ops

With docs/91's feedback, each of these is a node with inline code. It becomes a generic node only for
a megamorphic or never-run site:

| Op | Node(s) |
| --- | --- |
| GETPROP mono/poly | CheckShape (switch over ≤ 4) → LoadField; LoadProto → depth 1: LoadProtoRef + CheckShape(holder) + LoadField; deeper: CheckEpoch + constant holder |
| SETPROP | CheckShape → StoreField (+ write barrier test); StoreAppend → capacity check + StoreField + StoreShape + count |
| CALL mono | CheckCallee → CallDirect into the callee's tier-2 or baseline entry (arguments placed in the callee's window by the caller's code; handCall's lookup skipped); or inlining (§4.5) |
| CALL of a builtin with a kernel | CallKernel (docs/69's kernels) without the generic call path |
| CONSTRUCT mono | NewObject with the constructor's initial shape (docs/91 §3.2), inline bump in the young generation; then the inlined constructor body |
| GETINDEX/SETINDEX on arrays | CheckArray → bounds check → LoadElement/StoreElement (hole check) |
| arithmetic, compares | as today (int32 with overflow guard, float64) |

`CheckShape` compares one u32 per receiver. The shape already proves the prototype (docs/45 D2), so
it needs no separate prototype check.

### 4.4 Safe points and registers

Today every pasted template is a safe point that writes back and forgets all registers. Two changes
fix this:

1. **Fewer safe points.** The typed nodes in §4.3 never reach the collector, throw or reenter on
   their fast paths. Only their slow paths (a kernel or Go call out of line) are safe points, and
   those write back on the slow path only. The fast path keeps every register.
2. **More registers.** amd64 allocates 7 GP registers today (internal/codegen/amd64/hot.go:15-26).
   Three more are candidates, which gives 10:
   - R15: neither the amd64 kernels nor the amd64 templates use it (no use in
     internal/jitcore/*_amd64.s or internal/codegen/amd64).
   - RBP: saved at entry, since Go keeps it as the frame pointer.
   - RDX, the constant pool: needed only for constants that tier 2 cannot make immediates.
   arm64's 12 are enough.

The allocator stays one forward pass, as Maglev's is. A value live across a slow path is in its
slot, because the slow path wrote it there, and is reloaded at the merge. A full linear-scan
allocator is not needed at Maglev's level.

### 4.5 Inlining

`opt.Inline` goes on (compile.go:60) once the back end materializes inlined frames on deopt. A
failed guard in an inlined callee writes each inlined frame as a baseline frame:

- its window slots;
- a call record pointing at the caller's CALL pc, so the caller resumes as if the callee had
  returned;
- the callee's own baseline code entered at its pc.

docs/74 §2.4 already describes this. The tier2 interpreter already does it (internal/tier2/interp.go:286),
which makes the interpreter the oracle for the emitter's materialization. The budget stays
inline.go's (≤ 60 instructions, depth ≤ 2, growth ≤ 2×). Monomorphic targets come from the call-site
table. Polymorphic calls become a callee switch over at most two targets.

### 4.6 Unboxed numbers

warp's values are 16 bytes, `{kind, payload}` (internal/value). A double is never a heap object, so
"boxing" costs a 16-byte store, not an allocation. What tier 2 must remove is the kind check on
every use. The representation pass (`selectReps`, passes.go:324) already unboxes phis. With §4.4's
fewer safe points, an unboxed value stays in its register across a loop. Three additions:

- int32 values that overflow promote to float64 at the phi, not by deopt, once a site's feedback
  has shown a double;
- loads of a field whose shape way has only ever held Numbers (docs/91 §3.5's field-kind bit, if it
  is built) need no kind check;
- `ModF64` and `F64ToI32` get back-end code. Their absence declines whole functions today
  (emit.go:205-286): a `%` or a bitwise op on a double declines the whole function.

### 4.7 Escape analysis

chaos's `Vec` temporaries are allocated per operation and die at once: `add`, `sub` and `mul`
each return a `new Vec` (the JS port of scripts/pybench/suite/chaos.py). float's `Point` and
`Plain` are not temporaries: they are stored into an array (`Array.from`) and escape. float gains
from inline allocation with initial shapes and from inline Math, not from this.

With the constructor and the methods inlined (§4.5), escape analysis on the SSA does three things:

- An allocation (NewObject) whose result is used only by LoadField and StoreField at fixed shapes,
  and does not flow into a call, a return, a phi that escapes, or a store into another object, is
  *virtual*.
- Its fields become SSA values. Loads forward from stores, and the allocation is deleted.
- A deopt whose frame state references a virtual object materializes it: the deopt stub allocates
  the object with its shape and writes its fields before writing the frame. The deopt metadata gains
  a "virtual object" entry (shape, field values), as Maglev's and TurboFan's do.

The analysis is local to the function after inlining, with no loop-carried virtual objects at first
(a phi of virtual objects escapes). That covers `a.add(b).mul(c)` chains, the common case.

As built, ahead of escape analysis: an object literal, and a `new` whose site constructed one
base-class function (its body inlined, `this` the new object; a derived constructor, field
initializers outside the body and a return of another value stay generic), is born inline
(`OpNewObject`, `OpNewInstance`): a bump in the allocation buffer of the direct capacity the
baseline kernels would take. The properties the code then adds are `OpAppendProp`, at the direct
entry and shape the birth site decided (16 sites a function, 16 appends a site, capacity 16; an
array index and `__proto__` stay generic). A store into an object born since the last safe point
needs no write barrier.

What a birth assumes is in a cache cell per site (`value.BirthSize`): the chain epoch, the
constructor, its "prototype" and the shape each append gives. The code compares the epoch, the
constructor and its "prototype"; a [[Set]] name must be on no object of the prototype chain (nor
`length` with an array or a String there, whose `length` is no entry), which the fill marks
`ObjAppendProto`. The caches and the spill cell must lie within 2 GiB of the arena's base, where
amd64 code reaches them by a 32-bit displacement; past it nothing is born inline. Anything else, and
a full allocation buffer, is a birth exit
(`baseline.Birth`): the registers go to a pinned spill cell the collector marks, Go collects if due,
refills the cache and births the object, and the code resumes. The collection may have tenured an
object born earlier that the code still appends to, so the exit remembers the frame's and the spill
cell's objects. A birth Go refuses, or a site whose constructor or prototype changed
`tier2BirthMisses` (8) times, deoptimizes, and past `DeoptLimit` the instruction is compiled
generic.

As built (escape analysis, `internal/tier2/escape.go`, after inlining and before the other passes):
a birth seen only by field reads and stores, shape checks, prototype reads, `===`, nullish and
truthiness tests and frame states is virtual. A phi (so nothing is carried round a loop), a return,
a call, a store of it, and any frame state of a safe point keep the object: a generic operation
between the birth and the last use of the object is enough. The birth becomes `OpCheckBirth`, the
same cache checks with no bump, whose value is the prototype; reads forward the last value stored; a
shape check compares the birth cache's shape with the site's (`OpCheckBirthShape`); the identity
tests are constants. Frame states hold `OpVirtualObject` (prototype and fields). The prototypes and
fields of one function's virtual objects are at most 63 (`MaxVirtualWords`, the spill cell).

A guard whose state holds a virtual object deoptimizes through Go: its stub writes the prototypes
and non-constant fields to the spill cell and the other slots as usual, and `baseline.Deopt`
carries the objects (capacity, field names and sources, the frame slots that hold each). Go makes
each once, collecting first if due, writes it into all its slots and then adds its properties, so a
later object's collection finds the earlier ones, and the spill cell roots what is not yet written.

The back end has no spilling, and a virtual object's fields stay live to its last guard: when it
cannot emit a function with virtual objects (out of registers, mostly in int32 code, which has 7
on amd64), the function is compiled again with every birth made.

### 4.8 Deopt and reoptimization

- Each guard gets a counter in the function's tier-2 metadata. Past a threshold, the function is
  uninstalled (FnTab back to baseline, as `Reverted` does now). Its sites' feedback has moved on,
  since the docs/91 entries keep updating in baseline code. After a backoff, the function recompiles
  with the new feedback. Today a function reverts for good after 32 exits (tier2_native.go:72-80).
- A guard that failed in a previous compile becomes a generic node in the next one, Maglev's
  "deopt loop" protection.
- Lazy deopt (code invalidated while frames are on the stack) is not needed. Guards check their
  assumptions inline, docs/74 §2.5's rule: epoch guards (chain epoch, protectors) are compares, not
  dependencies.

As built (step 5, ahead of the IC entries): the counters are per instruction, not per guard, in one
pinned arena cell per function (one u32 per instruction, `Tier2Request.Deopts`); every guard made
from an instruction counts against it. A deopt stub adds one; at `baseline.DeoptLimit` (16) it sets
the VM's flag word (`DeoptFlag`), runs the function's hotness counter out, and asks for a yield exit
the way Go's preemption does (`g.stackguard0 = stackPreempt`). At the next yield exit the runtime
reads the flag, clears every count, and queues each function with an instruction at the limit for a
compile that builds those instructions generic (`Options.Generic`). The function keeps its tier-2
code meanwhile; the new body is appended as any recompile's is. A property access at the limit
makes every access of its name in the function generic: today's entries cannot tell an own hit at
entry 0 from no hit (an out-of-line property, an append), so a wrong speculation on one name repeats
at each of its sites, and a deopt leaves the function at the first. After eight recompiles a function
reverts as before. The recompile does not yet read new feedback: the recording cell is the one from
warm-up, so "generic" stands in for "feedback moved on" until the docs/91 entries are read (step 4).

### 4.9 Python

The same tier serves Python once Python's per-site entries move to docs/91's layout. Python ops then
get nodes: attribute loads by shape plus class version tag, calls to known functions, and int/float
arithmetic with Python's overflow-to-bigint rule. Python comes after JavaScript reaches its gates,
because Python's gap is elsewhere (docs/75; Python is at 2.57× CPython, and its profile is
front-end bound).

## 5. Steps, gates and expected numbers

Every step: both architectures; the runtime suite and test262 with tier 2 forced (`ZZ_TIER2=b`,
threshold 1) against the bytecode tier, 0 divergences on amd64 and arm64; gcstress legs; a
deopt-at-every-guard leg from step 3 on; a paired A/B per AGENTS Rule 2. Tier 2 stays opt-in until
it beats baseline on every benchmark of the suite.

| Step | What | Expected |
| --- | --- | --- |
| 0 | Site entries for tier-2 code, so calls into it are direct (§2 item 1); `ModF64`/`F64ToI32` in the back end; the "no slot holds it" declines fixed | handCall's ~20 points back: calls −30% from the base (t2ns is already −13% while paying it), richards, deltablue and chaos from slower to at least even |
| 1 | docs/91 entries as feedback; CheckShape + LoadField/StoreField/StoreAppend nodes; object refs in registers (§4.2-§4.3) | property share (docs/91 §2: richards 54%, chaos 25%) leaves the kernels: richards toward Sparkplug's 13× |
| 2 | Typed nodes stop being safe points on their fast paths; 10 GP registers on amd64 (§4.4) | the write-back traffic goes; store-forwarding failures fall further |
| 3 | CallDirect, then inlining with inlined-frame deopt (§4.5) | calls: Maglev's 7× needs the small callees inlined; richards and deltablue's method calls |
| 4 | Inline allocation with initial shapes; escape analysis with virtual objects (§4.7) | chaos (`handConstruct` 9.8%, `Vec` temporaries); float through inline allocation (its objects escape into an array) |
| 5 | Reoptimization with per-guard counts (§4.8) | stability on Next; no permanent reverts |
| 6 | Python ops (§4.9) | after docs/91 step 7 |

Where Maglev's 1.7× (geomean) comes from, against warp's 11.0×, in V8's instructions: Maglev runs
1.0-1.1× V8's instructions on seven of eleven benchmarks and 2.0-5.1× on calls, chaos, deltablue
and nbody (.13, the suite at its full sizes, 2026-12-25). warp's baseline runs 30× V8's
instructions on calls, 29× on deltablue, 15× on chaos and generators, 12× on richards and 11× on
fannkuch.

Tier 2 can remove instructions only on code it compiles. Three things are outside it:

- **The handoffs.** deltablue hands off 654K times at size 40: 360K whole-instruction handoffs, 80K
  spread appends and 200K derived-class constructs and super calls (`-jitstats`).
- **The generators' resume path.** This and the handoffs belong to the handoff and generator work
  (perf-js-handoffs, perf-generators).
- **Half of warp's IPC gap** (2.44 against Sparkplug's 3.83). It lies in store forwarding and
  i-cache misses, which levers 1 and 2 own.

So the order is:

1. Steps 0-2 bring the object-heavy benchmarks to Sparkplug's level (geomean about 6×).
2. Steps 3-4, with the handoff work, bring calls, chaos, float and richards toward 2-4×.
3. The 1.7× geomean needs all of it, fannkuch's indexed loops included (GETINDEX/SETINDEX nodes with
   bounds checks, §4.3).

These are estimates by share and by V8's instruction counts. Each step's own A/B is the claim.

## 6. Risks

| Risk | Guard |
| --- | --- |
| A register-held ref is stale across a collection | refs leave registers only at safe points, which write back; the young collector moves nothing (docs/82: non-moving); gcstress legs with tier 2 forced (`ZZ_TIER2=b`, threshold 1) |
| Materialized inlined frames are wrong | the tier2 interpreter (interp.go:286) as oracle: every forced-deopt test runs both and compares frames |
| Virtual objects materialized wrong | a new test knob that deopts at every guard, over the runtime suite and test262 |
| Compile time grows with inlining and escape analysis | build budget (build.go:36-39) kept, compile ms per function in `-jitstats`; Next startup gate (docs/74 §6) |
| Deopt loops | per-guard counters, generic node on recompile (§4.8) |
| Handoffs outside tier 2 dominate (deltablue's derived constructors, generators) | tier 2 cannot fix those; the handoff and generator branches (perf-js-handoffs, perf-generators) land first, and §5's numbers assume it |

## 7. Comparison

| | Maglev | JSC DFG | warp tier 2 today | This doc |
| --- | --- | --- | --- | --- |
| Graph | SSA from bytecode + FeedbackVector, one pass | SSA (DFG IR) from bytecode + profiles | SSA, one pass (build.go) | same builder, typed nodes for objects |
| Property access | CheckMaps + LoadField, map switch | CheckStructure + GetByOffset | own direct entries only, name checked | CheckShape + LoadField from docs/91 entries |
| Calls | direct, inlining since 2024 | direct, inlining | generic (pasted template) | CallDirect, inlining ≤ 60 instructions |
| Allocation | inline, escape analysis | inline, object allocation sinking | generic | inline bump + escape analysis |
| Registers | one forward pass, spills to stack | linear scan | 7 GP, all forgotten at each template | 10 GP, kept across fast paths |
| Deopt | eager + lazy, frame states, reopt | OSR exit, reopt | eager, no inlined frames, revert for good | eager, inlined frames, virtual objects, reopt |

## 8. Decisions

1. **Commit to option B** of docs/74 §0: an SSA IR for hot functions only, while the baseline path
   stays IR-free. docs/74 left this open. `-tier2 b` exists, but it is not the default and has no
   plan. Recommended: the target is Maglev's level, and a template relink (option A) cannot inline,
   sink allocations or keep objects in registers across a loop.
2. **Order: handoffs and docs/91 first, tier 2 after.** Recommended. Tier 2 can only speed up the
   code it covers. §2 shows where the time is today, and much of it is outside any tier-2 body: Go
   handoffs, kernels, the collector. Tier-2 steps 1-2 (§5) need docs/91's entries.
3. **Object refs in registers between safe points, with fast paths that are not safe points**
   (§4.2, §4.4). Recommended. It is safe because the collector does not move objects and a slow
   path writes back first. It gives up the simplicity of "every template is a safe point". A
   copying nursery later would need register maps.
4. **Inlining with inlined-frame materialization, then escape analysis with virtual objects**
   (§4.5, §4.7). Recommended, in that order and each behind its own deopt-everywhere stress leg.
   Escape analysis is what moves chaos, and it needs inlining.
5. **Reoptimize instead of reverting for good** (§4.8): per-guard counters, recompile with new
   feedback, and a generic node for a guard that failed before. Recommended. Today's permanent
   revert (tier2_native.go:72-80) loses any function whose feedback was wrong once.
