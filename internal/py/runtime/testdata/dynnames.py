import functools
import gc
import weakref


class C:
    def __init__(self, alpha=0, *, beta=1):
        self.alpha = alpha
        self.beta = beta


def name(*parts):
    return "".join(parts)


o = C(alpha=5, beta=6)
print(getattr(o, name("al", "pha")), getattr(o, name("be", "ta")))
setattr(o, name("gam", "ma"), 7)
print(o.gamma, hasattr(o, name("gam", "ma")), hasattr(o, name("del", "ta")))
delattr(o, name("gam", "ma"))
print(hasattr(o, "gamma"))
for n in (name("zz", "top"), name("al", "pha", "x"), name("gam", "ma")):
    try:
        getattr(o, n)
    except AttributeError as e:
        print("AttributeError:", e)
print(getattr(o, name("no", "pe"), "default"))
try:
    delattr(o, name("gam", "ma"))
except AttributeError as e:
    print("AttributeError:", e)


def kw(a, b=2, *, c=3, **rest):
    return a, b, c, sorted(rest.items())


for i in range(3):
    print(kw(i, b=i + 1, c=i + 2, d=i, e=-i))
print(dict(x=1, y=2), sorted([3, 1, 2], key=lambda v: -v, reverse=True))
print("a", "b", sep=name("-", "-"), end=name("!", "\n"))
p = functools.partial(kw, 1, c=9, z=0)
print(p(b=4), p(b=5, w=1), p.keywords)
try:
    kw(1, nosuch=2, c=1, b=3, a=4)
except TypeError as e:
    print("TypeError:", e)
try:
    C(alpha=1, gamma=2)
except TypeError as e:
    print("TypeError:", e)
try:
    int("5", bse=10)
except TypeError as e:
    print("TypeError:", e)
try:
    sorted([1], keyy=None)
except TypeError as e:
    print("TypeError:", e)

ns = {}
for i in range(50):
    exec(f"def f{i}(k{i}=0):\n    return k{i}\nr{i} = f{i}(k{i}={i})", ns)
print(sum(ns[f"r{i}"] for i in range(50)))

order = []


class D:
    def __init__(self, tag):
        self.tag = tag

    def __del__(self):
        order.append(self.tag)


def ring(n):
    first = D(name("d", "0"))
    prev = first
    for i in range(1, n):
        cur = D(name("d", str(i)))
        setattr(prev, name("nx", "t"), cur)
        prev = cur
    prev.nxt = first


refs = []
for k in range(3):
    ring(4)
    a = C(alpha=k)
    b = C(alpha=a)
    a.alpha = b
    refs.append(weakref.ref(a, lambda w, k=k: order.append(name("cb", str(k)))))
    del a, b
    gc.collect()
print(sorted(order))
print([r() for r in refs])
