# 56 — warp: one engine, two languages (JavaScript and Python)

Status: **increments 1-4, the Python collector and the CLI half of 6 are merged** (base `master`
34181a14). lepy's seven programs match CPython on the interpreter, auto tier-up, stress and a `.wpy`
round trip, on amd64 and arm64. Gates: test262 0 native divergences (a1 and M4), `TestZZCodeFP`
byte-identical on amd64; the 16-bit dispatch measured -0.07% (Atom) and +0.32% (M4) on the bytecode
tier, n=20. Running Python on arm64 found arm64's `OpIAdd`/`OpISub` computing 32 bits where the
emulator and amd64 compute 64 (c897a134): fixing it moved the native M4 gap map -0.32% median, with
counted_reads8 -76%, apply_hostbuiltin -59% and lit_ret_xy -52%.

## 1. Decisions

1. **One engine, two object models.** Shared: the bytecode format and opcode table, the `.warp`
   container, the COMPILE layer's language-neutral parts, visa and its passes, LOAD and the backends,
   the emulator, the `mem` arena and sweep, limits, interrupts and the loop yield, the native code
   cache. Per language: the front end, the object model (values, objects, numbers, strings,
   exceptions), the interpreter's op handlers, the language's lowering and bytecode-level
   optimizations, the builtins and the standard library.
2. **Core bytecode plus two forks.** An op whose meaning does not depend on the value model is
   **core**; an op that does is forked into a **js** op and a **py** op. Core ops have one lowering;
   each language lowers its own ops. Visa-level optimizations are core; bytecode-level ones belong to
   the language whose ops they rewrite.
3. **One opcode table, one numbering.** Every op, core, js or py, is a row of one table in
   `internal/bytecode`, tagged with its language. A number never means two things, so a decoder,
   disassembler or verifier never needs to know the language to read an op.
4. **16-bit opcodes.** JS uses 218 of the 256 values a byte can hold, so Python does not fit. The
   instruction stays 8 bytes; section 3 has the layout.
5. **One file format, language marked.** `.warp` files carry the language in the header (the
   authority) and by convention in the extension: `.wjs` and `.wpy`.
6. **No calls between languages yet.** Section 9 keeps the door open.
7. **C extensions through goffi, never cgo.** Opt-in, outside the sandbox (section 10).
8. **The Python gate is a conformance corpus** run native against bytecode, the way test262 gates JS.

## 2. What is shared, what is per language

| Piece | Package today | After |
| --- | --- | --- |
| Opcode table, encoding, `Artifact` | `internal/bytecode` | shared; rows tagged core/js/py; `Artifact.Lang` |
| `.warp` container | `internal/warpfile` | shared; version 5 adds the language field |
| JS front end | `internal/parser`, `internal/ast`, `internal/compiler` | js |
| Python front end | lepy `compiler` (gpython's parser) | `internal/py/parser`, `internal/py/compiler` (section 7) |
| COMPILE (bytecode to visa) | `internal/compile` | `internal/compile/core` (shared), `internal/compile` (js), `internal/compile/pylower` (py) |
| visa, visa passes, regalloc, LOAD, backends, emulator | `internal/visa`, `internal/codegen/...`, `internal/load`, `internal/emulator` | shared, unchanged |
| Arena, sweep, header, interrupts | `mem` | shared; already JS-agnostic (the runtime marks, `mem` sweeps) |
| Interpreter, object model, builtins, tier driver | `internal/vm` | js; Python: `internal/py/runtime`, with its layout constants in `internal/py/model` |
| Embedding facade | `engine` | js today; a Python facade later |

The interpreter loop is per language on purpose. Core ops are few and trivial to execute (section 4),
and a loop shared across two object models would put a language test on every dispatch. What core
shares is the numbering, the encoding, the control-flow meaning (which ops branch, which end a
block), the verifier and the lowering.

The JS tier driver in `internal/vm` (tier-up, deopt, OSR, service exits) stays where it is. Pieces of
it move to a shared package only when the Python runtime needs the same thing: extracting before a
second user exists guesses at the interface.

## 3. Encoding: the 16-bit opcode word

Today an instruction is 8 bytes: byte 0 the opcode, byte 1 the high 8 bits of a branch target,
bytes 2-7 operands A, B, C (16 bits each). A branch target is an instruction index of up to 24 bits
(`MaxTarget` = 16,777,215) carried in operand A plus byte 1. Byte 1 is not free.

The new layout keeps 8 bytes and makes bytes 0-1 one little-endian 16-bit word:

    bits 0-9    opcode (1,024 numbers)
    bits 10-15  branch-target high bits (6)
    bytes 2-7   operands A, B, C, unchanged

A target is then 22 bits: `MaxTarget` becomes 4,194,303 instructions (32 MB of bytecode in one
function). The compiler already refuses a function past `MaxTarget` with an error, so the lower
ceiling stays a defined failure, not a miscompile.

Alternatives considered:

- **A full 16-bit opcode, targets elsewhere.** The fused compare-and-branch ops (`OpJumpIfNotLt` and
  family) use A for the target and B and C for the operands, so there is no room for 24 target bits.
  Moving the target would make `TargetAt` depend on the op, or split the fused ops.
- **Ten-byte or sixteen-byte instructions.** Wider code, worse cache behaviour on the interpreter,
  and every `InstrSize` arithmetic site changes.
- **An escape byte** (byte 0 = 0xFF means "read the opcode from byte 1"). Keeps the 1-byte fast
  path, but adds a branch to every dispatch and still collides with the target high byte on branches.

Decoding becomes one 16-bit load and a mask (`Op(w16 & 0x3FF)`) instead of a byte load. The cost is
measured in increment 1 on the bytecode tier (section 11), because the gap map runs native code and
would not see it.

**Numbering.** Core and js ops keep their current numbers (0-222), so no emitted visa changes and
every comment or test that names a number stays right. Python ops start at 0x100. 0x200-0x3FF are
free. `UnassignedOp` (today 255, permanently unused) moves to 0x3FF.

`.warp` encodes code as raw instruction bytes, so the format version moves from 4 to 5. The build
fingerprint already refuses a file from another build, so no old file was ever loadable across this
change anyway.

## 4. The opcode table

`ops` (`map[Op]opInfo{name, form}`) stays the one table. Each op's language, `Op.Lang()`, comes from
the same file: an op at `PyBase` (0x100) or above is py, an op in the `coreOps` set beside the table
is core, every other op is js. The build fingerprint hashes the language of every op, so moving an
op between core and js is a format change like renumbering it.

**Flags** the shared code reads instead of hard-coded op lists come with their first shared consumer
(increment 2): `Branch` (A is a target, read with `TargetAt`), `Terminator` (no fall-through),
`Handler`.

The verifier (`bytecode.Verify`) checks that every op of every function is defined and is core or
the artifact's own language, and checks its operands against the operand table
([08-safety-model.md](08-safety-model.md)). `warpfile.DecodeCode` runs it, so a `.wpy` cannot smuggle a js op into the
Python runtime or the reverse.

### Census: what is core

Core is small on purpose. Almost every op today touches the JS value model (truthiness,
`ToNumber`, `undefined`, property lookup, the JS call convention) and is therefore js:

| Op | Why it is language-neutral |
| --- | --- |
| `OpNop` (0) | nothing |
| `OpLoadConst` (1) | copies a pool value; the pool holds each language's own kinds |
| `OpMov` (3) | register copy |
| `OpJump` (24) | unconditional branch |
| `OpReturn` (27) | returns a register |
| `OpThrow` (29) | unwinds with a value; what may be thrown is checked by the language before it |
| `OpPushHandler`, `OpPopHandler` (49, 50) | install and remove a handler; matching an exception is code after the catch |
| `OpBoxLocal`, `OpGetBox`, `OpSetBox` (95-97) | a one-slot arena cell: a JS closure box and a Python cell are the same thing |
| `OpGetUpval`, `OpSetUpval` (99, 100) | read and write a captured cell |

The other 205 ops are js. Notable forks Python needs from the start: conditional jumps (truthiness
differs), arithmetic and comparison (number towers differ: Python ints are unbounded, `/` is true
division, `//` and `%` floor), calls (keyword arguments, no `this`), function creation (defaults,
closure cells, no `prototype`), globals (module dict, `NameError`).

### Python ops, first set

The lepy spike's 14 ops map to (all at 0x100 and up):

| lepy op | warp |
| --- | --- |
| `Const`, `Move` | core `OpLoadConst`, `OpMov` |
| `Jump`, `Return` | core `OpJump`, `OpReturn` |
| `Bin` (+ - * / // %) | `OpPyAdd`, `OpPySub`, `OpPyMul`, `OpPyTrueDiv`, `OpPyFloorDiv`, `OpPyMod` |
| `Cmp` (< <= > >= == !=) | `OpPyLt` ... `OpPyNe`; fused `OpPyJumpIfNot{Lt,Le,Gt,Ge}` when lowering wants them |
| `Neg`, `Not` | `OpPyNeg`, `OpPyNot` |
| `JumpIfFalse`, `JumpIfTrue` | `OpPyJumpIfFalse`, `OpPyJumpIfTrue` |
| `Global`, `SetGlobal` | `OpPyGetGlobal`, `OpPySetGlobal` |
| `Call` | `OpPyCall` (positional; keywords come with increment 5) |
| `CheckInt` | `OpPyCheckInt` |

A Python op gets added the way a JS op is today: a number from its range, a row, a handler in the
Python interpreter, and a lowering (or an explicit refusal).

## 5. Lowering

Each language has one compile primitive, in the COMPILE layer; neither runtime owns a compiler:

- **js**: `compile.Lowerer(art)`, today's `internal/compile` code, unchanged. The JS VM refuses an
  artifact whose language is not JS (`vm.buildModule`, the chokepoint every unit passes).
- **py**: `pylower.Compile(analyzer, key)` in `internal/compile/pylower`. Python's lowering is lepy's:
  type inference per function from the argument kinds at the call (a specialization key), guards on
  what inference cannot prove, deopt back to the interpreter on the same frame. Its interface is
  keyed, unlike `visa.UnitLowering`, so the Python runtime calls it directly instead of through
  `compile.Lowerer`.

`internal/compile/core` holds what both need, driven by the opcode table rather than by op lists. It
starts with decoding a function and finding its block leaders from `Op.HasTarget` and `Op.EndsBlock`
(both derived from the table's operand forms). The JS lowering keeps its own copies for now; each
later move of shared code (the core ops' visa, exit-map construction, the frame-window contract:
visa register *r* is bytecode register *r* in both) is proven neutral by `TestZZCodeFP`, byte-identical
emitted code for every gap-map shape.

A module name bound once, by the module body storing a function constant, is a **constant global**:
code that reads it calls the function directly. The binding cannot change once the store has run
(the compiler counts every store, `global` statements included), so a specialization that reads one
is installed only when all the names it reads are bound, and stays valid after that.

**Optimizations.** Everything below visa (visaopt, osrplan including the loop yield and the bounded
loop analysis, regalloc, JCC alignment, the code cache) applies to Python unchanged. The
bytecode-level passes in `internal/compile` (hoisting, clones, the int spine, folds) are JS: they
match JS op shapes. Python grows its own as measurements ask for them.

## 6. The language in the artifact and the file

- `bytecode.Artifact` gains `Lang`: `LangJS` = 0, the zero value, so every artifact built before
  Python existed (the compiler's, the tests', eval's) reads as JS without a change; `LangPy` = 1. The
  Python compiler sets it.
- The `.warp` header's reserved u16 becomes the language. The decoder checks magic, version,
  fingerprint and language before any section, refuses a header that disagrees with the artifact,
  and runs `bytecode.Verify`.
- `cmd/warp` writes `.wjs` for JS and `.wpy` for Python. The extension is a convention for humans and
  tools; the loader trusts the header.

## 7. The Python side

**Front end.** lepy parsed with gpython's parser (pure Go, but the Python 3.4 grammar: no f-strings,
no walrus, no `match`). warp has its own from the start, `internal/py/parser`: an indentation-aware
tokenizer and a recursive descent parser over the Python 3 expression and statement grammar. It
parses more than the compiler lowers (attributes, subscripts, lists, tuples) and names what it
refuses (classes, `try`, comprehensions, f-strings, keyword arguments) with a line number, so the
language grows by filling in the compiler. No new module dependency.

Vendoring gpython's parser was weighed and declined (2026-10-27): it is goyacc-generated LALR over the
3.4 grammar, and `match`'s soft keywords are exactly what pushed CPython itself to a PEG parser in
3.9, so the fork would be a yacc grammar to fight all the way to 3.12. The in-tree parser grows
instead, with its AST shaped after CPython's `ast` module (3.12 node and field names), so every
parser test can compare against `ast.dump` from a real CPython.

**Object model.** On the shared arena, in its own kind range (lepy: `0x81`-`0x88`) and cell-tag
range, so a future shared arena can tell the languages apart. Small ints inline (lepy: 63-bit, so a
sum of two never overflows int64) and a big-int cell; floats as f64 bits; `str` as code points with
a compact one/two/four-byte form like CPython's PEP 393; then list, tuple, dict (insertion ordered),
set, classes with an MRO, descriptors, exceptions, generators, closures over cells. The runtime marks
its own roots and cells; `mem` sweeps, exactly as for JS.

**Runtime.** `internal/py/runtime`: the interpreter over the shared bytecode (core ops and py ops),
the native tier driver (lepy's: call exits re-enter the interpreter, a guard miss deopts on the same
frame), builtins as Go fast paths with injected lowerings where hot, following the JS rule
(builtins are fold rows, not self-hosted code). Native Python code inherits the loop check (docs/55)
unchanged: its driver serves the loop-yield exit and the interrupt exit like the JS one, and
`Runtime.Interrupt` stops a native loop (`TestInterruptStopsNativeLoop`, ablated by switching the poll
off: the test then deadlocks against a concurrent collection).

**Collection.** The runtime marks and `mem` sweeps, as for JS. The Python runtime keeps its own stack
of live calls; a collection at an interpreter safe point (a back edge or a call, under heap pressure)
marks the module globals and every interpreted frame's bytecode registers. A frame running native
code is skipped: its kind words are stale (native code writes payloads only), and eligible native
code never holds a cell ref, so nothing it names is ever read again (`TestCollects`).

**Open in the first slice.** The interpreter checks for an interrupt on back edges and calls, but has
no deadline option yet. Builtins never call back into Python yet, so no collection runs while Go
holds Python values; the first one that does (a `key=` function, a user `__eq__`) must root what it
holds.

### 7.1 Containers (increment 5, first step)

Layouts, all in the Python tag range. A value slot is 16 bytes, `{kind, payload}`, as in a frame.

| Type | Kind | Cell | Body |
| --- | --- | --- | --- |
| tuple | `KTuple` | `TagTuple` | `n u32, pad u32`, then `n` value slots. Immutable, so one cell. |
| list | `KList` | `TagList` | `len u32, pad u32, items Ref u32, pad u32`. `items` is a `TagSlots` cell of capacity `(size-8)/16` value slots; it doubles when full. The header keeps the list's identity across growth. |
| dict | `KDict` | `TagDict` | `len u32, used u32, entries Ref u32, index Ref u32`. `entries` (`TagEntries`) holds `used` records `{hash u64, pad u64, key slot, value slot}` (48 bytes) in insertion order; a deleted record has kind 0 in its key. `index` (`TagIndex`) is a power-of-two table of `u32` (0 empty, i+1 entry i), open addressing with CPython's perturbed probe. Rebuilt at 2/3 load or when `used` reaches the entries capacity. |
| iterator | `KIter` | `TagIter` | `seq slot, pos u64`: over a list, tuple, str or dict's keys. |
| bound builtin method | `KBuiltin` | none | payload: method id; `self` travels beside it (below). |

Hashing follows Python where values compare equal: an int and an equal float or bool hash alike
(`hash(1) == hash(1.0) == hash(True)`, the modular hash of `sys.hash_info`); str and bytes hash as
Python/pyhash.c does, SipHash-1-3 over a str's PEP 393 data (its code points in 1, 2 or 4 little-endian
bytes) or the bytes, keyed by the hash secret Config.HashSeed sets (PYTHONHASHSEED: random, none for 0,
else lcg_urandom of the seed); a tuple combines its items like CPython's xxHash-based tuple hash. A
list or dict key raises `TypeError: unhashable type`.

New ops: `OpPyBuildList`/`OpPyBuildTuple` (A=dst B=base C=count), `OpPyBuildDict` (A=dst B=base
C=pairs), `OpPyGetItem` (A=dst B=obj C=key), `OpPySetItem` (A=obj B=key C=value), `OpPyGetIter`
(A=dst B=src), `OpPyForIter` (A=target B=iter C=dst: the next item into C, or jump to A when the
iterator is exhausted), `OpPyUnpack` (A=base B=src C=n: n items of a sequence into consecutive
registers, `ValueError` on another length), `OpPyContains` (A=dst B=item C=container: `in`), and
`OpPyLoadMethod` (A=base B=obj C=name: the callable into R[base], `obj` into R[base+1]; a call then
passes it as the first argument, so a method call allocates nothing), and `OpPyIs` (identity: the
two words compare equal). `+` concatenates two strings, lists or tuples, and `*` repeats one by an int. Builtins grow `len`, `list`,
`tuple`, `dict`, `range` as an object outside `for` headers, `abs`, `min`, `max`, `sum`, `sorted`,
`repr`, `str`, `int`, `float` and `bool`; methods: `list.append/extend/pop/insert/index/count/
reverse/sort/copy/clear`, `dict.get/keys/values/items/setdefault/update/copy`, `str.join/split/
upper/lower/strip/startswith/endswith/find/replace`. `isinstance` waits for classes; `enumerate`,
`zip`, slices and comprehensions are the next step. `dict.keys()`, `values()` and `items()` return
lists in this step, not views: iterating them is the same, printing one is not.

**Marking becomes recursive:** a worklist from the roots, following a tuple's slots, a list's `items`
cell and its first `len` slots, a dict's `entries` and `index` cells and every live record's key and
value, an iterator's sequence. `mem.IsMarked` stops revisits, so cycles (a list containing itself)
terminate.

**Native code** treats every container as `TAny` for now, so a function that touches one stays
interpreted. Lowering list indexing and `for` over a list is the first native lever after the language
step.

### 7.2 Sequences (increment 5, second step)

**Slices** have no object yet: `a[i:j:k]` loads its three bounds (None where absent) into
consecutive registers and `OpPyGetSlice` (A=dst B=obj C=base) reads them, so slicing allocates only
its result. `OpPySetSlice` (A=obj B=base C=value) assigns one: on a list, a step-1 slice is replaced
by the items of any iterable, an extended one by exactly as many. Bounds clamp as CPython's
`PySlice_AdjustIndices` does; a list, tuple or str slice is a new one of its type, a range slice a
range. A `slice` object (`KSlice`, a `TagSlice` cell of start, stop and step) is made only where
one is observed: `slice(1, 2)`, `a[s]` (which reaches the same helper), and a class's own
`__getitem__`, `__setitem__` or `__delitem__`, which receives one for `a[i:j:k]`.

**In-place operators.** `xs += ys` extends the list `xs` in place and `xs *= n` repeats it in place;
`-=`, `|=`, `&=` and `^=` update a set in place and `|=` a dict, so another name for the same
container sees the change. On every other type they are the binary operators. They are
`OpPyInPlaceAdd`, `Mul`, `Sub`, `Or`, `And` and `Xor` (A=dst B=lhs C=rhs), mapped to their binary
ops by `bytecode.PyInPlaceBinary`. Native code only ever runs them on numbers, where they are the
binary ops, so `pylower` decodes them as such and the `total += i` loops lower exactly as before
(`TestAugmentedLowers`). The other augmented operators (`//=`, `**=`, ...) stay binary ops: no
builtin type updates in place under them.

**Iterators** stay one kind, `KIter`; the cell tag says which:

| Tag | Body | Yields |
| --- | --- | --- |
| `TagIter` | `seq slot, pos u64` | (7.1) forward over a list, tuple, str, dict's keys, range or set |
| `TagRevIter` | `seq slot, pos u64` | `reversed()` of a list, tuple, str or range: item `pos-1`, counting down |
| `TagEnumerate` | `inner slot, count slot` | `(count, item)` tuples; `count` is a value, so it may grow big |
| `TagZip` | `n u32, pad u32`, `n` iterator slots | tuples of one item from each, until the first is exhausted |

Marking follows every slot the table names. Builtins grow `enumerate`, `zip`, `reversed`, `iter`,
`next`, `any`, `all`, `set`. `map`, `filter` and `sorted(key=)` call back into Python and wait for
the rooting rule above.

**Power and bitwise operators**: `OpPyPow`, `OpPyLShift`, `OpPyRShift`, `OpPyAnd`, `OpPyOr`, `OpPyXor`
(A=dst B=lhs C=rhs) and `OpPyInvert` (A=dst B=src), with Python's int semantics (unbounded, two's
complement for the bitwise ones, `&`/`|`/`^` of two bools a bool) and CPython's `float_pow` (a
complex result is refused, there is no complex type). They are not lowered yet, so a function that
uses one stays interpreted; lowering the small-int forms is the obvious next native lever.

**Sets** port CPython's `setobject.c` table rather than reuse the dict, because a set's iteration
order is its table order and every expected output comes from CPython: `print({3, 1, 2})` must print
`{1, 2, 3}`. `KSet`, cell `TagSet`: `used u32, fill u32, table Ref u32, mask u32, finger u32, pad
u32`; the table (`TagSetTable`) is `mask+1` entries `{hash u64, key slot}` (24 bytes), empty when the
key kind is 0 and the hash 0, a dummy when the key kind is 0 and the hash is all ones (a Python hash
is never -1, so `hash` maps it to -2). Insertion, linear probing (9 probes, then the perturbed
step), the resize rule (fill*5 >= mask*3, to used*4, or used*2 past 50,000), `set_merge`,
`set_insert_clean`, `pop`'s finger and the operator algorithms follow CPython 3.12, so the order
matches wherever the hashes do. They do for int, bool, float, None and tuples of those: the hash
functions are CPython's (`long_hash`, `_Py_HashDouble`, the xxHash-based `tuplehash`, None's
constant), and for str and bytes under the same PYTHONHASHSEED (SipHash-1-3, as above), so a set
of strs prints in CPython's order for that seed, and in a run's own order when the secret is random. Ops: `OpPyBuildSet` (A=dst B=base C=count),
`OpPySetAdd` (A=set B=value). CPython compiles a display of three or more constants through a
frozenset constant that its constant merging builds twice (`merge_consts_recursive` rebuilds it from
its own iteration order), and colliding items come out in another order than added in turn:
`{5, 13, 21}` prints `{21, 5, 13}`. The compiler marks such a display (C | 0x8000) and the runtime
builds it the same way. `frozenset` waits. Iterating a set whose size changes raises
`RuntimeError`, as in CPython (the iterator keeps the size beside its position).

**Comprehensions** compile inline, as CPython 3.12 does (PEP 709): no function object, the first
iterable evaluated in the enclosing scope, the targets in registers of their own that shadow any
outer name for the comprehension's extent and leave it untouched after. `OpPyListAppend` (A=list
B=value) and `OpPySetAdd` collect; a dict comprehension uses `OpPySetItem`. A failed `if` jumps
forward to the loop's back edge rather than back to its head, because only a backward `OpJump`
checks for an interrupt (`TestInterruptStopsComprehension`). A generator expression
needs a suspended frame and waits for generators; it is a compile error until then, never a list in
disguise (`any(f(x) for x in xs)` must stop at the first true).

### 7.3 Exceptions (increment 5, third step)

**Types become values.** A new kind `KType` (payload: an index into the runtime's type table) names a
builtin type: `object`, `type`, `NoneType`, `bool`, `int`, `float`, `str`, `list`, `tuple`, `dict`,
`set`, `range`, `function`, `builtin_function_or_method`, and the exception hierarchy from
`BaseException` down (`Exception`, `ArithmeticError` > `ZeroDivisionError`/`OverflowError`,
`LookupError` > `IndexError`/`KeyError`, `NameError` > `UnboundLocalError`, `RuntimeError` >
`RecursionError`/`NotImplementedError`, `TypeError`, `ValueError`, `AttributeError`,
`AssertionError`, `StopIteration`, `MemoryError`, and `KeyboardInterrupt`, `SystemExit`,
`GeneratorExit` beside `Exception`). Each row has a name, a base and a constructor. The module-level
names `int`, `str`, ... now resolve to these values, and calling one runs its constructor (the
builtin function it was before), so `isinstance(x, int)`, `type(x)` and `except ValueError` all see
one object. The table lives in the runtime, not the artifact: an artifact names a builtin by its
string, as before. User classes (the next step) get a kind of their own, `KClass`, an arena cell;
`isinstance` and `except` walk either.

**Exception instances** are `KExc`, a `TagExc` cell: `type slot, args slot (a tuple), cause slot,
context slot` (64 bytes). `str(e)` is `''`, `str(args[0])` or `str(args)` by the number of args (a
`KeyError` of one arg prints its repr), `repr(e)` is `Name(args...)`. Attributes `args`,
`__cause__`, `__context__` and `__class__` read through a new `OpPyGetAttr` (A=dst B=obj C=name),
which also gives a type its `__name__`. User subclasses of an exception (next step) stay `KExc` cells,
their type slot a `KClass`, with an attribute dict added then.

**Handlers are the core ops.** `OpPushHandler` (A=handler B=reg, C=0) and `OpPopHandler` keep a
per-call handler stack in the interpreter; `OpThrow` raises the exception in a register. Every error
an op returns, a Go `*PyError` from the runtime or a thrown `KExc`, is caught where a handler is
installed: the handler is popped, the exception is made a `KExc` if it is not one yet, written to
R[B], and the interpreter continues at the handler. `ErrInterrupted` and internal errors are not
`*PyError` and pass every handler, so untrusted code cannot catch its way past `Interrupt` or a
host failure. An error that leaves a call unwinds to the caller's handler stack, exactly as it
returned before. A `*PyError` carries its `KExc` while it unwinds; no collection runs between the
throw and the handler that stores it, so the cell needs no other root.

**Matching is code after the handler**, as docs/56 §4 planned: `OpPyExcMatch` (A=dst B=exc C=type)
is `isinstance` with CPython's checks (a type or tuple of types deriving from `BaseException`, else
`TypeError: catching classes that do not inherit from BaseException is not allowed`). No clause
matching re-raises with `OpThrow`. `raise E`, `raise E(args)` and `raise E from C` are `OpPyRaise`
(A=exc B=cause C=1 when there is a cause): a class is instantiated with no arguments, anything not
deriving from `BaseException` is a `TypeError`. A bare `raise` re-raises the exception of the
innermost enclosing `except` clause; outside one it is `RuntimeError: No active exception to
reraise`. That is lexical where CPython's is dynamic (a function called from an except block can
re-raise its caller's exception in CPython): the deliberate simplification until a thread state with
the handled exception exists. `except E as e` unbinds `e` when the clause completes normally, as
CPython deletes it. `assert t, m` raises `AssertionError(m)` without looking `AssertionError` up.

