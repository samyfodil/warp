# Comprehension- and container-heavy code: list, dict and set comprehensions, dict get/setdefault,
# sorting with key functions, tuple keys, slicing, zip and enumerate.
import sys
import time


def bench(n):
    acc = 0
    for r in range(n):
        xs = [(i * 7919 + r) % 1000 for i in range(1000)]
        sq = [x * x for x in xs if x % 3]
        idx = {x: i for i, x in enumerate(xs)}
        uniq = {x % 97 for x in xs}
        counts = {}
        for x in xs:
            counts[x % 10] = counts.get(x % 10, 0) + 1
        groups = {}
        for i, x in enumerate(xs):
            groups.setdefault(x % 7, []).append(i)
        pairs = sorted(zip(xs, range(1000)), key=lambda p: (p[0] % 13, -p[1]))
        grid = [[i * j for j in range(20)] for i in range(20)]
        flat = [v for row in grid for v in row if v & 1]
        acc += len(sq) + len(idx) + len(uniq) + counts[3] + len(groups[2]) + pairs[0][1] + sum(flat[:50])
        acc += sum(t[0] for t in pairs[:100]) + len(xs[::3])
    return acc


if __name__ == "__main__":
    n = int(sys.argv[1]) if len(sys.argv) > 1 else 1000
    t = time.perf_counter()
    r = bench(n)
    print("comprehensions", round(time.perf_counter() - t, 4), r)
