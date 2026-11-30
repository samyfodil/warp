//go:build amd64 || arm64

package jitcore

import "unsafe"

// handEntries stores the hand-written kernels' addresses in t, in HandKernel order.
func handEntries(t *[NumHand]uintptr)

// table is the kernel table: the hand-written kernels, then the generated ones (gen.go).
var table = func() *[NumKernels]uintptr {
	var t [NumKernels]uintptr
	handEntries((*[NumHand]uintptr)(t[:NumHand]))
	genEntries((*[NumGen]uintptr)(t[NumHand:]))
	cpuKernels(&t)
	return &t
}()

// Table is the kernel table's address.
func Table() uint64 { return uint64(uintptr(unsafe.Pointer(table))) }

// Addr is kernel k's entry address.
func Addr(k HandKernel) uintptr { return table[k] }
