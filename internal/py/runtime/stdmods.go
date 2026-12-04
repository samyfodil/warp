package runtime

import (
	"math/big"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// heapq, bisect, copy, random and time: docs/56 §7.20. Each ports CPython's algorithm, so the
// orders and the seeded random sequences match.

func (r *Runtime) less(a, b Value) (bool, error) { return r.compare(bytecode.OpPyLt, a, b) }

func (r *Runtime) heapArg(v Value) (mem.Ref, error) {
	if v.Kind != model.KList {
		return 0, raise("TypeError", "heap argument must be a list")
	}
	return mem.Ref(v.Payload), nil
}

// siftDown and siftUp are heapq's _siftdown and _siftup.
func (r *Runtime) siftDown(h mem.Ref, start, pos int) error {
	item := r.listAt(h, pos)
	for pos > start {
		parentPos := (pos - 1) >> 1
		parent := r.listAt(h, parentPos)
		lt, err := r.less(item, parent)
		if err != nil {
			return err
		}
		if !lt {
			break
		}
		r.listSet(h, pos, parent)
		pos = parentPos
	}
	r.listSet(h, pos, item)
	return nil
}

func (r *Runtime) siftUp(h mem.Ref, pos int) error {
	end, start, item := r.listLen(h), pos, r.listAt(h, pos)
	child := 2*pos + 1
	for child < end {
		if right := child + 1; right < end {
			lt, err := r.less(r.listAt(h, child), r.listAt(h, right))
			if err != nil {
				return err
			}
			if !lt {
				child = right
			}
		}
		r.listSet(h, pos, r.listAt(h, child))
		pos = child
		child = 2*pos + 1
	}
	r.listSet(h, pos, item)
	return r.siftDown(h, start, pos)
}

// bisect is bisect_left (left) or bisect_right over a sequence, comparing key(a[mid]) when key is
// set. lo, hi and key are zero Values when not given.
func (r *Runtime) bisect(a, x, lov, hv, key Value, left bool) (int, error) {
	lo, hi := 0, -1
	if lov.Kind != 0 {
		var err error
		if lo, err = r.clinicSsize(lov); err != nil {
			return 0, err
		}
	}
	if hv.Kind != 0 && hv.Kind != model.KNone {
		// _Py_convert_optional_to_ssize_t.
		if !r.indexable(hv) {
			return 0, raise("TypeError", "argument should be integer or None, not '%s'", r.typeName(hv))
		}
		iv, err := r.toIndex(hv)
		if err != nil {
			return 0, err
		}
		b := r.bigOf(iv)
		if !b.IsInt64() {
			return 0, raise("OverflowError", "cannot fit 'int' into an index-sized integer")
		}
		hi = int(b.Int64())
	}
	if lo < 0 {
		return 0, raise("ValueError", "lo must be non-negative")
	}
	if hi < 0 {
		n, err := r.length(a)
		if err != nil {
			return 0, err
		}
		hi = n
	}
	for lo < hi {
		// The unsigned sum cannot overflow: lo and hi are both non-negative.
		mid := int((uint64(lo) + uint64(hi)) / 2)
		v, err := r.getItem(a, Int(int64(mid)))
		if err != nil {
			return 0, err
		}
		if key.Kind != 0 && key.Kind != model.KNone {
			if v, err = r.call(key, []Value{v}); err != nil {
				return 0, err
			}
		}
		var lt bool
		if left {
			lt, err = r.less(v, x)
		} else {
			lt, err = r.less(x, v)
		}
		if err != nil {
			return 0, err
		}
		switch {
		case left && lt, !left && !lt:
			lo = mid + 1
		default:
			hi = mid
		}
	}
	return lo, nil
}

// shallowCopy is copy.copy.
func (r *Runtime) shallowCopy(x Value) (Value, error) {
	switch x.Kind {
	case model.KList:
		xs, err := r.items(x)
		if err != nil {
			return Value{}, err
		}
		return r.newList(append([]Value(nil), xs...))
	case model.KDict:
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		return d, r.update(mem.Ref(d.Payload), x)
	case model.KSet:
		return r.makeSet(x)
	case model.KByteArray:
		return r.newByteArray(r.bytesOf(x))
	case model.KObj:
		if fn, ok := r.special(x, "__copy__"); ok {
			return r.callSpecial(fn, x)
		}
		return r.copyInstance(x, nil)
	}
	return x, nil
}

// copyInstance makes a new instance of x's class without running __init__, its dict a copy of x's
// (each value deep-copied through memo when memo is set).
func (r *Runtime) copyInstance(x Value, memo map[Value]Value) (Value, error) {
	inst, err := r.newInstance(r.classOf(x), r.instBase(mem.Ref(x.Payload)))
	if err != nil {
		return Value{}, err
	}
	if memo != nil {
		memo[x] = inst
	}
	// The slot values, as copyreg's slot state carries them.
	if from, err := r.slotsCell(x, false); err != nil {
		return Value{}, err
	} else if from != 0 {
		to, err := r.slotsCell(inst, true)
		if err != nil {
			return Value{}, err
		}
		for i := range min(r.tupleLen(from), r.tupleLen(to)) {
			v := r.elemAt(from, i)
			if memo != nil && !v.IsMissing() {
				if v, err = r.deepCopy(v, memo); err != nil {
					return Value{}, err
				}
			}
			r.setElem(to, i, v)
		}
	}
	src, ok, _ := r.instDict(x, false)
	if !ok {
		return inst, nil
	}
	dst, _, err := r.instDict(inst, true)
	if err != nil {
		return Value{}, err
	}
	keys, vals := r.dictRecords(src)
	for i, k := range keys {
		v := vals[i]
		if memo != nil {
			if v, err = r.deepCopy(v, memo); err != nil {
				return Value{}, err
			}
		}
		if err := r.dictSet(dst, k, v); err != nil {
			return Value{}, err
		}
	}
	return inst, nil
}

// deepCopy is copy.deepcopy, memo mapping each copied value to its copy so shared and cyclic
// structure is copied once.
func (r *Runtime) deepCopy(x Value, memo map[Value]Value) (Value, error) {
	if c, ok := memo[x]; ok {
		return c, nil
	}
	switch x.Kind {
	case model.KList:
		out, err := r.newList(nil)
		if err != nil {
			return Value{}, err
		}
		memo[x] = out
		xs, err := r.items(x)
		if err != nil {
			return Value{}, err
		}
		for _, v := range xs {
			c, err := r.deepCopy(v, memo)
			if err != nil {
				return Value{}, err
			}
			if err := r.listAppend(mem.Ref(out.Payload), c); err != nil {
				return Value{}, err
			}
		}
		return out, nil
	case model.KTuple:
		xs, err := r.items(x)
		if err != nil {
			return Value{}, err
		}
		same := true
		cs := make([]Value, len(xs))
		for i, v := range xs {
			if cs[i], err = r.deepCopy(v, memo); err != nil {
				return Value{}, err
			}
			same = same && cs[i] == v
		}
		if c, ok := memo[x]; ok {
			return c, nil
		}
		if same {
			return x, nil
		}
		t, err := r.newTuple(cs)
		memo[x] = t
		return t, err
	case model.KDict:
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		memo[x] = d
		keys, vals := r.dictRecords(mem.Ref(x.Payload))
		for i, k := range keys {
			kc, err := r.deepCopy(k, memo)
			if err != nil {
				return Value{}, err
			}
			vc, err := r.deepCopy(vals[i], memo)
			if err != nil {
				return Value{}, err
			}
			if err := r.dictSet(mem.Ref(d.Payload), kc, vc); err != nil {
				return Value{}, err
			}
		}
		return d, nil
	case model.KSet, model.KFrozenSet:
		s, err := r.newSet()
		if err != nil {
			return Value{}, err
		}
		s = like(x, s)
		memo[x] = s
		for _, e := range r.setEntries(mem.Ref(x.Payload)) {
			c, err := r.deepCopy(e.key, memo)
			if err != nil {
				return Value{}, err
			}
			if err := r.setAdd(mem.Ref(s.Payload), c); err != nil {
				return Value{}, err
			}
		}
		return s, nil
	case model.KByteArray:
		c, err := r.newByteArray(r.bytesOf(x))
		memo[x] = c
		return c, err
	case model.KObj:
		if fn, ok := r.special(x, "__deepcopy__"); ok {
			d, err := r.newDict()
			if err != nil {
				return Value{}, err
			}
			c, err := r.callSpecial(fn, x, d)
			memo[x] = c
			return c, err
		}
		return r.copyInstance(x, memo)
	}
	return x, nil
}

// mt19937 is CPython's _random generator: the Mersenne Twister with its init_by_array seeding.
// Its state lives in the arena (docs/56 §7.44): an elements cell (the shared array layout) of 625
// int slots, the 624 words and then the index.
type mt19937 struct {
	h   *heap.Heap
	ref uint32
}

const mtSlots = 625

func (g *mt19937) at(i int) uint32 { return uint32(g.h.RawSlot(g.ref, uint32(i)).Payload) }
func (g *mt19937) put(i int, v uint32) {
	g.h.WriteCellValue(g.ref, value.ElemSlotsOff+value.ElemSlotSize*i, value.Value{Kind: model.KInt, Payload: uint64(v)})
}
func (g *mt19937) getIdx() int  { return int(g.at(624)) }
func (g *mt19937) setIdx(i int) { g.put(624, uint32(i)) }

func (g *mt19937) initGenrand(s uint32) {
	g.put(0, s)
	for i := 1; i < 624; i++ {
		g.put(i, 1812433253*(g.at(i-1)^(g.at(i-1)>>30))+uint32(i))
	}
	g.setIdx(624)
}

func (g *mt19937) initByArray(key []uint32) {
	g.initGenrand(19650218)
	i, j := 1, 0
	for k := max(624, len(key)); k > 0; k-- {
		g.put(i, (g.at(i)^((g.at(i-1)^(g.at(i-1)>>30))*1664525))+key[j]+uint32(j))
		i++
		j++
		if i >= 624 {
			g.put(0, g.at(623))
			i = 1
		}
		if j >= len(key) {
			j = 0
		}
	}
	for k := 623; k > 0; k-- {
		g.put(i, (g.at(i)^((g.at(i-1)^(g.at(i-1)>>30))*1566083941))-uint32(i))
		i++
		if i >= 624 {
			g.put(0, g.at(623))
			i = 1
		}
	}
	g.put(0, 0x80000000)
}

func (g *mt19937) uint32() uint32 {
	if g.getIdx() >= 624 {
		for k := 0; k < 624; k++ {
			y := g.at(k)&0x80000000 | g.at((k+1)%624)&0x7fffffff
			v := g.at((k+397)%624) ^ y>>1
			if y&1 != 0 {
				v ^= 0x9908b0df
			}
			g.put(k, v)
		}
		g.setIdx(0)
	}
	y := g.at(g.getIdx())
	g.setIdx(g.getIdx() + 1)
	y ^= y >> 11
	y ^= y << 7 & 0x9d2c5680
	y ^= y << 15 & 0xefc60000
	return y ^ y>>18
}

func (g *mt19937) random() float64 {
	a, b := g.uint32()>>5, g.uint32()>>6
	return (float64(a)*67108864 + float64(b)) * (1.0 / 9007199254740992.0)
}

// seedBig seeds from a non-negative integer's 32-bit words, least significant first.
func (g *mt19937) seedBig(n *big.Int) {
	var key []uint32
	for _, w := range n.Bits() {
		key = append(key, uint32(w))
		if bigWordBits == 64 {
			key = append(key, uint32(uint64(w)>>32))
		}
	}
	for len(key) > 1 && key[len(key)-1] == 0 {
		key = key[:len(key)-1]
	}
	if len(key) == 0 {
		key = []uint32{0}
	}
	g.initByArray(key)
}

const bigWordBits = 32 << (^big.Word(0) >> 63)

func (r *Runtime) intOf(v Value) *big.Int {
	if v.Kind == value.KindBigInt {
		return r.bigOf(v)
	}
	return big.NewInt(int64(v.Payload))
}

func floorDiv(a, b *big.Int) *big.Int {
	q, m := new(big.Int).DivMod(a, b, new(big.Int))
	if m.Sign() != 0 && b.Sign() < 0 {
		q.Add(q, big.NewInt(1))
	}
	return q
}

// _heapq and _bisect are the accelerators CPython's heapq.py and bisect.py use when present
// (docs/56 §7.62).
func init() {
	spec("_heapq").accelerator = true
	spec("_bisect").accelerator = true
	heap := func(name string, n int, fn func(r *Runtime, h mem.Ref, args []Value) (Value, error)) {
		modFn("_heapq", name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, n, n); err != nil {
				return Value{}, err
			}
			h, err := r.heapArg(args[0])
			if err != nil {
				return Value{}, err
			}
			return fn(r, h, args[1:])
		})
	}
	heap("heappush", 2, func(r *Runtime, h mem.Ref, args []Value) (Value, error) {
		if err := r.listAppend(h, args[0]); err != nil {
			return Value{}, err
		}
		return None, r.siftDown(h, 0, r.listLen(h)-1)
	})
	heap("heappop", 1, func(r *Runtime, h mem.Ref, args []Value) (Value, error) {
		n := r.listLen(h)
		if n == 0 {
			return Value{}, raise("IndexError", "index out of range")
		}
		last := r.listAt(h, n-1)
		if err := r.listDelete(h, n-1, n); err != nil {
			return Value{}, err
		}
		if n == 1 {
			return last, nil
		}
		top := r.listAt(h, 0)
		r.listSet(h, 0, last)
		return top, r.siftUp(h, 0)
	})
	heap("heapreplace", 2, func(r *Runtime, h mem.Ref, args []Value) (Value, error) {
		if r.listLen(h) == 0 {
			return Value{}, raise("IndexError", "index out of range")
		}
		top := r.listAt(h, 0)
		r.listSet(h, 0, args[0])
		return top, r.siftUp(h, 0)
	})
	heap("heappushpop", 2, func(r *Runtime, h mem.Ref, args []Value) (Value, error) {
		item := args[0]
		if r.listLen(h) > 0 {
			lt, err := r.less(r.listAt(h, 0), item)
			if err != nil {
				return Value{}, err
			}
			if lt {
				top := r.listAt(h, 0)
				r.listSet(h, 0, item)
				return top, r.siftUp(h, 0)
			}
		}
		return item, nil
	})
	heap("heapify", 1, func(r *Runtime, h mem.Ref, args []Value) (Value, error) {
		for i := r.listLen(h)/2 - 1; i >= 0; i-- {
			if err := r.siftUp(h, i); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})
	bisectFn := func(name string, impl func(r *Runtime, a []Value) (Value, error)) {
		p := &clinicParser{name, 0, []string{"a", "x", "lo", "hi", "key"}}
		kwImpl := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			a, err := p.unpack(args, kwn, kwv, 2, 4)
			if err != nil {
				return Value{}, err
			}
			return impl(r, a)
		}
		id := modFn("_bisect", name, func(r *Runtime, args []Value) (Value, error) { return kwImpl(r, args, nil, nil) })
		builtins[id].kw = kwImpl
	}
	for _, name := range []string{"bisect_left", "bisect_right"} {
		left := name == "bisect_left"
		bisectFn(name, func(r *Runtime, a []Value) (Value, error) {
			i, err := r.bisect(a[0], a[1], a[2], a[3], a[4], left)
			return Int(int64(i)), err
		})
	}
	for _, name := range []string{"insort_left", "insort_right"} {
		left := name == "insort_left"
		bisectFn(name, func(r *Runtime, a []Value) (Value, error) {
			args := a[:2]
			x, probe := a[1], a[1]
			if key := a[4]; key.Kind != 0 && key.Kind != model.KNone {
				k, err := r.call(key, []Value{x})
				if err != nil {
					return Value{}, err
				}
				probe = k
			}
			i, err := r.bisect(a[0], probe, a[2], a[3], a[4], left)
			if err != nil {
				return Value{}, err
			}
			if args[0].Kind == model.KList {
				return None, r.listInsert(mem.Ref(args[0].Payload), i, x)
			}
			fn, self, err := r.loadMethod(args[0], "insert")
			if err != nil {
				return Value{}, err
			}
			call := []Value{Int(int64(i)), x}
			if self.Kind != 0 {
				call = append([]Value{self}, call...)
			}
			_, err = r.call(fn, call)
			return None, err
		})
	}

}

// bytesOrStr is a str's UTF-8 or a bytes-like object's bytes.
func (r *Runtime) bytesOrStr(v Value) string {
	if v.Kind == value.KindString {
		return r.m.ReadString(mem.Ref(v.Payload))
	}
	return r.bytesOf(v)
}
