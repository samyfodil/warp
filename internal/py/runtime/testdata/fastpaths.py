import sys

t = (1, [2], "x")
a, b, c = t
print(a, b, c)
t = (t, 5)
t, n = t
print(t, n)
p = (1, 2)
p = p[1], p[0]
x, y = p
print(x, y)
l = [3, 4]
l = l
q, r = l
l.append(9)
print(q, r, l)
x, y = y, x
print(x, y)
for i, (u, v) in enumerate([(1, 2), (3, 4)]):
    print(i, u, v)
for k, v in {1: "a", 2: "b"}.items():
    print(k, v)
try:
    a, b = (1, 2, 3)
except ValueError as e:
    print(e)
try:
    a, b, c = [1, 2]
except ValueError as e:
    print(e)
a, b, c, d, e2, f, g, h, i2 = range(9)
print(i2)
a, b, c, d, e2, f, g, h = (1, 2, 3, 4, 5, 6, 7, 8)
print(a + h)
s = (object(), object())
m, n = s
print(m is s[0], n is s[1])


def nested():
    pair = ([1, 2], [3, 4])
    pair, other = pair
    pair.append(0)
    return pair, other


print(nested())

n = 0
n += 5
n -= 7
print(n)
n = (1 << 61) - 1
n += 1
print(n)
n += n
print(n)
n = -(1 << 61)
n -= 1
print(n)
f = 1.5
f += 1
f -= 0.25
f *= 3
print(f)
f = 1
f += 0.5
print(f, type(f))
f = 0.1
f += 0.2
print(f)
inf = float("inf")
print(inf - inf, inf + 1, -inf * 0.0 != -inf * 0.0)
print(True + 1.5, 1.5 + True)
b = True
b += 1
print(b, type(b))
big = 10**30
big += 1.5
print(big)
print(2**53 + 1 + 0.0, float(2**53 + 1))
v = 3
v *= 2.5
print(v)
v = 7
v += 0.0
print(v)
lst = [1]
lst += [2, 3]
lst *= 2
print(lst)
st = "ab"
st += "cd"
st *= 2
print(st)


class Acc:
    def __init__(self, v):
        self.v = v

    def __iadd__(self, o):
        self.v += o
        return self

    def __add__(self, o):
        return Acc(self.v + o)

    def __radd__(self, o):
        return Acc(o + self.v)


acc = Acc(1)
acc += 5
print(acc.v)
z = 2 + Acc(3)
print(z.v)
z += 1.5
print(z.v)

for sample in ["Hello World", "ALREADY UP", "lower", "", "MiXeD 123 !", "éÉ", "ǅ", "ΑΣ", "straße", "İ", "ὈΔΥΣΣΕΎΣ", "ß", "ﬁ", "a\x00B"]:
    print(repr(sample), sample.lower(), sample.upper(), sample.casefold(), sample.swapcase(), sample.title(), sample.capitalize())


class Hook:
    def __getattr__(self, name):
        if name == "boom":
            raise AttributeError("custom " + name)
        if name == "other":
            raise KeyError(name)
        return name.upper()


h = Hook()
print(h.abc, getattr(h, "xyz"), hasattr(h, "boom"), getattr(h, "boom", "dflt"))
try:
    h.boom
except AttributeError as e:
    print(e, e.name, e.obj is h)
try:
    h.other
except KeyError as e:
    print("key", e)


class NoHook:
    pass


try:
    NoHook().missing
except AttributeError as e:
    print(e, e.name, type(e.obj).__name__)
try:
    NoHook.missing
except AttributeError as e:
    print(e, e.name)
try:
    (1).nope
except AttributeError as e:
    print(e)
try:
    sys.nope
except AttributeError as e:
    print(e)


class Slots:
    __slots__ = ("a",)

    def __getattr__(self, name):
        return "slot-" + name


sl = Slots()
print(sl.a if hasattr(sl, "a") else "unset", sl.b)
sl.a = 1
print(sl.a)


class Prop:
    @property
    def p(self):
        raise AttributeError("from property")

    def __getattr__(self, name):
        return "fallback " + name


print(Prop().p)

import types

mod = types.ModuleType("m")
mod.__getattr__ = lambda name: "mod-" + name
print(mod.anything)


def gen_values():
    total = 0
    x = yield 1
    total += x
    y = yield total
    total *= y
    yield total


g = gen_values()
print(next(g), g.send(4), g.send(5))


def gen_locals(n):
    a, b = n, n * 2
    for i in range(n):
        a += i
        b -= i
        yield a, b


print(list(gen_locals(5)))


def gen_try():
    try:
        yield 1
        yield 2
    finally:
        print("closed")


print(list(gen_try()))

xs = [1, 2]
xs += xs
print(xs)
xs += (7, 8)
xs += [9]
xs += range(2)
xs += "ab"
print(xs)
alias = xs
xs += [0]
print(alias is xs, len(alias))
big = list(range(100))
big += big
print(len(big), big[-1], big[100])
try:
    xs += 5
except TypeError as e:
    print(e)


class L(list):
    def __iadd__(self, o):
        print("L.__iadd__")
        return super().__iadd__(o)


sub = L([1])
sub += [2]
print(sub)
