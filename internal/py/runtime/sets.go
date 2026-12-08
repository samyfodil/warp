package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Sets port CPython 3.12's setobject.c (docs/56 §7.2): the same table, probe sequence, resize rule
// and operator algorithms, so a set iterates in CPython's order wherever the hashes agree. A set is
// an object cell whose internal cell is a shared probe table (value.PT*, docs/56 §7.44 step 7); the
// table's free keys read here as the zero Value.

const (
	setMinSize   = value.PTMinSize
	linearProbes = 9
	dummyHash    = value.PTDummyHash
)

func (r *Runtime) setTable(ref mem.Ref) mem.Ref { return mem.Ref(r.heap.ObjInternal(uint32(ref))) }
func (r *Runtime) setUsed(ref mem.Ref) int      { return int(r.m.ReadU32(r.setTable(ref), value.PTUsedOff)) }
func (r *Runtime) setFill(ref mem.Ref) int      { return int(r.m.ReadU32(r.setTable(ref), value.PTFillOff)) }
func (r *Runtime) setMask(ref mem.Ref) uint64 {
	return uint64(r.m.ReadU32(r.setTable(ref), value.PTMaskOff))
}

func (r *Runtime) setCounts(ref mem.Ref, used, fill int) {
	t := r.setTable(ref)
	r.m.WriteU32(t, value.PTUsedOff, uint32(used))
	r.m.WriteU32(t, value.PTFillOff, uint32(fill))
}

func (r *Runtime) entHash(table mem.Ref, i uint64) uint64 {
	return r.heap.ProbeHash(uint32(table), uint32(i))
}
func (r *Runtime) entKey(table mem.Ref, i uint64) Value {
	k := r.heap.ProbeKey(uint32(table), uint32(i))
	if k.IsMissing() {
		return Value{}
	}
	return k
}

func (r *Runtime) setEntry(table mem.Ref, i uint64, key Value, h uint64) {
	k := key
	if key.Kind == 0 {
		k = value.Hole
	}
	r.heap.SetProbeEntry(uint32(table), uint32(i), k, h)
}

func (r *Runtime) newTable(size int) (mem.Ref, error) {
	t, err := r.heap.NewProbeTable(uint32(size))
	return mem.Ref(t), err
}

func (r *Runtime) newSet() (Value, error) {
	obj, err := r.heap.NewObject(value.ObjEntriesOff, 0)
	if err != nil {
		return Value{}, err
	}
	s := r.held(Value{Kind: model.KSet, Payload: uint64(obj)})
	t, err := r.newTable(setMinSize)
	if err != nil {
		return Value{}, err
	}
	r.heap.SetInternal(obj, uint32(t))
	return s, nil
}

// setRetable points a set at table t, carrying over pop()'s finger; what the old table held is let go.
func (r *Runtime) setRetable(ref, t mem.Ref) {
	old := r.setTable(ref)
	if old != 0 {
		r.m.WriteU32(t, value.PTFingerOff, r.m.ReadU32(old, value.PTFingerOff))
	}
	r.heap.SetInternal(uint32(ref), uint32(t))
	if old != 0 && old != t {
		r.releaseCell(old)
		r.leftBehind(old)
	}
}

// setLookup is set_lookkey: the entry holding key, or the empty entry that ends its probe.
func (r *Runtime) setLookup(ref mem.Ref, key Value, h uint64) (uint64, bool, error) {
	table, mask := r.setTable(ref), r.setMask(ref)
	i, perturb := h&mask, h
	for {
		probes := 0
		if i+linearProbes <= mask {
			probes = linearProbes
		}
		for j := i; ; j++ {
			k := r.entKey(table, j)
			eh := r.entHash(table, j)
			if k.Kind == 0 && eh == 0 {
				return j, false, nil
			}
			if eh == h && k.Kind != 0 {
				if k == key {
					return j, true, nil
				}
				eq, err := r.equalKeeping(uint32(table), k, key)
				if err != nil {
					return 0, false, err
				}
				if r.setTable(ref) != table || r.entKey(table, j) != k {
					// The comparison changed the set: search again, as CPython does.
					return r.setLookup(ref, key, h)
				}
				if eq {
					return j, true, nil
				}
			}
			if probes == 0 {
				break
			}
			probes--
		}
		perturb >>= 5
		i = (i*5 + 1 + perturb) & mask
	}
}

