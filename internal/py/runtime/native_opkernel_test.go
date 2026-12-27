package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeOpKernels runs the ops whose templates step strs, lists and tuples in kernels
// (pyOpKernel, pyGetSlice): % formatting, + of sequences (a list's += still extends it in place),
// str[i] and slices. Their output matches the interpreter's, identity included, and the loops stay in
// machine code; the cases the kernels leave to Go (other conversions, too few arguments, an index out
// of range) still raise as Go raises.
func TestNativeOpKernels(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 5000
	const src = `
def walk(n):
    acc = 0
    s = "héllo"
    for i in range(n):
        a = "<%s:%d>" % ("k", i - 1000)
        b = "%s%%" % i
        c = "x" + a
        d = [i] + [1, 2]
        e = (i,) + (3,)
        f = a[1] + a[-2]
        g = a[1:4] + a[:2] + a[-3:] + a[:]
        h = d[1:] + d[:-1]
        k = e[:1] + e[1:]
        acc += len(a) + len(b) + len(c) + len(d) + len(e) + len(f) + len(g) + len(h) + len(k)
    return acc

print(walk(5000))
s = "abc"
t = (1, 2)
print(s[:] is s, s + "" is s, "" + s is s, t[:] is t, t + () is t, s[0:3] is s, t[0:] is t)
l = [1]
m = l
l += [2]
print(l, m, l is m, [1] + [] == [1])
print("%s|%d|%i|%u|%%" % ("é", -5, 0, 1 << 61), "%s" % "only", "%d" % True, "%s" % (None,))
print("abc"[-1], "abc"[1:-1], "abc"[5:], "é"[0], (1, 2, 3)[1:], [1, 2, 3][-2:], (1, 2)[3:])
for bad in ['"%x" % 3', '"%s %s" % ("a",)', '"%s" % ("a", "b")', '"abc"[3]', '"%" % ()', '[1][::0]']:
    try:
        print(eval(bad))
    except Exception as e:
        print(type(e).__name__, e)
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if !strings.Contains(want, "True True True True True True True") {
		t.Fatalf("the interpreter's identities changed: %s", want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		for _, op := range []string{"PYMOD", "PYADD", "PYGETITEM", "PYGETSLICE"} {
			if strings.Contains(key, op) {
				left += c
			}
		}
	}
	// Three counted births a round fill the inline allocators' births log (mem.BirthLogCap) every
	// eighty rounds or so, and Go reads it: those handoffs are the log's, not the ops'.
	if left > n/50 {
		t.Fatalf("%d handoffs of %%, +, str[i] and slices for %d rounds: %v", left, n, st.OpHandoffs)
	}
}

// TestNativePowKernel: ** of two floats runs the PyOpPow kernel, as floatPow answers (libm's pow,
// its special cases first); what raises there, a negative base and any other kind still go to Go.
//
// Ablate: make pyPow hand everything off; every round's ** is a handoff.
func TestNativePowKernel(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 4000
	const src = `
def walk(n):
    acc = 0.0
    for i in range(n):
        d = 1.0 + i * 0.37
        acc += d ** -1.5 + d ** 0.5 + (d * 0.01) ** 2.25
        x = d
        x **= 0.75
        acc += x
    return acc

print(repr(walk(4000)))
nan, inf = float("nan"), float("inf")
print([repr(x ** y) for x, y in [(2.0, 0.0), (nan, 0.0), (nan, 2.0), (1.0, nan), (2.0, nan), (0.0, 3.0), (-0.0, 3.0), (inf, -1.0), (0.5, inf), (-2.0, 3.0), (-8.0, 2.0), (3, 2.0), (2.0, 3)]])
for bad in ['0.0 ** -1.0', '(-8.0) ** (1/3)', '10.0 ** 400.0', '(-0.0) ** -2.0']:
    try:
        print(eval(bad))
    except Exception as e:
        print(type(e).__name__, e)
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.Contains(key, "PYPOW") || strings.Contains(key, "PYINPLACEPOW") {
			left += c
		}
	}
	if left > n/50 {
		t.Fatalf("%d handoffs of ** for %d rounds: %v", left, n, st.OpHandoffs)
	}
}
