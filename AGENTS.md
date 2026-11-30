# AGENTS.md

Guidance for coding agents (and humans) working in this repository.

## What this is

warp is a pure-Go (no cgo) JavaScript and Python engine. Both languages compile to one register
bytecode, which runs on an interpreter or as baseline machine code linked from per-instruction
templates and shared hand-written kernels, on amd64 and arm64 (Linux, macOS, Windows); an opt-in
second tier optimizes hot functions. The two goals are safety (untrusted code cannot corrupt the host,
exceed its memory budget or hang) and performance (the gap to V8 for JavaScript and to CPython for
Python).

## Where things are

| Path | What it is |
| --- | --- |
| `internal/parser`, `internal/ast` | JavaScript source to AST. |
| `internal/compiler` | AST to register bytecode (the program artifact, `internal/bytecode`). |
| `internal/baseline`, `internal/codegen/{amd64,arm64}`, `internal/load` | The baseline tier: the linker and the per-architecture templates each bytecode instruction links from (docs/67, docs/71). |
| `internal/jitcore` | Hand-written kernels templates call, native builtins included (docs/63, docs/69). |
| `internal/tier2`, `internal/hot` | The second tier: SSA for hot functions and its back end (docs/74). |
| `internal/js/runtime` | The JavaScript VM, builtins, runtime, tier-up. Most JS tests and probes live here. |
| `internal/py/{parser,compiler,runtime}` | Python: source to bytecode, the interpreter, builtins and C-module ports. |
| `internal/py/stdlib` | CPython 3.12.3's standard library. |
| `internal/value`, `internal/mem`, `internal/heap` | The tagged `{kind, payload}` value, the flat memory arena with its collector, and the shared cell routines, for both languages. |
| `js`, `python` | The embedding APIs. |
| `hostos`, `hostmod` | What a program may reach of the system; host modules defined in WIT. |
| `nodejs/`, `cmd/warp` | The Node.js compatibility layer and the CLI (each its own module). |
| `internal/test262` | The test262 corpus runner (`TestZZCorpus`). |
| `scripts/` | `cap` (the memory-capped test runner), `test262-parity/` (the Node.js parity report), `pycorpus/` (the CPython `Lib/test` gate), `pybench/` and `djangobench/` (Python benchmarks), `perfattr/` and `jitprof/` (profiles of generated code), `architecture-svg.go` (the README's diagram). |

Read [ARCHITECTURE.md](ARCHITECTURE.md), `docs/00`, `docs/02` and `docs/08` before changing a component
contract. The other docs are design records for individual features, written when each was built.

## Engine invariants

- **The interpreter is the oracle.** Every machine-code tier must agree with the bytecode interpreter;
  a wrong template, kernel or second-tier rule shows up as a tier divergence.
- **Go is the slow path.** Builtins are Go with machine-code kernels for their common cases (docs/69),
  not self-hosted JS. A handoff to Go inside a hot loop is a cliff that no correctness gate sees.
- **All JS state lives in the memory arena** (`mem`), which stays JavaScript-agnostic. Memory layout
  and frame-shape changes are design decisions: write them up under `docs/` first.
- **Node.js gaps are added as real modules**, never through a tree-walking interpreter.
- **Library code reads no environment variables.** Features are options. `ZZ_*` variables exist only
  in tests and probes.
- **Cell layouts are shared.** Both languages use one arena, one bytecode and shared cell layouts; no
  layout belongs to one language.
- **A handoff is silent:** an instruction a template does not finish runs in Go, results still agree,
  and it is many times slower. Check that a fast path both fires and executes (jitstats counters,
  `-X jitstats` for Python), not only that results agree.

## Rule 1: every test and benchmark runs under `scripts/cap`

    scripts/cap 4G -- taskset -c <cores> go test ./internal/js/runtime -count=1 -timeout 7200s

`scripts/cap [MEM] -- <cmd>` runs the command in a rootless systemd scope with `MemoryMax` (default
`$WARP_CAP_MEM` or 4G), `MemoryHigh` at 90% of it, no swap and `TasksMax=4096`, so a runaway test dies
in its own cgroup instead of taking the host down. Where `systemd-run --user` is unavailable it
refuses to run; `WARP_NO_CAP=1` bypasses it deliberately (macOS, CI). The `internal/js/runtime` suite run
uncapped beside other work has taken a development machine down.

1. **One heavy job at a time.** Never a test suite beside a build, a corpus run or a measurement.
   Check the load average first.
2. **`-timeout` is mandatory** for `./internal/js/runtime`. The suite runs 20-70 minutes; Go's default 600s
   "fails" it with a goroutine dump that reads exactly like a panic.
3. **Pin timing runs** to distinct physical cores with `taskset`. On a hybrid CPU, never mix
   performance and efficiency cores: it silently invalidates the timing.
4. **Long jobs run as `systemd-run --user --unit <name>` units**, not `nohup ... &`: a job
   backgrounded inside a tool shell dies with that shell and writes nothing. Stopping a unit orphans
   the `scripts/cap` scope under it; `pkill -x <binary>` afterwards.
5. **Never infer "still running" from an empty log.** Check the process with a pattern that cannot
   match the checker itself: `pgrep -f '[v]m\.test'`.
6. **In the foreground, split the suite by test-name prefix** so each chunk fits a 600s call.
   `^Test[A-F]` is by far the longest; the leak test is the one to run as a background unit:

       -run '^Test[A-F]'    -run '^TestZZ[A-K]'
       -run '^Test[G-Q]'    -run '^TestZZ[L-R]'
       -run '^TestR'        -run '^TestZZ[S-U]'
       -run '^Test[S-Y]'    -run '^TestZZ[W-Z]'
       -run '^TestZZV'      <- TestZZVMChurnDoesNotLeak

## Rule 2: a perf claim is two binaries, or it is not a claim

- Two `cmp`-different binaries built at two commits, n >= 20 paired rounds on the gap map (n >= 40
  standalone), interleaved in **alternating** order, on a box that is more than 90% idle. A fixed
  A-then-B order has measured a 2% delta on byte-identical code. Build each arm with `go test -c`
  from a clean worktree at its commit, refuse to time two binaries that `cmp` says are identical, and
  report the per-round paired delta, not the difference of two averages.
- The gap map is `ZZ_GAPMAP=1 go test ./internal/js/runtime -run '^TestZZGapMapM4$' -v`;
  `ZZ_GAPMAP_SHAPE=a,b` restricts it and `ZZ_GAPMAP_BLOCKS=<n>` sets the block count.
- On a server workload (the Next.js and Django benchmarks), compare instructions retired per request
  between the two binaries: it is stable to about 0.1% where wall-clock time is not.
- **Time it on the right CPU.** The goal metric is the live-V8 gap map on a Skylake-SP server.
  CPUs with memory renaming (recent Intel client cores, Apple M-series) hide store-to-reload chains
  that Skylake pays for: a memory-access change can read flat on one and move 25% on the other.
  Skylake also has the JCC erratum, so code layout alone moves some shapes by a few percent.
- Absolute gap-map numbers are not comparable across runs; only paired deltas are. The gap map takes
  the minimum over blocks, which hides GC wins: use `ZZ_GAPMAP_BLOCKS=1` for a GC change. A run
  taken while the load average was high, or whose per-arm medians disagree in sign with the paired
  delta, is contaminated: re-run it.
- Before trusting any build that enables a default-off optimization stack, time one gap-map run
  first and check results: a miscompiled loop reads as a timing.

## Rule 3: correctness gates, and the subset does not count

- `TestEval|TestVM|TestNative` passes with miscompiles present. A codegen or compile-layer change
  owes the **full** `internal/js/runtime` suite and the test262 corpus gate: native == bytecode over all
  50,606 files, **0 native divergences**. `TestZZCorpus` writes one verdict per file
  (`ZZ_CORPUS_OUT=<file>`, corpus at `TEST262_ROOT`); run it once on the bytecode tier and once with
  `ZZ_TIER=native` (and a leg with `ZZ_TIER=jit ZZ_JIT_THRESHOLD=1` for tier-up changes, `ZZ_TIER2=b`
  for second-tier changes), then compare the verdict files by path. Any file whose verdict moved is a
  divergence.
- A change to shared code (`internal/js/runtime`, `internal/baseline`, `internal/codegen`,
  `internal/jitcore`, `mem`) also owes the same corpus gate on arm64 (an Apple M-series Mac). arm64
  has caught failures amd64 never showed.
- Run corpus legs on a server, not on a development machine: they are long and memory-heavy.
- A timeout-only divergence on a loaded small box (a Goldmont Atom) is usually a deadline flake.
  Confirm by running the file alone on both tiers (`ZZ_ONE=<path under the corpus> TestZZOne`, with
  and without `ZZ_TIER=native`) before calling it clean or broken. Clustered timeouts are a
  compile-time regression, not a flake.
- A gate PASS can hide a regression on every tier at once: diff the non-pass list against the
  previous gate.
- The corpus cannot see bugs where every tier agrees, or where an optimization breaks per-node
  identity. Write the test that does, and ablate it: revert the fix and watch it fail.

## Python

- CPython 3.12.3 (the `v3.12.3` tag, not the 3.12 branch) is the reference: C modules are ported
  from that tag, and its output is the oracle. No stubs, stand-in modules or hardcoded answers.
- `internal/py/runtime` `TestPrograms` runs every `testdata/*.py` in every mode (interpreter, `.wpy`
  round trip, GC stress, accelerators off) against `.want` files written by CPython. `ZZ_PYNATIVE=0`
  runs the suite on the interpreter, `ZZ_PYNATIVE=1` links every function at its first run,
  `ZZ_PYFREECHECK=1` checks every free.
- The Python corpus gate is CPython 3.12.3's own `Lib/test`, every test by id (`scripts/pycorpus`):
  a leg with `-X native=0` (the interpreter), a leg with `-X native=eager` (every function on machine
  code from its first run) and a leg on the default (linked once hot, mid-run), each native leg
  compared with the interpreter one by `cmp.py`. A change to the Python runtime, the baseline tier or
  a backend owes **0 divergences** that survive two reruns of
  the divergent modules on every tier, on amd64 and arm64. `-X jitstats` shows each native leg ran
  native code: a leg that compiled nothing passes vacuously.

## Rule 4: build tags name a CPU arch, not an OS

warp JITs on Linux, macOS and Windows on both amd64 and arm64. Probes and tests are
`//go:build amd64` or `arm64`. An OS goes in the tag (or a `_linux`/`_windows` file) only for code
that calls an OS API (mmap/Mprotect, VirtualAlloc, clock_gettime, Getrusage, /proc). Before committing
a tagged file:

    for t in {linux,darwin,windows}/{amd64,arm64}; do GOOS=${t%/*} GOARCH=${t#*/} go vet ./... ; done

## Test machines

The method assumes a few roles; any equivalent hardware works.

| Role | Used for |
| --- | --- |
| Development machine | Editing, builds, unit tests, instruction counts (`perf stat`). |
| A Skylake-SP x86 server | The goal metric: live-V8 gap map and paired A/Bs. Needs node. |
| A Goldmont Atom box (4 cores, no AVX/BMI) | Corpus gates, the leak test, A/Bs for layout-independent changes, a no-AVX target. |
| An Apple M-series Mac | The arm64 corpus gate and arm64 timing. |

Test binaries built with `go test -c` on the development machine run anywhere with the same
GOOS/GOARCH, so a server needs no Go toolchain: copy the binary and run it from the package's
directory in a copy of the tree (some tests read `testdata/` or Go sources). Keep machine-specific
notes and scripts in `scripts/local-*` or `docs/local-*`, which are gitignored.

## Style

- Smallest correct diff. Minimal comments: good code is readable; write a short one only where the
  code cannot say why. A code comment is not authority: re-measure before relying on one that
  records a measurement.
- Don't write `_ =` just to discard a return value; call the function. Handle an error that matters.
- Never edit generated code by hand (`internal/js/runtime/*_cldr_data.go`, written by the generators under
  `gen/`); regenerate it.
- Run `gofmt` on the files you touched, not over whole packages.
- Cite commits, not dates, when a comment records a measurement.
