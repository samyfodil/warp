# 63. jitcore: shared native primitives for compiled code (design)

Compiled code (JIT and the lowering a `.warp` stores) handles every operation inline: a property read
carries its own inline cache check, the cache-miss handler, the prototype walk, the cache update and a
copy of the hit tail for each place the lookup can succeed. Each site holds the whole machinery.
jitcore puts the machinery in one place: native primitives, written once in visa, compiled once per
process, and called from compiled code when the inline fast path misses. It is V8's builtins (the IC
handlers and the property-lookup, iterator and allocation stubs every optimized function calls),
not V8's runtime functions, which are what warp calls service exits.

## 1. The cost today

| Code | Blocks | Visa instructions |
| --- | --- | --- |
| `return a.foo(b)` | 90 (89 of them the `a.foo` read) | 527 |
| `for (const x of a) b.push(x)` | 767 | 4018 |
| `parse` in Next's `accept-header.js` (5720 bytecode bytes) | 9060 | 54549 |

The `a.foo` read lowers to: the object check; the inline cache check and its hit tail (flags, the
value load, the box unwrap); a second cache level for a prototype holder; the miss handler (a loop
over the own properties, then stores that update the cache); the prototype walk with its own cache
update; about eight copies of the hit tail; and one `SvcGetMemberIC` exit for getters, proxies and
exotic objects. The for-of loop has two paths (dense array, iterator protocol) and five property
reads (`length`, `push` twice, `done`, `value`); those reads are most of its blocks.

Every pass that is not linear in blocks pays for this. One lowering of `parse` takes 0.34 s, 60% of
it in loop hoisting and reaching definitions. The `.warp` build lowers every function of every module
and an OSR variant for every subset of up to four loop headers, so `parse` was lowered 22 times and
stored 7.9 MB for 4 KB of source; building Next's standalone server took 29 minutes. The JIT pays the
same per lowering when such a function gets hot.

## 2. What jitcore is

- A set of primitives, each a visa prog with a fixed signature: `GetNamed(obj, name, site)`, and
  later `SetNamed`, indexed get/set, the iterator step, array push growth, allocation.
- Built in Go by the same emitters the lowering uses today (`emitScan`, `emitDirectRecache`,
  `emitExtProbe`, `emitExtScan`, the prototype walk). The emitters do not change; they run once into
  a primitive instead of once per site.
- Compiled ahead of time, into the binary. A `go generate` step runs the builders through the
  ordinary codegen (amd64, arm64) and writes `jitcore_amd64.s` and `jitcore_arm64.s`: the machine
  code of every primitive, one leaf `TEXT` symbol each. It is jitted code in the sense that our
  codegen made it; it is not compiled at run time, never enters the code cache, and sits in the
  binary's read-only text. This is V8's arrangement: builtins are compiled at build time and linked
  in as `embedded.S`.
- Baseline instructions only. The primitives are integer loads, compares, branches and stores; the
  codegen's detected features (FMA for `pow`, SSE4.1 rounding, LSE atomics, the Skylake jump
  alignment) are float, atomic or tuning features, and the generator builds without them, so one
  file per arch runs on every CPU.
- Never stale. A test regenerates the files and fails when they differ from the checked-in ones, so a
  layout change cannot leave old machine code in the binary.
- A `.warp` carries none of it. Stored code (a `.warp`'s lowering, the native code cache) calls a
  primitive by id; the binary supplies the primitive. A `.warp` already runs only on the build that
  made it (the build fingerprint), so the ids and the convention match.
- Shared by JS and Python (section 6). Primitives operate on the shared arena layouts (docs/56); a
  primitive specific to one object model is still built in the one package.

Package: `internal/jitcore`. It imports visa, value and mem; the lowering imports it for the
primitive ids and signatures.

## 3. A site after jitcore

A property read on a receiver the lowering cannot type (a parameter, `x.y.z`) checks, today, in order:
the own-slot cache, the extension-slot cache, the own scan and its recache, the class-method cache on
the prototype, the getter cache, the holder caches (methods on strings and functions), the
extension-chain scan, and the service. The own scan must come before the prototype caches: an own
property would shadow the prototype's, and without shapes the scan is the only proof there is none.

After jitcore the site keeps the own-slot check inline and calls one primitive for everything else:

1. Inline: the receiver's kind, the own-slot cache's key compare, the flags test, the value load.
2. On a miss: the primitive runs the rest in the same order (extension-slot cache, own scan and
   recache, prototype caches, holder caches, extension-chain scan) and returns one of: a value; a
   getter to call; or `KindMissing`.
3. A getter is called by the site, as today: a getter runs arbitrary code (it allocates, throws,
   recurses), which a primitive cannot, and the site keeps getter inlining from the profile.
4. `KindMissing` takes the service the site has today (`SvcGetMemberIC`): proxies, exotic objects,
   deeper prototypes.

The arms that move out (prototype methods, getters, string and function methods) are nearly always
followed by a call, which already saves and reloads the live registers, so the primitive call adds
little on those paths. Where measurement shows a hot site paying for it, per-site feedback can later
inline the arm that site hits in front of the call, as V8's optimizing compiler does.

A read whose receiver is statically an object with an untracked layout keeps the same split with the
narrower `GetNamed` (no holder or getter arms).

## 4. Calling a primitive

- The call is an `OpCall` with `Imm = CallImmKernel | id<<8` (`visa.KernelCallImm`). Every pass already
  treats an `OpCall` conservatively (it may read and write memory, it is excluded from hoisting, live
  registers are saved around it), which is correct for a primitive; per-primitive descriptors can make
  that precise later (heap reads, cache writes, clobbers, no safepoint) without a new op. The region is
  `[_, _, args…]` in pairs, as for any call; a primitive reads each argument's payload word.
- Native convention: the caller places the primitive's register window on top of the arena stack (at
  `HdrStackSP`, bounds-checked against `HdrStackLimit`, falling back to the service when it does not
  fit), writes the arguments and a full-width return address into it, and jumps. The primitive runs on
  that window and returns by jumping through the return slot; the caller reads the result pair from
  the window and restores its own. No machine stack, no `ret`, no Go state touched. The primitive has
  its own entry and return mode in the codegen, not the ordinary prologue and epilogue, and makes no
  interrupt, yield or OSR polls (its loops are bounded by property counts and the prototype chain).
