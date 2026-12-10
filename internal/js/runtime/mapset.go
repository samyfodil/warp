package runtime

// Map and Set. Both are exotic objects (proto = %Map.prototype%/%Set.prototype%) whose ObjInternalOff
// points to a deterministic hash table (Tyler Close's design — see the TagMapTable/TagSetTable layout
// in value.go): O(1) average get/set/has/delete AND O(1) deterministic insertion-order iteration. A
// Map entry is key+value (32B stride); a Set entry is key only (16B stride). Lookups hash the key and
// walk a bucket chain, comparing with SameValueZero. Delete tombstones the entry (key = KindMissing);
// a grow drops the tombstones and moves every walk that holds a data index (remapMapCursors).

import (
	"math"
	"math/bits"
	"sort"
	"strconv"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

const (
	mapStride = value.HTMapStride // a Map data entry: key Value (16) + value Value (16)
	setStride = value.HTSetStride // a Set data entry: key Value (16) only

	htInitCap = value.HTInitCap

	iterKeys    uint32 = 0
	iterValues  uint32 = 1
	iterEntries uint32 = 2
)

// Private slot keys for a Map/Set iterator's state (never enumerated; ownEntry steps over them).
//
// A Map Iterator and a Set Iterator carry DIFFERENT slots: [[Map]]/[[MapNextIndex]]/
// [[MapIterationKind]] versus [[SetData]]/[[SetNextIndex]]/[[SetIterationKind]] (24.1.5.1 /
// 24.2.6.1). That is the whole of the brand check %MapIteratorPrototype%.next and
// %SetIteratorPrototype%.next perform; a shared triple would make the two interchangeable.
type collIterSlots struct{ target, index, kind string }

var (
	mapIterSlots = collIterSlots{"\x00MapIterator.map", "\x00MapIterator.nextIndex", "\x00MapIterator.kind"}
	setIterSlots = collIterSlots{"\x00SetIterator.setData", "\x00SetIterator.nextIndex", "\x00SetIterator.kind"}
)

// collIterKeys is one brand's slot triple interned once, with the entry indexes each key was found
// at last (privateEntryAt): every collection iterator gets its three slots in one order, so a step
// confirms a name at a known index instead of looking each key up.
type collIterKeys struct {
	target, index, kind uint32
	at                  [3][2]uint32
}

// collIterKeysOf is the Map (isMap) or Set iterator brand's interned slot keys, nil while one cannot
// be interned.
func (vm *VM) collIterKeysOf(isMap bool) *collIterKeys {
	k, slots := &vm.collIterKeys[0], mapIterSlots
	if !isMap {
		k, slots = &vm.collIterKeys[1], setIterSlots
	}
	if k.target == 0 || k.index == 0 || k.kind == 0 {
		k.target, k.index, k.kind = vm.mustKey(slots.target), vm.mustKey(slots.index), vm.mustKey(slots.kind)
		if k.target == 0 || k.index == 0 || k.kind == 0 {
			return nil
		}
	}
	return k
}

// ── hash + equality ───────────────────────────────────────────────────────────

// sameValueZero implements the SameValueZero equality Map/Set keys use: === except that NaN equals
// NaN (and, like ===, +0 equals -0). strictEquals already compares strings by content and BigInts by
// value, so this layers only the NaN case on top.
func (vm *VM) sameValueZero(a, b value.Value) bool {
	if a.IsNumber() && b.IsNumber() {
		x, y := a.Number(), b.Number()
		if x != x && y != y { // NaN, NaN
			return true
		}
		return x == y // +0 == -0
	}
	return vm.strictEquals(a, b)
}

// hashValue hashes a key consistently with sameValueZero: SameValueZero-equal keys hash equal.
// Numbers hash their normalized bits (−0→+0, all NaN→one hash), strings/BigInts hash by content/value,
// everything else by its raw (kind, payload) words — identity for objects/symbols.
func (vm *VM) hashValue(v value.Value) uint32 {
	switch {
	case v.IsNumber():
		f := v.Number()
		if f != f { // NaN — single hash for every NaN
			return 0x7ff80000
		}
		if f == 0 { // collapse -0 and +0 to the same bits
			f = 0
		}
		return mix64(math.Float64bits(f))
	case v.IsString():
		h, err := arenastr.Hash(vm.mem, v.Ref())
		if err != nil {
			return arenastr.HashString("")
		}
		return h
	case v.IsBigInt():
		z := vm.bigIntOf(v)
		h := uint32(2166136261)
		if z.Sign() < 0 {
			h = (h ^ 1) * 16777619
		}
		for _, b := range z.Bytes() {
			h = (h ^ uint32(b)) * 16777619
		}
		return h
	default:
		return mix64(v.Kind) ^ mix64(v.Payload)
	}
}

func mix64(x uint64) uint32 {
	x ^= x >> 33
	x *= 0xff51afd7ed558ccd
	x ^= x >> 33
	return uint32(x)
}

// ── cell field access (offsets are body-relative; table is a TagMapTable/TagSetTable ref) ─────────

func (vm *VM) htBucket(table, b uint32) uint32  { return vm.heap.HtBucket(table, b) }
func (vm *VM) htSetBucket(table, b, idx uint32) { vm.heap.HtSetBucket(table, b, idx) }
func (vm *VM) htChain(table, chainsBase, i uint32) uint32 {
	return vm.heap.HtChain(table, chainsBase, i)
}
func (vm *VM) htSetChain(table, chainsBase, i, next uint32) {
	vm.heap.HtSetChain(table, chainsBase, i, next)
}
func (vm *VM) htSetKey(table, dataBase, stride, i uint32, k value.Value) {
	vm.heap.HtSetKey(table, dataBase, stride, i, k)
}
func (vm *VM) htSetValue(table, dataBase, stride, i uint32, v value.Value) {
	vm.heap.HtSetValue(table, dataBase, stride, i, v)
}

// newHashTable allocates an empty table cell (all buckets EMPTY) with the given tag and capacities.
func (vm *VM) newHashTable(tag uint8, bucketCount, dataCap, stride uint32) (uint32, error) {
	return vm.heap.NewHashTable(tag, bucketCount, dataCap, stride)
}

// htFind returns the data index of key in the table (HTEmpty if absent). bucketCount must be a power
// of two; mask = bucketCount-1.
func (vm *VM) htFind(g htGeom, k value.Value) uint32 {
	b := vm.hashValue(k) & (g.BucketCount - 1)
	for i := vm.htBucket(g.Ref, b); i != value.HTEmpty; i = vm.htChain(g.Ref, g.ChainsBase, i) {
		ek := vm.htKey(g.Ref, g.DataBase, g.Stride, i)
		if !ek.IsMissing() && vm.sameValueZero(ek, k) {
			return i
		}
	}
	return value.HTEmpty
}

// htGeom caches a table's per-operation geometry (heap.HtGeom).
type htGeom = heap.HtGeom

func (vm *VM) geometry(table uint32) htGeom { return vm.heap.HtGeometry(table) }

// htInsert sets key→val on the Map/Set whose object is objRef (val ignored for a Set). Overwrites an
// existing key's value; otherwise appends a new entry, growing (and rebuilding buckets) when the data
// region is full. Returns the (possibly new) table ref.
func (vm *VM) htInsert(objRef uint32, key, val value.Value) error {
	g := vm.geometry(vm.objInternal(objRef))
	if i := vm.htFind(g, key); i != value.HTEmpty {
		if g.Stride == mapStride {
			vm.htSetValue(g.Ref, g.DataBase, g.Stride, i, val)
		}
		return nil
	}
	used := vm.readU32(g.Ref, value.HTUsedOff)
	if used == g.DataCap {
		grown, err := vm.htGrow(objRef, g.Ref)
		if err != nil {
			return err
		}
		g = vm.geometry(grown)
		used = vm.readU32(g.Ref, value.HTUsedOff)
	}
	vm.htSetKey(g.Ref, g.DataBase, g.Stride, used, key)
	if g.Stride == mapStride {
		vm.htSetValue(g.Ref, g.DataBase, g.Stride, used, val)
	}
	vm.heap.HtLink(g, used, vm.hashValue(key))
	vm.writeU32(g.Ref, value.HTUsedOff, used+1)
	vm.writeU32(g.Ref, value.HTSizeOff, vm.readU32(g.Ref, value.HTSizeOff)+1)
	return nil
}

// htGrow reallocates the full table, rebuilds the buckets over the live entries, repoints objRef's
// internal cell and returns the new table ref. The live entries are packed in order, the tombstones
// dropped, into a table of the same capacity when they fill at most half of it and of twice that
// otherwise, as V8's OrderedHashTable rehashes; every walk holding a data index moves with them
// (remapMapCursors). Without that a Map that churns (set and delete, a store of in-flight requests)
// grew with every key it ever held: Next.js's tracer's span store doubled to 2.6 MB in 4,000 requests.
// A table the for-of fast path ran over (value.HTFastIterated) keeps its indices instead: twice the
// capacity, every slot copied verbatim. A WeakMap or WeakSet has no iterator, and the collector
// tombstones its entries as their keys die: it drops its tombstones and doubles only when they were
// fewer than half.
func (vm *VM) htGrow(objRef, oldTable uint32) (uint32, error) {
	oldCell := vm.mem.Cell(mem.Ref(oldTable))
	tag, aux := oldCell.Tag, oldCell.Aux
	if tag == value.TagWeakMapTable || tag == value.TagWeakSetTable {
		return vm.htRebuildWeak(objRef, oldTable)
	}
	old := vm.geometry(oldTable)
	oldUsed := vm.readU32(oldTable, value.HTUsedOff)
	oldSize := vm.readU32(oldTable, value.HTSizeOff)
	pack := aux&value.HTFastIterated == 0 && oldSize < oldUsed
	newCap := max(old.DataCap*2, htInitCap)
	if pack && oldSize <= old.DataCap/2 {
		newCap = max(old.DataCap, htInitCap)
	}
	newTable, err := vm.newHashTable(tag, newCap, newCap, old.Stride) // bucketCount == dataCap
	if err != nil {
		return 0, err
	}
	vm.mem.Cell(mem.Ref(newTable)).Aux = aux
	g := vm.geometry(newTable)
	var dropped []uint32 // the old indices of the tombstones packing drops, ascending
	n := uint32(0)
	for i := uint32(0); i < oldUsed; i++ {
		// old is read after the alloc; refs are stable and Body is re-fetched per access, so this is safe.
		k := vm.htKey(old.Ref, old.DataBase, old.Stride, i)
		if pack && k.IsMissing() {
			dropped = append(dropped, i)
			continue
		}
		vm.htSetKey(g.Ref, g.DataBase, g.Stride, n, k)
		if g.Stride == mapStride {
			vm.htSetValue(g.Ref, g.DataBase, g.Stride, n, vm.htValue(old.Ref, old.DataBase, old.Stride, i))
		}
		if !k.IsMissing() {
			vm.heap.HtLink(g, n, vm.hashValue(k))
		}
		n++
	}
	vm.writeU32(g.Ref, value.HTUsedOff, n)
	vm.writeU32(g.Ref, value.HTSizeOff, oldSize)
	vm.setObjInternal(objRef, newTable)
	if len(dropped) > 0 {
		vm.remapMapCursors(objRef, dropped)
	}
	return newTable, nil
}

// mapWalk is a Go walk over a Map or Set by data index (forEach, the set methods) that calls user code,
// which can grow the table under it: next is the index it resumes at.
type mapWalk struct {
	obj  uint32
	next *uint32
}

// walkMap registers next, the data index a Go walk over the Map or Set objRef resumes at, so a grow
// moves it with the entries. The returned func drops it.
func (vm *VM) walkMap(objRef uint32, next *uint32) func() {
	n := len(vm.mapWalks)
	vm.mapWalks = append(vm.mapWalks, mapWalk{objRef, next})
	return func() { vm.mapWalks = vm.mapWalks[:n] }
}

// remapMapCursors moves every data index held on the Map or Set objRef -- each live Map or Set
// Iterator's [[NextIndex]] (mapIters) and each Go walk's (mapWalks) -- onto the packed table: an index
// drops by the number of entries packing dropped below it, so it resumes at the entry it would have.
func (vm *VM) remapMapCursors(objRef uint32, dropped []uint32) {
	move := func(next uint32) uint32 {
		return next - uint32(sort.Search(len(dropped), func(i int) bool { return dropped[i] >= next }))
	}
	for _, w := range vm.mapWalks {
		if w.obj == objRef {
			*w.next = move(*w.next)
		}
	}
	iters := vm.mapIters[objRef]
	if len(iters) == 0 {
		return
	}
	slots := mapIterSlots
	if vm.mem.Cell(mem.Ref(vm.objInternal(objRef))).Tag == value.TagSetTable {
		slots = setIterSlots
	}
	key := vm.mustKey(slots.index)
	for _, it := range iters {
		if box, ok := vm.privateEntry(it, key); ok {
			if f := vm.readBox(box).Number(); f > 0 {
				vm.writeBox(box, value.Number(float64(move(uint32(f)))))
			}
		}
	}
}

// pruneMapIters drops the iterators the mark did not reach, and the collections, from mapIters before
// the sweep frees them and their refs can name new cells.
func (vm *VM) pruneMapIters() {
	live := func(ref uint32) bool {
		return vm.mem.IsMarked(mem.Ref(ref)) || vm.mem.IsTenured(mem.Ref(ref)) || vm.mem.IsPinned(mem.Ref(ref))
	}
	for obj, iters := range vm.mapIters {
		if !live(obj) {
			delete(vm.mapIters, obj)
			continue
		}
		kept := iters[:0]
		for _, it := range iters {
			if live(it) {
				kept = append(kept, it)
			}
		}
		if len(kept) == 0 {
			delete(vm.mapIters, obj)
		} else {
			vm.mapIters[obj] = kept
		}
	}
	// A Go map keeps the buckets of its largest size, which a range walks: an emptied one took 15 µs
	// of every collection on a Next.js server.
	if len(vm.mapIters) == 0 {
		vm.mapIters = nil
	}
}

// htRebuildWeak is htGrow for a weak table: the live entries, packed, in a table of the same capacity
// when they fill at most half of it, of twice that otherwise.
func (vm *VM) htRebuildWeak(objRef, oldTable uint32) (uint32, error) {
	tag := vm.mem.Cell(mem.Ref(oldTable)).Tag
	old := vm.geometry(oldTable)
	oldUsed := vm.readU32(oldTable, value.HTUsedOff)
	size := vm.readU32(oldTable, value.HTSizeOff)
	newCap := max(old.DataCap, htInitCap)
	if size > newCap/2 {
		newCap *= 2
	}
	newTable, err := vm.newHashTable(tag, newCap, newCap, old.Stride)
	if err != nil {
		return 0, err
	}
	g := vm.geometry(newTable)
	n := uint32(0)
	for i := uint32(0); i < oldUsed; i++ {
		k := vm.htKey(old.Ref, old.DataBase, old.Stride, i)
		if k.IsMissing() {
			continue
		}
		vm.htSetKey(g.Ref, g.DataBase, g.Stride, n, k)
		if g.Stride == mapStride {
			vm.htSetValue(g.Ref, g.DataBase, g.Stride, n, vm.htValue(old.Ref, old.DataBase, old.Stride, i))
		}
		vm.heap.HtLink(g, n, vm.hashValue(k))
		n++
	}
	vm.writeU32(g.Ref, value.HTUsedOff, n)
	vm.writeU32(g.Ref, value.HTSizeOff, n)
	vm.setObjInternal(objRef, newTable)
	return newTable, nil
}

// htDelete tombstones key's entry (key = empty, value cleared) and decrements size. The slot and its
// chain link stay until the next grow drops them. Returns whether the key was present.
func (vm *VM) htDelete(table uint32, key value.Value) bool {
	g := vm.geometry(table)
	i := vm.htFind(g, key)
	if i == value.HTEmpty {
		return false
	}
	vm.htSetKey(g.Ref, g.DataBase, g.Stride, i, value.Missing(0))
	if g.Stride == mapStride {
		vm.htSetValue(g.Ref, g.DataBase, g.Stride, i, value.Undefined)
	}
	vm.writeU32(g.Ref, value.HTSizeOff, vm.readU32(g.Ref, value.HTSizeOff)-1)
	return true
}

// htClear empties the table: tombstone every live entry in place and reset all buckets. Used (the
// iteration bound) is left untouched, so an iterator created before clear sees the cleared entries as
// gone and still visits entries added afterward — per spec.
func (vm *VM) htClear(table uint32) {
	g := vm.geometry(table)
	used := vm.readU32(g.Ref, value.HTUsedOff)
	for i := uint32(0); i < used; i++ {
		vm.htSetKey(g.Ref, g.DataBase, g.Stride, i, value.Missing(0))
		if g.Stride == mapStride {
			vm.htSetValue(g.Ref, g.DataBase, g.Stride, i, value.Undefined)
		}
	}
	for b := uint32(0); b < g.BucketCount; b++ {
		vm.htSetBucket(g.Ref, b, value.HTEmpty)
	}
	vm.writeU32(g.Ref, value.HTSizeOff, 0)
}

// ── brand check ─────────────────────────────────────────────────────────────────

// tableOf returns the receiver's object ref and its internal table cell, requiring the exact tag
// (TagMapTable for Map methods, TagSetTable for Set methods) so a cross-brand call throws.
func (vm *VM) tableOf(this value.Value, wantTag uint8, method string) (objRef, table uint32, err error) {
	if this.IsObjectLike() {
		if cell := vm.objInternal(this.Ref()); cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == wantTag {
			return this.Ref(), cell, nil
		}
	}
	return 0, 0, vm.throwType(method + " called on incompatible receiver")
}

// ── Map host methods ────────────────────────────────────────────────────────────

func hostMapCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNewTarget("Map"); err != nil { // 24.1.1.1 step 1
		return value.Undefined, err
	}
	table, err := vm.newHashTable(value.TagMapTable, htInitCap, htInitCap, mapStride)
	if err != nil {
		return value.Undefined, err
	}
	vm.setObjInternal(this.Ref(), table)
	return value.Undefined, vm.collectionFill(this, arg(args, 0), true)
}

