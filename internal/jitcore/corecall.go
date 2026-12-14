//go:build amd64 || arm64

package jitcore

import (
	"unsafe"

	"github.com/samyfodil/warp/internal/value"
)

//go:noescape
func callCore(entry uintptr, arena *byte, region unsafe.Pointer, ops uint64) uint64

func coreLanding()

// Call runs builtin k from Go as a call site runs it: region is the call's operand pairs (pair 0
// the receiver, 1 the function, then the arguments), argc its argument count. The answer is the
// pair at out slot 0 (arena + [arena+HdrStackSP] + FrameHeaderSize); Call reports whether the
// builtin declined instead.
func Call(k HandKernel, arena []byte, region []value.Value, argc int) (declined bool) {
	return callCore(table[k], unsafe.SliceData(arena), unsafe.Pointer(unsafe.SliceData(region)), uint64(argc)<<32) != 0
}

// CallSlots runs hand kernel k from Go as a template runs it, its slot operands ops (Ops) indexing
// region as a template's index the frame; it reports whether k handed off. Only a kernel that
// answers in its slots and calls nothing runs this way.
func CallSlots(k HandKernel, arena []byte, region []value.Value, ops uint64) (handedOff bool) {
	return callCore(table[k], unsafe.SliceData(arena), unsafe.Pointer(unsafe.SliceData(region)), ops) != 0
}
