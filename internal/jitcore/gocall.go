package jitcore

import (
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
)

// A GoCallee makes the calls handGoCall makes in place: a call from machine code of a host function
// with a Go fast variant (value.FuncFlagGoFast), its function cell and operands where a host call's
// exit leaves them (mem.HdrScratch0 and HdrScratch1), at the exit's handoff (HandoffCode). GoCall
// reports the arena's base after the call and whether the variant answered; the call is the exit's
// to make where it did not.
type GoCallee interface {
	GoCall(base, at unsafe.Pointer) (unsafe.Pointer, bool)
}

// A GoCalleeHolder is what the arena header names (mem.HdrGoCallee): its maker keeps it, which the
// header does not.
type GoCalleeHolder struct{ C GoCallee }

// SetGoCallee names h in the header of the arena at base, with the kernel that calls it
// (mem.HdrGoCall).
func SetGoCallee(base unsafe.Pointer, h *GoCalleeHolder) {
	*(**GoCalleeHolder)(unsafe.Add(base, mem.HdrGoCallee)) = h
	*(*uintptr)(unsafe.Add(base, mem.HdrGoCall)) = goCallKernel()
}

// goCall is handGoCall's call into Go, with the arena's base and the call's handoff.
func goCall(base, at unsafe.Pointer) (unsafe.Pointer, bool) {
	return (*(**GoCalleeHolder)(unsafe.Add(base, mem.HdrGoCallee))).C.GoCall(base, at)
}
