package runtime

import "testing"

// A BigInt wider than V8's 2^30 bits is a RangeError before it is made, and BigInt.asIntN and
// BigInt.asUintN with a count past the operand's width answer the operand without making 2^count.
// Each row is node 23.11's answer.
func TestBigIntSizeLimit(t *testing.T) {
	cases := []struct{ src, want string }{
		{`BigInt.asUintN(2 ** 53 - 1, 5n)`, "5"},
		{`BigInt.asIntN(2 ** 53 - 1, -5n)`, "-5"},
		{`BigInt.asIntN(2 ** 40, 2n ** 64n)`, "18446744073709551616"},
		{`BigInt.asUintN(2 ** 40, -1n)`, "RangeError: Maximum BigInt size exceeded"},
		{`BigInt.asUintN(70, -1n)`, "1180591620717411303423"},
		{`BigInt.asIntN(3, -5n)`, "3"},
		{`BigInt.asIntN(3, -4n)`, "-4"},
		{`1n << 2n ** 40n`, "RangeError: Maximum BigInt size exceeded"},
		{`0n << 2n ** 40n`, "0"},
		{`1n << 2n ** 30n`, "RangeError: Maximum BigInt size exceeded"},
		{`-5n >> 2n ** 70n`, "-1"},
		{`5n >> 2n ** 70n`, "0"},
		{`5n << -(2n ** 70n)`, "0"},
		{`-5n >> 2n`, "-2"},
		{`2n ** 2n ** 40n`, "RangeError: Maximum BigInt size exceeded"},
		{`1n ** 2n ** 80n`, "1"},
		{`(-1n) ** (2n ** 80n + 1n)`, "-1"},
	}
	for _, c := range cases {
		got := runBuiltinsStr(t, `var r; try { r = String(`+c.src+`) } catch (e) { r = e.constructor.name + ": " + e.message } r`)
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.src, got, c.want)
		}
	}
}
