# 91. Per-site inline caches keyed by shape, for JavaScript and Python (design)

Proposed 2026-12-26. Lever 3 of the perf program. Nothing here is built yet. §7 lists the decisions
this doc needs.

warp's JavaScript property sites are keyed by the entry index where a name was last found. The index
holds only while a name check, a flags check and a bounds check pass, so a hit runs 23 instructions
inline. A miss goes into the kernels (internal/jitcore/hand_amd64.s), which re-prove the layout from the
entries. Hidden classes exist (docs/45). They are off for JavaScript, and on the suite they are a
wash, a few benchmarks faster and a few slower (§2).
Python's sites are keyed by class version and shape, with megamorphic states, which is the better
design, but in a format of their own.

This doc gives both languages one per-site inline cache keyed by shape:

- one 64-byte entry format, a cache line, for JavaScript and Python;
- a template that inlines only the first way;
- a shared megamorphic cache;
- the entry used as the type feedback the second tier reads (docs/92), as JSC's StructureStubInfo
  is.

## 1. What exists today

### 1.1 Shapes

| | JavaScript | Python |
| --- | --- | --- |
| Default | off; `-shapes` (cmd/warp/main.go:117) → `WithShapes` (internal/js/runtime/vm.go:1123) → `Linker.SetShapes` (internal/baseline/link.go:325) | on; `-X shapes=0` turns it off (cmd/warp/pycli.go:274, internal/py/runtime/vm.go:161) |
| Who gets one | an object at its first append whose prototype is the realm's `Object.prototype` (heap.Shapeable, internal/heap/shape.go:139). At birth: construct instances, `Object.create` and literals (internal/js/runtime/shape.go:9-16) | instances, with one root per class (internal/py/runtime/pyinst.go:61-95) |
| Transitions | Go: `ShapeAppended`, `ShapeChild` (internal/heap/shape.go:152, :224). Kernels: `SHAPESTEP`, `SHROOT` (internal/jitcore/hand_amd64.s:435, :409) | the same shared code |

The shape cell, the transition tables, the demotion rules and the checker are docs/45's.

### 1.2 The JavaScript inline-cache entry

`value.ICEntrySize` is 56 bytes, fourteen u32 (internal/value/value.go:1413, offsets :1438-1451):

```
+0  ownIdx      the direct-entry index the name was last found at
+4  protoTok    +8 protoIdx      prototype arm 1: the prototype's token, the entry index there
+12 shape0      +16 slot0        shape way 0: shape, value displacement from the cell ref
+20 shape1      +24 slot1        shape way 1
+28 protoTok2   +32 protoIdx2    prototype arm 2
+36 chainTok    +40 chainHolder  +44 chainIdx  +48 chainEpoch   chain arm: a deeper holder, or absent
+52 ownIdx2     the index before ownIdx (a 2-way own cache)
```

The entry lives in one of three places:

- a per-name cell, one entry per name constant of a module (internal/js/runtime/vm.go:1721);
- a per-site table, one entry per GETPROP and SETPROP of a function, made at its first link
  (internal/js/runtime/baseline_native.go:52-74). Its address is an immediate in the code
  (internal/baseline/link.go:729);
- a tier-2 recording cell while the function is warm (internal/js/runtime/tier2_native.go:287).

A template uses the recording entry first, then the site entry, then the per-name entry
(internal/codegen/amd64/template.go:1160-1173).

No arm records how many receivers a site has seen, and nothing marks a site megamorphic. A new
receiver overwrites an arm. The keyed cache for computed keys is one VM-wide table of 512 entries in
the same format (internal/value/value.go:1415-1425).

### 1.3 Templates

- **GETPROP** (internal/codegen/amd64/template.go:748-752) runs `ownEntryProbe` (:1139-1226). It
  checks the object kind and `internal == 0`, loads ownIdx, bounds-checks it against the cell size,
  compares the name, tests three flag bits, tests box/hole and copies 16 bytes. That is 23
  instructions on a hit, 24 through the per-name cell. Anything else calls `handGetProp`.
- With shapes, `shapeRead` (internal/codegen/amd64/shapes.go:21-49) runs first. It compares the
  receiver's shape with the two ways and loads at the way's displacement, with no name, flags or
  bounds check. A way-0 hit is 14 instructions. An unshaped receiver pays 2 instructions, and a
  shaped miss about 9, before the index probe runs anyway.
- **SETPROP** (template.go:753-758) has no inline probe without shapes: every store calls
  `handSetProp`. With shapes, `shapeWrite` (shapes.go:56-101) stores in the template on a way hit
  when the entry is writable and the store needs no barrier.

### 1.4 Kernels

- `handGetProp` (internal/jitcore/hand_amd64.s:1129) dispatches on the receiver's kind. For a plain
  object it tries shape way 0, then way 1 (:1244-1260), then ownIdx2 (:1262-1310). Everything else
  goes to `handPropWalk`.
- `handPropWalk` (:1359) scans the receiver's own entries (linear with a name-bit summary, or the
  hash index). It then tries the two prototype arms, then the chain arm (:2000, valid while
  chainEpoch equals the live chain epoch), then walks up to 64 levels.
- Fills: an own hit shifts ownIdx into ownIdx2; a shaped hit shifts way 0 into way 1; a depth-1 hit
  fills a prototype arm; a deeper or absent hit fills the chain arm and marks each link
  `ObjAppendProto`.
- `handSetProp` (:4266) and `handPropSet` (:4367) check the cached ownIdx by name, then scan, then
  walk on a miss. An append takes `SHAPESTEP` (:4741) and skips the walk when the chain arm says
  absent.
