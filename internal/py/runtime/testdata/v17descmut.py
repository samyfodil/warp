# Attribute hits cached per site, against descriptors that change after the cache filled: a
# non-data descriptor turned into a data one, instance attributes shadowing class descriptors,
# class __dict__ edits, __class__ assignment, cached_property, slots, inherited descriptors.
import functools


class Plain:
    def meth(self):
        return "meth"


class D:
    def __get__(self, obj, cls):
        return "D.get"


class Base:
    attr = D()

    def __init__(self):
        self.n = 1


class Sub(Base):
    pass


def read_attr(o):
    return o.attr


def read_meth(o):
    return o.meth()


def warm(f, o, n=300):
    v = None
    for _ in range(n):
        v = f(o)
    return v


# 1. instance attribute shadows a non-data descriptor, then the descriptor gains __set__
b = Base()
print(warm(read_attr, b))
b.attr = "inst"
print(warm(read_attr, b))
D.__set__ = lambda self, obj, val: print("set called", val)
print(read_attr(b))
b.attr = "again"
print(read_attr(b))
del D.__set__
print(read_attr(b))
del b.attr
print(read_attr(b))

# 2. the descriptor on the class is swapped for another kind
s = Sub()
s.attr = "shadow"
print(warm(read_attr, s))
Base.attr = property(lambda self: "prop")
print(read_attr(s))
Base.attr = 42
print(read_attr(s))
del Base.attr
print(read_attr(s))
Sub.attr = D()
print(read_attr(s))
D.__delete__ = lambda self, obj: print("delete called")
print(read_attr(s))
del s.attr
print(read_attr(s))

# 3. method shadowed by an instance attribute after the site cached the method
p = Plain()
print(warm(read_meth, p))
p.meth = lambda: "instance meth"
print(read_meth(p))
del p.meth
print(read_meth(p))
Plain.meth = lambda self: "replaced"
print(read_meth(p))
Plain.meth = property(lambda self: lambda: "prop meth")
print(read_meth(p))
del Plain.meth
try:
    read_meth(p)
except AttributeError as e:
    print("AttributeError", e)


# 4. __class__ assignment between classes with different layouts and descriptors
class A:
    x = "A.x"
    def __init__(self):
        self.v = 1


class B:
    x = property(lambda self: "B.x prop")
    def __init__(self):
        self.v = 2


def readx(o):
    return o.x


o = A()
print(warm(readx, o))
o.__class__ = B
print(readx(o))
o.__class__ = A
print(readx(o))
o.x = "inst x"
print(readx(o))
o.__class__ = B
print(readx(o))
o.__class__ = A
print(readx(o))


# 5. cached_property: the first read stores in the instance dict, later reads shadow the descriptor
class C:
    calls = 0

    @functools.cached_property
    def cp(self):
        C.calls += 1
        return C.calls * 10


def readcp(o):
    return o.cp


objs = [C() for _ in range(5)]
for _ in range(100):
    for ob in objs:
        readcp(ob)
print(C.calls, [readcp(ob) for ob in objs])
del objs[0].__dict__["cp"]
print(readcp(objs[0]), C.calls)
C.cp.__set__ = lambda *a: None
try:
    print(readcp(objs[1]))
except Exception as e:
    print(type(e).__name__)
C2 = C
print(C.calls)


# 6. slots and descriptors, member descriptor replaced on the class
class S:
    __slots__ = ("a", "b")

    def __init__(self):
        self.a = 1
        self.b = 2


def reada(o):
    return o.a


so = S()
print(warm(reada, so))
S.a = "class a"
print(reada(so))
del S.a
try:
    print(reada(so))
except AttributeError as e:
    print("AttributeError", e)


# 7. __getattr__ appears after a miss site cached, __getattribute__ swapped
class G:
    def __init__(self):
        self.x = 5


def readg(o, name="x"):
    return o.x


g = G()
print(warm(readg, g))
del g.x
try:
    readg(g)
except AttributeError:
    print("miss")
G.__getattr__ = lambda self, name: "ga " + name
print(readg(g))
G.__getattribute__ = lambda self, name: "gb " + name
print(readg(g))
del G.__getattribute__
print(readg(g))
del G.__getattr__
try:
    readg(g)
except AttributeError:
    print("miss again")

# 8. a metaclass attribute and a class attribute under the same name
class M(type):
    z = "meta z"


class K(metaclass=M):
    pass


def readz(c):
    return c.z


print(warm(readz, K))
K.z = "class z"
print(readz(K))
del K.z
print(readz(K))
M.z = property(lambda cls: "meta prop")
print(readz(K))
