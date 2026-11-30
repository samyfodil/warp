import copy
import hashlib
import random
import zlib


def h(b):
    # A gzip header's OS byte is the host's (3 Unix, 19 macOS, 10 Windows): hash it as Unix.
    if b[:2] == b"\x1f\x8b" and len(b) > 9:
        b = b[:9] + b"\x03" + b[10:]
    return hashlib.sha256(b).hexdigest()[:16] + ":" + str(len(b))


def err(f, *a, **k):
    try:
        r = f(*a, **k)
    except Exception as e:
        return "%s: %s" % (type(e).__name__, e)
    return r if not isinstance(r, bytes) or len(r) < 40 else h(r)


rnd = random.Random(7)
text = b"".join(b"line %d of some text, with words that repeat; " % (i % 97) for i in range(4000))
noise = bytes(rnd.getrandbits(8) for _ in range(70000))
mixed = text[:30000] + noise[:20000] + b"\0" * 9000 + text[5000:40000]
inputs = [b"", b"a", b"abc" * 3, text, noise, mixed, b"\xff" * 100000]

print(sorted(k for k in dir(zlib) if not k.startswith("__")))
print(zlib.ZLIB_VERSION, zlib.ZLIB_RUNTIME_VERSION, zlib.__version__, zlib.error.__mro__, zlib.error.__module__)
print(zlib.MAX_WBITS, zlib.DEFLATED, zlib.DEF_MEM_LEVEL, zlib.DEF_BUF_SIZE, zlib.Z_TREES, zlib.Z_FIXED, zlib.Z_BLOCK)

# checksums
for f in (zlib.crc32, zlib.adler32):
    print(f(b""), f(b"abc"), f(text), f(b"abc", 12345), f(b"abc", -1), f(b"abc", 2**40 + 3), f(memoryview(b"xyz")), f(bytearray(b"q")))
    print(err(f), err(f, b"a", 1, 2), err(f, "s"), err(f, b"a", 1.5), err(f, b"a", value=1), err(f, memoryview(b"abcdef")[::2]))
a = zlib.adler32(text[:1000])
print(zlib.adler32(text[1000:], a) == zlib.adler32(text), zlib.crc32(text[7:], zlib.crc32(text[:7])) == zlib.crc32(text))

# one-shot
for data in inputs:
    for level in (-1, 0, 1, 2, 4, 6, 9):
        c = zlib.compress(data, level)
        assert zlib.decompress(c) == data
        print(level, h(c), end=" ")
    print()
for wbits in (9, 12, 15, -9, -15, 25, 31):
    c = zlib.compress(mixed, 6, wbits)
    print(wbits, h(c), zlib.decompress(c, wbits) == mixed, zlib.decompress(c, wbits, 1) == mixed)
print(h(zlib.compress(data=b"x")) if False else "", err(zlib.compress, b"x", level=10), err(zlib.compress, b"x", wbits=8), err(zlib.compress, b"x", wbits=40))
print(err(zlib.compress), err(zlib.compress, "str"), err(zlib.compress, b"x", 1, 2, 3), err(zlib.compress, b"x", lvl=1), err(zlib.compress, data=b"x"))
print(err(zlib.compress, b"x", 2**31), err(zlib.compress, b"x", "1"), err(zlib.compress, b"x", 1.0), err(zlib.compress, b"x", level=True))
good = zlib.compress(text)
print(err(zlib.decompress, good[:-1]), err(zlib.decompress, good[:20]), err(zlib.decompress, b"garbage!"), err(zlib.decompress, b""))
print(err(zlib.decompress, good, -15), err(zlib.decompress, good, 9), err(zlib.decompress, good, 47) == text, err(zlib.decompress, good, 32) == text)
print(err(zlib.decompress, good, bufsize=-1), err(zlib.decompress, good, bufsize=0) == text, err(zlib.decompress, good, 15, 2**63), err(zlib.decompress, good, 100))
print(err(zlib.decompress, good + b"trailing") == text, err(zlib.decompress, zlib.compress(b"x", 0, -15) + b"zz", -15))
bad = bytearray(good)
bad[100] ^= 0x55
print(err(zlib.decompress, bytes(bad)))
bad = bytearray(good)
bad[-2] ^= 1
print(err(zlib.decompress, bytes(bad)))
d = zlib.compressobj(zdict=b"some text with words")
print(err(zlib.decompress, d.compress(text[:500]) + d.flush()))