// setAddEntry is set_add_entry: an absent key goes to the last dummy its probe passed, else to the
// empty entry that ended it, and a table past 3/5 full is resized.
func (r *Runtime) setAddEntry(ref mem.Ref, key Value, h uint64) error {
	table, mask := r.setTable(ref), r.setMask(ref)
	i, perturb := h&mask, h
	free, haveFree := uint64(0), false
	for {
		probes := 0
		if i+linearProbes <= mask {
			probes = linearProbes
		}
		for j := i; ; j++ {
			k := r.entKey(table, j)
			eh := r.entHash(table, j)
			switch {
			case k.Kind == 0 && eh == 0:
				used, fill := r.setUsed(ref), r.setFill(ref)
				if haveFree {
					r.setEntry(table, free, key, h)
					r.setCounts(ref, used+1, fill)
					return nil
				}
				r.setEntry(table, j, key, h)
				r.setCounts(ref, used+1, fill+1)
				if uint64(fill+1)*5 < mask*3 {
					return nil
				}
				return r.setGrow(ref, used+1)
			case eh == h && k.Kind != 0:
				if k == key {
					return nil
				}
				eq, err := r.equal(k, key)
				if err != nil || eq {
					return err
				}
				if r.setTable(ref) != table || r.entKey(table, j) != k {
					return r.setAddEntry(ref, key, h)
				}
			case k.Kind == 0 && eh == dummyHash:
				free, haveFree = j, true
			}
			if probes == 0 {
				break
			}
			probes--
		}
		perturb >>= 5
		i = (i*5 + 1 + perturb) & mask
	}
}

// setGrow resizes the set ref, which holds used keys, as set_add_entry does once it is past 3/5 full.
func (r *Runtime) setGrow(ref mem.Ref, used int) error {
	if used > 50000 {
		return r.setResize(ref, used*2)
	}
	return r.setResize(ref, used*4)
}

// insertClean is set_insert_clean: key is known absent and the table holds no dummies.
func (r *Runtime) insertClean(table mem.Ref, mask uint64, key Value, h uint64) {
	i, perturb := h&mask, h
	for {
		if r.entKey(table, i).Kind == 0 {
			r.setEntry(table, i, key, h)
			return
		}
		if i+linearProbes <= mask {
			for j := i + 1; j <= i+linearProbes; j++ {
				if r.entKey(table, j).Kind == 0 {
					r.setEntry(table, j, key, h)
					return
				}
			}
		}
		perturb >>= 5
		i = (i*5 + 1 + perturb) & mask
	}
}

// setResize is set_table_resize: the smallest power of two above minused, live entries reinserted
// in table order.
func (r *Runtime) setResize(ref mem.Ref, minused int) error {
	size := setMinSize
	for size <= minused {
		size <<= 1
	}
	old, oldMask := r.setTable(ref), r.setMask(ref)
	if size == setMinSize && oldMask == setMinSize-1 && r.setFill(ref) == r.setUsed(ref) {
		return nil
	}
	t, err := r.newTable(size)
	if err != nil {
		return err
	}
	mask := uint64(size - 1)
	for i := uint64(0); i <= oldMask; i++ {
		if k := r.entKey(old, i); k.Kind != 0 {
			r.insertClean(t, mask, k, r.entHash(old, i))
		}
	}
	used := r.setUsed(ref)
	r.setRetable(ref, t)
	r.setCounts(ref, used, used)
	return nil
}

func (r *Runtime) setAdd(ref mem.Ref, key Value) error {
	h, err := r.hash(key)
	if err != nil {
		return err
	}
	return r.setAddEntry(ref, key, h)
}

func (r *Runtime) setContains(ref mem.Ref, key Value) (bool, error) {
	h, err := r.hash(key)
	if err != nil {
		return false, err
	}
	_, ok, err := r.setLookup(ref, key, h)
	return ok, err
}

// setDiscardEntry turns key's entry into a dummy, reporting whether it was there.
func (r *Runtime) setDiscardEntry(ref mem.Ref, key Value, h uint64) (bool, error) {
	i, ok, err := r.setLookup(ref, key, h)
	if !ok || err != nil {
		return false, err
	}
	r.setEntry(r.setTable(ref), i, Value{}, dummyHash)
	r.setCounts(ref, r.setUsed(ref)-1, r.setFill(ref))
	return true, nil
}

