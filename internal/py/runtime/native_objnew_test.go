package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeBareConstruct: object(), a call of a class that keeps object's __init__ with no
// arguments, and a call of a str subclass with str's __new__ of one str make their instances in the
// jitcore's object() kernel, each class counted as Go counts it; the calls Go must answer (an
// argument object's __init__ refuses, a str subclass of no argument, of an int or of its own
// instance, a class given an __init__ midway) still answer as the interpreter does.
func TestNativeBareConstruct(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
import sys

class Bare:
    pass

class SafeS(str):
    __slots__ = ()
    def __html__(self):
        return self

class Late:
    pass

def walk(n):
    acc = 0
    for i in range(n):
        b = Bare()
        b.v = i
        acc += b.v
        s = SafeS("<b>")
        acc += len(s.__html__()) + (type(s) is SafeS) + (s == "<b>") + len(s + "x") + (hash(s) == hash("<b>"))
        o = object()
        acc += (o is not o) + (type(o) is object)
        acc += getattr(Late(), "x", -1)
        if i == n // 2:
            Late.__init__ = lambda self, x=2: setattr(self, "x", x)
    return acc

def edges():
    out = []
    try:
        Bare(1)
    except TypeError as e:
        out.append(str(e))
    try:
        object(1)
    except TypeError as e:
        out.append(str(e))
    out += [SafeS(5), SafeS(), type(SafeS(SafeS("q"))).__name__, SafeS("a").upper(), type(Late(4).x).__name__]
    return out

before = sys.getrefcount(Bare), sys.getrefcount(SafeS), sys.getrefcount(Late)
print(walk(3000))
after = sys.getrefcount(Bare), sys.getrefcount(SafeS), sys.getrefcount(Late)
print([a - b for a, b in zip(after, before)])
print(edges())
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if !strings.Contains(want, "[0, 0, 0]") {
		t.Fatalf("the interpreter's answer changed: %s", want)
	}
	left := 0
	for key, c := range st.BuiltinHandoffs {
		if strings.HasPrefix(key, "class Bare") || strings.HasPrefix(key, "class SafeS") || strings.HasPrefix(key, "object") {
			left += c
		}
	}
	if left > n/100 {
		t.Fatalf("%d handoffs of bare constructs for %d rounds: %v", left, n, st.BuiltinHandoffs)
	}
}