- Handoffs to Go: namespace objects, lazy function tails, depth 64, TDZ, proxies (to `handGoCall`),
  accessors (to `handGetterCall`, :2197), and the set paths listed at the end of handPropSet.

**Holder caches.** No separate holder structure exists. A method found on a prototype is cached in
a prototype arm, keyed by the prototype's token. A deeper holder is cached in the chain arm, keyed
by the chain epoch. Primitive receivers start the walk at their kind's prototype
(`TagRealmProtos`, internal/value/value.go:609-630). `ICSiteHolderBit` (value.go:1453-1464) has no
user: the lowered tier's holder IC that its comment describes is gone.

**Fold table.** `foldRows` (internal/bytecode/builtinfold.go:97-113) is a compile-time table:

- A call `x.pop()`, `hasOwnProperty`, `slice`, `indexOf`, `shift` or Map `get`/`set`/`has` becomes
  `OpBuiltinFold` (internal/compiler/builtinfold.go:57-82).
- At run time it checks that the method found is still the intrinsic (the identities published by
  internal/js/runtime/builtinfold.go:57-75).
- Baseline code calls it as a plain Go function (internal/codegen/amd64/template.go:652).

So the fold table specializes on identity, not on shape. A holder handler (§3.1, `LoadProto`) gives
the same guarantee, the method found is the intrinsic, from the IC on any call site, not only on
the rows' names.

### 1.5 Python

Python already has the shape of this design:

- **Per-site entries.** Each function that runs gets one `TagInlineCache` cell with a 40-byte entry
  per attribute, method, global, super, subscript or keyword-call instruction
  (internal/value/pyic.go:1-55; internal/py/runtime/attrcache.go:58-135). The words are kind and
  refill count, class version, owner, key, index, aux and a 16-byte value.
- **Kinds.** `PyICInstValue`, `PyICClassValue`, `PyICDataDesc`, `PyICGlobal`, `PyICMega` and the
  others (pyic.go:96-125). A shaped instance entry keeps the shape in aux and the value's
  displacement in the value word.
- **Megamorphic state.** After `PyICMaxRefills` (16) replacements a site becomes `PyICMega`
  (internal/py/runtime/attrcache.go:161-172). It then uses one global cache of 1024 sets × 4 ways of
  64-byte slots, tagged by class and site (pyic.go:74-92, `HdrPyMegaIC`). The template probes it
  inline (internal/codegen/amd64/template_pyattr.go:74-126).

It differs from JavaScript's entry in four ways: it is a different layout, it has a single way, the
megamorphic cache is keyed by site rather than by shape, and nothing reads it as feedback.

### 1.6 Feedback

`baseline.SiteFeedback` (internal/baseline/tier2.go:53-79) stores, for a GETPROP or SETPROP, a copy
of the site's 56-byte entry, taken from a recording relink of the warm function
(tier2_native.go:287-340). The second tier reads only the entry's own indices, and only for sites
whose receivers were plain. It skips a site that filled a prototype, shape or chain arm unless the
site also has a nonzero own index (internal/hot/props.go:32-50). Shape feedback is recorded and
then thrown away.

## 2. Why `-shapes` is not faster today

Measured on .13 (Zen 4) at b01ad4c4a, under `flock ~/heavy.lock`, pinned with `taskset -c 4`. The
counters are `perf stat` over the whole process. The shares come from `perf record -e cycles:u`
with `-perf-map`: samples in machine code are bucketed by bytecode op through `/tmp/perf-PID.pcs`,
and the rest by symbol.

**Where property access goes today (default, no shapes)**, as a share of all user cycles. GETPROP
is the template's inline probe, plus its out-of-line part, plus the kernels:

| Benchmark | GETPROP template (+cold) | handPropSet / handSetProp | handPropWalk | handGetProp | Total |
| --- | --- | --- | --- | --- | --- |
| richards | 21.3 + 4.5 | 11.6 + 0.4 | 9.2 | 6.7 | **54.0%** |
| chaos | 14.3 + 1.3 | 3.4 | 3.8 | 2.2 | **25.1%** |
| deltablue | 7.7 + 1.1 | 2.8 | 4.3 | 1.8 | **17.8%** |
| float | 3.9 + 0.3 | 7.6 + 1.0 | — | 0.7 | **13.5%** |
| calls | 5.0 | 8.0 | — | 0.1 | **13.1%** |
| nbody | 0.3 + 0.6 | — | — | — | **0.9%** |

**`-shapes` against the default**, same sizes, one run each (§2.1 compares them with the suite's
numbers):

| Benchmark | Instructions | Cycles | What moved |
| --- | --- | --- | --- |
| calls (3M) | +6.5% | +7.3% | handPropSet goes from 8.0% to 0 (the inline SETPROP way hits), but the run takes 21M more store-forwarding failures (373M against 352M), about the cycles it lost |
| richards (100) | −0.7% | −2.8% | handPropWalk 9.2% → 7.8%, GETPROP 21.3% → 20.5%: two per-name ways on top of an index probe that already hit |
| deltablue (100) | +2.3% | −11.6% | spread over machine code, kernels and Go; IPC 2.60 → 3.01 |
| chaos (2M) | +1.1% | +3.3% | |
| nbody (200K) | +0.4% | +14.9% | IPC 2.88 → 2.52 on the same instructions; no property site is hot (0.9%) |
| float (300K) | −0.6% | −0.5% | |

So shapes are not uniformly slower. They are a net of small wins and losses, because the current
design spends them where they cannot pay:

1. **A way saves 9 instructions on a GETPROP the index probe already hits in 23.** The index probe
   finds a plain receiver at its cached entry with a name compare (template.go:1139-1226). The shape
   way skips only the name, flags and bounds checks (shapes.go:21-49).
