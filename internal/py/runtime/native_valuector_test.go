package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeValueCtors calls int, enumerate, range, iter of a dict and of a dict view, and
// _thread.get_ident in machine code (jitcore's PyInt, PyEnumerate, PyRange, PyIter and PyGetIdent),
// get_ident from a second thread too, which reads its own ident; the calls the kernels leave to Go
// (a padded, underscored, long or non-ASCII str, a float, a bad literal, a zero step, a dict that
// changes size under its iterator) answer as Go does.
func TestNativeValueCtors(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
import _thread, threading

def walk(n):
    d = {"a": 1, "b": 2}
    nums = ["12", "-7", "+3", "0"]
    acc = 0
    for i in range(n):
        acc += int(nums[i % 4]) + int(i) + int(True) + int()
        for j, x in enumerate([i, 1]):
            acc += j * x
        for j, x in enumerate((5,), 10):
            acc += j + x
        for k in iter(d):
            acc += d[k]
        for k, v in iter(d.items()):
            acc += v
        acc += len(range(i % 5)) + sum(range(1, 4, 2))
    return acc

def spin(n):
    seen = set()
    for i in range(n):
        seen.add(_thread.get_ident())
    return seen

print(walk(3000))
print(spin(3000) == {threading.get_ident()})
res = []
th = threading.Thread(target=lambda: res.append(spin(3000) == {threading.get_ident()} and threading.get_ident() != threading.main_thread().ident))
th.start()
th.join()
print(res)
print(int(" 7 "), int("1_000"), int("9" * 19), int(3.9), int("٣"), int(False))
for bad in ["x", "-", "", "1 2"]:
    try:
        int(bad)
    except ValueError as e:
        print(e)
try:
    range(1, 2, 0)
except ValueError as e:
    print(e)
print(list(range(True, 4)), list(enumerate("ab", True)), list(enumerate(iter([1]))), list(enumerate(x for x in "q")))
d2 = {"a": 1}
it2 = iter(d2)
d2["b"] = 2
try:
    next(it2)
except RuntimeError as e:
    print(e)
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if !strings.Contains(want, "True\n[True]\n") {
		t.Fatalf("the interpreter's output changed: %s", want)
	}
	left := 0
	for key, c := range st.BuiltinHandoffs {
		for _, name := range []string{"class int", "class enumerate", "class range", "get_ident", "iter"} {
			if strings.HasPrefix(key, name) {
				left += c
			}
		}
	}
	if left > n/50 {
		t.Fatalf("%d constructor handoffs for %d rounds: %v", left, n, st.BuiltinHandoffs)
	}
}

