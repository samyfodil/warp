# Multiplication by constants and variables at the small-int edges: the speculative copy tests a
# constant factor's partner against a bound that depends on the constant (docs/60).
EDGES = [0, 1, -1, 3, 2**30 - 1, -(2**30), 2**30, 2**31, 2**59, -(2**60), 2**60 - 1, 2**61, 2**62 - 1, -(2**62)]


def by_constants(xs):
    out = []
    for x in xs:
        out.append((x * 0, x * 1, x * -1, x * 2, x * -2, x * 3, x * 7, x * 1024, x * -(2**31), x * (2**40)))
        out.append((0 * x, 1 * x, -1 * x, 2 * x, -3 * x))
    return out


def by_variables(xs):
    out = []
    for x in xs:
        for y in xs:
            out.append(x * y)
    return out


def scaled(n):
    s = 0
    for i in range(n):
        s = s + i * 2
        s = s * 1
    return s


# Counted loops keep the products in the speculative copy until one leaves the range.
def doubling(n):
    x = 3
    for i in range(n):
        x = x * 2
    return x


def tripling_down(n):
    x = 5
    for i in range(n):
        x = x * -3
    return x


def flip(n):
    x = -2305843009213693952
    for i in range(n):
        x = x * 2
        x = x * -1
    return x


def kilo(n):
    x = -7
    for i in range(n):
        x = 1024 * x
    return x


def wide(n):
    x = 9
    for i in range(n):
        x = x * -2147483648
    return x


def squares(n):
    x = 3
    for i in range(n):
        x = x * x
    return x


def near_root(n):
    x = 3037000500
    y = 3037000500
    for i in range(n):
        y = x * y
        y = y - 1
    return y


for _ in range(3):
    a = by_constants(EDGES)
    b = by_variables(EDGES)
    c = scaled(1000)
    d = [doubling(n) for n in (0, 59, 60, 61, 62, 70)]
    e = [tripling_down(n) for n in (37, 38, 39, 40)]
    f = [flip(n) for n in (0, 1, 2)]
    g = [kilo(n) for n in (5, 6, 7)]
    h = [wide(n) for n in (1, 2, 3)]
    k = [squares(n) for n in (3, 4, 5, 6, 7)]
    m = [near_root(n) for n in (1, 2)]
print(a)
print(b)
print(c, d, e, f, g, h, k, m)
# A product that left the small-int range must be a real big int to everything after it.
for r in d + e + f + g + h + k + m:
    print(r + r, r - 1, r > 2**62 - 1, r < -(2**62), r == r + 0, r % 1000003, -r)
