import sys
gs = sys.getsizeof
out = []
class D:
    def __init__(self, n): self.n = n
    def __del__(self): out.append(("del", self.n))
for rnd in range(3):
    for n in (0, 3, 5, 6, 11, 50, 200):
        d = {i: str(i) for i in range(n)}
        s0 = gs(d)
        d.clear()
        s1 = gs(d)
        d[1] = 2
        s2 = gs(d)
        for i in range(n):
            d["k%d" % i] = i
        out.append((n, s0, s1, s2, gs(d), list(d)[:3]))
    d = {i: i for i in range(40)}
    it = iter(d)
    next(it)
    d.clear()
    try:
        next(it)
    except RuntimeError as ex:
        out.append(("iter", str(ex)))
    except StopIteration:
        out.append(("iter", "stop"))
    d = {i: i for i in range(40)}
    it = iter(d.items())
    for _ in range(3): next(it)
    d.clear()
    for i in range(40): d[i] = i
    try:
        out.append(("iter2", next(it)))
    except RuntimeError as ex:
        out.append(("iter2", str(ex)))
    # clear while a value's refcount keeps it alive elsewhere / dies
    keep = D(rnd)
    d = {i: (keep if i == 0 else i) for i in range(30)}
    d.clear()
    out.append(("alive", keep.n))
    d = {i: D(100 + i) if i < 2 else i for i in range(30)}
    d.clear()
    out.append(("after", len(d), gs(d)))
    # update into an empty dict: clone vs merge geometry
    for n in (1, 3, 5, 6, 10, 11, 21, 22, 30, 43):
        src = {i: i for i in range(n)}
        t = {}
        t.update(src)
        src2 = {i: i for i in range(n + 3)}
        for i in range(3): del src2[i]
        t2 = {}
        t2.update(src2)
        t3 = {"a": 1}
        del t3["a"]
        t3.update(src)
        t[999] = 1
        out.append(("upd", n, gs(t), gs(t2), gs(t3), gs(src), list(t)[-2:], list(t2)[:2]))
for o in out:
    print(o)
