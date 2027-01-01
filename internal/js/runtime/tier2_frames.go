package runtime

// A template of an inlined body's instruction runs on frames tier-2 code pushed for it
// (shared.InlineFrame): the window is the innermost body's and the running function still the tier-2
// one. A stack walk and Go take the callee's own function there.

import (
	"github.com/samyfodil/warp/internal/mem"
	shared "github.com/samyfodil/warp/internal/vm"
)

// inlineAt is the template run on pushed frames that code offset off of flat function idx is in.
func (vm *VM) inlineAt(idx, off int) (shared.InlineFrame, bool) {
	if idx < 0 || idx >= len(vm.nat.Fns) {
		return shared.InlineFrame{}, false
	}
	f := vm.nat.Fns[idx]
	if f == nil || f.Tier2 == nil {
		return shared.InlineFrame{}, false
	}
	return f.Tier2.InlineAt(off)
}

// inlineRecord is a call's resume, offset off of flat function fn, as a walk takes it: one in a
// template run on pushed frames is the callee's own.
func (vm *VM) inlineRecord(fn, off int) (int, int) {
	if x, ok := vm.inlineAt(fn, off); ok {
		return int(x.Fn), int(x.Resume)
	}
	return fn, off
}

// enterInline has the running activation, frame, be the callee's of a template run on pushed frames
// that code offset off of flat function idx is in, for Go's step of an instruction of it: the function
// it is then, and the HdrCurrent word to put back before the template goes on.
func (vm *VM) enterInline(frame mem.Ref, idx, off int) (int, uint64, bool) {
	x, ok := vm.inlineAt(idx, off)
	if !ok {
		return idx, 0, false
	}
	vm.mem.WriteUint64(mem.HdrCurrent, uint64(uint32(frame))|uint64(uint32(x.Fn))<<32)
	return int(x.Fn), uint64(uint32(frame)) | uint64(uint32(idx))<<32, true
}

// walkCallRecord is readNativeCallRecord as a stack walk takes it (inlineRecord).
func (vm *VM) walkCallRecord(frame mem.Ref, numRegs uint16) (mem.Ref, int, int) {
	c, fn, off, _ := vm.readNativeCallRecord(frame, numRegs)
	fn, off = vm.inlineRecord(fn, off)
	return c, fn, off
}
