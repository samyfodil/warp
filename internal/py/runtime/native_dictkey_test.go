package runtime

import (
	"fmt"
	"testing"
)

// TestNativeDictKeys: d[k] and k in d of a dict keyed by tuples of strs and ints (Django's format
// cache), tuples equal to the stored ones in other cells, ints, None and bools stay in machine code
// (the dict kernels hash the key): ten times the lookups enter the code from Go no more often.
func TestNativeDictKeys(t *testing.T) {
	const src = `
def loop(n):
    lang = "".join(["en", "-us"])
    cache = {("DATE_FORMAT", "en-us"): 1, ("TIME_FORMAT", "en-us"): 2, (3, None): 4}
    ints = {1: 10, 2: 20, -5: 30, None: 40, True: 50}
    date, time, nope, three = ("DATE_FORMAT", lang), ("TIME_FORMAT", lang), ("NOPE", lang), (3, None)
    t = 0
    i = 0
    while i < n:
        t += cache[date] + cache[three]
        if time in cache:
            t += 1
        if nope in cache:
            t += 100
        t += ints[i %% 2 + 1] + ints[None] + ints[-5]
        if 7 in ints:
            t += 1000
        i += 1
    return t

print(loop(%d))
`
	var runs [2]int
	for k, n := range []int{1000, 10000} {
		want, _ := runNativeSrc(t, fmt.Sprintf(src, n), false)
		got, r := runNativeSrc(t, fmt.Sprintf(src, n), true)
		if got != want {
			t.Fatalf("native output %q, want %q", got, want)
		}
		runs[k] = r
	}
	if runs[1] > runs[0]+20 {
		t.Fatalf("%d entries into machine code for 9000 lookups, %d for 90000: they exit to Go", runs[0], runs[1])
	}
}

// TestNativeDictKeysMatch: lookups by tuple, int, bool and None keys in machine code find what Go's
// find: equal tuples of other cells, tuples of strs made at run time, nested and long tuples,
// tuples with floats, 1 and True and 1.0 as keys and items, -1 and -2 (one hash), ints past the hash
// modulus, missing keys (KeyError, a subclass's __missing__), keys deleted and put back, a dict that
// grows its table while looked up, and reference counts.
func TestNativeDictKeysMatch(t *testing.T) {
	const src = `
import sys

class Miss(dict):
    def __missing__(self, k):
        return ("missing", k)

def run(n):
    out = []
    keep = object()
    s = "".join(["a", "b"])
    d = {("ab", 1): "t1", (1,): "one", (True,): "true?", (): "empty", ((1, 2), 3): "nest",
         tuple(range(9)): "long", (1.5, "x"): "float", -1: "m1", -2: "m2", 2**62: "big",
         None: "none", 1: keep, (None, -1, "ab", 0): "mixed"}
    m = Miss(d)
    for i in range(n):
        keys = [("ab", 1), (s, 1), (1,), (True,), (1.0,), (), ((1, 2), 3), tuple(range(9)),
                (1.5, "x"), -1, -2, 2**62, None, 1, True, 1.0, (None, -1, s, 0), ("zz", i), i + 100]
        for k in keys:
            g = d.get(k, "-")
            out.append((k in d, "keep" if g is keep else g))
            try:
                v = d[k]
                out.append("keep" if v is keep else v)
            except KeyError:
                out.append("KeyError")
            v = m[k]
            out.append("keep" if v is keep else v)
        if i == n // 3:
            del d[(1,)]
            d[(s, 2)] = "t2"
        if i == n // 2:
            d[(1,)] = "back"
            for j in range(40):
                d[("grow", j)] = j
        if i == 2 * n // 3:
            del d[None]
    out.append(sys.getrefcount(keep))
    return out

r = run(90)
print(len(r))
print(r[:60])
print(r[-60:])
`
	want, _ := runNativeSrc(t, src, false)
	got, _ := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\nwant:\n%s", got, want)
	}
}
