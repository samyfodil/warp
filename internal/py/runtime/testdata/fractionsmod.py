def mix14(n):
    t = 0
    for i in range(n):
        t += i * 43 % 31
    return t


print(mix14(77))

from fractions import Fraction as F
import numbers
import statistics as st
import math

print(F(1, 3) + F(1, 6), F('0.25'), repr(F(2, 4)), F(-6, 4), F(3), F('-1/3'), F(' 2e2 '), F('1.5e-1'))
print(F(355, 113).limit_denominator(10), F(math.pi).limit_denominator(1000))
print(hash(F(1, 2)) == hash(0.5), hash(F(3)) == hash(3), hash(F(1, 3)))
print(round(F(5, 2)), round(F(7, 2)), round(F(1, 3), 2), math.floor(F(-7, 2)), math.ceil(F(-7, 2)), int(F(-7, 2)))
print(F(1, 2) * 3, 3 - F(1, 2), F(1, 2) / F(1, 4), 1 / F(3), F(7, 2) // 2, F(7, 2) % 2, divmod(F(7, 2), 1))
print(F(2, 3) ** 2, F(2, 3) ** -2, 2 ** F(3), F(4) ** F(1, 2), F(1, 2) + 0.25, 0.5 * F(1, 2))
print(F(1, 2) == 0.5, F(1, 2) < 1, F(1, 3) > 0.33, F(1, 2) == F(2, 4), F(1, 1) == 1, sorted([F(1, 2), 0.25, 1]))
print(F(0.1), F(3, 4).as_integer_ratio(), F(5).is_integer(), F(1, 2).numerator, F(1, 2).denominator, bool(F(0)))
print(abs(F(-1, 2)), -F(1, 2), +F(1, 2), float(F(1, 8)), str(F(4, 2)), F(F(1, 2), F(1, 3)))
for bad in ['x', '1/0', '']:
    try:
        F(bad)
    except (ValueError, ZeroDivisionError) as e:
        print(type(e).__name__, e)
try:
    F(1, 0)
except ZeroDivisionError as e:
    print(e)
print(isinstance(F(1, 2), numbers.Rational), isinstance(1.5, numbers.Integral), isinstance(1, numbers.Number))
print(issubclass(bool, numbers.Integral), isinstance(1j, numbers.Complex), isinstance(1.5, numbers.Real))

print(st.mean([1, 2, 3, 4]), st.mean([1.5, 2.5]), st.mean([F(1, 2), F(1, 3)]), st.fmean([1, 2, 3]))
print(st.median([3, 1, 2]), st.median([4, 1, 2, 3]), st.median_low([1, 2, 3, 4]), st.median_high([1, 2, 3, 4]))
print(st.mode([1, 2, 2, 3]), st.multimode('aabbc'), st.mode('hello'))
print(st.stdev([1, 2, 3, 4]), st.pstdev([1, 2, 3, 4]), st.variance([1, 2, 3, 4]), st.pvariance([1, 2, 3, 4]))
print(st.variance([2.5, 3.25, 5.5]), st.pvariance([F(1, 4), F(5, 4), F(1, 2)]), st.stdev([1.5, 2.5, 2.5, 2.75, 3.25, 4.75]))
print(st.geometric_mean([1, 4]), st.harmonic_mean([1, 4]), st.harmonic_mean([2, 0]))
for fn in (st.mean, st.median, st.variance, st.stdev):
    try:
        fn([])
    except st.StatisticsError as e:
        print(type(e).__name__, e)
print(issubclass(st.StatisticsError, ValueError))
