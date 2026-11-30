package defs

import (
	"math/bits"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "TypedArraySort", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "sort"}}, Build: typedArraySort})
	kbuild.Register(kbuild.Def{Name: "TypedArrayToSorted", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "toSorted"}}, Build: typedArrayToSorted})
}

// sortShortMax is the most elements a sort runs in machine code, a longer one declining to the Go
// entry, and the most toSorted's kernel copies and sorts, which never polls: a longer toSorted is the
// Go builtin's, which sorts its copy through sort's kernel.
const sortShortMax = 1 << 12

// sortPollWork is the elements a sort partitions, or the sifts it makes, between polls. A sort of
// sortShortMax elements stays below it but on an input that sends it to its heap sort.
const sortPollWork = 1 << 16

// sortInsertionMax is the longest range a quicksort sorts by insertion.
const sortInsertionMax = 16

// sortHeapResumed is the run of a sort made again after a poll of its heap sort; polledAt is the one
// after a poll of its quicksort between partitions, and sortPartResumed the one after a poll inside a
// partition.
const (
	sortHeapResumed = polledAt + 1
	sortPartResumed = polledAt + 2
)

// sortPartPoll is how far a partition's two scans close in on each other between polls.
const sortPartPoll = 1 << 16

// sortNoPartPoll is the kernel scratch word past the stack of ranges that is set while the range a
// poll inside a partition left is partitioned again, which then does not poll.
const sortNoPartPoll = int32(8 * (mem.KernelScratchWords - 1))

// taSortKey is the unsigned key the default order of %TypedArray%.prototype.sort compares an element
// of kind by, raw its bits: an integer's value order, and a float's numeric order with -0 before +0
// and every NaN, a negative one too, after +Infinity.
func taSortKey(b *kbuild.B, kind uint32, raw kbuild.V) kbuild.V {
	sign := uint64(1) << (8*taWidths[kind] - 1)
	switch kind {
	case value.TAInt8, value.TAInt16, value.TAInt32, value.TABigInt64:
		return b.Xor(raw, b.Const(sign))
	case value.TAFloat16, value.TAFloat32, value.TAFloat64:
		inf := uint64(0x7FF0000000000000)
		switch kind {
		case value.TAFloat16:
			inf = 0x7C00
		case value.TAFloat32:
			inf = 0x7F800000
		}
		key := b.Var(b.Or(raw, b.Const(sign)))
		b.If(b.And2(b.NonZero(b.And(raw, b.Const(sign))), b.LeU(b.And(raw, b.Const(sign-1)), b.Const(inf))), func() {
			key.Set(b.Xor(raw, b.Const(sign|(sign-1))))
		})
		return key.Get()
	}
	return raw
}

// taElems is the elements of kind at data, as a sort reads and moves them.
type taElems struct {
	b    *kbuild.B
	kind uint32
	data kbuild.V
}

func (a taElems) at(i kbuild.V) kbuild.V {
	w := taWidths[a.kind]
	if w == 1 {
		return a.b.Add(a.data, i)
	}
	return a.b.Add(a.data, a.b.Shl(i, uint8(bits.TrailingZeros(uint(w)))))
}
func (a taElems) load(i kbuild.V) kbuild.V    { return taLoad(a.b, a.at(i), taWidths[a.kind]) }
func (a taElems) store(i, raw kbuild.V)       { taStore(a.b, a.at(i), taWidths[a.kind], raw) }
func (a taElems) key(i kbuild.V) kbuild.V     { return taSortKey(a.b, a.kind, a.load(i)) }
func (a taElems) less(i, j kbuild.V) kbuild.C { return a.b.LtU(a.key(i), a.key(j)) }
func (a taElems) swap(i, j kbuild.V) {
	x, y := a.load(i), a.load(j)
	a.store(i, y)
	a.store(j, x)
}

