# Calls of len, isinstance, type, str and callable that the quick call path answers, and dict
# items, run from hot functions (native code) and from the functions they call, with rebinding,
# metaclass checks, a __class__ property, deaths and errors between them.
import builtins


class Meta(type):
    def __instancecheck__(cls, obj):
        print("instancecheck", cls.__name__, type(obj).__name__)
        return True


class Odd(metaclass=Meta):
    pass


class Base:
    pass


class Derived(Base):
    pass


class Disguised:
    @property
    def __class__(self):
        return Base


class Logged:
    def __getattribute__(self, name):
        print("getattribute", name)
        return object.__getattribute__(self, name)


class Loud:
    def __init__(self, name):
        self.name = name

    def __del__(self):
        print("del", self.name)


def kinds(x):
    t = type(x)
    s = str(x) if type(x) is str else "-"
    return t.__name__, s is x if s != "-" else None, isinstance(x, (int, str)), isinstance(x, ((list,), dict))


def lengths(x):
    return len(x)


def inner(d, k, obj):
    d[k] = d.get(k, 0) + 1
    v = d[k]
    return type(obj) is Derived, isinstance(obj, Base), isinstance(obj, (str, Base)), v


def outer(d, i):
    obj = Derived() if i % 2 else Base()
    a = inner(d, "k" + str(i % 3), obj)
    b = inner(d, i % 4, obj)
    return a[0], a[1], a[2], b[3]


def deaths(i):
    x = Loud("a%d" % i)
    n = len([x])
    t = type(Loud("b%d" % i)) is Loud
    return n, t


def nested_deaths(i):
    r = deaths(i)
    return r[0] + 1, r[1]


def errors(x):
    try:
        return len(x)
    except TypeError as e:
        return str(e)


def rebound(x):
    return len(x), type(x).__name__


results = set()
for i in range(300):
    for v in (1, "s", "é", [1, 2], {"a": 1}, Derived(), Base, Odd, True, None, (1,), frozenset({1, 2})):
        results.add(kinds(v))
print(sorted(results, key=repr))

lens = set()
for i in range(300):
    for v in ("abc", "héllo", "", [1, 2, 3], (1, 2), {1: 2}, {1, 2, 3, 4}, frozenset(), b"xy"):
        lens.add((repr(v), lengths(v)))
print(sorted(lens))

d = {}
acc = []
for i in range(300):
    acc.append(outer(d, i))
print(acc[:6], acc[-3:], sorted(d.items(), key=repr))

for i in range(80):
    r = nested_deaths(i)
    if i > 76:
        print(r)

for i in range(200):
    e = errors(5 if i % 50 == 0 else "xy")
    if i % 50 == 0:
        print(e)

print(isinstance(Disguised(), Base), isinstance(Disguised(), (int, Base)), isinstance(Disguised(), (Base,)))
for i in range(100):
    w = isinstance(Odd(), (int, Odd)) if i == 99 else isinstance(1, (int, Odd))
print(w)


def checked(x):
    return isinstance(x, (str, Odd)), isinstance(x, Odd)


for i in range(100):
    c = checked("s" if i < 98 else 1)
print(c)

out = []
for i in range(300):
    if i == 150:
        def len(x):
            return -1
    if i == 200:
        builtins.type = lambda x: Base
    if i == 250:
        del len
    out.append(rebound([1] if i % 2 else "ab"))
builtins.type = type
print(out[148:152], out[198:202], out[248:252])

counts = {}
for i in range(300):
    for k in ("x", "y", 3, 4.0):
        counts[k] = counts.get(k, 0) + callable(k)
print(counts)


def falses(x):
    return isinstance(x, (int, str)), isinstance(x, Base), isinstance(x, (Derived, dict)), isinstance(Base, Base)


fs = set()
for i in range(200):
    for v in (Loud("q"), Base(), Disguised(), 3, "s", Base):
        fs.add((type(v).__name__, falses(v)))
print(sorted(fs, key=repr))
for i in range(80):
    r = falses(Logged())
print(r)
