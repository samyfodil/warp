import re
import sys

ADDR = re.compile(r" at 0x[0-9a-fA-F]+")


class Meta(type):
    def __instancecheck__(cls, obj):
        return obj == 42

    def __subclasscheck__(cls, sub):
        return sub is int


class WithMeta(metaclass=Meta):
    pass


class A:
    x = 1


class B(A):
    pass


class C(B):
    def __getattr__(self, name):
        if name == "dyn":
            return 7
        raise AttributeError(name)


class D:
    def __getattribute__(self, name):
        if name == "boom":
            raise ValueError("boom")
        return object.__getattribute__(self, name)

    def __len__(self):
        return 3

    def __call__(self):
        return 1


class S(str):
    def lower(self):
        return "overridden"


class L(list):
    def __len__(self):
        return 99


class Prop:
    @property
    def p(self):
        raise KeyError("p")


def big():
    return "x" * 200


VALUES = [
    0, 1, -1, True, None, 1.5, 3 + 4j, "", "a", "ABC", "Hello World", "héllo", "\U0001f600x", "İ",
    "ß", "x" * 40, b"bytes", bytearray(b"ba"), [], [1, 2], (), (1, "a"), {}, {"a": 1}, set(), frozenset([1]),
    A(), B(), C(), D(), S("MiXed"), L([1]), Prop(), A, B, C, int, str, type, object, len, WithMeta, range(3),
    lambda: 0, big(),
]
CLASSES = [int, str, A, B, C, object, type, list, dict, tuple, (int, str), (A, (B, list)), WithMeta, bool, ()]
NAMES = ["x", "dyn", "p", "boom", "__class__", "__len__", "lower", "nope", "__dict__", ""]
STRARGS = ["", "a", "A", "lo", "l", "é", "x" * 40, "o W", 1, None]


def show(v):
    try:
        return type(v).__name__ + ":" + ADDR.sub("", repr(v))[:60]
    except Exception as e:
        return "R!" + type(e).__name__


def call(f, *a):
    try:
        return show(f(*a))
    except BaseException as e:
        return "E:" + type(e).__name__ + ":" + ADDR.sub("", str(e))[:50]


def run_isinstance():
    out = []
    for v in VALUES:
        for c in CLASSES:
            out.append(call(isinstance, v, c))
            out.append(call(issubclass, v, c))
    out.append(call(isinstance, 1))
    out.append(call(isinstance, 1, 2))
    out.append(call(isinstance, 1, (int, 2)))
    out.append(call(issubclass, int, (str, 2)))
    return out


def run_type_len_callable_str():
    out = []
    for v in VALUES:
        out.append(call(type, v))
        out.append(call(len, v))
        out.append(call(callable, v))
        out.append(call(str, v))
    out.append(call(type))
    out.append(call(len))
    out.append(call(callable))
    return out


def run_attr():
    out = []
    for v in VALUES:
        for n in NAMES:
            out.append(call(hasattr, v, n))
            out.append(call(getattr, v, n))
            out.append(call(getattr, v, n, "dflt"))
    out.append(call(hasattr, 1, 2))
    out.append(call(getattr, 1, 2, 3))
    out.append(call(hasattr, 1))
    return out


def run_str():
    out = []
    for v in VALUES + ["ABC", "aXbXc", "café"]:
        if isinstance(v, (str, S)) or v in (1, None):
            for m in ("lower", "upper"):
                out.append(call(lambda: getattr(v, m)()))
    for s in ("abc", "aXbXc", "Hello Hello", "héllo", "\U0001f600\U0001f600", "", "x" * 40, S("aa")):
        for old in STRARGS:
            for new in STRARGS:
                out.append(call(s.replace, old, new))
                out.append(call(s.replace, old, new, 1))
                out.append(call(s.replace, old, new, 0))
                out.append(call(s.replace, old, new, -1))
        for p in STRARGS + [("a", "x"), ("", "q")]:
            out.append(call(s.startswith, p))
            out.append(call(s.startswith, p, 1))
            out.append(call(s.startswith, p, 1, 2))
            out.append(call(s.endswith, p))
    out.append(call(S("MiXed").lower))
    out.append(call(str.lower, S("MiXed")))
    out.append(call(str.lower, 5))
    out.append(call(str.lower))
    out.append(call(str.replace, "abc", "b"))
    return out


def d_lower(s, p):
    return s.lower()


def d_upper(s, p):
    return s.upper()


def d_startswith(s, p):
    return s.startswith(p)


def d_endswith(s, p):
    return s.endswith(p)


def d_replace(s, p):
    return s.replace(p, "-")


def d_lower1(s, p):
    return s.lower(p)


def d_isinstance(s, p):
    return isinstance(s, p)


def d_issubclass(s, p):
    return issubclass(s, p)


def d_len(s, p):
    return len(s)


def d_type(s, p):
    return type(s)


def d_callable(s, p):
    return callable(s)


def d_str(s, p):
    return str(s)


def d_hasattr(s, p):
    return hasattr(s, "x") or hasattr(s, p)


def d_getattr(s, p):
    return getattr(s, "x", p)


def d_dictget(s, p):
    return {"a": 1, 2: 3}.get(s, p)


