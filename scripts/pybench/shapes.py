# Python loop shapes, the yardstick of the shared lowering (docs/60 §5) and of the op templates. Each
# shape times its own work with perf_counter and prints "name seconds result", so process start-up
# stays out of the numbers.
import sys
import time


def int_loop(n):
    s = 0
    for i in range(n):
        s = s + i * 2
    return s


def float_loop(n):
    x = 0.0
    for i in range(n):
        x = x * 0.5 + i
    return x


def augmented(n):
    s = 0
    x = 1.5
    for i in range(n):
        s += i
        s -= 1
        x += i
        x *= 0.5
    return s + x


def while_loop(n):
    i = 0
    t = 0
    while i < n:
        if i % 3 == 0:
            t = t + i
        i = i + 1
    return t


def add(a, b):
    return a + b


def calls(n):
    t = 0
    for i in range(n):
        t = add(t, i)
    return t


def fib(n):
    if n < 2:
        return n
    return fib(n - 1) + fib(n - 2)


def list_sum(xs):
    t = 0
    for x in xs:
        t = t + x
    return t


def mixed(n):
    t = 0.0
    for i in range(n):
        if i < n // 2:
            t = t + i
        else:
            t = t + i / 3
    return t


class Box:
    def __init__(self, v):
        self.v = v
        self.next = None

    def get(self):
        return self.v


def attr_get(n):
    b = Box(3)
    t = 0
    for i in range(n):
        t = t + b.v
    return t


def attr_set(n):
    b = Box(0)
    for i in range(n):
        b.v = i
    return b.v


def method_call(n):
    b = Box(2)
    t = 0
    for i in range(n):
        t = t + b.get()
    return t


def is_not_none(n):
    b = Box(1)
    t = 0
    for i in range(n):
        if b.next is not None:
            t = t + 1
        else:
            t = t + 2
    return t


def list_store(n):
    xs = [1.5, 2.5, 3.5, 4.5]
    for i in range(n):
        xs[i & 3] = xs[(i + 1) & 3] * 0.5 + 1.0
    return xs[0]


K = 3


def global_read(n):
    t = 0
    for i in range(n):
        t = t + K
    return t


SHAPES = [
    ("int_loop", int_loop, 3_000_000),
    ("float_loop", float_loop, 3_000_000),
    ("augmented", augmented, 2_000_000),
    ("while_loop", while_loop, 3_000_000),
    ("calls", calls, 1_000_000),
    ("fib", fib, 27),
    ("list_sum", list_sum, list(range(2_000_000))),
    ("mixed", mixed, 2_000_000),
    ("attr_get", attr_get, 2_000_000),
    ("attr_set", attr_set, 2_000_000),
    ("method_call", method_call, 1_000_000),
    ("is_not_none", is_not_none, 2_000_000),
    ("list_store", list_store, 2_000_000),
    ("global_read", global_read, 2_000_000),
]


def main():
    only = sys.argv[1:]
    for name, fn, arg in SHAPES:
        if only and name not in only:
            continue
        # Warm up past the native tier's hot-call threshold, so the timing is the steady state and
        # not the compile.
        small = arg[:1000] if isinstance(arg, list) else (15 if name == "fib" else arg // 1000)
        for _ in range(3):
            fn(small)
        t0 = time.perf_counter()
        r = fn(arg)
        dt = time.perf_counter() - t0
        print(name, f"{dt:.6f}", r)


main()
