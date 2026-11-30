//go:build arm64 || amd64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeDictItems: GETITEM and SETITEM of a dict and a str key it holds stay in machine code, and
// the output is the interpreter's: values, reference counts, a __del__ running when a store lets go of
// the last reference, and the misses the templates hand off (absent keys, free entries left by
// deletions, keys equal but not the same str, other key kinds, dict subclasses).
func TestNativeDictItems(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const hot = `
import sys

keys = ["key" + str(i) for i in range(40)]

def reads(n):
    d = {k: i for i, k in enumerate(keys)}
    three = keys[3]
    acc = 0
    for i in range(n):
        k = keys[i % 40]
        acc += d[k] + d[three] + len(k)
    return acc, sys.getrefcount(three), sys.getrefcount(keys[5])

def writes(n):
    d = {k: 0 for k in keys}
    v = [1]
    for i in range(n):
        k = keys[i % 40]
        j = keys[i % 7]
        d[k] = v
        d[j] = i
        n += len(k) + len(j)
    return sum(1 for k in keys if d[k] is v), sys.getrefcount(v), d[keys[6]], sys.getrefcount(keys[6])

def shared(n):
    k0, k1 = keys[0], keys[1]
    d = {k0: (1, 2), k1: [3]}
    got = []
    for i in range(n):
        x = d[k0]
        y = d[k1]
        got = [x, y]
    return got, sys.getrefcount(d[k0]), sys.getrefcount(d[k1]), sys.getrefcount(k0) + len(k0) + len(k1)

print(reads(3000), writes(3000), shared(3000))
`
	const edges = `
import sys

class Noisy:
    def __init__(self, tag):
        self.tag = tag
    def __del__(self):
        print("del", self.tag)

class Sub(dict):
    def __missing__(self, k):
        return "missing " + k

def misses(keys):
    d = {k: i for i, k in enumerate(keys)}
    out = []
    for k in keys + ["nope", "".join(["ke", "y1"]), 7, 2.5]:
        try:
            out.append(d[k])
        except KeyError as e:
            out.append(("KeyError", e.args))
    for k in keys[::2]:
        del d[k]
    for k in keys:
        out.append(d.get(k, "gone"))
        try:
            out.append(d[k])
        except KeyError:
            out.append("KeyError")
    s = Sub(a=1)
    out.append((s["a"], s["zz"]))
    return out

def deaths():
    k = "n" + str(1)
    d = {k: Noisy("first")}
    for i in range(3):
        d[k] = Noisy(i)
        print("stored", i)
    v = d[k]
    print(sys.getrefcount(v))
    d[k] = None
    print("cleared", sys.getrefcount(v))
    del v
    print("end")

def dying(n):
    keys = ["d" + str(i) for i in range(4)]
    d = {k: i for i, k in enumerate(keys)}
    acc = 0
    for i in range(n):
        v = d[keys[i % 4]]
        acc += v
        d[keys[i % 3]] = i
    e = {k: [i] for i, k in enumerate(keys)}
    for i in range(n):
        acc += len(e[keys[i % 4]])
        e[keys[i % 3]] = e[keys[(i + 1) % 4]]
        acc += len(e["d" + str(i % 4)])
    return acc, [sys.getrefcount(k) for k in keys], [sys.getrefcount(v) for v in e.values()]

def collide(n):
    keys = [str(i) for i in range(n)]
    d = {}
    for k in keys:
        d[k] = k
    for k in keys:
        d[k] = d[k] + "!"
    return sum(len(d[k]) for k in keys)

for _ in range(30):
    r = misses(["key" + str(i) for i in range(12)])
print(r)
deaths()
print(dying(3000))
print(collide(500))
`
	items := func(st Stats) int {
		n := 0
		for key, c := range st.OpHandoffs {
			if strings.Contains(key, "GETITEM") || strings.Contains(key, "SETITEM") {
				n += c
			}
		}
		return n
	}
	_, st := runNativeTier(t, "print(1)\n", true)
	startup := items(st)
	for name, src := range map[string]string{"hot": hot, "edges": edges} {
		want, _ := runNativeTier(t, src, false)
		got, st := runNativeTier(t, src, true)
		if got != want {
			t.Fatalf("%s: native:\n%s\ninterpreter:\n%s", name, got, want)
		}
		if name != "hot" {
			continue
		}
		if left := items(st) - startup; left > n/100 {
			t.Fatalf("%d handoffs of dict items for %d iterations: %v", left, n, st.OpHandoffs)
		}
	}
}
