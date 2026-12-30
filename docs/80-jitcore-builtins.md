# 80. jitcore builtins: the machine code is the implementation

Status: in progress (2026-11-25). Infrastructure built, callbacks included; list.append, copy, pop,
insert, clear, extend, reverse, index, count and remove, tuple.index and count, dict.get, pop and setdefault, set.add, discard and remove, list.sort and sorted are core builtins. Everything else in
the inventories (§6) is still to port.

## 1. What changes

Until now a generated kernel (docs/76) was a fast path: it answered or declined, and every error, every
allocation miss and every rare case declined to the Go builtin, which stayed the implementation. That
keeps Go on the path, which is the opposite of the program (docs/70, "Go only as the slow path").

A core builtin is the other way round, as a V8 builtin is: its machine code is the implementation on
amd64 and arm64, reached from compiled call sites and from Go alike, and its Go body is built only for
the architectures jitcore has no machine code for. The build tags enforce it:

| file | build tag | holds |
|---|---|---|
| py/runtime/core_gen.go (generated) | `amd64 \|\| arm64` | `listAppendFn`: `r.core(jitcore.GenPyListAppend, args)` |
| py/runtime/core_other_gen.go (generated) | `!amd64 && !arm64` | `listAppendFn`: `listAppendGo(r, args)` |
| py/runtime/list_other.go | `!amd64 && !arm64 \|\| coreoracle` | `listAppendGo`, the Go body |
| py/runtime/builtins.go | none | `def("append", model.KList, listAppendFn)` |

A Go body missing on an unsupported architecture is a compile error there, and a kernel missing on a
native one is a compile error here. `coreoracle` builds both on amd64/arm64 for the oracle test (§5).
`GOARCH=riscv64 go build ./...` builds and must keep building.

## 2. Outcomes

A kernel path ends in one of:

| outcome | builder | what the caller does |
|---|---|---|
| answer | `b.Answer` | uses the pair in out slot 0 |
| raise | `b.Raise(exc, msg, args...)` | raises exc with msg formatted (`%d %u %t %r %v`) |
| room | `b.Room(need)` | `mem.Room(need)`, runs the kernel again |
| coerce | `b.Coerce(arg, coreout.CoerceIndex)` | converts the argument (`__index__`), runs again |
| callback | `b.Callback(coreout.CallEq, state, aux, x, y)` | makes the call (§2.1), runs again to resume |
| table | `b.Table(t)` | makes the constant table t (a pinned cell, its address in a header word), runs again |
| poll | `b.Poll()` | on an interrupt request ends the call with its error, else runs the kernel again as it ran it (poll before writing what a run sees) |
| decline | `b.Decline` | compiled site: the call made in Go in place; Go entry: SystemError |

Raise, room and coerce write an outcome word at `mem.HdrCoreOut` (`coreout.Out` in the low half, the
operand in the high half) and argument words from `mem.HdrCoreArgs`, then decline. A compiled call
site's handCall enters the kernel returning to `handNativeLand`, whose decline makes the call in place
as any other host call's (`handGoCall`, no handoff); the builtin's Go entry runs the kernel itself
(`jitcore.Call`, a trampoline that enters it with the kernel ABI and lands on a two-way stub) and acts
on the outcome. Because the caller runs the kernel again after room and coerce, a path writes nothing
before it raises, asks for room or asks for a coercion. The raise strings live in the generated
`jitcore.GenBuiltins[i].Raises`, not in the machine code.

`HdrCoreOut` and `HdrCoreArgs` are header words of their own (the null zone grew from 256 to 320 bytes):
the scratch words are kept by templates across kernel calls (the PyDrop call keeps RCX in HdrScratch2).

### 2.1 Callbacks

