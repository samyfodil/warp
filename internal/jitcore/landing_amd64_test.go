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
