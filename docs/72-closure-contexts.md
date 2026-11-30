# 72. Closure contexts

Status: design (2026-11-15). Built: increment 1 (§12): the cell, the ops in the JavaScript VM, the
trace and the heap graph; and from increment 3 the read templates and the store and allocation
kernels. The compiler does not emit the ops yet.

## 1. Why

A JavaScript local that a nested function captures lives today in a box of its own (flat closures,
`internal/js/runtime/closure.go`):

- at scope entry, `OpBoxLocal` turns the local's register into a `KindBox` holding a 24-byte
  `TagValueBox` cell; in machine code each is a call of the `HandBoxLocal` kernel;
- in the defining function, reads and writes are `OpGetBox` / `OpSetBox` on that register;
- a closure's birth (`OpMakeClosure`) allocates a `TagUpvals` array holding one box ref per free
  variable, copied from the building frame: from a boxed register (`FromParentLocal`), from the
  builder's own upvalue array (a transitive capture), or into a new box (`ByValue`);
- in the closure, `OpGetUpval i` reads the running function object, its function cell, the upvalue
  array, the box, then the value: five dependent loads and three guards in the inline template
  (`codegen/arm64/template.go`, `OpGetUpval`).

Census of the Next.js bench app (bytecode tier on arm64, 100 measured requests after 40 warm ones,
2026-11-15, base 0f86b69c; the instrumentation was a scratch patch, not committed). Per request:

| what | per request | share of the 423,777 ops |
| --- | ---: | ---: |
| `GETUPVAL` | 21,866 | 5.16% |
| `GETBOX` | 10,935 | 2.58% |
| `SETBOX` | 2,256 | 0.53% |
| `SETUPVAL` | 1,598 | 0.38% |
| `BOXLOCAL` (one box allocation each) | 5,908 | 1.39% |
| `MAKECLOSURE` (one upvalue array each) | 723 | 0.17% |

