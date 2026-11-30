# Subscripts and stores that a site sees as exact dicts with str or int keys, against the same sites
# meeting dict subclasses, keys whose __hash__/__eq__ run Python code (and change the dict), str and int
# subclasses, equal keys of different types, resizes during the call, and keys that are missing.


def get(d, k):
    return d[k]


def put(d, k, v):
    d[k] = v


def delete(d, k):
    del d[k]


def warm_get(d, k, n=300):
    v = None
    for _ in range(n):
        v = get(d, k)
    return v


d = {"a": 1, "b": 2, 3: "three", 4.0: "four"}
print(warm_get(d, "a"), warm_get(d, 3), warm_get(d, 4), warm_get(d, True) if True in d else "no True")
for k in ("zz", 9, None, (1, 2), 3.0):
    try:
        print(get(d, k))
    except KeyError as e:
        print("KeyError", e)


class MD(dict):
    def __missing__(self, key):
        return "missing " + repr(key)


class GD(dict):
    def __getitem__(self, key):
        return "gd " + repr(key)


class SD(dict):
    def __setitem__(self, key, value):
        dict.__setitem__(self, key, value * 2)


class DD(dict):
    def __delitem__(self, key):
        print("deleting", key)
        dict.__delitem__(self, key)


for cls in (dict, MD, GD, SD, DD, dict, MD):
    x = cls({"a": 1, 5: 5})
    print(cls.__name__, get(x, "a"), get(x, 5), end=" ")
    try:
        print(get(x, "nope"))
    except KeyError as e:
        print("KeyError", e)
    put(x, "n", 10)
    put(x, 6, 10)
    print(sorted(x.items(), key=repr))
    delete(x, "a")
    print(sorted(x.items(), key=repr))

# __missing__ added to a subclass after the site cached it, and on a plain dict (no effect)
class Later(dict):
    pass


l = Later(a=1)
print(warm_get(l, "a"))
Later.__missing__ = lambda self, k: "later " + k
print(get(l, "zz"))
del Later.__missing__
try:
    get(l, "zz")
except KeyError as e:
    print("KeyError", e)


# a __missing__ that mutates the dict
class Auto(dict):
    def __missing__(self, key):
        self[key] = len(self)
        return self[key]


au = Auto()
print([get(au, k) for k in "abcab"], dict(au))

# str and int subclasses, equal keys of different types
class S(str):
    def __hash__(self):
        return hash(str(self))

    def __eq__(self, other):
        return str(self) == str(other)


class S2(str):
    pass


class I(int):
    pass


m = {"k": 1, 7: 2}
print(warm_get(m, "k"), get(m, S("k")), get(m, S2("k")), get(m, I(7)), get(m, 7.0), get(m, True) if True in m else "-")
put(m, S2("k"), 100)
put(m, I(7), 200)
put(m, 7.0, 300)
print(m, [type(k).__name__ for k in m])
m2 = {1: "int", 1.0: "float", True: "bool"}
print(m2, get(m2, 1), get(m2, 1.0), get(m2, True), get(m2, 1 + 0j))
nan = float("nan")
mn = {nan: "nan"}
try:
    print(get(mn, nan), get(mn, float("nan")))
except KeyError as e:
    print("KeyError", e)

# keys with Python __hash__ / __eq__ that count their calls and mutate the dict
log = []
victim = {}


class K:
    def __init__(self, n, mutate=None):
        self.n = n
        self.mutate = mutate

    def __hash__(self):
        log.append(("hash", self.n))
        return hash(self.n % 3)

    def __eq__(self, other):
        log.append(("eq", self.n, getattr(other, "n", other)))
        if self.mutate:
            self.mutate()
        return isinstance(other, K) and self.n == other.n


kd = {K(1): "one", K(4): "four", K(7): "seven"}
log.clear()
print(get(kd, K(4)), [e for e in log if e[0] == "hash"], log[-1])
log.clear()
try:
    get(kd, K(10))
except KeyError as e:
    print("KeyError", type(e.args[0]).__name__, [e for e in log if e[0] == "hash"])
log.clear()
put(kd, K(7), "SEVEN")
print(len(kd), [v for v in kd.values()], [e for e in log if e[0] == "hash"])

big = {i: i for i in range(8)}


def grow():
    for i in range(100, 200):
        big[i] = i


try:
    print(get(big, K(3, grow)) if False else "skip")
except Exception as e:
    print(type(e).__name__)
big2 = {K(0): "zero"}
big2[K(3, lambda: big2.update({K(50 + i): i for i in range(40)}))] = "three"
print(len(big2))
try:
    print(get(big2, K(6, lambda: big2.clear())))
except KeyError as e:
    print("KeyError after clear", len(big2))
except RuntimeError as e:
    print("RuntimeError", e)


# a key whose __hash__ raises / returns the wrong thing
class BadHash:
    def __hash__(self):
        raise ValueError("bad hash")


class StrHash:
    def __hash__(self):
        return "x"


for kk in (BadHash(), StrHash(), [1], {1: 2}, {1}):
    try:
        get({"a": 1}, kk)
    except (ValueError, TypeError) as e:
        print(type(e).__name__, e)
    try:
        put({}, kk, 1)
    except (ValueError, TypeError) as e:
        print(type(e).__name__, e)

# resizes and deletions while a loop of stores runs on the same site
t = {}
for i in range(5000):
    put(t, i if i % 2 else str(i), i)
for i in range(0, 5000, 3):
    try:
        delete(t, i if i % 2 else str(i))
    except KeyError:
        print("KeyError", i)
print(len(t), sum(v for v in t.values()))
t2 = {}
for i in range(300):
    put(t2, "k%d" % (i % 7), i)
print(t2)
# ordering after deletes and re-inserts
o = {"a": 1, "b": 2, "c": 3}
delete(o, "a")
put(o, "a", 9)
print(list(o))

# iteration + store of an existing key is allowed, of a new key is not
it = {"a": 1, "b": 2}
for k in it:
    put(it, k, 5)
print(it)
try:
    for k in it:
        put(it, k + "x", 1)
except RuntimeError as e:
    print("RuntimeError", e)

# an instance __dict__ and a class __dict__ (mappingproxy) through the same site
class Z:
    pass


z = Z()
z.a = 1
print(warm_get(z.__dict__, "a"), get(vars(Z), "__module__"))
try:
    put(vars(Z), "q", 1)
except TypeError as e:
    print("TypeError", e)
import os
print(type(get(globals(), "os")).__name__)
put(globals(), "newg", 77)
print(newg)
# OrderedDict, defaultdict, Counter through the exact-dict site
import collections
dd = collections.defaultdict(list)
for i in range(300):
    get(dd, i % 5).append(i)
print(sorted((k, len(v)) for k, v in dd.items()))
c = collections.Counter("abracadabra")
print(get(c, "a"), get(c, "z"))
od = collections.OrderedDict(a=1)
print(get(od, "a"))
