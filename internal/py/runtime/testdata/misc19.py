"""Module docstring."""


def scale(n):
    t = 0
    for i in range(n):
        t += i * 7 % 5
    return t


print(scale(60))
print(__doc__)


def documented(a):
    """Return a twice.

    More text.
    """
    return a * 2


def bare():
    return 1


class Doc:
    "Class doc."

    def method(self):
        "Method doc."


class NoDoc:
    pass


print(repr(documented.__doc__), bare.__doc__, Doc.__doc__, NoDoc.__doc__, Doc.method.__doc__, Doc().method.__doc__)
print(..., Ellipsis, ... is Ellipsis, type(...).__name__, repr(...), str(...), bool(...), [...], {...: 1}[...])


def stub():
    ...


print(stub(), ... == ..., hash(...) == hash(Ellipsis))
e = enumerate("ab", 1)
z = zip([1], [2])
m = map(str, [1])
f = filter(None, [0, 1])
rv = reversed(range(3))
print(isinstance(e, enumerate), isinstance(z, zip), isinstance(m, map), isinstance(f, filter), isinstance(rv, reversed))
print(type(e).__name__, type(z).__name__, type(m).__name__, type(f).__name__, type(rv).__name__, type(reversed([1])).__name__)
print(list(e), list(z), list(m), list(f), list(rv), enumerate.__name__, list(enumerate(iter("xy"), start=5)))


class Seq:
    def __len__(self):
        return 3

    def __getitem__(self, i):
        return i * 10


r = reversed(Seq())
print(type(r).__name__, isinstance(r, reversed), list(r))
vals = iter([1, 2, 3, 0, 4])
print(list(iter(lambda: next(vals), 0)))
it = iter(lambda: 1, 2)
print(type(it).__name__, next(it), next(it))
calls = [0]


def counter():
    calls[0] += 1
    return calls[0]


print(list(iter(counter, 4)), calls)
try:
    iter(1, 2)
except TypeError as err:
    print("TypeError:", err)
table = str.maketrans("abc", "xyz", "d")
print(sorted(table.items()), "abcdd-e".translate(table), "hello".translate({ord("l"): "L", ord("o"): None}))
print("abc".translate(str.maketrans({"a": "1", "b": None, 99: 51})))
import string

print(string.ascii_letters, string.digits, string.hexdigits, string.octdigits)
print(repr(string.whitespace), string.punctuation, len(string.printable))
print(string.capwords("hello   wide  world"), string.capwords("a-b-c", "-"), string.ascii_uppercase[::5])
try:
    str.maketrans("ab", "c")
except ValueError as err:
    print("ValueError:", err)
