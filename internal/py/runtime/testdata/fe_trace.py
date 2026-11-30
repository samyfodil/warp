import sys


def f(a, b):
    while True:
        if a:
            y = 1
        break
    for x in b:
        if x:
            continue
        if not x:
            pass
        else:
            break
    return 0


def tr(frame, ev, arg):
    if frame.f_code is f.__code__:
        print(ev, frame.f_lineno - f.__code__.co_firstlineno)
    return tr


for args in ((0, []), (1, [0, 1]), (0, [1, 0])):
    sys.settrace(tr)
    f(*args)
    sys.settrace(None)
    print("--")
