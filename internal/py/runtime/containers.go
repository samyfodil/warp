package runtime

import (
	"encoding/binary"
	"math"
	"math/big"
	"math/bits"
	"strings"
	"unsafe"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Container layouts are docs/56 §7.1.

func (r *Runtime) slot(ref mem.Ref, off int) Value {
	return Value{Kind: r.m.ReadU64(ref, off), Payload: r.m.ReadU64(ref, off+8)}
}

func (r *Runtime) setSlot(ref mem.Ref, off int, v Value) {
	r.barrier(ref, v)
	r.recount(r.slot(ref, off), v)
	r.m.WriteU64(ref, off, v.Kind)
	r.m.WriteU64(ref, off+8, v.Payload)
}

// setSlotWeak is setSlot for a slot that holds its value weakly: not counted. With generations, a
// weak value needs no barrier, as what does not keep it alive need not see it.
func (r *Runtime) setSlotWeak(ref mem.Ref, off int, v Value) {
	if !r.m.Generational() {
		r.m.Barrier(ref)
	}
	r.m.WriteU64(ref, off, v.Kind)
	r.m.WriteU64(ref, off+8, v.Payload)
}

// A tuple is an elements cell; a list an object cell (no direct properties) whose internal cell is
// its elements, regrown in place of the old one. Both are 16-byte holey cells with holes past length.

func (r *Runtime) elemAt(e mem.Ref, i int) Value { return r.slot(e, value.ElemSlotsOff+mem.SlotSize*i) }
func (r *Runtime) setElem(e mem.Ref, i int, v Value) {
	r.setSlot(e, value.ElemSlotsOff+mem.SlotSize*i, v)
}

func (r *Runtime) setElemWeak(e mem.Ref, i int, v Value) {
	r.setSlotWeak(e, value.ElemSlotsOff+mem.SlotSize*i, v)
}

// setElemFresh stores v in item i of e over a value the slot no longer counts (one moved elsewhere or
// let go of), and counts v.
func (r *Runtime) setElemFresh(e mem.Ref, i int, v Value) {
	off := value.ElemSlotsOff + mem.SlotSize*i
	r.barrier(e, v)
	r.m.WriteU64(e, off, v.Kind)
	r.m.WriteU64(e, off+8, v.Payload)
	r.incRef(v)
}

// elemSlots is the slot region of an elements cell, for moving items in bulk.
func (r *Runtime) elemSlots(e mem.Ref) []byte { return r.m.Body(e)[value.ElemSlotsOff:] }

// emptyTuple is the one tuple of no items, immortal and pinned as CPython's is.
func (r *Runtime) emptyTuple() (Value, error) {
	if r.emptyTup.Payload == 0 {
		e, err := r.heap.NewElements(0, 0, value.ElemFmtHoley)
		if err != nil {
			return Value{}, err
		}
		r.m.Pin(mem.Ref(e))
		r.emptyTup = Value{Kind: model.KTuple, Payload: uint64(e)}
		r.forever(r.emptyTup)
	}
	return r.emptyTup, nil
}

func (r *Runtime) newTuple(vals []Value) (Value, error) {
	if len(vals) == 0 {
		return r.emptyTuple()
	}
	e, err := r.heap.NewElements(uint32(len(vals)), uint32(len(vals)), value.ElemFmtHoley)
	if err != nil {
		return Value{}, err
	}
	for i, v := range vals {
		r.setElem(mem.Ref(e), i, v)
	}
	return r.held(Value{Kind: model.KTuple, Payload: uint64(e)}), nil
}

// buildSeq is a new list (or tuple) of the n values in frame's registers from first on.
func (r *Runtime) buildSeq(list bool, frame mem.Ref, first, n int) (Value, error) {
	if !list {
		if n == 0 {
			return r.emptyTuple()
		}
		e, err := r.heap.NewElements(uint32(n), uint32(n), value.ElemFmtHoley)
		if err != nil {
			return Value{}, err
		}
		for i := range n {
			r.setElem(mem.Ref(e), i, r.get(frame, first+i))
		}
		return r.held(Value{Kind: model.KTuple, Payload: uint64(e)}), nil
	}
	obj, err := r.heap.NewObject(value.ObjEntriesOff, 0)
	if err != nil {
		return Value{}, err
	}
	l := r.held(Value{Kind: model.KList, Payload: uint64(obj)})
	e, err := r.heap.NewStorage(uint32(max(n, 4)), uint32(n), value.ElemFmtHoley)
	if err != nil {
		return Value{}, err
	}
	for i := range n {
		r.setElem(mem.Ref(e), i, r.get(frame, first+i))
	}
	r.heap.SetInternal(obj, e)
	return l, nil
}

func (r *Runtime) tupleLen(ref mem.Ref) int         { return int(r.m.ReadU32(ref, value.ElemLengthOff)) }
func (r *Runtime) tupleAt(ref mem.Ref, i int) Value { return r.elemAt(ref, i) }
func (r *Runtime) listItems(ref mem.Ref) mem.Ref    { return mem.Ref(r.heap.ObjInternal(uint32(ref))) }
func (r *Runtime) listLen(ref mem.Ref) int {
	return int(r.m.ReadU32(r.listItems(ref), value.ElemLengthOff))
}
func (r *Runtime) listAt(ref mem.Ref, i int) Value     { return r.elemAt(r.listItems(ref), i) }
func (r *Runtime) listSet(ref mem.Ref, i int, v Value) { r.setElem(r.listItems(ref), i, v) }

// setListLen sets a list's length within its capacity, holing the slots it gives up.
func (r *Runtime) setListLen(ref mem.Ref, n int) {
	e := r.listItems(ref)
	// CPython lets go of the items from the last (_list_clear, list_ass_slice), and finalizers see
	// that order.
	for i := r.listLen(ref) - 1; i >= n; i-- {
		r.setElem(e, i, value.Hole)
	}
	r.m.WriteU32(e, value.ElemLengthOff, uint32(n))
}

func (r *Runtime) newList(vals []Value) (Value, error) {
	obj, err := r.heap.NewObject(value.ObjEntriesOff, 0)
	if err != nil {
		return Value{}, err
	}
	l := r.held(Value{Kind: model.KList, Payload: uint64(obj)})
	e, err := r.heap.NewStorage(uint32(max(len(vals), 4)), uint32(len(vals)), value.ElemFmtHoley)
	if err != nil {
		return Value{}, err
	}
	for i, v := range vals {
		r.setElem(mem.Ref(e), i, v)
	}
	r.heap.SetInternal(obj, e)
	return l, nil
}

// listReserve makes room for n more items, doubling the elements cell when it is full.
func (r *Runtime) listReserve(ref mem.Ref, n int) error {
	l, items := r.listLen(ref), r.listItems(ref)
	if c := int(r.m.ReadU32(items, value.ElemCapOff)); l+n > c {
		nc := max(2*c, l+n)
		grown, err := r.heap.NewStorage(uint32(nc), uint32(l), value.ElemFmtHoley)
		if err != nil {
			return err
		}
		copy(r.elemSlots(mem.Ref(grown)), r.elemSlots(items)[:mem.SlotSize*l])
		r.heap.SetInternal(uint32(ref), grown)
		r.leftBehind(items)
	}
	return nil
}

func (r *Runtime) listAppend(ref mem.Ref, v Value) error {
	if err := r.listReserve(ref, 1); err != nil {
		return err
	}
	e, l := r.listItems(ref), r.listLen(ref)
	r.setElem(e, l, v)
	r.m.WriteU32(e, value.ElemLengthOff, uint32(l+1))
	return nil
}

// items returns a sequence's elements: a tuple's or list's slots, or what iterating it yields.
func (r *Runtime) items(v Value) ([]Value, error) {
	switch v.Kind {
	case model.KTuple:
		ref := mem.Ref(v.Payload)
		out := make([]Value, r.tupleLen(ref))
		for i := range out {
			out[i] = r.tupleAt(ref, i)
		}
		r.hold(out...)
		return out, nil
	case model.KList:
		ref := mem.Ref(v.Payload)
		out := make([]Value, r.listLen(ref))
		for i := range out {
			out[i] = r.listAt(ref, i)
		}
		r.hold(out...)
		return out, nil
	}
	it, err := r.getIter(v)
	if err != nil {
		return nil, err
	}
	var out []Value
	for {
		x, ok, err := r.next(it)
		if err != nil {
			return nil, err
		}
		if !ok {
			return out, nil
		}
		r.hold(x)
		out = append(out, x)
	}
}

// A dict is a Map's shape: an object cell (no direct properties) whose internal cell is an ordered
// hash table (value.HT*) of stride HTHashedMapStride, each entry its key, value and stored hash. A
// deleted entry's key is a hole until a regrowth compacts it away.
//
// A mapping's storage is found through its internal cell (docs/56 §7.44 step 6): a table, or an
// object whose entries hold it (an instance's attributes, which a materialized __dict__ reaches
// through its internal cell), or, with no internal cell, the mapping's own entries. Entry storage
// holds str keys only; a dict with entry storage moves to a table when it is given any other key.

// dictEntryFlags are the flags of a str key's entry in entry storage.
const dictEntryFlags = value.PropWritable | value.PropEnumerable | value.PropConfigurable

func (r *Runtime) newDict() (Value, error) { return r.newDictKeys(dictMinLog, value.PyKeysEmpty) }

// newDictKeys is a new dict of a table of 1<<log buckets and meta m (newKeys).
func (r *Runtime) newDictKeys(log uint8, m uint32) (Value, error) {
	obj, err := r.heap.NewObject(value.ObjEntriesOff, 0)
	if err != nil {
		return Value{}, err
	}
	d := r.held(Value{Kind: model.KDict, Payload: uint64(obj)})
	t, err := r.newKeys(log, m)
	if err != nil {
		return Value{}, err
	}
	r.heap.SetInternal(obj, t)
	return d, nil
}

// dictEntries is a mapping's storage, which recKey, recVal and recHash read by entry index.
func (r *Runtime) dictEntries(ref mem.Ref) mem.Ref {
	for {
		in := mem.Ref(r.heap.ObjInternal(uint32(ref)))
		if in == 0 {
			return ref
		}
		if r.m.Cell(in).Tag != value.TagObject {
			return in
		}
		ref = in
	}
}

func (r *Runtime) isTable(st mem.Ref) bool { return r.m.Cell(st).Tag == value.TagMapTable }

func (r *Runtime) dictLen(ref mem.Ref) int {
	st := r.dictEntries(ref)
	if r.isTable(st) {
		return int(r.m.ReadU32(st, value.HTSizeOff))
	}
	n := 0
	r.heap.ForEachEntry(uint32(st), func(c uint32, off int, _ uint32) bool {
		if r.m.ReadU32(mem.Ref(c), off+value.PropFlagsOff)&value.PropPrivate == 0 {
			n++
		}
		return true
	})
	return n
}

// dictUsed bounds the entry indexes of a mapping's storage.
func (r *Runtime) dictUsed(ref mem.Ref) int {
	st := r.dictEntries(ref)
	if r.isTable(st) {
		return int(r.m.ReadU32(st, value.HTUsedOff))
	}
	return int(r.m.ReadU32(st, value.ObjCountOff))
}

func (r *Runtime) tableData(t mem.Ref) uint32 {
	return heap.HtDataBase(r.m.ReadU32(t, value.HTBucketCntOff))
}

// entryAt is entry i of an object's entries, ok false for a deleted or private one.
func (r *Runtime) entryAt(st mem.Ref, i int) (cell uint32, off int, ok bool) {
	cell, off = r.heap.EntryAt(uint32(st), uint32(i))
	return cell, off, r.m.ReadU32(mem.Ref(cell), off+value.PropFlagsOff)&(value.PropPrivate|value.PropDeleted) == 0
}

// recKey is entry i's key, the zero Value for a deleted entry.
func (r *Runtime) recKey(st mem.Ref, i int) Value {
	if !r.isTable(st) {
		cell, off, ok := r.entryAt(st, i)
		if !ok {
			return Value{}
		}
		return Value{Kind: value.KindString, Payload: uint64(r.m.ReadU32(mem.Ref(cell), off+value.PropNameOff))}
	}
	k := r.heap.HtKey(uint32(st), r.tableData(st), value.HTHashedMapStride, uint32(i))
	if k.IsMissing() {
		return Value{}
	}
	return k
}

func (r *Runtime) recVal(st mem.Ref, i int) Value {
	if !r.isTable(st) {
		cell, off := r.heap.EntryAt(uint32(st), uint32(i))
		return r.heap.EntryRaw(cell, off)
	}
	return r.heap.HtValue(uint32(st), r.tableData(st), value.HTHashedMapStride, uint32(i))
}

func (r *Runtime) recHash(st mem.Ref, i int) uint64 {
	if !r.isTable(st) {
		return r.strCellHash(mem.Ref(r.recKey(st, i).Payload))
	}
	return r.heap.HtHash(r.heap.HtGeometry(uint32(st)), uint32(i))
}

// dictFind returns the entry index of key in a table, or -1. The entries under key's hash are tried
// oldest first, the order CPython's probes meet them in, which a key's __eq__ can see: a chain runs
// newest first. An __eq__ that changes the dict restarts the search, as CPython's does.
func (r *Runtime) dictFind(ref mem.Ref, key Value, h uint64) (int, error) {
restart:
	g := r.heap.HtGeometry(uint32(r.dictEntries(ref)))
	var buf [8]uint32
	same := buf[:0]
	for i := r.heap.HtBucket(g.Ref, uint32(h)&(g.BucketCount-1)); i != value.HTEmpty; i = r.heap.HtChain(g.Ref, g.ChainsBase, i) {
		if r.heap.HtHash(g, i) == h {
			same = append(same, i)
		}
	}
	for j := len(same) - 1; j >= 0; j-- {
		i := same[j]
		k := r.heap.HtKey(g.Ref, g.DataBase, g.Stride, i)
		if k.IsMissing() {
			continue
		}
		if kp := k; kp.Kind == key.Kind {
			switch kp.Kind {
			case value.KindString:
				if kp.Payload == key.Payload || r.m.ViewString(mem.Ref(kp.Payload)) == r.m.ViewString(mem.Ref(key.Payload)) {
					return int(i), nil
				}
				continue
			case model.KInt, model.KNone:
				if kp.Payload == key.Payload {
					return int(i), nil
				}
				continue
			}
		}
		eq, err := r.equalKeeping(g.Ref, k, key)
		if err != nil {
			return 0, err
		}
		if uint32(r.dictEntries(ref)) != g.Ref || r.heap.HtKey(g.Ref, g.DataBase, g.Stride, i) != k {
			goto restart
		}
		if eq {
			return int(i), nil
		}
	}
	return -1, nil
}

// equalKeeping is equal of a key stored in cell c and key, c kept for the comparison (cells): a
// collection while its __eq__ runs must not free c and give the table that replaces it its ref,
// which would hide the replacement from the lookup that compares refs after.
func (r *Runtime) equalKeeping(c uint32, a, b Value) (bool, error) {
	n := len(r.cells)
	r.cells = append(r.cells, c)
	eq, err := r.equal(a, b)
	r.cells = r.cells[:n]
	return eq, err
}

// entryFind finds key among an object's entries, -1 when absent. A str is found by its interned
// name; any other key by hash and equality, as a str-equal key can be.
func (r *Runtime) entryFind(ref mem.Ref, key Value, h uint64) (int, error) {
restart:
	st := r.dictEntries(ref)
	if key.Kind == value.KindString {
		k := uint32(key.Payload)
		if k == 0 || r.m.Cell(mem.Ref(k)).Aux&value.StrInterned == 0 {
			var ok bool
			var err error
			if k, ok, err = r.heap.LookupPropKey(r.m.ViewString(mem.Ref(k))); err != nil || !ok {
				return -1, err
			}
		}
		for i := range int(r.m.ReadU32(st, value.ObjCountOff)) {
			if cell, off, ok := r.entryAt(st, i); ok && r.m.ReadU32(mem.Ref(cell), off+value.PropNameOff) == k {
				return i, nil
			}
		}
		return -1, nil
	}
	for i := range int(r.m.ReadU32(st, value.ObjCountOff)) {
		k := r.recKey(st, i)
		if k.Kind == 0 || r.recHash(st, i) != h {
			continue
		}
		eq, err := r.equalKeeping(uint32(st), k, key)
		if err != nil {
			return 0, err
		}
		if r.dictEntries(ref) != st || r.recKey(st, i) != k {
			goto restart
		}
		if eq {
			return i, nil
		}
	}
	return -1, nil
}

// dictLookup finds key in a mapping: its storage and the entry index there, -1 when absent.
func (r *Runtime) dictLookup(ref mem.Ref, key Value) (mem.Ref, int, uint64, error) {
	h, err := r.dictHash(key)
	if err != nil {
		return 0, 0, 0, err
	}
	st, i, err := r.dictLookupHashed(ref, key, h)
	return st, i, h, err
}

// dictHash is key's hash as a dict stores it.
func (r *Runtime) dictHash(key Value) (uint64, error) {
	switch key.Kind {
	case value.KindString:
		h := r.strCellHash(mem.Ref(key.Payload))
		if h == ^uint64(0) {
			h--
		}
		return h, nil
	case model.KInt:
		return intHash(int64(key.Payload)), nil
	}
	return r.hash(key)
}

// dictLookupHashed is dictLookup of a key whose hash h is known, as a dict's own entries carry it.
func (r *Runtime) dictLookupHashed(ref mem.Ref, key Value, h uint64) (mem.Ref, int, error) {
	var i int
	var err error
	if r.isTable(r.dictEntries(ref)) {
		i, err = r.dictFind(ref, key, h)
	} else {
		i, err = r.entryFind(ref, key, h)
	}
	return r.dictEntries(ref), i, err
}

func (r *Runtime) dictGet(ref mem.Ref, key Value) (Value, bool, error) {
	st, e, _, err := r.dictLookup(ref, key)
	if err != nil || e < 0 {
		return Value{}, false, err
	}
	return r.recVal(st, e), true, nil
}

func (r *Runtime) dictSet(ref mem.Ref, key, val Value) error {
	h, err := r.dictHash(key)
	if err != nil {
		return err
	}
	return r.dictSetHashed(ref, key, val, h)
}

// dictStore is insertdict past its lookup: key's entry e in storage st (-1 when absent), h its hash.
// The caller hashed the key, took the empty keys to dictInsertEmpty and prepared the dict
// (dictPrepare) before its lookup; a key added after a lookup that left no usable entry (an __eq__
// that cleared the dict leaves the empty keys) resizes the keys in their own kind
// (insertion_resize(mp, 1)), unicode for the empty keys, whatever the key.
func (r *Runtime) dictStore(ref mem.Ref, key, val Value, st mem.Ref, e int, h uint64) error {
	if r.isClassCell(ref) {
		r.classChanged(ref)
	}
	if !r.isTable(st) {
		if e >= 0 {
			cell, off := r.heap.EntryAt(uint32(st), uint32(e))
			r.heap.WriteCellValue(cell, off+value.PropValueOff, val)
			return nil
		}
		if key.Kind == value.KindString {
			k, err := r.heap.InternPropKeyRef(uint32(key.Payload))
			if err != nil {
				return err
			}
			return r.heap.AppendProp(uint32(st), k, val, dictEntryFlags)
		}
		if err := r.entriesToTable(ref); err != nil {
			return err
		}
		st = r.dictEntries(ref)
	}
	if e >= 0 {
		g := r.heap.HtGeometry(uint32(st))
		r.tableStore(g.Ref, int(g.DataBase+uint32(e)*g.Stride+16), val)
		return nil
	}
	r.dictGrew(ref)
	if r.keysUsable(st) <= 0 {
		if err := r.dictResize(ref, growthLog(int(r.m.ReadU32(st, value.HTSizeOff))), true); err != nil {
			return err
		}
		st = r.dictEntries(ref)
	}
	g := r.heap.HtGeometry(uint32(st))
	used := r.m.ReadU32(st, value.HTUsedOff)
	at := int(g.DataBase + used*g.Stride)
	r.tableStore(g.Ref, at, key)
	r.tableStore(g.Ref, at+16, val)
	r.heap.HtSetHash(g, used, h)
	r.heap.HtLink(g, used, uint32(h))
	r.m.WriteU32(st, value.HTUsedOff, used+1)
	r.m.WriteU32(st, value.HTSizeOff, r.m.ReadU32(st, value.HTSizeOff)+1)
	return nil
}

// tableStore puts v into the slot at off of hash table t, counting it as heap.WriteCellValue does.
func (r *Runtime) tableStore(t uint32, off int, v Value) {
	r.barrier(mem.Ref(t), v)
	p := r.slotPtr(mem.Ref(t) + mem.CellHeaderSize + mem.Ref(off))
	if old := *p; old != v && (mayCount(old.Kind) || mayCount(v.Kind)) {
		r.recount(old, v)
	}
	*p = v
}

// retable points the cell that owns ref's table at t, which took over its entries (heap.HtCompactTo, a
// clone): the old table is left behind.
func (r *Runtime) retable(ref mem.Ref, t uint32) {
	for {
		in := mem.Ref(r.heap.ObjInternal(uint32(ref)))
		if r.m.Cell(in).Tag != value.TagObject {
			r.heap.SetInternal(uint32(ref), t)
			r.leftBehind(in)
			return
		}
		ref = in
	}
}

// dictDelete removes key's entry, reporting whether it was there.
func (r *Runtime) dictDelete(ref mem.Ref, key Value) (bool, error) {
	if r.isClassCell(ref) {
		r.classChanged(ref)
	}
	st, e, _, err := r.dictLookup(ref, key)
	if err != nil || e < 0 {
		return false, err
	}
	r.dictRemove(st, e)
	return true, nil
}

// dictTake is dictDelete answering the entry's value, held as the removal would let it die.
func (r *Runtime) dictTake(ref mem.Ref, key Value) (Value, bool, error) {
	if r.isClassCell(ref) {
		r.classChanged(ref)
	}
	st, e, _, err := r.dictLookup(ref, key)
	if err != nil || e < 0 {
		return Value{}, false, err
	}
	v := r.held(r.recVal(st, e))
	r.dictRemove(st, e)
	return v, true, nil
}

// dictRemove removes entry e of storage st.
func (r *Runtime) dictRemove(st mem.Ref, e int) {
	if !r.isTable(st) {
		cell, off := r.heap.EntryAt(uint32(st), uint32(e))
		r.heap.RemoveEntry(uint32(st), cell, off, r.m.ReadU32(mem.Ref(cell), off+value.PropFlagsOff))
		return
	}
	g := r.heap.HtGeometry(uint32(st))
	at := int(g.DataBase + uint32(e)*g.Stride)
	r.tableStore(g.Ref, at, value.Missing(0))
	r.tableStore(g.Ref, at+16, value.Undefined)
	r.m.WriteU32(mem.Ref(g.Ref), value.HTSizeOff, r.m.ReadU32(mem.Ref(g.Ref), value.HTSizeOff)-1)
}

// dictRecords returns the live records' keys and values in insertion order.
func (r *Runtime) dictRecords(ref mem.Ref) (keys, vals []Value) {
	entries := r.dictEntries(ref)
	for e := 0; e < r.dictUsed(ref); e++ {
		if k := r.recKey(entries, e); k.Kind != 0 {
			keys = append(keys, k)
			vals = append(vals, r.recVal(entries, e))
		}
	}
	r.hold(keys...)
	r.hold(vals...)
	return keys, vals
}

// Hashing is CPython's for every type but str (docs/56 §7.2): equal numbers hash alike (the modular
// hash of sys.hash_info, modulus 2^61-1), and a set of ints, floats or tuples iterates in CPython's
// order. str and bytes hash as Python/pyhash.c hashes them (strHash). A hash is never -1 (all ones),
// which marks a set's dummy entries.

const (
	hashModulus = 1<<61 - 1
	hashBits    = 61
	hashNone    = 0xFCA86420
	hashInf     = 314159
	xxPrime1    = 11400714785074694791
	xxPrime2    = 14029467366897019727
	xxPrime5    = 2870177450012600261
)

// xxRounds is tuplehash's and slice_hash's xxHash round over the items' hashes.
func (r *Runtime) xxRounds(items []Value) (uint64, error) {
	acc := uint64(xxPrime5)
	for _, it := range items {
		lane, err := r.hash(it)
		if err != nil {
			return 0, err
		}
		acc += lane * xxPrime2
		acc = bits.RotateLeft64(acc, 31)
		acc *= xxPrime1
	}
	return acc, nil
}

func (r *Runtime) hash(v Value) (uint64, error) {
	h, err := r.hashOf(v)
	if h == ^uint64(0) {
		h--
	}
	return h, err
}

func (r *Runtime) hashOf(v Value) (uint64, error) {
	switch v.Kind {
	case model.KProxy:
		return r.hashOf(r.proxyTarget(v))
	case model.KWeakRef:
		return r.weakHash(v)
	case model.KRange:
		return r.rangeHash(v)
	case model.KMemView:
		return r.mvHash(v)
	case model.KNone:
		return hashNone, nil
	case model.KInt, model.KBool:
		return intHash(int64(v.Payload)), nil
	case value.KindBigInt:
		return bigHash(r.bigOf(v)), nil
	case model.KFloat:
		return floatHash(math.Float64frombits(v.Payload)), nil
	case value.KindString:
		return r.strCellHash(mem.Ref(v.Payload)), nil
	case model.KSlice:
		// slice_hash: tuplehash's rounds over start, stop and step, without the length.
		lo, hi, st := r.sliceParts(v)
		acc, err := r.xxRounds([]Value{lo, hi, st})
		if err != nil {
			return 0, err
		}
		if acc == ^uint64(0) {
			return 1546275796, nil
		}
		return acc, nil
	case model.KFrozenSet:
		return r.frozensetHash(mem.Ref(v.Payload)), nil
	case model.KBytes:
		return r.bytesHash(r.bytesOf(v)), nil
	case model.KComplex:
		return complexHash(r.cplxOf(v)), nil
	case model.KAlias, model.KUnion:
		return r.aliasHash(v)
	case model.KTuple:
		// tuplehash: xxHash's round per item, then the length.
		items := r.tupleItems(v)
		acc, err := r.xxRounds(items)
		if err != nil {
			return 0, err
		}
		acc += uint64(len(items)) ^ (xxPrime5 ^ 3527539)
		if acc == ^uint64(0) {
			return 1546275796, nil
		}
		return acc, nil
	case model.KObj, model.KExc:
		if b, ok := r.baseOf(v); ok {
			// The builtin's own hash, unless the class defines one; a mutable builtin has none.
			if fn, ok := r.special(v, "__hash__"); !ok || fn.Kind == model.KBuiltin {
				if mutableBase(r.typeOf(b)) {
					break
				}
				return r.hashOf(b)
			}
		}
		if fn, ok := r.special(v, "__hash__"); ok {
			if fn.Kind == model.KNone {
				break
			}
			h, err := r.callSpecial(fn, v)
			if err != nil {
				return 0, err
			}
			if !isIntLike(h) {
				return 0, raise("TypeError", "__hash__ method should return an integer")
			}
			// As CPython's: a result that fits a hash is the hash; only a larger one is hashed again.
			if h.Kind != value.KindBigInt {
				return uint64(int64(h.Payload)), nil
			}
			if b := r.bigOf(h); b.IsInt64() {
				return uint64(b.Int64()), nil
			}
			return r.hash(h)
		}
		return identityHash(v), nil
	case model.KMeth:
		// method_hash: the bound object's identity and the function's hash.
		fh, err := r.hashOf(r.methFunc(v))
		if err != nil {
			return 0, err
		}
		return identityHash(r.methSelf(v)) ^ fh, nil
	case value.KindFunction, model.KBuiltin, model.KType, model.KClass, model.KNotImplemented, model.KEllipsis, model.KLock, model.KRLock, model.KAsyncGen, model.KAGenAwait, model.KGen, model.KCoro,
		model.KModule, model.KDesc, model.KPartial, model.KCached, model.KCmpKey, model.KGetter, model.KIter, model.KSuper:
		return v.Kind<<32 ^ v.Payload, nil
	case model.KDictView:
		if r.viewMode(v) == viewValues {
			return v.Kind<<32 ^ v.Payload, nil
		}
	}
	return 0, raise("TypeError", "unhashable type: '%s'", r.typeName(v))
}

// initHashSecret is _Py_HashRandomization_Init: 24 random bytes, none for seed 0, or the bytes of
// lcg_urandom from the seed. SipHash keys on the first 16; expat salts its hashes with the last 8.
func (r *Runtime) initHashSecret() {
	var secret [24]byte
	switch s := r.opts.Config.HashSeed; {
	case s == nil:
		// A host with no entropy gets PYTHONHASHSEED=0's fixed hashing.
		if e, ok := r.hostOS().Proc.(hostos.Entropy); ok {
			e.ReadEntropy(secret[:])
		}
	case *s != 0:
		x := *s
		for i := range secret {
			x = x*214013 + 2531011
			secret[i] = byte(x >> 16)
		}
	}
	r.hashK0, r.hashK1 = binary.LittleEndian.Uint64(secret[0:]), binary.LittleEndian.Uint64(secret[8:])
	r.expatSalt = binary.LittleEndian.Uint64(secret[16:])
}

// bytesHash is _Py_HashBytes: SipHash-1-3 of b, 0 for none, never all ones.
func (r *Runtime) bytesHash(b string) uint64 {
	if len(b) == 0 {
		return 0
	}
	h := siphash13(r.hashK0, r.hashK1, b)
	if h == ^uint64(0) {
		h--
	}
	return h
}

// strHash is unicode_hash: bytesHash of the str's PEP 393 data, its code points in the narrowest of
// 1, 2 or 4 little-endian bytes that holds them all.
func (r *Runtime) strHash(s string) uint64 {
	width := 1
	for i := 0; i < len(s); {
		if s[i] < 0x80 {
			i++
			continue
		}
		c, n := decodeRune(s[i:])
		i += n
		switch {
		case c > 0xffff:
			width = 4
		case c > 0xff && width < 2:
			width = 2
		}
	}
	if width == 1 && plainASCII(s) {
		return r.bytesHash(s)
	}
	buf := r.hashBuf[:0]
	for i := 0; i < len(s); {
		c, n := decodeRune(s[i:])
		i += n
		switch width {
		case 1:
			buf = append(buf, byte(c))
		case 2:
			buf = binary.LittleEndian.AppendUint16(buf, uint16(c))
		default:
			buf = binary.LittleEndian.AppendUint32(buf, uint32(c))
		}
	}
	r.hashBuf = buf
	return r.bytesHash(unsafe.String(unsafe.SliceData(buf), len(buf)))
}

// strCellHash is strHash of the str cell ref, kept in the cell when it has a slot for it.
func (r *Runtime) strCellHash(ref mem.Ref) uint64 {
	if ref == 0 || r.m.Cell(ref).Aux&value.StrSlot == 0 {
		return r.strHash(r.m.ViewString(ref)) // strHash keeps nothing of it
	}
	if h := r.m.StringSlot(ref); h != 0 {
		return h
	}
	h := r.strHash(r.m.ViewString(ref))
	r.m.SetStringSlot(ref, h)
	return h
}

// nameHash is strHash of s, from its interned key's cell when s has one.
func (r *Runtime) nameHash(s string) uint64 {
	if k, ok := r.nameKey(s); ok {
		return r.strCellHash(mem.Ref(k))
	}
	return r.strHash(s)
}

func plainASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// siphash13 is pyhash.c's: SipHash with one compression and three finalization rounds.
func siphash13(k0, k1 uint64, s string) uint64 {
	v0, v1 := k0^0x736f6d6570736575, k1^0x646f72616e646f6d
	v2, v3 := k0^0x6c7967656e657261, k1^0x7465646279746573
	round := func() {
		v0 += v1
		v2 += v3
		v1 = bits.RotateLeft64(v1, 13) ^ v0
		v3 = bits.RotateLeft64(v3, 16) ^ v2
		v0 = bits.RotateLeft64(v0, 32)
		v2 += v1
		v0 += v3
		v1 = bits.RotateLeft64(v1, 17) ^ v2
		v3 = bits.RotateLeft64(v3, 21) ^ v0
		v2 = bits.RotateLeft64(v2, 32)
	}
	b := uint64(len(s)) << 56
	for ; len(s) >= 8; s = s[8:] {
		m := uint64(s[0]) | uint64(s[1])<<8 | uint64(s[2])<<16 | uint64(s[3])<<24 |
			uint64(s[4])<<32 | uint64(s[5])<<40 | uint64(s[6])<<48 | uint64(s[7])<<56
		v3 ^= m
		round()
		v0 ^= m
	}
	for i := len(s) - 1; i >= 0; i-- {
		b |= uint64(s[i]) << (8 * i)
	}
	v3 ^= b
	round()
	v0 ^= b
	v2 ^= 0xff
	round()
	round()
	round()
	return v0 ^ v1 ^ v2 ^ v3
}

// floatHash is _Py_HashDouble: an integral float hashes as the equal int. A NaN hashes as 0; CPython
// hashes its identity, which an unboxed float does not have.
func floatHash(f float64) uint64 {
	switch {
	case math.IsInf(f, 1):
		return hashInf
	case math.IsInf(f, -1):
		return ^uint64(hashInf) + 1
	case math.IsNaN(f):
		return 0
	}
	m, e := math.Frexp(f)
	sign := uint64(1)
	if m < 0 {
		sign, m = ^uint64(0), -m
	}
	x := uint64(0)
	for m != 0 {
		x = ((x << 28) & hashModulus) | x>>(hashBits-28)
		m *= 268435456.0
		e -= 28
		y := uint64(m)
		m -= float64(y)
		x += y
		if x >= hashModulus {
			x -= hashModulus
		}
	}
	if e >= 0 {
		e %= hashBits
	} else {
		e = hashBits - 1 - (-1-e)%hashBits
	}
	x = ((x << e) & hashModulus) | x>>(hashBits-e)
	x *= sign
	if x == ^uint64(0) {
		x--
	}
	return x
}

func intHash(x int64) uint64 {
	h := x % hashModulus
	if h == -1 {
		h = -2
	}
	return uint64(h)
}

func bigHash(b *big.Int) uint64 {
	m := new(big.Int).Rem(b, big.NewInt(hashModulus))
	return intHash(m.Int64())
}

// equal is Python's ==.
func (r *Runtime) equal(a, b Value) (bool, error) {
	if a == b && a.Kind != model.KFloat {
		return true, nil
	}
	if a.Kind == value.KindString && b.Kind == value.KindString {
		return r.m.ViewString(mem.Ref(a.Payload)) == r.m.ViewString(mem.Ref(b.Payload)), nil
	}
	if a.Kind == model.KProxy || b.Kind == model.KProxy {
		return r.equal(r.unproxy(a), r.unproxy(b))
	}
	if a.Kind == model.KGlobals || b.Kind == model.KGlobals {
		// The globals view compares as the dict it shows.
		for _, v := range []*Value{&a, &b} {
			if (*v).Kind == model.KGlobals {
				d, err := r.globalsDict()
				if err != nil {
					return false, err
				}
				r.hold(d)
				*v = d
			}
		}
		return r.equal(a, b)
	}
	// PyObject_RichCompare's guard: a container's items and an instance's __eq__ nest natively.
	if err := r.enterC(" in comparison"); err != nil {
		return false, err
	}
	defer r.leaveC()
	if a.Kind == value.KindBox && b.Kind == value.KindBox {
		return r.cellCompare(bytecode.OpPyEq, a, b)
	}
	if a.Kind == model.KWeakRef && b.Kind == model.KWeakRef {
		v, err := r.weakCompare(a, b, true)
		return v.Payload != 0, err
	}
	if isInstance(a) || isInstance(b) {
		v, ok, err := r.objCompare(bytecode.OpPyEq, a, b)
		if !ok || err != nil {
			return false, err
		}
		return r.truth(v)
	}
	if eq, ok, err := r.viewCompare(bytecode.OpPyEq, a, b); ok {
		return eq, err
	}
	if a.Kind == model.KRange && b.Kind == model.KRange {
		return r.rangeEqual(a, b), nil
	}
	if a.Kind == model.KMemView || b.Kind == model.KMemView {
		return r.mvEqual(a, b)
	}
	num := func(v Value) bool { return v.Kind == model.KFloat || isIntLike(v) }
	switch {
	case num(a) && num(b):
		return r.compare(bytecode.OpPyEq, a, b)
	case isBytesLike(a) && isBytesLike(b):
		return r.bytesOf(a) == r.bytesOf(b), nil
	case (a.Kind == model.KAlias || a.Kind == model.KUnion) && a.Kind == b.Kind:
		return r.aliasEqual(a, b)
	case a.Kind == model.KComplex || b.Kind == model.KComplex:
		x, okA, err := r.asCplx(a)
		if err != nil || !okA {
			return false, nil
		}
		y, okB, err := r.asCplx(b)
		return okB && err == nil && x == y, nil
	case isAnySet(a) && isAnySet(b):
		if r.setUsed(mem.Ref(a.Payload)) != r.setUsed(mem.Ref(b.Payload)) {
			return false, nil
		}
		return r.setIsSubset(a, b)
	case a.Kind != b.Kind:
		return false, nil
	case a.Kind == model.KList:
		if r.listLen(mem.Ref(a.Payload)) != r.listLen(mem.Ref(b.Payload)) {
			return false, nil
		}
		i, la, lb, err := r.listMismatch(a, b)
		return err == nil && (i >= la || i >= lb) && la == lb, err
	case a.Kind == model.KTuple:
		x, _ := r.items(a)
		y, _ := r.items(b)
		if len(x) != len(y) {
			return false, nil
		}
		for i := range x {
			if eq, err := r.equal(x[i], y[i]); err != nil || !eq {
				return false, err
			}
		}
		return true, nil
	case a.Kind == model.KSlice:
		x1, x2, x3 := r.sliceParts(a)
		y1, y2, y3 := r.sliceParts(b)
		for _, p := range [][2]Value{{x1, y1}, {x2, y2}, {x3, y3}} {
			if eq, err := r.equal(p[0], p[1]); err != nil || !eq {
				return false, err
			}
		}
		return true, nil
	case a.Kind == model.KDict:
		ka, va := r.dictRecords(mem.Ref(a.Payload))
		if len(ka) != r.dictLen(mem.Ref(b.Payload)) {
			return false, nil
		}
		for i, k := range ka {
			w, ok, err := r.dictGet(mem.Ref(b.Payload), k)
			if err != nil || !ok {
				return false, err
			}
			if eq, err := r.equal(va[i], w); err != nil || !eq {
				return false, err
			}
		}
		return true, nil
	case a.Kind == model.KMeth:
		// method_richcompare and meth_richcompare: the same function bound to the same object.
		if r.methSelf(a) != r.methSelf(b) {
			return false, nil
		}
		fa, fb := r.methFunc(a), r.methFunc(b)
		if fa.Kind == model.KBuiltin || fb.Kind == model.KBuiltin {
			return fa == fb, nil
		}
		return r.equal(fa, fb)
	}
	return false, nil
}

// listMismatch is list_richcompare's search for the first unequal pair of lists a and b, the
// items read as it goes since a comparison may change either list; it gives that index and the
// lengths after the search.
func (r *Runtime) listMismatch(a, b Value) (int, int, int, error) {
	ra, rb := mem.Ref(a.Payload), mem.Ref(b.Payload)
	i := 0
	for ; i < r.listLen(ra) && i < r.listLen(rb); i++ {
		x, y := r.listAt(ra, i), r.listAt(rb, i)
		mark := len(r.roots)
		r.hold(x, y)
		eq, err := r.equal(x, y)
		r.dropRoots(mark)
		if err != nil {
			return 0, 0, 0, err
		}
		if !eq {
			break
		}
	}
	return i, r.listLen(ra), r.listLen(rb), nil
}

// index normalizes a sequence index: a negative one counts from the end.
func index(k Value, n int, what string) (int, error) {
	if k.Kind != model.KInt && k.Kind != model.KBool {
		if k.Kind == value.KindBigInt {
			return 0, raise("IndexError", "cannot fit 'int' into an index-sized integer")
		}
		return 0, badIndex(what, kindName(k))
	}
	i := int64(k.Payload)
	if i < 0 {
		i += int64(n)
	}
	if i < 0 || i >= int64(n) {
		return 0, raise("IndexError", "%s index out of range", what)
	}
	return int(i), nil
}

// badIndex is the TypeError for an index of type tname; str's message is its own.
func badIndex(what, tname string) error {
	if what == "string" {
		return raise("TypeError", "string indices must be integers, not '%s'", tname)
	}
	return raise("TypeError", "%s indices must be integers or slices, not %s", what, tname)
}

// popIndex is the index pop(i=-1) takes from a sequence of n items, the optional argument a
// Py_ssize_t converted before an empty sequence is refused with the message empty.
func (r *Runtime) popIndex(args []Value, n int, empty string) (int, error) {
	i := -1
	if len(args) > 0 {
		var err error
		if i, err = r.clinicSsize(args[0]); err != nil {
			return 0, err
		}
	}
	if n == 0 {
		return 0, raise("IndexError", "%s", empty)
	}
	if i < 0 {
		i += n
	}
	if i < 0 || i >= n {
		return 0, raise("IndexError", "pop index out of range")
	}
	return i, nil
}

// seqIndex is index for a key that may be an instance: an int subclass's value, or what its
// __index__ gives, as PyNumber_AsSsize_t takes it.
func (r *Runtime) seqIndex(k Value, n int, what string) (int, error) {
	if isIntLike(k) {
		return index(k, n, what)
	}
	if b, ok := r.baseOf(k); ok && isIntLike(b) {
		return index(b, n, what)
	}
	if _, ok := r.special(k, "__index__"); !ok {
		return 0, badIndex(what, r.typeName(k))
	}
	iv, err := r.toIndex(k)
	if err != nil {
		return 0, err
	}
	return index(iv, n, what)
}

func (r *Runtime) getItem(obj, key Value) (Value, error) {
	if key.Kind == model.KInt && (obj.Kind == model.KList || obj.Kind == model.KTuple) {
		if v, ok := r.quickItem(obj, key); ok {
			return v, nil
		}
	}
	if obj.Kind == model.KDict {
		v, ok, err := r.dictGet(mem.Ref(obj.Payload), key)
		if err != nil {
			return Value{}, err
		}
		if !ok {
			return Value{}, r.keyError(key)
		}
		return v, nil
	}
	if obj.Kind == model.KProxy {
		return r.getItem(r.proxyTarget(obj), key)
	}
	if obj.Kind == model.KMemView {
		return r.mvGetItem(obj, key)
	}
	if obj.Kind == model.KAlias || obj.Kind == model.KUnion {
		return r.aliasGetItem(obj, key)
	}
	if key.Kind == model.KSlice && obj.Kind != model.KObj && obj.Kind != model.KDict {
		lo, hi, st := r.sliceParts(key)
		return r.getSlice(obj, lo, hi, st)
	}
	if isBytesLike(obj) {
		return r.bytesGetItem(obj, key)
	}
	if obj.Kind == model.KGlobals {
		return r.globalsGetItem(key)
	}
	if obj.Kind == model.KType && aliasable[int(obj.Payload)] {
		return r.subscriptAlias(obj, key)
	}
	if obj.Kind == model.KClass || obj.Kind == model.KType {
		if fn, ok := r.lookup(obj, "__class_getitem__"); ok {
			if fn.Kind == model.KDesc && r.descKind(fn) == descClass {
				fn = r.descFn(fn, 0)
			}
			return r.call(fn, []Value{obj, key})
		}
	}
	if fn, ok := r.metaSpecial(obj, "__getitem__"); ok {
		return r.callSpecial(fn, obj, key)
	}
	switch obj.Kind {
	case model.KObj, model.KExc:
		if fn, ok := r.special(obj, "__getitem__"); ok {
			if fn.Kind == value.KindFunction {
				r.noteSpecialPlan(r.classOf(obj))
			}
			return r.callSpecial(fn, obj, key)
		}
	case model.KList:
		ref := mem.Ref(obj.Payload)
		i, err := r.seqIndex(key, r.listLen(ref), "list")
		if err != nil {
			return Value{}, err
		}
		return r.listAt(ref, i), nil
	case model.KTuple:
		ref := mem.Ref(obj.Payload)
		i, err := r.seqIndex(key, r.tupleLen(ref), "tuple")
		if err != nil {
			return Value{}, err
		}
		return r.tupleAt(ref, i), nil
	case value.KindString:
		t := r.strTextOf(mem.Ref(obj.Payload))
		i, err := r.seqIndex(key, t.len(), "string")
		if err != nil {
			return Value{}, err
		}
		return r.newStr(runeString(t.at(r, i)))
	case model.KDict:
		v, ok, err := r.dictGet(mem.Ref(obj.Payload), key)
		if err != nil {
			return Value{}, err
		}
		if !ok {
			return Value{}, r.keyError(key)
		}
		return v, nil
	case model.KClass, model.KType:
		return Value{}, raise("TypeError", "type '%s' is not subscriptable", r.tpName(obj))
	case model.KMemView:
		return r.mvGetItem(obj, key)
	case model.KRange:
		if r.isBigRange(obj) || key.Kind != model.KInt && key.Kind != model.KBool {
			return r.rangeItem(obj, key)
		}
		start, _, step, n := r.rangeOf(obj)
		i, err := r.seqIndex(key, n, "range object")
		if err != nil {
			return Value{}, err
		}
		return Int(start + int64(i)*step), nil
	}
	return Value{}, raise("TypeError", "'%s' object is not subscriptable", r.typeName(obj))
}

func (r *Runtime) setItem(obj, key, val Value) error {
	if obj.Kind == model.KDict {
		return r.dictSet(mem.Ref(obj.Payload), key, val)
	}
	if obj.Kind == model.KProxy {
		return raise("TypeError", "'mappingproxy' object does not support item assignment")
	}
	if obj.Kind == model.KMemView {
		return r.mvSetItem(obj, key, val)
	}
	if key.Kind == model.KSlice && obj.Kind != model.KObj && obj.Kind != model.KDict {
		lo, hi, st := r.sliceParts(key)
		return r.setSlice(obj, lo, hi, st, val)
	}
	if obj.Kind == model.KByteArray {
		return r.baSetItem(obj, key, val)
	}
	if obj.Kind == model.KGlobals {
		return r.globalsSetItem(key, val)
	}
	switch obj.Kind {
	case model.KObj, model.KExc:
		if fn, ok := r.special(obj, "__setitem__"); ok {
			if fn.Kind == value.KindFunction {
				r.noteSpecialPlan(r.classOf(obj))
			}
			_, err := r.callSpecial(fn, obj, key, val)
			return err
		}
	case model.KList:
		ref := mem.Ref(obj.Payload)
		i, err := r.seqIndex(key, r.listLen(ref), "list")
		if err != nil {
			if pe, ok := err.(*PyError); ok && pe.Type == "IndexError" {
				return raise("IndexError", "list assignment index out of range")
			}
			return err
		}
		r.listSet(ref, i, val)
		return nil
	case model.KDict:
		return r.dictSet(mem.Ref(obj.Payload), key, val)
	}
	return raise("TypeError", "'%s' object does not support item assignment", r.typeName(obj))
}

// Ranges hold start, stop and step; their length is computed.

func (r *Runtime) newRange(start, stop, step int64) (Value, error) {
	if step == 0 {
		return Value{}, raise("ValueError", "range() arg 3 must not be zero")
	}
	ref, err := r.newRecord(model.RecRange, rawInt(start), rawInt(stop), rawInt(step))
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KRange, Payload: uint64(ref)}), nil
}

