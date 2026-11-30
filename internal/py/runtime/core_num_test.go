//go:build amd64 || arm64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/jitcore"
)

// TestCoreNumbers runs the numeric core builtins' machine code (docs/80) on values whose answers are
// stated here, not taken from the Go bodies: big ints in every radix, floats whose integral part is a
// big int, a numerator and a denominator past a small int, subnormals, and the kernels numbered past
// 255, which the widened HandKernel holds.
func TestCoreNumbers(t *testing.T) {
	if jitcore.NumHand+jitcore.HandKernel(jitcore.NumGen) <= 256 {
		t.Fatalf("only %d kernels: the test wants some past 255", int(jitcore.NumHand)+jitcore.NumGen)
	}
	r, _ := kernelRuntime(t)
	for _, line := range strings.Split(strings.TrimSpace(`
assert hex(-2**70) == '-0x400000000000000000' and hex(0) == '0x0' and hex(255) == '0xff'
assert hex((1<<200)+0xabc) == '0x1' + '0'*47 + 'abc'
assert oct(-2**70) == '-0o2' + '0'*23 and oct(8) == '0o10' and oct(0) == '0o0'
assert oct((1<<24)+1) == '0o100000001' and oct(2**64-1) == '0o1' + '7'*21
assert bin(5) == '0b101' and bin(-2**62) == '-0b1' + '0'*62 and bin(2**64+1) == '0b1' + '0'*63 + '1'
assert (2.0**100).__trunc__() == 2**100 and (-2.0**100).__floor__() == -2**100 and (2.0**62).__ceil__() == 2**62
assert (-2.0**62).__trunc__() == -2**62 and (1e300).__trunc__() == int(1e300)
assert (2.5).__floor__() == 2 and (-2.5).__floor__() == -3 and (2.5).__ceil__() == 3 and (-2.5).__ceil__() == -2
assert (-0.5).__ceil__() == 0 and (0.5).__floor__() == 0 and (-0.5).__floor__() == -1 and (-2.5).__trunc__() == -2
assert (5e-324).as_integer_ratio() == (1, 2**1074) and (-0.75).as_integer_ratio() == (-3, 4)
assert (2.0**100).as_integer_ratio() == (2**100, 1) and (0.0).as_integer_ratio() == (0, 1)
assert (1.7976931348623157e308).as_integer_ratio() == (2**1024 - 2**971, 1)
assert (1.0).hex() == '0x1.0000000000000p+0' and (-0.1).hex() == '-0x1.999999999999ap-4'
assert (5e-324).hex() == '0x0.0000000000001p-1022' and (-0.0).hex() == '-0x0.0p+0'
assert (2.0**-1022).hex() == '0x1.0000000000000p-1022' and float('-inf').hex() == '-inf'
assert (10**30).bit_length() == 100 and (-2**64).bit_length() == 65 and (2**70-1).bit_count() == 70
assert ord('€') == 0x20ac and ord('😀') == 0x1f600 and chr(0x1f600) == '😀' and chr(0xd800) == '\ud800'
class _NumBytes(bytes): pass
class _NumBytearray(bytearray): pass
assert ord(_NumBytes(b'a')) == 97 and ord(_NumBytearray(b'\xff')) == 255 and ord(_NumBytes(b'\xc3')) == 0xc3
assert ord(b'\x80') == 128 and ord(b'\xe2') == 0xe2 and ord(b'\xf0') == 0xf0 and ord(bytearray(b'\xc3')) == 0xc3
`), "\n") {
		if err := r.Exec("<core-num>", line); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
}
