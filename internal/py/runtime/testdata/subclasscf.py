import copy, pickle
class C(complex):
    def norm(self):
        return abs(self)
class F(frozenset):
    def first(self):
        return min(self)
c = C(3, 4)
print(c, repr(c), c.real, c.imag, c.norm(), type(c).__name__, type(c + 1).__name__, c + 1, -c, +c, abs(c), bool(C(0)), c == 3+4j, hash(c) == hash(3+4j))
print(C("1+2j"), C(), isinstance(c, complex), c.conjugate(), type(c.conjugate()).__name__, complex(c), type(complex(c)).__name__)
f = F([3, 1, 2])
print(sorted(f), f.first(), type(f).__name__, type(f | {9}).__name__, sorted(f | {9}), 2 in f, len(f), hash(f) == hash(frozenset([1, 2, 3])), f == {1, 2, 3}, F() == frozenset())
print(type(f.union([5])).__name__, type(f.copy()).__name__, repr(F([1])), repr(F()))
class C2(complex):
    def __new__(cls, x):
        return super().__new__(cls, x, x)
print(C2(2), type(C2(2)).__name__)
class F2(frozenset):
    def __new__(cls, *xs):
        return super().__new__(cls, xs)
print(sorted(F2(1, 2, 3)), type(F2(1)).__name__)
print(type(copy.copy(f)).__name__, sorted(copy.copy(f)), type(pickle.loads(pickle.dumps(f))).__name__, type(pickle.loads(pickle.dumps(c))).__name__, pickle.loads(pickle.dumps(c)))
d = {f: 1, c: 2}
print(d[frozenset([1, 2, 3])], d[3+4j])
f.x = 1
print(f.x, vars(f))
class S(set): pass
print(repr(S([1])), repr(S()), str(S([2])))
class F(frozenset): pass
print(repr(F([1, 2])), str(F()))
import weakref
for b in (complex, frozenset):
    K = type("K", (b,), {})
    print(b.__name__, [k for k in ("__dict__", "__weakref__") if k in K.__dict__])
try:
    weakref.ref(F([1]))
except TypeError as e:
    print(e)
c1 = C(1)
print(type(weakref.ref(c1)()).__name__)

def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
