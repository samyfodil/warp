package jitcore

import (
	"testing"
	"unsafe"
)

// TestTextSelfContained pins what a copy of the kernels' code (execmem.Carry) needs: every kernel
// lies in Text, and Text refers to nothing past itself. A kernel that loads a constant the assembler
// puts in a data section (FMOVD of a double no FMOV immediate encodes) breaks it.
func TestTextSelfContained(t *testing.T) {
	text := Text()
	lo := uintptr(unsafe.Pointer(unsafe.SliceData(text)))
	for k := range NumHand {
		if a := Addr(k); a < lo || a >= lo+uintptr(len(text)) {
			t.Fatalf("kernel %d at %#x is outside the text [%#x, %#x)", k, a, lo, lo+uintptr(len(text)))
		}
	}
	if !SelfContained(text) {
		t.Fatal("the kernels' code refers past itself")
	}
}
