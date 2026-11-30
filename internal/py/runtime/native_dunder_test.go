package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeDunderCall runs subscripts and stores on instances whose classes define __getitem__ and
// __setitem__: the templates call them in machine code from the class's plan, an inherited one too,
// and a method replaced during the loop is the one called after it. A __getitem__ that raises still
// raises at its subscript.
func TestNativeDunderCall(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
class M:
    def __init__(self):
        self.d = {}
    def __getitem__(self, k):
        return self.d.get(k, 0)
    def __setitem__(self, k, v):
        self.d[k] = v

class S(M):
    pass

def walk(n):
    m, s = M(), S()
    acc = 0
    for i in range(n):
        k = "k%d" % (i % 7)
        m[k] = i
        s[i % 5] = m[k] + 1
        acc += m[k] + s[i % 5] + s[k]
        if i == n // 2:
            M.__getitem__ = lambda self, k: 1
    return acc

print(walk(3000))

class E:
    def __getitem__(self, k):
        raise KeyError(k)

try:
    E()[3]
except KeyError as e:
    print("KeyError", e)
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if !strings.Contains(want, "KeyError 3") {
		t.Fatalf("the interpreter's output changed: %s", want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.Contains(key, "GETITEM") || strings.Contains(key, "SETITEM") {
			left += c
		}
	}
	// The lambda that replaces __getitem__ has no code until its first calls, each of which the
	// four sites hand to Go.
	if left > n/30 {
		t.Fatalf("%d subscript and store handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
}
