def err(f, *a):
    try:
        return f(*a)
    except Exception as e:
        return "%s: %s" % (type(e).__name__, e)
import array
print(err(int, b"12"), err(int, bytearray(b" 3 ")), err(int, memoryview(b"4")), err(int, array.array("b", b"56")), err(int, b"x"), err(int, b"1_0"), err(int, memoryview(b"123")[1:2]))
print(err(float, b"1.5"), err(float, bytearray(b"2")), err(float, memoryview(b"3")), err(float, array.array("b", b"4.5")), err(float, b"x"))
print(err(int, b"12", 16), err(int, bytearray(b"z"), 36), err(int, memoryview(b"7"), 8), err(int, array.array("b", b"7"), 8))
print(err(complex, b"1"))
print(err(complex, [1]), err(complex, 1, "x"), err(complex, "1", 2), err(complex, None), err(complex, 1, b"1"))
print(err(float, "1_0"), err(float, "1__0"), err(float, "_1"), err(float, "1_"), err(float, "1_.5"), err(float, "0x1p3"), err(float, "--inf"), err(float, "+nan"), err(float, " 1e5 "), err(float, "1e999"), err(float, "1_0e1_0"), err(float, "1e_1"), err(float, ".5"), err(float, "5."), err(float, "."), err(float, "e5"), err(float, "1.5e"))
print(err(float, "١٢"), err(float, "infinityx"), err(float, "-Infinity"), err(float, "nAn"), err(float, b" 2.5\n"), err(float, "1.2.3"), err(float, "1e1e1"))
import pickle, io
print(int(b"12"), int(bytearray(b"3")))
f = io.BytesIO(b"12\nab")
l = f.readline()
print(type(l), l, l[:-1], int(l[:-1]))
print(pickle.loads(pickle.dumps([1, 2], 0)))


def asum(a):
    s = 0
    for i in range(len(a)):
        s += a[i]
    return s


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


import array as _array
print(asum(_array.array("i", range(10))), triangle(10))
