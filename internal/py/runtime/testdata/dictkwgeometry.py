import sys
gs = sys.getsizeof
out = []
def f(**kw): return gs(kw), list(kw)
def g(a, b, /, c, **kw): return gs(kw), list(kw)
for rnd in range(3):
    for n in (0, 1, 5, 6, 10, 11, 12, 21, 22, 30):
        d = {"k%d" % i: i for i in range(n)}
        out.append(("f", n, f(**d)))
        out.append(("fx", n, f(x=1, **d)))
        e = dict(d); e["a"] = 0; e["b"] = 1; e["c"] = 2
        out.append(("g", n, g(1, 2, **e)))
        try:
            f(**d, **{"k0": 9}) if n else None
        except TypeError as ex:
            out.append(("dup", str(ex)))
    out.append(("lit", f(a=1, b=2, c=3, d=4, e=5, f=6, g=7)))
for o in out:
    print(o)
