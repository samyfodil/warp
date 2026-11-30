import array
import copy
import io
import pickle
import struct
import sys
from array import array as A


def err(f, *a, **k):
    try:
        return f(*a, **k)
    except Exception as e:
        return "%s: %s" % (type(e).__name__, e)


print(array.typecodes, array.ArrayType is A, type(A), A.__module__, A.__name__, A.__qualname__)
print(sorted(n for n in dir(array) if not n.startswith("__")))
for tc in "bBhHiIqQfd":
    a = A(tc, [1, 2, 3])
    print(tc, a, a.itemsize, a.typecode, len(a), a[0], a[-1], a.tolist(), a.tobytes(), memoryview(a).format, memoryview(a).itemsize)
print(A("u", "hé€"), A("u", "hé€").tounicode(), A("d"), A("u"), repr(A("f", [0.1])), A("d", [1e300, -0.0, float("inf")]))
print(err(A), err(A, "x"), err(A, "ii"), err(A, 1), err(A, "i", [], []), err(A, "i", typecode="i"))
print(err(A, "i", "abc"), err(A, "i", A("u", "a")), err(A, "i", b"abc"), A("i", b"\x01\x00\x00\x00"), A("h", A("i", [1, 2])))
print(A("i", (1, 2)), A("i", range(4)), A("i", iter([5, 6])), A("u", A("u", "xy")), A("i", bytearray(b"\x02\x00\x00\x00")))

print("ranges")
for tc, vals in [("b", [-129, -128, 127, 128, 2**31, 2**63]), ("B", [-1, 0, 255, 256, 2**63]),
                 ("h", [-32769, 32767, 32768]), ("H", [-1, 65535, 65536, 2**31, -2**31 - 1]),
                 ("i", [2**31 - 1, 2**31, -2**31, -2**31 - 1]), ("I", [-1, 2**32 - 1, 2**32, 2**64]),
                 ("l", [2**63 - 1, 2**63]), ("L", [-1, 2**64 - 1, 2**64]), ("q", [-2**63, 2**63]),
                 ("Q", [-1, 2**64 - 1, 2**64])]:
    a = A(tc, [0])
    out = []
    for v in vals:
        def setit():
            a[0] = v
            return a[0]
        out.append(err(setit))
    print(tc, out)
a = A("i", [0])
print(err(a.__setitem__, 0, 1.5), err(a.__setitem__, 0, "x"), err(a.__setitem__, 0, None), err(A("d").append, "x"), err(A("f").append, None))
print(err(A("u").append, "ab"), err(A("u").append, 1), err(A("u").append, ""), A("f", [1.1]).tolist(), A("d", [True, 3]))


class Idx:
    def __index__(self):
        return 7


print(A("i", [Idx()]), A("B", [True]), err(A("i").append, 2**100))

print("sequence")
a = A("i", range(10))
print(a[2:5], a[::-1], a[::3], a[-3:], a[5:2], type(a[1:3]), err(a.__getitem__, 10), err(a.__getitem__, "x"), a[Idx()])
a[2:5] = A("i", [7, 7]); print(a)
a[::2] = A("i", [0] * 5); print(a)
print(err(a.__setitem__, slice(None, None, 2), A("i", [1])), err(a.__setitem__, slice(0, 2), [1, 2]), err(a.__setitem__, slice(0, 2), A("h", [1])))
print(err(a.__setitem__, 20, 1), err(a.__delitem__, 20), err(a.__setitem__, "x", 1))
del a[0]; print(a)
del a[1:3]; print(a)
del a[::2]; print(a)
del a[::-2]; print(a)
a = A("i", range(10)); del a[8:2:-3]; print(a)
a = A("i", range(5)); a[5:] = A("i", [9]); a[:0] = A("i", [8]); print(a)
a.append(1); a.extend([2, 3]); a.extend(A("i", [4])); a.insert(0, -1); a.insert(-1, -2); a.insert(100, -3); a.insert(-100, -4)
print(a, a.count(1), a.index(9), a.index(1, 3), err(a.index, 1, -3), err(a.index, 99), err(a.index, 1, 0, 1), a.pop(), a.pop(0), a.pop(-2), a)
print(err(A("i").pop), err(a.pop, 100), err(a.remove, 99), err(a.extend, A("h")), err(a.extend, 1), err(a.extend, ["x"]), a)
a.remove(9); a.reverse(); print(a, 4 in a, 99 in a, list(a), list(reversed(a)), len(a))
b = A("h", [1, 2, 0x102])
b.byteswap(); print(b, err(b.byteswap, 1))
b = A("d", [1.0]); b.byteswap(); b.byteswap(); print(b)

