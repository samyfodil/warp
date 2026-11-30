# 77. The JavaScript call path

A JS->JS call from machine code is the baseline call template (`callFn`: `enter` into
`jitcore.HandCall`, the out-slot copy at the resume), the call kernel (`handCall`,
`internal/jitcore/hand_{amd64,arm64}.s`) and the callee's return stub (`BaselineStubs`). Next.js
SSR without the second tier runs every such call through that kernel: 8.8K JS direct calls per
request, about 150 instructions each, 4.6% of the request's 28.5M instructions.

## 1. Where the instructions went (counted on amd64 Linux, base 4baa1a09e)

Per request: kernel entries 16.7K, JS frames 8.8K, argument copies 16.4K (1.86 per
call), missing parameters 0.86K, zero-loop iterations 21.2K four-slot steps plus 10.9K single slots
(10.8 slots zeroed per call), sloppy-global `this` 20.

Per call on amd64, roughly: callee id and table entry 20, the record's word1 10, `this` 6 (through
two scratch words, read back at the metadata), frame header and argument setup 22, argument copy 11,
window zero 37, metadata 17, entry 8, template 6, return stub 25. Nothing in the table entry is used
once: frame size, parameter count, flags (four times), zero count and metadata offset are each read
where they are needed, and the zero covers the three metadata slots the kernel overwrites next.

## 2. What changed

Stage 1+2 (`jitcore, codegen: leaner JS call frames`):

- The record's word0 is the caller's `HdrCurrent` (frame | function), which the runtime already keeps
  current (native_driver.go: the call kernel and the return stubs switch it with the frame). The
  return stub pops the frame `HdrCurrent` names instead of recomputing it from the window. The Python
  call template already wrote its record this way.
- The window zero starts at the cursor the argument copy leaves, ends a run of four with three
  overlapping stores instead of a slot loop, and for a frame with exactly three metadata slots stops
  at the registers (`TabEntry.ZeroBytes`): every frame writer from a table entry (handCall,
  handCallJS, the getter call, the drain) stores the record, `this` and the function before the callee
  runs, with no collecting handoff in between. The second tier's inlined call (`hotCall`) does the same.
- `handCall` keeps `this` in X2 (amd64; arm64 already used registers).

Stage 3 (`codegen, jitcore: per-function call entries`), V8's split between the caller's generic
work and the callee's own frame setup:

- Every JS function the kernel can enter with its parameters alone in its frame (no arguments
  object, rest parameter, generator, async function, class constructor or new.target) is linked with a
  call entry after its stubs (`TemplateBuf.CallEntry`, both arches). Its geometry is immediates: the
  header's slot count, one load/store pair per parameter, one store per register to zero (a loop past
  sixteen), the metadata offset; then `HdrCurrent`, the window, the constant pool and a jump to the
  code's start, which keeps the entry's interrupt check.
- The native table entry grows from 32 to 64 bytes; `FnTabCallOff` (32) holds the entry's absolute
  address (`CompiledFn.CallEntryAddr`), 0 for none. A second-tier install refills the entry without a
  call entry, so its newest code is entered through the kernel's generic path.
- `handCall`, once the frame is pushed, jumps to the call entry. The entry copies all its parameters
  (those past the arguments from the new frame's own slots, inside the stack check) and writes
  undefined over the missing ones, so only callees without an entry keep the generic path (more than
  29 parameters, arguments objects, rest parameters). Before the missing-argument arm, 87.5% of Next's
  JS frames took the entry (7738 of 8838 per request); with it, 96% (8511 of 8839, the rest arguments
  objects and rest parameters).
- Contract (amd64): RAX the frame, RCX the call's operands, R8 the call's `this` slot displacement, R9 the table entry, X2
  `this`, HdrScratch3 the record's word1, HdrScratch0 the flat id. arm64: X8, X9, X3 (address), X6,
  X12/X13, X14, X5. Nothing past the stack check can hand off.

## 3. Instruction counts

| | amd64 | arm64 |
|---|---:|---:|
| base JS direct call (template + kernel + return) | ~150 | ~135 |
| stage 1+2 | ~-10 to -20 | ~-8 to -13 |
| stage 3, entry taken (2 params, 8 registers to zero) | kernel ~50 + entry ~30 + return 23 | similar |

Measured: a method call `o.m(i, s)` of a strict two-parameter function with three temporaries, in a
loop (1M against 11M iterations, the difference per iteration; every call through handCall and,
after, its entry): amd64 322 -> 264 instructions per iteration (-58 per call), arm64 329 -> 286 (-43).
Next.js SSR on the Mac differential (2000 against 10000 requests, 3 rounds, against 4baa1a09e):
stage 1+2 -0.056M instr/req (-0.23%), with stage 3 -0.230M (-0.95%), with the missing-argument arm
-0.245M (-1.0%). 96% of Next's JS frames take an entry.

## 4. What is left, in order of payoff

1. The record's word1 (10 instructions): the linker knows each site's resume offset and dst; a call
   template could pass `resumeOff | dst<<32` as an immediate (a second ops word), leaving the kernel
   only the realm bits.
2. A per-site monomorphic check in the baseline template (cached flat id -> call entry, the same
   realm) that skips the kernel's id/flags/realm work and jumps to the entry directly; only worth it
   once the entry's own cost is down, since the kernel's checks are ~25 instructions.
3. Zeroing only what the GC and a caught throw's continuation can observe before it is written
   (straight-line prefix analysis): `MarkFrame` scans the whole
   window, the frame header is 8 bytes so stale slots from older frames are not even slot-aligned, so
   nothing short of a proof may skip a slot.
4. handCallJS (Function.prototype.call/apply, bound targets) and the getter call through the same
   entries. The 80 call/apply/bound handoffs per request on Next are host targets (addListener 32,
   uncurryThis primordials 39, a bound host function 9), not JS ones: the JS-target arms already exist.
