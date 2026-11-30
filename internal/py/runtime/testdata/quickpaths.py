import sys
import builtins

# Globals and builtins read in loops, the cache seeing every rebinding.
G = 1
def read_globals(n):
    out = []
    for i in range(n):
        out.append(G)
        out.append(len)
        if i == 2:
            globals()["G"] = 10
        if i == 4:
            globals()["len"] = "shadow"
        if i == 6:
            del globals()["len"]
    return [x if not callable(x) else "len" for x in out]
print(read_globals(9))

def missing_global(n):
    for i in range(n):
        if i == 3:
            del globals()["H"]
        H
H = 5
try:
    missing_global(5)
except NameError as e:
    print("NameError", e)

old_abs = builtins.abs
def builtin_swap(n):
    out = []
    for i in range(n):
        out.append(abs(-i))
        if i == 2:
            builtins.abs = lambda x: "swapped"
    return out
print(builtin_swap(5))
builtins.abs = old_abs

# Instance attributes and methods, the cache seeing deletion, shadowing and class changes.
class P:
    def __init__(self):
        self.a = 1
        self.b = "x"
    def m(self):
        return "m"
p = P()
def attrs(n):
    out = []
    for i in range(n):
        out.append(p.a)
        out.append(p.m())
        if i == 1:
            p.a = 2
        if i == 2:
            p.m = lambda: "own"
        if i == 3:
            del p.m
        if i == 4:
            P.m = lambda self: "new class m"
        if i == 5:
            del p.a
            try:
                p.a
            except AttributeError as e:
                out.append("AttributeError")
            p.a = 3
    return out
print(attrs(7))

class Q:
    __slots__ = ("v",)
    def __init__(self):
        self.v = 7
q = Q()
def slots(n):
    t = 0
    for i in range(n):
        t = t + q.v
    return t
print(slots(5))

# Exact counts through moves, constants and global loads.
class Box:
    pass
b = Box()
def counts(n):
    seen = []
    for i in range(n):
        x = b
        y = x
        seen.append(sys.getrefcount(b))
        del x, y
    return seen
print(counts(3), sys.getrefcount(b))

# A last reference dropped by a move runs __del__ at that instruction.
log = []
class D:
    def __init__(self, k):
        self.k = k
    def __del__(self):
        log.append(("del", self.k))
def dels(n):
    for i in range(n):
        x = D(i)
        log.append(("made", i))
        x = None
        log.append(("after", i))
dels(3)
print(log)

# Small-int arithmetic and compares running over into big ints, bools and None in branches.
def ints(n):
    v = 2**62 - 3
    out = []
    for i in range(n):
        v = v + 1
        out.append(v > 2**62 - 1)
        out.append(v)
    w = -(2**62) + 2
    for i in range(n):
        w = w - 1
    out.append(w)
    for c in (True, 0, 1, None, "s", [], [0]):
        out.append("t" if c else "f")
    out.append(None is None)
    out.append(b is Box())
    return out
print(ints(4))

# Items, truth and not on builtins, read without running code.
def items(n):
    l = [10, 20, 30]
    d = {"a": 1, "b": 2}
    out = []
    for i in range(n):
        out.append(l[i % 3])
        out.append(l[-1 - i % 3])
        out.append(d["a"])
        try:
            l[5]
        except IndexError as e:
            out.append("IndexError")
        try:
            d["zz"]
        except KeyError as e:
            out.append(("KeyError", e.args))
    return out
print(items(3))

class Collide:
    def __init__(self, h):
        self.h = h
    def __hash__(self):
        return self.h
    def __eq__(self, other):
        seen.append(("eq", other))
        return False
seen = []
def colliding():
    d = {}
    for k in range(10):
        d["k%d" % k] = k
    d[Collide(hash("x"))] = "c"
    d["x"] = "xv"
    t = 0
    for i in range(3):
        v = d["x"]
        t = t + len(v)
    return t, len(seen) > 0
print(colliding())

def big_dict():
    d = {}
    for k in range(40):
        d["key%d" % k] = k
    t = 0
    for i in range(40):
        t = t + d["key%d" % i]
    return t
print(big_dict())

def truths():
    out = []
    for v in ("", "a", [], [0], (), (0,), {}, {"k": 0}, None, 0, 1, True, False, 0.0, set(), b""):
        out.append(("t" if v else "f") + ("n" if not v else "y"))
    return out
print(truths())

# Attribute stores through the cache, which sees class changes and keeps a dropped value's death.
dlog = []
class V:
    def __init__(self, k):
        self.k = k
    def __del__(self):
        dlog.append(("del", self.k))
class S:
    def __init__(self):
        self.x = 0
        self.y = None
s = S()
def stores(n):
    out = []
    for i in range(n):
        s.x = i
        s.y = V(i)
        dlog.append(("stored", i))
        out.append(s.x)
        if i == 2:
            S.x = property(lambda self: "prop", lambda self, v: out.append(("setter", v)))
        if i == 4:
            del S.x
            S.__setattr__ = lambda self, k, v: (out.append(("setattr", k)), object.__setattr__(self, k, v))
        if i == 6:
            del S.__setattr__
        if i == 7:
            del s.x
    s.y = None
    return out
print(stores(9))
print(dlog)

class SL:
    __slots__ = ("a",)
    def __init__(self):
        self.a = 0
sl = SL()
def slot_stores(n):
    for i in range(n):
        sl.a = i
    return sl.a
print(slot_stores(5))