A builtin that calls back into the language (`__eq__`, `__lt__`, `__hash__`, `key=`) is machine code too:
a path that needs the call ends in `b.Callback(c, state, aux, x, y)`, which leaves the operands at
`mem.HdrCoreCallX`/`HdrCoreCallY` and the state in the argument words. A compiled call site declines it
(the Go entry runs it again); the Go entry makes the call (`coreCall`, the operands counted for its
length as CPython counts a list's item it compares), and runs the kernel again with the answer at
`HdrCoreCallX`, the call's first operand at `HdrCoreCallY` (a lookup checks the entry it compared is
still there) and the state at `HdrCoreResume`/`HdrCoreResumeAux`. The kernel reads them with
`b.Resume()` (0 on a fresh run), `b.ResumeAux()` and `b.CallAnswer()` and resumes: list.index resumes at
the item it compared (state = index + 1) with the stop it took when called (aux); list.count keeps its
count in aux; list.extend of an iterable other than a list or tuple calls iter() (CallIter), then
next() (CallNext, a Missing answer once exhausted) with the iterator as the first operand, which the
run after finds at `HdrCoreCallY`, and appends each item as it comes. The Go entry counts the answer and
the first operand while later runs may read them. Unlike the other outcomes a path may have written before a callback, so long as its state
says so. The Go entry keeps the state in its own locals and writes the header words before every run,
since language code (the call itself, a death's finalizer, a coercion) may run builtins that use them,
and reads the outcome's words before it lets go of the owed log.

### 2.2 Argument count

A kernel's ops register counts 16 bits of arguments. A core builtin's Go entry runs a call of more
with `coreout.ArgcSaturated` there and the whole count at `mem.HdrCoreArgc`, which a core kernel's
`Argc` reads then (`TestCoreManyArgs`).

A builtin that walks its arguments (String.prototype.concat, String.fromCharCode, fromCodePoint) reads
argument i by `b.ArgAt(i)` for a word i below `Argc` (IR `OpKArgAt`; a constant index is the plain
argument load). On amd64 the region offset scaled by the index goes through R13; on arm64 through the
second scratch register. Such a builtin converts its arguments in order through `b.JSCoerceArg(i, …)`,
which runs the kernel again from the start with the operand replaced, so a first pass over the
arguments converts (and sizes) them all before the second writes. In JavaScript a raise's `%r` prints a
Number operand as ToString does ("Invalid code point 1.5"), `%t` names the operand's type.

`b.DivU` and `b.RemU` are the unsigned quotient and remainder by a divisor that is not 0 (IR `OpKDivU`,
`OpKRemU`). On amd64 `div` takes RDX:RAX, so the last two header spill words keep AX and DX around it
and the divisor waits in R13; on arm64 they are `udiv` and `udiv` + `msub`. A signed division moves its
operands up by a bias first: the Date.prototype UTC getters divide a time value by the day that way
and take the civil date from the day number by 400-year eras.

### 2.3 Keywords

A core builtin takes its arguments by position. A keyword call of a method CPython parses with
`_PyArg_UnpackKeywords` (`cpythonSigs`, argsig.go) reaches it as one: the sig check puts the arguments
in parameter order and an argument not given is a Value of kind 0 (`model.KUnbound`), which a kernel
reads as "the default" as it does one it was never passed (`bytes.split(maxsplit=1)` arrives as
`(self, unbound, 1)`; a trailing one is dropped). So a method with keywords is a core builtin with no
keyword code of its own: bytes and bytearray split, rsplit, splitlines and expandtabs, and
round, pow and sum, read their optional arguments so. A method without a signature entry, or whose
keywords are not the whole of its arguments (min and max with `key=`, `default=`), keeps its keyword
function in Go, which calls the core builtin for the call that has none.

Tables: machine code has no constant data, so a table a kernel reads (the Unicode type records,
`unicodedb.Table`: two index stages and the flags records) lives in a
pinned `TagHandlers` cell the Go entry makes the first time a kernel asks (`coreout.OutTable`) and whose
body address it leaves at `mem.HdrUniTab`. `b.Table` loads that word and asks when it is 0. The str class
predicates (isalpha, isdigit, isdecimal, isnumeric, isalnum, isspace, isprintable, islower, isupper,
istitle, isidentifier) read it for non-ASCII text; an ASCII str is tested byte by byte without it. The
case mappings (lower, upper, casefold, swapcase, capitalize, title) read the same cell's records (simple
deltas, extension numbers) and its table of full mappings, size the answer in a first pass, ask for room,
and write it in a second; a capital sigma looks at its neighbours by the flags. ljust, rjust, center and
zfill take their width through `b.Coerce` and allocate by `pyNewStr`. str.expandtabs is not ported yet; the keyword route it waited for is §2.3.
String.prototype.toLowerCase and toUpperCase are the same mapping (`caseMapFull`, lower and upper),
after an ASCII pass that flips letters in place of the table, answering the receiver itself when it has
none; a lone surrogate maps to itself, and an answer past the longest string is a RangeError. Their Go
body keeps x/text, so the oracle and `TestStringCaseWholePlane` (every code point, in a Final_Sigma
context) check CPython's table against it.