// hostMapGetOrInsert is Map.prototype.getOrInsert(key, value) (upsert proposal): return the existing
// value if key is present, else insert value and return it.
func hostMapGetOrInsert(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, table, err := vm.tableOf(this, value.TagMapTable, "Map.prototype.getOrInsert")
	if err != nil {
		return value.Undefined, err
	}
	key := normalizeKey(arg(args, 0))
	g := vm.geometry(table)
	if i := vm.htFind(g, key); i != value.HTEmpty {
		return vm.htValue(g.Ref, g.DataBase, g.Stride, i), nil
	}
	val := arg(args, 1)
	return val, vm.htInsert(objRef, key, val)
}

// hostMapGetOrInsertComputed is Map.prototype.getOrInsertComputed(key, callbackfn): return the existing
// value if present, else compute callbackfn(key), store, and return it. The callback may mutate the map,
// so the post-callback htInsert re-finds the canonical key (update-or-append) per spec.
func hostMapGetOrInsertComputed(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, table, err := vm.tableOf(this, value.TagMapTable, "Map.prototype.getOrInsertComputed")
	if err != nil {
		return value.Undefined, err
	}
	cb := arg(args, 1)
	if !cb.IsFunction() {
		return value.Undefined, vm.throwType("Map.prototype.getOrInsertComputed callbackfn is not a function")
	}
	key := normalizeKey(arg(args, 0))
	g := vm.geometry(table)
	if i := vm.htFind(g, key); i != value.HTEmpty {
		return vm.htValue(g.Ref, g.DataBase, g.Stride, i), nil
	}
	val, err := vm.call1(cb, value.Undefined, key)
	if err != nil {
		return value.Undefined, err
	}
	return val, vm.htInsert(objRef, key, val)
}