func (r *Runtime) rangeOf(v Value) (start, stop, step int64, n int) {
	ref := mem.Ref(v.Payload)
	start, stop, step = r.intField(ref, 0), r.intField(ref, 1), r.intField(ref, 2)
	// Small ints are 63-bit, so stop-start fits an int64 and the rounding up an uint64.
	switch {
	case step > 0 && stop > start:
		n = int((uint64(stop-start) + uint64(step) - 1) / uint64(step))
	case step < 0 && stop < start:
		n = int((uint64(start-stop) + uint64(-step) - 1) / uint64(-step))
	}
	return start, stop, step, n
}

// A forward iterator (RecIter) holds the sequence and a position: an item index, a byte offset into a
// str, or a record index into a dict.

func (r *Runtime) getIter(v Value) (Value, error) {
	// What a __iter__ returns is held: a returned value is rooted by no frame, and the caller's
	// iteration can collect (a native iterator's loop point).
	if fn, ok := r.metaSpecial(v, "__iter__"); ok {
		if fn.Kind == model.KNone {
			return Value{}, raise("TypeError", "'%s' object is not iterable", r.typeName(v))
		}
		it, err := r.callSpecial(fn, v)
		return r.held(it), err
	}
	switch v.Kind {
	case model.KIter, model.KGen:
		if v.Kind == model.KIter && r.variant(mem.Ref(v.Payload)) == model.RecTool && r.toolKind(mem.Ref(v.Payload)) == toolTeeData {
			return Value{}, raise("TypeError", "'itertools._tee_dataobject' object is not iterable")
		}
		return v, nil
	case model.KProxy:
		return r.getIter(r.proxyTarget(v))
	case model.KObj, model.KExc:
		fn, ok := r.special(v, "__iter__")
		if !ok {
			// Without __iter__, the sequence protocol: a builtin base's items or __getitem__.
			if b, based := r.baseOf(v); based {
				it, err := r.getIter(b)
				if err != nil {
					return Value{}, err
				}
				it, err = r.ownedIter(it, v)
				if err == nil && r.ownsBaseIter(it, v) {
					r.noteIterPlan(v)
				}
				return it, err
			}
			if _, ok := r.special(v, "__getitem__"); ok {
				break
			}
			return Value{}, raise("TypeError", "'%s' object is not iterable", r.typeName(v))
		}
		if fn.Kind == model.KNone {
			// slot_tp_iter: __iter__ = None blocks iteration.
			return Value{}, raise("TypeError", "'%s' object is not iterable", r.typeName(v))
		}
		it, err := r.callSpecial(fn, v)
		if err != nil {
			return Value{}, err
		}
		r.hold(it)
		if fn.Kind == model.KBuiltin && r.ownsBaseIter(it, v) {
			r.noteIterPlan(v)
		}
		if _, ok := r.special(it, "__next__"); !ok && it.Kind != model.KIter && it.Kind != model.KGen {
			return Value{}, raise("TypeError", "iter() returned non-iterator of type '%s'", r.typeName(it))
		}
		return it, nil
	case model.KAlias:
		return builtins[methods[methodKey{model.KAlias, "__iter__"}]].fn(r, []Value{v})
	case model.KMemView:
		if err := r.mvCheck(v); err != nil {
			return Value{}, err
		}
		if len(r.mvInts(r.field(r.mvRef(v), mvShape))) != 1 {
			return Value{}, raise("NotImplementedError", "multi-dimensional sub-views are not implemented")
		}
	case model.KDict, model.KDictView:
		return r.dictIter(model.RecIter, v, 0)
	case model.KList, model.KTuple, value.KindString, model.KRange, model.KBytes, model.KByteArray:
	case model.KGlobals:
		keys, _, err := r.globalItems()
		if err != nil {
			return Value{}, err
		}
		l, err := r.newList(keys)
		if err != nil {
			return Value{}, err
		}
		return r.getIter(l)
	case model.KSet, model.KFrozenSet:
		// pos carries the set's size in its high half: a set that changes size mid-iteration raises.
		return r.newIter(model.RecIter, v, uint64(r.setUsed(mem.Ref(v.Payload)))<<32)
	default:
		return Value{}, raise("TypeError", "'%s' object is not iterable", r.typeName(v))
	}
	return r.newIter(model.RecIter, v, 0)
}

