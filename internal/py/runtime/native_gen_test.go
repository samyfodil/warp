package runtime

import (
	"fmt"
	goruntime "runtime"
	"testing"

	"github.com/samyfodil/warp/internal/py/compiler"
)

// runGenSrc runs src with the native tier off, on, or on with every function linked at once and a
// collection at every call and back edge (stress), and returns its output and the runtime's counts.
func runGenSrc(t *testing.T, src string, native, stress bool) (string, Stats) {
	t.Helper()
	art, err := compiler.Compile(src, "gens.py")
	if err != nil {
		t.Fatal(err)
	}
	var out progOut
	r, err := New(art, Options{Out: &out, NoNative: !native, NativeEager: stress, GCStress: stress})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return out.String(), r.Stats
}

func skipNoNativeGen(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		t.Skip("the native tier is off")
	}
}

// TestNativeGenStepsStay: the steps of plain generators stay in machine code (docs/89 §4.1): a for
// loop's step resumes the generator in the jitcore (HandPyGenResume) and its yield parks it back
// (PyYieldTemplate), and a builtin consuming one steps it through the Go entry's resume (genIn). Ten
// times the steps hand off no more often, and print what the interpreter prints.
func TestNativeGenStepsStay(t *testing.T) {
	skipNoNativeGen(t)
	const src = `
def evens(n):
    i = 0
    while i < n:
        yield i
        i += 2

def squares(g):
    for x in g:
        yield x * x

def words(n):
    i = 0
    while i < n:
        yield "ab"
        i += 2

def loop(n):
    t = 0
    for x in squares(evens(n)):
        t += x
    return t

def builtins(n):
    return sum(squares(evens(n))), max(x for x in evens(n)), len(list(evens(n))), len("".join(w for w in words(n)))

for k in range(20):
    a = loop(%d)
    b = builtins(%d)
print(a, b)
`
	for _, part := range []string{"loop", "builtins"} {
		var hand [2]int
		for k, n := range []int{400, 4000} {
			s := fmt.Sprintf(src, n, 2)
			if part == "builtins" {
				s = fmt.Sprintf(src, 2, n)
			}
			want, _ := runGenSrc(t, s, false, false)
			got, st := runGenSrc(t, s, true, false)
			if got != want {
				t.Fatalf("%s: native output %q, want %q", part, got, want)
			}
			hand[k] = st.Handoffs + st.Returned
		}
		if hand[1] > hand[0]+hand[0]/2+20 {
			t.Errorf("%s: %d handoffs and returns to Go for 400 items, %d for 4000: the generators' steps exit to Go", part, hand[0], hand[1])
		}
	}
}

// TestNativeGenMatch: generators resumed and parked in machine code behave as the interpreter's:
// send, throw and close after a native park, gi_frame and gi_running inside and outside a step, a
// raise from a natively resumed body (its traceback through the consumer), StopIteration inside a
// generator, yields inside try blocks and with blocks (Go's), returns of a value, generators nested
// deep and past the recursion limit, a generator whose consumer lets go of the last reference to the old item,
// and a generator abandoned mid-loop; with the native tier eager under collection stress as well.
func TestNativeGenMatch(t *testing.T) {
	skipNoNativeGen(t)
	const src = `
import sys

def count(n):
    i = 0
    while i < n:
        yield i
        i += 1

def walk(d):
    if d == 0:
        yield 1
        return
    for x in walk(d - 1):
        yield x
    yield d

def boom(n):
    for i in count(n):
        if i == n - 1:
            raise ValueError("boom %d" % i)
        yield i

def stopper():
    yield 1
    raise StopIteration

def tried(n):
    for i in count(n):
        try:
            yield i
        except KeyError:
            yield -1

def ret(n):
    yield from count(n)
    return n * 10

def running():
    g = running_gen()
    for x in g:
        print("in", x, g.gi_running, g.gi_frame is not None)
    print("after", g.gi_running, g.gi_frame)

def running_gen():
    yield 1
    yield 2

class Box:
    def __init__(self, v):
        self.v = v
    def __del__(self):
        dels.append(self.v)

dels = []

def boxes(n):
    i = 0
    while i < n:
        yield Box(i)
        i += 1

def main(n):
    out = []
    for x in count(n):
        out.append(x)
    print(sum(out), len(out))
    g = count(n)
    for x in g:
        if x == 3:
            break
    print(next(g), g.send(None))
    try:
        g.throw(KeyError("k"))
    except KeyError as e:
        print("thrown", e)
    print(list(g))
    g = count(n)
    for x in g:
        if x == 2:
            break
    g.close()
    print(list(g))
    print(sum(walk(3)), list(walk(4)), sum(walk(12)))
    try:
        for x in boom(n):
            pass
    except ValueError as e:
        tb = e.__traceback__
        names = []
        while tb is not None:
            names.append(tb.tb_frame.f_code.co_name)
            tb = tb.tb_next
        print("raised", e, names)
    try:
        for x in stopper():
            pass
    except RuntimeError as e:
        print("runtime", e)
    t = tried(5)
    print(next(t), next(t), t.throw(KeyError("x")), list(t))
    def r():
        v = yield from ret(n)
        yield v
    print(list(r()))
    running()
    for b in boxes(n):
        pass
    print(len(dels), dels[:3])
    del b
    print(len(dels))
    for b in boxes(n):
        if b.v == 3:
            break
    print(len(dels))

for k in range(30):
    main(8)
sys.setrecursionlimit(80)
try:
    print(sum(walk(200)))
except RecursionError:
    print("recursion")
sys.setrecursionlimit(1000)
print(sum(walk(60)))
`
	want, _ := runGenSrc(t, src, false, false)
	for _, stress := range []bool{false, true} {
		got, _ := runGenSrc(t, src, true, stress)
		if got != want {
			t.Fatalf("stress %v: native output\n%s\nwant\n%s", stress, got, want)
		}
	}
}
