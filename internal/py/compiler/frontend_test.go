package compiler_test

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// opCounts compiles src and counts the instructions of each opcode in all its code.
func opCounts(t *testing.T, src string, optimize int) map[bytecode.Op]int {
	t.Helper()
	art, err := compiler.CompileUnitOpt(src, "t.py", compiler.ModeExec, "", optimize)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[bytecode.Op]int{}
	for off := 0; off < len(art.Code); off += bytecode.InstrSize {
		op, _, _, _ := bytecode.DecodeAt(art.Code, off)
		counts[op]++
	}
	return counts
}

func TestFrontendOps(t *testing.T) {
	tests := []struct {
		name, src string
		optimize  int
		absent    []bytecode.Op
	}{
		{"not in test", "def f(a):\n if not a:\n  pass\n", 0, []bytecode.Op{bytecode.OpPyNot}},
		{"and or in test", "def f(a, b, c):\n if a and b or c:\n  pass\n", 0, []bytecode.Op{bytecode.OpMov}},
		{"is not test", "def f(a):\n while a is not None:\n  a = 1\n", 0, []bytecode.Op{bytecode.OpPyNot}},
		{"not in", "def f(a, b):\n assert a not in b\n", 0, []bytecode.Op{bytecode.OpPyNot}},
		{"comprehension if", "def f(a, b):\n return [x for x in a if not b]\n", 0, []bytecode.Op{bytecode.OpPyNot}},
		{"conditional expression", "def f(a, b):\n return 1 if not a or b else 2\n", 0, []bytecode.Op{bytecode.OpPyNot}},
		{"chain", "def f(a, b, c):\n if a is not b is not c:\n  pass\n", 0, []bytecode.Op{bytecode.OpPyNot}},
		{"constant tuple", "def f():\n return (1, 'a', (2, 3.5))\n", 0, []bytecode.Op{bytecode.OpPyBuildTuple}},
		{"empty tuple", "def f():\n return ()\n", 0, []bytecode.Op{bytecode.OpPyBuildTuple}},
		{"in list", "def f(x):\n return x in [1, 2, 3]\n", 0, []bytecode.Op{bytecode.OpPyBuildList}},
		{"in set", "def f(x):\n return x not in {1, 2, 3}\n", 0, []bytecode.Op{bytecode.OpPyBuildSet}},
		{"in list of names", "def f(x, a, b):\n return x in [a, b]\n", 0, []bytecode.Op{bytecode.OpPyBuildList}},
		{"for list", "def f(a, b):\n for x in [a, b]:\n  pass\n", 0, []bytecode.Op{bytecode.OpPyBuildList}},
		{"for set", "def f():\n for x in {3, 1, 2}:\n  pass\n", 0, []bytecode.Op{bytecode.OpPyBuildSet}},
		{"generator iterable", "def f():\n return any(x for x in [1, 2, 3])\n", 0, []bytecode.Op{bytecode.OpPyBuildList}},
		{"folded arithmetic", "def f():\n return 1 + 2 * 3 - -4, 2 ** 10, 'a' + 'b', 7 // 2, ~5, 1 << 3\n", 0,
			[]bytecode.Op{bytecode.OpPyAdd, bytecode.OpPySub, bytecode.OpPyMul, bytecode.OpPyNeg, bytecode.OpPyPow, bytecode.OpPyFloorDiv, bytecode.OpPyInvert, bytecode.OpPyLShift}},
		{"folded subscript", "def f():\n return 'abc'[1], (1, 2)[0]\n", 0, []bytecode.Op{bytecode.OpPyGetItem}},
		{"folded not", "def f():\n return not 1, not ()\n", 0, []bytecode.Op{bytecode.OpPyNot}},
		{"constant condition", "def f(x):\n if 1 + 1:\n  return x\n", 0, []bytecode.Op{bytecode.OpPyJumpIfFalse, bytecode.OpPyAdd}},
		{"swap", "def f(a, b):\n a, b = b, a\n return a\n", 0, []bytecode.Op{bytecode.OpPyBuildTuple, bytecode.OpPyUnpack}},
		{"rotation", "def f(a, b, c):\n a, b, c = b, c, a\n return a\n", 0, []bytecode.Op{bytecode.OpPyBuildTuple, bytecode.OpPyUnpack}},
		{"debug", "def f(a):\n if __debug__:\n  return a\n return 2\n", 0, []bytecode.Op{bytecode.OpPyGetGlobal, bytecode.OpPyJumpIfFalse}},
		{"no debug", "def f(a):\n if not __debug__:\n  return a\n return 2\n", 1, []bytecode.Op{bytecode.OpPyJumpIfTrue, bytecode.OpPyJumpIfFalse, bytecode.OpPyNot}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			counts := opCounts(t, tc.src, tc.optimize)
			for _, op := range tc.absent {
				if counts[op] != 0 {
					t.Errorf("%v emitted %d times", op, counts[op])
				}
			}
		})
	}
}

func TestFoldKeepsOps(t *testing.T) {
	tests := []struct{ name, src string }{
		{"division by zero", "def f():\n return 1 / 0\n"},
		{"int too wide", "def f():\n return 2 ** 200\n"},
		{"wide product", "def f():\n return 2 ** 70 * 2 ** 70\n"},
		{"long string", "def f():\n return 'ab' * 3000\n"},
		{"wide tuple", "def f():\n return (1, 2) * 200\n"},
		{"text and number", "def f():\n return 'a' + 1\n"},
		{"bad index", "def f():\n return 'abc'[3]\n"},
		{"negative shift", "def f():\n return 1 << -1\n"},
		{"string format", "def f():\n return '%s' % 'a'\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			counts := opCounts(t, tc.src, 0)
			var ops int
			for _, op := range []bytecode.Op{bytecode.OpPyAdd, bytecode.OpPyMul, bytecode.OpPyTrueDiv, bytecode.OpPyPow, bytecode.OpPyLShift, bytecode.OpPyMod, bytecode.OpPyGetItem} {
				ops += counts[op]
			}
			if ops == 0 {
				t.Error("an operation that cannot fold was folded")
			}
		})
	}
}