// ownedIter is iterator it over the base of v, an instance of a builtin's subclass, made to hold v as
// well, as the builtin's tp_iter or __reversed__ given v holds it until the iteration ends (iterOwner).
func (r *Runtime) ownedIter(it, v Value) (Value, error) {
	if it.Kind != model.KIter {
		return it, nil
	}
	ref := mem.Ref(it.Payload)
	if k := r.variant(ref); k != model.RecIter && k != model.RecRevIter {
		return it, nil
	}
	own, err := r.newRecord(r.variant(ref), append(r.fields(ref), v)...)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KIter, Payload: uint64(own)}), nil
}

// ownsBaseIter reports whether it is a forward iterator at its start over instance v's list, tuple or
// str base, owned by v (ownedIter's): what jitcore's PyIter makes of v under an iter plan.
func (r *Runtime) ownsBaseIter(it, v Value) bool {
	if it.Kind != model.KIter || v.Kind != model.KObj {
		return false
	}
	b, ok := r.baseOf(v)
	if !ok || b.Kind != model.KList && b.Kind != model.KTuple && b.Kind != value.KindString {
		return false
	}
	ref := mem.Ref(it.Payload)
	return r.variant(ref) == model.RecIter && r.nfields(ref) == 3 && r.field(ref, 0) == b && r.field(ref, 1) == rawInt(0) && r.field(ref, 2) == v
}

