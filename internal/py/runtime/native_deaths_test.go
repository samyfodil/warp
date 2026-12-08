package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// operandDeathsProgram lets temporaries die at membership tests and subscripts: a dict or a set read
// from an attribute, and keys built per call that the dict and set kernels hash though they are
// counted (a tuple holding a function, a module). Each line is the drift of four reference counts
// over 200 calls; its output is CPython 3.12's.
const operandDeathsProgram = `import sys
class Box:
    pass
def fn():
    pass
o = Box()
o.n = 7
o.fn = fn
o.m = sys
o.d = {"k": 1, (7, fn): 2}
o.s = {"k", (7, fn), sys}
def contains_dict(o):
    return "k" in o.d
def contains_set(o):
    return "k" in o.s
def contains_tuple(o):
    return (o.n, o.fn) in o.d
def contains_tuple_set(o):
    return (o.n, o.fn) in o.s
def contains_module_set(o):
    return o.m in o.s
def getitem_tuple(o):
    return o.d[(o.n, o.fn)]
def setitem_tuple(o):
    o.d[(o.n, o.fn)] = 2
watch = [o.d, o.s, fn, sys]
def counts():
    return [sys.getrefcount(w) for w in watch]
for f in [contains_dict, contains_set, contains_tuple, contains_tuple_set, contains_module_set, getitem_tuple, setitem_tuple]:
    f(o)
    before = counts()
    for i in range(200):
        f(o)
    after = counts()
    print(f.__name__, [a - b for a, b in zip(after, before)])
`

const operandDeathsWant = `contains_dict [0, 0, 0, 0]
contains_set [0, 0, 0, 0]
contains_tuple [0, 0, 0, 0]
contains_tuple_set [0, 0, 0, 0]
contains_module_set [0, 0, 0, 0]
getitem_tuple [0, 0, 0, 0]
setitem_tuple [0, 0, 0, 0]
`

const containsAttrProgram = `class Box:
    pass
o = Box()
o.d = {"k": 1}
def loop(o, n):
    t = 0
    for i in range(n):
        if "k" in o.d:
            t += 1
    return t
print(loop(o, 3000))
`

// TestNativeOperandDeaths: machine code lets go of a temporary that dies at a membership test or a
// subscript as the interpreter does. The container of x in o.d is counted one fewer (it leaked one
// reference per test: every request's WSGI environ under Django, and with it wsgi.input), and a
// counted key the kernels hash is let go of as any death; "k" in o.d stays in machine code, the
// dying container checked against its own releases only (pyRelease's pyAliveAmong).
//
// Ablate: pyLooseOperands returns at once, so pyContains, pyGetItem and pySetItem keep a dying key
// tested (the key lines drift); with pyContains testing its container again (pyDeathsCheck(&s, a, b,
// c)) the dict and set lines drift too.
func TestNativeOperandDeaths(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	if got, _ := runNativeTier(t, operandDeathsProgram, false); got != operandDeathsWant {
		t.Fatalf("interpreter output:\n%s\nwant:\n%s", got, operandDeathsWant)
	}
	for _, threshold := range []uint32{0, 64} {
		restore := SetNativeThresholdForTest(threshold)
		got, _ := runNativeTier(t, operandDeathsProgram, true)
		out, st := runNativeTier(t, containsAttrProgram, true)
		restore()
		if got != operandDeathsWant {
			t.Errorf("threshold %d: native output:\n%s\nwant:\n%s", threshold, got, operandDeathsWant)
		}
		if out != "3000\n" {
			t.Errorf("threshold %d: native output %q, want 3000", threshold, out)
		}
		n := 0
		for k, c := range st.OpHandoffs {
			if strings.HasPrefix(k, "op PYCONTAINS str in dict") {
				n += c
			}
		}
		if n > 100 {
			t.Errorf("threshold %d: %d handoffs of a str in a dict for 3000 tests of one in a dict an attribute holds", threshold, n)
		}
	}
}