// taSort sorts the n elements a holds in place by taSortKey: a quicksort of median of
// three pivots and short ranges sorted by insertion, and past 4n·bits(n) elements partitioned, which
// only an input made against its pivots reaches, a heap sort. The quicksort keeps its ranges to sort
// in the kernel scratch words (mem.HdrKernelScratch), the larger part of a partition below the
// smaller, so at most 30 for any length. With poll it polls every sortPollWork elements partitioned
// or sifts made; the run made again finds the ranges as it left them (pollSlow runs nothing), its
// count and work in the resume word, and resumes, as its heap sort does at the sift it stopped at.
// It also polls at a partition's swaps, once its scans have closed sortPartPoll elements since the
// last, a test folded into the one that ends the partition (mark is never below 1, so the gap below
// it holds the end): the range it was partitioning is still on the stack and is partitioned again,
// without that poll, so a run made again ends it. A partition of at most sortPartPoll elements runs
// a loop without that test.
// What a poll leaves is a permutation of the elements.
func taSort(b *kbuild.B, a taElems, n kbuild.V, poll bool) {
	stack := b.Const(mem.HdrKernelScratch)
	entry := func(i kbuild.V) kbuild.V { return b.Add(stack, b.Shl(i, 3)) }
	heap, heapFrom := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(b.Eq(b.Resume(), b.Const(sortHeapResumed)), func() {
		heap.Set(b.Const(1))
		heapFrom.Set(b.ResumeAux())
	}, func() {
		sp, work, polled := b.Var(b.Const(1)), b.Var(b.Const(0)), b.Var(b.Const(0))
		resumed := func() {
			sp.Set(b.And(b.ResumeAux(), b.Const(0xff)))
			work.Set(b.ShrU(b.ResumeAux(), 8))
			polled.Set(work.Get())
		}
		b.IfElse(b.Eq(b.Resume(), b.Const(sortPartResumed)), func() {
			b.Store64(stack, sortNoPartPoll, b.Const(1))
			resumed()
		}, func() {
			b.Store64(stack, sortNoPartPoll, b.Const(0))
			b.IfElse(b.Eq(b.Resume(), b.Const(polledAt)), resumed, func() { b.Store64(stack, 0, b.Shl(n, 32)) })
		})
		nbits, x := b.Var(b.Const(0)), b.Var(n)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(x.Get()), l.Break)
			nbits.Set(b.Add(nbits.Get(), b.Const(1)))
			x.Set(b.ShrU(x.Get(), 1))
		})
		limit := b.Shl(b.Mul(n, nbits.Get()), 2)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(sp.Get()), l.Break)
			b.If(b.GtU(work.Get(), limit), func() {
				heap.Set(b.Const(1))
				l.Break()
			})
			if poll {
				b.If(b.GeU(b.Sub(work.Get(), polled.Get()), b.Const(sortPollWork)), func() {
					b.PollAt(b.Const(polledAt), b.Or(sp.Get(), b.Shl(work.Get(), 8)))
					polled.Set(work.Get())
				})
			}
			sp.Set(b.Sub(sp.Get(), b.Const(1)))
			e := b.Load64(entry(sp.Get()), 0)
			lo, hi := b.And(e, b.Const(0xffffffff)), b.ShrU(e, 32)
			m := b.Sub(hi, lo)
			work.Set(b.Add(work.Get(), m))
			b.IfElse(b.LeU(m, b.Const(sortInsertionMax)), func() {
				i := b.Var(b.Add(lo, b.Const(1)))
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.GeU(i.Get(), hi), l.Break)
					v := a.load(i.Get())
					kv := taSortKey(b, a.kind, v)
					j := b.Var(i.Get())
					b.Loop(func(l *kbuild.Loop) {
						b.If(b.LeU(j.Get(), lo), l.Break)
						b.If(b.LeU(a.key(b.Sub(j.Get(), b.Const(1))), kv), l.Break)
						a.store(j.Get(), a.load(b.Sub(j.Get(), b.Const(1))))
						j.Set(b.Sub(j.Get(), b.Const(1)))
					})
					a.store(j.Get(), v)
					i.Set(b.Add(i.Get(), b.Const(1)))
				})
			}, func() {
				mid, last := b.Add(lo, b.ShrU(m, 1)), b.Sub(hi, b.Const(1))
				b.If(a.less(mid, lo), func() { a.swap(mid, lo) })
				b.If(a.less(last, mid), func() {
					a.swap(last, mid)
					b.If(a.less(mid, lo), func() { a.swap(mid, lo) })
				})
				pivotAt := b.Sub(last, b.Const(1))
				a.swap(mid, pivotAt)
				p := a.key(pivotAt)
				i, j := b.Var(lo), b.Var(pivotAt)
				scans := func() {
					b.Loop(func(l *kbuild.Loop) {
						i.Set(b.Add(i.Get(), b.Const(1)))
						b.If(b.GeU(a.key(i.Get()), p), l.Break)
					})
					b.Loop(func(l *kbuild.Loop) {
						j.Set(b.Sub(j.Get(), b.Const(1)))
						b.If(b.LeU(a.key(j.Get()), p), l.Break)
					})
				}
				unpolled := func() {
					b.Loop(func(l *kbuild.Loop) {
						scans()
						b.If(b.GeU(i.Get(), j.Get()), l.Break)
						a.swap(i.Get(), j.Get())
					})
				}
				if !poll {
					unpolled()
				} else {
					b.IfElse(b.And2(b.Gt(m, b.Const(sortPartPoll)), b.Zero(b.Load64(stack, sortNoPartPoll))), func() {
						mark := b.Var(b.Sub(m, b.Const(sortPartPoll)))
						b.Loop(func(l *kbuild.Loop) {
							scans()
							gap := b.Sub(j.Get(), i.Get())
							b.If(b.Lt(gap, mark.Get()), func() {
								b.If(b.Le(gap, b.Const(0)), l.Break)
								mark.Set(b.Const(1))
								b.If(b.Gt(gap, b.Const(sortPartPoll)), func() { mark.Set(b.Sub(gap, b.Const(sortPartPoll))) })
								b.PollAt(b.Const(sortPartResumed), b.Or(b.Add(sp.Get(), b.Const(1)), b.Shl(b.Sub(work.Get(), b.Sub(hi, lo)), 8)))
							})
							a.swap(i.Get(), j.Get())
						})
					}, func() {
						b.Store64(stack, sortNoPartPoll, b.Const(0))
						unpolled()
					})
				}
				a.swap(i.Get(), pivotAt)
				left := b.Or(lo, b.Shl(i.Get(), 32))
				right := b.Or(b.Add(i.Get(), b.Const(1)), b.Shl(hi, 32))
				small, large := b.Var(left), b.Var(right)
				b.If(b.GtU(b.Sub(i.Get(), lo), b.Sub(hi, i.Get())), func() {
					small.Set(right)
					large.Set(left)
				})
				b.Store64(entry(sp.Get()), 0, large.Get())
				b.Store64(entry(b.Add(sp.Get(), b.Const(1))), 0, small.Get())
				sp.Set(b.Add(sp.Get(), b.Const(2)))
			})
		})
	})
	b.If(b.NonZero(heap.Get()), func() { taHeapSort(b, a, n, heapFrom.Get(), poll) })
}

