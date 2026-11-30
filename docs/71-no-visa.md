# 71. No visa: machine code from bytecode through hand-written templates and kernels (design)

Decided 2026-11-14. The run-time compile path loses its intermediate representation: each bytecode
instruction links from a **hand-written template**, per architecture, and everything past a template's
few inline bytes is a **hand-written jitcore**. visa, the lowering, the visa optimizer and the
optimizing backends are deleted once the templates and kernels cover what they do.

## Why

- Compile cost. The visa pipeline costs 24.7 s for the Next.js server corpus on an M4 (lowering 7.7 s,
  emit 17 s, superlinear: one 2,545-op function took 21 s). Linking templates is linear: the baseline
  tier links the same corpus in 70 ms, and the template link has the same shape.
- Bytecode to machine code is close to 1:1 once the work an op does past its fast path lives in kernels.
  The 17 visa instructions per bytecode op (35 in big functions) are inline fast paths and guards; the
  kernels already hold that work.
- Code size. jitcore exists to keep per-site code small: a site is operand setup and a call, the
  routine is shared. Templates follow that rule.

## The frame

The baseline frame (docs/67 §2): window slot r at window+16r, its kind then its payload; the metadata
reserve past the window (`this` at NumRegs+1, the function object at NumRegs+2); the constant pool in
the same 16-byte layout. At every op boundary every slot holds a valid tagged value, so the collector
walks the window, a throw needs no reconstruction, and an op a template does not finish is a
**handoff**: the bytecode tier steps it in the frame (`SvcBaselineOp`) and the code resumes at the pc
the step leaves.

## Templates

- A template inlines only what is no bigger than a kernel call: a move, a constant, undefined, a small
  integer, the TDZ sentinel, a jump, a Boolean-only test of a conditional jump.
- Everything else calls a kernel with the operands' slot displacements packed in one register; the
  kernel finishes the op, or returns to the site's handoff.
- The common case of an op whose kernel call costs more than its work runs inline ahead of the call:
  `===` and truth tests by kind, and + - * /, ++, -- and the relational comparisons of two Numbers
  (a NaN result takes the kernel, which stores it canonical).
- A switch's small-integer case tests (`LOADSMALLINT t,v` then `JUMPIFSTRICTEQ d,t`, repeated) link
  as one template at the chain's first instruction: the discriminant becomes an int32 once, then
  immediate compares, or a jump table for four or more values filling a third of their span. The
  linker takes a chain only when no branch or handler enters it past its first instruction, and
  stops one at 4096 tests (arm64's conditional branches reach 1 MB; the rest is the next chain); the
  instructions after it have no code of their own.
- Templates live in the backends (codegen/amd64, codegen/arm64) and use their encoders. The baseline
  linker takes an instruction's template ahead of a stencil, so stencils retire op by op.

## Kernels

- Hand-written per architecture with the same encoders, emitted once per process into a shared code
  page; the arena header points at their entry table.
- A leaf call with no machine stack and no arena window: amd64 `lea r11,[rip+ok]; mov rcx,ops;
  jmp [table+8·id]`, the kernel returning with `jmp r11`, or to the handoff right before `ok`; arm64
  `blr` with x30. Baseline code keeps nothing in registers across ops, so a kernel may use every
  scratch register.
- A kernel finishes the common cases of its op (arithmetic and comparisons on Numbers, ===, ToBoolean,
  boxes and upvalues with the young-box write rule, property access past the site's cache, calls,
  allocation) and hands off the rest.

## When code links

Two modes (user, 2026-11-14): **AOT** links every function to machine code as its unit loads (the
first call into a unit links all of it); **JIT** links only hot code.

- AOT is `WithNative` / `warp -tier aot`, the default.
- JIT is `WithJIT` / `js.WithJIT` / `warp -tier jit`. Each flat function counts its calls and its
  loop back edges in one counter; at `jitThreshold` (1000) it links, and the count starts again.
- A hot back edge in a bytecode activation moves that activation onto the new code (`osrEnter`): the
  frames share one layout, so the move grows the top frame in place to the code's frame size, puts a
  native sentinel where its call record was (kept aside in `osrFrames` for the stack walk and the
  legacy caller walk), and enters the code at the loop target's offset with the frame's own handler
  records above the driver's base. The activation comes back having returned or thrown, and dispatch
  leaves the frame as OpReturn does or throws from the caller's call. A generator's heap frame does
  not move; one born after its function linked resumes on the code.
- `ZZ_TIER=jit ZZ_JIT_THRESHOLD=2` runs the corpus and the runtime suite with every function's first
  activation moving at its first back edge.

## Order

1. Templates for the trivial ops; the compact kernel call; kernels for arithmetic, comparisons, NOT,
   ===, boxes, upvalues and `this`. Measured: template coverage of the Next corpus's ops and bytes per op.
2. RETURN and CALL; property ops and allocation kernels.
3. Every op covered (handoffs < 0.5% on Next); the generated stencil table and the run-time lowering go.
4. A bytecode-level optimizer chooses kernels and fused ops from facts; the optimizing tier goes.
5. Python ops; then visa, the lowering, visaopt, osrplan and the optimizing backends are deleted, and
   `.warp` stores bytecode.

Gates per step: both architectures green; the template link's ns per op and bytes per op; handoffs per
request on the Next gate.
