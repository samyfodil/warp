# math.nextafter toward an infinity and across zero (the distance between float keys overflowed an int64),
# and steps as an unsigned 64-bit count, saturating past it, as PyLong_AsUnsignedLongLong does.
import math
for x in (1.0, 2.5, 0.0, -1.0, 1e308, 5e-324):
    print(math.nextafter(x, math.inf), math.nextafter(x, -math.inf), math.nextafter(x, 0.0))
print(math.nextafter(1.0, 2.0, steps=3) if hasattr(math, "nextafter") else None)
big = 2**63
for x, y, n in [(1.0, -math.inf, 1), (1.0, -math.inf, big), (-1.0, math.inf, 3), (0.0, -math.inf, 1), (5e-324, -5e-324, 2), (1e308, -1e308, 10**19), (-0.0, 0.0, 1), (math.inf, 0.0, 1)]:
    print(math.nextafter(x, y, steps=n))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
