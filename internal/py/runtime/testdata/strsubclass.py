class S(str): pass
s = S(",")
tests = [
 lambda: "a,b".split(s), lambda: "a,b".rsplit(s), lambda: ",".join([S("a"), "b"]), lambda: "abc".startswith(S("a")),
 lambda: "abc".endswith((S("c"),)), lambda: "abc".find(S("b")), lambda: "abc".index(S("c")), lambda: "abc".count(S("b")),
 lambda: "abc".replace(S("b"), S("x")), lambda: "abc".partition(S("b")), lambda: "abc".rpartition(S("b")),
 lambda: "  x ".strip(S(" ")), lambda: "x".center(5, S("*")), lambda: "abc".removeprefix(S("a")), lambda: "abc".removesuffix(S("c")),
 lambda: S("b") in "abc", lambda: "a" + S("b"), lambda: "%s" % S("q"), lambda: "{}".format(S("z")), lambda: "ab".translate({97: S("x")}),
 lambda: str.maketrans(S("a"), S("b")), lambda: "a\tb".expandtabs(), lambda: "abc".lstrip(S("a")), lambda: "abc".rstrip(S("c")),
 lambda: "x".zfill(3), lambda: "a.b".split(S(".")), lambda: int(S("12")), lambda: float(S("1.5")), lambda: S("Ab").lower(),
 lambda: "abc" < S("abd"), lambda: hash(S("x")) == hash("x"), lambda: {S("k"): 1}["k"], lambda: ord(S("a")), lambda: chr(97) == S("a"),
 lambda: "a".encode(S("utf-8")), lambda: b"a".decode(S("ascii")), lambda: getattr(object(), S("__class__")), lambda: sorted([S("b"), "a"]),
 lambda: "abc".ljust(5, S("-")), lambda: "abc".rjust(5, S("-")), lambda: S("ab").title(), lambda: max(S("ab")), lambda: list(S("ab")),
 lambda: "a b".split(S(" "), 1), lambda: "ab".casefold(), lambda: open.__name__ == S("open"), lambda: isinstance(S("a"), str),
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
