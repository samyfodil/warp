# Class calls against every change that must make the cached construction plan stale: the class or a
# base gaining __init__, __new__ or __del__, __abstractmethods__, the metaclass gaining __call__.
import gc


def rep(f, n=30):
    out = None
    for _ in range(n):
        out = f()
    return out


class A:
    pass


class B(A):
    pass


print(type(rep(lambda: B())).__name__)
try:
    B(1)
except TypeError as e:
    print("TypeError", e)

A.__init__ = lambda self, x=0: setattr(self, "x", x)
print(rep(lambda: B(5)).x)
B.__init__ = lambda self: setattr(self, "x", "B")
print(rep(lambda: B()).x)
del B.__init__
print(rep(lambda: B(7)).x)
B.__init__ = lambda self: 5
try:
    B()
except TypeError as e:
    print("TypeError", e)
del B.__init__


def new(cls, *args):
    o = object.__new__(cls)
    o.made = "by new"
    return o


A.__new__ = new
print(rep(lambda: B(1)).made, rep(lambda: B(2)).x)
del A.__new__
print(hasattr(rep(lambda: B()), "made"))

A.__new__ = staticmethod(lambda cls, *args: 42)
print(rep(lambda: B()))
del A.__new__

A.__del__ = lambda self: print("del", type(self).__name__)
b = B()
del b
gc.collect()
del A.__del__
b = B()
del b
gc.collect()
print("no del")

B.__abstractmethods__ = frozenset({"f"})
try:
    B()
except TypeError as e:
    print("TypeError", e)
B.__abstractmethods__ = frozenset()
print(type(rep(lambda: B())).__name__)


class Meta(type):
    pass


class M(metaclass=Meta):
    def __init__(self):
        self.v = "M"


print(rep(lambda: M()).v)
Meta.__call__ = lambda cls, *a: "meta call"
print(rep(lambda: M()))
del Meta.__call__
print(rep(lambda: M()).v)


class Meta2(type):
    def __call__(cls, *a):
        return "meta2 call"


M.__class__ = Meta2
print(rep(lambda: M()))


class K:
    def __init__(self, a, b=2, *, c=3):
        self.t = (a, b, c)


print(rep(lambda: K(1)).t, rep(lambda: K(1, c=9)).t, rep(lambda: K(a=4, b=5)).t)
try:
    K()
except TypeError as e:
    print("TypeError", e)
