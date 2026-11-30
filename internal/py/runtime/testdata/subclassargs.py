import binascii, base64, zlib, struct, hashlib, re, io, codecs, array
class B(bytes):
    pass
class T(tuple):
    pass
b = B(b"a\x01b")
tests = [
    lambda: b"".join([b, B(b"c")]),
    lambda: b"-".join((b,)),
    lambda: bytes(b), lambda: bytearray(b), lambda: B(b) == b,
    lambda: b in b"xa\x01by", lambda: B(b"a") in b,
    lambda: int.from_bytes(b, "big"), lambda: hashlib.md5(b).hexdigest(),
    lambda: struct.unpack("3s", b), lambda: b.decode(), lambda: str(b, "latin-1"),
    lambda: binascii.hexlify(b), lambda: base64.b64encode(b), lambda: zlib.crc32(b),
    lambda: zlib.decompress(B(zlib.compress(b))),
    lambda: bytes(memoryview(b)), lambda: b"%s" % b, lambda: b"%b" % b,
    lambda: re.match(b"a", b) is not None, lambda: re.sub(B(b"a"), B(b"z"), b),
    lambda: hash(b) == hash(b"a\x01b"), lambda: b + b"x", lambda: b"x" + b,
    lambda: b * 2, lambda: b[0], lambda: b[1:], lambda: list(b),
    lambda: b"a\x01bc".startswith(b), lambda: b"a\x01bc".find(b), lambda: b"zz".replace(b"z", b),
    lambda: io.BytesIO(b).read(), lambda: codecs.decode(b, "latin-1"), lambda: array.array("b", b),
    lambda: b.hex(), lambda: bytes.fromhex(B(b"61").decode()), lambda: b.split(B(b"\x01")),
    lambda: b.strip(B(b"a")), lambda: b.translate(None, B(b"a")), lambda: bytes.maketrans(B(b"a"), B(b"b")),
    lambda: float(B(b"1.5")), lambda: int(B(b"12")), lambda: complex(B(b"1j")) if False else 0,
    lambda: open(__import__("os").devnull, "wb").write(b),
    lambda: sorted([B(b"b"), B(b"a")]), lambda: max(T((1, 2)), T((1, 3))),
    lambda: isinstance(T((1,)), tuple), lambda: (1, 2) + T((3,)), lambda: T((1,)) + (2,),
    lambda: "%s-%s" % T(("a", "b")), lambda: dict(T((("a", 1),))), lambda: divmod(*T((7, 2))),
    lambda: isinstance(5, T((int, str))), lambda: "ab".startswith(T(("a",))), lambda: issubclass(bool, T((int,))),
    lambda: struct.pack("2b", *T((1, 2))), lambda: slice(*T((1, 2))), lambda: range(*T((3,))),
    lambda: getattr(T((1,)), "count")(1), lambda: zip(*T(((1, 2), (3, 4)))).__next__(),
    lambda: str.format("{}{}", *T(("x", "y"))), lambda: hash(T((1, 2))) == hash((1, 2)),
]
for i, t in enumerate(tests):
    try:
        print(i, repr(t()))
    except Exception as e:
        print(i, "ERR", type(e).__name__, e)

import collections.abc as cabc
class T(tuple):
    pass
print(issubclass(dict, (cabc.Mapping,)), issubclass(dict, (int, (str, cabc.Mapping))))
print(isinstance({}, (int, (str, cabc.Mapping))), isinstance({}, T((cabc.Mapping,))))
for a in [(1,), (int, 1), T((1,))]:
    try:
        print(issubclass(bool, a))
    except TypeError as e:
        print(e)
try:
    issubclass(1, (int,))
except TypeError as e:
    print(e)
print(issubclass(bool, T((int,))), b"abc".startswith(memoryview(b"a")), b"abc".endswith(T((b"c",))))
for a in [T((1,)), 1]:
    try:
        b"abc".startswith(a)
    except TypeError as e:
        print(e)

def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