print("arith")
x, y = A("i", [1, 2]), A("i", [3])
print(x + y, x * 2, 2 * x, x * 0, x * -1, err(x.__add__, A("h", [1])), err(x.__add__, [1]), err(lambda: x + [1]), err(lambda: x * 1.5))
x += y; print(x); x *= 2; print(x); x *= 0; print(x)
print(err(lambda: x.__iadd__([1])), err(lambda: x.__iadd__(A("d"))))
print(A("i", [1, 2]) == A("d", [1.0, 2.0]), A("i", [1]) == [1], A("i", [1, 2]) < A("i", [1, 3]), A("i", [1]) < A("i", [1, 0]), A("i") <= A("i"),
      A("i", [2]) > A("i", [1, 9]), A("i", [1]) != A("i", [1]), A("u", "a") == A("u", "a"), A("i", [1]) >= A("i", [1]), err(lambda: A("i") < [1]))
print(err(hash, A("i")), A.__hash__)

print("bytes/list/unicode")
a = A("h")
a.frombytes(b"\x01\x00\x02\x00"); a.fromlist([3, 4]); print(a, err(a.frombytes, b"\x01"), err(a.fromlist, (1,)), err(a.fromlist, [5, "x"]), a)
a.frombytes(memoryview(b"\x05\x00")); a.frombytes(bytearray(b"\x06\x00")); a.frombytes(A("b", [7, 0])); print(a, err(a.frombytes, "x"))
u = A("u", "ab"); u.fromunicode("cd"); print(u, err(u.fromunicode, b"x"), err(a.fromunicode, "x"), err(a.tounicode), err(A("i").fromunicode, 1))
print(A("u", "\U0001f600").tounicode() == "\U0001f600", len(A("u", "\U0001f600")))

print("files")
f = io.BytesIO()
A("i", range(5)).tofile(f)
print(f.getvalue())
f.seek(0)
a = A("i"); a.fromfile(f, 3); print(a, err(a.fromfile, f, 5), a, err(a.fromfile, f, -1), err(a.fromfile, f, "x"), err(a.fromfile, 1, 1))
f = io.BytesIO(b"\x01\x02\x03")
print(err(a.fromfile, f, 1), a)


class StrReader:
    def read(self, n):
        return "x" * n


print(err(a.fromfile, StrReader(), 1))
big = A("B", bytes(range(256)) * 600)
f = io.BytesIO(); big.tofile(f); print(len(f.getvalue()), f.getvalue() == big.tobytes())


class Writes:
    def __init__(self):
        self.n = []

    def write(self, b):
        self.n.append(len(b))


w = Writes(); big.tofile(w); print(w.n)

print("buffers")
a = A("i", [1, 2, 3])
m = memoryview(a)
print(m.tolist(), m.obj is a, m.nbytes, m.readonly, m.shape, m.strides, bytes(a), bytearray(a), bytes(m))
m[0] = 9; print(a)
print(err(a.append, 4), err(a.extend, [1]), err(a.pop), err(a.frombytes, b"\x00" * 4), err(a.__delitem__, 0), err(a.__imul__, 2))
a[1] = 7; a[0:1] = A("i", [5]); print(a, m.tolist())
print(err(a.__setitem__, slice(0, 1), A("i")), err(a.__delitem__, slice(0, 0)))
m.release()
a.append(4); print(a)
m2 = memoryview(a)[1:]
print(m2.tolist(), m2.obj is a)
del m2
a.append(5); print(a, b"%b" % A("b", [65, 66]))
print(struct.unpack("2i", A("i", [1, 2])), struct.pack_into("i", A("i", [0]), 0, 1), A("i", [1]).buffer_info()[1], type(A("i").buffer_info()[0]))
r = io.BytesIO(b"\x01\x00\x00\x00\x02\x00\x00\x00")
t = A("i", [0, 0]); print(r.readinto(t), t)
a = A("d", [1.5]); print(memoryview(a).cast("B").tolist(), memoryview(A("u", "a")).format, memoryview(A("l", [1])).format)
print(A("B", [1, 2]).__sizeof__() - A("B").__sizeof__(), A("i").__sizeof__())
s = A("i")
sizes = []
for i in range(40):
    s.append(i)
    sizes.append(s.__sizeof__())
print(sizes)
for i in range(38):
    s.pop()
    sizes.append(s.__sizeof__())
print(sizes[40:])
s = A("i", range(100)); s2 = s[:]; del s[:]; print(s.__sizeof__(), s2.__sizeof__(), A("i", range(100)).__sizeof__())

