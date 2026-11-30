# Function calls: recursion, positional, keyword and default arguments, *args, closures, bound
# methods and builtins (pyperformance's call_simple / call_method shapes).
import sys
import time


def fib(n):
    return n if n < 2 else fib(n - 1) + fib(n - 2)


def kw(a, b=2, *, c=3):
    return a + b + c


def star(*args):
    return len(args)


def make_adder(k):
    def add(x):
        return x + k
    return add


class Counter:
    def __init__(self):
        self.n = 0

    def bump(self, by=1):
        self.n += by
        return self.n


def bench(n):
    acc = 0
    add5 = make_adder(5)
    c = Counter()
    bump = c.bump
    for i in range(n):
        acc += kw(i) + kw(i, 1) + kw(i, c=1) + star(i, i, i)
        acc += add5(i) + bump() + c.bump(2)
        acc += abs(-i) + min(i, 3) + len("abc")
    return acc + fib(25)


if __name__ == "__main__":
    n = int(sys.argv[1]) if len(sys.argv) > 1 else 600000
    t = time.perf_counter()
    r = bench(n)
    print("calls", round(time.perf_counter() - t, 4), r)