STRMORE = (
    lambda s, p: s.find(p), lambda s, p: s.rfind(p), lambda s, p: s.index(p), lambda s, p: s.rindex(p),
    lambda s, p: s.count(p), lambda s, p: s.strip(p), lambda s, p: s.lstrip(p), lambda s, p: s.rstrip(p),
    lambda s, p: s.removeprefix(p), lambda s, p: s.removesuffix(p), lambda s, p: s.split(p),
    lambda s, p: s.split(p, 1), lambda s, p: s.rsplit(p), lambda s, p: s.rsplit(p, 1), lambda s, p: s.partition(p),
    lambda s, p: s.rpartition(p), lambda s, p: p.join([s, s]), lambda s, p: s.join([p, "x"]),
)
# STRSELF take the str alone.
STRSELF = (
    lambda s: s.strip(), lambda s: s.lstrip(), lambda s: s.rstrip(), lambda s: s.casefold(), lambda s: s.isdigit(),
    lambda s: s.isdecimal(), lambda s: s.isnumeric(), lambda s: s.isalpha(), lambda s: s.isalnum(),
    lambda s: s.isspace(), lambda s: s.isprintable(), lambda s: s.isascii(), lambda s: s.isupper(),
    lambda s: s.islower(), lambda s: s.isidentifier(), lambda s: s.istitle(), lambda s: s.swapcase(),
    lambda s: s.title(), lambda s: s.capitalize(), lambda s: s.center(9), lambda s: s.ljust(7), lambda s: s.rjust(6),
    lambda s: s.zfill(5), lambda s: s.split(), lambda s: s.rsplit(),
    lambda s: s.join((s, "y", s)), lambda s: s.encode(), lambda s: s.encode("ascii"), lambda s: s.encode().decode(),
    lambda s: s.encode("utf-8", "strict").decode("utf-8"), lambda s: s.split()[0] is s if s.split() else None,
)
DIRECT = (d_lower, d_upper, d_startswith, d_endswith, d_replace, d_lower1) + STRMORE
GENERIC = (d_isinstance, d_issubclass, d_len, d_type, d_callable, d_str, d_hasattr, d_getattr, d_dictget)


def direct(s, p):
    out = []
    for fn in DIRECT:
        try:
            out.append(show(fn(s, p)))
        except BaseException as e:
            out.append("E:" + type(e).__name__)
    return out


def run_generic():
    out = []
    for v in VALUES + ["a", 2, (1, 2)]:
        for c in CLASSES + ["a", 2, None]:
            for fn in GENERIC:
                try:
                    out.append(show(fn(v, c)))
                except BaseException as e:
                    out.append("E:" + type(e).__name__ + ":" + ADDR.sub("", str(e))[:40])
    return out


def run_direct():
    out = []
    for s in ("abc", "ABC", "aBc", "", "hello world", "HELLO", "h\u00e9llo", "\u00c9COLE", "\U0001f600", "x" * 40, S("aa"), S("AA"),
              "  a b  ", "a,b,,c", "snake_case", "9x", "123"):
        for fn in STRSELF:
            try:
                out.append(show(fn(s)))
            except BaseException as e:
                out.append("E:" + type(e).__name__)
        for p in ("a", "A", "lo", "", "\u00e9", 1, None, ("a", "b"), ",", " "):
            out.extend(direct(s, p))
    return out


def run_dict():
    d = {"a": 1, 2: "b", None: 0, (1, 2): 3}
    e = {}
    out = []
    for k in ["a", 2, None, (1, 2), "zz", 1.0, True, [], {}, 2.0]:
        out.append(call(d.get, k))
        out.append(call(d.get, k, "dflt"))
        out.append(call(e.get, k))
    out.append(call(d.get))
    out.append(call(d.get, 1, 2, 3))
    out.append(call(lambda: list(d.values())))
    out.append(call(lambda: list(e.values())))
    out.append(call(lambda: list(d.values(1))))
    out.append(call(lambda: len(d.values())))
    return out


class DL(list):
    pass


class DD(dict):
    pass


def copied(l):
    return l.copy()


def run_coll():
    out = []
    dicts = ({}, {"a": 1}, {"a": 1, 2: "b", None: [0], (1, 2): 3}, dict.fromkeys(range(9)), DD(x=1))
    for d in dicts:
        out.append(call(lambda: list(d.keys())))
        out.append(call(lambda: list(d.values())))
        out.append(call(lambda: list(d.items())))
        out.append(call(lambda: len(d.keys()) + len(d.items())))
        out.append(call(lambda: "a" in d.keys()))
        out.append(call(lambda: d.keys(1)))
        out.append(call(lambda: d.items(None)))
        k = d.keys()
        d["late"] = 9
        out.append(call(lambda: sorted(map(str, k))))
        del d["late"]
    lists = ([], [1], [1, "a", None], list(range(17)), [[1], (2,)], DL([3, 4]))
    for l in lists:
        c = copied(l)
        out.append(show(c))
        out.append(c is l)
        out.append(type(c).__name__)
        c.append(c)
        out.append(len(c))
        c.pop()
        for i in range(9):
            c.append(i)
        c.append(l)
        out.append(len(c))
        out.append(show(c[:5]))
        out.append(call(lambda: l.copy(1)))
        out.append(call(lambda: l.append()))
        out.append(call(lambda: l.append(1, 2)))
    for l in lists:
        c = copied(l)
        out.append(call(lambda: c.pop()))
        out.append(call(lambda: c.pop(0)))
        out.append(call(lambda: c.pop(-1)))
        out.append(call(lambda: c.pop(100)))
        out.append(call(lambda: c.pop(True)))
        c.insert(0, "first")
        c.insert(-1, "near")
        c.insert(100, "last")
        c.insert(-100, "front")
        c.extend([1, (2,)])
        c.extend(("t",))
        c.extend(c)
        c.extend([])
        out.append(show(c))
        out.append(call(lambda: c.extend(5)))
        out.append(call(lambda: c.insert("x", 1)))
        shared = ["s", 1, None, l]
        shared.clear()
        out.append(show(shared))
        mine = [[i] for i in range(3)]
        mine.clear()
        out.append(show(mine))
    out.append(call(lambda: [].pop()))
    for seq in ([1, "a", 2.0, "a", None, (1,), 3], (1, "a", 2.0, "a", None, (1,), 3)):
        for x in (1, "a", 2.0, None, (1,), 3, "z", True):
            out.append(call(lambda: seq.index(x)))
            out.append(call(lambda: seq.index(x, 2)))
            out.append(call(lambda: seq.index(x, -3, -1)))
            out.append(seq.count(x))
        plain = type(seq)(v for v in seq if type(v) in (int, str, type(None)))
        for x in (1, "a", None, 3, "z", True, 2.0):
            out.append(plain.count(x))
        out.append(call(lambda: seq.index()))
        out.append(call(lambda: seq.count(1, 2)))
    for rv in ([], [1], [1, "a", None], list(range(9))):
        rv.reverse()
        out.append(show(rv))
    out.append(call(lambda: [].reverse(1)))
    for x in ("a", 3, 2.0, "z", (1,)):
        r = [1, "a", 2.0, "a", None, (1,), 3]
        out.append(call(lambda: r.remove(x)))
        out.append(show(r))
    return out


