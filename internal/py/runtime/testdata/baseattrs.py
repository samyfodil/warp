class I(int): pass
class F(float): pass
print(I(3).real, I(3).denominator, I(3).numerator, F(2.5).imag)
class S(staticmethod): pass
print(S(len).__wrapped__ is len, S(len).__func__ is len)
class Ix:
    def __index__(self): return 1
print([5, 6][Ix()], (5, 6)[I(1)], "ab"[Ix()], b"ab"[I(0)], range(4)[Ix()])
try:
    [1][object()]
except TypeError as e:
    print(e)
class Fake:
    @property
    def __class__(self): return int
print(isinstance(Fake(), int), isinstance(Fake(), Fake), isinstance(Fake(), str))
class Getattr:
    def __getattribute__(self, n):
        if n == '__class__':
            return list
        return object.__getattribute__(self, n)
print(isinstance(Getattr(), list), isinstance(Getattr(), Getattr))
for b in (bool, range, type(None), memoryview, slice):
    try:
        class X(b): pass
    except TypeError as e:
        print(e)


# A numeric function, so the stress modes have native code to run.
def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
