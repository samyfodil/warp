# isinstance/issubclass/len/hasattr/getattr from hot sites, against results that change with no
# change at the call site: ABC registration, __subclasshook__, __instancecheck__ added to a metaclass,
# __class__ properties, __len__ added to a class, __getattr__ appearing, caches on ABCs.
import abc


class Meta(type):
    pass


class Target(metaclass=Meta):
    pass


class Plain:
    pass


def chk(o):
    return isinstance(o, Target)


def sub(c):
    return issubclass(c, Target)


def warm(f, a, n=300):
    r = None
    for _ in range(n):
        r = f(a)
    return r


p = Plain()
print(warm(chk, p), warm(sub, Plain))
Meta.__instancecheck__ = lambda cls, inst: type(inst).__name__ == "Plain"
print(chk(p), chk(Target()), chk(3))
Meta.__subclasscheck__ = lambda cls, sub: sub.__name__ == "Plain"
print(sub(Plain), sub(Target), sub(int))
del Meta.__instancecheck__
print(chk(p), chk(Target()))
del Meta.__subclasscheck__
print(sub(Plain), sub(Target))


class Abc(abc.ABC):
    pass


def chk_abc(o):
    return isinstance(o, Abc)


class Late:
    pass


print(warm(chk_abc, Late()))
Abc.register(Late)
print(chk_abc(Late()), issubclass(Late, Abc))


class Hook(abc.ABC):
    @classmethod
    def __subclasshook__(cls, c):
        return hasattr(c, "quack") or NotImplemented


class Duck:
    def quack(self):
        return 1


class Goose:
    pass


def chk_hook(o):
    return isinstance(o, Hook)


print(warm(chk_hook, Duck()), warm(chk_hook, Goose()))
Goose.quack = lambda self: 2
print(chk_hook(Goose()))
Hook._abc_cache if False else None
abc.ABCMeta.register(Hook, Goose) if False else None


# __class__ as a property, assigned, deleted
class Liar:
    @property
    def __class__(self):
        return Plain


def is_plain(o):
    return isinstance(o, Plain)


def is_liar(o):
    return isinstance(o, Liar)


l = Liar()
print(warm(is_plain, l), warm(is_liar, l), type(l).__name__)


# a tuple of types including an ABC and a class with __instancecheck__ at the end
class Yes(type):
    def __instancecheck__(cls, inst):
        return True


class AlwaysYes(metaclass=Yes):
    pass


def tup(o):
    return isinstance(o, (str, int, AlwaysYes))


print(warm(tup, 1), tup(1.5), tup(None), tup([]))
print(isinstance(1, (str, (float, (int,)))), isinstance(1, (str, (float, ()))))


# len: __len__ added, replaced, made a non-callable, a property
class Sized:
    pass


def length(o):
    return len(o)


s = Sized()
for _ in range(300):
    try:
        length(s)
    except TypeError:
        pass
Sized.__len__ = lambda self: 3
print(length(s))
Sized.__len__ = lambda self: True
print(length(s))
Sized.__len__ = lambda self: 5.0
try:
    length(s)
except TypeError as e:
    print("TypeError", e)
Sized.__len__ = 4
try:
    length(s)
except TypeError as e:
    print("TypeError", e)
Sized.__len__ = property(lambda self: lambda: 6)
print(length(s))
del Sized.__len__
try:
    length(s)
except TypeError as e:
    print("TypeError", e)
s.__len__ = lambda: 99
try:
    length(s)
except TypeError as e:
    print("TypeError", e)


# hasattr/getattr: __getattr__ and __getattribute__ appear and raise odd errors
class Late2:
    x = 1


def has(o, name="y"):
    return hasattr(o, name)


def get(o, name="y"):
    return getattr(o, name, "dflt")


o = Late2()
print(warm(has, o), warm(get, o))
Late2.__getattr__ = lambda self, name: "ga " + name
print(has(o), get(o))
Late2.__getattr__ = lambda self, name: (_ for _ in ()).throw(KeyError(name))
for f in (has, get):
    try:
        print(f(o))
    except KeyError as e:
        print("KeyError", e)
Late2.__getattr__ = lambda self, name: (_ for _ in ()).throw(AttributeError("inner"))
print(has(o), get(o))
del Late2.__getattr__
print(has(o), get(o), has(o, "x"), get(o, "x"))
for bad in (1, None, b"x"):
    try:
        has(o, bad)
    except TypeError as e:
        print("TypeError", e)
    try:
        get(o, bad)
    except TypeError as e:
        print("TypeError", e)
print(has(o, "__class__"), get(o, "__doc__"), get(o, "x" + "") == 1, has(3, "real"), has("s", "upper"), has(None, "__bool__"))


# a property that raises inside hasattr and getattr(.., default)
class Raises:
    @property
    def boom(self):
        raise ValueError("boom")

    @property
    def attr_err(self):
        raise AttributeError("hidden")


r = Raises()
for _ in range(300):
    has(r, "attr_err")
for name in ("boom", "attr_err"):
    for f in (has, get):
        try:
            print(name, f(r, name))
        except ValueError as e:
            print(name, "ValueError", e)
