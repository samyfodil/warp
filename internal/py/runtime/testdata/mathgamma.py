# math.gamma, lgamma, exp2 and exp at their edges: integers, poles, the Lanczos branch points,
# overflow and underflow, and the errors.
import math


def call(f, x):
    try:
        return repr(f(x))
    except Exception as e:
        return type(e).__name__ + ": " + str(e)


xs = [1.0, 2.0, 3.0, 23.0, 24.0, 0.5, -0.5, -1.5, 0.0, -0.0, -1.0, -2.0, 1e-21, -1e-21, 1e-310, -5e-324, 139.9, 140.5, 171.5, 171.7, 200.5, -200.5,
      -201.0, -171.5, -140.5, 1e305, 2.5e305, math.inf, -math.inf, math.nan, 7, True]
for f in (math.gamma, math.lgamma):
    print(f.__name__, [call(f, x) for x in xs])
print("exp2", [call(math.exp2, x) for x in (0.0, 1.0, -1.0, 0.5, 10.0, 1023.0, 1024.0, -1074.0, -1075.0, -1080.0, 1e10, -1e10, math.inf, -math.inf, math.nan)])
print("exp", [call(math.exp, x) for x in (0.0, 1.0, -1.0, 709.0, 710.0, -745.0, -746.0, 1e-300, math.inf, -math.inf)])
for f, x in [(math.gamma, "a"), (math.lgamma, None), (math.erf, "x"), (math.erfc, 0.0), (math.erf, -0.0)]:
    print(f.__name__, call(f, x))
# Negative arguments over each octant sin(pi*x) is reduced to.
neg = [-(k + j / 16) for k in (0, 1, 2, 5, 13, 40, 150) for j in range(1, 16)] + [-(k + j / 10) for k in (0, 3, 9) for j in range(1, 10)]
for f in (math.gamma, math.lgamma):
    print(f.__name__, [call(f, x) for x in neg])
