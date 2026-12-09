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

	defer SetIncrementalForTest(true, true)()
	defer mem.SetMarkPacingForTest(2<<10, 512)()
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

const finalizerShapeProgram = `
import itertools

perms = list(itertools.permutations(("x", "y", "z", "w")))

class C:
    pass

def make(k):
    o = C()
    for n in perms[k % len(perms)]:
        setattr(o, n, k)
    return o

class D:
    def __init__(self, k):
        self.k = k
        self.me = self
    def __del__(self):
        global held, ran
        held = make(self.k)
        ran += 1

held = None
ran = bad = 0
window = [None] * 64
for k in range(4000):
    make(k)
    D(k)
    window[k % len(window)] = [[k, "k%d" % k] for i in range(16)]
    if held is not None:
        bad += any(getattr(held, n) != held.x for n in "yzw")
        held = None
print(ran > 0, bad)
`

// An object a finalizer makes while a final pause collects its cycle is born marked, and the shape it
// takes, which only dead objects held when the mark began, lives with its class's tree: the final
// pause's check runs on the marks the sweep reads.
//
// Ablate: check before the shape trees are marked (verifyMarking right after collectCycles in collect)
// — a shape the program reaches is unmarked, and the check panics.
func TestIncrementalFinalizerShapes(t *testing.T) {
	want, _ := runOptsProgram(t, "incdel.py", finalizerShapeProgram, Options{}, nil)

	defer SetIncrementalForTest(true, true)()
	defer mem.SetMarkPacingForTest(2<<10, 512)()
	defer mem.SetYoungBudgetForTest(256 << 10)()
	defer mem.SetGrowingFactorForTest(1.1)()
	got, r := runOptsProgram(t, "incdel.py", finalizerShapeProgram, Options{}, nil)
	if got != want {
		t.Fatalf("incremental marking: %q, want %q", got, want)
	}
	if r.incMarks < 5 {
		t.Fatalf("%d incremental marks (%d steps, collections by generation %v, heap %d bytes): too few to collect the cycles at a final pause",
			r.incMarks, r.incSteps, r.gcs.collections, r.m.HeapSize())
	}
}
