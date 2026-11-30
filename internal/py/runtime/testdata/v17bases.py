# Attribute sites against __bases__ assignment (MRO changes under a cached site).
def rx(o):
    return o.x


def warm(f, o, n=300):
    v = None
    for _ in range(n):
        v = f(o)
    return v


class A:
    x = "A"


class B:
    x = "B"


class C(A):
    pass


c = C()
print(warm(rx, c))
C.__bases__ = (B,)
print(rx(c))
A.x = "A2"
print(rx(c))
B.x = "B2"
print(rx(c))


class D(A, B):
    pass


d = D()
print(warm(rx, d))
D.__bases__ = (B, A)
print(rx(d), [k.__name__ for k in D.__mro__])
del B.x
print(rx(d))
del A.x
try:
    rx(d)
except AttributeError as e:
    print("AttributeError", e)




# bad assignments leave the class as it was
class P1:
    pass


class P2(P1):
    pass


class Q1:
    __slots__ = ("a",)


class Q2(P1):
    pass


def attempt(cls, value):
    try:
        cls.__bases__ = value
    except TypeError as e:
        print("TypeError", e)
    print([k.__name__ for k in cls.__mro__])


attempt(P2, P1)
attempt(P2, ())
attempt(P2, (1,))
attempt(P1, (P2,))
attempt(P2, (P2,))
attempt(Q2, (Q1,))
attempt(P2, (P1, P1))
attempt(P2, (object, P1))

# a subclass below follows, and diamond subclasses get a consistent order
class Root:
    v = "root"


class Alt:
    v = "alt"


class Left(Root):
    pass


class Right(Root):
    pass


class Bottom(Left, Right):
    pass


b = Bottom()
print(warm(rx_v := (lambda o: o.v), b), [k.__name__ for k in Bottom.__mro__])
Left.__bases__ = (Alt,)
print(rx_v(b), [k.__name__ for k in Bottom.__mro__])
Right.__bases__ = (Alt,)
print(rx_v(b), [k.__name__ for k in Bottom.__mro__], Root.__subclasses__(), [k.__name__ for k in Alt.__subclasses__()])


# the tuple assigned is a temporary: the class keeps what it needs across collections
import gc
class GA: x = "A"
class GB: x = "B"
class GC(GA): pass
def mk(): return (GB,)
GC.__bases__ = mk()
junk = [(i, str(i), [i]) for i in range(2000)]
gc.collect()
del junk
junk = [(i, str(i), [i]) for i in range(2000)]
print(GC.__bases__, GC.__mro__, GC().x, GC.__base__)
class GD(GC): pass
GC.__bases__ = (GA, GB)
gc.collect()
junk2 = [(i, [i]) for i in range(5000)]
print(GD.__mro__, GD.__bases__, GC.__bases__, GD().x)


# constructors, special methods and attribute hooks come from the new bases at once
class X1:
    def __init__(self):
        self.v = 1

    def __len__(self):
        return 10


class X2:
    def __init__(self):
        self.v = 2

    def __len__(self):
        return 20

    def __getattr__(self, name):
        return "X2 getattr " + name

    def __repr__(self):
        return "X2 repr"


class Y(X1):
    pass


def make():
    return Y()


for _ in range(300):
    y = make()
    len(y)
print(y.v, len(y), hasattr(y, "zz"))
Y.__bases__ = (X2,)
y2 = make()
print(y2.v, len(y2), y2.zz, repr(y2), len(y), y.zz)
Y.__bases__ = (X1,)
print(make().v, len(make()), hasattr(make(), "zz"))
