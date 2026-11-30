# math.fmod, remainder, modf, frexp, nextafter and isclose at their edges: the NaN each answers (by its
# bits), the signs of zeros, keyword arguments, and the errors.
import math
import struct


def bits(x):
    return hex(struct.unpack("<Q", struct.pack("<d", x))[0])


def nan(b):
    return struct.unpack("<d", struct.pack("<Q", b))[0]


qn, nq, sn = nan(0x7FF8000000000002), nan(0xFFF8000000000003), nan(0x7FF0000000000004)
for f in (math.fmod, math.remainder, math.nextafter):
    print(f.__name__, [bits(f(x, y)) for x, y in [(qn, nq), (nq, qn), (1.0, nq), (nq, 1.0), (sn, 2.0), (2.0, sn), (math.inf, nq)]])


def call(f, *a, **k):
    try:
        return repr(f(*a, **k))
    except Exception as e:
        return type(e).__name__ + ": " + str(e)


for x, y in [(7.5, 2), (-7.5, 2), (-0.0, 3), (6.0, -3), (3.0, math.inf), (-3.0, math.inf), (math.inf, 3.0), (1.0, 0.0), (0.0, 0.0), (1e308, 1e-308), (5e-324, 3e-320)]:
    print(x, y, call(math.fmod, x, y), call(math.remainder, x, y))
for x in (math.inf, -math.inf, -0.0, 2.5, -2.5, 1e300, 5e-324, 4503599627370497.0, 0.1):
    print(x, call(math.modf, x), call(math.frexp, x))
print(bits(math.modf(-math.inf)[0]), bits(math.modf(-0.5)[1]), bits(math.frexp(-0.0)[0]))
for a, k in [((1.0, 2.0), {"steps": 3}), ((1.0, 2.0), {"steps": 0}), ((qn, 1.0), {"steps": 0}), ((1.0, qn), {"steps": 0}), ((1.0, 2.0), {"steps": None}),
             ((1.0, 2.0), {"steps": -1}), ((1.0, 2.0), {"steps": 2.0}), ((-5e-324, 5e-324), {"steps": 2}), ((0.0, -1.0), {}), ((1.0,), {}), ((1.0, 2.0, 3), {}),
             ((1.0,), {"y": 2.0}), ((), {"x": 1.0, "y": 2.0, "steps": 1})]:
    print("nextafter", a, k, call(math.nextafter, *a, **k))
for a, k in [((1.0, 1.05), {"abs_tol": 0.1}), ((1.0, 1.05), {"rel_tol": 0.1}), ((1.0, 1.05), {"rel_tol": 0.0, "abs_tol": 0.04}), ((1.0, 1.05), {"abs_tol": -1}),
             ((1.0, 1.05), {"rel_tol": -0.0}), ((1.0, 1.05), {"rel_tol": None}), ((1.0, 1.05, 0.1), {}), ((math.inf, math.inf), {"abs_tol": 0}), ((0.0, 1e-300), {}),
             ((0.0, 1e-300), {"abs_tol": 1e-300}), ((1.0, 1.0000000001), {"abs_tol": 0.0}), ((math.inf, -math.inf), {"rel_tol": 1e300, "abs_tol": 1e300}),
             ((1.0, math.inf), {"rel_tol": 1e300}), ((1.0,), {"b": 1.0}), ((1.0, "a"), {}), ((10**400, 1.0), {})]:
    print("isclose", a, k, call(math.isclose, *a, **k))
