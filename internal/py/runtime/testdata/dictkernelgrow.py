import sys


def sz(d):
    return sys.getsizeof(d)


def store_growth(keys):
    d = {}
    seq = []
    for k in keys:
        d[k] = k
        seq.append(sz(d))
    return seq, list(d)[-3:]


def setdefault_growth(keys):
    d = {}
    seq = []
    for k in keys:
        d.setdefault(k, 0)
        d.setdefault(k, 1)
        seq.append(sz(d))
    return seq, d[keys[-1]]


def growth_after_pops(n):
    d = {i: i for i in range(n)}
    for i in range(0, n, 2):
        del d[i]
    seq = []
    for i in range(n, 3 * n):
        d[i] = i
        seq.append(sz(d))
    return seq, list(d)[:4]


def growth_after_popitem():
    d = {"a": 1, "b": 2, "c": 3, "d": 4, "e": 5}
    d.popitem()
    d.popitem()
    seq = []
    for k in "xyzw":
        d[k] = 0
        seq.append(sz(d))
    return seq, list(d)


def clear_then_fill(n):
    d = {i: i for i in range(n)}
    d.clear()
    out = [sz(d), len(d)]
    d["a"] = 1
    out.append(sz(d))
    d[1] = 1
    out.append(sz(d))
    for i in range(10):
        d[i + 100] = i
    out.append(sz(d))
    return out, list(d)[:3]


def kw(**k):
    return k


def merge_clone():
    m7 = {"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7}
    k = kw(**m7)
    out = [sz(k), list(k)]
    g = {"a": 1, 1: 2}
    g.popitem()
    out.append((sz(g), sz(kw(**g))))
    big = {"k%d" % i: i for i in range(30)}
    out.append(sz(kw(**big)))
    d = {}
    d.update(m7)
    out.append(sz(d))
    d = {1: 1}
    del d[1]
    d.update(m7)
    out.append((sz(d), list(d)[:2]))
    holes = dict(m7)
    del holes["a"]
    d = {}
    d.update(holes)
    out.append(sz(d))
    return out


def watched_insert():
    g = {}
    exec("def f():\n    return len('ab')\n", g)
    for _ in range(3):
        g["f"]()
    g.clear()
    g.setdefault(1, 2)
    out = [sz(g), g]
    g.clear()
    g.setdefault("s", 2)
    out.append((sz(g), g))
    return out


for rnd in range(3):
    print("store int", store_growth(list(range(40))))
    print("store str", store_growth(["k%d" % i for i in range(40)]))
    print("store mixed", store_growth(["a", "b", 1, "c", 2.5, "d", "e", 3]))
    print("setdefault int", setdefault_growth(list(range(30))))
    print("setdefault str", setdefault_growth(["k%d" % i for i in range(30)]))
    print("after pops", growth_after_pops(12))
    print("after popitem", growth_after_popitem())
    print("clear small", clear_then_fill(3))
    print("clear big", clear_then_fill(20))
    print("clear huge", clear_then_fill(200))
    print("merge", merge_clone())
    print("watched", watched_insert())
