# 45 — Hidden classes (shapes)

> Status: increments 0-3 implemented, behind `SetShapesForTest` (off by default). The first design
> (2026-09-27, branch `shapes-inc1`) was written against the lowered tier in `internal/vm`; this is
> the same design on the current tree: the shared arena code in `internal/heap` and `internal/value`,
> the JavaScript runtime in `internal/js/runtime`, and the hand-written kernels in
> `internal/jitcore` (docs/71).
>
> One line: give every plain object one u32 word that proves its layout (its keys, their order and
> attributes, its prototype), so a property access compares one word instead of re-proving the
> layout from the entries.

## 1. The object model the shapes describe

An object is a `TagObject` cell (`value.ObjBodySize`, or `FuncObjBodySize` for a function):

```
+0   count     u32   entry cursor across the chain
+4   flags     u32   ObjNonExtensible, ObjBoxedProps, … (value.go)
+8   next      u32   first TagPropExt cell, 0 = none
+12  proto     u32   [[Prototype]], 0 = null
+16  internal  u32   exotic internal cell, 0 = plain
+20  shape     u32   TagShape ref, 0 = UNSHAPED (value.ObjShapeOff)
+24  entries   DirectProps × {name u32, flags u32, value 16 B}

TagPropExt: +0 next, +4 hash (the TagPropHash index, first ext cell only: value.ExtHashOff), +8 entries
```

Increment 0 (on main) moved the hash index from +20 to the first extension cell and made +20 the
shape word. Names are interned refs (symbols are cell refs), so a key compare is a u32 compare. The
entries stay self-describing: a shape is a proof over them, not a replacement, so every reader of
names and flags is unchanged and demotion is free.

## 2. The shape cell

`value/shape.go`. `TagShape = 66`, body 32 B:

```
+0   parent   u32   the shape this one extends, 0 = a root
+4   key      u32   the edge's key (interned name or symbol ref); 0 at a root
+8   attrs    u32   the added entry's PropFlags & ShapeAttrMask, | ShapeAttrShared for a KindBox slot
+12  nprops   u32   entries of an object of this shape; the edge added entry nprops-1
+16  flags    u32   ShapeHas{Accessor,NonEnum,Private,Symbol,Shared}, inherited down the tree
+20  proto    u32   the prototype of every object of this shape (decision D2)
+24  trans    u32   0 | the one child TagShape | a TagShapeTrans table
+28  count    u32   at a root: the shapes in its tree (ShapeTreeBudget)
```

`TagShapeTrans = 67`: `{cap, used, cap × {key, attrs, child, _}}`, open addressing keyed by
(key, attrs), hash `value.ShapeTransHash`, doubled at 3/4. The first child sits in `trans` itself.
Reserved: `TagShapeLookup = 68` (key → slot past 8 entries), `TagShapeIC = 70` (per-site shape
ways), `TagLiteralShapes = 72` (a literal site's shape).

Shape 0 is absorbing in the sense that matters: an unshaped object makes no claim, and writing 0 is
always sound. The only unsound act is changing a layout while a non-zero shape stays.

## 3. Decisions

- **D1** the shape word replaces the hash word at +20; the index moves to the first ext cell. No
  object grows. (Increment 0.)
- **D2** the prototype is in the shape; `obj.proto` is a mirror the checker holds equal (S4). One
  compare proves the layout and the prototype.
- **D3** slim entries / one out-of-line store: deferred.
- **D4** deleting the last-added key rolls back to the parent; any other delete demotes.
- **D5** strong transitions under a per-tree budget (`ShapeTreeBudget = 4096`; past it a new edge
  demotes). Weak transitions (pruned before sweep) are owed before a copying nursery.
- **Roots.** One root per realm for plain objects whose prototype is the realm's
  `%Object.prototype%` (`vm.objectRoot`, a realm field), made with that prototype at InstallBuiltins
  so the realm's snapshot holds it from then on (a root made later, while the realm runs, would be
  lost from the snapshot when the realm is left, and the realm would grow a second tree on its next
  entry). It is published in the machine header next to `HdrObjectProto`:
  `mem.HdrObjectRootShape = 108`, the high half of that word.
- **Lazy shaping.** No birth writes a shape. An unshaped object takes the root with its FIRST
  appended entry, when it is then a plain object of a plain cell (`heap.PlainObjCellTotal`) with the
  root's prototype and no flag but `value.ShapedObjFlags` (`heap.Shapeable`). This is what spares the
  ~95 birth sites that write a prototype after `newObject`: a birth's prototype write happens before
  any append, so the first append sees the final prototype. Only writes to an object that may
  already be shaped need a demote (§5).
