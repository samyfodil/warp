package jitcore

import "unsafe"

// HandoffCode is the exit code of the handoff at at, the immediate its MOVQ loads.
func HandoffCode(at unsafe.Pointer) uint64 { return *(*uint64)(unsafe.Add(at, 2)) }
