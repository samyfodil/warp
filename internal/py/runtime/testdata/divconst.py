def by7(n):
    s = 0
    for i in range(-n, n):
        s += i // 7 + i % 7
    return s


def by_neg10(n):
    s = 0
    for i in range(-n, n):
        s += i // -10 * 3 + i % -10
    return s


def by_pow2(n):
    s = 0
    for i in range(-n, n):
        s += i // 8 + i % 8 + i // -16 + i % -16
    return s


def by_big(xs):
    out = []
    for x in xs:
        out.append((x // 1000000007, x % 1000000007, x // -641, x % -641, x // 2147483648, x % 3))
    return out


def digits(n):
    total = 0
    while n:
        total += n % 10
        n //= 10
    return total


print(by7(5000), by_neg10(5000), by_pow2(5000))
xs = [0, 1, -1, 6, -6, 7, -7, 10**18, -(10**18), 2**61 - 1, -(2**61), 123456789012345, -987654321098765]
for _ in range(3):
    print(by_big(xs)[3], by_big(xs)[-1], hash(tuple(by_big(xs))) == hash(tuple(by_big(xs))))
print(sum(digits(i) for i in range(20000)), digits(2**60))
