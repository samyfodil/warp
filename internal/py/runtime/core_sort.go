//go:build amd64 || arm64

package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The sorts with keywords, whose machine code takes x, key and reverse (a bool) as arguments.

func listSortKwFn(r *Runtime, args []Value) (Value, error) {
	return r.core(jitcore.GenPyListSortKw, args)
}

func sortedKwFn(r *Runtime, args []Value) (Value, error) { return r.core(jitcore.GenPySortedKw, args) }

// The scratch list of a sort (py_sort.go): sortCtrl words of progress, then the values and keys, each
// twice.
const (
	sortCtrl = 16
	sortPar  = 1
)

// coreRun is what a core builtin's Go entry holds across its callbacks, to let go of when it ends.
type coreRun struct {
	sort    *sortRun
	scratch mem.Ref
}

// sortBegin is CallSortBegin: the scratch list of the sort of x.
func (r *Runtime) sortBegin(run *coreRun, x Value, sorted bool) (Value, error) {
	s, err := r.sortOpen(x, sorted)
	if err != nil {
		return Value{}, err
	}
	vals := make([]Value, sortCtrl+4*s.n)
	for i := range vals {
		vals[i] = value.Hole.Pair()
	}
	for i := range sortCtrl {
		vals[i] = Int(0)
	}
	vals[0] = Int(int64(s.n))
	copy(vals[sortCtrl:], s.xs)
	l, err := r.newList(vals)
	if err != nil {
		r.sortAbort(s, nil, err)
		return Value{}, err
	}
	run.sort, run.scratch = s, mem.Ref(l[1])
	return l, nil
}

// sortEnd is CallSortEnd: the sorted items, reversed once more by a reverse sort, put where they go.
func (r *Runtime) sortEnd(run *coreRun, reverse bool) (Value, error) {
	s := run.sort
	run.sort = nil
	e := r.listItems(run.scratch)
	base := sortCtrl
	if r.elemAt(e, sortPar)[1] != 0 {
		base += 2 * s.n
	}
	items := make([]Value, s.n)
	for i := range items {
		items[i] = r.elemAt(e, base+i)
	}
	if reverse {
		slices.Reverse(items)
	}
	r.sortFreeKeys(e, s.n)
	return r.sortClose(s, items, nil)
}

// sortFreeKeys lets go of the keys in the scratch list items e of a sort of n items, from the first,
// as list_sort_impl frees them before the list goes back: a key whose __del__ changes the list is a
// list modified during sort. The values stay held by the sort (sortOpen) until they are put back.
func (r *Runtime) sortFreeKeys(e mem.Ref, n int) {
	for _, base := range []int{sortCtrl + n, sortCtrl + 3*n} {
		for i := range n {
			r.setElem(e, base+i, value.Hole.Pair())
		}
	}
}

// sortAbort ends a sort that stopped with err: the items still in the scratch list go back, as the
// sort left them.
func (r *Runtime) sortAbort(s *sortRun, scratch *mem.Ref, err error) {
	var items []Value
	if scratch != nil {
		e := r.listItems(*scratch)
		for _, base := range []int{sortCtrl, sortCtrl + 2*s.n} {
			for i := range s.n {
				if v := r.elemAt(e, base+i); v[0] != value.KindMissing {
					items = append(items, v)
				}
			}
		}
	} else {
		items = slices.Clone(s.xs)
	}
	r.sortClose(s, items, err)
}

// abort lets go of what the run holds when the call ends before its machine code did.
func (c *coreRun) abort(r *Runtime, err error) {
	if c.sort != nil {
		s := c.sort
		c.sort = nil
		r.sortAbort(s, &c.scratch, err)
	}
}
