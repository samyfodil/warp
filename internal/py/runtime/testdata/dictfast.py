class E:
    def __init__(self, v): self.v = v
    def __hash__(self): return hash(self.v)
    def __eq__(self, o):
        print("eq", self.v, getattr(o, "v", o))
        return getattr(o, "v", o) == self.v

def run():
    d = {"a": 1, "b": 2, 3: "three", None: "none"}
    for i in range(40):
        d["k%d" % i] = i
        d[i + 100] = -i
    out = []
    for k in ["a", "b", "k7", "k39", "zz", 3, 100, 139, 140, None, 7]:
        out.append((k in d, d.get(k, "miss")))
    print(out)
    d2 = {1: "int", "1": "str"}
    print(d2[1], d2[True], d2[1.0], d2["1"], 1 in d2, True in d2, 1.0 in d2, 2 in d2)
    d2[True] = "bool"
    print(d2, len(d2))
    d2[1.0] = "float"
    print(d2, len(d2))
    try:
        d2[2]
    except KeyError as e:
        print("KeyError", e)
    try:
        d2["zz"]
    except KeyError as e:
        print("KeyError", e)
    big = {2**70: "big", 2**70 + 1: "big1"}
    print(big[2**70], 2**70 in big, 5 in big)
    del d["a"]
    d["a"] = 9
    print(d["a"], "a" in d, len(d))
    for i in range(0, 40, 2):
        del d[i + 100]
    print([(i + 100) in d for i in range(6)], d[101], d.get(102))
    s = {}
    for i in range(300):
        s[i] = i * i
    t = 0
    for i in range(300):
        t += s[i]
        s[i] = t
    print(t, s[299], 299 in s, 300 in s)
    k1 = "".join(["ab", "cd"])
    d3 = {"abcd": 1}
    print(d3[k1], k1 in d3, d3.get(k1))
    d5 = {E(1): "e1", 2: "two"}
    print(d5[E(1)], E(2) in d5, 2 in d5, d5.get(E(2)))
    d6 = {}
    for i in range(10):
        d6[E(i)] = i
    print(d6[E(5)], E(11) in d6)

import contextlib, io
for _ in range(30):
    with contextlib.redirect_stdout(io.StringIO()):
        run()
run()

G = None
H = 0

def hot(n):
    global G, H
    d = {"x": None, "y": 0, 7: None}
    seen = 0
    for i in range(n):
        d["x"] = [i]
        d[7] = (i, "t")
        d["y"] = d["y"] + 1
        G = [i, i]
        H = H + i
        if "x" in d:
            seen += 1
        if 7 in d:
            seen += 1
        if "nope" in d:
            seen += 1000
        if 8 in d:
            seen += 1000
    return d, seen

d, seen = hot(5000)
print(d, seen, G, H)
c = {}
for i in range(1000):
    c[i % 7] = c.get(i % 7, 0) + 1
    c["k"] = i
print(sorted(c.items(), key=str))

def seqs(n):
    t = (1, "a", [2], None)
    l = [10, 20, 30]
    s = 0
    for i in range(n):
        a = t[0]
        b = t[-1]
        c = t[2]
        s += a + l[1] + l[-1] + len(c)
        if b is None and t[1] == "a":
            s += 1
    return s, t[True], l[False]

print(seqs(2000))
for t, i in [((1, 2), 2), ((1, 2), -3), ([1], 1), ([], 0)]:
    try:
        t[i]
    except IndexError as e:
        print(type(t).__name__, e)

ns = {"G": None, "N": 0}
exec("""
def bump(n):
    global G, N
    for i in range(n):
        G = [i]
        N = N + 1
        G = G
    return N
""", ns)
print(ns["bump"](3000), ns["G"], ns["N"])
ns2 = ns["bump"].__globals__
ns2["G"] = "replaced"
print(ns["bump"](5), ns["G"], ns["N"], len(ns2) == len(ns))
del ns2["N"]
try:
    ns["bump"](1)
except NameError as e:
    print("NameError", e)

def build(n):
    out = []
    for i in range(n):
        d = {}
        d["a"] = [i]
        d["b"] = (i, i)
        d[i] = "x"
        d["c"] = d["a"]
        d[3] = None
        d["a"] = d["c"]
        d["e"] = {"i": i}
        d["f"] = i
        d["g"] = i
        d["h"] = i
        out.append(d)
    return out

rs = build(400)
print(rs[0], rs[399], len(rs), rs[5]["a"] is rs[5]["c"], len(rs[7]))
import gc
gc.collect()
print(sum(len(d) for d in rs), rs[100]["e"], rs[200][200])
