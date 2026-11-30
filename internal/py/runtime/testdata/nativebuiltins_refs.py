import gc
import sys


class A:
    pass


class B(A):
    pass


def t_type(o):
    r = None
    for _ in range(60):
        r = type(o)
    return r


def t_isinstance(o, c):
    r = None
    for _ in range(60):
        r = isinstance(o, c)
    return r


def t_issubclass(o, c):
    r = None
    for _ in range(60):
        r = issubclass(o, c)
    return r


def t_len(o):
    r = None
    for _ in range(60):
        r = len(o)
    return r


def t_str(o):
    r = None
    for _ in range(60):
        r = str(o)
    return r


def t_get(d, k, dflt):
    r = None
    for _ in range(60):
        r = d.get(k, dflt)
    return r


def t_replace(s, a, b):
    r = None
    for _ in range(60):
        r = s.replace(a, b)
    return r


def t_lower(s):
    r = None
    for _ in range(60):
        r = s.lower()
    return r


def t_callable(o):
    r = None
    for _ in range(60):
        r = callable(o)
    return r


def delta(label, fn, *objs):
    gc.collect()
    before = [sys.getrefcount(o) for o in objs]
    for _ in range(5):
        fn(*objs)
        garbage = [object() for _ in range(200)]
        gc.collect()
    after = [sys.getrefcount(o) for o in objs]
    print(label, [a - b for a, b in zip(after, before)])


a, b = A(), B()
lst = [1, 2, 3]
dd = {"k": a, 2: b}
s1 = "abc" + str(len(lst))
s2 = "Hello " * 3
for _ in range(3):
    delta("type", t_type, a)
    delta("type-cls", t_type, A)
    delta("isinstance", t_isinstance, b, A)
    delta("isinstance-tuple", t_isinstance, a, (B, A))
    delta("issubclass", t_issubclass, B, A)
    delta("len", t_len, lst)
    delta("len-dict", t_len, dd)
    delta("str", t_str, s1)
    delta("dict.get hit", t_get, dd, "k", a)
    delta("dict.get miss", t_get, dd, "nope", a)
    delta("dict.get int", t_get, dd, 2, a)
    delta("replace", t_replace, s2, "l", "L")
    delta("replace none", t_replace, s2, "zz", "y")
    delta("lower", t_lower, s1)
    delta("lower upper", t_lower, s2)
    delta("callable", t_callable, a)
    delta("callable fn", t_callable, t_type)
print(t_type(a) is A, t_isinstance(b, A), t_issubclass(A, B), t_len(dd), t_str(s1), t_get(dd, "k", 0) is a)
