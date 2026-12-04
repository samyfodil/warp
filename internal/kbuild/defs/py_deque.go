package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(mutating(kbuild.Def{Name: "PyDequePopLeft", Py: []kbuild.Binding{{Holder: "collections.deque", Name: "popleft"}}, Build: func(b *kbuild.B) { pyDequeTake(b, true) }}, 0, model.KObj))
	kbuild.Register(mutating(kbuild.Def{Name: "PyDequePop", Py: []kbuild.Binding{{Holder: "collections.deque", Name: "pop"}}, Build: func(b *kbuild.B) { pyDequeTake(b, false) }}, 0, model.KObj))
	kbuild.Register(mutating(kbuild.Def{Name: "PyDequeAppend", Py: []kbuild.Binding{{Holder: "collections.deque", Name: "append"}}, Build: func(b *kbuild.B) { pyDequePush(b, false) }}, 0, model.KObj))
	kbuild.Register(mutating(kbuild.Def{Name: "PyDequeAppendLeft", Py: []kbuild.Binding{{Holder: "collections.deque", Name: "appendleft"}}, Build: func(b *kbuild.B) { pyDequePush(b, true) }}, 0, model.KObj))
}

// A deque's state record (py/runtime collectionsmod.go): a record of model.RecIO whose fields are the
// IO kind, PyIODeque, then the ring (a tuple), the ring index of the leftmost item, the length, maxlen
// (-1 for none) and the mutation count, each int raw.
const (
	PyIODeque = 24

	pyDqKind   = 1
	pyDqRing   = 2
	pyDqHead   = 3
	pyDqLen    = 4
	pyDqMaxlen = 5
	pyDqState  = 6

	// pyDqMinRing is dequeMinRing: a ring past it shrinks (Go's) when a take leaves it a quarter full.
	pyDqMinRing = 8
)

// pyDequeState is the state record of x, a deque or an instance of a subclass (pyIOState).
func pyDequeState(b *kbuild.B, x kbuild.Pair) kbuild.V { return pyIOState(b, x, PyIODeque) }

// pyIOState is the state record of instance x of a native class of IO kind kind: its private entry
// under the IO state key (py/runtime ioKind), a record of that kind. Anything else declines.
func pyIOState(b *kbuild.B, x kbuild.Pair, kind uint64) kbuild.V {
	b.If(b.Ne(x.Kind, b.Const(model.KObj)), b.Decline)
	key := b.Load32(b.Load32(b.Const(0), int32(mem.HdrPyBuiltinKernels)), -PyKernelIOKeyOff)
	b.If(b.Zero(key), b.Decline)
	st := b.Var(b.Const(0))
	pyOwnEntry(b, b.And(x.Payload, b.Const(0xffffffff)), key, 0, func(at kbuild.V) {
		b.If(b.Zero(b.And(b.Load32(at, value.PropFlagsOff), b.Const(uint64(value.PropPrivate)))), b.Decline)
		b.If(b.Ne(b.Load64(at, value.PropValueOff), b.Const(model.KTuple)), b.Decline)
		st.Set(b.And(b.Load64(at, value.PropValueOff+8), b.Const(0xffffffff)))
	})
	s := st.Get()
	b.If(b.Zero(s), b.Decline)
	b.If(b.Ne(b.Load64(s, pySlot(0)+8), b.Const(uint64(model.RecIO))), b.Decline)
	b.If(b.Ne(b.Load64(s, pySlot(pyDqKind)+8), b.Const(kind)), b.Decline)
	return s
}

// pyDequeRing is the ring tuple of deque state s.
func pyDequeRing(b *kbuild.B, s kbuild.V) kbuild.V {
	b.If(b.Ne(b.Load64(s, pySlot(pyDqRing)), b.Const(model.KTuple)), b.Decline)
	return b.And(b.Load64(s, pySlot(pyDqRing)+8), b.Const(0xffffffff))
}

// pyDqField is int field f of deque state s; pyDqSet writes it.
func pyDqField(b *kbuild.B, s kbuild.V, f int32) kbuild.V  { return b.Load64(s, pySlot(f)+8) }
func pyDqSet(b *kbuild.B, s kbuild.V, f int32, n kbuild.V) { b.Store64(s, pySlot(f)+8, n) }

