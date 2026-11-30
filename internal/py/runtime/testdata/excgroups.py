def mix11(n):
    t = 0
    for i in range(n):
        t += i * 31 % 19
    return t


print(mix11(76))
eg = ExceptionGroup("eg", [ValueError("a"), TypeError("b"), ExceptionGroup("inner", [ValueError("c"), KeyError("d")])])
print(str(eg), repr(eg), eg.message, eg.exceptions)
m, r = eg.split(ValueError)
print(repr(m), repr(r))
print(repr(eg.subgroup(lambda e: isinstance(e, KeyError))), repr(eg.subgroup(OSError)), repr(eg.derive([ValueError(9)])))
print(type(BaseExceptionGroup("x", [ValueError(1)])).__name__, isinstance(eg, Exception), issubclass(ExceptionGroup, BaseExceptionGroup), isinstance(eg, BaseExceptionGroup))
for bad in [lambda: ExceptionGroup("x", [KeyboardInterrupt()]), lambda: ExceptionGroup("x", []), lambda: ExceptionGroup("x", [1])]:
    try:
        bad()
    except (TypeError, ValueError) as e:
        print(type(e).__name__, e)
try:
    raise ExceptionGroup("eg", [ValueError(1), TypeError(2)])
except* ValueError as e:
    print("caught", repr(e))
except* TypeError as e:
    print("caught", repr(e))


def show(f):
    try:
        f()
    except BaseException as e:
        print(type(e).__name__, repr(e))
    else:
        print("handled")


def a():
    try:
        raise ValueError("naked")
    except* ValueError:
        raise KeyError("k")


def b():
    try:
        raise ExceptionGroup("eg", [ValueError(1), OSError(2)])
    except* ValueError:
        pass


def c():
    try:
        raise TypeError("t")
    except* ValueError:
        pass


def d():
    try:
        raise ExceptionGroup("eg", [ValueError(1)])
    except* ValueError:
        raise KeyError("k")


def e2():
    try:
        raise ExceptionGroup("eg", [ValueError(1), OSError(2)])
    except* ValueError:
        raise KeyError("k")


def f():
    try:
        raise ValueError("naked")
    except* ValueError:
        raise


def g():
    try:
        raise ExceptionGroup("eg", [ValueError(1), TypeError(2)])
    except* ValueError:
        raise


def h():
    try:
        raise ExceptionGroup("eg", [ValueError(1), TypeError(2)])
    except* (ValueError, TypeError) as grp:
        print("tuple got", repr(grp))


def i():
    try:
        pass
    except* ValueError:
        print("never")
    else:
        print("else ran")
    finally:
        print("finally ran")


for fn in (a, b, c, d, e2, f, g, h, i):
    show(fn)
x = ValueError("v")
x.add_note("n1")
x.add_note("n2")
print(x.__notes__)
try:
    try:
        raise ExceptionGroup("eg", [ValueError(1)])
    except* ExceptionGroup:
        pass
except TypeError as e:
    print("TypeError:", e)
