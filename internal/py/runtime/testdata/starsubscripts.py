# Starred expressions in subscripts (PEP 646): a[*b] and a[1, *b] index with a tuple, Generic[*Ts] and
# tuple[int, *Ts]; and a generic alias shows an argument with __origin__ and __args__ by its repr.
from typing import Generic, TypeVarTuple, Unpack
class K:
    def __getitem__(self, k):
        return k
k = K()
a = (1, 2)
print(k[*a])
print(k[0, *a])
print(k[*a, 3, *a])
print(k[*a, 1:2])
print(k[*()])
Ts = TypeVarTuple("Ts")
class C(Generic[*Ts]):
    pass
print(C.__parameters__)
print(C[int, str])
print(tuple[int, *Ts])
print(tuple[*tuple[int, str]])
def f(*args: *Ts): pass
print(f.__annotations__)
print(repr(k[*a,]))
for src in ["x[*a] = 1", "del x[*a]", "x[a, *b, c:d]"]:
    try:
        compile(src, "<s>", "exec")
        print("ok", src)
    except SyntaxError as e:
        print("SyntaxError", src, e.msg)
import typing
print(list[typing.List[int]], dict[str, typing.Unpack[Ts]], tuple[int, ...], list[[int, str]] if False else None)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
