# 67. A baseline tier: native code at ~100 ns per bytecode op (design)

Compiling the server code of a Next.js app (7 files, 3,977 functions, 149,275 bytecode ops) to native
code takes 31.2 s on an M4: 0.13 s to parse and emit bytecode, 7.7 s to lower to visa (2.54 M visa
instructions, 17 per bytecode op) and 23.5 s in the backend. That is about 210 µs per bytecode op. Under load the
server never settles: functions keep crossing the tier-up budget, each compile takes milliseconds to
seconds, and a big function's lowering runs 4 s and is then refused. V8 puts a function that has run
a little onto baseline machine code in microseconds.

The goal is 100×: every function the program runs on native code for ≤ 2 µs per bytecode op, the whole
corpus in ≤ 0.3 s. The optimizing pipeline keeps its job, but only for the functions where its code
pays for its compile.

## Why the pipeline itself cannot get there

The pipeline is getting faster, and stays byte-identical while it does: the table-driven `visa.Effects`
(3709a2f0) and the copy-chain index rescan (fdf0e47c) take the backend from 23.5 s to 17.0 s, with every
function's machine code unchanged. More of that is possible (the copy-chain scans are 7.9 s, the
lowering's range split 1.5 s), but the arithmetic caps it. With a backend that cost nothing, the lowering
alone is 52 µs per bytecode op, 25× over the budget. Its work is per visa instruction, 17 of them per
op, through a typing fixpoint, emission, exit maps, range splitting and register compaction. Even with
every analysis off, lowering 17 instructions per op and then encoding them would still cost an
estimated 1–2 µs per op. That is the whole budget, with nothing left for exit tables, mapping and installation.

V8 has the same split. Sparkplug compiles bytecode to machine code in one pass with no IR, keeping
the interpreter's frame layout, every value in its interpreter register slot. Maglev and Turbofan
compile only what the feedback says is hot. warp gets a baseline tier between the interpreter and today's
pipeline:

| Tier | Compiles | Cost |
|---|---|---|
| interpreter | nothing | — |
| **baseline** (new) | every function on its first calls | ~100 ns per bytecode op |
| optimizing (today) | the hot functions, in the background | ~210 µs per op today, falling |

## 1. Stencils come from the shared lowering

A baseline compile copies one machine-code stencil per bytecode op and patches its fields
(copy-and-patch). A hand-written template per op would be a second lowering, which the design forbids
(docs/60). Every stencil is instead the **shared lowering of one bytecode op**, encoded by the existing
backends, produced at `go generate` time the way `internal/jitcore/gen` produces the kernels. The
generated files are checked in, and a test fails when they are stale.

The lowering runs in **generic mode** for a stencil:

- every bytecode register is `rtVal`, a tagged value in its canonical pair: payload `Reg(r)` and kind
  lane `kindReg(r)`, the kind word of slot r (docs/66 §2);
- no neighbour analyses: `keyIsLen`, `rmwK`, `chainFlag`, `setIndexRun`, the literal-site and closure
  state are all off, because each one needs facts about other ops;
- compact sites (`outsideLoop`): the inline IC check stays at the site, and a miss calls the jitcore
  primitive (docs/63);
- an epilogue writes any register whose type the op made static (a boolean, a number, a string) back
  to its canonical pair, as the lowering's edge canonicalization does, so after every op the window
  is a bytecode frame.

`lowerOne` and `lowerPyOne` are the entry points with their existing signatures. The arguments select
generic mode: all-`rtVal` types, nil object and closure state, `outsideLoop` true.

A stencil is keyed by:

- `(lang, op)`;
- **the operand equality pattern**: which of `dst`, `a`, `b`, `c` name the same register. The lowering
  is correct for the aliasing it sees, so a stencil must be lowered seeing exactly the aliasing it will
  be patched for. That is at most 5 patterns for three register operands, and only for ops that have
  them;
- **the range class of each patched field** where the encoder picks a form by value: a slot
  displacement inside the unsigned imm12 range, a constant-pool index inside or past 4095;
