package kbuild

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// realmWords are the machine header's words of the running realm (loadRealm publishes them), as
// [from, to) byte ranges. A builtin answers for its own realm, the one a call from Go switches to; a
// call from machine code into another realm's builtin runs in the caller's.
var realmWords = [][2]int64{
	{mem.HdrGlobalThisPayload, mem.HdrGlobalThisPayload + 8},
	{mem.HdrObjectProto, mem.HdrLegacyArgsAcc + 8},
	{mem.HdrPromiseProto, mem.HdrPromiseProto + 4},
	{mem.HdrRealmProtos, mem.HdrRealmProtos + 4},
}

// noteLoad records a load of a realm word: its kernel takes ownRealm at its entry.
func (b *B) noteLoad(base V, disp int32) {
	if b.anyRealm > 0 || base.v == nil || base.v.Op != tier2.OpConst {
		return
	}
	at := base.v.Aux + int64(disp)
	for _, w := range realmWords {
		if at >= w[0] && at < w[1] {
			b.readsRealm = true
		}
	}
}

// ownRealm declines a call from machine code to a function of a realm other than the running one,
// which Go runs again in the function's realm; a function cell whose realm is not recorded declines
// too. While the VM has one realm (no realm table), there is nothing to test.
func (b *B) ownRealm() {
	b.If(b.And2(b.NonZero(b.Load32(b.Const(0), mem.HdrRealmTab)), b.NotC(b.InGo())), func() {
		cell := b.Load32(b.And(b.Fn().Payload, b.Const(0xffffffff)), mem.CellHeaderSize+value.ObjInternalOff)
		b.If(b.Zero(cell), b.Decline)
		b.If(b.Ne(b.Load8(cell, 0), b.Const(uint64(value.TagFuncCell))), b.Decline)
		realm := b.And(b.ShrU(b.Load32(cell, mem.CellHeaderSize+value.FuncFlagsOff), value.FuncFlagRealmShift), b.Const(0xff))
		b.If(b.Ne(realm, b.Add(b.Load8(b.Const(0), mem.HdrRealmID), b.Const(1))), b.Decline)
	})
}

// AnyRealm runs body, whose loads of realm words are for a proof that holds in whichever realm runs
// the kernel: they take no ownRealm.
func (b *B) AnyRealm(body func()) {
	b.anyRealm++
	body()
	b.anyRealm--
}
