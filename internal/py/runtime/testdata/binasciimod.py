import base64
import binascii
import quopri


def err(f, *a, **k):
    try:
        return f(*a, **k)
    except Exception as e:
        return "%s: %s" % (type(e).__name__, e)


data = bytes(range(256)) + b"hello world =\t \n.end\r\n" * 3
print(sorted(k for k in dir(binascii) if not k.startswith("__")), binascii.Error.__mro__, binascii.Incomplete.__module__)
for chunk in (b"", b"a", b"ab", b"abc", data[:45], b"\x00" * 10):
    u = binascii.b2a_uu(chunk)
    print(u, binascii.a2b_uu(u) == chunk, binascii.b2a_uu(chunk, backtick=True))
print(binascii.a2b_uu(b""), binascii.a2b_uu(" "), err(binascii.a2b_uu, b"!\x7f"), err(binascii.a2b_uu, b"!!!!!x"), err(binascii.b2a_uu, b"x" * 46))
print(err(binascii.a2b_uu, "é"), err(binascii.a2b_uu, 5), err(binascii.b2a_uu, "s"), err(binascii.b2a_uu, b"x", True))
for chunk in (b"", b"a", b"ab", b"abc", b"abcd", data):
    e = binascii.b2a_base64(chunk)
    print(e[:60], binascii.a2b_base64(e) == chunk, binascii.b2a_base64(chunk, newline=False)[-3:])
for s in [b"YWJj", b"YW Jj\n", b"YWI=", b"YWI==", b"YWI=junk", b"YW=I", b"Y", b"YWJjZA", b"=YWJj", b"YWJj====", b"a!b@c#d", b"YQ==YQ==", b"YWJ", "YWJj"]:
    print(s, err(binascii.a2b_base64, s), err(binascii.a2b_base64, s, strict_mode=True))
print(err(binascii.a2b_base64, b"YQ", True), err(binascii.b2a_base64, b"x", 1), err(binascii.a2b_base64, "é"))
print(binascii.crc_hqx(b"123456789", 0), binascii.crc_hqx(data, 0xffff), binascii.crc_hqx(b"", 70000), err(binascii.crc_hqx, b"a"), binascii.crc_hqx(b"a", -1))
print(binascii.crc32(b"hello"), binascii.crc32(b"world", binascii.crc32(b"hello ")), binascii.crc32(data, 2**33 + 1), err(binascii.crc32, b"a", crc=1))
print(binascii.hexlify(b"\x01\xab\xff"), binascii.b2a_hex(b"abcdef", ":"), binascii.hexlify(b"abcdef", b"-", 2), binascii.hexlify(b"abcde", " ", -2),
      binascii.hexlify(data[:5], sep="é"), binascii.hexlify(b"ab", "x", 0), err(binascii.hexlify, b"ab", "xy"), err(binascii.hexlify, b"ab", 5),
      err(binascii.hexlify, b"ab", bytearray(b"x")), err(binascii.hexlify, b"ab", "€"), err(binascii.hexlify, b"ab", None), binascii.hexlify(data=b"\x10"))
print(b"\x01\xab\xff".hex(), b"abcdef".hex(":"), b"abcdef".hex(sep="-", bytes_per_sep=2), bytearray(b"abc").hex(" ", -1), memoryview(b"abc").hex(sep="."),
      err(b"ab".hex, "é"), err(b"ab".hex, b"\xff"), err(b"ab".hex, None), err(b"ab".hex, ":", "2"), err(b"ab".hex, ":", 2**40), err(b"ab".hex, nope=1))
print(binascii.unhexlify(b"01abFF"), binascii.a2b_hex("0a0B"), err(binascii.unhexlify, b"abc"), err(binascii.unhexlify, b"zz"), err(binascii.unhexlify, "é1"))
qp_inputs = [b"hello", b"a=b", b"tab\tend\t", b"trailing space ", b"line1\nline2 \nline3", b"crlf\r\nline \r\n", b"\x00\x80\xff", b"x" * 100,
             b"under_score and space", b".\n", b"a" * 74 + b"=b", data]
for s in qp_inputs:
    enc = binascii.b2a_qp(s)
    print(enc[:90], binascii.a2b_qp(enc) == s, binascii.b2a_qp(s, quotetabs=True)[:40], binascii.b2a_qp(s, istext=False)[:40], binascii.b2a_qp(s, header=True)[:40])
print(binascii.a2b_qp(b"a=3Db=\nc=\r\nd==e=zz=4"), binascii.a2b_qp("a_b", header=True), binascii.a2b_qp(b"=4a=4A=\n"), err(binascii.a2b_qp, b"x", 1, 2))
print(quopri.encodestring(data[:80]), quopri.decodestring(b"caf=C3=A9"), base64.b64encode(data[:20]), base64.b85encode(b"hello"), base64.b32encode(b"hello"))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
