<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img src="docs/assets/logo-light.svg" alt="warp" width="220">
  </picture>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/wordmark-dark.svg">
    <img src="docs/assets/wordmark-light.svg" alt="warp" width="150">
  </picture>
</p>

<p align="center"><b>Secure JavaScript and Python for the AI era</b></p>

warp runs JavaScript and Python 3.12 from one engine. Both languages compile to one register
bytecode, which runs on an interpreter or as amd64 or arm64 machine code linked from per-instruction
templates and shared kernels, with the same values and heap on every tier. It builds without cgo or a
C toolchain and embeds in any Go program, and a program reaches nothing outside its arena but the
host interface the embedder grants.

warp aims to match the speed of V8 and CPython, and already beats them on a few workloads. For now
its focus is security, interoperability, memory management, and embedding in Go.

- **Native on both architectures.** JIT backends for amd64 and arm64 on Linux, macOS and Windows;
  bytecode execution everywhere else.
- **JavaScript.** Modules, async functions, generators, private class members, Proxy/Reflect,
  TypedArrays, Temporal and Intl, with a Node.js compatibility layer for modules, timers and an
  event loop.
- **Python.** CPython 3.12.3's semantics and its standard library, CPython's command line, threads
  under a GIL, and Go ports of CPython's C modules (`_sre`, `_io`, `pyexpat`, `unicodedata`, ...).
- **Secure, with an isolated host interface.** Every program lives in its own capped arena with a
  precise, non-moving collector, and can be interrupted or timed out from Go. It reaches files,
  sockets, processes and the environment only through the host interface its embedder grants;
  without one it is granted nothing.
