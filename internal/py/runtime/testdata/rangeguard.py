import builtins
import sys


def f(x):
    return x + 1


def f2(x):
    return x * 10


def g(n):
    s = 0
    for i in range(n):
        s += f(i)
    return s


def h(n):
    s = 0
    for i in range(2, n):
        s += i
    return s


for _ in range(300):
    g(5)
    h(6)
print(g(5), h(6))

globals()["f"] = f2
print(g(5))
setattr(sys.modules[__name__], "f", f)
print(g(5))


def myrange(*a):
    return [100, 200]


globals()["range"] = myrange
print(h(6))
del globals()["range"]
print(h(6))

real = builtins.range
builtins.range = lambda *a: (7,)
print(h(6), g(3))
builtins.range = real
print(h(6), g(3))

calls = []


def f3(x):
    calls.append(x)
    if len(calls) == 3:
        globals()["f"] = f2
    return x


globals()["f"] = f3
print(g(6), calls)
globals()["f"] = f


class X:
    def __index__(self):
        return 3


class I(int):
    pass


def k(a, b):
    out = []
    for i in range(a, b):
        if i == 4:
            continue
        out.append(i)
        if i == 6:
            break
    else:
        out.append("done")
    return out


print(k(X(), 8), k(I(2), 5), k(1, I(3)))
for _ in range(300):
    k(1, 9)
print(k(1, 9), k(5, 5))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
