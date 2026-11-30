# Integer and float arithmetic at the small-int edges, where the native tier's speculative copy hands
# over to its generic copy (docs/60), and float conversion of large ints.
EDGES = [0, 1, -1, 7, -7, 2**31, -(2**31), 2**53 + 1, 12345678901, 2**62 - 1, -(2**62), 2**62, 2**100]


def ints(xs):
    out = []
    for x in xs:
        for y in xs:
            out.append((x + y, x - y, x * y, -x))
            if y != 0:
                out.append((x // y, x % y, x / y))
    return out


def floats(xs, f):
    out = []
    for x in xs:
        out.append((x + f, f * x, x - f, x < f, x == f))
        if x != 0:
            out.append(f / x)
    return out


def counting(n, step):
    s = 0
    for i in range(0, n, step):
        s = s + i * i
        s -= 3
    return s


# Counted loops keep floor division and modulo in the speculative copy, over every sign pairing.
def divmods(n):
    s = 0
    t = 0
    for i in range(n):
        x = i - 50
        s = s + x // 7 + x % 7 + x // -7 + x % -7
        t = t * 3 + (x * 1000003) // (2 * i - 51) - (x * 31) % (2 * i - 81)
        t = t % 1000000007
    return s * 1000000007 + t


def accumulate(n):
    s = 2**62 - 10
    for i in range(n):
        s += 1
    return s


for _ in range(3):
    a = ints(EDGES)
    b = floats(EDGES, 0.5)
    c = floats(EDGES, float(2**53))
    d = counting(1000, 7)
    dm = divmods(100)
    e = accumulate(20)
print(a)
print([x.hex() if isinstance(x, float) else x for x in b + c])
print(d, e, dm)
print(0 / -(2**62), 0 / -(2**100), -(2**62) * 0 / 3)
try:
    print(10**400 / 3)
except OverflowError as exc:
    print("OverflowError", exc)
