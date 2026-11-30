# Attribute stores at hot sites: appending a new attribute, overwriting, in different orders and
# classes, with the class gaining a data descriptor, a property setter, __setattr__ or __slots__ later,
# many attributes, dict-mode instances, replaced __dict__, deletions, values with finalizers that die when
# overwritten, and stores of every kind of value.
import gc
import threading

log = []


class Tok:
    def __init__(self, n):
        self.n = n

    def __del__(self):
        log.append("del%s" % self.n)


class P:
    pass


def init(o, i):
    o.a = i
    o.b = i + 1
    o.c = i + 2
    return o


def setx(o, v):
    o.x = v


for i in range(300):
    init(P(), i)
p = init(P(), 7)
print(p.__dict__, list(p.__dict__))
for i in range(300):
    setx(P(), i)
q = P()
setx(q, 1)
setx(q, 2)
print(q.__dict__)

# appending in different orders at one site, then reading in the other order
def two(o, first, second):
    setattr(o, first, 1)
    o.late = 2
    return o


def app(o):
    o.n1 = 1
    o.n2 = 2
    return o


objs = []
for i in range(400):
    o = P()
    if i % 2:
        o.pre = i
    app(o)
    objs.append(o)
print([list(o.__dict__) for o in objs[:4]], sum(o.n1 + o.n2 for o in objs))

# the class gains a data descriptor / property / __setattr__ / __slots__-like behavior after warm-up
class Q:
    pass


def store(o, v):
    o.attr = v


qs = [Q() for _ in range(5)]
for _ in range(100):
    for o in qs:
        store(o, 1)
Q.attr = property(lambda self: "getter", lambda self, v: log.append("setter %s" % v))
store(qs[0], 2)
print(qs[0].attr, qs[1].__dict__, log[-1:])
del Q.attr
store(qs[0], 3)
print(qs[0].attr, qs[0].__dict__)


class D:
    def __set__(self, obj, v):
        log.append("D.set")
        obj.__dict__["via_D"] = v

    def __get__(self, obj, cls=None):
        return "D.get"


Q.attr = D()
store(qs[1], 4)
print(qs[1].attr, qs[1].__dict__, log[-1:])
Q.attr = "plain class attr"
store(qs[2], 5)
print(qs[2].attr, qs[2].__dict__)
del Q.attr


def setattr_hook(self, name, v):
    log.append("hook %s" % name)
    object.__setattr__(self, name, v * 10)


Q.__setattr__ = setattr_hook
store(qs[3], 6)
print(qs[3].attr, log[-1:])
del Q.__setattr__
store(qs[3], 7)
print(qs[3].attr)

# an instance of a class with __setattr__ in a base and one without share the site
class Hooked:
    def __setattr__(self, name, v):
        object.__setattr__(self, name, ("hooked", v))


class Plain:
    pass


for o in [Hooked(), Plain()] * 100:
    store(o, 1)
print(store(Hooked(), 2), Hooked().__dict__, [type(x).__name__ for x in (Hooked(), Plain())])
h, pl = Hooked(), Plain()
store(h, 3)
store(pl, 3)
print(h.attr, pl.attr)

# slots
class S:
    __slots__ = ("attr", "other")


class SD:
    __slots__ = ("attr", "__dict__")


for cls in (S, SD, P) * 100:
    store(cls(), 1)
s = S()
store(s, 9)
print(s.attr)
try:
    setx(s, 1)
except AttributeError as e:
    print("AttributeError", e)
sd = SD()
setx(sd, 1)
print(sd.x, sd.__dict__)

# many attributes, dictionary mode, deletes
m = P()
for i in range(120):
    setattr(m, "k%d" % i, i)
    m.tail = i
for _ in range(300):
    m.tail = 1
for i in range(0, 120, 3):
    delattr(m, "k%d" % i)
m.tail = "end"
m.k0 = "re-added"
print(len(m.__dict__), list(m.__dict__)[-3:], m.tail)

# values with finalizers that die when overwritten, when the owner dies, when deleted
def churn(n):
    o = P()
    for i in range(n):
        o.v = Tok(i)
    return o


for _ in range(5):
    log.clear()
    o = churn(3)
    print(log, o.v.n)
    o.v = None
    print(log)
    o.w = Tok("w")
    del o.w
    print(log)
    o.z = Tok("z")
    del o
    print(log)
    log.clear()

# the new attribute's value is the instance itself, a cycle, a temporary, a closure
def cyc():
    o = P()
    o.me = o
    o.t = Tok("cyc")
    o.f = lambda: o
    return o


for _ in range(300):
    cyc()
gc.collect()
log.clear()
c = cyc()
print(c.me is c, c.f() is c)
del c
gc.collect()
print(log)

# stores of every kind of value read back
vals = [None, True, 0, -1, 2 ** 62, 2 ** 64, 1.5, float("nan"), "s", b"b", (1,), [1], {1: 2}, {1}, len, P, 1j, range(2), Ellipsis, Tok("v")]
out = []
for v in vals:
    o = P()
    setx(o, v)
    setx(o, v)
    got = o.x
    out.append(got is v)
print(all(out), len(out))

# an exception in a descriptor's __set__ leaves the object as it was
class Bad:
    def __set__(self, obj, v):
        raise ValueError("no")


class WB:
    attr = Bad()


w = WB()
for _ in range(300):
    try:
        store(w, 1)
    except ValueError:
        pass
print(w.__dict__)

# threads store through the same site into private and shared objects
shared = P()
privs = [P() for _ in range(4)]


def worker(i):
    for k in range(2000):
        privs[i].x = k
        setx(privs[i], k)
        if k % 100 == 0:
            setattr(shared, "t%d_%d" % (i, k), k)


ts = [threading.Thread(target=worker, args=(i,)) for i in range(4)]
for t in ts:
    t.start()
for t in ts:
    t.join()
print([p.x for p in privs], len(shared.__dict__), sorted(set(shared.__dict__.values()))[:3])
