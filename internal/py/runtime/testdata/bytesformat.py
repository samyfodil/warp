class B:
    def __bytes__(self):
        return b"<B>"


class Bad:
    def __bytes__(self):
        return "str"


class Sub(bytes):
    def __bytes__(self):
        return b"sub-bytes"


class Idx:
    def __index__(self):
        return 42


class Flt:
    def __float__(self):
        return 2.5


class M:
    def __getitem__(self, k):
        return k * 2


def t(fmt, args):
    try:
        r = fmt % args
    except Exception as e:
        return "%s: %s" % (type(e).__name__, e)
    return r


cases = [
    (b"plain", ()), (b"%%", ()), (b"%s", b"x"), (b"%b", bytearray(b"ba")), (b"%s", memoryview(b"mv")), (b"%b", B()),
    (b"%b", Bad()), (b"%b", Sub(b"raw")), (b"%s", "str"), (b"%s", 1), (b"%r", "h\xe9llo"), (b"%a", [1, "€"]),
    (b"%.2s|%-5s|%5b", (b"abcdef", b"ab", b"cd")), (b"%.1r", "x"),
    (b"%d %i %u", (1, -2, 3)), (b"%5d|%-5d|%05d|%+d|% d", (42, 42, 42, 42, 42)), (b"%x %X %o", (255, 255, 8)),
    (b"%#x %#X %#o", (255, 255, 8)), (b"%#08x|%-#8x|%+#x", (255, 255, 255)), (b"%.5d|%.3x|%8.3d", (7, 10, -7)),
    (b"%d", 3.99), (b"%x", 3.5), (b"%d", "1"), (b"%d", Idx()), (b"%x", Idx()), (b"%d", True), (b"%d", Flt()),
    (b"%d", float("nan")), (b"%d", float("inf")), (b"%d", 1 + 2j), (b"%d", 10 ** 30), (b"%x", -10 ** 20),
    (b"%f %e %g", (1.5, 12345.678, 0.00001234)), (b"%.2f|%10.3e|%-10.1f|%+.0f|%#.0f", (3.14159, 1234.5, 2.25, 2.5, 3.0)),
    (b"%F %E %G", (float("inf"), float("nan"), 1e20)), (b"%f", Flt()), (b"%f", "x"), (b"%010.2f", -3.5), (b"%f", 7),
    (b"%c", 65), (b"%c", b"z"), (b"%c", bytearray(b"y")), (b"%c", 256), (b"%c", -1), (b"%c", b"ab"), (b"%c", "a"),
    (b"%5c|%-3c|", (b"a", 66)), (b"%*d|%-*d|%.*f", (5, 1, 4, 2, 2, 3.14159)), (b"%*d", (-4, 7)), (b"%*d", ("a", 1)),
    (b"%(a)s %(b)d", {b"a": b"A", b"b": 2}), (b"%(x)s", M()), (b"%(a)s", {"a": b"str-key"}), (b"%(a)s", (1,)),
    (b"%s %s", (b"one",)), (b"%s", (b"a", b"b")), (b"%d", ()), (b"%", ()), (b"%(", {}), (b"%(a", {}),
    (b"%z", 1), (b"%\x01", 1), (b"%5", 1), (b"%.", 1), (b"%-", 1), (b"%ld %hd %Lf", (1, 2, 3.0)),
    (b"no args", (1,)), (b"%s", {b"k": 1}), (b"", [1]), (b"%s", [1]), (bytearray(b"%d-%s"), (5, b"x")),
    (b"%(a)s %s", {b"a": b"A"}), (b"%c%c", (0, 255)), (b"%.0s|", b"gone"), (b"%10.4s|", b"abcdefgh"),
]
for fmt, args in cases:
    r = t(fmt, args)
    print(type(r).__name__, repr(r))
print(bytes.__mod__(b"%d", 5), bytearray.__mod__(bytearray(b"%s"), b"q"), type(bytearray(b"%d") % 1).__name__)
print("__mod__" in vars(bytes), "__mod__" in vars(bytearray))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
