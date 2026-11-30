# 59. Unwindable native frames

A memory fault in native code must cost its Runtime, not the process. The engine arms
`debug.SetPanicOnFault` for each outermost call and recovers the panic as `ErrFault`. That works only
if Go can unwind out of the faulting JIT frame.

## Why some frames could not be unwound

On amd64, when a signal hits a pc Go does not know, `sigpanic` setup checks the word at RSP. If that
word is a Go pc, Go treats the fault as a call from there and unwinds normally. Otherwise the
unwinder throws "unknown caller pc", which is fatal.

Most native bodies keep RSP where the trampoline (`callNative`) left it, so [RSP] is the
trampoline's return address at every instruction. Direct native-to-native calls `jmp` to the callee
and push nothing, so they keep this property too. The exception was the leaf prologue. A function
with no exits that promoted RBX, R12 or R13 pushed them at entry and popped them before `ret`.
While those pushes were live, [RSP] was a saved register value, and a fault there killed the
process.

## The frame shape

**Invariant: a native body never moves RSP.** At any instruction of a body, [RSP] is
`callNative`'s return address.

Leaf bodies no longer save anything:

- **RBX:** `callNative` already saves and restores RBX around its `CALL`. That was added so
  exit-bearing functions could pool RBX.
- **R12, R13:** these are scratch under Go's amd64 ABI ("permanent scratch registers"), so nothing
  owes their values to Go.
- **Direct-call callers:** a caller reached by a direct call keeps nothing in registers across the
  call. Every call site is an exit, and promoted registers are spilled before it and reloaded at
  the resume point.

So the push and pop were redundant, and removing them costs nothing (the alternative designs below
cost more). It also drops an OSR restriction: the OSR entry used to refuse a function with a
non-empty push, and that case no longer exists.

## Alternatives considered

- **Saving R12 and R13 in the trampoline as well:** two stores and two loads on every RunAt, for
  registers nothing needs preserved.
- **A per-VM save area addressed off RSI:** stores in the prologue and loads at every ret and
  abort stub of a leaf. Nothing needs preserving, so this is pure overhead.

## arm64

The arm64 backend emits no prologue and no stack frame. It never touches SP, X29 or X30, so LR still
holds the trampoline's return address at every native instruction, and Go's LR-based `sigpanic`
setup unwinds from there. No change is needed. `TestFaultRecovered` covers it on arm64 macOS.

## Guard

`TestFaultUnwinds` runs every fault case in a child process, including `LeafLoop`, which faults
inside an exit-free int loop that pools RBX, R12 and R13. If a future frame shape moves RSP (on
amd64) or clobbers LR (on arm64) before a faulting instruction, that child dies with "unknown caller
pc" and the test fails without taking the test binary down.
