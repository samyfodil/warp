package jitcore

import (
	"bytes"
	"testing"
	"unsafe"
)

// TestNativeLandLayout checks handNativeLand's decline is HandoffLen bytes, so a kernel's answer at
// the address handCall gives it lands on the reload of the site's return and the jump to it.
func TestNativeLandLayout(t *testing.T) {
	land := unsafe.Slice(nativeLandKernel(), HandoffLen+7)
	if !bytes.Equal(land[HandoffLen:HandoffLen+4], land[:4]) || !bytes.Equal(land[HandoffLen+4:], []byte{0x41, 0xFF, 0xE3}) {
		t.Fatalf("handNativeLand % x: the answer does not start HandoffLen bytes in", land)
	}
}

// TestGetterKernelRetLayout checks handGetterKernelRet's decline is HandoffLen bytes, so a getter
// kernel's answer lands on the reload of the read's resume.
func TestGetterKernelRetLayout(t *testing.T) {
	land := unsafe.Slice(getterKernelRetKernel(), HandoffLen+4)
	if !bytes.Equal(land[HandoffLen:], land[:4]) {
		t.Fatalf("handGetterKernelRet % x: the answer does not start HandoffLen bytes in", land)
	}
}

// TestKernelLandLayout checks handKernelLand's decline is HandoffLen bytes, as handNativeLand's.
func TestKernelLandLayout(t *testing.T) {
	land := unsafe.Slice(kernelLandKernel(), HandoffLen)
	if native := unsafe.Slice(nativeLandKernel(), HandoffLen); !bytes.Equal(land[:4], native[:4]) || land[4] != 0xE9 || !bytes.Equal(land[9:], native[9:]) {
		t.Fatalf("handKernelLand % x: the decline is not HandoffLen bytes", land)
	}
}
