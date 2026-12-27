package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// A builtin type's own entry in the kernel table is by its name, whatever module holds it
// (py/runtime typeIDs): "chain" is itertools.chain.
func init() {
	kbuild.Register(kbuild.Def{Name: "PyReversed", Py: []kbuild.Binding{{Holder: "builtins", Name: "reversed"}}, Build: pyReversed})
	kbuild.Register(kbuild.Def{Name: "PyChain", Py: []kbuild.Binding{{Holder: "builtins", Name: "chain"}}, Build: pyChain})
	kbuild.Register(kbuild.Def{Name: "PyInt", Py: []kbuild.Binding{{Holder: "builtins", Name: "int"}}, Build: pyInt})
	kbuild.Register(kbuild.Def{Name: "PyEnumerate", Py: []kbuild.Binding{{Holder: "builtins", Name: "enumerate"}}, Build: pyEnumerate})
	kbuild.Register(kbuild.Def{Name: "PyGetIdent", Py: []kbuild.Binding{{Holder: "_thread", Name: "get_ident"}}, Build: pyGetIdent})
	kbuild.Register(kbuild.Def{Name: "PyRange", Py: []kbuild.Binding{{Holder: "builtins", Name: "range"}}, Build: pyRange})
}

// pyRange is range(stop), range(start, stop) and range(start, stop, step) of ints and bools, step not
// zero, as py/runtime's makeRange makes them: a range record (model.RecRange) of start, stop and
// step, each an int.
func pyRange(b *kbuild.B) {
	argc := b.Argc()
	b.If(b.Or2(b.Zero(argc), b.GtU(argc, b.Const(3))), b.Decline)
	arg := func(i int) kbuild.V {
		a := b.Arg(i)
		b.If(b.NotC(kindIn(b, a.Kind, []uint64{model.KInt, model.KBool})), b.Decline)
		return a.Payload
	}
	start, stop, step := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(1))
	b.IfElse(b.Eq(argc, b.Const(1)), func() { stop.Set(arg(0)) }, func() {
		start.Set(arg(0))
		stop.Set(arg(1))
		b.If(b.Eq(argc, b.Const(3)), func() { step.Set(arg(2)) })
	})
	b.If(b.Zero(step.Get()), b.Decline)
	v := pyNewTuple(b, b.Const(4))
	for i, w := range []kbuild.V{b.Const(uint64(model.RecRange)), start.Get(), stop.Get(), step.Get()} {
		b.Store64(v, pySlot(int32(i)), b.Const(model.KInt))
		b.Store64(v, pySlot(int32(i))+8, w)
	}
	b.AnswerKind(model.KRange, v)
}

// pyGetIdent is _thread.get_ident(): the running thread's ident, which py/runtime publishes before
// the builtin kernel table's entries as it switches threads.
func pyGetIdent(b *kbuild.B) {
	b.If(b.NonZero(b.Argc()), b.Decline)
	b.AnswerKind(model.KInt, b.Load64(b.Load32(b.Const(0), int32(mem.HdrPyBuiltinKernels)), -PyKernelIdentOff))
}

// pyEnumerate is enumerate(x) and enumerate(x, start) of an int start, as py/runtime's enumerate makes
// it: an enumerate record (model.RecEnumerate) holding x's iterator and the start. The iterator of an
// exact list, tuple or str is a fresh sequence iterator record over it (newIter), counted once (the
// record's), the sequence counted one more; an iterator or a generator is its own, counted one more.
// An itertools record declines (a tee's data object is no iterator).
func pyEnumerate(b *kbuild.B) {
	start := b.Var(b.Const(0))
	b.IfElse(b.Eq(b.Argc(), b.Const(2)), func() {
		b.If(b.Ne(b.Arg(1).Kind, b.Const(model.KInt)), b.Decline)
		start.Set(b.Arg(1).Payload)
	}, func() {
		b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	})
	x := b.Arg(0)
	total := func(slots int) kbuild.V { return b.Const(uint64(slots*16 + pyElemsFixed)) }
	record := func(c, k, it kbuild.V) {
		for i, w := range [][2]kbuild.V{
			{b.Const(model.KInt), b.Const(uint64(model.RecEnumerate))}, {k, it}, {b.Const(model.KInt), start.Get()},
		} {
			b.Store64(c, pySlot(int32(i)), w[0])
			b.Store64(c, pySlot(int32(i))+8, w[1])
		}
		b.AnswerKind(model.KIter, c)
	}
	b.If(kindIn(b, x.Kind, []uint64{model.KList, model.KTuple, value.KindString}), func() {
		pyBirthRoom(b, 2)
		blk := pyBlocks(b, total(pySeqLen), total(pySeqLen))
		it := pyElemsCell(b, blk[0], total(pySeqLen), b.Const(pySeqLen), b.Const(pySeqLen))
		pyLogBirth(b, it)
		b.Store64(it, -mem.CellPrefixSize, b.Const(pyPrefixOne))
		b.Store64(it, pySlot(0), b.Const(model.KInt))
		b.Store64(it, pySlot(0)+8, b.Const(uint64(model.RecIter)))
		b.Store64(it, pySlot(1), x.Kind)
		b.Store64(it, pySlot(1)+8, x.Payload)
		b.Store64(it, pySlot(2), b.Const(model.KInt))
		b.Store64(it, pySlot(2)+8, b.Const(0))
		pyIncRef(b, x.Kind, b.And(x.Payload, b.Const(0xffffffff)))
		e := pyElemsCell(b, blk[1], total(pySeqLen), b.Const(pySeqLen), b.Const(pySeqLen))
		pyLogBirth(b, e)
		record(e, b.Const(model.KIter), it)
	})
	b.If(b.Eq(x.Kind, b.Const(model.KIter)), func() {
		rec := b.And(x.Payload, b.Const(0xffffffff))
		b.If(b.Eq(b.Load64(rec, pySlot(0)+8), b.Const(uint64(model.RecTool))), b.Decline)
	})
	b.If(b.NotC(kindIn(b, x.Kind, []uint64{model.KIter, model.KGen})), b.Decline)
	it := b.And(x.Payload, b.Const(0xffffffff))
	e := pyNewTuple(b, b.Const(pySeqLen))
	pyIncRef(b, x.Kind, it)
	record(e, x.Kind, it)
}

