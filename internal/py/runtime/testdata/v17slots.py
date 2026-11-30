# __slots__ members read at hot sites: unset and deleted slots, slots over inherited descriptors, subclasses
# adding or shadowing slots, __class__ assignment between slot layouts, slots holding objects that die
# when overwritten, deleted or when the owner dies, weakrefs, __dict__ plus slots, class attribute
# changes to a member descriptor.
import gc
import weakref

log = []


class Tok:
    def __init__(self, n):
        self.n = n

    def __del__(self):
        log.append(self.n)


class P:
    __slots__ = ("a", "b")

    def __init__(self, a, b):
        self.a = a
        self.b = b


def ra(o):
    return o.a


def rb(o):
    return o.b


def wa(o, v):
    o.a = v


p = P(1, 2)
for _ in range(300):
    ra(p), rb(p)
print(ra(p), rb(p))
wa(p, "x")
print(ra(p))
del p.a
for f in (ra, ra):
    try:
        f(p)
    except AttributeError as e:
        print("AttributeError", e)
wa(p, "back")
print(ra(p), rb(p))
try:
    p.c = 1
except AttributeError as e:
    print("AttributeError", e)
try:
    del p.a
    del p.a
except AttributeError as e:
    print("AttributeError", e)
p.a = 1

# subclasses add slots and a dict
class Q(P):
    __slots__ = ("c",)


class R(P):
    pass


class S(P):
    __slots__ = ("a",)


q, r, s = Q(1, 2), R(3, 4), S(5, 6)
q.c = 9
r.extra = "dict"
s.__class__ = S
for o in (p, q, r, s, q, r, s) * 50:
    ra(o)
print([ra(o) for o in (p, q, r, s)], q.c, r.__dict__, hasattr(s, "__dict__"))
s.a = "S.a"
print(ra(s), S.a.__get__(s))
try:
    P.a.__get__(s)
except AttributeError as e:
    print("AttributeError", e)

# a slot over a property of the base, a property over a slot of the base
class BaseProp:
    @property
    def a(self):
        return "base property"


class SlotOverProp(BaseProp):
    __slots__ = ("a",)


class PropOverSlot(P):
    @property
    def a(self):
        return "property over slot"

    @a.setter
    def a(self, v):
        P.a.__set__(self, v)


sp = SlotOverProp()
for _ in range(300):
    try:
        ra(sp)
    except AttributeError:
        pass
sp.a = "set"
print(ra(sp))
po = PropOverSlot(1, 2)
for _ in range(300):
    ra(po)
print(ra(po), rb(po))

# the class attribute replaced under the cached member
class T:
    __slots__ = ("a",)


t = T()
t.a = "slot"
for _ in range(300):
    ra(t)
print(ra(t))
member = T.a
T.a = "class attr"
print(ra(t))
T.a = property(lambda self: "now property")
print(ra(t))
T.a = member
print(ra(t))
del T.a
try:
    print(ra(t))
except AttributeError as e:
    print("AttributeError", e)
T.a = member
print(ra(t))

# __class__ assignment between compatible slot layouts
class U1:
    __slots__ = ("a", "b")


class U2:
    __slots__ = ("a", "b")

    def extra(self):
        return "U2"


u = U1()
u.a, u.b = 1, 2
for _ in range(300):
    ra(u)
u.__class__ = U2
print(ra(u), rb(u), u.extra())
u.__class__ = U1
print(ra(u))
try:
    u.__class__ = P
except TypeError as e:
    print("TypeError", e)

# objects stored in slots die when overwritten, deleted, and when the owner dies
class H:
    __slots__ = ("x", "__weakref__")


def churn(n):
    h = H()
    for i in range(n):
        h.x = Tok(i)
        ra_x = h.x
        del ra_x
    del h.x
    return list(log)


for _ in range(5):
    log.clear()
    churn(4)
print(log)
log.clear()
h = H()
h.x = Tok("owner")
w = weakref.ref(h)
del h
print(log, w())
h = H()
h.x = Tok("cycle")
h.x.back = h
del h
gc.collect()
print(log)

# many instances, mixed classes, all read through one site, with deaths between
objs = []
for i in range(300):
    cls = (P, Q, R, S)[i % 4]
    o = cls(i, -i)
    objs.append(o)
print(sum(ra(o) for o in objs), sum(rb(o) for o in objs))
del objs[::2]
gc.collect()
print(sum(ra(o) for o in objs), len(objs))

# attributes holding every kind of value, read natively and compared with what was stored
vals = [None, True, 0, -1, 2 ** 62, 2 ** 64, 1.5, float("nan"), "s", b"b", (1,), [1], {1: 2}, {1}, len, P, 1j, range(2), Ellipsis]
class V:
    __slots__ = ("v",)


out = []
for v in vals:
    o = V()
    o.v = v
    got = [o.v for _ in range(50)][-1]
    out.append(got is v or (got != got and v != v))
print(all(out), len(out))
