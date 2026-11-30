package heap

import (
	"math/big"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// ReadBigInt reconstructs a transient *big.Int from a TagBigInt cell.
func (h *Heap) ReadBigInt(ref uint32) *big.Int {
	z := new(big.Int)
	sign := h.ReadU32(ref, value.BigSignOff)
	if sign == value.BigZero {
		return z
	}
	n := int(h.ReadU32(ref, value.BigLenOff))
	body := h.Mem.Body(mem.Ref(ref))
	z.SetBytes(body[value.BigBytesOff : value.BigBytesOff+n])
	if sign == value.BigNeg {
		z.Neg(z)
	}
	return z
}

// NewBigInt allocates a TagBigInt cell holding z.
func (h *Heap) NewBigInt(z *big.Int) (uint32, error) {
	mag := z.Bytes() // absolute value, big-endian; empty when z == 0
	cell, err := h.Mem.Alloc(value.TagBigInt, value.BigHeadSize+uint32(len(mag)))
	if err != nil {
		return 0, err
	}
	sign := value.BigZero
	switch z.Sign() {
	case 1:
		sign = value.BigPos
	case -1:
		sign = value.BigNeg
	}
	h.WriteU32(uint32(cell), value.BigSignOff, sign)
	h.WriteU32(uint32(cell), value.BigLenOff, uint32(len(mag)))
	copy(h.Mem.Body(cell)[value.BigBytesOff:], mag)
	return uint32(cell), nil
}
