package jitcore

import (
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
)

// A GoCallee makes the calls handGoCall makes in place: a host function's call from machine code,
// its operands where the call's exit leaves them (mem.HdrScratch0 on), code the exit's code
// (HandoffCode), its handoff at at. GoCall reports the arena's base after the call, whether the code
// goes on past it, the result in the out slot, and how far the running function's code moved during
// the call (a second tier install), which the kernel adds to its resume address; where the code does
// not go on, it takes the exit, which is the host call's where GoCall sets its mark (mem.HdrHostCall).
type GoCallee interface {
	GoCall(base unsafe.Pointer, code uint64, at uintptr) (unsafe.Pointer, bool, uintptr)
}

// The operands of a call handGoCall makes for a kernel other than handCall's host arm, bits of the
// operands it is told (mem.HdrScratch1): a construct's (handConstruct), the constructor in slot b+1 and
// the arguments from b+2; a forwarding builtin's (handCallJS: Function.prototype.call and apply,
// Reflect.apply), this in the out slot and the c arguments at the arena offset in mem.HdrScratch2; a
// getter's (handGetterCall), this R[b], no arguments and the answer in R[a], not the out slot; a
// read's [[Get]] of a Proxy or an intercepted object its walk reached (handPropWalk), no function, the
// receiver R[b], the level's ref and the key's in the low and high halves of mem.HdrScratch2 and the
// answer in R[a]. None is left to the exit: where GoCall makes no call, the instruction hands off.
const (
	GoCallConstructBit = 56
	GoCallForwardBit   = 57
	GoCallGetterBit    = 58
	GoCallProxyBit     = 59
	GoCallConstruct    = 1 << GoCallConstructBit
	GoCallForward      = 1 << GoCallForwardBit
	GoCallGetter       = 1 << GoCallGetterBit
	GoCallProxy        = 1 << GoCallProxyBit
	GoCallLayouts      = GoCallConstruct | GoCallForward | GoCallGetter | GoCallProxy
)

// A GoCalleeHolder is what the arena header names (mem.HdrGoCallee): its maker keeps it, which the
// header does not.
type GoCalleeHolder struct{ C GoCallee }

// SetGoCallee names h in the header of the arena at base, with the kernel that calls it
// (mem.HdrGoCall).
func SetGoCallee(base unsafe.Pointer, h *GoCalleeHolder) {
	*(**GoCalleeHolder)(unsafe.Add(base, mem.HdrGoCallee)) = h
	*(*uintptr)(unsafe.Add(base, mem.HdrGoCall)) = goCallKernel()
}

// SetLabCall writes labRefill's address in the header of the arena at base (mem.HdrLabCall), for
// templates, which reach no kernel by a relative call from wherever they are placed.
func SetLabCall(base unsafe.Pointer) {
	*(*uintptr)(unsafe.Add(base, mem.HdrLabCall)) = labRefillKernel()
}

// goCall is handGoCall's call into Go, with the arena's base and the call's handoff at at.
func goCall(base, at unsafe.Pointer) (unsafe.Pointer, bool, uintptr) {
	return (*(**GoCalleeHolder)(unsafe.Add(base, mem.HdrGoCallee))).C.GoCall(base, HandoffCode(at), uintptr(at))
}
