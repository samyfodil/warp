def checksum(n):
    s = 0
    for i in range(n):
        s = (s * 31 + i) % 65521
    return s


print(checksum(100))

b = b"hello"
print(b, len(b), b[0], b[-1], b[1:3], b[::-1], b[::2], list(b), type(b).__name__)
print(b"a" b'b' rb"\n", b"\x00\xff\t\n\r'", b'"', b"'\"", B"\101\x41", br"\x41")
print(b"ab" + b"cd", b"ab" * 3, 2 * b"x", b"" * 5, bytes(3), bytes([65, 66, 67]), bytes(b"q"))
print(b == b"hello", b != b"hellp", b < b"help", b"abc" > b"ab", b"a" in b"cat", 97 in b"a", 98 in b"a")
print(b"x" == "x", hash(b"abc") == hash(b"abc"), {b"k": 1}[b"k"], sorted([b"b", b"a"]), max(b"zap"))
for c in b"hi":
    print(c, end=" ")
print([c for c in reversed(b"abc")])
print(b"Hello World".lower(), b"hi".upper(), b"aBc".swapcase(), b"  pad  ".strip(), b"xxhixx".strip(b"x"))
print(b"a,b,,c".split(b","), b"a b  c".split(), b"a,b,c".split(b",", 1), b"a,b,c".rsplit(b",", 1), b"k=v".partition(b"="))
print(b"-".join([b"a", b"b", bytearray(b"c")]), b"hello".find(b"l"), b"hello".rfind(b"l"), b"hello".find(b"z"), b"hello".count(b"l"), b"hello".index(108))
print(b"hello".startswith(b"he"), b"hello".endswith((b"x", b"lo")), b"hello".replace(b"l", b"L"), b"hello".replace(b"l", b"", 1))
print(b"123".isdigit(), b"abc".isalpha(), b"a1".isalnum(), b" \t".isspace(), b"abc".islower(), b"ABC".isupper(), b"".isdigit())
print(b"ab".center(6, b"*"), b"ab".ljust(4), b"ab".rjust(4, b"0"), b"\x01\xab".hex(), bytes.fromhex("01 ab ff"), bytearray.fromhex("4142"))
print("héllo €".encode(), "abc".encode("ascii"), "é".encode("latin-1"), "é".encode("ascii", "replace"), "é€x".encode("ascii", errors="ignore"))
print(b"h\xc3\xa9".decode(), b"abc".decode("ascii"), b"\xe9".decode("latin-1"), b"a\xffb".decode("utf-8", "replace"), b"a\xffb".decode(errors="ignore"))
print(bytes("hé", "utf-8"), bytes("x", encoding="ascii"), str(b"abc"), repr(b"q"), f"{b'z'}", "%s" % b"y")
for bad in [b"\xff", b"a\xe2\x82", b"\xe2\x28\xa1", b"\xc3\x28", b"\xed\xa0\x80"]:
    try:
        bad.decode()
    except UnicodeDecodeError as err:
        print("UnicodeDecodeError:", err)
for s, enc in [("é", "ascii"), ("aé€", "ascii"), ("€", "latin-1"), ("x", "nope")]:
    try:
        s.encode(enc)
    except UnicodeEncodeError as err:
        print("UnicodeEncodeError:", err)
    except LookupError as err:
        print("LookupError:", err)
ba = bytearray(b"abc")
ba.append(100)
ba.extend(b"ef")
ba.extend([103])
ba[0] = 65
ba[1:3] = b"XYZ"
print(ba, len(ba), ba[0], ba[-1], ba[1:4], type(ba).__name__, ba == b"AXYZdefg")
del ba[0]
del ba[::2]
print(ba, ba.pop(), ba.pop(0), ba)
ba.insert(0, 33)
ba.remove(33)
ba += b"!!"
ba *= 2
print(ba, bytes(ba), bytearray(), bytearray(2), bytearray([1, 2]), bytearray("hi", "ascii"))
ba.reverse()
c = ba.copy()
c.clear()
print(ba, c, ba.decode(), bytearray(b"x") + b"y", b"y" + bytearray(b"x"))
for i in range(300):
    ba.append(i % 256)
print(len(ba), ba[-3:], sum(ba))
print((1024).to_bytes(2, "big"), (1024).to_bytes(4, byteorder="little"), (-1).to_bytes(2, "big", signed=True), (255).to_bytes())
print(int.from_bytes(b"\x04\x00", "big"), int.from_bytes(b"\x00\x04", "little"), int.from_bytes(b"\xff\xff", "big", signed=True), int.from_bytes([1, 0]))
print((2**70).to_bytes(9, "big"), int.from_bytes(b"\x01" + bytes(9), "big"), ord(b"a"))
for f in [lambda: b"a" + "b", lambda: b"x"[5], lambda: bytes([256]), lambda: bytes("x"), lambda: (256).to_bytes(1, "big"),
          lambda: (-1).to_bytes(1, "big"), lambda: bytearray(b"a").append(300), lambda: hash(bytearray()), lambda: b"a"[0:1].index(b"z"),
          lambda: bytes.fromhex("zz"), lambda: b"abc"[str(1)], lambda: bytearray(b"a").pop(5)]:
    try:
        f()
    except (TypeError, ValueError, IndexError, OverflowError) as err:
        print(type(err).__name__ + ":", err)
match b"GET /":
    case b"GET /":
        print("get")
print({b"a", b"a", b"b"} == {b"a", b"b"}, frozenset([b"x"]), [b"x", bytearray(b"y")])
