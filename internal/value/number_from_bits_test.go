package value

import (
	"math"
	"testing"
)

// TestNumberFromBitsMatchesNumber pins NumberFromBits bit-identical to Number over every NaN and
// non-NaN shape that matters: both infinities, both signed zeros, subnormals, the NaN boundary
// (exponent all ones, mantissa 0 => Infinity, mantissa 1 => the smallest NaN), and both sign bits.
func TestNumberFromBitsMatchesNumber(t *testing.T) {
	bits := []uint64{
		0, 1 << 63, 1, 0x7FF0000000000000, 0xFFF0000000000000,
		0x7FF0000000000001, 0xFFF0000000000001, 0x7FF8000000000000, 0xFFF8000000000000,
		0x7FFFFFFFFFFFFFFF, 0xFFFFFFFFFFFFFFFF, 0x3FF0000000000000, 0xBFF0000000000000,
		0x000FFFFFFFFFFFFF, 0x0010000000000000, math.Float64bits(1.5), math.Float64bits(-1.5),
	}
	for _, b := range bits {
		want := Number(math.Float64frombits(b))
		got := NumberFromBits(b)
		if got != want {
			t.Errorf("bits %#016x: NumberFromBits=%v Number=%v (isNaN=%v)", b, got, want, math.IsNaN(math.Float64frombits(b)))
		}
	}
}
