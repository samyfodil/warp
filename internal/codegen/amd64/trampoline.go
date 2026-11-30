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

// HostHook is the Go call callNativeHooked's code makes where it exits for a host call (a
// HandoffCallFlag exit with mem.HdrHostCall 1), in place of returning the exit: Handler runs with Code the
// exit code, and sets Resume, and the window, arena and constant pool, for the code to continue at, or
// leaves Resume nil to have the exit returned.
type HostHook struct {
	Handler HostHandler
	Code    uint64
	Resume  *byte
	Win     *uint64
	Arena   *byte
	Consts  *uint64
}

// HostHandler steps the host call of a HostHook.
type HostHandler interface{ HostExit(*HostHook) }

func runHostHook(h *HostHook) { h.Handler.HostExit(h) }

const (
	hdrInterrupt = mem.HdrInterrupt
	hdrHostCall  = mem.HdrHostCall
)

// callNativeHooked is callNative that runs h at a host call's exit. The Go call is made from its own
// frame: the code leaves nothing on the stack at an exit, so the Go stack is whole there.
func callNativeHooked(code *byte, regwin *uint64, membase *byte, consts *uint64, h *HostHook) uint64
