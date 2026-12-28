# A decoding error handler may replace the exception's object: decoding goes on in the new bytes.
import codecs

calls = [0]


def replace_with_long(exc):
    calls[0] += 1
    if calls[0] > 50:
        raise RuntimeError("handler called again and again: the new object was not used")
    exc.object = b"\x00" * 8
    return ("\ufffd", exc.start)


codecs.register_error("t.replace_with_long", replace_with_long)
for enc in "utf-16", "utf-32", "utf-16-le", "utf-32-be", "utf-8", "ascii", "utf-7":
    calls[0] = 0
    src = b"\x00" if enc.startswith("utf-16") or enc.startswith("utf-32") else b"\xff"
    try:
        print(enc, ascii(src.decode(enc, "t.replace_with_long")), calls[0])
    except Exception as e:
        print(enc, type(e).__name__, e)


def bad_object(exc):
    exc.object = "not bytes"
    return ("", exc.end)


codecs.register_error("t.bad_object", bad_object)
try:
    b"\xff".decode("utf-8", "t.bad_object")
except TypeError as e:
    print("TypeError", e)


def past_new_end(exc):
    exc.object = b"ab"
    return ("", 5)


codecs.register_error("t.past_new_end", past_new_end)
try:
    b"\xff\xff\xff\xff\xff\xff".decode("utf-8", "t.past_new_end")
except IndexError as e:
    print("IndexError", e)

seen = []


def record(exc):
    seen.append((exc.object, exc.start, exc.end))
    return ("?", exc.end)


codecs.register_error("t.record", record)
print(ascii(b"\xff\xfe\x00\xd8A\x00".decode("utf-16", "t.record")), seen)

# The built-in handlers check the object's type, and surrogatepass knows the UTF spellings.
for h in codecs.replace_errors, codecs.ignore_errors, codecs.backslashreplace_errors:
    for cls, obj in (UnicodeEncodeError, "a"), (UnicodeDecodeError, b"a"):
        e = cls("ascii", obj, 0, 1, "bad")
        e.object = []
        try:
            h(e)
        except TypeError as x:
            print(h.__name__, cls.__name__, "TypeError", x)
sp = codecs.lookup_error("surrogatepass")
for enc in "utf-8", "UTF8", "utf-16le", "utf_16_be", "UTF-32-LE", "utf32be", "utf-16", "utf-16x", "latin-1":
    try:
        print(enc, sp(UnicodeEncodeError(enc, "a\ud800b", 1, 2, "x")), sp(UnicodeDecodeError(enc, bytearray(b"a" + "\ud800".encode(enc, "surrogatepass") + b"b"), 1, 5, "x")) if enc[:5].lower().replace("_", "-") in ("utf-1", "utf-3") else "")
    except Exception as x:
        print(enc, type(x).__name__, x)
