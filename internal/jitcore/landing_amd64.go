package jitcore

import (
	"encoding/binary"
	"unsafe"
)

// GetterLanding is where a property read's landing starts relative to the address its kernel returns
// to: the landing (the out slot's 18-byte copy and a 2-byte jump) and the handoff before it.
const GetterLanding = -20 - HandoffLen

// X0Return is the length of the jump at a KeyX0 read's return, which the store follows.
const X0Return = 2

// ConstructLanding is where a construct's landing starts relative to the address its kernel returns
// to: the landing (the instance's 16-byte copy and a 2-byte jump) and the handoff before it. A promise
// executor returns there (ExecutorReturnBit).
const ConstructLanding = -18 - HandoffLen

// HandoffLen is a handoff's size, the bytes before a kernel's return address: mov rax, the exit
// code (10 bytes), and ret.
const HandoffLen = 11

const (
	hkGetterLanding    = GetterLanding
	hkConstructLanding = ConstructLanding
	hkHandoffLen       = HandoffLen
	hkX0Return         = X0Return
	hkICReturn         = ICReturn
)

func handNativeLand()

// nativeLandKernel is handNativeLand's address.
func nativeLandKernel() *byte

// getterKernelRetKernel is handGetterKernelRet's address.
func getterKernelRetKernel() *byte

// kernelResumeKernel and kernelHandoffKernel are handKernelResume's and handKernelHandoff's
// addresses.
func kernelResumeKernel() *byte
func kernelHandoffKernel() *byte

// kernelLandKernel is handKernelLand's address.
func kernelLandKernel() *byte

// KernelContCode is the code of the function a kernel's continuation frame is a frame of (docs/94):
// the handoff of the call the frame makes, HandoffLen bytes, to handKernelHandoff, then the call's
// return, at HandoffLen, to handKernelResume.
func KernelContCode() []byte {
	c := []byte{
		0xE9, 19, 0, 0, 0, // jmp +19, to the handoff's jump
		0x66, 0x0F, 0x1F, 0x44, 0x00, 0x00, // 6-byte nop
		0x49, 0xBB, 0, 0, 0, 0, 0, 0, 0, 0, // mov r11, handKernelResume
		0x41, 0xFF, 0xE3, // jmp r11
		0x49, 0xBB, 0, 0, 0, 0, 0, 0, 0, 0, // mov r11, handKernelHandoff
		0x41, 0xFF, 0xE3, // jmp r11
	}
	binary.LittleEndian.PutUint64(c[13:], uint64(uintptr(unsafe.Pointer(kernelResumeKernel()))))
	binary.LittleEndian.PutUint64(c[26:], uint64(uintptr(unsafe.Pointer(kernelHandoffKernel()))))
	return c
}

// ICReturn is where an IC kernel (HandGetIC, HandSetIC) returns on a hit, relative to its miss: past
// the jmp the miss takes.
const ICReturn = 2
