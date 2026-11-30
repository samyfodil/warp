# Generators (pyperformance's generators and coroutine-free pipeline workloads): a tree walk with
# yield from, generator pipelines, generator expressions consumed by builtins, send().
import sys
import time


class Tree:
    def __init__(self, left, value, right):
        self.left = left
        self.value = value
        self.right = right

    def __iter__(self):
        if self.left:
            yield from self.left
        yield self.value
        if self.right:
            yield from self.right


def build(lo, hi):
    if lo >= hi:
        return None
    mid = (lo + hi) // 2
    return Tree(build(lo, mid), mid, build(mid + 1, hi))


def evens(it):
    for x in it:
        if x % 2 == 0:
            yield x


def squares(it):
    for x in it:
        yield x * x


def running_total():
    total = 0
    while True:
        x = yield total
        total += x


def bench(n):
    tree = build(0, 1000)
    acc = 0
    for _ in range(n):
        acc += sum(tree) & 0xFFFF
        acc += sum(squares(evens(range(2000)))) & 0xFFFF
        acc += max(x * 3 % 7 for x in range(2000))
        acc += len([x for x in (y + 1 for y in range(1000)) if x & 1])
        g = running_total()
        next(g)
        for i in range(500):
            last = g.send(i)
        acc += last & 0xFFFF
    return acc


if __name__ == "__main__":
    n = int(sys.argv[1]) if len(sys.argv) > 1 else 500
    t = time.perf_counter()
    r = bench(n)
    print("generators", round(time.perf_counter() - t, 4), r)