- `MaxShapedProps = 64`: past it the object demotes.

## 4. The GC

Shapes are traced cells (`heap.Tracer.MarkShape`). `MarkObjectBody` marks the object's shape; marking
a shape marks its whole tree (parents, children through `trans` and tables, every edge's key, the
prototype), since transitions are strong. A key is marked whatever it is: an interned name is pinned,
but a private name's key is a string its class's evaluation makes, which dies with the class, and a
dead key's ref read as a symbol's header marked a non-cell. A realm's root is marked with the realm
(`markRealm`). A tenured shape that gains a transition is in the remembered set and re-traced by
`MarkInternalCell`'s TagShape and TagShapeTrans arms. A Children enumeration (heap snapshots) skips
shapes.

A way in an inline cache never re-checks the layout, so its shape must never be freed and its ref
reused by another shape while the way can match. Today that holds with no marking of the ways: a
way's shape belongs to a tree whose root is a realm field, realms live as long as the VM, and
transitions are strong, so no shape is ever freed. Marking the per-name ways at every collection
cost a walk of every module's name cache (hundreds of thousands of entries on the Next bundle), so it
waits for the change that needs it: weak transitions (D5) or a realm that can die must mark the
ways, or clear them after the mark.

## 5. Soundness

### 5.1 The invariant, checked

`shape_check.go` (`SetLayoutCheckForTest`) walks the heap at every collection; with GC stress that is
every allocation exit. For every object with shape S ≠ 0:

| clause | |
|---|---|
| S1 | S is a TagShape whose parent chain reaches a root (nprops 0, key 0), one edge per entry |
| S2 | count == S.nprops, and no entry is a tombstone |
| S3 | entry i is edge i's key and attributes; a KindBox value exactly where the edge says shared |
| S4 | obj.proto == S.proto |
| S5 | a plain cell, internal 0, flags ⊆ ShapedObjFlags (HasIndexedEntry, AppendProto) |

H1-H4 (the hash index) are increment 0's.

### 5.2 Every layout writer

| path | action |
|---|---|
| append funnel `objHashAfterAppend` (appendPropAt, appendPropBox, defineAccessor, private elements, the function tail), `heap.AppendProp` | `heap.ShapeAppended`: the transition, the root for a first entry, or demote |
| `heap.RemoveEntry` shift | last-added: parent (D4); otherwise demote |
| `RemoveEntry` tombstone and straggler paths, `CompactEntries` | demote |
| attribute change of an existing entry: defineAccessor and defineOwnProp found, clearOwnEnum, definePrivateAccessorHalf | `heap.ShapeReattr`: the last-added entry re-takes its edge from the parent, others demote |
| seal, freeze, swapEntries | demote |
| `heap.SetInternal`, `vm.setObjInternal` | demote on change |
| prototype writes on possibly-shaped objects: ordinarySetProto, proto.go, the intrinsics re-parented at install | demote |
| layout flags (NonExtensible, BoxedProps, ModuleNamespace, Watched, the TA and for-of latches) | demote at each writer |
| namespace and deferred-namespace rebuilds (count reset) | demote |
| kernels `handDefineProp`, `handPropSet` (SETPROP and SETINDEX appends) | SHAPESTEP (§6.1) |
| kernel births (`handNewObject`, literals, functions, arrays) | none: born unshaped |
| in-place value writes (setEntryValue, handSetProp) | none: values are not layout |

A writer missing from this table is a stale shape; the checker legs (§7) are what find it.

## 6. Machine code

### 6.1 Appends (increment 2)

`SHAPESTEP` (hand_arm64.s, hand_amd64.s) runs before an append writes anything. A shaped object
takes its transition for (key, DefaultDataAttrs): the one child in `trans`, or a probe of the
table with the same hash as Go. An unshaped object with count 0 that `Shapeable` would allow takes
the root of its own capacity (`SHROOT`): the first realm's roots of every capacity a plain object is
born with (2, 4, 8, 9-16) are made at its install and published once in the sweep-gen mirror cell
(`value.MirrorPlainRootsOff`), and an object of that realm's Object.prototype takes the one of its
capacity, so a literal `handNewObject` births at its exact capacity is shaped by its first append like
an 8-entry one (an object of another realm stays unshaped in machine code, as a literal template is). (Until 2026-11-21 only the 8-entry cell took a root, which left
every small literal born in machine code unshaped: on Next, 11% of the receivers of a GETPROP were
shaped; with every capacity, 26%.) The result waits in `HdrScratch2` and is stored with the count. A
transition not made yet hands off: the bytecode tier's append makes it, so a shape's first object
pays one handoff per edge and every later one none.

