# 75. Python on the baseline tier: the shared linker, templates and kernels (design)

Started 2026-11-18. The Python runtime (internal/py/runtime) shares the data layer with JavaScript
(mem, heap, value, bytecode, liveness, arenastr) but not the execution core: every Python instruction
runs in the Go dispatch loop of vm.go. This note puts Python functions on the same baseline tier JS
uses (docs/67, docs/71): the same Linker links LangPy artifacts, the same template switch and
jitcore tables hold the Python ops, and an op no template finishes hands off to the interpreter's
own code for it. There is no Python copy of the linker, the templates or the kernels (docs/56 §7,
"lowering is shared").

## What is shared, what Python adds

Shared as they are:

- The frame. A Python frame is an arena frame (PushFrameNoZero) whose window is its registers,
  16-byte {kind, payload} slots as JS's. Machine code addresses register r at window+16r.
- The constant pool. A unit's pool is a pinned TagConsts cell of 16-byte slots (codeUnit.consts);
  the code gets its body in the constants register, as JS's.
- The Linker and its link loop (internal/baseline/link.go): offsets, handoff patching, edges,
  back-edge and entry checks, the interrupt stub, kernel references and placement.
- The handoff template, the exit codes (load.HandoffPC/HandoffNext, yield, interrupt) and
  load.RunAt.
- Templates for the ops whose Python meaning is the JS one: NOP and JUMP.

Python adds:

- `Linker.LinkPy` (link_py.go) with Python's own per-op switch (`pyTemplate`). LangPy instructions
  never fall into the JS switch: OpMov, OpLoadConst, OpReturn, OpPushHandler mean something else in
  Python (a move counts references; a return pops a frame whose registers are released; handlers live
  in the interpreter's handler stack, not the arena's).
