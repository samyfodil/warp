# 66. Native frames hold what must live in memory (design)

A native activation's frame is `mem.FrameHeaderSize + FrameSlots()*16` bytes, and `FrameSlots()` is
every visa register the lowering minted plus the metadata (`visa.Prog.FrameSlots`, `MetaSlots`).
Everything downstream addresses a frame slot by register number: both backends' `disp(r) = r*16+8`,
the exit maps (`visa.ExitTable` names registers, `vm.MarkFrame` reads `frame + hdr + r*16 + 8`), the
call and return stubs, the service and call drivers (`payloadAt`, `writeAt`, `setPayload`), the
generators' heap frames and the Python driver's `materialize`. `compile.regcompact` renumbers
temporaries with disjoint lifetimes to shrink the count, but it keeps constants, call regions,
entry-live and side-table registers on numbers of their own, and it keeps the metadata at least six
slots past the window (`compactMetaFloor`), because `frameNumRegs` tells a native frame from a
bytecode one by slot count and generator parks and handler continuations write the metadata at both
offsets.

The result: `function d(n){ if (n < 1) return 0; return d(n-1) + 1 }` takes 8 slots as bytecode (4
registers, 4 of metadata) and 28 as native code (25 visa registers: 9 constants, a 6-register call
region, temporaries, and 3 of metadata). `TestEmulatorRecursionDepthMatchesBytecode` runs `d(400)` in a 64 KB stack: bytecode fits,
native does not. Native recursion shallower than the bytecode tier's is a correctness bug (a program
that runs interpreted overflows once it tiers up), and the Next.js stack overflow had the same cause.

V8's optimized frames hold the fixed part, the spill slots the register allocator needed, and the
outgoing arguments of the call being made; constants are immediates and a value that never crosses a
call lives in a register. This design gives warp's native frames that shape in three stages, each
shippable alone. (Two reviews, 11-10: the first found the first draft's "arguments past the frame"
unsound — caller-relative addresses across the 8-byte header, the two-lane argument representation,
Python's callee push before it reads the arguments, heap generator frames; the second chose a contract
on register numbers over a layout consumed everywhere, and SP-relative outgoing arguments with a
strict protocol over operand descriptors.)

## 1. One metadata geometry

A native frame keeps its metadata at the bytecode frame's fixed offsets: the call record at the
window's end (`fn.NumRegs`), `this` at +1, the function object at +2, `new.target` at +3. The
lowering reserves those slots (`visa.Prog.MetaReserve`, at `BytecodeRegs`) and numbers its
temporaries past them (`TempBase`), so a native frame is the bytecode frame followed by its
temporaries. A JavaScript function reserves 4 (6 when it takes part in direct eval, whose frame
adds the two environments): as many as the bytecode frame allocates (`vm.frameSlots`: 2, 4 or 6) and
the native code writes (`MetaSlots`: 3 or 4). A Python function reserves the 3 its bytecode frame
keeps already; its second copy's registers (pyspec.go) follow the reserve.

- `Prog.MetaBase()` is where every reader and writer finds the metadata: both backends' loads and
  call/return stubs (`FnTabMetaOff`), `vm.ParkedFrame` and the record chain, `MarkFrame` and
  `FrameHolds`, the JS driver's record, `this`, function object and new.target writers, errorstack,
  OSR, the generator entry, and Python's record and recursion allowance. `FrameSlots()` is the
  registers, the reserve inside them. A prog built without a reserve (hand-made test progs, the
  kernels) keeps its metadata past its registers.