### 6.2 Reads (increment 3)

The per-name IC entry (`value.ICEntrySize`, one per name const per module) gives its unused quartet
to two shape ways `{shape0, slot0, shape1, slot1}` (`value.ICShape0Off`…). `handGetProp` compares a
shaped receiver's shape word with each way and, on a match, loads the direct entry's value: no
internal, name, flags, box or hole check (the fill takes only non-shared data entries in the direct
block). The walk's direct-block hit on a shaped receiver fills way 0 and moves the old way 0 to way 1.
A miss is the old path, unchanged.

## 7. Tests and legs

- `shape_test.go`: transitions, sharing, rollback, demotion, reattribution, symbols, the index at 40
  keys, the 64-key bound (TestShapeTransitions); every layout change on both tiers under GC stress
  with the checker, and the checker catching each clause broken by hand
  (TestShapeCheckerHoldsUnderStress); internal-cell demotion (TestShapeInternalDemotes); kernel
  appends (TestShapeKernelAppends); the ways (TestShapeWaysRead). Each was ablated: the kernels'
  demote, ShapeReattr, shapeRemoved, the kernel transition store, either way's hit.
- `ZZ_SHAPES=0` turns shapes off (on by default since docs/91 step 5) for the runtime package and the test262 runner; `ZZ_SHAPECHECK=1`
  adds the checker at every collection. Under ZZ_SHAPES the tests that count handoffs
  (TestDefinePropExtension, TestSetPropWalk, TestSymbolKeyedSet, TestCollectionNew/grow) see the
  first object's one handoff per edge, and TestPacedNativeAllocOff's collection count moves; both
  are expected.

## 8. Next

1. Turn shapes on by default once an A/B shows the ways pay for the steps. They do not yet: on
   2026-11-16, with closed shapes (§5: a missing transition from a closed shape demotes in machine
   code), Next went from 4,535 to 4,602 CPU µs a request (+1.5%) and 1% fewer requests a second with
   shapes on. Only plain objects of `Object.prototype` take shapes and only GETPROP reads through the
   ways, so every object creation pays the step and few reads gain. With shapes on,
   `js.TestErrOutOfMemory` also fails: after an out-of-memory error, `1 + 1` cannot allocate. Fix
   that before turning shapes on.

   2026-11-21, Mac differential, instructions a Next request: shapes on cost +1.93% (24.865M against
   24.395M); with the kernel's roots by capacity, +1.67% (24.803M), shaped GETPROP receivers going
   from 3.1K to 7.3K a request (of 28.4K), way hits from 0.6K to 3.4K, SETPROP way hits from 0.1K to
   1.1K. Why the ways cannot pay as they are: a GETPROP template's index probe (`ownEntryProbe`)
   already hits a plain receiver at its cached index for ~17 instructions, so a way hit saves ~7,
   while the shape probe costs 2 on every unshaped receiver (11.6K exotic receivers alone) and ~9 on
   every shaped miss (per-name ways thrash: 47% of shaped receivers hit); every shaped append takes
   a transition (~10 instructions in a kernel, ~80 in Go: `ShapeAppended`, `ShapeChild`); and the
   Go shape bookkeeping (appends, `ShapeOwnEntry`, `Shapeable`, `ShapeReattr`'s parent walk, the
   marking of young shapes) is ~250K instructions a request. What would pay: removing whole kernel
   calls rather than probe instructions, i.e. an append way at the DEFINEPROP/SETPROP site (4.4K
   handDefineProp calls a request at ~95 instructions each, a shape compare + entry write + shape
   store instead), store ways hitting in the template (each a whole handSetProp call), per-site
   ways (item 4) so a polymorphic name stops thrashing, and the absent way (a shape way with the
   shape's low bit set, saying the receiver lacks the name and pointing into its prototype's direct
   block) once more receivers reaching the walk are shaped: today 526 hits a
   request do not pay for the ~75K instructions its receiver-shape bookkeeping adds to every walk.
2. Arbitrary prototypes: roots per prototype (`TagProtoInfo` hung off a prototype's unique shape),
   so class instances and `Object.create` objects are shaped; then a receiver-shape-keyed proto
   read (holder validity cell) replaces the receiver scan in `handPropWalk`.
3. Store ways in `handSetProp` (writable data, the barrier rule unchanged); an own accessor way.
4. Per-site ways (`TagShapeIC`) instead of per-name, so a polymorphic name does not thrash two ways.
5. Literal births with a precomputed shape (`TagLiteralShapes`), and kernel births taking the root.
6. Weak transitions (D5) before any copying nursery.