Functions of a module bind like the builtins: the holder is the module (`{Holder: "math", Name: "gcd"}`
makes `mathGcdFn`, its Go body `mathGcdGo`). math's gcd, lcm, isqrt, factorial, comb, perm, prod, dist and
sumprod answer small ints (and, for prod, dist and sumprod, floats) in machine code. Whatever else they
meet (a result past a word, a big int, an object with `__index__` or `__float__`, an iterable that is no
list or tuple, an operand outside the range the float code keeps exact) is the whole call handed to Go
by `CallMath` (`coreout.Math` names the function, `mathWhole` runs it over the call's arguments), which
reads the iterable item by item and raises what CPython 3.12 raises. The Go functions (`mathint.go`) are
CPython's algorithms: fsum's msum, dist's vector_norm, sumprod's int, float (three doubles) and generic
phases. Their products are rounded by conversions: Go may otherwise fuse a product into the sum after
it, as arm64 does, and the bits differ from CPython's. sumprod's kernel makes the error of a product by
Dekker's splitting, not a fused multiply-add, so an amd64 machine without one runs the same code.
prod's start is keyword-only, and machine code is called with a call's positional arguments only, so
the binding's kernel takes exactly the iterable and raises CPython's message for any other count; the
keyword entry (`mathProdKwFn`) runs a second kernel, `PyMathProdKw`, over the iterable and start.

Numbers and the bytes methods that build containers (abs, min, max, sum, divmod, round, pow, bytes
partition and split): the machine code answers ints (and floats, where the word is enough: abs, min,
max, round of a float) itself, and asks the runner for the rest. `CallAbs`, `CallDivmod`, `CallRound`,
`CallPow` and `CallPow3` run the language's operation on the two operands (`CallPow3` reads the modulus
from the call's third argument); `CallGt` is `x > y` as `CallLt` is `x < y`; `CallSumRest` adds the items
of the first argument from index y to the accumulator x (floats, other types, a sum past a small int:
the Go loop, in CPython's int, float (Neumaier's sum) and generic phases, none resumed); `CallPartition` and `CallRPartition` take a receiver or separator that is
no exact bytes or bytearray, and a bytearray's partition the births log has no room for; `CallDecode`
runs bytes.decode for an encoding or error handler the machine code does not decode itself (it
decodes valid utf-8, ascii and latin-1 under 'strict' by their common spellings; invalid bytes go to
Go, which raises what CPython raises); `CallArrays` makes the bytes pieces of a bytearray's split or
splitlines bytearrays in place, for a list of more than 128 pieces or when the births log has no room
for them (up to 128 are carved from the list's block, each birth logged: a kernel that asks for room for
more births than the log may ever have would run forever, so it checks `pyBirthsFit` instead).

`CoerceItems` replaces an iterable argument of min, max or sum by a tuple
of its items (as the Go bodies take `items` first); min and max also copy a list that way before the
first callback, so a `__lt__` that changes it cannot move the item they hold by index. min and max
keep the index of the best item in the aux word and resume at the item after the one compared.
`CoerceTruth` turns a `keepends` that is any object into its truth.

