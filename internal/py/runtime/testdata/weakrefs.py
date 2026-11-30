import gc
import weakref


class A:
    def __init__(self, n):
        self.n = n

    def method(self):
        return self.n


class S:
    __slots__ = ("x",)


class SW:
    __slots__ = ("x", "__weakref__")


log = []
a = A(1)
r = weakref.ref(a)
r2 = weakref.ref(a, lambda ref: log.append(("cb", ref is r2)))
print(r() is a, type(r).__name__, type(r) is weakref.ReferenceType, r2.__callback__ is not None)
print(r == r2, hash(r) == hash(a), weakref.getweakrefcount(a), len(weakref.getweakrefs(a)))
h = hash(r)
del a
gc.collect()
print(r(), r2(), log, r2.__callback__, hash(r) == h, r == r2)
try:
    hash(r2)
except TypeError as e:
    print("TypeError", e)

for bad in (1, "s", [], {}, (), b"", None, S()):
    try:
        weakref.ref(bad)
    except TypeError as e:
        print("TypeError", e)
for good in (SW(), A, len, set(), frozenset(), lambda: 0, weakref):
    weakref.ref(good)
print("ok")

d = weakref.WeakValueDictionary()
keep = [A(i) for i in range(5)]
for o in keep:
    d[o.n] = o
d[99] = A(99)
gc.collect()
print(sorted(d.keys()), len(d), d.get(99))
del keep[2:]
gc.collect()
print(sorted(d.keys()))

wk = weakref.WeakKeyDictionary()
k1, k2 = A(1), A(2)
wk[k1] = "one"
wk[k2] = "two"
del k1
gc.collect()
print(sorted(wk.values()), len(wk))

ws = weakref.WeakSet()
x, y = A(1), A(2)
ws.add(x)
ws.add(y)
del y
gc.collect()
print(len(ws), x in ws)

wm = weakref.WeakMethod(x.method)
print(wm()(), type(wm).__name__)
del x, ws
gc.collect()
print(wm())

fin = []
z = A(5)
f = weakref.finalize(z, fin.append, "finalized")
print(f.alive)
del z
gc.collect()
print(fin, f.alive)

t = A(7)
p = weakref.proxy(t)
print(p.n, p.method(), type(p).__name__)
del t
gc.collect()
try:
    p.n
except ReferenceError as e:
    print("ReferenceError", e)


def bad_callback(ref):
    raise ValueError("ignored")


def ref_to_temporary(cb):
    return weakref.ref(A(8), cb)


rq = ref_to_temporary(bad_callback)
gc.collect()
print("after", rq())


def tri(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(tri(1000))
