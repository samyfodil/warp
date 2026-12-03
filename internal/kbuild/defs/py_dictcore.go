package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "PyDictGet", Core: true, Py: []kbuild.Binding{{Holder: "dict", Name: "get"}}, Build: pyDictGetCore})
	kbuild.Register(mutating(kbuild.Def{Name: "PyDictPop", Core: true, Py: []kbuild.Binding{{Holder: "dict", Name: "pop"}}, Build: pyDictPopCore}, 0, model.KDict))
	kbuild.Register(mutating(kbuild.Def{Name: "PyDictSetdefault", Core: true, Py: []kbuild.Binding{{Holder: "dict", Name: "setdefault"}}, Build: pyDictSetdefaultCore}, 0, model.KDict))
}

// The phases a dict builtin resumes in, the low two bits of its state.
const (
	pyProbeFresh = 0
	pyProbeHash  = 1
	pyProbeEq    = 2
	pyProbeSlow  = 3
)

// pyDictProbe looks up key Arg(1) in dict Arg(0) as py/runtime dictLookup and dictFind do, across the
// callbacks it needs. hit and miss end the path: hit with the table, the entry holding the key and
// its hash, miss with the table and the hash. A dict whose entries are not a hash table is left to
// slowCall (dict x, key y), whose answer slow ends the path with.
//
// A key pyKeyHash cannot hash is hashed by CallHash. The entries under the hash are tried oldest
// first; one the key is not known to equal or differ from (pyEqKnown) is compared by CallEq, the
// state holding its table and index (phase pyProbeEq) and aux the hash. The run after finds the
// entry still there or starts the search again, as dictFind does after an __eq__ that changed the dict.
func pyDictProbe(b *kbuild.B, slowCall coreout.Call, slow func(ans kbuild.Pair),
	hit func(t, ent, h kbuild.V), miss func(t, h kbuild.V)) {
	key := b.Arg(1)
	state := b.Resume()
	phase := b.And(state, b.Const(3))
	b.If(b.Eq(phase, b.Const(pyProbeSlow)), func() { slow(b.CallAnswer()) })
	t := b.Load32(pyDictObj(b, b.Arg(0)), objCell)
	table := b.Var(b.Const(0))
	b.If(b.NonZero(t), func() {
		b.If(b.And2(b.Eq(b.Load8(t, 0), b.Const(uint64(value.TagMapTable))),
			b.Eq(b.Load32(t, cellBody+value.HTStrideOff), b.Const(uint64(value.HTHashedMapStride)))), func() { table.Set(b.Const(1)) })
	})
	b.If(b.Zero(table.Get()), func() { b.Callback(slowCall, b.Const(pyProbeSlow), b.Const(0), b.Arg(0), key) })
	hv := b.Var(b.Const(0))
	b.IfElse(b.Eq(phase, b.Const(pyProbeHash)), func() { hv.Set(b.CallAnswer().Payload) }, func() {
		b.IfElse(b.Eq(phase, b.Const(pyProbeEq)), func() { hv.Set(b.ResumeAux()) }, func() {
			b.Declining(func() { b.Callback(coreout.CallHash, b.Const(pyProbeHash), b.Const(0), key, key) },
				func() { hv.Set(pyKeyHash(b)) })
		})
	})
	h := hv.Get()
	cur := b.Var(b.ConstI(-1))
	b.If(b.Eq(phase, b.Const(pyProbeEq)), func() {
		i := b.And(b.ShrU(state, 2), b.Const(0x3fffffff))
		same := b.Var(b.Const(0))
		b.If(b.Eq(t, b.ShrU(state, 32)), func() {
			ent := pyTableEntry(b, t, i)
			first := kbuild.Pair{Kind: b.Load64(b.Const(0), int32(mem.HdrCoreCallY)), Payload: b.Load64(b.Const(0), int32(mem.HdrCoreCallY+8))}
			b.If(b.And2(b.Eq(b.Load64(ent, 0), first.Kind), b.Eq(b.Load64(ent, 8), first.Payload)), func() { same.Set(b.Const(1)) })
		})
		b.If(b.NonZero(same.Get()), func() {
			b.If(b.NonZero(b.CallAnswer().Payload), func() { hit(t, pyTableEntry(b, t, i), h) })
			cur.Set(i)
		})
	})
	bucket := b.And(h, b.Sub(b.Load32(t, cellBody+value.HTBucketCntOff), b.Const(1)))
	b.Loop(func(l *kbuild.Loop) {
		best := b.Var(b.Const(uint64(value.HTEmpty)))
		i := b.Var(b.Load32(b.Add(t, b.Shl(bucket, 2)), cellBody+value.HTHeaderSize))
		b.Loop(func(w *kbuild.Loop) {
			b.If(b.Eq(i.Get(), b.Const(uint64(value.HTEmpty))), w.Break)
			b.If(b.And2(b.Eq(pyTableHash(b, pyTableEntry(b, t, i.Get())), h), b.Gt(i.Get(), cur.Get()), b.LtU(i.Get(), best.Get())),
				func() { best.Set(i.Get()) })
			i.Set(pyTableNext(b, t, i.Get()))
		})
		b.If(b.Eq(best.Get(), b.Const(uint64(value.HTEmpty))), l.Break)
		cur.Set(best.Get())
		ent := pyTableEntry(b, t, best.Get())
		stored := kbuild.Pair{Kind: b.Load64(ent, 0), Payload: b.Load64(ent, 8)}
		b.If(b.Ne(stored.Kind, b.Const(value.KindMissing)), func() {
			known, eq := pyEqKnown(b, stored, key)
			b.If(b.Zero(known), func() {
				at := b.Or(b.Shl(t, 32), b.Or(b.Shl(best.Get(), 2), b.Const(pyProbeEq)))
				b.Callback(coreout.CallEq, at, h, stored, key)
			})
			b.If(b.NonZero(eq), func() { hit(t, ent, h) })
		})
	})
	miss(t, h)
}

