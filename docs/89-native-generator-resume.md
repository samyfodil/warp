# 89. Generators resumed from machine code (design)

Status: design; nothing built. docs/68 increment 3 (native consumers) for JavaScript, and the
Python counterpart. It adds no frame shape: a generator's heap frame stays the baseline frame
docs/68 made it, and the resume reuses the async call's boundary (jitcore.AsyncCall*, handAsyncCall /
handAsyncEnd) with a second end kind.

## 1. Where the time goes

`generators` (.13, main b01ad4c4a): warp 24.3x V8, and machine code gains nothing over the bytecode
interpreter (23.8x). Sparkplug is 2.7x. Per item a generator costs a Go round trip:

| Handoff (extra.sh size) | Count | Path today |
| --- | --- | --- |
| GOCALL ITERNEXT tag=Generator | 2,201,584 | for-of's ITERNEXT kernel calls `%GeneratorPrototype%.next`, a host function: Go `stepFrame` → `genRun` → `genRunBaseline` → `driveNativeFrom` (a Go→asm entry per item) |
| YIELDSTARRESUME | 1,797,200 | no template: `yieldStarResume` in Go, which calls the inner `next` (another stepFrame) |
| YIELDSTAR | 1,597,400 | no template: the delegating park is the bytecode tier's |
| RETURN | 201,400 | OpReturn links no template in a generator (`returnThroughFinally`, `noteGenExit` in Go) |

What already holds (docs/68): the body runs baseline code in its heap frame in place; `yield` parks in
its template (GenPcOff, GenYieldOff, GenNativeOff, the operand in HdrScratch2, a ParkExit `ret`). So
the body is not the cost; entering and leaving it through Go is.

Python is further back: a generator's registers are moved onto a fresh frame at each resume and back
at each yield (`resumeIn`, `suspend`), `PYYIELD` has no template (a `yieldSignal` error through
`runFrom`), and `for` over a generator (`PYFORITER generator`) and `send` are Go.

## 2. Reference: V8 and JSC

Both compile the body with a resume switch at entry (V8's `SwitchOnGeneratorState`, JSC's
`op_switch_imm` on the generator's state) and spill the live registers into the generator object at
each yield (`SuspendGenerator` / `ResumeGenerator`). `next()` is a builtin that calls the body like a
function; the consumer's for-of calls that builtin from Sparkplug code with no runtime transition.

warp needs neither the switch nor the spill: the heap frame is the frame, and GenNativeOff already holds
the code offset a resume enters at (the "switch" is an indirect jump on it). What is missing is the
call: entering the body from the consumer's machine code and coming back to it.

## 3. JavaScript

### 3.1 The resume is an async call's twin

handAsyncCall already enters a suspendable body from machine code as a direct callee: a charge frame on
the call stack (the activation's budget, and the call's state in number slots), the body's record a
sentinel naming its generator with word1 the charge frame, the handler stack swapped when the body has a
try, HdrCurrent the heap frame; the body's exits go to whatever driver entered the caller, and its end
(`ret` of a park, or the return stub) goes to handAsyncEnd, which restores the caller and jumps to the
call site's resume address. Go finishes an end the kernel cannot (HostCallAsync → asyncCallOp), and
`asyncCharge` / `asyncBoundaryOf` / `nativeCatch` already treat such a frame as a boundary.

A generator resume is the same call with three differences: the heap frame exists (no allocation), the
entry offset is GenNativeOff (not the code's start), and the end delivers `{value, done}` to the
consumer instead of a promise. So:

- **The charge frame** keeps AsyncCall*'s slots (resume address, call site, caller, HSP/HStack, entry,
  code, result) and marks its kind in the call-site slot's top bit (`GenCallFlag`), with the
  generator's ref in the reaction slot (an async call's reaction names its generator; a generator
  resume names it directly). `vm.AsyncBoundary` and every Go reader of the boundary learn the flag; no
  new frame shape and no new record shape.
