package jitcore

import "unsafe"

// HandoffCode is the exit code of the handoff at at, the halfwords its MOVZ/MOVK chain loads
// (codegen/arm64's PatchChain).
func HandoffCode(at unsafe.Pointer) uint64 {
	w := (*[4]uint32)(at)
	return uint64(w[0]>>5&0xFFFF) | uint64(w[1]>>5&0xFFFF)<<16 | uint64(w[2]>>5&0xFFFF)<<32 | uint64(w[3]>>5&0xFFFF)<<48
}