// pyDictArgc raises as dict.name's argument parsing does when the call has fewer than 1 or more than
// 2 arguments past the receiver.
func pyDictArgc(b *kbuild.B, name string) {
	argc := b.Argc()
	b.If(b.Zero(argc), b.Decline)
	b.If(b.LtU(argc, b.Const(2)), func() {
		b.Raise("TypeError", name+" expected at least 1 argument, got %d", b.Sub(argc, b.Const(1)))
	})
	b.If(b.GtU(argc, b.Const(3)), func() {
		b.Raise("TypeError", name+" expected at most 2 arguments, got %d", b.Sub(argc, b.Const(1)))
	})
}

// pyDictDefault answers the call's default (Arg(2)), or None without one.
func pyDictDefault(b *kbuild.B) {
	b.If(b.Eq(b.Argc(), b.Const(3)), func() { b.Answer(b.Arg(2).Kind, b.Arg(2).Payload) })
	b.AnswerKind(model.KNone, b.Const(0))
}

// pyDictGetCore is dict.get(key[, default]): the value under the key, else the default or None.
func pyDictGetCore(b *kbuild.B) {
	pyDictArgc(b, "get")
	pyDictProbe(b, coreout.CallDictGet, func(ans kbuild.Pair) {
		b.If(b.Eq(ans.Kind, b.Const(value.KindMissing)), func() { pyDictDefault(b) })
		b.Answer(ans.Kind, ans.Payload)
	}, func(_, ent, _ kbuild.V) { b.Answer(b.Load64(ent, 16), b.Load64(ent, 24)) },
		func(_, _ kbuild.V) { pyDictDefault(b) })
}

// pyDictPopCore is dict.pop(key[, default]): the value under the key, its entry removed, the key let
// go of (pyReleaseEach) and the value's reference passing to the answer; a missing key answers the
// default, or is a KeyError of the key (CallKeyError).
func pyDictPopCore(b *kbuild.B) {
	pyDictArgc(b, "pop")
	missing := func() {
		b.If(b.Eq(b.Argc(), b.Const(3)), func() { b.Answer(b.Arg(2).Kind, b.Arg(2).Payload) })
		b.Callback(coreout.CallKeyError, b.Const(pyProbeSlow), b.Const(0), b.Arg(1), b.Arg(1))
	}
	pyDictProbe(b, coreout.CallDictPop, func(ans kbuild.Pair) {
		b.If(b.Eq(ans.Kind, b.Const(value.KindMissing)), missing)
		b.Answer(ans.Kind, ans.Payload)
	}, func(t, ent, _ kbuild.V) {
		kk, kp := b.Load64(ent, 0), b.And(b.Load64(ent, 8), b.Const(0xffffffff))
		pyReleaseEach(b, b.Const(1), func(visit func(k, p kbuild.V)) { visit(kk, kp) })
		vk, vp := b.Load64(ent, 16), b.Load64(ent, 24)
		pyDropRef(b, vk, b.And(vp, b.Const(0xffffffff)))
		pyTableRemove(b, t, ent)
		b.Answer(vk, vp)
	}, func(_, _ kbuild.V) { missing() })
}