- The per-instruction deaths (`deaths[pc]`, rc.go tempDeaths: the temporaries the interpreter
  releases after pc, where CPython's value stack pops them). The linker hands off an instruction with
  deaths unless its template releases them itself.
- The driver: native islands in vm.go's exec loop (below).

## The driver: native islands in the interpreter loop

The interpreter loop stays the one driver of a Python activation. At the top of each instruction it
runs its prologue as now (the roots and pending lists dropped, the previous instruction's deaths,
the zero table's deaths, the frame's pc). Then, when the instruction has a template, it enters the
function's code at that instruction's offset; the code runs until it exits:

- a handoff names instruction h: the loop runs its prologue for h and steps h with its own switch
  case, exactly as interpreted code does, then continues (entering the code again at the next
  instruction that has a template);
- a yield (a back-edge check saw Go's preemption request) yields to Go and resumes the code;
- an interrupt raises ErrInterrupted, as the interpreter's back edge does.

So a handoff is the interpreter stepping one instruction with its existing code, and everything the
interpreter does around instructions stays where it is:

- Exceptions: a raising step returns its error from exec, runFrom unwinds to the handler stack (hs)
  as before, and continues at the handler, natively where the handler's first instruction has a
  template.
- Generators and coroutines: a yield is a step (the yieldSignal error); a resume is runFrom at the
  resume pc, which enters native code there. Nothing in the code parks.
- Tracebacks and line numbers: frames[top].pc is set by every step, and only steps raise.
- Tracing (sys.settrace, sys.monitoring): no native code while r.tracers != 0; a tracer installed in
  a step is seen at the next instruction's prologue.
- GC roots: the collector runs only in steps (Go), where every live value is in a frame register or a
  root it knows; the code keeps nothing in machine registers across an exit.

## Exact reference counts in machine code

vm.go's set is the discipline: a slot write counts one reference more to the new value and one fewer
to the old (recount: incRef then decRef), and an object whose count reaches zero is queued in the zero
table, which the next instruction's prologue drains (deathPoint: __del__, weakref callbacks, the
cycle collector's bookkeeping). A Python template mirrors it on the cell's prefix word (rcOne = 1<<16,
rcImmortal, rcDead, rcZero):

- an increment of a counted, live, mortal object adds rcOne; an immortal one is left alone;
- a decrement subtracts rcOne while the count stays at least one;
- anything else, an increment of a dead object (a revival), a decrement to zero (a death), is the
  interpreter's: the template exits to its handoff before it has changed anything, and the step does
  the whole instruction.

MOV and LOADCONST (template_pymove.go) and the item templates are written so. The zero table,
revival and every death stay in Go, where vm.go has them, and the count of every object is the
interpreter's at every instruction boundary: sys.getrefcount and the oracle tests
(rc_oracle_test.go) read the same numbers with the tier on or off.

## Back edges

The interpreter's backward JUMP checks the interrupt, the GIL's switch request (switchPoint) and a
due collection (gcDue, autoGC). The baseline back-edge check, which the linker puts before every
backward branch of a Python function as of a JS one, reads the interrupt word and Go's preemption
request. The other two need no word of their own:

- A collection: the driver enters machine code only when none is due, and nothing in the code makes
  one due (templates allocate nothing; births, heap pressure and the stress flag change only in Go).
  So every back edge the code takes is one where the interpreter would not collect.
- A switch request (a thread waiting for the GIL, a signal): the waiter sets gil.drop; Go preempts a
  goroutine that runs on (sysmon), the check yields, and the driver, seeing gil.drop, hands the back
  edge to the interpreter, whose JUMP switches. The switch comes up to a preemption interval later
  than at the interpreter's next back edge: a timing, not an order the program can see.

## The mode switch

The tier is on by default: a function links once its runs and loop back edges reach
nativeThreshold (64), a loop's mid-run at its back edge. `Options.NoNative` (warp py -X native=0)
keeps a runtime on the interpreter; tests run a whole package that way with ZZ_PYNATIVE=0
(noNativeTier, SetNoNativeForTest), and ZZ_PYNATIVE=1 links every function at its first run, for
coverage. It turned on once the Python Go tests and the Lib/test gate matched the interpreter on
both architectures.

A function of more than maxNativeInstrs (65,536) instructions is never linked, eagerly or hot: at
about 1.2 KiB of code an instruction, the 400,000-instruction function test_sys_settrace generates
mapped 480 MB of code and buffered as much again.

## Calls in machine code

A call of a linked Python function from Python code stays in machine code. The
pieces (internal/py/runtime/native_call.go, tier.go; mem.PyRec*, mem.HdrPyDepth):

- The Python function table: a linked function's entry (publishNative, the shared vm.Native table
  and its 32-byte geometry) holds its code's pc 0 address, frame size, call record offset, parameter
  count, constant pool, flags and the globals its code was linked for. A call template enters only
  a callee whose entry allows it (not FnTabFlagNoDirect: no generator or coroutine, a simple
  signature), given exactly its parameter count, whose function cell names the
  dicts the code reads (FnTabFlagPyDicts, nativeIn's rule), within the stack and HdrPyDepth's limit.
- The call template pushes the callee's frame as pushFrame lays it out plus a two-slot call record
  (the caller's HdrCurrent word, the continuation, the call instruction, the caller's pool), moves
  the arguments (callFuncFrom's discipline), sets HdrCurrent and HdrPyDepth and enters the callee.
  The return template of a pushed frame releases its registers (anything to zero hands off first),
  moves the result to the out slot, pops and jumps to the continuation, which finishes the call or
  leaves its tail to Go (a CALL-DONE exit, finishCall).
- Go keeps no record of a pushed frame until an exit of one needs it: runNative, the driver, reads
  HdrCurrent and HdrPyDepth at every exit; a handoff, yield to the GIL or interrupt in a pushed frame
  gives every pushed frame an activeFrame (materializeFrames), and runs them in Go from then on
  (runChain: the top one from the handed-off instruction, each caller from after its call or raising
  its callee's error at it, adding its traceback entry). Tracebacks, sys._getframe, the collector and
  the recursion check see a normal stack, since Go runs nothing before that.
- The driver does no instruction's work itself: finishing a quickCall-answered call (len,
  isinstance) in the driver and resuming the code measured 1.5% more instructions per Django
  request than handing it to the interpreter (2026-11-20); such calls want a template.
- HdrPyDepth's limit is what the recursion limit leaves (none under gcstress). HdrCurrent and
  HdrPyDepth are rewritten before every entry, so threads, which switch only in Go, need no copy.

`-X jitstats` prints the driver's exits and why calls were left to Go (Options.CallStats). On Django
html (2026-11-20) most of a request's calls left to Go are builtins' (~980, ~200 of them quick) and
classes' (~240); Python callees with defaults, *args or keywords are ~50.

## Next

1. Calls of builtins and classes in machine code: the exits a Django request still takes at calls.
2. More op templates and kernels (pyops, pyattr): class attributes that bind (functions,
   descriptors) read through GETATTR, calls of builtins. The attribute templates
   (template_pyattr.go) take the hits attrFast, storeFast and methodFast take, shaped or not, a
   builtin type's method (PyICTypeMethod), a class constant (an uncounted class attribute) read
   through an instance, and a module's own attribute (PyICModule; a method load of one gives no
   self). Global loads (PyGlobalTemplate) take the PyICGlobal and PyICBuiltin hits globalFast
   takes: a function is linked for the globals and builtins dicts of the frame that made it hot,
   which the template has as immediates, and the driver enters its code only from frames with
   those dicts and no locals mapping (nativeIn); the watched-dict epoch is read from an arena word
   that mirrors it (epochWord, bumpDictEpoch).
3. Islands that pay: an island of one cheap instruction costs a RunAt round trip, so the driver
   enters the code only where an island reaches a back edge or minIsland templates
   (newNativeFn); the instructions between islands take the interpreter's quick path (quickOps)
   as in a function without code. In a Django request most islands end at a call: about 1,700
   Python calls a request each cost some 2,000 instructions more than CPython's, in Go, so the
   tier pays on Django only once calls stay in machine code (1).
   An island's length follows an unconditional forward jump to its target (a try body's jump
   past its handler). A handoff quickStep finishes goes on in machine code at the next
   instruction, at the activation too when that instruction starts an island (the driver, not
   exec, steps it). An exit whose instruction has the entry's handler stack (HandlerMap.Same)
   leaves exec's handler stack as it is.
4. Measured 2026-11-22 (Django html, .10): exec's own instructions are 9.6% of a request and the
   round trip into the code (runNative, runAt, NoteGoroutine) about 4%, some 190 instructions an
   entry; the rest of what runs under exec is the ops' Go (calls, allocation, attribute and dict
   lookups). Every hot activation runs with code: the interpreted ones are cold (~26 a request,
   `-X jitstats` "interpreted:"), no link is refused. Entering at every templated instruction
   (minIsland 1) costs 1.4% more instructions, 2 1.0%, 3 0.1%: per instruction, the round trip is
   worth more than the interpreter's step until it gets several times cheaper.
