def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
import typing
print("imported")
from typing import TypeVar, Generic, List, Optional, Union, Callable, Any
T = TypeVar("T")
print(repr(T), Optional[int], Union[int, str], List[int], Callable[[int], str])
class G(Generic[T]): pass
print(G[int], G.__parameters__)
def f[X](a: X) -> X: return a
print(f.__type_params__, f(3))
class C[K](list):
    def m[U](self, a: K, b: U) -> U: return b
print(C.__type_params__, C.__bases__, C.__orig_bases__, C.m.__qualname__, C.m.__type_params__, C.__parameters__)
type A[K] = dict[K, int]
print(A, type(A), A.__value__, A.__type_params__, A[str], A.__name__, A.__module__)
class D:
    X = int
    def g[T: X](self): ...
    type Al = X
print(D.g.__type_params__[0].__bound__, D.Al.__value__)

import typing
def deco(f):
    f.decorated = True
    return f
@deco
def g[T: (int, str), *Ts, **P](x: T = 3, *a: *Ts, **k: P.kwargs) -> T:
    return x
print(g(), g.decorated, g.__type_params__, g.__type_params__[0].__constraints__, g.__qualname__, g.__defaults__)
tp = g.__type_params__
print(type(tp[1]).__name__, type(tp[2]).__name__, tp[2].args, list(tp[1]))
class Outer:
    class Inner[T]:
        def __init__(self, v: T): self.v = v
    def method[__U](self, u: __U) -> __U: return u
print(Outer.Inner[int](5).v, Outer.Inner.__qualname__, Outer.method.__type_params__, Outer().method(7))
def outer():
    type Local[V] = list[V]
    return Local
L = outer()
print(L, L.__value__, L[int], L.__type_params__)
