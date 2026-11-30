# 79. Calls at near-zero cost: JS and Python, to and from Go

Every crossing between machine code and Go, and every call inside one language, should cost what the
work needs: a frame, the arguments where the callee reads them, a jump, a result. Today the cost is
mostly layers of bookkeeping, each a design choice that can move somewhere cheaper. Frames, the stack
and the memory layout may change for this.

## 1. Where it goes (amd64, .12, instructions per call, the loop subtracted)

Measured with `js/xcall_bench_test.go` and `python/xcall_bench_test.go` (the loop alone: JS 31, Python
185 per iteration).

| path | now | where |
|---|---:|---|
| JS -> JS | ~143 | call kernel 55 (callee class, flags, realm), template + entry + window zero + return stub ~90 |
| JS -> Go (raw) | ~737 | 7 Go layers: HostExit 112, hostCall 105, callHost 187, the js wrapper ~110 (defer/recover, bodies), heap-pressure check 23 (`syncFree`), activation charge 30, trampoline 35, kernel 37 |
| Go -> JS | 1376 | js layer ~680 (deadline arm/disarm 87, sweep 34, panic-on-fault, two defers, `rawArgs`), VM ~640 (`callNativePlain` 216 with a Go-side window clear and argument loop, `enterNative` 120, microtask check 52) |
| Python -> Python | ~2720 | the call goes out in machine code, every return comes back to Go: `runNative` + `exec` + `clearRegs`/`releaseDeaths` + a fresh `load.Enter` into the caller; the global `add` hashed (siphash) per lookup |
| Python -> Go | ~18200 | `python.Value` per argument: a Go allocation plus `runtime.AddCleanup` (addspecial, locks, GC) |
| Go -> Python | ~9000 | the same per-Value wrapping, the GIL taken and released per call |

## 2. Targets

| path | target |
|---|---:|
| JS -> JS, Python -> Python | ~30-60 |
| JS -> Go, Python -> Go | ~100-150 |
| Go -> JS, Go -> Python (nested) | ~100-150; outermost ~250 |

## 3. Stages, in order of payoff (Next.js: 1490 Go->JS calls, 559 host calls, 8.8K JS calls per request)

1. **Go -> JS.** `VM.Call` enters the callee's call entry (docs/77) from Go with the arguments staged in
   the arena, so the entry's immediates copy them and zero the window; no Go-side clear or loop.
   `enterNative` keeps only what a nested entry changes. The js layer does entry-only work only at the
   outermost entry, and only when there is any (a deadline set, values to sweep, jobs queued); panics
   are recovered once per outermost entry, which restores the VM state from its entry snapshot.
2. **JS -> Go.** One host-call step in `HostExit` for a host function in the running realm: the table
   entry's Go function called directly on the caller's window, the lazy host record (three stores),
   the result written, the resume. Per-call layers move: the idx memo is invalidated where prototype
   chains change (V8's protector cells), new.target is undefined outside a construct (no save), the
   realm switch is one flag test, the heap check is one compare, the activation charge only on a
   Go -> Go hop, no per-call defer.
3. **JS -> JS.** A monomorphic call site jumps to its callee's call entry (no kernel); the return
   stub's record word as an immediate (docs/77 4.1). Then the frame layout: the callee's window starts
   at the caller's outgoing arguments, so a call copies nothing; GC stack maps at safe points, so a
   frame's window need not be zeroed.
4. **Python.** A native return: the callee's registers released in machine code (the inline deaths the
   code already counts) and the caller resumed there, as JS's return stub does. `LOAD_GLOBAL` cached by
   the dict's version. `python.Value` lent for a call (rooted on the host-locals stack) and a raw host
   function API on arena values, as `js.RawCall`; `Keep` only for values Go holds past the call. The
   GIL taken once per outermost entry.

Each stage is measured per path with the benchmarks above (`~/xbrk.sh` on .12: exact instructions per
call and the per-symbol split), and on Next.js with the Mac differential.
