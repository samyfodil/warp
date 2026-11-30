class S(str):
    pass
class B(bytes):
    pass
class T(tuple):
    pass
class I(int):
    pass
class F(float):
    pass
class L(list):
    pass
class D(dict):
    pass
s = S("ab")
print(s.upper.__self__ is s, type(s.upper.__self__).__name__)
print(s.partition("x")[0] is s, s.rpartition("x")[2] is s)
print(type(s.partition("a")[2]).__name__)
b = B(b"ab")
print(b.upper.__self__ is b, b.partition(b"x")[0] is b, type(b.partition(b"x")[0]).__name__)
t = T((1, 2))
print(t.count.__self__ is t)
i = I(5)
print(i.bit_length.__self__ is i)
f = F(1.5)
print(f.hex.__self__ is f)
l = L([1])
print(l.append.__self__ is l)
d = D(a=1)
print(d.get.__self__ is d)
print(repr(s.upper).split(" at ")[0])
print(s.__str__.__self__ is s)
print(str.upper(s), S.upper(s))
print(b"abc".partition(bytearray(b"b")), type(b"abc".rpartition(memoryview(b"b"))[1]).__name__)
sep = B(b"b")
print(b"abc".partition(sep)[1] is sep, type(b.partition(b"b")[0]).__name__)
print(bytearray(b"abc").partition(b"x"), bytearray(b"abc").partition(b"b"))
class BA(bytearray):
    pass
ba = BA(b"abc")
r = ba.partition(b"x")
print(r[0] is ba, type(r[0]).__name__, ba.append.__self__ is ba)
x = S("b")
print("abc".partition(x)[1] is x)
m = s.upper
print(m(), m.__name__, type(m).__name__)
print(l.append(2), l, d.get("a"))
print(t.index(2), i.to_bytes(1, "big"), f.is_integer())

def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
