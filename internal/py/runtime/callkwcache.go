package runtime

import (
	"encoding/binary"
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// fillCallKw records at entry e of a keyword call in frame (the callee in slot b, its positionals
// from slot first, npos slots of them counting an unbound self, then nkw values and their names)
// which parameter of a function with no *args or **kwargs each keyword names (value.PyICCallKw),
// for the call template to bind them for a callee of the same code. No keyword may name a
// positional or a positional-only parameter, nor two the same; the parameters no keyword names past
// the positionals take their linked defaults, which the template checks are there.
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
	params := c.params
	if c.kwonly {
		params += int(pf.KwOnly)
	}
	n := b + 1 + npos - first
	if !c.simple && !c.kwonly || nkw > value.PyCallKwMax || n+nkw > params || params > len(pf.Params) || params > 64 {
		return
	}
	var to [value.PyCallKwMax]byte
	var named uint64
	for i := range nkw {
		p := slices.Index(pf.Params[:params], r.nameString(mem.Ref(r.get(frame, b+1+npos+nkw+i).Payload)))
		if p < n || p < int(pf.PosOnly) || named&(1<<p) != 0 {
			return
		}
		named |= 1 << p
		to[i] = byte(p)
	}
	u := n
	for u < params && named&(1<<u) != 0 {
		u++
	}
	key := binary.LittleEndian.Uint32(to[:4])
	index := binary.LittleEndian.Uint32(to[4:])
	r.icSet(s, e, value.PyICCallKw, ver, uint32(fi), key, index, uint32(u), Value{})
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
