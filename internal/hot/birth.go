//go:build arm64 || amd64

package hot

import (
	"sync/atomic"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

var _ = [1]struct{}{}[tier2.MaxAppends-value.MaxBirthAppends]

// A birthStub is a birth's slow path: the registers kept in the spill cell while Go births the object,
// and loaded back before the body goes on at done with the object in register d, or deoptimizes
// (deopt) when Go births none.
type birthStub struct {
	index int // in emitter.births
	d, f  int // the result's register and the constructor's (-1: a literal)
	live  []spillReg
	done  int
	deopt stub
}

// A spillReg is a register holding a value as how says (held).
type spillReg struct{ reg, how int }

// birthSlot is the arena offset of slot n of the spill cell: slot 0 is Go's result, then the
// constructor and the registers.
func (e *emitter) birthSlot(n int) uint32 { return e.birthSpill + uint32(n)*mem.SlotSize }

// birthCellsReach reports whether req's birth caches and spill cell end within 2 GiB of the arena's
// base, as amd64 code addresses them, by a 32-bit displacement.
func birthCellsReach(req *baseline.Tier2Request) bool {
	return uint64(req.Births)+tier2.MaxBirthSites*value.BirthSize <= 1<<31 &&
		uint64(req.Spill)+baseline.BirthSpillSlots*mem.SlotSize <= 1<<31
}

// birth emits v, an OpNewObject, OpNewInstance or OpCheckBirth, st its state's write-back.
func (e *emitter) birth(i, j int, v *tier2.Value, st []store) {
	if e.birthCache == 0 {
		e.fail("a birth with no cache")
		return
	}
	site := &e.f.Births[v.Aux]
	f, virtual := -1, v.Op == tier2.OpCheckBirth
	if len(v.Args) > 0 {
		x, ok := e.vecOf(v.Args[0])
		if !ok {
			return
		}
		f = x
	}
	var live []spillReg
	for r, x := range e.gpv {
		if x != nil {
			live = append(live, spillReg{r, held(x)})
		}
	}
	for r, x := range e.fpv {
		if x != nil {
			live = append(live, spillReg{r, held(x)})
		}
	}
	e.release(i, j, v)
	d := e.def(v)
	if e.err != nil {
		return
	}
	cache := e.birthCache + uint32(v.Aux)*value.BirthSize
	var sites []int
	if e.stressAt != 0 {
		sites = append(sites, e.h.Stress(e.stressAt, e.stressEvery))
	}
	if virtual {
		sites = append(sites, e.h.CheckBirth(d, f, cache)...)
	} else {
		sites = append(sites, e.h.Birth(d, f, site.Cap, cache)...)
	}
	b := &birthStub{index: len(e.births), d: d, f: f, live: live, done: e.h.Len(),
		deopt: stub{stores: st, pc: v.State.PC, origin: v.Origin(), state: v.State}}
	spill := 1 + len(live)
	if f >= 0 {
		spill++
	}
	meta := baseline.Birth{PC: int32(v.State.Root().PC), Cache: cache, Ctor: f >= 0, Cap: site.Cap, Spill: spill, Virtual: virtual}
	for _, a := range site.Appends {
		meta.Appends = append(meta.Appends, baseline.BirthAppend{Parent: a.Parent, Key: a.Const, Set: a.Set})
	}
	e.births = append(e.births, meta)
	e.stubs = append(e.stubs, stub{sites: sites, birth: b})
	if !virtual {
		inlineBirths.Add(1)
	}
}

// birthSlow emits b: the registers into the spill cell, the exit to Go, and, where Go resumes it, the
// registers back and the object.
func (e *emitter) birthSlow(b *birthStub) {
	n := 1
	if b.f >= 0 {
		e.h.SpillVec(e.birthSlot(n), b.f)
		n++
	}
	first := n
	for _, s := range b.live {
		at := e.birthSlot(n)
		n++
		switch s.how {
		case heldF64:
			e.h.SpillNum(at, s.reg)
		case heldVec:
			e.h.SpillVec(at, s.reg)
		case heldObjRef:
			e.h.SpillWord(at, s.reg, value.KindObject)
		case heldBoxRef:
			e.h.SpillWord(at, s.reg, value.KindBox)
		default:
			e.h.SpillWord(at, s.reg, value.KindNumber) // an int32 or a boolean, as a word
		}
	}
	e.h.BirthExit(e.birthBase + b.index)
	resume := e.h.Len()
	for k, s := range b.live {
		at := e.birthSlot(first + k)
		switch s.how {
		case heldF64:
			e.h.UnspillNum(s.reg, at)
		case heldVec:
			e.h.UnspillVec(s.reg, at)
		default:
			e.h.UnspillWord(s.reg, at)
		}
	}
	none := e.h.Born(b.d, e.birthSlot(0))
	if !e.h.Patch(e.h.Jump(), b.done) {
		e.fail("a birth's resume out of reach")
	}
	e.births[b.index].Resume = int32(e.base + resume)
	e.pcs = append(e.pcs, uint64(e.base+resume)<<32|uint64(uint32(e.births[b.index].PC)))
	b.deopt.sites = []int{none}
	e.stubs = append(e.stubs, b.deopt)
}

// appendProp emits v, an OpAppendProp.
func (e *emitter) appendProp(v *tier2.Value) {
	o := e.use(v.Args[0])
	c := content(v.Args[1])
	x, slot := 0, -1
	switch {
	case c.Op == tier2.OpConst || c.Op == tier2.OpLoadConst:
	case inReg(c):
		x = e.use(c)
	default:
		if slot = e.slotOf(c); slot < 0 {
			e.fail("an append of a value no slot holds")
			return
		}
	}
	site, at := int(v.AuxV.Payload>>8), uint32(v.AuxV.Payload&0xFF)
	idx := tier2.PropOwn(v.Aux)
	e.h.AppendEntry(o, tier2.PropKey(v.Aux), idx, e.birthCache+uint32(site)*value.BirthSize+value.BirthShapesOff+4*at)
	switch {
	case c.Op == tier2.OpConst:
		k := constTagged(c)
		e.h.StoreFieldImm(idx, uint32(k.Kind), k.Payload)
	case c.Op == tier2.OpLoadConst:
		e.h.LoadPool(scratchFP, uint16(c.Aux))
		e.h.AppendVec(idx, scratchFP)
	case slot >= 0:
		e.h.LoadVec(scratchFP, uint16(slot))
		e.h.AppendVec(idx, scratchFP)
	case inVec(c):
		e.h.AppendVec(idx, x)
	case held(c) == heldI32:
		e.h.I32ToF64(scratchFP, x)
		e.h.StoreFieldNum(idx, value.KindNumber, scratchFP, true)
	case held(c) == heldF64:
		e.h.StoreFieldNum(idx, value.KindNumber, x, true)
	default:
		e.h.StoreFieldNum(idx, value.KindBool, x, false)
	}
	inlineAppends.Add(1)
}

// inlineBirths and inlineAppends count the births and appends compiles emitted inline.
var inlineBirths, inlineAppends atomic.Uint64

// InlineBirthsForTest is how many births compiles have emitted inline so far, InlineAppendsForTest
// how many appends.
func InlineBirthsForTest() uint64  { return inlineBirths.Load() }
func InlineAppendsForTest() uint64 { return inlineAppends.Load() }