- The backends decode a kernel call before their ordinary call-exit path, which today keeps only eight
  bits of the immediate. A kernel call is not an exit: it gets no exit map, so every walker that numbers
  exit sites (`ExitSites`, the backends' call and service tables, the resume metadata) skips it, in
  both backends and the emulator together, or later sites' maps would misalign.
- A primitive never allocates, never exits to Go and never reaches a safepoint, so nothing can run the
  collector while it runs.
- The binary publishes the primitive table's address in `HdrJitCore` at start-up; a call site loads it
  through the arena base, so compiled code holds no absolute address and stays valid in the native code
  cache across processes.
- The emulator runs a primitive's visa prog for the call (`ExecContext.Kernels`), so it stays the
  oracle for primitives too.

## 5. Increments

1. Property get: `GetNamed` for the aliased-object arm of `lowerGetProp` and the full primitive of
   section 3 for the dynamic-receiver arm. Static arms (a fresh literal's known slot, dense `.length`)
   are untouched. With it, Python's `PyGetAttr` (section 6).
2. `SetNamed`, the same split for `lowerSetProp`; with it, `PySetAttr`.
3. Indexed get and set.
4. The iterator step: `next`, `done` and `value` as one primitive call on the generic for-of path.
5. Array push growth and allocation.

Independent of jitcore, and first: the `.warp` build stops lowering an OSR variant for every subset
of loop headers (it stores each header alone and all headers together, and the VM lowers any other set
at run time), stops lowering closure-making functions a second time to find their relocations, and
loop hoisting gets a work budget that skips the optimization, never native compilation.

## 6. Python

Python sites use jitcore from the start; it is one layer for both languages, as the lowering is
(docs/60). The shapes differ:

- A Python attribute read is already compact inline: the attribute cache probe (the epoch, the
  instance's class, the cached entry's shape word) and the entry's value. Its miss is the expensive
  part: an `OpCall` exit to Go (`CallImmPyOp`, `OpPyGetAttr`) for the whole lookup, every time the
  cache misses.
- `PyGetAttr` becomes a primitive: the instance dict, the class's MRO walk, a plain class attribute,
  a method bound for `LOAD_METHOD`, and the cache refill. It returns `KindMissing` for what needs Go:
  data descriptors with a Python `__get__`, `__getattribute__` and `__getattr__` overrides, and
  anything that allocates beyond the bound method.
- Then `PySetAttr`, and the binary operators whose dispatch is a slot lookup on the operand types
  (`OpPyAdd` and its family), which exit to Go today for every non-int, non-float operand.

For Python the gain is speed (misses stay native) more than code size. Increments 1 and 2 of section
5 each get their Python counterpart in the same increment, measured by the Python suite and the
CPython benchmarks.

## 7. Measuring each increment

- Blocks and instructions for `a.foo(b)`, the for-of loop and `parse`.
- Lowering time of `parse`, the build time of the Next standalone archive, the archive's size.
- The perf benchmarks, A/B on arm64 with alternated order (the hit path must not get slower), and
  live-V8 ratios on the Xeon.
- The corpus gate on both tiers; the node gate; the Python suite and Lib/test gap list.

## 8. Risks

- The hoisting and guard-collapse passes recognize today's inline structure (`opPropBound`, the dense
  `.length` marker, the alias classes). Increment 1 keeps the hit path's structure and markers as
  they are; any pass that matched the inline miss path has to learn the call.
- Code that relied on the miss path being inline (an IC that warms on the first iteration of a loop)
  now pays a call per miss until the cache warms. Measured by the A/B.
- A primitive bug breaks every site at once. Each primitive gets a direct test (its own inputs and
  outputs, both backends) besides the suites.
