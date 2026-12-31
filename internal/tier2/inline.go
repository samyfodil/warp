package tier2

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// inlinable reports whether callee's body can be built into a caller: a small plain function whose
// frame holds nothing but its registers.
func inlinable(callee *Fn, opt Options) bool {
	p := callee.Proto
	if declineFn(callee, opt.MaxInlineInstrs) != "" || p.UsesArguments || p.HasRest || p.UsesSuper ||
		p.UsesNewTarget || p.IsClassCtor || p.DerivedCtor || p.HasEnvSlots() || p.UsesContext {
		return false
	}
	if !p.Strict {
		// A sloppy callee's this is the caller's bound by the call's rules: only one that never
		// reads it.
		for ip := 0; ip < callee.Len(); ip++ {
			if op, _, _, _ := callee.Instr(ip); op == bytecode.OpLoadThis {
				return false
			}
		}
	}
	return true
}

// inlineCall builds call instruction ip's callee into the function when feedback names one small
// JS callee, and reports whether it did. The callee's guards deopt through frame states whose Outer
// is the call's; an inlined body has no safe point, so the attempt is abandoned at the first one.
func (fr *frame) inlineCall(ip int, a, base, argc uint16) bool {
	b := fr.b
	if !b.opt.Inline || b.fb == nil || fr.depth+1 > b.opt.MaxInlineDepth {
		return false
	}
	callee, ok := b.fb.Callee(fr.fn, ip)
	if !ok || !inlinable(callee, b.opt) || b.inlined+callee.Len() > (b.opt.MaxGrowth-1)*b.f.Fn.Len() {
		return false
	}
	st := fr.state(ip)
	fv := fr.tagged(fr.use(base+1, ip))
	thisV := fr.tagged(fr.use(base, ip))
	args := make([]*Value, argc)
	for i := range args {
		args[i] = fr.use(base+2+uint16(i), ip)
	}
	call := fr.cur
	nVals, nBlocks, saved, inlined := len(call.Values), len(b.f.Blocks), b.inlined, len(b.f.Inlined)
	chk := fr.val(OpCheckCallee, RepTagged, ip, fv)
	chk.Aux, chk.State = int64(callee.Ref), st
	done := func() (ok bool) {
		defer func() {
			if r := recover(); r != nil {
				if _, is := r.(abortInline); !is {
					panic(r)
				}
				ok = false
			}
		}()
		cfr, why := b.newFrame(callee, fr.depth+1)
		if why != "" {
			return false
		}
		cfr.outer, cfr.this, cfr.callee = st, thisV, chk
		entry := b.f.NewBlock(BlockPlain, 0)
		entry.Depth = uint8(cfr.depth)
		undef := b.f.NewValue(entry, OpConst, RepTagged, 0)
		undef.AuxV = value.Undefined
		zero := b.f.NewValue(entry, OpConst, RepTagged, 0)
		defs := make([]*Value, cfr.nregs)
		for r := range defs {
			switch {
			case r < int(callee.Proto.NumParams) && r < len(args):
				defs[r] = args[r]
			case r < int(callee.Proto.NumParams):
				defs[r] = undef
			default:
				defs[r] = zero // a fresh window's slot: Number(+0)
			}
		}
		entry.bst().defs = defs
		AddEdge(call, entry)
		if cfr.run(entry) != "" || len(cfr.rets) == 0 {
			return false
		}
		b.inlined += callee.Len()
		cont := b.f.NewBlock(BlockPlain, ip+1)
		cont.Depth = uint8(fr.depth)
		for _, r := range cfr.rets {
			AddEdge(r.from, cont)
		}
		res := cfr.rets[0].v
		if len(cfr.rets) > 1 {
			res = b.f.newValue(cont, OpPhi, RepTagged, ip, nil)
			res.Aux = int64(a) // the call's destination
			for _, r := range cfr.rets {
				arg := fr.taggedAt(r.from, r.v)
				res.Args = append(res.Args, arg)
				arg.Uses++
			}
			cont.Values = append(cont.Values, res)
		}
		cs := cont.bst()
		cs.defs, cs.sealed, cs.filled, cs.varPred = make([]*Value, fr.nregs), true, true, call
		fr.cur, fr.stIP = cont, -1
		fr.write(a, res)
		// A nested inline marked its own callee's values already.
		for _, blk := range b.f.Blocks[nBlocks:] {
			for _, v := range blk.Values {
				if blk != cont && v.In == nil {
					v.In = callee
				}
				if fr.depth == 0 && blk != cont {
					v.Call = int32(ip) + 1
				}
			}
		}
		if fr.depth == 0 {
			for _, v := range call.Values[nVals:] {
				v.Call = int32(ip) + 1
			}
		}
		b.f.Inlined = append(b.f.Inlined, callee)
		return true
	}()
	if !done {
		call.Values = call.Values[:nVals]
		call.Succs = nil
		b.f.Blocks = b.f.Blocks[:nBlocks]
		b.inlined = saved
		b.f.Inlined = b.f.Inlined[:inlined]
	}
	return done
}
