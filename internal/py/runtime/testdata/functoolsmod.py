def mix6(n):
    t = 0
    for i in range(n):
        t += i * 13 % 10
    return t


print(mix6(50))
import functools
from functools import cached_property, lru_cache, partial, partialmethod, reduce, singledispatch, wraps


def logged(func):
    @wraps(func)
    def wrapper(*args, **kwargs):
        "wrapper doc"
        return func(*args, **kwargs)
    return wrapper


@logged
def add(a, b):
    "Add things."
    return a + b


print(add(2, 3), add.__name__, add.__doc__, add.__qualname__, add.__wrapped__(1, 1), add.__module__)


@functools.wraps(print)
def g():
    pass


print(g.__name__)


@lru_cache(maxsize=None)
def fib(n):
    return n if n < 2 else fib(n - 1) + fib(n - 2)


print(fib(60), fib.cache_info(), fib.__name__, fib.__wrapped__(10))
fib.cache_clear()
print(fib.cache_info())


@lru_cache(maxsize=2)
def sq(x):
    return x * x


for v in [1, 2, 1, 3, 1, 2]:
    sq(v)
print(sq.cache_info())


class Data:
    def __init__(self, n):
        self.n = n

    @cached_property
    def total(self):
        print("computing")
        return sum(range(self.n))


d = Data(10)
print(d.total, d.total, "total" in d.__dict__, type(Data.total).__name__)


class Cell:
    def set_state(self, state):
        self.state = state

    set_alive = partialmethod(set_state, True)


c = Cell()
c.set_alive()
print(c.state)


@singledispatch
def describe(x):
    return "object"


@describe.register(int)
def _(x):
    return "int"


@describe.register(list)
def _(x):
    return "list of " + str(len(x))


print(describe(1), describe([1, 2]), describe("s"), describe(True))
print(reduce(lambda a, b: a * b, range(1, 6)), partial(pow, 2)(10), functools.WRAPPER_ASSIGNMENTS)
