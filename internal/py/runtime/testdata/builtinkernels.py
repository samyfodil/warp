import sys


class Meta(type):
    def __instancecheck__(cls, x):
        print("instancecheck", cls.__name__, type(x).__name__)
        return x == 7

    def __subclasscheck__(cls, c):
        print("subclasscheck", cls.__name__, c.__name__)
        return c is int


class Checked(metaclass=Meta):
    pass


class Plain:
    pass


class Sub(Plain):
    pass


class Deep(Sub, Exception):
    pass


class Liar:
    @property
    def __class__(self):
        return Plain


class MyStr(str):
    pass


class MyInt(int):
    pass


class MyList(list):
    pass


class MyDict(dict):
    pass


class Calls:
    def __call__(self):
        return 1


class Sized:
    def __len__(self):
        return 5


class BadLen:
    def __len__(self):
        return -1


class Key:
    def __init__(self, k):
        self.k = k

    def __hash__(self):
        return hash(("key", self.k))

    def __eq__(self, o):
        print("eq", self.k)
        return isinstance(o, Key) and o.k == self.k


class Attrs:
    cls_attr = 3

    def __init__(self):
        self.x = 1

    @property
    def broken(self):
        raise AttributeError("no broken")

    @property
    def raises(self):
        raise ValueError("raises")

    def method(self):
        return 2


class Fallback:
    def __getattr__(self, name):
        if name.startswith("f"):
            return name
        raise AttributeError(name)


class Slotted:
    __slots__ = ("a", "b")

    def __init__(self):
        self.a = 1


import types as _types

values = [None, True, False, 0, 1, -5, 2**70, 1.5, "", "abc", "ÄÖ", b"x", bytearray(b"y"),
          [], [1], (), (1, 2), {}, {1: 2}, set(), frozenset([1]), range(3), len, print,
          Plain, Sub, Deep, Checked, Meta, type, object, int, str, Plain(), Sub(), Deep("e"),
          Checked(), Liar(), MyStr("s"), MyInt(3), MyList([1]), MyDict(a=1), Calls(), Sized(),
          ValueError("v"), KeyError, sys, _types.SimpleNamespace(), Attrs().method, str.lower,
          "x".lower, Slotted(), 7, Ellipsis, NotImplemented, 1j]

classes = [object, int, bool, str, bytes, list, tuple, dict, set, frozenset, float, type,
           Plain, Sub, Deep, Exception, BaseException, ValueError, Checked, MyStr, MyInt,
           (int, str), (list, tuple), (Plain, int), (), ((int, (str, Sub)), float), (Checked, int),
           (int, Checked), MyList, MyDict, Meta, _types.ModuleType, type(None), type(len)]


def name(v):
    if isinstance(v, type):
        return v.__name__
    if isinstance(v, tuple) and all(isinstance(x, (type, tuple)) for x in v):
        return "(" + ",".join(name(x) for x in v) + ")"
    return type(v).__name__


def run_isinstance():
    for v in values:
        row = []
        for c in classes:
            try:
                row.append("1" if isinstance(v, c) else "0")
            except TypeError as e:
                row.append("E")
        print("isinstance", name(v), "".join(row))
    for bad in [1, "int", [int], None]:
        try:
            isinstance(1, bad)
        except TypeError as e:
            print("TypeError", e)
    print(isinstance(Liar(), Plain), isinstance(Liar(), Liar))
    print(isinstance(int | str, type), isinstance(3, int | str), isinstance(3.0, int | str))


def run_issubclass():
    cs = [object, int, bool, str, Plain, Sub, Deep, Exception, ValueError, Checked, MyStr, MyInt,
          type, Meta, KeyError]
    for a in cs:
        row = []
        for c in classes:
            try:
                row.append("1" if issubclass(a, c) else "0")
            except TypeError:
                row.append("E")
        print("issubclass", name(a), "".join(row))
    for bad in [(1, int), ("x", int), (int, 1)]:
        try:
            issubclass(*bad)
        except TypeError as e:
            print("TypeError", e)


def run_callable():
    print("callable", "".join("1" if callable(v) else "0" for v in values))
    c = Plain()
    print(callable(c))
    Plain.__call__ = lambda self: 1
    print(callable(c))
    del Plain.__call__
    print(callable(c))
    c.__call__ = lambda: 1
    print(callable(c))


