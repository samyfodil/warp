package jitcore

import "testing"

// TestGCFlagBits checks the bit numbers the arm64 kernels test (TBZ, TBNZ) against the flags.
func TestGCFlagBits(t *testing.T) {
	if 1<<hkOldBit != hkOld {
		t.Errorf("hkOldBit %d is not hkOld %#x", hkOldBit, hkOld)
	}
	if 1<<hkRememberedBit != hkRemembered {
		t.Errorf("hkRememberedBit %d is not hkRemembered %#x", hkRememberedBit, hkRemembered)
	}
}