**finally is compiled inline at every exit**, as CPython does, not with JS's completion-kind protocol:
the normal path runs the body after popping the handler; a handler (C=0) over the try catches any
exception, runs a second copy of the body and re-raises; a `return`, `break` or `continue` that
leaves the try pops the handlers it crosses and runs each finally body it crosses, innermost first,
before jumping. A finally body that itself returns or breaks swallows the pending exception, which is
Python's rule. The cost is code size for nested finally blocks, never a dispatch at run time.

**Native code**: a function that installs a handler stays interpreted (pylower refuses
`OpPushHandler`); a native callee's error unwinds to its interpreted caller's handlers. Lowering
handlers is a later lever.

### 7.4 Classes (increment 5, fourth step)

Scope: `class` statements at module level, single and multiple inheritance from user classes,
`object` and the builtin exceptions; instances with attributes; methods, `__init__`, class
attributes, `@staticmethod`/`@classmethod`/`@property` are the next increment with decorators;
`super()`; the special methods the runtime already has a slot for. Methods take positional
parameters only until keyword arguments and defaults land (the step after). A class nested in a
function, and subclassing `int`, `str`, `list` or `dict`, are refused.

**Layouts** (new kinds and tags in the Python ranges):

| Value | Kind | Cell | Body |
| --- | --- | --- | --- |
| class | `KClass` | `TagClass` | `name slot, bases slot (tuple), mro slot (tuple), dict slot (KDict), base u32, pad u32` |
| instance | `KObject` | `TagObject` | `class slot, dict slot (KDict)` |
| bound method | `KMeth` | `TagMethod` | `func slot, self slot` |
| `super()` | `KSuper` | `TagMethod` | `class slot (search after it), self slot` |

`base` is the builtin type id the class's instances are laid out as: `object` for a plain class, an
exception type for an exception subclass, whose instances are `KExc` cells (every exception cell
now has a dict slot, 80 bytes; the type slot holds the `KClass`). An instance's dict is created at
its first attribute store. The MRO is C3, computed once at class creation, and stored as a tuple of
classes ending in the builtin base chain (`KType`s). A special method is found by walking the MRO
on each use; caching which dunders a class defines is a lever for later. `NotImplemented` is a
value of its own kind.

Attributes live in the instance dict, an ordinary insertion-ordered dict: no shapes yet. Shapes and
an inline-cache lowering of attribute reads are the native lever after this step, the way shapes
did it for JS objects; the dict keeps the first version small and obviously correct.

