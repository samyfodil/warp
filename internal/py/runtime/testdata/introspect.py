"""Doc."""


def cube_sum(n):
    s = 0
    for i in range(n):
        s += i * i * i
    return s


print(cube_sum(30))
counter = 1
g = globals()
print(type(g).__name__, isinstance(g, dict), g["counter"], "counter" in g, "nope" in g, g.get("nope", "dflt"), g["__name__"], g["__doc__"])
g["counter"] = 5
print(counter)
g["fresh"] = 10
print(g["fresh"], g.get("fresh"), "fresh" in g, g.pop("fresh"), "fresh" in g)
g.update({"counter": 7})
print(counter, g.setdefault("counter", 0), g.setdefault("made", 3), made)
del g["made"]
try:
    print(made)
except NameError as e:
    print("NameError:", e)
try:
    g["missing"]
except KeyError as e:
    print("KeyError:", e)
print([k for k in g if not k.startswith("__")][:4], sorted(k for k in g.keys() if k in ("counter", "g", "cube_sum")))


def f(a, b=2, *args, **kw):
    c = a + b
    inner = 1

    def nested():
        return c
    return sorted(locals().items(), key=lambda kv: kv[0] if kv[0] != "nested" else "z")


print([(k, v) for k, v in f(1, 3, 9, x=1) if k != "nested"])


def g2():
    x = 1
    y = [2]
    d = locals()
    d["x"] = 99
    return x, sorted(d), vars() == locals(), sorted(dir())


print(g2())
print(locals() is globals() or locals() == globals(), sorted(vars()) == sorted(globals()))


class A:
    cls_attr = 1

    def m(self):
        pass


a = A()
a.inst = 2
print([n for n in dir(a) if not n.startswith("__")], [n for n in dir(A) if not n.startswith("_")], "__init__" in dir(a))
print([n for n in dir([]) if not n.startswith("_")], "upper" in dir(""), "keys" in dir({}))
import math

print("pi" in dir(math), "sqrt" in dir(math), vars(math) is not None)


class WithDir:
    def __dir__(self):
        return ["zeta", "alpha"]


print(dir(WithDir()), "counter" in dir())
