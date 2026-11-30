//go:build amd64

package amd64

import "unsafe"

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
