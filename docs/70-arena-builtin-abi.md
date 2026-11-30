# 70. One builtin ABI on arena values

Status: design (2026-11-13). Built: raw host functions (`js.RawFunc`, part of increment 3) and scoped
host functions (§2a, 2026-11-15).

## 1. Why

On the Next.js server with the baseline tier on, a clean trace (pprof labels per exit, no census hooks)
charges about 35.6 ms of JS-thread CPU per request: 33% machine code, about 5% exit handling in the
native driver, about 4% call-exit marshalling, and 25% in host functions, much of which is the
marshalling around them rather than their work. Removing exits one at a time (docs/63, docs/69) cut
service exits by 39% on 11-13 with no change in the machine-code share or in requests per second: what
remains costs per exit, not per exit count.

A call from machine code to a host function today:

1. returns from machine code to the Go driver (`driveNativeExits`);
2. finds the exit's metadata in the function's Go tables (`CompiledFn.CallAt`, `ServiceAt`), which are
   cold: about 70 ns each, 1.5% of JS CPU;
3. copies the arguments out of the caller's operand region into a Go slice and pushes a parked-exit
   record carrying them (`PushExit`);
4. enters a host activation (stack charge, realm switch, new.target);
5. for an embedder function (`js.Func`), allocates `[]js.Value`, wraps `this` and every argument
   into handles, runs under a `defer`/`recover`, and converts the result back (`raw`);
6. writes the result, pops the record, and re-enters machine code (`RunAt`).

V8 has the model: Fast API calls (`v8::CFunction`). A builtin with a fast signature takes raw arguments
(numbers, typed array views) with no handles and no runtime exit, converts only what it uses, and falls
back to the slow callback when it cannot finish.

## 2. The ABI

One calling convention for every builtin, native or Go, JS or Python:

- **Arguments stay where the caller put them**: the receiver and the arguments as `{kind, payload}`
  pairs in the caller's operand region past the top frame (docs/66 §3), with the argument count. The
  result is one pair, written to out slot 0 (`loadOutSlot0`), which every JS prog and baseline code
  already reads.
- **A native builtin** (a jitcore primitive named in the function cell's flags, docs/69) gets the
  region's base and the count, so it reads any argument, not only the first two, and works on arena
  cells directly. When it declines, the same region goes to the Go builtin: no copy, no wrap.
- **A Go builtin** gets a `Call` view over the region:
  - `Argc()`, `This()`, and typed accessors that convert only when asked: `Number(i)`, `Int(i)`,
    `String(i)`, `Bytes(i)` (a zero-copy view of a Uint8Array's or ArrayBuffer's store), `Ref(i)`;
  - `Value(i)` makes a `js.Value` handle only for a function that keeps one;
  - `Return*` writes the result pair in place.
  No per-call allocation, no per-call `defer`/`recover` (a panic is caught once, at the driver).
- **The existing `js.Func` (`FunctionCall`) API stays** for every function not ported.

### 2a. Scoped host functions: locals without pins

The `js.Func` API pins every Value it hands Go: a Go allocation and a host root slot each, released
only once the Go collector finds the Value unreachable. On the Next server that was about 17 million
pin objects per 10 s, most of them the web streams' slot reads and arguments, none kept past the call.

A scoped host function (`NewScopedFunction`, `NewScopedMethod`) is V8's `HandleScope` for the `js.Func`
API. Its receiver, its arguments and every Value its body makes are **locals**: pushed on a local stack
in the VM (`hostLocals`, plain `{kind, payload}` words the arena collector marks), popped when the call
returns or panics. A local Value holds a record per stack index, made once and reused, so a call
allocates nothing in Go; its `Arguments` slice is a window of a reused stack too. A Value kept past
the call, in Go state or a Go closure, is made a pinned Value with `Value.Keep` (V8's `Global`);
`SetData` keeps a Value itself.

Every operation that reads what a Value references checks a local first: its index is still on the
stack, holds the same value, and holds its record. A local used after its call fails the check and
panics (inside a host function, the panic throws) instead of reading what the collector may have
reclaimed. Under `js.ZZStrictLocals`, which every node-comparison case runs with, each local gets a
record of its own, so a kept local is caught on first use even when its index holds the same value
again.

Scoped so far: the web streams' internal functions, which keep their state in private slots. The
rule for converting a function: nothing it makes may be stored in Go past the call without `Keep`;
lazily built per-runtime state (a module's realm struct) is the usual trap.

### Keeping the region valid

The region is past the top frame, where a nested call's frame would go. For the duration of a Go
builtin the driver moves `HdrStackSP` past the region (one store), so a builtin that calls back into
JS pushes its frames above it, and the parked-exit record names the region by range for the
collector instead of carrying a copy. A builtin that keeps a value past the call takes a handle
(`Value(i)`) or a host root, as today.

### Self-describing exits

The exit carries what the driver needs: a call exit's operand base, count and result word are already
in registers for the call stub (R8/R9/R10 on amd64, their arm64 counterparts) and the trampoline keeps
them on the way out; a service exit's id and resume offset ride in the exit code. The site index and
source pc, which only the collector, stack traces and deopt need, are resolved from the exit index
when one of them asks. The parked-exit record becomes a fixed slot.

## 3. Python

The same ABI is CPython's vectorcall: an argument array, a count (with `PY_VECTORCALL_ARGUMENTS_OFFSET`'s
spare slot) and `kwnames`. A Python builtin gets the same view plus the keyword names; the call stub,
which today has no builtin arm for a Python caller (docs/69 §3), gets one. Arena layouts and lowering
are shared, so the view, the accessors and the stub arm are shared code.

## 4. Increments

1. Self-describing exits (both arches): call exits read their operands from the registers the call
   site already loads, service exits their id and resume offset from the exit code; site index and
   source pc on demand; a fixed parked-exit slot.
2. The `Call` view and the raw Go builtin type in the runtime; the driver's call exit hands a raw
   builtin the region (stack pointer moved past it) instead of building a slice.
3. The embedder API (`js.RawFunc`) and the node layer's hottest functions ported: the web streams'
   pipe and read paths, `encodeInto`, `writev`, the async-context get/set, the event emitter, URL.
4. Native builtins read the region (any argument count); a declining primitive hands it to its Go
   builtin; then a primitive calls a raw Go helper mid-way and resumes (V8's `CallRuntime`).
5. Python: vectorcall-shaped raw builtins and the stub arm for Python callers.

Each is measured by the clean trace (machine-code share, JS CPU per request) and requests per second,
on both arches.
