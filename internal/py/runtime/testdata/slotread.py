# Reads of __slots__ members in loops: set and unset members, a member deleted and set again, a
# subclass adding slots, a slotted class with a __dict__, a member read through a subclass's
# instance, a member shadowed by a property, and counted values with reference counts.
import gc
import sys


class V:
    __slots__ = ("var", "lookups", "translate")

    def __init__(self, var):
        self.var = var
        self.lookups = (var,)
        self.translate = False


def read(objs, n):
    t = 0
    for i in range(n):
        for o in objs:
            if not o.translate:
                t += len(o.lookups)
    return t


vs = [V(str(i)) for i in range(10)]
print(read(vs, 50))
before = sys.getrefcount(vs[3].lookups)
print(read(vs, 10), sys.getrefcount(vs[3].lookups) - before)
del vs[4].lookups
try:
    read(vs, 2)
except AttributeError as e:
    print("AttributeError", e)
vs[4].lookups = ("a", "b")
print(read(vs, 3))


class W(V):
    __slots__ = ("extra",)


ws = [W("w") for _ in range(5)]
print(read(ws, 10), read(vs + ws, 2))
for w in ws:
    w.extra = 1


class D(V):
    pass


ds = [D("d") for _ in range(3)]
for d in ds:
    d.other = 5
print(read(ds, 10), ds[0].other)


def getvar(objs):
    out = []
    for o in objs:
        out.append(o.var)
    return out


class U:
    __slots__ = ("var",)


us = [U() for _ in range(4)]
us[1].var = [1]
try:
    getvar(us)
except AttributeError as e:
    print("AttributeError", e)
us[0].var = us[2].var = us[3].var = "x"
print(getvar(us))
lst = us[1].var
b = sys.getrefcount(lst)
for _ in range(20):
    getvar(us)
print(sys.getrefcount(lst) - b)
del us
gc.collect()
print(sys.getrefcount(lst) - b)
V.translate = property(lambda self: True)
print(read(vs, 3))