// iterOwner is the field of iterator ref holding the instance whose base it iterates (ownedIter), -1
// when there is none.
func (r *Runtime) iterOwner(ref mem.Ref) int {
	n := 2
	if k := r.field(ref, 0).Kind; k == model.KDict || k == model.KDictView {
		n = 4
	}
	if r.nfields(ref) > n {
		return n
	}
	return -1
}

// A dict's iterators, and its views', hold two more fields, as dictiterobject does: the dict's size
// when the iteration began (di_used, -1 once it changed: the error then stays) and the items left
// (len), which catches keys replaced while the size held.
const (
	dictIterUsed = 2
	dictIterLeft = 3
)

func (r *Runtime) iterDict(seq Value) mem.Ref {
	if seq.Kind == model.KDictView {
		return r.viewDict(seq)
	}
	return mem.Ref(seq.Payload)
}

// dictIter is variant's iterator over seq, a dict or a view, from pos. A view of a dict subclass's
// instance is iterated as a view of the instance's dict, the iterator owning the instance
// (ownedIter): the iteration's end lets go of it, as dictiterobject drops di_dict.
func (r *Runtime) dictIter(variant uint8, seq Value, pos int) (Value, error) {
	if seq.Kind == model.KDictView && r.nfields(mem.Ref(seq.Payload)) > 2 {
		plain, err := r.newDictView(r.viewDictValue(seq), r.viewMode(seq))
		if err != nil {
			return Value{}, err
		}
		it, err := r.dictIter(variant, plain, pos)
		if err != nil {
			return Value{}, err
		}
		return r.ownedIter(it, r.viewMapping(seq))
	}
	n := int64(r.dictLen(r.iterDict(seq)))
	ref, err := r.newRecord(variant, seq, rawInt(int64(pos)), rawInt(n), rawInt(n))
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KIter, Payload: uint64(ref)}), nil
}

