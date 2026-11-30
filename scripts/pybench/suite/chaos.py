# A chaos game (after pyperformance's chaos workload): an iterated function system over a vector
# class with operator dunders, a deterministic random generator, and a pixel grid of lists.
import sys
import time


class Vec:
    def __init__(self, x, y):
        self.x = x
        self.y = y

    def __add__(self, o):
        return Vec(self.x + o.x, self.y + o.y)

    def __sub__(self, o):
        return Vec(self.x - o.x, self.y - o.y)

    def __mul__(self, k):
        return Vec(self.x * k, self.y * k)

    def linear(self, m):
        return Vec(m[0] * self.x + m[1] * self.y + m[4], m[2] * self.x + m[3] * self.y + m[5])

    def __repr__(self):
        return "Vec(%r, %r)" % (self.x, self.y)


class Lcg:
    def __init__(self, seed):
        self.state = seed

    def next(self):
        self.state = (self.state * 1103515245 + 12345) & 0x7FFFFFFF
        return self.state

    def random(self):
        return self.next() / 2147483648.0


MAPS = [
    ((0.0, 0.0, 0.0, 0.16, 0.0, 0.0), 0.01),
    ((0.85, 0.04, -0.04, 0.85, 0.0, 1.6), 0.86),
    ((0.2, -0.26, 0.23, 0.22, 0.0, 1.6), 0.93),
    ((-0.15, 0.28, 0.26, 0.24, 0.0, 0.44), 1.0),
]


def choose(rng):
    u = rng.random()
    for m, cum in MAPS:
        if u < cum:
            return m
    return MAPS[-1][0]


def chaos(n, w, h):
    rng = Lcg(42)
    grid = [[0] * w for _ in range(h)]
    p = Vec(0.0, 0.0)
    lo, hi = Vec(-2.2, 0.0), Vec(2.7, 10.0)
    span = hi - lo
    for i in range(n):
        p = p.linear(choose(rng))
        if i < 20:
            continue
        q = p - lo
        x = int(q.x / span.x * (w - 1))
        y = int(q.y / span.y * (h - 1))
        if 0 <= x < w and 0 <= y < h:
            grid[y][x] += 1
    lit = sum(1 for row in grid for c in row if c)
    centre = p * 0.5 + Vec(1.0, 1.0)
    return "%d/%.6f" % (lit, centre.x + centre.y)


def bench(n):
    return chaos(n, 256, 256)


if __name__ == "__main__":
    n = int(sys.argv[1]) if len(sys.argv) > 1 else 500000
    t = time.perf_counter()
    r = bench(n)
    print("chaos", round(time.perf_counter() - t, 4), r)
