import sys
gs = sys.getsizeof
log = []
class K:
    def __init__(s, n, h, hook=None): s.n = n; s.h = h; s.hook = hook
    def __hash__(s): return s.h
    def __eq__(s, o):
        log.append("eq%s,%s" % (s.n, o.n if isinstance(o, K) else o))
        if s.hook:
            f = s.hook; s.hook = None; f()
        return isinstance(o, K) and s.n == o.n
    def __repr__(s): return "K%s" % s.n
def show(tag, d):
    print(tag, gs(d), d.__sizeof__(), list(d), log[:]); log.clear()

# fromkeys over dict / set subclasses (CPython: PyDict_CheckExact / PyAnySet_CheckExact fail -> generic)
class D(dict): pass
class DI(dict):
    def __iter__(s): return iter(["x", "y"])
class S(set): pass
class FS(frozenset): pass
show("fk-D2", dict.fromkeys(D({"a": 1, "b": 2})))
show("fk-D6", dict.fromkeys(D({1: 1, 2: 2, 3: 3, 4: 4, 5: 5, 6: 6})))
show("fk-DI", dict.fromkeys(DI({"a": 1})))
show("fk-S6", dict.fromkeys(S([1, 2, 3, 4, 5, 6])))
show("fk-FS6", dict.fromkeys(FS([1, 2, 3, 4, 5, 6])))
show("fk-S0", dict.fromkeys(S()))

# dict()/update/{**} of a dict subclass that overrides __iter__ (generic merge via keys())
s = DI({K(1, 7): 1, K(2, 7): 2})
show("dict-DI", dict(s))
show("star-DI", {**s})
t = {}; t.update(s); show("upd-DI", t)

# eq hook clears the target during a lookup: insertion_resize(mp, 1) from the empty keys is unicode
d = {K(1, 5): 1}
k2 = K(2, 5)
for k in d: k.hook = d.clear
d[k2] = 2
show("clear-in-eq", d)
d[3] = 3; show("clear-in-eq+int", d)
d = {K(1, 5): 1}
for k in d: k.hook = d.clear
d.setdefault(K(2, 5), 2)
show("clear-in-eq-sd", d)

# source mutated during update without changing nentries: popitem + insert inside __eq__
src = {K(1, 9): 1, K(2, 8): 2, K(3, 8): 3, 4: 4}
tgt = {K(10, 9): 0, K(11, 8): 0}
def mut():
    src.popitem(); src[5] = 5
for k in tgt:
    if k.n == 10: k.hook = mut
try:
    tgt.update(src)
    show("mut-same-n", tgt)
except RuntimeError as e:
    print("mut-same-n", e); log.clear()

