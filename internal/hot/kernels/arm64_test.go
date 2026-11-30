package kernels

import (
	"math/bits"
	"testing"
)

// decodeBitMask is the architecture's DecodeBitMasks for a 64-bit logical immediate.
func decodeBitMask(enc uint32) (uint64, bool) {
	n, immr, imms := enc>>12&1, uint(enc>>6&0x3F), uint(enc&0x3F)
	l := bits.Len32(n<<6|(^uint32(imms)&0x3F)) - 1
	if l < 1 {
		return 0, false
	}
	size := uint(1) << l
	levels := size - 1
	if imms&levels == levels {
		return 0, false
	}
	s, r := imms&levels, immr&levels
	welem := uint64(1)<<(s+1) - 1
	mask := ^uint64(0) >> (64 - size)
	elem := (welem>>r | welem<<(size-r)) & mask
	for size < 64 {
		elem |= elem << size
		size *= 2
	}
	return elem, true
}

func TestBitmaskImm(t *testing.T) {
	valid := map[uint64]bool{}
	for enc := uint32(0); enc < 1<<13; enc++ {
		c, ok := decodeBitMask(enc)
		if !ok {
			continue
		}
		valid[c] = true
		got, ok := bitmaskImm(c)
		if !ok {
			t.Fatalf("%#x (from %#x) not encoded", c, enc)
		}
		if back, _ := decodeBitMask(got); back != c {
			t.Fatalf("%#x encoded as %#x, which is %#x", c, got, back)
		}
	}
	for _, c := range []uint64{0, ^uint64(0), 5, 0x12345678, 0xFFFFFFFF00000001, 1<<63 | 1<<1} {
		if _, ok := bitmaskImm(c); ok != valid[c] {
			t.Fatalf("%#x: encodable %v, want %v", c, ok, valid[c])
		}
	}
	if len(valid) != 5334 {
		t.Fatalf("%d logical immediates, want 5334", len(valid))
	}
}