func (r *Runtime) setDiscard(ref mem.Ref, key Value) (bool, error) {
	h, err := r.hash(key)
	if err != nil {
		return false, err
	}
	return r.setDiscardEntry(ref, key, h)
}

// setNext is set_next: the first live entry at or after pos, and the position after it.
func (r *Runtime) setNext(ref mem.Ref, pos uint64) (Value, uint64, uint64, bool) {
	table, mask := r.setTable(ref), r.setMask(ref)
	for ; pos <= mask; pos++ {
		if k := r.entKey(table, pos); k.Kind != 0 {
			return k, r.entHash(table, pos), pos + 1, true
		}
	}
	return Value{}, 0, pos, false
}

type setEntryVal struct {
	key Value
	h   uint64
}

// setEntries lists the live entries in table order.
func (r *Runtime) setEntries(ref mem.Ref) []setEntryVal {
	out := make([]setEntryVal, 0, r.setUsed(ref))
	for pos := uint64(0); ; {
		k, h, next, ok := r.setNext(ref, pos)
		if !ok {
			return out
		}
		r.hold(k)
		out = append(out, setEntryVal{k, h})
		pos = next
	}
}

// setMerge is set_merge: other's entries into ref, copied verbatim or cleanly inserted when ref is
// empty, else added one by one.
func (r *Runtime) setMerge(ref, other mem.Ref) error {
	if ref == other || r.setUsed(other) == 0 {
		return nil
	}
	if uint64(r.setFill(ref)+r.setUsed(other))*5 >= r.setMask(ref)*3 {
		if err := r.setResize(ref, (r.setUsed(ref)+r.setUsed(other))*2); err != nil {
			return err
		}
	}
	if r.setFill(ref) == 0 {
		table, mask := r.setTable(ref), r.setMask(ref)
		ot, omask := r.setTable(other), r.setMask(other)
		verbatim := mask == omask && r.setFill(other) == r.setUsed(other)
		for i := uint64(0); i <= omask; i++ {
			k := r.entKey(ot, i)
			if k.Kind == 0 {
				continue
			}
			if verbatim {
				r.setEntry(table, i, k, r.entHash(ot, i))
			} else {
				r.insertClean(table, mask, k, r.entHash(ot, i))
			}
		}
		if verbatim {
			r.setCounts(ref, r.setUsed(other), r.setFill(other))
		} else {
			r.setCounts(ref, r.setUsed(other), r.setUsed(other))
		}
		return nil
	}
	for _, e := range r.setEntries(other) {
		if err := r.setAddEntry(ref, e.key, e.h); err != nil {
			return err
		}
	}
	return nil
}

// setUpdate is set_update_internal: from a set, a dict's keys (one resize first), or any iterable.
func (r *Runtime) setUpdate(ref mem.Ref, other Value) error {
	switch other.Kind {
	case model.KSet, model.KFrozenSet:
		return r.setMerge(ref, mem.Ref(other.Payload))
	case model.KDict:
		keys, _ := r.dictRecords(mem.Ref(other.Payload))
		if uint64(r.setFill(ref)+len(keys))*5 >= r.setMask(ref)*3 {
			if err := r.setResize(ref, (r.setUsed(ref)+len(keys))*2); err != nil {
				return err
			}
		}
		entries := r.dictEntries(mem.Ref(other.Payload))
		for e := 0; e < r.dictUsed(mem.Ref(other.Payload)); e++ {
			if k := r.recKey(entries, e); k.Kind != 0 {
				if err := r.setAddEntry(ref, k, r.recHash(entries, e)); err != nil {
					return err
				}
			}
		}
		return nil
	}
	it, err := r.getIter(other)
	if err != nil {
		return err
	}
	for {
		x, ok, err := r.next(it)
		if err != nil || !ok {
			return err
		}
		if err := r.setAdd(ref, x); err != nil {
			return err
		}
	}
}

// makeSet is make_new_set: a new set holding iterable's items.
func isAnySet(v Value) bool { return v.Kind == model.KSet || v.Kind == model.KFrozenSet }

// like gives a set operation's result the kind of its left operand, so frozenset ops make
// frozensets.
func like(so, res Value) Value {
	if so.Kind == model.KFrozenSet {
		res.Kind = model.KFrozenSet
	}
	return res
}

