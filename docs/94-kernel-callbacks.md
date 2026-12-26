# 94. Kernels that call user callbacks from machine code

## Where it stands

A kernel that calls a user function (the typed array methods of `kbuild/defs/js_tacb.go`, and any
kernel that uses `kbuild.B.Callback`) works only when Go runs it (`B.InGo`). Each call ends the run
with `coreout.OutCall`: the state and its operands go to header words (`HdrCoreArgs`,
`HdrCoreCallX`, `HdrCoreCallY`), Go makes the call (`vm.coreCall`), and then runs the kernel again with
the answer, resuming at the saved state. When compiled code runs the same kernel, it declines.

`Array.prototype.map`, `filter`, `forEach`, `reduce`, `find`, `some`, `every`, `sort` with a
comparator, and `Array.from` with a map function have no kernel. They are Go host functions
(`builtins.go`, `hostArrayMap` and the others). From machine code, each call to one of them leaves
machine code (`GOCALL CALL host`), and the Go loop then calls back into machine code once per
element. Each element pays for a Go to machine code entry and exit, which is about 900 ns per call in
the Go API cost table. The other per-element work (the array store, the hole check) is cheap.

The machine code to machine code call path already exists. `handCallJS` (hand_*.s) enters a JS
function from a kernel's region, as Function.prototype.call and apply and Reflect.apply do. It is a
tail call, though: the callee returns to the caller of the builtin, not to the kernel. That is the
missing piece.

## Design: call and resume in machine code

1. **Outcome.** A kernel run from machine code may end with `OutCallJS` in place of declining. The
   callee, `this` and up to three arguments go into the kernel's own region past the stack pointer,
   not into the header words. The resume state (index, count, the result array) goes there too. A
   callback that itself calls `map` then nests without overwriting anything, and the garbage
   collector sees the held references because the JS stack is a root.
2. **Continuation frame.** The hand stub that ran the kernel (`handCoreCall`) treats `OutCallJS`
   like handCall's JS arm: it builds a callee frame and enters it through handCallJS's body. The
   return address is a resume stub, not the caller. This works like V8's builtin continuation
   frames. The resume stub stores the answer in the region and runs the kernel again with
   `B.Resume` set to the saved state. The kernel continues its loop and returns to the original
   caller when it is done.
3. **Unwinding.** A throw in the callback unwinds through the continuation frame as through any JS
   frame. The frame owns nothing outside its region, so there is nothing to release. Stack overflow
   and the interrupt check are the callee's, as for any call.
4. **Semantics.** The kernel follows the spec steps as the Go host functions do now: length read
   once, `HasProperty` for holes, species through the Array species protector (fannkuch's), and
   element reads that may hit a getter declining to Go. A callee that is not a plain JS function (a
   bound function, a proxy, a host function) also declines. Every decline happens before the
   kernel's first visible write, or else it resumes in Go from the same saved state. Go's resume
   path takes the region state as it takes the header state today.
5. **Order.** Start with forEach, map and filter, which comprehensions uses on every round. Then
   reduce, find and some/every, which need only the loop shape. Then Array.from(iterable or
   array-like, fn), and last sort with a comparator, where the merge sort's state is larger than
   three words, so it gets a scratch array in the region.

## Cost and check

The gain is the per-element Go round trip. Comprehensions runs about 10 callbacks per element over
1000 elements a round. The gate is `-jitstats` (the `GOCALL CALL host` lines for these methods go to
zero) and instructions per round on .13 against Sparkplug. The test for each method compares the
compiled run with the interpreter's (`runCensus`), including a callback that throws, one that
changes the array's length, and one that nests the same method.

## What is in Go today (measured, shift 3)

The direct calls `recv.map(cb)`, `filter`, `forEach`, `reduce`, `find`, `findIndex`, `some` and
`every` are not Go handoffs: the compiler lowers them at the call site into an indexed loop behind
`OpArrayMethodGuard` (compiler/arraymethod.go). The callbacks still called from Go on the
benchmarks are `Array.from(arrayLike, fn)` (comprehensions 22 calls a round, float 2 x n, chaos)
and `sort(cmp)` (comprehensions). On .13, warp node: Array.from of 1000 elements costs 2.52M
instructions (2,520 an element), against 323 for the same loop written in JavaScript; a sort of
1000 pairs makes 7,257 comparator calls for 8.7M instructions, about 1,200 a call. Together they are
12.3M of comprehensions' 17.3M instructions a round (Sparkplug: 8.7M a round). Most of a call's cost
is Go's entry into machine code (callIn, enterJS, the arg copy) and the collector work it causes.

## The continuation frame

A kernel asks for a call with `B.CallJS(state, aux, first, fn, this, args...)`, the same in both
kinds of run: it writes the call into the slots past the stack pointer (mem.OutSlot) laid out as the
window of the frame below, and ends with `coreout.OutCallJS`.

- A run from the Go entry: Go makes the call from those slots (vm.Call) and runs the kernel again
  with the answer, as after OutCall.
- A run from machine code: the decline lands in handNativeLand, which sends OutCallJS to
  handKernelCall. That writes a frame header at the stack pointer over the slots the kernel wrote,
  so they become the window of a frame of the continuation function (below), and enters the callee
  through handCallJS with the continuation frame as the caller.

The continuation function is a flat function the VM compiles once (a JavaScript function of ten
parameters, so its window has the slots below). Its native table entry's code address is
handKernelResume, and its `shared.Fn` is a two-instruction stub that jumps there, for the driver's
returns. Its frame is a real frame: the collector walks its slots as values, the unwinder pops it
through its record, and the error stack shows it as the builtin's frame.

| Window slot | Holds |
| --- | --- |
| 0 | the answer (the callee's out slot when a return goes through Go) |
| 1, 2 | state and aux, raw words with Number's kind |
| 3 | the first operand (map's result array): a value, a root while the callee runs |
| 4 | the builtin call's ops word (CX), raw |
| 5, 6, 7.. | the callee's this, the callee, up to three arguments |
| NumRegs | the record: the builtin's caller (HdrCurrent) and its site's resume offset |
| NumRegs+1, +2 | the builtin's this and its function object |

The record makes the continuation frame look like an activation the builtin's call site made: a
throw that unwinds through it reaches the caller at the call instruction, as for any callee.

handKernelResume (the callee's return, with the answer in the out slot) copies state, aux, first
and the answer to the header words a resumed run reads (HdrCoreResume, HdrCoreResumeAux,
HdrCoreCallY, HdrCoreCallX), pops the continuation frame, puts back the caller's window, constant
pool and HdrCurrent, writes `coreout.InResume` to HdrCoreOut, and runs the kernel again from the
call site's registers, returning to handKernelLand. `B.ResumeCall` reads the header words in a run
from Go and in a resumed one.

A resumed run that declines must not start the builtin again in Go, because its callbacks already
ran. handKernelLand's decline path sets HdrCorePending (the kernel and the stack pointer) and makes
the host call in place (handGoCall): `vm.core` then continues the kernel's loop in Go from the
header words, making the pending call first when the decline was an OutCallJS that machine code
could not make (a callee that is not a plain JavaScript function with code, a stack that cannot take
the frames).
