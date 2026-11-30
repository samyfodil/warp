# 00 — Design principles

These are the non-negotiable properties. Every later decision is checked against them.

## 1. Pure Go, single static binary, no cgo
The engine is pure Go. No cgo, no LLVM, no external toolchain at build or run time. The whole engine —
including the machine-code templates, kernels and second tier for each architecture — links into one
static binary.

## 2. Safety is enforced by construction
A VM executes arbitrary, untrusted JavaScript. Infinite loops, runaway allocation, and adversarial type
flips are expected inputs, not exceptional ones. Safety is not "the code is audited"; it is structural,
resting on three guarantees:

- a **hard per-VM memory cap** that every growth path charges before it allocates,
- **bounded execution** (an uncatchable interrupt deadline + a call-depth cap), and
- **no host-memory corruption** (one value model + one heap + a precise root set + an out-of-SSA deopt
  seam).

These are stated normatively, with their mechanisms and the reasons they hold, in **the single source of
truth: [08-safety-model.md](08-safety-model.md)**. This doc names them as principles; it does not restate
the mechanism, so there is exactly one authoritative wording to keep current.

## 3. Performance via a short native path
Hot code is host-native. The path to native is deliberately short: baseline machine code is *linked*
from a per-instruction template, with the work past the common case in shared hand-written kernels, so
there is no compile pause; an optional second tier optimizes the hottest functions. Code that is not
native runs a compact **register** bytecode VM — not a tree-walker — and every tier keeps all live state
enumerable in the shared frame layout (a safety precondition).

## 4. Component independence
The front ends, the interpreters, the baseline linker, the second tier and serialization are separable:
each has a typed input and output and is testable in isolation. The front ends never see a live heap;
the linker and the second tier take bytecode and site feedback, not source; serialization stores the
artifact, never a heap.

## 5. One bytecode, shared by both languages
JavaScript and Python compile to the same register bytecode (core ops plus each language's ops) in the
same artifact format, and run on the same arena layouts, templates and kernels.

## 6. Determinism
Compiling the same program yields the same bytecode, byte for byte, and linking the same bytecode on the
same host yields the same machine code. Every tier produces the same observable results as the
interpreter, which is what makes cross-tier differential testing and reproducible builds possible.

## 7. No snapshot / cold-start
The engine compiles and runs. It does not serialize a live VM image to resume later. Compiled *code* **is**
persisted for distribution as a `.warp` file — an in-scope capability that, by design, never constrains the
other layers. Dropping heap *snapshot* (distinct from code serialization) removes a large surface of
complexity and the only structural reason the runtime and serialization were ever coupled.
