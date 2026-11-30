def mix13(n):
    t = 0
    for i in range(n):
        t += i * 41 % 29
    return t


print(mix13(58))
import struct

print(struct.pack(">HI", 1, 2), struct.unpack("<h", b"\xff\xff"), struct.calcsize("<iqd"), struct.calcsize("iqd"), struct.calcsize("@bxh"), struct.calcsize("=bxh"))
print(struct.pack("<?xBc3s", True, 7, b"z", b"ab"), struct.unpack(">f", struct.pack(">f", 1.5)), struct.pack("!e", 1.0), struct.unpack("<e", b"\x00\x3c"), struct.pack("<e", 65504.0))
print(struct.unpack_from("<H", b"\x00\x01\x02", 1), list(struct.iter_unpack("<B", b"\x01\x02")), struct.Struct("<2H").unpack(b"\x01\x00\x02\x00"), struct.pack("<q", -1), struct.Struct(">i").size)
print(struct.pack("<5p", b"hello world"), struct.unpack("<5p", b"\x03abcd"), struct.pack("<d", 0.1), struct.unpack("<Q", b"\xff" * 8), struct.pack(">i", -2), struct.pack("@i", 1))
print(struct.pack("<hhl", 1, 2, 3), struct.unpack(">3B", b"abc"), struct.pack("<2s2s", b"a", b"bcd"), struct.unpack("<?", b"\x05"), struct.pack("<f", 3.14))
for bad in [lambda: struct.pack("<B", 300), lambda: struct.pack("<h", 40000), lambda: struct.pack("<q", 2**64), lambda: struct.pack("<i", "x"),
            lambda: struct.unpack("<i", b"\x00"), lambda: struct.pack("<2i", 1), lambda: struct.calcsize("<y"), lambda: struct.pack("<c", b"ab")]:
    try:
        bad()
    except struct.error as e:
        print("struct.error:", e)
buf = bytearray(8)
struct.pack_into("<HH", buf, 2, 1, 2)
print(buf, repr(struct.Struct("<H")).startswith("<_struct.Struct object at "))