class Lz:
    _wrapped = None
    def __init__(self, target):
        self._wrapped = target
    def __getattribute__(self, name):
        if name == "_wrapped":
            return super().__getattribute__(name)
        value = super().__getattribute__(name)
        if not getattr(value, "_mask_wrapped", True):
            raise AttributeError
        return value
    def __getattr__(self, name):
        val = getattr(self._wrapped, name)
        self.__dict__[name] = val
        return val
    def meth(self):
        return "meth"


class Tgt:
    DEBUG = False
    def tz(self):
        return "UTC"


def run_attrmore():
    out = []
    lz = Lz(Tgt())
    for o in (A(), B(), Lz(Tgt()), lz, D()):
        for name in ("x", "meth", "DEBUG", "_wrapped", "tz", "nope", "__class__"):
            out.append(call(lambda: getattr(o, name)))
            out.append(call(lambda: object.__getattribute__(o, name)))
            out.append(call(lambda: getattr(o, name)() if callable(getattr(o, name, None)) else None))
    for i in range(3):
        out.append((lz.DEBUG, lz.meth(), lz._wrapped.tz()))
    out.append(call(lambda: object.__getattribute__(lz, 1)))
    out.append(call(lambda: object.__getattribute__(lz)))
    for v in ("s", [], (), {}, b"b", 1, None):
        for name in ("encode", "__len__", "append", "keys", "real", "nope"):
            out.append(hasattr(v, name))
    for v in (b"", b"abc", b"x" * 50):
        out.append(len(v))
    out.append(show("".encode("iso-8859-1")))
    out.append("".encode() is bytes())
    out.append(show(S("safe").encode("utf-8")))
    out.append(show("".join([S("a"), "b", S("")])))
    out.append(show("-".join((S("only"),))))
    out.append(type("".join([S("only")])).__name__)
    return out


class BB(bytes):
    pass


def run_more():
    out = []
    for sep in (b"", b",", b"--", BB(b"+")):
        for seq in ([], [b"a"], [b"a", b"", b"bc"], (b"x", b"y"), [BB(b"s"), b"t"], [b"a", "b"], [b"a", 1], "ab"):
            out.append(call(lambda: show(sep.join(seq))))
    for s in (b"", b"a b", b"  a\tb\n c  ", b"a,,b,", b",", BB(b"x y")):
        for args in ((), (None,), (b",",), (b",", 1), (None, 0), (b",", -1), (b"",), (1,), (b",", "1"), (b",", 1, 2)):
            out.append(call(lambda: show(s.split(*args))))
            out.append(call(lambda: show(s.rsplit(*args))))
        out.append(show([p for p in s.split(b",") if not p]))
    for d in ({}, {"a": 1}, {1: [2], (3,): "x"}, DD(y=2)):
        c = d.copy()
        out.append((show(c), c is d, type(c).__name__, c == d))
        c["new"] = 1
        out.append(("new" in d, len(c)))
        c.clear()
        out.append((show(c), len(d)))
        out.append(call(lambda: d.copy(1)))
        out.append(call(lambda: c.clear(1)))
    for s in (b"a b  c", b"x,y,,z", b""):
        out.append(show(s.rsplit()))
        out.append(show(s.rsplit(b",")))
        out.append(show(s.rsplit(b",", 1)))
    for d in ({}, {"a": 1}, {1: [2], (3,): "x"}):
        c = d.copy()
        out.append((show(c), c is d, c == d))
    held = [1]
    nested = {"k": held}
    nested.clear()
    out.append(show(held))
    for v in (None, 1, "s", b"b", [], (), {}, A, len, held):
        out.append(id(v) == id(v))
        out.append(call(lambda: id()))
    out.append(id([]) is not None and id(held) != id(nested))
    for v in ([], [1, 2], (), (1, "a"), "", "ab", "é", DL([5]), {1: 2}, b"xy", 3):
        it = call(lambda: iter(v))
        out.append(type(it).__name__ if not isinstance(it, str) else it)
        out.append(call(lambda: list(iter(v))))
    it = iter([1, 2])
    out.append(iter(it) is it)
    out.append(call(lambda: iter()))
    return out


def run_iters():
    import itertools
    out = []
    for v in ([], [1, 2, 3], (), (1, "a"), "ab", range(3), DL([5, 6]), {1: 2}, 3, None):
        it = call(lambda: reversed(v))
        out.append(type(it).__name__ if not isinstance(it, str) else it)
        out.append(call(lambda: list(reversed(v))))
    l = [1, 2, 3, 4]
    it = reversed(l)
    out.append(next(it))
    del l[:]
    out.append(call(lambda: list(it)))
    out.append(call(lambda: list(it)))
    t = (1, 2)
    it = reversed(t)
    out.append(call(lambda: (next(it), next(it), list(it), list(it))))
    out.append(call(lambda: reversed()))
    out.append(call(lambda: reversed([1], [2])))
    chain = itertools.chain
    out.append(call(lambda: list(chain([1]))))
    out.append(call(lambda: list(chain([1], (2,)))))
    out.append(call(lambda: list(chain("ab", {3: 4}, [], ()))))
    out.append(call(lambda: list(chain([1], [2], [3], [4], [5]))))
    out.append(call(lambda: list(chain(1, [2]))))
    out.append(call(lambda: list(chain(DL([7]), {}.values(), {5: 6}.items()))))
    out.append(call(lambda: list(chain())))
    out.append(call(lambda: type(chain([1], [2])).__name__))
    c = chain((1, 2), [3])
    out.append(call(lambda: (next(c), list(c), list(c))))
    out.append(call(lambda: chain([1], x=2)))
    return out


class Plain:
    pass


class Tag(str):
    pass


