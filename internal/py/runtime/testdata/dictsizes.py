import sys

def sz(d):
    return sys.getsizeof(d), d.__sizeof__()

print("empty", sz({}), sz(dict()))
print("one", sz({1: 2}), sz({"a": 1}))

d = {}
seq = []
for i in range(50):
    d[i] = i
    seq.append(sys.getsizeof(d))
print("int growth", sorted(set(seq)))
d = {}
seq = []
for i in range(50):
    d["k%d" % i] = i
    seq.append(sys.getsizeof(d))
print("str growth", sorted(set(seq)))

d = {1: 1, 2: 2, 3: 3}
del d[2]
print("del", sz(d))
d.clear()
print("clear", sz(d))
d = {i: i for i in range(20)}
d.clear()
print("clear big", sz(d))
d[1] = 1
print("clear refill", sz(d))
d = {"a": 1, "b": 2}
d.popitem()
print("popitem str", sz(d))

d = {i: i for i in range(8)}
for _ in range(8):
    d.popitem()
print("popitem x8", sz(d), len(d))
d = {i: i for i in range(5)}
d.popitem()
d[10] = 10
print("popitem insert", sz(d))
d = {i: i for i in range(5)}
d.popitem(); d.popitem()
d[10] = 10; d[11] = 11; d[12] = 12
print("popitem insert3", sz(d))

def lit(n, s=False):
    pairs = ", ".join(("'k%d': %d" if s else "%d: %d") % (i, i) for i in range(n))
    return eval("{" + pairs + "}")

for n in (0, 1, 5, 6, 8, 9, 15, 16, 17, 18, 33, 34, 35, 40, 100):
    print("lit", n, sz(lit(n)), sz(lit(n, True)))
def litv(n, s=False):
    pairs = ", ".join(("'k%d': v" if s else "%d: v") % i for i in range(n))
    return eval("{" + pairs + "}", {"v": []})

for n in (5, 6, 9, 15, 16, 17, 33):
    print("litv", n, sz(litv(n)), sz(litv(n, True)))
print("litv mixed", sz(eval("{'a': v, 'b': v, 'c': v, 'd': v, 'e': v, 'f': v, 1: v}", {"v": 0})))
print("mixed", sz({"a": 1, 2: 2}), sz({2: 2, "a": 1}))
print("mixed6", sz({"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, 6: 6}))
x = 1
print("nonconst", sz({x: 1, x + 1: 2}), sz({"a": x, "b": x}))
print("unpack", sz({**{1: 1}}), sz({**{1: 1}, 2: 2}), sz({0: 0, **{1: 1}, 2: 2}))
big = {i: i for i in range(20)}
print("unpack big", sz({**big}), sz({-1: 0, **big}), sz({**big, -1: 0}))
print("unpack tail", sz(eval("{**{1:1}, " + ", ".join("%d: %d" % (i, i) for i in range(2, 40)) + "}")))

print("fromkeys set", sz(dict.fromkeys({"a", "b"})), sz(dict.fromkeys({1, 2, 3})))
print("fromkeys frozenset", sz(dict.fromkeys(frozenset(range(10)))))
print("fromkeys dict", sz(dict.fromkeys({"a": 1, "b": 2})), sz(dict.fromkeys({1: 1, 2: 2})))
print("fromkeys list", sz(dict.fromkeys(["a", "b"])), sz(dict.fromkeys([1, 2, 3])))
print("fromkeys range", sz(dict.fromkeys(range(100))))
print("fromkeys empty", sz(dict.fromkeys({})), sz(dict.fromkeys(set())), sz(dict.fromkeys(frozenset())))
print("fromkeys big", sz(dict.fromkeys(range(1 << 17))))
print("comp", sz({i: i for i in range(10)}), sz({str(i): i for i in range(10)}))

d = {"a": 1}
d[1] = 2
print("convert", sz(d))

class S(str):
    def __hash__(self):
        return str.__hash__(self)

d = {"a": 1}
d[S("a")] = 5
print("convert found", sz(d), d)
d = {"a": 1}
d.setdefault(S("a"), 7)
print("convert setdefault", sz(d))
d = {"a": 1}
d.setdefault(2, 7)
print("setdefault new", sz(d))
d = {}
d.setdefault(2, 7)
print("setdefault empty", sz(d))

h = {i: i for i in range(10)}
for i in range(7):
    del h[i]
print("holey", sz(h), sz(h.copy()), sz(dict(h)), sz({**h}))
h2 = {i: i for i in range(10)}
del h2[0]
print("one hole", sz(h2), sz(h2.copy()), sz(dict(h2)), sz(h2 | {}), sz({} | h2))
t = {}
t.update(h)
print("update holey", sz(t))
t = {"x": 1}
t.update({i: i for i in range(30)})
print("update grow", sz(t))
t = {"x": 1}
t.update({"y%d" % i: i for i in range(30)})
print("update grow str", sz(t))
t = {"x": 1}
t.update({1: 1})
print("update convert", sz(t))

def f(**kw):
    return kw
print("kw", sz(f(**{"a": 1})))

# kernel paths: hot loops so the jit tiers run them
class A:
    pass

a = A()
a.x = 1
a.y = 2
ad = a.__dict__
ad[1] = 3
print("inst convert", sz(ad))

def hot():
    acc = []
    c20 = {i: i for i in range(20)}
    m3 = {"a": 1, "b": 2, "c": 3}
    for r in range(2000):
        d = {}
        d[r] = 1
        d["s"] = 2
        d[r + 1] = 3
        e = {"a": r, "b": 2, "c": 3}
        e["d"] = 4
        e[5] = 5
        g = {1: r, 2: 2, 3: 3, 4: 4, 5: 5, 6: 6, 7: 7}
        c = g.copy()
        g.popitem()
        g[9] = 9
        u = {9: 9}
        u.update(c)
        u2 = {"x": 1}
        u2.update(c20)
        h = {"a": 1, "b": 2}
        h.clear()
        h[1] = 1
        k = {}
        k.setdefault("x", 1)
        k.setdefault(2, 2)
        kw1 = f(**m3)
        if r == 1999:
            acc = [sz(x) for x in (d, e, g, c, u, u2, h, k, kw1)]
    return acc

print("hot", hot())
