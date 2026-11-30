def total(n):
    s = 0
    for i in range(n):
        s += i * 3 + 2
    return s


print(total(30))
head, *rest = [total(2), 1, 2]
print(head, rest)

a, *b = [1, 2, 3]
print(a, b)
*c, d = "xyz"
print(c, d)
e, *f, g = range(6)
print(e, f, g)
[h, *i] = (9,)
print(h, i)
(p, *q), s = (1, 2, 3), 4
print(p, q, s)
for x, *y in [(1, 2, 3), (4,), "ab"]:
    print(x, y)
print([(k, rest) for k, *rest in [[1, 2], [3]]])

xs = [1, 2]
xs = [*xs, *xs, 3]
t = 0, *xs
print(xs, t, (*xs,), {*xs, 7}, [*range(3), *"ab", *{1: 2}])
print([*[], *()], {*()}, {**{}})

d1 = {"a": 1}
print({**d1, "b": 2, **{"a": 3}}, {"z": 0, **d1}, {**d1})


class Mapping:
    def keys(self):
        return ["k", "j"]

    def __getitem__(self, k):
        return k * 2


print({**Mapping(), "x": 1})


def spread(*args, **kw):
    return (*args, "end"), {**kw, "extra": True}


print(spread(1, *[2, 3], a=1, **{"b": 2}))
print([[*row, 0] for row in [[1, 2], [3]]])

for src in ["{*1}", "{**1}", "[*1]", "(*None,)"]:
    try:
        eval_map = {"{*1}": lambda: {*1}, "{**1}": lambda: {**1}, "[*1]": lambda: [*1], "(*None,)": lambda: (*None,)}
        eval_map[src]()
    except TypeError as err:
        print(src, "TypeError:", err)
try:
    u, *v, w = [1]
except ValueError as err:
    print("ValueError:", err)
try:
    u, *v = 5
except TypeError as err:
    print("TypeError:", err)

fs = frozenset([3, 1, 2, 3])
print(fs, frozenset(), frozenset("aab") == frozenset("ab"), type(fs).__name__, len(fs), 2 in fs)
print(fs | {9}, fs & {1, 7}, fs - {1}, fs ^ {1, 8}, {1, 2} | fs)
print(fs.union([4]), fs.intersection({1}), fs.difference({2}), fs.symmetric_difference({3, 4}))
print(fs.issubset({1, 2, 3, 4}), fs.issuperset([1]), fs.isdisjoint({0}), fs.copy() is fs, frozenset(fs) is fs)
print(fs == {1, 2, 3}, {1, 2, 3} == fs, fs <= {1, 2, 3}, fs < {1, 2, 3, 4}, set(fs), sorted(fs))
print(hash(frozenset()), hash(frozenset({1, 2, 3})), hash(frozenset({"a"})) == hash(frozenset({"a"})))
print({frozenset({1, 2}), frozenset({3}), frozenset(), frozenset({1, 2})})
groups = {frozenset([1, 2]): 1, frozenset([2, 1]): 2}
print(groups, isinstance(fs, frozenset), isinstance(fs, set), repr(frozenset({frozenset({1})})))
acc = frozenset()
acc |= {5}
print(acc, type(acc).__name__)
try:
    fs.add(4)
except AttributeError as err:
    print("AttributeError:", err)
try:
    hash({1})
except TypeError as err:
    print("TypeError:", err)
match fs:
    case frozenset() as m:
        print("matched", m)

print(dict.fromkeys("abc"), dict.fromkeys([1, 2], 0), dict.fromkeys([]))
Point = type("Point", (), {"x": 1, "norm": lambda self: self.x * 2})
pt = Point()
print(Point.__name__, pt.x, pt.norm(), type(pt) is Point)


class Base:
    def hello(self):
        return "base"


Child = type("Child", (Base,), {})
print(Child().hello(), issubclass(Child, Base), Child.__mro__[1].__name__)
try:
    type("X", (), {}, 1)
except TypeError as err:
    print("TypeError:", err)
