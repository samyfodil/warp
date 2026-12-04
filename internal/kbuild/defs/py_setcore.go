package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(mutating(kbuild.Def{Name: "PySetAdd", Core: true, Py: []kbuild.Binding{{Holder: "set", Name: "add"}}, Build: pySetAddCore}, 0, model.KSet))
	kbuild.Register(mutating(kbuild.Def{Name: "PySetDiscard", Core: true, Py: []kbuild.Binding{{Holder: "set", Name: "discard"}}, Build: func(b *kbuild.B) { pySetRemoveCore(b, "discard", false) }}, 0, model.KSet))
	kbuild.Register(mutating(kbuild.Def{Name: "PySetRemove", Core: true, Py: []kbuild.Binding{{Holder: "set", Name: "remove"}}, Build: func(b *kbuild.B) { pySetRemoveCore(b, "remove", true) }}, 0, model.KSet))
}

// pySetProbeCore probes the table of set Arg(0) for key Arg(1) as py/runtime setLookup and
// setAddEntry do, across the callbacks it needs; hit and end end the path, hit with the entry holding
// the key, end with the table, the hash, the empty entry that ended the probe and the index of the last
// dummy it passed (pySetNoFree when none).
//
// A key pyKeyHash cannot hash is hashed by CallHash. A stored key under the hash is the key when it is
// the same pair; any other is compared by pyEqKnown or by CallEq, the state holding its table and
// index (phase pyProbeEq) and aux the hash. The run after replays the probe without comparing up to
// that entry, uses the answer there and goes on, or starts the probe again when the entry is no
// longer there, as setLookup does after an __eq__ that changed the set.
func pySetProbeCore(b *kbuild.B, hit func(t, ent kbuild.V), end func(t, h, ent, free kbuild.V)) {
	key := b.Arg(1)
	state := b.Resume()
	phase := b.And(state, b.Const(3))
	t := pySetTable(b, b.Arg(0), false)
	hv := b.Var(b.Const(0))
	b.IfElse(b.Eq(phase, b.Const(pyProbeHash)), func() { hv.Set(b.CallAnswer().Payload) }, func() {
		b.IfElse(b.Eq(phase, b.Const(pyProbeEq)), func() { hv.Set(b.ResumeAux()) }, func() {
			b.Declining(func() { b.Callback(coreout.CallHash, b.Const(pyProbeHash), b.Const(0), key, key) },
				func() { hv.Set(pyKeyHash(b)) })
		})
	})
	h := hv.Get()
	skip, target := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.If(b.Eq(phase, b.Const(pyProbeEq)), func() {
		j := b.And(b.ShrU(state, 2), b.Const(0x3fffffff))
		b.If(b.Eq(t, b.ShrU(state, 32)), func() {
			ent := pySetEntry(b, t, j)
			first := kbuild.Pair{Kind: b.Load64(b.Const(0), int32(mem.HdrCoreCallY)), Payload: b.Load64(b.Const(0), int32(mem.HdrCoreCallY+8))}
			b.If(b.And2(b.Eq(b.Load64(ent, value.PTKeyOff), first.Kind), b.Eq(b.Load64(ent, value.PTKeyOff+8), first.Payload)), func() {
				skip.Set(b.Const(1))
				target.Set(j)
			})
		})
	})
	mask := b.Load32(t, cellBody+value.PTMaskOff)
	i := b.Var(b.And(h, mask))
	perturb := b.Var(h)
	free := b.Var(b.Const(pySetNoFree))
	b.Loop(func(outer *kbuild.Loop) {
		probes := b.Var(b.Const(0))
		b.If(b.LeU(b.Add(i.Get(), b.Const(pySetLinear)), mask), func() { probes.Set(b.Const(pySetLinear)) })
		j := b.Var(i.Get())
		b.Loop(func(l *kbuild.Loop) {
			ent := pySetEntry(b, t, j.Get())
			eh := b.Load64(ent, 0)
			stored := kbuild.Pair{Kind: b.Load64(ent, value.PTKeyOff), Payload: b.Load64(ent, value.PTKeyOff+8)}
			b.IfElse(b.Eq(stored.Kind, b.Const(value.KindMissing)), func() {
				b.IfElse(b.Zero(eh), func() { end(t, h, ent, free.Get()) }, func() {
					b.If(b.Eq(eh, b.Const(value.PTDummyHash)), func() { free.Set(j.Get()) })
				})
			}, func() {
				b.If(b.Eq(eh, h), func() {
					b.IfElse(b.NonZero(skip.Get()), func() {
						b.If(b.Eq(j.Get(), target.Get()), func() {
							skip.Set(b.Const(0))
							b.If(b.NonZero(b.CallAnswer().Payload), func() { hit(t, ent) })
						})
					}, func() {
						b.If(b.And2(b.Eq(stored.Kind, key.Kind), b.Eq(stored.Payload, key.Payload)), func() { hit(t, ent) })
						known, eq := pyEqKnown(b, stored, key)
						b.If(b.Zero(known), func() {
							at := b.Or(b.Shl(t, 32), b.Or(b.Shl(j.Get(), 2), b.Const(pyProbeEq)))
							b.Callback(coreout.CallEq, at, h, stored, key)
						})
						b.If(b.NonZero(eq), func() { hit(t, ent) })
					})
				})
			})
			b.If(b.Zero(probes.Get()), l.Break)
			probes.Set(b.Sub(probes.Get(), b.Const(1)))
			j.Set(b.Add(j.Get(), b.Const(1)))
		})
		perturb.Set(b.ShrU(perturb.Get(), 5))
		i.Set(b.And(b.Add(b.Add(b.Mul(i.Get(), b.Const(5)), b.Const(1)), perturb.Get()), mask))
	})
	b.Decline()
}

