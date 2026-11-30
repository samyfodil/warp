# Attribute sites against instances whose layout changes under them: attributes added in different
# orders, deleted and re-added, many attributes, __dict__ replaced or mutated directly, __bases__
# and MRO changes, slots with __dict__, properties with setters, super() calls, __set_name__.


class P:
    pass


def rx(o):
    return o.x


def wx(o, v):
    o.x = v


def warm(f, o, n=300):
    v = None
    for _ in range(n):
        v = f(o)
    return v


a = P()
a.x = 1
a.y = 2
b = P()
b.y = 3
b.x = 4
print(warm(rx, a), warm(rx, b))
for ob in (a, b, a, b):
    wx(ob, rx(ob) + 10)
print(a.__dict__, b.__dict__)
del a.x
try:
    rx(a)
except AttributeError as e:
    print("AttributeError", e)
a.x = "back"
print(rx(a), list(a.__dict__))
a.__dict__ = {"x": "swapped"}
print(rx(a))
a.__dict__["x"] = "direct"
print(rx(a))
a.__dict__.clear()
try:
    rx(a)
except AttributeError as e:
    print("AttributeError", e)
vars(a).update(x="vars")
print(rx(a))
a.__dict__ = {}
a.x = "fresh"
print(rx(a))

# many attributes, past any inline limit, then deleting them
m = P()
for i in range(70):
    setattr(m, "a%d" % i, i)
m.x = "big"
print(warm(rx, m), len(m.__dict__))
for i in range(0, 70, 2):
    delattr(m, "a%d" % i)
print(rx(m), len(m.__dict__), sum(v for k, v in m.__dict__.items() if k != "x"))
m.__dict__["x"] = "bigdict"
print(rx(m))

# a thousand instances laid out two ways, read through one site
objs = []
for i in range(1000):
    o = P()
    if i % 3:
        o.x = i
        o.z = 0
    else:
        o.z = 0
        o.x = -i
    objs.append(o)
print(sum(rx(o) for o in objs), sum(rx(o) for o in objs[::-1]))
for o in objs[::2]:
    wx(o, 1)
print(sum(rx(o) for o in objs))

# property with setter and deleter, replaced after caching
class Pr:
    def __init__(self):
        self._v = 0

    @property
    def x(self):
        return self._v

    @x.setter
    def x(self, v):
        self._v = v * 2

    @x.deleter
    def x(self):
        self._v = "deleted"


p = Pr()
for i in range(300):
    wx(p, i)
print(rx(p))
Pr.x = property(lambda self: "ro")
try:
    wx(p, 1)
except AttributeError as e:
    print("AttributeError", e)
print(rx(p))
del Pr.x
wx(p, 5)
print(rx(p), p.__dict__)


# slots with __dict__, and a slot that is unset
class Sl:
    __slots__ = ("x", "__dict__")


s = Sl()
for i in range(300):
    wx(s, i)
print(rx(s), s.__dict__)
del s.x
try:
    rx(s)
except AttributeError as e:
    print("AttributeError", e)
s.__dict__["x"] = "in dict"
try:
    print(rx(s))
except AttributeError as e:
    print("AttributeError", e)
s.x = "slot again"
print(rx(s))


# super() and method resolution through hot sites
class Base:
    def who(self):
        return "Base"


class Mid(Base):
    def who(self):
        return "Mid>" + super().who()


class Leaf(Mid):
    def who(self):
        return "Leaf>" + super().who()


def who(o):
    return o.who()


l = Leaf()
print(warm(who, l))
Mid.who = lambda self: "Mid2"
print(who(l))
Mid.who = lambda self: "Mid3>" + super(Mid, self).who()
print(who(l))
del Mid.who
print(who(l))
Leaf.__bases__ = (Base,)
print(who(l))


# __set_name__, __init_subclass__, class decorators changing attributes
class Desc:
    def __set_name__(self, owner, name):
        self.name = name

    def __get__(self, obj, cls=None):
        return "desc " + self.name


class Holder:
    x = Desc()


h = Holder()
print(warm(rx, h))
dy = Desc()
dy.__set_name__(Holder, "y")
Holder.y = dy
print(h.y)
Holder.x = dy
print(rx(h))

# instance of a class that defines __eq__/__hash__ read attributes of itself while hashing
class H:
    def __init__(self, v):
        self.x = v

    def __hash__(self):
        return hash(self.x)

    def __eq__(self, other):
        return self.x == other.x


hs = {H(i): i for i in range(300)}
print(sum(hs[H(i)] for i in range(300)))
for k in hs:
    k.x = k.x + 1000
print(len(hs), [hs.get(H(i)) for i in (0, 1000, 1299)])

# __class__ on instances with different layouts read through one site
class L1:
    def __init__(self):
        self.a = 1
        self.x = "L1"


class L2:
    def __init__(self):
        self.x = "L2"
        self.a = 2
        self.b = 3


o = L1()
print(warm(rx, o))
o.__class__ = L2
print(rx(o), o.__dict__)
o.b = 9
print(rx(o), sorted(o.__dict__))