2. **Only two ways, overwritten.** A site that sees three shapes thrashes. There is no state that
   says so, so it keeps paying the shaped-miss path (about 9 instructions) and the kernel's refill.
3. **The win is in SETPROP, and it is half taken.** A SETPROP way hit removes a whole kernel call:
   handPropSet is 8% of calls and 11.6% of richards. But the inline store copies the value with one
   16-byte load (`movups`, shapes.go:80) from a slot that the arithmetic templates write as a
   separate kind word and payload word. That is the store-forwarding pattern lever 1 (branch perf-values)
   targets. calls' 21M extra failures are consistent with it, and on calls they cost more
   than the kernel call saved.
4. **Births and appends transition one edge at a time.** Each append takes `ShapeAppended`/`SHAPESTEP`
   (internal/heap/shape.go:152; hand_amd64.s:435). A constructor that sets five fields takes five
   transitions per instance.
5. **Prototype hits do not use shapes.** Method loads (handPropWalk: 9.2% of richards, 4.3% of
   deltablue) still go through the token-keyed prototype arms and the epoch-keyed chain arm. Only
   plain objects of `Object.prototype` have root shapes (docs/45 §8 item 2).
6. **The second tier throws the shape ways away** (§1.6).

### 2.1 Against the suite's numbers

The suite's table (time over V8's, full sizes) has `-shapes` at 93.8× against 91.8× on calls, and
at 40.6× against 33.9× on deltablue. The runs above agree on calls (+7.3% cycles) and disagree on
deltablue (−11.6% cycles). They differ in size (deltablue 100 here, 400 in the suite) and in
repetition (one run each here). Until a paired A/B at the suite's sizes settles it (step 0 of §5),
read deltablue as unsettled. Neither number changes the design: a way that saves 9 instructions,
two ways that thrash and a half-taken SETPROP win are small either way.

## 3. Design

### 3.1 The entry

One entry per property site, 64 bytes and 64-byte aligned, in the function's site table (the cell
baseline_native.go:52 already makes). Both languages use the same layout:

```
+0   state   u32  site kind (4 bits) | state (2: uninit, mono, poly, mega) | ways used (3) | misses (8) | flags
+4   key     u32  the interned name; for a keyed site, the one key it has seen (0: none yet or several)
+8   guard   u32  what the entry's prototype and absent handlers hold under: the chain epoch (JS),
                  the class version tag (Python class kinds); 0 when no way needs one
+12  index   u32  the entry index an unshaped receiver last had the name at (today's ownIdx), checked
                  by name as `ownEntryProbe` checks it
+16  way 0   {shape u32, handler u32, data u32}
+28  way 1
+40  way 2
+52  way 3
```

An empty way holds shape `0xFFFFFFFF`, which no shape equals. An unshaped receiver (shape word 0)
therefore misses with no extra test. The **handler** is one u32: a kind in the low 5 bits, flags in
the next 3, and the value's byte displacement from the cell ref (or from the first extension cell) in
the top 24. **data** is the kind's operand:

