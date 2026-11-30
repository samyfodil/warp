# len of strings in every representation, str() of strs and subclasses, type() of anything, and isinstance
# against tuples, unions, subclasses of tuple, generic aliases and ABCs, at hot sites.
import abc
import collections.abc
import typing


def warm(f, *a, n=300):
    r = None
    for _ in range(n):
        r = f(*a)
    return r


def f_len(x):
    return len(x)


strs = ["", "a", "abc", "é", "日本語", "𝔘x", "\ud800", "a\u0000b", "x" * 1000, "é" * 500 + "a", "\U0001f600" * 3, "\x7f\x80\xff",
        "ab" + "cd", "a b".replace(" ", ""), "".join(["é", "é"]), ("é" + "z")[1:], "abc"[::-1], str(12345), chr(0x10ffff), chr(0x7f) * 3]
print([warm(f_len, s, n=30) for s in strs])
print([len(s.encode("utf-8", "surrogatepass")) for s in strs[:8]])


class LS(str):
    def __len__(self):
        return 99


class LS2(str):
    pass


class Lenny:
    def __len__(self):
        return 3


print(f_len(LS("abc")), f_len(LS2("abc")), f_len(Lenny()), f_len(b"abc"), f_len(bytearray(2)), f_len(range(10)), f_len({1: 2}), f_len(frozenset("aab")))
LS2.__len__ = lambda self: 7
print(f_len(LS2("abc")), f_len("abc"))
del LS2.__len__
print(f_len(LS2("abc")))


def f_str(x):
    return str(x)


class StrSub(str):
    pass


class WithStr:
    def __str__(self):
        return StrSub("substr")


class BadStr:
    def __str__(self):
        return 1


for v in ("plain", StrSub("sub"), WithStr(), "é", "", 5, None):
    r = warm(f_str, v, n=50)
    print(repr(r), type(r).__name__)
try:
    f_str(BadStr())
except TypeError as e:
    print("TypeError", e)
s = "unique string"
print(f_str(s) is s, str(StrSub("x")) is not None, type(f_str(StrSub("x"))) is str)


def f_type(x):
    return type(x)


class Liar:
    __class__ = int


class M(type):
    pass


class Inst(metaclass=M):
    pass


objs = [1, "s", None, [], (), {}, set(), 1.5, True, 1j, b"", Liar(), Inst, Inst(), M, type, f_type, len, f_type.__code__, range(1), iter([]), (x for x in ()), Ellipsis, NotImplemented]
print([warm(f_type, o, n=20).__name__ for o in objs])
print(f_type(Liar()) is Liar, isinstance(Liar(), int), f_type(Inst) is M, f_type(M) is type)


def f_isinstance(x, c):
    return isinstance(x, c)


class MyTuple(tuple):
    pass


class Abc(abc.ABC):
    pass


class Impl:
    pass


Abc.register(Impl)


class Meta(type):
    def __instancecheck__(cls, inst):
        return inst == "magic"


class Magic(metaclass=Meta):
    pass


cases = [(1, int), (True, int), (1, bool), (1.5, (int, float)), ("s", (int, (float, (str,)))), (None, (int, type(None))), (1, ()),
         (1, (str, bytes)), (Impl(), Abc), (Impl(), (int, Abc)), ([], collections.abc.Sequence), ((), (list, collections.abc.Sequence)),
         (1, MyTuple((str, int))), (1, MyTuple()), ("magic", Magic), ("magic", (int, Magic)), ("other", (str, Magic)), (1, int | str), ("s", int | str),
         (None, int | None), (1.5, int | str), (Liar(), int), (Liar(), (str, int)), (Liar(), (str, Liar)), (3, object), (int, type), (int, (type, str))]
for _ in range(100):
    for x, c in cases:
        try:
            f_isinstance(x, c)
        except TypeError:
            pass
print([f_isinstance(x, c) for x, c in cases])
for bad in ((1, 5), (1, (int, 5)), (1, (str, [int])), (1, list[int]), (1, typing.List[int]), (1, "int"), (1, (str, "int")), (1, typing.Union[int, str]), (1, typing.Any), (1, typing.Optional[int])):
    try:
        print(f_isinstance(*bad))
    except TypeError as e:
        print("TypeError", e)
deep = (int,)
for _ in range(50):
    deep = (str, deep)
print(f_isinstance(1, deep), f_isinstance(1.5, deep))
cyc = []
cyc_t = (str, cyc)
try:
    cyc.append(cyc_t)
    print(f_isinstance(1, cyc_t if False else (str, 5)))
except TypeError as e:
    print("TypeError", e)

# the answer changes at the same site without the site changing
Meta.__instancecheck__ = lambda cls, inst: True
print(f_isinstance("anything", Magic), f_isinstance(5, (str, Magic)))
del Meta.__instancecheck__
print(f_isinstance("magic", Magic))
Impl2 = type("Impl2", (), {})
print(f_isinstance(Impl2(), Abc))
Abc.register(Impl2)
print(f_isinstance(Impl2(), Abc), f_isinstance(Impl2(), (int, Abc)))
