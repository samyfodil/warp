//go:build !amd64 && !arm64

package jitcore

import "unsafe"

// goCallKernel is 0: no code calls a host function's fast variant in place on this architecture.
func goCallKernel() uintptr { return 0 }

// labRefillKernel is 0: no code allocates inline on this architecture.
func labRefillKernel() uintptr { return 0 }

// HandoffCode is never reached on this architecture: no function has baseline code.
func HandoffCode(unsafe.Pointer) uint64 {
	panic("jitcore: HandoffCode on a host with no baseline backend")
}