// TestNativeReturnDrops: a return out of a loop lets the last reference of the loop's iterator (of a
// reversed list, an enumerate, a dict view) die in the jitcore (PyDrop), with no handoff; an
// iterator over a list holding an object with __del__ hands its death to Go, which runs the
// finalizer.
func TestNativeReturnDrops(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
class D:
    dels = 0
    def __del__(self):
        D.dels += 1

def find(ds, k):
    for d in reversed(ds):
        if k in d:
            return d[k]
    return 0

def first(xs):
    for j, x in enumerate(xs):
        if x:
            return j + x
    return 0

def key(d):
    for k, v in d.items():
        return v
    return 0

def held(i):
    for x in [D(), i]:
        return i

def walk(n):
    acc = 0
    ds = [{"a": 1}, {"b": 2}, {"c": 3}]
    for i in range(n):
        acc += find(ds, "b") + first([0, i]) + key(ds[2])
        if i % 100 == 0:
            acc += held(i)
    return acc

print(walk(3000), D.dels)
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if !strings.HasSuffix(want, " 30\n") {
		t.Fatalf("the interpreter's output changed: %s", want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.HasPrefix(key, "op RETURN") {
			left += c
		}
	}
	if left > n/50 {
		t.Fatalf("%d return handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
}

// TestNativeGetIterKernel: a for loop over a dict, its keys, values or items view, a str, or an
// instance of a list, tuple or str subclass with no __iter__ of its own starts its iterator in
// jitcore's PyIter, without a handoff, and a str's steps take its ASCII characters in PyIterNext; a
// dict subclass, a set, a dict changed while its loop runs, an empty str, a non-ASCII one and a
// subclass given __iter__ late still answer as the interpreter does.
func TestNativeGetIterKernel(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
class DD(dict):
    def __iter__(self):
        return iter(["sub"])

class NL(list):
    pass

class NT(tuple):
    pass

class NS(str):
    pass

class Late(list):
    pass

def walk(n):
    acc = 0
    d = {"a": 1, "b": 2, 3: 4}
    s = "hello"
    nl, nt, ns, late = NL([1, 2, 3]), NT((4, 5)), NS("xy"), Late([7])
    for i in range(n):
        for x in nl:
            acc += x
        for x in nt:
            acc += x
        for c in ns:
            acc += ord(c)
        for x in late:
            acc += x
        if i == n - 50:
            Late.__iter__ = lambda self: iter([100, 200])
            nl.append(4)
        for k in d:
            acc += len(str(k))
        for k in d.keys():
            acc += 1
        for v in d.values():
            acc += v
        for k, v in d.items():
            acc += v
        for c in s:
            acc += ord(c)
        if i % 100 == 0:
            for c in "":
                acc -= 1
            for c in "h\u00e9llo" + ns:
                acc += ord(c)
            for k in DD(x=1):
                acc += len(k)
            for x in {i, 1}:
                acc += x
            try:
                for k in d:
                    d[i] = 0
            except RuntimeError as e:
                acc += len(str(e))
            del d[i]
    return acc

print(walk(3000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left, steps := 0, 0
	for key, c := range st.OpHandoffs {
		if strings.HasPrefix(key, "op ") && strings.Contains(key, "GETITER") {
			left += c
		}
		if strings.HasPrefix(key, "op PYFORITER str") {
			steps += c
		}
	}
	if left > n/20 {
		t.Fatalf("%d GETITER handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
	// The str of a non-ASCII character steps in Go, ten steps every hundredth round.
	if steps > n/5 {
		t.Fatalf("%d str iterator steps handed off for %d rounds: %v", steps, n, st.OpHandoffs)
	}
}

// TestNativeGetattrHookSites: method loads on an instance whose class has a __getattr__ of its own
// (and no __getattribute__) take their cache entries in machine code, both a class function and a
// function the instance holds, given no self (Django's translation Trans, which keeps what
// __getattr__ found as an own attribute); a name only __getattr__ answers, and one deleted midway,
// still go through it.
func TestNativeGetattrHookSites(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
def real(x):
    return x + 1

class Trans:
    calls = 0
    def __getattr__(self, name):
        Trans.calls += 1
        if name == "dyn":
            return lambda x: x * 2
        if name == "real":
            setattr(self, name, real)
            return real
        raise AttributeError(name)
    def m(self, x):
        return x - 1

def walk(n):
    t = Trans()
    acc = 0
    for i in range(n):
        acc += t.real(i) + t.m(i)
        if i % 100 == 0:
            acc += t.dyn(i)
        if i == n // 2:
            del t.real
    return acc, Trans.calls

print(walk(3000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.HasPrefix(key, "method") {
			left += c
		}
	}
	if left > n/20 {
		t.Fatalf("%d method load handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
}

// TestNativeJumpDyingOperand: an if on a list, a tuple, a dict, an iterator or an instance that dies
// at the test, held elsewhere too, takes its truth in machine code and lets go of its reference there;
// one the test would leave at zero, and a __bool__, still answer as the interpreter does.
func TestNativeJumpDyingOperand(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
import sys

class O:
    pass

class B:
    def __bool__(self):
        return False

held = [[1], [], (2,), (), {1: 2}, {}, iter([1]), O()]

def pick(i):
    return held[i % len(held)]

def walk(n):
    acc = 0
    for i in range(n):
        if pick(i):
            acc += 1
        if not pick(i + 1):
            acc += 2
        if i % 100 == 0:
            if [i]:
                acc += 3
            if B():
                acc += 4
    return acc, [sys.getrefcount(h) for h in held]

print(walk(3000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.HasPrefix(key, "op PYJUMPIF") {
			left += c
		}
	}
	if left > n/20 {
		t.Fatalf("%d jump handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
}

// TestNativeExcMatch: an except clause's test of a builtin exception or one of a Python subclass
// against a builtin exception class, a Python one or a tuple of them takes its answer in jitcore's
// PyExcMatch, a missed clause among them; a clause of a class that is no exception still raises
// TypeError as the interpreter does.
func TestNativeExcMatch(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
class MyErr(KeyError):
    pass

class Other(Exception):
    pass

def get(d, k):
    try:
        return d[k]
    except (TypeError, AttributeError, KeyError, ValueError, IndexError):
        return -1

def mine(i):
    try:
        if i % 2:
            raise MyErr(i)
        raise Other(i)
    except LookupError as e:
        return 1
    except Other:
        return 2

def bad():
    try:
        raise ValueError
    except int:
        return 0

def walk(n):
    acc = 0
    d = {"a": 1}
    for i in range(n):
        acc += get(d, "a") + get(d, "b") + get([], 0) + mine(i)
        if i % 500 == 0:
            try:
                bad()
            except TypeError as e:
                acc += len(str(e))
    return acc

print(walk(3000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.HasPrefix(key, "op PYEXCMATCH") {
			left += c
		}
	}
	if left > n/20 {
		t.Fatalf("%d except clause handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
}

func TestNativeDictStoreKernel(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
import sys

class D(dict):
    pass

g = {}

def fill(i, held):
    d = {}
    d[i] = held
    d["a" + str(i % 7)] = i
    d[(i, "t")] = [i]
    d[None] = d.get(None, 0)
    d[True] = 2
    d[i] = i
    e = D()
    e[i % 3] = 1
    e["k"] = held
    g[i % 50] = i
    return len(d) + len(e) + d[i] + e[i % 3]

def walk(n):
    acc = 0
    held = object()
    for i in range(n):
        acc += fill(i, held)
    big = {}
    for i in range(n):
        big[i] = str(i)
        big["s" + str(i)] = i
    acc += len(big) + sys.getrefcount(held)
    d = {1: 1}
    try:
        for k in d:
            d[k + 1] = 0
    except RuntimeError as e:
        acc += len(str(e))
    return acc, len(g), list(big)[:4]

print(walk(3000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.HasPrefix(key, "op PYSETITEM") {
			left += c
		}
	}
	if left > n/5 {
		t.Fatalf("%d SETITEM handoffs of %d: %v", left, 10*n, st.OpHandoffs)
	}
}

// TestNativeSetKernels: set building, adds and membership tests stay in machine code. The tuple key
// is a local: one built in the test itself dies there, and Go frees it (TestNativeOperandDeaths).
func TestNativeSetKernels(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
WORDS = frozenset(["get", "post", "put"])

def walk(n):
    acc = 0
    for i in range(n):
        k = (i, "t")
        s = set()
        s.add("a")
        s.add(i)
        s.add((i, "t"))
        s.add(i)
        s.add(None)
        acc += len(s) + ("a" in s) + (i in s) + (k in s) + (i + 1 in s)
        acc += ("get" in WORDS) + ("head" in WORDS) + (None in s)
        u = {x for x in (i, i + 1, "a", i)}
        acc += len(u) + len({i, "b", None}) + len(set((i, i, "c"))) + len(set([None, i]))
    return acc

print(walk(3000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.HasPrefix(key, "op PYCONTAINS") || strings.HasPrefix(key, "op PYSETADD") || strings.HasPrefix(key, "op PYBUILDSET") {
			left += c
		}
	}
	for key, c := range st.BuiltinHandoffs {
		if strings.Contains(key, "add") || strings.HasPrefix(key, "class set") || strings.HasPrefix(key, "set") {
			left += c
		}
	}
	if left > n/20 {
		t.Fatalf("%d set handoffs for %d rounds: %v %v", left, n, st.OpHandoffs, st.BuiltinHandoffs)
	}
}

func TestNativeBoolArith(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
def walk(n):
    acc = 0
    f = 0.5
    out = []
    s = {1, 3, 5}
    for i in range(n):
        acc += i in s
        acc = acc + (i & 1 == 0) - (i > 7)
        acc += True * 3 + (i in s) * i
        f += (i in s)
        f = f - True
        if i < 3:
            out.append((True + True, True - False, False * 7, True / 2, 2.5 + True, True + 0.25, type(True + True).__name__))
    return acc, f, out

print(walk(3000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.HasPrefix(key, "op PYADD") || strings.HasPrefix(key, "op PYSUB") || strings.HasPrefix(key, "op PYMUL") ||
			strings.HasPrefix(key, "op PYINPLACE") {
			left += c
		}
	}
	if left > n/20 {
		t.Fatalf("%d bool arithmetic handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
}

func TestNativeBytesSlice(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
def walk(n):
    data = b"GET /index.html HTTP/1.1\r\nHost: x\r\n"
    acc = 0
    out = []
    for i in range(n):
        k = i % 9
        head = data[:k]
        tail = data[k:]
        mid = data[k:-k]
        same = data[:]
        none = data[k:k]
        acc += len(head) + len(tail) + len(mid) + (same is data) + (none is b"") + len(data[-3:])
        if i < 3:
            out.append((head, mid[:4], none, data[30:], data[100:], type(tail).__name__))
    return acc, out

print(walk(3000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.HasPrefix(key, "op PYGETSLICE") {
			left += c
		}
	}
	if left > n/20 {
		t.Fatalf("%d bytes slice handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
}
