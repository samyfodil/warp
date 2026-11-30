# 09 — Serialization (compiled files)

Serialization stores **compiled code**, never a running runtime. A program compiled once can be
shipped and loaded without parsing or compiling it again. There is no heap snapshot and no start from
an image. The default path compiles in process, and nothing depends on serialization.

## What is stored

A compiled file stores one artifact (`internal/bytecode`): register bytecode for every function,
constants, function prototypes, string and BigInt pools, and the rest of the artifact's fields. It does
not store machine code. Baseline code is linked from templates when the unit loads, in time linear in
its size ([71-no-visa.md](71-no-visa.md)), so storing it would save little and tie the file to one
architecture and one build's templates.

| Form | What it is |
| --- | --- |
| `.wjs`, `.wpy` | One artifact (`warp -o app.wjs app.js`, `js.Program.Marshal` / `js.LoadProgram`, the same in `python`). |
| Archive | A zip of a project's compiled modules, resource files and a manifest naming the entry ([61-warp-archive.md](61-warp-archive.md), `archive`). |
| Compile cache | Units an embedder keeps between runs, as V8's code cache, for both languages through one store (`internal/unitcache`: `js.WithCompileCache`, `python.WithCompileCache`, `UnitCache`). See "Compile cache" below. |
| Python code objects | `marshal.dumps` of a code object embeds the artifact of its unit. |

## Format

`internal/warpfile`; all integers little-endian:

```
magic "WARP" | version u16 | flags u16 | secCount u16 | lang u16
directory: secCount × { id u16, pad u16, offset u32, length u32 }
section payloads
crc32 u32   // over every preceding byte
```

Sections: Fingerprint 9 (mandatory), Code 1, Constants 2, Funcs 3, Strings 6, BigInts 7, Meta 8.
Section ids are append-only. A decoder skips a section it does not know, so a new optional section
does not move the version.

- **Meta** holds every other artifact field, encoded by walking its Go type (`reflect.go`), so an
  added field round-trips without touching the codec.
- **lang** names the source language (0 JavaScript, 1 Python). It is the authority over the
  extension, and the decoder refuses a file whose header and artifact disagree.

## Refusing what this build cannot run

- **Version** (`warpfile.Version`) moves when the encoding changes. A decoder refuses an unknown
  version rather than guessing.
- **Fingerprint** (`bytecode.BuildFingerprint`) moves when what the bytecode *means* changes. It hashes
  the opcode set, the tables bytecode operands index, the value kinds, the layout of `Artifact`, and
  `bytecode.Generation`, a counter bumped by hand when the compiler emits different bytecode for the
  same source or the runtime reads an instruction differently. The decoder checks it before decoding
  any other section, and refuses a missing or different one with `ErrUnknownVersion`.
- `js.BytecodeVersion()` is `warp<Version>-<fingerprint>`, a key for caches of marshaled programs.
- `js`'s `TestBytecodeGolden` compiles a fixed corpus, hashes the marshaled bytes, and fails when the
  hash moves under an unchanged version.

## Determinism

`EncodeCode` is a pure function of the artifact and the build's fingerprint. Every field is written
positionally, with no map iteration and no canonicalization at encode time. So an encode, decode, encode
round trip is byte-identical (`TestRoundTripByteIdentical`), and a build is reproducible.

## Trust

The CRC checks integrity; it is not a security boundary. Decoding is hardened against hostile input:
every length is checked against the bytes that remain, a function body must lie on instruction
boundaries inside Code, and a malformed file is an error, never a panic or an out-of-bounds read.
`bytecode.Verify` then checks every instruction against the per-opcode operand table: the op is
defined and of the artifact's language, every register and register range lies in the frame, every
constant, name, function, upvalue and site index exists, every target lies in the function, and each
function header fits its body and frame ([08-safety-model.md](08-safety-model.md) lists the checks).

Verify proves the kinds of value some ops assume a register holds (a box, a comprehension's list,
set or dict), refuses the ops no compiler emits, and the other ops that assume a kind test it where
they run, so the guest APIs that load bytecode from bytes, Python's `marshal.loads` and node's
`cachedData`, run only what those checks accept ([08-safety-model.md](08-safety-model.md) lists them).

## Compile cache

One store keeps compiled units of every language for later runs: `internal/unitcache`.

- **Key.** A unit is filed under sha256 of the build fingerprint, the language, the file name the
  code reports, the source and the language's compile options (JS: parameters, line and column
  offsets, context extensions, disabled features, script or wrapped function; Python: the compiler
  generation, mode, package, optimization level, int digit limit, type comments).