def run_ctors():
    import _thread
    out = []
    for v in (0, 7, -3, True, False, "12", "-45", "+6", "007", "123456789012345678", "1234567890123456789",
              "", "-", "1_0", " 5", "5 ", "x", "\u0661", 2.5, [1], None, Tag("8")):
        out.append(call(lambda: int(v)))
    out.append(call(lambda: int()))
    out.append(call(lambda: int("10", 2)))
    for a in ((3,), (1, 4), (5, 0, -2), (0, 9, 3), (True, 3), (1, 2, 0), (1.0,), (), (1, 2, 3, 4)):
        out.append(call(lambda: list(range(*a))))
    for a in (([5, 6],), ((7,), 2), ("ab", -1), (iter([1, 2]),), ({1: 2},), ([1], "x"), (3,), ()):
        out.append(call(lambda: list(enumerate(*a))))
    e = enumerate(x for x in "ab")
    out.append(call(lambda: (next(e), list(e))))
    o = object()
    out.append(call(lambda: (type(o).__name__, o is not object(), hasattr(o, "x"))))
    out.append(call(lambda: object(1)))
    p = Plain()
    p.y = 2
    out.append(call(lambda: (type(p).__name__, p.y, vars(Plain()))))
    out.append(call(lambda: Plain(1)))
    for v in ("abc", "", Tag("q")):
        t = Tag(v)
        out.append(call(lambda: (type(t).__name__, str(t), t == v, len(t), t + "!")))
    out.append(call(lambda: Tag(5)))
    out.append(call(lambda: Tag()))
    me = _thread.get_ident()
    out.append(call(lambda: (type(me).__name__, me == _thread.get_ident(), me == __import__("threading").get_ident())))
    out.append(call(lambda: _thread.get_ident(1)))
    return out


def run_sets():
    out = []
    s = set()
    keys = ["a", "b", 1, 2, None, (1, "x"), True, 1.0, "a" + "", (1, "x"), 0, False, ()]
    for k in keys:
        out.append(call(lambda: (s.add(k), len(s))))
    out.append(call(lambda: s.add([])))
    out.append(call(lambda: s.add()))
    out.append(call(lambda: s.add(1, 2)))
    out.append(call(lambda: frozenset([1]).add(2)))
    big = set()
    for i in range(200):
        big.add(i * 7)
        big.add("k" + str(i))
    for i in range(0, 200, 3):
        big.discard(i * 7)
    for i in range(300):
        big.add(i * 7)
    out.append(call(lambda: (len(big), sorted(x for x in big if type(x) is int)[:5])))
    for k in (7, "k1", "absent", None, (1, 2), 2.5, [1]):
        ss = {7, "k1", None, (1, 2), 2.5}
        out.append(call(lambda: (ss.remove(k), sorted(map(repr, ss)))[1]))
        out.append(call(lambda: (ss.discard(k), len(ss))[1]))
    out.append(call(lambda: set().remove()))
    out.append(call(lambda: set().discard(1, 2)))
    for sv in ([], [1], [3, 1, 2], [2.5, 1, -0.0], ["b", "a", "é"], [(2, "x"), (1, "y")], [3, "a"], [2, 1] * 20):
        out.append(call(lambda: sorted(sv)))
        out.append(call(lambda: sorted(sv, reverse=True)))
        out.append(call(lambda: sorted(sv, key=repr)))
        out.append(call(lambda: (sv.sort(), sv)[1]))
        out.append(call(lambda: (sv.sort(key=repr, reverse=True), sv)[1]))
    out.append(call(lambda: sorted()))
    out.append(call(lambda: sorted(1)))
    out.append(call(lambda: [].sort(1)))
    out.append(call(lambda: sorted([1], foo=1)))
    # Machine code answers sorted only for a list of fewer than two items, and a call that finds the
    # allocation buffer or the births log full goes to Go, which leaves room for the next: these calls,
    # back to back at one site, are answered whatever the heap held before them.
    for i in range(8):
        sorted([i])
    dd = {1: "a", "k": None, (1, 2): 3}
    for k in (1, "k", (1, 2), "none", 1.0, True, [1]):
        out.append(call(lambda: dd.get(k)))
        out.append(call(lambda: dd.get(k, "dflt")))
        out.append(call(lambda: dict(dd).pop(k)))
        out.append(call(lambda: dict(dd).pop(k, 0)))
        out.append(call(lambda: dict(dd).setdefault(k)))
        out.append(call(lambda: dict(dd).setdefault(k, 5)))
    out.append(call(lambda: dd.get()))
    out.append(call(lambda: dd.get(1, 2, 3)))
    out.append(call(lambda: dd.pop()))
    out.append(call(lambda: dd.setdefault()))
    fs = frozenset(["p", "q", 3, (1,)])
    for k in ["a", "zz", 1, 3, 9, None, (1, "x"), (1,), True, 1.0, "p", "a" + "b"]:
        out.append(call(lambda: (k in s, k in fs, k in big)))
    out.append(call(lambda: [] in s))
    shown = lambda x: (type(x).__name__, len(x), sorted(map(repr, x)))
    for a in ((), ((1, 2),), ([1, "a", None],), ([1, 1, 2],), ("ab",), ((1, True),), ([[]],), (range(3),),
              ([1, 2, 3, 4, 5],), ([(1,), 2],), ({1: 2},), (1, 2)):
        out.append(call(lambda: shown(set(*a))))
    for i in (1, 2):
        out.append(call(lambda: shown({i, i + 1})))
        out.append(call(lambda: shown({i, True})))
        out.append(call(lambda: shown({"a", "b" * i, "a"})))
        out.append(call(lambda: shown({None, i, (i,)})))
        out.append(call(lambda: shown({i, 2, 3, 4, 5})))
        out.append(call(lambda: {[]}))
    return out


def run_deques():
    from collections import deque

    class SubDeque(deque):
        pass

    out = []
    for d in (deque(), deque([1, "a"]), SubDeque([None]), deque(range(9)), deque([[1]], maxlen=2)):
        for i in range(12):
            out.append(call(lambda: (d.append(i), d.appendleft(-i), len(d))))
            out.append(call(lambda: (d.pop(), d.popleft(), bool(d))))
            if i % 4 == 0:
                out.append(call(lambda: d.append((i, "t"))))
        while d:
            out.append(call(lambda: d.popleft()))
        out.append(call(lambda: d.pop()))
        out.append(call(lambda: d.popleft()))
        out.append(call(lambda: d.append()))
        out.append(call(lambda: d.append(1, 2)))
        out.append(call(lambda: d.pop(0)))
        out.append(call(lambda: (bool(d), repr(d))))
    return out