// dictIterSized raises the RuntimeError of a dict that changed size since its iterator began.
func (r *Runtime) dictIterSized(ref mem.Ref, seq Value) error {
	if r.intField(ref, dictIterUsed) != int64(r.dictLen(r.iterDict(seq))) {
		r.setIntField(ref, dictIterUsed, -1)
		return raise("RuntimeError", "dictionary changed size during iteration")
	}
	return nil
}

// dictIterTook counts an item a dict iterator yields: one past those it expected means the keys
// changed under an unchanged size.
func (r *Runtime) dictIterTook(ref mem.Ref, reversed bool) error {
	left := r.intField(ref, dictIterLeft)
	if left == 0 && !reversed {
		return raise("RuntimeError", "dictionary keys changed during iteration")
	}
	r.setIntField(ref, dictIterLeft, left-1)
	return nil
}

// next advances an iterator: the next item, or false when it is exhausted.
func (r *Runtime) next(it Value) (Value, bool, error) {
	if it.Kind == model.KGen {
		v, done, err := r.resume(it, None, nil)
		return v, err == nil && !done, err
	}
	if fn, ok := r.special(it, "__next__"); ok {
		v, err := r.callSpecial(fn, it)
		if pe, ok := err.(*PyError); ok && pe.Type == "StopIteration" {
			return Value{}, false, nil
		}
		return v, err == nil, err
	}
	if it.Kind != model.KIter {
		return Value{}, false, raise("TypeError", "'%s' object is not an iterator", r.typeName(it))
	}
	ref := mem.Ref(it.Payload)
	switch r.variant(ref) {
	case model.RecRevIter:
		return r.nextReversed(ref)
	case model.RecEnumerate:
		return r.nextEnumerate(ref)
	case model.RecZip:
		return r.nextZip(ref)
	case model.RecMap:
		return r.nextMap(ref)
	case model.RecFilter:
		return r.nextFilter(ref)
	case model.RecTool:
		return r.nextTool(ref)
	}
	seq, pos := r.field(ref, 0), int(r.intField(ref, 1))
	if pos == iterDone {
		return Value{}, false, nil
	}
	advance := func(p int) { r.setIntField(ref, 1, int64(p)) }
	done := func(err error) (Value, bool, error) {
		advance(iterDone)
		if o := r.iterOwner(ref); o >= 0 {
			// The iteration's end lets go of the instance, as CPython's iterators drop it_seq.
			r.setField(ref, o, None)
		}
		return Value{}, false, err
	}
	switch seq.Kind {
	case model.KList:
		if pos >= r.listLen(mem.Ref(seq.Payload)) {
			return done(nil)
		}
		advance(pos + 1)
		return r.listAt(mem.Ref(seq.Payload), pos), true, nil
	case model.KTuple:
		if pos >= r.tupleLen(mem.Ref(seq.Payload)) {
			return done(nil)
		}
		advance(pos + 1)
		return r.tupleAt(mem.Ref(seq.Payload), pos), true, nil
	case value.KindString:
		// The view is read before newStr allocates: the character is copied out first.
		s := r.m.ViewString(mem.Ref(seq.Payload))
		if pos >= len(s) {
			return done(nil)
		}
		_, n := decodeRune(s[pos:])
		advance(pos + n)
		v, err := r.newStr(strings.Clone(s[pos : pos+n]))
		return v, err == nil, err
	case model.KDict:
		if err := r.dictIterSized(ref, seq); err != nil {
			return Value{}, false, err
		}
		d := mem.Ref(seq.Payload)
		entries := r.dictEntries(d)
		for ; pos < r.dictUsed(d); pos++ {
			if k := r.recKey(entries, pos); k.Kind != 0 {
				if err := r.dictIterTook(ref, false); err != nil {
					return done(err)
				}
				advance(pos + 1)
				return k, true, nil
			}
		}
		return done(nil)
	case model.KMemView:
		if n, err := r.length(seq); err != nil || pos >= n {
			return done(err)
		}
		advance(pos + 1)
		v, err := r.mvGetItem(seq, Int(int64(pos)))
		return v, err == nil, err
	case model.KRange:
		if r.isBigRange(seq) {
			v, ok, err := r.rangeNext(seq, pos)
			if ok {
				advance(pos + 1)
			}
			return v, ok, err
		}
		start, _, step, n := r.rangeOf(seq)
		if pos >= n {
			return Value{}, false, nil
		}
		advance(pos + 1)
		return Int(start + int64(pos)*step), true, nil
	case model.KBytes, model.KByteArray:
		s := r.bytesOf(seq)
		if pos >= len(s) {
			return done(nil)
		}
		advance(pos + 1)
		return Int(int64(s[pos])), true, nil
	case model.KDictView:
		if err := r.dictIterSized(ref, seq); err != nil {
			return Value{}, false, err
		}
		v, ok, err := r.nextView(seq, pos, func(p int) {
			advance(p)
		}, func() error { return r.dictIterTook(ref, false) })
		if !ok && err == nil {
			return done(nil)
		}
		if err != nil && !ok {
			return done(err)
		}
		return v, ok, err
	case model.KSet, model.KFrozenSet:
		s, size := mem.Ref(seq.Payload), pos>>32
		if size != r.setUsed(s) {
			// Sticky, as si_used = -1 makes it: no set size is all ones.
			advance(-1<<32 | pos&0xFFFFFFFF)
			return Value{}, false, raise("RuntimeError", "Set changed size during iteration")
		}
		k, _, next, ok := r.setNext(s, uint64(pos&0xFFFFFFFF))
		if !ok {
			return done(nil)
		}
		advance(size<<32 | int(next))
		return k, ok, nil
	case model.KObj, model.KExc:
		// The sequence protocol: __getitem__(0), (1), ... until IndexError or StopIteration.
		fn, ok := r.special(seq, "__getitem__")
		if !ok {
			r.releaseIterSeq(ref, seq)
			return done(nil)
		}
		v, err := r.callSpecial(fn, seq, Int(int64(pos)))
		if r.errIs(err, "IndexError") || r.errIs(err, "StopIteration") {
			r.releaseIterSeq(ref, seq)
			return done(nil)
		}
		if err != nil {
			return Value{}, false, err
		}
		advance(pos + 1)
		return v, true, nil
	}
	return Value{}, false, nil
}

