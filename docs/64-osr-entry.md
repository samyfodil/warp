# 64. On-stack replacement into the normal code (design)

A function that runs a hot loop while the bytecode tier executes it (top-level module code, a
function called once) moves onto native code mid-loop: on-stack replacement. Today that is a
**combined prog** (internal/compile/osr.go): the function lowered again with an entry block per loop
header, compiled to machine code again, and kept beside the normal prog. One re-lowering and one
re-compilation of the whole function per set of headers, and a second copy of both in memory. Since
eed2b7c2 a `.warp` stores none of them, so they are run-time only, which moved the cost but did not
remove it.

This note makes OSR an entry into the function's **normal** code: no second lowering, no second prog,
no second machine code. It is how JavaScriptCore's DFG enters optimized code at a loop head: the
compiled code records what it expects at each loop head; at OSR time the runtime checks the
interpreter frame against that, fills the registers, and jumps in.

## 1. What the combined prog already guarantees

The combined prog was built so that its loop is the normal prog's loop (TestOSRLoopCodeMatchesNormal):

- An OSR block adopts the header's final entry types (the typing fixpoint); the OSR edge takes no part
  in the merge. So the types, the int spine's ranges and every decision after the header are the normal
  prog's.
- Its loads are self-loads (`visa.LoadValOSR`): the VM writes each live bytecode register's native
  representation into its slot (`visa.OSRReg.Repr`), after checking the value fits (a spine integer in
  its proven range), and the block only moves a promoted register into its home.
- `osrValidate` fails closed on the final prog: every register read before written on the OSR path must
  be one the block loads, the selector, or a temporary whose frame-push zero is right on a first arrival
  at the header (hoist's vF/vG flags, memo flags). A value defined before the loop (a hoisted invariant)
  refuses the header. `osrRefuseCarried` refuses a cold-zero temporary carried across iterations.

So everything an entry needs is a property of the normal prog at the header. The second lowering only
produces the entry block, and the entry block is mechanical.

## 2. Design

1. **The contract, recorded by the normal lowering.** For each loop header the static gate admits
   (`OSRHeaderStatus` empty), the normal lowering records what an OSR block would load: each bytecode
   register live at the header, the visa register (and kind register) holding it there, and its
   representation and check (`visa.OSRReg`). The mapping is taken before register compaction and carried
   through it (compaction returns its renaming), so it names the final prog's registers.
2. **Validation on the final normal prog.** The same rule as `osrValidate`, from a virtual entry at the
   header: with the contract's registers defined and every other slot zero, every register read before
   written must be a contract register or zero-sound; `osrRefuseCarried`'s rule likewise. A refused
   header keeps its reason (the reasons the VM reports today). The admitted headers are the prog's
   `OSREntries`, now without an OSR block or a selector.
3. **Machine code.** Compiling the normal prog, the backend emits an entry stub per admitted header:
   load each promoted live-in register from its window slot into its home and jump to the header
   block. The backends have these stubs already (`osrEntries`, for the code a PGO relowering replaces);
   they become part of every compilation of a prog with admitted headers. A stub is a few instructions;
   the function's code is otherwise the code a normal call runs.
4. **The VM.** At a hot back edge the bytecode tier asks for the function's native code (compiled in
   the background as today if it is not yet), and with it the header's entry: it pushes a zeroed frame,
   writes each contract register converted and checked as `OSREntries` says (the conversion the VM does
   today), and enters at the stub. A failed check refuses the entry; the loop stays on the bytecode tier.
5. **Hoisted invariants**, refused in step 2 as today, are the second increment: the stub recomputes a
   value hoisted before the loop from the contract registers, when its definition reads only those.
6. The combined prog, `osrSpec`, `ProgOSR`, its cache and the jit's OSR job are deleted once the corpus
   shows the same entries admitted (the jit leg's OSR stress, `ZZ_OSR_STRESS=1`).

## 3. Increments

1. Contract recording, compaction's renaming, validation on the normal prog; the emulator enters a prog
   at a header (its register file from the frame, as `OSRSel` does today). Measured: headers admitted
   against the combined prog's on the corpus.
2. Entry stubs on every compilation, both backends; the VM enters the normal code. The combined prog is
   no longer asked for.
3. Delete the combined prog.
4. Hoisted invariants recomputed by the stub.

## 4. What it costs and saves

- OSR costs a table lookup, the conversion the VM does today, and a jump: no lowering, no compilation,
  no memory beyond the contract and a stub per admitted header.
- A normal call pays nothing: the stubs are out of line, and the normal prog's CFG has no entry edge into
  the loop (the combined prog's edge is what made its loop code larger).
- TestOSRLoopCodeMatchesNormal holds by construction: there is one loop code.
