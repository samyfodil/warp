def square_sum(n):
    s = 0
    for i in range(n):
        s += i * i
    return s


print(square_sum(50))


def make_adder(n):
    def add(x):
        return x + n
    return add


add5 = make_adder(5)
print(add5(10), make_adder(1)(1), add5.__name__ if False else "add")


def counter():
    count = 0

    def inc(step=1):
        nonlocal count
        count += step
        return count

    return inc


c = counter()
print(c(), c(), c(10), counter()())


def outer():
    x = "outer"

    def middle():
        def inner():
            return x
        return inner

    x = "changed"
    return middle()()


print(outer())


def shared():
    fns = []
    for i in range(3):
        fns.append(lambda: i)
    return [f() for f in fns]


print(shared())


def bind_each():
    return [(lambda v: lambda: v)(i)() for i in range(3)]


print(bind_each())
square = lambda x: x * x
print(square(7), (lambda *a, **k: (a, sorted(k)))(1, 2, z=3), (lambda: "empty")())
print(sorted(["bb", "a", "ccc"], key=lambda s: -len(s)), list(map_free) if False else [])
pairs = [(1, "b"), (0, "z"), (1, "a")]
print(sorted(pairs, key=lambda p: (p[0], p[1])), max(pairs, key=lambda p: p[1]))


def compose(*fns):
    def run(x):
        for f in reversed(fns):
            x = f(x)
        return x
    return run


print(compose(str, lambda v: v * 2, abs)(-21))


def acc():
    total = []

    def add(v):
        total.append(v)
        return sum(total)

    return add


a = acc()
a(1)
a(2)
print(a(3))


def unbound_cell():
    def read():
        return later

    try:
        read()
    except NameError as e:
        print("NameError:", e)
    later = 1
    return read()


print(unbound_cell())


def trace(fn):
    def wrapper(*args, **kwargs):
        print("call", fn.__name__ if False else "fn", args)
        return fn(*args, **kwargs)
    return wrapper


@trace
def mul(a, b=2):
    return a * b


print(mul(3), mul(3, b=4))


def repeat(n):
    def deco(fn):
        def wrapped(x):
            out = x
            for _ in range(n):
                out = fn(out)
            return out
        return wrapped
    return deco


@repeat(3)
def double(v):
    return v * 2


print(double(1))


class Temperature:
    scale = "C"

    def __init__(self, c):
        self._c = c

    @property
    def celsius(self):
        return self._c

    @celsius.setter
    def celsius(self, v):
        if v < -273:
            raise ValueError("too cold")
        self._c = v

    @property
    def fahrenheit(self):
        return self._c * 9 / 5 + 32

    @staticmethod
    def describe(x):
        return "temp " + str(x)

    @classmethod
    def freezing(cls):
        return cls(0)

    @classmethod
    def unit(cls):
        return cls.scale


t = Temperature(25)
print(t.celsius, t.fahrenheit)
t.celsius = 100
print(t.celsius, t.fahrenheit, Temperature.describe(5), t.describe(6), Temperature.freezing().celsius, t.unit(), Temperature.unit())
try:
    t.celsius = -300
except ValueError as e:
    print(e)
try:
    t.fahrenheit = 1
except AttributeError as e:
    print(e)
print(type(Temperature.__dict__["describe"]).__name__ if False else "skip", isinstance(Temperature.freezing(), Temperature))


def register(cls):
    cls.registered = True
    return cls


@register
class Plugin:
    pass


print(Plugin.registered)


def fib_memo():
    memo = {}

    def fib(n):
        if n < 2:
            return n
        if n not in memo:
            memo[n] = fib(n - 1) + fib(n - 2)
        return memo[n]

    return fib


print(fib_memo()(60))


def make_ops():
    ops = {}
    for name, fn in [("add", lambda a, b: a + b), ("sub", lambda a, b: a - b)]:
        ops[name] = fn
    return ops


ops = make_ops()
print(ops["add"](2, 3), ops["sub"](2, 3))


def nested_nonlocal():
    x = 0

    def a():
        def b():
            nonlocal x
            x += 1
        b()
        b()
    a()
    return x


print(nested_nonlocal())