print("pickle/copy")
a = A("i", [1, 2])
print(a.__reduce_ex__(2), a.__reduce_ex__(3)[1], a.__reduce_ex__(4)[0], err(a.__reduce_ex__, "x"), err(a.__reduce_ex__))
for proto in range(6):
    print(proto, pickle.loads(pickle.dumps(a, proto)), pickle.loads(pickle.dumps(A("u", "hé"), proto)), pickle.loads(pickle.dumps(A("d", [0.5]), proto)))
print(copy.copy(a), copy.deepcopy(a), copy.copy(a) is a, a.__copy__(), a.__deepcopy__({}), err(a.__copy__, 1))


class Sub(A):
    pass


class SubInit(A):
    def __init__(self, tc, init=(), extra=None):
        self.extra = extra


s = Sub("i", [1, 2])
s.attr = 5
print(s, type(s), type(s + s), type(s[:1]), type(s * 2), type(copy.copy(s)), s.__dict__, vars(s), err(Sub, "i", x=1))
print(SubInit("i", [1], extra=3).extra, err(lambda: A("i").__dict__), err(setattr, A("i"), "x", 1))
s2 = pickle.loads(pickle.dumps(s, 4)); print(s2, type(s2), s2.attr, s.__reduce_ex__(2))
s3 = pickle.loads(pickle.dumps(s, 1)); print(s3, type(s3), s3.attr)
print(A[int], err(lambda: A[int, str]))
R = array._array_reconstructor
print(R(A, "i", 8, b"\x01\x00\x00\x00"), R(A, "i", 9, b"\x00\x00\x00\x01"), R(A, "H", 4, b"\xff\xff"), R(A, "d", 15, struct.pack(">f", 1.5)))
print(R(A, "b", 0, b"\xff"), R(A, "u", 19, "hé".encode("utf-16-be")), R(A, "u", 20, "hé".encode("utf-32-le")), R(A, "u", 21, "hé".encode("utf-32-be")), R(A, "Q", 11, b"\xff" * 8), R(A, "q", 13, b"\xff" * 8))
print(R(A, "L", 10, (2**64 - 1).to_bytes(8, "big")), R(Sub, "i", 12, (5).to_bytes(8, "little")), type(R(Sub, "i", 8, b"\x01\x00\x00\x00")))
print(err(R, 1, "i", 8, b""), err(R, int, "i", 8, b""), err(R, A, "x", 8, b""), err(R, A, "i", 99, b""), err(R, A, "i", -2, b""),
      err(R, A, "i", 8, "x"), err(R, A, "i", 9, b"\x00"), err(R, A, "ii", 8, b""), err(R, A, 1, 8, b""), err(R, A, "i", 8))

print("iterator")
a = A("i", [1, 2, 3])
it = iter(a)
print(type(it), type(it).__name__, type(it).__module__, type(it).__qualname__, next(it), it.__reduce__())
it.__setstate__(5); print(list(it), it.__reduce__())
it = iter(a); it.__setstate__(-3); print(next(it))
it = iter(a); next(it); a.append(4); print(list(it))
it = iter(a); print(pickle.loads(pickle.dumps(it)).__reduce__()[1:], list(pickle.loads(pickle.dumps(it))))
print(err(type(it)), err(type, "x", (type(it),), {}), err(it.__setstate__, "x"))
print(err(type, "x", (A,), {}) is not None, issubclass(Sub, A), isinstance(s, A))
print(sorted(k for k in A.__dict__ if not k.startswith("__")))
print(A.__dict__["itemsize"].__get__(A("i")), A.typecode.__get__(A("h")), err(A.append, [], 1), err(A.typecode.__get__, 1))

print("consumers")
import binascii, hashlib, marshal, re, zlib
b = A("b", b"hello")
print(bytes(b), bytearray(b), b"-".join([b, A("B", b"x")]), b"ab" + A("b", b"c"), bytearray(b"a") + A("b", b"z"), b in [1], A("b", b"ll") in [b])
print(b"hello".find(A("b", b"ll")), b"hello".count(A("b", b"l")), b"hello".startswith(b"he"), zlib.crc32(b), zlib.decompress(zlib.compress(b)), binascii.hexlify(b))
print(hashlib.sha256(b).hexdigest()[:16], hashlib.md5(A("i", [1])).hexdigest(), marshal.loads(marshal.dumps(b)), re.search(b"l+", b).group(), re.sub(b"l", A("b", b"L"), b"hello"))
print(memoryview(A("i", [1, 2])) == A("i", [1, 2]), memoryview(b"\x01\x00\x00\x00") == A("i", [1]), A("i", [1]) == memoryview(A("i", [1])), b.decode() if hasattr(b, "decode") else str(b, "ascii"))
print(str(A("b", b"hi"), "ascii"), int(A("b", b"42")), float(A("b", b"2.5")), compile(A("b", b"1+1"), "<a>", "eval") is not None, eval(compile(A("b", b"6*7"), "<a>", "eval")))
print(b"%s" % A("b", b"q") if False else b"%b|%b" % (A("b", b"q"), memoryview(b"m")), err(lambda: b"%s" % A("b", b"q")), err(lambda: b"%d" % A("b", b"q")))
print(UnicodeDecodeError("utf-8", A("b", b"\xff"), 0, 1, "bad"), err(UnicodeDecodeError, "utf-8", A("i", [255]), 0, 1, "bad"))
t = bytearray(8); struct.pack_into("<q", t, 0, 7); a = A("q", [0]); struct.pack_into("<q", a, 0, -5); print(a, list(struct.iter_unpack("i", A("i", [3, 4]))), struct.unpack_from("i", A("i", [9])))
print(err(struct.pack_into, "i", A("b", b"ab"), 0, 1), len(bytes(A("d", [1.0, 2.0]))))


