# The name `except E as name` binds is unbound however the clause is left, as CPython's implicit
# `finally: name = None; del name` does: so the frame does not keep the exception, nor through its
# traceback itself and everything it held, once the clause is done.
import sys
import weakref


class P:
    pass


def returning():
    p = P()
    w = weakref.ref(p)
    try:
        raise ValueError
    except ValueError as e:
        return sys._getframe(), w


f, w = returning()
print("return:", sorted(f.f_locals))
del f
print("return: p alive", w() is not None)


def looping():
    names = []
    for i in range(2):
        try:
            raise ValueError(i)
        except ValueError as e:
            if i == 0:
                continue
            break
    return sorted(sys._getframe().f_locals)


print("break/continue:", looping())


def raising():
    try:
        raise ValueError
    except ValueError as e:
        x = 1
        raise KeyError
        x = 2


try:
    raising()
except KeyError as k:
    t = k.__traceback__.tb_next
    first = raising.__code__.co_firstlineno
    print("raise:", sorted(t.tb_frame.f_locals), "f_lineno", t.tb_frame.f_lineno - first, "tb_lineno", t.tb_lineno - first)


def nested():
    try:
        raise ValueError
    except ValueError as e:
        try:
            raise KeyError
        except KeyError as e:
            pass
        return "e" in sys._getframe().f_locals


print("nested:", nested())
try:
    raise ValueError
except ValueError as e:
    pass
print("module:", "e" in globals())
