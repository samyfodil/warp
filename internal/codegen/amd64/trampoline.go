//go:build amd64

package amd64

import (
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
)

// callNative is the trampoline into mapped machine code. It loads the execution
// context into the System V argument registers the generated code reads through —
// the register-window pointer into RDI, the mem backing base into RSI (absolute
// string addresses), the resolved constant pool into RDX (strconst) — and the
// entry address into RAX, calls it, and returns the bits the code leaves in RAX at
// its ret. The body still makes no call, touches no Go stack, and clobbers only
// caller-saved registers (never R14/g), so a plain CALL without a stack switch is
// safe. Implemented in trampoline_amd64.s.
func callNative(code *byte, regwin *uint64, membase *byte, consts *uint64) uint64

// getg returns the running goroutine's runtime.g.
func getg() unsafe.Pointer

// HostHook is the Go call callNativeHooked's code makes where it exits for a host call (an exit with
// mem.HdrHostCall 1), in place of returning the exit: Handler runs with Code the exit code, and sets
// Back, with Resume the code's address to continue at and Arena, Window and Consts what it runs with,
// for the code to continue past the call, or leaves Back 0 to have the exit returned. Nested entries
// share h: Handler reads Code before it calls into the runtime and sets the rest after.
type HostHook struct {
	Handler HostHandler
	Code    uint64
	Back    uint64
	Resume  uint64
	// Arena, Window and Consts are arena addresses, which the Go collector does not trace.
	Arena, Window, Consts uintptr
	// What callIn enters a call entry with: the callee's frame, the arena offset of the call's operand
	// region (the function at 16, the arguments from 32), the argument count, the callee's flat id and
	// this.
	InFrame, InOps, InArgc, InID uint64
	InThis                       [2]uint64
}

// HostHandler steps the host call of a HostHook.
type HostHandler interface{ HostExit(*HostHook) }

func runHostHook(h *HostHook) { h.Handler.HostExit(h) }

const (
	hdrInterrupt = mem.HdrInterrupt
	hdrHostCall  = mem.HdrHostCall
	hdrScratch0  = mem.HdrScratch0
	hdrScratch3  = mem.HdrScratch3
	hdrStackSP   = mem.HdrStackSP
	hdrCurrent   = mem.HdrCurrent
	hdrFnTable   = mem.HdrFnTable
	hdrGPreempt  = mem.HdrGPreempt

	fnTabCallOff    = mem.FnTabCallOff
	fnTabEntryShift = mem.FnTabEntryShift
)

// callNativeHooked is callNative that runs h at a host call's exit. The Go call is made from its own
// frame: the code leaves nothing on the stack at an exit, so the Go stack is whole there.
func callNativeHooked(code *byte, regwin *uint64, membase *byte, consts *uint64, h *HostHook) uint64

// callIn is callNativeHooked entering a function's call entry (TemplateBuf.CallEntry) from Go, as the
// call kernel does from code, with what h's In fields hold. The code's start checks the interrupt word.
func callIn(membase *byte, h *HostHook) uint64
