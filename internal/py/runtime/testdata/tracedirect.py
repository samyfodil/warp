import sys

events = []


def tracer(frame, event, arg):
    if frame.f_code.co_name in ("g", "f", "h", "k"):
        events.append((frame.f_code.co_name, event, frame.f_lineno))
    return tracer


def trace_from_here():
    frame = sys._getframe(1)
    while frame is not None:
        frame.f_trace = tracer
        frame = frame.f_back
    sys.settrace(tracer)


def g():
    trace_from_here()
    x = len("ab")
    return x


def f():
    y = g()
    z = abs(-y)
    return z


def h():
    return f() + 1


def k(n, d=0):
    if n == 3:
        trace_from_here()
    return abs(n) + d


def loop():
    t = 0
    for i in range(5):
        t += k(i)
    return t


print(h())
sys.settrace(None)
print(loop())
sys.settrace(None)
for e in events:
    print(*e)
