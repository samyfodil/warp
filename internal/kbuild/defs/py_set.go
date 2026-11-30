package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "PySetHas", Build: pySetHas})
	kbuild.Register(kbuild.Def{Name: "PyBuildSet", Build: pyBuildSet})
	kbuild.Register(kbuild.Def{Name: "PySet", Py: []kbuild.Binding{{Holder: "builtins", Name: "set"}}, Build: pySet})
}

const (
	// pySetLinear is py/runtime linearProbes: the entries probed in a row before the next jump.
	pySetLinear = 9
	// pySetMaxSteps bounds the entries a kernel probes.
	pySetMaxSteps    = 256
	pySetNoFree      = ^uint64(0)
	pySetMinSize     = value.PTMinSize
	PySetMaxNew      = value.PTMaxNew
	pySetTableTotal  = mem.CellPrefixSize + mem.CellHeaderSize + value.PTEntriesOff + pySetMinSize*value.PTEntrySize
	pySetTableHeader = uint64(value.TagProbeTable) | uint64(pySetTableTotal-mem.CellPrefixSize)<<32
)

// pySetTable is the probe table of set s (a set, or also a frozenset when frozen); any other value,
// a subclass's instance among them, declines.
func pySetTable(b *kbuild.B, s kbuild.Pair, frozen bool) kbuild.V {
	if frozen {
		b.If(b.And2(b.Ne(s.Kind, b.Const(model.KSet)), b.Ne(s.Kind, b.Const(model.KFrozenSet))), b.Decline)
	} else {
		b.If(b.Ne(s.Kind, b.Const(model.KSet)), b.Decline)
	}
	t := b.Load32(b.And(s.Payload, b.Const(0xffffffff)), objCell)
	b.If(b.Zero(t), b.Decline)
	b.If(b.Ne(b.Load8(t, 0), b.Const(uint64(value.TagProbeTable))), b.Decline)
	return t
}

// pySetEntry is the address of entry i of probe table t.
func pySetEntry(b *kbuild.B, t, i kbuild.V) kbuild.V {
	return b.Add(t, b.Add(b.Mul(i, b.Const(value.PTEntrySize)), b.Const(cellBody+value.PTEntriesOff)))
}

// pySetProbe probes table t for the key of kind kk and payload kp, of hash h, as py/runtime setLookup
// and setAddEntry do: hit runs with the entry holding it, end with the empty entry that ends the
// probe and the index of the last dummy passed (pySetNoFree when none), and the probe stops after
// either. A stored key under the hash is the key when it is the same value, or a str of the same
// bytes or a tuple of the same items; a str of other bytes is not, and any other leaves equality to
// __eq__, which declines.
func pySetProbe(b *kbuild.B, t, kk, kp, h kbuild.V, hit func(ent kbuild.V), end func(ent, free kbuild.V)) {
	mask := b.Load32(t, cellBody+value.PTMaskOff)
	i := b.Var(b.And(h, mask))
	perturb := b.Var(h)
	free := b.Var(b.Const(pySetNoFree))
	steps := b.Var(b.Const(0))
	done := b.Var(b.Const(0))
	b.Loop(func(outer *kbuild.Loop) {
		probes := b.Var(b.Const(0))
		b.If(b.LeU(b.Add(i.Get(), b.Const(pySetLinear)), mask), func() { probes.Set(b.Const(pySetLinear)) })
		j := b.Var(i.Get())
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GtU(steps.Get(), b.Const(pySetMaxSteps)), b.Decline)
			steps.Set(b.Add(steps.Get(), b.Const(1)))
			ent := pySetEntry(b, t, j.Get())
			eh := b.Load64(ent, 0)
			ek := b.Load64(ent, value.PTKeyOff)
			b.IfElse(b.Eq(ek, b.Const(value.KindMissing)), func() {
				b.IfElse(b.Zero(eh), func() {
					end(ent, free.Get())
					done.Set(b.Const(1))
				}, func() {
					b.If(b.Eq(eh, b.Const(value.PTDummyHash)), func() { free.Set(j.Get()) })
				})
			}, func() {
				b.If(b.Eq(eh, h), func() {
					ep := b.Load64(ent, value.PTKeyOff+8)
					b.If(b.Ne(ek, kk), b.Decline)
					same := b.Var(b.Const(0))
					b.IfElse(b.Eq(ep, kp), func() { same.Set(b.Const(1)) }, func() {
						b.IfElse(b.Eq(kk, b.Const(value.KindString)), func() { same.Set(pyStrSame(b, ep, kp)) }, func() {
							b.If(b.Eq(kk, b.Const(model.KTuple)), func() { same.Set(pyTupleSame(b, ep, kp)) })
							b.If(b.Zero(same.Get()), b.Decline)
						})
					})
					b.If(b.NonZero(same.Get()), func() {
						hit(ent)
						done.Set(b.Const(1))
					})
				})
			})
			b.If(b.NonZero(done.Get()), l.Break)
			b.If(b.Zero(probes.Get()), l.Break)
			probes.Set(b.Sub(probes.Get(), b.Const(1)))
			j.Set(b.Add(j.Get(), b.Const(1)))
		})
		b.If(b.NonZero(done.Get()), outer.Break)
		perturb.Set(b.ShrU(perturb.Get(), 5))
		i.Set(b.And(b.Add(b.Add(b.Mul(i.Get(), b.Const(5)), b.Const(1)), perturb.Get()), mask))
	})
}