- **handGenResume** (jitcore, both arches), reached from:
  - ITERNEXT's kernel when the iterator is a Generator (TagGenerator internal cell) and the for-of
    table's cached next is the realm's `%GeneratorPrototype%.next` (the host function cell compared by
    ref, as the kernel already compares built-in iterators' next);
  - handCall when the callee is that same host function and `this` is a Generator (`g.next(v)`).

  Taken when: state GenStart (GenNativeOff set, the first resume) or GenSuspended with a plain yield
  park (GenYieldOff's genYieldStarBit clear); the function has code in the native table and the heap
  frame is as large as its code's frame (the docs/68 size test); the realm is the running one; the
  call stack has room; the generator, when old, is remembered (docs/95; its state word and frame are
  written). Then: charge
  frame, GenRunning, GenNativeOff 0, the handler stack swapped as drain_await swaps it, the resume value
  in R[GenYieldOff] (not on GenStart), the record sentinel|gen with word1 the charge frame, HdrCurrent,
  `jmp` to code+GenNativeOff. Anything else hands off to today's Go path, unchanged.
- **handGenEnd**, entered where handAsyncEnd is: from OpYield's template when the record's word1 is
  nonzero (today only `c&1`, an await, tests it; a yield tests it too), and from the generator's
  return. It writes GenSuspended or GenCompleted, puts the handler stack back, pops the charge frame,
  restores HdrCurrent and the caller's window, stores the value and done in the consumer's out slot
  (ITERNEXT: the for-of step's value and done registers, as the built-in iterator arms do; CALL: an
  iterator result object bumped from the allocation buffer, the shape `createIterResult` uses), and
  jumps to the resume address. The generator and the result object, when a collection made them old,
  are remembered (docs/95). A realm switch, a stack Go pinned, a full remembered-set buffer, an empty
  allocation buffer: the instruction's handoff with HostCallGen, and Go's `genCallOp` finishes the end,
  as asyncCallOp does.
- **vm.curGen.** Go code that serves an exit of a natively resumed body reads the running generator
  from the frame's record (`genOfFrame`, the record's low word, which docs/68's templates already use)
  where it reads `vm.curGen` today; stepFrame keeps setting curGen for the Go-entered path. The
  collector roots the generator through the charge frame's slot (a value slot), not `genRoots`.
- **Throws.** A throw the body does not catch crosses the boundary in `nativeCatch` as an async
  segment's does: Go completes the generator (genStepped's error arm), restores the caller's handlers
  and pops the charge frame, and the throw continues in the consumer, whose for-of close rules are
  unchanged (a throw from `next` does not close the iterator).

### 3.2 Return

OpReturn in a generator links a template when no finally covers it (the linker's `covered` set already
says so): the result to slot 0, `noteGenExit`'s record (GenPcOff = the instruction after the return,
the async return's b=1 operands, docs/68), and the return stub, whose sentinel record with a nonzero
word1 goes to handGenEnd. A covered return keeps its handoff.

### 3.3 yield*

`yield* inner` over a Generator whose next is the intrinsic is a resume of `inner` from the outer
body's code: YIELDSTARRESUME's template calls handGenResume on the inner generator (mode next only;
throw and return keep the Go path), and its end lands back in the outer body, which then runs
YIELDSTAR's park as a plain yield of the inner value: the outer frame parks with genYieldStarBit and
the resume value/mode slots as today, so a Go resume of a delegating park is unchanged. For the
benchmark's tree walk (depth ~10) each item is then one resume per level in machine code instead of a
Go round trip per level. CPython and V8 both pay per level too; a delegation shortcut (resuming the
innermost generator directly) is a later step.

### 3.4 Pieces and gates

1. GenCallFlag on the boundary, `genCallOp`, `genOfFrame`, the Go readers; no kernel yet (all ends
   still Go): the runtime suite must stay green with the plumbing alone.
2. handGenResume/handGenEnd for ITERNEXT, both arches; yield's template tests word1. Gate: ITERNEXT
   tag=Generator handoffs → ~0, checksums unchanged.
3. The generator return template (RETURN → ~0).
4. handCall's `next` arm (`g.next(v)`, runningTotal).
5. YIELDSTARRESUME / YIELDSTAR (§3.3).

Each: a test that counts native resumes (`genBaselineRuns` stays flat while items flow) and
ablates; gcstress at every yield; a throw out of a resumed body; `return()` and `throw()` after a
native resume (Go resumes a frame machine code parked and the reverse).

## 4. Python

Python generators move to the JavaScript model first, which removes the second frame model rather
than adding one:

- **Run the generator's frame in place.** Today `resumeIn` moves the registers from the generator's
  TagFrame onto a fresh frame and `suspend` moves them back. The heap frame becomes the activation's
  window, as docs/68 did for JavaScript (CPython's `_PyInterpreterFrame` also lives in the generator).
  `r.frames`' entry for the activation points at it; `markGen` already marks it.
- **PYYIELD gets a template**: GenPcOff, the operand in the scratch words, a ParkExit, as OpYield's.
- **PYFORITER over a generator and `send`** then reach the same handGenResume (the TagGenerator layout
  and the AsyncCall boundary are shared; the per-language parts are the entry checks: a Python function
  in the native table, no tracer, no frame object materialized for the generator).
- Python's handler stack is a Go slice per activation (`hs`); it moves to the generator's TagHandlers
  cell as JavaScript's does (`enterGenHandlers`), which the kernel swaps.

This is larger than the JavaScript part (the Go frame stack, frame objects, tracers, `yieldSignal`), so
it is its own increment after JavaScript's pieces 1-3, with the pycorpus gate on both arches.

### 4.1 Where Python's generator time goes (measured after JavaScript's pieces)

`py/generators.py 150` on .13 (perf, user time): Go 88.8%, machine code 4.7%. Inclusive, 76% is under
`callBuiltinRegs` → `items`/`next` → `resumeW`: builtins (`sum`, `max`) stepping a generator in Go;
50% is `runParked`, the tree walk's `yield from` chain (depth ~10); 15.6% is `getIter` of a `Tree`
(`__iter__` making a generator, `newGenBody` 9.2%). Handoffs at 100: PYYIELD dstdies 448K + PYYIELD
50K (every yield: no template), PYFORITER generator 200K, PYGETITER Tree 99K, builtin send 50K.

So a for loop's resume (PYFORITER) alone moves the inner pipeline loops only; the consumers that
dominate are Go builtins. The order that follows from it:

1. **PYYIELD parks in its template** for a frame Go entered (HdrPyDepth 0, no frame object, no
   tracer, the static handler stack at the yield empty): the value in the scratch words, GenPcOff,
   a ParkExit; `runNativeFrom` returns the yield and `exec` returns the `yieldSignal` without stepping
   the instruction. Alone it saves only exec's step of the yield (the benchmark's ~6500 items an
   iteration take ~0.4 µs each in warp, ~65 ns in CPython 3.12: 0.26 s vs 0.043 s at 100 on .13);
   it is the template piece 2's marked-frame arm extends.
2. **The native resume** (§4 bullets 1-3) as a call template's frame: PYFORITER's KGen arm and
   `send` push the generator's frame as `pyEnter` pushes a callee's (header, the n registers moved
   in from the TagFrame, the PyRec record with a generator mark and the TagGenerator cell in the
   record's free word at 28), enter at the instruction GenPcOff names through a code offset the
   native park writes (GenNativeOff, as JavaScript's), and PYYIELD's template, finding the mark,
   moves the registers back, parks and jumps to the consumer's continuation. GenStart stays a Go
   step: its first suspend adds the generator to `delFinList`.
   - Handlers need no swap: native code keeps no handler stack (`nativeFn.hmap` is static per pc,
     `handlersAt`), so a natively parked frame's TagHandlers is what the map says at the yield; the
     first cut parks natively only where that stack is empty.
   - The Go boundary is `materializeFrames`/`runChain`: a marked frame materializes with its
     function from the TagFrame's slot n and a `genLive` entry, and `runChain` ends it as
     `resumeIn` does (a yieldSignal suspends it and finishes the consumer's PYFORITER with the
     value; a return completes it and the loop exits; a raise completes it, StopIteration becoming
     RuntimeError).
3. **The builtins' loop** (`sum`, `max`, `min`, `list`, `tuple`, `"".join` over a generator) through
   the same resume from their jitcore kernels, which today decline a generator (`sum (declined)
   generator`).
4. **`yield from`** as JavaScript's YIELDSTARRESUME: the delegating frame resumes its delegate from
   its own code, which replaces most of `runParked` for chains machine code entered.

### 4.2 What is built (pieces 1-3, both arches)

- **The park** (`PyYieldTemplate`): a frame Go entered exits to Go's yield (`returned`, exec dispatches
  it, no handoff); a frame the resume pushed (its record's generator word, `mem.PyRecGenOff`, set),
  at a yield whose static handler stack is empty (`pyParks`) and with no `send` value register (c 0),
  moves its registers back to the TagFrame, writes GenPcOff, GenYieldOff, the next instruction's code
  offset (GenNativeOff, a patched exit word as JavaScript's), GenSuspended, the value counted once more
  in the out slot, and pops to the record's continuation. Go's own suspend of a native yield writes
  GenNativeOff too (`yieldSignal.native`), so a generator Go stepped once resumes natively after.
- **The resume** (`jitcore.HandPyGenResume`): a Suspended generator with a code offset, young or
  remembered, whose function has code, no frame object and an uncounted value in the yield's register,
  is pushed as `pyEnter` pushes a callee (the frame, the registers moved in, None in the yield's
  register, the record with the consumer's instruction and the generator) and entered at the offset;
  the depth limit and a full stack decline. `PyReturnTemplate(gen)` completes the generator on a None
  return (the out slot unbound tells the continuation); any other return is Go's.
- **PYFORITER's KGen arm** (`pyForIterGen`): the kernel's continuation takes the out slot into the
  loop register or exits to the target; a release reaching zero exits CALL-DONE (`finishCall`).
- **The builtins** step generators through **one Go entry** (`PyGoGenEntry`, `genIn` in
  `resumeStep`) rather than per-builtin kernels: every Go consumer (`sum`, `max`, `min`, `list`,
  `tuple`, `"".join`, `next`, unpacking) resumes a native park with a trampoline call instead of
  `resumeIn`'s frame push, register moves and `exec`. Kernels for the hottest builtins can still
  replace the trampoline later; the Go entry covers all of them now.
- **The Go boundary**: an exit inside a natively resumed frame materializes it (`materializeFrames`
  gives it a `genLive` entry) and `runChain` ends it as `resumeIn` does (`genStepEnded`: suspend on a
  yield, complete otherwise, StopIteration becoming RuntimeError), then finishes the consumer's
  PYFORITER (`finishGenStep`).

Not built yet: `yield from` (piece 4), `send` of a value, generator creation (PYGETITER of a class
whose `__iter__` is a generator, `newGenBody`).

## 5. Not here

Value-move widths (agent `values`), slow-path placement (`icache`), other handoffs (`jsho`, `pyho`).
Optimizing-tier generators (docs/63 on `native-gen`) compose: the boundary is the same.
