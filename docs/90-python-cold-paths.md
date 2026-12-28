# 90. Python templates: slow paths out of line

Status: in progress (12-26). Lever 2 of the perf program: the hot machine code must fit the
instruction cache.

## The problem

Python on warp misses the L1 i-cache 54 times per 1,000 instructions on Zen 4 (18-91 by benchmark),
CPython 2.0; 45% of pipeline slots are frontend-bound, CPython's 25%. On richards warp runs 0.63x
CPython's instructions at IPC 2.47 against 3.77. The misses are spread thinly over ~470 KB of
machine code: no single hot spot, too many bytes touched per bytecode instruction.

A Python template carried every path inline, in emission order. Measured per template (amd64, no
deaths; "hot" is the code before the template's cold part, the most a fast path can touch):

| template | bytes | what made it large |
| --- | --- | --- |
| ADD | 959 | the str/list/tuple concat kernel call (680 bytes) between the int check and the int add |
| JUMPIF | 635 | str, list, tuple, always-true kinds, the PyTruth kernel and float, before the bool test's target |
| GETATTR | 3632 | eight cache-entry kinds, each guarded inline; the shaped-instance path jumped over the rest |
| LOADMETHOD | 1694 | the same for methods: class, mega, type method, module, own value |
| SETATTR | 1651 | the plain instance store and the append (with its kernel) between the shaped store and its write |
| CALL | 3143 | function, class, host and builtin callees in turn; the continuation after all of them |

A death added ~1 KB to any template that owes: the deaths let go of one by one, with a PyDrop kernel
call per death, sat inline behind a jump. Every kernel call carried its 11-byte decline handoff in
the hot path.

The linker already moved JavaScript templates' cold parts into islands (cold code gathered every
4 KiB, out of the fall-through path), but not Python's, and a cold part could only be entered at its
start and never jump back.

## The fix

As V8's deferred code and JSC's slow-path generators:

- **Two-way cold parts.** The jumps between a template's cold part and the rest may go either way and
  land anywhere. `TemplateBuf.Cold` finds them among the branches the template patched (each arch's
  assembler records them), and the linker retargets each to the island or back (amd64 rel32; arm64
  `BranchTarget`/`PatchBranch`: B, B.cond, CBZ, TBZ, ADR). A branch out of reach links the function
  whole, as before.
- **outOfLine.** A template leaves a block for its cold part; it is emitted after the hot code ends,
  with the deaths state it was written for. Its misses go to the template's one handoff, its result
  back to a label in the hot code.
- **CALL-DONE is explicit.** A Python call's exits after its continuation were its CALL-DONE by
  position; the cold part moves exits past the continuation, so `Template.Done` names them.
- **Calls and host calls split too.** Python keeps a call's pc in its record, so a template that
  resumes a call or calls the host may split; its call-site word and host continuation follow the
  continuation into the island.
- **Per template.** The common case stays inline, ordered so the fast path falls straight through:
  the int path of arithmetic, bool and int truth, the shaped instance's attribute, the shaped
  class's function, the store to an existing shaped entry, a Python function's call with its
  continuation right after the frame push. Everything else is cold: the kernel declines (a jump in
  the decline slot), owed exits, deaths one by one, the concat kernels, other kinds' truth, other
  cache-entry kinds, appends, class/host/builtin callees.

Hot bytes after (amd64): ADD 265, JUMPIF 82, GETATTR 667, LOADMETHOD 576, SETATTR 698, CALL 831,
RETURN of 8 registers 637 (was 1110, all inline), EQ 241 (524), GETITEM 963 (1341), CONTAINS 915
(1288). RETURN keeps only the unrolled releases inline; a last reference, the loop that goes on past
it and the clear-and-hand-off go cold. EQ/NE keep ints and floats; strs and identity go cold. The
dict kernels' runs (a non-str key, a str key not yet hashed) and a dict subclass's base go cold.
arm64 CALL: the builtin call and a class's construct are cold blocks; their ADRs point back to the
continuation (an ADR's offset may be negative).

## Limits and next steps

- The hot paths are still hundreds of bytes: a frame push, reference counts and guards inline. Past
  layout, the next lever is sharing: the call's frame push, the attribute guards and the counted
  write behind shared stubs or kernels, as Sparkplug calls builtins and CPython runs one interpreter.
- Not split yet: SETITEM, UNPACK, BUILD*, GETITER.

## Shared kernels for repeated sequences

Layout moves the slow paths out, but the fast paths still repeat the same reference-count code at
every site. As Sparkplug calls shared builtins and CPython keeps one copy of each op, the sequences
every site repeats are now one hand kernel each (jitcore/hand_<arch>.s), entered from the site:

- **HandPyCountedSwap**: a counted store's counts, the old value's check (it must stay alive), the new
  value's incref (a dead one declines) and the old value's decref. Used by the slot write, FOR_ITER's
  write, SETITEM's element store, SETATTR's entry store and the store to a cell, whenever the old
  value's check asks for two references (no counted deaths, or a template that owes). A site is the
  call (5 bytes, or a table call when code is placed out of reach) and a `jnz` to its slow path, where
  it carried about 150 bytes.
- **HandPyIncRef**: the incref of the value in R12/R13 (arm64 X13/X15), using no register on amd64,
  so every amd64 site with those registers uses it; arm64 uses it where X16/X17 are free.

Convention. amd64 uses `call rel32` and `ret`: the return-stack buffer predicts every return, where the
kernels' `jmp r11` return, shared by every site, is one indirect branch with many targets. The answer
is the zero flag (set: done; clear: nothing changed, take the slow path), so a site needs no result
register. arm64 keeps X30 for Go's unwinder, so it enters as the other kernels do (ADR X17, B) and
returns by `BR X17`.

Unrolled loops become loops: RETURN lets go of up to 3 registers in straight code (was 16, about 65
bytes each) and runs its release loop past that.