# compressobj streams
for level, wbits, mem, strat in [(-1, 15, 8, 0), (0, 15, 8, 0), (1, -12, 2, 0), (9, 31, 9, 1), (6, 15, 1, 2), (3, 15, 5, 3), (5, 9, 8, 4), (2, 10, 3, 0)]:
    co = zlib.compressobj(level, zlib.DEFLATED, wbits, mem, strat)
    out = []
    for i, data in enumerate(inputs):
        out.append(co.compress(data))
        out.append(co.flush([zlib.Z_NO_FLUSH, zlib.Z_SYNC_FLUSH, zlib.Z_FULL_FLUSH, zlib.Z_PARTIAL_FLUSH, zlib.Z_BLOCK][i % 5]))
    out.append(co.flush())
    blob = b"".join(out)
    print(level, wbits, mem, strat, [len(x) for x in out[:6]], h(blob), zlib.decompress(blob, wbits) == b"".join(inputs))
    print(err(co.compress, b"more"), err(co.flush), err(co.flush, zlib.Z_SYNC_FLUSH), err(co.copy), err(co.flush, zlib.Z_NO_FLUSH))

co = zlib.compressobj(zdict=text[:2000])
c1 = co.compress(text[100:5000]) + co.flush()
print(h(c1), err(zlib.decompress, c1))
dco = zlib.decompressobj(zdict=text[:2000])
print(dco.decompress(c1) == text[100:5000], dco.eof)
dco = zlib.decompressobj()
print(err(dco.decompress, c1), dco.eof, dco.unused_data, dco.unconsumed_tail)
raw = zlib.compressobj(wbits=-15, zdict=b"abcabc")
c2 = raw.compress(b"abcabcabc" * 10) + raw.flush()
print(h(c2), zlib.decompressobj(-15, zdict=b"abcabc").decompress(c2) == b"abcabcabc" * 10, err(zlib.decompressobj(-15).decompress, c2))
print(err(zlib.compressobj, wbits=31, zdict=b"x"), err(zlib.compressobj, zdict=None), err(zlib.compressobj, zdict="s"), err(zlib.compressobj, 1, 2))
print(err(zlib.compressobj, memLevel=10), err(zlib.compressobj, strategy=5), err(zlib.compressobj, 1, 8, 15, 8, 0, b"", 7), err(zlib.compressobj, bogus=1))
print(err(zlib.decompressobj, 7), err(zlib.decompressobj, zdict=1), err(zlib.decompressobj, -15, zdict=memoryview(b"abc")) is not None, err(zlib.decompressobj, 15, b"", 1))

# copies
co = zlib.compressobj(4)
head = co.compress(mixed[:40000])
cc = co.copy()
c3 = copy.copy(co)
c4 = copy.deepcopy(co)
t1 = co.compress(mixed[40000:]) + co.flush()
t2 = cc.compress(mixed[40000:]) + cc.flush()
print(t1 == t2, h(head + t1), zlib.decompress(head + t1) == mixed, type(c3).__name__, type(c4).__name__, err(co.copy), err(cc.copy, 1), err(cc.__deepcopy__))
do = zlib.decompressobj()
part = do.decompress(head + t1[:100])
dc = do.copy()
print(h(part + do.decompress(t1[100:])), h(part + dc.decompress(t1[100:])), do.eof, dc.eof)
print(err(do.flush), err(do.copy), do.eof)

# decompressobj max_length, tails, unused data
blob = zlib.compress(text) + b"EXTRA"
do = zlib.decompressobj()
chunks = []
while not do.eof:
    chunks.append(do.decompress(do.unconsumed_tail or blob[:0] if chunks else blob, 3000))
    if len(chunks) > 200:
        break
