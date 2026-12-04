package runtime

import (
	"fmt"
	"math/bits"
	"math/rand"
	"slices"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// keysModel is CPython 3.12.3's dict key-table state machine, ported line by line from
// Objects/dictobject.c: the keys object's log size, kind, dk_nentries and dk_usable, ma_used, and the
// key each entry slot holds (-1 for a hole).
type keysModel struct {
	log      uint8
	general  bool
	empty    bool
	nentries int
	usable   int
	used     int
	slots    []int
}

func modelIsStr(id int) bool { return id%3 == 0 }

// modelNew is a dict of Py_EMPTY_KEYS, whose dk_log2_size is 0; log is what warp's table of it has.
func modelNew() *keysModel { return &keysModel{log: 3, empty: true} }

// newKeys is new_keys_object.
func (m *keysModel) newKeys(log uint8, unicode bool) {
	m.log, m.general, m.empty = log, !unicode, false
	m.usable = int(usableFraction(1 << log))
	m.nentries = 0
	m.slots = nil
}

// resize is dictresize.
func (m *keysModel) resize(log uint8, unicode bool) {
	if m.general {
		unicode = false
	}
	var live []int
	for _, s := range m.slots {
		if s >= 0 {
			live = append(live, s)
		}
	}
	m.newKeys(log, unicode)
	m.slots = live
	m.nentries = len(live)
	m.usable -= len(live)
}

func (m *keysModel) insertionResize(unicode bool) { m.resize(calcLog2(m.used*3), unicode) }

func (m *keysModel) find(id int) int {
	for i, s := range m.slots {
		if s == id {
			return i
		}
	}
	return -1
}

func (m *keysModel) appendKey(id int) {
	m.slots = append(m.slots, id)
	m.nentries++
	m.usable--
	m.used++
}

// insert is PyDict_SetItem: insert_to_emptydict or insertdict.
func (m *keysModel) insert(id int) {
	if m.empty {
		m.newKeys(3, modelIsStr(id))
		m.appendKey(id)
		return
	}
	if !m.general && !modelIsStr(id) {
		m.insertionResize(false)
	}
	if m.find(id) >= 0 {
		return
	}
	if m.usable <= 0 {
		m.insertionResize(true)
	}
	m.appendKey(id)
}

func (m *keysModel) remove(id int) bool {
	i := m.find(id)
	if i < 0 {
		return false
	}
	m.slots[i] = -1
	m.used--
	return true
}

// popitem is dict_popitem_impl.
func (m *keysModel) popitem() int {
	if m.used == 0 {
		return -1
	}
	i := m.nentries - 1
	for m.slots[i] < 0 {
		i--
	}
	id := m.slots[i]
	m.slots = m.slots[:i]
	m.nentries = i
	m.used--
	return id
}

func (m *keysModel) clone() *keysModel {
	c := *m
	c.slots = slices.Clone(m.slots)
	return &c
}

// merge is dict_merge of dict o into m.
func (m *keysModel) merge(o *keysModel) {
	if o == m || o.used == 0 {
		return
	}
	if m.used == 0 && o.used == o.nentries && (o.log == 3 || int(usableFraction(1<<o.log/2)) < o.used) {
		*m = *o.clone()
		return
	}
	size := 1
	if !m.empty {
		size = 1 << m.log
	}
	if int(usableFraction(uint32(size))) < o.used {
		m.resize(estimateLog2(m.used+o.used), !o.general)
	}
	for _, s := range slices.Clone(o.slots) {
		if s >= 0 {
			m.insert(s)
		}
	}
}

// copy is PyDict_Copy.
func (m *keysModel) copy() *keysModel {
	if m.used == 0 {
		return modelNew()
	}
	if m.used >= m.nentries*2/3 {
		return m.clone()
	}
	c := modelNew()
	c.merge(m)
	return c
}

// setdefault is PyDict_SetDefault.
func (m *keysModel) setdefault(id int) {
	if m.empty {
		m.newKeys(3, modelIsStr(id))
		m.appendKey(id)
		return
	}
	if !m.general && !modelIsStr(id) {
		m.insertionResize(false)
	}
	if m.find(id) >= 0 {
		return
	}
	if m.usable <= 0 {
		m.insertionResize(true)
	}
	m.appendKey(id)
}

// fromkeys is _PyDict_FromKeys of an exact dict.
func (m *keysModel) fromkeys() *keysModel {
	d := modelNew()
	d.resize(estimateLog2(m.used), !m.general)
	for _, s := range m.slots {
		if s >= 0 {
			d.insert(s)
		}
	}
	return d
}

func dictModelRuntime(t *testing.T) *Runtime {
	t.Helper()
	art, err := compiler.Compile("pass\n", "model.py")
	if err != nil {
		t.Fatal(err)
	}
	var out progOut
	r, err := New(art, Options{MemCap: 1 << 30, Out: &out, NoNative: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	return r
}

// TestDictKeysModel drives dicts through random insert, delete, pop, popitem, clear, copy, update,
// setdefault and fromkeys sequences of int and str keys, and after every step compares each dict's
// table with the model: log size, kind, the empty keys, dk_nentries, dk_usable, ma_used,
// __sizeof__, the key at every entry index, and that every chain runs from its newest entry down.
func TestDictKeysModel(t *testing.T) {
	r := dictModelRuntime(t)
	keys := map[int]Value{}
	key := func(id int) Value {
		if !modelIsStr(id) {
			return Int(int64(id))
		}
		if k, ok := keys[id]; ok {
			return k
		}
		k, err := r.newStr(fmt.Sprintf("s%d", id))
		if err != nil {
			t.Fatal(err)
		}
		r.hold(k)
		keys[id] = k
		return k
	}
	idOf := func(k Value) int {
		if k.Kind == model.KInt {
			return int(int64(k.Payload))
		}
		var id int
		fmt.Sscanf(r.m.ReadString(mem.Ref(k.Payload)), "s%d", &id)
		return id
	}
	check := func(seq, step int, op string, d Value, m *keysModel) {
		t.Helper()
		ref := mem.Ref(d.Payload)
		st := r.dictEntries(ref)
		meta := r.keysMeta(st)
		b := r.m.ReadU32(st, value.HTBucketCntOff)
		got := fmt.Sprintf("log %d general %v empty %v nentries %d usable %d used %d",
			bits.TrailingZeros32(b), meta&value.PyKeysGeneral != 0, meta&value.PyKeysEmpty != 0,
			r.m.ReadU32(st, value.HTUsedOff), r.keysUsable(st), r.m.ReadU32(st, value.HTSizeOff))
		want := fmt.Sprintf("log %d general %v empty %v nentries %d usable %d used %d",
			m.log, m.general, m.empty, m.nentries, m.usable, m.used)
		var gs []int
		for i := range int(r.m.ReadU32(st, value.HTUsedOff)) {
			if k := r.recKey(st, i); k.Kind == 0 {
				gs = append(gs, -1)
			} else {
				gs = append(gs, idOf(k))
			}
		}
		if got != want || !slices.Equal(gs, m.slots) && (len(gs) > 0 || len(m.slots) > 0) {
			t.Fatalf("seq %d step %d %s:\n got %s %v\nwant %s %v", seq, step, op, got, gs, want, m.slots)
		}
		size, _ := r.dictSizeof(ref)
		wantSize := 48
		if !m.empty {
			wantSize += keysSize(m.log, m.general)
		}
		if size != wantSize {
			t.Fatalf("seq %d step %d %s: __sizeof__ %d, want %d", seq, step, op, size, wantSize)
		}
		g := r.heap.HtGeometry(uint32(st))
		for bk := range g.BucketCount {
			prev := uint32(value.HTEmpty)
			for i := r.heap.HtBucket(g.Ref, bk); i != value.HTEmpty; i = r.heap.HtChain(g.Ref, g.ChainsBase, i) {
				if i >= r.m.ReadU32(st, value.HTUsedOff) || prev != value.HTEmpty && i >= prev {
					t.Fatalf("seq %d step %d %s: bucket %d chain not newest first at %d", seq, step, op, bk, i)
				}
				prev = i
			}
		}
	}
	call := func(d Value, name string, args ...Value) Value {
		t.Helper()
		v, err := r.callMethod(d, name, args...)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		r.hold(v)
		return v
	}
	rng := rand.New(rand.NewSource(1))
	for seq := range 2000 {
		mark := len(r.roots)
		type pair struct {
			d Value
			m *keysModel
		}
		d, err := r.newDict()
		if err != nil {
			t.Fatal(err)
		}
		ds := []pair{{d, modelNew()}}
		span := 4 + rng.Intn(40)
		for step := range 40 {
			p := &ds[rng.Intn(len(ds))]
			id := rng.Intn(span)
			var op string
			switch c := rng.Intn(20); {
			case c < 8:
				op = "insert"
				if err := r.dictSet(mem.Ref(p.d.Payload), key(id), Int(1)); err != nil {
					t.Fatal(err)
				}
				p.m.insert(id)
			case c < 11:
				op = "delete"
				ok, err := r.dictDelete(mem.Ref(p.d.Payload), key(id))
				if err != nil {
					t.Fatal(err)
				}
				if ok != p.m.remove(id) {
					t.Fatalf("seq %d step %d: delete %d found %v", seq, step, id, ok)
				}
			case c < 13:
				op = "popitem"
				if p.m.used == 0 {
					continue
				}
				tu := call(p.d, "popitem")
				if got, want := idOf(r.tupleItems(tu)[0]), p.m.popitem(); got != want {
					t.Fatalf("seq %d step %d: popitem %d, want %d", seq, step, got, want)
				}
			case c < 14:
				op = "clear"
				call(p.d, "clear")
				*p.m = *modelNew()
			case c < 15:
				op = "copy"
				ds = append(ds, pair{call(p.d, "copy"), p.m.copy()})
				p = &ds[len(ds)-1]
			case c < 17:
				op = "update"
				o := ds[rng.Intn(len(ds))]
				call(p.d, "update", o.d)
				p.m.merge(o.m)
			case c < 19:
				op = "setdefault"
				call(p.d, "setdefault", key(id))
				p.m.setdefault(id)
			default:
				op = "fromkeys"
				o := ds[rng.Intn(len(ds))]
				ds = append(ds, pair{call(typeValue(tyDict), "fromkeys", o.d), o.m.fromkeys()})
				p = &ds[len(ds)-1]
			}
			check(seq, step, op, p.d, p.m)
		}
		r.dropRoots(mark)
	}
}