// pySetArgc raises as set.name's argument parsing does unless the call has one argument past the
// receiver.
func pySetArgc(b *kbuild.B, name string) {
	argc := b.Argc()
	b.If(b.Zero(argc), b.Decline)
	b.If(b.Ne(argc, b.Const(2)), func() {
		b.Raise("TypeError", "set."+name+"() takes exactly one argument (%d given)", b.Sub(argc, b.Const(1)))
	})
}

// pySetAddCore is set.add(key): a key found leaves the set as it is; one not found goes to the last
// dummy the probe passed, else to the empty entry that ended it, counted one more. A table past 3/5
// full is resized by CallSetResize after the key is written (a run that is not from the Go entry
// declines before it writes).
func pySetAddCore(b *kbuild.B) {
	pySetArgc(b, "add")
	b.If(b.Eq(b.And(b.Resume(), b.Const(3)), b.Const(pyProbeSlow)), func() { b.AnswerKind(model.KNone, b.Const(0)) })
	k := b.Arg(1)
	pySetProbeCore(b, func(_, _ kbuild.V) { b.AnswerKind(model.KNone, b.Const(0)) }, func(t, h, ent, free kbuild.V) {
		b.If(b.Ne(free, b.Const(pySetNoFree)), func() {
			pySetPut(b, t, pySetEntry(b, t, free), k.Kind, k.Payload, h, true)
			b.AnswerKind(model.KNone, b.Const(0))
		})
		fill := b.Load32(t, cellBody+value.PTFillOff)
		mask := b.Load32(t, cellBody+value.PTMaskOff)
		grow := b.GeU(b.Mul(b.Add(fill, b.Const(1)), b.Const(5)), b.Mul(mask, b.Const(3)))
		b.If(b.And2(grow, b.NotC(b.InGo())), b.Decline)
		pySetPut(b, t, ent, k.Kind, k.Payload, h, false)
		b.If(grow, func() {
			used := b.Load32(t, cellBody+value.PTUsedOff)
			b.Callback(coreout.CallSetResize, b.Const(pyProbeSlow), b.Const(0), b.Arg(0), kbuild.Pair{Kind: b.Const(model.KInt), Payload: used})
		})
		b.AnswerKind(model.KNone, b.Const(0))
	})
}

// pySetRemoveCore is set.discard(key) and set.remove(key): the entry of the key turned into a dummy,
// its key let go of (pyReleaseEach) and the used count one less; a missing key is left (discard) or a
// KeyError of the key (remove, CallKeyError).
func pySetRemoveCore(b *kbuild.B, name string, raise bool) {
	pySetArgc(b, name)
	pySetProbeCore(b, func(t, ent kbuild.V) {
		kk, kp := b.Load64(ent, value.PTKeyOff), b.And(b.Load64(ent, value.PTKeyOff+8), b.Const(0xffffffff))
		pyReleaseEach(b, b.Const(1), func(visit func(k, p kbuild.V)) { visit(kk, kp) })
		b.Store64(ent, 0, b.Const(value.PTDummyHash))
		b.Store64(ent, value.PTKeyOff, b.Const(value.KindMissing))
		b.Store64(ent, value.PTKeyOff+8, b.Const(0))
		b.Store32(t, cellBody+value.PTUsedOff, b.Sub(b.Load32(t, cellBody+value.PTUsedOff), b.Const(1)))
		b.AnswerKind(model.KNone, b.Const(0))
	}, func(_, _, _, _ kbuild.V) {
		if raise {
			b.Callback(coreout.CallKeyError, b.Const(pyProbeSlow), b.Const(0), b.Arg(1), b.Arg(1))
		}
		b.AnswerKind(model.KNone, b.Const(0))
	})
}
