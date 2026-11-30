# Instance attributes that shadow a non-data descriptor of their class (cached_property's case), read
# in loops while the descriptor's class, the descriptor's own class and the class attribute change.
import functools
import gc


class NonData:
    def __get__(self, obj, owner=None):
        return "class-get"


class Data:
    def __get__(self, obj, owner=None):
        return "data-get"

    def __set__(self, obj, v):
        obj.__dict__["x"] = v


class A:
    x = NonData()

    def __init__(self):
        self.x = "own"


def get(o, n):
    t = None
    for i in range(n):
        t = o.x
    return t


a = A()
print(get(a, 200))
NonData.__set__ = lambda self, obj, v: None
print(get(a, 200))
del NonData.__set__
print(get(a, 200))
A.__dict__["x"].__class__ = Data
print(get(a, 200))
A.__dict__["x"].__class__ = NonData
print(get(a, 200))
A.x = Data()
print(get(a, 200))
A.x = NonData()
print(get(a, 200))
del A.x
print(get(a, 200))
A.x = NonData()
del a.x
print(get(a, 200))
a.x = [1, 2]
print(get(a, 200))


class B:
    def __init__(self, k):
        self.k = k

    @functools.cached_property
    def v(self):
        print("compute", self.k)
        return self.k * 2


def getv(o, n):
    t = 0
    for i in range(n):
        t += o.v
    return t


bs = [B(i) for i in range(3)]
print([getv(b, 100) for b in bs])
del bs[1].v
print(getv(bs[1], 10))
bs[0].__dict__["v"] = 100
print(getv(bs[0], 10))
B.v.__class__ = type("DataCP", (functools.cached_property,), {"__set__": lambda self, obj, v: None})
print(getv(bs[2], 10))

nd = NonData()


class E:
    y = nd


class F:
    y = nd


def gety(o, n):
    t = None
    for i in range(n):
        t = o.y
    return t


e, f = E(), F()
e.y, f.y = 1, 2
print(gety(e, 100), gety(f, 100))
for o in (e, f, e, f):
    print(gety(o, 50), end=" ")
print()
NonData.__set__ = lambda self, obj, v: None
print(gety(e, 100), gety(f, 100))
del NonData.__set__
print(gety(e, 100), gety(f, 100))
del E.y, nd
gc.collect()
print(gety(e, 100), gety(f, 100))


class Many:
    x = NonData()

    def __init__(self):
        for i in range(20):
            setattr(self, "a%d" % i, i)
        self.x = "many-own"


m = Many()
print(get(m, 200))
type(Many.__dict__["x"]).__set__ = lambda self, obj, v: None
print(get(m, 200))
del NonData.__set__
print(get(m, 200))
