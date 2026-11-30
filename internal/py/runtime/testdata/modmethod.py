# Method loads of a module's attributes (the receiver in the slot after the method's), in loops,
# while the module's dict changes and with the module's reference count watched.
import sys
import types

m = types.ModuleType("m")
exec("def g(x):\n    return x + 1\ndef h(x):\n    return x * 2\n", m.__dict__)


def run(mod, n):
    t = 0
    for i in range(n):
        t = mod.g(t)
    return t


before = sys.getrefcount(m)
print(run(m, 1000), sys.getrefcount(m) - before)
m.g = m.h
print(run(m, 10), sys.getrefcount(m) - before)
m.extra = 1
print(run(m, 10))
del m.g
try:
    run(m, 3)
except AttributeError as e:
    print("AttributeError", e)
m.g = lambda x: x - 1
print(run(m, 5), sys.getrefcount(m) - before)
m.__dict__["g"] = len
try:
    run(m, 2)
except TypeError as e:
    print("TypeError")


def temp(n):
    t = 0
    for i in range(n):
        t = types.ModuleType("t%d" % i).__name__
    return t


print(temp(100))


def mixed(objs, n):
    t = []
    for i in range(n):
        for o in objs:
            t.append(o.g(i))
    return t[-3:]


class C:
    def g(self, x):
        return -x


m.g = m.h
print(mixed([m, C(), m], 100), sys.getrefcount(m) - before)
import math
print(sum(math.floor(i / 3) for i in range(100)))
