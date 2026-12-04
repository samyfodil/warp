package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "PyAny", Py: []kbuild.Binding{{Holder: "builtins", Name: "any"}}, Build: func(b *kbuild.B) { pyAnyAll(b, true) }})
	kbuild.Register(kbuild.Def{Name: "PyAll", Py: []kbuild.Binding{{Holder: "builtins", Name: "all"}}, Build: func(b *kbuild.B) { pyAnyAll(b, false) }})
	setBoth := func(name string) []kbuild.Binding {
		return []kbuild.Binding{{Holder: "set", Name: name}, {Holder: "frozenset", Name: name}}
	}
	kbuild.Register(kbuild.Def{Name: "PySetIsDisjoint", Py: setBoth("isdisjoint"), Build: func(b *kbuild.B) { pySetRelation(b, setDisjoint) }})
	kbuild.Register(kbuild.Def{Name: "PySetIsSubset", Py: setBoth("issubset"), Build: func(b *kbuild.B) { pySetRelation(b, setSubset) }})
	kbuild.Register(kbuild.Def{Name: "PySetIsSuperset", Py: setBoth("issuperset"), Build: func(b *kbuild.B) { pySetRelation(b, setSuperset) }})
	kbuild.Register(mutating(kbuild.Def{Name: "PyDictPopItem", Py: []kbuild.Binding{{Holder: "dict", Name: "popitem"}}, Build: pyDictPopItem}, 0, model.KDict))
	kbuild.Register(kbuild.Def{Name: "PyBytesHex", Py: []kbuild.Binding{{Holder: "bytes", Name: "hex"}, {Holder: "bytearray", Name: "hex"}}, Build: pyBytesHex})
	kbuild.Register(mutating(kbuild.Def{Name: "PySetClear", Py: []kbuild.Binding{{Holder: "set", Name: "clear"}}, Build: pySetClear}, 0, model.KSet))
	kbuild.Register(kbuild.Def{Name: "PyOperatorTruth", Py: []kbuild.Binding{{Holder: "_operator", Name: "truth"}}, Build: func(b *kbuild.B) { pyOperatorTruth(b, false) }})
	kbuild.Register(kbuild.Def{Name: "PyOperatorNot", Py: []kbuild.Binding{{Holder: "_operator", Name: "not_"}}, Build: func(b *kbuild.B) { pyOperatorTruth(b, true) }})
	kbuild.Register(kbuild.Def{Name: "PyOperatorGetItem", Py: []kbuild.Binding{{Holder: "_operator", Name: "getitem"}}, Build: pyOperatorGetItem})
	for _, c := range []struct {
		name string
		cmp  func(b *kbuild.B, x, y kbuild.V) kbuild.C
	}{
		{"eq", func(b *kbuild.B, x, y kbuild.V) kbuild.C { return b.Eq(x, y) }},
		{"ne", func(b *kbuild.B, x, y kbuild.V) kbuild.C { return b.Ne(x, y) }},
		{"lt", func(b *kbuild.B, x, y kbuild.V) kbuild.C { return b.Lt(x, y) }},
		{"le", func(b *kbuild.B, x, y kbuild.V) kbuild.C { return b.Le(x, y) }},
		{"gt", func(b *kbuild.B, x, y kbuild.V) kbuild.C { return b.Gt(x, y) }},
		{"ge", func(b *kbuild.B, x, y kbuild.V) kbuild.C { return b.Ge(x, y) }},
	} {
		kbuild.Register(kbuild.Def{Name: "PyOperator" + upperFirst(c.name), Py: []kbuild.Binding{{Holder: "_operator", Name: c.name}}, Build: func(b *kbuild.B) { pyOperatorCompare(b, c.cmp) }})
	}
	kbuild.Register(kbuild.Def{Name: "PyIntToBytes", Py: []kbuild.Binding{{Holder: "int", Name: "to_bytes"}}, Build: pyIntToBytes})
}

const (
	// pyHexMax bounds the bytes bytes.hex() turns into text.
	pyHexMax = 1 << 16
	// pyToBytesMax bounds the length int.to_bytes makes.
	pyToBytesMax = 64
)

