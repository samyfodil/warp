import csv, io, json, os, sys, time, types, codecs, unicodedata, string, contextvars, locale, hashlib, operator, array, enum
class S(str): pass
class E(enum.StrEnum):
    A = "a"
tests = [
 lambda: list(csv.reader(io.StringIO("a;b\n"), delimiter=S(";"))),
 lambda: csv.writer(io.StringIO(), lineterminator=S("\n")).writerow([1]),
 lambda: list(csv.reader([S("x,y")])),
 lambda: (lambda **k: k)(**{S("k"): 1}),
 lambda: compile("1", "f", S("eval")).co_name,
 lambda: type(S("T"), (), {}).__name__,
 lambda: types.SimpleNamespace(**{S("a"): 1}),
 lambda: repr(type("R", (), {"__repr__": lambda s: S("r!")})()),
 lambda: str(type("R", (), {"__str__": lambda s: S("s!")})()),
 lambda: format(type("F", (), {"__format__": lambda s, sp: S("f!")})(), ""),
 lambda: io.StringIO(S("init")).read(),
 lambda: io.StringIO().write(S("w")),
 lambda: json.loads(S('{"a": 1}')),
 lambda: json.dumps(S("q")),
 lambda: memoryview(b"ab").cast(S("B")).tolist(),
 lambda: hashlib.new(S("sha256"), b"x").hexdigest()[:8],
 lambda: hashlib.pbkdf2_hmac(S("sha256"), b"p", b"s", 1).hex()[:8],
 lambda: bytes.fromhex(S("41")), lambda: bytes(S("hi"), "ascii"), lambda: (1).to_bytes(2, S("big")),
 lambda: float.fromhex(S("0x1p1")), lambda: float.__getformat__(S("double")),
 lambda: time.strftime(S("%Y"), time.gmtime(0)), lambda: time.get_clock_info(S("monotonic")).monotonic,
 lambda: unicodedata.normalize(S("NFC"), S("é")),
 lambda: list(string.Formatter().parse(S("a{b}c"))),
 lambda: contextvars.ContextVar(S("v")).name,
 lambda: os.fspath(S("/tmp")), lambda: type(os.fspath(S("/tmp"))).__name__, lambda: os.path.exists(S("/tmp")),
 lambda: sys.intern(S("x")), lambda: getattr(types, S("SimpleNamespace")).__name__,
 lambda: operator.methodcaller(S("upper"))("a"),
 lambda: type("Q", (), {"__slots__": (S("x"),)})().__class__.__slots__,
 lambda: UnicodeEncodeError(S("ascii"), S("é"), 0, 1, S("bad")).reason,
 lambda: "{a}".format(**{S("a"): 1}),
 lambda: "a".split(E.A), lambda: "xay".partition(E.A), lambda: E.A in "abc", lambda: "-".join([E.A, "b"]),
 lambda: io.TextIOWrapper(io.BytesIO(b"x"), encoding=S("ascii")).read(),
 lambda: codecs.decode(b"x", S("ascii")),
 lambda: (lambda: 0).__code__.co_name,
]
for i, t in enumerate(tests):
    try:
        print(i, repr(t()))
    except Exception as e:
        print(i, type(e).__name__, e)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
