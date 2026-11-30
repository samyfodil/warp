package runtime

import (
	"bytes"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/value"
)

// TestPyShapes runs attribute reads and stores through the cache sites over the layout changes a
// shape must follow (deletes, __dict__ and __class__ assignment, the live __dict__, a shadowed
// cached_property, a descriptor gaining __set__, entries past the direct block), with shapes off and
// on, natively too, and checks that with them on the sites filled from shaped receivers.
func TestPyShapes(t *testing.T) {
	const want = "[150, 'AE', 9, 6, 30, 31, 16, 105, 5, 'AE2', 6, 42, 42, 7, 42, 'inst', 'inst', 'D', 'inst', 81, 4, 'prop', 1, 1, 0, 'del', True, 'TE']\n"
	art, err := compiler.Compile(pyShapesSrc, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	if leadOff(clsVersion) != value.PyClsVersionOff {
		t.Fatalf("a class's version tag sits at %d, native code reads it at %d", leadOff(clsVersion), value.PyClsVersionOff)
	}
	defer SetNativeThresholdForTest(0)()
	defer SetNoShapesForTest(false)()
	defer SetNoNativeForTest(false)()
	for _, mode := range []struct{ on, native bool }{{false, false}, {true, false}, {true, true}} {
		on := mode.on
		var out bytes.Buffer
		r, err := New(art, Options{MemCap: 64 << 20, Out: &out, Host: hostos.Real(), NoShapes: !on, NoNative: !mode.native})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("shapes %v: %v", on, err)
		}
		if got := out.String(); got != want {
			t.Fatalf("shapes %v: printed %q", on, got)
		}
		shaped := map[uint32]int{}
		for _, u := range r.units {
			for _, s := range u.ics {
				if s == nil || s.cell == 0 {
					continue
				}
				for e := 0; e < len(r.m.Body(s.cell)); e += value.PyICSize {
					switch k := r.icWord(s, e, value.PyICKindOff) & value.PyICKindMask; k {
					case value.PyICInstValue, value.PyICInstStore:
						if r.icWord(s, e, value.PyICAuxOff) != 0 {
							shaped[k]++
						}
					case value.PyICClassValue:
						if r.icWord(s, e, value.PyICAuxOff) == 0 && r.icWord(s, e, value.PyICIndexOff) != 0 {
							shaped[k]++
						}
					}
				}
			}
		}
		for _, k := range []uint32{value.PyICInstValue, value.PyICInstStore, value.PyICClassValue} {
			if on && shaped[k] == 0 {
				t.Errorf("no site of kind %d filled from a shaped receiver (%v)", k, shaped)
			}
			if !on && shaped[k] != 0 {
				t.Errorf("shapes off: %d sites of kind %d filled with a shape", shaped[k], k)
			}
		}
	}
}

const pyShapesSrc = `import functools
import sys

class P:
    k = 3
    def __init__(self, a):
        self.a = a
        self.b = a + 1
    def m(self):
        return self.a

class CP:
    @functools.cached_property
    def v(self):
        return 42

class D:
    def __get__(self, o, t):
        return "D"

class H:
    x = D()

class W:
    def __init__(self):
        for i in range(10):
            setattr(self, "f%d" % i, i)

def rd(o):
    return o.a + o.b

def rk(o):
    return o.k

def rv(o):
    return o.v

def rx(o):
    return o.x

def rf(o):
    return o.f8 + o.f1

def st(o, v):
    o.a = v

out = []
ps = [P(i) for i in range(5)]
s = 0
for _ in range(3):
    for p in ps:
        s += rd(p) + p.m() + rk(p)
        st(p, p.a)
out.append(s)
q = P(1)
del q.a
try:
    rd(q)
except AttributeError as e:
    out.append("AE")
q.a = 7
out.append(rd(q))
q2 = P(1)
del q2.b
q2.b = 5
out.append(rd(q2))
r = P(2)
r.__dict__ = {"a": 10, "b": 20}
out.append(rd(r))
st(r, 11)
out.append(rd(r))
class Q(P):
    k = 9
t = P(3)
t.__class__ = Q
out.append(rd(t) + rk(t))
u = P(4)
d = u.__dict__
d["a"] = 100
out.append(rd(u))
d["c"] = 5
out.append(u.c)
del d["a"]
try:
    rd(u)
except AttributeError:
    out.append("AE2")
d[1] = "nonstr"
u.a = 1
out.append(rd(u))
c = CP()
out.append(rv(c))
out.append(rv(c))
c.__dict__["v"] = 7
out.append(rv(c))
del c.v
out.append(rv(c))
h = H()
h.__dict__["x"] = "inst"
out.append(rx(h))
out.append(rx(h))
D.__set__ = lambda self, o, v: None
out.append(rx(h))
del D.__set__
out.append(rx(h))
ws = [W() for _ in range(3)]
out.append(sum(rf(w) for w in ws for _ in range(3)))
P.k = 4
out.append(rk(ps[0]))
P.a = property(lambda self: "prop")
out.append(ps[0].a)
del P.a
out.append(rd(ps[0]))
x = object()
p = P(0)
p.a = x
before = sys.getrefcount(x)
for _ in range(10):
    y = p.a
    z = rd.__class__
after = sys.getrefcount(x)
out.append(after - before)
del y
out.append(sys.getrefcount(x) - before)
import weakref
class F:
    def __del__(self):
        out.append("del")
f = F()
f.z = 1
wr = weakref.ref(f)
del f
out.append(wr() is None)
import abc
class MyABC(metaclass=abc.ABCMeta):
    __slots__ = "a"
class Unrelated:
    pass
MyABC.register(Unrelated)
try:
    MyABC.a.__set__(Unrelated(), 3)
except TypeError:
    out.append("TE")
print(out)
`
