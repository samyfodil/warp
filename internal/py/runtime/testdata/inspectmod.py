def mix24(n):
    t = 0
    for i in range(n):
        t += i * 89 % 73
    return t


print(mix24(113))

def f(a, b=2, /, c=3, *args, d, e=5, **kw) -> int:
    x = 1
    return x
def g():
    yield 1
async def h():
    pass
names = ['__defaults__', '__kwdefaults__', '__annotations__', '__globals__', '__closure__', '__code__', '__name__', '__qualname__', '__module__', '__doc__', '__dict__']
for n in names:
    try:
        v = getattr(f, n)
        print(n, v if n not in ('__globals__', '__code__') else type(v).__name__)
    except AttributeError as e:
        print(n, 'MISSING')
c = f.__code__
for n in ['co_argcount', 'co_posonlyargcount', 'co_kwonlyargcount', 'co_varnames', 'co_flags', 'co_nlocals', 'co_name', 'co_filename', 'co_firstlineno', 'co_freevars', 'co_cellvars']:
    try:
        print(n, getattr(c, n) if n != "co_filename" else getattr(c, n).endswith("inspectmod.py"))
    except AttributeError:
        print(n, 'MISSING')
print(g.__code__.co_flags & 0x20, h.__code__.co_flags & 0x80)

import inspect, functools


def f(a, b: int = 2, /, c=3, *args: str, d, e: float = 5.0, **kw) -> bool:
    """Doc of f.

    More."""
    return True


class C:
    """Class doc."""
    def __init__(self, x, y=1):
        self.x = x

    def m(self, z, *, k=0):
        return z

    @staticmethod
    def s(q):
        pass

    @classmethod
    def cm(cls, r):
        pass


sig = inspect.signature(f)
print(sig)
print([(p.name, str(p.kind), p.default, p.annotation) for p in sig.parameters.values()])
print(sig.return_annotation, inspect.signature(C), inspect.signature(C(1).m), inspect.signature(C.s), inspect.signature(C.cm))
print(inspect.signature(functools.partial(f, 1, 2, d=4)))
b = sig.bind(1, 2, 3, 4, 5, d=6, z=7)
print(b.arguments, b.args, b.kwargs)
b2 = inspect.signature(C.m).bind(None, 1)
b2.apply_defaults()
print(b2)
try:
    sig.bind(1)
except TypeError as e:
    print('TypeError', e)
print(inspect.getdoc(f), inspect.getdoc(C), inspect.cleandoc('  a\n    b\n  c'))
print(inspect.isfunction(f), inspect.ismethod(C(1).m), inspect.isclass(C), inspect.isgeneratorfunction(f), inspect.isroutine(len))
print([n for n, v in inspect.getmembers(C, inspect.isfunction)])
print(inspect.getfullargspec(f))
print(inspect.getcallargs(f, 1, d=2))
print(inspect.getsource(C.m), end='')
print(inspect.getsourcelines(f)[1], inspect.unwrap(functools.wraps(f)(lambda: 0)) is f)
print(inspect.currentframe().f_code.co_name, inspect.stack()[0].function)
p = inspect.Parameter('x', inspect.Parameter.KEYWORD_ONLY, default=1)
print(p, repr(p), inspect.Signature([p]), inspect.Parameter.empty, sig.replace(return_annotation=inspect.Signature.empty))
async def co(): pass
def gen(): yield
print(inspect.iscoroutinefunction(co), inspect.isgeneratorfunction(gen), inspect.isabstract(C))

import functools
p = functools.partial(max, 1, key=abs)
print(p.func, p.args, p.keywords, type(p))