**The class body** compiles to a function whose locals are the names it assigns, run once by
`OpPyMakeClass` (A=dst B=base: R[B] the name, R[B+1] the bases tuple, R[B+2] the body function); the
body returns its namespace with `OpPyNamespace` (A=dst B=base C=pairs: name and value registers,
unbound values skipped), its locals in assignment order, which becomes the class dict. A `def` in a class body compiles like a module-level function (it sees globals, not the
class namespace, which is Python's rule) and is stored in the namespace. A name read in a class body
before the body assigns it reads the global, as `LOAD_NAME` does: the compiler emits `OpPyClassGet`
(local if bound, else global) for those reads.

**Attribute access.** `OpPyGetAttr` on an instance: the instance dict, then the MRO's dicts, where a
function becomes a bound method (`KMethod`, one 32-byte cell); on a class, the MRO's dicts, a
function staying plain. `OpPySetAttr` (A=obj B=name C=value) writes the instance dict (or the class
dict, refreshing `flags`). `OpPyLoadMethod` on an instance finds the function in the MRO and puts it
and `self` side by side, so `obj.m(x)` allocates nothing, as for builtin methods today. `super()`
with no arguments is `OpPySuper` (A=dst B=self C=0): the runtime knows the class that defined the
running function (each function index is defined by at most one class body; the map is a GC root)
and resolves along the MRO of `type(self)` after it. A method call compiles to `OpPyCallMethod`,
`OpPyCall` except that an unbound R[B+1] means `OpPyLoadMethod` found a plain attribute (an
instance attribute, or a class attribute that is not a function), called without `self`. Builtin
types have the methods a subclass reaches through `super()` or inheritance (`object.__init__`,
`__repr__`, `__str__`; `BaseException.__init__`, `__str__`, `__repr__`), bound like functions.

**Special methods.** Where the runtime has a builtin behaviour it checks an instance's class for the
dunder: `__init__` (construction: `__new__` is not supported), `__repr__`, `__str__`, `__eq__`,
`__ne__`, `__lt__`/`__le__`/`__gt__`/`__ge__` with reflection, `__hash__` (identity by default, `None`
when the class defines `__eq__` without it), `__bool__`, `__len__`, `__getitem__`, `__setitem__`,
`__contains__`, `__iter__`/`__next__`, `__call__`, and the binary operators with their reflected
and in-place forms. A `NotImplemented` result falls back as CPython's rules say.

**Calling Python from Go roots what Go holds.** A special method means Go code (an op handler or a
builtin) can call back into Python, and the callee can collect. Every value the runtime allocates
is pushed on `Runtime.roots`, a stack the collector marks, and so is every value `items`,
`dictRecords` and `setEntries` copy out of a container; the interpreter truncates the stack at each
instruction and a builtin call truncates it when it returns. So whatever Go made or copied stays
alive across a callback until the instruction that made it is done. The one builtin that loops
making garbage, `sum`, keeps only its latest partial sum rooted. A test-only option,
`Options.GCStress`, collects at every call and back edge; every program test also runs in that
mode, so a missing root is a deterministic failure (it found `{Money(4): ...}` losing its dict to a
collection inside `__hash__`, which this rule fixes).

**Native code**: an instance is `TAny`; a function that touches one stays interpreted. Methods that
only compute on numbers still lower, since a method is an ordinary function.

### 7.5 Parameters and keyword arguments (increment 5, fifth step)

Scope: the full parameter list (`def f(a, b=1, /, c=2, *args, d, e=3, **kw)`), keyword arguments,
`*` and `**` at call sites, and keyword arguments to the builtins that take them (`print(sep=,
end=)`, `sorted(key=, reverse=)`, `list.sort(key=, reverse=)`, `min`/`max(key=, default=)`,
`enumerate(start=)`, `dict(**kw)`, `int(x, base=)`, `str.split(sep=, maxsplit=)`). Closures,
`lambda`, `nonlocal` and decorators are the next step.

**Signatures live in the artifact.** `Artifact.PyFuncs` (nil for JavaScript) holds one `PyFunc` per
function: the parameter names in register order (positional-only, positional-or-keyword,
keyword-only, then the `*args` and `**kwargs` names), the counts of each kind, and the defaults that
are compile-time constants as constant-pool indexes. `FuncProto.NumParams` stays the positional
count. Keeping the names out of `FuncProto` leaves every JavaScript function's encoding as it was.

**Defaults.** When every default is a constant (a number, string, `None`, a bool, a tuple of those)
the function stays a plain `KFunc` constant: nothing is allocated at `def`, and the module-global
call optimization (`ConstGlobals`) still sees it. Otherwise `OpPyMakeFunc` (A=dst B=function C=base:
R[C] the positional defaults tuple or None, R[C+1] the keyword-only defaults dict or None) makes a
`KFn` cell, `TagFunction`: `func u32, pad u32, defaults slot, kwdefaults slot, cells slot` (the
cells slot is the next step's closure; None until then). Defaults are evaluated once, at `def`, as
Python requires (`def f(x=[])` shares one list).

**Calls.** A call with only positional arguments stays `OpPyCall`; a function whose signature it
satisfies exactly (no defaults used, no `*args`) is bound by copying, as now. `OpPyCallKw` (A=dst
B=base C=npos | nkw<<8 | method<<15) passes R[B+1..npos] positionally and the next nkw registers by
the names in the nkw registers after them (str constants loaded per call; no tuple is built). The
method bit means R[B+1] is `OpPyLoadMethod`'s self slot, dropped when unbound. `f(*xs, **d)` builds a
list (`OpPyListExtend` A=list B=iterable appends `*` arguments) and a dict (`OpPyDictMerge` A=dict
B=mapping, `TypeError` on a repeated key) and calls `OpPyCallEx` (A=dst B=base: R[B] the callee,
R[B+1] the list, R[B+2] the dict or None). Binding follows CPython's rules and messages: missing
arguments by name (`f() missing 1 required positional argument: 'y'`), surplus positionals,
unexpected or repeated keywords, keyword-only parameters, positional-only names passed by keyword
(which go to `**kwargs` when there is one).

**Builtins** get their keyword arguments as names and values beside the positionals; a builtin that
takes none rejects them (`len() takes no keyword arguments`). `key=` functions are Python callbacks:
`sorted` computes every key once, before sorting, as CPython does, and the keys are rooted by the
allocation rule above.

**Native code**: a call that uses a default, a keyword or `*`/`**` stays a call exit; a function
whose own parameters include `*args` or `**kwargs` stays interpreted. A call that passes exactly the
positional parameters lowers as before.

### 7.6 Closures and decorators (increment 5, sixth step)

Scope: `def` inside a function, `lambda`, `nonlocal`, decorators on functions and classes, and the
builtin decorators `staticmethod`, `classmethod` and `property` (with `.setter` and `.deleter`). A
`lambda` or `def` inside a comprehension that captures the comprehension's target is refused until
comprehension targets can be cells (PEP 709 makes them cells of the enclosing function).

**Scopes are resolved before code is emitted.** A pass over each function computes, as CPython's
symtable does: its locals (parameters and names it binds), the names it declares `global` or
`nonlocal`, its free variables (names it uses that are locals of an enclosing function; a class
body is not an enclosing scope for this, which is Python's rule), and its cell variables (its own
locals that some nested function uses). A local that is a cell lives in a register that holds a
cell, not the value.

**Cells** are `KCell`, a `TagCell` arena cell holding one value slot, kind 0 when unbound. They are
the core box ops' Python half (docs/56 §4): `OpBoxLocal` (R[A] = a cell holding R[A], at entry,
for each cell variable; a parameter's cell starts with the argument), `OpGetBox`/`OpSetBox` read and
write through it, with the unbound check the plain local had (`UnboundLocalError` in the owner,
`NameError: cannot access free variable 'x' where it is not associated with a value in enclosing
scope` in a nested function). `OpGetUpval`/`OpSetUpval` (A=dst B=index, or A=index B=src) read and
write the running closure's index-th cell.

**The running closure.** A function with free variables gets one more register, recorded in
`PyFunc.ClosureReg`; the binder writes the function's cells tuple there at entry, and the upvalue ops
read it. No frame header changes. `FuncProto.Upvalues` (the JS field, the same meaning) says where
each free variable's cell comes from when the function is made: a cell register of the defining
frame, or one of the defining function's own upvalues. `OpPyMakeFunc` fills the `KFn` cells slot
from it; a function with free variables is always a `KFn`.

**Names.** A nested function's qualified name is `outer.<locals>.inner`, a lambda's `<lambda>`, as
CPython prints them in reprs and argument errors.

**Decorators** evaluate top to bottom before the function is made and apply bottom up: `@a @b def
f` is `f = a(b(f))`, for classes too. `staticmethod(f)`, `classmethod(f)` and `property(fget,
fset, fdel)` are `KDesc` cells, `TagDesc`: `kind u32, pad u32, three function slots`. Attribute reads
honour them: through an instance a property calls its getter (and is found before the instance
dict, being a data descriptor), a staticmethod gives the function, a classmethod binds the class;
through a class a property is itself and a classmethod binds the class. Writing a property calls
its setter, or raises `AttributeError: property 'x' of 'C' object has no setter`.

**Native code**: a function with cell or free variables stays interpreted; one that only calls a
closure stays eligible, the call being a call exit.

### 7.7 String formatting (increment 5, seventh step)

f-strings (PEP 701's 3.12 grammar: any quotes and nesting inside the braces, `=`, `!r`/`!s`/`!a`,
nested replacement fields in the spec), `str % args` (tuple, single value or `%(name)s` mapping),
`str.format` (automatic and manual numbering, keywords, `.attr` and `[index]` in field names,
nested specs) and `format()`, all through one implementation of the format-spec mini-language for
int, float and str (fill, align, sign, `z`, `#`, `0`, width, `,`/`_` grouping, precision and every
type code), with CPython's errors. An instance's `__format__` is called when its class defines one,
else an empty spec gives `str(x)`.

The lexer keeps an f-string's body raw and the parser splits it into literal parts and replacement
fields, parsing each field's expression with the ordinary expression grammar; the AST is CPython's
(`JoinedStr`, `FormattedValue`). Two ops: `OpPyFormat` (A=dst B=value C=conversion | hasSpec<<2,
the spec in R[B+1]: R[A] = format(conversion(R[B]), spec)) and `OpPyBuildString` (A=dst B=base
C=count: the strs concatenated). No layout changes.

### 7.8 with, del and := (increment 5, eighth step)

`with` compiles like the try statement of §7.3: `OpPyWithEnter` (A=value B=manager C=exit) looks
`__enter__` and `__exit__` up on the manager's class, keeps `__exit__` bound in a register and calls
`__enter__`; the body runs under a handler whose `OpPyWithExc` (A=exit B=exception) offers the
exception to `__exit__` and re-raises it unless the result is true; `OpPyWithExit` calls
`__exit__(None, None, None)` on the normal path and, through the unwind of §7.3, before any
`return`, `break` or `continue` that leaves the body. Several items nest. `del` unbinds a name
(after the unbound check, `OpPyDelGlobal` for a module name), or deletes through `OpPyDelItem`,
`OpPyDelSlice` and `OpPyDelAttr`; a deleted dict record becomes a dummy until the next resize. `:=`
stores and yields its value; its target is a local of the enclosing function even inside a
comprehension, as PEP 572 says, which the scope pass records.

### 7.9 Generators (increment 5, ninth step)

Scope: `yield`, `yield from`, generator functions, generator expressions, and the generator object's
`__next__`, `send`, `throw`, `close` and iteration. Async generators and coroutines are later.

**A suspended generator's frame lives in the arena, not on the stack.** Frames are a LIFO stack
(`mem.PushFrame`), and a generator outlives the call that made it, so its registers are copied out
when it suspends and back in when it resumes. `KGen`, cell `TagGen`: `func u32, state u32, pc u32,
nhandlers u32, regs Ref u32, handlers Ref u32, pad u64, func slot` (the `KFunc` or `KFn`, for its
cells and name). `regs` is a `TagSlots` cell of the function's `NumRegs` slots, `handlers` a cell
of the handler stack's `{pc u32, reg u32}` pairs. `state` is created, suspended, running or done. A
resume pushes a frame, copies the registers and handlers in and continues at `pc`; a yield copies
them out and pops the frame. The copy is `NumRegs` slots each way, the price of keeping frames a
stack; a generator that never escapes its caller could run in place, a later lever.

**Ops.** `OpPyYield` (A=dst B=value): the interpreter stops, saving pc after the yield, and hands
the value to whoever resumed it; the next `send(v)` writes `v` to R[A] and continues (`next()` sends
None). `OpPyYieldFrom` (A=dst B=iterator) delegates: it sends R[A] into the iterator (the compiler
first sets R[A] to None), yields what the iterator yields without advancing pc, so the next resume
runs it again with the new sent value, and when the iterator finishes, R[A] holds its return value
and pc moves on. `throw` raises at the suspended instruction through the ordinary handler search of
§7.3; at a `yield from` it is passed to the delegate's own `throw` first. `return v` in a generator
is `StopIteration(v)` to the resumer; `close()` throws `GeneratorExit` and ignores it, and a
generator that yields after that is `RuntimeError: generator ignored GeneratorExit`. Resuming a
running generator is `ValueError: generator already executing`.

**Generator expressions** compile as CPython does: a generator function whose one parameter is the
iterator of the first iterable, evaluated in the enclosing scope, and whose other names are
closures. Unlike the inlined list, set and dict comprehensions, a generator expression is a scope of
its own in the scope pass.

**Native code**: a generator function stays interpreted (pylower refuses the yield ops); calling one
is a call exit that makes the generator.

### 7.10 Modules (increment 5, tenth step)

`import m`, `import m as n`, `import a.b`, `from m import x, y as z` and `from m import *` for the
standard-library modules the runtime implements in Go; there is no import of source files, and no
filesystem access, so the sandbox stays closed (an embedder-supplied module source is a later
option). A module is `KModule`, cell `TagModule`: `name slot, dict slot`, made once per runtime at
its first import and kept in a table the collector marks. `OpPyImport` (A=dst B=name) returns the
module (`ModuleNotFoundError: No module named 'x'` otherwise); `from` imports read attributes from it
(`ImportError: cannot import name 'x' from 'm'`). The first modules are `math` (CPython's functions
and constants, `math.fsum` exact, `math.factorial`/`comb`/`perm`/`isqrt` on big ints) and `sys`
(`maxsize`, `version`, `version_info`, `byteorder`, `argv`, `platform`, `stdout.write`, and the
recursion limit, a view of `MaxStack`).

### 7.11 Annotations

A class body's and a module's annotated assignments build `__annotations__` as CPython 3.12's do:
the parser turns `x: T = v` into `x = v` then `__annotations__['x'] = T` (only the annotation for
`x: T`; an attribute or subscript target's annotation is evaluated and dropped), and a body holding
any annotation starts with `__annotations__ = {}` (before its docstring's `__doc__`, as
SETUP_ANNOTATIONS comes first). `list[int]` is a `types.GenericAlias` and `int | None` a
`types.UnionType` (kinds `KAlias` and `KUnion` on a `TagAlias` cell, `origin | args`), with
CPython's repr, `__origin__`/`__args__`, equality, a call through the origin, and unions accepted
by `isinstance`; a class's `__class_getitem__` answers `C[x]`. Under `from __future__
import annotations` (a compile-time directive: `__future__` imports bind nothing) each annotation is
the string `ast.unparse` would give it instead, so forward references need no definition. Inside a
function an annotated assignment is its plain assignment and the annotation is not evaluated, as in
CPython. Parameter and return annotations parse and are not evaluated, so a function has no
`__annotations__`; CPython evaluates them when the `def` runs, so a program whose parameter
annotation names something undefined fails there and runs here.

### 7.12 itertools, functools and operator

Implemented in Go like `math`. An `itertools` iterator is a `KIter` with tag `TagTool`: `kind u32,
n u32, int i64, pad u64`, then `n` value slots of state (the source iterators, saved items, the
current indices as a list), its `next` a Go switch on the kind; every kind is lazy, so `count`,
`cycle` and `repeat` are infinite as in CPython. `functools.partial` and the `lru_cache`/`cache`
wrapper are callable cells, `KPartial` (`func, args tuple, keywords dict`) and `KCached` (`func,
dict, maxsize i64`); `cmp_to_key` returns a key whose instances compare through the comparison
function (`KCmpKey`: `func, value`). `reduce`, `wraps` (which returns the wrapper unchanged, since
functions have no writable attributes yet) and `total_ordering` (which adds the missing rich
comparisons as builtin methods) complete it. `operator` holds the operator functions and
`itemgetter`, `attrgetter` and `methodcaller`, the last three as `KPartial`-like callables
(`KGetter`: `kind u32, pad u32, args tuple`).

`collections` (`defaultdict`, `Counter`, `OrderedDict`, `namedtuple`, `deque`) waits for
subclassing builtin types, which `defaultdict` and `Counter` are: the next design step.

### 7.13 Subclassing builtin types, __new__, and collections

**An instance of a subclass of `list`, `dict`, `set`, `tuple`, `str`, `int` or `float` carries its
builtin value.** `TagObject` grows a third slot, `base`: `class slot, dict slot, base slot` (48
bytes), None for a plain instance and the underlying list, dict, ... value otherwise; the class's
`base` field (§7.4) names the builtin type. Every runtime operation that a special method can
override (subscripts, `len`, iteration, `in`, truth, repr, equality, ordering, hashing, the binary
operators, `format`) first looks for the dunder on the class, then falls back to the base value, so
an unoverridden operation behaves exactly as on the builtin. A method read through such an instance
looks in the class's MRO, where the builtin type's methods (`append`, `keys`, ...) are found with the
base value as `self`. `isinstance(x, list)` holds through the MRO. A builtin operation's result is a
plain builtin value (`Foo([1]) + [2]` is a list), as in CPython.

**`__new__`.** A class's `__new__` (a staticmethod by Python's rule, found on the MRO) runs before
`__init__`: `object.__new__(cls)` makes a plain instance, `tuple.__new__(cls, iterable)`,
`str.__new__`, `int.__new__` and `float.__new__` make one carrying the value, and `__init__` runs
only when `__new__` returned an instance of the class. A mutable base (list, dict, set) starts empty
and its `__init__` (`list.__init__(self, iterable)`, ...) fills it, reachable through `super()`.

**collections** is a Go module whose types are classes built at import, with builtin methods:
`defaultdict` and `Counter` (dict subclasses through `__missing__`; `most_common`, `elements`,
`update`, `subtract`, `total` and the multiset operators), `OrderedDict` (`move_to_end`,
`popitem(last=)`, order-sensitive equality), `deque` (a class over a hidden list: `appendleft`,
`popleft`, `rotate`, `maxlen`, ...), and `namedtuple`, which builds a tuple subclass whose fields
are properties over item getters, with `_fields`, `_asdict`, `_replace` and `_make`. User code can
subclass any of them.

### 7.14 match

`match` and `case` are soft keywords: a statement starting with `match` is a match statement only
when it parses as `match subject:` followed by an indented `case`, as in CPython; otherwise `match`
is a name. The AST is CPython's (`Match`, `match_case`, `MatchValue`, `MatchSingleton`,
`MatchSequence`, `MatchMapping`, `MatchClass`, `MatchStar`, `MatchAs`, `MatchOr`). Cases compile to
tests in order, each failure jumping to the next case: a value pattern is `==` (`is` for None, True
and False), a capture stores, and three ops destructure. `OpPyMatchSeq` (A=dst B=subject C=before |
after<<7 | star<<14) yields the subject's items as a list, the starred part gathered into one list
at its position, or None unless the subject is a sequence (a list, tuple, range, or an instance of
a class over one; never a str or a dict) of a fitting length. `OpPyMatchMap` (A=dst B=subject
C=base: R[C] the keys tuple, R[C+1] true when `**rest` wants the remaining items) yields the values
(and the rest dict) or None unless the subject is a mapping holding every key. `OpPyMatchClass`
(A=dst B=base: R[B] subject, R[B+1] class, R[B+2] the number of positional patterns, R[B+3] the
keyword attribute names) yields the attributes, positional ones through `__match_args__`, or None
unless the subject is an instance; a builtin type such as `int` or `str` with one positional
pattern matches the subject itself. Names an or-pattern binds must be the same in every
alternative, checked at compile time, and a guard runs after the bindings.

### 7.15 Unpacking, frozenset, and small builtins

PEP 3132 and 448 starred forms. A starred target (`a, *b = xs`, also in `for` and comprehension
targets) compiles to `OpPyUnpackEx` (A=base B=src C=before | after<<8): the items before, a list of
the middle, the items after, into consecutive registers. A display with a starred element builds
the items before it in one op, then adds each later one or merges it in: `OpPyListAppend` /
`OpPyListExtend` for a list, the same then `OpPyToTuple` for a tuple, `OpPySetAdd` / `OpPySetUpdate`
for a set. A dict display with `**m` (a nil key in the AST) builds the items before it, then
`OpPyDictUpdate` for each `**m` (a dict, or any object with `keys()` and `__getitem__`) and
`OpPySetItem` for each later pair. The display always builds into a fresh register, since it may
read the variable it is assigned to.

`frozenset` is its own kind, `KFrozenSet`, on the set's cell: the set algorithms take either kind
(CPython's `PyAnySet_Check`), the mutating methods are registered for `KSet` only, and an operator or
method result takes the left operand's kind. Its hash is `frozenset_hash`, so a set of frozensets
iterates in CPython's order. `type(name, bases, ns)` makes a class from a copy of `ns`, and
`dict.fromkeys` is reached through the type; read through a dict subclass it still returns a plain
dict, the deliberate simplification until builtin classmethods bind their class.

### 7.16 bytes and bytearray

`bytes` is kind `KBytes` on a `TagStr` cell: the same length/capacity header and raw bytes, never
written after it is built, so every string-cell routine (allocation, copying, the collector's
ref-free treatment) serves it unchanged; its content is arbitrary bytes, not UTF-8. A literal
(`b'...'`, any mix of `b`/`B` with `r`/`R`) is a `KBytesConst` in the constant pool, an index into
`Artifact.Strings` holding the bytes, resolved to a pinned cell at load like a str constant. Only
ASCII characters may be written in one, `\x`, octal and the single-character escapes are bytes, and
`\u`/`\U`/`\N` stay literal, as in CPython; adjacent bytes literals concatenate, and mixing them
with str literals is a SyntaxError.

`bytearray` is kind `KByteArray` on a new `TagByteArray` cell (0xA0): `data Ref u32 | pad u32`,
`data` a `TagStr`-layout buffer whose header length is the bytearray's length and capacity its
room. Appending past the capacity allocates a buffer with twice the room and swaps `data`, so the
bytearray keeps its identity. The collector marks `data` like any other child.

Both are sequences of ints in `range(256)`: indexing gives an int, slicing the same type,
iteration ints, `in` an int or a subsequence. They compare and concatenate with each other by
content (the result takes the left operand's type), `bytes` hashes as CPython does for the same
data (`hash(b'a') == hash('a')`), and `bytearray` is unhashable. `str.encode` and `.decode` support
UTF-8, ASCII and Latin-1 with `strict`, `ignore` and `replace`, raising CPython's
`UnicodeEncodeError` / `UnicodeDecodeError` messages; `int.to_bytes` / `int.from_bytes` and
`bytes.fromhex` are reached through their types.

### 7.17 Class keywords and metaclasses

`class C(*bases, metaclass=M, **kw)`: the bases compile to a tuple and the keywords to a dict, the
way a call's starred arguments do, and `OpPyMakeClass` reads the dict from R[B+3] when its C operand
is 1. The class cell grows a metaclass slot: `TagClass` becomes `name | bases | mro | dict | base u32
| pad u32 | meta slot` (88 bytes), the meta slot's kind 0 meaning `type`, so every class made so far
reads unchanged. `type(C)` is the meta slot when set.

The metaclass is the `metaclass` keyword, else the most derived metaclass among the bases (a
conflict is CPython's TypeError). With `type` the class is made directly; with a class whose MRO
holds `type` (`type` may now be subclassed), the metaclass is called with `(name, bases, ns, **kw)`,
so its `__new__` and `__init__` run as for any instance, and `type.__new__` (reached through
`super()`) makes the class with that metaclass. Any other callable is called and its result bound.
Making a class then calls each namespace value's `__set_name__(cls, name)` and the parent's
`__init_subclass__(**kw)` (an implicit classmethod; `object`'s takes no keywords).

Reading an attribute of a class looks in its MRO, then in its metaclass's MRO, binding a function to
the class and running a property's getter with it. Calling a class whose metaclass defines
`__call__` calls that, and `type.__call__` (reached through `super()`) is ordinary construction.
The metaclass's `__repr__`, `__iter__`, `__len__`, `__getitem__` and `__contains__` serve the class
the way a class's serve its instances; `__prepare__` and the rest of the metaclass dunders are not
consulted, the deliberate simplification until a program needs them.

The descriptor protocol comes with it: a class attribute that is an instance of a class defining
`__get__` is read through `__get__(obj, owner)` (`__get__(None, cls)` through the class); when its
class also defines `__set__` or `__delete__` it is a data descriptor, which outranks the instance
dict, and assignment and `del` call those. `obj.__dict__` is the instance dict itself, and functions
answer `__name__`, `__qualname__` and `__module__`.

### 7.18 Coroutines: async def, await, async for, async with

An `async def` is marked `PyFunc.Coroutine`; calling it binds the arguments and returns a coroutine,
kind `KCoro` on the generator's own cell, so it resumes, suspends and finishes exactly as a
generator does (§7.9), with `send`, `throw` and `close` shared. The lowering refuses a coroutine's
body, so no native call can run it in place of making the object. `await e` compiles to
`OpPyAwaitable` (the coroutine itself, or the iterator `e.__await__()` returns, with CPython's
TypeErrors otherwise) followed by the `yield from` op; a coroutine's `__await__` returns its own
frame viewed as a generator. A finished coroutine resumed again raises `cannot reuse already awaited
coroutine`.

`async for` gets `__aiter__()` (`OpPyGetAIter`) and loops over `await it.__anext__()`
(`OpPyGetANext` then the await) under a handler that ends the loop on `StopAsyncIteration`, running
the else body, and re-raises anything else. `async with` compiles as `with` (§7.8) with
`OpPyAWithEnter`, `OpPyAWithExit` and `OpPyAWithExc` producing awaitables that are awaited in place,
and `OpPyReraise` deciding after the await whether `__aexit__` suppressed the exception; a jump out
of the body awaits `__aexit__(None, None, None)` as `with`'s unwind calls `__exit__`. Async generators,
async comprehensions over `async for`, and an `asyncio` module are later steps; a program can drive
coroutines itself with `send`.

### 7.19 Docstrings, Ellipsis, and the builtin iterator types

A function's leading string literal is its `__doc__`, kept in `PyFunc.Doc` (`HasDoc` false for
None); a class body's or a module's leading literal compiles to an assignment of `__doc__`, which
otherwise reads None. `...` is the constant `Ellipsis`, kind `KEllipsis` with no payload, of type
`ellipsis`. `enumerate`, `zip`, `map`, `filter` and `reversed` are types whose constructors are the
builtins of the same name, and an iterator cell's tag names its type, so `isinstance(x, map)` holds
and `type(x).__name__` prints as CPython does for those five (other iterators still report the
generic `iterator` type, though their messages use CPython's names). `iter(f, sentinel)` is a
`callable_iterator` (an itertools-style cell). `str.maketrans` and `str.translate` follow CPython,
and the `string` module carries its constants and `capwords`.

### 7.20 heapq, bisect, copy, random and time

Go modules (§7.10) porting CPython's algorithms, so results and orders match: `heapq`'s `_siftdown`
and `_siftup` (and `nlargest`/`nsmallest` as the sorted slices they are documented to equal),
`bisect`'s loops with `lo`, `hi` and `key`, `copy.copy` and `copy.deepcopy` (a memo so shared and
cyclic structure copies once; an instance is remade without `__init__`, its dict copied, unless it
defines `__copy__` / `__deepcopy__`). `random` is CPython's Mersenne Twister with its
`init_by_array` seeding (an int's 32-bit words; a str or bytes extended by its SHA-512, as seed
version 2 does), `getrandbits`, `_randbelow`, and 3.12's `randrange`, `randint`, `choice`,
`shuffle`, `sample` and `uniform`, so a seeded program prints CPython's numbers; the generator is
per Runtime. `time` gives wall and monotonic clocks, and `sleep` waits in slices so an interrupt
(a deadline) ends it.

### 7.21 io.StringIO, io.BytesIO and print(file=)

`io.StringIO` and `io.BytesIO` are classes the module builds at import over object, as collections'
are (§7.13), keeping the contents in `_v` (a str or bytes) and the position in `_pos` (code points or
bytes), with CPython's write-over, read, readline (with a limit), readlines, iteration, seek
(whence, and StringIO's refusal of nonzero relative seeks), tell, truncate, writelines, close and
the context-manager methods. `print(file=f)` calls `f.write` once per piece (each value, each
separator, the end) as CPython does, so any object with a `write` method is a print target.

### 7.22 json

`json.dumps`/`dump` follow CPython's encoder: the default and indent-mode separators, `indent` as
an int or str, `sort_keys`, `ensure_ascii` (`\uXXXX`, surrogate pairs above the BMP), key
coercion of int, float, bool and None (`skipkeys` drops the rest), `allow_nan`, `default`, tuples as
arrays, floats by `repr`, and the circular-reference check. `json.loads`/`load` scan as CPython's
scanner does, in code points so positions match: objects keep the last value of a repeated key,
integers stay exact, `NaN`/`Infinity`/`-Infinity` are accepted, and a failure raises
`json.JSONDecodeError` (a ValueError subclass the module builds) with 3.12's message, "line L column
C (char P)", and its `msg`, `doc`, `pos`, `lineno` and `colno`. The hooks (`object_hook`,
`parse_float`, ...) are accepted and not yet applied.

### 7.23 globals(), locals(), vars() and dir()

`globals()` returns a live view of the module's globals, kind `KGlobals` (no payload; its type is
dict): a read or write goes to the global slot of a name the code names (every name the code
mentions has one), and a name it never mentions lives in a pinned overflow dict that only the view
reaches. The view lists `__name__` and `__doc__` first, then the bound globals in the order the code
first names them; the dict methods that only read answer from a copy. The compiler records each
function's local names by register in `PyFunc.Locals` and its closure's names in `FreeNames`, so
`locals()` (and `vars()`, and `dir()` without an argument) is a snapshot of the calling frame,
cells read through; at module level it is `globals()`. A function that names `locals`, `vars` or
`dir` is marked `Introspects` and stays on the interpreter, whose frame's kind words are current.
`dir(x)` is the sorted names of x's dict, its class's MRO and the builtin type's methods (plus
object's dunders), or its `__dir__`'s result sorted.

### 7.24 Complex numbers

`complex` is kind `KComplex` on a `TagComplex` cell (`real f64 | imag f64`, ref-free); an imaginary
literal `2j` is a `KImagConst` (the imaginary part's bits) resolved to a pinned cell at load. The
arithmetic is complexobject.c's: an int or float operand becomes `complex(x, 0)` and the full
product is taken (3.12 has no mixed-mode shortcut), division is `_Py_c_quot` (Smith's method), and
`**` is `c_powi` (repeated squaring) for an integral exponent up to 100 in magnitude, else
`_Py_c_pow`'s polar form. The repr drops `.0` from integral parts and the real part when it is +0;
the hash is `hash(real) + 1000003*hash(imag)`; `complex()` takes numbers, `__complex__`,
`__float__` and CPython's string forms, folding the cross terms only when an argument is itself
complex so signed zeros survive; `format` applies the float format to each part, parentheses when
no type is given, and the width to the whole. `cmath` has `sqrt`, `exp`, `log`, `phase`, `polar`,
`rect`, the classifiers and constants.

Known limit, shared with the `math` module: transcendental functions use Go's `math`, whose
`cos`, `sin`, `pow`, `atan2`, `exp` and `log` can differ from glibc's in the last bit (`cos(pi/2)`
is `6.123233995736757e-17` here, `...766e-17` under CPython on glibc), so a program printing such
a result at full precision can differ. The fix is a correctly rounded port of those functions;
`sqrt`, `hypot` and the arithmetic are exact and match.

### 7.25 Python modules: user files and a frozen stdlib

(The standard library is files now, with only CPython's frozen modules frozen: §7.94.)

A module written in Python (a file beside the program, or one of the stdlib modules kept as Python
source in `internal/py/stdlib` and embedded in the binary) is compiled into the program's artifact
at compile time, so a `.wpy` carries everything it imports and the runtime never compiles. The
compiler walks the program for `import x` and `from x import ...` (at any depth), asks a loader for
each name's source (the program's directory first, then the frozen stdlib), and compiles each found
module once, transitively, as a module function: its body, with every global access compiled to
`OpPyModGet` / `OpPyModSet` / `OpPyModDel` (A, B as the global ops, C the module's index), in the
module function and in every function, lambda and class body nested in it. `Artifact.PyModules`
lists each module's name and function.

At run time a module index names one module object for the Runtime's life, so the global ops need
no reference to it: `import x` (or `from x import`) first looks in `PyModules`, then at the Go
modules (§7.10); the first import makes the module object (its dict starting with `__name__`),
records it before running the body (so circular imports see the partly built module, as CPython's
do), and calls the module function. A missing module dict name falls back to the builtins, as a
missing global does. Packages (`import a.b`) and relative imports are a later step. The module ops
are not lowered yet, so a module's functions run on the interpreter.

### 7.26 Function attributes

`f.x = v` on a function stores into a dict the Runtime keeps beside the function, in a map from the
function value (a `KFunc` index or a `KFn` cell) to its dict, which the collector marks; a function
constant has no cell of its own to hold one, and the side table changes no layout. Reads look there
after the computed attributes, except that an assigned `__name__`, `__qualname__`, `__doc__` or
`__module__` wins (as `functools.wraps` relies on), and `f.__dict__` is the dict. Two executions of
one `def` without defaults or a closure are the same `KFunc` value, so they share it, and a
function given an attribute lives as long as the Runtime: the deliberate simplifications of this
table, until a function constant gets a cell to hold its dict.

### 7.27 abc, and the hooks it needs

`abc` is a frozen module in Python (`ABCMeta`, `ABC`, `abstractmethod`, `register`,
`__subclasshook__`), on runtime hooks CPython also has: `isinstance` and `issubclass` call a
metaclass's `__instancecheck__` / `__subclasscheck__` (`type`'s own, the plain MRO test, is reachable
through `super()`); `property`, `classmethod` and `staticmethod` answer `__isabstractmethod__`
from their functions, and `__func__`, `fget`, `fset`, `fdel`, `__doc__`; a builtin type answers
`__mro__`, `__bases__`, `__module__` and `__dict__`, its dict holding its methods and the slot
dunders its values implement (`__len__`, `__getitem__`, `__add__`, ...), each a builtin that runs
the operation, so `list.__len__(x)` and `"__len__" in list.__dict__` behave as in CPython.

### 7.28 typing, PEP 560, and closures in comprehensions

`typing` is a frozen module in Python: `Any`, `Union`/`Optional` (with 3.12's reprs), the
`List`/`Dict`/... aliases and the abstract ones (`Iterable`, `Mapping`, ...) as objects with
`__getitem__`, `__instancecheck__` and `__mro_entries__`, `TypeVar`, `Generic` (through
`__class_getitem__`), `Protocol`, `NamedTuple` (class and call forms, over `collections.namedtuple`),
`TypedDict` (a dict at run time), `Literal`, `ClassVar`, `Final`, `cast`, `overload`,
`get_origin`, `get_args` and `get_type_hints` (the annotations as stored). Two runtime pieces carry
it: a class statement resolves its bases through `__mro_entries__` (PEP 560), recording the
originals as `__orig_bases__`; and `isinstance`/`issubclass` call `__instancecheck__` /
`__subclasscheck__` on any object whose type defines them, not only on classes.

A generator expression's targets are locals of its own function, so a closure in it captures them.
A list, set or dict comprehension compiles inline (§7.2) unless a function nested in it captures
one of its targets (a probe walk of its scope decides), when it compiles as a function called
with its first iterable's iterator, as every comprehension did before CPython 3.12, so the target
is a cell and `[lambda: i for i in range(3)]` late-binds as in CPython.

### 7.29 dataclasses and enum

Both are frozen modules in Python. `dataclasses` builds `__init__`, `__repr__`, `__eq__`, the order
methods, `__hash__` (CPython's rules on `eq`, `frozen` and `unsafe_hash`), frozen `__setattr__` /
`__delattr__`, and `__match_args__` from the class's `__annotations__`, as closures over the field
list instead of exec'd source, with CPython's argument errors; `field`, `fields`, `asdict`,
`astuple`, `replace`, `InitVar`, `KW_ONLY`, `ClassVar` exclusion, inherited fields and
`__post_init__` follow. `enum` is `EnumType` building the members in `__new__` from the namespace's
order (aliases, `auto`, `_generate_next_value_`, the functional API), with `__iter__`, `__len__`,
`__contains__`, `__getitem__`, `__members__` and the member-reassignment guard on the metaclass, and
`IntEnum`, `StrEnum`, `Flag` and `IntFlag`. They lean on runtime pieces CPython also has: a class
attribute assignment or deletion goes through the metaclass's `__setattr__` / `__delattr__`
(`type`'s own reachable through `super()`); `staticmethod`, `classmethod` and `property` are types;
`object.__format__`; and an int that `__hash__` returns is the hash when it fits 64 bits, hashed
again only when it does not.

### 7.30 Dotted imports, and modules part Go part Python

`import a.b` imports `a`, then `a.b`, sets `b` on `a` (as a package holds its submodule) and binds
`a`; `import a.b as c` and `from a.b import x` bind as CPython's do, and a frozen module may be
named `a.b.py`. A module whose core is Go and whose rest is Python is split: the Go module takes a
private name (`_functools`, `_collections`) and a frozen module of the public name imports from it
and adds the rest. `functools` adds `wraps`, `update_wrapper`, `cached_property`, `partialmethod` and
`singledispatch`, and its `lru_cache` wrappers answer `cache_info()`, `cache_clear()` and
`__wrapped__`; `collections` adds `ChainMap`, `UserDict`, `UserList` and `UserString`, and
`collections.abc` ports `_collections_abc` (the ABCs, their subclass hooks, the registrations of the
builtins, and the mixins a subclass inherits). For those hooks a builtin type's dict holds `__hash__`
None when its values are mutable, and the iterator, generator and callable types hold `__next__` and
`__call__`.

`os` is frozen Python holding what a sandboxed program may use: the names (`sep`, `linesep`,
`name`...), `getenv` over an empty `environ`, `fspath`, and `os.path` with `posixpath`'s pure
functions (`join`, `split`, `splitext`, `basename`, `dirname`, `normpath`, `relpath`,
`commonprefix`, `isabs`). A warp program sees no environment or file system through `os`: those
functions are absent rather than faked. `string` (constants, `capwords`, and `Template` with CPython's
placeholder rules and error positions) and `textwrap` (`TextWrapper`'s chunking and line filling,
hyphen breaks, `max_lines`, `dedent`, `indent`, `shorten`) are frozen Python too, written without
`re`.

### 7.31 __slots__, __prepare__, and builtin values' dunders

An instance of a class whose every class in the MRO declares `__slots__` takes only the slot names
(and has a `__dict__` only when `"__dict__"` is one): another attribute is CPython's
AttributeError, and `vars` / `__dict__` refuse. The slot values live in the instance dict, so an
unslotted subclass of a slotted class shows them in its `__dict__`, where CPython keeps them in
member descriptors: the deliberate simplification, until instances get slot storage. A metaclass's
`__prepare__` makes the namespace, the body's names assigned into it in order before the metaclass
is called. A builtin value's slot dunders bind (`(1).__add__(2)`, `[].__len__()`, `[].__hash__` is
None); `bytes.hex` takes `sep` and `bytes_per_sep`; `sys.platform` names the host OS as CPython does.

### 7.32 re

`re` is frozen Python implementing CPython's API (`Pattern`, `Match` with its reprs, `search`,
`match`, `fullmatch`, `findall`, `finditer`, `sub`/`subn` with `\g<name>` and `\N` templates or a
function, `split`, `escape`, the flags, `re.error`) on `_sre`, a Go module running the repository's
backtracking engine (`internal/regexp2`, .NET semantics, the closest to Python's): a pattern is
translated where Python spells things differently (`(?P<name>...)` becomes an unnamed group whose
number the module records, since the engine numbers named groups after the others; `(?P=name)` a
numbered reference; `\Z` the very end; `{,n}`; `\UXXXXXXXX`; the inline flags it lacks), compiled
once per pattern and flags (a second form anchored at the end serves `fullmatch`), and searched in
code points. 3.7's empty-match rules for `sub`, `finditer` and `split` are kept by the Python layer;
when a search must advance past an empty match and the engine's leftmost match is empty, the next
search starts one place on, which differs from CPython only for a pattern whose empty and non-empty
alternatives both match there. Bytes patterns are not supported yet.

### 7.33 ExceptionGroup and except*

`BaseExceptionGroup` and `ExceptionGroup` are builtin exception types (`ExceptionGroup` also a
`BaseExceptionGroup`, in its MRO before `Exception`) with CPython's construction checks and
promotion, `message`, `exceptions`, `split`, `subgroup`, `derive` (results keep the original's
traceback, cause, context and notes), and `add_note` on every exception. The parser desugars
`try`/`except*` into a plain `try` whose one handler runs the clauses through a hidden runtime
protocol (`__exceptstar_begin`, `_match`, `_matched`, `_raised`, `_end`): each clause gets the part
of what is left that its types match (a naked exception wrapped only when it matches), exceptions its
body raises are collected, a bare `raise` in a clause re-raises the group it matched, and the end is
CPython 3.12's `_PyExc_PrepReraiseStar` (re-raised parts projected back onto the original group's
structure, new ones combined with them, one result raised as itself). `break`, `continue` and
`return` in an `except*` block are the SyntaxError CPython gives. The builtin exception hierarchy is
now complete (`OSError` and its subclasses, `EOFError`, the `Warning` family...), with
`EnvironmentError` and `IOError` the aliases of `OSError` CPython keeps.

### 7.34 hashlib, base64, binascii, zlib and struct

Go modules on Go's standard library with frozen Python on top where CPython's API is Python:
`_hashlib` keeps no state (a hash object carries its Go hash's marshalled state, so `copy` is a
bytes copy and nothing is held beside the object) under `hashlib`'s md5, sha1, sha2 and sha3
constructors and `new`; `binascii` (hex, base64 with CPython's padding errors, crc32, its `Error`)
under `base64`'s b64/urlsafe/b32/b16 functions; `zlib` (crc32, adler32, compress, decompress), whose
compressed bytes are valid zlib but not byte-for-byte libz's; and `_struct` (every format code,
native sizes and alignment, half floats, CPython's range messages) under `struct`, whose `Struct`
and `struct.error` are Python.

### 7.35 fractions, statistics, and the small pure-Python modules

Frozen Python: `numbers` (the tower's ABCs, with int, float and complex registered; `ABCMeta` now
records each subclass so a registration on `Integral` answers for `Number`), `fractions` (CPython's
`Fraction`: parsing, exact arithmetic, the modular hash that agrees with int and float,
`limit_denominator`, rounding), `statistics` (exact sums over `Fraction` as CPython computes them,
so `mean`, `variance` and `stdev` give its digits), `fnmatch` (CPython's `translate`, atomic groups
and all), `shlex`, `pprint` (CPython's `PrettyPrinter` for the builtin containers, str and bytes),
`queue`, `warnings` (filters, the once/default/module registries, `catch_warnings`),
`weakref`, `hmac`, `secrets` and `uuid`.

Three are deliberate simplifications. `queue` has no thread to wait for, so a blocking get on an empty
queue or put on a full one raises `Empty` or `Full` at once instead of hanging. `warnings` has no
frames, so a warning prints as from `sys:1` (as CPython prints one whose stacklevel runs past the
stack) and filters see `__main__`. `weakref` is strong: the arena's collector has no weak
references, so a ref always returns its object, a proxy forwards to it, and the weak containers are
`dict` and `set`. Programs that use weak references for caches and back pointers run unchanged; ones
that wait for a referent to die do not see it happen. Real weak references are a collector change and
would be written up first.

Go additions: `_os.urandom` (host entropy, behind `os.urandom`, now posix.urandom (§7.49), which `secrets`, `uuid` and `hmac`
keys use), `gc` (`collect` returns 0 and `enable`/`disable` record a flag: the collector runs on the
memory budget's schedule, at safe points a builtin call is not), `_hashlib.compare_digest`
(constant time), `sys.modules` (a live dict each import enters), `bytes.translate`, `as_integer_ratio`
on int and float, `abs` through `__abs__`, a builtin type's static and class methods read through a
value (`'a'.maketrans`, `{}.fromkeys`), and one slot-dunder builtin per type instead of one per name,
so `frozenset.__repr__ is bytes.__repr__` is false as in CPython (pprint dispatches on it), with a
builtin type's attribute lookup taking each type's slot dunders before its base's.

### 7.36 types, builtins, atexit and the small modules

`types` names the builtin types warp models (`FunctionType`, `MethodType`, `ModuleType`,
`GenericAlias`, ...) and gives placeholder classes for the ones it does not (code, frame, traceback,
the descriptor kinds), which nothing is an instance of; `MethodType(func, obj)` and
`ModuleType(name, doc)` now construct, and `SimpleNamespace`, `MappingProxyType` (a read-only dict
subclass), `new_class` and `prepare_class` are Python. `builtins` is a Go module holding the builtin
functions, types and constants a global name reaches; it is a snapshot, so assigning
`builtins.name` does not rebind the global. `atexit` is Python; `Runtime.Run` calls its
`_run_exitfuncs` after the body ends normally or with a Python exception (not after an interrupt or a
resource limit), last registered first. `html.unescape` is Go's HTML5 entity decoder; `keyword`,
`reprlib`, `colorsys`, `graphlib` and `getopt` are CPython's Python. Also: `dict.update` takes
keywords, and a module's repr says built-in for a Go module, frozen for a compiled-in Python one,
nothing for one made by `ModuleType`.

### 7.37 time and datetime

The Go `time` module becomes `_time`: the clocks as before, plus broken-down local and UTC time in
the host's zone (Go's `time.Local`, the zone the JS engine's `Date` uses), `mktime`, and the zone
constants derived from January and July as CPython's `init_timezone` does. `time.py` is Python on
top: `struct_time` (a tuple subclass with the `tm_*` fields, `tm_zone` and `tm_gmtoff`),
`localtime`, `gmtime` (zone GMT, as glibc names it), `mktime`, `strftime` in the C locale with the
glibc directives, `asctime`, `ctime`, `strptime`.

`datetime` is CPython 3.12's pure-Python `_pydatetime.py`, vendored, with its error messages changed
to the C `_datetime`'s, since those are what a CPython program sees: the field range checks (`day is
out of range for month`, `year 0 is out of range`, `month must be in 1..12` without the value), the
naive/aware comparison and subtraction messages, timedelta's day-range message, `ordinal must be >=
1`, and `date value out of range` for arithmetic overflow. A few argument-type messages (a non-str
strftime format, a non-tzinfo `astimezone` argument) and `IsoCalendarDate`'s repr remain the
pure-Python ones. `_strptime` is warp's: the format compiled to one regular expression in the C
locale, then CPython's field resolution (two-digit years, %U/%W and ISO weeks, 12-hour clocks, %z
with colons and fractions, %Z against UTC, GMT and the host's zone names).

Runtime fixes found on the way: `tuple.index` and `tuple.count`, `index`'s start and stop on lists
and tuples, and the sequence-repeat message (`can't multiply sequence by non-int of type 'float'`)
for `*` and `*=`.

### 7.38 Tracebacks, frames and sys.exc_info

**Line tables.** The compiler records, per function, `PyFunc.Lines` (ascending `{IP, line}` rows: the
instructions from IP to the next row were compiled from that source line, one row per statement and
per expression line change), `PyFunc.FirstLine` (the `def` or module line), and on a module function
`PyFunc.File` (`<frozen name>` for the frozen stdlib, the module's file name otherwise). Like the
rest of `PyFunc` they ride in the artifact's meta section; JS artifacts are unchanged.

**Frame pcs.** Each `activeFrame` gains `pc`: the interpreter stores the current instruction index in
the top frame before it runs the instruction, so a caller's frame holds the pc of its call while a
callee runs. A native frame has no pc; it reports its function's first line.

**Tracebacks, built as the exception unwinds** (CPython's `PyTraceBack_Here`): when `exec` returns a
Python error, `runFrom` appends `{function, line}` for its frame to the `PyError`, innermost first,
so a raise pays for the frames it actually unwinds, not for the stack's depth. When the error becomes
an exception object (it is caught, or `__traceback__` is read), the pending entries become
`traceback` objects chained in front of the exception's existing chain. A `raise e` therefore
extends `e`'s traceback, as in CPython. A bare `raise` does not record its own frame a second time.

**Layout.** The exception cell grows from 80 to 96 bytes: type | args | cause | context | dict |
traceback. `traceback`, `frame` and `code` objects are ordinary instances of three runtime-made
classes (no new kinds or tags): a traceback has `tb_frame`, `tb_lineno`, `tb_lasti` and `tb_next`;
a frame has `f_code`, `f_lineno`, `f_globals`, `f_locals` and `f_back`; a code object has
`co_name`, `co_qualname`, `co_filename` and `co_firstlineno` (a function's `__code__` is one too).
A traceback's frames hold an empty `f_locals` and `f_back` None (their registers are gone by the
time anyone looks). `sys._getframe(depth)` builds live frames for the running stack, with `f_back`
chained and `f_locals` read from the interpreter registers that `PyFunc.Locals` names.

**sys.exc_info and sys.exception.** `PyFunc.Handlers` lists each except clause's pc range and the
register its exception is in. `sys.exc_info()` walks the frames from the top and answers the first
interpreter frame whose pc lies in a range: the innermost except block being executed, across calls,
as CPython defines it. A native frame is skipped, so code that calls `sys.exc_info()` from a
natively compiled except block sees the next enclosing one. Functions that call it directly are
rare, and the function that names `sys.exc_info` itself runs on whatever tier it likes, since the
answer comes from its callers' frames.

**Printing.** An uncaught exception prints CPython's form: `Traceback (most recent call last):`,
then `File "...", line N, in name` and the stripped source line for each entry (the program's source
from the artifact, a frozen module's from the embedded stdlib, nothing for a file warp cannot see),
then the chained causes and contexts with CPython's separators. The column carets CPython 3.11+
prints under the failing expression are not reproduced. The `traceback` module (frozen Python) works
on these objects: `format_exception`, `print_exc`, `format_exc`, `extract_tb`, `format_tb`,
`walk_tb`, `TracebackException`, `FrameSummary`, `StackSummary`.

**Root hygiene found on the way.** The collector's dict walk held every key and value it read in
`r.roots` and never dropped them, so under GC stress a deep recursion grew the roots by the live
dict entries at every level (quadratic: `exceptions.py` took 584s). `collect` now restores the roots
length when it ends, and a caught exception's handler drops what building its traceback held once
the exception is in its register.

### 7.39 Packages and relative imports

A package is the module its `__init__` file defines: the compiler asks the loader for `name`, then
for `name.__init__`, and marks the module function `PyFunc.Package`. The loaders map a dotted name
to a path (`a.b` is `a/b.py`, `a.__init__` is `a/__init__.py`) after trying the flat file
(`os.path.py`), so the frozen stdlib can hold packages as directories. Relative imports are resolved
at compile time, before a module's imports are collected: a module's base is itself when it is a
package and its parent otherwise, each extra dot climbs one level, and the import becomes an absolute
one. A relative import in the program itself is a compile error (CPython raises the same message,
`attempted relative import with no known parent package`, at run time). `from m import x` also
compiles `m.x` when that is a module, and at run time a missing attribute of a module falls back to
importing the submodule, as CPython's `from package import submodule` does. A compiled-in module gets
`__package__`, a package `__path__` (its directory, relative), and a module outside the frozen stdlib
`__file__`.

### 7.40 unittest, difflib and argparse

CPython 3.12's `unittest` package (its core: `case`, `suite`, `loader`, `result`, `runner`, `main`,
`util`, `signals`, `_log`; not `mock` or `async_case`), `difflib` and `argparse` are vendored
unmodified, the package as a directory in the frozen stdlib (embedded with `all:` so `__init__.py`
is included). They need small frozen modules: `gettext` without catalogs (every lookup returns its
message, as CPython does with none installed), `signal` (handlers recorded, never run by the OS:
a warp program receives no signals), and `shutil`'s pure parts with `get_terminal_size` at the
no-terminal fallback, 80 columns. A test run's output equals CPython's except the column carets and
the timing.

Runtime gaps closed for them: `__import__`; `__main__` as a module whose namespace is the program's
globals, in `sys.modules` from the start; `super(type, obj)`; `SystemExit.code`; the common `sys`
attributes (`warnoptions`, `path`, `flags`, `implementation`, `float_info`, `hexversion`, the
encoding queries); `iter()` raising for an instance with neither `__iter__` nor `__getitem__`; a
bound method reading its function's attributes (unittest's decorators mark functions);
`StringIO.flush`; a module compiled twice when its parent's imports reached it first; and a `with`
statement re-raising an exception `__exit__` did not suppress without recording its frame again,
`__exit__` receiving the exception's traceback.

### 7.41 logging, threading and string.Formatter

`logging` is CPython 3.12's package `__init__`, vendored unmodified (not `handlers` or `config`).
`threading` is warp's for a program with one thread: locks, conditions, events, semaphores and
barriers keep their state but never wait (an acquire or wait only another thread could satisfy
raises RuntimeError rather than hanging, or returns False when it has a timeout or is
non-blocking), and `Thread.start` runs its target to completion before returning, so starting and
joining workers runs them in order. `string.Template` is now CPython's (its pattern compiled with
`re` in `__init_subclass__`), and `string.Formatter` is CPython's with the two C helpers it uses
(`formatter_parser`, `formatter_field_name_split`) written in Python. `os` gains `getpid` (the
host's), `getcwd` (`/`: a warp program has no working directory) and `register_at_fork` (nothing
forks); `os.path` gains `abspath`.

Runtime: a class body's `__init_subclass__` and `__class_getitem__` become classmethods as
`type.__new__` makes them, and the functions inside a classmethod, staticmethod or property are
registered with their class, so zero-argument `super()` works in them.

### 7.42 Classes in functions, dict views, csv, calendar, decimal

**Classes inside functions.** A class body is a function with its own scope; it now takes part in
free-variable resolution like any other: a name it reads and does not assign, bound in an enclosing
function, is a free variable of the body, and the body passes on the cells its methods need. A name
the body assigns keeps CPython's class rule (namespace, then globals), even when a method captures an
enclosing variable of the same name. The body is created as a closure when it has free variables.

**Layout.** The class cell grows from 88 to 104 bytes: a `__qualname__` slot at 88. The compiler
puts each class's qualified name (`f.<locals>.C`, `Outer.Inner`) in its namespace, and class
creation moves it into the slot, as `type.__new__` does, so it is not in `__dict__`; reprs,
`__qualname__` and exception reports use it. Default reprs now carry CPython's ` at 0x…` (the
hex of `id`), so programs that strip addresses see the same text.

**Dict views.** `keys()`, `values()` and `items()` return live views: a new kind `KDictView` (0xAD)
on a `TagDictView` cell (0xA3: the dict and a mode). They iterate, reverse and count the dict as it
is, test membership, repr as `dict_keys([...])`, and keys and items views are set-like (comparisons
and `| & - ^` treat them as sets of their elements, with any iterable on the other side; they are
unhashable). `mapping` returns the dict itself, not a read-only proxy. `collections.abc` gains
`MappingView`, `KeysView`, `ValuesView` and `ItemsView` (Mapping's mixins return them), with the view
types registered.

**Modules.** `csv` is CPython's over `_csv`, whose C reader state machine and writer are ported to
Python. `calendar`, `decimal` and `_pydecimal` (the pure-Python decimal) are CPython's, vendored
unmodified. `locale` is the C locale only (`setlocale` accepts C, POSIX and "", which selects C),
`contextvars` has one context that `Context.run` swaps, and `enum` gains `global_enum`. Also
`sys.hash_info`, the sequence protocol for iterating instances (`__getitem__` until IndexError, a
builtin base's own items), and `re` dropping a verbose pattern's whitespace and comments before it
numbers groups.

### 7.43 inspect, function introspection and partial

**Function annotations** are kept now: the parser records each annotated parameter in signature
order and the `->` annotation (as source text under `from __future__ import annotations`), the scope
walk visits them in the enclosing scope, and `def` evaluates them after the defaults and sets
`__annotations__` before the decorators run, as CPython does. They live in a side table beside the
attribute dicts (`funcAnns`), so they are not in the function's `__dict__`; an unannotated function
gets an empty dict on first read. Functions also answer `__defaults__`, `__kwdefaults__`,
`__closure__`, `__globals__` and `__type_params__`, and code objects `co_argcount`,
`co_posonlyargcount`, `co_kwonlyargcount`, `co_varnames` (the parameters, then the other locals),
`co_nlocals`, `co_flags` (CPython's flag bits) and `co_freevars` (`co_cellvars` is empty: cells are
not recorded per function).

**inspect** is a reduced module: CPython's `Parameter`, `BoundArguments`, `Signature` and
`getcallargs` verbatim, with its own predicates, `getmembers`, `getdoc`/`cleandoc`, source lookup
through `linecache` (a def or class block found by indentation rather than by tokenizing), frames
and stack, `get_annotations`, `getfullargspec`, and signatures built from code objects, defaults
and annotations (bound methods, partials, classes through `__init__`/`__new__`, `__signature__`,
`__wrapped__`). Builtins carry no text signatures here, so `signature(len)` raises ValueError where
CPython answers `(obj, /)`.

**functools.partial** is a type now (hidden, named `functools.partial`): `isinstance` works,
`func`, `args` and `keywords` read back, it reprs as CPython's, and `callable()` agrees with the
call path for it and the other callable objects. `enum` honours an enum class's own `__new__` for
making members (`_value_` falls back to the value when `__new__` does not set it).

### 7.44 Python values on the shared cell layouts

The arena, the collector's sweep, visa and the compile primitive were always shared. The cell layouts
were not: increments 1-5 gave Python its own string, list, dict, object, function, closure and
generator cells (`internal/py/model`), beside JS cells that already serve the same purposes and that
the existing visa lowering helpers (element loads, property inline caches, Map/Set probes, string
folds, function-cell reads) already read. That duplicated work, kept Python off every one of those
fast paths, and left per-function state in four Go maps the native tier cannot reach. This section
moves Python onto the JS layouts in `internal/value`. Python keeps its own semantics: what is shared
is the memory shape, and therefore every helper that reads it.

The split, stated once: there is one visa instruction set; bytecode is a shared core plus each
language's own ops; arena code is shared. Arena code means the cell layouts, the routines that
allocate, read, grow and trace those cells, and the visa sequences that read them. It lives in shared
packages that neither engine owns, and a language's runtime calls it rather than keeping a copy.

**Mapping.**

| Python value | Today | Shared layout |
| --- | --- | --- |
| str | `KStr` / `TagStr` | `KindString` on `TagString` (WTF-8, the ASCII Aux flag); `TagConsString` for concatenation. Code-point indexing is a byte load when the ASCII flag is set, a decode otherwise |
| int beyond the small range | `KBig` / `TagBig` | `KindBigInt` on `TagBigInt` |
| bool | `KBool` | `KindBool` |
| function, closure | `KFunc`, `KFn` / `TagFunction`, Go maps | an object cell (`FuncObjBodySize`) whose internal ref is a `TagFuncCell`: target = function index, `FuncHomeOff` = the defining class (zero-argument `super()`), `FuncUpvalsOff` = the closure's box array. Attributes and `__annotations__` are properties of the function object; defaults are internal slots. Every function value is such an object (a module-level def's is made once at load) |
| closure cell | `KCell` / `TagCell`, cells tuple | `KindBox` on `TagValueBox`, `TagUpvals` |
| list | `KList` / `TagList` | an object cell whose internal ref is `TagElements` (dense slots, the packed-float format) |
| tuple | `KTuple` / `TagTuple` | `TagElements` behind an object cell, marked immutable |
| dict | `KDict` / `TagDict` | an object cell whose internal ref is `TagMapTable` (insertion-ordered, deterministic) |
| set, frozenset | `KSet` / `TagSet` (setobject.c port) | `TagSetTable`, iterated in CPython's set order; see below |
| instance | `KObj` / `TagObject` (class, dict) | a `TagObject` cell: proto = the class, attributes as properties (the shape and inline-cache machinery), `__dict__` a view of them |
| class | `KClass` | an object cell whose internal ref holds the MRO, bases, name, qualname and metaclass |
| generator, coroutine | `KGen` / `TagGen` | `TagGenerator` and a `TagFrame` window |
| module | `KModule` | an object cell; its globals are properties |

No language owns a layout. A value with no existing layout (complex, slices, bytes unless
`TagArrayBuffer` fits, the exception cell with its traceback slot, dict views, the itertools objects)
gets one added to the shared arena code, with its tracing, beside the others, where either language
can use it; `internal/py/model`'s cell tags go away. The same holds for every later addition from
either language.

**Kinds.** Where a layout is shared, Python uses the JS kind number for it (`KindString`,
`KindBigInt`, `KindBool`, `KindObject`, `KindBox`), so a guard a shared helper emits means the same
thing in either language. A Python object's Python type is read from its cell (internal tag, then
proto), not from a Python-only kind. Kinds are shared the same way layouts are: the value kinds live
with the layouts, and a kind either language needs (the small int, None, a float that must stay
distinct from an int) is added there once.

**Tracing and the cell routines.** The JS collector's per-tag tracing (`markReachable` and its
helpers in `internal/vm`) and the routines that build and grow these cells (object property storage,
elements, the map and set tables, strings, bigints, function cells) move out of `internal/vm` into
the shared arena packages, keyed by cell tag, so one routine traces or grows an object cell, its
extension chain, an elements vector or a map table, whichever language allocated it. Each engine
keeps its own roots.

**Semantics on top of the shared shapes.**
- Set iteration order is observable, and CPython's is not insertion order. The set table keeps the
  shared layout and probe sequence; CPython's order comes from the hash, as setobject.c gives it.
  If that cannot be had on `TagSetTable`, sets stay the one exception, written up with the
  measurement.
- `__dict__` of an instance is a live view of its properties, so assignment through it and through
  the attribute are the same store.
- A tuple's elements vector is never written after it is built; nothing hands it to code that
  mutates.

**Step 1, as built: functions, closures, the constant pool, the tracer.**
- `internal/heap` holds the shared arena code taken out of `internal/vm`: the intern table, object
  property storage (entries, extension blocks, the property hash index, append and own-entry
  cores), the layout reads of accessors, elements, array dicts, map and set tables, ropes and
  promises, and the per-tag tracer. The VM keeps one-line wrappers under its old names and its JS
  protector hooks (global gens, for-of epochs, iterator watches) around the shared cores; the tracer
  calls back into the VM only for generator frames and the SharedArrayBuffer census, and into a
  runtime's own marker for kinds no shared layout describes.
- A Python function is `KindFunction` on an object cell whose internal `TagFuncCell` runs artifact
  function fi (`FuncKindJS`: an artifact function index, whichever language). Its defaults,
  attribute dict, annotations and code object are private properties of the object. A closure's
  cells are `KindBox` value boxes in the cell's upvalue array, and the function's `ClosureReg` holds
  the running function object. Python sees a box as a `cell` object (`__closure__`,
  `cell_contents`).
- Zero-argument `super()` is CPython's: a method that calls it or names `__class__` closes over the
  class body's implicit `__class__` cell, which the body hands class creation as `__classcell__` and
  class creation fills with the class. The per-function Go maps (attributes, annotations, defining
  class, code objects) are gone.
- The constant pool is a `TagConsts` cell; a function constant is resolved at load to a function
  object, and native code loads it, and a constant global's function, with `OpStrConst`.
- The random generator's state is an elements cell of int slots.

**Step 2: strings.** A Python `str` is `KindString` on a `TagString` cell (its WTF-8 bytes, the
same cell a JS string uses, so a lone surrogate round-trips), and a string constant is
`KindStringConst`. `bytes` keeps its own kind on the same leaf layout. Python never builds a rope
(`TagConsString`); its readers assume a flat cell, so a value crossing from JS must be flattened
first. The builtin method tables are keyed by typed structs: a shared kind is an untyped
constant, which an `any` key would store as `int` and never match.

**Step 3: big integers.** An int outside the small range is `KindBigInt` on a `TagBigInt` cell
(sign, length, big-endian magnitude), read and built by `heap.ReadBigInt` / `heap.NewBigInt`, the
same routines the JS BigInt uses; a literal is `KindBigIntConst` into the artifact's BigInts pool.
Python's own limb layout is gone. Python keeps the invariant that `KindBigInt` never holds a value in
the small range (`newBig` normalizes), so a JS BigInt crossing over must be normalized first. If
limb storage measures faster for arithmetic, it replaces the shared layout for both languages.

**Step 4: tuples and lists.** A tuple is a bare `TagElements` cell (length = capacity). A list is
a JS array's shape: a `TagObject` cell with no direct properties (body `ObjEntriesOff`, which
`DirectCap` reads as zero) whose internal cell is its elements, replaced by a larger cell on growth
so the list's identity is stable. Python stamps every elements cell `ElemFmtHoley` (it holds
arbitrary values, never the plain-number-only packed form) and keeps the 16-byte cell contract:
the slack `[length, capacity)` holds holes, written on birth (`heap.NewElements`) and whenever a
list shrinks. The shared tracer marks both: a list as an object, a tuple through `Tracer.MarkCell`;
the Python collector now queues shared-layout values on the tracer and drains it between its own
work items (`Tracer.Drain`) rather than recursing into it.

