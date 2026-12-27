package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeKwMappedCalls makes keyword calls whose keywords skip parameters, come out of order,
// name keyword-only parameters or required ones: the call template moves each keyword's value to the
// parameter its site's cache entry maps it to and fills the rest from the linked defaults, so the
// loop's calls stay in machine code. Bad calls still raise, and assigned defaults take over (those
// calls go to Go).
func TestNativeKwMappedCalls(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 5000
	const src = `
def kw(a, b=2, *, c=3, d="x"):
    return a + 10 * b + 100 * c + 1000 * len(d)

def req(a, b, c=5, d=7):
    return a - 2 * b + 3 * c - 4 * d

class K:
    def m(self, x, y=1, z=2):
        return x + 10 * y + 100 * z

def walk(n):
    acc = 0
    k = K()
    for i in range(n):
        acc += kw(i, c=1) + kw(i, d="yy", c=4) + kw(a=i, d="") + req(i, d=1, b=2) + req(b=i, a=1)
        acc += k.m(i, z=5) + K.m(k, i, z=6, y=0)
    return acc

print(walk(5000))
for bad in ["kw(1, c=1, c=2)", "kw(1, e=1)", "kw(1, a=2)", "req(1, c=2)", "kw(c=1)"]:
    try:
        eval(bad)
    except TypeError as e:
        print("TypeError", e)
    except SyntaxError as e:
        print("SyntaxError", e)
kw.__kwdefaults__ = {"c": 100, "d": "yy"}
req.__defaults__ = (9, 9)
print(walk(10))
req.__defaults__ = None
try:
    walk(10)
except TypeError as e:
    print("TypeError", e)
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for k, v := range st.OpHandoffs {
		if strings.HasPrefix(k, "op PYCALLKW") {
			left += v
		}
	}
	if left > n/50 {
		t.Fatalf("%d keyword calls handed off for %d rounds: %v", left, n, st.OpHandoffs)
	}
}
