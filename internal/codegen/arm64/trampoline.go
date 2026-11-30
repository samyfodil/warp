//go:build arm64

package arm64

import "unsafe"

// callNative is the trampoline into mapped machine code. It loads the execution
// context into the AAPCS64 argument registers the generated code reads through —
// the register-window pointer into X0, the mem backing base into X1 (absolute
// string addresses), the resolved constant pool into X2 (strconst) — and the
// entry address into X9, calls it (BLR), and returns the bits the code leaves in
// X0 at its RET. The body still makes no Go call, touches no Go stack, and
// clobbers only caller-saved registers (never X28/g, X18, X19-X27, X29/FP), so a
// plain BLR without a stack switch is safe. Implemented in trampoline_arm64.s.
//
// MUST be NOSPLIT and must NOT be NOFRAME: this function itself performs a
// nested call (BLR), so it needs the standard prologue/epilogue that saves and
// restores the caller's X30 — see doc.go for what goes wrong without it.
func callNative(code *byte, regwin *uint64, membase *byte, consts *uint64) uint64

// getg returns the running goroutine's runtime.g.
func getg() unsafe.Pointer