- **One host-module system.** Define an interface in WIT, implement it once in Go, and import it
  from JavaScript, Python, or a WebAssembly component run by
  [wazy](https://github.com/samyfodil/wazy).

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/architecture-dark.svg">
    <img src="docs/assets/architecture-light.svg" alt="A JavaScript or Python 3.12 program is parsed and compiled once into one register bytecode, shared by both languages; bytecode read from bytes is verified first. Each instruction is linked from a per-architecture template into amd64 or arm64 machine code, which calls shared hand-written kernels and native builtins; hot functions can move on to an optimizing second tier. The rare case a template does not handle is handed to the bytecode interpreter, the oracle every tier agrees with, and execution comes back. Every value of both languages lives in one capped arena with a precise, non-moving collector. A program that passes its memory cap, its deadline or an interrupt from Go stops with an error it cannot catch, and the runtime stays usable." width="100%">
  </picture>
</p>

[Quick start](#quick-start) · [Embedding](#embedding) · [Host modules](#host-modules) ·
[Execution tiers](#execution-tiers) · [Node.js](#nodejs-compatibility) · [Safety](#safety-model) ·
[Conformance](#conformance) · [Architecture](#architecture) · [License](#license)

## Quick start

Download `warp` from the [latest release](https://github.com/samyfodil/warp/releases/latest). There is one archive per
OS and architecture (Linux, macOS and Windows, each on amd64 and arm64), and `SHA256SUMS` lists their checksums.
On Linux or macOS:

```sh
v=v0.1.0
os=$(uname -s | tr A-Z a-z)                                 # linux or darwin
arch=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')  # amd64 or arm64
curl -fL -O https://github.com/samyfodil/warp/releases/download/$v/warp-$v-$os-$arch.tar.gz \
         -O https://github.com/samyfodil/warp/releases/download/$v/SHA256SUMS
shasum -a 256 -c --ignore-missing SHA256SUMS
tar xzf warp-$v-$os-$arch.tar.gz
sudo install warp-$v-$os-$arch/warp /usr/local/bin/
```

On Windows, unzip `warp-v0.1.0-windows-amd64.zip` (or `-arm64`) and run `warp.exe`. On macOS, a
copy downloaded with a browser is quarantined. Clear that once with
`xattr -d com.apple.quarantine warp`.

```sh
warp -e 'const a = [1, 2, 3].map(x => x * 2); a.join(",")'
# 2,4,6

warp py -c 'import json; print(json.dumps({"total": sum(range(10))}))'
# {"total": 45}
```

`warp <file>` picks the language from the file's extension (`.js`, `.mjs`, `.py`), from the header
of a compiled artifact, or from its `#!` line:

```sh
warp script.js                 # JavaScript, with the JIT
warp -tier bytecode script.js  # on the bytecode VM only
warp js -m module.mjs          # as an ES module
warp node app.js               # as Node.js runs it: require, import, timers, the event loop
warp app.py                    # Python, with CPython's command line (warp py -h)
warp py -X tier=bytecode app.py
warp -o app.wjs app.js         # compile ahead of time; warp app.wjs runs it
```

### Build from source

You need **Go 1.27 or newer**. `cmd/warp` is a Go module of its own, and it uses the engine and
`nodejs/` from the same checkout.

```sh
git clone https://github.com/samyfodil/warp && cd warp
(cd cmd/warp && CGO_ENABLED=0 go build -o ../../warp .)
```

## Embedding

[js](js/) and [python](python/) are the Go embedding APIs. A `Runtime` is one isolated program
with its own arena. Add warp to your module. It needs Go 1.27 or newer and builds without cgo.
Run `go mod tidy` once your code imports warp's packages:

```sh
go get github.com/samyfodil/warp@v0.1.0
go mod tidy
```

```go
import (
	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/python"
)
```

```go
r, _ := js.New(js.WithTimeout(time.Second))
defer r.Close()

r.Set("greet", func(name string) string { return "hello, " + name })
v, err := r.RunString(`greet("world")`)
if errors.Is(err, js.ErrTimeout) {
	// the script ran too long; r is still usable
}

var out struct{ Total float64 `js:"total"` }
res, _ := r.RunString(`({total: [1, 2, 3].reduce((a, b) => a + b)})`)
r.ExportTo(res, &out)
```

Go values and functions convert by reflection (`Set`, `ToValue`). JS values come back as plain
(`Export`) or typed (`ExportTo`) Go values. A script compiles once and runs in many runtimes
(`Compile`, `RunProgram`), and `Fn2`, `ExportAs` and `CallAs` skip reflection on hot paths.

```go
rt, _ := python.New(python.WithHost(hostos.Real()))
defer rt.Close()

rt.Exec("setup", "import json\nx = json.dumps({'a': [1, 2]})")
x, _ := rt.Get("x")
s, _ := x.Str() // {"a": [1, 2]}
```

`python.WithModule` adds a built-in module whose functions are Go. `Import`, `Eval` and the `Value`
methods (`GetAttr`, `Call`, `GetItem`, ...) drive the interpreter from Go.

Both runtimes take `WithMemoryLimit`, `WithStackLimit`, `WithHost` and `WithHostModules`, and
both stop on `Interrupt`. A `Runtime` is used from one goroutine at a time; run one per goroutine
for parallelism.

## Host modules

A host module is a WIT interface implemented in Go ([hostmod](hostmod/)). One registry serves
JavaScript, Python, and WebAssembly components alike:

```go
reg := hostmod.New()
reg.DefineSource("greet.wit", `
	package example:greet@1.0.0;
	interface hello {
		greet: func(name: string) -> string;
	}`)
reg.Implement("example:greet/hello@1.0.0", "greet",
	func(ctx context.Context, args []hostmod.Value) ([]hostmod.Value, error) {
		return []hostmod.Value{"hello, " + args[0].(string)}, nil
	})

r, _ := js.New(js.WithHostModules(reg))              // import { greet } from "example:greet/hello"
rt, _ := python.New(python.WithHostModules(reg))     // from wit_world.imports import hello
opts, _ := reg.ComponentOptions()                    // a wazy component's imports
```

Values follow the bindings guest code already expects: jco's for JavaScript and componentize-py's
for Python. [docs/58](docs/58-host-modules.md) has the mapping.

## Execution tiers

| Tier | Role |
| --- | --- |
| **Baseline machine code** | The default where the platform has a backend. Each bytecode instruction links from a per-architecture template that handles its common case and calls shared hand-written kernels (`internal/jitcore`) for the rest, so linking costs no compile pause. `-tier aot` (default) links every function as it loads; `-tier jit` (`js.WithJIT`) links hot functions only and enters running loops. |
| **Second tier** | An optimizing compiler for hot functions: SSA built from the bytecode and what each site observed, with guards that fall back to baseline code. Opt-in with `-tier2 b`. |
| **Bytecode VM** | Runs everything on a platform with no backend, all code with `WithInterpreterOnly()` or `-tier bytecode`, and whatever a template hands off. |

Python uses the same tiers: its hot functions link on the same baseline linker with exact reference
counts (`-X native=0` keeps it on the interpreter). A compiled program (`.wjs`, `.wpy`,
`js.Program.Marshal`) stores the bytecode, so loading it skips parsing and compiling.

## Node.js compatibility

`warp node` runs a file with module loading, timers and an event loop. The entry point is
CommonJS, or an ES module for `.mjs` files and packages with `"type": "module"`. Resolution
supports relative files, `node_modules`, package `exports` and `imports`, CommonJS/ES module
interop and top-level await.

| Area | Modules |
| --- | --- |
| Files and processes | `fs`, `path`, `os`, `process`, `child_process`, `worker_threads`, `tty` |
| Network | `http`, `https`, `net`, `tls`, `dns`, `dgram` |
| Data and streams | `buffer`, `stream`, `string_decoder`, `zlib` |
| Utilities | `events`, `util`, `url`, `querystring`, `crypto`, `module`, `vm`, `readline`, `console`, `timers`, `async_hooks`, `perf_hooks`, `assert` |

Globals include `Buffer`, `process`, `console`, timers, `URL`, `fetch`, web streams, `EventTarget`,
`AbortController`, Web Crypto and `WebAssembly` (through [wazy](https://github.com/samyfodil/wazy)). It
runs a Next.js production server. A module being present does not mean it matches Node.js's API
completely.

## Safety model

warp is designed to run untrusted code:

- **A capped arena.** Objects, strings, closures and stack frames live in a flat arena addressed by
  offsets. The cap is per runtime, not a limit on the process.
- **Precise, non-moving GC.** The collector runs where every live value can be enumerated,
  including native frames spilled at runtime exits.
- **Interruptible execution.** An embedder can interrupt a run from any goroutine, or bound it
  with a timeout or a `context.Context`. Native code checks at every function entry and loop
  iteration, and the stop is not an exception a program can catch.
- **No ambient authority.** Without `WithHost`, a program is granted nothing: no files, processes,
  sockets or environment. `hostos.Real()` grants the real system, and an embedder can pass its own
  policy.

[docs/08](docs/08-safety-model.md) has the layer contracts and the trust boundary. Persisted
compiled code (`.wjs`, `.wpy`) is a trusted artifact.

## Conformance

JavaScript is measured on the full test262 corpus (language, built-ins and Intl) against Node.js
([report](docs/PARITY_REPORT.md)):

| Result | Files |
| --- | ---: |
| Corpus | 50,606 |
| Pass | 50,564 |
| Runtime failure | 42 |
| Node passes, warp fails | 0 |

Every compiler or codegen change is gated on native and bytecode agreeing on all 50,606 files, on
amd64 and arm64. Python is measured on CPython 3.12.3's own test suite (`Lib/test`), with
CPython's output as the oracle.

## Architecture

The front ends produce one bytecode format. The baseline linker turns each instruction into its
per-architecture template; templates call shared kernels and hand off the rare cases to the
interpreter. Both languages share the bytecode, the templates and kernels, the arena and its cell
layouts.

| Read | Covers |
| --- | --- |
| [Architecture](ARCHITECTURE.md) · [Principles](docs/00-principles.md) | Data flow and design constraints |
| [Bytecode and artifact](docs/02-bytecode-and-artifact.md) | Program representation |
| [Baseline tier](docs/67-baseline-tier.md) · [Templates and kernels](docs/71-no-visa.md) · [Kernels](docs/63-jitcore.md) · [Native builtins](docs/69-native-builtins.md) | Machine code |
| [Second tier](docs/74-hot-tier.md) · [Python on the baseline tier](docs/75-python-baseline.md) | Optimizing tier; Python's machine code |
| [Two engines](docs/56-two-engines.md) | How Python shares the engine with JavaScript |
| [Host boundary](docs/57-host-boundary.md) · [Host modules](docs/58-host-modules.md) | What a program may reach, and how Go extends it |

## Status

warp is under active development. The `js`, `python`, `hostmod` and `hostos` APIs may still change
before 1.0. [AGENTS.md](AGENTS.md) describes how the project is tested and measured.

## License

warp is licensed under the [Apache License 2.0](LICENSE); see [COPYRIGHT](COPYRIGHT). It includes code
and data from other projects, much of it ported to Go, each under its own license:
[THIRD_PARTY.md](THIRD_PARTY.md) lists them and how warp uses each.
