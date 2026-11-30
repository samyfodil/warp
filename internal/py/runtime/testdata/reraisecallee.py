# A bare raise outside an except clause of its own function re-raises the exception a caller is
# handling (RAISE_VARARGS 0 reads the topmost handled exception), as shutil.rmtree's default onexc
# does; with none being handled it is a RuntimeError.
import sys


def reraise():
    raise


def info():
    return sys.exc_info()[0]


def nested_handled():
    try:
        raise KeyError("inner")
    except KeyError:
        pass
    return sys.exc_info()[0]


try:
    1 / 0
except ZeroDivisionError:
    print(info(), nested_handled(), sys.exc_info()[0])
    try:
        reraise()
    except ZeroDivisionError as e:
        print("reraised", type(e).__name__, e)


def onexc(*args):
    raise


try:
    try:
        raise OSError("Cannot call rmtree on a symbolic link")
    except OSError as err:
        onexc(None, "path", err)
except OSError as e:
    print("onexc", e)


def gen():
    yield sys.exc_info()[0]


try:
    raise ValueError
except ValueError:
    print(next(gen()))
try:
    reraise()
except RuntimeError as e:
    print(type(e).__name__, e)
print(sys.exc_info())


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