**Step 5: dicts.** A dict is a Map's shape: a `TagObject` cell with no direct properties whose
internal cell is a `TagMapTable` (the ordered hash table: buckets, insertion-ordered entries,
collision chains). The table code moves into `internal/heap` (`HtGeometry`, `NewHashTable`, the
bucket, chain and entry accessors, `HtLink`), and the JS Map, Set, WeakMap and WeakSet use it
through their old names. The layout gains stored hashes, encoded in the entry stride so the 20-byte
header the `Map.get` fold reads stays put: 16 is a key, 32 a key and value (both as before), 24 a key
and hash, 40 a key, value and hash. Python needs the stored hash because CPython never calls
`__hash__` again when a table regrows, and compares hashes before it calls `__eq__`; both are
observable. A dict uses stride 40, and its lookup walks the chain comparing the stored hash first,
then `__eq__`, restarting when that `__eq__` replaced the table or the entry. Deletion leaves a hole,
as a JS Map's does. A dict regrows by compaction (`heap.HtCompact`: live entries in order, buckets
rebuilt from the stored hashes) rather than the JS Map's verbatim copy, because a JS Map iterator
holds an entry index across mutations and a Python dict iterator does not (it fails on a size change
instead).

**Step 6 design: instances.** An instance becomes a JS object: a `TagObject` cell of `ObjBodySize`
whose attributes are ordinary property entries (interned string names, writable, enumerable,
configurable), stored, found, appended and deleted by the shared code, so they gain the hidden
classes (shapes) when those land and the JIT's property primitives work on them unchanged.

- *Type and builtin base.* The first two direct entries are private properties written at birth:
  entry 0 holds the class, entry 1 the builtin base value (`None` for a plain object). They are never
  deleted, so they stay at fixed offsets and `type(x)` is one load. When classes become object cells
  (step 6b), the class also goes in `ObjProtoOff`, so a hidden class is per class.
- *`__dict__`.* CPython's dict of an instance is a real dict (its own identity, any key type,
  replaceable). It is materialized on first use, as CPython 3.11+ does for managed dicts: a dict
  object whose internal cell is the instance's object cell (a `TagObject` internal tag, which the
  tracer follows) rather than a table, so it reads and writes the instance's own entries. The
  instance remembers it in a private property, so `x.__dict__ is x.__dict__`.
- *A dict's storage, by its internal cell:* a `TagMapTable` (an ordinary dict), a `TagObject` (the
  entries of that object), or none (the cell's own entries). Every dict operation dispatches on
  that, and an instance used as a mapping is the third case.
- *Leaving the entries.* Two things move an instance's attributes into a table: a non-str key stored
  through its `__dict__` (the dict converts to a table holding the entries plus the key, and the
  instance's internal cell is pointed at the dict), and `x.__dict__ = d` (a materialized dict is
  first detached into a table of its own, as CPython's is; then the instance's internal cell is
  pointed at `d` and its entries are dropped). Attribute access follows the internal cell, so the
  instance then reads through the dict. `x.__dict__ = x.__dict__` is a no-op.
- *Shared code it needs.* The entry delete (the order-preserving shift, or the tombstone and
  compaction of a hash-indexed object) moves from `vm.deleteProp` into `heap`, which keeps the JS
  exotic cases and protector hooks around it; positional entry access for iteration
  (`heap.EntryAt`) is new.
- Exceptions (`KExc`) take the same layout, their fixed fields as further reserved leading entries.

*As built (6a, plain instances).* As above, with these details. `x.__dict__ = v` accepts a dict or
an instance of a dict subclass; the instance then reads through that dict, and when `v` is a
subclass instance it is also remembered (in the private `__dict__` entry), so `x.__dict__ is v`
holds for the `self.__dict__ = self` idiom. `x.__class__ = C` is CPython's: `C` must be a class with
the same builtin base and the same slots, else the CPython TypeError. Python reads its entries raw
(`heap.EntryRaw`), never through `EntryValue`, because a Python value can itself be a `KindBox` (a
closure cell) that `EntryValue` would dereference. `heap.LookupPropKey` finds an interned name
without interning it, so a lookup of an unknown key allocates nothing. An object cell with fewer
than `FuncDirectProps` direct entries (the list and dict cells) must never be given properties:
`ForEachEntry` and `AppendSlot` take the first three entries as direct without reading the cell's
size.

*As built (6b, classes).* A class is a `TagObject` cell whose namespace is its property entries,
copied from the class body's namespace as `type.__new__` copies it (so a `__prepare__` mapping kept
by the metaclass no longer aliases the class), with `__qualname__` and `__classcell__` removed from
the copy. Six private leading entries hold the metaclass, the instance layout (the builtin base
id), name, qualname, bases and MRO at fixed offsets. A class is its own mapping (`clsDict` is the
class cell), so lookups use the same dict operations, and a non-str key moves the namespace to a
table as an instance's does. An instance's `ObjProtoOff` is its class cell, kept current by
`__class__` assignment, so the hidden classes (shapes) will be per class. `C.__dict__`, `vars(C)`
and a builtin type's `__dict__` are a `mappingproxy`: a new builtin type (kind `KProxy`) whose cell
is a value box holding the mapping, a live read-only view as CPython's is. Reads, iteration, `len`,
`in`, `==`, `str`, hashing and `|` go to the mapping; `repr` wraps it; stores and deletes raise
CPython's TypeError; `types.MappingProxyType` is the type itself. `dict.update` (and so `dict(m)`)
now takes any argument that has `keys()` through it, as CPython's does. Moving the class contents
exposed three values the Python collector never rooted: functools' `CacheInfo` class, the imported
compiled-in module objects and the extra-globals dict, all held only in Go fields.

*As built (6c, exceptions).* An exception is a `TagObject` cell like an instance: six private
leading entries hold its class, args, cause, context, traceback and `__suppress_context__` (the C
members CPython keeps outside `__dict__`), and its other entries are its attributes, so `vars(e)`,
`e.__dict__` (materialized, assignable) and `__class__` assignment behave as an instance's. The
setters check as CPython's do: a cause or context must be None or an exception, a traceback None or
a traceback object, `__suppress_context__` a bool. `__notes__` is an ordinary attribute, as in
CPython. Two raw writes into the old cell (the implicit context and the traceback chain) were
corrupting the new entry block; every exception field now goes through `excField`/`setExcField`.

**Step 7: sets.** A Python set iterates in CPython's slot order (`{3, 1, 2}` prints `{1, 2, 3}`),
which an insertion-ordered table cannot give, so the shared code gains a layout: `TagProbeTable`
(tag 73; 66-72 are the shape tags), CPython's open-addressed set table. A 16-byte header
(used, fill, mask, pop finger) is followed by entries of a stored hash and a key; a free entry's key
is the shared hole value, never used when its hash is 0 and a dummy when its hash is all ones, so
the tracer marks every key that is not a hole and no language's zero value can be mistaken for a
free entry. `heap` allocates it with every key a hole and reads and writes entries. A set or
frozenset is an object cell whose internal cell is the table, repointed on resize (the pop finger
carried over). Probing, resizing and the set algebra stay the CPython port they were, and a lookup
or insert whose `__eq__` changed the set now starts over, as CPython's does: without that, a
mutation during the comparison left the probe walking a stale table forever.

**Step 8a: generators.** A generator or coroutine is an object cell whose internal cell is the
shared `TagGenerator` (state, resume pc, function index, frame, handler stack and depth). Its
registers live in a `TagFrame`, the cell JS parks a generator's frame in (a frame header and a cell
header are both 8 bytes, so the stack-frame slot accessors read it unchanged), with the function
object in the slot after the registers as JS keeps its frame metadata there; its handlers are
`TagHandlers` records (catch pc and bind register). The shared state enum gains `GenSuspendedFrom`
for a suspension inside `yield from`. Each runtime marks its own parked frames through the tracer's
`TagGenerator` hook, since only it knows a frame's register count. Python still copies the
registers onto a stack frame at resume and back at yield, which native code needs.

**Step 8b: modules and the program's globals.** A module is an object cell whose two private
leading entries hold its name and its dict (for the program's own module, the globals view); its
namespace stays a real dict, because a module's `__dict__` is the globals its functions run with.
The program's globals table is an elements cell with a slot per name of the artifact's strings,
an unbound name a hole there; `globalAt`/`setGlobalAt` translate the hole to the zero Value the
interpreter tests for unbound.

**Step 9a: bytearray.** A bytearray is a JS ArrayBuffer's shape: an object cell whose internal
cell is a resizable `TagArrayBuffer` (byte length, flags, max byte length as the room, inline
bytes), replaced by one with at least twice the room when it outgrows it. The `KFn`/`KCell` kinds
and their cells, unused since step 1, are gone.

**Step 9b: records.** Python's remaining small cells (the iterator variants, range, the
itertools iterators, partial/lru_cache/cmp_to_key/operator callables, slice, complex, generic
alias and union, dict views, bound methods and super, and the three descriptors) are records: a
fixed-length elements cell holding only Values, element 0 the record's variant (`model.Rec*`) and
the rest its fields, a raw integer field an int Value. A record may hold nothing but Values
because the tracer pushes every element. The tracer marks a record as it marks a tuple, so the
Python collector no longer has a work list of its own: its root marking hands every value to the
shared tracer and drains it once. With this step the Python runtime allocates no cell tag of its
own; every Python value is on a layout in `internal/value`.

A forward or reverse iterator (`RecIter`, `RecRevIter`) is (sequence, position). Over a dict or one
of its views it holds two more fields, as dictiterobject does: the dict's size when it began (-1 once
a change was seen, so the RuntimeError repeats) and the items left, so a dict that changed size
raises "dictionary changed size during iteration" and one whose keys were replaced under the same
size "dictionary keys changed during iteration". A set iterator keeps the set's size in its
position's high half.

**Order of work**, one gated commit each, each making `pylower` call the existing helpers for
the layout it moves: functions and closures (removing the Go maps), strings, bigints, lists and
tuples, dicts, instances and classes, sets, generators and modules. The traceback, frame and code
objects follow the instances.

### 7.45 Weak references

The stdlib's weakref was an emulation with strong references; it becomes CPython's, on the JS
FinalizationRegistry's machinery.

- A Python weak reference (`weakref.ref`, kind `KWeakRef`) is a `TagFinRegistry` cell with one
  record: the callback in the registry's callback slot (traced), the referent in the record's target
  (weak), the cached hash in its held value (traced; unset until the reference is first hashed).
  Every cell is on the runtime's weak list through the registry's next link, as a JS registry is on
  the VM's.
- The weak pass, which runs between marking and the sweep, moves from `vm.finRegWeakPass` into
  `internal/heap` and serves both: it drops dead cells from a weak list, sets each record whose target
  went unmarked to undefined (so nothing names the cell the sweep frees) and counts it pending.
