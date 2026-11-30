def poly(x, a=1, b=0):
    return a * x + b


def loop(n):
    s = 0
    for i in range(n):
        s += poly(i)
    return s


print(loop(100), poly(3), poly(3, 2), poly(3, 2, 5), poly(3, b=7), poly(x=2, b=1, a=4))


def every(a, b=2, /, c=3, *rest, d, e=5, **more):
    return (a, b, c, rest, d, e, sorted(more.items()))


print(every(1, d=4))
print(every(1, 9, 8, 7, 6, d=0, e=1, z=26, y=25))
print(every(*[1, 2, 3, 4], **{"d": 5, "k": 6}))
print(every(1, c=30, d=40))


def gather(*args, **kwargs):
    return args, kwargs


print(gather(), gather(1, 2), gather(a=1), gather(1, *(2, 3), 4, *[], x=5, **{"y": 6}))


def mutable(x, acc=[]):
    acc.append(x)
    return acc


print(mutable(1), mutable(2), mutable(3, []))
counter = 10


def snapshot(v=counter, w=[counter]):
    return v, w


counter = 20
print(snapshot(), snapshot(1))


def kwonly(*, flag=False, name):
    return flag, name


print(kwonly(name="n"), kwonly(flag=True, name="m"))


class Box:
    def __init__(self, value, *, label="box", **extra):
        self.value = value
        self.label = label
        self.extra = extra

    def describe(self, prefix="", suffix="!"):
        return prefix + self.label + ":" + str(self.value) + suffix

    def __repr__(self):
        return "Box(" + repr(self.value) + ", " + self.label + ", " + repr(self.extra) + ")"


b = Box(3, label="crate", color="red")
print(b, b.describe(), b.describe(">", suffix="?"), b.describe(suffix=""), Box(1))
print(sorted([3, 1, 2], reverse=True), sorted(["bb", "a", "ccc"], key=len), sorted([(1, "b"), (1, "a"), (0, "z")], key=lambda_free if False else None))
words = ["pear", "fig", "apple", "kiwi"]
words.sort(key=len, reverse=True)
print(words, min(words, key=len), max(words, key=len), min([], default="none"), max(3, 1, 2), min([4, 2, 8]))
print("a", "b", sep="-", end="|\n")
print("x", end="")
print("y")
print(*[1, 2, 3], sep=", ")
print(list(enumerate("ab", start=1)), int("ff", 16), int("0x1f", 0), int("101", base=2), int(" 42 "), int("-z", 36))
print("a b  c".split(None, 1), "a,b,c".split(",", maxsplit=1), "a,b".split(sep=","), "  x  y ".split())
print(dict(a=1, b=2), dict([("k", 1)], z=0), dict({"q": 1}, r=2))


def errors():
    out = []
    for call in [lambda_free] if False else []:
        pass
    try:
        poly()
    except TypeError as e:
        out.append(str(e))
    try:
        poly(1, 2, 3, 4)
    except TypeError as e:
        out.append(str(e))
    try:
        poly(1, c=2)
    except TypeError as e:
        out.append(str(e))
    try:
        poly(1, x=2)
    except TypeError as e:
        out.append(str(e))
    try:
        kwonly()
    except TypeError as e:
        out.append(str(e))
    try:
        every(1, 2, d=3, b=4)
    except TypeError as e:
        out.append(str(e))
    try:
        every()
    except TypeError as e:
        out.append(str(e))
    try:
        gather(**{"a": 1}, a=2)
    except TypeError as e:
        out.append(str(e))
    try:
        len([], x=1)
    except TypeError as e:
        out.append(str(e))
    try:
        sorted([1], cmp=None)
    except TypeError as e:
        out.append(str(e))
    try:
        Box()
    except TypeError as e:
        out.append(str(e))
    try:
        b.describe(1, 2, 3)
    except TypeError as e:
        out.append(str(e))
    return out


for line in errors():
    print(line)