- The 5,908 boxes come in 1,133 runs of consecutive `BOXLOCAL` (a scope's entry): 5.2 boxes per run
  on average, 392 runs of 8 or more.
- The 723 closure births carry 3,450 captures: 943 from a boxed local of the builder, **2,346 (68%)
  transitive** (copied out of the builder's own upvalue array) and 161 by value.
- Machine-code attribution (11-15): upvalue reads were about 1.4% of Next CPU.

V8 keeps every captured variable of a scope in one **Context**: a heap object with a link to the
enclosing context and one slot per captured variable. A closure holds one pointer, its creation
context; a free variable is a (depth, slot) pair resolved at compile time; the running function keeps
its context in a register. Moving to that model here:

- 5,908 box allocations and kernel calls become about 1,133 context allocations;
- the 723 upvalue arrays and their 3,450 copied refs disappear: a birth stores one context ref;
- a free-variable read becomes two dependent loads from a register (§5), not five.

## 2. The context cell

A shared arena layout (both languages may use it, §9), `value.TagContext`:

| offset in the body | size | field |
| --- | --- | --- |
| 0 | u32 | `CtxParentOff`: the enclosing context's ref, 0 at the outermost |
| 4 | u32 | `CtxLenOff`: the slot count |
| 8 + 16i | 16 | slot i: a tagged `Value` (kind word, payload word) |

- `CtxSlotsOff = 8`: the slots start 8-byte aligned after the 8-byte cell header, like a value box's
  value. Slot names live in the compiler's shape table (§3), not in the cell.
- The collector traces the parent (a `Mark`) and pushes each slot's value; a `KindBox` slot (a cell
  slot, §8) traces its box like any value. One arm in `internal/heap/trace.go`, shared.
- A store into a slot takes the generational barrier, as `Heap.WriteBox` does: a tenured context may
  receive a young value.
- The heap graph (`internal/js/runtime/heapgraph.go`) shows a context as a node of type closure
  context, edges named by the shape's slot names (as V8 snapshots name context variables), and a
  `previous` edge to the parent; a closure's `context` edge points at it. The upvalue-array node
  stays for box-mode closures. Until `ContextShapes` exists, the node is `system / Context` and its
  slot edges are named by slot index.

The closure keeps its context in the function cell's existing `FuncUpvalsOff` word: it holds a
`TagUpvals` (box mode: Python, and JavaScript functions §8 keeps on boxes) or a `TagContext`
(context mode). `FuncProto.UsesContext` says which, so every reader knows statically; the collector
and the heap graph dispatch on the target cell's tag. The function cell keeps its 32-byte body.

## 3. Scopes and slots (compiler)

The capture pre-pass (`internal/compiler/capture.go`) stays the authority on which bindings a nested
function may resolve: its superset rule is what makes boxing sound, and it is what makes slot
assignment sound. On top of it:

- A **scope with at least one captured binding** gets a context: the function scope (parameters,
  `var`s, top-level lexicals, hoisted function declarations, the named function expression's
  self-binding, a derived constructor's `this` box), a brace block with captured lexicals, a loop
  head with captured per-iteration bindings, a `catch` parameter scope, a class scope's name binding.
- Each such scope's captured bindings get slots in declaration order; uncaptured bindings stay in
  registers exactly as today (no context traffic for them).
- Each context lives in a register of its own, allocated like a block-lexical slot. Code in the
  defining function reaches any of its own contexts at depth 0 through that register: block nesting
  costs nothing inside a function.
- The parent of a scope's context is the innermost enclosing context of the same function, or the
  function's **closure context** (the one it was born with) at the outermost.
- A function with free variables loads its closure context into a register at entry
  (`OpLoadClosureCtx`). A free variable resolves through the chain of contexts the compiler models
  statically: the function's own context stack, then each enclosing function's stack at the point
  where the closure was created. Its address is (hops from the closure context, slot).
- A function that allocates no context of its own passes its closure context on unchanged; hops skip
  functions without contexts, as in V8.
- `Artifact.ContextShapes` (with the compiler) holds per scope the slot names (Strings-pool indices)
  and the kind of each binding (var / let / const / class / param / function), for the heap graph's
  edge names and for later direct eval (§8), keyed by the function and its `NEWCTX` pc; the cell
  carries only its slot count.

## 4. Ops

New ops, 240-245 (`internal/bytecode`):

| op | operands | meaning |
| --- | --- | --- |
| `NEWCTX` | A=dst B=parent C=slots | R[A] = a new context, parent R[B] when it holds a context, C undefined slots |
| `COPYCTX` | A=dst B=src | R[A] = a copy of context R[B]: same parent, slots copied |
| `CTXPARENT` | A=dst B=src | R[A] = the parent of context R[B], undefined at the outermost |
| `LOADCLOSURECTX` | A=dst | R[A] = the running closure's context, undefined if none |
| `GETCTX` | A=dst B=ctx C=slot | R[A] = slot C of R[B]; the hole throws a ReferenceError |
| `SETCTX` | A=ctx B=src C=slot | slot C of R[A] = R[B] (no dead-zone check) |

- A context register holds `value.KindContext` (payload: the `TagContext` ref), an internal kind like
  `KindEnv`, never observable by JavaScript; the shared tracer marks it (parent chain and slots), and
  a `KindBox` stays what it was, so nothing that dereferences boxes can mistake a context for one.
- They are JavaScript ops until the Python VM implements them; then they join the core set.
- `OpMakeClosure` takes the context register in C when the child `UsesContext`; the birth writes that
  ref into `FuncUpvalsOff` and builds no upvalue array.
- `OpGetUpval` / `OpSetUpval` / `OpGetBox` / `OpSetBox` / `OpBoxLocal` stay: Python uses them, and so
  do box-mode JavaScript functions.

## 5. Reads and writes

- **Hops are hoisted.** A closure's chain never changes, so at entry the function loads the closure
  context and, for each depth its body uses, the ancestor at that depth (`CTXPARENT`), each into a
  register. Every access in the body is then depth 0: `GETCTX dst, ctxReg, slot`, the same two loads
  as today's `GETBOX` on a boxed register. A free-variable read goes from five dependent loads to two.
- **Dead zone.** A lexical slot holds the hole (`KindMissing`) until its initializer runs. The
  compiler stores the hole into each captured lexical slot at scope entry, where it emits
  `OpLoadTDZ` today. `GETCTX` throws on the hole, as `GETBOX` / `GETUPVAL` do (the compiler relies
  on these ops throwing). `SETCTX` does not check: an initialization stores without a check, and an
  assignment that may meet the dead zone reads the slot with `GETCTX` first, as the box path does
  through its `OpCheckTDZ` / `OpGetUpval` rules today.
- **Const and the function-name binding** keep their compile-time checks (`OpThrowTypeError` on an
  assignment; a sloppy write to the self-binding is dropped).
- **By-value captures** (`valuecapture.go`): a binding never written after a closure's birth keeps
  its register in the defining function and becomes a snapshot slot, stored once before each birth
  that needs it. The defining function's reads stay register reads.

## 6. Loops

- `for (let i …)`: CreatePerIterationEnvironment is `COPYCTX` at the iteration step when the head's
  bindings are captured (where `emitFreshIterationBoxes` re-boxes them today), so a closure from
  iteration k keeps iteration k's `i` while the copy carries the value into k+1.
- A loop body block with captured lexicals allocates its context at each entry (`NEWCTX`), exactly
  where today's block entry boxes them.
- `for-in` / `for-of` heads with captured `let` / `const`: one `NEWCTX` per iteration.
- A `continue`, `break` or exception leaving a block needs no context restore: a context is a
  register, not a "current context" that would have to be popped.

## 7. Generators and async functions

A generator's or async function's frame is heap-resident (`TagFrame`) and its registers survive a
suspension; context registers are registers. Nothing else changes: the parked frame is traced, the
contexts through it. The baseline tier's generator frames (docs/68) and OSR entry (docs/64) see
ordinary slots.

## 8. eval, with, arguments, modules: cell slots

Some bindings are aliased by something that is not a context: a direct eval's environment records
(`EnvExpose` publishes a register's box by name, `OpEnvPublish`), a `with` body's runtime
resolution, a sloppy function's mapped `arguments` (it shares the parameter's box), a module's live
export and import bindings (`OpAliasImport` shares the box). Such a binding becomes a **cell slot**:
its context slot holds a `KindBox`, and access is `GETCTX` then `GETBOX` / `SETBOX` (one more load,
today's cost). This keeps every aliaser working unchanged.

Rollout:

1. First, context mode is decided per **nest**, a top-level function together with every function
   nested in it: the whole nest is context mode when no function in it (the top-level one, any
   ancestor of it, or any descendant) has an env role (`EnvRole`, `TopLevelEval`), a `with`, a
   module's top level (`moduleMain`), or a mapped `arguments` with a captured parameter. Otherwise the
   whole nest stays box mode. Looking only at ancestors is not enough: in
   `function P(){ let x = 1; return function C(a){ arguments; return () => a + x; }; }` the mapped
   `arguments` is C's, P would be context mode, and C would need an upvalue box for `x` that P never
   makes. With the decision over the whole nest, no closure ever needs both an upvalue array and a
   context. `<main>` of a script has no
   captured locals (its names are globals); CommonJS modules are functions, so the Next server bundle
   is in context mode from step 1.
2. Then cell slots extend context mode to those nests one aliaser at a time: module bindings first
   (ESM servers), then mapped arguments, then env records (an env shape's slot becomes a (context,
   slot) reference instead of a box register, or the box stays in a cell slot).

A box-mode parent with a context-mode child would need both; rule 1 never produces it.

## 9. Python

Python keeps CPython's cells. A function's `__closure__` is a tuple of cell objects whose
`cell_contents` is readable and writable, and `nonlocal` writes through them; the cells are today's
boxes (`internal/py/runtime/pyfunc.go`: `newBox`, `newUpvals`, `closureTuple`), refcounted with the
arena GC (docs/65). Any function object reaches `__closure__` at any time, so a cell is never
statically unobservable: mapping Python cells onto context slots would need a cell object per slot
on demand and identity across reads, which costs more than it saves.

So contexts are a JavaScript compiler choice over a shared layout: the Python compiler keeps
emitting `BOXLOCAL` / `GETBOX` / `GETUPVAL` / `MAKECLOSURE` with upvalue arrays, those ops' templates
and kernels stay shared, and the `TagContext` layout, its trace and its templates are Python's to use
unchanged (a comprehension or class-body scope could, where nothing can observe a cell) once its VM
implements the context ops. `Heap.WriteContextSlot` already calls the refcount hook as `WriteBox`
does, but `CopyContext` and the `COPYCTX` kernels copy slots without it, and Python's refcounting
(`rc.go`, `cycles.go`) has no `TagContext` arm: before Python emits a context op, a copy must
increment each copied slot's count and both files need the arm, or counts fall short (a
use-after-free).

## 10. Machine code

Templates (both arches, docs/71) and kernels:

- `GETCTX`: inline, like `GETBOX`: guard the register's kind, load its payload, load the slot's kind
  and payload, hand off on the hole.
- `SETCTX`: a kernel at first (barrier and the remembered set, like `HandSetBox`); inline later with
  the barrier's fast check.
- `CTXPARENT`, `LOADCLOSURECTX`: inline, one or three loads.
- `NEWCTX` / `COPYCTX`: a kernel that bumps the cell and fills or copies the slots; `NEWCTX` with few
  slots may inline like a birth.
- The birth template (`EmitBirth`) for a context-mode child writes the context register's ref into
  `FuncUpvalsOff`: no upvalue array, no transitive copies, no by-value boxes.
- The closure splice (`OpClosureUpvalBox`) reads the callee's context instead of its upvalue box: a
  callee's free variable is (hops, slot) from that context, known statically from the callee's proto.
- A kernel change regenerates `internal/jitcore` (`go generate`: `kernels_<arch>.s` and `.go`) and
  the baseline stencils (amd64 on an amd64 server, arm64 on an arm64 machine: they depend on the generating
  CPU), guarded by the two `TestUpToDate` tests; a template change regenerates the template goldens on
  both arches.

## 11. What stays the same

- Uncaptured locals: registers, no change.
- The capture pre-pass, its superset rule, and the panic on an unboxed capture (it becomes "a capture
  with no slot").
- Box mode in full, for Python and for the nests rule 1 leaves on boxes.

## 12. Increments

1. **The cell and the ops** (built). `TagContext` and `KindContext`, the heap helpers
   (`internal/heap/context.go`), the trace arms (a context value, a function cell's context, a
   remembered tenured context), the heap-graph node, the six ops in the JS VM, the liveness operand
   roles, `FuncProto.UsesContext` (it reserves and fills the funcObj slot). In this increment the
   baseline tier handed the new ops and a birth into a context to the bytecode tier (increment 3
   replaces that). Tests (`context_test.go`, both tiers):
   hand-assembled closures over a two-level chain read, write and copy contexts and hit the dead zone,
   across a collection with sweep poisoning.
2. **The compiler, behind a test option** (as shapes did with `SetShapesForTest`): context mode for
   nests (§8 rule 1), function and block contexts, per-iteration copies, hoisted hops, by-value
   snapshot slots. Gates with the option on and off: test262 Statements and Expressions on both tiers
   and both arches (closures, TDZ, loops, generators), `internal/js/runtime` closure tests, the
   nodejs suite. Bytecode goldens and the Python golden (the opcode fingerprint) regenerate.
3. **Templates and kernels**, both arches: §10, the birth template, the closure splice. Gate: the
   machine-code share and handoffs per request on Next (no new handoffs), zero `GETUPVAL` / `BOXLOCAL`
   left in context-mode nests. Built so far: the inline `GETCTX`, `CTXPARENT` and `LOADCLOSURECTX`
   templates, the `SETCTX` (barrier fast check as `STOREBOX`), `NEWCTX` and `COPYCTX` (bump
   allocation) kernels, and the birth into a context (`EmitBirth` stores the context register's ref at
   `FuncUpvalsOff`), both arches; `context_test.go` counts handoffs: only a dead-zone read hands off.
   Left: the closure splice.
4. **On by default.** A/B on Next (the integrator's harness). Expected from §1: about 4,800 fewer
   allocations and kernel calls per request at scope entry, 723 fewer upvalue arrays, 2,346 fewer
   transitive copies, and about 37,000 accesses per request at two loads instead of up to five.
5. **Cell slots** (§8 step 2): modules, mapped arguments, env records.
6. Retire what is left unused of box-mode JavaScript (Python keeps it).
