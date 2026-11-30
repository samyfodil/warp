# 69. Native builtins

Status: built on both arches for Map.prototype get/has/set, Set.prototype.has, WeakMap.prototype
get/has/set, Array.isArray, String.prototype startsWith/includes/indexOf/toLowerCase, the typed
arrays' length and byteLength getters, Math.clz32 and Array.prototype.push (`builtinKernels`).

## 1. Why

On the Next.js server, compiled code was slower than the interpreter for the code it most often
compiles: every call it makes to a host builtin is a call exit (Map lookups alone, about 1,400 per
request), while the interpreter calls the Go builtin directly. Letting the compile queue drain
(branch `jit-fifo`) compiled every hot function and cost 5% of the throughput for that reason.

The per-site answer, a builtin fold that guards the method's identity, calls a primitive and on a
miss makes the real call, puts the dispatch at every call site and pays twice on a miss. V8 puts it
in the callee: `Map.prototype.get` has machine code (a CSA builtin), a call from JIT code lands in it
like any call, and only the builtin's own slow path goes to the runtime.

## 2. What it is

- A builtin that has a native form is a **jitcore primitive** (docs/63), hand-written per arch
  (`internal/jitcore/hand_<arch>.s`) or generated for both from one Go source (docs/76). `compile.BuiltinKernels` lists them by
  intrinsic: `Map.prototype.get` → `KernelMapGet`, and so on.
- At `InstallBuiltins` (every realm), `installNativeBuiltins` writes the primitive's id plus one
  into the top 12 bits of the builtin's function cell flags (`value.FuncFlagNativeShift`).
- The **direct-call stub** (callstub.go, both arches), which today takes a native JS callee and
  sends everything else to the call exit, has an arm for a host callee: when its flags name a
  primitive, the stub runs it on the call's receiver, first two arguments (a missing one
  undefined) and argument count, and gives its answer to the caller as a return would, then
  resumes the caller. A call
  site does an ordinary call and knows nothing of what it called.
- The primitive answers `(0, KindMissing)` for anything it does not decide: the stub then takes the
  classic call exit, and the Go builtin runs exactly as it did before. Throws, stack traces and
  realms are the Go builtin's, unchanged.
- A **forward** (`Function.prototype.call` and `apply`, `Reflect.apply`; V8's
  `FunctionPrototypeCall`, `FunctionPrototypeApply`, `ReflectApply`) answers `(n+1, KindMissing)`
  once it has rewritten the operand region (its arena offset is the window's eighth word) into the
  call it makes: the target in the function pair, the receiver in pair 0, n arguments from pair 2.
  The stub then dispatches that call from its top, a JS target in machine code and anything else
  through the call exit, whose code carries `CallForwardFlag` and n (`load.CallForwardArgc`). A
  forward writes past the call's own arguments only into a region at the stack pointer, at most
  `ForwardMaxArgs` (16) of them, which the stub's window placement leaves room for.
- A **bound callee** (a `TagBound` cell, V8's `CallBoundFunction`) runs primitive
  `visa.KernelBoundCall` from the same arm: it forwards the call to the bound target with the bound
  receiver and the bound arguments ahead of the call's own.
- A construct site tries `KernelCollectionNew` where the ordinary construct misses: `new Map()` and
  `new Set()` with no iterable are born in native code (the constructors carry the markers
  `KernelMapCtor` and `KernelSetCtor`, whose calls decline to the Go builtin's TypeError).

The primitive is a leaf: it has no frame of its own and never leaves machine code, so the Go
builtin's slow path is reached through the stub's call exit rather than from inside the builtin
(V8's `CallRuntime`). The machine does the same work either way; the leaf keeps exit maps, stack
traces and deopt out of it.

## 3. The stub arm

- Its save words (the exit code and the call record word) and the primitive's window go past the top
  frame **and past the call's operand region**, which a JS caller passes there (docs/66 §3) and the
  call exit reads when the primitive declines.
- The answer goes to **out slot 0**, where a caller whose results come back at the stack pointer
  (`visa.Prog.ExitsAtSP`, every JS prog and baseline code) reads it (`loadOutSlot0`). A stub of
  another caller (Python) has no arm: a host callee takes the call exit.
- Baseline code gets the arm with its call stub (`BaselineStubs`), built at link time: the stencil
  table does not change.

## 4. Map and Set lookups

`emitTableGet` is `vm.htFind` over the receiver's table: the same hash (`vm.hashValue`: mix64 of a
Number's bits with -0 as +0, FNV-32 of a string's flat bytes, mix64 of kind and payload for an
identity key), the same bucket chains. A hit answers the entry; reaching the chain's end answers
absent (`undefined`, `false`); a WeakMap answers a key it cannot hold the same way, which is what
the walk finds for it. It declines a receiver that is not a Map (or a Set), a NaN or BigInt
key, and a string that is a rope not yet flattened, as the probe key or as a stored key met in the
chain (the Go builtin flattens it, and the next lookup finds it flat).

## 5. Array.prototype.push

`KernelArrayPush` is push with one argument onto a young dense array whose chain is pristine, the
argument appended with room in the cell. The chain proof compares against the current realm's
`%Array.prototype%` and `%Object.prototype%` from the arena header (`mem.HdrArrayProto`,
`mem.HdrObjectProto`), the only place a primitive with no unit can find them. Any other argument
count, a cell to grow, a tenured array (which would need the write barrier), a subclass or an
array-like takes the Go builtin. A site that pushes ahead of time outside every loop and every
baseline stencil makes the ordinary call; the earlier fold that called the primitive ahead of it
is gone.

## 6. Next

`Set.prototype.add`, `Map.prototype.delete`/`clear` and the size getter, each found by the exit
census on the Next server. Folds remain the optimizing tier's inlining of the IC-dominant case.
