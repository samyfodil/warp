package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// sortRun is a sort between taking the items (sortOpen) and putting them back (sortClose): list.sort
// empties its list meanwhile (list_sort_impl), so what a key or a comparison adds is dropped and any
// growth is "list modified during sort".
type sortRun struct {
	sorted bool
	ref    mem.Ref // list.sort's list
	orig   mem.Ref // its items, pinned and holed while it sorts
	empty  uint32  // the storage it holds meanwhile
	xs     []Value
	mark   int // the roots the sort drops when it ends
	n      int
}

// sortOpen takes the items of x: a list's (list.sort) or an iterable's (sorted), held.
func (r *Runtime) sortOpen(x Value, sorted bool) (*sortRun, error) {
	items, err := r.items(x)
	if err != nil {
		return nil, err
	}
	run := &sortRun{sorted: sorted, xs: slices.Clone(items), n: len(items)}
	r.hold(run.xs...)
	run.mark = len(r.roots)
	if sorted {
		return run, nil
	}
	run.ref = mem.Ref(x.Payload)
	empty, err := r.heap.NewStorage(0, 0, value.ElemFmtHoley)
	if err != nil {
		r.dropRoots(run.mark - len(run.xs))
		return nil, err
	}
	run.orig, run.empty = r.listItems(run.ref), empty
	for i := range run.xs {
		r.setElem(run.orig, i, value.Hole)
	}
	r.m.Pin(run.orig)
	r.heap.SetInternal(uint32(run.ref), empty)
	return run, nil
}

// sortClose ends the sort of run with items, the order they are in, and err: the roots the sort
// held let go of (the keys die before the list is put back, as list_sort_impl frees them), the
// deaths due run, and the items go into a new list or back into the list, which is a list modified
// during sort when it changed meanwhile. An err is returned once the list is back.
func (r *Runtime) sortClose(run *sortRun, items []Value, err error) (Value, error) {
	r.dropRoots(run.mark)
	r.deathPointWith(err)
	if run.sorted {
		if err != nil {
			return Value{}, err
		}
		return r.newList(items)
	}
	cur := r.listItems(run.ref)
	modified := cur != mem.Ref(run.empty) || r.listLen(run.ref) != 0
	r.heap.SetInternal(uint32(run.ref), uint32(run.orig))
	r.m.Unpin(run.orig)
	r.releaseCell(cur)
	r.leftBehind(cur)
	for i, x := range items {
		r.listSet(run.ref, i, x)
	}
	if err != nil {
		return Value{}, err
	}
	if modified {
		return Value{}, raise("ValueError", "list modified during sort")
	}
	return None, nil
}

// A sortArrays is the work of a sort in Go as the machine code keeps it (jitcore's py_sort.go): the
// values and their keys (none when the values are the keys) in an array to merge from and one to merge
// into, each slot owning its item, a slot an item moved out of a hole.
type sortArrays struct {
	va, ka, vb, kb []Value
	par            int
}

var sortHole = Value{Kind: value.KindMissing, Payload: 0}

func newSortArrays(vals, keys []Value) *sortArrays {
	n := len(vals)
	s := &sortArrays{va: vals, vb: slices.Repeat([]Value{sortHole}, n)}
	if keys != nil {
		s.ka, s.kb = keys, slices.Repeat([]Value{sortHole}, n)
	}
	return s
}

// mergePasses sorts s stably, bottom up: arrays of 1, 2, 4, ... items merged pass by pass, the
// right item first when its key is less than the left's.
func (r *Runtime) mergePasses(s *sortArrays, less func(a, b Value) (bool, error)) error {
	n := len(s.va)
	for width := 1; width < n; width <<= 1 {
		fromV, intoV, fromK, intoK := s.va, s.vb, s.ka, s.kb
		if s.par != 0 {
			fromV, intoV, fromK, intoK = s.vb, s.va, s.kb, s.ka
		}
		keyOf := fromV
		if s.ka != nil {
			keyOf = fromK
		}
		move := func(from, to int) {
			intoV[to], fromV[from] = fromV[from], sortHole
			if s.ka != nil {
				intoK[to], fromK[from] = fromK[from], sortHole
			}
		}
		for lo := 0; lo < n; lo += 2 * width {
			mid, hi := min(lo+width, n), min(lo+2*width, n)
			i, j, k := lo, mid, lo
			for i < mid && j < hi {
				lt, err := less(keyOf[j], keyOf[i])
				if err != nil {
					return err
				}
				if lt {
					move(j, k)
					j++
				} else {
					move(i, k)
					i++
				}
				k++
			}
			for ; i < mid; i, k = i+1, k+1 {
				move(i, k)
			}
			for ; j < hi; j, k = j+1, k+1 {
				move(j, k)
			}
		}
		s.par ^= 1
	}
	return nil
}

// result is the sorted values; left is the values still in either array, in the order the sort
// puts them back after an error.
func (s *sortArrays) result() []Value {
	if s.par != 0 {
		return s.vb
	}
	return s.va
}

func (s *sortArrays) left() []Value {
	var out []Value
	for _, v := range s.va {
		if v.Kind != value.KindMissing {
			out = append(out, v)
		}
	}
	for _, v := range s.vb {
		if v.Kind != value.KindMissing {
			out = append(out, v)
		}
	}
	return out
}

// sortGo is list.sort (sorted false) and sorted (true) of x by key (None for none), reversed or not.
func (r *Runtime) sortGo(x, key Value, reverse, sorted bool) (Value, error) {
	run, err := r.sortOpen(x, sorted)
	if err != nil {
		return Value{}, err
	}
	s := newSortArrays(slices.Clone(run.xs), nil)
	if key.Kind != model.KNone && key.Kind != model.KUnbound {
		s.ka = make([]Value, run.n)
		s.kb = slices.Repeat([]Value{sortHole}, run.n)
		for i, v := range s.va {
			k, err := r.call(key, []Value{v})
			if err != nil {
				return r.sortClose(run, s.left(), err)
			}
			r.hold(k)
			s.ka[i] = k
		}
	}
	if reverse {
		slices.Reverse(s.va)
		slices.Reverse(s.ka)
	}
	mark := len(r.roots)
	err = r.mergePasses(s, func(a, b Value) (bool, error) {
		lt, err := r.less(a, b)
		// A collection there would take the exception, which nothing counts: sortClose's safe
		// point keeps it alive.
		if err == nil {
			r.loopPoint(mark)
		}
		return lt, err
	})
	if err != nil {
		return r.sortClose(run, s.left(), err)
	}
	items := slices.Clone(s.result())
	if reverse {
		slices.Reverse(items)
	}
	return r.sortClose(run, items, nil)
}
