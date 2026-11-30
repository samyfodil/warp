# Module attribute loads and method loads through the cache (PyICModule), with the module's dict
# rebound, grown, shrunk and read through other receivers at the same sites; math.floor, ceil and
# trunc on exact floats and on everything else.
import math
import types

m = types.ModuleType("m")
m.X = 1
m.f = lambda x: x + 1


def get(o, n):
    t = 0
    for i in range(n):
        t = t + o.X
    return t


def call(o, n):
    t = 0
    for i in range(n):
        t = t + o.f(i)
    return t


print(get(m, 50), call(m, 50))
m.X = 5
m.f = lambda x: 2 * x
print(get(m, 50), call(m, 50))
for i in range(30):
    setattr(m, "y%d" % i, i)
print(get(m, 50), call(m, 50))


class O:
    X = 3

    def f(self, x):
        return -x


print(get(O(), 50), call(O(), 50), get(m, 5), call(m, 5))
del m.X
try:
    get(m, 3)
except AttributeError as e:
    print("AttributeError", e)
m.__dict__["X"] = 9
print(get(m, 3))
m.__getattr__ = lambda name: 7
del m.X
print(get(m, 3))
m.__dict__.clear()
try:
    call(m, 1)
except AttributeError as e:
    print("AttributeError", e)
print(call(types.SimpleNamespace(f=abs), 4), get(types.SimpleNamespace(X=2), 4))


def rounds(n):
    out = []
    for i in range(n):
        out.append((math.floor(i / 3), math.ceil(i / 3), math.trunc(-i / 3)))
    return out


print(rounds(8))


class F(float):
    def __floor__(self):
        return "floor"

    def __ceil__(self):
        return "ceil"


class G:
    def __floor__(self):
        return 11

    def __trunc__(self):
        return 12

    def __float__(self):
        return 2.5


print(math.floor(F(1.5)), math.ceil(F(1.5)), math.trunc(F(1.5)))
print(math.floor(G()), math.trunc(G()), math.ceil(G()))
print(math.floor(True), math.ceil(-0.5), math.trunc(2.9), math.floor(-2.5), math.floor(1e300) > 0)
print(type(math.floor(2.0)).__name__, math.floor(2**70 + 0.0))
for v in (float("nan"), float("inf"), -float("inf")):
    for fn in (math.floor, math.ceil, math.trunc):
        try:
            fn(v)
        except (ValueError, OverflowError) as e:
            print(fn.__name__, type(e).__name__, e)
try:
    math.floor("x")
except TypeError as e:
    print("TypeError", e)
mm = types.ModuleType("mm")
for spec in (types.SimpleNamespace(_initializing=True), types.SimpleNamespace(_initializing=False, _uninitialized_submodules=["zz"]), types.SimpleNamespace(_uninitialized_submodules=["other"]), 3, None):
    mm.__spec__ = spec
    try:
        mm.zz
    except AttributeError as e:
        print(e)
mm.__name__ = 5
try:
    mm.zz
except AttributeError as e:
    print(e)