- the per-op variants the lowering bakes in as immediates: a call's argument count up to a cutoff the
  census sets, and a jump that is a back edge (it adds the interrupt poll and the tier budget spend).

A stencil's fields are found by encoding it at several placeholder values, and certified over their
whole range. Operands reach the machine code through derived values: an IC site becomes a displacement
into the IC cell, a constant index a constant-pool offset, an upvalue index a box-slot displacement.
Tracking that provenance through every lowering arm and pass is not practical. The encoded bytes show
where each value landed.

- The generator encodes the stencil prog at placeholder values P, P+1 and P+2 for each field, one field
  at a time. The words that differ are the field's sites; the per-unit delta gives the patch rule, and
  the third encoding checks it is linear.
- Stencil mode fixes every value-dependent encoder choice: immediates are materialized at full width
  (the four-instruction `movz`/`movk` chain on arm64, `movabs` on amd64), branches are far, and an edge
  out of the stencil (to the next op, a jump target, the handoff) is a fixed-width `B rel26` or
  `jmp rel32`.
- A field whose encoder form depends on its range (a slot displacement inside or past the unsigned
  imm12 range, a constant index inside or past 4095) gets one stencil per **range class**.
- **Certification.** Each field is patched to the class's boundaries and to a spread of values inside
  the class, and the result must equal a fresh encoding at that value, byte for byte. A form the patch
  rule does not cover, a placeholder some pass folded, or an instruction count that depends on a value
  fails `go generate`. It never yields a stencil that is wrong for other operands.

**Sites are kernel-first.** An optimized site keeps its fast path inline: the IC probe and load, and
the getter call it can inline from the profile (docs/63). A baseline site is a call and an exit. The
probe (`TestZZStencilProbe`) lowered every corpus instruction with all registers dynamic. Built that way,
a generic `GETPROP` is 80 visa instructions and 1.6 KB, `SETPROP` 1.2 KB, `SETINDEX` 3.8 KB and
`CONSTRUCT` 2.4 KB: 348 B per op on average, more than today's optimized code (268 B). In stencil mode
the shared lowering gives each such site its kernel-first shape:

1. load the operand pairs;
2. call the jitcore primitive, which for a baseline site starts with the own-slot probe;
3. on `KindMissing`, take the site's one service exit (`SvcGetMemberIC` handles getters, proxies and
   exotic receivers);
4. store the result.

That is V8's shape for Sparkplug, which calls `LoadIC_Baseline` for every property load. The mode is a
flag the sites read, not a second lowering.

```go
// internal/codegen/stencil (format; the bytes come from encodeOnce in stencil mode)
type Reloc struct {
	Off    uint32
	Form   uint8 // the instruction field: imm12, a movz/movk imm16, rel26, a disp32, an imm64, ...
	Source uint8 // dst/a/b/c, a call region slot, const, IC site, fn id, exit, resume, edge
	Delta  int32 // the field's change per unit of the source, from the differential encodings
}

type Stencil struct {
	Code   []byte
	Relocs []Reloc
	Exits  []ExitTemplate // service / call / kernel / handoff: descriptor, resume offset, scratch roots
	Temps  uint16         // scratch slots it uses
}
```

## 2. The baseline frame is a bytecode frame

A baseline activation's frame is:

