import weakref, gc
class C:
    def __init__(self): self.v = 3
    def __call__(self, *a, **k): return (a, k)
    def __len__(self): return 2
    def __getitem__(self, i): return i * 10
    def __add__(self, o): return ('add', o)
    def __radd__(self, o): return ('radd', o)
    def __lt__(self, o): return 'lt'
    def __iter__(self): return iter([1, 2])
    def __contains__(self, x): return x == 5
    def __bool__(self): return False
    def __neg__(self): return 'neg'
    def __index__(self): return 7
class N:
    pass
c = C(); p = weakref.proxy(c); q = weakref.proxy(c)
print(p is q, type(p), type(p).__mro__, isinstance(p, C), p.__class__)
print(p.v, p(1, x=2), len(p), p[4], p + 1, 1 + p, p < 3, list(p), 5 in p, bool(p), -p, [1, 2, 3, 4, 5, 6, 7, 8][p])
p.w = 9; print(c.w); del p.w; print(hasattr(c, 'w'))
try: hash(p)
except TypeError as e: print('TE', type(e).__name__)
r1 = weakref.ref(c); rc = weakref.ref(c, lambda r: None)
print(r1 is weakref.ref(c), rc is r1, weakref.getweakrefcount(c))
del rc; gc.collect()
print(weakref.getweakrefcount(c))
try:
    class X(weakref.ProxyType): pass
except TypeError as e: print(e)
try:
    class B(bool): pass
except TypeError as e: print(e)
try: weakref.ref(p)
except TypeError as e: print(e)
try: weakref.proxy(1)
except TypeError as e: print(e)
n = N(); pn = weakref.proxy(n); print(type(pn).__name__, callable(pn), callable(p))
l = []
pc = weakref.proxy(n, lambda x: l.append(x is pc))
print(repr(pn).startswith('<weakproxy at 0x'), ' to N at ' in repr(pn))
del n; gc.collect()
print(l)
try: pn.x
except ReferenceError as e: print('RE', e)
try: bool(pn)
except ReferenceError as e: print('RE', e)
print(' to NoneType at ' in repr(pn))
print(weakref.ProxyType.__module__, weakref.ProxyType.__name__, weakref.CallableProxyType.__qualname__)
class It:
    def __iter__(self): return self
    def __next__(self):
        raise StopIteration
i = It(); pi = weakref.proxy(i); print(next(pi, 'end'), list(pi))
nn = N()
try: next(weakref.proxy(nn))
except (TypeError, ReferenceError) as e: print(type(e).__name__, e)
x = [3, 1, 2]
class L(list): pass
lx = L(x); pl = weakref.proxy(lx); pl.append(0); print(sorted(pl), pl == [3, 1, 2, 0], pl * 2 == lx * 2)


# A numeric function, so the stress modes have native code to run.
def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