// frozensetHash is frozenset_hash: the active entries' shuffled hashes xored (the empty and dummy
// slots CPython also folds in cancel in pairs, leaving their parity, which it removes), the size,
// then a dispersal.
func (r *Runtime) frozensetHash(ref mem.Ref) uint64 {
	shuffle := func(h uint64) uint64 { return ((h ^ 89869747) ^ (h << 16)) * 3644798167 }
	var h uint64
	for _, e := range r.setEntries(ref) {
		h ^= shuffle(e.h)
	}
	h ^= uint64(r.setUsed(ref)+1) * 1927868237
	h ^= (h >> 11) ^ (h >> 25)
	h = h*69069 + 907133923
	if h == ^uint64(0) {
		h = 590923713
	}
	return h
}

func (r *Runtime) makeSet(iterable Value) (Value, error) {
	s, err := r.newSet()
	if err != nil || iterable.Kind == 0 {
		return s, err
	}
	return s, r.setUpdate(mem.Ref(s.Payload), iterable)
}

// constSet builds a constant set display of three or more items as CPython does: the display
// merges the frozenset constant of the items into an empty set.
func (r *Runtime) constSet(vals []Value) (Value, error) {
	frozen, err := r.constFrozenSet(vals)
	if err != nil {
		return Value{}, err
	}
	return r.makeSet(frozen)
}

// constFrozenSet builds a frozenset constant as CPython does: the compiler makes a frozenset of the
// items and rebuilds it from its own iteration order when it merges constants.
func (r *Runtime) constFrozenSet(vals []Value) (Value, error) {
	first, err := r.newSet()
	if err != nil {
		return Value{}, err
	}
	for _, v := range vals {
		if err := r.setAdd(mem.Ref(first.Payload), v); err != nil {
			return Value{}, err
		}
	}
	second, err := r.newSet()
	if err != nil {
		return Value{}, err
	}
	for _, e := range r.setEntries(mem.Ref(first.Payload)) {
		if err := r.setAddEntry(mem.Ref(second.Payload), e.key, e.h); err != nil {
			return Value{}, err
		}
	}
	second.Kind = model.KFrozenSet
	return second, nil
}

func (r *Runtime) setClear(ref mem.Ref) error {
	t, err := r.newTable(setMinSize)
	if err != nil {
		return err
	}
	r.setRetable(ref, t)
	return nil
}

// setSwap swaps the bodies of ref and other, as set_swap_bodies does for intersection_update.
func (r *Runtime) setSwap(ref, other mem.Ref) {
	a, b := r.setTable(ref), r.setTable(other)
	r.heap.SetInternal(uint32(ref), uint32(b))
	r.heap.SetInternal(uint32(other), uint32(a))
}

func (r *Runtime) setPop(ref mem.Ref) (Value, error) {
	if r.setUsed(ref) == 0 {
		msg, err := r.newStr("pop from an empty set")
		if err != nil {
			return Value{}, err
		}
		return Value{}, r.keyError(msg)
	}
	table, mask := r.setTable(ref), r.setMask(ref)
	i := uint64(r.m.ReadU32(table, value.PTFingerOff)) & mask
	for r.entKey(table, i).Kind == 0 {
		if i++; i > mask {
			i = 0
		}
	}
	k := r.entKey(table, i)
	r.setEntry(table, i, Value{}, dummyHash)
	r.setCounts(ref, r.setUsed(ref)-1, r.setFill(ref))
	r.m.WriteU32(table, value.PTFingerOff, uint32(i+1))
	return k, nil
}

// setIntersection is set_intersection: over the smaller of two sets, or over any iterable.
func (r *Runtime) setIntersection(so, other Value) (Value, error) {
	if so == other {
		return r.makeSet(so)
	}
	res, err := r.newSet()
	if err != nil {
		return Value{}, err
	}
	rref := mem.Ref(res.Payload)
	if isAnySet(other) {
		if r.setUsed(mem.Ref(other.Payload)) > r.setUsed(mem.Ref(so.Payload)) {
			so, other = other, so
		}
		for _, e := range r.setEntries(mem.Ref(other.Payload)) {
			_, ok, err := r.setLookup(mem.Ref(so.Payload), e.key, e.h)
			if err != nil {
				return Value{}, err
			}
			if ok {
				if err := r.setAddEntry(rref, e.key, e.h); err != nil {
					return Value{}, err
				}
			}
		}
		return res, nil
	}
	it, err := r.getIter(other)
	if err != nil {
		return Value{}, err
	}
	for {
		x, more, err := r.next(it)
		if err != nil || !more {
			return res, err
		}
		h, err := r.hash(x)
		if err != nil {
			return Value{}, err
		}
		_, ok, err := r.setLookup(mem.Ref(so.Payload), x, h)
		if err != nil {
			return Value{}, err
		}
		if ok {
			if err := r.setAddEntry(rref, x, h); err != nil {
				return Value{}, err
			}
			if r.setUsed(rref) >= r.setUsed(mem.Ref(so.Payload)) {
				return res, nil
			}
		}
	}
}