def run_ctxvars():
    import contextvars

    seen = contextvars.ContextVar("seen")
    dflt = contextvars.ContextVar("dflt", default=("d",))
    out = []
    for i in range(10):
        out.append(call(lambda: seen.get()))
        out.append(call(lambda: seen.get(i)))
        out.append(call(lambda: dflt.get()))
        out.append(call(lambda: dflt.get(None)))
        tok = seen.set([i])
        out.append(call(lambda: seen.get()))
        out.append(call(lambda: contextvars.copy_context().run(seen.get)))
        out.append(call(lambda: contextvars.Context().run(seen.get, -1)))
        if i % 3 == 0:
            seen.reset(tok)
        out.append(call(lambda: seen.get(1, 2)))
        out.append(call(lambda: dflt.get(default=1)))
    return out


def run_nums():
    out = []
    ints = [0, -1, True, 7, 2**62, -2**70, (1 << 200) + 12345]
    floats = [-0.0, 1.5, 5e-324, 2.0**100, float("inf"), float("nan")]
    for x in ints:
        out.append(call(lambda: x.bit_length()))
        out.append(call(lambda: x.bit_count()))
        out.append(call(lambda: x.conjugate()))
        out.append(call(lambda: x.__ceil__()))
        out.append(call(lambda: x.__floor__()))
        out.append(call(lambda: x.__trunc__()))
        out.append(call(lambda: x.is_integer()))
        out.append(call(lambda: x.as_integer_ratio()))
        out.append(call(lambda: x.bit_length(1)))
        out.append(call(lambda: bin(x)))
        out.append(call(lambda: oct(x)))
        out.append(call(lambda: hex(x)))
    for f in floats:
        out.append(call(lambda: f.is_integer()))
        out.append(call(lambda: f.conjugate()))
        out.append(call(lambda: f.__trunc__()))
        out.append(call(lambda: f.__floor__()))
        out.append(call(lambda: f.__ceil__()))
        out.append(call(lambda: f.as_integer_ratio()))
        out.append(call(lambda: f.hex()))
        out.append(call(lambda: f.hex(1)))
    for z in (0j, 1 + 2j, complex(float("nan"), -0.0)):
        out.append(call(lambda: z.conjugate()))
        out.append(call(lambda: z.conjugate(1)))
    for c in (65, 233, 0x10FFFF, 0x110000, -1, 2**70, "a", None):
        out.append(call(lambda: chr(c)))
    for c in ("a", "\u20ac", "\U0001f600", "", "ab", b"a", bytearray(b"z"), b"ab", 1):
        out.append(call(lambda: ord(c)))
    out.append(call(lambda: chr()))
    out.append(call(lambda: ord(1, 2)))
    out.append(call(lambda: hex()))
    out.append(call(lambda: bin("a")))
    out.append(call(lambda: oct(1.5)))
    return out


def run_nums_direct():
    out = []
    for i in range(40):
        x = i - 5
        out.append((x.bit_length(), x.bit_count(), x.conjugate(), x.__ceil__(), x.__floor__(), x.__trunc__(), x.is_integer(), x.as_integer_ratio(), bin(x), oct(x), hex(x)))
        f = x + 0.5
        out.append((f.is_integer(), f.conjugate(), f.__trunc__(), f.__floor__(), f.__ceil__(), f.as_integer_ratio(), f.hex()))
        out.append((chr(65 + i), ord("a"), ord(b"a")))
    return out


def bs_upper(s):
    return s.upper()


def bs_lower(s):
    return s.lower()


def bs_swapcase(s):
    return s.swapcase()


def bs_capitalize(s):
    return s.capitalize()


def bs_title(s):
    return s.title()


def bs_istitle(s):
    return s.istitle()


def bs_isascii(s):
    return s.isascii()


def bs_isalnum(s):
    return s.isalnum()


def bs_isalpha(s):
    return s.isalpha()


def bs_isdigit(s):
    return s.isdigit()


def bs_isspace(s):
    return s.isspace()


def bs_islower(s):
    return s.islower()


def bs_isupper(s):
    return s.isupper()


def bs_strip(s):
    return s.strip()


def bs_lstrip(s):
    return s.lstrip()


def bs_rstrip(s):
    return s.rstrip()


def bs_copy(s):
    return s.copy()


def bs_clear(s):
    return s.clear()


def bs_reverse(s):
    return s.reverse()


def bs_pop(s):
    return s.pop()


BYTESELF = (
    bs_upper, bs_lower, bs_swapcase, bs_capitalize, bs_title, bs_istitle, bs_isascii, bs_isalnum, bs_isalpha, bs_isdigit, bs_isspace, bs_islower, bs_isupper, bs_strip, bs_lstrip, bs_rstrip, bs_copy, bs_clear, bs_reverse, bs_pop,
)
BYTEARG = (
    lambda s, p: s.find(p),
    lambda s, p: s.rfind(p),
    lambda s, p: s.index(p),
    lambda s, p: s.rindex(p),
    lambda s, p: s.count(p),
    lambda s, p: s.count(p, 1, 9),
    lambda s, p: s.find(p, None, -2),
    lambda s, p: s.startswith(p),
    lambda s, p: s.endswith(p),
    lambda s, p: s.strip(p),
    lambda s, p: s.lstrip(p),
    lambda s, p: s.rstrip(p),
    lambda s, p: s.ljust(20, p),
    lambda s, p: s.rjust(20, p),
    lambda s, p: s.center(21, p),
    lambda s, p: s.zfill(p),
    lambda s, p: s.join([p, s]),
    lambda s, p: s.join((p,)),
    lambda s, p: s.replace(p, s),
    lambda s, p: s.replace(p, b'-', 1),
    lambda s, p: s.translate(None, p),
    lambda s, p: s.removeprefix(p),
    lambda s, p: s.removesuffix(p),
    lambda s, p: (s.append(p), s)[1],
    lambda s, p: (s.extend(p), s)[1],
    lambda s, p: (s.insert(1, p), s)[1],
    lambda s, p: (s.remove(p), s)[1],
    lambda s, p: (s.pop(p), s)[1],
)
BYTERAWS = (b"Hello World lo", b"  ab c  ", b"123", b"", b"+12", b"\xe9\xffAb")
BYTEPS = (b"o", b"", b"l", 5, 108, None, "s", bytearray(b"lo"), (b"He", b"x"), memoryview(b"o"), 2**70, -1)


