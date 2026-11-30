# 61. The warp archive (design)

A project of many modules ships as one file, `app.warp`: every module compiled, its virtual machine
code included, with the project's resource files and a manifest naming the entry point. The archive
is a zip, as a JAR, a wheel or a PEX is, and warp runs it as it runs a single compiled file. This note
fixes the format and the loading contract before code. Nothing here changes the arena, a frame shape
or the single-file `.wjs` and `.wpy` formats.

## 1. Where things stand

| Piece | Today |
| --- | --- |
| `warp -o app.wjs app.js` | Compiles one file. `import` and `require` resolve from disk at run time and compile what they find; only the entry carries its visa. |
| `warp -o app.wpy app.py` | Compiles the program with the user modules beside it and the frozen stdlib it imports into one artifact. A module imported by name at run time, a package directory and a data file come from disk. No visa yet (docs/60, increment 2). |
| JS module loading | The VM asks a resolver for an artifact (`vm.SetImportResolverAttrs`); the `js` facade fills it from `ModuleHost`, whose `Load` returns source text. |
| Python module loading | `sys.meta_path` finds modules as CPython does, a zip on `sys.path` and a sourceless `.pyc` included (`srcimport.go`); a source module compiles natively. |
| Host access | Every file a program reads goes through `hostos.Host`'s `Fs`. |

## 2. Goals

- One file runs a whole project: `warp app.warp [args]`, or from Go an `*archive.Archive` handed to
  `js.New` or `python.New` with `WithArchive`.
- Every module in it carries its visa, so running the archive lowers nothing ahead of time again.
- Startup decodes only the modules the run imports.
- A program sees the archive the way CPython sees a zip on `sys.path` and Node sees a directory:
  `__file__`, `import.meta.url`, `__dirname`, `importlib.resources` and `fs` reads of the project's
  own files all work.
- An archive from an untrusted source is untrusted code, and opening it is as safe as running it.

Not goals: signing (a later note), installing dependencies (the archive packs what is on disk; it
fetches nothing), and a format any other runtime reads.

## 3. Format

A zip file. Go's `archive/zip` reads it with random access through the central directory, and
`unzip -l` lists it. Every entry is a regular file; a directory entry, a symlink, an absolute name, a
`..` component, a backslash and a duplicate name make the archive invalid.

```
warp.json                  the manifest
src/main.js.wjs            a compiled JS module: the warpfile -o writes, visa included
src/util/strings.js.wjs
node_modules/left-pad/package.json
node_modules/left-pad/index.js.wjs
lib/report.py.wpy          a compiled Python module
lib/templates/page.html    a resource, stored as it is on disk
```

- **Units.** A compiled module is stored under its source path plus the unit extension, and is the
  same bytes `-o` writes for that file alone, its fingerprint section and visa included. Units are
  stored, not deflated, so a unit is read in place.
- **Resources.** Any other file the build includes, under its project-relative path. `package.json`
  files are resources: the JS resolver reads them as Node does. Resources may be deflated.
- **The manifest**, `warp.json`:

  ```json
  {
    "warp": 1,
    "fingerprint": "9f2c41a07d3e5b11",
    "entry": "src/main.js",
    "sealed": true,
    "units": {"src/main.js": {"lang": "js", "kind": "module"}, "lib/report.py": {"lang": "py"}},
    "limits": {"files": 412, "bytes": 18734592}
  }
  ```

  `fingerprint` is the build's (`bytecode.BuildFingerprint`); every unit's own section must equal it.
  `units` maps each source path to its language and, for JS, whether it is an ES module or a script
  (CommonJS). `limits` is checked against the central directory before anything is read.

## 4. Loading

`archive.Open(path)` (a new top-level package beside `hostos` and `hostmod`, used by both facades and
the CLI) reads the central directory and the manifest, and checks names, limits and the fingerprint.
It decodes no unit. The archive then appears to the program as a read-only directory at its own path:
a module at `lib/report.py` has `__file__` `/srv/app.warp/lib/report.py`, as CPython names a module
in a zip.