| Handler kind | data | JavaScript | Python (today's kind) |
| --- | --- | --- | --- |
| LoadField | — | own data entry, direct block | `PyICInstValue` |
| LoadExtField | — | own entry in the first extension cell | `PyICInstValue` + `PyICLocExt` |
| LoadProto | the prototype's shape (depth 1) or the holder ref (deeper, under `guard`) | a method or value up the chain (§3.3) | `PyICClassValue` (class version tag in guard) |
| LoadAbsent | — | `undefined`, the chain has no such name, under `guard` | — |
| LoadGetter | getter ref | an accessor's getter, called by the template's call path | `PyICDataDesc` |
| LoadLength | — | array `.length`, string `.length` | — |
| StoreField | — | writable own data entry | `PyICInstStore` |
| StoreAppend | new shape | append at the displacement and take the transition, if the cell has room | (new) |
| StoreSetter | setter ref | | `PyICDataDesc` store |
| Mega | — | the site is megamorphic (§3.4) | `PyICMega` |

Python's global, builtin, module, super, subscript and keyword-call kinds keep their own words. The
state word's site kind says which layout the 48 bytes of ways hold. One cell format then serves
both languages (docs/56: no layout belongs to one language). The collector clears dead shapes from
the ways as it does from today's two (`registerICShapes`, internal/js/runtime/vm.go:1128-1134), for
four ways.

Of the 56-byte entry, ownIdx stays as the `index` word: an unshaped receiver, which is every
receiver until shapes are on by default and a dictionary-mode object after (§3.4), still hits
inline by index and name. ownIdx2, the prototype arms and the chain arm go.

### 3.2 How templates consult it

GETPROP, amd64, with the entry's address as an immediate (as link.go:729 does today):

```
cmp  qword [rdi+b kind], KindObject ; jne miss
mov  eax, [rdi+b payload]            ; receiver
mov  ecx, [rsi+rax+shape]
cmp  ecx, [rsi+E+16]                 ; way 0's shape
jne  miss
mov  ecx, [rsi+E+20]                 ; way 0's handler
test cl, 0xFF ; jne miss             ; kind 0 = LoadField, no flags
shr  ecx, 8
movups xmm0, [rsi+rax+rcx] ; movups [rdi+a], xmm0
jmp  next
miss: call handGetIC(site)           ; out of line (icache owns placement)
```

That is 11 instructions on a hit, against 23 today. SETPROP is the same probe with handler kind
StoreField and today's `barrierFree` test, about 13 instructions, where today every store calls
`handSetProp`.

- Only way 0 is inline. Ways 1-3, the other handler kinds and the megamorphic probe run in the kernel.
  Inlining all four ways would multiply the site's bytes by four, against lever 2.
- The kernel moves a way that hits to way 0 (most recently used first). Alternating shapes then cost
  one kernel compare loop, not a walk.
- An unshaped receiver (shape word 0) misses way 0 and falls into today's index probe on the
  `index` word, which costs it 3 instructions more than today.
- arm64 has the same sequence (internal/codegen/arm64).

**Updates.** Only kernels and the Go slow path write an entry:

- An uninit site fills way 0 and becomes mono.
- A new shape takes the first empty way and the site becomes poly.
- A fifth shape, or 16 replacements (Python's `PyICMaxRefills`), makes the site mega. It stays mega
  until its function is relinked, as V8's ICs never leave megamorphic.

A fill writes the handler and data before the shape, so a reader that matches the shape always sees
a complete way. One JS thread owns its VM's arena, so no fences are needed.

**Births.** An object that takes its final shape at birth has no appends to transition through. V8
does this with initial maps and slack tracking; JSC with an object allocation profile. This doc
gives each constructor function an *initial shape*:

- a constructor's instance shape: the shape the instance had when its constructor returned, the
  last few times;
- for a literal site, the literal's shape (docs/45's reserved `TagLiteralShapes`).

A birth stamps the shape once. Each later append that matches the next edge of the initial shape is
a StoreAppend way hit in the template. This is docs/45 §8 items 1 and 5, made concrete.

### 3.3 Prototype holders and validity

A LoadProto way says: receivers of this shape find the name on a holder up their chain, at the
displacement in the handler. The receiver's shape already proves its prototype (docs/45 D2), so
there are two cases:

- **Depth 1, the holder is the prototype.** `data` is the holder's own shape. The probe loads the
  receiver's prototype ref, compares that object's shape word with `data`, and loads at the
  displacement. Shapes alone prove it, with no epoch. A class's methods on its prototype, the
  common case, take this path. This requires prototypes to be shaped, which docs/45 §8 item 2
  (roots per prototype) asks for.
- **Deeper holders and absent names.** `data` is the holder ref, and the way holds while the chain
  epoch (sweep-mirror word 4) equals `guard`. This is today's chain arm. Links are marked
  `ObjAppendProto`, and a marked link that gains a property or a prototype bumps the epoch
  (value.go:1400-1406). So does every Sweep, which makes deep ways go cold after each full
  collection. That cost is acceptable for inherited `toString`-style lookups, and it is why depth
  1 must not depend on the epoch.

When the epoch moves too often (a program that adds methods late), per-prototype validity cells are
the upgrade: V8's prototype validity cell, one per prototype map. They let a change to one class's
prototype leave other classes' entries valid.

The template does not inline LoadProto, because a method load is followed by a call, which costs
more. Tier 2 inlines it (docs/92 §4.3).

Python's class-value kinds keep the class version tag as their guard. That is CPython's own
`tp_version_tag` design, and it is already what the Python entry checks.

### 3.4 Megamorphic sites

A mega site stops filling ways. Its kernel goes:

1. Probe the **global megamorphic cache**. This is today's Python table (`HdrPyMegaIC`, 1024 sets ×
   4 ways × 64 bytes), generalized to both languages and keyed by (shape, key) instead of (class,
   site). All megamorphic sites reading `x.name` then share hits, as V8's stub cache does. A slot is
   the tag, then a way (handler, data) and the guard it was filled under.
2. On a cache miss, scan and walk, then fill the cache slot.

The cache is cleared at each full collection for dead shapes, as the ways are.

Unshaped receivers, which are objects past 64 keys, objects with deletes, and exotic objects, skip
ways and cache. They run today's scan (`handPropWalk`, which already has the hash index for large
objects). V8's dictionary-mode objects take the same route.

### 3.5 Type feedback for the second tier

The entry is the feedback, as in JSC: the DFG reads each StructureStubInfo's state into a
GetByStatus or PutByStatus, and there is no separate profile.

- **Property sites.** Tier 2 reads `state` and the ways directly. It needs no recording relink, and
  `hot.withProps`' copy of 56 bytes (internal/hot/props.go:32-50) goes. Mono becomes a shape check
  and a field load in the second tier. Poly becomes a shape switch over up to four ways. Mega
  becomes a call to the kernel. LoadProto becomes a holder constant under an epoch guard. StoreAppend
  becomes an inline store with a shape store.
- **Hotness.** The state word's miss count lets tier 2 tell a cold poly site from a hot one.
- **Kinds and callees.** These stay where they are: the recording body's operand masks and the
  call-site callee table (internal/baseline/link.go:340-345). Only property sites move to the entry.
