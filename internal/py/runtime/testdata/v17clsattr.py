# Attribute loads on classes (K.x, str.upper, int.from_bytes, K.method) cached per site, against the
# class dict changing, metaclass data descriptors and __getattr__, staticmethod/classmethod/property
# kinds, bases that change, builtin types and their subclasses, and calls through the loaded method.


def warm(f, *a, n=300):
    r = None
    for _ in range(n):
        r = f(*a)
    return r


def up(s):
    return str.upper(s)


def fb(b):
    return int.from_bytes(b, "big")


def ff(k):
    return dict.fromkeys(k, 0)


def app(l, v):
    list.append(l, v)
    return l


print(warm(up, "abc"), warm(fb, b"\x01\x02"), warm(ff, "ab"), warm(app, [], 1))
for bad in ((up, 5), (fb, "s"), (app, (), 1)):
    try:
        bad[0](*bad[1:])
    except (TypeError, AttributeError) as e:
        print(type(e).__name__, e)


class K:
    x = 1

    def meth(self):
        return "meth"

    @staticmethod
    def st():
        return "static"

    @classmethod
    def cm(cls):
        return "cm " + cls.__name__

    @property
    def prop(self):
        return "prop"

    __slots__ = ()


def rd(c, name):
    return getattr(c, name)


def rx(c):
    return c.x


def meth(c, o):
    return c.meth(o)


def st(c):
    return c.st()


def cm(c):
    return c.cm()


print(warm(rx, K), warm(meth, K, K()), warm(st, K), warm(cm, K), type(K.prop).__name__, K.__name__, K.__qualname__, K.__module__)
K.x = 2
K.meth = lambda self: "meth2"
K.st = staticmethod(lambda: "static2")
K.cm = classmethod(lambda cls: "cm2 " + cls.__name__)
print(rx(K), meth(K, K()), st(K), cm(K))
del K.x
try:
    rx(K)
except AttributeError as e:
    print("AttributeError", e)
K.x = "back"
print(rx(K))


class Sub(K):
    pass


print(warm(rx, Sub), cm(Sub), st(Sub), meth(Sub, Sub()))
Sub.x = "sub x"
print(rx(Sub), rx(K))
del Sub.x
print(rx(Sub))
K.x = "k again"
print(rx(Sub))


# metaclass data descriptor and non-data attribute, __getattr__ on the metaclass, __getattribute__
class Meta(type):
    @property
    def x(cls):
        return "meta prop for " + cls.__name__

    def __getattr__(cls, name):
        return "meta getattr " + name


class WithMeta(metaclass=Meta):
    x = "class x"
    y = "class y"


print(warm(rx, WithMeta), WithMeta.y, WithMeta.zz, rd(WithMeta, "nope"))
Meta.y = "meta y (non-data)"
print(WithMeta.y)
Meta.__getattr__ = lambda cls, name: "ga2 " + name
print(WithMeta.zz)
del Meta.__getattr__
try:
    WithMeta.zz
except AttributeError as e:
    print("AttributeError", e)


# subclasses of builtin types
class MyList(list):
    def append(self, v):
        super().append(v + 100)

    extra = "extra"


def lapp(c, l, v):
    c.append(l, v)
    return l


print(warm(lapp, list, [], 1), lapp(MyList, MyList(), 1), lapp(list, MyList(), 1))
try:
    lapp(MyList, [], 1)
except TypeError as e:
    print("TypeError", e)
print(MyList.extra, MyList.__mro__[1].__name__, MyList.__base__.__name__, rd(MyList, "sort") is list.sort, rd(MyList, "__len__") is list.__len__)


# attributes of builtin types: methods, constructors, dunders, __doc__ and mutable-looking names
def nm(c):
    return c.__name__, c.__qualname__, c.__module__


print([warm(nm, c) for c in (int, str, list, dict, type, object, Exception, K, WithMeta)])
for name in ("__doc__", "__dict__", "__mro__", "__bases__", "__base__", "__class__", "__flags__"):
    try:
        v = rd(int, name)
        print(name, type(v).__name__)
    except AttributeError as e:
        print("AttributeError", e)
try:
    int.zz = 1
except TypeError as e:
    print("TypeError", e)
try:
    del str.upper
except TypeError as e:
    print("TypeError", e)
print(rd(int, "real").__class__.__name__, rd(int, "__add__")(1, 2), rd(str, "__len__")("abc"), rd(object, "__init__") is object.__init__)


# __slots__ member descriptors read through the class, __set_name__ and __init_subclass__ effects
class Slotted:
    __slots__ = ("a", "b")


print(type(Slotted.a).__name__, Slotted.a.__name__, Slotted.a.__objclass__.__name__, Slotted.__slots__)
s = Slotted()
Slotted.a.__set__(s, 5)
print(Slotted.a.__get__(s), s.a)


class Tracker:
    seen = []

    def __init_subclass__(cls, **kw):
        Tracker.seen.append(cls.__name__)
        cls.added = len(Tracker.seen)


class T1(Tracker):
    pass


class T2(Tracker):
    pass


def added(c):
    return c.added


print(warm(added, T1), added(T2), Tracker.seen)
T2.added = "manual"
print(added(T2), added(T1))


# the loaded class attribute is a bound method of a class, a function from another class, an alias
class Fact:
    @classmethod
    def make(cls, v):
        return cls.__name__ + str(v)

    alias = make


class Fact2(Fact):
    pass


def mk(c, v):
    return c.make(v)


def al(c, v):
    return c.alias(v)


print(warm(mk, Fact, 1), mk(Fact2, 2), warm(al, Fact, 3), al(Fact2, 4))
Fact.make = classmethod(lambda cls, v: "new " + cls.__name__ + str(v))
print(mk(Fact2, 5), al(Fact2, 6))
for a in ("s", 5, None, 3.5, [1,2], (1,), iter([1]), {1:2}, b"\x01", bytearray(b"\x02"), memoryview(b"\x03"), range(3)):
    try:
        print(int.from_bytes(a, "big"))
    except Exception as e:
        print(type(e).__name__, e)
class B:
    def __bytes__(self): return b"\x07"
print(int.from_bytes(B(), "little"))