func hostMapForEach(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.collectionForEach(this, value.TagMapTable, "Map.prototype.forEach", arg(args, 0), arg(args, 1))
}

func hostMapKeys(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.collectionIterator(this, value.TagMapTable, "Map.prototype.keys", iterKeys)
}
func hostMapValues(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.collectionIterator(this, value.TagMapTable, "Map.prototype.values", iterValues)
}
func hostMapEntries(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.collectionIterator(this, value.TagMapTable, "Map.prototype.entries", iterEntries)
}

func hostMapSize(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	_, table, err := vm.tableOf(this, value.TagMapTable, "get Map.prototype.size")
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(float64(vm.readU32(table, value.HTSizeOff))), nil
}

// ── Set host methods ────────────────────────────────────────────────────────────

func hostSetCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNewTarget("Set"); err != nil { // 24.2.1.1 step 1
		return value.Undefined, err
	}
	table, err := vm.newHashTable(value.TagSetTable, htInitCap, htInitCap, setStride)
	if err != nil {
		return value.Undefined, err
	}
	vm.setObjInternal(this.Ref(), table)
	return value.Undefined, vm.collectionFill(this, arg(args, 0), false)
}

func hostSetForEach(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.collectionForEach(this, value.TagSetTable, "Set.prototype.forEach", arg(args, 0), arg(args, 1))
}

