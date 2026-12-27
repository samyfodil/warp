# The trace and profile hooks run while Go holds an exception nothing counts until a handler binds
# it: a frame's "return" as the exception leaves it, a builtin's "c_exception", a generator's "call"
# as a throw resumes it with the exception its delegate raised or one a Python __new__ made. The
# hook's death points must not take the exception, nor the fields it holds.
import sys


def churn(n):
    return [(i, i + 1, i + 2, i + 3, i + 4, i + 5) for i in range(n)]


def on_return(frame, event, arg):
    if event == "return" and frame.f_code.co_name == "outer":
        churn(40)
    return on_return


def inner(i):
    raise OSError(5, "inner %d" % i, "f")


def outer(i):
    inner(i)


for hook in (sys.setprofile, sys.settrace):
    for i in range(10):
        hook(on_return)
        try:
            outer(i)
        except OSError as e:
            hook(None)
            print(e.errno, e.strerror, e.filename, e.args)
        churn(40)
    hook(None)


def on_c_exception(frame, event, arg):
    if event == "c_exception":
        churn(40)


def key(x):
    raise OSError(6, "key %d" % x, "k")


for i in range(10):
    sys.setprofile(on_c_exception)
    try:
        sorted([i, i + 1], key=key)
    except OSError as e:
        sys.setprofile(None)
        print(e.errno, e.strerror, e.filename, e.args)
    churn(40)
sys.setprofile(None)


def on_call(frame, event, arg):
    if event == "call" and frame.f_code.co_name.startswith("gen"):
        churn(40)


class Sub:
    def __iter__(self):
        return self

    def __next__(self):
        return 1

    def throw(self, *a):
        raise OSError(7, "sub threw", "sub")


def gen():
    try:
        yield from Sub()
    except OSError as e:
        yield (e.errno, e.strerror, e.filename, e.args)


class E(Exception):
    def __new__(cls, *args):
        return super().__new__(cls, *args)


def gen2():
    try:
        yield 1
    except E as e:
        yield ("caught", type(e).__name__, e.args)


for i in range(10):
    g, g2 = gen(), gen2()
    next(g)
    next(g2)
    sys.setprofile(on_call)
    r, r2 = g.throw(ValueError), g2.throw(E)
    sys.setprofile(None)
    print(r, r2)
    churn(40)