- **Field kinds.** warp's fields hold 16-byte `{kind, payload}` values, so a Number field is already
  unboxed in memory, which V8 needs field-representation tracking for. Tier 2 loads the payload after
  one kind compare. A per-shape "this field has only held Numbers" bit (V8's field representation)
  would remove that compare. It needs a kind test on every store and shape deprecation, so it waits
  until docs/92's profile shows the compares matter.

## 4. Comparison

| | V8 | JSC | warp today (JS) | This doc |
| --- | --- | --- | --- | --- |
| Where per-site state lives | FeedbackVector slot pair per IC, allocated lazily per closure | StructureStubInfo per get_by_id/put_by_id; LLInt metadata | 56 B entry per site (after first link), per name otherwise | 64 B entry per site, both languages |
| Key | map (hidden class) | StructureID | entry index + name check; shape ways only with `-shapes` | shape |
| Ways | mono, then poly ≤ 4 maps | inline fast path + a polymorphic stub list | 2 shape ways, 2 proto arms, 1 chain arm, overwritten | 4 ways, MRU first |
| Megamorphic | global stub cache keyed by (map, name) | megamorphic cache keyed by (structure, uid) | none | global cache keyed by (shape, key), shared with Python |
| Fast path in baseline code | Sparkplug calls the IC builtin; nothing inline | inline structure check and load, repatched (or a data-IC handler chain) | 23-instruction index probe inline | 11-instruction way-0 probe inline |
| Handlers | Smi-encoded LoadHandler (field index, in-object, double) or a data handler with holder and validity cell | AccessCase list compiled into a stub | implicit in which arm hit | handler word + data word |
| Prototype validity | per-map validity cell | watchpoints on structures | one global chain epoch | the chain epoch; validity cells later |
| Feedback for the optimizer | the FeedbackVector | the StructureStubInfo (the IC is the profile) | a copy of the entry; tier 2 uses own indices only | the entry itself |

warp's baseline code reads its IC as data, as V8's does, but keeps way 0 inline, as JSC's does.
Linking without repatching keeps docs/71's no-patching, no-compile rule. Tier 2 bakes shapes into
immediates, as JSC's repatching does, but only for hot code.

## 5. Plan

Each step ships alone, on amd64 and arm64 together, behind `-shapes` until step 5 turns shapes on.
Each runs the gates of COMMON.md (runtime suite, test262 native == bytecode on both arches, and the
checker legs `ZZ_SHAPES=1 ZZ_SHAPECHECK=1`), plus a paired A/B (AGENTS Rule 2).

| Step | What | Expected (points of cycles, from §2's shares) |
| --- | --- | --- |
| 0 | Census in `-jitstats`: per site, its state (uninit/mono/poly/mega), shaped and unshaped receivers, appends by path (template, kernel, Go). No behaviour change. A paired A/B of `-shapes` at the suite's sizes, three alternating rounds (§2.1). | the numbers for the rest |
| 1 | Initial shapes for constructors and literal sites, roots per prototype (docs/45 §8 items 2, 5), so that most receivers are shaped and births take no per-append transitions | the shaped share of receivers (step 0's census); removes `ShapeAppended`/`SHAPESTEP` per field |
| 2 | The 64-byte entry with four ways and handler words, filled by `handGetProp`/`handPropWalk`/`handPropSet`; GETPROP probes way 0 by shape, then the `index` word (§3.2) | GETPROP template −40% of its share: richards −10, chaos −6, deltablue −3.5, calls −2 |
| 3 | Inline SETPROP StoreField way 0 with one-width value moves (with lever 1), StoreAppend in the kernel with no handoff | handPropSet −75%: richards −9, float −6.5, calls −6, chaos −2.5, deltablue −2 |
| 4 | Depth-1 LoadProto by holder shape; deep LoadProto and LoadAbsent under the epoch (§3.3) | handPropWalk −60%: richards −5.5, deltablue −2.6, chaos −2.3 |
| 5 | Shapes on by default | gate: no benchmark of the suite slower in a paired A/B, Next instructions per request not up |
| 6 | Megamorphic state and the shared (shape, key) cache (§3.4) | Next and json_bench; the suite has few megamorphic sites |
| 7 | Python moves to the entry: `PyIC*` kinds become handlers, `HdrPyMegaIC` becomes the shared cache | Python richards, chaos, deltablue; gate: pycorpus legs, 0 divergences |
| 8 | Tier 2 reads the entries (docs/92 §4.1); `withProps` and the recording copy go | tier 2's property nodes |

Steps 1-5 together, upper estimates from §2's shares: richards about −27% of cycles (25.9× V8 →
~19×), chaos −12%, deltablue −9%, float −8%, calls −8%, nbody 0. The rest of the gap is in calls,
handoffs and store forwarding (levers 1 and 2; the handoff and generator branches perf-js-handoffs
and perf-generators), and in tier 2 (docs/92). These are estimates by share. Each step's own A/B
is the claim.

## 6. Risks

| Risk | Guard |
| --- | --- |
| A stale way: a layout change that keeps the shape | docs/45's checker (`ZZ_SHAPECHECK=1`) at every collection, under GC stress, in every leg |
| A dead shape's ref reused while a way names it | ways registered with `RegisterShapeRefs`; a test that frees a shape and allocates one at its ref |
| Initial shapes guess wrong (a constructor whose instances vary) | the birth stamps only after N identical returns; a mismatch demotes the constructor to transitions |
| Chain epoch churn (programs that patch prototypes in loops) | count epoch bumps a second in `-jitstats`; validity cells (§3.3) when it shows |
| Python regresses moving to the shared layout | Python moves late (step 7), behind its own A/B and the pycorpus gate |
| Mega cache thrash on huge polymorphic code (Next) | instructions per request A/B on Next before shapes go on by default |

## 7. Decisions

1. **Shapes on by default for JavaScript**, as they are for Python. Recommended, but only after
   steps 1-4 make them pay on the suite and on Next's instructions per request. Turned on as they
   are, they are a wash (§2), and docs/45 §8 measured +1.7% instructions per Next request.
2. **One 64-byte entry for both languages** (§3.1), replacing the 56-byte multi-arm JavaScript entry
   and the 40-byte Python entry. Recommended: cell layouts are shared (AGENTS, docs/56), and the
   tier-2 feedback reader then serves both languages.
3. **Way 0 inline, ways 1-3 in the kernel** (§3.2). Recommended. Four inline ways would multiply
   each site's code by four, against lever 2's i-cache budget. Tier 2 inlines polymorphism where it
   is hot.
4. **A global megamorphic cache keyed by (shape, key), shared with Python** (§3.4), generalizing
   `HdrPyMegaIC`, which is keyed by (class, site) today. Recommended: V8's keying, where every
   megamorphic site reading a name shares the hits.
5. **Initial shapes at birth** for constructors and literal sites (§3.2), instead of a transition
   per append. Recommended: this is the step that makes shapes pay (§2).

## 8. As built

### Step 1: constructor births

A JavaScript function's cell word 28 (`value.FuncCtorShapeOff`, the word a Python function keeps its
builtins in) holds the root its constructs give their instances: the root of (its prototype, its
instance capacity), 0 for none. Go's construct path (`noteCtorShape`, called after `stampRoot`) writes
it with a write barrier; the construct kernels (`handConstruct`, both arches) stamp it on the
instance they birth while its prototype word still equals the prototype the kernel found, so a
replaced `F.prototype` never takes the old root. The collector marks the word as a shape when its
cell is a shape (`Tracer.MarkShape`), so the root cannot die and its ref be reused while the function
lives. Literals already take their shape at birth (`objlit_template.go`).

With `-shapes`, at richards 100 / deltablue 100 / chaos 2M on .13: instructions −5.9% / −2.6% /
+0.8% against the same flag without the step.

### Step 2: the entry, as it will be built

`value.ICEntrySize` becomes 64, and an entry starts 64-byte aligned in its cell's body (the site table
pads its header). Words, little-endian u32:

