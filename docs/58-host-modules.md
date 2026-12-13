# 58. Host modules (design)

An embedder defines a module once, in WIT, implements it in Go, and both a JavaScript program
(`import { get } from "example:kv/store"` or `require`) and a Python program
(`from wit_world.imports import store`) can import it, while the same definition satisfies a
WebAssembly component's imports when the embedder runs the component with samyfodil/wazy. This note
fixes the contract before code; nothing here changes the arena or a frame shape.

## Where things stand

| Piece | Today |
| --- | --- |
| JS host values and functions | public: `engine.NewFunction`, `HostFunction`, `Set`, promises, `Post` |
| JS modules from Go | CommonJS only (`nodejs/require.RegisterNativeModule`); `engine.ModuleHost.Load` returns source text, so an ES module cannot have Go-defined exports |
| Python embedding | none: `internal/py/runtime` is internal, its Go modules a static table (`moduleSpecs`), `engine` is JS-only |
| wasm in warp | none, and none planned: warp runs no wasm (piece 6) |
| wazy component model (main) | complete runtime (canonical ABI, resources, async, wasip2 35/35 vs wasmtime, component-to-component imports); public `component/wit` (Parse/ParseFile/ParseDir/ParseFS, packages, worlds, `use`/`include`, feature gates) whose `Func.Signature(tags)` gives the `FuncDesc` and type table `WithImportCustom` takes; public `component/binary.Decode` (a component's imports and exports); exports callable by name (`Instance.Call`, `CallExport`, `CallAsync`); values are `any` |

## The pieces

1. **wazy, as it is on main.** `component/wit` already turns WIT into the signatures the runtime
   binds, and `component/binary` reads a component's exports, which is what a JS or Python bridge
   needs to convert values without codegen. warp depends on a pinned wazy version. Anything still
   missing on the wazy side (re-exported stream/future writers, if a binding needs them) is asked
   of whoever owns wazy at that moment, not changed from here.

2. **warp: `hostmod`, the engine-neutral registry** (public package). The embedder registers a WIT
   package and Go implementations of its interfaces:

       reg := hostmod.New()
       err := reg.Define(witSource)                           // parse + resolve; errors at definition
       reg.Implement("example:kv/store", hostmod.Funcs{
           "get": func(ctx context.Context, args []hostmod.Value) ([]hostmod.Value, error) { ... },
       })
       reg.Resource("example:kv/store", "bucket", ctor, methods, dtor)

   Values are wazy's canonical representation (`any`: bool, sized ints, floats, rune, string,
   `[]Value` records/tuples, `VariantValue`, `ResultValue`, enum index, flags bitset, typed slices
   for scalar lists, resource handles). A typed layer on top comes from codegen (piece 7), so the
   dynamic form is the one contract every guest binding speaks. Definitions freeze when the registry
   is first handed to a runtime; per-runtime state (resource tables, handles, capabilities) lives in
   each runtime, so one registry serves any number of JS, Python or wasm runtimes. Implementations
   must not keep guest objects. A declared failure is returned as a `ResultValue` error; a Go `error`
   is a trap, which reaches the guest as a runtime error, never as a fabricated `E`.

   An async WIT function whose work takes seconds or minutes is implemented with `ImplementAsync`
   and a `hostmod.AsyncFunc`, `func(ctx, args, done func(results []Value, err error))`: it returns
   at once and calls `done` once, from any goroutine, even before it returns. In JS the call returns
   a pending promise, so calls overlap and the wait counts against no `WithTimeout`; `done` posts the
   settlement to the runtime's thread, which converts the results as for a `Func` and resolves, or
   rejects with an `Error` for `err`. Closing the runtime cancels `ctx` of the calls still out, and a
   later `done` settles nothing. Under Node's event loop a settlement is an I/O callback of the poll
   phase, and the loop stays alive while calls are out. A WebAssembly guest gets it through wazy's
   `WithAsyncImportCustom`, lowered async or sync and called under `Instance.Call` or `CallAsync`:
   a `done` before the function returns completes the call at once; otherwise the call holds its
   instance (`Instance.Hold`) and `done`, from any goroutine, posts the completion to the instance's
   scheduler. An `err` traps the call either way. In JS a `borrow` argument, `this` included, stays
   lent to an `AsyncFunc`'s call until it settles, and an `own` moves when the call starts. Owned
   results nobody receives (from a `done` after `Close`, or before it but not settled yet) are
   dropped once, with `ctx`'s values but not its cancellation; a `done` after `Close` drops them on
   its own goroutine.

