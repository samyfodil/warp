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