| Off | Name | Meaning |
| --- | --- | --- |
| 0 | `ICStateOff` | bits 0-3 site kind (`ICSiteGet`, `ICSiteSet`, `ICSiteKeyed`, Python kinds from step 7); 4-5 state (`ICUninit`, `ICMono`, `ICPoly`, `ICMega`); 6-8 ways used; 16-23 misses (saturating); the rest 0 |
| 4 | `ICKeyOff` | the interned name; a keyed site's one key, 0 for none or several |
| 8 | `ICGuardOff` | the chain epoch the LoadProto-deep and LoadAbsent ways were filled under; 0 when none is |
| 12 | `ICIndexOff` | today's ownIdx: the entry index an unshaped receiver last had the name at |
| 16 + 12w | `ICWayShapeOff` | way w's shape, `0xFFFFFFFF` empty |
| 20 + 12w | `ICWayHandlerOff` | bits 0-23 the value's byte displacement from the cell ref (or the first extension cell) or the entry index, 24-28 kind, 29-31 flags (as built: the plan had the kind low) |
| 24 + 12w | `ICWayDataOff` | the kind's operand (§3.1's table) |

Handler kinds: 0 LoadField, 1 LoadExtField, 2 LoadProto (depth 1: data = the prototype's shape),
3 LoadProtoDeep (data = holder ref, under `guard`), 4 LoadAbsent (under `guard`), 5 LoadGetter,
6 LoadLength, 16 StoreField, 17 StoreAppend (data = the new shape), 18 StoreSetter, 31 Mega.
Kind 0 with no flags is the only one way 0's inline probe takes for a read, 16 for a write.

A reader (tier 2) takes the state word's state and ways used, then each used way's shape and handler.
A way is complete once its shape matches: fills write handler and data first.

Order of work: today's prototype and chain arms also serve unshaped receivers, which is every
receiver while shapes are off. Dropping them first would slow the default, so shapes go on (step 5)
before the entry replaces them, once step 1 makes `-shapes` no slower on the suite. After that an
unshaped receiver (a dictionary-mode or exotic object) keeps the `index` word and the walk.

### Step 5 first: shapes on by default

`enableShapes` is true; `WithoutShapes` (runtime and `js`), `-shapes=false` (CLI, which passes
`-X shapes=0` to Python) and `ZZ_SHAPES=0` (runtime package and test262 runner) turn them off.
`js.TestErrOutOfMemory`, which failed with shapes on in docs/45 §8, passes with them on now. Its gate
(no suite benchmark slower in a paired A/B, Next instructions per request not up) is the A/B of
step 1 with `-shapes` against the base without it.

### Step 2: what the 64-byte entry keeps of today's arms

Today's arms that serve receivers without a shape stay, as ways. A way's shape word holds either a
shape's ref or, for an unshaped receiver, its prototype's ref: the two are different cells, so no
prototype ref equals a live shape's ref and one compare serves both. An unshaped receiver (an array,
a function, a dictionary-mode object, a primitive whose walk starts at its kind's prototype) probes
the ways with its prototype's ref as the key.

| Today | In the entry |
| --- | --- |
| `ownIdx` (+0) | `ICIndexOff` (+12) |
| `ownIdx2` (+52) | dropped; the index word alone (the kernel's second-index probe goes) |
| shape ways 0-1 (+12..+24) | ways with kind 0 LoadField / 16 StoreField, handler bits 0-23 the displacement (as built: kind 0 for both) |
| proto arms 1-2 (+4..+8, +28..+32) | ways with kind 7 LoadProtoByProto: shape word = the prototype's ref, handler bits 0-23 = the entry index in it |
| chain arm (+36..+48) | a way with kind 3 LoadProtoDeep (data = holder ref, handler bits 0-23 = the index) or 4 LoadAbsent, keyed by the start prototype's ref, under `ICGuardOff` (= today's `chainEpoch`; the start's token moves into the way's shape word) |

`RegisterShapeRefs` clears a way only when its word names a dead shape; a way keyed by a prototype's
ref is cleared by the prototype's death the same way (the heap's ref check is by cell, not by tag), so
the registration becomes "the four way shape words" for both.

Tier 2 reads (its scope; the exact change it needs):
- `baseline/tier2a.go:64-74`: `own` = `IC[ICIndexOff/4]`; `tok, idx` = the first used way with
  handler kind 7: `IC[(ICWayShapeOff+12w)/4]`, `IC[(ICWayHandlerOff+12w)/4] >> 8`; `tok2, idx2` the
  second such way; `own2` goes (no second own index).