// setDifferenceUpdate is set_difference_update_internal.
func (r *Runtime) setDifferenceUpdate(so, other Value) error {
	ref := mem.Ref(so.Payload)
	if so == other {
		return r.setClear(ref)
	}
	if isAnySet(other) {
		if r.setUsed(mem.Ref(other.Payload))>>3 > r.setUsed(ref) {
			var err error
			if other, err = r.setIntersection(so, other); err != nil {
				return err
			}
		}
		for _, e := range r.setEntries(mem.Ref(other.Payload)) {
			if _, err := r.setDiscardEntry(ref, e.key, e.h); err != nil {
				return err
			}
		}
	} else {
		it, err := r.getIter(other)
		if err != nil {
			return err
		}
		for {
			x, ok, err := r.next(it)
			if err != nil {
				return err
			}
			if !ok {
				break
			}
			if _, err := r.setDiscard(ref, x); err != nil {
				return err
			}
		}
	}
	if uint64(r.setFill(ref)-r.setUsed(ref)) <= r.setMask(ref)/4 {
		return nil
	}
	if r.setUsed(ref) > 50000 {
		return r.setResize(ref, r.setUsed(ref)*2)
	}
	return r.setResize(ref, r.setUsed(ref)*4)
}

// setDifference is set_difference.
func (r *Runtime) setDifference(so, other Value) (Value, error) {
	var otherSize int
	switch other.Kind {
	case model.KSet, model.KFrozenSet:
		otherSize = r.setUsed(mem.Ref(other.Payload))
	case model.KDict:
		otherSize = r.dictLen(mem.Ref(other.Payload))
	default:
		otherSize = -1
	}
	if otherSize < 0 || r.setUsed(mem.Ref(so.Payload))>>2 > otherSize {
		res, err := r.makeSet(so)
		if err != nil {
			return Value{}, err
		}
		return res, r.setDifferenceUpdate(res, other)
	}
	res, err := r.newSet()
	if err != nil {
		return Value{}, err
	}
	for _, e := range r.setEntries(mem.Ref(so.Payload)) {
		var in bool
		if other.Kind == model.KDict {
			_, in, err = r.dictGet(mem.Ref(other.Payload), e.key)
		} else {
			_, in, err = r.setLookup(mem.Ref(other.Payload), e.key, e.h)
		}
		if err != nil {
			return Value{}, err
		}
		if !in {
			if err := r.setAddEntry(mem.Ref(res.Payload), e.key, e.h); err != nil {
				return Value{}, err
			}
		}
	}
	return res, nil
}

// setSymmetricUpdate is set_symmetric_difference_update. A dict or set operand is walked as it is
// now, as _PyDict_Next and set_next do: an __eq__ that empties it ends the walk. Each key counts
// until the instruction ends, as CPython increfs the key it holds.
func (r *Runtime) setSymmetricUpdate(so, other Value) error {
	ref := mem.Ref(so.Payload)
	if so == other {
		return r.setClear(ref)
	}
	switch other.Kind {
	case model.KDict:
		d := mem.Ref(other.Payload)
		for e := 0; e < r.dictUsed(d); e++ {
			k := r.recKey(r.dictEntries(d), e)
			if k.Kind == 0 {
				continue
			}
			r.hold(k)
			if err := r.setToggle(ref, setEntryVal{k, r.recHash(r.dictEntries(d), e)}); err != nil {
				return err
			}
		}
		return nil
	case model.KSet, model.KFrozenSet:
	default:
		tmp, err := r.makeSet(other)
		if err != nil {
			return err
		}
		other = r.held(tmp)
	}
	o := mem.Ref(other.Payload)
	for pos := uint64(0); ; {
		k, h, next, ok := r.setNext(o, pos)
		if !ok {
			return nil
		}
		r.hold(k)
		if err := r.setToggle(ref, setEntryVal{k, h}); err != nil {
			return err
		}
		pos = next
	}
}

