package runtime

import (
	"bytes"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// storeTempProgram stores dying temporaries through attribute stores in every shape a store's deaths
// take: a temporary value, a temporary receiver, an instance stored on itself, an entry stored over
// itself, one value stored twice, a weakly referenced old value, slot members and a data descriptor
// added under a filled cache, with __del__ and weakref callback order and counts.
const storeTempProgram = `
import sys, weakref
log = []
class P:
    pass
class D:
    def __init__(self, n):
        self.n = n
    def __del__(self):
        log.append(self.n)
def temps(objs):
    for i, o in enumerate(objs):
        o.a = D(i)
def recv_temp(n):
    for i in range(n):
        P().a = D(i)
def self_store(objs):
    for o in objs:
        o.s = o
def same_old(objs):
    for o in objs:
        o.a = o.a
def twice(objs, v):
    for o in objs:
        t = (v, v)
        o.b = t
        o.c = t
def wr(objs):
    for i, o in enumerate(objs):
        o.w = D(100 + i)
objs = [P() for _ in range(300)]
temps(objs)
print(len(log))
temps(objs[:5])
print(log[:5], len(log))
log.clear()
recv_temp(300)
print(len(log), log[:3], log[-1])
log.clear()
self_store(objs)
print(sys.getrefcount(objs[7]))
for o in objs:
    del o.s
print(sys.getrefcount(objs[7]))
same_old(objs)
print(sys.getrefcount(objs[3].a), objs[3].a.n, len(log))
v = (7, 8)
b = sys.getrefcount(v)
twice(objs, v)
print(sys.getrefcount(v) - b, sys.getrefcount(objs[9].b))
cb = []
wr(objs)
r = weakref.ref(objs[4].w, lambda r: cb.append(len(log)))
objs[4].w = None
print(cb, log[-1:])
class S:
    __slots__ = ('x',)
def slots(ss):
    for i, s in enumerate(ss):
        s.x = D(200 + i)
ss = [S() for _ in range(300)]
slots(ss)
slots(ss)
print(len(log), log[-1])
class Q:
    pass
qs = [Q() for _ in range(300)]
def qstore(qs):
    for i, q in enumerate(qs):
        q.p = D(300 + i)
qstore(qs)
Q.p = property(lambda self: 'prop', lambda self, v: log.append(('set', v.n)))
log.clear()
qstore(qs[:3])
print(log[:4], qs[0].p)
`

// storeTempWant is CPython 3.12.3's output of storeTempProgram.
const storeTempWant = `0
[0, 1, 2, 3, 4] 5
300 [0, 1, 2] 299
3
2
2 3 0
600 3
[1] [104]
301 499
[('set', 300), 300, ('set', 301), 301] prop
`

func TestStoreTempDeaths(t *testing.T) {
	for _, off := range []bool{false, true} {
		restoreOff := SetNoNativeForTest(off)
		restore := SetNativeThresholdForTest(0)
		art, err := compiler.Compile(storeTempProgram, "t.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{MaxStack: 1 << 20, Out: &out, Host: hostos.Real()})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Errorf("native off %v: %v\n%s", off, err, out.String())
		} else if out.String() != storeTempWant {
			t.Errorf("native off %v: printed\n%s", off, out.String())
		}
		restore()
		restoreOff()
	}
}