- `hot/props.go:44-45`: `own` = `IC[ICIndexOff/4]`, `own2` = 0; the "any prototype/shape/chain arm
  filled" test becomes `IC[ICStateOff/4]>>6&7 != 0` (ways used).

### Step 2 as built

The entry is the 64-byte one above in every cell that holds entries: a function's site table, a
module's per-name cell, the keyed cache and a tier-2 feedback cell (`VM.newICCell` empties their ways
at birth; the keyed cache's claim empties the claimed entry). What differs from the plan:

- **No state word yet.** Ways used and the state are not kept: the collector and a guard change
  (below) can empty any way, so a reader scans the four shape words, a way being used when its shape
  word is not `ICWayEmpty`. Step 4 gives the word its states with the megamorphic transition.
  `hot/props.go`'s "any way filled" test is that scan, made with the step-2 commit as a compile fix,
  as is `baseline/tier2a.go`'s read of the kind-7 ways (both tier2's files; nothing else changed there).
- **The kind is the handler's top byte**, bits 24-28 (flags 29-31), the displacement or entry index
  bits 0-23: a field way's handler is then its displacement, the test for a field way one compare
  (`ICHandlerIndex`, a value no field way exceeds), and the template's `shr` goes. arm64's doubleword
  test is bits 0-31 and 56-63 zero; the `add` takes the displacement `lsr #32`.
- **One field kind for reads and writes.** A shape-keyed way is kind 0 whichever access filled it, and
  a write through it tests the entry's writable flag, as today's shape ways did; kind 16 is not used.
- **Fills** (`ICFILL` in both kernel files, `VM.icFill` in Go) put the way first: the way already
  keyed so moves to the front, else every way moves down one and way 3 drops out. A key has at most
  one way, so a prototype's kind-7 way and its kind-3/4 way replace each other.
- **The guard is one word for every deep and absent way.** A fill under a chain epoch other than the
  guard first empties the entry's kind-3 and kind-4 ways (`ICGUARD`), which that epoch already
  retired, so a new guard never revives them.
- **Probes check the kind.** A dead prototype's ref may come back as a shape's, and the collector
  empties only ways naming dead shapes, so the template and the kernels take a shape-keyed way only
  when its kind is 0, and a prototype-keyed one only as kind 7, 3 or 4 (which revalidate by name, or
  by the epoch every sweep moves).
