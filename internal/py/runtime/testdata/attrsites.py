# The interpreter's per-site attribute and global caches against every change that must make a site
# miss: each function below runs its site many times, then the change, then the site again.
import builtins
import sys


def rep(f, n=40):
    out = None
    for _ in range(n):
        out = f()
    return out


class A:
    k = 1

    def __init__(self):
        self.x = 10

    def m(self):
        return "A.m"


a = A()
print(rep(lambda: a.x), rep(lambda: a.m()), rep(lambda: a.k), rep(lambda: A.k))

# A class attribute write, a method replaced, a data descriptor added over an instance attribute.
A.k = 2
print(rep(lambda: a.k), rep(lambda: A.k))
A.m = lambda self: "new m"
print(rep(lambda: a.m()))
A.x = property(lambda self: "prop x")
print(rep(lambda: a.x))
del A.x
print(rep(lambda: a.x))

# An instance attribute shadowing a method, then deleted.
a.m = lambda: "inst m"
print(rep(lambda: a.m()))
del a.m
print(rep(lambda: a.m()))

# Instances laying their attributes out differently share a site.
class B:
    def __init__(self, first):
        if first:
            self.y = 1
            self.x = 2
        else:
            self.x = 3
            self.y = 4


bs = [B(i % 2 == 0) for i in range(10)]
def sumx():
    return sum(b.x for b in bs)
print(rep(sumx))
del bs[0].x
try:
    sumx()
except AttributeError as e:
    print("AttributeError", e)


# __getattribute__ and __getattr__ added to the class after the site is warm.
class C:
    def __init__(self):
        self.v = 5


c = C()
print(rep(lambda: c.v))
C.__getattribute__ = lambda self, name: "ga " + name
print(rep(lambda: c.v))
del C.__getattribute__
print(rep(lambda: c.v))
C.__getattr__ = lambda self, name: "missing " + name
print(rep(lambda: c.w))
c.w = 1
print(rep(lambda: c.w))


# A property raising AttributeError falls back to __getattr__, through a method load too.
class D:
    @property
    def p(self):
        raise AttributeError("no p")

    def __getattr__(self, name):
        return lambda: "getattr " + name


d = D()
print(rep(lambda: d.p()))
print(rep(lambda: d.p)())
dobjs = [type("D%d" % i, (D,), {})() for i in range(30)]
print(rep(lambda: [o.p() for o in dobjs])[-1], rep(lambda: [o.p for o in dobjs])[-1]())


# __slots__, classmethod, staticmethod, a property with a setter.
class S:
    __slots__ = ("a", "b")

    def __init__(self):
        self.a = 1
        self.b = 2

    @classmethod
    def cm(cls):
        return cls.__name__

    @staticmethod
    def sm():
        return "sm"

    @property
    def ab(self):
        return self.a + self.b


s = S()
def setb():
    s.b = s.b + 1
    return s.b
print(rep(lambda: s.a), rep(setb), rep(lambda: s.cm()), rep(lambda: s.sm()), rep(lambda: s.ab), rep(lambda: S.cm()))
try:
    s.c = 1
except AttributeError as e:
    print("AttributeError", e)
slot_b = S.b
S.b = property(lambda self: 100, lambda self, v: print("pb set", v))
print(setb())
S.b = slot_b
print(rep(setb))


class T(S):
    pass


t = T()
print(rep(lambda: t.cm()), rep(lambda: t.ab))


# A data descriptor class gaining __set__ after a store site is warm.
class Desc:
    def __get__(self, obj, owner):
        return "desc get"


class E:
    d = Desc()


e = E()
def store_d():
    e.d = 7
    return e.d
print(rep(store_d))
Desc.__set__ = lambda self, obj, v: print("desc set", v)
print(store_d())
del Desc.__set__
del e.d
print(rep(lambda: e.d))


# __setattr__ added after a store site is warm.
class F:
    def __init__(self):
        self.z = 0


f = F()
def store_z():
    f.z += 1
    return f.z
print(rep(store_z))
F.__setattr__ = lambda self, name, v: object.__setattr__(self, name, v * 100)
print(store_z())
del F.__setattr__
print(store_z())


# __class__ assignment and __dict__ assignment.
class G1:
    def who(self):
        return "G1"


class G2:
    def who(self):
        return "G2"


g = G1()
g.q = "q1"
print(rep(lambda: g.who()), rep(lambda: g.q))
g.__class__ = G2
print(rep(lambda: g.who()), rep(lambda: g.q))
g.__dict__ = {"q": "q2"}
print(rep(lambda: g.q))
g.__dict__["q"] = "q3"
print(rep(lambda: g.q))


# A metaclass property and a class attribute read through the class.
class Meta(type):
    @property
    def mp(cls):
        return "meta prop " + cls.__name__


class H(metaclass=Meta):
    attr = "H.attr"


print(rep(lambda: H.attr), rep(lambda: H.mp))
H.attr = "H.attr2"
print(rep(lambda: H.attr))


