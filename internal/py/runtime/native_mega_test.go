package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeMegaSites: attribute reads, method loads, stores and super() method loads at sites whose
// receivers are of more classes than a site's own entry keeps (megamorphic) take the megamorphic
// cache's entries of their receivers' classes in machine code, a receiver whose shape changed after
// its class's entry was filled among them. A class whose method is replaced midway, and one whose
// attribute becomes a property, still answer as the interpreter does.
func TestNativeMegaSites(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
class Base:
    def f(self):
        return 1

def make(i):
    class C(Base):
        def __init__(self):
            self.x = i
        def m(self):
            return self.x * 2
        def f(self):
            return super().f() + i
    return C

classes = [make(i) for i in range(24)]
objs = [c() for c in classes]

def walk(n):
    acc = 0
    for i in range(n):
        for o in objs:
            acc += o.x
            acc += o.m()
            o.y = i
            acc += o.f()
        if i == n // 2:
            classes[3].m = lambda self: 1000
            classes[5].x = property(lambda self: -1)
    return acc + sum(o.y for o in objs)

print(walk(3000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.Contains(key, " mega") {
			left += c
		}
	}
	// Class 5's x, a property for the last n/2 rounds, is read through Go there (three handoffs a
	// round: its getter is Python's).
	if left > n*3/2+n/10 {
		t.Fatalf("%d handoffs at megamorphic sites for %d rounds of 24 receivers: %v", left, n, st.OpHandoffs)
	}
}

// TestNativeMegaSetSharing: receivers of 256 classes at one megamorphic site put several classes in
// one set of the megamorphic cache (1024 sets), each class keeping its own slot there, so after a
// round that fills them the reads stay in machine code; slots tagged by the site alone would make
// the classes of a set take one slot from each other on every round.
func TestNativeMegaSetSharing(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const classes, rounds = 256, 40
	src := fmt.Sprintf(`
def make(i):
    class C:
        def __init__(self):
            self.x = i
    return C

objs = [make(i)() for i in range(%d)]

def walk(n):
    acc = 0
    for _ in range(n):
        for o in objs:
            acc += o.x
    return acc

print(walk(%d))
`, classes, rounds)
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.Contains(key, " mega") {
			left += c
		}
	}
	if left > 2*classes {
		t.Fatalf("%d handoffs at a megamorphic site for %d rounds of %d classes: %v", left, rounds, classes, st.OpHandoffs)
	}
}