func hostSetValues(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	// Set.prototype.keys === Set.prototype.values: both yield the elements.
	return vm.collectionIterator(this, value.TagSetTable, "Set.prototype.values", iterValues)
}
func hostSetEntries(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.collectionIterator(this, value.TagSetTable, "Set.prototype.entries", iterEntries)
}

func hostSetSize(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	_, table, err := vm.tableOf(this, value.TagSetTable, "get Set.prototype.size")
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(float64(vm.readU32(table, value.HTSizeOff))), nil
}

// ── shared method bodies ──────────────────────────────────────────────────────────

// collectionForEach calls cb(value, key, collection) for each live entry in insertion order, re-reading
// the table each step so entries added during the callback are visited and entries deleted before they
// are reached are skipped (per spec). For a Set, value === key.
func (vm *VM) collectionForEach(this value.Value, tag uint8, method string, cb, thisArg value.Value) (value.Value, error) {
	objRef, _, err := vm.tableOf(this, tag, method)
	if err != nil {
		return value.Undefined, err
	}
	if !cb.IsFunction() {
		return value.Undefined, vm.throwType(method + " callback is not a function")
	}
	var next uint32
	defer vm.walkMap(objRef, &next)()
	for {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		g := vm.geometry(vm.objInternal(objRef)) // re-fetch: the callback may have grown (repointed) the table
		if next >= vm.readU32(g.Ref, value.HTUsedOff) {
			break
		}
		i := next
		next++
		k := vm.htKey(g.Ref, g.DataBase, g.Stride, i)
		if k.IsMissing() {
			continue
		}
		v := k
		if g.Stride == mapStride {
			v = vm.htValue(g.Ref, g.DataBase, g.Stride, i)
		}
		if _, cerr := vm.call3(cb, thisArg, v, k, this); cerr != nil {
			return value.Undefined, cerr
		}
	}
	return value.Undefined, nil
}

