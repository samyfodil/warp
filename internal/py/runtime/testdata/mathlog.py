# math.log, log10 and log(x, base) as glibc computes them: near 1, across the table's subintervals,
# subnormals, ints too big for a float, and the errors.
import math
import random


def call(f, *a):
    try:
        return repr(f(*a))
    except Exception as e:
        return type(e).__name__ + ": " + str(e)


rnd = random.Random(3)
xs = [1.0, 1 - 2**-53, 1 + 2**-52, 0.9375, 0.93749999999999989, 1.06469726562, 1.0646972656250002, 0.5, 2.0, 10.0, 1e-300, 5e-324, 2.2250738585072014e-308,
      2.225073858507201e-308, 1e300, 1.7976931348623157e308, math.e, math.pi, 0.1, 7, True, 2**1000, 10**400, 3 * 10**350]
xs += [rnd.uniform(0.9, 1.1) for _ in range(60)] + [rnd.uniform(0.0, 4.0) for _ in range(60)]
xs += [math.ldexp(rnd.random() + 0.5, rnd.randint(-1074, 1023)) for _ in range(60)]
for f in (math.log, math.log10):
    print(f.__name__, [call(f, x) for x in xs])
print("log base", [call(math.log, x, b) for x, b in [(8, 2), (100, 10), (1e-300, 7.5), (2**1000, 2), (10**400, 10), (5, 1), (5, 0.5), (0.3, 1e300)]])
for a in [(0,), (-1.0,), (-0.0,), (float('inf'),), (float('-inf'),), (float('nan'),), (-10**400,), ('a',), (), (1, 2, 3), (5, 0), (5, -2), (5, 'b')]:
    print(call(math.log, *a), call(math.log10, *a[:1]) if len(a) == 1 else "")