print(len(chunks), [len(c) for c in chunks[:4]], b"".join(chunks) == text, do.unused_data, do.unconsumed_tail, do.eof)
print(do.decompress(b"more"), do.unused_data, err(do.decompress, b"x", -1), err(do.decompress, "x"), err(do.decompress), err(do.decompress, b"", max_length=2**70))
do = zlib.decompressobj()
out = b"".join(do.decompress(blob[i:i + 7]) for i in range(0, len(blob), 7))
print(out == text, do.unused_data, do.eof, do.flush(), err(do.flush, 0), err(do.flush, 2, 3))
do = zlib.decompressobj()
x = do.decompress(blob[:2000], 10)
print(len(x), len(do.unconsumed_tail), h(do.flush()), do.unconsumed_tail, do.eof)
do = zlib.decompressobj()
x = do.decompress(blob[:-9])
print(h(x), do.eof, h(do.flush(1)), do.eof, do.unconsumed_tail)
do = zlib.decompressobj()
print(err(do.decompress, b"not zlib data at all"), err(do.decompress, b"x"), err(do.flush), do.eof)
do = zlib.decompressobj(wbits=-15)
print(err(do.decompress, zlib.compress(b"q" * 50, 9, -15)), do.eof, err(do.decompress, b"tail"), do.unused_data)
do = zlib.decompressobj(zdict=b"wrong dictionary")
print(err(do.decompress, c1))
do = zlib.decompressobj(31)
gz = zlib.compress(text, 9, 31)
print(do.decompress(gz) == text, do.eof, (gz[:9] + b"\x03").hex(), gz[9] in (3, 10, 19))

# _ZlibDecompressor
zd = zlib._ZlibDecompressor()
print(type(zd), zd.eof, zd.needs_input, zd.unused_data)
parts = []
data = zlib.compress(mixed) + b"after"
parts.append(zd.decompress(data[:1000], 500))
print(len(parts[0]), zd.needs_input, zd.eof)
parts.append(zd.decompress(b"", 70000))
print(len(parts[1]), zd.needs_input)
parts.append(zd.decompress(data[1000:]))
print(b"".join(parts) == mixed, zd.eof, zd.needs_input, zd.unused_data, err(zd.decompress, b"x"))
zd = zlib._ZlibDecompressor(wbits=-15, zdict=b"abcabc")
print(zd.decompress(c2) == b"abcabcabc" * 10, zd.eof)
zd = zlib._ZlibDecompressor()
print(err(zd.decompress, b"garbage data"), err(zd.decompress, b"x"), zd.eof, zd.needs_input)
zd = zlib._ZlibDecompressor()
print(len(zd.decompress(data=zlib.compress(text), max_length=100)), zd.needs_input, len(zd.decompress(b"")), zd.needs_input, zd.eof)
print(err(zlib._ZlibDecompressor, 1, 2, 3), err(zlib._ZlibDecompressor, wbits=99), err(zlib._ZlibDecompressor, bad=1), err(zlib._ZlibDecompressor, 2**40))
print(err(zlib._ZlibDecompressor, -15, zdict=5), err(zlib._ZlibDecompressor, 15, wbits=15), err(zlib._ZlibDecompressor().decompress))

# the types
co, do = zlib.compressobj(), zlib.decompressobj()
print(type(co), type(do), type(co).__name__, type(co).__module__, type(co).__qualname__)
print(err(type(co)), err(type(do)), err(type, "X", (type(co),), {}), err(type, "Y", (type(zd),), {}))
print(sorted(k for k in vars(type(co)) if not k.startswith("__") or k in ("__copy__", "__deepcopy__")))
print(sorted(k for k in vars(type(do)) if not k.startswith("__") or k in ("__copy__", "__deepcopy__")))
print(sorted(k for k in vars(type(zd)) if not k.startswith("__") or k == "__new__"))
print(err(setattr, do, "eof", True), err(setattr, zd, "needs_input", 1), type(vars(type(do))["eof"]).__name__)
print(err(type(co).compress, do, b"x"), err(type(do).flush, co))

# level 0 stored blocks follow the output buffer's block sizes
big = noise * 8
print(h(zlib.compress(big, 0)), h(zlib.compressobj(0).compress(big)))
co = zlib.compressobj(0)
print([len(co.compress(noise[:n])) for n in (10, 70000, 200000)], len(co.flush()))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
