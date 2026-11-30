# Architecture

warp runs JavaScript and Python on one engine: one register bytecode, one memory arena with one set of
cell layouts, one machine-code tier per architecture. The two forces shaping every decision are
**safety** (untrusted code cannot corrupt the host or escape its budget) and **performance** (hot code
runs as machine code, and Go is only the slow path).

## End-to-end data flow

```
   JavaScript source            Python source
        │ internal/parser            │ internal/py/parser
        │ internal/compiler          │ internal/py/compiler
        ▼                            ▼
  ┌──────────────── PROGRAM ARTIFACT (internal/bytecode) ────────────────┐
  │  register bytecode for every function, core ops + per-language ops   │
  └──────────┬─────────────────────────────────┬────────────────────────┘
             │                                 │ link (internal/baseline)
             ▼                                 ▼
     bytecode interpreter            baseline machine code
     (internal/js/runtime,           templates per instruction (internal/codegen/{amd64,arm64})
      internal/py/runtime)           + kernels (internal/jitcore)
             ▲                                 │ hot functions, opt-in
             │  handoff: an instruction        ▼
             │  a template does not       second tier: SSA (internal/tier2) + back end (internal/hot)
             └──── finish runs in Go          │ failed speculation: back to baseline code at the same bytecode pc
```

A compiled program is an **artifact**: bytecode for every function plus its constants and metadata.
Functions refer to their artifact slot; the artifact can be written to disk (`.wjs`, `.wpy`,
`internal/warpfile`) and loaded without parsing or compiling again.

## Execution tiers

| Tier | What it is |
| --- | --- |
| Bytecode interpreter | A Go loop over the register bytecode. Runs everything on a platform with no backend, all code with `-tier bytecode`, and each instruction baseline code hands off. |
| Baseline machine code | Linked, not compiled: each bytecode instruction becomes its per-architecture **template**, a few inline bytes for the common case. The work past them is a **kernel** in `internal/jitcore`, hand-written assembly per architecture that templates call. Native builtins (docs/69) are kernels too. `-tier aot` (the default) links every function as its unit loads; `-tier jit` links hot functions only and enters running loops through OSR (docs/64). |
| Second tier | An SSA form of a hot function built from its bytecode and what its sites observed (`internal/tier2`), with registers allocated and code emitted by `internal/hot`. Guards check speculation; a failed guard writes back the frame and continues in the function's baseline code at the same bytecode instruction. Opt-in (`-tier2 b`, docs/74). |

Python uses the same tiers: its functions link on the same baseline linker (docs/75), hot functions
only, with exact reference counts kept by the templates. `-X native=0` keeps Python on the interpreter.

## Two languages

Each language has its own front end, interpreter and builtins, and shares everything below them:

| | JavaScript | Python |
| --- | --- | --- |
| Parser, compiler | `internal/parser`, `internal/compiler` | `internal/py/parser`, `internal/py/compiler` |
| Interpreter, builtins | `internal/js/runtime` | `internal/py/runtime` |
| Embedding API | `js` | `python` |

Shared by both: the bytecode format (`internal/bytecode`), the baseline linker, templates and kernels
(`internal/baseline`, `internal/codegen`, `internal/jitcore`), the memory arena and every cell layout
in it (`internal/mem`, `internal/value`, `internal/heap`, `internal/arenastr`), the host a program
reaches the system through (`hostos`) and host modules (`hostmod`). No cell layout belongs to one
language; [docs/56](docs/56-two-engines.md) records how Python was fitted onto the shared engine.

## Components

### Front ends
**Input:** source text. **Output:** the program artifact. Parsing, scoping and bytecode generation, with
the whole program in scope. A front end never runs guest code, never produces machine code and never
depends on a live heap.

### Interpreters and runtimes
Execute bytecode, own each language's object model and builtins, and perform every operation machine
code hands off. A runtime decides *when* code links or tiers up; the baseline linker and the second tier
decide *how*.

### Baseline linker, templates and kernels
`internal/baseline` links a function's bytecode into machine code from the templates of
`internal/codegen/<arch>`; `internal/load` selects the host's backend. Templates encode only the common
case of an instruction and hand off the rest; kernels are shared by every template and every function.
Linking is linear in the function's size, so it adds no compile pause (docs/67, docs/71).

### Second tier
`internal/tier2` builds and optimizes a small SSA form for one hot function; `internal/hot` allocates
registers and emits code for both architectures. It is installed in place of the function's baseline
code and leaves it only through guards that land in baseline code.

### Memory
Every runtime owns one capped arena (`internal/mem`) addressed by offsets, holding all guest state:
objects, strings, closures, frames. A precise, non-moving collector traces it; Python adds exact
reference counts on top (docs/65). Values are `{kind, payload}` pairs (`internal/value`).

### Serialization
`internal/warpfile` writes and reads an artifact; `archive` packs a project's compiled modules and
resources into one file (docs/61). Neither serializes a live heap.

## Invariants

1. **One bytecode, one arena, shared layouts.** Both languages compile to the same artifact format and
   live in the same arena layouts. A layout or frame-shape change is a design decision, written up under
   `docs/` first.
2. **No run-time compiler pause on the baseline path.** Baseline code is linked from templates; there is
   no intermediate representation between bytecode and baseline machine code.
3. **Deopt is anchored.** Machine code leaves for the interpreter or for baseline code at a bytecode
   instruction, with the frame written back in the shared slot layout; nothing is reconstructed.
4. **Go is the slow path.** Common cases run in templates and kernels; a handoff to Go is the exception.
5. **No ambient authority.** A program reaches files, processes, sockets or the environment only through
   the host its embedder grants (`hostos`).

## Safety

Safety is specified in [docs/08-safety-model.md](docs/08-safety-model.md): the per-runtime memory cap,
the GC-safe native frame model, bounded and interruptible execution, and deopt correctness. In one line:
untrusted code hits a hard memory cap and the host's interrupt or deadline, and cannot corrupt the Go
heap or overflow the Go stack. Bytecode the guest supplies itself (Python's `marshal.loads`, node's
`cachedData`) passes the same operand verifier as every artifact read from bytes.

## What is deliberately not here

- No heap snapshot or cold start from an image.
- No tree-walking interpreter anywhere: every feature runs parser → compiler → bytecode → interpreter or
  machine code.
- No cgo or LLVM: warp is a pure-Go static binary.
- No self-hosted language builtins: JavaScript's and Python's builtins are Go, with machine-code kernels for the
  common cases.
