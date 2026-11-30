class A:
    x = 1
print(sorted(A.__dict__))
print(type(A.__dict__["__dict__"]).__name__, type(A.__dict__["__weakref__"]).__name__, A.__dict__["__doc__"])
class B(A):
    pass
print(sorted(B.__dict__))
class C:
    __slots__ = ("a",)
print(sorted(C.__dict__))
class D:
    "doc"
print(sorted(D.__dict__), D.__doc__)
a = A()
print(A.__dict__["__dict__"].__get__(a), A.__dict__["__dict__"].__name__, A.__dict__["__dict__"].__objclass__ is A)
print(repr(A.__dict__["__dict__"]))
import weakref
for b in (object, int, str, bytes, tuple, list, dict, set, float, Exception, BaseException, type, bytearray, property, staticmethod, classmethod, OSError):
    C = type("C", (b,), {})
    print(b.__name__, [k for k in ("__dict__", "__weakref__") if k in C.__dict__])
class I(int):
    pass
for f in (lambda: weakref.ref(I(1)), lambda: weakref.ref(Exception()), lambda: type(weakref.ref(type("E", (Exception,), {})())).__name__,
          lambda: type("X", (OSError, UnicodeError), {}), lambda: type("X", (int, str), {}), lambda: type("X", (I, int), {}).__name__,
          lambda: type("X", (object,), {"__slots__": ("__dict__", "__dict__")}), lambda: type("X", (A,), {"__slots__": ("__dict__",)}),
          lambda: type("X", (A,), {"__slots__": ("__weakref__",)}), lambda: type("X", (I,), {"__slots__": ("__weakref__",)}),
          lambda: sorted(type("X", (C,), {"__slots__": ("b",)}).__dict__)):
    try:
        r = f()
        print(r if isinstance(r, str) or isinstance(r, list) else type(r).__name__)
    except TypeError as e:
        print("TypeError", e)
class S:
    __slots__ = ("a",)
class Dd:
    pass
print("S,D", [k for k in ("__dict__", "__weakref__") if k in type("X", (S, Dd), {}).__dict__])
print("D,S", [k for k in ("__dict__", "__weakref__") if k in type("X", (Dd, S), {}).__dict__])
a = A()
a.y = 2
g = A.__dict__["__dict__"]
print(g.__get__(a), g.__doc__, A.__dict__["__weakref__"].__doc__)
g.__set__(a, {"z": 3})
print(a.z, vars(a))
for f in (lambda: g.__set__(a, 5), lambda: (g.__delete__(a), vars(a))[1], lambda: A.__dict__["__weakref__"].__set__(a, 1), lambda: g.__get__(5)):
    try:
        f()
    except (TypeError, AttributeError) as e:
        print(type(e).__name__, e)
r = weakref.ref(a)
print(a.__weakref__ is r, A().__weakref__)

def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