// taHeapSort sorts the n elements a holds in place by taSortKey, n more than 1 as taSort's bound on
// its work holds below n: a heap sort whose
// steps, each sift of the heap's build and then each extraction, count from from; with poll the run
// polls every sortPollWork steps, and the one made again resumes at the step it stopped at.
func taHeapSort(b *kbuild.B, a taElems, n, from kbuild.V, poll bool) {
	sift := func(root, end kbuild.V) {
		x := a.load(root)
		kx := taSortKey(b, a.kind, x)
		i := b.Var(root)
		b.Loop(func(l *kbuild.Loop) {
			c := b.Var(b.Add(b.Shl(i.Get(), 1), b.Const(1)))
			b.If(b.GeU(c.Get(), end), l.Break)
			b.If(b.LtU(b.Add(c.Get(), b.Const(1)), end), func() {
				b.If(a.less(c.Get(), b.Add(c.Get(), b.Const(1))), func() { c.Set(b.Add(c.Get(), b.Const(1))) })
			})
			b.If(b.LeU(a.key(c.Get()), kx), l.Break)
			a.store(i.Get(), a.load(c.Get()))
			i.Set(c.Get())
		})
		a.store(i.Get(), x)
	}
	h := b.ShrU(n, 1)
	steps := b.Add(h, b.Sub(n, b.Const(1)))
	s := b.Var(from)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(s.Get(), steps), l.Break)
		if poll {
			b.If(b.And2(b.Zero(b.And(s.Get(), b.Const(sortPollWork-1))), b.Ne(s.Get(), from)), func() {
				b.PollAt(b.Const(sortHeapResumed), s.Get())
			})
		}
		b.IfElse(b.LtU(s.Get(), h), func() {
			sift(b.Sub(b.Sub(h, b.Const(1)), s.Get()), n)
		}, func() {
			end := b.Sub(b.Sub(n, b.Const(1)), b.Sub(s.Get(), h))
			a.swap(b.Const(0), end)
			sift(b.Const(0), end)
		})
		s.Set(b.Add(s.Get(), b.Const(1)))
	})
}

