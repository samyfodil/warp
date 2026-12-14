package jitcore

// GetterLanding is where a property read's landing starts relative to the address its kernel returns
// to: the landing (the out slot's 18-byte copy and a 2-byte jump) and the handoff before it.
const GetterLanding = -20 - HandoffLen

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
)

func handNativeLand()

// nativeLandKernel is handNativeLand's address.
func nativeLandKernel() *byte

// getterKernelRetKernel is handGetterKernelRet's address.
func getterKernelRetKernel() *byte
