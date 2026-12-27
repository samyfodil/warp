package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeKwOnlyCalls calls functions with keyword-only parameters of constant defaults by
// position: the call template enters them, the keyword-only parameters filled from the linked
// defaults, so the loop's calls stay in machine code. Too many positionals still raise, and
// __kwdefaults__ assigned takes over from the linked defaults.
func TestNativeKwOnlyCalls(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 5000
	const src = `
def kw(a, b=2, *, c=3, d="x"):
    return a + b + c + len(d)

def only(*, c=7):
    return c

def walk(n):
    acc = 0
    for i in range(n):
        acc += kw(i) + kw(i, 1) + only()
    return acc

print(walk(5000))
for bad in ["kw(1, 2, 3)", "only(1)", "kw()"]:
    try:
        eval(bad)
    except TypeError as e:
        print("TypeError", e)
kw.__kwdefaults__ = {"c": 100, "d": "yy"}
print(walk(5000))
kw.__kwdefaults__ = None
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
	if left := st.CallHandoffs[CallNoDirect]; left > n/50 {
		t.Fatalf("%d calls of keyword-only functions handed off for %d rounds: %v", left, n, st.CallHandoffs)
	}
}
