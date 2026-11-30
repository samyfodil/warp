# 76. The builtin builder: one source, both architectures, both languages

Status: built (2026-11-20). Array.isArray and Map.prototype.get are generated kernels; the rest of
docs/69's builtins are still hand-written.

## 1. Why

A native builtin (docs/69) is machine code its function cell names: a call from compiled code runs it
in place, and the Go builtin runs only when it declines. Until now each one was hand-written assembly,
once in hand_amd64.s and once in hand_arm64.s (about 13,800 lines each), so every builtin cost two ports
and coverage stopped at about fifteen. Python had none, although its builtins (isinstance, hasattr,
getattr, len, str methods) are the main reason Django's native runs end in handoffs (docs/75).

V8 has the answer: builtins written once in C++ against the CodeStubAssembler, which builds TurboFan's
graph, compiled into the binary for each target at build time. Warp does the same with its own tiers.

## 2. Shape

| piece | where | what |
|---|---|---|
| builder | internal/kbuild | `B`: the API a builtin is written against; `Def` and `Register` |
| definitions | internal/kbuild/defs | the builtins, js_*.go, py_*.go, shared_*.go |
| IR | internal/tier2 (kernel ops) | `Func.Kernel`, `RepWord`, `OpK*`, `BlockDecline`; `RunKernel` interprets |
| back end | internal/hot/kernels | register allocation, amd64 and arm64 encoders |
| generator | internal/hot/kernels/kgen | writes internal/jitcore/gen.go, gen_native.go, gen_{amd64,arm64}.s |
| binding | jitcore.GenBuiltins | JS: installNativeBuiltins; Python: the cells its Py bindings name |

Nothing compiles at run time. `go generate ./internal/jitcore` regenerates the checked-in output, and
`TestUpToDate` (kgen) fails when it is stale. Visa stays deleted (docs/71): the IR is the hot tier's own
SSA, extended with word-level ops, and the back end lives under internal/hot.

## 3. Writing a builtin

A builtin is a Go function of `*kbuild.B`:

```go
func arrayIsArray(b *kbuild.B) {
	no := func() { answerBool(b, b.Const(0)) }
	b.If(b.Zero(b.Argc()), no)
	a := b.Arg(0)
	b.If(b.NotC(isObjectKind(b, a.Kind)), no)
	cell := b.Load32(a.Payload, objCell)
	b.If(b.Zero(cell), no)
	tag := b.Load8(cell, 0)
	b.If(b.Eq(tag, b.Const(uint64(value.TagProxy))), b.Decline)
	b.If(b.Or2(b.Eq(tag, b.Const(uint64(value.TagElements))), b.Eq(tag, b.Const(uint64(value.TagArrayDict)))), func() {
		answerBool(b, b.Const(1))
	})
	no()
}
```

- Values are 64-bit words. Inputs: `Argc`, `Arg(i)` and `Recv` (operand pairs, kind and payload), `Fn`.
- Memory: `Load8/16/32/64` and `Store8/32/64` at an arena offset plus a displacement, the layout
  constants of internal/value and internal/mem. A ref is an arena offset, so a cell's field is
  `Load32(ref, mem.CellHeaderSize+off)`.
- Arithmetic: `Add Sub Mul And Or Xor Not`, shifts by constants, `Zext32` (the low 32 bits) and
  `Mul32` (a 32-bit product, zero-extended: one instruction for a 32-bit hash such as FNV), `I2F` (the
  float64 bits of a signed word) and `F2I` (the signed word float64 bits truncate to, defined below 2^63
  in magnitude; a NaN or a larger value gives what the architecture gives, so test the round trip
  `I2F(F2I(x)) == x` or the exponent before trusting it). Make a
  large constant once, outside the loop that uses it: a constant the architecture cannot take as an
  immediate lives in a register from where it is made.