// pyIntDigits is the most decimal digits of a str int() parses; a longer one declines.
const pyIntDigits = 18

// pyInt is int(), int(x) of an int or a bool, int(f) of a float, truncated as float.__trunc__ does,
// and int(s) of an exact str of an optional sign and one to pyIntDigits ASCII decimal digits, as
// py/runtime's toInt makes them: an int.
func pyInt(b *kbuild.B) {
	b.If(b.Zero(b.Argc()), func() { b.AnswerKind(model.KInt, b.Const(0)) })
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	x := b.Arg(0)
	b.If(b.Eq(x.Kind, b.Const(model.KInt)), func() { b.Answer(x.Kind, x.Payload) })
	b.If(b.Eq(x.Kind, b.Const(model.KBool)), func() { b.AnswerKind(model.KInt, x.Payload) })
	b.If(b.Eq(x.Kind, b.Const(model.KFloat)), func() { pyFloatToIntOf(b, x.Payload, 0) })
	s := pyExactStr(b, x)
	n := b.Load32(s, cellBody)
	p := pyStrBytes(b, s)
	first := b.Load8(p, 0)
	neg := b.Var(b.Const(0))
	i := b.Var(b.Const(0))
	b.If(b.Eq(first, b.Const('-')), func() {
		neg.Set(b.Const(1))
		i.Set(b.Const(1))
	})
	b.If(b.Eq(first, b.Const('+')), func() { i.Set(b.Const(1)) })
	b.If(b.Or2(b.GeU(i.Get(), n), b.GtU(b.Sub(n, i.Get()), b.Const(pyIntDigits))), b.Decline)
	acc := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		d := b.Sub(b.Load8(b.Add(p, i.Get()), 0), b.Const('0'))
		b.If(b.GtU(d, b.Const(9)), b.Decline)
		acc.Set(b.Add(b.Mul(acc.Get(), b.Const(10)), d))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.If(b.NonZero(neg.Get()), func() { b.AnswerKind(model.KInt, b.Sub(b.Const(0), acc.Get())) })
	b.AnswerKind(model.KInt, acc.Get())
}

// pyChainArgs is the most iterables a chain the kernel makes takes.
const pyChainArgs = 4

// pyRecToolLen is an itertools record's slots: its variant, kind and integer, then a chain's source
// and current iterator.
const pyRecToolLen = 5

// pyReversed is reversed(x) of a list or a tuple, as py/runtime's reversedSeq makes it: a reverse
// iterator record (model.RecRevIter) holding x, counted one more, at x's length.
func pyReversed(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	x := b.Arg(0)
	seq := b.And(x.Payload, b.Const(0xffffffff))
	n := b.Var(b.Const(0))
	b.IfElse(b.Eq(x.Kind, b.Const(model.KList)), func() {
		store := b.Load32(seq, objCell)
		b.If(b.Zero(store), b.Decline)
		n.Set(b.Load32(store, pyElemLen))
	}, func() {
		b.If(b.Ne(x.Kind, b.Const(model.KTuple)), b.Decline)
		n.Set(b.Load32(seq, pyElemLen))
	})
	v := pyNewTuple(b, b.Const(pySeqLen))
	b.Store64(v, pySlot(0), b.Const(model.KInt))
	b.Store64(v, pySlot(0)+8, b.Const(uint64(model.RecRevIter)))
	b.Store64(v, pySlot(1), x.Kind)
	b.Store64(v, pySlot(1)+8, x.Payload)
	b.Store64(v, pySlot(2), b.Const(model.KInt))
	b.Store64(v, pySlot(2)+8, n.Get())
	pyIncRef(b, x.Kind, seq)
	b.AnswerKind(model.KIter, v)
}