- What told the two geometries apart by slot count goes: `frameNumRegs` (the legacy `.caller` walk
  now reads the proto's offsets for either tier), the OSR refusal of equal frame sizes, the metadata
  copies in `SvcGenPark`, `fixLoweredMetadata` (which only writes an undefined new.target the prog
  did not keep) and the generator entry, and regcompact's six-slot floor (`compactMetaFloor`): a
  deopted frame's uniform walk over `[0, frameSlots(proto))` now covers the window and the reserve.
- `Function.prototype.arguments` still needs to know whether an activation is native (its window's
  `arguments` register is stale): it asks the parked-exit registry, which attributes every native
  frame for the collector already (a frame it attributes and that runs no deopted continuation, or
  any frame when it cannot attribute them all). No frame header bit.
- regcompact renumbers temporaries from `TempBase`; its verifier refuses a temporary moved into the
  reserve, and a test checks every lowered function of the real-program set for it. Only a service's
  operand left unused (0) names a metadata register, so must-def counts the metadata as written at
  entry (`visa.UninitReads`): the entry zero never clears the call record.
- A JavaScript function reserves `max(FuncProto.JSMetaSlots(), 3)`: the bytecode frame's own count
  (the predicates move to `bytecode.FuncProto`, shared by `vm.frameSlots` and the lowering) and the
  three the native code writes. A strict function's frame is as large as before; a sloppy one's is a
  slot larger (its bytecode frame has new.target's slot, which the native code never writes).

## 2. Homes: what the runtime sees keeps its slot, the rest is the backend's

A second review (11-10) weighed an explicit register→slot layout consumed everywhere against a
contract on register numbers, and chose the contract: the runtime reads frames in ~250 places that
assume slot = register and adjacency (a pair's kind at r+1, a result at dst and dst+1, a call region's
contiguous slots, the call record's raw dst that both return stubs turn into a byte offset), and none
of them needs to change if no runtime path ever names a register without a slot.

- **HOMED and HOMELESS.** After the exit maps and regcompact, the compile layer splits the temporaries:
  HOMED, numbered `[TempBase, Prog.HomeRegs)`, are those a runtime path or a side table names: exit map
  entries (refs, pairs, Python's frame variables, kinds and payloads), service operands and results
  (A, B and their kind lanes, Dst, Dst+1), call regions and results, jitcore operands and results,
  RetReg/RetKindReg, OSR entry registers and selectors, EntryFilled and ContinuationLive, publish
  slots and any slot the lowering addresses through the frame (generator park spills, canonical
  pairs). HOMED is closed over storage groups: both lanes of a pair, every member of a region, at the
  offsets regcompact keeps. Everything else is HOMELESS, numbered `[HomeRegs, NumRegs)`. The renaming
  is bijective, so constants keep their identities (the folds' one-writer rule).
- **Backend overflow.** A backend that touches a homeless register in memory (not promoted, spilled
  inside a block, by the handler-mode spill-all, the entry zero) gives it an overflow slot past
  `HomeRegs` on first touch; only that backend's code addresses it. The compiled code publishes the
  frame it needs, `HomeRegs` + overflow, and every frame size reads that one number: `Fill`, the Go
  pushes, `runNativeCallee`, OSR's push, the generator heap frame, Python's `fit` and call push, the
  census. A prog without a reserve (hand-made, the kernels) keeps every register homed.
- **Verification.** An always-on compile check: every runtime-named register is homed, groups stay
  adjacent and inside bounds, the renaming is a bijection; and the emulator, which keeps its own
  register file, checks at every exit that what the runtime will read is homed. A debug check in the
  drivers rejects a register at or past `HomeRegs`.

Order: (a) the contract, the verifier and the compiled frame size, with `HomeRegs = NumRegs` (no frame
changes); (b) the classification and renaming, so that folded constants and promoted temporaries
stop taking slots. `d`: 29 → 20 or so once its nine constants go, about 14 with the other private
temporaries.

## 3. Exits pass values at the stack pointer

After stage 2, `d` is 22 slots: 8 fixed, 9 homed, 5 overflow. The homed ones are what exits read and
write in the frame: a call's region (`this`, the function and the argument as six payload lanes) and
result pair, and the slow paths' service operand and result pairs. Naming the operands in a descriptor
keeps them homed; V8 instead writes outgoing values where the callee's frame will be. Here every exit,
service or call, passes its operands and its result as whole tagged values at the stack pointer
(`arena + HdrStackSP + FrameHeaderSize + 16*i`), and the caller frame keeps homes only for what lives
across the exit (a third review, 11-10, found it sound with these rules):

- **One indivisible publication.** Once the operands are computed (every nested exit done), the code
  checks the space, writes them, and exits or pushes; nothing collects, polls, deopts or pushes in
  between, which the lowering and the backend expansion both keep. A failed space check takes a path
  that never reads the unwritten area. The outgoing space counts toward the stack budget.
- **Ownership.** A Go exit snapshots the operands and roots them before anything that can collect or
  push (Python: before `switchPoint`, `deathPoint`, `autoGC`; JS: before the pressure collection), by
  carrying them in the parked-exit registry entry (`PushExit`'s values, which the collectors mark for
  native entries too). On completion the result is written at the saved SP and the code reloads it on
  resume with nothing in between; a throw never reloads through the old SP.
- **Calls** write the callee's window: the stub pushes the frame at exactly that SP and adopts the
  parameter slots instead of clearing them; a Go call exit reads its arguments from the snapshot; a
  parked caller's maps never name the outgoing area. **Returns** pass the result the same way: the
  return stub and the Go side (`boxNativeRet`, `deliverReturn`, `recoverThrow`'s completion) read it
  at the callee's frame, not from `RetReg`'s home.
- **Typed transport.** Binary value services carry values; payload services carry raw words (refs,
  numbers, control results) through adapters, never a made-up kind. jitcores and generators' heap
  frames keep their own conventions behind adapters.
- **Maps** stop naming a register only because it is an operand; values needed after the exit, by a
  handler continuation, or by Python's `materialize` stay mapped and homed. The emulator roots its
  operands explicitly instead of deriving them from the map.

The budget is 9 slots (400 frames of `8 + 16*S` bytes in 64 KB). Increments, each shippable, with
`d`'s frame on amd64 / arm64: binary value services at SP (23); call regions at SP (20 / 18); integer
constants rematerialized, so a sole `iconst` every read follows is rebuilt at each reload and read as
an immediate, never spilled (19 / 17); scratch past SP for the temporaries no exit outlives (about 11);
service results at SP (`RESOLVEGLOBAL`'s pair, 9); returns at SP (8).

**Scratch.** While a function's code runs its frame is the stack top, and only its own exits and what
they start write past SP. A homeless register that no exit outlives (live through the exit, so not an
exit's own result) and that is written before every read needs no frame slot: it lives at
`SP + 16*(S' + j)`. S' clears every byte the prog's exits write past SP (a service's slots `[8, 40)`, a
call region's lanes up to `16*L + 8`, a jitcore's 48-byte header and its arguments), and S' plus the
scratch must fit `mem.OutReserve`, or the encode runs without scratch. The frame size, the homes plus
the registers some exit outlives, is fixed before emission. Every exit asserts that no scratch register
is live across it, which fails the compile closed, and a test knob poisons the out area at every exit.
Not for progs with handlers, generator entry segments (they run on heap frames), or Python (its `fit`
adopts a larger frame).

## 4. What proves it

- `TestEmulatorRecursionDepthMatchesBytecode` as written, on amd64 and arm64, and a census test that
  every corpus function's native frame is at most its bytecode frame plus the homes its exits keep.
- Every stage passes the full suite, the Python corpus gate and the test262 corpus on both
  architectures, with the emulator cross-checking the prog and its layout.
- Performance: the gap map and the pyperformance shapes A/B on arm64 (Apple M4) and amd64 (Xeon) per stage.

## 5. Risks

- Stage 1 changes every reader of the metadata offset; a missed one reads a temporary as the call
  record. The record chain walk validates the function index, and the emulator runs the same prog,
  so a miss fails loudly in the tier tests.
- Stage 2's contract can miss a runtime reader: the verifier checks the inventory above, and the
  emulator checks every exit, so a miss fails in the tier tests before it reaches a frame.
- Stage 3's snapshot must happen before anything in a Go exit can collect or push; a debug check that
  the outgoing slots are unchanged until the snapshot is taken proves it in the tier tests.