- After a Python collection, at the safe point that ran it, each pending reference that has a
  callback is called with the reference, in weak-list order; an exception in a callback is reported as
  unraisable on stderr ("Exception ignored in: ..."), as CPython does. A reference whose own cell died
  is off the list and its callback never runs, as in CPython.
- `gc.collect()` runs a collection and the callbacks. It returns 0: CPython's count is of cyclic
  garbage only (reference counting frees the rest), which a tracing collector does not tell apart,
  and code that frees acyclic garbage sees 0 from CPython too.
- `ref(obj)` accepts what CPython accepts (instances of classes with a `__dict__` or a
  `__weakref__` slot, classes, functions, builtin functions and bound methods, sets, frozensets,
  generators, coroutines, modules, partials) and raises CPython's TypeError for the rest. A reference
  calls to its referent or None; it hashes as its referent (cached, so a dead reference hashed before
  keeps its hash and one not hashed raises "weak object has gone away"), compares by referent while
  both are alive and by identity otherwise, and prints as CPython's.
- `ReferenceType` can be subclassed (CPython's `KeyedRef`, `WeakMethod`): an instance carries the
  reference as its builtin base value. `getweakrefcount` and `getweakrefs` scan the weak list.
- weakref.py and _weakrefset.py are CPython's (vendored, the `_weakref` and `_collections_abc`
  imports adjusted); `proxy` returns the two proxy types (`_weakrefproxy`, ours), which forward every
  operation and raise ReferenceError once the referent is gone. A class's own `__getattribute__` now
  runs for every attribute read, which the proxies need and CPython does for any class.

*Precise frame roots.* A weak reference is only as good as the collector's idea of what is live,
and an interpreter frame used to root every register, so a value left in a temporary after its last
use (an argument just passed, a call's result register before it is overwritten) outlived its last
reference. Three things make the roots CPython's:

- The compiler allocates temporaries stack-like, so at each instruction every register at or above
  its allocation pointer is a dead temporary. It records that bound per instruction
  (`PyFunc.LiveRegs`), raised to cover a call's argument region and destination and, through an
  except clause, the clause's exception register (sys.exception() and an implicit `__context__`
  read it). The collector roots only the registers below the bound at each frame's pc, and unbinds
  the ones above it: a dead register keeps no ref that a later scan (a frame whose bound grows
  again, a generator's parked frame, which is still marked whole) could follow to a freed cell.
- A call unbinds its argument region when it returns, and a call into a temporary unbinds that
  temporary first (a local destination keeps its value if the call raises, as in CPython).
- Checked by poisoning: a debug build that overwrote every register above the bound before each
  instruction and failed on reading one ran the whole Python suite clean, after the except-clause
  rule above was added for the one real read it found.

Locals stay rooted until they are deleted or the frame ends, as in CPython.

*JS WeakRef.* A JS WeakRef was strong (allowed, since collection is unobservable to the spec's
tests); it now uses the same machinery. Its internal cell is a one-record `TagFinRegistry` cell with
no callback, on a weak list of its own that the same pass settles, and its target is put on the VM's
kept list (AddToKeptObjects) when it is created or dereferenced, a root until ClearKeptObjects runs
after the main script and after each job. The `[[WeakRefTarget]]` private slot stays as the brand,
which FinalizationRegistry's brand check now refuses. JS frames and the host-call argument area are
still rooted conservatively, so a dropped target can outlive its job by a while.

Unlike CPython, an object is not freed when its last strong reference goes, only at the next
collection, so a callback runs then, not at `del`. Code that tests for collection the portable way
(calling `gc.collect()` first, as CPython's own test suite does for PyPy) sees CPython's results.

### 7.46 Threads

threading was a one-thread emulation: `Thread.start` ran the target to completion, and a lock that
could only be released by another thread raised instead of waiting. It becomes CPython's, on real
threads that share the one arena under a global interpreter lock.

JS already runs code concurrently in the same way: an agent is a VM on its own goroutine, and what
agents share (a SharedArrayBuffer's store, the Atomics waiter lists) is Go state behind a mutex,
reached from the arena through a handle and waited on through channels (sabstore.go, waiter.go). JS
agents share no arena, so they need no lock around it. Python threads share every object, so they
share the arena, and a lock decides which one touches it.

- *A thread is a goroutine.* `_thread.start_new_thread` starts one, which takes the GIL and calls
  the function. The calling goroutine is the main thread. Calls recurse on the Go stack, so each
  thread needs a Go stack of its own, which a goroutine provides.
- *Per-thread state is swapped, as CPython swaps its thread state.* The per-thread state is the
  frame stack, the list of live calls (`r.frames`, which also gives sys.exc_info and
  sys._getframe) and the held values (`r.roots`). A thread installs its own on taking the GIL and
  saves them on dropping it, so every other line of the runtime keeps reading `r.frames` and
  `r.roots`.
- *Each thread has a frame stack in the arena.* The main thread's is the arena's own stack region.
  Another thread's is a `TagStack` cell (a new shared tag, a leaf to the tracer) of
  `threading.stack_size()` bytes, MaxStack/8 by default, allocated when the thread starts and
  counted against the memory cap like any cell. `mem.Stack` is a stack's region and pointer;
  `SwitchStack` installs one by rewriting HdrStackSP and HdrStackLimit, which Go and native code
  both push through, so the switch covers both tiers. The goroutine's own Go stack carries only
  control flow, as the main thread's does: every value Go code keeps across a call is in `roots`.
- *The GIL* is a Go mutex with a waiter count and a switch request. A thread drops it at the same
  safe points that already poll for an interrupt (each back edge and each call in the interpreter,
  the yield exit of a native loop) when another thread has asked for it. A thread waiting longer
  than the switch interval (5 ms, `sys.setswitchinterval`) asks. A thread that dropped the GIL on a
  request waits until another thread has taken it before asking for it back, as CPython's forced
  switching does, so the one that asked runs.
- *Native loops switch through the existing yield exit.* A request also stores Go's preemption
  value into the running goroutine's stack guard, as `RequestInterrupt` does (`mem.PreemptRunner`,
  split out of it). A native back edge then takes its yield exit, where the runtime drops the GIL.
  No header word or generated code changes. Only the GIL holder enters native code, so
  HdrGPreempt names the holder's goroutine. A thread clears the word when its goroutine ends, so it
  never names a finished goroutine.
- *Blocking releases the GIL:* lock waits, `time.sleep`, joins and blocking reads of stdin. The
  wait happens in Go with the thread's state saved, and the GIL is taken back before Python runs
  again.
- *A lock's state is in the arena:* a record (`RecLock`: locked flag; `RecRLock`: owner ident and
  count), touched only under the GIL. A thread that has to wait parks on a per-runtime table keyed
  by the record's cell ref (`waiterTab`'s shape: a FIFO of channels under one mutex, a timeout from
  a Go timer). Release wakes the first waiter. The waiting thread holds the lock object in its
  roots, so the cell cannot be freed and its ref cannot be reused while anyone waits on it.
- *Collection* runs on the GIL holder. Every other live thread is parked at a safe point with its
  state saved, so the collector marks each saved frame stack and root list as well as its own. A
  parked thread records its current instruction in its top frame first, so the precise register
  bounds (§7.45) are taken at the right pc. A frame parked in native code is skipped, as it already
  is.
- *Interrupts and the end of a run.* An interrupt or deadline stops every thread: each one checks
  the interrupt flag at its safe points, and parked waits wake on the switch interval to check it.
  When the main thread finishes, `threading._shutdown` joins the non-daemon threads, as in CPython.
  The runtime then marks itself finalizing, and a daemon thread that next takes the GIL exits
  without running more Python, as CPython 3.12's do. A run therefore leaves no goroutine executing
  Python after it returns.
- *The end of the main module follows Py_RunMain's order.* An exception that ends it is reported on
  stderr first (SystemExit's message, or through sys.excepthook, the program's own if it replaced
  it), then threading._shutdown joins the non-daemon threads, then the atexit handlers run. Run
  still returns the exception; cmd/warp only turns it into the exit status.
