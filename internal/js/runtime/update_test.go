package runtime

import "testing"

// TestRunUpdate exercises ++/-- on identifier targets: prefix yields the new value, postfix the
// old, both write the binding back; a string operand increments numerically.
func TestRunUpdate(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"postfix yields old", "var x = 5; x++", 5},
		{"postfix increments", "var x = 5; x++; x", 6},
		{"prefix yields new", "var x = 5; ++x", 6},
		{"postfix decrement", "var x = 5; x--; x", 4},
		{"prefix decrement yields new", "var x = 5; --x", 4},
		{"capture postfix old", "var x = 5; var y = x++; y", 5},
		{"capture prefix new", "var x = 5; var y = ++x; y", 6},
		{"string operand increments numerically", `var s = "10"; s++; s`, 11},
		{"global update", "g = 3; g++; g", 4},
		{"two postfix increments", "var x = 5; (x++) + (x++)", 11},
		{"final value after two increments", "var x = 5; (x++) + (x++); x", 7},

		{"member postfix yields old", "var o = {x: 5}; o.x++", 5},
		{"member postfix increments", "var o = {x: 5}; o.x++; o.x", 6},
		{"member prefix yields new", "var o = {x: 5}; ++o.x", 6},
		{"member prefix writes back", "var o = {x: 5}; ++o.x; o.x", 6},
		{"member decrement", "var o = {x: 5}; o.x--; o.x", 4},
		{"member string increments numerically", `var o = {x: "10"}; o.x++; o.x`, 11},
		{"computed member postfix", "var a = [10, 20]; a[1]++; a[1]", 21},
		{"computed member prefix yields new", "var a = [10, 20]; ++a[0]", 11},
		{"capture member postfix old", "var o = {x: 7}; var y = o.x++; y", 7},
		{"base evaluated once", "var n = 0; function f() { n++; return o; } var o = {x: 1}; f().x++; n", 1},
	}
	runUserFunctionCases(t, cases)
}
