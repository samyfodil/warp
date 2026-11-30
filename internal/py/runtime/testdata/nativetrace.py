# A debugger setting f_trace on a frame running native code traces that frame from its next line on,
# as on an interpreted one: sys.settrace plus frame.f_trace, as pdb.set_trace does.
import sys

events = []


def tracer(frame, event, arg):
    name = frame.f_code.co_name
    if name in ("arm", "arm_raise", "tracer"):
        return tracer
    events.append((name, event, frame.f_lineno - frame.f_code.co_firstlineno))
    return tracer


def arm(t):
    sys.settrace(t)
    sys._getframe().f_back.f_trace = t


def arm_raise(t):
    sys.settrace(t)
    sys._getframe().f_back.f_trace = t
    raise ValueError("raised")


def settrace_and_return(t):
    arm(t)


def stepped(a, t):
    arm(t)
    b = a + 1
    c = b * 2
    return c


def raises(t):
    arm_raise(t)
    return 1


def looping(n, t):
    s = 0
    for i in range(n):
        if i == 2:
            arm(t)
        s = s + i
    return s


def run(f, *args):
    events.clear()
    try:
        r = f(*args, tracer)
    except ValueError as e:
        r = repr(e)
    sys.settrace(None)
    print(f.__name__, r, events)


for _ in range(3):
    run(settrace_and_return)
    run(stepped, 5)
    run(raises)
    run(looping, 4)
