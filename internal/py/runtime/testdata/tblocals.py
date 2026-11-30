# A traceback owns the frames it passes through, and they their locals: what a frame an exception
# unwound held lives until the traceback dies, not until the frame is popped. An exception dropped
# where it was raised (hasattr, next with a default) frees them there.
import sys
import weakref


class C:
    pass


def recursion():
    # test_exceptions' test_recursion_error_cleanup
    wr = None

    def inner():
        nonlocal wr
        c = C()
        wr = weakref.ref(c)
        inner()

    try:
        inner()
    except RecursionError:
        print("recursion in except", wr() is not None)
    print("recursion after", wr() is not None)


last = None


def deep(n):
    global last
    c = C()
    last = weakref.ref(c)
    if n == 0:
        raise ValueError("deep")
    deep(n - 1)


def unwound():
    for _ in range(3):
        try:
            deep(30)
        except ValueError:
            print("unwound in except", last() is not None)
        print("unwound after", last() is not None)


def leaf3(n):
    raise ValueError(n)


def mid3(box, n):
    x = C()
    box.append(weakref.ref(x))
    return leaf3(n) + 1


def outer3(box, n):
    y = C()
    box.append(weakref.ref(y))
    return mid3(box, n) + 1


def native_frames():
    # plain functions the native tier runs, unwound by an exception their callee raises
    for i in range(4):
        box = []
        try:
            outer3(box, i)
        except ValueError:
            print("native in except", [w() is not None for w in box])
        print("native after", [w() is not None for w in box])


def saved():
    def leaf():
        c = C()
        raise ValueError(weakref.ref(c))

    def mid():
        leaf()

    try:
        mid()
    except ValueError as e:
        wr = e.args[0]
        tb = e.__traceback__
        print("saved in except", wr() is not None)
    print("saved after except", wr() is not None)
    f = tb.tb_next.tb_next.tb_frame
    print("f_locals holds c", f.f_locals["c"] is wr())
    del f
    tb = None
    print("saved after del", wr() is not None)


def swallowed():
    wr = None

    class G:
        def __getattr__(self, name):
            nonlocal wr
            c = C()
            wr = weakref.ref(c)
            raise AttributeError(name)

    print("hasattr", hasattr(G(), "x"), wr() is not None)

    class It:
        def __iter__(self):
            return self

        def __next__(self):
            nonlocal wr
            c = C()
            wr = weakref.ref(c)
            raise StopIteration

    print("next default", next(It(), None), wr() is not None)
    print("for loop", [x for x in It()], wr() is not None)


def through_builtin():
    wr = None

    def leaf(x):
        nonlocal wr
        c = C()
        wr = weakref.ref(c)
        raise ValueError(x)

    try:
        list(map(leaf, [1]))
    except ValueError:
        print("builtin in except", wr() is not None)
    print("builtin after", wr() is not None)


def finally_reraise():
    wr = None

    def leaf():
        nonlocal wr
        c = C()
        wr = weakref.ref(c)
        try:
            raise KeyError("k")
        finally:
            sys.getrefcount(c)

    try:
        leaf()
    except KeyError:
        print("finally in except", wr() is not None)
    print("finally after", wr() is not None)


class Ctx:
    def __enter__(self):
        return self

    def __exit__(self, *exc):
        return False


def with_block():
    wr = None

    def leaf():
        nonlocal wr
        c = C()
        wr = weakref.ref(c)
        with Ctx():
            raise KeyError("k")

    try:
        leaf()
    except KeyError:
        print("with in except", wr() is not None)
    print("with after", wr() is not None)


def unbound():
    def leaf():
        c = C()
        wr = weakref.ref(c)
        del c
        raise ValueError(wr)

    try:
        leaf()
    except ValueError as e:
        print("unbound in except", e.args[0]() is not None)


def caught_inside():
    def leaf():
        c = C()
        wr = weakref.ref(c)
        try:
            raise ValueError
        except ValueError:
            pass
        return wr

    wr = leaf()
    print("caught inside", wr() is not None)


def linenos():
    # A frame's f_lineno is where it stopped: a finally's re-raise stops it there, a with's at the
    # line that raised (RERAISE's oparg).
    def after_with():
        with Ctx():
            1 / 0
            pass

    def in_try():
        try:
            1 / 0
        finally:
            pass

    for f in (after_with, in_try):
        try:
            f()
        except ZeroDivisionError as e:
            t = e.__traceback__.tb_next
        first = f.__code__.co_firstlineno
        print(f.__name__, "f_lineno", t.tb_frame.f_lineno - first, "tb_lineno", t.tb_lineno - first)


sys.setrecursionlimit(200)
for t in (recursion, unwound, native_frames, saved, swallowed, through_builtin, finally_reraise, with_block, unbound, caught_inside, linenos):
    t()