// pyTruthOf is the truth, 0 or 1, of the value of kind k and payload p when it is None, a bool, an int, a
// float, a str, a bytes, a tuple or a list; any other declines.
func pyTruthOf(b *kbuild.B, k, p kbuild.V) kbuild.V {
	out, done := b.Var(b.Const(0)), b.Var(b.Const(0))
	kind := func(want uint64, truth func() kbuild.C) {
		b.If(b.Eq(k, b.Const(want)), func() {
			if truth != nil {
				b.If(truth(), func() { out.Set(b.Const(1)) })
			}
			done.Set(b.Const(1))
		})
	}
	kind(model.KNone, nil)
	kind(model.KBool, func() kbuild.C { return b.NonZero(p) })
	kind(model.KInt, func() kbuild.C { return b.NonZero(p) })
	kind(model.KFloat, func() kbuild.C { return b.NonZero(b.Shl(p, 1)) })
	kind(value.KindString, func() kbuild.C { return b.NonZero(b.Load32(flatString(b, p), cellBody)) })
	kind(model.KBytes, func() kbuild.C { return b.NonZero(b.Load32(b.And(p, b.Const(0xffffffff)), cellBody)) })
	kind(model.KTuple, func() kbuild.C { return b.NonZero(b.Load32(p, pyElemLen)) })
	kind(model.KList, func() kbuild.C {
		e := b.Load32(p, objCell)
		b.If(b.Zero(e), b.Decline)
		return b.NonZero(b.Load32(e, pyElemLen))
	})
	b.If(b.Zero(done.Get()), b.Decline)
	return out.Get()
}

// pyAnyAll is any(x) (isAny) or all(x) of a tuple or a list, stopping at the first item whose truth
// settles it; an item pyTruthOf does not know declines.
func pyAnyAll(b *kbuild.B, isAny bool) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	x := b.Arg(0)
	slots, n := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(b.Eq(x.Kind, b.Const(model.KTuple)), func() {
		slots.Set(b.Add(x.Payload, b.Const(pyElemSlots)))
		n.Set(b.Load32(x.Payload, pyElemLen))
	}, func() {
		b.If(b.Ne(x.Kind, b.Const(model.KList)), b.Decline)
		s, l := pyListSlots(b, x.Payload)
		slots.Set(s)
		n.Set(l)
	})
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n.Get()), l.Break)
		at := b.Add(slots.Get(), b.Shl(i.Get(), 4))
		t := pyTruthOf(b, b.Load64(at, 0), b.Load64(at, 8))
		if isAny {
			b.If(b.NonZero(t), func() { answerBool(b, b.Const(1)) })
		} else {
			b.If(b.Zero(t), func() { answerBool(b, b.Const(0)) })
		}
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	answerBool(b, b.Const(b2u(!isAny)))
}

func b2u(x bool) uint64 {
	if x {
		return 1
	}
	return 0
}

const (
	setDisjoint = iota
	setSubset
	setSuperset
)

// pySetRelation is isdisjoint, issubset or issuperset of a set or a frozenset and a set or a
// frozenset: the keys of the smaller side probed in the other (pySetProbe), a key the probe cannot
// compare declines. Any other argument (an iterable) declines.
func pySetRelation(b *kbuild.B, op int) {
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	ta := pySetTable(b, b.Arg(0), true)
	tb := pySetTable(b, b.Arg(1), true)
	src, dst := ta, tb
	if op == setSuperset {
		src, dst = tb, ta
	}
	if op != setDisjoint {
		b.If(b.GtU(b.Load32(src, cellBody+value.PTUsedOff), b.Load32(dst, cellBody+value.PTUsedOff)), func() { answerBool(b, b.Const(0)) })
	}
	mask := b.Load32(src, cellBody+value.PTMaskOff)
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GtU(i.Get(), mask), l.Break)
		ent := pySetEntry(b, src, i.Get())
		b.If(b.Ne(b.Load64(ent, value.PTKeyOff), b.Const(value.KindMissing)), func() {
			kk, kp, h := b.Load64(ent, value.PTKeyOff), b.Load64(ent, value.PTKeyOff+8), b.Load64(ent, 0)
			found := b.Var(b.Const(0))
			pySetProbe(b, dst, kk, kp, h, func(kbuild.V) { found.Set(b.Const(1)) }, func(_, _ kbuild.V) {})
			if op == setDisjoint {
				b.If(b.NonZero(found.Get()), func() { answerBool(b, b.Const(0)) })
			} else {
				b.If(b.Zero(found.Get()), func() { answerBool(b, b.Const(0)) })
			}
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	answerBool(b, b.Const(1))
}

// pyDictPopItem is dict.popitem() of an exact dict: its last live entry removed and its key and
// value, whose references pass from the table to the tuple, answered; an empty dict declines.
func pyDictPopItem(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	t := pyDictTable(b, b.Arg(0))
	idx := b.Var(b.Load32(t, cellBody+value.HTUsedOff))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(idx.Get()), b.Decline)
		idx.Set(b.Sub(idx.Get(), b.Const(1)))
		b.If(b.Ne(b.Load64(pyTableEntry(b, t, idx.Get()), 0), b.Const(value.KindMissing)), l.Break)
	})
	ent := pyTableEntry(b, t, idx.Get())
	cell := pyNewTuple(b, b.Const(2))
	slots := b.Add(cell, b.Const(pyElemSlots))
	b.Store64(slots, 0, b.Load64(ent, 0))
	b.Store64(slots, 8, b.Load64(ent, 8))
	b.Store64(slots, 16, b.Load64(ent, 16))
	b.Store64(slots, 24, b.Load64(ent, 24))
	pyTableRemove(b, t, ent)
	// dict_popitem_impl: dk_nentries becomes the popped index, dk_usable kept (the slots from it on
	// are lost); the entries from it on leave their chains, each its chain's head.
	used := b.Load32(t, cellBody+value.HTUsedOff)
	j := b.Var(used)
	mask := b.Sub(b.Load32(t, cellBody+value.HTBucketCntOff), b.Const(1))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(j.Get(), idx.Get()), l.Break)
		j.Set(b.Sub(j.Get(), b.Const(1)))
		head := b.Add(t, b.Add(b.Shl(b.And(pyTableHash(b, pyTableEntry(b, t, j.Get())), mask), 2), b.Const(cellBody+value.HTHeaderSize)))
		b.Store32(head, 0, pyTableNext(b, t, j.Get()))
	})
	pySetTableMeta(b, t, b.Add(pyTableMeta(b, t), b.Shl(b.Sub(used, idx.Get()), value.PyKeysLostShift)))
	b.Store32(t, cellBody+value.HTUsedOff, idx.Get())
	b.AnswerKind(model.KTuple, cell)
}

