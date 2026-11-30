import sys
gs = sys.getsizeof
out = []
src = "def f():\n    return x\ndef h():\n    return y\n"
for rnd in range(3):
    g = {"x": 1}
    for i in range(40):
        g["v%d" % i] = i
    exec(src, g)
    f, h = g["f"], g["h"]
    s = 0
    for i in range(300):
        s += f()
    g.clear()
    out.append(("cleared", gs(g)))
    try:
        f()
    except NameError as ex:
        out.append(("ne", str(ex)))
    g["x"] = 7
    out.append(("x", sum(f() for _ in range(50))))
    for i in range(30):
        g["w%d" % i] = i
    g.setdefault("y", 5)
    out.append(("y", sum(h() for _ in range(50)), gs(g)))
    g.clear()
    g.setdefault("x", 9)
    out.append(("x2", f(), gs(g)))
    for i in range(60):
        g.setdefault("z%d" % i, i)
    out.append(("x3", f(), gs(g), len(g)))
class K:
    def __init__(self, v): self.v = v
    def __hash__(self): return self.v % 4
    def __eq__(self, o): return isinstance(o, K) and o.v == self.v
for rnd in range(3):
    d = {}
    for i in range(40):
        d.setdefault(K(i), i)
        d.setdefault(K(i), -1)
    out.append(("K", len(d), gs(d), [k.v for k in d][-3:], d[K(39)]))
    d = {}
    for i in range(40):
        d[K(i)] = i
        d[K(i % 7)] = -i
    out.append(("K2", len(d), gs(d), sorted(d.values())[:3]))
for o in out:
    print(o)
