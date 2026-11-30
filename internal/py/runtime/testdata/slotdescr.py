def mix(n):
    t = 0
    for i in range(n):
        t += i * 31 % 17
    return t


print(mix(64))
class A:
    __slots__=('a','__dict__')
x=A(); x.a=1; x.b=2; print(x.__dict__, A.a, type(A.a).__name__, A.__dict__['a'].__name__, A.a.__objclass__)
y=A()
try: y.a
except AttributeError as e: print(repr(e))
try: del y.a
except AttributeError as e: print(repr(e))
class B(A):
    __slots__=('a',)
z=B(); z.a=5
print(B.a.__get__(z), A.a.__get__(None, A) is A.a)
x.__dict__ = {'q': 9}; print(x.a, x.q, x.__dict__)
print(repr(A.a))
try: A.a.__set__(1, 2)
except TypeError as e: print(e)
class C:
    __slots__ = ['p']
    def __init__(s): s.p = 3
c=C(); print(c.p); print('p' in dir(c), hasattr(c,'__dict__'))
import copy
print(copy.copy(c).p)
try:
    class D:
        __slots__=('x',)
        x = 1
except ValueError as e: print(e)
class F:
    __slots__=('__priv',)
    def s(self): self.__priv=1; return self.__priv
print(F().s(), list(F.__dict__.keys())[:3])
from _threading_local import local
l = local(); l.x = 1; print(l.x)
class K:
    __cv = 1
    def m(self, __p=2, **kw):
        __loc = 3
        def inner(): return __loc
        return (self.__cv, __p, inner(), kw, sorted(locals()))
    def kwcall(self): return self.m(__q=5)
    import os as __os
    def __f(self): pass
print(K().m(), sorted(k for k in K.__dict__ if not k.startswith('__')), K().kwcall()[3], K._K__f.__name__, K._K__f.__qualname__)
class __A__:
    def f(self): self.__z = 1; return self.__dict__
print(__A__().f())
x = 5
print(f"{x=}")
class G:
    def g(self):
        self.__h = 4
        return f"{self.__h=}"
print(G().g())