Collections: Map, Set, WeakMap and WeakSet's get, has, set, add, delete and clear (js_collection.go) search the
receiver's hash table as vm.htFind does, by SameValueZero (a Number's bits with -0 as +0 and one NaN, a string by
content, a BigInt by value, anything else by identity), and answer, store and tombstone in place. A table whose data
region is full is grown by Go (`CallTableGrow`: the walks over it move with the packed entries) and a store into a
tenured table not yet remembered asks for the barrier (`CallBarrier`), each running the kernel again; a key argument
that is a rope not yet flattened is flattened by the string coercion (a stored key was flattened when it was hashed). A weak
collection holds an object or a symbol Symbol.for did not make (`value.SymRegisteredAux`, set on the symbol's cell).
The size getters keep their hand kernels (they answer in place where a property read calls the getter).

The Annex B HTML methods (anchor, big, blink, bold, fixed, fontcolor, fontsize, italics, link, small,
strike, sub, sup) write the tags, the attribute (each double quote as `&quot;`) and the receiver in one
cell. `String.raw` asks Go for the raw object and its length (`CallRawObject`, `CallRawLength`), then for
each segment in turn (`CallRawSegment`, which collects the strings as `CallCollect` does), converting
the substitution after a segment between the calls so the conversions keep the specification's order;
a first pass over the collected strings sizes the answer and a second writes it. `localeCompare` is
the conversions in machine code and the Collator Go's (`CallLocaleCompare`); `toLocaleUpperCase` and
`toLocaleLowerCase` with no locale are the case mappings above, and with one go to Go
(`CallLocaleUpper`, `CallLocaleLower`: CanonicalizeLocaleList, then x/text's mapping of the locale).

`String.prototype.normalize` reads `unicodedb.JSNormTable` (`coreout.TableJSNorm`, `mem.HdrJSNormTab`):
x/text's decompositions (canonical and compatibility, each a record of offset and length with the
combining class), the primary composition pairs and the Hangul arithmetic constants. An ASCII string is
its own answer; any other is decomposed into an array of entries (a code point and its class), put in
canonical order (insertion for runs of up to 32 non-starters, a counting sort past that), composed
(NFC, NFKC: the UAX #15 reference algorithm, with none of x/text's Stream-Safe joiners) and written as
WTF-8 over the same array, which becomes the answer's cell. The arrays are 4 bytes an entry (twice
that and 1 KiB of counters past 32 entries); more than 2^30 bytes of them is a RangeError.

Array builtins (js_arraycore.go, js_arraymut.go, js_arrayout.go): the receiver is made an object by
`CoerceObject` (ToObject, which replaces this), and its length is read inline from a dense array's
elements cell or asked of `CallArrayLength` (any other receiver, or a dense one whose arguments'
conversion may change it first). A step of an index a dense array holds as a plain element is machine code
in the array's own format (16-byte slots, 8-byte doubles, 8-byte int32s; KindSmi read as a Number);
a hole is undefined where the array has no named property and its prototype chain no indexed one
(`HdrIdxFreeProto`). Any other index, and every effect machine code cannot make, is a callback on the
receiver: `CallArrayHas`, `CallArrayGet`, `CallArraySet`, `CallArrayDelete`, `CallArraySetLength`,
`CallBarrier` (mem.Barrier of the elements cell, asked
for when it is tenured and not yet remembered, before a store of a reference), and the steps `CallArrayMove`
(shift, unshift), `CallArraySwap` (reverse). A full elements cell is regrown by the machine code (arrGrowCell), as growElements makes it. The index and the phase are in the state word (low 4 bits
the phase), the length in aux; a value that must live across callbacks (pop's and shift's element, a new
array) is the callback's first operand, which the runner roots and the next run finds at `CallFirst`.
`CallStrictEq` and `CallSameValueZero` compare what machine code does not (ropes, BigInts of two cells).
slice, concat, flat and join check that the answer is the plain array the species names
(`CallArraySpecies`, `CallConcatPlain`), copy in machine code, and give anything else to
`CallArraySliceGeneric`, `CallArraySpeciesNew` with `CallConcatItem`, `CallArrayFlatGeneric`,
`CallArrayJoin` (the spec's steps over the receiver); slice, flat and splice take the species as proven, with no
callback, while the realm's Array species protector (`value.RealmArraySpeciesSlot`, armed by the first
species question Go answers, cleared by a define or a delete on %Array.prototype% or %Array%) stands
for an array with no own properties over %Array.prototype%. splice moves, inserts and copies out the
removed elements of a dense array of plain elements in place, and declines anything else to the Go
builtin. Array.of makes its array by `CallArrayOfCreate`
and fills it in place or by `CallArrayCreateData`. join writes strings, integers below 2^53, booleans, null
and undefined itself; a piece that could meet another as the halves of a pair (a 0xED byte at its edge)
is the generic join's, as the answer is made canonical.

Spills: a kernel that needs more values than the architecture lends registers keeps the rest in the
floating-point registers, then in the 64 words at `mem.HdrKernelSpill` of the header, in either language
(a kernel runs to its end before another starts; a callback's state lives in the resume words, §2.1).

### 2.4 Typed array methods over the caller's callbacks

map, filter, forEach, some, every, find, findIndex, findLast, findLastIndex, reduce and reduceRight of
%TypedArray%.prototype (`internal/kbuild/defs/js_tacb.go`) make one callback per call of the user's
function (`CallTAEach`, `CallTAPred`, `CallTAFilter`, `CallTAReduce`) and run again with its answer, so
the receiver is reread each time exactly as the specification and the Go body do: a callback that shrinks,
grows or detaches the buffer is seen by the next element read (undefined past the end) while the length
the method started with still bounds the walk. The state is the index plus 2 (below 2 is for whole), the
aux word the starting length and filter's count; map's and filter's new array is the first operand and
reduce's accumulator the first operand of its next call, which the caller roots (`holdFirst`). An answer
map cannot read as a Number (a string, an object with valueOf, a BigInt) is converted by the caller
(`CallTANumeric`) and the run resumes with the bit `coreout.TACoerceState`. filter writes the kept elements
into a scratch array of the receiver's length and kind; species is read after the callbacks. The scratch
cannot hold undefined (the element past a shrunken end, which a species constructor of another kind must
see as NaN), so from such an element, or when the protector no longer stands after the last callback,
`CallTAFilterTail` runs the rest of the method in Go (`taFilterFrom`, the Go body's own loop) with the
elements kept so far. BigInt arrays, shared buffers, a species
constructor or a non-function callback are all of the method in Go (`whole`), asked for before any callback.
A call from compiled code declines at once (a callback needs the Go entry's loop), so the method costs what
the entry's loop costs per element; the kernels' share is the element reads and stores.

### 2.3 Dicts, sets and sorts over callbacks

dict.get, pop and setdefault and set.add, discard and remove take any key. A key `pyKeyHash` cannot hash
(a big int, an instance, a str too long to hash inline, a tuple of those) is hashed by `CallHash`; a
float hashes inline (`pyFloatHash`: its significand rotated left by its exponent modulo 61 within 61
bits, as 2^61 is 1 modulo 2^61-1). `b.Declining(to, body)` runs the existing helper with every `Decline` in it ending the path
as `to` does, here by asking for the call. The entries under the key's hash are tried as `dictFind` and
`setLookup` try them (a dict's oldest first, a set's in probe order, the stored key's `__eq__` called with
the key as its argument). A pair `pyEqKnown` decides is decided inline; any other asks `CallEq`, the state
holding the phase (`pyProbeHash`, `pyProbeEq`, `pyProbeSlow`), the table's cell and the entry's index,
aux the hash. The run after finds the entry still in that table or starts the search again, as CPython
does after an `__eq__` that changed the container (a set replays its probe without comparing up to the
entry).

What stays in Go is the work that is not the lookup: a dict whose entries are not a hash table (an
instance's `__dict__`) is asked by `CallDictGet`, `CallDictPop` and `CallDictSetdefault`; a store that
needs a table grown, or into a watched dict, by `CallDictInsert`; a set past 3/5 full by `CallSetResize`
after the key is written (a run that is not from the Go entry declines before it writes); a KeyError
(which holds the key, not a message) by `CallKeyError`. dict.pop and set.remove's key goes on the owed log
(`pyReleaseEach`) and a popped value's reference passes to the answer.

list.sort and sorted keep their work in a scratch list the Go entry makes (`CallSortBegin`: it takes the
items out of list.sort's list, which is empty meanwhile, as `list_sort_impl` does, or copies the
iterable's): control words, then the values and keys, each twice. The keys are made one `CallCall` each in
order, a reverse sort reverses the arrays, and a stable bottom-up merge sort moves items from one array to
the other, each slot owning its reference and a moved-from slot a hole. Two ints, two floats of no NaN and
two flat strs compare inline; any other pair asks `CallLt`, with every index of the pass in the control
words. `CallSortEnd` puts the items where they go ("list modified during sort" when the list changed);
a call that ends early (a key or `__lt__` that raised) puts back what the arrays still hold. A list of
fewer than two items is answered from a compiled call site. The keyword forms (`key`, `reverse`) are
kernels of their own (`PyListSortKw`, `PySortedKw`) the keyword path calls with `x, key, reverse`; the Go
body sorts by the same merge (`mergePasses`), so the oracle compares the calls it makes as well as the
result.

### 2.4 Python's math functions

The floating-point functions of `math` (`sqrt`, `exp`, `expm1`, `log` with one or two arguments, `log2`,
`log10`, `log1p`, the trigonometric and hyperbolic functions and their inverses, `cbrt`, `atan2`,
`pow`, `hypot`, `fabs`, `copysign`, `degrees`, `radians`, `isnan`, `isinf`, `isfinite`, `floor`, `ceil`,
`trunc`, `ulp`, `ldexp`) are kernels bound to the holder `math` (`py_math.go`). They share the fdlibm code of
JavaScript's Math (`shared_math.go`, `internal/fdlibm`), so the Go bodies, which evaluate the same
operations at once, answer the same bits. A kernel answers a float, an int that fits a word or a bool;
any other call (a bigger int, an object with `__float__`, `__index__` or `__floor__`, a wrong count)
asks for `coreout.CallMath` with the function's `coreout.MathFn`, and Go runs the whole function
(`mathfloat.go`), arity messages and `loghelper`'s big-int path included. The errors are CPython's
`math_1`/`math_2` rules: a NaN from a number is `ValueError: math domain error`; an infinity from a
finite argument is `OverflowError: math range error` for the functions that can overflow (`exp`,
`expm1`, `sinh`, `cosh`, `pow`) and a domain error for the others. `hypot` is CPython 3.12's
`vector_norm` (scaled squares, their errors gathered, one correction), its products' errors from an
fma or, on an amd64 machine without one, from Dekker's split. The reduction of a trigonometric
argument beyond 2**20 is Go's: a Python kernel has no scratch to bump-allocate.
`ldexp` scales as musl's `scalbn` (at most two steps of 2**1023 or 2**-969 before the last, so a
subnormal result is rounded once); an exponent that is not an int of a word is Go's. The big-int path
of `loghelper` adds `log(2) * e` rounded on its own: Go fuses `a*b + c` on arm64 unless the product is
converted, and CPython's build on amd64 does not.

### 2.5 Regexps over ASCII

`RegExp.prototype.test` and `String.prototype.replace`/`replaceAll` with a regexp search value run a
pattern that has a byte-scan form (`syntax.Simple`: an ASCII literal or a greedy run of one class,
optionally anchored) over an all-ASCII subject in their kernels (`js_rescan.go`), under the proof
`reSimpleTest` and `reSimpleReplace` make in Go, read from the arena (`regexp_scan.go`): the matcher's
byte-scan program, a pinned `TagReScan` cell the RegExp cell names (`value.ReScanOff`, made when Go
first runs the pattern that way and given to every cell of the matcher born after); the realm's regexp
protector, mirrored in a word of its protos cell (`value.RealmReWatchSlot`); and the receiver's own
shape, read directly (its prototype, its one own `lastIndex`, writable and not boxed, a Number where an
exec reads it). replace takes a String replacement with no `$`; a global regexp leaves `lastIndex` at 0.
The kernel notes the last match in the protos cell (`value.RealmReLastSlot`), which Go makes the realm's
record (`reTakeNative`) before the legacy RegExp properties read or set it, and a match Go makes drops.
Anything else is the Go builtin's: replace's `@@replace` callback; test is bound to its Go function
(`hostRegExpTest`), the kernel only machine code's, so a compiled call's decline makes that call in
place without running the kernel again (the Go entry's whole, `coreout.WholeRegExpTest`, is the
oracle's).

## 3. Room

`mem.Room(need)` is what a Go allocation of `need` bytes does to Go's allocator, done for the inline
allocators: it moves the births log into the births list, asks for the collection a paced ceiling stands
for (AttnGC) and lifts the ceiling, and moves past a buffer too small for `need` (a free block that holds
it, or the tail, grown). `CloseRoom` paces the ceiling of a memory without cell prefixes again: past the
trigger it is the cursor, so the next inline allocation misses and its exit collects. A safe point under
pressure that cannot collect (inside a host call, say) lifts it until the next collection
(`DeferPacing`). While allocation is black (the cycle collector running finalizers) the inline
allocators stay closed; Room opens them for one run with the free lists hidden, so every cell comes from
the bump region, and `CloseRoom` marks the cells bumped since, puts the lists back behind what was freed
onto them meanwhile, and closes the allocators again.

## 4. References

The Go entry holds what the kernel answers (`r.held`), as a Go builtin holds what it makes: a kernel that
passes a reference to its answer (list.pop) leaves its object alive until the roots go at the end of the
instruction, and it dies then through Go's zero table, as the Go body's would. A reference that may be
its object's last (list.clear, list.remove, an item store's old value) goes on the owed log
(`pyReleaseEach`, `mem.HdrCoreOwed`), which the Go entry lets go of in order right after the run, so the
object dies when CPython's would, after the builtin has finished changing its container.

## 5. Tests

- `TestCoreCallFromGo`: the trampoline runs str.lower's machine code from Go.
- `TestCoreListAppend`, `TestCoreRoomBlack`, `mem.TestRoom`, `mem.TestRoomBlack`: growth through room,
  raises, black allocation; each fails under a reversible ablation of what it covers.
- `TestCoreSeqCallbacks`: index, count and remove through callbacks: CPython's call order, a list an
  `__eq__` shortens or lengthens, an `__eq__` that raises, a removed item's death before its argument's.
- `TestCoreDictCallbacks`, `TestCoreSetCallbacks`, `TestCoreSortCallbacks`: dict, set and sort through
  `__hash__`, `__eq__` and `__lt__`: CPython's call order, containers changed by a callback, KeyError's
  argument, deaths, growth, entry storage; `TestCoreSortOracle` runs the keyword sorts against their Go
  bodies over lists, keys and directions.
- `TestCoreOracle` (`-tags coreoracle`): every core builtin's machine code against its Go body on the
  same fresh arguments (receivers per holder, arguments alone and in pairs, `__index__` objects), the
  answer, the exception and the arguments after compared by repr. The table it walks is generated.
  JavaScript's `TestJSCoreOracle` does the same over receivers per holder, and `TestStringCaseCore`
  and `TestStringCaseWholePlane` hold the case mappings to x/text.

## 6. What is left

Inventories (internal/py/runtime and internal/js/runtime `TestZZInventory`, `ZZ_INVENTORY=<out>`): 3,116
Python builtins (59 with a kernel), 439 JS builtins and getters (56). In order:

1. str, bytes, bytearray: UTF-8 aware paths for every method, case and class tables for the Unicode ones.
2. list, tuple, dict, set, frozenset, int, float, complex methods; the builtins functions.
3. JS: String, Array, Object, Math, Number, Map, Set, JSON, DataView, typed arrays (a `jsCore` entry
   with TypeError/RangeError raises).
4. Builtins over callbacks (§2.1, §2.3): min/max with key= and default=, iterating any iterable
   (CallIter/CallNext, as list.extend), the rest of dict and set (`__contains__`, update, pop).