// noComparator sends the call to Go unless its comparator is undefined or absent.
func noComparator(b *kbuild.B, which uint64) {
	b.If(b.NonZero(b.Argc()), func() {
		b.If(b.Ne(b.Arg(0).Kind, b.Const(value.KindUndefined)), func() { whole(b, which) })
	})
}

// typedArraySort is sort() and sort(undefined): the elements in their numeric order (taSortKey), in
// place; it answers the receiver. A comparator is the Go builtin's.
func typedArraySort(b *kbuild.B) {
	which := uint64(coreout.WholeTypedArraySort)
	wholeAnswer(b)
	noComparator(b, which)
	t := taValidateWrite(b, which, "TypedArray.prototype.sort")
	n := t.length.Get()
	b.If(b.And2(b.NotC(b.InGo()), b.GtU(n, b.Const(sortShortMax))), b.Decline)
	data := taElemAt(b, t, b.Const(0))
	for kind := range value.TAKindCount {
		b.If(b.Eq(t.kind, b.Const(uint64(kind))), func() { taSort(b, taElems{b, kind, data}, n, true) })
	}
	this := b.Recv()
	b.Answer(this.Kind, this.Payload)
}

// typedArrayToSorted is toSorted() and toSorted(undefined): a new typed array of the kind holding the
// elements in their numeric order. A comparator, and more than sortShortMax elements, are the Go
// builtin's.
func typedArrayToSorted(b *kbuild.B) {
	which := uint64(coreout.WholeTypedArrayToSorted)
	wholeAnswer(b)
	noComparator(b, which)
	t := taValidate(b, which, "TypedArray.prototype.toSorted")
	n := t.length.Get()
	b.If(b.GtU(n, b.Const(sortShortMax)), func() { whole(b, which) })
	out, dst := allocTypedArray(b, t.kind, n, t.width, func() { whole(b, which) })
	copyBytes(b, dst, taElemAt(b, t, b.Const(0)), b.Mul(n, t.width))
	for kind := range value.TAKindCount {
		b.If(b.Eq(t.kind, b.Const(uint64(kind))), func() { taSort(b, taElems{b, kind, dst}, n, false) })
	}
	b.AnswerKind(value.KindObject, out)
}
