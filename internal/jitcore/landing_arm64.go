package jitcore

import (
	"encoding/binary"
	"unsafe"
)

// GetterLanding is where a property read's landing starts relative to the address its kernel returns
// to: past the B there and the 20-byte handoff after it.
const GetterLanding = 24

// X0Return is where a KeyX0 read's store starts relative to the address its kernel returns to: past
// the landing and the B that skips the store.
const X0Return = GetterLanding + 20

// ConstructLanding is where a construct's landing starts relative to the address its kernel returns
// to, as a property read's does: a promise executor returns there (ExecutorReturnBit).
const ConstructLanding = GetterLanding

const (
	hkGetterLanding    = GetterLanding
	hkConstructLanding = ConstructLanding
	hkX0Return         = X0Return
	hkICReturn         = ICReturn
)

// kernelResumeKernel and kernelHandoffKernel are handKernelResume's and handKernelHandoff's
// addresses.
func kernelResumeKernel() *byte
func kernelHandoffKernel() *byte

// KernelContCode is the code of the function a kernel's continuation frame is a frame of (docs/94):
// the call's return, at 0, to handKernelResume, and its handoff, 4 bytes on, to handKernelHandoff,
// through the two addresses past the code.
func KernelContCode() []byte {
	c := make([]byte, 40)
	for i, w := range []uint32{
		0x14000003, // b +12
		0x580000F0, // ldr x16, handoff
		0xD61F0200, // br x16
		0x58000070, // ldr x16, resume
		0xD61F0200, // br x16
		0xD503201F, // nop
	} {
		binary.LittleEndian.PutUint32(c[4*i:], w)
	}
	binary.LittleEndian.PutUint64(c[24:], uint64(uintptr(unsafe.Pointer(kernelResumeKernel()))))
	binary.LittleEndian.PutUint64(c[32:], uint64(uintptr(unsafe.Pointer(kernelHandoffKernel()))))
	return c
}

// ICReturn is where an IC kernel (HandGetIC, HandSetIC) returns on a hit, relative to its miss: past
// the B the miss takes.
const ICReturn = 4