// pyRevNext is next(it) of a reverse iterator record rec over a list or a tuple, as py/runtime's
// nextReversed steps it: item pos-1, counting down; at 0 the end (iterDone), and a list shrunk
// below pos ends it at 0.
func pyRevNext(b *kbuild.B, rec kbuild.V) {
	b.If(b.Ne(b.Load32(rec, pyElemLen), b.Const(pySeqLen)), b.Decline)
	seqK := b.Load64(rec, pySlot(1))
	seq := b.And(b.Load64(rec, pySlot(1)+8), b.Const(0xffffffff))
	pos := b.Load64(rec, pySlot(2)+8)
	b.If(b.Eq(pos, b.Const(pyIterDone)), b.Decline)
	elems := b.Var(seq)
	b.IfElse(b.Eq(seqK, b.Const(model.KList)), func() {
		store := b.Load32(seq, objCell)
		b.If(b.Zero(store), b.Decline)
		elems.Set(store)
	}, func() {
		b.If(b.Ne(seqK, b.Const(model.KTuple)), b.Decline)
	})
	b.If(b.Zero(pos), func() {
		b.Store64(rec, pySlot(2)+8, b.Const(pyIterDone))
		pyExhausted(b)
	})
	b.If(b.GtU(pos, b.Load32(elems.Get(), pyElemLen)), func() {
		b.Store64(rec, pySlot(2)+8, b.Const(0))
		pyExhausted(b)
	})
	i := b.Sub(pos, b.Const(1))
	e := b.Add(elems.Get(), b.Shl(i, 4))
	b.Store64(rec, pySlot(2)+8, i)
	b.Answer(b.Load64(e, pyElemSlots), b.Load64(e, pyElemSlots+8))
}

// pyChain is itertools.chain(*its) of one to pyChainArgs iterables, as py/runtime's chain
// constructor makes it: a tuple of the iterables, each counted one more, a forward iterator over it,
// and the chain's record (model.ToolChain) holding that iterator, with no current one.
func pyChain(b *kbuild.B) {
	for n := 1; n <= pyChainArgs; n++ {
		b.If(b.Eq(b.Argc(), b.Const(uint64(n))), func() { pyChainOf(b, n) })
	}
	b.Decline()
}

func pyChainOf(b *kbuild.B, n int) {
	total := func(slots int) kbuild.V { return b.Const(uint64(slots*16 + pyElemsFixed)) }
	tTotal, iTotal, cTotal := total(n), total(pySeqLen), total(pyRecToolLen)
	pyBirthRoom(b, 3)
	blk := pyBlocks(b, tTotal, iTotal, cTotal)
	cell := func(p, total kbuild.V, slots int, held bool) kbuild.V {
		c := pyElemsCell(b, p, total, b.Const(uint64(slots)), b.Const(uint64(slots)))
		pyLogBirth(b, c)
		if held {
			b.Store64(c, -mem.CellPrefixSize, b.Const(pyPrefixOne))
		}
		return c
	}
	tup := cell(blk[0], tTotal, n, true)
	for i := range n {
		a := b.Arg(i)
		pyStoreCounted(b, tup, int32(i), a.Kind, a.Payload)
	}
	it := cell(blk[1], iTotal, pySeqLen, true)
	b.Store64(it, pySlot(0), b.Const(model.KInt))
	b.Store64(it, pySlot(0)+8, b.Const(uint64(model.RecIter)))
	b.Store64(it, pySlot(1), b.Const(model.KTuple))
	b.Store64(it, pySlot(1)+8, tup)
	b.Store64(it, pySlot(2), b.Const(model.KInt))
	b.Store64(it, pySlot(2)+8, b.Const(0))
	ch := cell(blk[2], cTotal, pyRecToolLen, false)
	for i, w := range [][2]uint64{
		{model.KInt, uint64(model.RecTool)}, {model.KInt, model.ToolChain}, {model.KInt, 0}, {model.KIter, 0}, {model.KNone, 0},
	} {
		b.Store64(ch, pySlot(int32(i)), b.Const(w[0]))
		b.Store64(ch, pySlot(int32(i))+8, b.Const(w[1]))
	}
	b.Store64(ch, pySlot(3)+8, it)
	b.AnswerKind(model.KIter, ch)
}