def run_bytes():
    out = []
    for mk in (bytes, bytearray):
        for raw in BYTERAWS:
            for fn in BYTESELF:
                out.append(call(fn, mk(raw)))
            for p in BYTEPS:
                for fn in BYTEARG:
                    out.append(call(fn, mk(raw), p))
    return out


def run_numcore():
    out = []
    for i in range(40):
        x = i - 20
        f = x + 0.5
        out.append((abs(x), abs(f), min(x, 3), max(x, 3, 7), min([x, 1, 2]), max((x, 2.5)), sum([x, 1, 2]), sum((f, 1)), divmod(x, 7), divmod(x, -3)))
        out.append((round(f), round(x), round(f, 1), pow(2, i % 9), pow(x, 3), pow(2, 70 + i), min(f, x), max([f, x, 0]), sum([x, f]), pow(x, 2, 7)))
    return out


def run_bytespieces():
    out = []
    for i in range(30):
        s = b"a b,c  d\n\tx\r\ny" * (i % 4 + 1)
        a = bytearray(s)
        out.append((s.split(), s.rsplit(b",", 1), s.split(maxsplit=2), s.splitlines(), s.splitlines(True), s.partition(b","), s.rpartition(b" "), s.expandtabs(4)))
        out.append((s.decode(), s.decode("latin-1"), a.split(), a.rsplit(None, 1), a.splitlines(), a.partition(b","), a.rpartition(b"x"), a.expandtabs(), a.decode("ascii")))
    return out


