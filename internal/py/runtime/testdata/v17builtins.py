# Builtin calls that a site may have cached by identity, against every way the name can mean
# something else afterwards: a module global, the builtins module, a closure, a parameter, a class
# attribute, a deleted global falling back to the builtin.
import builtins


def f_len(x):
    return len(x)


def f_isinstance(x):
    return isinstance(x, int)


def f_getattr(x):
    return getattr(x, "real", "dflt")


def f_hasattr(x):
    return hasattr(x, "real")


def f_type(x):
    return type(x).__name__


def f_abs_min(x):
    return abs(x), min(x, 3), max(x, 3)


def warm(f, arg, n=300):
    v = None
    for _ in range(n):
        v = f(arg)
    return v


class Obj:
    real = 1


FS = [(f_len, [1, 2, 3]), (f_isinstance, 7), (f_getattr, Obj()), (f_hasattr, Obj()),
      (f_type, 3.5), (f_abs_min, -4)]
for f, a in FS:
    print(f.__name__, warm(f, a))

# module global shadows
_len = len
len = lambda x: "global len"
isinstance = lambda x, t: "global isinstance"
getattr = lambda *a: "global getattr"
hasattr = lambda *a: "global hasattr"
type = lambda x: Obj
abs = lambda x: "global abs"
for f, a in FS:
    print(f.__name__, f(a))
del len, isinstance, getattr, hasattr, type, abs
for f, a in FS:
    print(f.__name__, f(a))

# the builtins module rebound, then restored
orig = {n: getattr(builtins, n) for n in ("len", "isinstance", "getattr", "hasattr", "type", "abs")}
builtins.len = lambda x: "builtins len"
builtins.isinstance = lambda x, t: "builtins isinstance"
builtins.getattr = lambda *a: "builtins getattr"
builtins.hasattr = lambda *a: "builtins hasattr"
builtins.abs = lambda x: "builtins abs"
for f, a in FS:
    print(f.__name__, f(a))
for n, v in orig.items():
    setattr(builtins, n, v)
for f, a in FS:
    print(f.__name__, f(a))
del builtins.len
try:
    f_len([1])
except NameError as e:
    print("NameError", e)
builtins.len = orig["len"]
print(f_len([1]))

# a global assigned a builtin, a site that calls the alias
alias = orig["len"]


def f_alias(x):
    return alias(x)


print(warm(f_alias, "abc"))
alias = orig["isinstance"]
try:
    f_alias("abc")
except TypeError as e:
    print("TypeError", e)
alias = lambda x: "lambda alias"
print(f_alias("abc"))

# a class defining __len__ / __instancecheck__ / __getattr__ / __class__
class L:
    def __len__(self):
        return 42


class Meta(type):
    def __instancecheck__(cls, inst):
        return True


class AnyInt(metaclass=Meta):
    pass


class Liar:
    __class__ = int


class Ga:
    def __getattr__(self, name):
        return "ga " + name


def f_len2(x):
    return len(x)


def f_inst2(x):
    return isinstance(x, AnyInt)


def f_inst3(x):
    return isinstance(x, int)


def f_hasattr2(x):
    return hasattr(x, "q")


def f_getattr2(x):
    return getattr(x, "q", None)


warm(f_len2, [1]); warm(f_inst2, 1); warm(f_inst3, 1); warm(f_hasattr2, Obj()); warm(f_getattr2, Obj())
print(f_len2(L()), f_inst2("s"), f_inst3(Liar()), f_hasattr2(Ga()), f_getattr2(Ga()))
for bad in (3, None, object()):
    try:
        f_len2(bad)
    except TypeError as e:
        print("TypeError", e)


class BadLen:
    def __len__(self):
        return -1


class HugeLen:
    def __len__(self):
        return 1 << 70


class StrLen:
    def __len__(self):
        return "x"


for c in (BadLen, HugeLen, StrLen):
    try:
        f_len2(c())
    except (ValueError, OverflowError, TypeError) as e:
        print(type(e).__name__, e)


# wrong arity and keyword calls through the same sites
def f_arity(*a, **k):
    return len(*a, **k)


for args, kw in (((), {}), (([1], [2]), {}), (([1],), {"x": 1}), ((), {"obj": [1, 2]})):
    try:
        print(f_arity(*args, **kw))
    except TypeError as e:
        print("TypeError", e)

# isinstance with tuples, nested tuples, bool, ABCs; getattr with a default and a raising __getattr__
import collections.abc


def f_inst_t(x):
    return isinstance(x, (str, (int, float)))


def f_inst_abc(x):
    return isinstance(x, collections.abc.Sequence)


print([warm(f_inst_t, v) for v in (1, 2.0, "s", None, True)])
print([warm(f_inst_abc, v) for v in ([], (), "s", {}, range(2))])


class Raiser:
    def __getattr__(self, name):
        if name == "boom":
            raise RuntimeError("boom")
        raise AttributeError(name)


def f_ga(x):
    return getattr(x, "boom", "d")


def f_ha(x):
    return hasattr(x, "boom")


r = Raiser()
for f in (f_ga, f_ha):
    try:
        f(r)
    except RuntimeError as e:
        print("RuntimeError", e)
print(warm(f_getattr, r), warm(f_hasattr, r))

# type() with one and three arguments through the same site
def f_type3(*a):
    return type(*a)


print(f_type3(5), f_type3("T", (), {"x": 1}).x)
