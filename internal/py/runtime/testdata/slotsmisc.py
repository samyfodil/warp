def mix9(n):
    t = 0
    for i in range(n):
        t += i * 23 % 13
    return t


print(mix9(52))


class P:
    __slots__ = ("x", "y")

    def __init__(self):
        self.x = 1


p = P()
p.y = 2
print(p.x, p.y)
for attempt in [lambda: setattr(p, "z", 3), lambda: p.__dict__, lambda: vars(p)]:
    try:
        attempt()
    except (AttributeError, TypeError) as e:
        print(type(e).__name__, e)


class Q(P):
    __slots__ = "w"


q = Q()
q.w = 5
q.x = 6
print(q.w, q.x)


class Free(P):
    pass


f = Free()
f.anything = 1
print(f.anything, "anything" in vars(f))


class WithDict:
    __slots__ = ("a", "__dict__")


wd = WithDict()
wd.a = 1
wd.b = 2
print(wd.a, wd.b)
print((1).__add__(2), "abc".__len__(), [1].__contains__(1), (2.5).__mul__(2), [].__hash__, {}.__getitem__.__name__ if False else "skip", (5).__neg__())
import sys

print(sys.platform in ("linux", "darwin", "win32"), bytes(range(5)).hex(" "), bytearray(b"abcde").hex("-", 2), b"abcde".hex(":", -2), b"".hex("-"))


class Meta(type):
    def __prepare__(name, bases, **kw):
        return {"injected": 1}


class K(metaclass=Meta):
    own = 2


print(K.injected, K.own)


class OrderedMeta(type):
    @classmethod
    def __prepare__(mcls, name, bases):
        return {}

    def __new__(mcls, name, bases, ns):
        cls = super().__new__(mcls, name, bases, ns)
        cls.order = [k for k in ns if not k.startswith("__")]
        return cls


class Rec(metaclass=OrderedMeta):
    b = 1
    a = 2

    def m(self):
        pass


print(Rec.order)
