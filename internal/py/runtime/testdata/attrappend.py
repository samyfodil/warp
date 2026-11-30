# Stores that append an instance's attributes in the order earlier instances got them (the store's
# shape transition), in loops: counted and uncounted values, instances grown past their direct block
# and past the count that builds a property index, a class whose attributes change, deletions, and
# reference counts.
import gc
import sys


class P:
    pass


def fill(objs, v):
    for o in objs:
        o.a = 1
        o.b = v
        o.c = "s"


objs = [P() for _ in range(200)]
v = [1, 2]
before = sys.getrefcount(v)
fill(objs, v)
print(sys.getrefcount(v) - before, objs[7].a, objs[7].b, objs[7].c, list(vars(objs[9])))
del objs[3:200]
gc.collect()
print(sys.getrefcount(v) - before)


def wide(o, n):
    for i in range(n):
        setattr(o, "w%d" % i, i)


def grow(objs):
    for o in objs:
        o.x0 = 0
        o.x1 = 1
        o.x2 = 2
        o.x3 = 3
        o.x4 = 4
        o.x5 = 5
        o.x6 = 6
        o.x7 = 7
        o.x8 = 8
        o.x9 = 9
        o.x10 = 10


gs = [P() for _ in range(50)]
grow(gs)
print([getattr(gs[20], "x%d" % i) for i in range(11)], len(vars(gs[0])))
big = [P() for _ in range(5)]
for o in big:
    wide(o, 30)
grow(big)
print(len(vars(big[2])), big[2].x10, big[2].w29)


def appendloop(objs, k):
    for o in objs:
        o.k = k
        o.m = k + 1


class Q:
    pass


qs = [Q() for _ in range(100)]
appendloop(qs[:50], 5)
Q.m = property(lambda self: "prop")
try:
    appendloop(qs[50:], 6)
except AttributeError as e:
    print("AttributeError", e)
print(qs[10].k, qs[10].m, qs[50].k, qs[50].m, hasattr(qs[60], "k"))
del Q.m
appendloop(qs[50:], 7)
print(qs[60].k, qs[60].m)


class R:
    def __setattr__(self, name, value):
        object.__setattr__(self, name, value * 2)


rs = [R() for _ in range(30)]
appendloop(rs, 1)
print(rs[5].k, rs[5].m)


class S:
    pass


ss = [S() for _ in range(40)]
for i, o in enumerate(ss):
    if i % 2:
        o.m = 0
appendloop(ss, 3)
print([(o.k, o.m) for o in ss[:4]], list(vars(ss[1])), list(vars(ss[2])))
del ss[0].k
appendloop(ss[:5], 9)
print(list(vars(ss[0])), ss[0].k)


class D:
    def __init__(self, n):
        self.n = n

    def __del__(self):
        print("del", self.n)


def keep(objs, d):
    for o in objs:
        o.d = d


ts = [P() for _ in range(3)]
for i in range(3):
    keep(ts[i:i + 1], D(i))
keep(ts[:1], D(3))
print("before clear")
ts = None
gc.collect()
print("done")
