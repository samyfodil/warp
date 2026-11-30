import sys

def many(a, b=1, c=2, d=3, e=4, f=5, g=6, h=7, i=8, j=9, k=10, l=11):
    return (a, b, c, d, e, f, g, h, i, j, k, l)

print(many(0))
print(many(0, 20, 30))
print(many(0, l=99, k=98))
print(many(a=5, j=0))

def g(a, b=1, *, c, d=4):
    return a, b, c, d

print(g(1, c=3))
print(g(1, 2, c=3, d=5))
g.__defaults__ = (10,)
g.__kwdefaults__ = {"c": 7, "d": 8}
print(g(1))
g.__defaults__ = None
try:
    g(1)
except TypeError as e:
    print("TypeError", e)
try:
    g()
except TypeError as e:
    print("TypeError", e)
g.__kwdefaults__ = None
try:
    g(1, 2)
except TypeError as e:
    print("TypeError", e)

def h(a, b=1, c=2):
    return a

try:
    h(1, 2, 3, 4)
except TypeError as e:
    print("TypeError", e)
try:
    h(1, 2, 3, 4, x=1)
except TypeError as e:
    print("TypeError", e)
try:
    h(b=1)
except TypeError as e:
    print("TypeError", e)

def va(a, b=5, *rest, **kw):
    return a, b, rest, sorted(kw.items())

print(va(1))
print(va(1, 2, 3, 4, z=1, y=2))

def wide(*a, **k):
    return len(a), sorted(k)

print(wide(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, k1=1))
print(wide(1, k1=1, k2=2, k3=3, k4=4, k5=5, k6=6, k7=7, k8=8, k9=9, k10=10))
print(many(1, 2, 3, 4, 5, 6, 7, 8, 9, c=3) if False else "skip")
try:
    many(1, 2, 3, 4, 5, 6, 7, 8, 9, c=3)
except TypeError as e:
    print("TypeError", e)

class K:
    def m(self, a, b=2, *, c=3):
        return a, b, c
    @staticmethod
    def s(a, b=2, *, c=3):
        return a, b, c
    @classmethod
    def cm(cls, a, *, c=3):
        return cls.__name__, a, c

k = K()
print(k.m(1, c=9))
print(k.m(1, 2, 3, 4, 5, 6, 7, 8, c=9) if False else k.s(1, c=9))
print(K.cm(1, c=9), k.cm(2, c=8))
m = k.m
print(m(5, b=6))

def deflist(a, x=[]):
    x.append(a)
    return x

print(deflist(1), deflist(2))
o = object()
def rc(a=o):
    return sys.getrefcount(a)
print(rc() - sys.getrefcount(o))

class L:
    def __init__(self, n):
        self.n = n
    def __len__(self):
        return self.n

for n in (0, 3, True, 2**62):
    print(len(L(n)))
for n in (-1, 2**63, 2**100, 1.5, "x"):
    try:
        print(len(L(n)))
    except (ValueError, OverflowError, TypeError) as e:
        print(type(e).__name__, e)

class MyInt(int):
    pass
print(len(L(MyInt(7))))

class C0: pass
class C1(C0): pass
class C2(C1): pass
class C3(C2): pass
class C4(C3): pass
class C5(C4): pass
class C6(C5): pass
class C7(C6): pass
class C8(C7): pass
class C9(C8):
    def __len__(self):
        return 4
C0.tag = "root"
print(C9.tag, len(C9()), len(C9.__mro__))
print(isinstance(C9(), C0), issubclass(C9, C3))
class S0:
    __slots__ = ("a",)
class S1(S0): __slots__ = ("b",)
class S2(S1): __slots__ = ("c",)
class S3(S2): __slots__ = ()
class S4(S3): __slots__ = ()
class S5(S4): __slots__ = ()
class S6(S5): __slots__ = ()
class S7(S6): __slots__ = ()
class S8(S7): __slots__ = ("z",)
s = S8()
s.a, s.b, s.c, s.z = 1, 2, 3, 4
print(s.a, s.b, s.c, s.z)

class E9(C9, ValueError):
    pass
try:
    raise E9("e")
except ValueError as e:
    print("caught", type(e).__name__, len(type(e).__mro__))

class Meta(type):
    def describe(cls):
        return "meta:" + super().__repr__()[:7]
class W(C8, metaclass=Meta):
    def who(self):
        return "W>" + super().__class__.__name__
print(W.describe(), W().who())

class D(C9):
    def go(self):
        return super().tag
print(D().go())

def one(a=1):
    return a
def kwo(a, *, k=1, j=2):
    return a
def vk(a, **kw):
    return a
for call in (lambda: one(1, 2), lambda: kwo(1, 2, k=3), lambda: kwo(1, 2, k=3, j=4),
             lambda: kwo(1, 2, 3, k=3), lambda: vk(1, 2, z=3), lambda: h(1, 2, 3, 4, b=1),
             lambda: kwo(1, 2, z=1), lambda: one(1, 2, a=3)):
    try:
        call()
    except TypeError as e:
        print("TypeError", e)
