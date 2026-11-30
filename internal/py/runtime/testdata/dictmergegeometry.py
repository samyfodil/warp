import sys
gs = sys.getsizeof
out = []
class C:
    def __init__(self, **kw): self.kw = kw
def f(*a, **kw): return kw
for rnd in range(3):
    for n in (0, 1, 4, 5, 6, 9, 10, 11, 20, 21, 22, 40):
        d = {"k%d" % i: i for i in range(n)}
        e = {"e%d" % i: i for i in range(n // 2 + 1)}
        out.append((n, gs({**d}), gs({**d, **e}), gs({"x": 1, **d}), gs(dict(**d)), gs(dict(x=1, **d)),
                    gs(f(x=1, **d)), gs(f(**d, **e)), gs(C(**d).kw), gs(dict({**d}))))
        z = {}
        z.update(**d)
        y = {"q": 1}
        y.update(d, **e)
        out.append(("upd", n, gs(z), gs(y), list(y)[-1:]))
for o in out:
    print(o)
