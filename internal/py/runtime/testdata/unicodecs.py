import codecs


def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))


def show(f):
    try:
        print(repr(f()))
    except Exception as e:
        print(type(e).__name__, e)


s = "aé€" + chr(0x1F600)
for enc in ["utf-8", "utf-16", "utf-16-le", "utf-16-be", "utf-32", "utf-32-be", "utf-7", "latin-1", "cp1252", "cp437", "mac-roman", "koi8-r", "iso8859-15", "unicode_escape", "raw_unicode_escape", "utf-8-sig", "ascii"]:
    show(lambda: s.encode(enc))
    show(lambda: s.encode(enc, "replace").decode(enc))
for enc in ["cp1252", "utf-16", "latin-1", "utf-7"]:
    show(lambda: bytes(range(0x7c, 0xa4)).decode(enc, "backslashreplace"))
print(codecs.lookup("UTF8").name, codecs.lookup("latin1").name, codecs.lookup("CP1252").name, codecs.lookup("ISO_8859-15").name)
show(lambda: codecs.lookup("nope"))
show(lambda: codecs.encode("abc", "rot13"))
show(lambda: codecs.encode(b"abc", "hex"))
show(lambda: codecs.decode(b"616263", "hex"))
show(lambda: codecs.encode(b"hello", "base64"))
show(lambda: codecs.decode(codecs.encode(b"hello world", "uu"), "uu"))
show(lambda: codecs.encode(b"a=b\xff", "quopri"))
show(lambda: "bücher".encode("punycode"))
show(lambda: b"bcher-kva".decode("punycode"))
show(lambda: "abc".encode("rot13"))
show(lambda: b"\xff".decode("utf-8"))
show(lambda: b"a\xc3".decode("utf-8"))
show(lambda: b"\x80abc".decode("ascii", "strict"))
show(lambda: "x€y".encode("cp437"))
show(lambda: b"\x81".decode("cp1252"))
show(lambda: b"\x00\xd8\x00\x00".decode("utf-16-le"))
show(lambda: b"\x00\x00\x11\x00".decode("utf-32-le"))
show(lambda: b"+AGEAYgBj-".decode("utf-7"))
show(lambda: b"+2D3eAA-".decode("utf-7"))
show(lambda: b"a+AGE".decode("utf-7"))
show(lambda: codecs.utf_7_decode(b"a+AGE", "strict", False))
show(lambda: codecs.utf_8_decode(b"a\xe2\x82", "strict", False))
show(lambda: codecs.utf_16_decode(b"\xff\xfea\x00b"))
show(lambda: codecs.utf_16_ex_decode(b"\xfe\xff\x00a", "strict", 0, True))
show(lambda: codecs.unicode_escape_decode(b"a\\x4"))
show(lambda: codecs.unicode_escape_decode(b"a\\x4", "strict", False))
show(lambda: codecs.unicode_escape_decode(b"\\u20ac\\n\\t\\101\\q"))
show(lambda: codecs.raw_unicode_escape_decode(b"\\u20ac\\\\u20ac\\x"))
show(lambda: codecs.escape_decode(b"\\x41\\n\\'"))
show(lambda: codecs.escape_decode(b"\\x4"))
show(lambda: codecs.escape_encode(b"a'\n\x00\xff"))
show(lambda: codecs.charmap_decode(b"\x00\x01\x02", "strict", {0: "A", 1: 0x42, 2: None}))
show(lambda: codecs.charmap_encode("ab", "strict", {ord("a"): 1, ord("b"): b"xy"}))


def handler(exc):
    return ("[%d:%d %s]" % (exc.start, exc.end, type(exc).__name__), exc.end)


codecs.register_error("mine", handler)
show(lambda: "a€b€€c".encode("ascii", "mine"))
show(lambda: b"a\xffb\xfe\xfdc".decode("utf-8", "mine"))
show(lambda: "a€".encode("ascii", "nonesuch"))
codecs.register_error("back", lambda e: ("<", -1) if e.end < len(e.object) else ("!", e.end))
show(lambda: "€x".encode("latin-1", "back"))
codecs.register_error("bad", lambda e: 5)
show(lambda: "€".encode("latin-1", "bad"))
codecs.register_error("far", lambda e: ("", 100))
show(lambda: "€".encode("latin-1", "far"))
for name in ["strict", "ignore", "replace", "backslashreplace", "xmlcharrefreplace", "surrogateescape", "surrogatepass"]:
    h = codecs.lookup_error(name)
    print(name, h.__name__)
    show(lambda: h(UnicodeEncodeError("ascii", "a\udc80€b", 1, 3, "r")))
    show(lambda: h(UnicodeDecodeError("utf-8", b"a\xed\xb2\x80\xffb", 1, 4, "r")))
    show(lambda: h(UnicodeTranslateError("a€b", 1, 2, "r")))
show(lambda: codecs.lookup_error("namereplace2"))
dec = codecs.getincrementaldecoder("utf-8")()
print(repr(dec.decode(b"\xe2")), repr(dec.decode(b"\x82")), repr(dec.decode(b"\xac", final=True)))
dec16 = codecs.getincrementaldecoder("utf-16")()
print(repr(dec16.decode(b"\xff")), repr(dec16.decode(b"\xfea")), repr(dec16.decode(b"\x00", final=True)))
enc = codecs.getincrementalencoder("utf-16")()
print(enc.encode("a"), enc.encode("b"), enc.encode("", final=True))
sig = codecs.getincrementaldecoder("utf-8-sig")()
print(repr(sig.decode(b"\xef\xbb")), repr(sig.decode(b"\xbfhi", final=True)))
print(codecs.BOM_UTF8, codecs.BOM_UTF16_LE, codecs.BOM_UTF32_BE)
e = UnicodeEncodeError("ascii", "a\xe9b", 1, 2, "nope")
print(e, e.start, e.end, e.object, e.encoding, e.reason, e.args)
e.end = 3
print(e)
print(UnicodeDecodeError("utf-8", bytearray(b"\xff\xfe"), 0, 1, "bad"))
print(UnicodeTranslateError("ab€", 2, 3, "tr"))
show(lambda: UnicodeEncodeError("ascii"))
show(lambda: UnicodeDecodeError("e", "a", 0, 1, "r"))
