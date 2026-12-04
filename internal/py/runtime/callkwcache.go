package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// fillCallKw records at entry e of a keyword call in frame (the callee in slot b, its positionals
// from slot first, npos slots of them counting an unbound self, then nkw values and their names)
// that a plain function's keywords name its parameters right after the positionals, in order: such
// a call binds as a call of the positionals and the values would, which the call template makes
// for a callee of the same code. No keyword may name a positional-only parameter.
func (r *Runtime) fillCallKw(s *icSites, e int, frame mem.Ref, b, first, npos, nkw int) {
	callee := r.get(frame, b)
	if e < 0 || callee.Kind != value.KindFunction || !r.icTakesFills(s, e) {
		return
	}
	fi := r.funcIndex(callee)
	ver := uint32(first - b)
	if r.icWord(s, e, value.PyICKindOff)&value.PyICKindMask == value.PyICCallKw &&
		r.icWord(s, e, value.PyICOwnerOff) == uint32(fi) && r.icWord(s, e, value.PyICVersionOff) == ver {
		return
	}
	c := r.callOf(fi)
	pf := r.pyFunc(fi)
	n := b + 1 + npos - first
	if !c.simple || n < int(pf.PosOnly) || n+nkw > c.params || n+nkw > len(pf.Params) {
		return
	}
	for i := range nkw {
		if r.nameString(mem.Ref(r.get(frame, b+1+npos+nkw+i).Payload)) != pf.Params[n+i] {
			return
		}
	}
	r.icSet(s, e, value.PyICCallKw, ver, uint32(fi), 0, 0, 0, Value{})
}

// callKwWhy says what of function fi's parameters keeps a keyword call of it out of fillCallKw: a
// *args, a **kwargs or keyword-only parameters; nothing for a call whose keywords miss the order.
func (r *Runtime) callKwWhy(fi int) string {
	pf := r.pyFunc(fi)
	switch {
	case pf.VarKw:
		return " varkw"
	case pf.VarArgs:
		return " varargs"
	case pf.KwOnly != 0:
		return " kwonly"
	}
	return " order"
}
