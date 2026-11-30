import types
import functools
import gc


class C:
    """doc"""
    a = 1

    def m(self):
        return 2


d = C.__dict__
print(type(d).__name__, type(d) is types.MappingProxyType)
print([k for k in d if not k.startswith("__")], d["a"], "__qualname__" in d, d["__doc__"], d["__module__"])
try:
    d["a"] = 5
except TypeError as e:
    print("TypeError", e)
try:
    del d["a"]
except TypeError as e:
    print("TypeError", e)
C.b = 3
print(d["b"], "b" in d, len(d) == len(dict(d)), d.get("zz", "none"))
del C.a
print("a" in d, hasattr(C, "a"))
print(sorted(k for k in vars(C) if not k.startswith("__")))

base = {"x": 1}
p = types.MappingProxyType(base)
base["y"] = 2
print(p, p["y"], len(p), list(p), list(p.items()), p.copy() == base, p == base, p | {"z": 3})
try:
    p["q"] = 1
except TypeError as e:
    print("TypeError", e)
try:
    types.MappingProxyType([1, 2])
except TypeError as e:
    print("TypeError", e)
try:
    hash(p)
except TypeError as e:
    print("TypeError", e)


class Meta(type):
    @classmethod
    def __prepare__(mcs, name, bases):
        ns = {}
        Meta.last = ns
        return ns


class K(metaclass=Meta):
    v = 1


Meta.last["late"] = 1
print(hasattr(K, "late"), K.v)

X = type("X", (), {1: "one", "s": 2})
print(X.__dict__[1], X.s, sorted(k for k in X.__dict__ if isinstance(k, str) and not k.startswith("__")))

C.__name__ = "Renamed"
C.__qualname__ = "Outer.Renamed"
print(C.__name__, C.__qualname__, repr(C)[:25])
try:
    C.__name__ = 5
except TypeError as e:
    print("TypeError", e)


@functools.lru_cache(maxsize=None)
def sq(n):
    return n * n


for i in range(20):
    sq(i % 5)
gc.collect()
print(sq.cache_info())

classes = [type("T%d" % i, (C,), {"i": i}) for i in range(30)]
objs = [c() for c in classes]
gc.collect()
print(sum(o.i for o in objs), objs[7].m(), type(objs[3]).__name__, isinstance(objs[3], C))


def tri(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(tri(1000))
