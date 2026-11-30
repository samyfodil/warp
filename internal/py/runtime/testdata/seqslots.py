from array import array as A
from collections import deque


def err(f, *a):
    try:
        return f(*a)
    except Exception as e:
        return "%s: %s" % (type(e).__name__, e)


class R:
    def __radd__(self, o):
        return ("radd", type(o).__name__)

    def __rmul__(self, o):
        return ("rmul", type(o).__name__)

    def __mul__(self, o):
        return ("mul", type(o).__name__)

    def __index__(self):
        return 2


class N:
    pass


for s in (A("i", [1]), deque([1])):
    print(type(s).__name__, s + R() if False else err(lambda: s + R()), err(lambda: s * R()), err(lambda: R() * s), err(lambda: s * N()), err(lambda: N() * s))
    print(err(lambda: s * 1.5), err(lambda: 1.5 * s), err(lambda: s * s), err(s.__mul__, 1.5), err(s.__rmul__, "x"), err(s.__imul__, None), err(s.__mul__, 2**70))
    t = s.__copy__()
    t *= 2
    print(t, err(lambda: t.__iadd__(1)))
    u = s.__copy__()
    u += R()
    print(u)
    v = s.__copy__()
    v *= R()
    print(v)
    w = s.__copy__()
    print(err(lambda: w.__imul__(1.5)))

    def imul():
        x = s.__copy__()
        x *= 1.5
    print(err(imul), err(lambda: [1] + s), err(lambda: s + 1), err(lambda: True * s))
print(deque([1]) + deque([2]), err(lambda: deque([1]) + [2]), err(lambda: [2] + deque([1])))


class I:
    def __index__(self):
        return 2


print([1] * I(), I() * "ab", err(lambda: [1] * deque()), err(lambda: deque() * [1]), err(lambda: "a" * A("i")), err(lambda: A("i") * "a"), b"x" * I(), err(lambda: [1] * N()), err(lambda: N() * (1,)))
print(err(lambda: [1] * 2**70), err(lambda: [1] * I() * 1.5))
print(err(lambda: [1, 2] * 2**62), err(lambda: "ab" * 2**62), err(lambda: b"ab" * 2**62), err(lambda: (1,) * -2**70), err(lambda: 2**70 * "a"), err(lambda: bytearray(b"a") * 2**70))
print(err(lambda: "" * 2**62), err(lambda: [] * 2**62), err(lambda: "é" * -2**62), err(lambda: [1] * 2**62), err(lambda: (1,) * 2**40), err(lambda: "ab" * 2**40), err(lambda: bytearray(b"ab") * 2**62))


def asum(a):
    s = 0
    for i in range(len(a)):
        s += a[i]
    return s


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


import array as _array
print(asum(_array.array("i", range(10))), triangle(10))