- *A budget on threads.* A thread costs a goroutine stack outside the arena, which the memory budget
  does not see, so an option (`MaxThreads`, default 256) bounds the live threads. Starting one more
  raises CPython's `RuntimeError: can't start new thread`.
- *The modules are CPython's.* threading.py, queue.py and _threading_local.py are vendored from
  3.12 unchanged, over a native `_thread`: start_new_thread, allocate_lock/LockType, RLock,
  get_ident, get_native_id, _count, _set_sentinel, stack_size, TIMEOUT_MAX, exit,
  daemon_threads_allowed and _is_main_interpreter. `_local`, `_excepthook` and `_ExceptHookArgs`
  are left out, so threading uses its own Python fallbacks: _threading_local (which needs the real
  weak references of §7.45) and an excepthook over traceback.print_exception. `sys.excepthook`,
  `sys.__excepthook__`, `sys.setswitchinterval` and `sys.getswitchinterval` (kept in whole
  microseconds, as CPython keeps it) are native.
- *Locks are kinds of their own*, `KLock` and `KRLock`, so their methods dispatch on the value's
  kind; a `with` statement now finds `__enter__`/`__exit__` on a builtin value as well as on an
  instance.

_threading_local needed two pieces of the language that were missing:

- *Slots are member descriptors.* `__slots__` used to only restrict attribute names, the values
  stored with the other attributes, so replacing an instance's `__dict__` (which _threading_local
  does on every access) lost them, and `vars()` showed them. Now each slot is a `member_descriptor`
  in the class namespace, as type.__new__ makes it (`__get__`, `__set__`, `__delete__`, `__name__`,
  `__objclass__`, CPython's errors), naming an index. An instance keeps its slot values in a holey
  elements cell under a private entry, apart from its attributes. A class's indices start after the
  most any base uses, so a subclass that declares a slot of the same name gets storage of its own,
  as in CPython. copy and deepcopy carry the slot values.
- *Private names are mangled.* Inside a class body, `__x` (not ending in `__`) is `_Cls__x` for
  every name, attribute, parameter, global/nonlocal, import binding, except target and pattern
  capture, but not for call keywords, as CPython's compiler does. The parser mangles as it builds
  the tree, since it knows the enclosing class; a name keeps its source spelling for unparsing
  (stringified annotations, `f"{x=}"`), and a def or class keeps its unmangled `__name__` with a
  separate binding name.

Not covered: signals, KeyboardInterrupt and `_thread.interrupt_main` (they go to the main thread,
which needs signal handling first), and `threading.settrace`/`setprofile`, which are no-ops without
sys.settrace. Native code polls for a switch only at loop back edges, so a native call that recurses
without looping keeps the GIL until it returns. That delays other threads but cannot deadlock them:
code that waits for another thread does so through a call or a loop.

### 7.47 Async generators, async comprehensions, struct sequences

An `async def` that yields was refused at compile time, and `async for` inside a comprehension did
not parse. Both are CPython's now (genobject.c's state machines).

- *An async generator* is the generator layout under kind `KAsyncGen`, with a RecAGen record under
  a private entry for its running_async, closed and hooks-initialised flags and its finalizer. Its
  object has room for entries (`newGenBody`): an object made with no direct property slots cannot
  take one, as AppendSlot's fast path assumes three.
- *Its yields are wrapped.* `yield` in an async generator is `OpPyYield` with C=1, and the resume
  reports it, so the awaitables can tell a yield, which completes the step, from an await's
  suspension, which they hand to whatever drives them.
- *The awaitables* are `KAGenAwait` records: `async_generator_asend` (`__anext__`, `asend`),
  `async_generator_athrow` (`athrow`, `aclose`) and `anext_awaitable` (`anext(it, default)`), each
  with send/throw/close/`__next__`/`__await__` and CPython's errors ("cannot reuse already awaited
  …", "anext(): asynchronous generator is already running", "async generator ignored
  GeneratorExit", "async generator raised StopAsyncIteration"). `aiter()` and `anext()` are
  builtins. `await` and `async for` find these methods on builtin values as on instances, and a
  throw into an await now reaches the awaited iterator's own `throw`, as CPython's does.
- *Hooks.* `sys.set_asyncgen_hooks`/`get_asyncgen_hooks` are per thread. At its first iteration a
  generator calls the firstiter hook and keeps the finalizer. A collection that finds such a
  generator unreachable and unfinished resurrects it (after the weak pass, as CPython clears weak
  references before finalizing) and calls the finalizer with it at the safe point, the way
  CPython's tp_finalize does. The list of these generators is an untraced elements cell.
- *Async comprehensions.* `async for` clauses parse anywhere in a generator expression and, in a
  list, set or dict comprehension, only inside an async function. A clause awaits `__anext__` and
  ends on StopAsyncIteration. A generator expression with an await or an async clause is an async
  generator; a comprehension compiled as a function of its own (one whose variable a closure
  captures) is a coroutine its caller awaits.
- *Struct sequences.* `sys.version_info` was a plain tuple; `get_asyncgen_hooks()` needed CPython's
  named one too. `structSeqType` makes a tuple subclass whose fields are read-only member
  descriptors over its items (a member index -1-i reads item i), with structseq's constructor
  check, repr, `n_fields` and `__match_args__`.

`types.AsyncGeneratorType` and `types.MemberDescriptorType` are the real types now, and
collections.abc has AsyncGenerator.

### 7.48 PEP 695, typing, and what CPython's typing.py needed

Closing the last syntax gaps (`@`, async generators, `class C[T]`) led to replacing the stdlib's
typing subset with CPython's typing.py, and that to the runtime gaps it found.

- *PEP 695.* The parser reads type parameter lists (`[T, T: bound, T: (a, b), *Ts, **P]`, each
  named by its source spelling, its binding mangled in a class body), the `type` soft keyword and
  starred `*args` annotations (PEP 646, compiled as `(*Ts,)[0]`). The compiler lowers a generic
  def, a generic class and a type statement to CPython's annotation scopes (generics.go): a
  function it makes (`parser.AnnScope`), called at once, whose locals are the type parameters; a
  def's defaults are evaluated outside it and passed in, a class gets `Generic[*params]` after its
  bases and `__type_params__` in its namespace, and a bound, constraints or alias value is an
  annotation scope of its own, evaluated lazily. In a class body an annotation scope reads every
  name that is not its own from a snapshot of the class namespace first (taken when the statement
  runs, where CPython reads the live namespace: they differ only if the body rebinds the name after
  the statement and before a lazy bound is evaluated), then as a function would. Type parameters,
  generic bases and aliases are made by `OpPyIntrinsic`, CPython's intrinsics (typingmod.go).
- *`_typing`* is a Go port of CPython's Objects/typevarobject.c and Modules/_typingmodule.c:
  TypeVar, ParamSpec (with its args and kwargs), TypeVarTuple and TypeAliasType as native records
  and final classes with CPython's flags (managed dict and weak references), Generic as the native
  base whose `__class_getitem__` and `__init_subclass__` go to typing.py, their checks, reprs,
  laziness and substitution hooks into typing.py, and the intrinsics compiled code runs.
- *CPython's typing.py, contextlib.py, _collections_abc.py, copyreg.py* are vendored unchanged;
  collections.abc re-exports _collections_abc as CPython's does.
- *types.GenericAlias and types.UnionType* are ported from genericaliasobject.c and
  unionobject.c: `__parameters__`, substitution (`list[T][int]`), `__call__` (setting
  `__orig_class__`), forwarding every attribute but CPython's exceptions to the origin,
  `__mro_entries__`, starred aliases, `__reduce__`, equality and hashing, a union's member-set
  equality and `|`. GenericAlias can be constructed and subclassed (`_CallableGenericAlias`).
- *Ranges over big ints* (CPython's longrange): bounds may be any int or `__index__` object; length,
  items, slices, `in`, `reversed`, `count`/`index` work past 64 bits; `len()` past sys.maxsize
  raises CPython's OverflowError; ranges have `start`/`stop`/`step`, compare and hash by their
  items, and iterate as `longrange_iterator` when they do not fit a C long.
- *memoryview* over bytes and bytearray: CPython's formats, shapes and strides, slicing, `cast`,
  `tolist`/`tobytes`/`hex`, assignment, `release` and the context manager, equality and hashing,
  the buffer protocol in bytes(), bytearray() and bytes-like arguments. A bytearray counts the views
  exporting it in its buffer's flags word (a new shared constant, `ABExportShift`) and refuses to
  change size while one is live; a resize that finds exports collects first, because CPython
  releases a view the moment its last reference goes and a tracing collector only finds that out
  at a collection.
- *Bindings fixed on the way.* `super()` whose second argument is a class binds through that class
  (a classmethod reached through super got its metaclass); a special method is bound the way
  lookup_maybe_method binds it (a metaclass's `__call__ = dict` calls `dict()`); classes made in Go
  have their `__module__` (deque is collections', StringIO _io's); namedtuple honours `module`
  and `rename` and validates names as CPython does, and its `__new__` is a function (typing's
  NamedTuple annotates it) when the program has collections compiled in; `lru_cache` holds the
  result it caches across the hashing that may collect (a cached Union was freed under GC stress).

Not covered: `exec`, `eval` and `compile`. The Python side compiles ahead of time, so CPython code
that builds functions from source (namedtuple's exact `__new__` signature, dataclasses' generated
methods) cannot run unchanged. That is the next large gap.

### 7.49 The host OS interface, posix and files

Python's os was a sandbox with no file system, environment or processes, which kept most of
CPython's Lib/test (and most real programs) from loading. The first pass gives Python real OS
access; the second adds restrictions. Both rest on interfaces, so that limiting or emulating the
host is the embedder's choice and the engine stays out of policy.

- *`hostos.Host`* (a top-level package, so the nodejs module can depend on it too) is the host a
  program sees: a file system, its environment and its process identity, each a small interface.
  The file system interfaces mimic afero's shape (`Fs` with Open, OpenFile, Mkdir, Remove,
  Rename, Stat, Chmod, Chtimes; `File` with read, write, seek, readdir, stat, sync, truncate;
  optional `Lstater`, `Symlinker` and `Accesser`), so restricting the host (a root directory, read-only) or
  emulating it (in memory, layered) is an implementation an embedder writes, or adapts from an
  afero file system in a few lines. warp takes no dependency for it. `hostos.Real()` is the host
  itself, a thin layer over package os and syscall.
- *What the runtime keeps itself:* a descriptor table (ints over afero files, 0 to 2 the
  program's stdin, stdout and stderr) and a working directory that relative paths resolve
  against, so os.chdir moves one program and not the embedding process. Symlinks, lstat and
  readlink go through afero's optional Lstater and Symlinker interfaces; a file system without
  them reports ENOSYS for those. Stat fields afero's FileInfo does not carry (inode, device, link
  count, owner) come from the host's stat when the file system is the real one, and are zero
  otherwise.
- *Errors* become syscall.Errno values (fs.ErrNotExist is ENOENT and so on), so a caller maps
  them to OSError subclasses or to Node's codes the same way whatever implements the interface.
- *Python* takes it as `Options.Host`, nil meaning Real. A native `posix` module is CPython's
  Modules/posixmodule.c over it: stat_result, scandir and DirEntry, the descriptor and path calls,
  environ, uname and terminal_size, and OSError raised with the subclass its errno names (the
  constructor maps errno to FileNotFoundError and the others, as CPython's does). `errno` is
  native. CPython's os.py, posixpath.py, genericpath.py and stat.py are vendored unchanged, with
  imports now consulting sys.modules first (os.py installs posixpath there as os.path, and a
  program may drop a module from it to have it imported afresh). `sys.builtin_module_names` lists
  the Go modules; `sys.audit` and `sys.addaudithook` are CPython's hooks (the posix calls do not
  raise their audit events yet). `os._exit` ends the run at once with its code: no finally blocks,
  thread joins or atexit handlers, and the embedding process keeps running (`ExitCode` reports the
  code). `Options.In` is descriptor 0.
- *Files.* `open()` and io's file classes are CPython's _pyio.py over posix's descriptors; io keeps
  its native StringIO and BytesIO.
- *The nodejs extension* still calls the host directly; moving its fs binding onto hostos.Host is
  the step that lets one embedder policy cover both languages.

Not in this pass: processes (subprocess needs fork/exec and pipes) and sockets.

Struct sequences gain named fields past their sequence ones (stat_result's st_atime and the rest),
kept in the instance's slot storage as member descriptors.

### 7.50 Lone surrogates in str

A str is a sequence of code points, and U+D800 to U+DFFF are code points like any other: os.fsdecode
turns an undecodable byte into U+DC80 plus it (surrogateescape), so a file name or an environment
value that is not UTF-8 round-trips. str was UTF-8 in its arena cell and could not hold one: chr(0xdc80)
gave U+FFFD.

- *Representation.* A str cell holds generalized UTF-8: UTF-8, plus a surrogate in the 3-byte form
  UTF-8 forbids. These are the bytes JS's WTF-8 cells use for a lone surrogate, so the arena's string
  cell and its layout are unchanged and shared. The one difference is that Python never joins
  surrogates: "\ud83d" + "\ude00" is two code points, spelled 3+3 bytes, where JS would fuse the pair
  (wtf8.JoinPair). Code-point order is still byte order.
- *Decoding.* The runtime's str code reads code points through a decoder that returns a surrogate
  as itself (wtf8.DecodeRuneInString) instead of Go's, which reads its three bytes as three U+FFFD;
  a str with no 0xED byte, which is every str without one, takes Go's decoder unchanged. Case
  mapping keeps surrogates (they have no case).
- *Codecs.* str.encode and bytes.decode take CPython's handlers: strict (a surrogate does not encode
  to UTF-8: "surrogates not allowed"), ignore, replace, surrogateescape, surrogatepass,
  backslashreplace and xmlcharrefreplace (encoding only). The lexer reads "\udc80" as the surrogate.
- *Standard streams* encode as CPython's TextIOWrapper does: print to stdout raises
  UnicodeEncodeError on a surrogate, after the pieces before it went out; stderr writes it with
  backslashreplace.

### 7.51 Codecs

str.encode and bytes.decode knew UTF-8, ASCII and Latin-1 and three error handlers, and the codecs
module did not exist, so CPython's _pyio (which reads text through incremental decoders), and every
program naming another encoding, could not run.

- *_codecs* is native: CPython's codec registry (register, lookup with CPython's name normalization
  and cache, unregister), the error-handler registry (register_error, lookup_error, and the seven
  builtin handlers as callables), and the codec functions the encodings modules call: UTF-8,
  UTF-16, UTF-32 (with and without a BOM, and the _ex decoders that report the byte order), UTF-7,
  ASCII, Latin-1, charmap (a str table, a mapping, or charmap_build's map), unicode_escape,
  raw_unicode_escape, escape and readbuffer. Decoders take final as CPython's do, leaving an
  incomplete sequence at the end unconsumed for the incremental decoders. One encode loop and one
  decode loop run every codec with every handler: the builtin ones inline, any other by calling the
  registered handler with the exception and checking the (replacement, position) it returns.
- *Unicode errors* carry CPython's fields: UnicodeEncodeError, UnicodeDecodeError and
  UnicodeTranslateError check their arguments, keep encoding, object, start, end and reason in a
  private entry, and str() formats them as Objects/exceptions.c does.
- *str.encode and bytes.decode* take CPython's fast paths (UTF-8, UTF-16, UTF-32, ASCII and Latin-1
  by normalized name) and the registry for any other encoding, refusing a codec whose CodecInfo is
  not a text encoding (rot13, the bytes-to-bytes codecs) as CPython does. str(b, encoding, errors)
  decodes.
- *codecs.py* is CPython's, unchanged; its `if _false: import encodings` compiles the encodings
  package into any program that imports codecs, and the registry imports it at the first lookup, as
  CPython's start-up does. *encodings* is CPython's package, unchanged, with every codec module: its
  `__import__('encodings.' + modname)` compiles the one a lookup names from the frozen stdlib at run
  time, so a program pays only for the codecs it uses. (An earlier static table of shipped modules and
  single-byte codecs built from extracted decoding tables is gone.)

Not yet: the CJK codecs (CPython's need _multibytecodec and the _codecs_* modules with their tables)
and bz2_codec (needs _bz2); their lookups fail as a missing module makes CPython's fail. The mbcs and
oem codecs exist only on Windows.

### 7.52 Files, io and finalizers

- *io* is CPython's io.py over _pyio, CPython's own Python implementation of FileIO, the buffered
  classes and TextIOWrapper, vendored unchanged and running on posix's descriptors; StringIO and
  BytesIO stay native (_io). open() is io.open, and a program that names `open` compiles io in, as
  if it imported it. Behaviour and messages are _pyio's, which words a few errors differently from
  the C io (a read of a closed file, an invalid mode).
- *Text encodings* follow a UTF-8 locale: locale.getencoding() and the default encoding of open()
  are UTF-8, sys.flags.utf8_mode is 0.
- *__del__.* CPython closes and flushes a file nobody closed when its last reference goes. warp has
  no reference counts, so an instance whose class defines __del__ goes on a finalizer list (as async
  generators with a finalizer already did, §7.47): a collection that finds it unreachable resurrects
  it and calls __del__ once, as PEP 442 has it, and at shutdown, after the atexit handlers, every
  instance still waiting is finalized in the order CPython's shutdown would reach it: the program's
  globals in binding order, then what those containers hold (a list or tuple last item first), then
  the rest newest first, so a wrapper is finalized before what it wraps. The difference that stays is
  timing: CPython runs __del__ the moment the last reference goes, warp at the next collection.
- staticmethod objects are callable (Python 3.10), which _pyio's module-level open needs.

Compiling a program that uses open() now compiles io, _pyio, codecs and the encodings table in: about
30 ms on the development machine, less than `import typing`.

### 7.53 The file-system modules and what they needed

CPython's tempfile, shutil, glob, fnmatch, pathlib (with ntpath, urllib.parse and ipaddress) and
random are vendored unchanged, replacing warp's partial shutil and fnmatch and its Go random module.
What they found:

- *random* is CPython's random.py over a native _random.Random whose instances each carry a
  Mersenne Twister (the generator warp already had, CPython's own, now per instance in a private
  entry): seed, random, getrandbits, getstate and setstate. Seeded sequences are CPython's; the
  distributions that go through math's transcendental functions can differ in the last digit where
  Go's math and the C library round differently.
- *Bytes patterns in re.* re is warp's Python over the regexp2 engine (§7.32); a bytes pattern now
  matches each byte as the code point Latin-1 gives it, with re.ASCII's classes, and its groups,
  splits and substitutions are bytes, as CPython's are. re.ASCII itself now narrows \w, \d, \s and
  \b to ASCII, which the translation had ignored. A port of CPython's _sre with its re package is
  the faithful next step.
- *property* keeps its doc: property(doc=...), fget's __doc__ when no doc is given (and getter() on
  a copy taking the new getter's), and a writable __doc__, which collections.namedtuple's fields and
  urllib.parse set. staticmethod and classmethod take a __doc__ too.
- Modules, descriptors, partial objects, lru_cache wrappers, iterators and super objects hash by
  identity, as every object without __eq__ does in CPython (pathlib passes a module to an lru_cache).
- *statvfs.* hostos gains an optional StatFSer (statvfs(2): glibc's fields on Linux, Apple's on
  macOS); posix.statvfs and fstatvfs return os.statvfs_result, which shutil.disk_usage reads.

### 7.54 Loading CPython's Lib/test

Every module of CPython's Lib/test imports test.support, which stopped at `import opcode`. What it
needed:

- *opcode.py* is CPython's, vendored unchanged: tables describing CPython's bytecode, which warp
  does not run, read by test.support and dis only as data.
- *sysconfig.py* is CPython's with one change: _init_posix imports the one module `_sysconfigdata`
  instead of the name `_get_sysconfigdata_name()` computes (warp compiles ahead of time, so an
  import must name its module; the _PYTHON_SYSCONFIGDATA_NAME override has nothing to choose
  between). warp's `_sysconfigdata` sets only the variables that describe the interpreter
  (Py_DEBUG, Py_GIL_DISABLED, WITH_DOC_STRINGS, TZPATH and a few more); the rest read as None, as
  get_config_var answers a name it does not know. sys gains base_exec_prefix.
- *float* gains hex(), fromhex() (CPython's grammar, rounding half to even, its errors) and
  __getformat__.

### 7.55 importlib, _imp and marshal

Half of Lib/test imports test.support.import_helper, which imports importlib and _imp. CPython's
importlib is its whole import system in Python, running module code through exec; warp imports
natively and compiles ahead of time. CPython's importlib is vendored unchanged except for one line,
over a native _imp that tells it the truth about a compiled program:

- *Frozen modules.* A program's compiled-in modules are what CPython calls frozen: code built into
  the program. _imp.find_frozen and get_frozen_object serve every compiled-in module, and
  FrozenImporter runs one with exec(code, module.__dict__); exec takes such a code object (a
  compiled-in module's body, run with that dict as its namespace) and refuses source, which needs
  compiling Python at run time. _imp.is_frozen answers only for the stdlib modules frozen in, which
  have no file, as CPython's; a program's own modules keep their __file__. The Go modules are the
  built-in ones (_imp.is_builtin, create_builtin). Nothing loads from a file: PathFinder finds no
  source it could run, and extension_suffixes() is empty.
- *importlib/__init__.py* calls _bootstrap._install and _bootstrap_external._install, where CPython
  calls _setup and _set_bootstrap_module: warp's imports do not run through importlib, so nothing
  else put BuiltinImporter, FrozenImporter and PathFinder on sys.meta_path, as CPython's start-up
  does.
- *Specs.* Once importlib is imported, every module, the ones imported before it and after, carries
  the __spec__ and __loader__ those finders give it (a program's own module with its file as the
  spec's origin), and a frozen module carries __origname__ as CPython's do. A frozen package's
  __path__ is empty. A None in sys.modules stops an import with CPython's error.
- *ImportError* takes name, path and name_from and keeps msg, as Objects/exceptions.c; the runtime's
  own "No module named" errors carry the name.
- *Module subclasses.* A module can be an instance of a types.ModuleType subclass (by calling the
  subclass, or by assigning __class__, a common idiom): the class is kept in a private entry, and
  attribute lookup follows CPython's generic order (the class's data descriptors, the module dict,
  the class's attributes, module and class __getattr__, PEP 562).
- *types.SimpleNamespace* is native, as Objects/namespaceobject.c, and sys.implementation is one,
  so type(sys.implementation) is the type, as _bootstrap relies on.
- *marshal* is native, CPython's format version 4 for every value warp has (not code objects,
  which are CPython bytecode); _bootstrap_external imports it. CPython flags for reference a value
  whose reference count is above one, which warp has not: immutable values are flagged and mutable
  containers only when they repeat, which matches CPython's bytes in the common cases.
- *_warnings.warn* hands the warning to the warnings module.

A known gap this made visible, closed by §7.56: a function found its module's globals through the
module's slot, not through a __globals__ of its own.

### 7.56 A function's globals, and a mutable builtins

CPython's function keeps the globals dict it was defined in (func.__globals__), and every frame of it
reads and writes globals there: importing a module afresh (test.support's import_fresh_module, or
after sys.modules was cleared) leaves the earlier instance's functions on the earlier dict, and
types.FunctionType(code, globals) and exec(code, globals) run code against any dict. Warp's frames
found globals through the module index of the code (the program's slot table, or the compiled-in
module's current object), so a fresh import repointed the old functions.

- *The function cell.* The shared function cell already has a field for the environment a function
  was defined in, FuncEnvOff, which JavaScript's direct eval fills with the defining LexEnv. A Python
  function stores its globals dict there; 0 means the program's own globals, the slot table. No
  cell grows. The tracer follows the field by the tag of the cell it names: an environment record is
  traced as one, any other cell (a Python dict is an ordinary object cell with a hash-table internal)
  as an object.
- *The frame.* Each active frame records its globals (activeFrame.globals), taken from the function
  object at the call; a generator's comes from the function it parks in its registers; a module body
  runs with its module's new dict. Global loads, stores and deletes, class-body lookups, star imports,
  globals(), frame.f_globals and a function's __module__ read the frame's, and a function made in a
  frame takes the frame's. The collector marks every frame's globals, since a running function's
  object can be unreachable.
- *Native code* runs only functions whose globals are the program's slot table (code of a
  compiled-in module, or compiled at run time, keeps the bytecode tier's dict lookups, as before),
  so its global loads are unchanged.
- *Builtins.* An unbound global reads __builtins__ of the frame's globals when that names a module
  other than builtins, or a dict (CPython's _PyEval_BuiltinsFromGlobals), and otherwise the builtins
  module. The builtins module holds every builtin name, and once it exists (it is made when first
  imported, and only once) global lookups read its dict, so what a program assigns or deletes there
  counts, as in CPython; before that they reach the same values natively. The compiler's own helpers
  (the except* ones) stay native.
- *A def makes a function each time it runs.* A def without free variables whose defaults are
  constants compiled to one pooled function object, so a def run twice gave the same object, sharing
  its attributes. The pooled object is now what the first run hands out (the native tier's global
  folding names it, and a program's top-level defs run once), and each later run makes a new one.
- *Function attributes* are CPython's: __name__, __qualname__ (strings), __doc__ and __module__ are
  the function's own once assigned; __defaults__ and __kwdefaults__ assigned or deleted change binding;
  assigning __code__ makes the function run that code (its free-variable count must match), keeping
  its names, doc and defaults; __globals__, __closure__ and __builtins__ are read-only; a code object
  is made once per function body, so f.__code__ is its frames' f_code. types.FunctionType(code,
  globals, name, argdefs, closure) makes a function, and del works on module and function attributes.
- *Native modules* carry __name__, __doc__ and __package__ in their dict, as CPython's do.

### 7.57 Compiling Python at run time

compile(), exec() and eval() of source, a source file found on sys.path at import time, and what
doctest, code, runpy, importlib's SourceLoader and timeit build on them, need the compiler in the
running program. JavaScript's eval is the precedent (internal/vm/eval.go): each evaluated source is
its own unit with its own artifact and constant pool, and the functions it makes carry the unit.

- *Units.* Unit 0 is the program artifact. Each run-time compilation (compiler.CompileUnit: the
  source alone, its imports left to resolve by name when they run) is a further unit with its own
  resolved constant pool, a pinned TagConsts cell like the program's. Function indexes are flat
  across units: unit k's functions are base_k .. base_k+n-1, the index a function cell's
  FuncTargetOff holds, so a function, code object, frame or generator finds its unit from the index.
  Instructions index their own unit's Strings and Constants; a function's default-value constants
  are its unit's. Each unit's frame sizes are computed once (they were recomputed per call).
- *Caches.* Within a runtime, compiling the same source, filename, mode and package reuses the unit
  (each compile() still returns a new code object). Frozen stdlib code is cached process-wide, so
  every runtime of a process compiles each module once and keeps only its own unit (index range and
  constant pool).
- *Dropping units.* When the run-time units have doubled since the last pass, a collection finds
  which are still referenced: after marking, a walk over the marked function cells and generators,
  the running frames and the marked code objects names the live units. A unit's pool is marked only
  once the unit is known live (its pooled functions point back into it), a code object of another
  unit is held weakly by the per-function cache, and a dead unit's pool and constants are unpinned
  and its source forgotten; it stays as a tombstone of its index range (merged with its dead
  neighbours), so no index is reused and a stale one names no other unit's code.
- *Globals and locals.* exec(code, globals, locals) runs the code's top function with the frame's
  globals set to globals and, when locals is a different mapping, the frame's locals mapping set: a
  module body's name loads then read locals, globals, builtins in that order, its stores and deletes
  go to locals (CPython's LOAD_NAME and STORE_NAME), and a name a `global` statement declares at
  module level skips locals (the global op's operand says so). Functions defined there take globals.
  exec with no mappings runs in the caller's globals and locals; a function frame's locals() is one
  dict per activation, refreshed from its variables, so what exec bound there stays (f_locals).
  Missing __builtins__ in the globals is set to the builtins dict, as CPython does. Native code runs
  only frames whose globals are the program's and which have no locals mapping.
- *Class bodies* run in the namespace __prepare__ made, as their frame's locals mapping: __module__
  and __qualname__ are stored first, then the body's names, in the order and through the mapping's
  own __setitem__ (enum's _EnumDict), and the body returns its __class__ cell for the class
  statement's check. A free name the body only reads comes from the namespace, else the enclosing
  cell (a new op, CPython's LOAD_FROM_DICT_OR_DEREF); a comprehension in a class body does not see
  the class's names; annotation scopes read the namespace itself (another new op, __classdict__).
  builtins.__build_class__ is the class statement as a call.
- *Names in the program's globals.* Code of another unit reaches the program's slot table by name,
  and names the program never mentions live in extraGlobals, as globals() writes already do.
- *Modes.* 'exec' is a module body; 'eval' a body returning its expressions (leading spaces and
  tabs stripped from a string); 'single' prints each expression statement's value through
  sys.displayhook (native, as Python/sysmodule.c). Bytes source is decoded by its coding cookie or
  BOM. compile() accepts the PyCF_ and __future__ flags; PyCF_ONLY_AST and compiling an ast tree wait
  for the ast module, which comes with the parser that follows CPython's grammar.
- *SyntaxError* has CPython's fields (msg, filename, lineno, offset, text, end_lineno, end_offset,
  print_file_and_line), str() and uncaught report (the line and a caret). Offsets come from token
  columns; the messages are the parser's own until the parser follows CPython's grammar. warp asked
  to run a file with a syntax error reports it as CPython does; a compiled-in module that does not
  compile is left out of the program, so importing it raises its SyntaxError where the import runs.
- *Imports.* An import that finds no compiled-in or Go module compiles the embedded stdlib source (a
  frozen module, as CPython's FrozenImporter has them) or a source file or package on the parent's
  __path__ or sys.path, a namespace package when only directories match (PathFinder's order).
  sys.path starts with the script's directory and PYTHONPATH's entries. from-import of a missing
  name imports the submodule, else raises CPython's ImportError naming the module's file (and a
  circular import's partly initialized module). A relative import whose package the compiler does
  not know (exec'd source, the program) resolves when it runs from __package__, __spec__ or
  __name__, with CPython's errors.
- *importlib's start-up.* Before the program runs, importlib's bootstrap runs as the frozen
  _frozen_importlib and _frozen_importlib_external and installs itself over sys and _imp, as
  CPython's start-up does: sys.meta_path holds BuiltinImporter, FrozenImporter and PathFinder, the
  path hooks zipimport's and FileFinder's, and every module carries the spec its finder gives
  (a module found on a path PathFinder's own). importlib/__init__.py and zipimport.py are CPython's,
  unchanged. __main__ starts with CPython's attributes (__file__ absolute, __loader__ a
  SourceFileLoader made at first use), and the program's code names its file absolutely.
- *Module repr* is importlib's _module_repr: from the spec, else the file or loader.
- *Tracebacks* name the filename given to compile(); a run-time unit's source lines are shown only
  when it came from a file or the frozen stdlib, as linecache would find them, so '<string>' shows
  none.

### 7.58 The Unicode database

str's predicates and case mappings used Go's unicode package, which is another Unicode version and
other definitions (isnumeric missed the CJK numerals, isspace and isprintable differed, lower() had no
full mappings or final sigma). internal/unicodedb (then internal/py/unicodedb) is CPython's database instead, generated by
gen/pyunidata from CPython itself: a script run by CPython 3.12 prints, for every code point, what
unicodedata and str report (category, bidirectional, combining, east_asian_width, mirrored,
decomposition, decimal, digit, numeric, name, the str predicates, the full case mappings), and the UCD
files of its version (15.0.0) add the simple upper and title mappings, Cased, Case_Ignorable, the
composition exclusions, the name aliases, the named sequences and the decompositions corrected after
3.2.0. The tables are two-level indexes over deduplicated records, the names a compressed list read at
first use (Hangul syllables and CJK unified ideographs are named algorithmically, as in CPython).
ucd_3_2_0 is stored as the code points where its answers differ. A test compares every code point,
both versions and every single character's four normal forms with CPython's output, and runs
NormalizationTest.txt.

Everything Unicode asks it: str's is* methods, lower, upper, title, capitalize, swapcase and casefold
(full mappings, final sigma as handle_capital_sigma), split and strip's whitespace, repr's printable
test, int(), float() and complex() of Unicode digits and spaces, identifiers (XID_Start and
XID_Continue, NFKC-normalized, CPython's invalid-character errors), \N{name} in literals and in the
unicode-escape codec, the namereplace error handler, and the unicodedata module (native, with
ucd_3_2_0 for idna and stringprep, which are CPython's). Normalization is UAX #15 as unicodedata.c
does it; for ucd_3_2_0 a character 3.2.0 had not assigned does not decompose.

### 7.59 Regular expressions: CPython's re over a port of _sre

re was a warp module over Go's regexp, which is another dialect (no backreferences, lookbehind,
possessive or atomic groups, conditionals; other case folding and Unicode classes). re is now
CPython's package unchanged (re/__init__, _compiler, _parser, _constants, _casefix), and _sre is
native: internal/py/sre is sre.c and sre_lib.h ported to Go, generic over byte and code-point
strings. The matcher keeps its backtracking state in explicit stacks, as sre_lib.h does, so a pattern
cannot exhaust the goroutine stack, and it polls the runtime's interrupt every 4096 steps, so a catastrophic
pattern is stopped by the deadline like any loop. _compiler's code is checked by a port of sre.c's
_validate before it runs, so the matcher never reads outside it whatever code a program passes to
_sre.compile. Its classes are CPython's (re.Pattern, re.Match, SRE_Scanner, SRE_Template) with
their methods, attributes, copying and pickling, and templates go through re._compile_template as in
CPython. Character predicates and case mappings come from the Unicode database (§7.58), and LOCALE
patterns use the C locale warp runs under.

### 7.60 Builtin types' dicts as CPython has them

A builtin type's attributes were answered by ad-hoc lookups: its methods were plain builtins, its
dunders shared generic implementations, its __dict__ a sorted guess, and dir() a merge of registries.
Code that inspects the object model (types.py, enum, inspect, pickle, copyreg, dataclasses,
functools) saw other objects than CPython's. gen/pytypes now dumps the __dict__ of every type CPython
defines in builtins, run by CPython 3.12: each entry in order, its kind (slot wrapper, method,
classmethod or getset or member descriptor, staticmethod, __new__, or a plain value), its __doc__
and __text_signature__, and which types accept subclasses. typedesc.go maps each callable entry to
the builtin implementing it and serves:

- **The descriptor objects.** The implementing builtin presents as the entry: type(str.join) is
  method_descriptor, type(object.__init__) wrapper_descriptor, dict.__dict__['fromkeys'] a
  classmethod_descriptor, (1).__add__ a method-wrapper, 'x'.join a builtin method, object.__new__ a
  builtin bound to its type; getset and member entries are descriptor objects with __get__, __set__
  and __delete__. Each has CPython's repr, __name__, __qualname__, __objclass__, __self__, __doc__,
  __text_signature__ and __reduce__, and keeps its identity (str.__dict__['join'] is str.join).
  Where two types shared an implementation, each gets its own copy, so every one names its type.
- **Lookup.** A builtin type's attribute is its MRO's entry, else type's own bound to it (int.mro);
  a class reaches its builtin bases' entries after its own classes' dicts; a builtin value's
  attribute is its type's entry bound to it. A classmethod binds the class it is read through
  (D.fromkeys makes a D), and each classmethod implementation takes that class.
- **Slot wrappers run their type's own slot**, as CPython's wrap_* functions do: on the builtin value
  a subclass's instance carries, never through the instance's class, and a binary slot answers
  NotImplemented for an operand its type does not take (int.__add__(1, 2.0)). object's slots are
  object's defaults. A call refuses a self the descriptor does not apply to before the
  implementation reads it, so int.__add__('a', 1) or str.join(1, []) raise TypeError instead of
  reading another value's memory.
- **__dict__, dir() and doc.** A builtin type's __dict__ is the table's entries in CPython's order;
  dir(v) is type(v).__dir__(v) with object.__dir__, type.__dir__ and module.__dir__ merging the
  dicts; a builtin type's __doc__ is its C doc string, made anew at each read as type_get_doc does.
- **What the table asked for.** A coverage test fails on any callable entry without an
  implementation, so every one has one: __new__ for every type (t.__new__(cls, ...), a subclass's
  instance carrying the value); each exception's __init__; the pickling protocol (object's
  __reduce_ex__, __reduce__ and __getstate__ with copyreg, and the containers', exceptions' and
  iterators' __reduce__, __setstate__ and __length_hint__, with an exhausted iterator staying
  exhausted as CPython's drops its sequence); __class_getitem__; type's mro, __subclasses__ (weak
  references recorded at class creation), __prepare__ and __dir__; the number methods (__round__,
  __trunc__, __floor__, __ceil__, __getnewargs__, bit_count, is_integer, conjugate); bytes'
  case, tab and line methods; the descriptor types' __get__ and __init__; the generators'
  finalizers; zip's strict flag; the cell type.

type(name, bases, ns, **kw) now runs as type_call: the bases' most derived metaclass makes the class
when it has its own __new__, the class's metaclass's __init__ runs on it, and a namespace without
__module__ takes the calling frame's __name__.

### 7.61 Start-up and the command line

The runtime's start-up is CPython's, configured by runtime.Config (PyConfig): sys.argv,
sys.orig_argv, sys.executable, the prefixes, sys.warnoptions, sys._xoptions, sys.flags (a struct
sequence, as sys.float_info and sys.hash_info now are), PYTHONPATH's directories and sys.path[0].
The library reads no environment variable; the embedder fills the Config. Start-up runs importlib's
bootstrap, then imports site unless -S (CPython's site.py and _sitebuiltins.py: exit, quit, help,
copyright and the site-packages directories come from there), then puts sys.path[0] first: the
script's directory, '' for -c, standard input and the REPL, the working directory for -m, none with
-P or -I. Run runs the program, RunModule runs a module as runpy._run_module_as_main does for
`python -m`, and Interact is the interactive interpreter: sys.ps1 and sys.ps2 prompting on standard
error, each entry read until complete (an open bracket, a triple-quoted string, a line continuation
or a block asks for more, and a compound statement ends at a blank line, as CPython's interactive
tokenizer has it; parser.ParseInteractive), compiled in 'single' mode and run in __main__, its
exceptions reported through sys.excepthook and kept in sys.last_exc. -i runs it after the program.
-O drops asserts and makes __debug__ False; -OO also drops docstrings; compile()'s optimize argument
is honoured.

cmd/warp takes either language: `warp py` (or `warp python`, or warp run through a link named
python, python3 or python3.12) parses CPython's command line (Python/getopt.c: the option clusters,
-c and -m ending the options, -W, -X, --check-hash-based-pycs, -h, -V) and its PYTHON* variables
unless -E or -I, with warp's own settings as -X tier=bytecode|native and -X mem=<MiB>; `warp js` (or
`warp javascript`) takes warp's flags; `warp node` runs a Node.js program. A bare `warp` decides by
what it is given: CPython's options or `-m module` mean Python, warp's flags JavaScript (a .py file
after them still runs Python), and otherwise the file's extension, its .warp header, its #! line, or
the one of the two parsers that accepts it. sys.executable is the warp binary, so a Python program
that runs [sys.executable, '-c', ...] or [sys.executable, '-m', ...] gets Python.

### 7.62 Accelerators are on by default

CPython's standard library has pure-Python implementations it replaces with C modules when they
are present: json with _json, heapq with _heapq, bisect with _bisect, operator with _operator,
functools with _functools, and others. warp ships the pure-Python modules unchanged (bisect.py,
heapq.py, operator.py, functools.py, copy.py, the json package) and the native accelerators (_json's
scanstring and encode_basestring forms, _heapq, _bisect, _operator, _functools) beside them. The
accelerators are on, as in a standard CPython; Options.NoAccelerators (`warp py -X accelerators=0`)
turns them off, as on a CPython built without them. A module marked as an accelerator is then
invisible: imports fall back, sys.builtin_module_names leaves it out. The two builds differ in a few
messages (the pure scanner says "Invalid \escape: 'q'" where _json says "Invalid \escape") and in
behavior where the Python code is looser than the C (pure functools.partial flattens anything with a
.func attribute, a Mock included; _functools checks the type). The tests run every program both
ways: the default modes against a standard CPython (name.accel.want where it differs from
name.want), the pure mode against CPython run with the accelerators blocked (name.want).

Unary + is now OpPyPos: __pos__, which a bool answers with its int, instead of the operand itself.

### 7.63 The native _io

io was CPython's _pyio under a warp io.py, with StringIO and BytesIO as Python classes keeping their
text in instance attributes and copying it at every write; sys.stdout and sys.stderr were modules
with a write function; print() wrote to the host's writer whatever sys.stdout was; input() did not
exist. _io is now Modules/_io ported to Go and io.py is CPython's, unchanged: _IOBase, _RawIOBase,
_BufferedIOBase and _TextIOBase; FileIO over the run's descriptor table; BytesIO over a bytearray
(a write in the middle is in place, appends amortized, getbuffer() views pin its size); StringIO over
a bytearray of UTF-32 code points, with its newline modes; BufferedReader, BufferedWriter,
BufferedRandom and BufferedRWPair over any raw stream's methods; TextIOWrapper with the codec's
incremental encoder and decoder (UTF-8 natively), universal newlines, pending writes gathered as C
gathers them, and tell()/seek() cookies; IncrementalNewlineDecoder; open(), which builtins.open is,
open_code() and text_encoding(). A concrete object's state is a RecIO record its __new__ makes and a
private entry holds, all in the arena; _IOBase keeps its closed flag in __IOBase_closed as C does, so
a Python subclass needs no native state. Messages are the C module's.

Start-up imports the encodings package (the codec registry), then makes sys.stdin, sys.stdout and
sys.stderr as create_stdio does: a FileIO over descriptor 0, 1 or 2 named <stdin>, a buffer (none for
writing under -u), and a UTF-8 TextIOWrapper with newline "\n", stdout line-buffered on a terminal,
stderr line-buffered always with errors backslashreplace. print() and input() go through them, an
uncaught exception is written to sys.stderr, and the end of a run flushes both.

### 7.64 The rest of sys

sys gets what CPython's has: breakpoint() and sys.breakpointhook (PYTHONBREAKPOINT, unless -E),
sys.unraisablehook, which every error nothing can catch now goes through (UnraisableHookArgs, the
default writing "Exception ignored in" to sys.stderr), a recursion limit that counts Python frames
(sys.setrecursionlimit was a no-op and only the arena's stack stopped a runaway recursion), the
int/str conversion limit (sys.int_info, get_int_max_str_digits and set_int_max_str_digits, -X
int_max_str_digits, enforced by int() on decimal text and by str(), repr() and the formats of an
int), getsizeof, stdlib_module_names (CPython's list, generated by gen/pytypes), thread_info,
float_repr_style, is_finalizing, call_tracing, the coroutine origin tracking depth,
_getframemodulename, _current_frames and _current_exceptions, the dlopen flags, and the perf
trampoline functions of a build without one. A parked thread's frames in _current_frames have empty
f_locals: its registers live in its own stack cell. exit and quit are site's, as in CPython: the
runtime no longer defines them, so -S has neither. getrefcount and the allocator statistics are
CPython's reference counting and allocator; like PyPy, warp leaves them out.

### 7.65 Weak proxies, and builtin types as bases

`_weakref.proxy` makes weakref.ProxyType or CallableProxyType (Objects/weakrefobject.c): a native
class whose instance holds a reference (§7.45) in its native record (the `_io` record, kind
ioWeakProxy) and is that reference's owner, so a callback and getweakrefs get the proxy. Every
operation, attribute access through `__getattribute__` included, unwraps the proxies among its
operands and applies to the referent; a dead referent raises ReferenceError. The proxy types are
final: deriving from them, or from a builtin type CPython does not let a class derive from, raises
"is not an acceptable base type". ref() and proxy() without a callback give back the object's basic
reference and basic proxy, which a Go map keyed by the referent's cell finds; the weak pass prunes
the entries whose reference or referent died. The warp-only `_weakrefproxy.py` is gone; weakref.py
is CPython's unchanged.

What CPython's abc, collections and dataclasses need from the object model:

- **staticmethod, classmethod and property are bases** (abc's abstractclassmethod). They start
  empty and `__init__` fills them, as PyType_GenericNew and their tp_init do. property's getter,
  setter, deleter and `__get__`, `__set__`, `__delete__` are type methods taking the instance, so a
  subclass's copy is `type(self)(...)` as property_copy makes it.
- **A builtin base's getsets and members read the carried value**: an int subclass's real, a
  classmethod subclass's `__func__`. Like any data descriptor they win over the instance's dict.
- **super() finds a builtin type's dict entries**, not only its type methods: `super().update()` in a
  dict subclass (Counter) runs dict.update on the carried dict.
- **isinstance falls back to `__class__`** (object_isinstance) when the class or its
  `__getattribute__` overrides it, and a class-defined `__class__` is what `obj.__class__` reads.
- **Sequence indexes take `__index__`** and an int subclass's value (list, tuple, str, bytes,
  bytearray, range), as PyNumber_AsSsize_t does.
- **`__abstractmethods__` sets the class's abstract flag** (Py_TPFLAGS_IS_ABSTRACT, a private entry
  on the class), which object.__new__ refuses with CPython's message.
- **Argument errors name the function by its `__qualname__`**, which a program may reassign
  (dataclasses' generated `__init__`).
- **`%` takes a tuple subclass's items** as the arguments, and any non-str mapping for `%(key)s`.
- **A native class's instances are named by tp_name** in messages: goClass and struct sequence
  classes carry a private mark, and typeName gives `module.name` outside builtins
  (`weakref.CallableProxyType`, `time.struct_time`).

### 7.66 The native time module

time is Modules/timemodule.c over Go's clocks, replacing the warp-only time.py over `_time`, which
CPython's `_strptime` could not use. struct_time is a struct sequence (nine fields, then tm_zone and
tm_gmtoff); gettmarg, checktm, asctime and mktime keep CPython's checks and messages, mktime
normalizes as C's does and a known tm_isdst picks the side of a DST change. strftime is glibc's in
the C locale: flags `_ - 0 ^ #`, a width, the E and O modifiers, `%z` and `%Z` from the tuple (from
tzname for a plain tuple, nothing for tm_isdst -1), an unknown conversion copied. timezone, altzone,
daylight and tzname come from two local times half a year apart, as init_timezone computes them on
Linux.