- Conditions (`C`) are compares and their short-circuit combinations (`And2 Or2 NotC`); they only branch.
- Control: `If`, `IfElse`, `Loop` (with `Break`, `Continue`), labels for the rest, and `Var` for locals
  that change: the builder makes the SSA phis (Braun et al.'s construction, trivial phis folded).
- Every path ends in `Answer(kind, payload)` or `Decline()`.

The kernel is a leaf: no calls, no Go memory, no allocation. What it does not decide it declines, and the
Go builtin runs the call exactly as before, so throws, realms and stack traces stay the Go builtin's.

## 4. The ABI

The convention is the hand builtin kernels' (docs/69 §2-3), so a generated kernel is entered by every
path that enters a hand one (handCall's host arm, the bound and forwarding arms, baseline stubs):

| | amd64 | arm64 |
|---|---|---|
| arena, window | SI, DI | R1, R0 |
| operand region: pair 0 the receiver, 1 the function, 2+i argument i | DI+R8 | R3 |
| argument count, bits 32..47 of | CX | R9 |
| return address | R11 | R17 |
| answer | the pair at out slot 0 (arena + [arena+HdrStackSP] + FrameHeaderSize), then return | same |
| decline | jump HandoffLen (11) bytes before the return address | 4 bytes past it |
| may clobber | AX BX CX R8-R10 R12 R13, X0-X7 | R3-R15, F0-F7 |

A Python caller places the region one slot before the function, so pair 1 is the function and the
arguments follow it; a method's self is argument 0 and is counted (CPython's vectorcall shape). The
receiver pair is never read by a Python kernel. The answer is borrowed: the Python arm adds the
reference its result needs.

## 5. Registration

`kbuild.Register(Def{Name, JS, Py, Build})`. The generator sorts the Defs by name and numbers them after
the hand kernels (`jitcore.Gen<Name> = NumHand + i`); the kernel table (mem.HdrJitCore) holds both,
`genEntries` filling the generated part. A function cell's flags hold the kernel plus one in their top
12 bits (`value.FuncFlagNativeShift`), so the kernels a JS function can name stay under 4095 (a
compile-time check on `numJSKernels`). `installNativeBuiltins` binds the JS bindings
after the hand-written list, so a generated port takes over its builtin; the hand kernel stays in the
table, unused, until it is deleted.

## 6. The back end

- Blocks in reverse postorder, an if's true successor next where possible, so most branches fall through.
- Liveness by blocks; each value's live segments per block, in doubled positions (an instruction reads
  at 2p and writes at 2p+1, so a result may take the register of an operand it is the last use of; an
  edge's parallel move reads at 2*end and writes at 2*end+1). Two values conflict when a segment of
  one meets a segment of the other; values take the first register with no conflict, in order of their
  first point. Precise segments matter: hulls made MapGet need 14 registers, segments 9.
- A constant the architecture takes as an immediate (amd64: 32-bit signed; arm64: 12-bit, either sign,
  and a logical immediate for And, Or and Xor) takes no register; any other is made where the builder
  placed it and lives in a register.
- A phi and its arguments are hinted to one register, so most edge moves vanish.
- Compares fuse into their block's branch. Critical edges are split by the builder, so phi moves only
  sit in blocks of one successor, as parallel moves (cycles through the scratch register).
- Spilling: when the registers do not suffice, amd64 first takes DX and R11 too (kept in X6 and X7 from
  the entry, put back on every way out); then two registers become carriers and whole values move to
  spill slots (amd64 X0-X5, arm64 F0-F7), the values used most (a use in a loop counting eight times
  per level) keeping registers. A use reloads into a carrier, a definition stores from one.
- A conversion borrows the floating-point register of a spill slot no value holds; when every one holds
  a value it borrows slot 0's and keeps it in the scratch register around the conversion.
- Layout: a decline goes after the code that does not decline, a jump to an empty block goes where that
  block goes when the edge's phi moves are all none under the allocation, arm64 compares with zero are
  CBZ/CBNZ, and arm64 loads from one base at several displacements share the base's address
  computation.
- amd64 branches on the ZF an add, sub, and, or or xor just left for a zero test of its result, and
  `x & 0xffffffff` is a 32-bit move on both.
- Encoders are the kernels' own: internal/codegen's assemblers are built per GOARCH and bound to the JS
  frame model, while the generator must emit both architectures in one process. The kernel encoders are
  small (a few dozen instruction forms) and deterministic: the output depends on nothing of the
  generating machine (unlike the baseline stencils, docs/67).

## 7. Testing a builtin

1. On the interpreter, before or without the back end: `kbuild.Run(name, arena, region, argc)` answers
   or declines as the machine code would, and errors on a read past the arena.
2. In machine code: regenerate, then the language's kernel tests (JS: table_kernel_test.go and
   smallbuiltins_kernel_test.go compare compiled against bytecode runs and count declines through
   ZZBaselineStepHook; Python: ZZ_PYNATIVE=1). arm64 runs under qemu on the amd64 servers
   (`GOARCH=arm64 go test -c`) or on the Mac.
3. Prove it runs: break the Def on purpose, regenerate, watch the tests fail on both architectures.

## 8. Next

- Port the remaining hand builtins (docs/69's list), then delete their assembly.
- The Python arm and the Django set (isinstance, type, hasattr/getattr, len, str methods, dict.get).
- The Next set (JSON.stringify/parse fast paths, String.prototype.replace, Function.prototype.call/bind).
- A kernel calling a raw Go helper mid-way and resuming (V8's CallRuntime, docs/70 §4 increment 4), and
  arena allocation through the existing allocation kernels.
- Code quality: shorter displacement and immediate forms, tail merging of identical answers.
