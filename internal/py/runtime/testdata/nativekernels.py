# Builtins whose calls a kernel answers in machine code (nativebuiltins.go), and the calls their
# kernels leave to Go: the answers and the reference counts must be the interpreter's.
import sys


class S(str):
    def lower(self):
        return "sub:" + str.lower(self)


def lowers(words):
    out = []
    for w in words:
        out.append(w.lower())
        out.append(w.upper())
    return out


def prefixes(words, p, q):
    n = 0
    for w in words:
        if w.startswith(p):
            n += 1
        if w.endswith(q):
            n += 10
    return n


def temps(words):
    out = []
    for w in words:
        out.append((w + "x").lower())
        out.append((w + "Y").upper())
        out.append(str.lower(w))
        out.append(str.upper(w))
    return out


def replaces(words):
    out = []
    for w in words:
        out.append(w.replace("a", "<a>"))
        out.append(w.replace("b", ""))
        out.append(w.replace("é", "e"))
        out.append(w.replace("ab", "X"))
        out.append(w.replace("l", "L", 1))
    return out


def counts(w):
    before = sys.getrefcount(w)
    for _ in range(50):
        v = w.lower()
        u = w.upper()
        t = w.startswith("a")
        x = w.replace("a", "A")
    del v, u, t, x
    return sys.getrefcount(w) - before


def errors(w):
    got = []
    for args in [(1,), (None,), ((1,),)]:
        try:
            w.startswith(*args)
        except TypeError as e:
            got.append(str(e))
    try:
        w.lower(1)
    except TypeError as e:
        got.append(str(e))
    try:
        str.lower(5)
    except TypeError as e:
        got.append(str(e))
    for name, args in [("istitle", (1,)), ("swapcase", (1,)), ("title", (1,)), ("capitalize", (1,)), ("center", ()),
                       ("ljust", ("a",)), ("rjust", (1, "ab")), ("zfill", ())]:
        try:
            getattr(w, name)(*args)
        except TypeError as e:
            got.append(str(e))
    return got


def strops(ws):
    out = []
    for w in ws:
        out.append((w.find("b"), w.rfind("l"), w.count("l"), w.count(""), w.find("b", 1), w.strip(), w.lstrip("a"),
                    w.rstrip(" \t"), w.removeprefix("a"), w.removesuffix("c"), w.casefold(), w.isdigit(),
                    w.isdecimal(), w.isnumeric(), w.isalpha(), w.isalnum(), w.isspace(), w.isprintable(),
                    w.isascii(), w.isupper(), w.islower(), w.isidentifier(), w.istitle(), w.swapcase(), w.title(),
                    w.capitalize(), w.center(9), w.ljust(7, "*"), w.rjust(6), w.zfill(5), w.center(3, "\u00e9"),
                    w.split(), w.split("l"),
                    w.split("l", 1), w.rsplit(None, 1), w.rsplit("l", 1), w.rsplit(), w.partition("l"),
                    w.rpartition("l"), ",".join([w, w]), "".join(c for c in w), w.encode(),
                    w.encode("ascii", "ignore"), w.encode("utf-8").decode(), w.encode("latin-1").decode("ascii", "replace")))
        try:
            out.append(w.index("b"))
        except ValueError as e:
            out.append(str(e))
        try:
            out.append(w.rindex("b"))
        except ValueError as e:
            out.append(str(e))
        try:
            out.append(w.split(""))
        except ValueError as e:
            out.append(str(e))
        try:
            out.append("-".join([w, 1]))
        except TypeError as e:
            out.append(str(e))
    return out


consts = ["abc", "ABC", "aBc", "", "a", "Z", "hello world", "x" * 40, "héllo", "HÉLLO",
          "abc123", "ABC123", "a-b_c", "\x00ab", "tab\t"]
# Strings born at run time are counted (constants are immortal).
words = ["".join(list(w)) for w in consts] + consts + [S("Mixed")]
for _ in range(30):
    a = lowers(words)
    b = prefixes(words, "a", "c")
    c = prefixes(words, "", "")
    d = prefixes(words, "hé", "lo")
    e = temps(words)
    f = replaces(words)
    g = strops(words + ["  a b  c ", "x,y,,z", "\x1c sep\x1f", "", "Hello World", "snake_case_9", "9lives"])
print(a)
print(b, c, d)
print(e)
print(f)
print(g)
print(prefixes(words, ("a", "h"), "c"))
print(["abc".startswith("b", 1), "abc".endswith("b", 0, 2), "abc".startswith(("x", "a"))])
m = "".join(["a", "b", "c"])
print(counts(m), counts(m.upper()), counts(m.capitalize()), counts("abc"))
print(errors("abc"))
s = S("Hello")
print(s.lower(), s.upper(), s.startswith("He"), type(s.upper()).__name__)