Local time is the program's zone: TZ in its environment (hostos.Env), read as glibc's tzset does
(TZ="" is Universal, a leading ':' dropped, a zone file through hostos.FS before a POSIX rule
string), else /etc/localtime through hostos.FS, else Go's reading of the system zone (Windows). A
POSIX rule ("EST+05EDT,M3.2.0,M11.1.0") becomes a TZif with no transitions whose footer is the
rule, which Go's time package applies at every instant. tzset re-reads TZ and rewrites the module's
zone constants.

process_time is getrusage (GetProcessTimes on Windows). thread_time is how long the calling Python
thread has held the GIL: Python threads are goroutines, which migrate between OS threads, so no OS
thread clock follows one; a blocking wait releases the GIL and is not counted, a blocking host call
made while holding it is. The clock_* functions exist where CPython has them (none on Windows);
CLOCK_BOOTTIME, CLOCK_MONOTONIC_RAW and CLOCK_TAI are read with clock_gettime(2) on Linux, macOS's
raw and uptime clocks need libc and are absent, and clock_settime always fails with EPERM: the host
clock is not the program's to set. sys.version gains its compiler part ("3.12.3 (warp) [go1.x]") so
platform parses it.

### 7.67 Native classes as C types

A class a Go module defines (goClass) stands for a type CPython defines in C, and behaves as one:

- **Getsets and members are descriptor objects**, getset_descriptor and member_descriptor (a
  descriptor record holding the name, the owner, the getter builtin and the setter), not
  properties. Both are data descriptors; assigning a getset without a setter fails with "attribute
  'x' of 'T' objects is not writable", a read-only member with "readonly attribute", a T_BOOL or
  T_INT member checks the value's type. The class dict holds the members, then the getsets, in
  CPython's declared order. `_io` uses them (closed, raw, encoding, `_finalizing` ...).
- **No tp_new**: calling such a class, or a subclass that defines no `__new__`, raises "cannot
  create 'T' instances" (`_csv.reader`, weakref.ProxyType). **No Py_TPFLAGS_BASETYPE**: deriving
  from it raises "type 'T' is not an acceptable base type" (the proxy types).
- Its name in messages is tp_name (§7.65).

property's deleter now runs on `del obj.attr` (it never did), and a class body calls
`__set_name__` on builtin values too, as `_PyObject_LookupSpecial` finds property's, so a property's
"has no setter/deleter" names it.

### 7.68 _csv and atexit

`_csv` ports CPython 3.12's Modules/_csv.c: Dialect (dialect_new's argument handling, defaults from a
registered name or any object's attributes, its type checks and messages, its getsets and members),
the reader's state machine (NUL is data since 3.11; only QUOTE_NONNUMERIC converts unquoted fields
to float in 3.12's reader), the writer's join (quoting modes, escaping, the single empty field), the
dialect registry `_dialects` and field_size_limit. reader and writer are native classes without a
tp_new. warp's `_csv.py` is gone.

atexit ports Modules/atexitmodule.c: the callbacks in registration order, unregister leaving an empty
slot that `_ncallbacks` still counts, newest first at the end of the run, a failing callback (a
SystemExit too) reported through sys.unraisablehook as "Exception ignored in atexit callback".
warp's atexit.py is gone.

### 7.69 Context variables

`_contextvars` ports Python/context.c, and contextvars.py is CPython's. The current Context is per
thread (a new thread's starts empty, as in 3.12), not one global: warp's contextvars.py had one. A
Context's mapping is a dict that is never changed once made; ContextVar.set and reset replace it
with a copy, so an iteration or an earlier copy keeps its snapshot as CPython's HAMT gives it (set
costs a copy of the variables a context holds, which programs keep few). Context.run refuses a
context already entered; ContextVar.reset checks the token's use, variable and context in
CPython's order. Context, ContextVar and Token are final native classes; ContextVar and Token
take `[]` (GenericAlias); Token.MISSING's type is `Token.MISSING`.

### 7.70 struct

`_struct` ports Modules/_struct.c and struct.py is CPython's (warp's turned ValueErrors into
struct.error). The byte-order prefix counts only as the first character; native sizes and alignment
follow the host's C (long is 4 bytes on Windows), standard ones are fixed and have no n, N or P.
Integers take `__index__` and report CPython's range message; P takes negative values as signed; a
native f packs an overflowing float as inf while a standard one raises OverflowError, as e always
does (PyFloat_Pack2's rounding, done directly from the double). Struct is a base type whose
`__init__` parses the format; pack_into and unpack_from take negative offsets with CPython's
checks; iter_unpack gives an unpack_iterator. The module functions share a cache of parsed formats
with memoryview, which maps a packing failure to its own messages (an out-of-range value is a
ValueError, a wrong type a TypeError). floatArg is now PyFloat_AsDouble (`__float__`, then
`__index__`), for math's functions as well.

### 7.71 Hashes

The hash modules are CPython 3.12's default build: `_hashlib` as OpenSSL provides it (HASH, HASHXOF,
HMAC, new with OpenSSL's names, the openssl_* constructors, pbkdf2_hmac, scrypt with OpenSSL's
parameter and memory checks, hmac_new, hmac_digest, compare_digest, openssl_md_meth_names,
`_constructors`) and the builtin `_md5`, `_sha1`, `_sha2`, `_sha3` and `_blake2`, each with its
own types, constructor arguments and messages. hashlib.py and hmac.py are CPython's; warp's
`_hashlib` (update/digest/sizes over a hand-written hashlib.py) is gone. The digests are Go's (MD5,
SHA-1, SHA-2, SHA-3, SHAKE) and warp's own where Go has none: BLAKE2b and BLAKE2s with the whole
parameter block (salt, personalization, tree parameters), RIPEMD-160 and SM3. A hash object keeps
its state in its native record as the bytes the hash marshals to; copy() copies them, an HMAC keeps
its inner and outer keyed states. `_operator._compare_digest` shares compare_digest.

### 7.72 Locale

`_locale` ports Modules/_localemodule.c on a host whose locales are C (POSIX) and C.UTF-8, as a
minimal glibc system has them: setlocale takes those names as glibc does (POSIX reads back as C,
C.utf8 and C.UTF8 as given, "" from LC_ALL, the category's variable or LANG through hostos.Env), any
other is "unsupported locale setting", and a query of LC_ALL is glibc's composite name when the
categories differ. The categories are per runtime; at start-up LC_CTYPE is what CPython's start-up
leaves (the environment's locale when the host has it, else C.UTF-8 by PEP 538's coercion, C when
LC_ALL names a missing one). localeconv, nl_langinfo, strcoll (code point order) and strxfrm are
the C locale's; gettext and its kin have no catalogs. The category constants are the host's
(glibc's, macOS's, Windows'); nl_langinfo's are glibc's. locale.py is CPython's; warp's C-only
locale.py is gone.

### 7.73 Signals

A program's signals are its runtime's, not the host process's (which belong to the embedder):
`_signal` ports Modules/signalmodule.c over per-runtime state (handlers, pending signals, the
blocked mask, the wakeup fd, three interval timers). Signals come from raise_signal, alarm and
setitimer (ITIMER_REAL by wall clock, ITIMER_VIRTUAL by user and ITIMER_PROF by process CPU time),
pthread_kill, os.kill of the program's own pid, and the embedder's Runtime.Signal, which the CLI
calls for the signals it receives (SIGINT, SIGTERM, SIGHUP, SIGQUIT, SIGUSR1/2, SIGWINCH, SIGALRM,
SIGXCPU; the CLI also ignores SIGPIPE, as CPython does). os.kill of another pid goes to the host
only through the optional hostos.Killer, which the real host implements with kill(2).

A tripped signal sets a pending bit, sets the GIL's drop flag and preempts native code (the yield
exit the GIL handoff uses), so the next safe point, a back edge, a call or a yield exit, runs the
handler in the main thread: switchPoint's slow path dispatches, and takeGIL keeps the drop flag
set while a signal waits for the main thread. A thread waiting in block (sleep, a lock, join)
wakes, runs the handler and waits on (PEP 475). raise_signal and pthread_kill run the handler
before they return, as CPython's do. SIG_DFL applies the default action: for most signals the run
ends as the process would (SignalExit: no finally, no atexit), and the CLI then dies by the signal
(rt_sigaction's SIG_DFL first on Linux, as Go's runtime ignores some signals); the stop signals and
SIGCHLD, SIGCONT, SIGURG, SIGWINCH are ignored. CPython's start-up handlers are kept (SIGINT raises
KeyboardInterrupt, SIGPIPE and SIGXFSZ are ignored), and an uncaught KeyboardInterrupt ends the CLI
by SIGINT (status 130). The constants are the host's (glibc's, macOS's, Windows'); strsignal is
glibc's text. A blocking host call made while holding the GIL (a read of stdin) delays a handler
until it returns. Runtime.Interrupt stays the embedder's hard stop. signal.py is CPython's.

Two CPython details came with it: a program given with -c or on stdin shows no source lines in
its tracebacks (3.12), and BufferedWriter.write follows bufferedwriter_write (a failed write of
the old buffer keeps it, data written straight to the raw stream is lost on failure), so a broken
pipe ends as CPython's does.

### 7.74 cmath

cmath ports Modules/cmathmodule.c: every function's algorithm for finite arguments (the rescaling
for huge and subnormal parts, Kahan's formulas that keep the branch cuts continuous, cosh's and
sinh's care where cosh(x) alone overflows) and errno handling (a domain error is ValueError, a
range error OverflowError), phase's ERANGE when glibc's atan2 underflows to zero, polar, rect,
isclose, and arguments through `__complex__`, `__float__` and `__index__` (PyComplex_AsCComplex).
The special-value tables for infinite and NaN parts are generated by gen/pycmath from CPython 3.12
(cmath_tables.go). Go's math.Atan2 takes the wrong sign for a tiny negative y over a huge negative
x; atan2 corrects it for cmath, math.atan2 and complex powers. Results agree with CPython bit for
bit except where Go's hypot, exp, log1p and trigonometric functions differ from glibc's in the last
bits, which glibc parity (batch H) settles.

### 7.75 zlib

zlib ports Modules/zlibmodule.c over internal/zlib, a Go port of zlib 1.3's deflate.c, trees.c,
inflate.c and inftrees.c (inflate decodes symbol by symbol; inffast.c only speeds that up). Go's
compress/flate makes valid streams but not zlib's bytes, and keeps no state to copy, so streams
differ from CPython's and Compress.copy() is impossible over it. The port's streams, return codes
and messages are zlib's: fuzzing against the system zlib 1.3 through ctypes (levels, strategies,
window and memory sizes, dictionaries, flush patterns, copies, output buffers down to one byte)
found no difference over 1,100 streams and 740 corrupt inputs. The gzip header's OS byte is the
host's, as zlib's build sets it.

A stream's state holds no pointers and lives, with its window, hash chains and pending output, in a
bytes cell of the object's record: the memory cap covers it, the collector frees it, copy() copies
the bytes, and each call binds the state afresh at the arena's current address. The module glue is
CPython's: Compress, Decompress and _ZlibDecompressor (unused_data, unconsumed_tail, eof,
needs_input, max_length, zdict on NEED_DICT), _BlocksOutputBuffer's block sizes (deflate's stored
blocks follow the output buffer, so level 0 matches byte for byte), zlib_error's messages, a stream
ended by flush() keeping its last message, and Argument Clinic's argument errors through a port of
_PyArg_UnpackKeywords (clinic.go). The GIL stays held while zlib runs. Builtin call errors now name
the function as _PyObject_FunctionStr does (zlib.crc32(), str.join()).

### 7.76 bytes formatting and bytes subclasses

bytes % args and bytearray % args port _PyBytes_FormatEx (PEP 461): %b and %s through the buffer
protocol or __bytes__, %a and %r through ascii(), the integer and float conversions as
_PyUnicode_FormatLong and PyOS_double_to_string make them, %c of an int or a one-byte bytes, and
mappings for %(key)s. bytes and bytearray join the builtin types a class may derive from (§7.13):
the instance carries the value, methods run on it, memoryview exports it with the instance as obj,
and a bytearray subclass's repr names its class.

### 7.77 Generator attributes and expression lines

Generators, coroutines and async generators have CPython's __name__ and __qualname__ (assignable),
their code, running and suspended flags, the delegate of a suspended yield from or await
(gi_yieldfrom, cr_await, ag_await) and gi_frame: a running generator's live frame, a suspended
one's snapshot of its parked registers at the line it resumes from, None once it ends. cr_origin
records the creating frames when sys.set_coroutine_origin_tracking_depth asks. Their repr names
the qualname and address.

Every expression on another line than the code around it is attributed to its own line, as CPython
locates each instruction at its node; before, only calls were, so a lambda's or generator
expression's body, or a comprehension inside a lambda, reported line 0.

### 7.78 _collections

_collections ports Modules/_collectionsmodule.c: deque (maxlen, rotate, insert, index's bounds, the
sequence slots, rich comparison, copy and pickling, the state count that raises "deque mutated
during iteration" from iterators and scans) with its _deque_iterator and _deque_reverse_iterator
types, and defaultdict (default_factory a T_OBJECT member, __missing__ through the instance's own
__setitem__, copy, __reduce__, |). A deque's items are a ring in a tuple cell of its record, so
appends and pops at both ends are O(1); the old deque kept a list and maxlen as instance attributes.
_count_elements and _tuplegetter are accelerators (absent with Options.NoAccelerators); collections' OrderedDict and
Counter are its Python classes (the warp-only Counter, OrderedDict and namedtuple of _collections
are gone).

Three runtime rules came with it. A native class marked pkNoDict (a C type without tp_dictoffset:
deque, defaultdict, the zlib objects) gives its instances no __dict__, as __slots__ = () would,
while a Python subclass without __slots__ gets one. Deleting a T_OBJECT member passes its setter
NULL. And an operation no operand took fails with the left sequence's own message ("can only
concatenate list (not "tuple") to list", "can't multiply sequence by non-int"), as sq_concat and
sq_repeat say.

### 7.79 itertools

itertools ports Modules/itertoolsmodule.c. Its types are builtin types over the iterator record the
VM already steps natively (RecTool): the module binds the types, not constructor functions, and each
record holds the state its C object does, so the engines follow the C ones step for step (count's
fast and slow modes, islice's next and cnt, the index and cycle arrays of product, combinations and
permutations, groupby's current grouper, tee's data objects of 57 values linked as they fill). The
constructors parse as Argument Clinic and the hand parsers do; __reduce__ and __setstate__ return
and take CPython's states, with 3.12's DeprecationWarning; tee, _tee and _tee_dataobject are new;
count and repeat have their reprs and a class may derive from every type CPython lets one derive
from. Their dicts come from CPython through gen/pytypes. Builtin functions now carry their module
(__module__, and _PyObject_FunctionStr in call errors), the itertools types their tp_name in
messages, and an unbound value-type method called on a subclass's instance (dict.pop(od, k)) runs
on the value the instance carries, as the bound one already did.

### 7.80 binascii and hex

binascii ports Modules/binascii.c at v3.12.3: uuencode (a2b_uu reads an empty buffer's terminator,
as the C does), base64 (a2b_base64's lenient and strict modes follow the C loop), hex, crc_hqx,
crc32, and quoted-printable, which was missing; ASCII str arguments go through
ascii_buffer_converter and every function parses as Argument Clinic does. The old binascii was Go's
encoding packages with loose arguments. bytes.hex, bytearray.hex, memoryview.hex and binascii's hex
share a port of _Py_strhex_impl (sep must be one str or bytes character, ASCII unless the result is
bytes), and the hex methods take keywords.

### 7.81 errno

errno's names are errnomodule.c's at v3.12.3, in the order it adds them, each the host's C library
defines, with x/sys/unix's values (gen/pyerrno writes errno_tables_linux.go and _darwin.go);
errorcode keeps the last name added for a number, as PyDict_SetItem leaves it. The old list was every
name Go knows (EFSCORRUPTED, EHWPOISON) and missed EOPNOTSUPP and EUCLEAN. Windows still lists Go's
names; errnomodule.c's WSA branch is not generated yet.

### 7.82 array and the buffer protocol

array is arraymodule.c at v3.12.3 (arraymod.go). An array is a native-class instance whose record
holds the typecode, the items in the host's layout in a bytearray cell, and array_resize's
`allocated` (so `__sizeof__` follows its over-allocation). Keeping the items in a bytearray gives
arrays the bytearray's export count: memoryview (format and item size from the typecode, the array as
`obj`) counts against it, and every resize is refused with array's BufferError while a view lives,
after a collection has released the views the program dropped. CPython's test_array passes in full
(813 run; the 54 skips are `cpython_only` and `sys.getrefcount`).

The buffer protocol now has one entry for consumers: `bufferOf` gives an array's bytearray, the view
a class's own `__buffer__` returns (PEP 688, any class), or the value itself, and `isBuffer` is
PyObject_CheckBuffer for an instance. bytes(), bytearray(), join, `+`, `%b`, int(), float(),
compile(), marshal, struct, hashlib, zlib, binascii, re, readinto, UnicodeDecodeError and the
memoryview comparison go through it. `__buffer__(flags)` follows each exporter's getbuffer slot:
`FORMAT` decides between the typecode and `B`, bytes refuses `WRITABLE`, and a memoryview checks the
contiguity requests and flattens without `ND`; a view made by a memoryview's `__buffer__` has that
view as `obj` and keeps it from `release()` (`mvExports`, a field added to RecMemView).
`__release_buffer__` releases only a view the object exported.

Native classes gained what arrays needed: sequence slots (markSeqSlots: the methods standing for
sq_concat and sq_repeat come after both operands' numeric methods, a repeat by a non-index is
"can't multiply sequence", and a direct `__mul__(1.5)` raises as wrap_indexargfunc does; deque uses
it too), weak references for a class without a `__dict__` (markWeakList: array, deque; itertools'
tee objects), and a type-qualified name in call errors (`array.append() takes no keyword
arguments`). int() and float() read buffers; `seq * n` past ssize_t, or past it once multiplied by the
length, raises CPython's OverflowError or MemoryError instead of overflowing the budget check.

### 7.83 The tokenizer and _tokenize

internal/py/pytok is Parser/tokenizer.c and Parser/token.c at v3.12.3: indentation, the paren and
f-string mode stacks (PEP 701), numbers, strings, type comments, async/await for old feature
versions, and the errors and SyntaxWarnings tokenizer.c raises, with its pointers kept as offsets
into the buffer. Readline input (the _tokenize module) and UTF-8 string input
(_PyTokenizer_FromUTF8, for the parser port) are ported; FILE* and interactive input are not, warp
reads files and runs its REPL itself. The decoding helpers follow CPython's UTF-8 decoder, so
"replace" text and UnicodeDecodeError positions match.

_tokenize.TokenizerIter is Python-tokenize.c. Its state lives as bytes in the iterator's record
(pytok.Marshal) and the tokenizer is rebuilt for each token, as zlib's objects keep theirs. With it
CPython's tokenize.py, token.py, __future__.py, doctest.py, pdb.py, bdb.py, cmd.py, code.py,
codeop.py and dis.py are vendored unchanged. The token stream equals CPython's for all 617 files of
the laptop's CPython 3.12 Lib, and errors, offsets and warnings match on the error cases in
testdata/tokenizemod.py. doctest's runner and pdb still need sys.settrace and sys.gettrace, which
need a frame object per activation: frames are snapshots today (§7.77's gi_frame gap).

### 7.84 Processes (design)

The second OS pass adds child processes, on the same footing as §7.49: interfaces in hostos that the
real host implements and an embedder may refuse, CPython's modules over them.

- *Spawning, not forking.* A Go process cannot fork and keep running Go: only the forking thread
  survives, the runtime's other threads do not. So os.fork, os.forkpty and register_at_fork do not
  exist, as on Windows CPython, and every child is a fork immediately followed by an exec, which
  is what _posixsubprocess.fork_exec and os.posix_spawn ask for anyway. preexec_fn, which runs
  Python in the child between the two, is refused with the RuntimeError CPython raises where it
  cannot run it.
- *hostos.Spawner* (optional; the real host implements it on Unix with syscall.ForkExec and
  wait4): `Spawn(path string, argv, env []string, attr SpawnAttr) (pid int, err error)` with the
  child's descriptors as host files by number, its directory, setsid, a process group, uid, gid and
  groups, and the signal reset; `Wait4(pid, options int) (pid, status int, rusage Rusage, err)`.
  A host without it reports ENOSYS from the calls that need it.
- *_posixsubprocess.fork_exec* is Modules/_posixsubprocess.c: argument checks and conversions,
  the executable list tried in order (ENOENT and ENOTDIR move to the next, as the child's execv
  loop does), close_fds and pass_fds by passing exactly the child's descriptors. A child that never
  execs reports through errpipe_write as CPython's child does ("OSError:<errno hex>:noexec" and
  friends); Go's ForkExec reaps that child itself, so the runtime returns a pid from a reserved range
  above any kernel pid and answers waitpid for it with the exit status 255 CPython's child leaves.
  child_umask is applied around the spawn on the host's umask, which is process-wide.
- *posix* gains the wait family (waitpid, wait, wait3, wait4, waitid, waitstatus_to_exitcode and
  the W* macros and constants), the process-group and session calls, times and the remaining
  constants, each through hostos.Spawner or the Process interfaces.
- *select* is Modules/selectmodule.c over the descriptors' host file numbers: select(), poll(),
  epoll on Linux and kqueue on macOS, so CPython's selectors.py and subprocess.py run unchanged. A
  descriptor whose file is not a host file (an embedder's in-memory file system) has no number to
  wait on: select() raises EBADF and poll() reports POLLNVAL, as for a closed one. Waits run with
  the GIL released, in 50ms slices so signal handlers and an interrupt are seen (PEP 475).
- *The program's own streams.* A child redirected nowhere gets the program's stdin, stdout and
  stderr. When one is an embedder's reader or writer rather than a host file, the child's output
  is pumped through a pipe into it (writes to it are serialized, and the run waits for the pumps to
  drain, as a shell waits for a pipeline), and its input is end of file: input the program may
  still want is not handed to the child.

Built so far: hostos.Spawner on Linux and macOS, _posixsubprocess.fork_exec, waitpid, wait,
waitstatus_to_exitcode, the W* macros and constants, select(), poll and epoll, with CPython's
subprocess.py and selectors.py vendored unchanged; subprocess.run, Popen.communicate, timeouts,
terminate, shell=True and a warp child run as under CPython (testdata/unix, testdata/linux; the
program harness now also runs testdata/unix on Linux and macOS and testdata/<GOOS>). kqueue and
kevent on macOS keep the arrays kevent(2) reads in memory the Go collector does not scan, since
struct kevent's udata is a pointer type that may hold any integer (testdata/darwin; its want comes
from CPython 3.11, which agrees with 3.12 there, the arm64 test machine having no 3.12). The resource module
(Modules/resource.c) runs over hostos.Limiter, which the real host implements with getrusage,
getrlimit, setrlimit and, on Linux, prlimit; a limit is the process's, so setting one limits the
embedding process too. wait3 and wait4 return its struct_rusage. Still to come: waitid, the
session and process-group calls, and os.posix_spawn.

### 7.85 Sockets

_socket is Modules/socketmodule.c over an optional hostos.Net, so an embedder decides whether and
where a program may connect, and CPython's socket.py runs unchanged above it (then asyncio, http and
the rest of the stdlib that sits on sockets).

- *hostos.Net* (optional; the real host implements it with the socket system calls on Linux and
  macOS) speaks host descriptors and addresses of its own types (hostos.SockaddrInet4, Inet6,
  Unix), so its interface names no system package: Socket, Socketpair, Bind, Connect, Listen,
  Accept, Getsockname, Getpeername, Getsockopt, Setsockopt, Shutdown, Sendto, Recvfrom, Sendmsg and
  Recvmsg; name resolution (GetAddrInfo, GetNameInfo, the services and protocols databases) goes
  through it too. The real host resolves with Go's resolver, which reads /etc/hosts and
  /etc/resolv.conf as the C library does, and maps its errors onto EAI_* codes.
- *A socket is a program descriptor* over the host's socket, as files are, so fileno(), os.close,
  select and selectors see one table. The host socket is always non-blocking: a blocking or timed
  operation waits for readiness with poll(2) with the GIL released (the waits of §7.84), so other
  threads run, signal handlers run and an interrupt ends it; the program-visible blocking flag is
  the descriptor's, as getblocking(), gettimeout() and os.get_blocking report it. This is what
  sock_call_ex does for a socket with a timeout, applied to blocking ones as well.
- *Addresses* convert as getsockaddrarg and makesockaddr do: AF_INET (host, port), AF_INET6
  (host, port, flowinfo, scope_id), AF_UNIX (a path, or Linux's abstract names), with the same
  errors. The other families travel as raw struct sockaddr bytes (hostos.SockaddrRaw) that the
  runtime lays out per system: on Linux AF_NETLINK, AF_QIPCRTR, AF_VSOCK, AF_BLUETOOTH (L2CAP,
  RFCOMM, HCI, SCO), AF_PACKET, AF_TIPC, AF_CAN (raw, BCM, ISOTP, J1939), AF_ALG and AF_RDS; on
  macOS PF_SYSTEM's control sockets. Interface names resolve through hostos.Net.Interfaces.
- *Arguments* parse as the C code's PyArg_ParseTuple formats do (parseTuple, a port of getargs.c's
  converters), so arity, type and overflow errors read as CPython's.
