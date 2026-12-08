# 07 — Runtime layer

A runtime executes an artifact's bytecode. Each language has its own: `internal/js/runtime` and
`internal/py/runtime`. A runtime owns its language's object model and builtins, interprets bytecode,
links functions to machine code, and performs every operation machine code hands off. It decides
*when* code links or tiers up; the baseline linker (`internal/baseline`) and the second tier
(`internal/tier2`, `internal/hot`) decide *how*.

## Tiers and when code moves between them

- **Bytecode interpreter.** A Go loop over the register bytecode. It runs everything on a platform with
  no backend and everything under `js.WithInterpreterOnly` / `-tier bytecode`. It also steps each
  instruction that machine code hands off.
- **Baseline machine code, AOT** (the default, `-tier aot`). Every function is linked from its
  instructions' templates when its unit loads ([67-baseline-tier.md](67-baseline-tier.md),
  [71-no-visa.md](71-no-visa.md)).
- **Baseline machine code, JIT** (`js.WithJIT`, `-tier jit`). Each function counts its calls and loop
  back edges in one counter and links at a threshold. A hot back edge in a running bytecode activation
  moves that activation onto the new code in place (OSR, [64-osr-entry.md](64-osr-entry.md)).
- **Second tier** (opt-in, `js.WithTier2`, [74-hot-tier.md](74-hot-tier.md)). A hot function first runs
  a recording body whose sites record feedback. It is then compiled on a background goroutine from its
  bytecode and that feedback, and installed in place of its baseline code at the runtime's next safe
  point.

Python uses the same tiers on the same linker, for hot functions only ([75-python-baseline.md](75-python-baseline.md)).
Python threads are goroutines under one GIL ([56-two-engines.md](56-two-engines.md)).

Linking is linear in a function's size and has no intermediate representation, so tiering up adds no
compile pause. `eval` and `new Function` take no special path: their code is bytecode like any other,
and links like any other.

## The frame

A frame is the same in every tier: window slot r at `window + 16r`, holding its kind then its payload;
the metadata past the window (`this`, the function object); and the constant pool in the same 16-byte
layout. Frames live on the arena's stack (`mem.HdrStackSP`), so the collector, a throw and a stack trace
read them the same way whichever tier pushed them.

- **Baseline code** keeps nothing in registers across instructions. At every instruction boundary every
  slot holds a valid tagged value.
- **Tier-2 code** keeps values in registers only between safe points. It writes them back before any
  kernel call that can allocate, throw or re-enter, and before any exit to Go.

## Templates, kernels and handoffs

A template inlines only the common case of its instruction: moves, constants, jumps, Number arithmetic
and comparisons, truth tests. Everything else calls a **kernel** (`internal/jitcore`):

- hand-written per architecture, emitted once per process, reached through the entry table whose
  address is in the arena header (`mem.HdrJitCore`, [63-jitcore.md](63-jitcore.md));
- finishes the common cases of property access past the site's cache, calls, allocation, boxes and
  upvalues, and the native builtins ([69-native-builtins.md](69-native-builtins.md)).

An operation neither finishes is a **handoff**: the interpreter steps that one instruction in the same
frame, and the code resumes at the pc the step leaves. A host function called from machine code gets
its arguments in the caller's operand region, as arena values ([70-arena-builtin-abi.md](70-arena-builtin-abi.md)).

## Calls

Every function has an entry in the **native function table** in the arena (`mem.HdrFnTable`), indexed
by its flat function id (one id space across all the units a runtime has loaded). An entry holds the
function's code, frame size, parameters, constant pool and flags.

The call kernel:
1. checks the callee's target against the table's entry count;
2. enters the callee's code directly, with no exit to Go.

A function linked later publishes its entry when it links. A callee that needs Go to set up its
activation is flagged `FnTabFlagNoDirect`, and the kernel hands off instead. Examples: a mapped
`arguments` object, a generator, a class constructor, a realm switch.

## Leaving machine code

Machine code leaves only at a bytecode instruction, with the frame in the shared layout:

- **Handoff.** The interpreter steps the instruction and the code resumes.
- **Failed tier-2 guard.** The live values are written back, and execution continues in the function's
  baseline code at the same instruction, at `Offsets[pc]`, which every baseline function has.
- **Yield.** A back edge or entry check that sees Go's preemption request, a tick of the second tier's
  hotness counter, or a background compile ready to install returns to the driver, which resumes the
  code where it left ([55-loop-yield.md](55-loop-yield.md)).

Nothing is reconstructed on any of these paths.

## Safety implementation points

The guarantees and why they hold are in [08-safety-model.md](08-safety-model.md). The runtime's part:

- **Allocation.** Machine code allocates only inside the allocation buffer Go carved out under the
  cap, and hands off when it cannot. When the buffer is a free block that ran out, it first moves on
  to the next of the free blocks Go took for it behind the buffer (the refill batch, `mem.HdrLabBatch`,
  jitcore's labRefill), which Go counted as allocated when it took them, so moving on changes no
  count and stays under the collection trigger.
- **Interrupt.** Machine code polls `mem.HdrInterrupt` at function entries and back edges; the
  interpreter at its safe points; Go builtins through `vm.poll`.
- **Collection.** It runs only in Go, at a safe point, a handoff or an allocation that machine code
  handed off. Every frame on the arena stack is walkable there.

## eval and scope

Direct `eval` sees its enclosing lexical scope: its code is compiled with free names resolved against
the enclosing function's bindings (frame slots and closure cells), not against globals. Indirect `eval`
and `new Function` compile in global scope only. test262's `eval` and scope cases are the conformance
gate for this rule.
