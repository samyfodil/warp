# locals(), eval(), vars(), dir() and a frame's f_locals read a function running native code as they
# read an interpreted one: every named variable bound there, at each point it is asked.
import sys

seen = []


def record(*a):
    seen.append(a)


def show(d):
    return sorted((k, v) for k, v in d.items() if k != "record")


def matched():
    match 42:
        case 42:
            return locals()


def params(a, b):
    c = a + b
    return locals()


def loop(n):
    for i in range(n):
        record(i, show(locals()))
        x = i * 2
    return 0


def loop_while(n):
    i = 0
    while i < n:
        record(i, show(locals()))
        x = i
        i = i + 1
    return 0


def dec(i):
    return i - 1


def loop_calls(n):
    i = n
    while i:
        record(i, show(locals()))
        x = i
        i = dec(i)
    return 0


def reused(a):
    t = a + 1
    u = t + t + t + t + t
    t = a * 3
    v = t + t + t + t + t
    return locals()


def evaluate(a):
    b = a * 3
    return eval("a + b")


def peek():
    return show(sys._getframe(1).f_locals)


def caller(a):
    c = a + 1
    return peek()


def builtins_too(a):
    q = a - 1
    record(show(vars()), dir())
    return 0


def floats(a):
    z = a * 0.5
    return locals()


def generic(a):
    w = a + 1
    x = a * a
    y = x + 1
    return locals()


for _ in range(3):
    print(matched())
    print(show(params(2, 3)))
    seen.clear()
    loop(3)
    print(seen)
    seen.clear()
    loop_while(3)
    print(seen)
    seen.clear()
    loop_calls(3)
    print(seen)
    print(evaluate(4))
    print(caller(10))
    seen.clear()
    builtins_too(7)
    print(seen)
    print(show(floats(3)))
    print(show(generic(2**40)))
    print(show(generic(5)))
    print(show(reused(4)))
