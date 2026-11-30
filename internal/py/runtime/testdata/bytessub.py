class Sub(bytes):
    pass
class BA(bytearray):
    def __init__(self, *a):
        super().__init__(*a)
        self.tag = 1
class N(bytes):
    def __new__(cls, x):
        return super().__new__(cls, x * 2)
s = Sub(b"abc")
print(s, repr(s), type(s).__name__, len(s), s[0], s[1:], list(s), s.upper(), type(s.upper()).__name__, s == b"abc", hash(s) == hash(b"abc"))
print(isinstance(s, bytes), bytes(s), type(bytes(s)).__name__, s + b"d", type(s + b"d").__name__, b"x" + s, s * 2, b"b" in s, s.decode(), s.hex())
print(Sub(), Sub(3), Sub([65, 66]), Sub("hé", "utf-8"), N(b"ab"), type(N(b"ab")).__name__, sorted([Sub(b"b"), b"a"]))
b = BA(b"xy")
b.append(122)
print(b, b.tag, len(b), b[0], type(b).__name__, bytes(b), b.decode(), b + b"!", isinstance(b, bytearray))
b[0] = 65
del b[1]
print(b, b"%s" % s, b"%b" % b, memoryview(s).tobytes(), bytes.fromhex("4142"), Sub.fromhex("4142"), type(Sub.fromhex("4142")).__name__)
import zlib, struct
print(zlib.crc32(s), zlib.compress(s)[:2], struct.unpack("3s", s), s.split(b"b"), {s: 1}[b"abc"], str(s), f"{s!r}", s.join([b"1", b"2"]))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
