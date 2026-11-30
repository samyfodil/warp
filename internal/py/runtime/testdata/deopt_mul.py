def mul(a, b):
    return a * b

def poly(n, start=0):
    s = 0
    for i in range(start, n):
        s = s + i * i * i
    return s

print(mul(3, 4), mul(-3, 4), mul(0, 99), mul(1, 7))
print(mul(1099511627776, 1048576), mul(-1099511627776, 1048576))
print(mul(4611686018427387903, 1), mul(2147483648, 2147483648))
print(mul(4611686018427387903, 2), mul(-4611686018427387904, -1))
print(poly(1000), poly(2097252, 2097052))