3. **JS binding.** A WIT interface becomes an ES module named by its WIT package and interface
   verbatim, version included (`example:kv/store`, `wasi:io/streams@0.2.0`), and, for an interface
   provided in one version only, also without the version, which is the specifier jco's generated
   bindings import (`wasi:io/streams`); resolved before `ModuleHost`, and a CommonJS module of the
   same name: this needs synthetic modules in `engine` (`Runtime.DefineModule`, a module record
   whose exports are Go values; also the fix for ES modules from Go in general).
   Values follow jco's default binding profile, pinned to jco 1.41.0 (the conversions its generated
   code applies when JS calls a component export), so code written for that profile runs unchanged:
   - records: plain objects, fields lowerCamelCase; functions lowerCamelCase.
   - variants: `{ tag, val }`, the tag in WIT spelling (`"not-found"`), `val` absent for a case
     without payload; enums: the case name in WIT spelling.
   - option: the value or `undefined`; an option whose payload is itself an option is
     `{ tag: "some", val }` / `{ tag: "none" }`, so for `option<option<T>>` the outer level is tagged
     and the inner one the value or `undefined` (jco's rule, checked against 1.41.0's output).
     hostmod's canonical option (nil or the value) cannot carry `some(none)`: it reaches Go as none
     until wazy has a form for it.
   - result: on a function's outer result, success returns the value and failure throws
     `ComponentError` with the error in `.payload`; a result anywhere else (parameter, field, nested)
     is `{ tag: "ok" | "err", val }`. `result` and `result<_, E>` succeed with `undefined`.
   - integers: 64-bit ones are always `BigInt`, the others `Number`. A scalar argument converts as
     jco's coercions do, which wrap rather than check: ToNumber then modulo 2^n for the small
     integers (`toUint8(263)` is 7; a BigInt is a `TypeError`), `BigInt(v)` wrapped to 64 bits for
     the large ones (1.5 is a `RangeError`); an element of a numeric list given as an array must be
     an in-range integer of the right kind (`TypeError: invalid u8 value [256]`). f32 rounds;
     signed zero and infinities keep, NaN payloads do not; `bool` is truthiness.
   - strings: lowering replaces unpaired surrogates with U+FFFD, as jco does; `char` is exactly one scalar
     value, anything else a `TypeError` (jco reads `codePointAt(0)`; warp is stricter).
   - lists: numeric lists to typed arrays (`list<u8>` to `Uint8Array`), `list<bool>`/`list<char>`
     to arrays; always copies, never views of Go or wasm memory. Lengths are checked against the
     memory cap before anything is allocated.
   - flags: objects of booleans; tuples: arrays; `map<K, V>`: a `Map`; `list<T, N>`: an array.
   - resources: class instances; an imported resource is a proxy whose methods call the host, a
     handle dropped exactly once by `Symbol.dispose` or, failing that, finalization run on the
     runtime's thread. Identity is (instance, resource type, handle generation): the same live
     handle yields the same object. A moved `own` invalidates its wrapper; a `borrow` is valid only
     for the call. A resource is lent to a call from the check of its argument, a `borrow` until the
     call returns and an `own` until it moves, so the guest code converting the other arguments runs
     cannot drop or move it: meanwhile disposing it throws a `TypeError`, as does passing it as an
     `own`, or passing one lent as an `own` at all. Owned results the binding fails to convert are
     dropped.
   - async functions return promises; streams and futures as jco's async profile maps them.

4. **Python binding.** A WIT interface becomes an importable module: the static `moduleSpecs`
   gains per-runtime entries from the registry (`runtime.Options.HostModules`), consulted where
   `goModule` is today, so the import system, `sys.modules` and specs behave as for any built-in
   module. Values follow componentize-py's binding profile, pinned to a version and tested against
   its generated bindings (piece 8):
   - names: types PascalCase, fields and functions snake_case, enum and flag members UPPER_CASE,
     keywords suffixed (`class_`, `import_`) as its generator does.
   - records: dataclasses; variants: one dataclass per case (`Response_NotFound`), payload in
     `.value`; enums: `enum.Enum`; flags: `enum.Flag`; tuples: tuples.
   - option: `T | None`, a nested option `Some(...)` at the inner levels; result: on a function's
     outer result, success returns the value and failure raises `Err` (from `componentize_py_types`,
     both the exception and the result value), elsewhere `Ok`/`Err` values.
   - integers: range-checked `int`; strings: a `str` holding a lone surrogate is refused
     (`UnicodeEncodeError`), as encoding it to UTF-8 is.
   - lists: `list<u8>` to `bytes` (a copy), other lists to lists.
   - resources: classes; `__enter__`/`__exit__` drop the handle, otherwise the collector does, on the
     runtime's thread; identity, moves and borrows as for JS.
   - async functions are coroutines.
   Module paths are componentize-py's for the pinned version (current main: `wit.imports.<iface>`),
   or what the embedder names. componentize-py's API for implementing exports is not a loading API:
   the values are shared, the registration machinery is warp's.

