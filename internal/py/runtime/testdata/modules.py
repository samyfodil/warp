import math
import sys as system
from math import sqrt, pi as PI, floor


def evens(n):
    t = 0
    for i in range(n):
        t += i * 2
    return t


print(evens(50))


def area(r):
    return PI * r * r


def norm(n):
    s = 0.0
    for i in range(n):
        s += sqrt(i)
    return s


print(round(area(2), 6), round(norm(100), 6), floor(-2.5), math.ceil(2.1), math.trunc(-3.9), math.floor(7))
print(math.sqrt(16), math.exp(0), math.log(math.e), math.log(8, 2), math.log10(1000), math.log2(1024), math.log(2 ** 2000) > 1386)
print(math.sin(0), math.cos(0), round(math.atan2(1, 1), 10), math.hypot(3, 4), math.degrees(math.pi), math.radians(180) == math.pi)
print(math.gcd(12, 18), math.gcd(0, 5, 10), math.lcm(4, 6), math.factorial(20), math.comb(10, 3), math.perm(5, 2), math.isqrt(10 ** 20 + 1))
print(math.fsum([0.1] * 10), sum([0.1] * 10), math.prod([1, 2, 3, 4]), math.isclose(0.1 + 0.2, 0.3), math.copysign(3, -0.0), math.fmod(7, 3))
print(math.frexp(8.0), math.ldexp(0.5, 4), math.modf(3.75), math.isnan(math.nan), math.isinf(math.inf), math.isfinite(1.0), math.tau == 2 * math.pi)
print(math.pow(2, 10), math.dist((0, 0), (3, 4)), math.erf(0), math.gamma(5), math.remainder(10, 3), math.factorial(25) % 1000)
print(system.maxsize, system.version_info[:2], system.byteorder, len(system.argv), system.getrecursionlimit())
system.stdout.write("written\n")
print("to stdout", file=system.stdout)
print(type(math).__name__, math.__name__, repr(math))
if __name__ == "__main__":
    print("main guard")
for bad in [lambda: math.sqrt(-1), lambda: math.log(0), lambda: math.factorial(-1), lambda: math.exp(1000)]:
    try:
        bad()
    except (ValueError, OverflowError) as e:
        print(type(e).__name__, e)
try:
    import nonexistent
except ModuleNotFoundError as e:
    print("ModuleNotFoundError:", e, isinstance(e, ImportError))
try:
    from math import nothing
except ImportError as e:
    print("ImportError:", e)
try:
    math.nothing
except AttributeError as e:
    print(e)


def inner_import():
    import math as m
    return m.floor(9.9)


print(inner_import())
from math import *
print(factorial(5), cos(0))
