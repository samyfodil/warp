package runtime

import "testing"

// TestZZPrecedenceAssociativity verifies the precedence-climbing collapse of the "boring" binary
// operator levels (multiplicative/additive/shift, and equality/bitwise-and/xor/or) in
// internal/parser/expression.go against Node-derived reference values, covering both plain
// left-associativity within one cluster and precedence across cluster boundaries (including the
// untouched, still-specialized Relational/Exponentiation/LogicalAnd/LogicalOr levels mixed in).
func TestPrecedenceClimbingAssociativity(t *testing.T) {
	cases := []struct{ src, want string }{
		{"String(2 + 3 * 4)", "14"},
		{"String((2 + 3) * 4)", "20"},
		{"String(10 - 2 - 3)", "5"},
		{"String(10 - (2 - 3))", "11"},
		{"String(2 * 3 * 4)", "24"},
		{"String(100 / 10 / 2)", "5"},
		{"String(20 % 7 % 3)", "0"},
		{"String(1 << 2 << 1)", "8"},
		{"String((1 << 2) << 1)", "8"},
		{"String(16 >> 2 >> 1)", "2"},
		{"String(-8 >>> 1 >>> 1)", "1073741822"},
		{"String(1 << 2 + 3)", "32"},
		{"String((1 << 2) + 3)", "7"},
		{"String(2 + 3 << 1)", "10"},
		{"String(2 - 3 * 4)", "-10"},
		{"String(2 ** 3 ** 2)", "512"},
		{"String(1 == 1 == true)", "true"},
		{"String(5 & 3 | 8)", "9"},
		{"String(5 & (3 | 8))", "1"},
		{"String(1 ^ 2 ^ 3)", "0"},
		{"String(1 | 2 & 3)", "3"},
		{"String(6 & 5 ^ 3)", "7"},
		{"String(1 < 2 == true)", "true"},
		{"String(2 == 2 & 1)", "1"},
		{"String(1 < 2 < 0)", "false"},
		{"String([] instanceof Array instanceof Boolean)", "false"},
		{"String(\"a\" in {a:1} in {true:1})", "true"},
		{"String(1 + 2 < 4 | 1)", "1"},
	}
	for _, c := range cases {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.src, got, c.want)
		}
	}
}
