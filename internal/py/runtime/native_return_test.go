package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// A function Go calls (a key function, map, a dunder, a call with keywords) returns from its machine
// code to Go without handing the return off, its registers let go of as the interpreter's return does:
// a local holding the last reference to an object dies before the caller goes on, its __del__ logged
// ahead of the caller's next line.
func TestNativeGoEnteredReturn(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
log = []
class D:
    def __init__(self, i):
        self.i = i
    def __del__(self):
        if self.i % 1000 == 0:
            log.append("del %d" % self.i)

class K:
    def __init__(self, v):
        self.v = v
    def __eq__(self, o):
        t = (self.v, o.v)
        return t[0] == t[1]

def key(x):
    y = x * 3
    return -y

def keep(x, scale=1):
    d = D(x)
    return x * scale

def last(i):
    d = D(i)
    s = [i, i + 1]
    return s

out = sorted(range(3000), key=key)
print(out[:3], out[-3:])
print(sum(map(keep, range(3000))))
print(sum(keep(i, scale=2) for i in range(3000)))
ks = [K(i % 7) for i in range(3000)]
print(ks.count(K(3)))
for i in range(3000):
    s = last(i)
    if i % 1000 == 0:
        log.append("after %d %r" % (i, s))
print(log)
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if !strings.Contains(want, "'del 1000', 'after 1000 [1000, 1001]'") {
		t.Fatalf("the interpreter's order changed: %s", want)
	}
	if st.Returned < 4*n {
		t.Fatalf("returns to Go %d for %d calls from Go of each function (handoffs %d: %v)", st.Returned, n, st.Handoffs, st.OpHandoffs)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.HasPrefix(key, "op RETURN") {
			left += c
		}
	}
	if left > n/100 {
		t.Fatalf("%d handoffs of returns for %d calls from Go of each function: %v", left, n, st.OpHandoffs)
	}
}
