package runtime

import "testing"

// TestRunArray exercises array literals, indexed read/write, length, growth, computed member access, canonical string
// indices, out-of-bounds reads, and nesting.
func TestRunArray(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"literal index read", "[10, 20, 30][1]", 20},
		{"length", "[1, 2, 3].length", 3},
		{"empty length", "[].length", 0},
		{"element write", "var a = [1, 2, 3]; a[1] = 99; a[1]", 99},
		{"computed index expr", "var a = [5, 6, 7]; var i = 2; a[i]", 7},
		{"canonical string index", `var a = [1, 2, 3]; a["1"]`, 2},
		{"grow length", "var a = [1]; a[3] = 7; a.length", 4},
		{"grow read written", "var a = [1]; a[3] = 7; a[3]", 7},
		{"grow hole is undefined", "var a = [1]; a[3] = 7; var r = 0; if (a[2] === undefined) { r = 1; } r", 1},
		{"out of bounds undefined", "var a = [1, 2]; var r = 0; if (a[5] === undefined) { r = 1; } r", 1},
		{"element expressions", "[1 + 1, 2 * 3][1]", 6},
		{"nested array", "[[1, 2], [3, 4]][1][0]", 3},
		{"sum of elements", "var a = [3, 4, 5]; a[0] + a[1] + a[2]", 12},
		{"object computed read", `var o = { x: 42 }; o["x"]`, 42},
		{"object computed write", `var o = {}; o["y"] = 8; o.y`, 8},
		{"named property on an array", `var a = [1]; a.tag = 9; a.tag`, 9},
	}
	runUserFunctionCases(t, cases)
}

// TestRunArrayLength covers the `arr.length = n` setter: truncation, extension (holes, length may exceed the dense
// capacity), and a sparse huge-index store advancing length.
func TestRunArrayLength(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"truncate sets length", "var a = [1,2,3,4]; a.length = 2; a.length", 2},
		{"truncate keeps the prefix", "var a = [1,2,3,4]; a.length = 2; a[0] + a[1]", 3},
		{"truncate drops the tail", "var a = [1,2,3,4]; a.length = 2; a[2] === undefined ? 1 : 0", 1},
		{"truncate then extend does not resurrect", "var a = [1,2,3]; a.length = 1; a.length = 3; a[2] === undefined ? 1 : 0", 1},
		{"length = 0 clears", "var a = [1,2,3]; a.length = 0; a.length", 0},
		{"extend sets length", "var a = [1]; a.length = 5; a.length", 5},
		{"extend creates holes", "var a = [1]; a.length = 5; a[3] === undefined ? 1 : 0", 1},
		{"writing past length extends it", "var a = [1]; a[4] = 9; a.length", 5},
		{"sparse store advances length", "var a = []; a[2147483648] = 1; a.length", 2147483649},
		{"sparse store then read", "var a = []; a[2147483648] = 1; a[2147483648]", 1},
	}
	runUserFunctionCases(t, cases)
}

// TestRunArraySparseHugeIndex covers assignment to a huge array index: it must not grow the dense vector (ElemBodySize
// would overflow); the value is kept as a named property and the dense region is untouched (see maxDenseElems).
func TestRunArraySparseHugeIndex(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"store/read at 2**31", "var x = []; x[2147483648] = 42; x[2147483648]", 42},
		{"store/read near 2**32", "var a = []; a[4294967294] = 7; a[4294967294]", 7},
		{"canonical-string read of a spilled index", `var a = []; a[2147483648] = 8; a["2147483648"]`, 8},
		{"huge-index store leaves the dense prefix intact", "var a = [1, 2, 3]; a[2147483648] = 9; a[0] + a[1] + a[2]", 6},
	}
	runUserFunctionCases(t, cases)
}
