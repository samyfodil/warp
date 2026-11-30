import math

cases = [[], [0.0], [-0.0], [-0.0, -0.0], [1, 2, 3], (0.1, 0.2, 0.3), [0.1] * 10, [True, 2.5], [float('inf'), 1],
         [float('nan'), 1], [float('inf'), float('nan')], [2**62, 1.5], [2**70, 1.5], [1e-320, 3e-320], [5e-324, -5e-324],
         [1e16, 1., 1e-16], [2.0**53, -0.5, -2.0**-54], [2.0**53, 1.0, 2.0**-100], [2.0**53+10.0, 1.0, 2.0**-100],
         [2.0**53-4.0, 0.5, 2.0**-54], [1e16-2., 1.-2.**-53, -(1e16-2.), -(1.-2.**-53)], [1e100, 1.0, -1e100, 1e-100, 1e50, -1.0, -1e50],
         [1./n for n in range(1, 1001)], [(-1.)**n/n for n in range(1, 1001)], [2.0**(30*k) for k in range(-34, 34)],
         [2.0**(60*k) for k in range(-16, 16)], [2.0**(60*k) for k in range(-17, 16)], [(-1)**k * 2.0**(60*k) for k in range(-16, 16)],
         [(-1)**k * 2.0**(60*k) for k in range(-17, 16)], [2.0**(60*k) for k in range(16, -17, -1)],
         [2.**n - 2.**(n+50) + 2.**(n+52) for n in range(-1074, 972, 2)] + [-2.**1022], [0.5] * 70000, iter([1.5, 2]), range(5)]
for c in cases:
    r = math.fsum(c)
    print(repr(r), math.copysign(1, r))
for c in [[1e308, 1e308], [1e308, 1e308, -1e308], [float('inf'), float('-inf')], [float('-inf'), 1e308, 1e308], [1, 'a'], None, 5]:
    try:
        print(math.fsum(c))
    except Exception as e:
        print(type(e).__name__, e)
for a in [(), ([1], [2])]:
    try:
        math.fsum(*a)
    except TypeError as e:
        print(e)