- the bytecode window `[0, NumRegs)` (kind in word 0, payload in word 1, the interpreter's layout);
- the metadata reserve at docs/66 §1's offsets;
- then a scratch bank of `max Temps` slots for the stencils' temporaries.

At every op boundary and at every exit, each window slot holds a valid tagged value. That one rule gives
the rest for free:

- **Collection.** The interpreter's collector walks a bytecode frame's whole window (gc.go,
  `WalkFrames`), so a baseline frame keeps exactly what the interpreter keeps. Its shell prog carries an
  `ExitTable` built from spans: one pair span per window register over every exit, plus each exit's
  scratch roots, which the generator computed once per stencil with the existing `exitMapBuilder`. The
  table is O(NumRegs + exits) per function, and `markLoweredFrame` reads it unchanged.
- **Deoptimization is a handoff.** Baseline code speculates on nothing, so nothing deoptimizes. An
  instruction with no stencil (anything but a return) is a handoff exit, `SvcBaselineOp`: the
  interpreter steps that one instruction in the frame (`dispatchSteps`; the calls it makes run to their
  return), and the code resumes at the offset of the pc it reports. A throw leaves the step for the
  driver, which delivers it like a throw from any exit: a handler of the frame completes the
  activation on the bytecode tier (`dispatchLoweredContinuation`). Nothing is reconstructed, and
  `ContinuationLive` is nil because no slot was ever dead to the collector.
- **OSR out** (baseline to optimizing) is OSR from a bytecode frame, docs/64's contract as it stands.
  **OSR in** (interpreter to baseline) at a loop header is a jump to the op's offset, once the frame has
  room for the scratch bank (the interpreter's frame is the top of the stack at a back edge, so it can
  grow).
- **Depth.** The frame is the bytecode frame plus a small, bounded bank, so recursion runs as deep as
  under the interpreter.

Each stencil therefore obeys one rule, and its verifier checks it: no exit between the two stores of a
pair (docs/66 §3), and a destination is written only after the op's last exit, so a throw leaves the old
value in place.

## 3. A compile is a patch loop

```go
for pc := 0; pc < n; pc++ {
	op, a, b, c := bytecode.DecodeAt(code, entry+pc*bytecode.InstrSize)
	st := stencilFor(lang, op, a, b, c) // table lookup: equality pattern, range classes, variant
	off[pc] = len(out)
	out = append(out, st.Code...)
	for _, r := range st.Relocs {
		patch(out[off[pc]:], r, a, b, c, &sites) // slot disp, imm64, IC site / exit ordinals, edges
	}
	appendExits(&plan, st.Exits, off[pc], pc) // the service and call tables the drivers read
}
resolveEdges(out, off)
```

The IC sites and exit ordinals are assigned in bytecode order, which is the order the optimizing
lowering assigns them in (icsites.go). Kernel calls take an ordinal too, so the parked-frame lookup
attributes every exit. A test checks the tables are dense and strictly increasing for every corpus
function.

| Per op | Measured or estimated |
|---|---|
| decode | 7.2 ns (measured over the corpus) |
| table lookup, copy of ~200 B, 4–12 patches, 0–3 table appends | 50–100 ns (estimate; increment 1 measures it) |

Per function come the shell prog, its exit table, and the mapping (16 ms for 3,903 functions in a
timed run with one `mprotect` each). The
corpus total is about 15 ms for the ops and 20–40 ms for the functions: **~1,000× under today**, so the
100× target holds even if the estimates are off by 10×.

Code size is a budget, not a by-product. Today's optimized code averages 268 B per bytecode op (39 MB for
the corpus, 86 MB mapped in whole pages). Baseline sites are kernel-first (§1), so a stencil is mostly a
call and an exit. A stencil that still grows large has its body moved into a primitive. Increment 1
reports bytes per op, and the gate is ≤ 200.

## 4. Calls, properties and exits: nothing new at runtime

A baseline function uses the mechanisms optimized code uses today, placed by patching instead of
lowered per function:

- **calls**: the outgoing arguments at SP (`CallAtSP`), the per-function call stub, and a direct call
  when the callee has native code, else an exit;
- **property access**: the inline own-slot IC check, and a jitcore call on a miss (`KernelGetDyn*`,
  `SetNamed*`);
- **services**: exits at SP for JavaScript; Python keeps its operands in the frame.

The drivers (`driveNativeExits`, `ServiceAt`, `CallAt`) see the same `serviceSite` and `callSite` tables.
The runtime changes are the tier decision and the handoff exit; the drivers' exit handling stays as it is.

## 5. Tiering

- **Baseline**: on a function's fourth call (`baselineLinkCalls`; measured on the Next server, where
  linking at the second call cost 0.13 s more before the first answer and bought no throughput),
  synchronously in `lowerLazy`'s place. Each op is compiled once, in ~100 ns, which costs about what
  interpreting it a few times does.