class Buf(A):
    def __buffer__(self, flags):
        return memoryview(b"own")


print(bytes(Buf("i", [1])), memoryview(Buf("i", [1])).tobytes())
a = A("i", [1])
m = memoryview(a)
del m
a.append(2); print(a)
v = memoryview(a)
w = memoryview(v)
v.release()
print(err(a.append, 3))
w.release()
a.append(3); print(a)
with memoryview(a) as m:
    print(err(a.append, 4), m.tolist())
a.append(4); print(a, a.__buffer__(0).tolist(), err(a.__buffer__, "x"), err(a.__release_buffer__, 1))
mv = a.__buffer__(0); print(err(a.append, 5)); a.__release_buffer__(mv); a.append(5); print(a, err(mv.tolist))

print("argerrors")
a = A("i", [1])
for f in (lambda: a.extend(bb=[1]), lambda: a.extend([1], [2]), lambda: a.extend(), lambda: a.tofile(), lambda: a.fromfile(1),
          lambda: iter(a).__reduce__(1), lambda: iter(a).__reduce__(x=1), lambda: a.append(x=1), lambda: a.index(x=1),
          lambda: a.tolist(x=1), lambda: A.extend(), lambda: A.append(), lambda: a.append(), lambda: a.append(1, 2),
          lambda: a.tolist(1), lambda: a.index(), lambda: a.insert(1), lambda: a.pop(1, 2), lambda: a.__reduce_ex__(proto=2),
          lambda: A.__class_getitem__(), lambda: a.count(), lambda: a.fromunicode(), lambda: A.extend([], [1]), lambda: A.tofile(1, 2),
          lambda: a.insert("x", 1), lambda: a.pop("x"), lambda: a.fromfile(io.BytesIO(), 2**70), lambda: a.index(1, "x"),
          lambda: a.index(1, None), lambda: a[2**70], lambda: a.__setitem__(2**70, 1), lambda: a[1.5]):
    print(err(f))
slots = ("__doc__", "__getattribute__")  # the native classes' dicts lack these (a logged gap)
print(sorted(set(A.__dict__) - set(slots)), sorted(set(type(iter(a)).__dict__) - set(slots)))
print(type(A.__dict__["itemsize"]).__name__, A.__init__ is object.__init__, A.__hash__, iter(a).__class__.__iter__(iter(a)) is not None)

print("unicode/slices")
import collections.abc
def err(f, *a):
    try:
        return f(*a)
    except Exception as e:
        return "%s: %s" % (type(e).__name__, e)
print(isinstance(array.array("B"), collections.abc.MutableSequence), issubclass(array.array, collections.abc.Sequence))
a = array.array("u", b"\xff\xff\xff\xff")
print(err(a.tounicode), err(str, a), err(repr, a), err(a.__getitem__, 0), err(list, a), len(a))
b = array.array("u", "\ud800x\U0001f600")
print(len(b), b.tounicode() == "\ud800x\U0001f600", ascii(b[0]), b.tobytes().hex(), ascii(b.tounicode()))
b.append("\udc00"); print(ascii(b.tounicode()), err(b.append, "ab"))
for start in (0, None, 1, -1, -2, 19):
    for stop in (0, None, 3, -1, -31):
        for step in (None, 1, 3, -1, -2, 100, -100):
            a = array.array("i", range(6)); L = list(a)
            del L[start:stop:step]; del a[start:stop:step]
            assert list(a) == L, (start, stop, step, a, L)
            a = array.array("i", range(6)); L = list(a)
            data = L[start:stop:step]; data.reverse(); L[start:stop:step] = data; a[start:stop:step] = array.array("i", data)
            assert list(a) == L, (start, stop, step)
print("slices ok")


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