- **JavaScript.** The facade gains a compiled load beside `ModuleHost.Load`:
  `LoadProgram func(key string) (*Program, error)`, tried first, with `Load` the fallback for source.
  The archive's module host resolves a request with Node's algorithm (relative paths, `index.js`,
  extensions, `package.json` `main` and `exports`, `node_modules` lookup) over the archive's names,
  where `x.js` exists when `x.js.wjs` does. It loads the unit with the visa it carries, as
  `runArtifact` runs a `.wjs` today. `require` takes the same path through the Node layer's resolver.
- **Python.** The archive goes first on `sys.path`. Its finder is the zip finder `importlib` already
  runs, extended to recognize a `.wpy` unit as a compiled module (CPython's sourceless `.pyc` path,
  with warp's own unit in place of marshal data), and to run its visa.
- **Resources.** `hostos.Host`'s `Fs` gets an overlay: names under the archive's path read from the
  archive, read-only (opening one for writing is `EROFS`). So `fs.readFileSync(join(__dirname, x))`,
  `open(Path(__file__).parent / x)` and `importlib.resources.files(pkg)` read the project's files
  with no change to the program.
- **Sealed.** With `"sealed": true`, the default, a request that names nothing in the archive, the
  builtin or Node modules, the frozen stdlib or a host module (docs/58) fails as a missing module
  would. Not sealed, it falls through to the host's own `Fs`. The embedder decides, with
  `WithArchiveFallback`; the manifest only records what the build intended.

## 5. Mixed languages

An archive may hold JS and Python units together. They call each other through host modules
(docs/58), not through each other's import systems: a JS module never imports a `.py` unit, and the
Python import system never sees a `.wjs` one. The entry decides which engine starts; the other starts
when a host module bound to it is first called.

## 6. Building

`warp build [-o app.warp] <entry>` compiles the entry and every module it can reach: static imports,
`require` calls with a string literal, Python imports by name, and the packages those resolve to under
the project root, including `node_modules` and a project-local site-packages. A module reached only
dynamically (a computed `import()` or `importlib.import_module`) and a resource are named with
`--include <glob>` (relative to the project root, `**` spanning any number of directories); the build
lists, on stderr, every dynamic import it could not follow. Packages
are compiled like the project's own files: every `.js`, `.mjs` and `.cjs` under `node_modules` and
every `.py` under site-packages it packs becomes a unit, never source. What stays a resource is what
a program reads as data: `package.json`, a `.json` loaded by `require`, and files read through `fs`
or `open`. A native addon (`.node`, or a CPython extension module) cannot run on warp, so the build
refuses a package that needs one and names it. The stdlib
of either language is not packed: it is part of warp. A build is deterministic: entries are written
sorted, with zero timestamps, so the same tree gives the same bytes.

### Project files

`warp build` reads the project's own description, and with one in the directory it needs no
arguments.

- **`package.json`.**
  - The entry: `exports["."]`, else `main`, else the single `bin` entry (`--bin <name>` for one of
    several).
  - The module kind: the nearest `package.json`'s `"type"` decides whether a `.js` file, the project's
    or a package's in `node_modules`, compiles as an ES module or as CommonJS (`.mjs` and `.cjs` decide
    for themselves). The kind is what the manifest records per unit.
  - Resolution: `exports` with the conditions `warp`, `node`, `import` or `require`, and `default`, in
    that order; `imports` (`#name` aliases); `main`. The build resolves with the same code the
    archive's module host runs, so the two cannot disagree.
  - Dependencies: what is packed is what the entry reaches. The lists make the errors precise: an
    import of a package `dependencies` and `optionalDependencies` do not declare, or a declared one
    that is not installed, is named; `devDependencies` are never packed.
- **`pyproject.toml`.** The entry from `[project.scripts]` (a `module:function` target), the package
  roots from the build backend's layout (`src/` or flat), and the dependencies from
  `[project] dependencies`, read the same way.
- **Scripts.** `warp build`, or `warp build <dir>`, builds the project the way its `package.json`
  says it is built and started:

  ```json
  {
    "scripts": {
      "build": "next build && cp -r public .next/standalone/ && cp -r .next/static .next/standalone/.next/",
      "start": "node .next/standalone/server.js"
    }
  }
  ```

  It runs the `build` script with the project's package manager (`npm run build`; the
  `packageManager` field names another, else the lockfile does: pnpm, yarn, bun), unless
  `-skip-build`. The entry is the file the `start` script runs with `node` (its options and any
  `VAR=value` before it skipped), else `server.js` when there is one, as `npm start` does, else
  `main`. A start script that runs no file with node (`next start`) is an error that names it. The
  archive is `<name>.warp` in the project directory, named from the package's `name` as `npm pack`
  names a tarball (`-o` names another).