// pyBytesHex is hex() of a bytes or a bytearray, with no separator: two lower-case digits a byte.
func pyBytesHex(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	b.If(b.Zero(n), b.Decline)
	b.If(b.GtU(n, b.Const(pyHexMax)), b.Decline)
	s := pyAllocASCII(b, b.Shl(n, 1))
	out := pyStrBytes(b, s)
	digit := func(d kbuild.V) kbuild.V {
		c := b.Var(b.Add(d, b.Const('0')))
		b.If(b.GtU(d, b.Const(9)), func() { c.Set(b.Add(c.Get(), b.Const('a'-'0'-10))) })
		return c.Get()
	}
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		c := b.Load8(b.Add(hp, i.Get()), 0)
		at := b.Add(out, b.Shl(i.Get(), 1))
		b.Store8(at, 0, digit(b.ShrU(c, 4)))
		b.Store8(at, 1, digit(b.And(c, b.Const(15))))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.AnswerKind(value.KindString, s)
}

// pyIntToBytes is int.to_bytes(length, byteorder) of a small non-negative int that fits length bytes
// and a byteorder of "big" or "little" given by position.
func pyIntToBytes(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(3)), b.Decline)
	self, length, order := b.Arg(0), b.Arg(1), b.Arg(2)
	b.If(b.And2(b.Ne(self.Kind, b.Const(model.KInt)), b.Ne(self.Kind, b.Const(model.KBool))), b.Decline)
	b.If(b.Lt(self.Payload, b.ConstI(0)), b.Decline)
	b.If(b.Ne(length.Kind, b.Const(model.KInt)), b.Decline)
	b.If(b.Zero(length.Payload), b.Decline)
	b.If(b.GtU(length.Payload, b.Const(pyToBytesMax)), b.Decline)
	b.If(b.Ne(order.Kind, b.Const(value.KindString)), b.Decline)
	big, found := b.Var(b.Const(0)), b.Var(b.Const(0))
	os := flatString(b, order.Payload)
	pyIsLit(b, os, "big", func() {
		big.Set(b.Const(1))
		found.Set(b.Const(1))
	})
	pyIsLit(b, os, "little", func() { found.Set(b.Const(1)) })
	b.If(b.Zero(found.Get()), b.Decline)
	need, rest := b.Var(b.Const(0)), b.Var(self.Payload)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(rest.Get()), l.Break)
		need.Set(b.Add(need.Get(), b.Const(1)))
		rest.Set(b.ShrU(rest.Get(), 8))
	})
	n := length.Payload
	b.If(b.GtU(need.Get(), n), b.Decline)
	total := pyBytesTotal(b, n)
	d := pyBytesAt(b, pyBlocks(b, total)[0], total, n)
	data := pyStrBytes(b, d)
	v := b.Var(self.Payload)
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		at := b.Var(i.Get())
		b.If(b.NonZero(big.Get()), func() { at.Set(b.Sub(b.Sub(n, b.Const(1)), i.Get())) })
		b.Store8(b.Add(data, at.Get()), 0, b.And(v.Get(), b.Const(0xff)))
		v.Set(b.ShrU(v.Get(), 8))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.AnswerKind(model.KBytes, d)
}