func (r *Runtime) contains(item, coll Value) (bool, error) {
	if coll.Kind == model.KDict {
		_, ok, err := r.dictGet(mem.Ref(coll.Payload), item)
		return ok, err
	}
	if fn, ok := r.metaSpecial(coll, "__contains__"); ok {
		v, err := r.callSpecial(fn, coll, item)
		if err != nil {
			return false, err
		}
		return r.truth(v)
	}
	switch coll.Kind {
	case model.KProxy:
		return r.contains(item, r.proxyTarget(coll))
	case model.KObj, model.KExc:
		if fn, ok := r.special(coll, "__contains__"); ok {
			v, err := r.callSpecial(fn, coll, item)
			if err != nil {
				return false, err
			}
			return r.truth(v)
		}
	case model.KSet, model.KFrozenSet:
		return r.setContains(mem.Ref(coll.Payload), item)
	case model.KDictView:
		return r.viewContains(coll, item)
	case model.KBytes, model.KByteArray:
		return r.bytesContains(item, coll)
	case model.KGlobals:
		name, ok := r.strValue(item)
		if !ok {
			return false, nil
		}
		v, err := r.globalGet(name)
		return v.Kind != 0, err
	case model.KDict:
		_, ok, err := r.dictGet(mem.Ref(coll.Payload), item)
		return ok, err
	case value.KindString:
		sub := r.unwrap(item)
		if sub.Kind != value.KindString {
			return false, raise("TypeError", "'in <string>' requires string as left operand, not %s", r.typeName(item))
		}
		return strings.Contains(r.m.ViewString(mem.Ref(coll.Payload)), r.m.ViewString(mem.Ref(sub.Payload))), nil
	case model.KRange:
		if !isIntLike(item) {
			break
		}
		if r.isBigRange(coll) || item.Kind == value.KindBigInt {
			return r.rangeContains(coll, item), nil
		}
		start, stop, step, n := r.rangeOf(coll)
		x := int64(item.Payload)
		if n == 0 || (step > 0 && (x < start || x >= stop)) || (step < 0 && (x > start || x <= stop)) {
			return false, nil
		}
		return (x-start)%step == 0, nil
	}
	// A list's or an iterator's item is held while it is compared, as an __eq__ may let go of it.
	// list_contains reads the list's length again at each step, and any other container is searched
	// as it iterates, stopping at the first match.
	mark := len(r.roots)
	switch coll.Kind {
	case model.KTuple:
		t := mem.Ref(coll.Payload)
		for i := range r.tupleLen(t) {
			if eq, err := r.equal(r.tupleAt(t, i), item); err != nil || eq {
				return eq, err
			}
		}
		return false, nil
	case model.KList:
		l := mem.Ref(coll.Payload)
		for i := 0; i < r.listLen(l); i++ {
			x := r.listAt(l, i)
			r.keepRoots(mark, x)
			if eq, err := r.equal(x, item); err != nil || eq {
				return eq, err
			}
		}
		return false, nil
	}
	it, err := r.getIter(coll)
	if err != nil {
		if r.errIs(err, "TypeError") {
			return false, raise("TypeError", "argument of type '%s' is not iterable", r.typeName(coll))
		}
		return false, err
	}
	r.hold(it)
	mark = len(r.roots)
	for {
		x, ok, err := r.next(it)
		if err != nil || !ok {
			return false, err
		}
		r.keepRoots(mark, x)
		if eq, err := r.equal(x, item); err != nil || eq {
			return eq, err
		}
	}
}

