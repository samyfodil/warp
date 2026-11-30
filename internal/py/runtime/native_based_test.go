package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeBuiltinSubclassAttrs: instances of builtin subclasses (a str subclass without a dict, as
// Django's SafeString, and a dict subclass with attributes of its own, as QueryDict) take their
// attribute reads and method loads from their sites' entries in machine code. A builtin base's
// getset descriptor still outranks an own entry of its name, and the base's own methods still bind.
func TestNativeBuiltinSubclassAttrs(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
class SafeData:
    __slots__ = ()
    def __html__(self):
        return self

class SafeString(str, SafeData):
    __slots__ = ()

class QueryDict(dict):
    def __init__(self):
        super().__init__(a=1)
        self._encoding = "utf-8"
        self._mutable = False
    @property
    def encoding(self):
        return self._encoding

class Num(int):
    pass

def walk(n):
    s = SafeString("<b>")
    q = QueryDict()
    x = Num(7)
    x.__dict__["real"] = -1
    acc = 0
    for i in range(n):
        acc += len(s.__html__())
        acc += len(q._encoding) + q._mutable
        acc += len(s.upper()) + len(q.keys())
        acc += x.real
    return acc

print(walk(3000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if !strings.HasPrefix(want, "57000") {
		t.Fatalf("the interpreter's answer changed: %s", want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.Contains(key, "__html__") || strings.Contains(key, "_encoding") || strings.Contains(key, "_mutable") {
			left += c
		}
	}
	if left > n/100 {
		t.Fatalf("%d handoffs of subclass instances' attributes for %d rounds: %v", left, n, st.OpHandoffs)
	}
}
