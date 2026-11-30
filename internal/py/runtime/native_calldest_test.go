package runtime

import (
	"fmt"
	"os"
	"testing"
)

// TestNativeCallDestinations: a call whose destination dies at once (a call as a statement) stays in
// machine code, user functions and builtins alike: ten times the calls enter the code from Go no more
// often, and the output, the destructor order and the reference counts are the interpreter's.
func TestNativeCallDestinations(t *testing.T) {
	const src = `
def one(x):
    return x + 1

def nothing(x):
    return None

class C:
    def __init__(self, k):
        self.k = k
    def m(self, x):
        return x + self.k

def run(n):
    c = C(2)
    one_, nothing_, len_, isinstance_, int_, str_ = one, nothing, len, isinstance, int, "abc"
    t = 0
    i = 0
    while i < n:
        t += one_(one_(one_(i)))
        t += c.m(c.m(i))
        nothing_(i)
        one_(i)
        c.m(i)
        len_(str_)
        isinstance_(i, int_)
        i += 1
    return t

print(run(%d))
`
	const objs = `
log = []

class D:
    def __init__(self, n):
        self.n = n
    def __del__(self):
        log.append(self.n)

def mk(x):
    return D(x)

def keep(x):
    return [x, x]

def objs(n):
    i = 0
    t = 0
    while i < n:
        mk(i)
        t += len(keep(i))
        i += 1
    return t

print(objs(300), len(log), log[:5], log[-3:])
`
	var runs [2]int
	for k, n := range []int{500, 5000} {
		s := fmt.Sprintf(src, n)
		want, _ := runNativeSrc(t, s, false)
		got, r := runNativeSrc(t, s, true)
		if got != want {
			t.Fatalf("native output %q, want %q", got, want)
		}
		runs[k] = r
	}
	want, _ := runNativeSrc(t, objs, false)
	if got, _ := runNativeSrc(t, objs, true); got != want {
		t.Fatalf("native output %q, want %q", got, want)
	}
	if runs[1] > runs[0]+20 {
		t.Fatalf("%d entries into machine code for 500 iterations, %d for 5000: the calls exit to Go", runs[0], runs[1])
	}
}

// TestNativeCallDeaths runs testdata/calldeaths.py, dying call results whose last reference is the
// destination, results that alias an argument or the callee, builtins' dying answers, weakref
// callbacks and generators, with the native tier off and on: both print CPython's output.
func TestNativeCallDeaths(t *testing.T) {
	src, err := os.ReadFile("testdata/calldeaths.py")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/calldeaths.want")
	if err != nil {
		t.Fatal(err)
	}
	for _, native := range []bool{false, true} {
		got, runs := runNativeSrc(t, string(src), native)
		if got != string(want) {
			t.Fatalf("native %v: output\n%s\nwant\n%s", native, got, want)
		}
		if native && runs == 0 {
			t.Fatal("no machine code ran")
		}
	}
}
