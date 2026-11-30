def mix(a, b):
    return (a & b, a | b, a ^ b)


def shifts(a, n):
    return (a << n, a >> n)


def masked(n):
    h = 0
    for i in range(n):
        h = ((h << 5) ^ (h >> 2) ^ i) & 0xFFFFFFFF
    return h


def counts(n):
    s = 0
    for i in range(n):
        s += i & 7
        s |= i >> 20
        s ^= i << 1
    return s


def inplace(n):
    x = 0
    for i in range(n):
        x <<= 1
        x &= 0xFFFF
        x |= i & 1
        x ^= 3
        x >>= 0
    return x


vals = [0, 1, -1, 7, -8, 2**31 - 1, -(2**31), 2**40 + 5, -(2**40) - 3, 2**61, -(2**62)]
for _ in range(3):
    out = []
    for a in vals:
        for b in vals:
            out.append(mix(a, b))
    print(len(out), out[17], out[-1], hash(tuple(out)) == hash(tuple(out)))
for _ in range(3):
    out = []
    for a in vals:
        for n in (0, 1, 5, 31, 32, 62, 63, 64, 65, 100, 200):
            out.append(shifts(a, n))
    print(len(out), out[3], out[40], out[-1])
print(shifts(1, 62), shifts(1, 63), shifts(-1, 63), shifts(3, 61))
print(masked(2000), counts(3000), inplace(5000))
for bad in ((1, -1), (5, -100)):
    for f in (lambda a, n: a << n, lambda a, n: a >> n):
        try:
            f(*bad)
        except ValueError as e:
            print("ValueError", e)
print(True & 3, True | False, 6 ^ True, True << 3, (2**70) & 0xFF, (2**70) >> 65, -(2**70) >> 1000)
s = {1, 2, 3}
s &= {2, 3, 4}
s |= {9}
s ^= {3}
print(sorted(s))
try:
    1.5 & 1
except TypeError as e:
    print("TypeError", e)


class B:
    def __and__(self, o):
        return "and"

    def __rlshift__(self, o):
        return "rlshift"


print(B() & 1, 1 << B())