def run_mathf():
    import math

    def g(*vs):
        return tuple("%.10g" % v for v in vs)

    def err(fn, *a):
        try:
            return g(fn(*a))
        except Exception as e:
            return (type(e).__name__, str(e))

    out = []
    for i in range(40):
        n = i - 20
        x = n / 7
        out.append(g(math.sqrt(abs(x)), math.exp(x), math.expm1(x), math.sin(x), math.cos(x), math.tan(x), math.atan(x), math.sinh(x), math.cosh(x), math.tanh(x)))
        out.append(g(math.asinh(x), math.cbrt(x), math.fabs(x), math.degrees(x), math.radians(x), math.log(abs(x) + 1), math.log2(abs(n) + 1), math.log10(abs(n) + 1), math.log1p(abs(x)), math.log(abs(n) + 2, 3)))
        out.append(g(math.atan2(x, 2.0), math.atan2(n, 3), math.pow(abs(x), 1.5), math.pow(2, n), math.copysign(x, -1), math.hypot(x, 3), math.hypot(x, n, 2.5), math.asin(x / 4), math.acos(x / 4), math.acosh(abs(x) + 1)))
        out.append((math.floor(x), math.ceil(x), math.trunc(x), math.floor(n), math.ceil(n), math.trunc(n), math.floor(x * 1e15), math.ceil(-x * 1e15), math.isnan(x), math.isinf(x), math.isfinite(x), math.isnan(float("nan")), math.isinf(-float("inf")), math.isfinite(n), math.ulp(x), math.ulp(n), math.ulp(x * 1e300), math.ldexp(x, n), math.ldexp(x + 0.1, n - 1060), math.ldexp(n, 3)))
        out.append((g(math.atanh(x / 4)), err(math.sqrt, n), err(math.log, n), err(math.log, x), err(math.exp, n * 40), err(math.pow, n, x), err(math.acos, n), err(math.log, 4, 1), err(math.sinh, n * 40), err(math.floor, float("inf")), err(math.ceil, float("nan")), err(math.ldexp, x, n * 60), err(math.ldexp, x, 2 ** 70), err(math.ldexp, x, 1.0)))
        out.append(g(math.erf(x), math.erfc(x), math.exp2(x), math.gamma(x + 0.5), math.lgamma(x + 0.25), math.fmod(x, 1.5), math.remainder(x, 1.5), math.nextafter(x, 0), math.fsum([x, 0.1, n])))
        out.append((math.frexp(x), math.modf(x), math.isclose(x, x + 1e-10), math.isclose(x, n, abs_tol=0.5), err(math.gamma, float(n)), err(math.fmod, x, 0.0)))
        out.append((err(math.sqrt), err(math.sqrt, 1, 2), err(math.atan2, 1), err(math.log), err(math.log, 1, 2, 3), err(math.sqrt, "a"), err(math.exp, None), err(math.floor, 2.0 ** 70), err(math.hypot, 2 ** 70, 1.5), err(math.log, 2 ** 2000), err(math.log10, 10 ** 400), err(math.sqrt, 10 ** 400)))
    out.append(tuple(repr(f(2 ** 1030 // d)) for f in (math.log, math.log2, math.log10) for d in (2, 8, 9, 10, 11)))
    return out


def run_mathint():
    import math

    class Idx:
        def __init__(self, v):
            self.v = v

        def __index__(self):
            return self.v

    class Flt:
        def __float__(self):
            return 2.5

    def call(f, *a, **k):
        try:
            r = f(*a, **k)
        except Exception as e:
            return (type(e).__name__, str(e))
        return (type(r).__name__, r.hex() if isinstance(r, float) else r)

    out = []
    ints = [0, 1, -1, 7, -12, 18, 360, 2**31, 2**32 + 1, 2**62 - 1, -(2**62), 2**62, 2**63, 2**70, -(2**70), True, Idx(6), Idx(-4), 1.5, "a", None]
    for i in range(6):
        for a in ints:
            out.append((call(math.gcd, a), call(math.lcm, a), call(math.isqrt, a), call(math.factorial, a % 25 if isinstance(a, int) and a > 25 else a)))
            for b in ints[:12]:
                out.append((call(math.gcd, a, b), call(math.lcm, a, b), call(math.comb, a % 90 if isinstance(a, int) and a > 90 else a, b % 40 if isinstance(b, int) and b > 40 else b), call(math.perm, a % 90 if isinstance(a, int) and a > 90 else a, b % 40 if isinstance(b, int) and b > 40 else b)))
    for n in range(0, 70):
        out.append((math.factorial(n % 24), math.comb(n, n // 2), math.perm(n, n // 3), math.perm(n % 25), math.isqrt(n * n * n * 977), math.gcd(n, 360, 84), math.lcm(n, 6, 4)))
    for n in range(70):
        out.append((math.prod([n, 3, 5]), math.prod([n, 1.5, 2]), math.prod((n, 2)), math.dist([n, 1.5], [3, 4.5]), math.dist((n, 2, 7), (1.0, 2.5, 3)), math.sumprod([n, 2, 3], [4, 5, 6]), math.sumprod([n * 0.5, 1.5, 2], [2.0, 3, 0.1]), math.sumprod((n, 2.5), (3, 1.5))))
    for n in (2**31 - 1, 2**31, 2**52 + 1, 2**62 - 1, 2**62, 10**30):
        for d in (-1, 0, 1):
            m = (n + d) ** 2
            out.append(math.isqrt(m - 1) if m else 0)
            out.append(math.isqrt(m))
    prods = [[], [1], [2, 3, 4], [2**31, 2**30], [2**31, 2**31], [2**62 - 1, 1], [2**62 - 1, -1], [3] * 39, [3] * 40, [-3] * 39, [1.5, 2], [2, 1.5, 3], [0, 1.5], [-0.0, 1], [1.5, 2**70], [True, 2], [1, "a"], [1e308, 10, 0.1], ["a", 2], (3, 4), range(1, 8), iter([2, 3]), [1.5, 2**1100]]
    for i in range(6):
        for v in prods:
            if isinstance(v, list):
                out.append((call(math.prod, v), call(math.prod, v, start=2), call(math.prod, v, start=2.5), call(math.prod, v, start=True)))
            else:
                out.append(call(math.prod, v))
    fs = [[], [0.1] * 10, [1e100, 1.0, -1e100], [1e308, 1e308], [1e308, 1e308, -1e308], [float("inf"), 1], [float("inf"), float("-inf")], [float("nan"), 1], [2**70, 1.5], [1, 2, "a"], [True, 0.5], [0.1, 0.2, 0.3], [1e16, 1.0, 1.0, -1e16], [5e-324] * 3, [1e-5, 1, 2**-60], [float(i) / 7 for i in range(60)], Flt and [Flt()], [2.0**53, -0.5, -(2.0**-54)], [2.0**53, 1.0, 2.0**-100], [2.0**53 + 10.0, 1.0, 2.0**-100], [2.0**53 - 4.0, 0.5, 2.0**-54], [1.0 / n for n in range(1, 1001)], [(-1.0) ** n / n for n in range(1, 1001)], [1e-16, 1.0, 1e300, 1e-300, -1e300]]
    for i in range(6):
        for v in fs:
            out.append(call(math.fsum, v))
    pts = [([], []), ([1], [2]), ([3, 4], [0, 0]), ([1.5, 2.5], [0.5, 0.25]), ([1e200, 1e200], [0, 0]), ([1e-200, 1e-200], [0, 0]), ([1e308, 1e308], [0, 0]), ([float("inf"), 1], [0, 0]), ([float("nan"), 1], [0, 0]), ([1], [2, 3]), ([2**70, 1], [0, 0]), ([True], [False]), ([1e-300] * 5, [2e-300] * 5), ([0.1] * 30, [0.3] * 30), ([float(i) * 1.1 for i in range(1, 40)], [float(i) / 3 for i in range(1, 40)]), ([2**53 + 2, 1], [0, 0]), ([5e-324, 5e-324], [0, 0]), (["a"], [1])]
    for i in range(6):
        for p, q in pts:
            out.append((call(math.dist, p, q), call(math.dist, tuple(p), tuple(q))))
    sps = [([], []), ([1], [2]), ([1, 2, 3], [4, 5, 6]), ([1.5, 2], [2, 3]), ([0.1, 0.2, 0.3], [0.4, 0.5, 0.6]), ([2**70, 2], [3, 2**65]), ([1e100, 1.0, -1e100], [1.0, 1.0, 1.0]), ([1e308, 1e308], [10, 10]), ([float("inf"), 1], [2, 1]), ([float("nan"), 1], [1, 1]), ([1], [1, 2]), ([True, 2], [3, False]), (["a", "b"], [2, 3]), ([1, 2.5, 3], [4, 5, 6]), ([1, 2, 3, 4.5], [1, 2, 3, 4]), ([2**62, 2**62], [2, 2]), ([2**31] * 3, [2**31] * 3), ([0.1] * 50, [0.1] * 50), ([float(i) / 3 for i in range(1, 30)], [float(i) * 7 for i in range(1, 30)]), ([-0.0], [1]), ([1e-320, 3e-320], [1, 1]), ([3, 2**62, 5], [7, 8, 9])]
    for i in range(6):
        for p, q in sps:
            out.append((call(math.sumprod, p, q), call(math.sumprod, tuple(p), tuple(q))))
    for i in range(6):
        out.append((call(lambda: math.prod([2, 3], 2)), call(lambda: math.prod([2.5], 2, 3)), call(lambda: math.prod()), math.prod([2, 3], start=2), math.prod((2, 2.5), start=-1)))
        out.append((math.dist((0.0, 0.0), (2.0**1022, 1.0)).hex(), math.dist((0.0, 1.0), (2.0**1023 * 1.5, 3.0**600)).hex(), math.dist([2.0**1022, 0.5], [-2.0**1022, 0.0]).hex()))
        out.append((math.sumprod([1.0, 1e16, -1e16], [1.0, 1.0, 1.0]), math.sumprod((0.1, 1e300, -1e300), (3, 1.0, 1.0)), math.sumprod([1, 2.5, 1e16, -1e16], [3, 1.0, 1.0, 1.0])))
        # sumprod's exact integer lane takes ints that fit a C long: 2**30 does everywhere, 2**70 nowhere
        # (2**62 would only where a long is 64 bits, not on Windows).
        out.append((math.sumprod([True, 0.5, 1e16, -1e16], [1, 1.0, 1.0, 1.0]), math.sumprod([2**30, 1.0, 1e100, -1e100], [1, 1.0, 1.0, 1.0]), math.sumprod([2**30, 2**30, 1.0, 1e100, -1e100], [1, -1, 1.0, 1.0, 1.0]), math.sumprod([2**70, 1.0, 1e100, -1e100], [1, 1.0, 1.0, 1.0])))
    return out


def run_fpy():
    import operator

    class Box:
        def __bool__(self):
            return False

    class SS(set):
        pass

    def c0(f):
        try:
            return show(f())
        except BaseException as e:
            return "E:" + type(e).__name__ + ":" + ADDR.sub("", str(e))[:50]

    out = []
    seqs = [[], [0], [1, 0], [0, 1], (0, 0), (1, 2, ""), [0.0, -0.0], [None, ""], ["0"], [[]], [[0]], [Box()], [2**70, 0], [object()], [b"", b"a"], (1, (), 2), {0: 1}, {1}, range(3), "ab", 5, None]
    for i in range(6):
        for x in seqs:
            out.append((c0(lambda: any(x)), c0(lambda: all(x)), c0(lambda: operator.truth(x)), c0(lambda: operator.not_(x))))
        out.append((c0(lambda: any()), c0(lambda: all([1], [2])), c0(lambda: operator.truth()), c0(lambda: operator.not_(1, 2))))
        sets = [set(), {1}, {1, 2}, {2, 3}, frozenset({1}), frozenset(), {"a"}, {1.0}, {True}, {(1, 2)}, set(range(20)), SS({1})]
        for a in sets:
            for b in sets + [[1], (1, 2), range(3), {1: 2}, "a", None, 1]:
                out.append((c0(lambda: a.isdisjoint(b)), c0(lambda: a.issubset(b)), c0(lambda: a.issuperset(b))))
            out.append((c0(lambda: a.isdisjoint()), c0(lambda: a.issubset(a, a)), c0(lambda: a.issuperset())))
        for src in ([], [1, 2], [1, 2, 3, 4], list(range(30)), [1.5, 2], [(1, 2), 3]):
            s = set(src)
            out.append((c0(lambda: s.clear()), sorted(map(repr, s)), len(s)))
            s.add(7)
            s.add(8)
            out.append((sorted(map(repr, s)), c0(lambda: s.pop())))
        for mk in (lambda: {}, lambda: {"a": 1}, lambda: {"a": 1, "b": [2], (1, 2): None}, lambda: dict.fromkeys(range(20)), lambda: {1: 1, 2.5: "x", "k": b"v"}):
            d = mk()
            for j in range(4):
                out.append((c0(lambda: d.popitem()), len(d)))
            out.append(c0(lambda: d.popitem(1)))
        d = {"a": 1, "b": 2, "c": 3}
        del d["c"]
        del d["b"]
        out.append((c0(lambda: d.popitem()), c0(lambda: d.popitem())))
        for b in (b"", b"\x00\xff", bytes(range(40)), b"a" * 100):
            out.append((c0(lambda: b.hex()), c0(lambda: b.hex("-")), c0(lambda: b.hex("-", 2)), c0(lambda: b.hex(1))))
        for ba in (bytearray(b"xyz"), bytearray(), bytearray(range(40))):
            out.append((c0(lambda: ba.hex()), c0(lambda: ba.hex("-")), c0(lambda: ba.hex("-", 2)), c0(lambda: ba.hex(1))))
        for args in ((1, 2, "big"), (258, 2, "little"), (256, 1, "big"), (-1, 2, "big"), (0, 0, "big"), (5, 2, "x"), (5, -1, "big"), (True, 1, "big"), (2**70, 16, "big"), (2**59, 8, "big"), (2**59, 8, "little"), (5, 4, b"big"), (5, 4.0, "big"), (0, 64, "little"), (255, 1, "little")):
            out.append((c0(lambda: args[0].to_bytes(args[1], args[2])), c0(lambda: args[0].to_bytes(args[1]))))
        out.append((c0(lambda: (5).to_bytes()), c0(lambda: (5).to_bytes(1, "big", 1))))
        for a, b in ((1, 2), (2, 1), (3, 3), (True, 1), (False, True), (1, 1.0), (1.5, 2), ("a", "b"), (None, None), (2**70, 1), (-5, 5), (0, False), (2**60, -2**60)):
            out.append((c0(lambda: operator.eq(a, b)), c0(lambda: operator.ne(a, b)), c0(lambda: operator.lt(a, b)), c0(lambda: operator.le(a, b)), c0(lambda: operator.gt(a, b)), c0(lambda: operator.ge(a, b))))
        out.append((c0(lambda: operator.eq(1)), c0(lambda: operator.lt(1, 2, 3))))
        for seq in ([10, 20, 30], (10, 20, 30), [], (), "abc", {0: "z"}, [[1], "a"], b"abc"):
            for ix in (0, 1, 2, -1, -3, -4, 3, True, 1.0, "a", None):
                out.append(c0(lambda: operator.getitem(seq, ix)))
        out.append((c0(lambda: operator.getitem([1])), c0(lambda: operator.getitem([1], 0, 1))))
    return out


def churn():
    for i in range(2):
        for fn in (run_isinstance, run_type_len_callable_str, run_attr, run_str, run_direct, run_generic, run_dict, run_coll, run_attrmore, run_more, run_iters, run_ctors, run_sets, run_deques, run_ctxvars, run_bytes, run_numcore, run_bytespieces, run_mathf, run_mathint, run_fpy):
            fn()


def main():
    churn()
    for fn in (run_isinstance, run_type_len_callable_str, run_attr, run_str, run_direct, run_generic, run_dict, run_coll, run_attrmore, run_more, run_iters, run_ctors, run_sets, run_deques, run_ctxvars, run_nums, run_nums_direct, run_bytes, run_numcore, run_bytespieces, run_mathf, run_mathint, run_fpy):
        res = fn()
        print(fn.__name__, len(res))
        for i, r in enumerate(res):
            print(i, r)
    print("refs ok", sys.getrefcount(A) > 0)


main()