// mapCopyEligible reports whether new Map(src) may copy src's entries out of its table, as V8's Map
// constructor does for a JSMap source: src is a genuine Map with no own @@iterator, whose prototypes
// up to the running realm's %Map.prototype% (a subclass's) have none either and are ordinary, and the
// Map protocol is the intrinsic one (%Map.prototype%[@@iterator] and %MapIteratorPrototype%.next,
// which the Map for-of latch watches). Iterating such a source and calling the intrinsic set on each
// entry is then the copy, with no code to run in between. Non-invoking.
//
// The walk past src is the chain cache's when it holds where @@iterator is first found from src's
// prototype (chainHolder): a level it records answers @@iterator from its entries alone, as the
// ordinary levels here do. A walk that finds %Map.prototype%'s records it.
func (vm *VM) mapCopyEligible(src value.Value) bool {
	mapProto := vm.forOfMethodRefs[value.ForOfMapProtoID]
	if mapProto == 0 || vm.forOfMapProtoPatched || vm.mapTableOf(src) == 0 {
		return false
	}
	if _, _, _, own := vm.ownEntry(src.Ref(), vm.symIterator); own {
		return false
	}
	start := vm.readU32(src.Ref(), value.ObjProtoOff)
	if start == mapProto {
		return true
	}
	if holder, ok := vm.chainHolder(start, vm.symIterator); ok {
		return holder == mapProto
	}
	for o := start; o != mapProto; o = vm.readU32(o, value.ObjProtoOff) {
		if o == 0 || vm.objInternal(o) != 0 {
			return false
		}
		if _, _, _, own := vm.ownEntry(o, vm.symIterator); own {
			return false
		}
	}
	if cell, off, _, own := vm.ownEntry(mapProto, vm.symIterator); own {
		vm.chainFill(start, mapProto, vm.symIterator, cell, off)
	}
	return true
}

// mapCopyEntries sets each of src's live entries, in order, on the Map dstRef (collectionFill's copy).
// Into the empty table the constructor made, that is one table of room for them all, each key linked
// with no lookup, since a Map's keys are distinct.
func (vm *VM) mapCopyEntries(dstRef uint32, src value.Value) error {
	table := vm.mapTableOf(src)
	size := vm.readU32(table, value.HTSizeOff)
	if size == 0 {
		return nil
	}
	dst := vm.objInternal(dstRef)
	if vm.readU32(dst, value.HTUsedOff) != 0 {
		g := vm.geometry(table)
		for i := range vm.readU32(g.Ref, value.HTUsedOff) {
			k := vm.htKey(g.Ref, g.DataBase, g.Stride, i)
			if k.IsMissing() {
				continue
			}
			if err := vm.htInsert(dstRef, k, vm.htValue(g.Ref, g.DataBase, g.Stride, i)); err != nil {
				return err
			}
		}
		return nil
	}
	if room := max(htInitCap, uint32(1)<<bits.Len32(size-1)); room > vm.geometry(dst).DataCap {
		grown, err := vm.newHashTable(value.TagMapTable, room, room, mapStride)
		if err != nil {
			return err
		}
		vm.setObjInternal(dstRef, grown)
		dst = grown
	}
	g, s := vm.geometry(dst), vm.geometry(table)
	n := uint32(0)
	for i := range vm.readU32(table, value.HTUsedOff) {
		k := vm.htKey(s.Ref, s.DataBase, s.Stride, i)
		if k.IsMissing() {
			continue
		}
		vm.htSetKey(g.Ref, g.DataBase, g.Stride, n, k)
		vm.htSetValue(g.Ref, g.DataBase, g.Stride, n, vm.htValue(s.Ref, s.DataBase, s.Stride, i))
		vm.heap.HtLink(g, n, vm.hashValue(k))
		n++
	}
	vm.writeU32(g.Ref, value.HTUsedOff, n)
	vm.writeU32(g.Ref, value.HTSizeOff, n)
	return nil
}

// collectionFillArray is collectionFill over a genuine array whose iteration is the intrinsic one
// (forOfArrayFastEligible) into the collection dstRef, whose adder is the intrinsic set or add: each
// step reads what %ArrayIteratorPrototype%.next would (the element, or past the dense store the length
// and the element through [[Get]]), with no iterator object, and inserts it as the adder would. The
// intrinsic iterator has no return, so an abrupt step has nothing to close.
func (vm *VM) collectionFillArray(dstRef uint32, src value.Value, isMap bool) error {
	for i := uint32(0); ; i++ {
		if err := vm.poll(); err != nil {
			return err
		}
		v, done, err := vm.arrayValueAt(src, i)
		if err != nil || done {
			return err
		}
		k, mv := v, value.Undefined
		if isMap {
			if !v.IsObjectLike() {
				return vm.throwType("Iterator value is not an entry object")
			}
			if k, err = vm.entryPart(v, 0); err != nil {
				return err
			}
			if mv, err = vm.entryPart(v, 1); err != nil {
				return err
			}
		}
		if err := vm.htInsert(dstRef, normalizeKey(k), mv); err != nil {
			return err
		}
	}
}

// arrayValueAt is the value a values-kind array iterator's next yields at idx, done once idx reaches
// ToLength(Get(arr, "length")): a present dense element directly, anything else through [[Get]].
func (vm *VM) arrayValueAt(arr value.Value, idx uint32) (value.Value, bool, error) {
	if elems := vm.arrayElements(arr.Ref()); elems != 0 && idx < vm.readU32(elems, value.ElemLengthOff) && idx < vm.readU32(elems, value.ElemCapOff) {
		if s := vm.rawSlot(elems, idx); !s.IsMissing() && !s.IsElemDesc() {
			return s, false, nil
		}
	}
	length, err := vm.lengthOfArrayLike(arr)
	if err != nil || int64(idx) >= length {
		return value.Undefined, true, err
	}
	v, err := vm.getMember(arr.Ref(), strconv.FormatUint(uint64(idx), 10))
	return v, false, err
}

// entryPart is Get(entry, i) for i 0 or 1, the key or value of a Map constructor entry: a genuine
// array's present dense element directly.
func (vm *VM) entryPart(entry value.Value, i uint32) (value.Value, error) {
	if cell, _ := vm.arrayInternal(entry.Ref()); cell != 0 {
		if elems := vm.arrayElements(entry.Ref()); elems != 0 && i < vm.readU32(elems, value.ElemLengthOff) && i < vm.readU32(elems, value.ElemCapOff) {
			if s := vm.rawSlot(elems, i); !s.IsMissing() && !s.IsElemDesc() {
				return s, nil
			}
		}
	}
	return vm.getMember(entry.Ref(), strconv.FormatUint(uint64(i), 10))
}

