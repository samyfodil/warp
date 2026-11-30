def gen(n):
    for i in range(n):
        yield i * 2

def uses_gen(n):
    return sum(gen(n))

def counter():
    c = 0
    def inc(d=1):
        nonlocal c
        c += d
        return c
    return inc

inc = counter()
print([inc() for _ in range(3)], inc(10))

def defaults(a, b=[], c=None, *, k=3):
    b.append(a)
    return a, list(b), c, k
print(defaults(1), defaults(2), defaults(3, c=9, k=4))

def kw(**kw):
    return sorted(kw.items())
def va(*a):
    return a
def mix(a, b, *args, c=7, **kwargs):
    return a, b, args, c, sorted(kwargs.items())
print(kw(x=1, y=2), va(), va(1, 2, 3), mix(1, 2), mix(1, 2, 3, 4, c=5, z=6))

class Obj:
    def __init__(self, v):
        self.v = v
    def add(self, o):
        return Obj(self.v + o.v)
    def __call__(self, x):
        return self.v + x
    @property
    def double(self):
        return self.v * 2
    @classmethod
    def make(cls, v):
        return cls(v)
    @staticmethod
    def sq(x):
        return x * x
    def __add__(self, o):
        return self.add(o)
    def __repr__(self):
        return "Obj(%d)" % self.v

o = Obj.make(3)
print(o.add(Obj(4)), o(10), o.double, Obj.sq(5), o + o + o)

def lam_test():
    f = lambda x, y=2: x * y
    g = lambda *a: len(a)
    return f(3), f(3, 4), g(1, 2, 3), (lambda: (lambda: 5)())()
print(lam_test())

def deco(fn):
    def wrapper(*a, **k):
        return ("w", fn(*a, **k))
    return wrapper
@deco
def decorated(x, y=1):
    return x + y
print(decorated(1), decorated(1, y=5))

def make_adders():
    return [lambda x, i=i: x + i for i in range(5)]
print([f(10) for f in make_adders()])

def arity_error():
    def two(a, b): return a
    out = []
    for args in ((), (1,), (1, 2, 3)):
        try:
            two(*args)
        except TypeError as ex:
            out.append(str(ex).split("(")[0] if False else "TypeError")
    try:
        two(1, c=3)
    except TypeError:
        out.append("kw")
    return out
print(arity_error())

import functools
@functools.lru_cache(maxsize=None)
def memo_fib(n):
    return n if n < 2 else memo_fib(n - 1) + memo_fib(n - 2)
print(memo_fib(60))
print(functools.reduce(lambda a, b: a + b, range(100)))
print(list(map(lambda x: x * x, range(6))), sorted(range(6), key=lambda x: -x))

def gen_calls(n):
    def helper(x): return x + 1
    for i in range(n):
        yield helper(i)
print(list(gen_calls(5)), uses_gen(10))

async def co(x):
    return x + 1
def run_co():
    c = co(4)
    try:
        c.send(None)
    except StopIteration as ex:
        return ex.value
print(run_co())

def rec_gen(n):
    if n:
        yield n
        yield from rec_gen(n - 1)
print(list(rec_gen(6)))

def tail(a, b, c, d, e, f):
    return (f, e, d, c, b, a)
def call_with_expansions():
    t = (1, 2, 3)
    return tail(*t, *t), tail(0, *t, 4, 5), tail(**dict(a=1, b=2, c=3, d=4, e=5, f=6))
print(call_with_expansions())

class Meta(type):
    def __call__(cls, *a):
        return ("meta", super().__call__(*a))
class WithMeta(metaclass=Meta):
    def __init__(self, x): self.x = x
print(WithMeta(3)[0], WithMeta(3)[1].x)

def rebind_global():
    global target
    def target(): return 1
    r1 = target()
    def target(): return 2
    return r1, target()
print(rebind_global())

def swap_fn():
    def f(): return 1
    outs = []
    for i in range(4):
        outs.append(f())
        if i == 1:
            def f(): return 100
    return outs
print(swap_fn())

def code_replace():
    def f(x): return x + 1
    def g(x): return x + 100
    outs = []
    for i in range(4):
        outs.append(f(i))
        if i == 1:
            f.__code__ = g.__code__
    return outs
print(code_replace())

def defaults_mutate():
    def f(x=1): return x
    outs = [f()]
    f.__defaults__ = (9,)
    outs.append(f())
    return outs
print(defaults_mutate())

def closure_cell():
    x = 1
    def f(): return x
    outs = [f()]
    x = 2
    outs.append(f())
    return outs
print(closure_cell())
