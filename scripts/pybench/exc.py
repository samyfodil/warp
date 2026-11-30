# Raise/catch shapes. Same output as shapes.py ("name seconds result"), so ab.sh and table.py
# A/B it; each result records what was caught, so table.py flags an arm whose semantics differ.
# N sets the iterations per case; names given as arguments select cases.
import os
import sys
import time

N = int(os.environ.get("N", 100000))


def f1():
    raise ValueError("x")


def f2():
    f1()


def same_frame(n):
    c = 0
    for _ in range(n):
        try:
            raise ValueError("x")
        except ValueError as e:
            c += len(e.args)
    return c


def deep1(n):
    c = 0
    for _ in range(n):
        try:
            f1()
        except ValueError:
            c += 1
    return c


def deep2(n):
    c = 0
    for _ in range(n):
        try:
            f2()
        except ValueError:
            c += 1
    return c


def keyerror(n):
    d = {}
    c = 0
    for _ in range(n):
        try:
            d["k"]
        except KeyError:
            c += 1
    return c


def attrerror(n):
    o = object()
    c = 0
    for _ in range(n):
        try:
            o.nope
        except AttributeError:
            c += 1
    return c


def getattr_default(n):
    o = object()
    c = 0
    for _ in range(n):
        if getattr(o, "nope", None) is None:
            c += 1
    return c


def tef(n):
    c = 0
    for _ in range(n):
        try:
            try:
                raise ValueError("x")
            except ValueError:
                c += 1
            else:
                c -= 1
        finally:
            c += 1
    return c


def raise_from(n):
    c = 0
    for _ in range(n):
        try:
            try:
                raise KeyError("a")
            except KeyError as e:
                raise ValueError("b") from e
        except ValueError as e:
            c += type(e.__cause__) is KeyError and e.__suppress_context__
    return c


def reraise(n):
    c = 0
    for _ in range(n):
        try:
            try:
                raise ValueError("x")
            except ValueError:
                raise
        except ValueError as e:
            c += e.__context__ is None
    return c


class CM:
    def __enter__(self):
        return self

    def __exit__(self, *a):
        return True


def with_exit(n):
    cm = CM()
    c = 0
    for _ in range(n):
        with cm:
            c += 1
            raise ValueError("x")
    return c


def stopiter(n):
    c = 0
    for _ in range(n):
        for _ in ():
            c -= 1
    for _ in range(n // 10):
        for _ in range(10):
            c += 1
    return c


def g():
    yield 1


def gen_stop(n):
    c = 0
    for _ in range(n):
        for x in g():
            c += x
    return c


CASES = (same_frame, deep1, deep2, keyerror, attrerror, getattr_default, tef,
         raise_from, reraise, with_exit, stopiter, gen_stop)


def main():
    only = sys.argv[1:]
    for fn in CASES:
        if only and fn.__name__ not in only:
            continue
        # Warm up past the native tier's hot-call threshold, so the timing is the steady state and
        # not the compile.
        for _ in range(3):
            fn(N // 1000)
        t0 = time.perf_counter()
        r = fn(N)
        print(fn.__name__, f"{time.perf_counter() - t0:.6f}", r)


main()