// collectionFill consumes an iterable into a freshly constructed Map/Set via its own `set`/`add` method
// (so a subclass override is honored), closing the iterator on an abrupt completion. A nullish iterable
// leaves the collection empty.
func (vm *VM) collectionFill(this, iterable value.Value, isMap bool) error {
	if iterable == value.Undefined || iterable == value.Null {
		return nil
	}
	adderName := "add"
	if isMap {
		adderName = "set"
	}
	key, err := vm.internPropKey(adderName)
	if err != nil {
		return err
	}
	// this is the ordinary object the constructor just made, whose entries and prototypes answer.
	adder, err := vm.readMember(this, this.Ref(), key)
	if err != nil {
		return err
	}
	if !adder.IsFunction() {
		return vm.throwType("Map/Set adder is not callable")
	}
	if isMap && vm.hostTrait(adder) == hostTraitMapSet && vm.mapCopyEligible(iterable) {
		return vm.mapCopyEntries(this.Ref(), iterable)
	}
	if t := vm.hostTrait(adder); (t == hostTraitMapSet && isMap || t == hostTraitSetAdd && !isMap) && vm.forOfArrayFastEligible(iterable) {
		return vm.collectionFillArray(this.Ref(), iterable, isMap)
	}
	iter, next, err := vm.getIteratorRecord(iterable)
	if err != nil {
		return err
	}
	for {
		if err := vm.poll(); err != nil {
			return err
		}
		v, done, serr := vm.iterBindStep(iter, next, false)
		if serr != nil {
			return serr
		}
		if done {
			return nil
		}
		var cerr error
		if isMap {
			if !v.IsObjectLike() {
				cerr = vm.throwType("Iterator value is not an entry object")
			} else {
				k, kerr := vm.getMember(v.Ref(), "0")
				if kerr != nil {
					cerr = kerr
				} else if mv, verr := vm.getMember(v.Ref(), "1"); verr != nil {
					cerr = verr
				} else {
					_, cerr = vm.call2(adder, this, k, mv)
				}
			}
		} else {
			_, cerr = vm.call1(adder, this, v)
		}
		if cerr != nil {
			_ = vm.iterClose(iter) // close on abrupt completion; the original error wins
			return cerr
		}
	}
}

// ── iterators ─────────────────────────────────────────────────────────────────

// collectionIterator builds a Map/Set iterator over the receiver: an ordinary object (proto =
// %MapIteratorPrototype%/%SetIteratorPrototype%) holding the target collection, a zero data cursor, and
// the iteration kind in private slots. It references the target OBJECT (not its table), and mapIters
// lists it under the target, so a grow -- which repoints the table and packs it -- moves its cursor.
func (vm *VM) collectionIterator(this value.Value, tag uint8, method string, kind uint32) (value.Value, error) {
	if _, _, err := vm.tableOf(this, tag, method); err != nil {
		return value.Undefined, err
	}
	proto := vm.mapIterProto
	if tag == value.TagSetTable {
		proto = vm.setIterProto
	}
	keys := vm.collIterKeysOf(tag != value.TagSetTable)
	if keys == nil {
		return value.Undefined, mem.ErrOutOfMemory
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if proto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, proto)
	}
	for _, s := range [...]struct {
		key uint32
		v   value.Value
	}{
		{keys.target, this},
		{keys.index, value.Number(0)},
		{keys.kind, value.Number(float64(kind))},
	} {
		if aerr := vm.addPrivate(obj.Ref(), s.key, s.v); aerr != nil {
			return value.Undefined, aerr
		}
	}
	if vm.mapIters == nil {
		vm.mapIters = map[uint32][]uint32{}
	}
	vm.mapIters[this.Ref()] = append(vm.mapIters[this.Ref()], obj.Ref())
	return obj, nil
}

// mapIteratorNext is %MapIteratorPrototype%.next (24.1.5.1) and setIteratorNext is
// %SetIteratorPrototype%.next (24.2.6.1). Each is bound to ONE slot triple, which IS its
// RequireInternalSlot brand check: a Set Iterator reaching mapIteratorNext carries [[SetData]] and
// friends, never [[Map]], so the lookup misses and it throws — the spec's outcome.
func mapIteratorNext(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.collectionIteratorNext(this, true, "Map Iterator")
}

func setIteratorNext(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.collectionIteratorNext(this, false, "Set Iterator")
}

// collectionIteratorNext yields the next live entry (skipping tombstones) shaped by the iteration
// kind, advancing the stored cursor. isMap is fixed by the CALLER's brand (not re-derived from the
// target's cell tag): the iterator's own internal slots already decide which collection shape it
// iterates, and the target of a [[Map]] slot is always a Map.
func (vm *VM) collectionIteratorNext(this value.Value, isMap bool, brand string) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType(brand + ".prototype.next called on a non-object")
	}
	keys := vm.collIterKeysOf(isMap)
	if keys == nil {
		return value.Undefined, mem.ErrOutOfMemory
	}
	tBox, ok1 := vm.privateEntryAt(this.Ref(), keys.target, &keys.at[0])
	iBox, ok2 := vm.privateEntryAt(this.Ref(), keys.index, &keys.at[1])
	kBox, ok3 := vm.privateEntryAt(this.Ref(), keys.kind, &keys.at[2])
	if !ok1 || !ok2 || !ok3 { // `this` lacks THIS brand's internal slots → TypeError
		return value.Undefined, vm.throwType("next called on an object without " + brand + " internal slots")
	}
	target := vm.readBox(tBox)
	kind := uint32(vm.readBox(kBox).Number())
	if !target.IsObjectLike() {
		return vm.iterResult(value.Undefined, true)
	}
	table := vm.objInternal(target.Ref())
	if table == 0 {
		return vm.iterResult(value.Undefined, true)
	}
	g := vm.geometry(table)
	used := vm.readU32(g.Ref, value.HTUsedOff)
	for idx := uint32(vm.readBox(iBox).Number()); idx < used; idx++ {
		k := vm.htKey(g.Ref, g.DataBase, g.Stride, idx)
		if k.IsMissing() {
			continue
		}
		vm.writeBox(iBox, value.Number(float64(idx+1)))
		switch kind {
		case iterKeys:
			return vm.iterResult(k, false)
		case iterValues:
			if isMap {
				return vm.iterResult(vm.htValue(g.Ref, g.DataBase, g.Stride, idx), false)
			}
			return vm.iterResult(k, false)
		default: // iterEntries -> [key, value]  (for a Set, [value, value])
			v := k
			if isMap {
				v = vm.htValue(g.Ref, g.DataBase, g.Stride, idx)
			}
			return vm.iterPair(k, v)
		}
	}
	vm.writeBox(iBox, value.Number(float64(used)))
	vm.writeBox(tBox, value.Undefined) // release the collection: a completed iterator stays done (later adds unseen)
	return vm.iterResult(value.Undefined, true)
}

