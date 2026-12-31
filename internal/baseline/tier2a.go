//go:build arm64 || amd64

package baseline

import (
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// relinkTier2A is Option A's second tier (docs/74 §3): the body is the function linked again, each
// site whose feedback names what it saw getting a template specialized to it ahead of its baseline
// template (TemplateBuf.Hot), which runs when a guard of the specialized one fails, so it never
// deoptimizes. A property read or write: the site's own receiver entry, or for a read the prototype
// and its entry, as immediates (no cache cell, no kernel). A call: the one JavaScript function of the
// unit it called, entered directly with its frame known (no call kernel).
type relinkTier2A struct{}

func (relinkTier2A) Compile(req *Tier2Request) (*Tier2Code, error) {
	var k Linker
	k.hot = req.Feedback
	return k.LinkBody(req)
}

func init() { RegisterTier2("a", relinkTier2A{}) }

// hotOp appends instruction pc's specialized template to l's code when the feedback names what its
// site saw: the instruction's baseline template follows it.
func (k *Linker) hotOp(l *Linked, pc int, op bytecode.Op, a, b, c uint16) {
	i, found := slices.BinarySearchFunc(k.hot.Sites, int32(pc), func(s SiteFeedback, pc int32) int { return int(s.PC - pc) })
	if !found {
		return
	}
	s, ok := k.hotSite(&k.hot.Sites[i], op)
	if !ok {
		return
	}
	mark := k.tb.KernelsAt(len(l.Code))
	t, ok := k.tb.Hot(op, a, b, c, s)
	if !ok {
		k.tb.DropKernels(mark)
		return
	}
	base := len(l.Code)
	l.Code = append(l.Code, t.Code...)
	for _, x := range t.Exits {
		k.handoffs = append(k.handoffs, Handoff{At: base + x, SourcePC: uint32(pc), Call: op == bytecode.OpCall})
	}
	for _, e := range t.Edges {
		k.fixes = append(k.fixes, fix{at: int32(base + e.Off), kind: e.Kind, pc: int32(pc)})
	}
}

// hotSite is what site f, of instruction op, gives a specialized template: a property access's own
// entry (the inline cache's last own hit, entry 0 when it filled none, unless it hit a prototype), and
// a read's second own entry and its two prototype arms; a call's callee when it is one function of the unit that the call kernel
// enters directly, with no arguments object, count or rest array, its frame from its prototype.
func (k *Linker) hotSite(f *SiteFeedback, op bytecode.Op) (HotSite, bool) {
	var s HotSite
	switch op {
	case bytecode.OpGetProp, bytecode.OpSetProp:
		own := f.IC[value.ICIndexOff/4]
		for w := 0; op == bytecode.OpGetProp && w < value.ICWays; w++ {
			tok, h := f.IC[(value.ICWayShapeOff+w*value.ICWaySize)/4], f.IC[(value.ICWayHandlerOff+w*value.ICWaySize)/4]
			kind := h >> value.ICKindShift
			if kind == value.ICLoadProto && tok != value.ICWayEmpty {
				tok = f.IC[(value.ICWayDataOff+w*value.ICWaySize)/4]
			}
			if idx := h & value.ICHandlerIndex; tok != value.ICWayEmpty && (kind == value.ICLoadProtoByProto || kind == value.ICLoadProto) && idx < value.DirectProps {
				if s.Proto == 0 {
					s.Proto, s.ProtoIdx = tok, idx
				} else if s.Proto2 == 0 && tok != s.Proto {
					s.Proto2, s.ProtoIdx2 = tok, idx
				}
			}
		}
		if own < value.DirectProps && (own != 0 || s.Proto == 0) {
			s.Own = own + 1
		}
		return s, s.Own != 0 || s.Own2 != 0 || s.Proto != 0
	case bytecode.OpCall:
		art, self := k.at.art, k.at.self
		local := int(f.Callee) - 1 - (self - k.at.fi)
		if f.Callee == 0 || f.Callee == CalleeMegamorphic || f.Callee2 != 0 || local < 0 || local >= len(art.Funcs) || art.Lang != bytecode.LangJS {
			return s, false
		}
		fn := &art.Funcs[local]
		if fn.UsesArguments || fn.HasRest || fn.IsGenerator || fn.IsAsync || fn.UsesNewTarget || fn.UsesSuper ||
			fn.IsClassCtor || fn.EnvRole != bytecode.EnvNone {
			return s, false
		}
		slots := uint32(fn.NumRegs) + uint32(fn.JSMetaSlots())
		zero := slots
		if fn.JSMetaSlots() <= 3 {
			zero = uint32(fn.NumRegs) // the call writes the three metadata slots
		}
		s.Callee, s.Self = f.Callee, uint32(self)
		s.CallEntry = HotCallee{Frame: mem.FrameHeaderSize + slots*mem.SlotSize, Meta: uint32(fn.NumRegs) * mem.SlotSize,
			Params: uint32(fn.NumParams), Zero: zero * mem.SlotSize, Strict: fn.Strict}
		return s, true
	}
	return s, false
}
