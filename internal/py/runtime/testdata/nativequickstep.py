# Quick instructions (dict items and membership, quick builtin calls, identity tests) handed off in
# a frame a call template pushed, finished in place, with deaths after them and values that change
# under the code between runs.


class Base:
    pass


class Derived(Base):
    pass


class Loud:
    def __init__(self, name):
        self.name = name

    def __del__(self):
        print("del", self.name)


def leaf(d, k, obj):
    v = d[k]
    t = type(obj) is Derived
    s = k in d
    d[k] = v + 1
    n = d[1] if 1 in d else -1
    return v, t, s, isinstance(obj, Base), len(k), n


def mid(d, k, obj):
    r = leaf(d, k, obj)
    return r[0] * 10 + r[5], r[1], r[2], r[3], r[4]


def dying(d, i):
    z = {"a": Loud("z%d" % i)}["a"] is None
    q = d["x"]
    return z, q


def outer(d, i):
    r = dying(d, i)
    return r[1] + 1


def swapped(d, k):
    return len(d[k]), type(d[k]).__name__


def caller(d, k):
    return swapped(d, k)


d = {"k0": 0, "k1": 0, "k2": 0, 1: 5}
out = []
for i in range(300):
    obj = Derived() if i % 2 else Base()
    out.append(mid(d, ("k0", "k1", "k2")[i % 3], obj))
    if i == 150:
        del d[1]
    if i == 200:
        d[1] = 7
print(out[:4], out[149:153], out[199:203], out[-2:])
print(sorted(d.items(), key=repr))

e = {"x": 41}
for i in range(120):
    w = outer(e, i)
    if i > 116:
        print(w)

f = {"s": "abc"}
res = []
for i in range(200):
    if i == 100:
        f["s"] = [1, 2]
    if i == 150:
        f["s"] = {"q": 1}
    res.append(caller(f, "s"))
print(res[98:102], res[148:152], res[-1])
