# 02 — Register bytecode and the program artifact

## Why a register bytecode at all

The bytecode is the **cold path and the deopt target**, and the reason both exist is *safety*: a register
VM keeps every live value in an enumerable register window or binding, so the garbage collector can find
all roots at a safe point. (A tree-walking interpreter hides live values in Go stack frames and cannot
provide a precise root set, so it is not used on the execution path.) The bytecode also runs cold and
ineligible code at acceptable speed without ever generating native code.

The register bytecode is a flat instruction stream over a per-function register
window, calls on an explicit VM call stack (no Go recursion → enumerable frames, depth-capped), and
suspendable frames for generators/async without goroutines.

## The artifact

`Compile` produces **one artifact per program**. All functions of the program live in it:

```
Artifact
  Code      []byte            // all function bodies, concatenated
  Funcs     []FuncProto       // {entry, length, numRegs, name, flags, ...}, indexed
  Consts    []Value           // shared constant pool
  Names     []string          // shared free-variable + property names
  Strings   []string          // shared string literals
  Templates []ClosureTemplate // nested function/closure shapes (reference a Funcs index)
  Classes   []ClassTemplate   // class shapes (reference Funcs indices)
```

Key property: **a function value references a `(Funcs index)` into the artifact — it does not own a
private compiled program.** This is the structural fix for whole-program visibility and for the
cross-layer bleed that per-function lazy compilation causes:

- A function `w` that calls a sibling `factorial` sees `factorial` because both are `Funcs` entries in the
  same artifact. The compiler can resolve the call, hoist a constant call, fuse a loop kernel — all at
  compile time, because the whole program is one artifact.
- Nothing at runtime rebinds a function to a "wider" program. The artifact *is* the wide program.

## Binding function values to the artifact

When a program is compiled, each top-level function declaration, nested closure, and class method is
bound to its `Funcs` index in a single, named compile step. The binding is `funcValue → (Artifact, FuncIndex)`.
Three disjoint producers set it: top-level declarations (a bind pass after compile), nested closures (at
closure creation, from the template), class members (at class construction, from the class template).
After binding it is never re-mutated.

The one ordering wrinkle to handle: declaration *hoisting* (a function callable before its textual
position, and mutual recursion) means a function value must exist before the body is compiled. The clean
resolution is a two-step compile/bind: hoist creates the value bound to a *reserved* `Funcs` index; the
compile fills that index. The value→index link is fixed from creation; only the index's contents arrive
later. (Contrast: a runtime "rebind" that patches the value after the fact is what bled into serialization
in the prior iteration — designed out here, and made unnecessary anyway because serialization no longer
needs reachability scoping.)

## What the runtime sees

The runtime receives the artifact and executes from it: every function starts on the bytecode
interpreter or, where the host has a backend, on baseline machine code linked from the function's
bytecode (docs/67, docs/71); hot functions may be compiled again by the second tier (docs/74). Machine
code is never stored in the artifact. `eval` / `new Function` are **not** a special compile path — they
emit bytecode like any code. (Their one special concern is lexical-scope binding, in
[07-runtime-layer.md](07-runtime-layer.md).)
