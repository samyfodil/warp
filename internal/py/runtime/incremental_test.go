package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

const incrementalProgram = `
import weakref

class Node:
    def __init__(self, i):
        self.i = i
        self.next = None
        self.s = "s%d" % i

class Ring:
    def __init__(self):
        self.peer = self

keep = [Node(i) for i in range(2000)]
table = {}
refs = []
total = 0

def gen(n):
    acc = []
    for i in range(n):
        acc.append([i])
        yield len(acc)

g = gen(500)
for rnd in range(40):
    for i in range(len(keep)):
        o = keep[(i * 7 + rnd) % len(keep)]
        o.next = {"rnd": rnd, "i": i, "arr": [i, rnd, "x%d" % i, 10**30 + i]}
        o.s = "t%d" % (i + rnd)
        if i % 50 == 0:
            table["k%d" % i] = o.next
        if i % 200 == 0:
            r = Ring()
            refs.append(weakref.ref(r))
    total += next(g, 0)
    c = (lambda c: lambda: c)(rnd)
    total += c()

check = 0
for o in keep:
    check += o.next["arr"][0] + len(o.next["arr"][2]) + (o.next["arr"][3] - 10**30) + len(o.s)
for v in table.values():
    check += v["i"]
print(check + total, sum(1 for w in refs if w() is not None) <= len(refs))
`

// A program that rewires a graph, makes cycles and weak references to them, and runs a generator and
// closures while incremental marks step through its heap keeps what it reaches: every final pause is
// checked (verifyMarking), the sweep poisons what it frees, minor collections run between the marks,
// and the output is a run's without incremental marking.
//
// Ablate: leave the remembered cells to minor collections in markRemembered (drop r.m.Marking()) —
// a string stored into an object a step scanned is lost, and the final pause's check panics.
func TestIncrementalMarking(t *testing.T) {
	want, _ := runOptsProgram(t, "inc.py", incrementalProgram, Options{}, nil)

	defer SetIncrementalForTest(true, true, 512)()
	defer mem.SetMarkPacingForTest(2<<10, 0)()
	defer mem.SetYoungBudgetForTest(256 << 10)()
	got, r := runOptsProgram(t, "inc.py", incrementalProgram, Options{GCStressVerify: true}, nil)
	if got != want {
		t.Fatalf("incremental marking: %q, want %q", got, want)
	}
	t.Logf("%d marks, %d steps", r.incMarks, r.incSteps)
	if r.incMarks == 0 || r.incSteps < 10*r.incMarks {
		t.Fatalf("%d incremental marks in %d steps: the program did not mark in steps", r.incMarks, r.incSteps)
	}
}
