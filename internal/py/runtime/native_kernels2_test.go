package runtime

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// runKernelProgram runs src eagerly linked (native) or in the interpreter, and returns its output,
// the calls each builtin's kernel answered and the run's stats.
func runKernelProgram(t *testing.T, src string, native bool) (string, map[string]int, Stats) {
	t.Helper()
	art, err := compiler.Compile(src, "k.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := New(art, Options{Out: &out, NativeEager: native, NoNative: !native, CallStats: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatalf("native=%v: %v\n%s", native, err, out.String())
	}
	hits := map[string]int{}
	for _, h := range r.NativeBuiltinHits() {
		hits[h.Name] = h.Hits
	}
	return out.String(), hits, r.Stats
}

// storeHandoffs is the attribute stores handed off, less the room requests among them: the pacing
// exit, one per collection, which the largest inline allocation (an extension cell) takes most often.
func storeHandoffs(st Stats) int {
	n := 0
	for key, c := range st.OpHandoffs {
		if strings.Contains(key, "set store") && !strings.Contains(key, " room") {
			n += c
		}
	}
	return n
}

func handoffsOf(st Stats, ops ...string) int {
	n := 0
	for key, c := range st.OpHandoffs {
		for _, op := range ops {
			if strings.Contains(key, op) {
				n += c
				break
			}
		}
	}
	return n
}

