//go:build arm64 || amd64

package hot

import (
	"slices"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

var _ = [1]struct{}{}[(tier2.MaxVirtualWords+1)/(baseline.BirthSpillSlots+1)]

// virtuals is the objects frame state s holds that the code never made (tier2.OpVirtualObject), each
// with the slots of the frames that hold it, and the values a deoptimization makes them from, which
// the code spills from slot 1 of the spill cell on.
func (e *emitter) virtuals(s *tier2.FrameState) (objs []baseline.DeoptObject, vals []*tier2.Value) {
	index := map[*tier2.Value]int{}
	spill := func(v *tier2.Value) int {
		vals = append(vals, v)
		return len(vals)
	}
	note := func(x *tier2.Value, frame int, slot uint16) {
		if x == nil || x.Op != tier2.OpVirtualObject {
			return
		}
		birth := root(x.Args[0])
		i, ok := index[birth]
		if !ok {
			site := &e.f.Births[x.Aux>>8]
			o := baseline.DeoptObject{Cap: site.Cap, Ctor: site.Ctor != nil, Proto: spill(birth)}
			var keys []uint16
			for at := int(x.Aux&0xFF) - 1; at >= 0; at = site.Appends[at].Parent {
				keys = append(keys, site.Appends[at].Const)
			}
			slices.Reverse(keys)
			for k, arg := range x.Args[1:] {
				f := baseline.DeoptField{Key: keys[k], Pool: -1}
				switch c := content(arg); c.Op {
				case tier2.OpConst:
					f.Value = constTagged(c)
				case tier2.OpLoadConst:
					f.Pool = int(c.Aux)
				default:
					f.Spill = spill(c)
				}
				o.Fields = append(o.Fields, f)
			}
			i = len(objs)
			index[birth] = i
			objs = append(objs, o)
		}
		objs[i].Into = append(objs[i].Into, baseline.DeoptSlot{Frame: frame, Slot: slot})
	}
	for r, x := range s.Root().Regs {
		note(x, 0, uint16(r))
	}
	for k, f := range frameChain(s) {
		for r, x := range f.Regs {
			note(x, k+1, uint16(r))
		}
		if f.Meta {
			note(f.This, k+1, f.Fn.Proto.NumRegs+1)
			note(f.Callee, k+1, f.Fn.Proto.NumRegs+2)
		}
	}
	return objs, vals
}

// spills reports whether sts writes a virtual object's values.
func spills(sts []store) bool {
	return slices.ContainsFunc(sts, func(st store) bool { return st.spill != 0 })
}

// writeSpills writes the values of sts' virtual objects to the spill cell.
func (e *emitter) writeSpills(sts []store) {
	for _, st := range sts {
		if st.spill == 0 {
			continue
		}
		at := e.birthSlot(st.spill)
		switch {
		case st.remat != nil:
			e.remat(st.remat, gpScratch, st.rslot)
			e.h.SpillWord(at, gpScratch, value.KindBool)
		case st.from >= 0:
			e.h.LoadVec(scratchFP, uint16(st.from))
			e.h.SpillVec(at, scratchFP)
		case st.pool >= 0:
			e.h.LoadPool(scratchFP, uint16(st.pool))
			e.h.SpillVec(at, scratchFP)
		case st.reg < 0:
			// A constant: the descriptor holds it (baseline.DeoptField), a prototype is never one.
			e.fail("a constant to spill")
		case st.held == heldI32:
			e.h.I32ToF64(scratchFP, st.reg)
			e.h.SpillNum(at, scratchFP)
		case st.held == heldF64:
			e.h.SpillNum(at, st.reg)
		case st.held == heldVec:
			e.h.SpillVec(at, st.reg)
		case st.held == heldObjRef:
			e.h.SpillWord(at, st.reg, value.KindObject)
		case st.held == heldBool:
			e.h.SpillWord(at, st.reg, value.KindBool)
		default:
			e.fail("a box as a field")
		}
	}
}
