import sys
gs = sys.getsizeof
out = []
for rnd in range(3):
    for n, pops in ((6, 2), (5, 1), (10, 3), (11, 4), (22, 5), (30, 10)):
        src = {i: i for i in range(n)}
        for _ in range(pops):
            src.popitem()
        t = {}
        t.update(src)
        sizes = [gs(t)]
        for j in range(12):
            t[100 + j] = j
            sizes.append(gs(t))
        u = {}
        u.update(src)
        for j in range(12):
            u.setdefault("s%d" % j, j)
        out.append((n, pops, gs(src), sizes, gs(u), list(t)[-2:]))
    src = {"a": 1, "b": 2, "c": 3}
    t = {}
    t.update(src)
    t[1] = 1
    out.append(("kind", gs(t), list(t)))
    for n in (3, 8, 40):
        d = {i: i for i in range(n)}
        d.clear()
        d.update({j: j for j in range(n)})
        out.append(("clr-upd", n, gs(d)))
for o in out:
    print(o)
