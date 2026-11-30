# Method and builtin calls on builtin-typed receivers, against subclasses that override them,
# instances that shadow them, builtins used as callbacks and keys, and calls with starred and keyword
# arguments through the same sites.
import operator


def app(x, v):
    x.append(v)
    return len(x)


def join(s, parts):
    return s.join(parts)


def pop(d, k):
    return d.pop(k, "dflt")


def upper(s):
    return s.upper()


def warm(f, *a, n=300):
    r = None
    for _ in range(n):
        r = f(*a)
    return r


l = []
print(warm(app, l, 1), len(l))


class L(list):
    def append(self, v):
        super().append(v * 2)


class L2(list):
    pass


l2, l3 = L(), L2()
print(app(l2, 5), l2, app(l3, 5), l3)
l3.append = lambda v: print("instance append", v)
print(app(l3, 6) if False else "-")
try:
    print(app(l3, 6))
except Exception as e:
    print(type(e).__name__)


class S(str):
    def upper(self):
        return "custom upper"

    def join(self, parts):
        return "custom join " + str(len(list(parts)))


print(warm(upper, "abc"), upper(S("abc")), warm(join, ",", ["a", "b"]), join(S(","), ["a", "b"]), join(",", iter("xyz")))

d = {"a": 1}


class D(dict):
    def pop(self, k, default=None):
        return "D.pop " + k


print(pop(d, "a"), pop(d, "a"), pop(D(a=1), "a"), warm(pop, {"k": 1}, "k", n=50))

# builtins as callbacks and sort keys
words = ["pear", "fig", "banana", "kiwi", "apple"]
print(sorted(words, key=len), max(words, key=len), min(words, key=len), list(map(len, words)), list(map(str.upper, words[:2])))
for _ in range(300):
    sorted(words, key=len)
    list(map(len, words))
    list(filter(None, [0, 1, 2]))
print(sorted(words, key=len), sorted(words, key=operator.itemgetter(1)), list(map(operator.add, [1, 2], [10, 20])))
len_ = len
len = lambda x: 0
print(sorted(words, key=len), list(map(len, words)), len_(words))
del len
print(sorted(words, key=len))

# starred and keyword calls
def kw(*a, **k):
    return (a, sorted(k.items()))


def callkw(f, *a, **k):
    return f(*a, **k)


for _ in range(300):
    callkw(kw, 1, 2, x=3)
print(callkw(kw, 1, 2, x=3), callkw(kw), callkw(dict, a=1, b=2), callkw(sorted, [3, 1, 2], reverse=True), callkw(max, 1, 2, key=lambda v: -v))
for bad in ((len,), (len, [1], [2]), (int, "x"), (sorted, 1), (sorted, [1], 2)):
    try:
        callkw(*bad)
    except (TypeError, ValueError) as e:
        print(type(e).__name__, e)

# calls on None / missing attributes keep their messages
for obj, name in ((None, "append"), (1, "foo"), ("s", "nope"), ([], "nope")):
    try:
        warm(lambda: getattr(obj, name)(1), n=3)
    except AttributeError as e:
        print("AttributeError", e)

# type() and class calls with metaclass tricks
class Meta(type):
    def __call__(cls, *a, **k):
        return "meta call"


class WithMeta(metaclass=Meta):
    pass


def typeof(x):
    return type(x).__name__


print(warm(typeof, 1), typeof(WithMeta), typeof(WithMeta()), typeof(Meta), typeof(type), typeof(None), typeof(len), typeof(typeof))


class Weird:
    @property
    def __class__(self):
        return int


w = Weird()
print(typeof(w), isinstance(w, int), isinstance(w, Weird), type(w).__name__)

# bound method objects and unbound builtins stored and called later
m = [].append
um = list.append
tgt = []
for i in range(300):
    m(i)
    um(tgt, i)
print(len_(tgt))
ms = [str.upper, str.lower, str.title]
print([f("aBc") for f in ms], [f("aBc") for f in ms])
