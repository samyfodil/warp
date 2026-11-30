class P:
    def __init__(self, v):
        self.v = v

    def get(self):
        return self.v

    def add(self, k):
        self.v = self.v + k
        return self

    @property
    def twice(self):
        return self.v * 2


class Q(P):
    def get(self):
        return super().get() + 100


class Lazy:
    def __getattr__(self, name):
        return len(name)


class Box:
    def __init__(self):
        self.d = {}

    def __getitem__(self, k):
        return self.d.get(k, -1)

    def __setitem__(self, k, v):
        self.d[k] = v * 10

    def __contains__(self, k):
        return k in self.d


def methods(n):
    p = P(1)
    t = 0
    for i in range(n):
        t += p.get()
        p.add(1)
    return t, p.v, p.twice


def attrs(n):
    p = P(0)
    for i in range(n):
        p.v = p.v + i
        p.w = i
    del p.w
    return p.v, hasattr(p, "w")


def items(n):
    xs = [0] * 10
    d = {}
    for i in range(n):
        xs[i % 10] = xs[i % 10] + i
        d[i % 7] = d.get(i % 7, 0) + 1
    del d[0]
    return xs, sorted(d.items())


def builds(n):
    out = []
    for i in range(n):
        if i % 3 == 0 and i not in (3, 6):
            out.append(i)
    return out[:5], len(out), 9 in out, out[-1] is out[-1]


def protocols(n):
    b = Box()
    lz = Lazy()
    q = Q(5)
    s = 0
    for i in range(n):
        b[i] = i
        s += b[i] + b[i + 1000] + (1 if i in b else 0) + lz.abc + q.get()
    p = P(3)
    p.f = lambda x: x + 1
    return s, p.f(41), p.get is p.get, None is None


def errors():
    out = []
    p = P(1)
    for f in (lambda: p.missing, lambda: [1][5], lambda: {}["k"], lambda: P.get(), lambda: setattr(1, "x", 2)):
        try:
            f()
        except Exception as e:
            out.append(type(e).__name__)
    return out


for r in range(3):
    print(methods(2000), attrs(2000), items(2000))
    print(builds(3000), protocols(500))
print(errors())