// pyDictSetdefaultCore is dict.setdefault(key[, default]): the value under the key, else the default
// (None) added under it and answered. The default goes to the end of the table when it has room and
// the dict is not watched (pyDictGrows); otherwise CallDictInsert adds it, growing the table.
func pyDictSetdefaultCore(b *kbuild.B) {
	pyDictArgc(b, "setdefault")
	// A unicode table given a key not a str resizes before the lookup (PyDict_SetDefault): Go's
	// dictSetdefault, as for a dict with no table.
	b.If(b.And2(b.Zero(b.And(b.Resume(), b.Const(3))), b.Ne(b.Arg(1).Kind, b.Const(value.KindString))), func() {
		t := b.Load32(pyDictObj(b, b.Arg(0)), objCell)
		b.If(b.NonZero(t), func() {
			b.If(b.And2(b.Eq(b.Load8(t, 0), b.Const(uint64(value.TagMapTable))),
				b.Eq(b.Load32(t, cellBody+value.HTStrideOff), b.Const(uint64(value.HTHashedMapStride)))), func() {
				b.If(pyTableUnicode(b, t), func() {
					b.Callback(coreout.CallDictSetdefault, b.Const(pyProbeSlow), b.Const(0), b.Arg(0), b.Arg(1))
				})
			})
		})
	})
	pyDictProbe(b, coreout.CallDictSetdefault, func(ans kbuild.Pair) { b.Answer(ans.Kind, ans.Payload) },
		func(_, ent, _ kbuild.V) { b.Answer(b.Load64(ent, 16), b.Load64(ent, 24)) },
		func(t, h kbuild.V) {
			obj := pyDictObj(b, b.Arg(0))
			used := b.Load32(t, cellBody+value.HTUsedOff)
			watched := b.NonZero(b.And(b.Load32(obj, cellBody+value.ObjFlagsOff), b.Const(uint64(value.ObjAppendProto))))
			empty := b.And(pyTableMeta(b, t), b.Const(uint64(value.PyKeysEmpty)))
			// An __eq__ ran in the lookup: the dict is as it left it, and PyDict_SetDefault's steps
			// before the lookup are past. The empty keys then resize unicode (insertion_resize(mp, 1)),
			// and a unicode table takes a key not a str as it is.
			looked := b.Eq(b.And(b.Resume(), b.Const(3)), b.Const(pyProbeEq))
			// A table of no usable entry resizes here (pyDictRoom) only in a first run: a room asked for
			// after a callback would run the callback again.
			fresh := b.Zero(b.And(b.Resume(), b.Const(3)))
			slow := b.Var(b.Const(0))
			b.If(b.Or2(watched, b.And2(b.Zero(empty), b.Or2(b.And2(b.NotC(fresh), pyTableNoRoom(b, t, used)),
				b.And2(b.NotC(looked), b.And2(pyTableUnicode(b, t), b.Ne(b.Arg(1).Kind, b.Const(value.KindString))))))), func() { slow.Set(b.Const(1)) })
			b.If(b.NonZero(slow.Get()), func() {
				b.If(looked, func() { b.Callback(coreout.CallDictInsertLooked, b.Const(pyProbeSlow), h, b.Arg(0), b.Arg(1)) })
				b.Callback(coreout.CallDictInsert, b.Const(pyProbeSlow), h, b.Arg(0), b.Arg(1))
			})
			tv := b.Var(t)
			b.IfElse(b.NonZero(empty), func() {
				m := b.Var(pyKindBit(b, b.Arg(1).Kind))
				b.If(looked, func() { m.Set(b.Const(0)) })
				pySetTableMeta(b, t, m.Get())
			}, func() { pyDictRoom(b, obj, tv) })
			vk, vp := b.Var(b.Const(model.KNone)), b.Var(b.Const(0))
			b.If(b.Eq(b.Argc(), b.Const(3)), func() {
				vk.Set(b.Arg(2).Kind)
				vp.Set(b.Arg(2).Payload)
			})
			pyTableAppend(b, tv.Get(), b.Load32(tv.Get(), cellBody+value.HTUsedOff), b.Arg(1).Kind, b.Arg(1).Payload, vk.Get(), vp.Get(), h)
			b.Answer(vk.Get(), vp.Get())
		})
}