// iterPair returns an iterator result whose value is the two-element array [a, b].
func (vm *VM) iterPair(a, b value.Value) (value.Value, error) {
	arr, err := vm.newArray(2)
	if err != nil {
		return value.Undefined, err
	}
	if elems := vm.arrayElements(arr.Ref()); elems != 0 {
		vm.setElemAt(elems, 0, a)
		vm.setElemAt(elems, 1, b)
	}
	return vm.iterResult(arr, false)
}

// ── helpers ───────────────────────────────────────────────────────────────────

func boolVal(b bool) value.Value {
	if b {
		return value.True
	}
	return value.False
}

// normalizeKey collapses -0 to +0 so a key stored as -0 reads back as +0 (per Map/Set SameValueZero;
// the spec stores +0). Hashing already treats them equal, but the stored bits must be +0 too so an
// iterator yields +0.
func normalizeKey(k value.Value) value.Value {
	if k.IsNumber() && k.Number() == 0 {
		return value.Number(0)
	}
	return k
}

// ── install ─────────────────────────────────────────────────────────────────────

// installMapSet sets up Map and Set (constructors, prototypes, the size getter, @@iterator, and
// @@toStringTag) and their iterator prototypes. Called from InstallBuiltins after installSymbol (which
// interns @@iterator and @@toStringTag).
func (vm *VM) installMapSet() error {
	// Map.prototype
	mapProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.mapProto = mapProto.Ref()
	if err := vm.defineMethods(mapProto, map[string]HostFunc{
		"get": mapPrototypeGetFn, "set": mapPrototypeSetFn, "has": mapPrototypeHasFn, "delete": mapPrototypeDeleteFn,
		"clear": mapPrototypeClearFn, "forEach": hostMapForEach, "keys": hostMapKeys, "values": hostMapValues,
		"getOrInsert": mapPrototypeGetOrInsertFn, "getOrInsertComputed": hostMapGetOrInsertComputed,
	}); err != nil {
		return err
	}
	entriesFn, err := vm.defineMethodReturningFn(mapProto, "entries", hostMapEntries)
	if err != nil {
		return err
	}
	if err := vm.installCollectionShared(mapProto, entriesFn, hostMapSize, "Map"); err != nil {
		return err
	}
	if err := vm.setMethodLengths(mapProto.Ref(), map[string]int{
		"get": 1, "set": 2, "has": 1, "delete": 1, "clear": 0, "forEach": 1, "keys": 0, "values": 0, "entries": 0,
		"getOrInsert": 2, "getOrInsertComputed": 2,
	}); err != nil {
		return err
	}
	mapCtor, err := vm.installCtor("Map", mapProto, hostMapCtor, nil)
	if err != nil {
		return err
	}
	if err := vm.setFuncLength(mapCtor.Ref(), 0); err != nil {
		return err
	}
	if err := vm.installSpecies(mapCtor, mapGetSpeciesFn); err != nil { // Map[@@species] returns the receiver
		return err
	}
	if err := vm.defineMethods(mapCtor, map[string]HostFunc{"groupBy": hostMapGroupBy}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(mapCtor.Ref(), map[string]int{"groupBy": 2}); err != nil {
		return err
	}

	// Set.prototype
	setProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.setProto = setProto.Ref()
	if err := vm.defineMethods(setProto, map[string]HostFunc{
		"add": setPrototypeAddFn, "has": setPrototypeHasFn, "delete": setPrototypeDeleteFn, "clear": setPrototypeClearFn,
		"forEach": hostSetForEach, "entries": hostSetEntries,
		// ES2024 Set composition methods.
		"union": hostSetUnion, "intersection": hostSetIntersection, "difference": hostSetDifference,
		"symmetricDifference": hostSetSymmetricDifference, "isSubsetOf": hostSetIsSubsetOf,
		"isSupersetOf": hostSetIsSupersetOf, "isDisjointFrom": hostSetIsDisjointFrom,
	}); err != nil {
		return err
	}
	valuesFn, err := vm.defineMethodReturningFn(setProto, "values", hostSetValues)
	if err != nil {
		return err
	}
	if vk, kerr := vm.internPropKey("keys"); kerr != nil { // Set.prototype.keys === Set.prototype.values
		return kerr
	} else if err := vm.defineOwnProp(setProto.Ref(), vk, valuesFn, value.PropWritable|value.PropConfigurable); err != nil {
		return err
	}
	if err := vm.installCollectionShared(setProto, valuesFn, hostSetSize, "Set"); err != nil {
		return err
	}
	if err := vm.setMethodLengths(setProto.Ref(), map[string]int{
		"add": 1, "has": 1, "delete": 1, "clear": 0, "forEach": 1, "values": 0, "entries": 0, "keys": 0,
		"union": 1, "intersection": 1, "difference": 1, "symmetricDifference": 1,
		"isSubsetOf": 1, "isSupersetOf": 1, "isDisjointFrom": 1,
	}); err != nil {
		return err
	}
	setCtor, err := vm.installCtor("Set", setProto, hostSetCtor, nil)
	if err != nil {
		return err
	}
	if err := vm.setFuncLength(setCtor.Ref(), 0); err != nil {
		return err
	}
	if err := vm.installSpecies(setCtor, setGetSpeciesFn); err != nil { // Set[@@species] returns the receiver
		return err
	}

	// Iterator prototypes (next + @@toStringTag; @@iterator comes from %Iterator.prototype%).
	vm.mapIterProto, err = vm.newCollectionIterProto("Map Iterator", mapIteratorPrototypeNextFn)
	if err != nil {
		return err
	}
	vm.setIterProto, err = vm.newCollectionIterProto("Set Iterator", setIteratorPrototypeNextFn)
	if err != nil {
		return err
	}
	if vm.mapIterNextHost == 0 {
		vm.mapIterNextHost, vm.setIterNextHost = vm.ownHostIdx(vm.mapIterProto, "next"), vm.ownHostIdx(vm.setIterProto, "next")
		vm.mapEntriesHost, vm.setValuesHost = vm.ownHostIdx(vm.mapProto, "entries"), vm.ownHostIdx(vm.setProto, "values")
	}
	return nil
}

// builtinCollectionIterator is Call(fn, src) for fn the running realm's %Map.prototype.entries% or
// %Set.prototype.values% (the two collections' @@iterator), made without the call: the iterator, or the
// builtin's TypeError for a src without the brand. ok=false for any other fn.
func (vm *VM) builtinCollectionIterator(fn, src value.Value) (it value.Value, ok bool, err error) {
	cell := vm.objInternal(fn.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return value.Undefined, false, nil
	}
	host := vm.readU32(cell, value.FuncTargetOff)
	if host == 0 || (host != vm.mapEntriesHost && host != vm.setValuesHost) {
		return value.Undefined, false, nil
	}
	if vm.realmsByGlobal != nil && !vm.sameRealmHost(fn) {
		return value.Undefined, false, nil
	}
	vm.hostCallDepth++ // the builtin's own hold on collection: the new iterator is a Go local
	if host == vm.mapEntriesHost {
		it, err = vm.collectionIterator(src, value.TagMapTable, "Map.prototype.entries", iterEntries)
	} else {
		it, err = vm.collectionIterator(src, value.TagSetTable, "Set.prototype.values", iterValues)
	}
	vm.hostCallDepth--
	return it, true, err
}

// ownHostIdx is the host function index of protoRef's own built-in method name, 0 if it has none.
func (vm *VM) ownHostIdx(protoRef uint32, name string) uint32 {
	k, err := vm.internPropKey(name)
	if err != nil {
		return 0
	}
	fn, _, found := vm.getOwnProp(protoRef, k)
	if !found || !fn.IsFunction() {
		return 0
	}
	cell := vm.objInternal(fn.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return 0
	}
	return vm.readU32(cell, value.FuncTargetOff)
}

// defineMethodReturningFn installs a non-enumerable method and returns the function value, so the
// caller can also bind it to @@iterator (Map.prototype[@@iterator] === Map.prototype.entries).
func (vm *VM) defineMethodReturningFn(proto value.Value, name string, fn HostFunc) (value.Value, error) {
	f, err := vm.DefineHostFunc(fn)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.setFuncName(f.Ref(), name); err != nil {
		return value.Undefined, err
	}
	vm.markNonConstructor(f)
	k, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, err
	}
	return f, vm.defineOwnProp(proto.Ref(), k, f, value.PropWritable|value.PropConfigurable)
}

