package runtime

import (
	"fmt"
	"testing"
)

// TestNativeDictSubclass: d[k], d[k] = v and k in d of an instance of a dict subclass that keeps
// dict's special methods (Django's ContextDict), and k in d of a dict, stay in machine code, keys
// given as keyword arguments and keys made at run time (another str cell of the same text) among
// them: ten times the operations enter the code from Go no more often.
func TestNativeDictSubclass(t *testing.T) {
	const src = `
class CD(dict):
    def __init__(self, ctx):
        super().__init__()
        self.ctx = ctx

def loop(n):
    d = CD(None)
    d["a"] = 1
    d["b"] = 2
    plain = {"a": 1, "x": 3}
    e = CD(None)
    e.update(a=5, b=6)
    k = "".join(["b"])
    t = 0
    i = 0
    while i < n:
        d["a"] = i
        t = (t + d["a"] + d["b"] + e["b"] + d[k]) %% 1000003
        e["a"] = t
        if k in e:
            t += 3
        if "b" in d:
            t += 1
        if "zz" in d:
            t += 100
        if "x" in plain:
            t += 2
        if "y" in plain:
            t += 200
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
		t.Fatalf("%d entries into machine code for 11000 subscripts and tests, %d for 110000: they exit to Go", runs[0], runs[1])
	}
}

// TestNativeDictSubclassMatch: a dict subclass's subscripts and membership tests in machine code do
// what Go's do: missing keys (KeyError, __missing__), keys of other kinds, a class that gains and
// loses __getitem__, __setitem__ and __contains__ while the loop runs, instances that change class, several
// subclasses through one site, an instance with the key deleted, a plain dict's absent and present
// str keys, a key equal to a stored one in another cell, and reference counts.
func TestNativeDictSubclassMatch(t *testing.T) {
	const src = `
import sys

class CD(dict):
    pass

class Other(dict):
    pass

class Miss(dict):
    def __missing__(self, k):
        return "missing " + k

def g(self, k):
    return "over " + dict.__getitem__(self, k)

def s(self, k, v):
    dict.__setitem__(self, k, v + "!")

def c(self, k):
    return k == "nope"

def run(n):
    out = []
    keep = "kept value"
    ds = [CD(a="1", b="2"), Other(a="o", b="p"), Miss(a="m", b="n")]
    plain = {"a": "x", "b": "y", 3: "int"}
    for i in range(n):
        for d in ds:
            d["a"] = "v%d" % (i % 3)
            d["k"] = keep
            out.append((d["a"], d["b"], "a" in d, "zz" in d, 3 in d, d["k"] is keep))
            try:
                out.append(d["zz"])
            except KeyError as e:
                out.append(("KeyError", str(e)))
            del d["k"]
            out.append("k" in d)
        out.append(("a" in plain, "zz" in plain, "".join(["a"]) in plain, 3 in plain, plain["".join(["b"])]))
        if i == n // 4:
            CD.__getitem__ = g
        if i == n // 3:
            CD.__setitem__ = s
            CD.__contains__ = c
        if i == n // 2:
            del CD.__getitem__
            del CD.__setitem__
            del CD.__contains__
        if i == 2 * n // 3:
            ds[0].__class__ = Other
            ds[1].__class__ = CD
    out.append(sys.getrefcount(keep))
    return out

def mono(n):
    out = []
    d = CD(a="1", b="2")
    for i in range(n):
        d["a"] = "w%d" % (i % 4)
        out.append((d["a"], d["b"], "a" in d, "q" in d))
        if i == n // 2:
            CD.__getitem__ = g
        if i == 5 * n // 8:
            CD.__setitem__ = s
            CD.__contains__ = c
        if i == 3 * n // 4:
            del CD.__getitem__
            del CD.__setitem__
            del CD.__contains__
        if i == 7 * n // 8:
            d.__class__ = Miss
            del d["b"]
    return [x for k, x in enumerate(out) if k == 0 or x != out[k - 1]]

r = run(60)
print(len(r))
print(r[:10])
print(r[-12:])
print([x for x in r if isinstance(x, tuple) and x and str(x[0]).startswith("over")][:4])
m = mono(800)
print(m)
`
	want, _ := runNativeSrc(t, src, false)
	got, _ := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\nwant:\n%s", got, want)
	}
}
