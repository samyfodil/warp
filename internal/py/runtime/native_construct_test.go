package runtime

import (
	"fmt"
	"testing"
)

// TestNativeConstruct: a class call stays in machine code (the call template makes the instance from
// the class's construct plan and calls __init__): ten times the calls enter the code from Go no more
// often, but for the births log's. The instances live on, so no release of a last reference exits.
func TestNativeConstruct(t *testing.T) {
	const src = `
class P:
    def __init__(self, x, y=0):
        self.x = x
        self.y = y

def loop(n):
    keep = []
    t = 0
    i = 0
    while i < n:
        p = P(i, 1)
        keep.append(p)
        q = P(i)
        keep.append(q)
        t = (t + p.x + p.y + q.x) %% 1000003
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
	// The 9000 calls more exit only when the births log fills (BirthLogCap cells), for Go to take it.
	if runs[1] > runs[0]+90 {
		t.Fatalf("%d entries into machine code for 1000 class calls, %d for 10000: the calls exit to Go", runs[0], runs[1])
	}
}

// TestNativeConstructMatch: a class call made in machine code does what constructPlain does: the
// instance's class and attributes, the class's and the instance's reference counts, __init__
// returning something else than None, raising, changed while the calls run (on the class and on a
// base), a class with __del__, with no __init__, with __slots__, a super().__init__, recursion through
// __init__, too few arguments, and enough instances for the allocation buffer and the births log to
// fill.
func TestNativeConstructMatch(t *testing.T) {
	const src = `
import sys

class P:
    def __init__(self, x, y=0):
        self.x = x
        self.y = y

class Q(P):
    pass

class Bad:
    def __init__(self, x):
        self.x = x
        if x % 7 == 3:
            return x

class Boom:
    def __init__(self, x):
        self.x = x
        if x % 5 == 4:
            raise ValueError("boom %d" % x)

dels = []
class D:
    def __init__(self, x):
        self.x = x
    def __del__(self):
        dels.append(self.x)

class E:
    pass

class S:
    __slots__ = ("a", "b")
    def __init__(self, a, b):
        self.a = a
        self.b = b

class Sup(P):
    def __init__(self, x):
        super().__init__(x, x + 1)

class Node:
    def __init__(self, d):
        self.kids = [Node(d - 1), Node(d - 1)] if d > 0 else []

def size(n):
    return 1 + sum(size(k) for k in n.kids)

def init2(self, x, y=0):
    self.x = -x
    self.y = y

def run(n):
    out = []
    rc = sys.getrefcount(P)
    for i in range(n):
        p = P(i, 2)
        q = Q(i)
        out.append((p.x, p.y, q.x, q.y, type(p) is P, type(q) is Q, sys.getrefcount(p)))
        b = None
        try:
            b = Bad(i)
        except TypeError as e:
            out.append(str(e))
        out.append(b is None or b.x)
        x = "keep"
        try:
            x = Boom(i)
        except ValueError as e:
            out.append((str(e), x))
        D(i)
        out.append(E() is not None)
        s = S(i, -i)
        out.append(s.a + s.b)
        out.append(Sup(i).y)
        if i == n // 2:
            P.__init__ = init2
        if i == n * 3 // 4:
            del P.__init__
            try:
                P(1)
            except TypeError as e:
                out.append(str(e))
            P.__init__ = init2
    out.append(sys.getrefcount(P) - rc)
    try:
        E(1)
    except TypeError as e:
        out.append(str(e))
    try:
        Q()
    except TypeError as e:
        out.append(str(e))
    out.append(size(Node(10)))
    many = [P(i, i) for i in range(30000)]
    out.append(sum(m.x + m.y for m in many))
    out.append(len(dels))
    return out

r = run(400)
print(len(r))
print(r[:20])
print(r[-12:])
print([x for x in r if isinstance(x, str)][:8])
print(sum(x for x in r if type(x) is int), [x for x in r if isinstance(x, tuple)][-5:])
`
	want, _ := runNativeSrc(t, src, false)
	got, _ := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\nwant:\n%s", got, want)
	}
}