# literals with ** in various places (compiler_dict chunks)
s3 = {1: 1, 2: 2, 3: 3}
show("lit-x-star", {"x": 1, **s3})
show("lit-star-x", {**s3, "x": 1})
show("lit-star-6", {**s3, "a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6})
show("lit-6-star", {"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, **s3})
show("lit-star-star", {**s3, **{"q": 1}})
show("lit-empty-star", {**{}})
n = 0
show("lit-17-star", {**s3, **{i: i for i in range(0)}, 'k0': n, 'k1': n, 'k2': n, 'k3': n, 'k4': n, 'k5': n, 'k6': n, 'k7': n, 'k8': n, 'k9': n, 'k10': n, 'k11': n, 'k12': n, 'k13': n, 'k14': n, 'k15': n, 'k16': n, 'k17': n})

# kwargs-built dicts
show("dict-kw3", dict(a=1, b=2, c=3))
show("dict-kw7", dict(a=1, b=2, c=3, d=4, e=5, f=6, g=7))
t = {}; t.update(a=1, b=2, c=3, d=4, e=5, f=6); show("upd-kw6", t)
t = {1: 1}; t.update(a=1, b=2, c=3, d=4, e=5, f=6); show("upd-kw6-ne", t)
show("dict-d-kw", dict({1: 1, 2: 2}, a=1, b=2, c=3, d=4))
def f(**kw): return kw
show("call-kw3", f(a=1, b=2, c=3))
show("call-kw7", f(a=1, b=2, c=3, d=4, e=5, f=6, g=7))

# seq2 / zip
show("zip6", dict(zip("abcdef", range(6))))
show("seq-int9", dict([(i, i) for i in range(9)]))
# __init__ twice
d = {1: 1}; d.__init__({2: 2, 3: 3, 4: 4, 5: 5, 6: 6}); show("init2", d)

# json
import json
for n in (1, 5, 6, 11, 22):
    show("json%d" % n, json.loads(json.dumps({"k%d" % i: i for i in range(n)})))

# iterator across clear and refill
d = {1: 1, 2: 2, 3: 3}; it = iter(d); next(it); d.clear(); d.update({4: 4, 5: 5, 6: 6}); print("it-clear", list(it))
d = {1: 1, 2: 2, 3: 3, 4: 4, 5: 5, 6: 6, 7: 7, 8: 8, 9: 9}; it = iter(d); next(it); d.clear(); d.update({4: 4, 5: 5, 6: 6, 7: 7, 8: 8, 9: 9, 10: 10, 11: 11, 12: 12}); print("it-clear-big", list(it))
d = {1: 1, 2: 2, 3: 3}; it = reversed(d); next(it); d.popitem(); d[9] = 9; print("rev-pop-ins", list(it))
d = {1: 1, 2: 2, 3: 3}; it = reversed(d); d.popitem(); d.popitem(); d[8] = 8; d[9] = 9
try: print("rev-pop2", list(it))
except RuntimeError as e: print("rev-pop2", e)
d = {1: 1, 2: 2, 3: 3}; it = iter(d.items()); next(it); del d[2]; d[2] = 2; print("items-del-ins", list(it))
d = {1: 1, 2: 2, 3: 3}; it = iter(d.values()); next(it); d.popitem(); d.popitem(); d[7] = 7; d[8] = 8; print("vals-pop2", list(it))

# __eq__ rebuilds the dict as unicode keys during the lookup: the key not a str goes in as it is,
# with a resize of unicode keys when none is usable (insertion_resize(mp, 1))
def refill(d, n):
    def f():
        d.clear()
        for i in range(n): d["s%d" % i] = i
    return f
for n in (1, 5):
    d = {K(1, 5): 1}
    for k in d: k.hook = refill(d, n)
    d[K(2, 5)] = 2; show("refill-set%d" % n, d)
    d = {K(1, 5): 1}
    for k in d: k.hook = refill(d, n)
    d.setdefault(K(2, 5), 2); show("refill-sd%d" % n, d)
    d[7] = 7; show("refill-sd%d+int" % n, d)

# __hash__ mutates the dict: insertdict's steps run after the hash
class HK:
    def __init__(s, n, f): s.n = n; s.f = f
    def __hash__(s):
        f = s.f; s.f = None
        if f: f()
        return 77
    def __eq__(s, o): return s is o
    def __repr__(s): return "HK%s" % s.n
for op in ("set", "sd"):
    d = {}
    k = HK(1, lambda: d.__setitem__("a", 1))
    if op == "set": d[k] = 1
    else: d.setdefault(k, 1)
    show("hash-fill-" + op, d)
    d = {"a": 1}
    k = HK(2, d.clear)
    if op == "set": d[k] = 1
    else: d.setdefault(k, 1)
    show("hash-clear-" + op, d)

# setdefault on a cleared globals dict that functions read from
g = {}
exec("def f():\n    return x\n", g)
g["x"] = 1
for i in range(300): g["f"]()
f = g["f"]
g.clear()
g.setdefault(1, 2)
print("watched-sd", gs(g), list(g))
g.clear(); g["x"] = 3
print("watched-f", f())
