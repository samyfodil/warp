import collections, enum, http
class A:
    def __new__(cls, x):
        o = super().__new__(cls)
        o.x = x
        return o
print(type(A.__dict__["__new__"]).__name__, A(3).x, type(A.__new__).__name__)
class B(A):
    pass
print(B(4).x, isinstance(B(1), A))
P = collections.namedtuple("P", "a b")
print(type(P.__dict__["__new__"]).__name__, P(1, 2))
print(http.HTTPStatus.OK, http.HTTPStatus(404).phrase)
class C:
    pass
C.__new__ = lambda cls: "made"
print(C(), type(C.__dict__["__new__"]).__name__)
T = type("T", (), {"__new__": lambda cls, v: v * 2})
print(T(21))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
