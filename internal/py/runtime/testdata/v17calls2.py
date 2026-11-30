# The builtins and methods Django calls most (callable, issubclass, type, str, reversed, str.replace/
# lower/upper, dict.get/values, __getattribute__), at hot sites against subclasses, rebinding and
# arguments the fast paths must refuse.
import builtins


def warm(f, *a, n=300):
    r = None
    for _ in range(n):
        r = f(*a)
    return r


def f_callable(x):
    return callable(x)


class CallMe:
    def __call__(self):
        return 1


class Becomes:
    pass


print(warm(f_callable, len), warm(f_callable, CallMe()), warm(f_callable, 3), warm(f_callable, Becomes()))
Becomes.__call__ = lambda self: 2
print(f_callable(Becomes()), f_callable(Becomes))
del Becomes.__call__
print(f_callable(Becomes()))
b = Becomes()
b.__call__ = lambda: 3
print(f_callable(b))
print([f_callable(x) for x in (None, int, int(), lambda: 0, print, "s".upper, type, property, staticmethod(len))])


def f_issub(c, k):
    return issubclass(c, k)


for _ in range(300):
    f_issub(bool, int)
print(f_issub(bool, int), f_issub(int, bool), f_issub(Becomes, object), f_issub(int, (str, int)), f_issub(dict, (str, (list, dict))))
for bad in ((1, int), (int, 1), (int, (int, 1)), (int, [int])):
    try:
        print(f_issub(*bad))
    except TypeError as e:
        print("TypeError", e)

# type(x): metaclass, __class__ property, type(name, bases, dict)
class M(type):
    pass


class WithM(metaclass=M):
    pass


def f_type(x):
    return type(x)


print([warm(f_type, v).__name__ for v in (1, "s", None, [], WithM, WithM(), M, f_type)])
print(f_type(WithM) is M, f_type(M) is type, f_type(type) is type)


# str(): __str__, __repr__ fallback, subclasses of str, bytes, errors in __str__
class S1:
    def __str__(self):
        return "S1 str"


class S2:
    def __repr__(self):
        return "S2 repr"


class S3:
    def __str__(self):
        return 5


class MyStr(str):
    def __str__(self):
        return "mystr str"


def f_str(x):
    return str(x)


print([warm(f_str, v) for v in (1, 1.5, None, True, S1(), S2(), [1, "a"], (1,), {1: 2}, MyStr("q"), "plain", 10 ** 30)])
try:
    f_str(S3())
except TypeError as e:
    print("TypeError", e)
print(type(f_str(MyStr("q"))).__name__, type(str(MyStr("q"))).__name__, str(b"x"), str(b"x", "ascii"))
S1.__str__ = lambda self: "S1 patched"
print(f_str(S1()))
del S1.__str__
print(f_str(S1())[:4])


# reversed
class Rev:
    def __reversed__(self):
        return iter("rev")


class Seq:
    def __len__(self):
        return 3

    def __getitem__(self, i):
        return i * 10


def f_rev(x):
    return list(reversed(x))


print(warm(f_rev, [1, 2, 3]), f_rev("abc"), f_rev(Rev()), f_rev(Seq()), f_rev(range(3)), f_rev((1, 2)))
for bad in (5, {1: 2}.keys() if False else object(), {1, 2}):
    try:
        f_rev(bad)
    except TypeError as e:
        print("TypeError", e)


# str methods with subclasses and odd arguments
def f_replace(s, a, b):
    return s.replace(a, b)


def f_lower(s):
    return s.lower()


def f_upper(s):
    return s.upper()


class LS(str):
    def lower(self):
        return "LS lower"

    def replace(self, a, b, count=-1):
        return "LS replace"


print(warm(f_replace, "banana", "an", "AN"), f_replace("banana", "", "-"), f_replace("aaa", "a", "bb"), f_replace(LS("x"), "x", "y"))
print(warm(f_lower, "ÀBC ǅ İ"), f_lower(LS("ABC")), warm(f_upper, "straße ŉ ǆ"), f_upper(LS("abc")))
for bad in ((1, "a", "b"), ("s", 1, "b"), ("s", "a", 1), ("s", b"a", "b")):
    try:
        f_replace(*bad) if isinstance(bad[0], str) else f_replace(*bad)
    except (TypeError, AttributeError) as e:
        print(type(e).__name__, e)
print(f_replace("abcabc", "b", "XY"), "abcabc".replace("b", "XY", 1), "ẞ".lower(), "ß".upper(), "İ".lower() == "i̇")


# dict.get and dict.values and friends
def f_get(d, k):
    return d.get(k)


def f_get2(d, k):
    return d.get(k, "dflt")


def f_values(d):
    return list(d.values())


class GD(dict):
    def get(self, k, default=None):
        return "GD.get"

    def values(self):
        return ["GD.values"]


d = {"a": 1, 2: "two"}
print(warm(f_get, d, "a"), f_get(d, 2), f_get(d, "zz"), f_get2(d, "zz"), f_get(GD(a=1), "a"), warm(f_values, d), f_values(GD(a=1)))
for bad in ([1], {}):
    try:
        f_get(d, bad)
    except TypeError as e:
        print("TypeError", e)
try:
    d.get()
except TypeError as e:
    print("TypeError", e)


# __getattribute__ called explicitly
class GA:
    x = 1

    def __getattribute__(self, name):
        return "custom " + name


def f_ga(o, name):
    return object.__getattribute__(o, name)


def f_ga2(o, name):
    return o.__getattribute__(name)


g = GA()
class Plain:
    x = 7


pl = Plain()
print(warm(f_ga, g, "x"), warm(f_ga2, pl, "x"), f_ga2(pl, "x"))
try:
    f_ga2(pl, "zz")
except AttributeError as e:
    print("AttributeError", e)
try:
    f_ga(g, "zz")
except AttributeError as e:
    print("AttributeError", e)
try:
    f_ga(g, 5)
except TypeError as e:
    print("TypeError", e)
print(f_ga2(3, "real"), f_ga2("s", "upper")())