- **Check.** A unit read back must be of the key's language and source; anything else is a miss and
  is compiled again. A store with a secret (`unitcache.Sealer`; a `Dir` keeps one) seals every unit it
  is given: HMAC-SHA256 under the secret of the unit's key and bytes. A unit whose seal holds is this
  build's compiler output and loads through `warpfile.DecodeCompiled`, without `bytecode.Verify`, so a
  warm load costs a hash, not a verification; one whose seal fails is a miss. A store without a secret
  has every unit go through `warpfile.DecodeCode`, Verify included. The secret is `<dir>/secret`, 32
  random bytes the directory's owner alone may read, made at first use (two processes making it at
  once may each seal with their own until the next run, whose loads of the loser's units miss). Guest
  code that can read the directory can read the secret: the CLI's guests can anyway (they have the
  user's files and processes), and an embedder that runs untrusted code keeps the cache directory out
  of the guest's file system, as it must keep the sources the keys name.
- **Linked programs.** `warp py file.py` compiles the script with the modules it imports that sit
  beside it or in the standard library (docs/56 §7.25). That program is kept too: under a key of the
  script and of every module the compile asked its loader for, with the answer (the file and the
  source's sha256, or none found), and a list of those answers under a key of the script alone. A run
  asks the loader again for each module on the list and loads the program only while every answer is
  the one it was compiled with, so a changed, moved, new or shadowing module compiles it again. A
  program that warns while compiling is compiled each time, so it warns again.
- **Directory store** (`unitcache.Dir`). `<dir>/<build>/<hex key>.unit`, where `<build>` names the
  executable (path, size, modification time) and the bytecode fingerprint. Units are written by a
  goroutine to a temporary name and renamed into place; one waiting to be written is already seen
  by `Get` in the process; `Flush` (Runtime.Close, the CLI's exit) waits for them. Another build's
  subdirectory unused for 7 days is removed. Runtimes of one process share one `Dir` per directory.
- **Default directory.** `warp/units` in the user's cache directory (`os.UserCacheDir` over the
  host's environment), else `warp-units` in the temporary directory.
- **Who uses it.** JavaScript: `CompileFunction` and named scripts, never eval code; a compile may
  name its own store (`ScriptOrigin.CompileCache`, from `Runtime.OpenCompileCache`), as V8's embedder
  hands each compile its cached data: node's `module.enableCompileCache` and `NODE_COMPILE_CACHE`
  keep the user's CommonJS modules there and node's own modules in the runtime's store. Python: the embedded standard library, the frozen modules and a program's own imported
  files. An imported file gets a `__pycache__/<name>.<sys.implementation.cache_tag>[.opt-N].pyc`
  beside its source as CPython does (CPython's 16-byte header, checked by mtime and size or by
  hash; nothing is cached when `cache_tag` is None). With a store the `.pyc` is a stub: one marshal
  record of type `'C'` (key, function index, language, file name, package) naming the unit in the
  store, which is written first, so a stub on disk has its unit on disk. A stub whose unit is gone
  (pruned, another store, none) is compiled again, by the import statement and by `marshal.loads`
  (so importlib's `SourceLoader` too) while the file still holds the source the key names. importlib's
  own path (`importlib.import_module`, `runpy`, a loader's `exec_module`) writes stubs too: CPython's
  `SourceLoader.get_code` runs unchanged, and `SourceFileLoader._cache_bytecode` (CPython's, with the
  `.pyc` it is handed passed through warp's stub maker) keeps the unit `compile()` just compiled from
  the file in the store and hands `set_data` the `.pyc` with get_code's header and a stub payload.
  Data that is not that unit's `.pyc` is written as it is. A stale hash-based `.pyc` is written again
  hash-based with its check_source flag, on both paths, as CPython writes it. Without
  a store, when the store cannot be written, and for what `py_compile` and `compileall` write (also
  sourceless `compileall -b` output), the `.pyc` holds the full unit (`'c'`); a stub needs its
  source or its unit, so ship sourceless code with `py_compile`/`compileall`. A current `.pyc` whose payload is no code fails the import with what
  marshal raises (EOFError, ValueError) or ImportError, as in CPython. The standard library's
  modules get a hash-checked `.pyc` too when `sys.pycache_prefix` is set.
- **Opt-in.** Embedders get no store unless they ask (`js.WithCompileCache(dir)`,
  `python.WithCompileCache(dir)`, `""` for the default directory): without one, Python compiles the
  standard library once per process. The CLI opens the default store for `-node` (`-compile-cache
  <dir>`) and for Python (`-X compile_cache=<dir>`); `-B`, `PYTHONDONTWRITEBYTECODE` and
  `sys.dont_write_bytecode` stop Python's writes to it.