def run_len():
    out = []
    for v in values + ["ÄÖü", "a" * 1000, "a" + "b" * 30, list(range(50)), dict.fromkeys(range(40))]:
        try:
            out.append(str(len(v)))
        except TypeError as e:
            out.append("E")
    print("len", " ".join(out))
    d = {1: 1, 2: 2}
    del d[1]
    print(len(d))
    try:
        len(BadLen())
    except ValueError as e:
        print("ValueError", e)
    try:
        len(5)
    except TypeError as e:
        print("TypeError", e)


def run_type():
    print("type", " ".join(type(v).__name__ for v in values))
    print(type(Checked) is Meta, type(Plain) is type, type(sys).__name__, type(Liar()) is Liar)


strs = ["", "abc", "ABC", "MiXeD 123", "ÄÖü", "ß", "İx", "ﬁ", "Σ", "ΑΣ", "a" * 70, "x-y_z", "\t\n",
        MyStr("Sub"), "hello world hello", "aaaa"]


def run_str():
    for s in strs:
        print("lower", repr(s.lower()), "upper", repr(s.upper()), type(s.lower()).__name__)
        print("startswith", s.startswith(""), s.startswith("a"), s.startswith(("x", "M", "h")),
              s.startswith("a", 1), s.startswith("b", 1, 2), s.startswith("hello", -17))
        print("replace", repr(s.replace("a", "b")), repr(s.replace("aa", "X")), repr(s.replace("", "-")),
              repr(s.replace("hello", "bye", 1)), repr(s.replace("l", "")), repr(s.replace("a", "b", 0)),
              repr(s.replace("Ä", "AE")), type(s.replace("a", "a")).__name__)
        print("str", repr(str(s)), type(str(s)).__name__, str(s) is s)
        same = "l"
        print("ident", s.replace("zz", "y") is s, s.replace("a", "b", 0) is s, s.replace(same, same) is s,
              s.replace("", "") is s, s.replace("a", "a" * 1) is s, s.startswith(s), s.startswith(s + "x"))
    for args in [(1,), ("a", 1, 2, 3), (b"a",)]:
        try:
            "abc".startswith(*args)
        except TypeError as e:
            print("TypeError", e)
    try:
        "abc".replace("a")
    except TypeError as e:
        print("TypeError", e)
    for args in [(1, "b"), (None, "b"), ("a", None)]:
        try:
            "abc".replace(*args)
        except TypeError as e:
            print("TypeError", e)


def run_dict():
    d = {"a": 1, "b": None, 1: "one", 2.0: "two", (1, 2): "t", Key(1): "k1"}
    for k in ["a", "b", "c", 1, 1.0, 2, True, (1, 2), Key(1), Key(2)]:
        print("get", repr(k) if not isinstance(k, Key) else "Key", d.get(k), d.get(k, "dflt"))
    try:
        d.get([1])
    except TypeError as e:
        print("TypeError", e)
    try:
        d.get()
    except TypeError as e:
        print("TypeError", e)
    md = MyDict(a=1)
    print(md.get("a"), md.get("z", 0))
    v = d.values()
    print(type(v).__name__, list(v)[:3], len(v))
    d["new"] = 5
    print(list(v)[-1], len(v))
    print(list({}.values()), list(md.values()))


def run_attr():
    a, f, s = Attrs(), Fallback(), Slotted()
    for o, n in [(a, "x"), (a, "cls_attr"), (a, "method"), (a, "nope"), (a, "broken"), (a, "__class__"),
                 (f, "foo"), (f, "bar"), (s, "a"), (s, "b"), (Attrs, "cls_attr"), (Attrs, "x"),
                 ("s", "lower"), ("s", "nope"), (1, "real"), (None, "x"), (sys, "maxsize"), (sys, "nope")]:
        print("hasattr", type(o).__name__, n, hasattr(o, n), repr(getattr(o, n, "dflt"))[:12])
    try:
        hasattr(a, "raises")
    except ValueError as e:
        print("ValueError", e)
    try:
        getattr(a, "nope")
    except AttributeError as e:
        print("AttributeError", e)
    try:
        getattr(a, 1)
    except TypeError as e:
        print("TypeError", e)
    try:
        hasattr(a)
    except TypeError as e:
        print("TypeError", e)
    a.x = 9
    print(getattr(a, "x"), hasattr(a, "x"))
    del a.x
    print(hasattr(a, "x"))
    Attrs.x = "cls"
    print(getattr(a, "x"))


for i in range(3):
    print("round", i)
    run_isinstance()
    run_issubclass()
    run_callable()
    run_len()
    run_type()
    run_str()
    run_dict()
    run_attr()