- **Optimizing**: today's budget (`TierCalls`, the loop budget, the big-function deferral), now spent
  from baseline code: the prologue keeps the hot counter, and back edges spend the budget cell. The
  compile runs on the background JIT. New calls use the optimized code once it is installed. A running
  baseline activation finishes, or OSRs up at a loop header.
- The thresholds are measured, not asserted: the Next server's time to steady state and its request
  throughput, plus the bench set, against today and against node.

## 6. What it does not cover yet (each a census line, driven to zero)

- **Ops without a generic arm.** Some lowerings refuse an `rtVal` operand. Each becomes a generic arm
  in the shared lowering, which helps the optimizing tier too, or a jitcore primitive. A handoff is a
  tracked count, never a permanent category.
- **Handlers** are in: `PushHandler`/`PopHandler` have stencils, and the three ops whose lowering
  differs under a handler (a return, an iterator step, a rest drain) are keyed by whether the
  instruction is covered (`compile.CoveredInstrs`). A caught throw resumes the frame's own code at
  the handler's instruction (`loweredLocalCatch`); optimized code still finishes the activation on the
  bytecode tier.
- **Env-mode functions** (direct eval, `with`) stay on the bytecode tier: their activation environment
  comes from the interpreter's calls alone (`installFrameEnv`). Running them on baseline needs the native
  entry to install it, and the env slots in the shell prog's exit maps.
- **Derived constructors** run on the bytecode tier for both native tiers (`super.go`): the construct
  path reads no `this` back from a native frame.
- **Async** (192) and generators (4): the park and resume services, on frames that are already
  bytecode-shaped. On the Next corpus they are 196 functions and 22,359 instructions; of the other
  3,781 functions, 3,341 link with a stencil for every instruction (11-11), and the rest step 658
  instructions, led by `FORINALIVE`, `ITERSTEP`'s generic done flag, `SETPROTOOBJ` and `ITERCLOSE`.
- **Python**: `lowerPyOne` in generic mode, with stencils that keep the refcount rules docs/65 gives the
  native tier. That needs its own increment.
- **amd64**: the same generator and the amd64 encoder's stencil mode. Only the relocation forms
  differ.
- **Frame size.** A byte access to a slot reaches 255 slots in the imm12 form. The corpus maximum is
  89 registers (median 4, p99 31). A bigger function selects the wide range class, so it is never
  refused.

## 7. Increments

1. **arm64, JavaScript.** The generator, stencil mode in the arm64 encoder, certification, and stencils
   for the ops that make up ≥ 95% of the corpus (the top 45 of 135 ops), with handoffs for the rest;
   functions with handlers or generators, and async functions, stay on today's path. Tests:
   - a census (`TestZZBaselineCensus`): ns per op, bytes per op, refused and handoff counts over the
     Next corpus;
   - the exit-table density check;
   - a scratch-poison leg (docs/66 §3), so a missing scratch root fails;
   - recursion depth equal to the interpreter's;
   - the test262 corpus and the runtime suite with every function on baseline from its first call
     (`SetBaselineForTest`, like the shapes legs).

   Gate: ≤ 150 ns per op, ≤ 200 B per op, the corpus and suites at parity with the native leg.
2. **amd64**, handlers, and the code arena: functions packed into shared executable pages, using
   `MAP_JIT` with per-thread write protection on macOS and a dual mapping on Linux, so page rounding no
   longer doubles the mapped size. Landed (11-11): `internal/execmem`, 64-byte-aligned blocks in 16 MB
   chunks; a function costs a copy (283 ns on the M4, 269 ns on an Atom) instead of a mapping (2.3 us
   and 25 us).
3. **Async and generators**; the tiering policy on by default (baseline, then optimizing), measured on
   the Next server and the bench set on both arches; OSR into baseline.
4. **Python.**

Baseline stays off by default until increment 3 passes on both architectures. Each increment keeps the
optimizing tier's machine code byte-identical for every function it compiled before (the corpus
golden), unless a commit says why it changes.
