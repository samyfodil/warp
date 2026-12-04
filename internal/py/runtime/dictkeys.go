package runtime

import (
	"math/bits"

	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// A dict table keeps CPython 3.12's key-table state (Objects/dictobject.c): its buckets are DK_SIZE,
// its data capacity USABLE_FRACTION(DK_SIZE), its used count dk_nentries (a table is compacted only
// where CPython resizes, so an entry's index is its CPython index), and its meta word
// (value.PyKeysGeneral) the kind, the empty keys and the slots popitem took from dk_usable.

const dictMinLog = 3

func usableFraction(n uint32) uint32 { return n << 1 / 3 }

// calcLog2 is calculate_log2_keysize, the bit-length form 64-bit builds compile.
func calcLog2(minsize int) uint8 {
	m := (minsize | 8) - 1
	return uint8(bits.Len64(uint64(m | 7)))
}

func estimateLog2(n int) uint8 { return calcLog2((n*3 + 1) / 2) }

func growthLog(used int) uint8 { return calcLog2(used * 3) }

// newDictForStrs is a new dict for n str keys stored one at a time: the table those stores reach,
// unicode (insert_to_emptydict, then insertion_resize at each table of no usable entry; a resize keeps
// the live entries in order and the keys after it are appended in order), the empty keys for at most
// USABLE_FRACTION(PyDict_MINSIZE).
func (r *Runtime) newDictForStrs(n int) (Value, error) {
	log, used := uint8(dictMinLog), 0
	for size := range n {
		if used >= int(usableFraction(1<<log)) {
			log, used = growthLog(size), size
		}
		used++
	}
	if log == dictMinLog {
		return r.newDict()
	}
	return r.newDictKeys(log, 0)
}

func indexLog2Bytes(log uint8) uint8 {
	switch {
	case log < 8:
		return log
	case log < 16:
		return log + 1
	case log < 32:
		return log + 2
	}
	return log + 3
}

// keysSize is _PyDict_KeysSize.
func keysSize(log uint8, general bool) int {
	es := 16
	if general {
		es = 24
	}
	return 32 + 1<<indexLog2Bytes(log) + int(usableFraction(1<<log))*es
}

func (r *Runtime) keysMeta(t mem.Ref) uint32 {
	return r.m.ReadU32(t, heap.HtMetaOff(r.m.ReadU32(t, value.HTBucketCntOff)))
}

func (r *Runtime) setKeysMeta(t mem.Ref, m uint32) {
	r.m.WriteU32(t, heap.HtMetaOff(r.m.ReadU32(t, value.HTBucketCntOff)), m)
}

// keysUsable is dk_usable of table t.
func (r *Runtime) keysUsable(t mem.Ref) int {
	m := r.keysMeta(t)
	if m&value.PyKeysEmpty != 0 {
		return 0
	}
	return int(r.m.ReadU32(t, value.HTDataCapOff)) - int(r.m.ReadU32(t, value.HTUsedOff)) - int(m>>value.PyKeysLostShift)
}

func generalBit(general bool) uint32 {
	if general {
		return value.PyKeysGeneral
	}
	return 0
}

// newKeys is new_keys_object(log): a table of 1<<log buckets and USABLE_FRACTION of them for entries,
// its meta m.
func (r *Runtime) newKeys(log uint8, m uint32) (uint32, error) {
	b := uint32(1) << log
	t, err := r.heap.NewHashTable(value.TagMapTable, b, usableFraction(b), value.HTHashedMapStride)
	if err != nil {
		return 0, err
	}
	r.setKeysMeta(mem.Ref(t), m)
	return t, nil
}

// dictResize is dictresize of the dict ref, whose storage is a table: the live entries in order in a
// new table of 1<<log buckets, general unless unicode and the old keys are unicode.
func (r *Runtime) dictResize(ref mem.Ref, log uint8, unicode bool) error {
	st := r.dictEntries(ref)
	general := !unicode || r.keysMeta(st)&value.PyKeysGeneral != 0
	b := uint32(1) << log
	t, err := r.heap.HtCompactTo(uint32(st), b, usableFraction(b))
	if err != nil {
		return err
	}
	r.setKeysMeta(mem.Ref(t), generalBit(general))
	r.retable(ref, t)
	return nil
}

// dictPrepare is insertdict's first step, before its lookup: a unicode table given a key not an exact
// str becomes general (insertion_resize(mp, 0)).
func (r *Runtime) dictPrepare(ref mem.Ref, key Value) error {
	if key.Kind == value.KindString {
		return nil
	}
	st := r.dictEntries(ref)
	if !r.isTable(st) || r.keysMeta(st)&(value.PyKeysGeneral|value.PyKeysEmpty) != 0 {
		return nil
	}
	return r.dictResize(ref, growthLog(int(r.m.ReadU32(st, value.HTSizeOff))), false)
}

// dictUnicode is DK_IS_UNICODE of a mapping's keys: entry storage (CPython's split keys) is.
func (r *Runtime) dictUnicode(st mem.Ref) bool {
	return !r.isTable(st) || r.keysMeta(st)&value.PyKeysGeneral == 0
}

// dictClone points the dict ref at a copy of table src (clone_combined_dict_keys): its geometry,
// holes, chains and meta, each live key and value counted one more.
func (r *Runtime) dictClone(ref mem.Ref, src mem.Ref) error {
	g := r.heap.HtGeometry(uint32(src))
	t, err := r.heap.NewHashTable(value.TagMapTable, g.BucketCount, g.DataCap, g.Stride)
	if err != nil {
		return err
	}
	sb, tb := r.m.Body(src), r.m.Body(mem.Ref(t))
	copy(tb[:g.DataBase], sb[:g.DataBase])
	copy(tb[g.ChainsBase:g.ChainsBase+4*g.DataCap], sb[g.ChainsBase:g.ChainsBase+4*g.DataCap])
	ng := r.heap.HtGeometry(t)
	used := r.m.ReadU32(src, value.HTUsedOff)
	for i := range used {
		at := int(g.DataBase + i*g.Stride)
		k := r.heap.HtKey(uint32(src), g.DataBase, g.Stride, i)
		if k.IsMissing() {
			r.heap.HtSetKey(t, g.DataBase, g.Stride, i, value.Missing(0))
			r.heap.HtSetValue(t, g.DataBase, g.Stride, i, value.Undefined)
		} else {
			r.tableStore(t, at, k)
			r.tableStore(t, at+16, r.recVal(src, int(i)))
		}
		r.heap.HtSetHash(ng, i, r.heap.HtHash(g, i))
	}
	if r.isClassCell(ref) {
		r.classChanged(ref)
	}
	r.dictGrew(ref)
	r.retable(ref, t)
	return nil
}

// dictCleanForMerge is dict_merge's test that a source table may be cloned into an empty target.
func (r *Runtime) dictCleanForMerge(st mem.Ref) bool {
	b := r.m.ReadU32(st, value.HTBucketCntOff)
	size := r.m.ReadU32(st, value.HTSizeOff)
	return r.m.ReadU32(st, value.HTUsedOff) == size && (b == 1<<dictMinLog || b < 3*size)
}

// dictCleanForCopy is PyDict_Copy's test: ma_used >= dk_nentries*2/3.
func (r *Runtime) dictCleanForCopy(st mem.Ref) bool {
	return 2*r.m.ReadU32(st, value.HTUsedOff) <= 3*r.m.ReadU32(st, value.HTSizeOff)+2
}

// dictCopyOf is PyDict_Copy of the dict src: an empty one is a new dict, a table at least two thirds
// live a clone, anything else merged into a new dict.
func (r *Runtime) dictCopyOf(src Value) (Value, error) {
	d, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	u := r.unwrap(src)
	if u.Kind != model.KDict {
		return d, r.update(mem.Ref(d.Payload), src)
	}
	o := mem.Ref(u.Payload)
	if r.dictLen(o) == 0 {
		return d, nil
	}
	if st := r.dictEntries(o); r.isTable(st) && r.dictIterPlain(src) && r.dictCleanForCopy(st) {
		return d, r.dictClone(mem.Ref(d.Payload), st)
	}
	return d, r.update(mem.Ref(d.Payload), src)
}

// dictSizeof is dict.__sizeof__ of the dict ref (_PyDict_SizeOf) when its storage is a table.
func (r *Runtime) dictSizeof(ref mem.Ref) (int, bool) {
	st := r.dictEntries(ref)
	if !r.isTable(st) {
		return 0, false
	}
	m := r.keysMeta(st)
	if m&value.PyKeysEmpty != 0 {
		return 48, true
	}
	log := uint8(bits.TrailingZeros32(r.m.ReadU32(st, value.HTBucketCntOff)))
	return 48 + keysSize(log, m&value.PyKeysGeneral != 0), true
}

// dictPopTail is dict_popitem_impl's end for table st after entry i, the last live one, was
// removed: dk_nentries becomes i with dk_usable kept, the entries from i on unlinked from their
// chains, each the head of its chain since a chain links newer entries in front.
func (r *Runtime) dictPopTail(st mem.Ref, i int) {
	g := r.heap.HtGeometry(uint32(st))
	used := r.m.ReadU32(st, value.HTUsedOff)
	for j := used; j > uint32(i); {
		j--
		b := uint32(r.heap.HtHash(g, j)) & (g.BucketCount - 1)
		r.heap.HtSetBucket(g.Ref, b, r.heap.HtChain(g.Ref, g.ChainsBase, j))
	}
	r.setKeysMeta(st, r.keysMeta(st)+(used-uint32(i))<<value.PyKeysLostShift)
	r.m.WriteU32(st, value.HTUsedOff, uint32(i))
}

// dictSetHashed is insertdict of key, whose hash h is known, into the dict ref.
func (r *Runtime) dictSetHashed(ref mem.Ref, key, val Value, h uint64) error {
	if r.dictKeysEmpty(ref) {
		return r.dictInsertEmpty(ref, key, val, h)
	}
	if err := r.dictPrepare(ref, key); err != nil {
		return err
	}
	st, e, err := r.dictLookupHashed(ref, key, h)
	if err != nil {
		return err
	}
	return r.dictStore(ref, key, val, st, e, h)
}

// dictKeysEmpty is mp->ma_keys == Py_EMPTY_KEYS of the dict ref.
func (r *Runtime) dictKeysEmpty(ref mem.Ref) bool {
	st := r.dictEntries(ref)
	return r.isTable(st) && r.keysMeta(st)&value.PyKeysEmpty != 0
}

// dictInsertEmpty is insert_to_emptydict of key, of hash h, into the dict ref, whose keys are the
// empty keys: no lookup, the keys general unless key is a str.
func (r *Runtime) dictInsertEmpty(ref mem.Ref, key, val Value, h uint64) error {
	st := r.dictEntries(ref)
	r.setKeysMeta(st, generalBit(key.Kind != value.KindString))
	return r.dictStore(ref, key, val, st, -1, h)
}

// dictInsertMissed adds key, of hash h, which the dict ref has no entry under, as dictSetHashed does
// when its lookup ran no __eq__.
func (r *Runtime) dictInsertMissed(ref mem.Ref, key, val Value, h uint64) error {
	if r.dictKeysEmpty(ref) {
		return r.dictInsertEmpty(ref, key, val, h)
	}
	if err := r.dictPrepare(ref, key); err != nil {
		return err
	}
	return r.dictStore(ref, key, val, r.dictEntries(ref), -1, h)
}

// fromKeysPresized is _PyDict_FromKeys of dict over an exact dict or set: the new dict resized for the
// iterable's length up front, then its keys inserted in order under their stored hashes; ok false
// for any other iterable.
func (r *Runtime) fromKeysPresized(it, v Value) (Value, bool, error) {
	if it.Kind != model.KDict && it.Kind != model.KSet && it.Kind != model.KFrozenSet {
		return Value{}, false, nil
	}
	d, err := r.newDict()
	if err != nil {
		return Value{}, true, err
	}
	ref, o := mem.Ref(d.Payload), mem.Ref(it.Payload)
	if it.Kind == model.KDict {
		if err := r.dictResize(ref, estimateLog2(r.dictLen(o)), r.dictUnicode(r.dictEntries(o))); err != nil {
			return Value{}, true, err
		}
		for e := 0; e < r.dictUsed(o); e++ {
			st := r.dictEntries(o)
			k := r.recKey(st, e)
			if k.Kind == 0 {
				continue
			}
			r.hold(k)
			h := r.recHash(st, e)
			if !r.isTable(st) && h == ^uint64(0) {
				h--
			}
			if err := r.dictSetHashed(ref, k, v, h); err != nil {
				return Value{}, true, err
			}
		}
		return d, true, nil
	}
	if err := r.dictResize(ref, estimateLog2(r.setUsed(o)), false); err != nil {
		return Value{}, true, err
	}
	for i := uint64(0); i <= r.setMask(o); i++ {
		t := r.setTable(o)
		k := r.entKey(t, i)
		if k.Kind == 0 {
			continue
		}
		r.hold(k)
		if err := r.dictSetHashed(ref, k, v, r.entHash(t, i)); err != nil {
			return Value{}, true, err
		}
	}
	return d, true, nil
}

// dictFromItems is _PyDict_FromItems of the n key-value pairs in frame's slots from base (BUILD_MAP
// n): more than USABLE_FRACTION(PyDict_MINSIZE) presized (dict_new_presized), unicode when every key
// is an exact str, then each pair stored in order.
func (r *Runtime) dictFromItems(frame mem.Ref, base, n int) (Value, error) {
	d, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	ref := mem.Ref(d.Payload)
	if n > 5 {
		unicode := true
		for i := range n {
			if r.get(frame, base+2*i).Kind != value.KindString {
				unicode = false
				break
			}
		}
		log := uint8(17)
		if n <= 87381 {
			log = estimateLog2(n)
		}
		if err := r.dictResize(ref, log, unicode); err != nil {
			return Value{}, err
		}
	}
	for i := range n {
		if err := r.dictSet(ref, r.get(frame, base+2*i), r.get(frame, base+2*i+1)); err != nil {
			return Value{}, err
		}
	}
	return d, nil
}
