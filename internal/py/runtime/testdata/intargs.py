import codecs, math, struct, itertools, operator, os, array, collections, random, time, zlib, binascii, socket, select
class I(int):
    pass
class X:
    def __index__(self):
        return 2
i, x = I(2), X()
tests = [
    lambda: "ab" * i, lambda: "ab" * x, lambda: [1] * x, lambda: (1,) * x, lambda: b"a" * x, lambda: bytearray(b"a") * x,
    lambda: "abc"[x], lambda: [1, 2, 3][x], lambda: (1, 2, 3)[x], lambda: b"abc"[x], lambda: "abcd"[x:x], lambda: range(10)[x],
    lambda: range(x), lambda: range(i, 10, x), lambda: list(range(10))[::x], lambda: chr(I(65)), lambda: hex(x), lambda: oct(x), lambda: bin(x),
    lambda: round(1.234, x), lambda: round(1.234, i), lambda: "abc".center(x), lambda: "abc".ljust(i), lambda: "a".zfill(x),
    lambda: "a,b,c".split(",", x), lambda: "a,b,c".rsplit(",", x), lambda: "aaa".replace("a", "b", x), lambda: "abc".expandtabs(x),
    lambda: "abcd".find("c", x), lambda: "abcd".index("c", x), lambda: "abcd".count("c", x), lambda: "abcd".startswith("c", x),
    lambda: b"abcd".find(b"c", x), lambda: b"a,b".split(b",", x), lambda: bytes(x), lambda: bytearray(x), lambda: b"abc".center(x),
    lambda: [1, 2, 3].pop(x), lambda: [1, 2].insert(x, 0), lambda: [1, 2, 3].index(3, x), lambda: (1, 2, 3).index(3, x),
    lambda: collections.deque([1, 2, 3], x), lambda: collections.deque([1, 2, 3]).rotate(x), lambda: math.factorial(x), lambda: math.comb(5, x),
    lambda: math.perm(5, x), lambda: math.isqrt(x), lambda: math.gcd(x, 4), lambda: math.lcm(x, 3), lambda: math.ldexp(1.0, x),
    lambda: list(itertools.islice("abcd", x)), lambda: list(itertools.combinations("abc", x)), lambda: list(itertools.permutations("ab", x)),
    lambda: list(itertools.repeat(1, x)), lambda: list(itertools.product("ab", repeat=x)), lambda: list(itertools.combinations_with_replacement("ab", x)),
    lambda: struct.pack("b", x), lambda: struct.pack("H", i), lambda: struct.pack("?", x), lambda: operator.index(x),
    lambda: array.array("b", [x]), lambda: random.Random(1).randrange(x), lambda: zlib.compress(b"a", x), lambda: (5).to_bytes(x, "big"),
    lambda: int.from_bytes(b"\x01", "big") << x, lambda: 1 << x, lambda: pow(3, x, 5), lambda: pow(3, i, I(5)), lambda: divmod(7, x) if False else 0,
    lambda: "{:{}}".format("a", x) if False else 0, lambda: format(i, "x"), lambda: "%d" % x if False else "%d" % i, lambda: "%x" % x, lambda: "%c" % x,
    lambda: os.strerror(x), lambda: os.WEXITSTATUS(x), lambda: os.urandom(x).__len__(), lambda: time.gmtime(x).tm_year,
    lambda: os.device_encoding(I(99)), lambda: socket.htons(x), lambda: memoryview(b"abc")[x],
    lambda: slice(x).indices(10), lambda: "abc".encode().hex(":", x), lambda: binascii.hexlify(b"abcd", "-", x), lambda: os.read(os.open(os.devnull, 0), x),
    lambda: list(reversed(range(x))), lambda: sorted([3, 1, 2])[x], lambda: enumerate("ab", x).__next__(), lambda: sum([1], x),
    lambda: isinstance(i, int), lambda: int(x) if False else int(i), lambda: float(i), lambda: complex(i), lambda: abs(I(-2)),
    lambda: hash(i) == hash(2), lambda: {i: 1}[2], lambda: math.floor(I(3)), lambda: math.trunc(i), lambda: i.bit_count(),
]
class P:
    def __pow__(self, o, m=None):
        return ("P", o, m)


class Bad:
    def __getitem__(self, k):
        raise ValueError("bad mapping")


class L:
    def __init__(self, v):
        self.v = v

    def __len__(self):
        return self.v


tests += [
    lambda: pow(P(), 2, 3), lambda: pow(2, P(), 3), lambda: pow(2.0, 2, 3), lambda: pow(2, 2, 3.0), lambda: pow(2, 1j, 3),
    lambda: pow("a", 2, 3), lambda: bytes(2 ** 70), lambda: bytes(-1), lambda: bytes([2 ** 70]), lambda: bytearray(b"a").append(2 ** 70),
    lambda: "%d" % 2.7, lambda: "%c" % I(65), lambda: "%c" % 0x110000, lambda: "%x" % 2.0, lambda: "%c" % "ab", lambda: "%c" % 1.5,
    lambda: abs(True), lambda: chr(2 ** 40), lambda: chr(-1), lambda: hex(True), lambda: round(1.25, -2 ** 80), lambda: round(1.25, 2 ** 80),
    lambda: [1].pop(2 ** 70), lambda: [].pop(1.5), lambda: [1].insert(2 ** 70, 0), lambda: slice(1).indices(2 ** 70), lambda: slice(None, None, -1).indices(x),
    lambda: len(L(2 ** 70)), lambda: len(L(x)), lambda: len(L(-1)), lambda: len(L(1.5)), lambda: random.Random(1).getrandbits(x),
    lambda: random.Random(1).getrandbits(2 ** 70), lambda: "a,b".split(",", 2 ** 70), lambda: "a,b,c".rsplit(",", x), lambda: (5).to_bytes(2 ** 70, "big"),
    lambda: codecs.charmap_encode("a", "strict", {97: 2 ** 70}), lambda: codecs.charmap_encode("a", "strict", {97: I(66)}),
    lambda: codecs.charmap_encode("a", "strict", {97: 300}), lambda: codecs.charmap_encode("a", "strict", {97: 1.5}),
    lambda: codecs.charmap_encode("ab", "replace", {97: 98}), lambda: codecs.charmap_decode(b"a", "strict", {97: 0x110000}),
    lambda: codecs.charmap_decode(b"a", "strict", {97: 1.5}), lambda: codecs.charmap_decode(b"ab", "replace", {97: "x"}),
    lambda: codecs.charmap_decode(b"a", "strict", Bad()), lambda: codecs.charmap_encode("a", "strict", Bad()),
    lambda: memoryview(bytearray(8)).cast("B", [2 ** 70]), lambda: memoryview(bytearray(8)).cast("B", [I(8)]).shape,
    lambda: memoryview(bytearray(8)).cast("B", [2 ** 40, 2 ** 40]),
    # Windows' C runtime formats %z as the machine's own offset whatever tm_gmtoff holds: its length is the
    # same everywhere.
    lambda: len(time.strftime("%z", time.struct_time((2020, 1, 1, 0, 0, 0, 0, 1, 0, "UTC", 2 ** 70)))),
    lambda: UnicodeDecodeError("utf-8", b"ab", x, x, "r").start, lambda: compile("1", "s", "eval", 0, False, x) is not None, lambda: "%x" % I(255),
]
for k, t in enumerate(tests):
    try:
        print(k, repr(t()))
    except Exception as e:
        print(k, "ERR", type(e).__name__, e)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