- *A descriptor that came from elsewhere* (received over SCM_RIGHTS, inherited) keeps its own
  O_NONBLOCK until socket(fileno=) adopts it, which makes it non-blocking on the host like the
  sockets made here; its program-visible flag stays as it was. O_NONBLOCK belongs to the open file
  description, so the descriptors one dup made share it.
- *Constants* are generated per system from CPython (gen/pysocket), as errno's are, so the names a
  platform's CPython has and their values are the ones warp has there.
- Not in this pass: ssl (a TLS port of its own), Windows. On macOS the address calls go through
  golang.org/x/sys, whose IPv6 addresses carry no flow label: a flowinfo given is not sent.

### 7.86 Descriptor I/O, fcntl, system configuration and fatal signals

- *A read or write of a descriptor* (os.read, os.write, FileIO) behaves as the system call on a
  descriptor with the program's O_NONBLOCK (fdIO). One that can wait (a pipe, socket, terminal or
  device; a regular file never does) waits for readiness with poll(2), the GIL released, in the
  sliced waits of §7.84: other threads run, signal handlers run between slices (PEP 475) and an
  interrupt ends it. A non-blocking one fails with EAGAIN when it is not ready (FileIO answers
  None, as CPython's does), and a write to it is cut to PIPE_BUF, what readiness promises.
- *fcntl* is Modules/fcntlmodule.c over an optional hostos.FileControl (fcntl(2), ioctl(2),
  flock(2), struct flock locks), implemented by the real host's Process. The program's own flags
  answer F_GETFD, F_SETFD, F_DUPFD, F_DUPFD_CLOEXEC, FIOCLEX, FIONCLEX, FIONBIO and the O_NONBLOCK
  bit of F_GETFL and F_SETFL; everything else reaches the host descriptor. A lock that would wait
  (flock without LOCK_NB, F_SETLKW, lockf) is polled for with its non-waiting form under the backoff
  of the wait family, so a signal handler or an interrupt still runs while it waits.
- *Constants* of posix, fcntl and _socket are generated per system from CPython's (gen/pyconsts);
  Windows keeps nt's hand-written list.
- *sysconf, confstr, pathconf, fpathconf* go through an optional hostos.SysConf. On macOS the real
  host calls the C library's own, through libSystem trampolines as golang.org/x/sys calls libc. On
  Linux warp links no C library, so the real host ports glibc 2.39's (as Debian and Ubuntu build
  it): the library's constants generated from glibc (gen/glibcconf), the computed answers as glibc
  computes them (limits, the auxiliary vector, /proc, /sys, sysinfo, statfs by file system, the x86
  cache leaves or aarch64's CTR_EL0). glibc's own version strings (_CS_GNU_LIBC_VERSION,
  _CS_GNU_LIBPTHREAD_VERSION) are unknown names, as on a C library that is not glibc. Go raises
  the soft RLIMIT_NOFILE at start-up, so _SC_OPEN_MAX reads the raised limit.
- *Code objects* answer replace() over the fields they carry, and a generator keeps the code its
  function had when called (gi_code), so types.coroutine's CO_ITERABLE_COROUTINE makes it awaitable.
- *Fatal signals*: Go receives every signal for the embedding process, so a signal whose
  disposition is SIG_DFL with a terminating default would wait for the program's next safe point,
  and never come while it sits in a system call. The runtime keeps the set of such signals that are
  not blocked (Runtime.SignalFatal); the CLI ends the process by the signal at once for those, as
  the kernel would, and hands the rest to Runtime.Signal.
- *_scproxy* is urllib's reader of the macOS proxy settings, over an optional hostos.ProxyConfig.
  A Go module exists only where its spec's present predicate holds, so a host without the interface
  has no _scproxy, as CPython builds it on macOS only. The real macOS host calls
  SCDynamicStoreCopyProxies and the CoreFoundation accessors through trampolines into the two
  frameworks, as sysconf calls libSystem.

### 7.87 Range loops and the native tier's global assumptions

The compiler counts `for t in range(...)` itself (a literal step or none), but the name range can
be anything at run time: a module-level def, a store through globals(), builtins.range replaced.
OpPyRangeGuard starts the counted loop: it falls through when the callee register holds the
builtin range and both bounds are ints, and jumps otherwise to a loop over what calling the callee
with the source's arguments gives. Callee and arguments sit in consecutive registers, as a call
takes them, so the fallback calls with exactly what the source evaluated, in CPython's order. The
fallback's own range loops iterate (isRangeLoop is off while it is compiled), so a nest is compiled
once more, not once per level; a range(X()) with __index__ or a bound of an int subclass runs the
fallback too.

The native tier reads two kinds of globals as constants: a module function bound by exactly one def
(ConstGlobals, by identity with the pooled function object), and range read through a name the
program never stores (TRange, holding no value: the guard reading it lowers to nothing, its register
keeps the interpreter's value and stays out of the exit maps). Neither holds statically: another
module, setattr on the module, globals() or unittest.mock can rebind them. Each spec lists both
(Spec.Globals, Spec.Builtins); the runtime watches those program names (watchedGlobals, checked in
setGlobalAt, the one writer of the program's global slots) and every change to the builtins dict
(dictSet, dictDelete, adopt), and moves globalsEpoch on any of them. Native entry, a cached call
site and OSR check a specialization again when the epoch moved, and a call exit that returns with
the assumptions broken finishes the frame interpreted from the next pc. A guard whose operands the
inference cannot prove leaves the fallback reachable, which keeps that function interpreted.

The one window left: a thread switch at a native loop's yield exit lets another thread rebind a
watched global while the loop runs, and the loop keeps its assumption until its next call exit or
return. Yield sites carry no bytecode pc to deopt at; the upgrade is for the codegen to record each
yield's target block, which pylower maps to its loop header pc, so the native tier can finish the
frame interpreted there.

### 7.88 Terminals: termios, openpty, ttyname

termios (Modules/termios.c) runs over hostos.FileControl's ioctls, as fcntl.ioctl does; its
constants are CPython's own (gen/pyconsts). warp links no C library, so termios_{linux,darwin}.go do
what the host's would: on Linux glibc 2.39's conversion between its 32-entry struct termios and the
kernel's 19-entry one (TCGETS/TCSETS*), with the speeds in c_cflag's CBAUD bits and IBAUD0 for an
input speed of 0, and its ioctls for tcsendbreak, tcdrain, tcflush and tcflow; on macOS Apple's,
whose struct is the kernel's (TIOCGETA/TIOCSETA*), tcsetattr's TCSASOFT, a 0.4 s break, and tcflow
writing the STOP or START character. os.openpty and os.ttyname go through an optional hostos.Pty:
glibc's openpty (/dev/ptmx, TIOCGPTPEER) and ttyname_r (/proc/self/fd, then /dev/pts and /dev) on
Linux, Apple's (TIOCPTYGRANT, TIOCPTYUNLK, TIOCPTYGNAME; F_GETPATH) on macOS. os.login_tty and
os.forkpty change the host process's controlling terminal and fork; they wait for processes (§7.84).

### 7.89 Instance layouts: __dict__, __weakref__ and solid bases

A class's instance layout is type_new's (CPython 3.12.3). Its best base is the base whose solid base
(the nearest type up tp_base whose tp_basicsize or tp_itemsize differs from its own solid base's) is
the most derived, two unrelated solid bases being "multiple bases have instance lay-out conflict". It
adds a __dict__ when that base has none, and a weak-reference list when that base has none and no
item size (so int, bytes and tuple subclasses take no weak references), unless __slots__ leaves them
out, in which case another base that has them gives them; a __dict__ or __weakref__ slot the class
already has is an error. The class that adds one gets the __dict__ or __weakref__ getset (a native
getset over subtype_dict, subtype_setdict and subtype_getweakref). Builtin types' layouts are
CPython's own, generated by gen/pytypes (cpythonLayouts: tp_basicsize, tp_itemsize, whether
tp_dictoffset and tp_weaklistoffset are set, the solid base); a class keeps its layout under a
private entry (pkLayoutInfo: the two flags, the two sizes, its solid base), each real slot adding a
pointer to the basic size and the managed dict and weak list adding nothing, as in 3.12. A native
class is a C type: it keeps no layout, is its own solid base, and its dict and weak references are
what its __slots__ and module's marks say. Weak references to instances follow the layout, exception
instances included.

### 7.90 pwd and grp

pwd and grp (Modules/pwdmodule.c, grpmodule.c) run over an optional hostos.Users. On macOS the real
host asks Directory Services through libSystem's getpwnam_r, getpwuid_r, getpwent and their group kin
(trampolines, as sysconf). On Linux glibc consults NSS; warp links no C library, so the real host
reads the "files" source as nss_files does, /etc/passwd and /etc/group with the first match winning,
and the other NSS sources (systemd-userdb, sssd, LDAP) stay out of its reach, as for Go's own os/user
without cgo. The uid and gid arguments convert as _Py_Uid_Converter does, including its quirk of
calling a long the 32-bit id truncates "less than minimum".

### 7.91 C function argument parsers; vectored I/O

A C module function's argument check differs by the parser CPython generated for it: METH_NOARGS
("posix.getpid() takes no arguments (1 given)"), METH_O, _PyArg_CheckPositional ("read expected 2
arguments, got 1"), the PyArg_ParseTuple format a pid_t converter still falls back to ("kill() takes
exactly 2 arguments"), or _PyArg_UnpackKeywords, which also takes keywords. gen/pysigs records each
function's parameters and parser from CPython 3.12.3 (argsig_data.go), the parser classified by the
error a call with one argument too many raises, and modFn checks a call to a function the table
holds as that parser does before the implementation runs. A function CPython lets take keywords now
takes them even where warp registered it by position, and a keyword function no longer reads extra
positionals as its keyword-only parameters. TestPosixSigsAgree holds each posix registration's counts
and names to the table. The table covers posix; adding a module to gen/pysigs extends it.

os.readv, writev, preadv and pwritev request each buffer as iov_setup does (PyBUF_WRITABLE for a
read, C-contiguous), then move the bytes through Go buffers, since an arena buffer cannot be held
while the GIL is released; the requested views keep each exporter from resizing meanwhile. On Linux
preadv and pwritev are preadv2(2) and pwritev2(2), so flags and offset -1 behave as CPython's; on
macOS a flag is NotImplementedError before the call. A positional call does not wait for readiness,
as the kernel refuses it on anything that could block. os.pipe2 lets the kernel check its flags;
the host descriptors stay close-on-exec and blocking, and O_CLOEXEC and O_NONBLOCK become each end's
inheritable and nonblock state, as for every warp descriptor.

### 7.92 path_t: dir_fd, follow_symlinks, descriptor paths

The posix path functions convert their path as path_converter does (pathconv.go): str through the
file system encoding, bytes as they are, an os.PathLike's __fspath__ result, None where the
argument is nullable, an index where the function takes a descriptor, with path_converter's errors
naming the function and argument. dir_fd, src_dir_fd and dst_dir_fd go through dir_fd_converter or
dir_fd_unavailable by the platform's HAVE_*AT, and the checks of the combinations a function
refuses (dir_fd without a path, dir_fd with a descriptor, a descriptor with follow_symlinks=False)
are posixmodule.c's, in its order. A program's file system is path-based and its working directory
a path, so a dir_fd resolves through the path the host names for the directory now
(hostos.FdPather: /proc/self/fd, F_GETPATH), refused as ENOTDIR when the descriptor is not a
directory and ignored for an absolute path, as openat(2) does. The flags a plain file system lacks
go to an optional hostos.AtFS: access by the effective ids, and not following a last link for
access, chmod, link and utime. On Linux chmod without following is glibc's fchmodat: fchmodat2(2),
else an O_PATH open refused for a link, so a link's chmod is NotImplementedError as in CPython.
fstatvfs, futimens and macOS's lchflags are host calls on the descriptor (FdStatFSer, FdTimer,
Flagser), not the path the file was opened by. posix._have_functions lists the HAVE_* labels whose
functions warp has, so os.supports_fd, supports_dir_fd and supports_follow_symlinks are CPython's
and the stdlib takes its descriptor paths: os.fwalk exists and shutil.rmtree walks by descriptor.
Linux's HAVE_EVENTFD, HAVE_FEXECVE and HAVE_MEMFD_CREATE join the list with those functions. The
functions raise their audit events, and FileIO, not io.open, raises "open" with its open flags.

Two differences of the path model stay. A working directory that was deleted lists as empty in
CPython, whose working directory is an inode; warp's is a path, so it is not found. statvfs and
pathconf of descriptor -1, which path_t takes as no path, reach glibc with a NULL path and crash
CPython; warp raises EFAULT, as stat(-1) does in CPython.

### 7.93 The ast module

`ast.parse` is `compile(source, filename, mode, PyCF_ONLY_AST)`: the tree the parser builds, as
the node objects of `_ast`. `compile()` of such a tree validates it and compiles it. Both need the
parser's tree to be CPython's, so parsing and lowering are two steps, as in CPython (pegen, then
the compiler):

- *The parser* builds the tree the source spells: a docstring is an expression statement, an
  annotated assignment an AnnAssign, try/except* a TryStar, a literal a Constant with its kind
  ("u" for a u-prefixed string), names and attributes unmangled, every expression with its
  context (Load, Store, Del). Every node carries its span, the byte offsets of its first and last
  source bytes, from which `lineno`, `col_offset` (UTF-8 bytes from the line start), `end_lineno`
  and `end_col_offset` follow through a table of line starts, as CPython reports them.
- *Lowering* (parser.Lower) turns that tree into what the compiler takes: the docstring's
  `__doc__` assignment, the `__annotations__` setup and stores (or the strings of `from __future__
  import annotations`), the except* desugaring (§7.33), name mangling in class bodies. It is the
  one place these rewrites happen, so a tree from source and a tree from `compile()` lower alike.
  The compiler's bytecode for every program and stdlib module is unchanged by the split.
- *The node classes* are `_ast`'s, generated from CPython 3.12.3's own (gen/pyast dumps each
  class's name, base, fields with their types and quantifiers, and attributes): AST, the abstract
  sum types (mod, stmt, expr, ...), and their constructors, all in module `ast`. A field that is
  optional (`?`) and the `end_lineno` and `end_col_offset` attributes are None on the class, as
  CPython sets them; a missing required field is absent. `AST.__init__` is ast_type_init (fields by
  position then keyword, its two TypeErrors, other keywords set as attributes), `__reduce__` is
  ast_type_reduce, and `_fields`, `_attributes` and `__match_args__` are CPython's.
- *Conversion.* parser tree to objects is ast2obj: the context and operator instances are shared,
  as CPython's singletons are. Objects to tree is obj2ast with CPython's errors ("required field
  ... missing from ...", "expected some sort of expr, but got ...", "field ... must be a list,
  not ...") followed by PyAST_Validate's checks, then lowering and the compiler.

### 7.94 The standard library as files; source locations

CPython 3.12 runs its standard library from files under `sys._stdlib_dir`
(`<prefix>/lib/python3.12`, `<prefix>\Lib` on Windows) and freezes only the modules its start-up
and `-m` import (`Python/frozen.c`: importlib's bootstrap, `zipimport`, `abc`, `codecs`, `io`,
`_collections_abc`, `_sitebuiltins`, the path modules, `os`, `site`, `stat`, `importlib.util`,
`importlib.machinery`, `runpy`, and the `__hello__` test modules). warp ships the same tree,
unchanged from the v3.12.3 tag, embedded in the binary, and lays it out the same way:

- The runtime mounts the embedded tree read-only at `sys._stdlib_dir` over whatever host it was
  given (`hostos.Mount`): `open`, `os.stat`, `os.listdir`, the import system, `linecache` and
  `inspect` read the files there even under `hostos.None()`, writes there fail with `EROFS`, and a
  path the tree does not have (`site-packages` beneath it, say) is the host's. A directory both have
  lists both.
- `stdlib.Frozen` is CPython's frozen table, origname and package flag included. Those modules
  are frozen (code named `<frozen os>`, `__file__` from the origname under `sys._stdlib_dir`, set
  only once `sys._stdlib_dir` exists, as CPython sets it after importlib's `_install`); every
  other stdlib module is imported from its file, so its `__file__`, `__spec__.loader`
  (`SourceFileLoader`), `co_filename` and tracebacks are a source file's. `sys.path` gets the zip
  entry, the directory and `lib-dynload`, as getpath gives an installed CPython. The compiler bundles
  only frozen modules into a program; a stdlib file's units are cached across runtimes like the
  frozen ones, keyed by their source.
- `sys.prefix` defaults to `/usr/local` (`C:\Python312` on Windows) when the embedder names none,
  and `sys.implementation._multiarch` is CPython's platform triplet, which names the
  `_sysconfigdata_*` module `sysconfig` imports (warp's build variables, one module a platform).

Source locations (PEP 657): every instruction records the source range of the AST node it was
compiled from (`PyFunc.Spans`, run-length by instruction, as `Lines` is), the node located at each
statement and expression, a method call's load at its attribute. The runtime converts a range to
CPython's line and UTF-8 byte columns with the source text it holds. One instruction is one code
unit: `tb_lasti` and `f_lasti` are twice the instruction index, `co_positions()` yields one
location an instruction and `co_lines()` two bytes an instruction, which is the arithmetic
`traceback.py` relies on. The native report draws `tb_displayline`'s carets (`carets.go`): the
failing columns, a binary operator or a subscript's brackets picked out of the segment with warp's
parser, nothing when the carets would span the line. A tree compiled from node objects has no
source text, so its instructions carry no ranges.

## 8. Gates

- **JS stays where it is.** Every increment that touches shared code owes the JS gates in AGENTS.md:
  the full `internal/vm` suite, the test262 corpus (bytecode, native, OSR stress) with 0 native
  divergences on amd64 and arm64, and `TestZZCodeFP` byte-identical where the increment claims
  neutrality.
- **Python correctness.** First the spike's programs (lepy `testdata/*.py`, expected output from
  CPython) on every tier: interpreter, auto tier-up, stress (tier up on the first call and loop), and
  AOT. Then the conformance corpus: a pinned subset of CPython's `Lib/test`, one verdict per file,
  run once on the interpreter and once native; any file whose verdict moves is a divergence. The
  subset grows with the language; the non-pass list is diffed every gate, as for test262.
- **Python performance.** A Python gap map against CPython (and PyPy as the JIT reference) once there
  is enough language to write the shapes.

## 9. Later: calls between languages

Not now. What keeps it possible: disjoint kind and tag ranges (a value says which language owns
it), one arena per process-level heap, and a conversion layer at the object-model boundary (a JS
number to a Python float or int, a string copied or viewed, an object wrapped in a proxy of the
other language). A call would be a service exit into the other runtime, not shared op handlers.

## 10. C extensions

Through goffi (already planned for Node-API in JS): load a shared library, call its entry points,
and expose callbacks, without cgo. One loader, callback and handle layer serves Node-API and the
Python C API. Start with the limited API (abi3) and HPy, whose handles map onto an arena handle
table; the full CPython API (what NumPy uses) needs CPython's object layout and reference counts in
native memory and is a separate, later decision. Native extensions run outside the sandbox, so they
are an embedder option, off by default.

## 11. Increments

Each increment ends with its gates passing and is merged on its own.

1. **The table and the encoding.** `Op` becomes `uint16`; bytes 0-1 hold opcode and target high bits
   as in section 3; `Op.Lang()` per section 4; `Artifact.Lang`; `bytecode.Verify`; `.warp` version 5
   with the language field. No new ops.
   Gates: `TestZZCodeFP` byte-identical, full suite, the corpus on amd64 and arm64, and a paired
   bytecode-tier A/B (the gap map with the native tier off, n >= 20, Xeon and M4) for the dispatch
   cost.
2. **`compile.Lowerer` dispatches on the language**, and the first core pieces (block splitting by
   flags, the core ops) move to `internal/compile/core`. Gates: `TestZZCodeFP` byte-identical, full
   suite, corpus.
3. **Python front end on the shared bytecode.** lepy's compiler ported into `internal/py/compiler`,
   emitting core ops and the first py ops into a `bytecode.Artifact` with `Lang = LangPy`.
4. **Python runtime and lowering.** lepy's runtime and lowering ported onto the shared bytecode and
   `internal/compile/core`; the spike's programs pass on all four modes. AOT through `.wpy`.
5. **Language growth**: the in-tree parser, keyword arguments, the object model of section 7, the
   conformance corpus runner and its first pinned subset.
6. **Facade and CLI**: `warp prog.py` runs Python (`-tier bytecode` the interpreter, `-tier native`
   tiering up; `warp py` takes CPython's whole command line, §7.61), `warp -o prog.wpy prog.py` and `warp -o app.wjs app.js` write artifacts, and
   `warp prog.wpy` / `warp app.wjs` run them; an extension that disagrees with the header's language is
   refused (done). A Python entry point in `engine` follows once the Python runtime has options worth an
   embedding API (limits, a deadline, host functions).

### 7.95 .pyc files

sys.implementation.cache_tag was None, so importlib never wrote or read a .pyc and
importlib.util.cache_from_source raised (test_zipimport could not load). A code object now marshals
as warp code (marshal's 'c' holds the unit's .warp artifact, its function index and live constants),
which loads only into a build with the same artifact format and Python compiler. The cache tag is
warp-312-<stamp>, the stamp a hash of bytecode.BuildFingerprint and compiler.Generation, so builds
keep apart in __pycache__; a .pyc of another build is never opened, which matters because
SourceLoader.get_code does not catch a marshal error. The magic number carries the stamp too
(0x8000 | 15 bits of it, above every CPython's): a sourceless or zipped .pyc, which has no tag, is
refused as one of another version. importlib's file keeps CPython's literal 3531; the runtime sets
_frozen_importlib_external.MAGIC_NUMBER and _RAW_MAGIC_NUMBER once the module is up, before anything
reads them. compiler.Generation is hand-bumped like CPython's magic number, whenever the compiler
emits other bytecode for the same source; TestPyBytecodeGolden, a hash of the compiled standard
library, fails until it moves.

### 7.96 Functions capture their builtins (design)

CPython takes a function's builtins when the function is made (Objects/funcobject.c, func_builtins):
_PyEval_BuiltinsFromGlobals reads globals['__builtins__'] (a module gives its dict), and when the
globals have none, the builtins of the frame making the function. A frame of the function reads names
the globals lack from those builtins (LOAD_GLOBAL), and function.__builtins__ and frame.f_builtins
are them. warp read globals['__builtins__'] at every lookup instead (builtinIn), which differs when
the globals' entry is replaced or deleted after the function was made, and for
types.FunctionType(code, globals) whose globals have no __builtins__ (the function inherits its
maker's builtins; warp fell back to the builtins module).

Layout. The shared function cell gains FuncBuiltinsOff = 28 (FuncBodySize 28 to 32): the captured
builtins dict's ref, 0 for the builtins module's dict, which is the common case and cannot be
replaced (builtins.__dict__ is read-only). An 8-byte header plus 32 rounds to the same 40-byte cell
as before, so no function grows; JS functions leave it 0. The collector traces it as an object ref.
Like warp's lookups before it, only a dict (or a module, for its dict) counts as builtins; another
mapping in __builtins__ is not consulted, as today.

Capture. newFunctionIn, the one maker of Python function objects (def, lambda, comprehension and
class-body functions, types.FunctionType), fills it: globals['__builtins__'] when present, else the
running frame's builtins. For the program's own globals (the slot table) the main module's
__builtins__ answers. CPython does this lookup in every func_new too.

Frames. activeFrame (Go) gains builtins: pushFrame takes it from the function's cell, and a body run
against a namespace (a module body, exec, eval, a class body) takes it from that namespace's globals
as CPython's frame does. builtinIn reads the frame's builtins instead of globals['__builtins__'];
f_builtins and function.__builtins__ read the captured value. A lookup costs what it did.

Native tier. Native code runs only functions of the program's globals, and folds builtin range
against the builtins module. Entry additionally requires the function's builtins to be the default
(0); any other function stays on the bytecode tier, so no native code reads another builtins dict.

Tests: a function keeps the builtins it was made with when globals['__builtins__'] is replaced or
deleted later; a mutation of the captured dict is visible; FunctionType(code, {}) inherits its
maker's builtins; f_builtins and __builtins__ agree; test_funcattrs.test___builtins__.

### 7.97 pyexpat

pyexpat ports Modules/pyexpat.c over internal/py/expat, a Go port of the libexpat 2.6.0 CPython
v3.12.3 vendors (xmltok, xmlrole and xmlparse), built as CPython builds it: namespaces, DTD support,
general entities, XML_CONTEXT_BYTES 1024, billion laughs protection and reparse deferral. A
differential test replays 52 documents in 612 parser configurations (chunkings, namespace modes,
handler sets, encodings) against CPython's pyexpat and compares every event, position and error;
test_pyexpat, test_minidom, test_sax, test_pulldom, test_plistlib and test_xmlrpc pass.

A parser's Go side (the expat parser, the flags, the character data buffer) is held by the runtime
under the id its record holds, as the threads and descriptors are; the handlers and the intern dict
are fields of the record, so the collector traces them, and the Go side is dropped when the
collector frees the instance (xmlParserPass, after the finalizers). A handler's exception waits on
the parser, standing for PyErr_Occurred, until the Parse running raises it, as call_with_frame and
flag_error leave it. Handler arguments are evaluated last first, as GCC evaluates the arguments of
the Py_BuildValue calls in the handler macros: the intern dict's order shows it.

Memory. The expat parser's state lives on the Go heap, outside the arena, and grows with what a
document declares and leaves open across Parse calls (tables, pools, the tag stack, an unfinished
token in the buffer). It is charged to the memory cap through a memory-suite hook in the port: the
parser measures what it and its DTD hold at each token and reports the growth; pyexpat reserves that
much arena as empty string cells, their bodies never written, kept by the parser's record. The cap
then covers it exactly, the collector's pressure sees it, and it is freed with the parser. A refused
charge fails XML_GetBuffer as a failed allocation does, and elsewhere stops the parse at that token
with XML_ERROR_NO_MEMORY, the parser left in errorProcessor as C leaves it. A parser and the external
entity parsers made from it share one reservation.

Tracebacks through a handler carry pyexpat.c's frame (_PyTraceback_Add): a traceback entry holding a
code object PyCode_NewEmpty would make, named after the handler, of "./Modules/pyexpat.c" at the line
CPython's macros give, in fresh globals; it is no frame's f_back. expat_CAPI is a PyCapsule, the type
unicodedata's _ucnhash_CAPI shares; _elementtree, when ported, calls the package directly.