func sameAsInterpreter(t *testing.T, src string) (string, map[string]int, Stats) {
	t.Helper()
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	want, _, _ := runKernelProgram(t, src, false)
	got, hits, st := runKernelProgram(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	return got, hits, st
}

// TestNativeGetattribute: attribute loads on instances whose class defines a Python
// __getattribute__, one using super() (a closure), call it in machine code from the class's plan; an
// AttributeError it raises goes to __getattr__, any other error stays the load's, and the reference
// counts are the interpreter's.
func TestNativeGetattribute(t *testing.T) {
	const n = 3000
	const src = `
import sys

class Lazy:
    def __init__(self, w):
        object.__setattr__(self, "_w", w)
    def __getattribute__(self, name):
        if name[0] == "_":
            return super().__getattribute__(name)
        return getattr(super().__getattribute__("_w"), name)

class Echo:
    def __getattribute__(self, name):
        return name + name

class Fallback(Echo):
    def __getattribute__(self, name):
        if name == "boom":
            raise AttributeError(name)
        return Echo.__getattribute__(self, name)
    def __getattr__(self, name):
        return "fallback:" + name

class T:
    def __init__(self):
        self.x = 1
        self.items = [1, 2]

def walk(n):
    t = T()
    lz, e = Lazy(t), Echo()
    acc, s = 0, ""
    for i in range(n):
        acc += lz.x + len(lz.items)
        s = e.ab
        if i == n // 2:
            t.x = 5
    return acc, s, sys.getrefcount(t), sys.getrefcount(lz), sys.getrefcount(s)

def fall(n):
    f = Fallback()
    out = []
    for i in range(n):
        out.append(f.boom)
        out.append(f.cd)
    return out[-2:], len(out)

print(walk(3000))
print(fall(50))

class R:
    def __getattribute__(self, name):
        raise KeyError(name)

try:
    R().q
except KeyError as e:
    print("KeyError", e)
`
	out, _, st := sameAsInterpreter(t, src)
	if !strings.Contains(out, "fallback:boom") || !strings.Contains(out, "KeyError 'q'") {
		t.Fatalf("the interpreter's output changed: %s", out)
	}
	if left := handoffsOf(st, " Lazy", " Echo", " Fallback"); left > n/30+2*50 {
		t.Fatalf("%d attribute load handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
}

// TestNativeDequeKernels: a deque's append, appendleft, pop, popleft and truth test run in their
// kernels, a subclass's too, while the ring has room and keeps its size; the rest (growing and
// shrinking the ring, maxlen) is Go's, and the results are the interpreter's.
func TestNativeDequeKernels(t *testing.T) {
	const n = 3000
	const src = `
from collections import deque

class D(deque):
    pass

def walk(n, d):
    acc = 0
    for i in range(n):
        d.append(i)
        d.appendleft(-i)
        if d:
            acc += d.pop() - d.popleft()
        if i % 3 == 0:
            d.append([i])
    while d:
        acc += len(d.popleft())
    return acc, len(d), bool(d)

print(walk(3000, deque()))
print(walk(300, D()))
m = deque(maxlen=3)
for i in range(10):
    m.append(i)
    m.appendleft(i)
print(m, len(m))
try:
    deque().pop()
except IndexError as e:
    print("IndexError", e)
`
	_, hits, st := sameAsInterpreter(t, src)
	for _, name := range []string{"append", "appendleft", "pop", "popleft"} {
		if h := hits["collections.deque."+name]; h < n*8/10 {
			t.Errorf("deque.%s answered %d times by its kernel", name, h)
		}
	}
	if left := handoffsOf(st, "JUMP", "TRUTH", "NOT"); left > n/30 {
		t.Fatalf("%d truth handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
}

// TestNativeStrHashKernels: dict.get by fresh ASCII strs (slices, whose hash no one has computed
// yet) computes the hash in the kernel, SipHash-1-3 as Go's, and stores it in the str, so lookups find
// the keys Go hashed and Go finds the ones the kernel did; a non-ASCII str's is Go's.
func TestNativeStrHashKernels(t *testing.T) {
	const n = 3000
	const src = `
def walk(n):
    big = "".join(chr(97 + i % 26) for i in range(80))
    d = {}
    for i in range(30):
        for w in range(17):
            d[big[i:i + w]] = i * 100 + w
    acc = 0
    for i in range(n):
        j, w = i % 31, i % 18
        acc += d.get(big[j:j + w], -1)
    k = big[2:40]
    d[k] = 7
    same = [hash(big[i:i + 9]) == hash("".join(list(big[i:i + 9]))) for i in (0, 5)]
    return acc, d.get(big[2:40]), d.get("é" + big[0:3], 0), d.get(big[3:3]), same

print(walk(3000))
`
	_, hits, _ := sameAsInterpreter(t, src)
	if h := hits["dict.get"]; h < n*9/10 {
		t.Errorf("dict.get by fresh strs answered %d of %d times by its kernel", h, n)
	}
}

// TestNativeStrSubclassLen: len() of an instance of a str subclass that keeps str's __len__ runs in
// its kernel; one whose class defines __len__ calls it.
func TestNativeStrSubclassLen(t *testing.T) {
	const n = 3000
	const src = `
class S(str):
    pass

class L(str):
    def __len__(self):
        return 42

def walk(n):
    s, l = S("hello"), L("ab")
    acc = 0
    for i in range(n):
        acc += len(s) + len(l)
    return acc

print(walk(3000))
`
	_, hits, _ := sameAsInterpreter(t, src)
	if h := hits["builtins.len"]; h < n-1 {
		t.Errorf("len answered %d times by its kernel", h)
	}
}

// TestNativeDictFreshStrKeys: subscripts, stores and membership tests of a dict by strs machine code
// just made (a concatenation, a slice, lower), whose hashes no one has kept yet, run in the dict
// kernels, which hash them, instead of leaving machine code.
func TestNativeDictFreshStrKeys(t *testing.T) {
	const n = 3000
	src := func(n int) string {
		return fmt.Sprintf(`
def walk(n):
    big = "".join(chr(97 + i %% 26) for i in range(60))
    pre = [big[k:k + 5].upper() for k in range(41)]
    suf = "Zz"
    d = {}
    acc = 0
    for i in range(n):
        j = i %% 40
        d[pre[j] + suf] = i
        acc += d[pre[j] + suf] + d.get(pre[j][1:], 0)
        d[pre[j][1:]] = 1
        if pre[j + 1].lower() in d:
            acc += 1
    return acc, len(d), sorted(d)[:3]

print(walk(%d))
`, n)
	}
	_, _, st := sameAsInterpreter(t, src(n))
	_, _, idle := runKernelProgram(t, src(0), true)
	if left := handoffsOf(st, "PYGETITEM", "PYSETITEM", "PYCONTAINS"); left > n/30 {
		t.Fatalf("%d subscript handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
	if exits := st.Entries - idle.Entries; exits > n/30 {
		t.Fatalf("%d exits from machine code for %d rounds", exits, n)
	}
}

// TestNativeStarCalls: a call's *args and **kwargs (OpPyListExtend, OpPyDictMerge) are built by
// list.extend's and dict.update's kernels, and a list growing past its storage by list.append's; a
// repeated keyword stays Go's TypeError.
func TestNativeStarCalls(t *testing.T) {
	const n = 3000
	const src = `
def f(*a, **k):
    return len(a) + len(k)

def walk(n):
    acc = 0
    xs, t, kw = [1, 2, 3], (4, 5), {"x": 1, "y": 2}
    for i in range(n):
        acc += f(*xs, *t, **kw)
    out = []
    for i in range(n):
        out.append([i])
    return acc, len(out)

print(walk(3000))
kw = {"x": 1}
try:
    f(**kw, **{"x": 2})
except TypeError as e:
    print("TypeError", e)
try:
    f(**{1: 2})
except TypeError as e:
    print("TypeError", e)
`
	out, _, st := sameAsInterpreter(t, src)
	if !strings.Contains(out, "multiple values") {
		t.Fatalf("the interpreter's output changed: %s", out)
	}
	if left := handoffsOf(st, "PYLISTEXTEND", "PYDICTMERGE", "PYLISTAPPEND"); left > n/30 {
		t.Fatalf("%d star-call and append handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
}

// TestNativeAttrAppendExt: an __init__ storing more attributes than an instance's direct block holds
// appends the rest in machine code, extension cells made as heap.AppendSlot makes them, up to the
// count a property index is built at; the instances are the interpreter's.
func TestNativeAttrAppendExt(t *testing.T) {
	const n = 1000
	const src = `
class Wide:
    def __init__(self, i):
        self.a0 = i; self.a1 = i; self.a2 = i; self.a3 = i; self.a4 = i
        self.a5 = i; self.a6 = i; self.a7 = i; self.a8 = [i]; self.a9 = i
        self.b0 = i; self.b1 = i; self.b2 = i; self.b3 = i; self.b4 = i
        self.b5 = i; self.b6 = i; self.b7 = i; self.b8 = i; self.b9 = str(i)

class Huge(Wide):
    def __init__(self, i):
        super().__init__(i)
        for k in range(20):
            setattr(self, "c%d" % k, k)

def walk(n):
    acc = 0
    for i in range(n):
        w = Wide(i)
        acc += w.a0 + w.a8[0] + w.b8 + len(w.b9)
    h = Huge(3)
    return acc, sorted(vars(w).items())[:4], len(vars(w)), len(vars(h)), h.c19, h.b9

print(walk(1000))
`
	_, _, st := sameAsInterpreter(t, src)
	if left := storeHandoffs(st); left > n/30 {
		t.Fatalf("%d attribute store handoffs for %d instances: %v", left, n, st.OpHandoffs)
	}
}

// TestNativeAttrAppendFreshExt: the store that opens an instance's extension cell in machine code
// leaves the rest of the cell empty for the stores Go appends after it, though the cell comes off a
// free list of dead tuples' cells of every size about its own, whose slots held lists, and Go
// appends the rest of its entries.
func TestNativeAttrAppendFreshExt(t *testing.T) {
	const n = 2000
	const src = `
class P:
    def __init__(self, i):
        self.a0 = i; self.a1 = i; self.a2 = i; self.a3 = i
        self.a4 = i; self.a5 = i; self.a6 = i; self.a7 = i
        self.a8 = [i]
        for k in range(7):
            setattr(self, "y%d" % k, [i, k])

def walk(n):
    acc = 0
    for i in range(n):
        t = [tuple([k, i] for k in range(m)) for m in range(1, 31)]
        del t
        p = P(i)
        acc += p.a8[0] + len(vars(p)) + len(p.y6)
    return acc, sorted(vars(p))

print(walk(2000))
`
	_, _, st := sameAsInterpreter(t, src)
	if left := storeHandoffs(st); left > n/30 {
		t.Fatalf("%d attribute store handoffs for %d instances: %v", left, n, st.OpHandoffs)
	}
}

// TestNativeStrSubclassOfInt: a str subclass of str's constructor called with an int makes the
// instance in object()'s kernel, its base the int's decimal str; a larger int is Go's.
func TestNativeStrSubclassOfInt(t *testing.T) {
	const n = 3000
	const src = `
class S(str):
    pass

def walk(n):
    out = []
    for i in range(n):
        out.append(S(i * 7919 - 99999))
    return out[0], out[-1], type(out[5]).__name__, sum(len(s) for s in out), S(10**12), S(-5) + "x"

print(walk(3000))
`
	_, _, st := sameAsInterpreter(t, src)
	key := 0
	for k, c := range st.BuiltinHandoffs {
		if strings.HasPrefix(k, "class S ") {
			key += c
		}
	}
	if key > n/30 {
		t.Fatalf("%d constructor handoffs for %d instances: %v", key, n, st.BuiltinHandoffs)
	}
}

// TestNativeContextVarGet: ContextVar.get, with and without a default, reads the running thread's
// context in its kernel, through set and Context.run; a variable with no value and no default is
// Go's LookupError.
func TestNativeContextVarGet(t *testing.T) {
	const n = 3000
	const src = `
import contextvars, threading

cv = contextvars.ContextVar("cv", default=7)
nd = contextvars.ContextVar("nd")

def walk(n):
    acc = 0
    for i in range(n):
        acc += cv.get() + nd.get(1)
        if i == n // 2:
            cv.set(3)
            nd.set(10)
    return acc

print(walk(3000))
ctx = contextvars.copy_context()
print(ctx.run(lambda: (cv.set(100), walk(10))[1]), cv.get(), nd.get())
seen = []
th = threading.Thread(target=lambda: seen.append((cv.get(), nd.get(-1), walk(20))))
th.start()
th.join()
print(seen, cv.get())
try:
    contextvars.ContextVar("q").get()
except LookupError as e:
    print("LookupError", type(e.args[0]).__name__)
`
	out, hits, _ := sameAsInterpreter(t, src)
	if !strings.Contains(out, "LookupError") {
		t.Fatalf("the interpreter's output changed: %s", out)
	}
	if h := hits["_contextvars.ContextVar.get"]; h < 2*n*9/10 {
		t.Errorf("ContextVar.get answered %d of %d times by its kernel: %v", h, 2*n, hits)
	}
}