- **Templates probe way 0 only** (step 3's inline half): GETPROP and SETPROP compare the receiver's
  shape word with way 0's and test the handler's low byte, with no test for an unshaped receiver (its
  0 is no way's). arm64 loads way 0's shape and handler as one doubleword, `eor`s the shape and
  `tst`s the low 40 bits. `handGetProp` and `handPropSet` probe all four ways before the index.
- The 64-byte alignment of the site table is not in this step.

### Prototype ways keyed by the receiver's shape

A shaped receiver's shape proves it lacks the name and proves its prototype (docs/45 D2), so the
ways past it are keyed by the shape: `handPropWalk` keys them by the receiver's shape while the
receiver has no internal cell (one may own a numeric name), by its prototype's ref otherwise
(`hkWayKey`, the high word of `mem.HdrScratch3`, whose low word keeps the walk's start for the links
`chainfill` marks). A hit at depth 1 fills kind 2 `ICLoadProto` (data = the prototype, the entry index
in the handler, checked by name as kind 7's is); deep and absent ways take the same key. `handGetProp`
probes the receiver's ways and on a kind 2-4 way enters the walk at the prototype's ways
(`hkWalkArms`), so a method read skips the receiver's own lookup and its index probe. Kind 2 is §3.3's
depth-1 LoadProto with the holder checked by name instead of by its shape: prototypes are not shaped
yet. `baseline/tier2a.go` reads a kind-2 way's prototype from its data (tier 2's file, two lines).
A shape-keyed probe takes no kind 7: the collector clears ways only in a collection where a shape
tree died, so a kind-7 way may outlive its prototype, whose ref a shape can then take. Kinds 3 and 4
under such a ref are safe: every sweep moves the epoch they hold under.

### Step 3, first half: transitions made in the kernel

`SHAPESTEP` (both kernel files: `handDefineProp`, `handPropSet`'s append, `handAddPrivate`) makes a
transition the tree lacks, as `heap.Heap.ShapeChild` makes it, when the parent is not closed, has no
child yet (trans word 0), has the object's count of entries, lacks the key on its path (a caller
skips its scan for the name on a transition, so an edge must never name a key the object holds), is
young or remembered (its trans word takes the child's ref with no barrier), and the tree's bound
(`ShapeTreeBudget`), the metadata budget and the allocation buffer (with `labRefill`) have room. The
child is bump-allocated and written whole: parent, key, attributes, count, flags (the parent's but
closed, the edge's, closed at `MaxShapedProps`), prototype, root, layout and the direct value's
displacement. Anything else hands off as before.

The budget moved where a kernel can count against it: the bytes and the limit are the header's
`mem.HdrShapeMeta` words, and a tree's shapes are its root's count of shapes, so the kernel's shape is
one `INCL` of the root's count and one add to the header word, neither a ref, so neither needs a
barrier. Go keeps only a tree's tables (transition and lookup) by its root, and a dead root returns
its tables' bytes and its count's shapes. The layout checker gained S7 (an edge's flags) and S8 (the
budget equals what the trees hold).

What still hands off (shift 4 census of the failing tests' handoffs, Go's `ShapeChild` run from a
handoff, by the parent's state): almost every remaining edge is from an old parent with a table, the
realm's root of a capacity (old, unremembered or remembered), plus a few old parents with one child.
The second half needs the kernel barrier (perf-arena-remset) and table inserts in the kernel.

### Derived instances born shaped

A derived class's instance is the base's construct's `this` with `new.target`'s prototype. The
super-call kernel (`handSuperCall`) birthed it unshaped, so every read of it skipped the ways and
scanned (deltablue's and richards' classes all extend one another: 35M of deltablue's 37M walks from
`handGetProp` were of unshaped receivers). Go's base construct for another `new.target` now records
in that derived constructor's cell (`noteDerived`) the capacity a super call gives (`DirectProps`,
in the flags' capacity byte, which a derived constructor's own constructs never take) and, with
shapes, the root its instance was born with (`FuncCtorShapeOff`). The kernel hands a derived
`new.target`'s first super call to Go (capacity byte 0) and stamps that root on the next ones while
it is still the root of the prototype and of the plain layout. Instructions on .13 (warp5 = step 3
first half): deltablue 26.30G → 23.96G, richards 19.55G → 17.60G.

### Step 4: the megamorphic cache

`value.MegaSet` hashes (shape, key) to one of 512 sets of 4 slots of 32 bytes: shape and key (one u64
compare), handler, data, and the chain epoch it was filled under at the IC entry's guard offset, so
a deep or an absent way's `chain` check reads a slot as it reads an entry. The cell is made with the
keyed cache when shapes are on, pinned, its address in `mem.HdrMegaIC` (0 for none), and registered
with `RegisterShapeRefs`, so `ClearDeadShapes` empties a slot naming a dead shape as it does a way.

- **Probe**: `handGetProp` after the receiver's ways miss (`rmega`), and the walk's arms after the ways
  keyed by the receiver's shape miss (`amega`, not for a primitive's prototype key).
- **Fill**: with the entry's own fill (field, prototype and deep or absent ways), only when the entry's
  four ways are full and the key is pinned (an interned name; a symbol can die and its slot would
  name a freed key). The set is MRU: the new slot first, the last drops out.
- Every kind keeps its own check on a hit: a field's shape proves the displacement, a prototype way's
  entry is checked by name, a deep or absent way's chain by the epoch.

Deltablue's rise was not megamorphic sites: its walks were the derived receivers above. The cache
takes 3K probes there (1.9K hits) and none in richards; it is for Next and json_bench (§5 step 6).

### Step 3, second half: old parents and tables, through the arena barrier

With the remembered set in the arena (docs/95, merged from perf-arena-remset), `SHAPESTEP` takes an
old parent: it runs `REMEMBER` on the parent before linking the child into its trans word, and on a
parent whose transitions are a table with room past the new way (below 3/4 full), it finds the
first empty way by the table's hash before allocating, keeps it in `hkScratch2` across the
allocation, remembers the table and writes the way (key, attributes, child) and the table's count
after the child is whole. `handDefineProp` and `handAddPrivate` remember an old object
whose direct block takes the entry instead of handing off, as `handPropSet` does, and
`handSetProtoObj` demotes a shaped literal (`heap.ShapeDemote`, as Go's `opSetProtoObj`) and
remembers an old one instead of handing off.

### Step 3, the rest: tables made in machine code, the spread and the kbuild appends

A tree's table bytes moved out of Go: a root's attributes word, which a root has no edge for, is
`value.ShapeTableBytesOff`, the bytes of its tree's transition and lookup tables. Go keeps only the
set of live roots (`shapeTable.trees`, for `ClearDeadShapes`), and S8 sums the roots' words. A
kernel that births a table adds its bytes there and to `mem.HdrShapeMeta`.

`SHAPESTEP`'s making half is `SHAPEMAKE` (both kernel files), which records a child as
`heap.Heap.shapeTransAdd` does in every case:

- no child yet: the trans word;
- a table with room past the new way: its first empty way;
- one child: a table of 4 ways born in the child's allocation (shape then table, one bump), taking
  the old child and the new one, the parent remembered;
- a full table (3/4): a table of twice its ways born the same way, which takes every way of the old
  table by its hash and then the new child; the old table is garbage, its bytes stay counted, as Go's
  growth leaves them.

The only refusals left are a key on the parent's path, the tree's bound and the budget, a full
remembered set and a refill the allocation buffer refuses. `SHAPEFIND` is the lookup half for a
caller holding the parent in a register.

`handObjSpread` takes a shaped target (a literal `{x, ...s}`, a Go-made `{}`): after the vetting,
each appended entry steps the target's shape (`SHAPEFIND`, then `SHAPEMAKE`), and a step it cannot
make demotes the target, as no handoff is possible past the vetting. A target whose shape has shared
slots hands off, since a merge writes values in place.

The kbuild appends (`assignAppend`: `Object.assign`, `Object.defineProperty`, `defineProperties`,
`Object.create` with properties, `__defineGetter__`/`__defineSetter__`) make transitions the same way
(`shapeMake`, `shapeNew`, with `remember`, kbuild's arena barrier), one allocation for a child and the
table it may need. The census tests that counted each case's first call left to Go
(`TestCoreObject*Shapes`) now want none, and the narrow set has no handoff left from shapes.

The interned roots moved into the arena as well: the root table (`value.TagShapeRoots`, a pinned
cell named by `mem.HdrShapeRoots`), `{cap, used, ways of {proto, layout, root}}`, probed as a
transition table by `(proto, layout)`, replaces Go's map. `ShapeRootFor`, `ShapeRootOf`,
`ForgetShapeRoots`, the ephemeron mark (`markShapeRoots`) and `ClearDeadShapes` read and rebuild it
in place; Go grows it past 3/4. `Object.create(p)` of any prototype finds `p`'s root there, or makes
one as Go does and puts it in the first empty way (kbuild `shapeRootFor`), so no `Object.create`
reaches Go; Go adopts a kernel-made root into its set of trees (`adoptShapeRoots`) before it counts
the budget or clears dead trees.