// pyWrap is i, below twice c, reduced below c.
func pyWrap(b *kbuild.B, i, c kbuild.V) kbuild.V {
	w := b.Var(i)
	b.If(b.GeU(i, c), func() { w.Set(b.Sub(i, c)) })
	return w.Get()
}

// pyDequeTake is deque.popleft() and deque.pop() of a deque that holds something: the item at that
// end, its slot left None and the state count bumped (dqTake); the deque's reference passes to the
// answer, which the template counts. An empty deque (IndexError) and a take that shrinks the ring
// (dqResize) decline.
func pyDequeTake(b *kbuild.B, left bool) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	s := pyDequeState(b, b.Arg(0))
	ring := pyDequeRing(b, s)
	c := b.Load32(ring, pyElemLen)
	head, n := pyDqField(b, s, pyDqHead), pyDqField(b, s, pyDqLen)
	b.If(b.Zero(n), b.Decline)
	b.If(b.Or2(b.GeU(head, c), b.GtU(n, c)), b.Decline)
	b.If(b.And2(b.GtU(c, b.Const(pyDqMinRing)), b.LtU(b.Sub(n, b.Const(1)), b.ShrU(c, 2))), b.Decline)
	i := head
	if !left {
		i = pyWrap(b, b.Add(head, b.Sub(n, b.Const(1))), c)
	}
	slot := b.Add(ring, b.Shl(i, 4))
	k, v := b.Load64(slot, pyElemSlots), b.Load64(slot, pyElemSlots+8)
	b.Store64(slot, pyElemSlots, b.Const(model.KNone))
	b.Store64(slot, pyElemSlots+8, b.Const(0))
	if left {
		pyDqSet(b, s, pyDqHead, pyWrap(b, b.Add(head, b.Const(1)), c))
	}
	pyDqSet(b, s, pyDqLen, b.Sub(n, b.Const(1)))
	pyDqSet(b, s, pyDqState, b.Add(pyDqField(b, s, pyDqState), b.Const(1)))
	pyDropRef(b, k, b.And(v, b.Const(0xffffffff)))
	b.Answer(k, v)
}

// pyDequePush is deque.append(x) and deque.appendleft(x) of a deque without maxlen whose ring has
// room: x counted once more in the slot past that end, the state count bumped (dqAppend). A deque
// with maxlen (the trim) and a full ring (dqResize) decline.
func pyDequePush(b *kbuild.B, left bool) {
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	s := pyDequeState(b, b.Arg(0))
	b.If(b.Ne(pyDqField(b, s, pyDqMaxlen), b.ConstI(-1)), b.Decline)
	ring := pyDequeRing(b, s)
	c := b.Load32(ring, pyElemLen)
	head, n := pyDqField(b, s, pyDqHead), pyDqField(b, s, pyDqLen)
	b.If(b.Or2(b.GeU(head, c), b.GeU(n, c)), b.Decline)
	i := b.Var(b.Const(0))
	if left {
		i.Set(pyWrap(b, b.Add(head, b.Sub(c, b.Const(1))), c))
	} else {
		i.Set(pyWrap(b, b.Add(head, n), c))
	}
	slot := b.Add(ring, b.Shl(i.Get(), 4))
	b.If(b.Ne(b.Load64(slot, pyElemSlots), b.Const(model.KNone)), b.Decline)
	x := b.Arg(1)
	pyIncRef(b, x.Kind, b.And(x.Payload, b.Const(0xffffffff)))
	b.Store64(slot, pyElemSlots, x.Kind)
	b.Store64(slot, pyElemSlots+8, x.Payload)
	if left {
		pyDqSet(b, s, pyDqHead, i.Get())
	}
	pyDqSet(b, s, pyDqLen, b.Add(n, b.Const(1)))
	pyDqSet(b, s, pyDqState, b.Add(pyDqField(b, s, pyDqState), b.Const(1)))
	b.AnswerKind(model.KNone, b.Const(0))
}
