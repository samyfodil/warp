def mix12(n):
    t = 0
    for i in range(n):
        t += i * 37 % 23
    return t


print(mix12(92))
import base64
import binascii
import hashlib
import zlib

h = hashlib.sha256()
h.update(b"a")
h2 = h.copy()
h2.update(b"b")
print(h.hexdigest()[:12], h2.hexdigest()[:12], h.name, h.digest_size, h.block_size, hashlib.new("sha1", b"q").hexdigest()[:8], sorted(hashlib.algorithms_guaranteed)[:3])
print(hashlib.md5(b"a").hexdigest(), hashlib.sha512(b"abc").hexdigest()[:16], hashlib.sha3_256(b"").hexdigest()[:16], len(hashlib.sha1().digest()))
try:
    hashlib.sha256("text")
except TypeError as e:
    print("TypeError:", e)
print(base64.b64encode(b"\xff\xfe"), base64.urlsafe_b64encode(b"\xff\xfe"), base64.b64decode(b"//4="), base64.b32encode(b"hi"), base64.b16encode(b"hi"), base64.standard_b64encode(b"a"))
print(base64.b64decode("aGk="), base64.urlsafe_b64decode("__4="), base64.b32decode(b"NBUQ===="), base64.b16decode("6869"), base64.encodebytes(b"x" * 60)[:10])
try:
    base64.b64decode("a")
except binascii.Error as e:
    print("Error", e, binascii.Error.__mro__[1].__name__)
try:
    base64.b64decode("aGk")
except binascii.Error as e:
    print("Error", e)
print(binascii.hexlify(b"ab", "-"), binascii.unhexlify("6162"), binascii.crc32(b"a", 1), binascii.b2a_hex(b"z"), binascii.b2a_base64(b"hi"))
try:
    binascii.unhexlify("abc")
except binascii.Error as e:
    print("Error", e)
print(zlib.crc32(b"abc"), zlib.adler32(b"abc"), zlib.decompress(zlib.compress(b"hello" * 3)), len(zlib.compress(b"a" * 100)) < 100)
import codecs
print(codecs.lookup_error("replace")(UnicodeEncodeError("ascii", "\xe9", 0, 1, "nope")))
for name in ("ignore", "replace", "backslashreplace", "xmlcharrefreplace", "namereplace", "surrogateescape", "surrogatepass", "strict"):
    for arg in (42, 2**31 - 2**16, 0.1, "x", ValueError("v")):
        try:
            codecs.lookup_error(name)(arg)
        except Exception as e:
            print(name, type(arg).__name__, type(e).__name__, e)
