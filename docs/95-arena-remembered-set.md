# 95. The remembered set in the arena

Status: in progress (branch perf-arena-remset).

## 1. Why

`mem.Barrier` appends the old cell it remembers to a Go slice (`Memory.remembered`). Machine code
cannot append to it, so a kernel or template that would store a reference into an old cell outside
the set hands off to Go, and Go's store runs the barrier:

- `handPropSet`: a write into an old object's entry, and an append to an old object's direct block.
- the kernels behind `SREMEMBERED` (13 sites: promises, streams), the kbuild kernels' `CallBarrier`
  callbacks (Object.assign, array mutators), Python's `pyStoreBarrier` templates.
- docs/91's shape transitions: a new child shape is young, and its old parent's transition word
  must take the barrier.

Each such store is a handoff in a hot loop after the first minor collection makes the program's
objects old. The barrier itself is a flag test and a push; the push is what machine code lacks.

## 2. Layout

- **The buffer** is a pinned cell of tag `mem.TagRemSet` (0xFE), mem's own as `TagFree` and
  `TagPrefix` are: no runtime defines the tag, no reference names the cell, so no marker reaches it,
  and a heap walk sees an unknown leaf. Its body is the remembered cells' refs, a u32 each.
- **`HdrRemSet`** (u64, after the refill batch's entries): the u32 arena offset where the next ref
  goes (the cursor) and the u32 offset where the buffer ends. **`HdrRemSet+8`**: the u32 offset of
  the buffer's first ref (0: no buffer yet), then a u32 of 0. All three are 0 until the first push,
  so the cursor is at the end and the first push goes to Go. `HeaderSize` grows by 16 and stays a
  multiple of 16.
- **Dedup** is `FlagRemembered` in the cell's header, as today: a cell is in the buffer once per
  cycle, and the flag is what every barrier tests.

The cursor/end pair is the allocation buffer's pattern (`HdrHeapNext`/`HdrHeapLimit`), so a push
needs one scratch register and one compare.

## 3. The push

    if flags & (Old|Remembered) == Old {
        if cursor >= end { slow path }
        [cursor] = ref; cursor += 4; flags |= Remembered
    }

- **Kernels**: `REMEMBER(ref, t, full)` in hand_amd64.s (test and push; `ref` a register holding
  the cell's ref, `t` scratch, `full` the label taken when the buffer has no room, normally
  `handoff`), `REMPUSH(ref, t, full)` after the caller's own test. arm64:
  `REMEMBER(ref, t, u, full)` and `REMPUSH(ref, t, u, full)`, two scratch registers. A push is six
  instructions on amd64 and nothing is called.
- **Go**: `Barrier` runs the same push, and on no room grows the buffer (§4) first.
- A kernel takes `full` before it has stored anything, as its old-cell handoff did: the instruction
  runs again in Go, whose barrier grows the buffer, and the kernel's push hits from then on.

## 4. Growth, the slow path

- `Barrier` with no room allocates a cell of twice the slots (at least 1024), pins it, copies the
  refs, publishes the three words and unpins the old cell, which the collector frees like any dead
  cell. Until then its bytes stay, so a `Remembered` view taken before the growth stays readable.
- The allocation may run lazy-sweep chunks, and the sweep's end clears the set (`endLazySweep`). The
  copy is made after the allocation returns, and the cell's flags are tested again before the push.
- When the allocation fails (the arena is at its cap), the ref goes on a Go spill list, which
  `Remembered`, `clearRemembered` and `forget` read too, and the next growth folds it in. Only a
  program at its memory cap reaches it; the buffer counts against the cap where the Go slice did not.
- The buffer never shrinks, as the Go slice's capacity never did.

## 5. Readers and clears

- `Remembered()` returns a `[]Ref` view over the buffer (joined with the spill list when there is
  one). The markers (js `markRemembered`, py `markRemembered`/`markYoungRemembered`) only read it;
  none stores while iterating.
- `clearRemembered` compacts the buffer in place, keeping the sealed prefix's refs and their flags
  (no marking reaches the prefix), and clearing the others' flags. Its callers do not change:
  `BeginCollection`, `endCycle` (every minor and full collection in generational mode),
  `endLazySweep`, `Sweep` while marking, `DropMarking`.
- `forget` (a remembered cell is freed: `Free`, `freeUnswept`, `Forget`) scans from the cursor down
  and swap-removes, as on the slice.
- `Tenure` moves the cursor back to the base. A buffer made before Tenure lies in the sealed prefix
  and serves until it grows; the cell it leaves there stays (the prefix is never swept), at most
  4 KB once.
- **The sweep oracle** clones the backing, so the buffer and its words travel with the clone; the
  spill list is cloned with the rest of the Go state.
- Python machine code clears `FlagRemembered` on storage its object left behind (`pyLeftBehind`):
  the ref stays in the buffer with its flag clear, and `markYoungRemembered` skips it, as today.

## 6. Marking

Incremental marking (docs/83) runs on the mutator's thread: while a mark is in progress, a marked
cell is old to the barrier, and the kernel's flag test is the one Go's makes. No marker runs
concurrently with machine code, so the push needs no atomics or fences.

## 7. Users

The first is `handPropSet` (both arches): a write into an old object's entry, or an append into an
old object's direct block, pushes instead of handing off. The append into an old object's extension
chain still hands off. The other sites of §1 switch by replacing their test-and-handoff with
`REMEMBER`; docs/91's transitions call `REMEMBER` on the parent shape before storing the child.