// pySetPut writes the key of kind kk and payload kp, of hash h, at entry ent of table t, counted
// one more, its used count one more and, unless reuse (a dummy's entry), its fill.
func pySetPut(b *kbuild.B, t, ent, kk, kp, h kbuild.V, reuse bool) {
	b.Store64(ent, 0, h)
	b.Store64(ent, value.PTKeyOff, kk)
	b.Store64(ent, value.PTKeyOff+8, kp)
	b.Store32(t, cellBody+value.PTUsedOff, b.Add(b.Load32(t, cellBody+value.PTUsedOff), b.Const(1)))
	if !reuse {
		b.Store32(t, cellBody+value.PTFillOff, b.Add(b.Load32(t, cellBody+value.PTFillOff), b.Const(1)))
	}
	pyIncRef(b, kk, b.And(kp, b.Const(0xffffffff)))
}

// pySetHas is key in s of a set or a frozenset (pySetProbe), for the membership template.
func pySetHas(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	t := pySetTable(b, b.Arg(0), true)
	k := b.Arg(1)
	found := b.Var(b.Const(0))
	pySetProbe(b, t, k.Kind, k.Payload, pyKeyHash(b), func(kbuild.V) { found.Set(b.Const(1)) }, func(kbuild.V, kbuild.V) {})
	answerBool(b, found.Get())
}

// pyNewSetOf answers a new set of the n items item gives (n at most PySetMaxNew), as py/runtime
// newSet and setAdd make one: an object cell of count zero, its birth logged, holding a table of
// pySetMinSize entries nothing counts or logs, the items added in order, each counted one more. It
// declines before any write unless every item has a hash pyKnownHash takes and no two under one
// hash are of different kinds (their __eq__ decides).
func pyNewSetOf(b *kbuild.B, n kbuild.V, item func(i int) (k, p kbuild.V)) {
	b.If(b.GtU(n, b.Const(PySetMaxNew)), b.Decline)
	each := func(body func(i int)) {
		for i := range PySetMaxNew {
			b.If(b.GtU(n, b.Const(uint64(i))), func() { body(i) })
		}
	}
	hs := make([]*kbuild.Var, PySetMaxNew)
	for i := range hs {
		hs[i] = b.Var(b.Const(0))
	}
	each(func(j int) {
		kj, pj := item(j)
		hs[j].Set(pyKnownHash(b, kj, pj))
		for i := range j {
			ki, _ := item(i)
			b.If(b.And2(b.Eq(hs[i].Get(), hs[j].Get()), b.Ne(ki, kj)), b.Decline)
		}
	})
	pyBirthRoom(b, 1)
	blocks := pyBlocks(b, b.Const(pyListObjTotal), b.Const(pySetTableTotal))
	b.Store64(blocks[0], 0, b.Const(uint64(mem.TagPrefix)))
	obj := b.Add(blocks[0], b.Const(mem.CellPrefixSize))
	b.Store64(obj, 0, b.Const(uint64(value.TagObject)|uint64(pyListObjTotal-mem.CellPrefixSize)<<32))
	b.Store64(obj, cellBody, b.Const(0))
	b.Store64(obj, cellBody+value.ObjNextOff, b.Const(0))
	b.Store64(blocks[1], 0, b.Const(uint64(mem.TagPrefix)))
	t := b.Add(blocks[1], b.Const(mem.CellPrefixSize))
	b.Store64(t, 0, b.Const(pySetTableHeader))
	b.Store64(t, cellBody+value.PTUsedOff, b.Const(0))
	b.Store64(t, cellBody+value.PTMaskOff, b.Const(pySetMinSize-1))
	for e := range pySetMinSize {
		ent := b.Add(t, b.Const(uint64(cellBody+value.PTEntriesOff+e*value.PTEntrySize)))
		b.Store64(ent, 0, b.Const(0))
		b.Store64(ent, value.PTKeyOff, b.Const(value.KindMissing))
		b.Store64(ent, value.PTKeyOff+8, b.Const(0))
	}
	b.Store64(obj, cellBody+value.ObjInternalOff, t)
	each(func(i int) {
		k, p := item(i)
		h := hs[i].Get()
		pySetProbe(b, t, k, p, h, func(kbuild.V) {}, func(ent, _ kbuild.V) { pySetPut(b, t, ent, k, p, h, false) })
	})
	pyLogBirth(b, obj)
	b.Answer(b.Const(model.KSet), obj)
}

// pyBuildSet is a set display's set of its arguments (pyNewSetOf), for the display template; a
// comprehension's starts empty.
func pyBuildSet(b *kbuild.B) {
	pyNewSetOf(b, b.Argc(), func(i int) (kbuild.V, kbuild.V) { return b.Arg(i).Kind, b.Arg(i).Payload })
}

// pySet is set() and set(x) of a tuple or a list of at most PySetMaxNew items (pyNewSetOf).
func pySet(b *kbuild.B) {
	argc := b.Argc()
	b.If(b.GtU(argc, b.Const(1)), b.Decline)
	b.If(b.Zero(argc), func() {
		pyNewSetOf(b, b.Const(0), func(int) (kbuild.V, kbuild.V) { return b.Const(model.KNone), b.Const(0) })
	})
	x := b.Arg(0)
	slots := b.Var(b.Const(0))
	n := b.Var(b.Const(0))
	b.IfElse(b.Eq(x.Kind, b.Const(model.KTuple)), func() {
		slots.Set(b.Add(x.Payload, b.Const(pyElemSlots)))
		n.Set(b.Load32(x.Payload, pyElemLen))
	}, func() {
		b.If(b.Ne(x.Kind, b.Const(model.KList)), b.Decline)
		s, l := pyListSlots(b, x.Payload)
		slots.Set(s)
		n.Set(l)
	})
	pyNewSetOf(b, n.Get(), func(i int) (kbuild.V, kbuild.V) {
		at := b.Add(slots.Get(), b.Const(uint64(i*value.ElemSlotSize)))
		return b.Load64(at, 0), b.Load64(at, 8)
	})
}