// pySetClear is set.clear() of a set whose table is the smallest, which it empties in place as a new
// one is (py/runtime setClear): every key let go of (none may die), every entry empty, the counts
// zero and the finger kept (CPython's set_clear keeps it). A larger table declines, for Go to make
// the new one.
func pySetClear(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	t := pySetTable(b, b.Arg(0), false)
	b.If(b.Ne(b.Load32(t, cellBody+value.PTMaskOff), b.Const(pySetMinSize-1)), b.Decline)
	each := func(body func(ent kbuild.V)) {
		for e := range pySetMinSize {
			body(b.Add(t, b.Const(uint64(cellBody+value.PTEntriesOff+e*value.PTEntrySize))))
		}
	}
	pyAllOutlive(b, func(visit func(k, p kbuild.V)) {
		each(func(ent kbuild.V) {
			visit(b.Load64(ent, value.PTKeyOff), b.And(b.Load64(ent, value.PTKeyOff+8), b.Const(0xffffffff)))
		})
	})
	each(func(ent kbuild.V) {
		pyDropRef(b, b.Load64(ent, value.PTKeyOff), b.And(b.Load64(ent, value.PTKeyOff+8), b.Const(0xffffffff)))
		b.Store64(ent, 0, b.Const(0))
		b.Store64(ent, value.PTKeyOff, b.Const(value.KindMissing))
		b.Store64(ent, value.PTKeyOff+8, b.Const(0))
	})
	b.Store32(t, cellBody+value.PTUsedOff, b.Const(0))
	b.Store32(t, cellBody+value.PTFillOff, b.Const(0))
	b.AnswerKind(model.KNone, b.Const(0))
}

// pyOperatorTruth is operator.truth(x), or operator.not_(x) when not, of a value pyTruthOf knows.
func pyOperatorTruth(b *kbuild.B, not bool) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	x := b.Arg(0)
	t := pyTruthOf(b, x.Kind, x.Payload)
	if not {
		b.If(b.Zero(t), func() { answerBool(b, b.Const(1)) })
		answerBool(b, b.Const(0))
	}
	b.If(b.NonZero(t), func() { answerBool(b, b.Const(1)) })
	answerBool(b, b.Const(0))
}

// pyOperatorGetItem is operator.getitem(seq, i) of a tuple or a list and a small int index in range,
// counting from the end when negative.
func pyOperatorGetItem(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	x, i := b.Arg(0), b.Arg(1)
	b.If(b.Ne(i.Kind, b.Const(model.KInt)), b.Decline)
	slots, n := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(b.Eq(x.Kind, b.Const(model.KTuple)), func() {
		slots.Set(b.Add(x.Payload, b.Const(pyElemSlots)))
		n.Set(b.Load32(x.Payload, pyElemLen))
	}, func() {
		b.If(b.Ne(x.Kind, b.Const(model.KList)), b.Decline)
		s, l := pyListSlots(b, x.Payload)
		slots.Set(s)
		n.Set(l)
	})
	idx := b.Var(i.Payload)
	b.If(b.Lt(i.Payload, b.ConstI(0)), func() { idx.Set(b.Add(i.Payload, n.Get())) })
	b.If(b.GeU(idx.Get(), n.Get()), b.Decline)
	at := b.Add(slots.Get(), b.Shl(idx.Get(), 4))
	b.Answer(b.Load64(at, 0), b.Load64(at, 8))
}

// pyOperatorCompare is operator.eq, ne, lt, le, gt or ge of two small ints or bools.
func pyOperatorCompare(b *kbuild.B, cmp func(b *kbuild.B, x, y kbuild.V) kbuild.C) {
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	x, y := b.Arg(0), b.Arg(1)
	for _, v := range []kbuild.Pair{x, y} {
		b.If(b.And2(b.Ne(v.Kind, b.Const(model.KInt)), b.Ne(v.Kind, b.Const(model.KBool))), b.Decline)
	}
	b.If(cmp(b, x.Payload, y.Payload), func() { answerBool(b, b.Const(1)) })
	answerBool(b, b.Const(0))
}