// installCollectionShared adds the size getter, @@iterator (= the given default iterator function), and
// the @@toStringTag to a Map/Set prototype.
func (vm *VM) installCollectionShared(proto, iterFn value.Value, sizeGetter HostFunc, tag string) error {
	sizeKey, err := vm.internPropKey("size")
	if err != nil {
		return err
	}
	getter, err := vm.DefineHostFunc(sizeGetter)
	if err != nil {
		return err
	}
	if err := vm.setFuncName(getter.Ref(), "get size"); err != nil { // accessor getters: "get " + key
		return err
	}
	if err := vm.setFuncLength(getter.Ref(), 0); err != nil {
		return err
	}
	vm.markNonConstructor(getter)
	if err := vm.defineAccessor(proto.Ref(), sizeKey, getter, value.Undefined, value.PropConfigurable); err != nil {
		return err
	}
	if vm.symIterator != 0 {
		if err := vm.defineOwnProp(proto.Ref(), vm.symIterator, iterFn, value.PropWritable|value.PropConfigurable); err != nil {
			return err
		}
	}
	return vm.setToStringTag(proto.Ref(), tag)
}

// newCollectionIterProto builds a %MapIteratorPrototype%/%SetIteratorPrototype%.
//
// Exactly TWO own properties: `next` and @@toStringTag (24.1.5 / 24.2.6). @@iterator is INHERITED from
// %Iterator.prototype%, onto which installIteratorHelpers reparents both prototypes; an own
// hostReturnThis would shadow it, show up in Reflect.ownKeys, and bypass a patched
// Iterator.prototype[Symbol.iterator] in `for (v of set.values())`.
func (vm *VM) newCollectionIterProto(tag string, next HostFunc) (uint32, error) {
	proto, err := vm.newObject()
	if err != nil {
		return 0, err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{"next": next}); err != nil {
		return 0, err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"next": 0}); err != nil {
		return 0, err
	}
	return proto.Ref(), vm.setToStringTag(proto.Ref(), tag)
}

// setMethodLengths sets the .length of each named own method of protoRef (built-in functions carry
// their formal-parameter count). Methods are installed first by defineMethods; this stamps the lengths.
func (vm *VM) setMethodLengths(protoRef uint32, lengths map[string]int) error {
	for name, n := range lengths {
		k, err := vm.internPropKey(name)
		if err != nil {
			return err
		}
		if v, _, found := vm.getOwnProp(protoRef, k); found && v.IsFunction() {
			if err := vm.setFuncLength(v.Ref(), float64(n)); err != nil {
				return err
			}
		}
	}
	return nil
}

// setToStringTag installs a non-enumerable, configurable, non-writable @@toStringTag = tag.
func (vm *VM) setToStringTag(objRef uint32, tag string) error {
	if vm.symToStringTag == 0 {
		return nil
	}
	s, err := vm.AllocString(tag)
	if err != nil {
		return err
	}
	return vm.appendProp(objRef, vm.symToStringTag, s, value.PropConfigurable)
}