// lenResult is what __len__ returned as a length, as slot_sq_length takes it: an index that fits a
// Py_ssize_t and is not negative.
func (r *Runtime) lenResult(n Value) (int, error) {
	l, err := r.repeatCount(n)
	if err != nil {
		return 0, err
	}
	if l < 0 {
		return 0, raise("ValueError", "__len__() should return >= 0")
	}
	return l, nil
}

// keepsStrLen reports whether instance v carries a str and its class's __len__ is str's.
func (r *Runtime) keepsStrLen(v Value) bool {
	if b, ok := r.baseOf(v); !ok || b.Kind != value.KindString {
		return false
	}
	fn, ok := r.special(v, "__len__")
	if !ok {
		return false
	}
	own, ok := r.lookup(typeValue(tyStr), "__len__")
	return ok && fn == own
}

func (r *Runtime) length(v Value) (int, error) {
	if fn, ok := r.metaSpecial(v, "__len__"); ok {
		n, err := r.callSpecial(fn, v)
		if err != nil {
			return 0, err
		}
		return r.lenResult(n)
	}
	switch v.Kind {
	case model.KProxy:
		return r.length(r.proxyTarget(v))
	case model.KObj, model.KExc:
		if fn, ok := r.special(v, "__len__"); ok {
			n, err := r.callSpecial(fn, v)
			if err != nil {
				return 0, err
			}
			return r.lenResult(n)
		}
	case model.KList:
		return r.listLen(mem.Ref(v.Payload)), nil
	case model.KTuple:
		return r.tupleLen(mem.Ref(v.Payload)), nil
	case model.KDict:
		return r.dictLen(mem.Ref(v.Payload)), nil
	case model.KDictView:
		return r.dictLen(r.viewDict(v)), nil
	case model.KSet, model.KFrozenSet:
		return r.setUsed(mem.Ref(v.Payload)), nil
	case model.KBytes, model.KByteArray:
		return len(r.bytesOf(v)), nil
	case model.KGlobals:
		keys, _, err := r.globalItems()
		return len(keys), err
	case value.KindString:
		return r.strTextOf(mem.Ref(v.Payload)).len(), nil
	case model.KMemView:
		if err := r.mvCheck(v); err != nil {
			return 0, err
		}
		shape := r.mvInts(r.field(r.mvRef(v), mvShape))
		if len(shape) == 0 {
			return 0, raise("TypeError", "0-dim memory has no length")
		}
		return shape[0], nil
	case model.KRange:
		if r.isBigRange(v) {
			return r.bigRangeLen(v)
		}
		_, _, _, n := r.rangeOf(v)
		return n, nil
	}
	return 0, raise("TypeError", "object of type '%s' has no len()", r.typeName(v))
}

// dictSetdefault is dict.setdefault(key[, default]) of dict ref, whose default is dflt's first
// value, None without one: one lookup, so the key is hashed and compared once (dict_setdefault_ref).
func (r *Runtime) dictSetdefault(ref mem.Ref, key Value, dflt []Value) (Value, error) {
	v := None
	if len(dflt) > 0 {
		v = dflt[0]
	}
	h, err := r.dictHash(key)
	if err != nil {
		return Value{}, err
	}
	if r.dictKeysEmpty(ref) {
		return v, r.dictInsertEmpty(ref, key, v, h)
	}
	if err := r.dictPrepare(ref, key); err != nil {
		return Value{}, err
	}
	st, e, err := r.dictLookupHashed(ref, key, h)
	if err != nil {
		return Value{}, err
	}
	if e >= 0 {
		return r.recVal(st, e), nil
	}
	return v, r.dictStore(ref, key, v, st, e, h)
}
