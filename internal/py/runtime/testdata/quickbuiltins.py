# len and isinstance calls the interpreter answers without a frame (quickCall), next to the ones it
# cannot: other receivers, a __len__ or an __instancecheck__ of a class's own, proxies, a __class__
# property, temporaries whose count reaches zero, a target slot whose old value dies, and counts.
import sys
import weakref
from abc import ABC
from collections import OrderedDict


class Sized:
    def __len__(self):
        return 7


class Meta(type):
    def __instancecheck__(cls, inst):
        return inst == 42


class M(metaclass=Meta):
    pass


class Base:
    pass


class Sub(Base):
    pass


class Liar:
    @property
    def __class__(self):
        return int


class A(ABC):
    pass


A.register(list)


class D:
    def __init__(self, k):
        self.k = k

    def __del__(self):
        print("del", self.k)


def lens(xs, n):
    t = 0
    for i in range(n):
        for x in xs:
            t = t + len(x)
    return t


def insts(pairs, n):
    out = []
    for i in range(n):
        for x, c in pairs:
            out.append(isinstance(x, c))
    return out[: len(pairs)]


l, tu, d, s, fs = [1, 2, 3], (1, 2), {"a": 1, "b": 2}, {1, 2, 3, 4}, frozenset("abcde")
print(lens([l, tu, d, s, fs, "héllo", b"xy", Sized(), range(9), OrderedDict(a=1), d.keys()], 20))
pairs = [
    (1, int), (True, int), (1, bool), (1.5, float), (1.5, int), ("s", str), (b"b", bytes), (None, type(None)),
    (l, list), (l, tuple), (tu, tuple), (d, dict), (s, set), (fs, frozenset), (fs, set), (s, object),
    (Sub(), Sub), (Sub(), Base), (Base(), Sub), (42, M), (41, M), (M(), M), (l, A), (Liar(), int), (Liar(), Liar),
    (weakref.proxy(Sub()) if False else Sub(), object), (1, (str, int)), (OrderedDict(), dict), (int, type), (Sub, type),
]
print(insts(pairs, 20))
p = Sized()
pr = weakref.proxy(p)
print(isinstance(pr, Sized), len(pr))
before = sys.getrefcount(l)
print(lens([l, l, l], 50), sys.getrefcount(l) - before)
print([len([i, i]) for i in range(5)], [isinstance([i], list) for i in range(3)])


def target(n):
    r = D(0)
    for i in range(n):
        r = D(i)
        r = len(l)
    return r


print(target(3))
try:
    len(5)
except TypeError as e:
    print(e)
try:
    isinstance(1, 2)
except TypeError as e:
    print(e)
print(len(l, *()), isinstance(*(l, list)))


class Sub2(Sub, dict):
    pass


def subs(pairs, n):
    out = []
    for i in range(n):
        for x, c in pairs:
            out.append(issubclass(x, c))
    return out[: len(pairs)]


print(subs([(Sub, Base), (Base, Sub), (Sub, Sub), (bool, int), (int, bool), (Sub2, dict), (Sub2, Base), (dict, Sub),
            (list, A), (M, M), (Sub, object), (type, object), (Meta, type), (Sub, (int, Base))], 10))
print(insts([(Sub2(), dict), (Sub2(), Base), (Sub2(), Sub), (Sub(), Sub2), (True, object), (Sub2, Sub)], 10))
print([callable(x) for x in (len, Sub, Sub(), Sized, print, 1, "s", lambda: 1, M, Meta.__instancecheck__, pr, [].append)])
for bad in ((1, int), (Sub, 1)):
    try:
        issubclass(*bad)
    except TypeError as e:
        print(e)
