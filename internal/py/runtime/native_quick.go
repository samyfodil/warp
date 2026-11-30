package runtime

import (
	"unsafe"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// quickStep runs instruction h of x in frame, which baseline code handed off, as quickOps would when
// it is a call quickCall answers, an item of a list, a tuple or a dict, a dict membership test or an
// identity test, without the interpreter: ran reports whether it did, owed whether a death after it
// holds the last reference to what it holds, left for the caller to release (releaseDeaths).
func (r *Runtime) quickStep(x *fnExec, frame mem.Ref, h int) (ran, owed bool) {
	win := unsafe.Pointer(r.m.SlotPtr(slotOff(frame, 0)))
	reg := func(i uint16) *Value { return (*Value)(unsafe.Add(win, uintptr(i)<<4)) }
	w := x.words[h]
	op, a, b, c := bytecode.WordOp(w), uint16(w>>16), uint16(w>>32), uint16(w>>48)
	var v Value
	switch op {
	case bytecode.OpPyCall:
		if k := reg(b)[0]; k != model.KBuiltin && k != model.KType || !r.quickCallAt(win, a, b, c) {
			return false, false
		}
	case bytecode.OpPyGetItem:
		var ok bool
		if v, ok = r.quickItem(*reg(b), *reg(c)); !ok {
			return false, false
		}
	case bytecode.OpPyContains:
		coll, item := *reg(c), *reg(b)
		if coll[0] != model.KDict || item[0] != value.KindString && item[0] != model.KInt {
			return false, false
		}
		_, i, _, settled := r.dictProbe(mem.Ref(coll[1]), item)
		if !settled {
			return false, false
		}
		v = Bool(i >= 0)
	case bytecode.OpPySetItem:
		if o := *reg(a); o[0] != model.KDict || !r.quickDictSet(mem.Ref(o[1]), *reg(b), *reg(c)) {
			return false, false
		}
	case bytecode.OpPyIs:
		v = Bool(*reg(b) == *reg(c))
	default:
		return false, false
	}
	switch op {
	case bytecode.OpPyGetItem, bytecode.OpPyContains, bytecode.OpPyIs:
		if p := reg(a); uncounted2(v[0], p[0]) {
			*p = v
		} else if !r.quickStore(p, v) {
			return false, false
		}
	}
	for d := x.dws[h]; d != 0; d >>= 16 {
		if d&0xFFFF == 0xFFFF {
			return true, true
		}
		p := reg(uint16(d) - 1)
		if !mayCount(p[0]) {
			*p = Value{}
			continue
		}
		if !quickDec(r.m, *p) {
			return true, true
		}
		*p = Value{}
	}
	return true, false
}
