package runtime

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestNativeTryStays: a try block's push and pop run in machine code and leave no handler record, so
// a loop of try blocks enters the code from Go no more often for ten times the iterations.
func TestNativeTryStays(t *testing.T) {
	const src = `
def loop(n):
    t = 0
    i = 0
    while i < n:
        try:
            t = t + i * 2
            t = t - 1
            t = t + i
        except ValueError:
            t = 0
        i += 1
    return t

print(loop(%d))
`
	var runs [2]int
	for k, n := range []int{500, 5000} {
		want, _ := runNativeSrc(t, fmt.Sprintf(src, n), false)
		got, r := runNativeSrc(t, fmt.Sprintf(src, n), true)
		if got != want {
			t.Fatalf("native output %q, want %q", got, want)
		}
		runs[k] = r
	}
	if runs[1] > runs[0]+5 {
		t.Fatalf("%d entries into machine code for 500 iterations, %d for 5000: the try blocks exit to Go", runs[0], runs[1])
	}
}

// TestNativeTryMatch: what try blocks do after machine code ran their push and pop prints what the
// interpreter prints: an exception raised after the push in Go, in a callee in machine code, in a
// nested block, caught by an outer handler, a finally, a with, a handler that raises, and a break
// and a return out of a block.
func TestNativeTryMatch(t *testing.T) {
	const src = `
class Ctx:
    def __init__(self, log):
        self.log = log
    def __enter__(self):
        return self
    def __exit__(self, *a):
        self.log.append("exit")
        return a[0] is KeyError

def boom(i):
    if i % 7 == 3:
        raise ValueError(i)
    if i % 11 == 5:
        raise KeyError(i)
    return i

def inner(i):
    try:
        x = i + 1
        y = x * 2
        z = y - x
        return boom(z + x) + 1
    except KeyError:
        return -1

def f(n):
    log = []
    t = 0
    for i in range(n):
        try:
            try:
                t = t + inner(i)
                t = t + i
                t = t - 1
                with Ctx(log):
                    t = t + boom(i)
            finally:
                t = t + 2
                t = t * 1
        except ValueError as e:
            t = t + e.args[0]
        except KeyError:
            t = t - 3
        for j in range(3):
            try:
                if j == 2 and i % 5 == 0:
                    break
                t = t + j
                t = t + 1
                t = t + 1
            except Exception:
                t = 0
            finally:
                t = t + 1
                t = t + 1
        try:
            raise RuntimeError("x")
        except RuntimeError:
            try:
                raise OSError("y")
            except OSError as e:
                t = t + len(str(e))
    return t, len(log)

def g(n):
    for i in range(n):
        try:
            if i == 4:
                return i
            a = i + 1
            b = a + 1
            c = b + 1
            d = c + 1
        finally:
            e = i + 1
            e = e + 1
            e = e + 1
            e = e + 1
            e = e + 1
    return -1

for n in (3, 40, 200):
    print(f(n), g(n))
`
	want, _ := runNativeSrc(t, src, false)
	got, runs := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native output %q, want %q", got, want)
	}
	if runs == 0 {
		t.Fatal("no code ran in machine code")
	}
}

// TestNativeGetIterTemplate: iter() of a register's own iterator or generator has a template, so the
// loops over one stay in the island.
func TestNativeGetIterTemplate(t *testing.T) {
	const src = `
def loop(it):
    t = 0
    for x in it:
        t = t + x
    return t

print(loop(iter([1, 2, 3])))
`
	art, err := compiler.Compile(src, "iter.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := New(art, Options{Out: &out, NativeEager: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	found := false
	for fi := range art.Funcs {
		f := &art.Funcs[fi]
		for pc, w := range bytecode.Words(art.Code[f.Entry : f.Entry+f.Length]) {
			if bytecode.WordOp(w) != bytecode.OpPyGetIter {
				continue
			}
			found = true
			u := r.unitOf(fi)
			if n := u.nats[fi-u.base]; n == nil || !n.native[pc] {
				t.Fatalf("function %d: iter() at instruction %d has no template", fi, pc)
			}
		}
	}
	if !found {
		t.Fatal("no iter() instruction")
	}
}

// TestNativeGetIterMatch: iter() of what is not its own iterator, a generator, an iterator over each
// kind of sequence, a tee object and a class with __iter__ gives what the interpreter gives.
func TestNativeGetIterMatch(t *testing.T) {
	const src = `
import itertools

class Seq:
    def __init__(self, n):
        self.n = n
    def __iter__(self):
        return iter(range(self.n))

def gen(n):
    for i in range(n):
        yield i

def f(n):
    t = 0
    for k in range(n):
        g = gen(4)
        for x in g:
            t = t + x
        for x in iter(g):
            t = t + x
        for x in (1, 2, 3):
            t = t + x
        for x in "abc":
            t = t + len(x)
        for x in {1: 2, 3: 4}:
            t = t + x
        for x in Seq(3):
            t = t + x
        a, b = itertools.tee([1, 2, 3])
        for x in a:
            t = t + x
        for x in b:
            t = t + x
        it = iter([5, 6])
        for x in it:
            t = t + x
        for x in it:
            t = t + x
        for x in map(abs, [-1, -2]):
            t = t + x
    return t

for n in (3, 70, 200):
    print(f(n))
try:
    for x in iter(itertools.tee([1])[0]):
        pass
    print("ok")
except TypeError as e:
    print(e)
`
	want, _ := runNativeSrc(t, src, false)
	got, _ := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native output %q, want %q", got, want)
	}
}
