package runtime

import "testing"

// TestRunObjectFeatures exercises computed keys ({ [k]: v }), spread ({ ...src }) over objects,
// arrays, and null, override ordering, and method shorthand.
func TestRunObjectFeatures(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"computed key write+read", `var k = "x"; var o = { [k]: 5 }; o.x`, 5},
		{"computed key from expr", `var o = { ["a" + "b"]: 3 }; o.ab`, 3},
		{"computed key via index", `var k = "n"; var o = { [k]: 7 }; o[k]`, 7},
		{"spread copies props", `var a = { x: 1, y: 2 }; var b = { ...a, z: 3 }; b.x + b.y + b.z`, 6},
		{"spread then override", `var a = { x: 1 }; var b = { ...a, x: 9 }; b.x`, 9},
		{"override then spread", `var a = { x: 1 }; var b = { x: 9, ...a }; b.x`, 1},
		{"spread an array", `var b = { ...[10, 20, 30] }; b[0] + b[1] + b[2]`, 60},
		{"spread null is a no-op", `var b = { ...null, x: 5 }; b.x`, 5},
		{"method shorthand", `var o = { add(a, b) { return a + b; } }; o.add(2, 3)`, 5},
	}
	runUserFunctionCases(t, cases)
}
