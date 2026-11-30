def mix(n):
    t = 0
    for i in range(n):
        t += i * 41 % 23
    return t


print(mix(90))
import sys, builtins
class Meta(type):
    @classmethod
    def __prepare__(mcls, name, bases, **kw):
        print('prepare', name, kw)
        class NS(dict):
            def __setitem__(self, k, v):
                print('set', k)
                super().__setitem__(k, v)
            def __getitem__(self, k):
                return super().__getitem__(k)
        d = NS()
        d['injected'] = 7
        return d
    def __new__(mcls, name, bases, ns, **kw):
        print('new', type(ns).__name__, sorted(k for k in ns if not k.startswith('__')))
        return super().__new__(mcls, name, bases, dict(ns))
class A(metaclass=Meta, flag=1):
    x = injected + 1
    def m(self):
        return __class__
    y = x * 2
print(A.x, A.y, A().m() is A)
def outer():
    v = 10
    class B:
        w = v + 1
        v2 = v
    return B
print(outer().w, outer().v2)
def outer2():
    v = 1
    class C:
        v = 5
        z = v
    return C, v
c, v = outer2()
print(c.z, v)
class D:
    print(sorted(locals()))
    q = 1
    del q
    print('q' in locals())
print(D.__module__, D.__qualname__)
class E:
    xs = [1, 2]
    ys = [x * 2 for x in xs]
print(E.ys)
class F:
    t = 3
    try:
        zs = [t for _ in range(2)]
    except NameError as e:
        print('NameError', e)
def body():
    x = 1
    def m(self):
        return 'm'
C = builtins.__build_class__(body, 'C')
print(C.__name__, C.x if hasattr(C, 'x') else 'nox', C().m() if hasattr(C, 'm') else 'nom')
class Base:
    def __init_subclass__(cls, **kw):
        print('init_subclass', cls.__name__, kw)
D = builtins.__build_class__(lambda: None, 'D', Base, b=2, a=1)
print(D.__mro__[1].__name__)
class NoCell(type):
    def __new__(mcls, name, bases, ns):
        ns.pop('__classcell__', None)
        return super().__new__(mcls, name, bases, ns)
try:
    class Bad(metaclass=NoCell):
        def m(self):
            return __class__
except RuntimeError as e:
    print('RuntimeError', e)
class BadPrep(type):
    @classmethod
    def __prepare__(m, n, b):
        return 5
try:
    class P(metaclass=BadPrep):
        pass
except TypeError as e:
    print('TypeError', e)
class G[T]:
    'gdoc'
    X = int
    def g[U: X](self): ...
print(G.__type_params__, G.g.__type_params__[0].__bound__, G.__doc__)
