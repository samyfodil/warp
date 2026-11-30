package value

import (
	"math"
	"testing"
)

// TestModTwoTo63 pins the operands where int64 conversion is not exact: on arm64 int64(2^63)
// saturates to MaxInt64, which converts back to 2^63 and would pass an exactness check.
func TestModTwoTo63(t *testing.T) {
	const two63 = 1 << 63
	for _, tc := range []struct{ x, y, want float64 }{
		{two63, 3, 2},
		{two63, 5, 3},
		{two63, 7, 1},
		{-two63, 3, -2},
		{two63, two63, 0},
		{-two63, two63, math.Copysign(0, -1)},
		{5, two63, 5},
		{-5, -two63, -5},
		{two63 * 2, 3, 1},
	} {
		got := Mod(tc.x, tc.y)
		if math.Float64bits(got) != math.Float64bits(tc.want) {
			t.Errorf("Mod(%v, %v) = %v, want %v", tc.x, tc.y, got, tc.want)
		}
	}
}