class H2(H):
    pass


print(rep(lambda: H2.attr))
H.attr = "H.attr3"
print(rep(lambda: H2.attr))
H2.attr = "H2 own"
print(rep(lambda: H2.attr), rep(lambda: H.attr))


# Globals and builtins: a global shadowing a builtin, deleted again; builtins replaced.
def use_len():
    return len("abc")


print(rep(use_len))
len = lambda x: "shadow len"
print(rep(use_len))
del len
print(rep(use_len))
orig_len = builtins.len
builtins.len = lambda x: "builtins len"
print(rep(use_len))
builtins.len = orig_len
print(rep(use_len))
orig_abs = builtins.abs
print(rep(lambda: abs(-3)))
del builtins.abs
try:
    abs(-1)
except NameError as e:
    print("NameError", e)
import math
builtins.abs = math.fabs
print(rep(lambda: abs(-2)))
builtins.abs = orig_abs
print(rep(lambda: abs(-4)))

counter = 0
def bump():
    global counter
    counter += 1
    return counter
print(rep(bump))
del counter
try:
    bump()
except NameError as e:
    print("NameError", e)


# exec with a globals dict of its own, and with a builtins of its own.
code = compile("def get():\n    return K + len('xy')\n", "<exec>", "exec")
g1 = {"K": 1}
exec(code, g1)
print(rep(g1["get"]))
g1["K"] = 5
print(rep(g1["get"]))
g1["len"] = lambda s: 100
print(rep(g1["get"]))
del g1["len"]
for i in range(20):
    g1["filler%d" % i] = i
print(rep(g1["get"]))
g2 = {"K": 2, "__builtins__": {"len": lambda s: -1}}
exec(code, g2)
print(rep(g2["get"]), rep(g1["get"]))


# Stores to a globals dict's existing entry, which moves when the name goes and comes back.
g3 = {}
exec("def setk(v):\n    global K\n    K = v\n    return K\n", g3)
print(rep(lambda: g3["setk"](5)), g3["K"])
for i in range(30):
    g3["pad%d" % i] = i
del g3["K"]
print(rep(lambda: g3["setk"](6)), g3["K"], list(g3)[-1])
g3.clear()
print(g3["setk"](7) if "setk" in g3 else sorted(g3))


# A module's attribute and its __getattr__.
import types
mod = types.ModuleType("mod")
mod.val = 1
print(rep(lambda: mod.val))
mod.val = 2
print(rep(lambda: mod.val))
del mod.val
mod.__getattr__ = lambda name: "mod getattr " + name
print(rep(lambda: mod.val))
mod.val = 3
print(rep(lambda: mod.val))


class ModSub(types.ModuleType):
    @property
    def val(self):
        return "property val"


mod.__class__ = ModSub
print(rep(lambda: mod.val))
mod.__class__ = types.ModuleType
print(rep(lambda: mod.val))
mod.__dict__.clear()
mod.__dict__["val"] = "fresh"
print(rep(lambda: mod.val))
import math
print(rep(lambda: math.floor(2.5)), rep(lambda: math.pi))


# Class attributes read through instances of many classes at one site (megamorphic).
classes = [type("K%d" % i, (), {"n": i}) for i in range(40)]
objs = [k() for k in classes]
print(sum(o.n for o in objs * 3))
objs[5].n = 1000
print(sum(o.n for o in objs))


# Megamorphic sites read by the classes' plans: a data descriptor, a method, an instance attribute, then
# each changed in a way the plan of the class must see.
class MBase:
    def __init__(self):
        self.v = "own"

    @property
    def p(self):
        return "prop " + type(self).__name__

    def m(self):
        return "m " + type(self).__name__


mclasses = [type("M%d" % i, (MBase,), {}) for i in range(30)]
mobjs = [c() for c in mclasses]


def readall():
    return [(o.v, o.p, o.m()) for o in mobjs]


for _ in range(3):
    r1 = readall()
print(r1[0], r1[-1], len(set(r1)))
MBase.p = property(lambda self: "new prop")
mclasses[3].m = lambda self: "own m"
mobjs[4].m = lambda: "instance m"
mclasses[5].__getattr__ = lambda self, name: "ga " + name
del mobjs[5].v
mclasses[6].v = property(lambda self: "class v prop")
r2 = readall()
print(r2[0], r2[3], r2[4], r2[5], r2[6])
del mobjs[7].v
try:
    readall()
except AttributeError as e:
    print("AttributeError", e)


# A weakref and __del__: a cached read keeps no reference.
import gc
import weakref


class W:
    def __del__(self):
        print("W dies")


w = W()
w.val = W()
r = weakref.ref(w.val)
print(rep(lambda: w.val is r()))
before = sys.getrefcount(w.val)
rep(lambda: w.val)
print(sys.getrefcount(w.val) == before)
w.val = None
print(r() is None)
del w
gc.collect()
print("done")
