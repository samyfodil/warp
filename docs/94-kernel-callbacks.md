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

## The continuation frame (built, shift 3)

A kernel asks for a call with `B.CallJS(state, aux, first, fn, this, args...)` (at most
`coreout.MaxCallJSArgs` arguments), the same in both kinds of run: it writes the call into the slots
past the stack pointer (mem.OutSlot) laid out as the window of a frame (`coreout.CallJS*`), and ends
with `coreout.OutCallJS`. A run that resumes reads its state with `B.ResumeCall`, the answer with
`B.CallAnswer` and first with `B.CallFirst`, in a run from Go and in one machine code made again.

- A run from the Go entry: `vm.core` copies the call off the slots and makes it (vm.Call), then
  runs the kernel again with the answer, as after OutCall. The first such call makes the
  continuation function (`installKernelCont`) and runs the kernel again before it reads the slots,
  because making the function runs script past the stack top.
- A run from machine code: the decline lands in handNativeLand, whose decline path
  (handNativeDecline) sends OutCallJS to handKernelCall once the continuation function exists
  (mem.HdrKernelCont). handKernelCall writes a frame header at the stack pointer over the slots, so
  they become the window of a frame of the continuation function, and enters the callee through
  handCallJS with that frame as the caller.

The continuation function is an empty JavaScript function of `coreout.CallJSSlots` parameters,
compiled once in the main realm and pinned. Its code is not its own: `jitcore.KernelContCode`, a
handoff to handKernelHandoff and, where the call returns, a jump to handKernelResume (amd64: the
handoff's HandoffLen bytes before the return; arm64: a `B` at the return and the handoff 4 bytes on).
Its frame is a real frame: the collector walks its slots, the unwinder pops it through its record
(it has no handlers), a trace shows it as the builtin's frame (kernelContTrace), and a callback's
legacy `arguments` and `caller` read through it.

| Window slot | Holds |
| --- | --- |
| 0 | raw, Number's kind: the builtin's function cell, the pending word (HdrCorePending) from bit 32 and the argument count from bit 48 |
| 1, 2 | state and aux, raw words with Number's kind |
| 3 | the first operand (Array.from's new array): a value, a root while the callee runs |
| 4 | the builtin call's operands word (handCall's CX), raw |
| 5, 6, 7.. | the callee's this, the callee, its arguments; the rest of the window zeroed |
| NumRegs | the record: the builtin's caller (HdrCurrent) and the call site's resume offset with dst |
| NumRegs+1, +2 | the builtin's this and its function object |

handKernelResume (the callee's return, the answer in the out slot past the frame) copies state,
aux, first and the answer to the header words a resumed run reads (HdrCoreResume,
HdrCoreResumeAux, HdrCoreCallY, HdrCoreCallX), writes `coreout.InResume` to HdrCoreOut, pops the
frame, puts back the caller's window, constant pool, HdrCurrent and the scratch words handCall's host
arm left (the function cell, the operands, the site's resume), and runs the kernel again, returning
to handKernelLand with HdrCorePending set to the builtin's native field. With the frame popped, the
answer and first are only in the header words, so while HdrCorePending is set the collector marks
them (markRootSet): a run that declines reaches Go through a host call, whose entry may collect
before Go takes the run.

A run made again that declines must not start the builtin again in Go: its callbacks already ran.
handKernelLand's answer clears HdrCorePending and HdrCoreOut; its decline (handKernelDecline) sends a
further OutCallJS to handKernelCall and makes any other the host call in place (handGoCall), where
`vm.core` takes the pending word and runs the kernel in Go with the header words the machine run
found, as the next run of its loop. A run made again must therefore be one that can be made again,
which every Callback path already is. handKernelCall clears the pending word while the callee runs
(a nested call of the same builtin from the callee is a fresh one) and keeps it in slot 0; a callee
handCallJS does not enter (a host or bound function, a generator, another realm, a full stack)
hands off to handKernelHandoff, which pops the frame, puts the pending word back and leaves the run
to Go the same way. So machine code makes no call it could not finish, and Go never reads a call
laid out in slots a frame may have taken.

## Measured (.13, warp node, instructions:u)

| | before | after |
| --- | --- | --- |
| Array.from({length: 1000}, fn), a call | 2.49M (2,490 an element) | 0.62M (620 an element) |
| float n=100000 | 1.905G, 27,704 handoffs | 1.344G, 461 handoffs |
| comprehensions 50 | 1.108G, 3,142 handoffs | 0.977G, 2,241 handoffs |
| chaos 100000 | 818M | 822M (noise; one Array.from) |

float's handoffs were the constructs its Array.from callback makes: a callback Go calls runs with a
host call pending, where a construct hands off.

## Next

- The rest of an element's 620 instructions is mostly the kernel run made again: its prologue's
  guards and the chain walk (fromIndexFree) run once an element. A run that resumes can skip the
  guards a fresh one made, and the chain walk can be one test of a protector.
- Typed array callbacks (js_tacb.go, CallTAEach and kin) move to CallJS: a predicate's ToBoolean and
  map's ToNumber in the kernel (a Callback where they run script), filter keeping kValue in its
  scratch array before the call; reduce needs MaxCallJSArgs 4.
- sort(cmp): a resumable merge sort kernel (TimSort's runs and merges as states), each comparison a
  CallJS; comprehensions' 197 sorts a round are 8.7M instructions in Go now.