5. **The Python facade**, package `python`: the counterpart of `engine` for Python, over
   `internal/py/runtime`.
   - Lifecycle. `python.New(opts...)` makes a runtime with an empty `__main__` and does CPython's
     start-up (the import system, the codecs, the standard streams, `site` unless disabled);
     `Close` does its shutdown (threading's `_shutdown`, atexit, finalizers). Options: the host
     (`hostos.Host`, nil granting nothing), standard streams, memory cap, stack, tier, CPython's
     start-up configuration (`-I`, `-S`, `-X`, argv, path), accelerators, Go modules, host modules.
   - Running code. `Exec(name, src)` runs statements in `__main__`, `Eval(src)` returns an
     expression's value, `RunFile(path)` and `RunModule(name)` run as `python file` and
     `python -m` do; `Import(name)` imports a module. An uncaught exception is returned as
     `*Exception` (type, message, the formatted traceback and the exception object); SystemExit
     as `*Exit` with its code. `Interrupt` raises KeyboardInterrupt at the next safe point.
   - Threads. A facade call takes the GIL as the main thread and releases it when it returns, as
     an embedding of CPython does around its calls, so the program's own threads run between
     calls. Calls are serialized; a Go function the program calls may call back into the facade
     on the same goroutine.
   - Values. `Value` is a Python object held from Go: pinned in an arena array while Go holds it,
     released by a Go cleanup at the runtime's next entry, as `engine` does. It has the object
     protocol (`GetAttr`/`SetAttr`, `GetItem`/`SetItem`, `Call` with keywords, `Iterate`, `Len`,
     `Str`, `Repr`, `Type`) and conversions out (`Int64`, `BigInt`, `Float64`, `String`, `Bytes`,
     `Bool`, `IsNone`, `Export` for plain data). `ToValue` takes Go data in: nil, bool, integers,
     `*big.Int`, floats, string, `[]byte` (bytes), slices (lists), maps (dicts) and `Value`.
     `NewFunc` makes a `python.Func` (`func(args []Value, kwargs map[string]Value) (Value,
     error)`) a builtin function; a Go error it returns is raised as the exception an
     `*Exception` names, or as RuntimeError. `Call` takes `Value`s; `CallAny` and `CallKw` convert
     Go data as `ToValue` does, and so do `Set`, `SetAttr` and `SetItem`. None of them keeps what
     it converts, so Go leaves the `any` that holds it on the caller's stack.
   - Go modules. `WithModule(name, init)` adds a built-in module whose namespace `init` fills
     (`Set`, `Func`), found by the import system like any built-in module, per runtime.
   - Host modules. `WithHostModules(reg)` makes each provided interface of a `hostmod.Registry`
     importable, mapped as piece 4 says.

6. **wazy's part.** warp runs no wasm. A host module is written once, as WIT plus Go functions in
   wazy's `HostFunc` form over wazy's values, and serves both: `Registry.ComponentOptions()` hands it
   to a wazy instantiation the embedder makes, and the bindings above give it to warp's JS and Python
   programs. warp uses wazy for the WIT parser (`component/wit`) and the value and type vocabulary
   (`component`), nothing else. A host component that exists only as wazy options (`wasip2.WithWASI`,
   say) is opaque to warp until wazy can describe an option set's imports; `WithHostComponent(opts...)`
   would then take it directly.

7. **Directions.** One value contract, applied by adapters in each direction: calling a function
   unwraps success and raises failure, implementing one does the inverse; ownership transfer and
   borrow creation reverse likewise. The same mapping serves a guest calling a host import, Go
   calling a guest export, and a wasm component's exports surfaced to JS or Python.

8. **Conformance.** Differential fixtures: one WIT world with every type kind, nested options and
   results, resources nested in records and lists, run through jco's and componentize-py's
   generated bindings and through warp's, comparing values both ways; forced-GC and ownership
   failure tests (double drop, moved handle reused, borrow escaping the call).

9. **Codegen** (`warp wit-bindgen go`, later): typed Go interfaces and value types from WIT, which
   adapt to the dynamic registry. Optional; the dynamic form ships first.

## Order

1. `hostmod` registry, with ComponentOptions for wazy guests.
2. The JS binding (synthetic ES modules in `engine`, CommonJS).
3. The Python facade, then the Python binding.
4. Codegen.
5. `WithHostComponent`, once wazy can describe an option set.

## Open questions

- Value mapping: decided, jco's and componentize-py's profiles.
- WIT has no function-valued type, so a callback is a resource or an interface the guest
  implements. A Go implementation calling back into a guest does so on the guest runtime's thread
  (`Post` for JS, the GIL for Python), and re-entry into a component follows the component model's
  rules (no re-entering an instance mid-call), not the GIL alone.
- Async: cancellation, stream and future close, and shutdown with calls in flight need their own
  section once the synchronous binding works.
