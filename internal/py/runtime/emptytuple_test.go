package runtime

import (
	"strings"
	"testing"
)

func TestEmptyTupleSingleton(t *testing.T) {
	const src = `
import sys
a = ()
b = tuple()
c = tuple([])
d = (*[],)
e = [].__class__ and tuple(x for x in [])
def f(*args): return args
g = f()
print(a is b, a is c, a is d, a is e, a is g)
print(sys.getrefcount(a) == sys.getrefcount(()) == 4294967295)
h = {a: 1}
print(h[()], hash(a) == hash(()), a == ())
del a, b, c, d, e, g
print(sys.getrefcount(()) == 4294967295)
`
	for _, native := range []bool{false, true} {
		out, _ := runNativeSrc(t, src, native)
		want := "True True True True True\nTrue\n1 True True\nTrue\n"
		if strings.TrimSpace(out) != strings.TrimSpace(want) {
			t.Fatalf("native=%v: got %q want %q", native, out, want)
		}
	}
}