// setToggle removes e from the set at ref, or adds it when it was not there.
func (r *Runtime) setToggle(ref mem.Ref, e setEntryVal) error {
	found, err := r.setDiscardEntry(ref, e.key, e.h)
	if err != nil || found {
		return err
	}
	return r.setAddEntry(ref, e.key, e.h)
}

func (r *Runtime) setSymmetric(so, other Value) (Value, error) {
	res, err := r.makeSet(other)
	if err != nil {
		return Value{}, err
	}
	return res, r.setSymmetricUpdate(res, so)
}

// setIsSubset is set_issubset.
func (r *Runtime) setIsSubset(so, other Value) (bool, error) {
	if !isAnySet(other) {
		tmp, err := r.setIntersection(so, other)
		if err != nil {
			return false, err
		}
		return r.setUsed(mem.Ref(tmp.Payload)) == r.setUsed(mem.Ref(so.Payload)), nil
	}
	if r.setUsed(mem.Ref(so.Payload)) > r.setUsed(mem.Ref(other.Payload)) {
		return false, nil
	}
	for _, e := range r.setEntries(mem.Ref(so.Payload)) {
		_, ok, err := r.setLookup(mem.Ref(other.Payload), e.key, e.h)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func (r *Runtime) setIsSuperset(so, other Value) (bool, error) {
	if isAnySet(other) {
		return r.setIsSubset(other, so)
	}
	it, err := r.getIter(other)
	if err != nil {
		return false, err
	}
	for {
		x, more, err := r.next(it)
		if err != nil || !more {
			return err == nil, err
		}
		if ok, err := r.setContains(mem.Ref(so.Payload), x); err != nil || !ok {
			return false, err
		}
	}
}

func (r *Runtime) setIsDisjoint(so, other Value) (bool, error) {
	if so == other {
		return r.setUsed(mem.Ref(so.Payload)) == 0, nil
	}
	if isAnySet(other) {
		if r.setUsed(mem.Ref(other.Payload)) > r.setUsed(mem.Ref(so.Payload)) {
			so, other = other, so
		}
		for _, e := range r.setEntries(mem.Ref(other.Payload)) {
			_, ok, err := r.setLookup(mem.Ref(so.Payload), e.key, e.h)
			if err != nil || ok {
				return false, err
			}
		}
		return true, nil
	}
	it, err := r.getIter(other)
	if err != nil {
		return false, err
	}
	for {
		x, more, err := r.next(it)
		if err != nil || !more {
			return err == nil, err
		}
		if ok, err := r.setContains(mem.Ref(so.Payload), x); err != nil || ok {
			return false, err
		}
	}
}

// setCompare is set_richcompare's ordering: subset and superset tests.
func (r *Runtime) setCompare(op string, a, b Value) (bool, error) {
	na, nb := r.setUsed(mem.Ref(a.Payload)), r.setUsed(mem.Ref(b.Payload))
	switch op {
	case "<=":
		return r.setIsSubset(a, b)
	case ">=":
		return r.setIsSuperset(a, b)
	case "<":
		if na >= nb {
			return false, nil
		}
		return r.setIsSubset(a, b)
	}
	if na <= nb {
		return false, nil
	}
	return r.setIsSuperset(a, b)
}

// setBinary is |, &, - and ^ on two sets, or in place when inPlace.
func (r *Runtime) setBinary(op string, a, b Value, inPlace bool) (Value, error) {
	res, err := r.setOp(op, a, b, inPlace)
	if err != nil || inPlace {
		return res, err
	}
	return like(a, res), nil
}

func (r *Runtime) setOp(op string, a, b Value, inPlace bool) (Value, error) {
	ref := mem.Ref(a.Payload)
	switch op {
	case "|":
		if inPlace {
			return a, r.setUpdate(ref, b)
		}
		res, err := r.makeSet(a)
		if err != nil || a == b {
			return res, err
		}
		return res, r.setUpdate(mem.Ref(res.Payload), b)
	case "&":
		res, err := r.setIntersection(a, b)
		if err != nil || !inPlace {
			return res, err
		}
		r.setSwap(ref, mem.Ref(res.Payload))
		return a, nil
	case "-":
		if inPlace {
			return a, r.setDifferenceUpdate(a, b)
		}
		return r.setDifference(a, b)
	}
	if inPlace {
		return a, r.setSymmetricUpdate(a, b)
	}
	return r.setSymmetric(a, b)
}