- **What is packed.** The distribution the start script runs, whole: every file of the entry's
  directory, and of every package a module of the program comes from. The entry, every module it
  reaches and the JavaScript an `-include` glob names are units, compiled with their visa; every
  other file is packed as it is. A browser bundle and a public asset are files the server serves,
  never compiled; a module only a computed `require` or `import()` loads is a file too, which the
  archive compiles when it runs (`-include` stores its code instead). A package nothing reaches is
  not packed, so neither is a development dependency, nor a source outside the distribution. A
  native addon is left out and named, since warp cannot load one. The build decides nothing about
  the project: what the distribution holds is what the archive holds.

The build installs nothing: dependencies are installed first, and the project's build script
produces the distribution the archive is made of.

### Bundler output

For JavaScript the usual input is a bundler's output (Vite's SSR build, esbuild, Rollup, tsup): the
bundler has resolved, tree-shaken and lowered the code, TypeScript and JSX included, so warp compiles
plain JavaScript. A one-file bundle needs nothing new (`warp -o app.wjs dist/server.js`); `warp build
dist/server.js` adds the assets beside it and the packages the bundler left external. A code-split
bundle is a multi-module project whose chunks are imported by literal names, so the build follows
them. The bundle's `.map` files are packed as resources, and stack traces map frames back to the
original sources through them, as Node's `--enable-source-maps` does (a later increment).

## 7. Safety

- The manifest's `limits`, a cap on the number of entries and on total uncompressed size (an option
  of `OpenArchive`), and a stored size that must match each entry's local header, are checked before
  any entry is inflated. That bounds a zip bomb.
- A name is a relative path of non-empty components with none `.` or `..`; anything else is refused at
  open, so no lookup can leave the archive.
- A unit decodes as a `.wjs` or `.wpy` does: fingerprint first, then `bytecode.Verify`, then the
  stored visa's own checks. A corrupt unit is an error for that import, never a fault.
- Memory: a unit's bytes are read into the Go heap as a single file's are; resources are streamed
  through the overlay and never held whole.

## 8. The native code cache and AOT

Each unit's visa is the lowering `-o` stores today, so every module runs AOT and nothing is lowered at
load. The machine-code cache (docs/53) applies per unit as it does to a single file: its key carries
the unit's identity and the load-time bases (function and IC-site ids) the code bakes in, so a hit
needs the same unit at the same bases. `-aot=false` (`WithoutAOT`) ignores every unit's visa, as for
a single file.

## 9. Increments

1. **JavaScript.** The format, `archive.Open`, `ModuleHost.LoadProgram`, the archive module host with
   Node resolution, `warp build` for JS, the CLI and `js.WithArchive`, sealed and fallback. Tests: a
   multi-module project with `node_modules` runs from its archive with zero lowerings at run time,
   and every invalid name, a bomb and a stale unit are refused.
2. **Python.** After docs/60 increment 2 gives `.wpy` its visa: units in the zip finder,
   `python.WithArchive`, `warp build` for Python, `importlib.resources` over the overlay.
3. **Resources and mixed archives.** The read-only `Fs` overlay for both languages, and an archive
   whose JS and Python units meet through a host module.
4. **Source maps.** Stack frames of a bundled module mapped back through its packed `.map`.

## 10. Decisions

Approved 11-03:

- a zip archive of per-module units with their visa, a manifest and resources;
- sealed by default;
- JS and Python units may share an archive;
- `warp build` packs everything the entry reaches under the project root, `node_modules` and a
  project-local site-packages included, as units, and nothing else without `--include`;
- `.warp` names an archive; `.wjs` and `.wpy` stay the single-unit files;
- `warp build` reads `package.json` and `pyproject.toml` (entry, module kinds, resolution,
  dependencies) and runs no install script.

Changed 11-09: `warp build` runs the project's `build` script with its package manager and packs
what its `start` script runs: the entry's directory and every package the program reaches, whole,
its modules compiled and every other file as it is. It replaces the `warp` section of
`package.json` and the rule that the build runs no build script.